package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"aero-kube/internal/database"
	"aero-kube/internal/model"
)

var errNilPool = errors.New("database pool is nil")

func queryRows[T any](ctx context.Context, db database.Querier, sqlStr string, scan func(database.Row) (T, error), args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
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

func queryOne[T any](ctx context.Context, db database.Querier, sqlStr string, scan func(database.Row) (T, error), notFound error, args ...any) (T, error) {
	item, err := scan(db.QueryRowContext(ctx, sqlStr, args...))
	if database.IsNotFound(err) && notFound != nil {
		return item, notFound
	}
	return item, err
}

func queryPage[T any](ctx context.Context, db database.Querier, cols, fromWhere, orderBy string, page, pageSize int, scan func(database.Row) (T, error), args ...any) (model.RBACPage[T], error) {
	res := model.RBACPage[T]{Items: []T{}, Page: page, PageSize: pageSize}
	if err := db.QueryRowContext(ctx, "SELECT count(*)"+fromWhere, args...).Scan(&res.Total); err != nil {
		return res, err
	}
	listSQL := fmt.Sprintf("SELECT %s%s ORDER BY %s LIMIT $%d OFFSET $%d", cols, fromWhere, orderBy, len(args)+1, len(args)+2)
	pageArgs := append(append([]any(nil), args...), pageSize, (page-1)*pageSize)
	items, err := queryRows(ctx, db, listSQL, scan, pageArgs...)
	if err != nil {
		return res, err
	}
	res.Items = items
	return res, nil
}

func execAffected(ctx context.Context, db database.Querier, sqlStr string, notFound error, args ...any) error {
	res, err := db.ExecContext(ctx, sqlStr, args...)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return notFound
	}
	return nil
}

func execChanged(ctx context.Context, db database.Querier, sqlStr string, args ...any) (bool, error) {
	res, err := db.ExecContext(ctx, sqlStr, args...)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	return err == nil && affected > 0, err
}

func withTx[T any](ctx context.Context, db *database.DB, fn func(*database.Tx) (T, error)) (T, error) {
	var zero T
	if db == nil {
		return zero, errNilPool
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return zero, err
	}
	defer func() { _ = tx.Rollback() }()
	out, err := fn(tx)
	if err != nil {
		return zero, err
	}
	if err := tx.Commit(); err != nil {
		return zero, err
	}
	return out, nil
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

func dbTime(q database.Querier, t time.Time) any {
	return database.TimeArg(q.Dialect(), t)
}

func dbNullTime(q database.Querier, t *time.Time) any {
	return database.NullTimeArg(q.Dialect(), t)
}

func inPlaceholders(startIdx, count int) string {
	parts := make([]string, count)
	for i := range count {
		parts[i] = fmt.Sprintf("$%d", startIdx+i)
	}
	return strings.Join(parts, ",")
}

func stringArgs(vals []string) []any {
	args := make([]any, len(vals))
	for i, v := range vals {
		args[i] = v
	}
	return args
}

func nullableJSONArg(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}

func jsonObjectArg(raw json.RawMessage) string {
	if s := strings.TrimSpace(string(raw)); s != "" {
		return s
	}
	return "{}"
}
