package database

import (
	"context"
	"fmt"

	"aero-kube/internal/sqlcgen"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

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
	return &PGTransactor{
		pool:    pool,
		queries: sqlcgen.New(pool),
	}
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
	txQueries := t.queries.WithTx(tx)
	if err := fn(ctx, txQueries); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction failed: %w", err)
	}
	return nil
}
