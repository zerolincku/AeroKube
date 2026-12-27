package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"aero-kube/internal/config"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite" // 注册纯 Go sqlite 驱动。
)

// Open 按配置打开主数据库连接池（支持 sqlite 与 postgres）。
func Open(ctx context.Context, cfg config.DatabaseConfig) (*DB, error) {
	if strings.TrimSpace(cfg.DSN) == "" {
		return nil, errors.New("database dsn is required")
	}
	switch Driver(cfg.EffectiveDriver()) {
	case DriverPostgres:
		return openPostgres(ctx, cfg, int(cfg.MaxOpenConns), int(cfg.MinOpenConns), "")
	case DriverSQLite:
		return openSQLite(ctx, cfg)
	default:
		return nil, fmt.Errorf("unsupported database driver: %s", cfg.EffectiveDriver())
	}
}

// OpenBackground 打开供后台任务使用的 PostgreSQL 连接池；SQLite 模式下应直接复用主 DB。
func OpenBackground(ctx context.Context, cfg config.DatabaseConfig) (*DB, error) {
	if Driver(cfg.EffectiveDriver()) != DriverPostgres {
		return nil, errors.New("background pool is only supported for postgres; sqlite shares main db")
	}
	return openPostgres(ctx, cfg, int(cfg.BackgroundMaxOpenConns), int(cfg.BackgroundMinOpenConns), "background ")
}

func openPostgres(ctx context.Context, cfg config.DatabaseConfig, maxOpen, minIdle int, label string) (*DB, error) {
	connCfg, err := pgx.ParseConfig(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("parse database dsn failed: %w", err)
	}
	sqlDB := stdlib.OpenDB(*connCfg)
	if maxOpen > 0 {
		sqlDB.SetMaxOpenConns(maxOpen)
	}
	if minIdle >= 0 {
		sqlDB.SetMaxIdleConns(minIdle)
	}
	if cfg.MaxConnLifetime > 0 {
		sqlDB.SetConnMaxLifetime(cfg.MaxConnLifetime)
	}
	if cfg.MaxConnIdleTime > 0 {
		sqlDB.SetConnMaxIdleTime(cfg.MaxConnIdleTime)
	}
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping %sdatabase failed: %w", label, err)
	}
	return NewDB(DriverPostgres, sqlDB, sqlDB), nil
}

func openSQLite(ctx context.Context, cfg config.DatabaseConfig) (*DB, error) {
	spec, err := parseSQLiteDSN(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("parse sqlite dsn failed: %w", err)
	}
	if spec.isMemory {
		dsn := buildSQLiteDSN(spec, false)
		writeDB, err := sql.Open("sqlite", dsn)
		if err != nil {
			return nil, fmt.Errorf("open sqlite memory database failed: %w", err)
		}
		writeDB.SetMaxOpenConns(1)
		writeDB.SetMaxIdleConns(1)
		writeDB.SetConnMaxLifetime(0)
		if err := writeDB.PingContext(ctx); err != nil {
			_ = writeDB.Close()
			return nil, fmt.Errorf("ping sqlite memory database failed: %w", err)
		}
		return NewDB(DriverSQLite, writeDB, writeDB), nil
	}

	if dir := filepath.Dir(spec.fsPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("create sqlite directory %q failed: %w", dir, err)
		}
	}

	writeDSN := buildSQLiteDSN(spec, false)
	writeDB, err := sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, fmt.Errorf("open sqlite write pool failed: %w", err)
	}
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)
	writeDB.SetConnMaxLifetime(0)
	if err := writeDB.PingContext(ctx); err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("ping sqlite write pool failed: %w", err)
	}

	readDSN := buildSQLiteDSN(spec, true)
	readDB, err := sql.Open("sqlite", readDSN)
	if err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("open sqlite read pool failed: %w", err)
	}
	readMax := max(4, runtime.NumCPU()*2)
	if cfg.MaxOpenConns > 0 && int(cfg.MaxOpenConns) < readMax {
		readMax = max(1, int(cfg.MaxOpenConns))
	}
	readDB.SetMaxOpenConns(readMax)
	readDB.SetMaxIdleConns(min(readMax, 4))
	readDB.SetConnMaxLifetime(cfg.MaxConnLifetime)
	readDB.SetConnMaxIdleTime(cfg.MaxConnIdleTime)
	if err := readDB.PingContext(ctx); err != nil {
		_ = readDB.Close()
		_ = writeDB.Close()
		return nil, fmt.Errorf("ping sqlite read pool failed: %w", err)
	}
	return NewDB(DriverSQLite, writeDB, readDB), nil
}

type sqliteDSNSpec struct {
	rawPath   string
	fsPath    string
	query     url.Values
	isFileURI bool
	isMemory  bool
}

func parseSQLiteDSN(dsn string) (sqliteDSNSpec, error) {
	trimmed := strings.TrimSpace(dsn)
	lower := strings.ToLower(trimmed)
	var spec sqliteDSNSpec
	if strings.HasPrefix(lower, "sqlite://") {
		trimmed = trimmed[len("sqlite://"):]
	} else if strings.HasPrefix(lower, "file:") {
		spec.isFileURI = true
		trimmed = trimmed[len("file:"):]
	}
	rawPath, rawQuery, hasQuery := strings.Cut(trimmed, "?")
	query := url.Values{}
	if hasQuery {
		parsed, err := url.ParseQuery(rawQuery)
		if err != nil {
			return sqliteDSNSpec{}, fmt.Errorf("invalid sqlite query parameters: %w", err)
		}
		query = parsed
	}
	spec.query = query
	spec.isMemory = rawPath == ":memory:" || strings.EqualFold(query.Get("mode"), "memory")
	if rawPath == "" && !spec.isMemory {
		return sqliteDSNSpec{}, errors.New("sqlite database path is required")
	}
	if rawPath == "" {
		rawPath = ":memory:"
	}
	spec.rawPath = rawPath
	fsPath := rawPath
	if spec.isFileURI {
		if strings.HasPrefix(fsPath, "//localhost/") {
			fsPath = fsPath[len("//localhost"):]
		} else if strings.HasPrefix(fsPath, "///") {
			fsPath = fsPath[len("//"):]
		}
		if unescaped, err := url.PathUnescape(fsPath); err == nil {
			fsPath = unescaped
		}
	}
	spec.fsPath = fsPath
	return spec, nil
}

func hasPragma(q url.Values, name string) bool {
	target := strings.ToLower(name)
	for _, entry := range q["_pragma"] {
		p := strings.TrimSpace(strings.ToLower(entry))
		if p == target || strings.HasPrefix(p, target+"(") || strings.HasPrefix(p, target+"=") || strings.HasPrefix(p, target+" ") {
			return true
		}
	}
	return false
}

func filterPragmas(q url.Values, drop ...string) {
	entries := q["_pragma"]
	if len(entries) == 0 {
		return
	}
	kept := entries[:0]
	for _, entry := range entries {
		p := strings.TrimSpace(strings.ToLower(entry))
		shouldDrop := false
		for _, name := range drop {
			target := strings.ToLower(name)
			if p == target || strings.HasPrefix(p, target+"(") || strings.HasPrefix(p, target+"=") || strings.HasPrefix(p, target+" ") {
				shouldDrop = true
				break
			}
		}
		if !shouldDrop {
			kept = append(kept, entry)
		}
	}
	if len(kept) == 0 {
		q.Del("_pragma")
	} else {
		q["_pragma"] = kept
	}
}

func hasAnyQueryKey(q url.Values, keys ...string) bool {
	for _, k := range keys {
		if _, ok := q[k]; ok {
			return true
		}
	}
	return false
}

func buildSQLiteDSN(spec sqliteDSNSpec, readOnly bool) string {
	q := url.Values{}
	for k, vals := range spec.query {
		for _, v := range vals {
			q.Add(k, v)
		}
	}
	if !hasAnyQueryKey(q, "_busy_timeout", "_timeout") && !hasPragma(q, "busy_timeout") {
		q.Set("_busy_timeout", "5000")
	}
	if !hasAnyQueryKey(q, "_foreign_keys", "_fk") && !hasPragma(q, "foreign_keys") {
		q.Set("_foreign_keys", "1")
	}
	if !hasPragma(q, "temp_store") {
		q.Add("_pragma", "temp_store(MEMORY)")
	}
	if !hasPragma(q, "cache_size") {
		q.Add("_pragma", "cache_size(-16000)")
	}
	if readOnly {
		q.Del("_txlock")
		q.Del("_journal_mode")
		q.Del("_journal")
		q.Del("_synchronous")
		q.Del("_sync")
		filterPragmas(q, "journal_mode", "synchronous")
		q.Set("_query_only", "1")
	} else {
		if !spec.isMemory {
			if !hasAnyQueryKey(q, "_journal_mode", "_journal") && !hasPragma(q, "journal_mode") {
				q.Set("_journal_mode", "WAL")
			}
			if !hasAnyQueryKey(q, "_synchronous", "_sync") && !hasPragma(q, "synchronous") {
				q.Set("_synchronous", "NORMAL")
			}
		}
		if q.Get("_txlock") == "" {
			q.Set("_txlock", "immediate")
		}
	}
	prefix := ""
	if spec.isFileURI || (spec.isMemory && spec.rawPath != ":memory:") {
		prefix = "file:"
	}
	return prefix + spec.rawPath + "?" + q.Encode()
}
