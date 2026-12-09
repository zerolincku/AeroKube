package service

import (
	"context"
	"encoding/base64"
	"testing"
	"time"

	"aero-kube/internal/model"
	"aero-kube/pkg/kubeclient"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestMatchesPodStatusFilter(t *testing.T) {
	cases := []struct {
		name   string
		item   model.PodItem
		filter string
		want   bool
	}{
		{
			name:   "empty filter matches any pod",
			item:   model.PodItem{Status: "Completed", Phase: "Succeeded"},
			filter: "",
			want:   true,
		},
		{
			name:   "running matches running pod",
			item:   model.PodItem{Status: "Running", Phase: "Running"},
			filter: "running",
			want:   true,
		},
		{
			name:   "running excludes crashloopbackoff even with Running phase",
			item:   model.PodItem{Status: "CrashLoopBackOff", Phase: "Running"},
			filter: "running",
			want:   false,
		},
		{
			name:   "succeeded matches Completed job pod",
			item:   model.PodItem{Status: "Completed", Phase: "Succeeded"},
			filter: "succeeded",
			want:   true,
		},
		{
			name:   "completed matches Succeeded phase pod",
			item:   model.PodItem{Status: "Succeeded", Phase: "Succeeded"},
			filter: "completed",
			want:   true,
		},
		{
			name:   "pending matches ContainerCreating pod",
			item:   model.PodItem{Status: "ContainerCreating", Phase: "Pending"},
			filter: "pending",
			want:   true,
		},
		{
			name:   "pending matches Init container pod",
			item:   model.PodItem{Status: "Init:0/1", Phase: "Pending"},
			filter: "pending",
			want:   true,
		},
		{
			name:   "failed matches Failed phase and OOMKilled",
			item:   model.PodItem{Status: "OOMKilled", Phase: "Failed"},
			filter: "failed",
			want:   true,
		},
		{
			name:   "failed matches ExitCode status",
			item:   model.PodItem{Status: "ExitCode:137", Phase: "Running"},
			filter: "failed",
			want:   true,
		},
		{
			name:   "imagepullbackoff matches ErrImagePull and Init:ImagePullBackOff",
			item:   model.PodItem{Status: "ErrImagePull", Phase: "Pending"},
			filter: "imagepullbackoff",
			want:   true,
		},
		{
			name:   "crashloopbackoff matches Init:CrashLoopBackOff",
			item:   model.PodItem{Status: "Init:CrashLoopBackOff", Phase: "Pending"},
			filter: "crashloopbackoff",
			want:   true,
		},
		{
			name:   "terminating pod only matches terminating filter",
			item:   model.PodItem{Status: "Terminating", Phase: "Succeeded"},
			filter: "succeeded",
			want:   false,
		},
		{
			name:   "terminating pod matches terminating filter",
			item:   model.PodItem{Status: "Terminating", Phase: "Running"},
			filter: "terminating",
			want:   true,
		},
		{
			name:   "notready filter matches NotReady pod with Running phase",
			item:   model.PodItem{Status: "NotReady", Phase: "Running"},
			filter: "notready",
			want:   true,
		},
		{
			name:   "running filter excludes NotReady pod even with Running phase",
			item:   model.PodItem{Status: "NotReady", Phase: "Running"},
			filter: "running",
			want:   false,
		},
		{
			name:   "notready filter excludes healthy Running pod",
			item:   model.PodItem{Status: "Running", Phase: "Running"},
			filter: "notready",
			want:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchesPodStatusFilter(tc.item, tc.filter); got != tc.want {
				t.Fatalf("matchesPodStatusFilter(%+v, %q) = %v, want %v", tc.item, tc.filter, got, tc.want)
			}
		})
	}
}

func TestRequiredApplyPermission_ExtendedResources(t *testing.T) {
	cases := []struct {
		gvk           schema.GroupVersionKind
		clusterScoped bool
		want          string
	}{
		{schema.GroupVersionKind{Group: "networking.k8s.io", Version: "v1", Kind: "IngressClass"}, true, "resources.write"},
		{schema.GroupVersionKind{Group: "snapshot.storage.k8s.io", Version: "v1", Kind: "VolumeSnapshotClass"}, true, "resources.write"},
		{schema.GroupVersionKind{Group: "storage.k8s.io", Version: "v1", Kind: "CSIDriver"}, true, "resources.write"},
		{schema.GroupVersionKind{Group: "gateway.networking.k8s.io", Version: "v1", Kind: "GatewayClass"}, true, "resources.write"},
		{schema.GroupVersionKind{Group: "", Version: "v1", Kind: "PersistentVolume"}, true, "clusters.write"},
		{schema.GroupVersionKind{Group: "scheduling.k8s.io", Version: "v1", Kind: "PriorityClass"}, true, "clusters.write"},
		{schema.GroupVersionKind{Group: "node.k8s.io", Version: "v1", Kind: "RuntimeClass"}, true, "clusters.write"},
		{schema.GroupVersionKind{Group: "coordination.k8s.io", Version: "v1", Kind: "Lease"}, false, "clusters.write"},
		{schema.GroupVersionKind{Group: "admissionregistration.k8s.io", Version: "v1", Kind: "MutatingWebhookConfiguration"}, true, "clusters.write"},
		{schema.GroupVersionKind{Group: "admissionregistration.k8s.io", Version: "v1", Kind: "ValidatingWebhookConfiguration"}, true, "clusters.write"},
		{schema.GroupVersionKind{Group: "", Version: "v1", Kind: "ServiceAccount"}, false, "clusters.write"},
		{schema.GroupVersionKind{Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "ClusterRole"}, true, "clusters.write"},
		{schema.GroupVersionKind{Group: "autoscaling", Version: "v2", Kind: "HorizontalPodAutoscaler"}, false, "workloads.write"},
		{schema.GroupVersionKind{Group: "policy", Version: "v1", Kind: "PodDisruptionBudget"}, false, "workloads.write"},
		{schema.GroupVersionKind{Group: "networking.k8s.io", Version: "v1", Kind: "NetworkPolicy"}, false, "resources.write"},
		{schema.GroupVersionKind{Group: "snapshot.storage.k8s.io", Version: "v1", Kind: "VolumeSnapshot"}, false, "resources.write"},
		{schema.GroupVersionKind{Group: "gateway.networking.k8s.io", Version: "v1alpha2", Kind: "GRPCRoute"}, false, "resources.write"},
	}

	for _, tc := range cases {
		if got := requiredApplyPermission(tc.gvk, tc.clusterScoped); got != tc.want {
			t.Fatalf("requiredApplyPermission(%v, clusterScoped=%v) = %q, want %q", tc.gvk, tc.clusterScoped, got, tc.want)
		}
	}
}

func TestClusterService_GetNamespaceExtended_DryRunAndConfigMapBinary(t *testing.T) {
	var dryRunSaw []string
	var auditActions []string
	cs := fake.NewClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: "uid-ks"}},
		&corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{
				Name:   "app-ns",
				Labels: map[string]string{"pod-security.kubernetes.io/enforce": "restricted"},
			},
			Spec: corev1.NamespaceSpec{Finalizers: []corev1.FinalizerName{corev1.FinalizerKubernetes}},
		},
		&corev1.ResourceQuota{
			ObjectMeta: metav1.ObjectMeta{Name: "custom-quota", Namespace: "app-ns"},
			Spec: corev1.ResourceQuotaSpec{
				Scopes: []corev1.ResourceQuotaScope{corev1.ResourceQuotaScopeNotTerminating},
				Hard: corev1.ResourceList{
					corev1.ResourceRequestsStorage: resource.MustParse("20Gi"),
					corev1.ResourceConfigMaps:      resource.MustParse("10"),
				},
			},
		},
		&corev1.LimitRange{
			ObjectMeta: metav1.ObjectMeta{Name: "custom-limits", Namespace: "app-ns"},
			Spec: corev1.LimitRangeSpec{
				Limits: []corev1.LimitRangeItem{{
					Type:           corev1.LimitTypeContainer,
					DefaultRequest: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m")},
					Default:        corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m")},
				}},
			},
		},
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "app-ns", ResourceVersion: "1"},
			Spec: corev1.ServiceSpec{
				Type:      corev1.ServiceTypeClusterIP,
				ClusterIP: "10.96.0.10",
				Ports:     []corev1.ServicePort{{Name: "http", Port: 80}},
			},
		},
		&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: "cfg", Namespace: "app-ns"},
			Data:       map[string]string{"APP_ENV": "prod"},
			BinaryData: map[string][]byte{"cert.der": {0x01, 0x02, 0x03}},
		},
	)
	cs.PrependReactor("update", "services", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if ua, ok := action.(k8stesting.UpdateActionImpl); ok {
			dryRunSaw = append(dryRunSaw, ua.UpdateOptions.DryRun...)
		}
		return false, nil, nil
	})

	store := newDiagMemoryStore()
	origRecord := store.memoryClusterStore
	_ = origRecord
	recStore := &auditCapturingStore{diagMemoryStore: store, onAudit: func(action string) {
		auditActions = append(auditActions, action)
	}}
	mgr := kubeclient.NewManager(5*time.Second, func(_ []byte, _ string, _ bool, _ time.Duration) (kubernetes.Interface, string, error) {
		return cs, "https://127.0.0.1:6443", nil
	})
	svc, err := NewClusterService(recStore, ClusterOptions{EncryptionKey: "test-key", ClientManager: mgr})
	if err != nil {
		t.Fatal(err)
	}
	adminCtx := model.WithUser(context.Background(), model.UserContext{UserID: "admin-uid", Username: "admin"})
	created, err := svc.Create(adminCtx, model.ClusterCreateInput{
		Code: "res-test", Name: "Res Test", Environment: "dev", Kubeconfig: makeCertKubeconfig(t),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. GetNamespace returns extended LimitRanges, storage/object quotas, scopes, finalizers, PSA, resource_summary.
	nsDetail, err := svc.GetNamespace(adminCtx, created.ID, "app-ns")
	if err != nil {
		t.Fatalf("GetNamespace failed: %v", err)
	}
	if len(nsDetail.LimitRanges) != 1 || nsDetail.LimitRanges[0].LimitRangeName != "custom-limits" {
		t.Fatalf("expected custom LimitRange in GetNamespace, got %+v", nsDetail.LimitRanges)
	}
	if nsDetail.StorageLimit == "" || len(nsDetail.ObjectCounts) == 0 || len(nsDetail.QuotaScopes) == 0 || len(nsDetail.Finalizers) == 0 {
		t.Fatalf("expected extended quota/scopes/finalizers in GetNamespace, got %+v", nsDetail)
	}
	if nsDetail.PSALabels["pod-security.kubernetes.io/enforce"] != "restricted" || nsDetail.ResourceSummary == nil {
		t.Fatalf("expected PSA labels and resource_summary in GetNamespace, got %+v", nsDetail)
	}

	// 2. ApplyServiceYAML with DryRun=true passes DryRunAll and skips mutation audit.
	auditActions = nil
	_, err = svc.ApplyServiceYAML(adminCtx, created.ID, "app-ns", "web", model.ResourceYAMLInput{
		YAML:   "apiVersion: v1\nkind: Service\nmetadata:\n  name: web\n  namespace: app-ns\nspec:\n  ports:\n  - name: http\n    port: 80\n",
		DryRun: true,
	})
	if err != nil {
		t.Fatalf("ApplyServiceYAML dry-run failed: %v", err)
	}
	if len(dryRunSaw) == 0 || dryRunSaw[0] != metav1.DryRunAll {
		t.Fatalf("expected DryRun=All passed to k8s update, got %v", dryRunSaw)
	}
	if len(auditActions) != 0 {
		t.Fatalf("expected no audit log recorded during dry-run, got %v", auditActions)
	}

	// 3. UpdateConfigMapData preserves binaryData when nil, updates when provided.
	cm1, err := svc.UpdateConfigMapData(adminCtx, created.ID, "app-ns", "cfg", model.ResourceDataInput{
		Data: map[string]string{"APP_ENV": "staging"},
	})
	if err != nil {
		t.Fatalf("UpdateConfigMapData text-only failed: %v", err)
	}
	if cm1.BinaryData["cert.der"] != base64.StdEncoding.EncodeToString([]byte{0x01, 0x02, 0x03}) {
		t.Fatalf("expected existing BinaryData preserved when nil, got %+v", cm1.BinaryData)
	}
	cm2, err := svc.UpdateConfigMapData(adminCtx, created.ID, "app-ns", "cfg", model.ResourceDataInput{
		Data:       map[string]string{"APP_ENV": "staging"},
		BinaryData: map[string]string{"new.bin": base64.StdEncoding.EncodeToString([]byte{0x0a, 0x0b})},
	})
	if err != nil {
		t.Fatalf("UpdateConfigMapData with binary failed: %v", err)
	}
	if cm2.BinaryData["new.bin"] != base64.StdEncoding.EncodeToString([]byte{0x0a, 0x0b}) {
		t.Fatalf("expected updated BinaryData, got %+v", cm2.BinaryData)
	}

	// 4. InvalidateCRDCache clears cached entry.
	svc.crdCacheMu.Lock()
	if svc.crdCache == nil {
		svc.crdCache = make(map[string]crdListCacheEntry)
	}
	svc.crdCache[created.ID] = crdListCacheEntry{items: []kubeclient.CRDSummary{{Name: "x"}}, expiresAt: time.Now().Add(time.Minute)}
	svc.crdCacheMu.Unlock()
	svc.InvalidateCRDCache(created.ID)
	svc.crdCacheMu.RLock()
	_, stillCached := svc.crdCache[created.ID]
	svc.crdCacheMu.RUnlock()
	if stillCached {
		t.Fatalf("expected InvalidateCRDCache to remove cached entry")
	}
}

type auditCapturingStore struct {
	*diagMemoryStore
	onAudit func(action string)
}

func (s *auditCapturingStore) RecordAudit(ctx context.Context, action string, targetID string, details map[string]any) error {
	if s.onAudit != nil {
		s.onAudit(action)
	}
	return s.diagMemoryStore.RecordAudit(ctx, action, targetID, details)
}
