package service

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	nodev1 "k8s.io/api/node/v1"
	policyv1 "k8s.io/api/policy/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	schedulingv1 "k8s.io/api/scheduling/v1"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

type extendedAuditStore struct {
	*memoryClusterStore
	unrestricted bool
	userRules    []model.RoleClusterScope
	audits       []string
}

func (s *extendedAuditStore) RecordAudit(_ context.Context, action string, _ string, _ map[string]any) error {
	s.audits = append(s.audits, action)
	return nil
}

func (s *extendedAuditStore) ListRoleClusterScopes(context.Context, string) ([]model.RoleClusterScope, error) {
	return s.userRules, nil
}

func (s *extendedAuditStore) ReplaceRoleClusterScopes(context.Context, string, []model.RoleClusterScopeRuleInput, map[string]any) ([]model.RoleClusterScope, error) {
	return s.userRules, nil
}

func (s *extendedAuditStore) ListUserClusterScopes(context.Context, string) (bool, []model.RoleClusterScope, error) {
	return s.unrestricted, s.userRules, nil
}

func encodeHelmFixtureForSvc(t *testing.T, rel map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(rel)
	if err != nil {
		t.Fatalf("marshal helm fixture: %v", err)
	}
	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	if _, err := gz.Write(b); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return []byte(base64.StdEncoding.EncodeToString(gzBuf.Bytes()))
}

func newTestClusterServiceWithClient(t *testing.T, unrestricted bool, rules []model.RoleClusterScope, client kubernetes.Interface) (*ClusterService, *extendedAuditStore, string) {
	t.Helper()
	store := &extendedAuditStore{
		memoryClusterStore: newMemoryClusterStore(),
		unrestricted:       unrestricted,
		userRules:          rules,
	}
	mgr := kubeclient.NewManager(2*time.Second, func(_ []byte, _ string, _ bool, _ time.Duration) (kubernetes.Interface, string, error) {
		return client, "https://k8s.example.local", nil
	})
	t.Cleanup(mgr.Close)

	svc, err := NewClusterService(store, ClusterOptions{ClientManager: mgr})
	if err != nil {
		t.Fatalf("NewClusterService failed: %v", err)
	}
	encCfg, err := svc.cipher.Encrypt([]byte("apiVersion: v1\nkind: Config\nclusters: []\n"))
	if err != nil {
		t.Fatalf("encrypt kubeconfig: %v", err)
	}
	cid := "11111111-1111-1111-1111-111111111111"
	store.items[cid] = model.Cluster{
		ID:                  cid,
		Code:                "dev-cluster",
		Name:                "Dev Cluster",
		Enabled:             true,
		Version:             1,
		KubeconfigEncrypted: encCfg,
	}
	return svc, store, cid
}

func TestExtendedResourceMappersAndCRDCacheInvalidation(t *testing.T) {
	t.Parallel()
	svc := &ClusterService{
		crdCache: map[string]crdListCacheEntry{
			"c1": {items: []kubeclient.CRDSummary{{Name: "foo.example.io"}}, expiresAt: time.Now().Add(time.Minute)},
			"c2": {items: []kubeclient.CRDSummary{{Name: "bar.example.io"}}, expiresAt: time.Now().Add(time.Minute)},
		},
	}
	svc.InvalidateCRDCache("c1")
	if _, ok := svc.crdCache["c1"]; ok {
		t.Fatalf("expected c1 CRD cache entry to be invalidated")
	}
	if _, ok := svc.crdCache["c2"]; !ok {
		t.Fatalf("expected c2 CRD cache entry to remain intact")
	}

	svcDetail := ToModelServiceDetail(kubeclient.ServiceDetail{
		ServiceSummary:        kubeclient.ServiceSummary{Name: "web", Namespace: "prod"},
		ExternalTrafficPolicy: "Local",
		InternalTrafficPolicy: "Cluster",
		IPFamilies:            []string{"IPv4"},
		MatchingPods:          []kubeclient.ServiceMatchingPod{{Name: "web-0", Ready: true}},
	})
	if svcDetail.ExternalTrafficPolicy != "Local" || len(svcDetail.MatchingPods) != 1 || svcDetail.Labels == nil {
		t.Fatalf("unexpected ToModelServiceDetail: %+v", svcDetail)
	}

	cmDetail := ToModelConfigMapDetail(kubeclient.ConfigMapDetail{
		ConfigMapSummary: kubeclient.ConfigMapSummary{Name: "cfg", Namespace: "prod"},
		BinaryData:       map[string]string{"a.bin": "AQID"},
	})
	if cmDetail.BinaryData["a.bin"] != "AQID" {
		t.Fatalf("unexpected ToModelConfigMapDetail: %+v", cmDetail)
	}

	ingDetail := ToModelIngressDetail(kubeclient.IngressDetail{
		IngressSummary: kubeclient.IngressSummary{Name: "ing", Namespace: "prod"},
		TLSSecrets:     []string{"tls-sec"},
		BackendHealths: []kubeclient.IngressBackendHealth{{ServiceName: "web", Exists: true, ReadyEndpoints: 1}},
	})
	if len(ingDetail.TLSSecrets) != 1 || len(ingDetail.BackendHealths) != 1 {
		t.Fatalf("unexpected ToModelIngressDetail: %+v", ingDetail)
	}

	pvcDetail := ToModelPVCDetail(kubeclient.PVCDetail{
		PVCSummary:       kubeclient.PVCSummary{Name: "data", Namespace: "prod"},
		RequestedStorage: "20Gi",
		Conditions:       []kubeclient.WorkloadCondition{{Type: "Resizing", Status: "True"}},
	})
	if pvcDetail.RequestedStorage != "20Gi" || len(pvcDetail.Conditions) != 1 {
		t.Fatalf("unexpected ToModelPVCDetail: %+v", pvcDetail)
	}

	crdItem := ToModelCRDItem(kubeclient.CRDSummary{
		Name:                     "certs.cert-manager.io",
		AdditionalPrinterColumns: []kubeclient.CRDPrinterColumn{{Name: "Ready", Type: "string", JSONPath: ".status.ready"}},
	})
	if len(crdItem.AdditionalPrinterColumns) != 1 {
		t.Fatalf("unexpected ToModelCRDItem: %+v", crdItem)
	}
	coItem := ToModelCustomObjectItem(kubeclient.CustomObjectSummary{
		Name:           "c1",
		PrinterColumns: map[string]string{"Ready": "True"},
	})
	if coItem.PrinterColumns["Ready"] != "True" {
		t.Fatalf("unexpected ToModelCustomObjectItem: %+v", coItem)
	}
	pRef := ToModelGatewayParentRefInfo(kubeclient.GatewayParentRefInfo{
		Name:          "gw1",
		StatusReason:  "Accepted",
		StatusMessage: "OK",
	})
	if pRef.StatusReason != "Accepted" {
		t.Fatalf("unexpected ToModelGatewayParentRefInfo: %+v", pRef)
	}
}

func TestExtendedResourceServiceScopeDryRunAndHelm(t *testing.T) {
	t.Parallel()
	ctx := model.WithUser(t.Context(), model.UserContext{UserID: "u1"})

	minRep := int32(1)
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "pvc-1", Namespace: "allowed", ResourceVersion: "1"},
		Spec: corev1.PersistentVolumeClaimSpec{
			Resources: corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("5Gi")}},
		},
	}
	cmAllowed := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "cm-a", Namespace: "allowed", ResourceVersion: "1"}}
	cmDenied := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "cm-b", Namespace: "forbidden", ResourceVersion: "1"}}
	hpaAllowed := &autoscalingv2.HorizontalPodAutoscaler{
		ObjectMeta: metav1.ObjectMeta{Name: "hpa-a", Namespace: "allowed", ResourceVersion: "1"},
		Spec:       autoscalingv2.HorizontalPodAutoscalerSpec{MaxReplicas: 5, ScaleTargetRef: autoscalingv2.CrossVersionObjectReference{Kind: "Deployment", Name: "web"}},
	}
	hpaDenied := &autoscalingv2.HorizontalPodAutoscaler{
		ObjectMeta: metav1.ObjectMeta{Name: "hpa-b", Namespace: "forbidden"},
		Spec:       autoscalingv2.HorizontalPodAutoscalerSpec{MaxReplicas: 5, ScaleTargetRef: autoscalingv2.CrossVersionObjectReference{Kind: "Deployment", Name: "web"}},
	}
	pdb := &policyv1.PodDisruptionBudget{ObjectMeta: metav1.ObjectMeta{Name: "pdb-a", Namespace: "allowed"}}
	np := &networkingv1.NetworkPolicy{ObjectMeta: metav1.ObjectMeta{Name: "np-a", Namespace: "allowed"}}
	ic := &networkingv1.IngressClass{ObjectMeta: metav1.ObjectMeta{Name: "nginx"}, Spec: networkingv1.IngressClassSpec{Controller: "k8s.io/ingress-nginx"}}
	es := &discoveryv1.EndpointSlice{ObjectMeta: metav1.ObjectMeta{Name: "es-a", Namespace: "allowed"}, AddressType: discoveryv1.AddressTypeIPv4}
	sa := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "sa-a", Namespace: "allowed"}}
	role := &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "r-a", Namespace: "allowed"}}
	crole := &rbacv1.ClusterRole{ObjectMeta: metav1.ObjectMeta{Name: "cr-a"}}
	rb := &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "rb-a", Namespace: "allowed"}}
	crb := &rbacv1.ClusterRoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "crb-a"}}
	rs := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "rs-a", Namespace: "allowed"}, Spec: appsv1.ReplicaSetSpec{Replicas: &minRep}}
	rq := &corev1.ResourceQuota{ObjectMeta: metav1.ObjectMeta{Name: "rq-a", Namespace: "allowed"}}
	lr := &corev1.LimitRange{ObjectMeta: metav1.ObjectMeta{Name: "lr-a", Namespace: "allowed"}}
	pc := &schedulingv1.PriorityClass{ObjectMeta: metav1.ObjectMeta{Name: "pc-a"}, Value: 100}
	rc := &nodev1.RuntimeClass{ObjectMeta: metav1.ObjectMeta{Name: "rc-a"}, Handler: "runc"}
	lease := &coordinationv1.Lease{ObjectMeta: metav1.ObjectMeta{Name: "l-a", Namespace: "allowed"}}
	pv := &corev1.PersistentVolume{ObjectMeta: metav1.ObjectMeta{Name: "pv-a"}}
	csi := &storagev1.CSIDriver{ObjectMeta: metav1.ObjectMeta{Name: "csi-a"}}
	sc := &storagev1.StorageClass{ObjectMeta: metav1.ObjectMeta{Name: "sc-a", ResourceVersion: "1"}, Provisioner: "csi"}
	helmSec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "sh.helm.release.v1.demo.v1",
			Namespace: "allowed",
			Labels:    map[string]string{"owner": "helm"},
		},
		Type: "helm.sh/release.v1",
		Data: map[string][]byte{
			"release": encodeHelmFixtureForSvc(t, map[string]any{
				"name":      "demo",
				"namespace": "allowed",
				"version":   1,
				"manifest":  "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm-a\n  namespace: allowed\n",
				"info":      map[string]any{"status": "deployed", "description": "Install complete"},
				"chart":     map[string]any{"metadata": map[string]any{"name": "demo", "version": "1.0.0"}},
			}),
		},
	}

	client := fake.NewClientset(pvc, cmAllowed, cmDenied, hpaAllowed, hpaDenied, pdb, np, ic, es, sa, role, crole, rb, crb, rs, rq, lr, pc, rc, lease, pv, csi, sc, helmSec)
	client.PrependReactor("update", "horizontalpodautoscalers", func(action k8stesting.Action) (bool, runtime.Object, error) {
		upd := action.(k8stesting.UpdateActionImpl)
		return true, upd.GetObject(), nil
	})

	// Restricted scope: only allowed namespace has read+write
	svc, store, cid := newTestClusterServiceWithClient(t, false, []model.RoleClusterScope{
		{ClusterID: "11111111-1111-1111-1111-111111111111", Namespace: "allowed", AccessLevel: "write"},
	}, client)

	// _all list filters out forbidden namespace
	hpaPage, err := svc.ListHPAs(ctx, cid, kubeclient.AllNamespaces, model.ResourceListQuery{})
	if err != nil || len(hpaPage.Items) != 1 || hpaPage.Items[0].Name != "hpa-a" {
		t.Fatalf("expected only allowed HPA in _all list, got %+v err=%v", hpaPage, err)
	}
	// Direct forbidden namespace access rejected
	if _, err := svc.GetHPA(ctx, cid, "forbidden", "hpa-b"); err == nil {
		t.Fatalf("expected forbidden namespace HPA access to be rejected")
	}

	// DryRun skips audit log!
	dryYAML := "apiVersion: autoscaling/v2\nkind: HorizontalPodAutoscaler\nmetadata:\n  name: hpa-a\n  namespace: allowed\n  resourceVersion: \"1\"\nspec:\n  maxReplicas: 9\n  scaleTargetRef:\n    kind: Deployment\n    name: web\n"
	dryHPA, err := svc.ApplyHPAYAML(ctx, cid, "allowed", "hpa-a", model.ResourceYAMLInput{YAML: dryYAML, DryRun: true})
	if err != nil || dryHPA.MaxReplicas != 9 {
		t.Fatalf("ApplyHPAYAML dryRun failed: %+v err=%v", dryHPA, err)
	}
	if len(store.audits) != 0 {
		t.Fatalf("expected 0 audits on DryRun=true, got %v", store.audits)
	}

	// Non-DryRun writes audit log
	if _, err := svc.ApplyHPAYAML(ctx, cid, "allowed", "hpa-a", model.ResourceYAMLInput{YAML: dryYAML, DryRun: false}); err != nil {
		t.Fatalf("ApplyHPAYAML failed: %v", err)
	}
	if len(store.audits) != 1 {
		t.Fatalf("expected 1 audit on DryRun=false, got %v", store.audits)
	}

	// R3.6 service operations
	if resized, err := svc.ResizePVC(ctx, cid, "allowed", "pvc-1", model.PVCResizeInput{Storage: "15Gi"}); err != nil || resized.RequestedStorage != "15Gi" {
		t.Fatalf("ResizePVC failed: %+v err=%v", resized, err)
	}
	if refs, err := svc.GetConfigMapReferences(ctx, cid, "allowed", "cm-a"); err != nil || refs.Kind != "ConfigMap" {
		t.Fatalf("GetConfigMapReferences failed: %+v err=%v", refs, err)
	}

	// Helm read operations
	releases, err := svc.ListHelmReleases(ctx, cid, kubeclient.AllNamespaces, model.ResourceListQuery{})
	if err != nil || len(releases.Items) != 1 || releases.Items[0].Name != "demo" {
		t.Fatalf("ListHelmReleases failed: %+v err=%v", releases, err)
	}
	relDetail, err := svc.GetHelmRelease(ctx, cid, "allowed", "demo")
	if err != nil || relDetail.Chart != "demo" {
		t.Fatalf("GetHelmRelease failed: %+v err=%v", relDetail, err)
	}
	hist, err := svc.GetHelmReleaseHistory(ctx, cid, "allowed", "demo")
	if err != nil || len(hist) != 1 {
		t.Fatalf("GetHelmReleaseHistory failed: %+v err=%v", hist, err)
	}

	// Spot-check other R4.2-R4.6 list endpoints
	if p, err := svc.ListPVs(ctx, cid, model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListPVs failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListCSIDrivers(ctx, cid, model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListCSIDrivers failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListPDBs(ctx, cid, "allowed", model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListPDBs failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListNetworkPolicies(ctx, cid, "allowed", model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListNetworkPolicies failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListIngressClasses(ctx, cid, model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListIngressClasses failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListEndpointSlices(ctx, cid, "allowed", model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListEndpointSlices failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListServiceAccounts(ctx, cid, "allowed", model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListServiceAccounts failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListK8sRoles(ctx, cid, "allowed", model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListK8sRoles failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListK8sClusterRoles(ctx, cid, model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListK8sClusterRoles failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListK8sRoleBindings(ctx, cid, "allowed", model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListK8sRoleBindings failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListK8sClusterRoleBindings(ctx, cid, model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListK8sClusterRoleBindings failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListReplicaSets(ctx, cid, "allowed", model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListReplicaSets failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListResourceQuotas(ctx, cid, "allowed", model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListResourceQuotas failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListLimitRanges(ctx, cid, "allowed", model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListLimitRanges failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListPriorityClasses(ctx, cid, model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListPriorityClasses failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListRuntimeClasses(ctx, cid, model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListRuntimeClasses failed: %+v err=%v", p, err)
	}
	if p, err := svc.ListLeases(ctx, cid, "allowed", model.ResourceListQuery{}); err != nil || p.Total != 1 {
		t.Fatalf("ListLeases failed: %+v err=%v", p, err)
	}

	// Unrestricted cluster-write check on SetDefaultStorageClass
	svcAdmin, _, cidAdmin := newTestClusterServiceWithClient(t, true, nil, client)
	if scRes, err := svcAdmin.SetDefaultStorageClass(ctx, cidAdmin, "sc-a"); err != nil || !scRes.IsDefault {
		t.Fatalf("SetDefaultStorageClass failed: %+v err=%v", scRes, err)
	}
}

type mapAuthorizer struct {
	allowed map[string]bool
}

func (a *mapAuthorizer) Authorize(_ context.Context, perm string) error {
	if a.allowed[perm] {
		return nil
	}
	return errors.New("forbidden: " + perm)
}

func TestHelmRollbackAndUninstallEnforcePerDocScopeAndRBAC(t *testing.T) {
	t.Parallel()

	const validKubeconfig = `apiVersion: v1
kind: Config
clusters:
  - name: test
    cluster:
      server: https://127.0.0.1:6443
      insecure-skip-tls-verify: true
contexts:
  - name: test
    context:
      cluster: test
      user: test
current-context: test
users:
  - name: test
    user:
      token: dummy-token
`
	makeHelmSecrets := func(name, manifest string) (*corev1.Secret, *corev1.Secret) {
		v1 := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: "sh.helm.release.v1." + name + ".v1", Namespace: "allowed", Labels: map[string]string{"owner": "helm"}},
			Type:       "helm.sh/release.v1",
			Data: map[string][]byte{"release": encodeHelmFixtureForSvc(t, map[string]any{
				"name": name, "namespace": "allowed", "version": 1, "manifest": manifest,
				"info": map[string]any{"status": "superseded"}, "chart": map[string]any{"metadata": map[string]any{"name": name, "version": "1.0.0"}},
			})},
		}
		v2 := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: "sh.helm.release.v1." + name + ".v2", Namespace: "allowed", Labels: map[string]string{"owner": "helm"}},
			Type:       "helm.sh/release.v1",
			Data: map[string][]byte{"release": encodeHelmFixtureForSvc(t, map[string]any{
				"name": name, "namespace": "allowed", "version": 2, "manifest": manifest,
				"info": map[string]any{"status": "deployed"}, "chart": map[string]any{"metadata": map[string]any{"name": name, "version": "1.1.0"}},
			})},
		}
		return v1, v2
	}

	crV1, crV2 := makeHelmSecrets("rel-clusterrole", "apiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRole\nmetadata:\n  name: bad-cr\n")
	nsV1, nsV2 := makeHelmSecrets("rel-foreign-ns", "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: foreign-cm\n  namespace: kube-system\n")
	secV1, secV2 := makeHelmSecrets("rel-secret", "apiVersion: v1\nkind: Secret\nmetadata:\n  name: app-secret\n  namespace: allowed\n")

	client := fake.NewClientset(crV1, crV2, nsV1, nsV2, secV1, secV2)
	mutated := false
	client.PrependReactor("update", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		mutated = true
		return false, nil, nil
	})
	client.PrependReactor("create", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		mutated = true
		return false, nil, nil
	})
	client.PrependReactor("delete", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		mutated = true
		return false, nil, nil
	})

	setupSvc := func(unrestricted bool, rules []model.RoleClusterScope, perms map[string]bool) (*ClusterService, string) {
		store := &extendedAuditStore{
			memoryClusterStore: newMemoryClusterStore(),
			unrestricted:       unrestricted,
			userRules:          rules,
		}
		mgr := kubeclient.NewManager(2*time.Second, func(_ []byte, _ string, _ bool, _ time.Duration) (kubernetes.Interface, string, error) {
			return client, "https://127.0.0.1:6443", nil
		})
		t.Cleanup(mgr.Close)
		svc, err := NewClusterService(store, ClusterOptions{
			ClientManager: mgr,
			Authorizer:    &mapAuthorizer{allowed: perms},
		})
		if err != nil {
			t.Fatalf("NewClusterService failed: %v", err)
		}
		encCfg, err := svc.cipher.Encrypt([]byte(validKubeconfig))
		if err != nil {
			t.Fatalf("encrypt kubeconfig: %v", err)
		}
		cid := "11111111-1111-1111-1111-111111111111"
		store.items[cid] = model.Cluster{
			ID:                  cid,
			Code:                "dev-cluster",
			Name:                "Dev Cluster",
			Enabled:             true,
			Version:             1,
			KubeconfigEncrypted: encCfg,
		}
		return svc, cid
	}

	assertForbidden := func(label string, err error) {
		t.Helper()
		var appErr *response.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusForbidden {
			t.Fatalf("%s: expected 403 Forbidden AppError, got %v", label, err)
		}
	}

	ctx := model.WithUser(t.Context(), model.UserContext{UserID: "u1"})

	// 1. Namespace-restricted user cannot rollback/uninstall release with ClusterRole or foreign-namespace ConfigMap
	nsSvc, cid := setupSvc(false, []model.RoleClusterScope{
		{ClusterID: "11111111-1111-1111-1111-111111111111", Namespace: "allowed", AccessLevel: "write"},
	}, map[string]bool{"resources.write": true, "clusters.write": true})

	_, err := nsSvc.RollbackHelmRelease(ctx, cid, "allowed", "rel-clusterrole", model.HelmReleaseRollbackInput{Revision: 1})
	assertForbidden("rollback ClusterRole by ns-restricted user", err)
	assertForbidden("uninstall ClusterRole by ns-restricted user", nsSvc.UninstallHelmRelease(ctx, cid, "allowed", "rel-clusterrole"))

	_, err = nsSvc.RollbackHelmRelease(ctx, cid, "allowed", "rel-foreign-ns", model.HelmReleaseRollbackInput{Revision: 1})
	assertForbidden("rollback foreign ns ConfigMap by ns-restricted user", err)
	assertForbidden("uninstall foreign ns ConfigMap by ns-restricted user", nsSvc.UninstallHelmRelease(ctx, cid, "allowed", "rel-foreign-ns"))

	// 2. resources.write-only user (without resources.secrets.write) cannot rollback/uninstall release with Secret
	secSvc, cid2 := setupSvc(true, nil, map[string]bool{"resources.write": true})
	_, err = secSvc.RollbackHelmRelease(ctx, cid2, "allowed", "rel-secret", model.HelmReleaseRollbackInput{Revision: 1})
	assertForbidden("rollback Secret without resources.secrets.write", err)
	assertForbidden("uninstall Secret without resources.secrets.write", secSvc.UninstallHelmRelease(ctx, cid2, "allowed", "rel-secret"))

	if mutated {
		t.Fatalf("expected zero K8s mutations when preflight authorization rejects Helm rollback/uninstall")
	}
}
