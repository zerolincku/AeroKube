package service

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/pkg/kubeclient"

	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
)

type diagMemoryStore struct {
	*memoryClusterStore
	scopes      map[string][]model.RoleClusterScope
	sshProfiles map[string]model.NodeSSHProfileRecord
}

func newDiagMemoryStore() *diagMemoryStore {
	return &diagMemoryStore{
		memoryClusterStore: newMemoryClusterStore(),
		scopes:             make(map[string][]model.RoleClusterScope),
		sshProfiles:        make(map[string]model.NodeSSHProfileRecord),
	}
}

func (s *diagMemoryStore) ListRoleClusterScopes(_ context.Context, roleID string) ([]model.RoleClusterScope, error) {
	return s.scopes[roleID], nil
}

func (s *diagMemoryStore) ReplaceRoleClusterScopes(_ context.Context, roleID string, rules []model.RoleClusterScopeRuleInput, _ map[string]any) ([]model.RoleClusterScope, error) {
	var out []model.RoleClusterScope
	for _, r := range rules {
		out = append(out, model.RoleClusterScope{RoleID: roleID, ClusterID: r.ClusterID, Namespace: r.Namespace, AccessLevel: r.AccessLevel})
	}
	s.scopes[roleID] = out
	return out, nil
}

func (s *diagMemoryStore) ListUserClusterScopes(_ context.Context, userID string) (bool, []model.RoleClusterScope, error) {
	if userID == "admin-uid" {
		return true, nil, nil
	}
	return false, s.scopes[userID], nil
}

func (s *diagMemoryStore) GetNodeSSHProfile(_ context.Context, clusterID, nodeName string) (model.NodeSSHProfileRecord, error) {
	rec, ok := s.sshProfiles[clusterID+"/"+nodeName]
	if !ok {
		return model.NodeSSHProfileRecord{}, repository.ErrNodeSSHProfileNotFound
	}
	return rec, nil
}

func (s *diagMemoryStore) UpsertNodeSSHProfile(_ context.Context, rec model.NodeSSHProfileRecord) error {
	key := rec.ClusterID + "/" + rec.NodeName
	if existing, ok := s.sshProfiles[key]; ok && rec.HostKeyFingerprint == "" {
		rec.HostKeyFingerprint = existing.HostKeyFingerprint
	}
	s.sshProfiles[key] = rec
	return nil
}

func (s *diagMemoryStore) DeleteNodeSSHProfile(_ context.Context, clusterID, nodeName string) error {
	delete(s.sshProfiles, clusterID+"/"+nodeName)
	return nil
}

func makeCertKubeconfig(t *testing.T) string {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(42),
		Subject:      pkix.Name{CommonName: "diag-client"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(15 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	_ = certPEM
	return `apiVersion: v1
kind: Config
current-context: local
clusters:
  - name: local
    cluster:
      server: https://127.0.0.1:6443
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

func TestDiagnosticsEventsNodeAndNamespaceService(t *testing.T) {
	isCtrl := true
	fakeK8s := fake.NewClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: types.UID("uid-diag-1")}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-a"}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-b"}},
		&corev1.Node{
			ObjectMeta: metav1.ObjectMeta{Name: "node-1"},
			Status: corev1.NodeStatus{
				NodeInfo:   corev1.NodeSystemInfo{KubeletVersion: "v1.31.2"},
				Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
			},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:            "web-0",
				Namespace:       "team-a",
				OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "web-rs", Controller: &isCtrl}},
			},
			Spec: corev1.PodSpec{NodeName: "node-1"},
		},
		&policyv1.PodDisruptionBudget{
			ObjectMeta: metav1.ObjectMeta{Name: "web-pdb", Namespace: "team-a"},
		},
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "ev-node", Namespace: "default"},
			InvolvedObject: corev1.ObjectReference{Kind: "Node", Name: "node-1"},
			Type:           "Normal",
			Reason:         "NodeReady",
			Message:        "Node node-1 status is now: NodeReady",
		},
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "ev-team-a", Namespace: "team-a"},
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "web-0", Namespace: "team-a"},
			Type:           "Warning",
			Reason:         "BackOff",
			Message:        "Back-off restarting failed container",
		},
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "ev-team-b", Namespace: "team-b"},
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "secret-pod", Namespace: "team-b"},
			Type:           "Normal",
			Reason:         "Scheduled",
			Message:        "Successfully assigned team-b/secret-pod",
		},
	)

	mgr := kubeclient.NewManager(5*time.Second, func(raw []byte, proxy string, insecure bool, timeout time.Duration) (kubernetes.Interface, string, error) {
		_, serverURL, err := kubeclient.ParseAndValidateKubeconfig(raw, proxy, insecure, timeout)
		if err != nil {
			return nil, "", err
		}
		return fakeK8s, serverURL, nil
	})
	defer mgr.Close()

	store := newDiagMemoryStore()
	svc, err := NewClusterService(store, ClusterOptions{EncryptionKey: "unit-test-secret-key", ClientManager: mgr})
	if err != nil {
		t.Fatal(err)
	}

	adminCtx := model.WithUser(context.Background(), model.UserContext{UserID: "admin-uid", Username: "admin", Role: "superadmin"})
	created, err := svc.Create(adminCtx, model.ClusterCreateInput{
		Code: "diag-cluster", Name: "Diag Cluster", Environment: "dev", Kubeconfig: makeCertKubeconfig(t),
	})
	if err != nil {
		t.Fatalf("Create cluster failed: %v", err)
	}

	// Restricted user: read/write only on team-a
	store.scopes["team-a-uid"] = []model.RoleClusterScope{
		{ClusterID: created.ID, Namespace: "team-a", AccessLevel: "write"},
	}
	teamACtx := model.WithUser(context.Background(), model.UserContext{UserID: "team-a-uid", Username: "alice"})

	// 1. ListNodeEvents works for namespace-restricted user without namespace-scope rejection
	nodeEvs, err := svc.ListNodeEvents(teamACtx, created.ID, "node-1", model.EventQuery{})
	if err != nil || nodeEvs.Total != 1 || nodeEvs.Items[0].Reason != "NodeReady" {
		t.Fatalf("ListNodeEvents failed for restricted user: err=%v res=%+v", err, nodeEvs)
	}

	// 2. ListClusterEvents filters team-b out for team-a-uid, keeps team-a & Node events
	scopedEvs, err := svc.ListClusterEvents(teamACtx, created.ID, model.ClusterEventQuery{})
	if err != nil || scopedEvs.Total != 2 {
		t.Fatalf("ListClusterEvents scope filter failed: err=%v res=%+v", err, scopedEvs)
	}
	for _, ev := range scopedEvs.Items {
		if ev.Namespace == "team-b" {
			t.Fatalf("restricted user leaked team-b event: %+v", ev)
		}
	}
	if _, err := svc.ListClusterEvents(teamACtx, created.ID, model.ClusterEventQuery{Namespace: "team-b"}); err == nil {
		t.Fatalf("expected forbidden when restricted user explicitly queries team-b events")
	}

	// Unrestricted sees all 3
	allEvs, err := svc.ListClusterEvents(adminCtx, created.ID, model.ClusterEventQuery{})
	if err != nil || allEvs.Total != 3 {
		t.Fatalf("expected 3 events for admin, got err=%v total=%d", err, allEvs.Total)
	}

	// 3. GetClusterDiagnostics
	diag, err := svc.GetClusterDiagnostics(adminCtx, created.ID)
	if err != nil {
		t.Fatalf("GetClusterDiagnostics failed: %v", err)
	}
	if diag.ClusterID != created.ID || diag.NodeCount != 1 || diag.PodCount != 1 || len(diag.Checks) != 8 {
		t.Fatalf("unexpected diagnostics: %+v", diag)
	}

	// 4. PreviewNodeDrain & ApplyNodeYAML
	preview, err := svc.PreviewNodeDrain(adminCtx, created.ID, "node-1")
	if err != nil || preview.TotalPods != 1 || preview.EvictablePods != 1 {
		t.Fatalf("PreviewNodeDrain failed: err=%v preview=%+v", err, preview)
	}
	nodeDetail, err := svc.ApplyNodeYAML(adminCtx, created.ID, "node-1", model.ResourceYAMLInput{
		YAML: "apiVersion: v1\nkind: Node\nmetadata:\n  name: node-1\n  labels:\n    env: staging\n",
	})
	if err != nil || nodeDetail.Labels["env"] != "staging" {
		t.Fatalf("ApplyNodeYAML failed: err=%v detail=%+v", err, nodeDetail)
	}

	// 5. ResetNodeSSHHostKey clears host_key_fingerprint while keeping saved profile
	store.sshProfiles[created.ID+"/node-1"] = model.NodeSSHProfileRecord{
		ClusterID: created.ID, NodeName: "node-1", Host: "10.0.0.5", Port: 22, Username: "ops",
		AuthType: "password", SecretEncrypted: "cipher", HostKeyFingerprint: "SHA256:old-fp",
	}
	resetProf, err := svc.ResetNodeSSHHostKey(adminCtx, created.ID, "node-1")
	if err != nil {
		t.Fatalf("ResetNodeSSHHostKey failed: %v", err)
	}
	if !resetProf.Saved || !resetProf.HasSecret || resetProf.HostKeyFingerprint != "" {
		t.Fatalf("unexpected reset profile: %+v", resetProf)
	}
	if store.sshProfiles[created.ID+"/node-1"].HostKeyFingerprint != "" {
		t.Fatalf("expected stored HostKeyFingerprint to be cleared")
	}

	// 6. Namespace summary, PSA & YAML (accessible to team-a writer!)
	nsSum, err := svc.GetNamespaceSummary(teamACtx, created.ID, "team-a")
	if err != nil || nsSum.Pods.Total != 1 {
		t.Fatalf("GetNamespaceSummary failed: err=%v sum=%+v", err, nsSum)
	}
	mode := "restricted"
	psaNS, err := svc.UpdateNamespacePSA(teamACtx, created.ID, "team-a", model.NamespacePSAInput{Enforce: &mode})
	if err != nil || psaNS.PSALabels[kubeclient.PSALabelPrefix+"enforce"] != "restricted" {
		t.Fatalf("UpdateNamespacePSA failed: err=%v detail=%+v", err, psaNS)
	}
	if _, err := svc.UpdateNamespacePSA(teamACtx, created.ID, "team-b", model.NamespacePSAInput{Enforce: &mode}); err == nil {
		t.Fatalf("expected forbidden for team-a writer updating team-b PSA")
	}
	badMode := "invalid"
	if _, err := svc.UpdateNamespacePSA(teamACtx, created.ID, "team-a", model.NamespacePSAInput{Enforce: &badMode}); err == nil {
		t.Fatalf("expected validation error for invalid PSA mode")
	}
	if _, err := svc.ApplyNamespaceYAML(teamACtx, created.ID, "team-a", model.ResourceYAMLInput{
		YAML:   "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: team-a\n  labels:\n    team: alpha\n",
		DryRun: true,
	}); err != nil {
		t.Fatalf("ApplyNamespaceYAML dryRun failed: %v", err)
	}
	if _, err := svc.ApplyNamespaceYAML(teamACtx, created.ID, "team-b", model.ResourceYAMLInput{
		YAML: "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: team-b\n",
	}); err == nil {
		t.Fatalf("expected forbidden for team-a writer applying team-b YAML")
	}
}
