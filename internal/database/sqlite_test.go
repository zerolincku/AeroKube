package database_test

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"aero-kube/internal/config"
	"aero-kube/internal/database"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestSQLiteEmbeddedMigrationsAndSeeds(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "nested", "aero-kube.db")
	cfg := config.DatabaseConfig{Driver: "sqlite", DSN: dbPath}
	db, err := database.Open(t.Context(), cfg)
	if err != nil {
		t.Fatalf("Open sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()

	if err := database.RunMigrationsOnDB(db, ""); err != nil {
		t.Fatalf("first migration: %v", err)
	}
	// 幂等重跑
	if err := database.RunMigrationsOnDB(db, ""); err != nil {
		t.Fatalf("second migration: %v", err)
	}
	if err := db.Ping(t.Context()); err != nil {
		t.Fatalf("ping after migration: %v", err)
	}

	var permCount, extCount, rolePermCount int
	if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM rbac_permissions").Scan(&permCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM rbac_role_permissions").Scan(&rolePermCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM extended_resource_definitions").Scan(&extCount); err != nil {
		t.Fatal(err)
	}
	if permCount != 22 || rolePermCount != 22 {
		t.Fatalf("permissions=%d role_permissions=%d, want 22", permCount, rolePermCount)
	}
	if extCount != 48 {
		t.Fatalf("extended_resource_definitions=%d, want 48", extCount)
	}

	// 验证外键约束确实生效（插入不存在的 user_id/role_id）
	_, err = db.ExecContext(t.Context(), "INSERT INTO rbac_user_roles(user_id, role_id) VALUES('missing-u', 'missing-r')")
	if !database.IsForeignKeyViolation(err) {
		t.Fatalf("expected foreign key violation, got %v", err)
	}
	// 验证唯一约束与错误分类
	_, err = db.ExecContext(t.Context(), "INSERT INTO rbac_roles(id, code, name) VALUES('00000000-0000-4000-8000-000000000099', 'superadmin', 'dup')")
	if !database.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation, got %v", err)
	}
	// 验证 CHECK 约束（无效用户名）
	_, err = db.ExecContext(t.Context(), "INSERT INTO rbac_users(id, username, password_hash) VALUES('00000000-0000-4000-8000-000000000099', 'BAD USER!', 'hash')")
	if !database.IsCheckViolation(err) {
		t.Fatalf("expected check violation, got %v", err)
	}
	// 验证 RETURNING 路由到 writeDB（非 readDB）
	var insertedID string
	err = db.QueryRowContext(t.Context(), "INSERT INTO ai_sessions(id, user_id, username, title) VALUES('00000000-0000-4000-8000-0000000000aa', '00000000-0000-4000-8000-000000000001', 'u1', 't1') RETURNING id").Scan(&insertedID)
	if err != nil || insertedID != "00000000-0000-4000-8000-0000000000aa" {
		t.Fatalf("INSERT RETURNING failed: id=%q err=%v", insertedID, err)
	}
	// 验证 PoolStats 上报
	_, _, _, maxConns := db.PoolStats()
	if maxConns < 2 {
		t.Fatalf("expected combined read+write maxConns >= 2, got %d", maxConns)
	}
}

func TestSQLiteMemoryAndConcurrentReadWrite(t *testing.T) {
	memDB, err := database.Open(t.Context(), config.DatabaseConfig{DSN: ":memory:"})
	if err != nil {
		t.Fatalf("open :memory:: %v", err)
	}
	defer func() { _ = memDB.Close() }()
	if err := database.RunMigrationsOnDB(memDB, ""); err != nil {
		t.Fatalf("migrate :memory:: %v", err)
	}

	// 文件 WAL 模式并发读写（无 SQLITE_BUSY）
	dbPath := filepath.Join(t.TempDir(), "wal.db")
	db, err := database.Open(t.Context(), config.DatabaseConfig{DSN: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := database.RunMigrationsOnDB(db, ""); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 40)
	for i := range 20 {
		wg.Add(2)
		go func(idx int) {
			defer wg.Done()
			tx, err := db.BeginTx(t.Context(), nil)
			if err != nil {
				errCh <- err
				return
			}
			_, err = tx.ExecContext(t.Context(),
				"INSERT INTO rbac_audit_logs(action, target_id, created_at) VALUES($1, $2, $3)",
				"test.concurrent", fmt.Sprintf("t-%d", idx), database.TimeArg(db.Dialect(), time.Now()),
			)
			if err != nil {
				_ = tx.Rollback()
				errCh <- err
				return
			}
			if err := tx.Commit(); err != nil {
				errCh <- err
			}
		}(i)
		go func() {
			defer wg.Done()
			var count int
			if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM rbac_audit_logs").Scan(&count); err != nil {
				errCh <- err
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent WAL error: %v", err)
	}
	var total int
	if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM rbac_audit_logs").Scan(&total); err != nil || total != 20 {
		t.Fatalf("audit count=%d err=%v, want 20", total, err)
	}
}

func TestTypesAndErrors(t *testing.T) {
	now := time.Date(2026, 12, 26, 1, 2, 3, 456000000, time.FixedZone("CST", 8*3600))
	encoded := database.TimeArg(database.NewDialect(database.DriverSQLite), now).(string)
	if len(encoded) != len(database.UTCFormat) {
		t.Fatalf("encoded time width=%d (%q), want %d", len(encoded), encoded, len(database.UTCFormat))
	}
	var parsed time.Time
	if err := database.ScanTime(&parsed).Scan(encoded); err != nil {
		t.Fatal(err)
	}
	if !parsed.Equal(now) {
		t.Fatalf("parsed=%v, want %v", parsed, now)
	}

	var slice []string
	pgLit := database.NewDialect(database.DriverPostgres).EncodeStringSlice([]string{"a", `b"c`, "d,e"}).(string)
	if err := database.ScanStringSlice(&slice).Scan(pgLit); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(slice, []string{"a", `b"c`, "d,e"}) {
		t.Fatalf("pg roundtrip=%#v", slice)
	}
	jsLit := database.NewDialect(database.DriverSQLite).EncodeStringSlice([]string{"k1", "k2"}).(string)
	if err := database.ScanStringSlice(&slice).Scan(jsLit); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(slice, []string{"k1", "k2"}) {
		t.Fatalf("sqlite roundtrip=%#v", slice)
	}

	if !database.IsUniqueViolation(&pgconn.PgError{Code: "23505"}) {
		t.Fatal("expected PG 23505 unique violation")
	}
	if !database.IsForeignKeyViolation(&pgconn.PgError{Code: "23001"}) {
		t.Fatal("expected PG 23001 FK violation")
	}
	if !database.IsCheckViolation(&pgconn.PgError{Code: "22P02"}) {
		t.Fatal("expected PG 22P02 check violation")
	}
	if database.IsUniqueViolation(errors.New("other")) {
		t.Fatal("unexpected unique violation")
	}
}

type stubSQLiteErr struct {
	code int
	msg  string
}

func (e stubSQLiteErr) Error() string { return e.msg }
func (e stubSQLiteErr) Code() int     { return e.code }

func TestSQLiteURIAndMigrationSources(t *testing.T) {
	migrationsDir, err := filepath.Abs(filepath.Join("..", "..", "db", "migrations"))
	if err != nil {
		t.Fatalf("resolve migrations dir: %v", err)
	}
	// 命名内存库不应在磁盘创建文件
	workDir := t.TempDir()
	t.Chdir(workDir)
	memDB, err := database.Open(t.Context(), config.DatabaseConfig{DSN: "file:memdb_audit?mode=memory&cache=shared"})
	if err != nil {
		t.Fatalf("open named memory URI: %v", err)
	}
	defer func() { _ = memDB.Close() }()
	if err := database.RunMigrationsOnDB(memDB, ""); err != nil {
		t.Fatalf("migrate named memory URI: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workDir, "memdb_audit")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("named memory URI should not create file on disk, stat err=%v", err)
	}

	// file: 文件 URI 应自动建父目录并启用 WAL 与 foreign_keys
	uriPath := filepath.Join(t.TempDir(), "sub", "uri.db")
	uriDB, err := database.Open(t.Context(), config.DatabaseConfig{DSN: "file:" + uriPath + "?cache=shared"})
	if err != nil {
		t.Fatalf("open file URI: %v", err)
	}
	defer func() { _ = uriDB.Close() }()
	var journalMode string
	if err := uriDB.QueryRowContext(t.Context(), "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("journal_mode=%q, want wal", journalMode)
	}
	var fk int
	if err := uriDB.QueryRowContext(t.Context(), "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys=%d err=%v, want 1", fk, err)
	}

	// 显式有效目录与不存在目录的迁移行为
	if err := database.RunMigrationsOnDB(uriDB, migrationsDir); err != nil {
		t.Fatalf("migrate with explicit valid dir: %v", err)
	}
	if err := database.RunMigrationsOnDB(uriDB, filepath.Join(t.TempDir(), "missing-migrations")); err == nil {
		t.Fatal("expected error for nonexistent migrations directory")
	}
}

func TestNilDBAndErrorClassification(t *testing.T) {
	var nilDB *database.DB
	if _, err := nilDB.ExecContext(t.Context(), "SELECT 1"); !errors.Is(err, sql.ErrConnDone) {
		t.Fatalf("nilDB.ExecContext err=%v, want sql.ErrConnDone", err)
	}
	rows, err := nilDB.QueryContext(t.Context(), "SELECT 1")
	if rows != nil {
		defer func() { _ = rows.Close() }()
	}
	if !errors.Is(err, sql.ErrConnDone) {
		t.Fatalf("nilDB.QueryContext err=%v, want sql.ErrConnDone", err)
	}
	var v int
	if err := nilDB.QueryRowContext(t.Context(), "SELECT 1").Scan(&v); !errors.Is(err, sql.ErrConnDone) {
		t.Fatalf("nilDB.QueryRowContext err=%v, want sql.ErrConnDone", err)
	}
	if _, err := nilDB.BeginTx(t.Context(), nil); !errors.Is(err, sql.ErrConnDone) {
		t.Fatalf("nilDB.BeginTx err=%v, want sql.ErrConnDone", err)
	}

	var nilTx *database.Tx
	if _, err := nilTx.ExecContext(t.Context(), "SELECT 1"); !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("nilTx.ExecContext err=%v, want sql.ErrTxDone", err)
	}
	txRows, err := nilTx.QueryContext(t.Context(), "SELECT 1")
	if txRows != nil {
		defer func() { _ = txRows.Close() }()
	}
	if !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("nilTx.QueryContext err=%v, want sql.ErrTxDone", err)
	}
	if err := nilTx.QueryRowContext(t.Context(), "SELECT 1").Scan(&v); !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("nilTx.QueryRowContext err=%v, want sql.ErrTxDone", err)
	}
	if err := nilTx.Commit(); !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("nilTx.Commit err=%v, want sql.ErrTxDone", err)
	}
	if err := nilTx.Rollback(); !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("nilTx.Rollback err=%v, want sql.ErrTxDone", err)
	}

	if !database.IsForeignKeyViolation(stubSQLiteErr{code: 1811, msg: "constraint failed: FOREIGN KEY constraint failed (1811)"}) {
		t.Fatal("expected code 1811 FOREIGN KEY error to be classified as FK violation")
	}
	if database.IsForeignKeyViolation(stubSQLiteErr{code: 1811, msg: "constraint failed: custom trigger RAISE(ABORT) (1811)"}) {
		t.Fatal("expected unrelated code 1811 trigger error not to be classified as FK violation")
	}
}
