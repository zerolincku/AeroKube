package lock

import (
	"context"
	"errors"
	"time"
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
