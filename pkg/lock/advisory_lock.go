// Package lock 提供 PostgreSQL 分布式锁实现。
package lock

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// TxAdvisoryLocker 使用 PostgreSQL 事务级 advisory lock 实现短临界区互斥。
type TxAdvisoryLocker struct {
	tx pgx.Tx
}

// NewTxAdvisoryLocker 创建事务级 advisory lock 管理器。
func NewTxAdvisoryLocker(tx pgx.Tx) *TxAdvisoryLocker {
	return &TxAdvisoryLocker{tx: tx}
}

// TryLock 尝试获取事务级 advisory lock，锁会在事务提交或回滚时自动释放。
func (l *TxAdvisoryLocker) TryLock(ctx context.Context, key string) (bool, error) {
	if strings.TrimSpace(key) == "" {
		return false, errors.New("advisory lock key is required")
	}
	if l == nil || l.tx == nil {
		return false, errors.New("advisory lock tx is required")
	}
	var locked bool
	err := l.tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1::text, 0))", key).Scan(&locked)
	return locked, err
}
