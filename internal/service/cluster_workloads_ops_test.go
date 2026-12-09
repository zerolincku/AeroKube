package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func setupWorkloadOpsTestService(t *testing.T, objs ...runtime.Object) (*ClusterService, *fake.Clientset, string, context.Context) {
	t.Helper()
	fakeK8s := fake.NewClientset(objs...)
	mgr := kubeclient.NewManager(5*time.Second, func(raw []byte, proxyURL string, insecure bool, timeout time.Duration) (kubernetes.Interface, string, error) {
		_, url, err := kubeclient.ParseAndValidateKubeconfig(raw, proxyURL, insecure, timeout)
		if err != nil {
			return nil, "", err
		}
		return fakeK8s, url, nil
	})
	store := newMemoryClusterStore()
	svc, err := NewClusterService(store, ClusterOptions{
		EncryptionKey: "unit-test-secret-key",
		ClientManager: mgr,
	})
	if err != nil {
		t.Fatal(err)
	}
	kubeconfig := `apiVersion: v1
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
	enc, err := svc.cipher.Encrypt([]byte(kubeconfig))
	if err != nil {
		t.Fatal(err)
	}
	created, err := store.Create(ctx, model.Cluster{
		Code:                "dev-ops",
		Name:                "Dev Ops",
		Environment:         "dev",
		Enabled:             true,
		Status:              "ready",
		KubeconfigEncrypted: enc,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return svc, fakeK8s, created.ID, ctx
}

func TestClusterServiceWorkloadOpsAndMappers(t *testing.T) {
	depUID := types.UID("dep-svc-1")
	rsUID := types.UID("rs-svc-1")
	stsUID := types.UID("sts-svc-1")
	isCtrl := true
	replicas := int32(2)

	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default", UID: depUID},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web"}},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "nginx", Image: "nginx:1.26"}}},
			},
		},
	}
	rs := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{Name: "web-rs1", Namespace: "default", UID: rsUID, Labels: map[string]string{"app": "web"}, OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: "web", UID: depUID, Controller: &isCtrl}}},
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "web-pod-1", Namespace: "default", Labels: map[string]string{"app": "web"}, OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "web-rs1", UID: rsUID, Controller: &isCtrl}}},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "nginx", Image: "nginx:1.26"}}},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning},
	}
	ev := &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: "ev-web", Namespace: "default"},
		InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "web-pod-1"},
		Type:           "Normal",
		Reason:         "Started",
		Message:        "Started container",
	}

	crData, _ := json.Marshal(map[string]any{
		"spec": map[string]any{
			"template": corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "db", Image: "postgres:16"}}},
			},
		},
	})
	sts := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "pg", Namespace: "default", UID: stsUID},
		Spec: appsv1.StatefulSetSpec{
			Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "db", Image: "postgres:17"}}}},
		},
		Status: appsv1.StatefulSetStatus{CurrentRevision: "pg-r2"},
	}
	cr1 := &appsv1.ControllerRevision{
		ObjectMeta: metav1.ObjectMeta{Name: "pg-r1", Namespace: "default", OwnerReferences: []metav1.OwnerReference{{Kind: "StatefulSet", Name: "pg", UID: stsUID, Controller: &isCtrl}}},
		Revision:   1,
		Data:       runtime.RawExtension{Raw: crData},
	}
	cr2 := &appsv1.ControllerRevision{
		ObjectMeta: metav1.ObjectMeta{Name: "pg-r2", Namespace: "default", OwnerReferences: []metav1.OwnerReference{{Kind: "StatefulSet", Name: "pg", UID: stsUID, Controller: &isCtrl}}},
		Revision:   2,
		Data:       runtime.RawExtension{Raw: crData},
	}

	jobDone := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "job-done", Namespace: "default"},
		Spec:       batchv1.JobSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "job", Image: "busybox"}}}}},
		Status:     batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}},
	}

	svc, fakeK8s, cid, ctx := setupWorkloadOpsTestService(t, dep, rs, pod, ev, sts, cr1, cr2, jobDone)

	// 1. ListWorkloadPods & ListWorkloadEvents
	podsPage, err := svc.ListWorkloadPods(ctx, cid, "default", "deployments", "web", model.PodQuery{})
	if err != nil || podsPage.Total != 1 || podsPage.Items[0].Name != "web-pod-1" {
		t.Fatalf("unexpected ListWorkloadPods: %+v err=%v", podsPage, err)
	}
	evPage, err := svc.ListWorkloadEvents(ctx, cid, "default", "deployments", "web", model.EventQuery{InvolvedKind: "Pod"})
	if err != nil || evPage.Total != 1 || evPage.Items[0].Reason != "Started" {
		t.Fatalf("unexpected ListWorkloadEvents: %+v err=%v", evPage, err)
	}

	// 2. ListWorkloadRevisions & RollbackWorkload (StatefulSet)
	revs, err := svc.ListWorkloadRevisions(ctx, cid, "default", "statefulsets", "pg")
	if err != nil || len(revs) != 2 || revs[0].PodTemplateYAML == "" {
		t.Fatalf("unexpected ListWorkloadRevisions: %+v err=%v", revs, err)
	}
	rolled, err := svc.RollbackWorkload(ctx, cid, "default", "statefulsets", "pg", model.WorkloadRollbackInput{Revision: 1})
	if err != nil || rolled.Images[0] != "postgres:16" {
		t.Fatalf("unexpected RollbackWorkload: %+v err=%v", rolled, err)
	}

	// 3. QuickUpdateWorkload
	newRep := int32(3)
	qu, err := svc.QuickUpdateWorkload(ctx, cid, "default", "deployments", "web", model.QuickUpdateWorkloadInput{
		Replicas:   &newRep,
		Containers: []model.WorkloadQuickContainerUpdate{{Name: "nginx", Image: "nginx:1.27"}},
	})
	if err != nil || qu.DesiredReplicas != 3 || qu.Containers[0].Image != "nginx:1.27" {
		t.Fatalf("unexpected QuickUpdateWorkload: %+v err=%v", qu, err)
	}

	// 4. DryRun ApplyWorkloadYAMLWithDryRun
	dryYAML := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
  namespace: default
spec:
  replicas: 7
  selector:
    matchLabels:
      app: web
  template:
    metadata:
      labels:
        app: web
    spec:
      containers:
        - name: nginx
          image: nginx:1.28
`
	preview, err := svc.ApplyWorkloadYAMLWithDryRun(ctx, cid, "default", "deployments", "web", model.ResourceYAMLInput{YAML: dryYAML, DryRun: true})
	if err != nil || preview.DesiredReplicas != 7 {
		t.Fatalf("unexpected DryRun workload apply: %+v err=%v", preview, err)
	}

	// 5. CleanupJobs & RerunJob
	if rerun, err := svc.RerunJob(ctx, cid, "default", "job-done"); err != nil || rerun.Kind != "jobs" {
		t.Fatalf("unexpected RerunJob: %+v err=%v", rerun, err)
	}
	cleaned, err := svc.CleanupJobs(ctx, cid, "default", model.JobCleanupInput{Statuses: []string{"completed"}})
	if err != nil || cleaned.DeletedCount != 1 {
		t.Fatalf("unexpected CleanupJobs: %+v err=%v", cleaned, err)
	}

	// 6. EvictPod PDB 429 mapping -> HTTP 409 PDB_BLOCKED
	fakeK8s.PrependReactor("create", "pods/eviction", func(action k8stesting.Action) (bool, runtime.Object, error) {
		ca := action.(k8stesting.CreateActionImpl)
		evObj := ca.Object.(*policyv1.Eviction)
		if evObj.Name == "pdb-blocked" {
			return true, nil, apierrors.NewTooManyRequests("pdb violation", 1)
		}
		return true, evObj, nil
	})
	if res, err := svc.EvictPod(ctx, cid, "default", "web-pod-1"); err != nil || !res.Evicted {
		t.Fatalf("EvictPod failed: %+v err=%v", res, err)
	}
	_, err = svc.EvictPod(ctx, cid, "default", "pdb-blocked")
	var appErr *response.AppError
	if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusConflict || appErr.Code != "PDB_BLOCKED" {
		t.Fatalf("expected 409 PDB_BLOCKED, got %v", err)
	}

	// 7. ToModelWorkloadTopology preserves Truncated
	topo := ToModelWorkloadTopology(kubeclient.WorkloadTopology{RootID: "r", Truncated: true})
	if !topo.Truncated || topo.RootID != "r" {
		t.Fatalf("expected Truncated=true on mapped topology, got %+v", topo)
	}
}
