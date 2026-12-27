package lock

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

type memoryLease struct {
	owner        string
	fencingToken int64
	expiresAt    time.Time
}

// MemoryLeaseLocker 提供进程内可续期租约锁实现，适用于 SQLite 等单实例部署模式。
type MemoryLeaseLocker struct {
	owner  string
	mu     sync.Mutex
	token  int64
	leases map[string]memoryLease
}

// NewMemoryLeaseLocker 创建进程内租约锁管理器。
func NewMemoryLeaseLocker(owner string) *MemoryLeaseLocker {
	return &MemoryLeaseLocker{
		owner:  resolveDefaultOwner(owner),
		leases: make(map[string]memoryLease),
	}
}

func resolveDefaultOwner(owner string) string {
	if owner = strings.TrimSpace(owner); owner != "" {
		return owner
	}
	host, _ := os.Hostname()
	var b [8]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s:%d:%s", cmp.Or(strings.TrimSpace(host), "unknown"), os.Getpid(), hex.EncodeToString(b[:]))
}

func validateLeaseArgs(name, owner string, checkToken bool, token int64, checkTTL bool, ttl time.Duration) error {
	switch {
	case checkTTL && ttl <= 0:
		return errors.New("lock ttl must be greater than 0")
	case strings.TrimSpace(name) == "":
		return errors.New("lock name is required")
	case strings.TrimSpace(owner) == "":
		return errors.New("lock owner is required")
	case checkToken && token <= 0:
		return errors.New("lock fencing token must be greater than 0")
	}
	return nil
}

// TryLock 尝试获取进程内租约锁。
func (l *MemoryLeaseLocker) TryLock(_ context.Context, name string, ttl time.Duration) (*Lease, bool, error) {
	if l == nil {
		return nil, false, errors.New("lock owner is required")
	}
	if err := validateLeaseArgs(name, l.owner, false, 0, true, ttl); err != nil {
		return nil, false, err
	}
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if cur, ok := l.leases[name]; ok && now.Before(cur.expiresAt) {
		return nil, false, nil
	}
	l.token++
	exp := now.Add(ttl)
	l.leases[name] = memoryLease{owner: l.owner, fencingToken: l.token, expiresAt: exp}
	return &Lease{Name: name, Owner: l.owner, FencingToken: l.token, ExpiresAt: exp}, true, nil
}

// Renew 续期当前进程内租约锁。
func (l *MemoryLeaseLocker) Renew(_ context.Context, lease Lease, ttl time.Duration) (bool, error) {
	if l == nil {
		return false, errors.New("lock owner is required")
	}
	if err := validateLeaseArgs(lease.Name, lease.Owner, true, lease.FencingToken, true, ttl); err != nil {
		return false, err
	}
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	cur, ok := l.leases[lease.Name]
	if !ok || !now.Before(cur.expiresAt) || cur.owner != lease.Owner || cur.fencingToken != lease.FencingToken {
		return false, nil
	}
	cur.expiresAt = now.Add(ttl)
	l.leases[lease.Name] = cur
	return true, nil
}

// Unlock 释放当前进程内租约锁。
func (l *MemoryLeaseLocker) Unlock(_ context.Context, lease Lease) error {
	if l == nil {
		return errors.New("lock owner is required")
	}
	if err := validateLeaseArgs(lease.Name, lease.Owner, true, lease.FencingToken, false, 0); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	cur, ok := l.leases[lease.Name]
	if !ok || cur.owner != lease.Owner || cur.fencingToken != lease.FencingToken {
		return ErrLockNotHeld
	}
	delete(l.leases, lease.Name)
	return nil
}
