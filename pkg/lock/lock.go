// Package lock 提供 PostgreSQL 分布式锁与进程内租约锁实现。
package lock

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

const (
	sqlTryLock = `WITH next_token AS (SELECT nextval('app_runtime.lock_fencing_token_seq') AS token), upsert AS (INSERT INTO app_runtime.lock_leases (name, owner, fencing_token, expires_at) SELECT $1::text, $2::text, token, now() + ($3::bigint * interval '1 millisecond') FROM next_token ON CONFLICT (name) DO UPDATE SET owner = EXCLUDED.owner, fencing_token = EXCLUDED.fencing_token, expires_at = EXCLUDED.expires_at, updated_at = now() WHERE app_runtime.lock_leases.expires_at <= now() RETURNING name, owner, fencing_token, expires_at) SELECT name, owner, fencing_token, expires_at FROM upsert`
	sqlRenew   = `UPDATE app_runtime.lock_leases SET expires_at = now() + ($1::bigint * interval '1 millisecond'), updated_at = now() WHERE name = $2 AND owner = $3 AND fencing_token = $4 AND expires_at > now() RETURNING fencing_token`
	sqlUnlock  = `WITH deleted AS (DELETE FROM app_runtime.lock_leases WHERE name = $1 AND owner = $2 AND fencing_token = $3 RETURNING 1) SELECT EXISTS (SELECT 1 FROM deleted)`
)

// ErrLockNotHeld 表示租约锁不存在、已过期或 fencing token 已失效。
var ErrLockNotHeld = errors.New("lock is not held")

// Lease 表示一次成功获取的租约锁。
type Lease struct {
	Name         string    `json:"name"`
	Owner        string    `json:"owner"`
	FencingToken int64     `json:"fencing_token"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// DistributedLock 定义可获取、续期和释放的分布式锁接口。
type DistributedLock interface {
	TryLock(ctx context.Context, name string, ttl time.Duration) (*Lease, bool, error)
	Renew(ctx context.Context, lease Lease, ttl time.Duration) (bool, error)
	Unlock(ctx context.Context, lease Lease) error
}

// Row 抽象单行扫描接口。
type Row interface {
	Scan(dest ...any) error
}

// RowQuerier 抽象单行查询能力（由 *sql.Tx 或测试桩实现）。
type RowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) Row
}

type sqlTxRowQuerier struct{ tx *sql.Tx }

func (a sqlTxRowQuerier) QueryRowContext(ctx context.Context, query string, args ...any) Row {
	return a.tx.QueryRowContext(ctx, query, args...)
}

// SQLTxRowQuerier 将 *sql.Tx 适配为 RowQuerier。
func SQLTxRowQuerier(tx *sql.Tx) RowQuerier {
	if tx == nil {
		return nil
	}
	return sqlTxRowQuerier{tx: tx}
}

// TxAdvisoryLocker 使用 PostgreSQL 事务级 advisory lock 实现短临界区互斥。
type TxAdvisoryLocker struct{ tx RowQuerier }

// NewTxAdvisoryLocker 创建事务级 advisory lock 管理器。
func NewTxAdvisoryLocker(tx RowQuerier) *TxAdvisoryLocker { return &TxAdvisoryLocker{tx: tx} }

// TryLock 尝试获取事务级 advisory lock，锁会在事务提交或回滚时自动释放。
func (l *TxAdvisoryLocker) TryLock(ctx context.Context, key string) (bool, error) {
	if strings.TrimSpace(key) == "" {
		return false, errors.New("advisory lock key is required")
	}
	if l == nil || l.tx == nil {
		return false, errors.New("advisory lock tx is required")
	}
	var locked bool
	err := l.tx.QueryRowContext(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1::text, 0))", key).Scan(&locked)
	return locked, err
}

// LeaseLocker 使用 PostgreSQL 租约表实现可续期分布式锁。
type LeaseLocker struct {
	db    *sql.DB
	owner string
}

// NewLeaseLocker 创建租约锁管理器。
func NewLeaseLocker(db *sql.DB, owner string) *LeaseLocker {
	return &LeaseLocker{db: db, owner: resolveDefaultOwner(owner)}
}

func (l *LeaseLocker) validate(name, owner string, checkToken bool, token int64, checkTTL bool, ttl time.Duration) error {
	if err := validateLeaseArgs(name, owner, checkToken, token, checkTTL, ttl); err != nil {
		return err
	}
	if l == nil || l.db == nil {
		return errors.New("lock pool is required")
	}
	return nil
}

func scanOptional(row *sql.Row, dest ...any) (bool, error) {
	if err := row.Scan(dest...); errors.Is(err, sql.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, nil
}

// TryLock 尝试获取租约锁。
func (l *LeaseLocker) TryLock(ctx context.Context, name string, ttl time.Duration) (*Lease, bool, error) {
	if l == nil {
		return nil, false, errors.New("lock owner is required")
	}
	if err := l.validate(name, l.owner, false, 0, true, ttl); err != nil {
		return nil, false, err
	}
	var lease Lease
	ok, err := scanOptional(l.db.QueryRowContext(ctx, sqlTryLock, name, l.owner, ttlMillisecondsCeil(ttl)), &lease.Name, &lease.Owner, &lease.FencingToken, &lease.ExpiresAt)
	if !ok || err != nil {
		return nil, false, err
	}
	return &lease, true, nil
}

// Renew 续期已获取的租约锁。
func (l *LeaseLocker) Renew(ctx context.Context, lease Lease, ttl time.Duration) (bool, error) {
	if err := l.validate(lease.Name, lease.Owner, true, lease.FencingToken, true, ttl); err != nil {
		return false, err
	}
	var token int64
	ok, err := scanOptional(l.db.QueryRowContext(ctx, sqlRenew, ttlMillisecondsCeil(ttl), lease.Name, lease.Owner, lease.FencingToken), &token)
	return ok && token == lease.FencingToken, err
}

// Unlock 释放租约锁。
func (l *LeaseLocker) Unlock(ctx context.Context, lease Lease) error {
	if err := l.validate(lease.Name, lease.Owner, true, lease.FencingToken, false, 0); err != nil {
		return err
	}
	var released bool
	if err := l.db.QueryRowContext(ctx, sqlUnlock, lease.Name, lease.Owner, lease.FencingToken).Scan(&released); err != nil {
		return err
	}
	if !released {
		return ErrLockNotHeld
	}
	return nil
}

func ttlMillisecondsCeil(d time.Duration) int64 {
	return max(int64((max(d, 0)+time.Millisecond-1)/time.Millisecond), 1)
}
