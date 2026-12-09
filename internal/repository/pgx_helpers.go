package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"aero-kube/internal/model"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errNilPool = errors.New("database pool is nil")

type pgxQuerier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func queryRows[T any](ctx context.Context, db pgxQuerier, sql string, scan func(pgx.Row) (T, error), args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]T, 0)
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func queryOne[T any](ctx context.Context, db pgxQuerier, sql string, scan func(pgx.Row) (T, error), notFound error, args ...any) (T, error) {
	item, err := scan(db.QueryRow(ctx, sql, args...))
	if errors.Is(err, pgx.ErrNoRows) && notFound != nil {
		return item, notFound
	}
	return item, err
}

func queryPage[T any](ctx context.Context, db pgxQuerier, cols, fromWhere, orderBy string, page, pageSize int, scan func(pgx.Row) (T, error), args ...any) (model.RBACPage[T], error) {
	res := model.RBACPage[T]{Items: []T{}, Page: page, PageSize: pageSize}
	if err := db.QueryRow(ctx, "SELECT count(*)"+fromWhere, args...).Scan(&res.Total); err != nil {
		return res, err
	}
	listSQL := fmt.Sprintf("SELECT %s%s ORDER BY %s LIMIT $%d OFFSET $%d", cols, fromWhere, orderBy, len(args)+1, len(args)+2)
	items, err := queryRows(ctx, db, listSQL, scan, append(append([]any{}, args...), pageSize, (page-1)*pageSize)...)
	if err != nil {
		return res, err
	}
	res.Items = items
	return res, nil
}

func execAffected(ctx context.Context, db pgxQuerier, sql string, notFound error, args ...any) error {
	tag, err := db.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return notFound
	}
	return nil
}

func execChanged(ctx context.Context, db pgxQuerier, sql string, args ...any) (bool, error) {
	tag, err := db.Exec(ctx, sql, args...)
	return err == nil && tag.RowsAffected() > 0, err
}

func withTx[T any](ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) (T, error)) (T, error) {
	var zero T
	tx, err := pool.Begin(ctx)
	if err != nil {
		return zero, err
	}
	defer rollbackTx(tx)
	out, err := fn(tx)
	if err != nil {
		return zero, err
	}
	if err := tx.Commit(ctx); err != nil {
		return zero, err
	}
	return out, nil
}

func rollbackTx(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

func clampPage(page, pageSize int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	} else if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

func trimNullArg(s string) any {
	if v := strings.TrimSpace(s); v != "" {
		return v
	}
	return nil
}
