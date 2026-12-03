package kubeclient

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
)

func TestParseAndValidateKubeconfigSecurity(t *testing.T) {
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
	cfg, serverURL, err := ParseAndValidateKubeconfig([]byte(validYAML), "", false, 5*time.Second)
	if err != nil {
		t.Fatalf("expected valid kubeconfig, got err: %v", err)
	}
	if serverURL != "https://127.0.0.1:6443" || cfg.Host != "https://127.0.0.1:6443" {
		t.Fatalf("unexpected serverURL=%q host=%q", serverURL, cfg.Host)
	}
	if cfg.Insecure {
		t.Fatalf("expected cfg.Insecure=false when insecureSkipTLSVerify=false")
	}
	if cfg.Dial == nil {
		t.Fatalf("expected SSRF-protected Dial function to be set")
	}
	if _, dialErr := cfg.Dial(context.Background(), "tcp", "169.254.169.254:80"); !errors.Is(dialErr, ErrUnsafeKubeconfig) {
		t.Fatalf("expected metadata IP dial to be blocked with ErrUnsafeKubeconfig, got %v", dialErr)
	}
	if _, dialErr := cfg.Dial(context.Background(), "tcp", "100.100.100.200:80"); !errors.Is(dialErr, ErrUnsafeKubeconfig) {
		t.Fatalf("expected Alibaba metadata IP dial to be blocked with ErrUnsafeKubeconfig, got %v", dialErr)
	}

	// Test single-context fallback when current-context is omitted
	singleCtxYAML := `apiVersion: v1
kind: Config
clusters:
  - name: dev
    cluster:
      server: https://127.0.0.1:6443
contexts:
  - name: only-ctx
    context:
      cluster: dev
      user: admin
users:
  - name: admin
    user:
      token: sample-bearer-token
`
	if _, srv, err := ParseAndValidateKubeconfig([]byte(singleCtxYAML), "HTTP://proxy.internal:8080", false, 5*time.Second); err != nil || srv != "https://127.0.0.1:6443" {
		t.Fatalf("expected single-context fallback and uppercase HTTP proxy to succeed, got srv=%q err=%v", srv, err)
	}
	if _, _, err := ParseAndValidateKubeconfig([]byte(singleCtxYAML), "socks5://proxy.internal:1080", false, 5*time.Second); !errors.Is(err, ErrInvalidKubeconfig) {
		t.Fatalf("expected socks5 proxy_url rejected with ErrInvalidKubeconfig, got %v", err)
	}
	if _, _, err := ParseAndValidateKubeconfig([]byte(singleCtxYAML), "http://", false, 5*time.Second); !errors.Is(err, ErrInvalidKubeconfig) {
		t.Fatalf("expected empty-host proxy_url rejected with ErrInvalidKubeconfig, got %v", err)
	}

	badClusterProxyYAML := `apiVersion: v1
kind: Config
current-context: ctx
clusters:
  - name: c
    cluster:
      server: https://127.0.0.1:6443
      proxy-url: http://
contexts:
  - name: ctx
    context:
      cluster: c
      user: u
users:
  - name: u
    user:
      token: abc
`
	if _, _, err := ParseAndValidateKubeconfig([]byte(badClusterProxyYAML), "", false, 5*time.Second); !errors.Is(err, ErrUnsafeKubeconfig) {
		t.Fatalf("expected invalid cluster proxy-url rejected with ErrUnsafeKubeconfig, got %v", err)
	}

	// Test insecureSkipTLSVerify clears inline certificate-authority-data without client-go conflict
	caWithInsecureYAML := `apiVersion: v1
kind: Config
current-context: dev-ctx
clusters:
  - name: dev
    cluster:
      server: https://192.168.1.100:6443
      certificate-authority-data: LS0tLS1CRUdJTiBDRVJUSUZJQ0FURS0tLS0tCg==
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
	insecureCfg, _, err := ParseAndValidateKubeconfig([]byte(caWithInsecureYAML), "", true, 5*time.Second)
	if err != nil || !insecureCfg.Insecure || len(insecureCfg.CAData) != 0 {
		t.Fatalf("expected insecure override to clear CAData cleanly, err=%v cfg=%+v", err, insecureCfg)
	}

	unsafeExec := `apiVersion: v1
kind: Config
current-context: ctx
clusters:
  - name: c
    cluster:
      server: https://127.0.0.1:6443
contexts:
  - name: ctx
    context:
      cluster: c
      user: u
users:
  - name: u
    user:
      exec:
        apiVersion: client.authentication.k8s.io/v1beta1
        command: /bin/sh
`
	if _, _, err := ParseAndValidateKubeconfig([]byte(unsafeExec), "", false, 5*time.Second); !errors.Is(err, ErrUnsafeKubeconfig) {
		t.Fatalf("expected ErrUnsafeKubeconfig for exec plugin, got %v", err)
	}

	unsafeLocalFile := `apiVersion: v1
kind: Config
current-context: ctx
clusters:
  - name: c
    cluster:
      server: https://127.0.0.1:6443
      certificate-authority: /etc/kubernetes/pki/ca.crt
contexts:
  - name: ctx
    context:
      cluster: c
      user: u
users:
  - name: u
    user:
      token: abc
`
	if _, _, err := ParseAndValidateKubeconfig([]byte(unsafeLocalFile), "", false, 5*time.Second); !errors.Is(err, ErrUnsafeKubeconfig) {
		t.Fatalf("expected ErrUnsafeKubeconfig for local ca file, got %v", err)
	}
}

func TestInspectClusterAndNodes(t *testing.T) {
	client := fake.NewClientset(
		&corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{
				Name: "kube-system",
				UID:  types.UID("uid-cluster-001"),
			},
		},
		&corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{Name: "default"},
		},
		&corev1.Node{
			ObjectMeta: metav1.ObjectMeta{
				Name:   "node-1",
				Labels: map[string]string{"node-role.kubernetes.io/control-plane": ""},
			},
			Status: corev1.NodeStatus{
				Conditions: []corev1.NodeCondition{
					{Type: corev1.NodeReady, Status: corev1.ConditionTrue},
				},
				Addresses: []corev1.NodeAddress{
					{Type: corev1.NodeInternalIP, Address: "10.0.0.11"},
				},
				Capacity: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("8"),
					corev1.ResourceMemory: resource.MustParse("16Gi"),
					corev1.ResourcePods:   resource.MustParse("110"),
				},
				Allocatable: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("7800m"),
					corev1.ResourceMemory: resource.MustParse("15Gi"),
					corev1.ResourcePods:   resource.MustParse("110"),
				},
			},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "web-1", Namespace: "default"},
			Spec: corev1.PodSpec{
				NodeName: "node-1",
				Containers: []corev1.Container{
					{
						Name: "app",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceCPU:    resource.MustParse("500m"),
								corev1.ResourceMemory: resource.MustParse("512Mi"),
							},
						},
					},
				},
			},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
	)

	ctx := context.Background()
	snap, err := InspectCluster(ctx, client, "https://10.0.0.11:6443")
	if err != nil {
		t.Fatalf("InspectCluster failed: %v", err)
	}
	if snap.Status != "ready" || snap.ClusterUID != "uid-cluster-001" {
		t.Fatalf("unexpected snapshot status=%q uid=%q", snap.Status, snap.ClusterUID)
	}
	if snap.NodeCount != 1 || snap.NodeReadyCount != 1 || snap.CPURequestedMilli != 500 {
		t.Fatalf("unexpected capacity snapshot: %+v", snap)
	}

	nodes, err := ListNodes(ctx, client)
	if err != nil || len(nodes) != 1 {
		t.Fatalf("ListNodes failed: err=%v len=%d", err, len(nodes))
	}
	if nodes[0].InternalIP != "10.0.0.11" || nodes[0].Roles[0] != "control-plane" || nodes[0].PodCount != 1 {
		t.Fatalf("unexpected node summary: %+v", nodes[0])
	}
}

func TestNamespaceLifecycleAndProtection(t *testing.T) {
	client := fake.NewClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system"}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "default"}},
	)
	ctx := context.Background()

	if err := DeleteNamespace(ctx, client, "kube-system"); !errors.Is(err, ErrProtectedNamespace) {
		t.Fatalf("expected ErrProtectedNamespace, got %v", err)
	}

	detail, err := CreateNamespace(ctx, client, CreateNamespaceParams{
		Name:        "payments-prod",
		DisplayName: "支付生产空间",
		Description: "承载核心交易服务",
		Creator:     "admin",
		Labels:      map[string]string{"team": "fintech"},
		Quota: &QuotaConfig{
			Enabled:       true,
			CPURequest:    "2",
			CPULimit:      "4",
			MemoryRequest: "4Gi",
			MemoryLimit:   "8Gi",
			PodLimit:      50,
		},
	})
	if err != nil {
		t.Fatalf("CreateNamespace failed: %v", err)
	}
	if detail.DisplayName != "支付生产空间" || !detail.ManagedQuota.Enabled || detail.QuotaUsage.PodsHard != 50 {
		t.Fatalf("unexpected namespace detail: %+v", detail)
	}
	if !strings.Contains(detail.YAML, "kind: Namespace") {
		t.Fatalf("expected valid YAML output, got: %s", detail.YAML)
	}

	newDesc := "更新后的备注"
	updated, err := UpdateNamespaceMetadata(ctx, client, "payments-prod", UpdateNamespaceParams{
		Description: &newDesc,
		Labels:      map[string]string{"team": "core-pay"},
	})
	if err != nil {
		t.Fatalf("UpdateNamespaceMetadata failed: %v", err)
	}
	if updated.Description != "更新后的备注" || updated.Labels["team"] != "core-pay" {
		t.Fatalf("unexpected updated namespace: %+v", updated)
	}

	if err := UpsertOrDeleteManagedQuota(ctx, client, "payments-prod", QuotaConfig{Enabled: false}); err != nil {
		t.Fatalf("disable quota failed: %v", err)
	}
	afterDisable, err := GetNamespace(ctx, client, "payments-prod")
	if err != nil {
		t.Fatal(err)
	}
	if afterDisable.ManagedQuota.Enabled {
		t.Fatalf("expected managed quota disabled")
	}

	if err := DeleteNamespace(ctx, client, "payments-prod"); err != nil {
		t.Fatalf("DeleteNamespace failed: %v", err)
	}
}

func TestManagerCacheInvalidationOnVersionChange(t *testing.T) {
	calls := 0
	mgr := NewManager(5*time.Second, func(_ []byte, _ string, _ bool, _ time.Duration) (kubernetes.Interface, string, error) {
		calls++
		return fake.NewClientset(), "https://127.0.0.1:6443", nil
	})

	if _, _, err := mgr.GetClient("c1", 1, []byte("cfg"), "", false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := mgr.GetClient("c1", 1, []byte("cfg"), "", false); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected cached client reuse, got %d builder calls", calls)
	}
	if _, _, err := mgr.GetClient("c1", 2, []byte("cfg2"), "", false); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("expected version bump to rebuild client, got %d builder calls", calls)
	}
}

func TestPodResourceRequestsK8sSemantics(t *testing.T) {
	always := corev1.ContainerRestartPolicyAlways
	pod := &corev1.Pod{
		Spec: corev1.PodSpec{
			Overhead: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse("50m"),
				corev1.ResourceMemory: resource.MustParse("64Mi"),
			},
			InitContainers: []corev1.Container{
				{
					Name:          "istio-proxy",
					RestartPolicy: &always,
					Resources: corev1.ResourceRequirements{
						Requests: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("100m"),
							corev1.ResourceMemory: resource.MustParse("128Mi"),
						},
					},
				},
				{
					Name: "db-migrate",
					Resources: corev1.ResourceRequirements{
						Requests: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("800m"),
							corev1.ResourceMemory: resource.MustParse("256Mi"),
						},
					},
				},
			},
			Containers: []corev1.Container{
				{
					Name: "api",
					Resources: corev1.ResourceRequirements{
						Requests: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("400m"),
							corev1.ResourceMemory: resource.MustParse("512Mi"),
						},
					},
				},
			},
		},
	}

	// CPU: sidecar (100m) + init (800m) = 900m > regular (400m) + sidecar (100m) = 500m, plus 50m overhead = 950m
	// Memory: regular (512Mi) + sidecar (128Mi) = 640Mi > sidecar (128Mi) + init (256Mi) = 384Mi, plus 64Mi overhead = 704Mi
	cpuMilli, memBytes := podResourceRequests(pod)
	wantCPU := int64(950)
	wantMemQty := resource.MustParse("704Mi")
	wantMem := wantMemQty.Value()
	if cpuMilli != wantCPU || memBytes != wantMem {
		t.Fatalf("got cpu=%dm mem=%d, want cpu=%dm mem=%d", cpuMilli, memBytes, wantCPU, wantMem)
	}
}

func TestSummarizeMultipleResourceQuotasAccuracy(t *testing.T) {
	quotas := []corev1.ResourceQuota{
		{
			ObjectMeta: metav1.ObjectMeta{Name: ManagedQuotaName},
			Status: corev1.ResourceQuotaStatus{
				Hard: corev1.ResourceList{
					corev1.ResourceRequestsCPU: resource.MustParse("4"),
					corev1.ResourcePods:        resource.MustParse("50"),
				},
				Used: corev1.ResourceList{
					corev1.ResourceRequestsCPU: resource.MustParse("1"),
					corev1.ResourcePods:        resource.MustParse("5"),
				},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "tighter-org-quota"},
			Status: corev1.ResourceQuotaStatus{
				Hard: corev1.ResourceList{
					corev1.ResourceRequestsCPU: resource.MustParse("2"),
					corev1.ResourcePods:        resource.MustParse("100"),
				},
				Used: corev1.ResourceList{
					corev1.ResourceRequestsCPU: resource.MustParse("1"),
					corev1.ResourcePods:        resource.MustParse("5"),
				},
			},
		},
	}

	summary := summarizeQuotas(quotas)
	if !summary.Configured {
		t.Fatal("expected Configured=true")
	}
	if summary.CPURequestHardMilli != 2000 || summary.CPURequestUsedMilli != 1000 {
		t.Fatalf("unexpected CPU summary: %+v", summary)
	}
	if summary.PodsHard != 50 || summary.PodsUsed != 5 {
		t.Fatalf("unexpected Pods summary (must not double-count): %+v", summary)
	}
}

func TestManagedQuotaRangeValidation(t *testing.T) {
	client := fake.NewClientset()
	ctx := context.Background()

	_, err := CreateNamespace(ctx, client, CreateNamespaceParams{
		Name: "bad-quota",
		Quota: &QuotaConfig{
			Enabled:    true,
			CPURequest: "4",
			CPULimit:   "2",
		},
	})
	if !errors.Is(err, ErrInvalidQuotaRange) {
		t.Fatalf("expected ErrInvalidQuotaRange, got %v", err)
	}

	_, err = CreateNamespace(ctx, client, CreateNamespaceParams{
		Name: "bad-limitrange",
		Quota: &QuotaConfig{
			Enabled:           true,
			DefaultMemRequest: "1Gi",
			DefaultMemLimit:   "512Mi",
		},
	})
	if !errors.Is(err, ErrInvalidQuotaRange) {
		t.Fatalf("expected ErrInvalidQuotaRange for LimitRange, got %v", err)
	}

	_, err = CreateNamespace(ctx, client, CreateNamespaceParams{
		Name: "bad-pods",
		Quota: &QuotaConfig{
			Enabled:  true,
			PodLimit: -1,
		},
	})
	if !errors.Is(err, ErrInvalidResourceQuantity) {
		t.Fatalf("expected ErrInvalidResourceQuantity for negative pods, got %v", err)
	}
}
