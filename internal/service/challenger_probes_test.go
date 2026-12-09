package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"
)

func startMockSSAK8sServer(t *testing.T) (*httptest.Server, *[]string, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	var applied []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api":
			_, _ = w.Write([]byte(`{"kind":"APIVersions","versions":["v1"]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/apis":
			_, _ = w.Write([]byte(`{"kind":"APIGroupList","apiVersion":"v1","groups":[{"name":"apps","versions":[{"groupVersion":"apps/v1","version":"v1"}],"preferredVersion":{"groupVersion":"apps/v1","version":"v1"}}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1":
			_, _ = w.Write([]byte(`{"kind":"APIResourceList","groupVersion":"v1","resources":[{"name":"services","namespaced":true,"kind":"Service","verbs":["get","list","patch"]},{"name":"configmaps","namespaced":true,"kind":"ConfigMap","verbs":["get","list","patch"]},{"name":"secrets","namespaced":true,"kind":"Secret","verbs":["get","list","patch"]},{"name":"pods","namespaced":true,"kind":"Pod","verbs":["get","list","patch"]},{"name":"namespaces","namespaced":false,"kind":"Namespace","verbs":["get","list","patch"]}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/apis/apps/v1":
			_, _ = w.Write([]byte(`{"kind":"APIResourceList","groupVersion":"apps/v1","resources":[{"name":"deployments","namespaced":true,"kind":"Deployment","verbs":["get","list","patch"]}]}`))
		case r.Method == http.MethodPatch:
			body, _ := io.ReadAll(r.Body)
			var obj map[string]any
			_ = json.Unmarshal(body, &obj)
			mu.Lock()
			applied = append(applied, r.URL.Path)
			mu.Unlock()
			_, _ = w.Write(body)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &applied, &mu
}

func makeTokenKubeconfigForURL(serverURL string) string {
	return `apiVersion: v1
kind: Config
current-context: local
clusters:
  - name: local
    cluster:
      server: ` + serverURL + `
      insecure-skip-tls-verify: true
contexts:
  - name: local
    context:
      cluster: local
      user: admin
users:
  - name: admin
    user:
      token: test-token
`
}

func TestChallenger_ApplyClusterYAML_RBACScopeMixedAndInvalid(t *testing.T) {
	srv, appliedPtr, mu := startMockSSAK8sServer(t)
	kubeCfg := makeTokenKubeconfigForURL(srv.URL)

	store := newDiagMemoryStore()
	var auditMu sync.Mutex
	var audits []string
	recStore := &auditCapturingStore{
		diagMemoryStore: store,
		onAudit: func(action string) {
			auditMu.Lock()
			audits = append(audits, action)
			auditMu.Unlock()
		},
	}

	auth := stubTaskAuth{
		perms: map[string][]string{
			"res-only": {"resources.write"},
			"wk-only":  {"workloads.write"},
			"ns-only":  {"namespaces.write"},
			"ns-res":   {"resources.write"},
			"ro-only":  {"clusters.read"},
		},
	}

	fakeK8s := fake.NewClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: "uid-ks"}})
	mgr := kubeclient.NewManager(5*time.Second, func(raw []byte, proxy string, insecure bool, timeout time.Duration) (kubernetes.Interface, string, error) {
		return fakeK8s, srv.URL, nil
	})
	defer mgr.Close()

	svc, err := NewClusterService(recStore, ClusterOptions{
		EncryptionKey: "challenger-key",
		ClientManager: mgr,
		Authorizer:    auth,
	})
	if err != nil {
		t.Fatal(err)
	}

	adminCtx := model.WithUser(context.Background(), model.UserContext{UserID: "admin-uid", Username: "admin"})
	created, err := svc.Create(adminCtx, model.ClusterCreateInput{
		Code: "rbac-probe", Name: "RBAC Probe", Environment: "dev", Kubeconfig: kubeCfg,
	})
	if err != nil {
		t.Fatalf("create cluster: %v", err)
	}

	// Setup scopes:
	// res-only / wk-only / ns-only / ro-only -> cluster-wide write (except ro-only) so RBAC is isolated
	for _, uid := range []string{"res-only", "wk-only", "ns-only"} {
		store.scopes[uid] = []model.RoleClusterScope{{ClusterID: created.ID, Namespace: "*", AccessLevel: "write"}}
	}
	store.scopes["ro-only"] = []model.RoleClusterScope{{ClusterID: created.ID, Namespace: "*", AccessLevel: "read"}}
	store.scopes["ns-res"] = []model.RoleClusterScope{{ClusterID: created.ID, Namespace: "team-a", AccessLevel: "write"}}

	svcYAML := "apiVersion: v1\nkind: Service\nmetadata:\n  name: svc1\n  namespace: team-a\n"
	svcTeamBYAML := "apiVersion: v1\nkind: Service\nmetadata:\n  name: svc2\n  namespace: team-b\n"
	cmYAML := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm1\n  namespace: team-a\n"
	depYAML := "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: dep1\n  namespace: team-a\n"
	nsYAML := "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: team-new\n"
	secYAML := "apiVersion: v1\nkind: Secret\nmetadata:\n  name: sec1\n  namespace: team-a\n"

	resetTracking := func() {
		mu.Lock()
		*appliedPtr = nil
		mu.Unlock()
		auditMu.Lock()
		audits = nil
		auditMu.Unlock()
	}
	appliedCount := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(*appliedPtr)
	}

	// 1. resources.write-only: allows Service, rejects Deployment, Namespace, Secret
	resCtx := model.WithUser(context.Background(), model.UserContext{UserID: "res-only", Username: "res-only"})
	resetTracking()
	if res, err := svc.ApplyClusterYAML(resCtx, created.ID, model.ApplyYAMLInput{YAML: svcYAML}); err != nil || len(res.Items) != 1 {
		t.Fatalf("resources.write-only Service failed: err=%v res=%+v", err, res)
	}
	for name, y := range map[string]string{"Deployment": depYAML, "Namespace": nsYAML, "Secret": secYAML} {
		resetTracking()
		_, err := svc.ApplyClusterYAML(resCtx, created.ID, model.ApplyYAMLInput{YAML: y})
		var appErr *response.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusForbidden {
			t.Fatalf("resources.write-only %s expected 403, got %v", name, err)
		}
		if appliedCount() != 0 {
			t.Fatalf("expected 0 applied patches on rejected %s", name)
		}
	}

	// 2. workloads.write-only: allows Deployment, rejects Service, Namespace, Secret
	wkCtx := model.WithUser(context.Background(), model.UserContext{UserID: "wk-only", Username: "wk-only"})
	resetTracking()
	if res, err := svc.ApplyClusterYAML(wkCtx, created.ID, model.ApplyYAMLInput{YAML: depYAML}); err != nil || len(res.Items) != 1 {
		t.Fatalf("workloads.write-only Deployment failed: err=%v res=%+v", err, res)
	}
	for name, y := range map[string]string{"Service": svcYAML, "Namespace": nsYAML, "Secret": secYAML} {
		resetTracking()
		_, err := svc.ApplyClusterYAML(wkCtx, created.ID, model.ApplyYAMLInput{YAML: y})
		var appErr *response.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusForbidden {
			t.Fatalf("workloads.write-only %s expected 403, got %v", name, err)
		}
	}

	// 3. namespaces.write-only: allows Namespace, rejects Service, Deployment, Secret
	nsCtx := model.WithUser(context.Background(), model.UserContext{UserID: "ns-only", Username: "ns-only"})
	resetTracking()
	if res, err := svc.ApplyClusterYAML(nsCtx, created.ID, model.ApplyYAMLInput{YAML: nsYAML}); err != nil || len(res.Items) != 1 {
		t.Fatalf("namespaces.write-only Namespace failed: err=%v res=%+v", err, res)
	}
	for name, y := range map[string]string{"Service": svcYAML, "Deployment": depYAML, "Secret": secYAML} {
		resetTracking()
		_, err := svc.ApplyClusterYAML(nsCtx, created.ID, model.ApplyYAMLInput{YAML: y})
		var appErr *response.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusForbidden {
			t.Fatalf("namespaces.write-only %s expected 403, got %v", name, err)
		}
	}

	// 4. Namespace-scoped user (team-a only): allows Service(team-a), rejects Service(team-b) and Namespace
	nsResCtx := model.WithUser(context.Background(), model.UserContext{UserID: "ns-res", Username: "ns-res"})
	resetTracking()
	if res, err := svc.ApplyClusterYAML(nsResCtx, created.ID, model.ApplyYAMLInput{YAML: svcYAML}); err != nil || len(res.Items) != 1 {
		t.Fatalf("namespace-scoped Service(team-a) failed: err=%v res=%+v", err, res)
	}
	for name, y := range map[string]string{"Service(team-b)": svcTeamBYAML, "Namespace": nsYAML} {
		resetTracking()
		_, err := svc.ApplyClusterYAML(nsResCtx, created.ID, model.ApplyYAMLInput{YAML: y})
		var appErr *response.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusForbidden {
			t.Fatalf("namespace-scoped %s expected 403, got %v", name, err)
		}
		if appliedCount() != 0 {
			t.Fatalf("expected 0 applied patches on rejected %s", name)
		}
	}

	// 5. Multi-doc YAML with mixed GVKs fails atomically BEFORE applying ANY doc
	resetTracking()
	if _, err := svc.ApplyClusterYAML(resCtx, created.ID, model.ApplyYAMLInput{YAML: cmYAML + "---\n" + depYAML}); err == nil {
		t.Fatal("expected mixed ConfigMap+Deployment to fail for resources.write-only")
	}
	if appliedCount() != 0 {
		t.Fatalf("mixed multi-doc partially applied %d docs before rejecting!", appliedCount())
	}
	resetTracking()
	if _, err := svc.ApplyClusterYAML(nsResCtx, created.ID, model.ApplyYAMLInput{YAML: svcYAML + "---\n" + svcTeamBYAML}); err == nil {
		t.Fatal("expected mixed team-a+team-b Service to fail for team-a-scoped user")
	}
	if appliedCount() != 0 {
		t.Fatalf("mixed namespace multi-doc partially applied %d docs before rejecting!", appliedCount())
	}

	// 6. Invalid YAML returns 400 with zero mutation & zero audit
	resetTracking()
	_, err = svc.ApplyClusterYAML(resCtx, created.ID, model.ApplyYAMLInput{YAML: "apiVersion: [broken"})
	var appErr *response.AppError
	if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("invalid YAML expected 400, got %v", err)
	}
	if appliedCount() != 0 || len(audits) != 0 {
		t.Fatalf("invalid YAML caused side effect: applied=%d audits=%v", appliedCount(), audits)
	}
	_ = rest.Config{}
}

func TestChallenger_TaskSubmitApplyYAML_BypassProbe(t *testing.T) {
	clusterA := "22222222-2222-2222-2222-222222222222"
	store := newMemTaskStore()
	tq := &stubTaskQueue{}
	exec := stubClusterExecutor{
		scopeFunc: func(ctx context.Context) (UserDataScope, error) {
			u, _ := model.UserFromContext(ctx)
			if u.UserID == "ns-wk" {
				return BuildUserDataScope(false, []model.RoleClusterScope{
					{ClusterID: clusterA, Namespace: "dev", AccessLevel: "write"},
				}), nil
			}
			return UserDataScope{Unrestricted: true}, nil
		},
	}
	auth := stubTaskAuth{
		perms: map[string][]string{
			"res-only": {"resources.write"},
			"ns-only":  {"namespaces.write"},
			"ns-wk":    {"workloads.write"},
		},
	}
	svc := NewTaskService(store, tq, DefaultAsyncTaskQueue, exec).WithAuthorizer(auth)

	resCtx := model.WithUser(context.Background(), model.UserContext{UserID: "res-only", Username: "res-only"})
	nsCtx := model.WithUser(context.Background(), model.UserContext{UserID: "ns-only", Username: "ns-only"})
	nsWkCtx := model.WithUser(context.Background(), model.UserContext{UserID: "ns-wk", Username: "ns-wk"})

	// namespaces.write-only can submit Namespace YAML, rejected on Service YAML
	if _, err := svc.SubmitApplyYAML(nsCtx, model.AsyncApplyYAMLRequest{ClusterID: clusterA, YAML: "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: demo\n"}); err != nil {
		t.Fatalf("namespaces.write-only Namespace submit failed: %v", err)
	}
	if _, err := svc.SubmitApplyYAML(nsCtx, model.AsyncApplyYAMLRequest{ClusterID: clusterA, YAML: "apiVersion: v1\nkind: Service\nmetadata:\n  name: web\n  namespace: dev\n"}); err == nil {
		t.Fatal("namespaces.write-only Service submit should be forbidden")
	}

	// Probe: mixed ConfigMap + invalid YAML + Secret submitted by resources.write-only user must fail fast
	mixedBroken := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm1\n---\nkind: [invalid\n---\napiVersion: v1\nkind: Secret\nmetadata:\n  name: sec1\n"
	if _, err := svc.SubmitApplyYAML(resCtx, model.AsyncApplyYAMLRequest{ClusterID: clusterA, YAML: mixedBroken}); err == nil {
		t.Fatalf("expected mixed ConfigMap+invalidYAML+Secret to fail fast (no bypass)")
	}

	// Probe: namespace-scoped user (dev only) submitting Deployment targeting kube-system must be rejected upfront
	if _, err := svc.SubmitApplyYAML(nsWkCtx, model.AsyncApplyYAMLRequest{
		ClusterID: clusterA,
		YAML:      "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: evil\n  namespace: kube-system\n",
	}); err == nil {
		t.Fatalf("expected Deployment targeting kube-system to be rejected upfront for dev-only user")
	}
}

func TestChallenger_DryRunNoMutationNoAudit(t *testing.T) {
	var nonDryRunWrites int
	var audits []string

	cs := fake.NewClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: "uid-ks"}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "default", ResourceVersion: "1"}},
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "n1", ResourceVersion: "1"}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "cm1", Namespace: "default", ResourceVersion: "1"}, Data: map[string]string{"a": "1"}},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "sec1", Namespace: "default", ResourceVersion: "1"}, Data: map[string][]byte{"k": []byte("orig")}},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "dep1", Namespace: "default", ResourceVersion: "1"},
			Spec: appsv1.DeploymentSpec{
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "dep1"}},
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "dep1"}},
					Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Image: "nginx:1.25"}}},
				},
			},
		},
		&autoscalingv2.HorizontalPodAutoscaler{
			ObjectMeta: metav1.ObjectMeta{Name: "hpa1", Namespace: "default", ResourceVersion: "1"},
		},
	)
	// Reject any update that does NOT specify DryRun=All (simulating real API server dry-run without persistence)
	cs.PrependReactor("update", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		ua, ok := action.(k8stesting.UpdateActionImpl)
		if !ok {
			return false, nil, nil
		}
		if !slices.Contains(ua.UpdateOptions.DryRun, metav1.DryRunAll) {
			nonDryRunWrites++
			return true, nil, errors.New("unexpected non-dry-run mutation")
		}
		return true, ua.GetObject(), nil
	})

	crdGVR := schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"}
	certGVR := schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}
	scheme := runtime.NewScheme()
	crdObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apiextensions.k8s.io/v1",
		"kind":       "CustomResourceDefinition",
		"metadata":   map[string]any{"name": "certificates.cert-manager.io"},
		"spec": map[string]any{
			"group":    "cert-manager.io",
			"scope":    "Namespaced",
			"names":    map[string]any{"kind": "Certificate", "plural": "certificates"},
			"versions": []any{map[string]any{"name": "v1", "served": true, "storage": true}},
		},
	}}
	certObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "cert-manager.io/v1",
		"kind":       "Certificate",
		"metadata":   map[string]any{"name": "c1", "namespace": "default", "resourceVersion": "1"},
	}}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		crdGVR:  "CustomResourceDefinitionList",
		certGVR: "CertificateList",
	}, crdObj, certObj)
	dyn.PrependReactor("update", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		ua, ok := action.(k8stesting.UpdateActionImpl)
		if !ok {
			return false, nil, nil
		}
		if !slices.Contains(ua.UpdateOptions.DryRun, metav1.DryRunAll) {
			nonDryRunWrites++
			return true, nil, errors.New("unexpected non-dry-run dynamic mutation")
		}
		return true, ua.GetObject(), nil
	})

	store := newDiagMemoryStore()
	recStore := &auditCapturingStore{diagMemoryStore: store, onAudit: func(action string) { audits = append(audits, action) }}
	mgr := kubeclient.NewManager(5*time.Second, func(_ []byte, _ string, _ bool, _ time.Duration) (kubernetes.Interface, string, error) {
		return cs, "https://127.0.0.1:6443", nil
	})
	defer mgr.Close()

	svc, err := NewClusterService(recStore, ClusterOptions{EncryptionKey: "test-key", ClientManager: mgr})
	if err != nil {
		t.Fatal(err)
	}
	adminCtx := model.WithUser(context.Background(), model.UserContext{UserID: "admin-uid", Username: "admin"})
	created, err := svc.Create(adminCtx, model.ClusterCreateInput{
		Code: "dryrun-test", Name: "DryRun Test", Environment: "dev", Kubeconfig: makeCertKubeconfig(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	// Inject dynamic client into handle cache
	_, handle, _, err := svc.activeClusterRestConfig(adminCtx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = handle

	audits = nil
	if _, err := svc.ApplyConfigMapYAML(adminCtx, created.ID, "default", "cm1", model.ResourceYAMLInput{
		YAML: "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm1\n  namespace: default\ndata:\n  a: \"2\"\n", DryRun: true,
	}); err != nil {
		t.Fatalf("ApplyConfigMapYAML dryRun failed: %v", err)
	}
	if _, err := svc.ApplySecretYAML(adminCtx, created.ID, "default", "sec1", model.ResourceYAMLInput{
		YAML: "apiVersion: v1\nkind: Secret\nmetadata:\n  name: sec1\n  namespace: default\nstringData:\n  k: newval\n", DryRun: true,
	}); err != nil {
		t.Fatalf("ApplySecretYAML dryRun failed: %v", err)
	}
	if _, err := svc.ApplyWorkloadYAML(adminCtx, created.ID, "default", "deployments", "dep1", model.ResourceYAMLInput{
		YAML: "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: dep1\n  namespace: default\nspec:\n  selector:\n    matchLabels:\n      app: dep1\n  template:\n    metadata:\n      labels:\n        app: dep1\n    spec:\n      containers:\n      - name: c\n        image: nginx:1.26\n", DryRun: true,
	}); err != nil {
		t.Fatalf("ApplyWorkloadYAML dryRun failed: %v", err)
	}
	if _, err := svc.ApplyNodeYAML(adminCtx, created.ID, "n1", model.ResourceYAMLInput{
		YAML: "apiVersion: v1\nkind: Node\nmetadata:\n  name: n1\n  labels:\n    env: dry\n", DryRun: true,
	}); err != nil {
		t.Fatalf("ApplyNodeYAML dryRun failed: %v", err)
	}
	if _, err := svc.ApplyNamespaceYAML(adminCtx, created.ID, "default", model.ResourceYAMLInput{
		YAML: "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: default\n  labels:\n    env: dry\n", DryRun: true,
	}); err != nil {
		t.Fatalf("ApplyNamespaceYAML dryRun failed: %v", err)
	}
	if _, err := svc.ApplyHPAYAML(adminCtx, created.ID, "default", "hpa1", model.ResourceYAMLInput{
		YAML: "apiVersion: autoscaling/v2\nkind: HorizontalPodAutoscaler\nmetadata:\n  name: hpa1\n  namespace: default\n", DryRun: true,
	}); err != nil {
		t.Fatalf("ApplyHPAYAML dryRun failed: %v", err)
	}

	// Verify CR dryRun directly at kubeclient level as well
	crdDet, _ := kubeclient.GetCRD(adminCtx, dyn, "certificates.cert-manager.io")
	if _, err := kubeclient.ApplyCustomObjectYAML(adminCtx, dyn, crdDet.CRDSummary, "v1", "default", "c1", "apiVersion: cert-manager.io/v1\nkind: Certificate\nmetadata:\n  name: c1\n  namespace: default\n", true); err != nil {
		t.Fatalf("ApplyCustomObjectYAML dryRun failed: %v", err)
	}

	if nonDryRunWrites != 0 {
		t.Fatalf("expected 0 non-dry-run writes, got %d", nonDryRunWrites)
	}
	if len(audits) != 0 {
		t.Fatalf("expected 0 audit log entries during dry_run=true, got %v", audits)
	}

	// Verify stored Secret & ConfigMap were NOT mutated
	storedCM, _ := cs.CoreV1().ConfigMaps("default").Get(adminCtx, "cm1", metav1.GetOptions{})
	if storedCM.Data["a"] != "1" {
		t.Fatalf("ConfigMap mutated during dryRun: %+v", storedCM.Data)
	}
	storedSec, _ := cs.CoreV1().Secrets("default").Get(adminCtx, "sec1", metav1.GetOptions{})
	if string(storedSec.Data["k"]) != "orig" {
		t.Fatalf("Secret mutated during dryRun: %q", storedSec.Data["k"])
	}
}
