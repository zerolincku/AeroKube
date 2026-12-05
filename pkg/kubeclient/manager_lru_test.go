package kubeclient

import (
	"testing"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
)

func TestManagerCachesRestConfigsAndWatchClient(t *testing.T) {
	validYAML := `apiVersion: v1
kind: Config
current-context: dev-ctx
clusters:
  - name: dev
    cluster:
      server: https://127.0.0.1:6443
      insecure-skip-tls-verify: true
contexts:
  - name: dev-ctx
    context:
      cluster: dev
      user: admin
users:
  - name: admin
    user:
      token: sample-bearer-token
`
	mgr := NewManagerWithOptions(10*time.Second, nil, ManagerOptions{
		IdleTTL:     time.Hour,
		MaxClusters: 4,
		SyncTimeout: time.Second,
	})
	defer mgr.Close()

	if h, err := mgr.LookupHandle("c1", 1, "", false); err != nil || h != nil {
		t.Fatalf("expected LookupHandle cache miss (nil, nil), got (%v, %v)", h, err)
	}

	h, err := mgr.GetHandle("c1", 1, []byte(validYAML), "", false)
	if err != nil {
		t.Fatalf("GetHandle failed: %v", err)
	}
	restCfg := h.RestConfig()
	if restCfg == nil || restCfg.Timeout != 30*time.Second {
		t.Fatalf("expected RestConfig Timeout=30s, got %#v", restCfg)
	}
	watchCfg := h.WatchRestConfig()
	if watchCfg == nil || watchCfg.Timeout != 0 {
		t.Fatalf("expected WatchRestConfig Timeout=0, got %#v", watchCfg)
	}
	if h.WatchClient() == nil || h.WatchClient() == h.Client() {
		t.Fatalf("expected distinct WatchClient cached on default builder")
	}

	// 验证 RestConfig() 返回独立副本，外部篡改不污染句柄缓存
	restCfg.Timeout = time.Second
	if h.RestConfig().Timeout != 30*time.Second {
		t.Fatalf("expected RestConfig copy isolation")
	}

	// LookupHandle 命中后不需 rawKubeconfig 即可直接复用句柄
	hit, err := mgr.LookupHandle("c1", 1, "", false)
	if err != nil || hit != h {
		t.Fatalf("expected LookupHandle hit same handle, got (%v, %v)", hit, err)
	}
}

func TestManagerLRUEvictionAndNoTouch(t *testing.T) {
	builder := func(_ []byte, _ string, _ bool, _ time.Duration) (kubernetes.Interface, string, error) {
		return fake.NewClientset(), "https://127.0.0.1:6443", nil
	}

	mgr := NewManagerWithOptions(5*time.Second, builder, ManagerOptions{
		IdleTTL:     time.Hour,
		MaxClusters: 2,
		SyncTimeout: time.Second,
	})
	defer mgr.Close()

	h1, err := mgr.GetHandle("c1", 1, nil, "", false)
	if err != nil {
		t.Fatalf("GetHandle c1 failed: %v", err)
	}
	time.Sleep(5 * time.Millisecond)

	h2, err := mgr.GetHandle("c2", 1, nil, "", false)
	if err != nil {
		t.Fatalf("GetHandle c2 failed: %v", err)
	}
	// Verify GetClientNoTouch does not refresh h1's lastAccess timestamp
	beforeNoTouch := h1.lastAccess()
	time.Sleep(5 * time.Millisecond)
	if _, _, err := mgr.GetClientNoTouch("c1", 1, nil, "", false); err != nil {
		t.Fatalf("GetClientNoTouch c1 failed: %v", err)
	}
	if !h1.lastAccess().Equal(beforeNoTouch) {
		t.Fatalf("expected GetClientNoTouch to preserve lastAccess, before=%v after=%v", beforeNoTouch, h1.lastAccess())
	}

	// Adding c3 should evict oldest (c1) because MaxClusters=2
	if _, err := mgr.GetHandle("c3", 1, nil, "", false); err != nil {
		t.Fatalf("GetHandle c3 failed: %v", err)
	}

	mgr.mu.RLock()
	_, hasC1 := mgr.entries["c1"]
	_, hasC2 := mgr.entries["c2"]
	_, hasC3 := mgr.entries["c3"]
	mgr.mu.RUnlock()

	if hasC1 || !hasC2 || !hasC3 {
		t.Fatalf("expected c1 evicted and c2/c3 kept; got c1=%v c2=%v c3=%v", hasC1, hasC2, hasC3)
	}
	if !h1.cache.closed {
		t.Fatalf("expected evicted cluster c1 cache to be closed")
	}
	if h2.cache.closed {
		t.Fatalf("expected active cluster c2 cache to remain open")
	}
}
