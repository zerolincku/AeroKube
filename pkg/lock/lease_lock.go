package lock

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// LeaseLocker 使用数据库租约表实现可续期分布式锁。
type LeaseLocker struct {
	pool  *pgxpool.Pool
	owner string
}

// NewLeaseLocker 创建租约锁管理器。
func NewLeaseLocker(pool *pgxpool.Pool, owner string) *LeaseLocker {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		owner = defaultLeaseOwner()
	}
	return &LeaseLocker{pool: pool, owner: owner}
}

// TryLock 尝试获取租约锁。
func (l *LeaseLocker) TryLock(ctx context.Context, name string, ttl time.Duration) (*Lease, bool, error) {
	if strings.TrimSpace(name) == "" {
		return nil, false, errors.New("lock name is required")
	}
	if ttl <= 0 {
		return nil, false, errors.New("lock ttl must be greater than 0")
	}
	if l == nil || strings.TrimSpace(l.owner) == "" {
		return nil, false, errors.New("lock owner is required")
	}
	if l == nil || l.pool == nil {
		return nil, false, errors.New("lock pool is required")
	}

	const query = `
WITH next_token AS (
  SELECT nextval('app_runtime.lock_fencing_token_seq') AS token
),
upsert AS (
  INSERT INTO app_runtime.lock_leases (name, owner, fencing_token, expires_at)
  SELECT $1::text, $2::text, token, now() + ($3::bigint * interval '1 millisecond')
  FROM next_token
  ON CONFLICT (name) DO UPDATE
  SET owner = EXCLUDED.owner,
      fencing_token = EXCLUDED.fencing_token,
      expires_at = EXCLUDED.expires_at,
      updated_at = now()
  WHERE app_runtime.lock_leases.expires_at <= now()
  RETURNING name, owner, fencing_token, expires_at
)
SELECT name, owner, fencing_token, expires_at
FROM upsert`

	var leaseName, leaseOwner string
	var leaseFencingToken int64
	var leaseExpiresAt time.Time

	err := l.pool.QueryRow(ctx, query, name, l.owner, ttlMillisecondsCeil(ttl)).Scan(
		&leaseName, &leaseOwner, &leaseFencingToken, &leaseExpiresAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &Lease{
		Name:         leaseName,
		Owner:        leaseOwner,
		FencingToken: leaseFencingToken,
		ExpiresAt:    leaseExpiresAt,
	}, true, nil
}

// Renew 续期已获取的租约锁。
func (l *LeaseLocker) Renew(ctx context.Context, lease Lease, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		return false, errors.New("lock ttl must be greater than 0")
	}
	if err := validateLease(lease); err != nil {
		return false, err
	}
	if l == nil || l.pool == nil {
		return false, errors.New("lock pool is required")
	}
	const query = `
UPDATE app_runtime.lock_leases
SET expires_at = now() + ($1::bigint * interval '1 millisecond'),
    updated_at = now()
WHERE name = $2
  AND owner = $3
  AND fencing_token = $4
  AND expires_at > now()
RETURNING fencing_token`

	var renewedToken int64
	err := l.pool.QueryRow(ctx, query, ttlMillisecondsCeil(ttl), lease.Name, lease.Owner, lease.FencingToken).Scan(&renewedToken)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return renewedToken == lease.FencingToken, nil
}

// Unlock 释放租约锁。
func (l *LeaseLocker) Unlock(ctx context.Context, lease Lease) error {
	if err := validateLease(lease); err != nil {
		return err
	}
	if l == nil || l.pool == nil {
		return errors.New("lock pool is required")
	}
	const query = `
WITH deleted AS (
  DELETE FROM app_runtime.lock_leases
  WHERE name = $1
    AND owner = $2
    AND fencing_token = $3
  RETURNING 1
)
SELECT EXISTS (SELECT 1 FROM deleted)`

	var released bool
	err := l.pool.QueryRow(ctx, query, lease.Name, lease.Owner, lease.FencingToken).Scan(&released)
	if err != nil {
		return err
	}
	if !released {
		return ErrLockNotHeld
	}
	return nil
}

func validateLease(lease Lease) error {
	if strings.TrimSpace(lease.Name) == "" {
		return errors.New("lock name is required")
	}
	if strings.TrimSpace(lease.Owner) == "" {
		return errors.New("lock owner is required")
	}
	if lease.FencingToken <= 0 {
		return errors.New("lock fencing token must be greater than 0")
	}
	return nil
}

func defaultLeaseOwner() string {
	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		host = "unknown"
	}
	return fmt.Sprintf("%s:%d:%s", host, os.Getpid(), randomOwnerSuffix())
}

func randomOwnerSuffix() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func ttlMillisecondsCeil(ttl time.Duration) int64 {
	ms := ttl / time.Millisecond
	if ttl%time.Millisecond != 0 {
		ms++
	}
	if ms <= 0 {
		return 1
	}
	return int64(ms)
}
