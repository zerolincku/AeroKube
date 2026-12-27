//go:build integration

package app

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"aero-kube/internal/config"
	"aero-kube/internal/database"
	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/service"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/version"
	"k8s.io/client-go/kubernetes/scheme"
)

type mockK8sState struct {
	mu          sync.Mutex
	namespaces  map[string]*corev1.Namespace
	quotas      map[string]*corev1.ResourceQuota
	limitRanges map[string]*corev1.LimitRange
}

func newMockTLSK8sServer(t *testing.T) (*httptest.Server, string, string) {
	t.Helper()
	now := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	state := &mockK8sState{
		namespaces: map[string]*corev1.Namespace{
			"kube-system": {
				TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Namespace"},
				ObjectMeta: metav1.ObjectMeta{
					Name:              "kube-system",
					UID:               types.UID("uid-int-cluster-01"),
					CreationTimestamp: now,
				},
				Status: corev1.NamespaceStatus{Phase: corev1.NamespaceActive},
			},
			"default": {
				TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Namespace"},
				ObjectMeta: metav1.ObjectMeta{
					Name:              "default",
					UID:               types.UID("uid-ns-default"),
					CreationTimestamp: now,
				},
				Status: corev1.NamespaceStatus{Phase: corev1.NamespaceActive},
			},
		},
		quotas:      make(map[string]*corev1.ResourceQuota),
		limitRanges: make(map[string]*corev1.LimitRange),
	}

	writeK8sJSON := func(w http.ResponseWriter, status int, obj any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(obj)
	}

	decodeK8sObj := func(r *http.Request, into runtime.Object) error {
		rawBody, err := io.ReadAll(r.Body)
		if err != nil {
			return err
		}
		_, _, err = scheme.Codecs.UniversalDeserializer().Decode(rawBody, nil, into)
		return err
	}

	writeNotFound := func(w http.ResponseWriter, kind, name string) {
		writeK8sJSON(w, http.StatusNotFound, metav1.Status{
			TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Status"},
			Status:   metav1.StatusFailure,
			Message:  fmt.Sprintf("%s %q not found", kind, name),
			Reason:   metav1.StatusReasonNotFound,
			Code:     http.StatusNotFound,
		})
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/version", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-k8s-bearer-token" {
			writeK8sJSON(w, http.StatusUnauthorized, metav1.Status{Status: metav1.StatusFailure, Code: http.StatusUnauthorized})
			return
		}
		writeK8sJSON(w, http.StatusOK, version.Info{GitVersion: "v1.33.1", Major: "1", Minor: "33"})
	})

	mux.HandleFunc("/api/v1/nodes", func(w http.ResponseWriter, _ *http.Request) {
		writeK8sJSON(w, http.StatusOK, corev1.NodeList{
			TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "NodeList"},
			Items: []corev1.Node{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name:              "node-master-01",
						Labels:            map[string]string{"node-role.kubernetes.io/control-plane": ""},
						CreationTimestamp: now,
					},
					Status: corev1.NodeStatus{
						Conditions: []corev1.NodeCondition{
							{Type: corev1.NodeReady, Status: corev1.ConditionTrue},
						},
						Addresses: []corev1.NodeAddress{
							{Type: corev1.NodeInternalIP, Address: "10.240.0.11"},
						},
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("8"),
							corev1.ResourceMemory: resource.MustParse("16Gi"),
							corev1.ResourcePods:   resource.MustParse("110"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("7500m"),
							corev1.ResourceMemory: resource.MustParse("15Gi"),
							corev1.ResourcePods:   resource.MustParse("110"),
						},
						NodeInfo: corev1.NodeSystemInfo{
							KubeletVersion:          "v1.33.1",
							ContainerRuntimeVersion: "containerd://2.0.2",
							OSImage:                 "Debian GNU/Linux 12",
							Architecture:            "arm64",
						},
					},
				},
			},
		})
	})

	mux.HandleFunc("/api/v1/pods", func(w http.ResponseWriter, _ *http.Request) {
		writeK8sJSON(w, http.StatusOK, corev1.PodList{
			TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "PodList"},
			Items: []corev1.Pod{
				{
					ObjectMeta: metav1.ObjectMeta{Name: "coredns-1", Namespace: "kube-system"},
					Spec: corev1.PodSpec{
						NodeName: "node-master-01",
						Containers: []corev1.Container{
							{
								Name: "coredns",
								Resources: corev1.ResourceRequirements{
									Requests: corev1.ResourceList{
										corev1.ResourceCPU:    resource.MustParse("200m"),
										corev1.ResourceMemory: resource.MustParse("256Mi"),
									},
								},
							},
						},
					},
					Status: corev1.PodStatus{Phase: corev1.PodRunning},
				},
			},
		})
	})

	mux.HandleFunc("/api/v1/resourcequotas", func(w http.ResponseWriter, _ *http.Request) {
		state.mu.Lock()
		defer state.mu.Unlock()
		items := make([]corev1.ResourceQuota, 0, len(state.quotas))
		for _, q := range state.quotas {
			items = append(items, *q)
		}
		writeK8sJSON(w, http.StatusOK, corev1.ResourceQuotaList{
			TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "ResourceQuotaList"},
			Items:    items,
		})
	})

	mux.HandleFunc("/api/v1/namespaces", func(w http.ResponseWriter, r *http.Request) {
		state.mu.Lock()
		defer state.mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			items := make([]corev1.Namespace, 0, len(state.namespaces))
			for _, ns := range state.namespaces {
				items = append(items, *ns)
			}
			writeK8sJSON(w, http.StatusOK, corev1.NamespaceList{
				TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "NamespaceList"},
				Items:    items,
			})
		case http.MethodPost:
			var ns corev1.Namespace
			if err := decodeK8sObj(r, &ns); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			ns.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Namespace"}
			ns.UID = types.UID("uid-ns-" + ns.Name)
			ns.CreationTimestamp = now
			ns.Status = corev1.NamespaceStatus{Phase: corev1.NamespaceActive}
			state.namespaces[ns.Name] = &ns
			writeK8sJSON(w, http.StatusCreated, &ns)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/v1/namespaces/", func(w http.ResponseWriter, r *http.Request) {
		trimmed := strings.TrimPrefix(r.URL.Path, "/api/v1/namespaces/")
		parts := strings.Split(trimmed, "/")
		nsName := parts[0]

		state.mu.Lock()
		defer state.mu.Unlock()

		if len(parts) == 1 {
			ns, exists := state.namespaces[nsName]
			if !exists {
				writeNotFound(w, "namespaces", nsName)
				return
			}
			switch r.Method {
			case http.MethodGet:
				writeK8sJSON(w, http.StatusOK, ns)
			case http.MethodPut:
				var updated corev1.Namespace
				_ = decodeK8sObj(r, &updated)
				updated.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Namespace"}
				updated.UID = ns.UID
				updated.CreationTimestamp = ns.CreationTimestamp
				updated.Status = ns.Status
				state.namespaces[nsName] = &updated
				writeK8sJSON(w, http.StatusOK, &updated)
			case http.MethodDelete:
				delete(state.namespaces, nsName)
				delete(state.quotas, nsName)
				delete(state.limitRanges, nsName)
				writeK8sJSON(w, http.StatusOK, ns)
			default:
				w.WriteHeader(http.StatusMethodNotAllowed)
			}
			return
		}

		subResource := parts[1]
		switch subResource {
		case "resourcequotas":
			if len(parts) == 2 {
				if r.Method == http.MethodGet {
					var items []corev1.ResourceQuota
					if q, ok := state.quotas[nsName]; ok {
						items = append(items, *q)
					}
					writeK8sJSON(w, http.StatusOK, corev1.ResourceQuotaList{
						TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "ResourceQuotaList"},
						Items:    items,
					})
					return
				}
				if r.Method == http.MethodPost {
					var q corev1.ResourceQuota
					_ = decodeK8sObj(r, &q)
					q.Status.Hard = q.Spec.Hard
					q.Status.Used = corev1.ResourceList{
						corev1.ResourceRequestsCPU:    resource.MustParse("250m"),
						corev1.ResourceRequestsMemory: resource.MustParse("512Mi"),
						corev1.ResourcePods:           resource.MustParse("2"),
					}
					state.quotas[nsName] = &q
					writeK8sJSON(w, http.StatusCreated, &q)
					return
				}
			}
			if len(parts) == 3 {
				q, exists := state.quotas[nsName]
				if !exists {
					writeNotFound(w, "resourcequotas", parts[2])
					return
				}
				switch r.Method {
				case http.MethodGet:
					writeK8sJSON(w, http.StatusOK, q)
				case http.MethodPut:
					var updated corev1.ResourceQuota
					_ = decodeK8sObj(r, &updated)
					updated.Status.Hard = updated.Spec.Hard
					updated.Status.Used = q.Status.Used
					state.quotas[nsName] = &updated
					writeK8sJSON(w, http.StatusOK, &updated)
				case http.MethodDelete:
					delete(state.quotas, nsName)
					writeK8sJSON(w, http.StatusOK, q)
				}
				return
			}
		case "limitranges":
			if len(parts) == 2 {
				if r.Method == http.MethodGet {
					var items []corev1.LimitRange
					if lr, ok := state.limitRanges[nsName]; ok {
						items = append(items, *lr)
					}
					writeK8sJSON(w, http.StatusOK, corev1.LimitRangeList{
						TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "LimitRangeList"},
						Items:    items,
					})
					return
				}
				if r.Method == http.MethodPost {
					var lr corev1.LimitRange
					_ = decodeK8sObj(r, &lr)
					state.limitRanges[nsName] = &lr
					writeK8sJSON(w, http.StatusCreated, &lr)
					return
				}
			}
			if len(parts) == 3 {
				lr, exists := state.limitRanges[nsName]
				if !exists {
					writeNotFound(w, "limitranges", parts[2])
					return
				}
				switch r.Method {
				case http.MethodGet:
					writeK8sJSON(w, http.StatusOK, lr)
				case http.MethodPut:
					var updated corev1.LimitRange
					_ = decodeK8sObj(r, &updated)
					state.limitRanges[nsName] = &updated
					writeK8sJSON(w, http.StatusOK, &updated)
				case http.MethodDelete:
					delete(state.limitRanges, nsName)
					writeK8sJSON(w, http.StatusOK, lr)
				}
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	})

	tlsSrv := httptest.NewTLSServer(mux)
	t.Cleanup(tlsSrv.Close)

	// Generate a syntactically valid PEM CA cert that does NOT match tlsSrv's certificate.
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "untrusted-test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	wrongCABase64 := base64.StdEncoding.EncodeToString(caPEM)
	kubeconfigWithWrongCA := fmt.Sprintf(`apiVersion: v1
kind: Config
clusters:
- name: mock-tls
  cluster:
    server: %s
    certificate-authority-data: %s
contexts:
- name: mock-ctx
  context:
    cluster: mock-tls
    user: mock-admin
current-context: mock-ctx
users:
- name: mock-admin
  user:
    token: secret-k8s-bearer-token
`, tlsSrv.URL, wrongCABase64)

	return tlsSrv, kubeconfigWithWrongCA, "secret-k8s-bearer-token"
}

func newClusterIntegrationFixture(t *testing.T) *rbacFixture {
	t.Helper()
	dsn := os.Getenv("AERO_KUBE_RBAC_TEST_DSN")
	if dsn == "" {
		t.Skip("AERO_KUBE_RBAC_TEST_DSN is required for real PostgreSQL cluster integration tests")
	}
	ctx := t.Context()
	root, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(root.Close)

	secret := make([]byte, 8)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal(err)
	}
	schema := "cluster_test_" + hex.EncodeToString(secret)
	if _, err := root.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = root.Exec(cleanupCtx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
	})

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pgPool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pgPool.Close()

	migrations := []string{
		"000001_initialize_extensions",
		"000005_create_outbox_events",
		"000008_create_rbac",
		"000009_harden_rbac_lifecycle",
		"000010_remove_legacy_example",
		"000011_create_clusters",
		"000012_enhance_clusters_tls_and_code",
	}
	for _, file := range migrations {
		sqlBytes, readErr := os.ReadFile("../../db/migrations/postgres/" + file + ".up.sql")
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, execErr := pgPool.Exec(ctx, string(sqlBytes)); execErr != nil {
			t.Fatalf("migration %s: %v", file, execErr)
		}
	}

	schemaDSN := appendPGSearchPath(dsn, schema+",public")
	db, err := database.Open(ctx, config.DatabaseConfig{Driver: "postgres", DSN: schemaDSN, MaxOpenConns: 10, MinOpenConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	rbac := service.NewRBACService(repository.NewRBACRepository(db))
	admin, err := rbac.Bootstrap(ctx, model.RBACUserInput{Username: "admin", Password: rbacTestPassword})
	if err != nil {
		t.Fatal(err)
	}

	appConfig := newTestConfig()
	appConfig.Cluster.EncryptionKey = "integration-cluster-aes-gcm-key!!"
	appConfig.Cluster.SyncInterval = 30 * time.Second
	appConfig.Cluster.RequestTimeout = 5 * time.Second

	application := &App{cfg: appConfig, db: db}
	server := httptest.NewServer(application.Router())
	t.Cleanup(server.Close)

	fixture := &rbacFixture{server: server, pool: db, service: rbac, admin: admin}
	fixture.token = fixture.login(t, "admin", rbacTestPassword)
	return fixture
}

func clusterRequest(t *testing.T, fixture *rbacFixture, method, path, token string, body any, want int) []byte {
	t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), method, fixture.server.URL+"/api/v1"+path, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", "cluster-integration")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := fixture.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != want {
		t.Fatalf("%s %s: status=%d want=%d body=%s", method, path, resp.StatusCode, want, data)
	}
	return data
}

func TestClusterAndNativeNamespaceIntegration(t *testing.T) {
	fixture := newClusterIntegrationFixture(t)
	_, kubeconfigYAML, rawToken := newMockTLSK8sServer(t)

	// 1. Strict TLS verification fails when inline CA does not match self-signed server cert
	strictRes := rbacDecode[model.ClusterTestConnectionResult](t, clusterRequest(
		t, fixture, http.MethodPost, "/clusters/test-connection", fixture.token,
		model.ClusterTestConnectionInput{
			Kubeconfig:            kubeconfigYAML,
			InsecureSkipTLSVerify: false,
		},
		http.StatusOK,
	))
	if strictRes.Reachable {
		t.Fatalf("expected strict TLS precheck to fail against mismatched self-signed cert, got %+v", strictRes)
	}

	// 2. Enabling InsecureSkipTLSVerify overrides inline CA and connects cleanly
	insecureRes := rbacDecode[model.ClusterTestConnectionResult](t, clusterRequest(
		t, fixture, http.MethodPost, "/clusters/test-connection", fixture.token,
		model.ClusterTestConnectionInput{
			Kubeconfig:            kubeconfigYAML,
			InsecureSkipTLSVerify: true,
		},
		http.StatusOK,
	))
	if !insecureRes.Reachable || insecureRes.KubernetesVersion != "v1.33.1" || insecureRes.ClusterUID != "uid-int-cluster-01" {
		t.Fatalf("unexpected precheck result: %+v", insecureRes)
	}

	// 3. Import 2-char code cluster ("qa") and verify encrypted storage + no credential leakage
	createdBody := clusterRequest(
		t, fixture, http.MethodPost, "/clusters", fixture.token,
		model.ClusterCreateInput{
			Code:                  "qa",
			Name:                  "QA Self-Signed Cluster",
			Environment:           "test",
			Region:                "cn-shanghai",
			Description:           "Integration test direct cluster",
			Labels:                map[string]string{"tier": "qa"},
			InsecureSkipTLSVerify: true,
			Kubeconfig:            kubeconfigYAML,
		},
		http.StatusCreated,
	)
	if bytes.Contains(createdBody, []byte(rawToken)) {
		t.Fatal("raw k8s bearer token leaked in cluster response")
	}
	cluster := rbacDecode[model.Cluster](t, createdBody)
	if cluster.Code != "qa" || !cluster.InsecureSkipTLSVerify || cluster.Status != "ready" || cluster.NodeReadyCount != 1 {
		t.Fatalf("unexpected imported cluster: %+v", cluster)
	}

	var cipherBytes []byte
	if err := fixture.pool.QueryRowContext(t.Context(), "SELECT kubeconfig_encrypted FROM clusters WHERE id = $1", cluster.ID).Scan(&cipherBytes); err != nil {
		t.Fatal(err)
	}
	if len(cipherBytes) == 0 || bytes.Contains(cipherBytes, []byte(rawToken)) {
		t.Fatal("kubeconfig_encrypted is not encrypted at rest in PostgreSQL")
	}

	// 4. Duplicate UID detection flags already-imported cluster
	dupCheck := rbacDecode[model.ClusterTestConnectionResult](t, clusterRequest(
		t, fixture, http.MethodPost, "/clusters/test-connection", fixture.token,
		model.ClusterTestConnectionInput{
			Kubeconfig:            kubeconfigYAML,
			InsecureSkipTLSVerify: true,
		},
		http.StatusOK,
	))
	if dupCheck.DuplicateClusterCode != "qa" {
		t.Fatalf("expected duplicate_cluster_code=qa, got %+v", dupCheck)
	}

	// 5. List cluster nodes
	nodesRes := rbacDecode[struct {
		Items []model.ClusterNode `json:"items"`
	}](t, clusterRequest(t, fixture, http.MethodGet, "/clusters/"+cluster.ID+"/nodes", fixture.token, nil, http.StatusOK))
	if len(nodesRes.Items) != 1 || nodesRes.Items[0].Name != "node-master-01" || nodesRes.Items[0].CPURequestedMilli != 200 {
		t.Fatalf("unexpected nodes response: %+v", nodesRes.Items)
	}

	// 6. Native Namespace + ResourceQuota + LimitRange lifecycle
	nsDetail := rbacDecode[model.ClusterNamespaceDetail](t, clusterRequest(
		t, fixture, http.MethodPost, "/clusters/"+cluster.ID+"/namespaces", fixture.token,
		model.NamespaceCreateInput{
			Name:        "payment-qa",
			DisplayName: "支付测试空间",
			Description: "核心支付链路测试",
			Labels:      map[string]string{"team": "fintech"},
			Quota: &model.NamespaceQuotaConfig{
				Enabled:               true,
				CPURequest:            "2",
				CPULimit:              "4",
				MemoryRequest:         "4Gi",
				MemoryLimit:           "8Gi",
				PodLimit:              40,
				DefaultCPURequest: "100m",
				DefaultCPULimit:   "500m",
				DefaultMemRequest: "128Mi",
				DefaultMemLimit:   "512Mi",
			},
		},
		http.StatusCreated,
	))
	if nsDetail.Name != "payment-qa" || nsDetail.DisplayName != "支付测试空间" || !nsDetail.QuotaUsage.Configured || nsDetail.ManagedQuota.DefaultCPULimit != "500m" {
		t.Fatalf("unexpected created namespace detail: %+v", nsDetail)
	}
	if !strings.Contains(nsDetail.YAML, "kind: Namespace") || strings.Contains(nsDetail.YAML, "managedFields") {
		t.Fatalf("unexpected namespace YAML: %s", nsDetail.YAML)
	}

	// 7. System namespace deletion is blocked (409 Conflict)
	clusterRequest(t, fixture, http.MethodDelete, "/clusters/"+cluster.ID+"/namespaces/kube-system", fixture.token, nil, http.StatusConflict)

	// 8. Least-privilege RBAC user can read clusters & namespaces, cannot mutate
	perms := fixture.permissions(t)
	viewer := fixture.user(t, "clusterviewer")
	viewerRole := fixture.entry(t, "roles", "cluster-viewer")
	fixture.bind(t, "roles", viewerRole.ID, 1, perms["clusters.read"], perms["namespaces.read"])
	fixture.bind(t, "users", viewer.ID, 1, viewerRole.ID)
	viewerToken := fixture.login(t, "clusterviewer", rbacTestPassword)

	clusterRequest(t, fixture, http.MethodGet, "/clusters", viewerToken, nil, http.StatusOK)
	clusterRequest(t, fixture, http.MethodGet, "/clusters/"+cluster.ID+"/namespaces", viewerToken, nil, http.StatusOK)
	clusterRequest(t, fixture, http.MethodDelete, "/clusters/"+cluster.ID+"/namespaces/payment-qa", viewerToken, nil, http.StatusForbidden)
	clusterRequest(t, fixture, http.MethodDelete, "/clusters/"+cluster.ID, viewerToken, model.ClusterDeleteInput{Version: cluster.Version}, http.StatusForbidden)

	// 9. Delete business namespace and unbind cluster, then verify audit logs
	clusterRequest(t, fixture, http.MethodDelete, "/clusters/"+cluster.ID+"/namespaces/payment-qa", fixture.token, nil, http.StatusOK)
	synced := rbacDecode[model.Cluster](t, clusterRequest(t, fixture, http.MethodPost, "/clusters/"+cluster.ID+"/sync", fixture.token, nil, http.StatusOK))
	clusterRequest(t, fixture, http.MethodDelete, "/clusters/"+cluster.ID, fixture.token, model.ClusterDeleteInput{Version: synced.Version}, http.StatusOK)

	var auditCount int
	if err := fixture.pool.QueryRowContext(
		t.Context(),
		"SELECT count(*) FROM rbac_audit_logs WHERE action IN ('clusters.create', 'namespaces.create', 'namespaces.delete', 'clusters.delete')",
	).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 4 {
		t.Fatalf("expected 4 cluster/namespace audit logs, got %d", auditCount)
	}
}
