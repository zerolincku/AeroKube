package kubeclient

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
)

func buildHelmTestFixture(t *testing.T, rel helmRawRelease) []byte {
	t.Helper()
	rawJSON, err := json.Marshal(rel)
	if err != nil {
		t.Fatalf("marshal helm release: %v", err)
	}
	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	if _, err := gz.Write(rawJSON); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return []byte(base64.StdEncoding.EncodeToString(gzBuf.Bytes()))
}

func TestHelmReleaseSecretAndConfigMapLifecycle(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	t1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(1 * time.Hour)

	v1Manifest := `apiVersion: v1
kind: ConfigMap
metadata:
  name: nginx-cfg
  namespace: web
data:
  mode: v1
`
	v2Manifest := `apiVersion: v1
kind: ConfigMap
metadata:
  name: nginx-cfg
  namespace: web
data:
  mode: v2
`
	relV1 := helmRawRelease{
		Name:      "my-nginx",
		Namespace: "web",
		Version:   1,
		Manifest:  v1Manifest,
		Config:    map[string]any{"replicaCount": 1},
		Info: &helmRawInfo{
			FirstDeployed: t1,
			LastDeployed:  t1,
			Description:   "Install complete",
			Status:        "superseded",
			Notes:         "v1 notes",
		},
		Chart: &helmRawChart{
			Metadata: &helmRawChartMeta{Name: "nginx", Version: "18.1.0", AppVersion: "1.27.0"},
			Values:   map[string]any{"replicaCount": 1, "service": map[string]any{"port": 80}},
		},
	}
	relV2 := helmRawRelease{
		Name:      "my-nginx",
		Namespace: "web",
		Version:   2,
		Manifest:  v2Manifest,
		Config:    map[string]any{"replicaCount": 3},
		Info: &helmRawInfo{
			FirstDeployed: t1,
			LastDeployed:  t2,
			Description:   "Upgrade complete",
			Status:        "deployed",
			Notes:         "v2 notes",
		},
		Chart: &helmRawChart{
			Metadata: &helmRawChartMeta{Name: "nginx", Version: "18.2.0", AppVersion: "1.27.1"},
			Values:   map[string]any{"replicaCount": 1},
		},
	}
	cmRelease := helmRawRelease{
		Name:      "redis-cm",
		Namespace: "cache",
		Version:   1,
		Manifest:  "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: redis-cfg\n  namespace: cache\n",
		Info:      &helmRawInfo{FirstDeployed: t1, LastDeployed: t1, Status: "deployed", Description: "Initial"},
		Chart:     &helmRawChart{Metadata: &helmRawChartMeta{Name: "redis", Version: "20.0.0", AppVersion: "7.4.0"}},
	}

	secV1 := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "sh.helm.release.v1.my-nginx.v1",
			Namespace: "web",
			Labels:    map[string]string{"owner": "helm", "name": "my-nginx", "version": "1", "status": "superseded"},
		},
		Type: helmReleaseSecretType,
		Data: map[string][]byte{"release": buildHelmTestFixture(t, relV1)},
	}
	secV2 := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "sh.helm.release.v1.my-nginx.v2",
			Namespace: "web",
			Labels:    map[string]string{"owner": "helm", "name": "my-nginx", "version": "2", "status": "deployed"},
		},
		Type: helmReleaseSecretType,
		Data: map[string][]byte{"release": buildHelmTestFixture(t, relV2)},
	}
	cmFallback := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "sh.helm.release.v1.redis-cm.v1",
			Namespace: "cache",
			Labels:    map[string]string{"owner": "helm", "name": "redis-cm", "version": "1", "status": "deployed"},
		},
		Data: map[string]string{"release": string(buildHelmTestFixture(t, cmRelease))},
	}

	client := fake.NewClientset(secV1, secV2, cmFallback)

	// List across all namespaces
	all, err := ListHelmReleases(ctx, client, AllNamespaces)
	if err != nil || len(all) != 2 {
		t.Fatalf("expected 2 releases across namespaces, got %+v err=%v", all, err)
	}
	if all[0].Name != "my-nginx" || all[0].Revision != 2 || all[0].StorageType != "secret" {
		t.Fatalf("unexpected latest release summary: %+v", all[0])
	}

	// Get detail
	detail, err := GetHelmRelease(ctx, client, "web", "my-nginx")
	if err != nil {
		t.Fatalf("GetHelmRelease failed: %v", err)
	}
	if detail.Revision != 2 || detail.HistoryCount != 2 || !strings.Contains(detail.ValuesYAML, "replicaCount: 3") || len(detail.Resources) != 1 {
		t.Fatalf("unexpected HelmReleaseDetail: %+v", detail)
	}

	// ConfigMap fallback detail
	cmDetail, err := GetHelmRelease(ctx, client, "cache", "redis-cm")
	if err != nil || cmDetail.StorageType != "configmap" || cmDetail.Chart != "redis" {
		t.Fatalf("unexpected ConfigMap fallback detail: %+v err=%v", cmDetail, err)
	}

	// History
	hist, err := GetHelmReleaseHistory(ctx, client, "web", "my-nginx")
	if err != nil || len(hist) != 2 || hist[0].Revision != 2 || hist[1].Revision != 1 {
		t.Fatalf("unexpected Helm history: %+v err=%v", hist, err)
	}

	// Rollback to v1 using dynamic client + RESTMapper
	scheme := runtime.NewScheme()
	cmGVR := schema.GroupVersionResource{Group: "", Version: "v1", Resource: "configmaps"}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		cmGVR: "ConfigMapList",
	})
	mapper := apimeta.NewDefaultRESTMapper([]schema.GroupVersion{{Group: "", Version: "v1"}})
	mapper.Add(schema.GroupVersionKind{Group: "", Version: "v1", Kind: "ConfigMap"}, apimeta.RESTScopeNamespace)

	rolledBack, err := RollbackHelmRelease(ctx, client, dyn, mapper, "web", "my-nginx", 1)
	if err != nil {
		t.Fatalf("RollbackHelmRelease failed: %v", err)
	}
	if rolledBack.Revision != 3 || rolledBack.ChartVersion != "18.1.0" || !strings.Contains(rolledBack.Description, "Rollback to 1") {
		t.Fatalf("unexpected rolled back release: %+v", rolledBack)
	}
	// Verify manifest resource in dynamic client reflects v1
	appliedCM, err := dyn.Resource(cmGVR).Namespace("web").Get(ctx, "nginx-cfg", metav1.GetOptions{})
	if err != nil || appliedCM.Object["data"].(map[string]any)["mode"] != "v1" {
		t.Fatalf("expected nginx-cfg rolled back to mode=v1, got %+v err=%v", appliedCM, err)
	}

	// Uninstall
	if err := UninstallHelmRelease(ctx, client, dyn, mapper, "web", "my-nginx"); err != nil {
		t.Fatalf("UninstallHelmRelease failed: %v", err)
	}
	if _, err := dyn.Resource(cmGVR).Namespace("web").Get(ctx, "nginx-cfg", metav1.GetOptions{}); err == nil {
		t.Fatalf("expected nginx-cfg to be deleted on uninstall")
	}
	remaining, err := ListHelmReleases(ctx, client, "web")
	if err != nil || len(remaining) != 0 {
		t.Fatalf("expected 0 releases in web after uninstall, got %+v err=%v", remaining, err)
	}
}

func TestHelmRollbackPreservesServiceClusterIP(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	t1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	svcV1Manifest := `apiVersion: v1
kind: Service
metadata:
  name: web-svc
  namespace: web
spec:
  type: LoadBalancer
  ports:
    - port: 80
      targetPort: 8080
`
	svcV2Manifest := `apiVersion: v1
kind: Service
metadata:
  name: web-svc
  namespace: web
spec:
  type: LoadBalancer
  ports:
    - port: 80
      targetPort: 9090
`
	relV1 := helmRawRelease{
		Name:      "web-app",
		Namespace: "web",
		Version:   1,
		Manifest:  svcV1Manifest,
		Info:      &helmRawInfo{FirstDeployed: t1, LastDeployed: t1, Status: "superseded"},
		Chart:     &helmRawChart{Metadata: &helmRawChartMeta{Name: "web", Version: "1.0.0"}},
	}
	relV2 := helmRawRelease{
		Name:      "web-app",
		Namespace: "web",
		Version:   2,
		Manifest:  svcV2Manifest,
		Info:      &helmRawInfo{FirstDeployed: t1, LastDeployed: t1.Add(time.Minute), Status: "deployed"},
		Chart:     &helmRawChart{Metadata: &helmRawChartMeta{Name: "web", Version: "1.1.0"}},
	}
	secV1 := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "sh.helm.release.v1.web-app.v1", Namespace: "web", Labels: map[string]string{"owner": "helm"}},
		Type:       helmReleaseSecretType,
		Data:       map[string][]byte{"release": buildHelmTestFixture(t, relV1)},
	}
	secV2 := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "sh.helm.release.v1.web-app.v2", Namespace: "web", Labels: map[string]string{"owner": "helm"}},
		Type:       helmReleaseSecretType,
		Data:       map[string][]byte{"release": buildHelmTestFixture(t, relV2)},
	}
	client := fake.NewClientset(secV1, secV2)

	existingSvc := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "v1",
			"kind":       "Service",
			"metadata":   map[string]any{"name": "web-svc", "namespace": "web", "resourceVersion": "7"},
			"spec": map[string]any{
				"type":                "LoadBalancer",
				"clusterIP":           "10.96.55.10",
				"clusterIPs":          []any{"10.96.55.10"},
				"healthCheckNodePort": int64(31000),
				"ports":               []any{map[string]any{"port": int64(80), "targetPort": int64(9090)}},
			},
		},
	}
	scheme := runtime.NewScheme()
	svcGVR := schema.GroupVersionResource{Group: "", Version: "v1", Resource: "services"}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		svcGVR: "ServiceList",
	}, existingSvc)
	mapper := apimeta.NewDefaultRESTMapper([]schema.GroupVersion{{Group: "", Version: "v1"}})
	mapper.Add(schema.GroupVersionKind{Group: "", Version: "v1", Kind: "Service"}, apimeta.RESTScopeNamespace)

	res, err := RollbackHelmRelease(ctx, client, dyn, mapper, "web", "web-app", 1)
	if err != nil {
		t.Fatalf("RollbackHelmRelease failed: %v", err)
	}
	if res.Revision != 3 {
		t.Fatalf("expected revision 3, got %d", res.Revision)
	}
	gotSvc, err := dyn.Resource(svcGVR).Namespace("web").Get(ctx, "web-svc", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get rolled-back Service failed: %v", err)
	}
	ip, _, _ := unstructured.NestedString(gotSvc.Object, "spec", "clusterIP")
	ips, _, _ := unstructured.NestedStringSlice(gotSvc.Object, "spec", "clusterIPs")
	hcnp, _, _ := unstructured.NestedInt64(gotSvc.Object, "spec", "healthCheckNodePort")
	if ip != "10.96.55.10" || len(ips) != 1 || ips[0] != "10.96.55.10" || hcnp != 31000 {
		t.Fatalf("expected clusterIP/clusterIPs/healthCheckNodePort preserved on rollback, got ip=%q ips=%v hcnp=%d", ip, ips, hcnp)
	}
}
