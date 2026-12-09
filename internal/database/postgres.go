// Package database 提供 PostgreSQL 连接、迁移和事务能力。
package database

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"aero-kube/internal/config"
	"aero-kube/internal/sqlcgen"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file" // 注册 file:// migration source。
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

func openPool(ctx context.Context, cfg config.DatabaseConfig, maxConns, minConns int32, label string) (*pgxpool.Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("parse database dsn failed: %w", err)
	}
	poolCfg.MaxConns, poolCfg.MinConns = maxConns, minConns
	poolCfg.MaxConnLifetime, poolCfg.MaxConnIdleTime = cfg.MaxConnLifetime, cfg.MaxConnIdleTime
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create %sdatabase pool failed: %w", label, err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping %sdatabase failed: %w", label, err)
	}
	return pool, nil
}

// OpenPool 创建 PostgreSQL 连接池。
func OpenPool(ctx context.Context, cfg config.DatabaseConfig) (*pgxpool.Pool, error) {
	return openPool(ctx, cfg, cfg.MaxOpenConns, cfg.MinOpenConns, "")
}

// OpenBackgroundPool 创建供后台任务（Outbox / 队列 / 缓存清理等）专用的 PostgreSQL 连接池。
func OpenBackgroundPool(ctx context.Context, cfg config.DatabaseConfig) (*pgxpool.Pool, error) {
	return openPool(ctx, cfg, cfg.BackgroundMaxOpenConns, cfg.BackgroundMinOpenConns, "background ")
}

// RunMigrations 执行数据库迁移。
func RunMigrations(migrationsDir, dsn string) error {
	if strings.TrimSpace(migrationsDir) == "" {
		return fmt.Errorf("migrations_dir is required")
	}
	if strings.TrimSpace(dsn) == "" {
		return fmt.Errorf("database dsn is required")
	}
	connCfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("parse database dsn failed: %w", err)
	}
	db := stdlib.OpenDB(*connCfg)
	defer func() { _ = db.Close() }()
	driver, err := postgres.WithInstance(db, &postgres.Config{})
	if err != nil {
		return fmt.Errorf("create migration driver failed: %w", err)
	}
	m, err := migrate.NewWithDatabaseInstance("file://"+filepath.Clean(migrationsDir), "postgres", driver)
	if err != nil {
		return fmt.Errorf("create migrate instance failed: %w", err)
	}
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("run migration failed: %w", err)
	}
	return nil
}

// Transactor 定义事务执行接口。
type Transactor interface {
	InTx(ctx context.Context, fn func(context.Context, *sqlcgen.Queries) error) error
}

// PGTransactor 使用 PostgreSQL 事务执行回调。
type PGTransactor struct {
	pool    *pgxpool.Pool
	queries *sqlcgen.Queries
}

// NewPGTransactor 创建 PostgreSQL 事务管理器。
func NewPGTransactor(pool *pgxpool.Pool) *PGTransactor {
	return &PGTransactor{pool: pool, queries: sqlcgen.New(pool)}
}

// InTx 在一个数据库事务内执行回调。
func (t *PGTransactor) InTx(ctx context.Context, fn func(context.Context, *sqlcgen.Queries) error) error {
	if t == nil || t.pool == nil {
		return fmt.Errorf("transactor pool is required")
	}
	if fn == nil {
		return nil
	}
	tx, err := t.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin transaction failed: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			panic(p)
		}
	}()
	if err := fn(ctx, t.queries.WithTx(tx)); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction failed: %w", err)
	}
	return nil
}
