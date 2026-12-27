package database

import (
	"context"
	"database/sql"
	"strings"
)

// Row 抽象单行扫描接口。
type Row interface {
	Scan(dest ...any) error
}

// Querier 抽象统一的数据查询执行接口（由 *DB 与 *Tx 实现）。
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) Row
	Dialect() Dialect
}

// DB 封装统一的 SQLite / PostgreSQL 连接池，并在 SQLite 文件模式下自动进行读写分池。
type DB struct {
	driver  Driver
	dialect Dialect
	writeDB *sql.DB
	readDB  *sql.DB
	shared  bool
}

// NewDB 基于已打开的读写 *sql.DB 构建统一 DB 实例（测试与扩展可用）。
func NewDB(driver Driver, writeDB, readDB *sql.DB) *DB {
	shared := false
	if readDB == nil || readDB == writeDB {
		readDB = writeDB
		shared = true
	}
	return &DB{
		driver:  driver,
		dialect: NewDialect(driver),
		writeDB: writeDB,
		readDB:  readDB,
		shared:  shared,
	}
}

// Driver 返回当前数据库驱动类型。
func (db *DB) Driver() Driver {
	if db == nil {
		return ""
	}
	return db.driver
}

// Dialect 返回当前数据库方言。
func (db *DB) Dialect() Dialect {
	if db == nil {
		return NewDialect(DriverSQLite)
	}
	return db.dialect
}

// SQLDB 返回主写连接池（供迁移、PostgreSQL 缓存及租约锁复用）。
func (db *DB) SQLDB() *sql.DB {
	if db == nil {
		return nil
	}
	return db.writeDB
}

// Ping 探活数据库连接池。
func (db *DB) Ping(ctx context.Context) error {
	if db == nil || db.writeDB == nil {
		return sql.ErrConnDone
	}
	if err := db.writeDB.PingContext(ctx); err != nil {
		return err
	}
	if !db.shared && db.readDB != nil {
		return db.readDB.PingContext(ctx)
	}
	return nil
}

// Close 关闭底层数据库连接池。
func (db *DB) Close() error {
	if db == nil {
		return nil
	}
	var firstErr error
	if !db.shared && db.readDB != nil {
		if err := db.readDB.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if db.writeDB != nil {
		if err := db.writeDB.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// PoolStats 实现 metrics.PoolStatsReporter 接口，汇总连接池状态。
func (db *DB) PoolStats() (acquired, idle, total, maxConns int32) {
	if db == nil || db.writeDB == nil {
		return 0, 0, 0, 0
	}
	ws := db.writeDB.Stats()
	acquired = int32(ws.InUse)
	idle = int32(ws.Idle)
	total = int32(ws.OpenConnections)
	maxConns = int32(ws.MaxOpenConnections)
	if !db.shared && db.readDB != nil {
		rs := db.readDB.Stats()
		acquired += int32(rs.InUse)
		idle += int32(rs.Idle)
		total += int32(rs.OpenConnections)
		maxConns += int32(rs.MaxOpenConnections)
	}
	return acquired, idle, total, maxConns
}

type errRow struct{ err error }

func (r errRow) Scan(...any) error { return r.err }

// ExecContext 始终在主写连接池上执行写操作。
func (db *DB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if db == nil || db.writeDB == nil {
		return nil, sql.ErrConnDone
	}
	return db.writeDB.ExecContext(ctx, query, args...)
}

// QueryContext 在 SQLite 文件模式下将纯 SELECT 路由到读连接池，其余语句（含 RETURNING）走写连接池。
func (db *DB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if db == nil || db.writeDB == nil {
		return nil, sql.ErrConnDone
	}
	if db.shouldRead(query) {
		return db.readDB.QueryContext(ctx, query, args...)
	}
	return db.writeDB.QueryContext(ctx, query, args...)
}

// QueryRowContext 在 SQLite 文件模式下将纯 SELECT 路由到读连接池，其余语句（含 RETURNING）走写连接池。
func (db *DB) QueryRowContext(ctx context.Context, query string, args ...any) Row {
	if db == nil || db.writeDB == nil {
		return errRow{err: sql.ErrConnDone}
	}
	if db.shouldRead(query) {
		return db.readDB.QueryRowContext(ctx, query, args...)
	}
	return db.writeDB.QueryRowContext(ctx, query, args...)
}

// BeginTx 在主写连接池上开启事务。
func (db *DB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*Tx, error) {
	if db == nil || db.writeDB == nil {
		return nil, sql.ErrConnDone
	}
	tx, err := db.writeDB.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &Tx{tx: tx, dialect: db.dialect}, nil
}

func (db *DB) shouldRead(query string) bool {
	return !db.shared && db.readDB != nil && isReadOnlySelect(query)
}

func isReadOnlySelect(query string) bool {
	rest := skipLeadingCommentsAndSpace(query)
	if len(rest) < 6 {
		return false
	}
	if !strings.EqualFold(rest[:6], "SELECT") {
		return false
	}
	if len(rest) > 6 {
		next := rest[6]
		if next != ' ' && next != '\t' && next != '\n' && next != '\r' && next != '(' && next != '*' {
			return false
		}
	}
	return !strings.Contains(strings.ToUpper(rest), "FOR UPDATE")
}

func skipLeadingCommentsAndSpace(s string) string {
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		switch {
		case strings.HasPrefix(s, "--"):
			if idx := strings.IndexByte(s, '\n'); idx >= 0 {
				s = s[idx+1:]
				continue
			}
			return ""
		case strings.HasPrefix(s, "/*"):
			if idx := strings.Index(s[2:], "*/"); idx >= 0 {
				s = s[idx+4:]
				continue
			}
			return ""
		default:
			return s
		}
	}
}

// Tx 封装 *sql.Tx 并附带方言信息。
type Tx struct {
	tx      *sql.Tx
	dialect Dialect
}

// Dialect 返回当前事务所属的数据库方言。
func (t *Tx) Dialect() Dialect { return t.dialect }

// ExecContext 在事务中执行语句。
func (t *Tx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if t == nil || t.tx == nil {
		return nil, sql.ErrTxDone
	}
	return t.tx.ExecContext(ctx, query, args...)
}

// QueryContext 在事务中执行查询。
func (t *Tx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if t == nil || t.tx == nil {
		return nil, sql.ErrTxDone
	}
	return t.tx.QueryContext(ctx, query, args...)
}

// QueryRowContext 在事务中执行单行查询。
func (t *Tx) QueryRowContext(ctx context.Context, query string, args ...any) Row {
	if t == nil || t.tx == nil {
		return errRow{err: sql.ErrTxDone}
	}
	return t.tx.QueryRowContext(ctx, query, args...)
}

// Commit 提交事务。
func (t *Tx) Commit() error {
	if t == nil || t.tx == nil {
		return sql.ErrTxDone
	}
	return t.tx.Commit()
}

// Rollback 回滚事务。
func (t *Tx) Rollback() error {
	if t == nil || t.tx == nil {
		return sql.ErrTxDone
	}
	return t.tx.Rollback()
}
