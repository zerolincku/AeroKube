package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/pkg/kubeclient"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

type memoryClusterStore struct {
	items map[string]model.Cluster
}

func newMemoryClusterStore() *memoryClusterStore {
	return &memoryClusterStore{items: make(map[string]model.Cluster)}
}

func (m *memoryClusterStore) GetByID(_ context.Context, id string) (model.Cluster, error) {
	c, ok := m.items[id]
	if !ok {
		return model.Cluster{}, repository.ErrClusterNotFound
	}
	return c, nil
}

func (m *memoryClusterStore) GetByUID(_ context.Context, uid string) (model.Cluster, error) {
	for _, c := range m.items {
		if c.ClusterUID == uid && uid != "" {
			return c, nil
		}
	}
	return model.Cluster{}, repository.ErrClusterNotFound
}

func (m *memoryClusterStore) List(_ context.Context, _ model.ClusterQuery) (model.ClusterListResult, error) {
	var res model.ClusterListResult
	res.Page = 1
	res.PageSize = 20
	for _, c := range m.items {
		res.Items = append(res.Items, c)
		res.Total++
		res.Summary.TotalClusters++
	}
	return res, nil
}

func (m *memoryClusterStore) ListEnabled(_ context.Context) ([]model.Cluster, error) {
	var out []model.Cluster
	for _, c := range m.items {
		if c.Enabled {
			out = append(out, c)
		}
	}
	return out, nil
}

func (m *memoryClusterStore) Create(_ context.Context, c model.Cluster, _ map[string]any) (model.Cluster, error) {
	c.ID = "11111111-1111-1111-1111-111111111111"
	c.Version = 1
	c.CreatedAt = time.Now()
	c.UpdatedAt = c.CreatedAt
	m.items[c.ID] = c
	return c, nil
}

func (m *memoryClusterStore) UpdateMetadata(_ context.Context, updated model.Cluster, expectedVersion int64, _ map[string]any) (model.Cluster, error) {
	cur, ok := m.items[updated.ID]
	if !ok {
		return model.Cluster{}, repository.ErrClusterNotFound
	}
	if cur.Version != expectedVersion {
		return model.Cluster{}, repository.ErrClusterConflict
	}
	updated.Version = expectedVersion + 1
	m.items[updated.ID] = updated
	return updated, nil
}

func (m *memoryClusterStore) UpdateCredential(_ context.Context, updated model.Cluster, expectedVersion int64, _ map[string]any) (model.Cluster, error) {
	return m.UpdateMetadata(context.Background(), updated, expectedVersion, nil)
}

func (m *memoryClusterStore) UpdateSnapshot(_ context.Context, snap model.Cluster) (model.Cluster, error) {
	cur, ok := m.items[snap.ID]
	if !ok {
		return model.Cluster{}, repository.ErrClusterNotFound
	}
	snap.Version = cur.Version
	m.items[snap.ID] = snap
	return snap, nil
}

func (m *memoryClusterStore) SoftDelete(_ context.Context, id string, expectedVersion int64, _ map[string]any) error {
	cur, ok := m.items[id]
	if !ok {
		return repository.ErrClusterNotFound
	}
	if cur.Version != expectedVersion {
		return repository.ErrClusterConflict
	}
	delete(m.items, id)
	return nil
}

func (m *memoryClusterStore) RecordAudit(_ context.Context, _ string, _ string, _ map[string]any) error {
	return nil
}

func TestClusterAndNamespaceServiceFlow(t *testing.T) {
	fakeK8s := fake.NewClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: types.UID("uid-test-999")}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "default"}},
		&corev1.Node{
			ObjectMeta: metav1.ObjectMeta{Name: "node-a"},
			Status: corev1.NodeStatus{
				Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
				Capacity: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("4"),
					corev1.ResourceMemory: resource.MustParse("8Gi"),
				},
				Allocatable: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("3900m"),
					corev1.ResourceMemory: resource.MustParse("7Gi"),
				},
			},
		},
	)

	mgr := kubeclient.NewManager(5*time.Second, func(raw []byte, proxy string, insecure bool, timeout time.Duration) (kubernetes.Interface, string, error) {
		_, serverURL, err := kubeclient.ParseAndValidateKubeconfig(raw, proxy, insecure, timeout)
		if err != nil {
			return nil, "", err
		}
		return fakeK8s, serverURL, nil
	})

	store := newMemoryClusterStore()
	svc, err := NewClusterService(store, ClusterOptions{
		EncryptionKey: "unit-test-secret-key",
		ClientManager: mgr,
	})
	if err != nil {
		t.Fatal(err)
	}

	validKubeconfig := `apiVersion: v1
kind: Config
current-context: local
clusters:
  - name: local
    cluster:
      server: https://10.20.30.40:6443
      insecure-skip-tls-verify: true
contexts:
  - name: local
    context:
      cluster: local
      user: admin
users:
  - name: admin
    user:
      token: valid-token
`
	ctx := model.WithUser(context.Background(), model.UserContext{
		UserID:   "22222222-2222-2222-2222-222222222222",
		Username: "admin",
	})

	// 1. Test connection
	testRes, err := svc.TestConnection(ctx, model.ClusterTestConnectionInput{Kubeconfig: validKubeconfig})
	if err != nil || !testRes.Reachable || testRes.NodeCount != 1 {
		t.Fatalf("TestConnection failed: err=%v res=%+v", err, testRes)
	}

	// 2. Import cluster
	created, err := svc.Create(ctx, model.ClusterCreateInput{
		Code:        "prod-hz-01",
		Name:        "华东生产集群",
		Environment: "prod",
		Region:      "cn-hangzhou",
		Kubeconfig:  validKubeconfig,
	})
	if err != nil {
		t.Fatalf("Create cluster failed: %v", err)
	}
	if created.Status != "ready" || created.ClusterUID != "uid-test-999" {
		t.Fatalf("unexpected created cluster: %+v", created)
	}

	// 3. Duplicate cluster UID detection
	if _, err := svc.Create(ctx, model.ClusterCreateInput{
		Code:        "prod-hz-02",
		Name:        "重复集群",
		Environment: "prod",
		Kubeconfig:  validKubeconfig,
	}); err == nil {
		t.Fatalf("expected duplicate cluster_uid import to be rejected")
	}

	// 4. Create & query native namespace with quota
	nsDetail, err := svc.CreateNamespace(ctx, created.ID, model.NamespaceCreateInput{
		Name:        "order-center",
		DisplayName: "订单中心",
		Description: "核心订单微服务",
		Labels:      map[string]string{"env": "prod"},
		Quota: &model.NamespaceQuotaConfig{
			Enabled:       true,
			CPURequest:    "1",
			CPULimit:      "2",
			MemoryRequest: "2Gi",
			MemoryLimit:   "4Gi",
			PodLimit:      30,
		},
	})
	if err != nil {
		t.Fatalf("CreateNamespace failed: %v", err)
	}
	if nsDetail.DisplayName != "订单中心" || !nsDetail.ManagedQuota.Enabled {
		t.Fatalf("unexpected namespace detail: %+v", nsDetail)
	}

	nsPage, err := svc.ListNamespaces(ctx, created.ID, model.NamespaceQuery{HideSystem: true})
	if err != nil || nsPage.Total != 1 || nsPage.Items[0].Name != "order-center" {
		t.Fatalf("ListNamespaces HideSystem failed: err=%v page=%+v", err, nsPage)
	}

	// 5. Protected namespace deletion must fail
	if err := svc.DeleteNamespace(ctx, created.ID, "kube-system"); err == nil {
		t.Fatalf("expected kube-system deletion to fail")
	}

	// 6. Disable cluster blocks namespace access
	disableFlag := false
	patched, err := svc.Patch(ctx, created.ID, model.ClusterPatchInput{
		Enabled: &disableFlag,
		Version: created.Version,
	})
	if err != nil || patched.Status != "disabled" {
		t.Fatalf("Patch disable failed: err=%v patched=%+v", err, patched)
	}
	if _, err := svc.ListNodes(ctx, created.ID); err == nil {
		t.Fatalf("expected disabled cluster to block ListNodes")
	}
}

func TestClusterServiceWriteBypassAndRestrictedWatchFallback(t *testing.T) {
	replicas := int32(1)
	fakeK8s := fake.NewClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: types.UID("uid-stale-test")}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-a"}},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "team-a"},
			Spec:       appsv1.DeploymentSpec{Replicas: &replicas},
			Status:     appsv1.DeploymentStatus{ReadyReplicas: 1},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "pod-1", Namespace: "team-a"},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
		},
	)

	// 导入完成后开启模拟受限凭证：全集群 list pods 报 403，命名空间 team-a list pods 正常
	var forbidClusterPods atomic.Bool
	fakeK8s.PrependReactor("list", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if forbidClusterPods.Load() && action.GetNamespace() == "" {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "", errors.New("cluster pods list forbidden"))
		}
		return false, nil, nil
	})
	// 使用静默 Watch 模拟 Watch 异步延迟（不主动推送 Update 事件，验证写入后立刻读不回闪旧副本数）
	silentWatch := watch.NewFake()
	t.Cleanup(silentWatch.Stop)
	fakeK8s.PrependWatchReactor("deployments", func(_ k8stesting.Action) (bool, watch.Interface, error) {
		return true, silentWatch, nil
	})

	mgr := kubeclient.NewManagerWithOptions(5*time.Second, func(raw []byte, proxy string, insecure bool, timeout time.Duration) (kubernetes.Interface, string, error) {
		_, serverURL, err := kubeclient.ParseAndValidateKubeconfig(raw, proxy, insecure, timeout)
		if err != nil {
			return nil, "", err
		}
		return fakeK8s, serverURL, nil
	}, kubeclient.ManagerOptions{
		IdleTTL:     time.Hour,
		MaxClusters: 4,
		SyncTimeout: 2 * time.Second,
	})
	defer mgr.Close()

	store := newMemoryClusterStore()
	svc, err := NewClusterService(store, ClusterOptions{
		EncryptionKey: "unit-test-secret-key",
		ClientManager: mgr,
	})
	if err != nil {
		t.Fatal(err)
	}

	validKubeconfig := `apiVersion: v1
kind: Config
current-context: local
clusters:
  - name: local
    cluster:
      server: https://10.20.30.40:6443
      insecure-skip-tls-verify: true
contexts:
  - name: local
    context:
      cluster: local
      user: admin
users:
  - name: admin
    user:
      token: valid-token
`
	ctx := model.WithUser(context.Background(), model.UserContext{
		UserID:   "22222222-2222-2222-2222-222222222222",
		Username: "admin",
		Role:     "superadmin",
	})
	created, err := svc.Create(ctx, model.ClusterCreateInput{
		Code:        "restricted-01",
		Name:        "受限凭证集群",
		Environment: "prod",
		Kubeconfig:  validKubeconfig,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	// 1. 预热 deployments Informer 缓存（DesiredReplicas = 1, Paused = false）
	page1, err := svc.ListWorkloads(ctx, created.ID, "team-a", "deployments", model.ResourceListQuery{})
	if err != nil || len(page1.Items) != 1 || page1.Items[0].DesiredReplicas != 1 || page1.Items[0].Paused {
		t.Fatalf("initial ListWorkloads failed: err=%v page=%+v", err, page1)
	}

	// 2. 暂停 Deployment；即使 Watch 尚未推送更新，立即 ListWorkloads 必须绕过写后陈旧缓存看到 Paused = true
	if _, err := svc.SetWorkloadSuspended(ctx, created.ID, "team-a", "deployments", "web", model.WorkloadSuspendInput{Suspended: true}); err != nil {
		t.Fatalf("SetWorkloadSuspended failed: %v", err)
	}
	page2, err := svc.ListWorkloads(ctx, created.ID, "team-a", "deployments", model.ResourceListQuery{})
	if err != nil || len(page2.Items) != 1 || !page2.Items[0].Paused {
		t.Fatalf("expected ListWorkloads after SetWorkloadSuspended to reflect Paused=true immediately, got err=%v page=%+v", err, page2)
	}

	// 3. 受限凭证下 ListPods("team-a") 应在 Watch 403 后快速回落命名空间直连，不得死等 2s SyncTimeout
	forbidClusterPods.Store(true)
	start := time.Now()
	podsPage, err := svc.ListPods(ctx, created.ID, "team-a", model.PodQuery{})
	elapsed := time.Since(start)
	if err != nil || len(podsPage.Items) != 1 || podsPage.Items[0].Name != "pod-1" {
		t.Fatalf("expected restricted ListPods to succeed via fallback, got err=%v page=%+v", err, podsPage)
	}
	if elapsed > 600*time.Millisecond {
		t.Fatalf("expected 403 fallback <600ms instead of SyncTimeout wait, elapsed=%v", elapsed)
	}
}
