package kubeclient

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestClusterCacheLazyStartWatchAndTransform(t *testing.T) {
	t.Parallel()

	replicas := int32(1)
	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "api-gateway",
			Namespace:  "prod",
			Generation: 1,
			Annotations: map[string]string{
				corev1.LastAppliedConfigAnnotation: `{"huge":"payload"}`,
				"team":                             "platform",
			},
			ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "kubectl"}},
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "api"}},
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "api", Image: "nginx:1.27"}}},
			},
		},
		Status: appsv1.DeploymentStatus{
			ObservedGeneration: 1,
			Replicas:           1,
			ReadyReplicas:      1,
			UpdatedReplicas:    1,
			AvailableReplicas:  1,
		},
	}

	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: "node-1"},
		Status: corev1.NodeStatus{
			Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
			Capacity: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse("4"),
				corev1.ResourceMemory: resource.MustParse("8Gi"),
			},
			Allocatable: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse("4"),
				corev1.ResourceMemory: resource.MustParse("8Gi"),
				corev1.ResourcePods:   resource.MustParse("110"),
			},
		},
	}

	client := fake.NewClientset(deploy, node)
	c := NewClusterCache(client, 0, 3*time.Second)
	defer c.Close()

	// 1. 懒加载校验：仅查询 Deployments 时不应启动 Pods / Nodes / Services
	items, err := c.ListWorkloads(context.Background(), WorkloadKindDeployments, "prod")
	if err != nil {
		t.Fatalf("ListWorkloads cached failed: %v", err)
	}
	if len(items) != 1 || items[0].Name != "api-gateway" || items[0].Status != "Running" {
		t.Fatalf("unexpected cached workloads: %+v", items)
	}
	started := c.StartedResources()
	if !slices.Equal(started, []CacheResource{CacheResourceDeployments}) {
		t.Fatalf("expected only deployments informer started, got %v", started)
	}

	// 2. Transform 裁剪校验：ManagedFields 与 last-applied-configuration 已被剥离，业务注解保留
	rawDeploy, err := c.factory.Apps().V1().Deployments().Lister().Deployments("prod").Get("api-gateway")
	if err != nil {
		t.Fatalf("lister get failed: %v", err)
	}
	if len(rawDeploy.ManagedFields) != 0 {
		t.Fatalf("expected ManagedFields stripped, got %d entries", len(rawDeploy.ManagedFields))
	}
	if _, exists := rawDeploy.Annotations[corev1.LastAppliedConfigAnnotation]; exists {
		t.Fatalf("expected last-applied-configuration annotation stripped")
	}
	if rawDeploy.Annotations["team"] != "platform" {
		t.Fatalf("expected non-heavy annotations preserved, got %+v", rawDeploy.Annotations)
	}

	// 3. Watch 增量更新校验：通过 Clientset 新增 Pod 后，缓存 Lister 应自动感知
	if _, err := c.ListPods(context.Background(), AllNamespaces, ""); err != nil {
		t.Fatalf("initial ListPods failed: %v", err)
	}
	newPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "api-pod-1", Namespace: "prod", Labels: map[string]string{"app": "api"}},
		Spec:       corev1.PodSpec{NodeName: "node-1", Containers: []corev1.Container{{Name: "api", Image: "nginx:1.27"}}},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning},
	}
	if _, err := client.CoreV1().Pods("prod").Create(context.Background(), newPod, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create pod failed: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	var pods []PodSummary
	for time.Now().Before(deadline) {
		pods, err = c.ListPods(context.Background(), "prod", "app=api")
		if err == nil && len(pods) == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(pods) != 1 || pods[0].Name != "api-pod-1" {
		t.Fatalf("expected watch to propagate new pod into cache, got %+v err=%v", pods, err)
	}

	// 4. ListNodes 通过缓存聚合节点与 Pod
	nodes, err := c.ListNodes(context.Background())
	if err != nil || len(nodes) != 1 || nodes[0].PodCount != 1 {
		t.Fatalf("expected cached ListNodes with podCount=1, got %+v err=%v", nodes, err)
	}

	// 5. ConfigMap Transform 裁剪校验：值被清空但 Key 保留，ListConfigMaps 准确返回
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "app-cfg", Namespace: "prod"},
		Data:       map[string]string{"app.yaml": "very-large-config-content"},
		BinaryData: map[string][]byte{"cert.der": {1, 2, 3, 4}},
	}
	if _, err := client.CoreV1().ConfigMaps("prod").Create(context.Background(), cm, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create configmap failed: %v", err)
	}
	cms, err := c.ListConfigMaps(context.Background(), "prod")
	if err != nil || len(cms) != 1 || cms[0].DataCount != 2 || !slices.Equal(cms[0].Keys, []string{"app.yaml"}) || !slices.Equal(cms[0].BinaryKeys, []string{"cert.der"}) {
		t.Fatalf("unexpected cached configmaps: %+v err=%v", cms, err)
	}
	rawCM, err := c.factory.Core().V1().ConfigMaps().Lister().ConfigMaps("prod").Get("app-cfg")
	if err != nil {
		t.Fatalf("lister get configmap failed: %v", err)
	}
	if rawCM.Data["app.yaml"] != "" || rawCM.BinaryData["cert.der"] != nil {
		t.Fatalf("expected ConfigMap values stripped in cache, got data=%q binary=%v", rawCM.Data["app.yaml"], rawCM.BinaryData["cert.der"])
	}

	// 6. EnsureSynced 遇到非法资源时不污染 entries
	beforeStarted := c.StartedResources()
	if err := c.EnsureSynced(context.Background(), CacheResourceIngresses, CacheResource("invalid-res")); err == nil {
		t.Fatalf("expected error for unsupported cache resource")
	}
	if !slices.Equal(beforeStarted, c.StartedResources()) {
		t.Fatalf("expected StartedResources unchanged on validation error, before=%v after=%v", beforeStarted, c.StartedResources())
	}
}

func TestManagerLifecycleRotationEvictionAndClose(t *testing.T) {
	t.Parallel()

	var buildCount int
	var mu sync.Mutex
	mgr := NewManagerWithOptions(5*time.Second, func(_ []byte, _ string, _ bool, _ time.Duration) (kubernetes.Interface, string, error) {
		mu.Lock()
		buildCount++
		mu.Unlock()
		return fake.NewClientset(), "https://127.0.0.1:6443", nil
	}, ManagerOptions{
		IdleTTL:     120 * time.Millisecond,
		SyncTimeout: 2 * time.Second,
	})
	defer mgr.Close()

	// 同版本并发 GetHandle 应复用到同一个句柄
	var wg sync.WaitGroup
	handles := make([]*ClusterHandle, 4)
	for i := range handles {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			h, err := mgr.GetHandle("c1", 1, []byte("cfg"), "", false)
			if err != nil {
				t.Errorf("GetHandle failed: %v", err)
				return
			}
			handles[idx] = h
		}(i)
	}
	wg.Wait()
	for i := 1; i < len(handles); i++ {
		if handles[i] != handles[0] {
			t.Fatalf("expected concurrent GetHandle calls to share same ClusterHandle")
		}
	}
	mu.Lock()
	gotBuilds := buildCount
	mu.Unlock()
	if gotBuilds != 1 {
		t.Fatalf("expected concurrent cold GetHandle deduplicated to 1 builder call, got %d", gotBuilds)
	}

	oldHandle := handles[0]
	if err := oldHandle.Cache().EnsureSynced(context.Background(), CacheResourceServices); err != nil {
		t.Fatalf("EnsureSynced failed: %v", err)
	}

	// 版本升级（如轮换凭据）应创建新句柄并关闭旧句柄的 Informer
	newHandle, err := mgr.GetHandle("c1", 2, []byte("cfg-v2"), "", false)
	if err != nil {
		t.Fatalf("GetHandle v2 failed: %v", err)
	}
	if newHandle == oldHandle {
		t.Fatalf("expected new handle on version bump")
	}
	if err := oldHandle.Cache().EnsureSynced(context.Background(), CacheResourceServices); !errors.Is(err, ErrCacheClosed) {
		t.Fatalf("expected old handle cache closed after rotation, got %v", err)
	}

	// 闲置超过 IdleTTL 后自动淘汰并关闭缓存
	time.Sleep(250 * time.Millisecond)
	if err := newHandle.Cache().EnsureSynced(context.Background(), CacheResourceServices); !errors.Is(err, ErrCacheClosed) {
		t.Fatalf("expected idle handle evicted and closed after IdleTTL, got %v", err)
	}

	// Invalidate 应立即关闭句柄
	h3, err := mgr.GetHandle("c2", 1, []byte("cfg"), "", false)
	if err != nil {
		t.Fatalf("GetHandle c2 failed: %v", err)
	}
	mgr.Invalidate("c2")
	if err := h3.Cache().EnsureSynced(context.Background(), CacheResourceConfigMaps); !errors.Is(err, ErrCacheClosed) {
		t.Fatalf("expected invalidated handle cache closed, got %v", err)
	}

	// Close 后 GetHandle 应返回 ErrManagerClosed
	mgr.Close()
	if _, err := mgr.GetHandle("c3", 1, []byte("cfg"), "", false); !errors.Is(err, ErrManagerClosed) {
		t.Fatalf("expected ErrManagerClosed after mgr.Close(), got %v", err)
	}
}

func TestClusterCacheListPodsByNodeAndNonBlockingQuotas(t *testing.T) {
	ctx := context.Background()
	var listCalls []string
	var listMu sync.Mutex

	fakeClient := fake.NewClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-a"}},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "pod-a",
				Namespace: "team-a",
				Labels:    map[string]string{"app": "web"},
			},
			Spec:   corev1.PodSpec{NodeName: "Worker-01"},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "pod-b",
				Namespace: "team-a",
				Labels:    map[string]string{"app": "api"},
			},
			Spec:   corev1.PodSpec{NodeName: "worker-02"},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
	)
	fakeClient.PrependReactor("list", "resourcequotas", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		listMu.Lock()
		listCalls = append(listCalls, "resourcequotas")
		listMu.Unlock()
		time.Sleep(800 * time.Millisecond)
		return false, nil, nil
	})

	cc := NewClusterCache(fakeClient, 0, 2*time.Second)
	defer cc.Close()

	// 验证首轮 ResourceQuota 超过 150ms 宽限期时不阻塞 ListNamespaces 主返回（远低于 800ms 延迟与 2s syncTimeout）
	start := time.Now()
	namespaces, err := cc.ListNamespaces(ctx)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("ListNamespaces failed: %v", err)
	}
	if len(namespaces) != 1 || namespaces[0].Name != "team-a" {
		t.Fatalf("unexpected namespaces: %#v", namespaces)
	}
	if elapsed > 450*time.Millisecond {
		t.Fatalf("expected ListNamespaces to return swiftly without blocking on slow ResourceQuotas, elapsed=%v", elapsed)
	}

	// 验证 ReplicaSet 支持与 Pod byNodeName 二级索引查询（大小写不敏感 + labelSelector 组合过滤）
	if err := cc.EnsureSynced(ctx, CacheResourceReplicaSets); err != nil {
		t.Fatalf("EnsureSynced ReplicaSets failed: %v", err)
	}
	pods, err := cc.ListPodsByNode(ctx, "team-a", "worker-01", "app=web")
	if err != nil {
		t.Fatalf("ListPodsByNode failed: %v", err)
	}
	if len(pods) != 1 || pods[0].Name != "pod-a" {
		t.Fatalf("expected only pod-a on worker-01 matching app=web, got %#v", pods)
	}

	none, err := cc.ListPodsByNode(ctx, "_all", "worker-01", "app=api")
	if err != nil {
		t.Fatalf("ListPodsByNode unmatched selector failed: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("expected 0 pods on worker-01 matching app=api, got %#v", none)
	}
}

func TestClusterCacheWatchForbiddenFastFail(t *testing.T) {
	ctx := context.Background()
	fakeClient := fake.NewClientset()
	fakeClient.PrependReactor("list", "pods", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "", errors.New("cluster-wide list forbidden"))
	})

	cc := NewClusterCache(fakeClient, 0, 2*time.Second)
	defer cc.Close()

	// 首次遇到 403 应在 Reflector 首次失败后快速返回，而不是死等 2s/5s SyncTimeout
	start := time.Now()
	_, err := cc.ListPods(ctx, "team-a", "")
	firstElapsed := time.Since(start)
	if !errors.Is(err, ErrCacheSyncUnavailable) {
		t.Fatalf("expected ErrCacheSyncUnavailable on 403 list, got %v", err)
	}
	if firstElapsed > 600*time.Millisecond {
		t.Fatalf("expected 403 fast-fail well below syncTimeout (2s), elapsed=%v", firstElapsed)
	}

	// 冷却期内后续请求应直接 0ms 快速回退
	secondStart := time.Now()
	_, err = cc.ListPods(ctx, "team-a", "")
	secondElapsed := time.Since(secondStart)
	if !errors.Is(err, ErrCacheSyncUnavailable) {
		t.Fatalf("expected ErrCacheSyncUnavailable during cooldown, got %v", err)
	}
	if secondElapsed > 50*time.Millisecond {
		t.Fatalf("expected cooldown hit <50ms, elapsed=%v", secondElapsed)
	}
}

func TestClusterCacheMarkStaleWriteBypassAndIsolation(t *testing.T) {
	ctx := context.Background()
	fakeClient := fake.NewClientset(
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "p1", Namespace: "team-a"}},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "p2", Namespace: "team-b"}},
	)
	cc := NewClusterCache(fakeClient, 0, 2*time.Second)
	defer cc.Close()

	if err := cc.EnsureSynced(ctx, CacheResourcePods); err != nil {
		t.Fatalf("EnsureSynced failed: %v", err)
	}

	cc.MarkStale("team-a", CacheResourcePods)

	if _, err := cc.ListPods(ctx, "team-a", ""); !errors.Is(err, ErrCacheStale) {
		t.Fatalf("expected ErrCacheStale on written namespace team-a, got %v", err)
	}
	if _, err := cc.ListPods(ctx, "_all", ""); !errors.Is(err, ErrCacheStale) {
		t.Fatalf("expected ErrCacheStale on _all after team-a write, got %v", err)
	}
	// 其他命名空间 team-b 仍正常命中本地缓存
	podsB, err := cc.ListPods(ctx, "team-b", "")
	if err != nil || len(podsB) != 1 || podsB[0].Name != "p2" {
		t.Fatalf("expected team-b to stay cached, got pods=%#v err=%v", podsB, err)
	}
}
