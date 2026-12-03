package kubeclient

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestDrainNodeAndUpdateMetadata(t *testing.T) {
	isCtrl := true
	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: "worker-1", Labels: map[string]string{"role": "app"}},
	}
	dsPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "fluentd-1",
			Namespace: "kube-system",
			OwnerReferences: []metav1.OwnerReference{
				{Kind: "DaemonSet", Name: "fluentd", Controller: &isCtrl},
			},
		},
		Spec: corev1.PodSpec{NodeName: "worker-1"},
	}
	appPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "api-1",
			Namespace: "default",
			OwnerReferences: []metav1.OwnerReference{
				{Kind: "ReplicaSet", Name: "api-rs", Controller: &isCtrl},
			},
		},
		Spec: corev1.PodSpec{
			NodeName: "worker-1",
			Volumes: []corev1.Volume{
				{Name: "tmp", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
			},
		},
	}

	oldPoll := drainPollInterval
	drainPollInterval = 10 * time.Millisecond
	defer func() { drainPollInterval = oldPoll }()

	client := fake.NewClientset(node, dsPod, appPod)
	// 模拟真实 APIServer：Eviction 成功后从 tracker 删除 Pod
	client.PrependReactor("create", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if action.GetSubresource() != "eviction" {
			return false, nil, nil
		}
		ca, ok := action.(k8stesting.CreateAction)
		if !ok {
			return false, nil, nil
		}
		metaObj, ok := ca.GetObject().(metav1.Object)
		if !ok {
			return false, nil, nil
		}
		_ = client.Tracker().Delete(corev1.SchemeGroupVersion.WithResource("pods"), action.GetNamespace(), metaObj.GetName())
		return true, ca.GetObject(), nil
	})

	// 1. Blocks if IgnoreDaemonSets is false (and rolls back cordon!)
	if _, err := DrainNode(context.Background(), client, "worker-1", DrainNodeOptions{IgnoreDaemonSets: false}); !errors.Is(err, ErrDrainBlocked) {
		t.Fatalf("expected ErrDrainBlocked for DaemonSet pod, got %v", err)
	}
	if n, err := client.CoreV1().Nodes().Get(context.Background(), "worker-1", metav1.GetOptions{}); err != nil || n.Spec.Unschedulable {
		t.Fatalf("expected node cordon to roll back after precheck block, unschedulable=%v err=%v", n.Spec.Unschedulable, err)
	}

	// 2. Blocks if emptyDir pod exists and DeleteEmptyDirData is false
	if _, err := DrainNode(context.Background(), client, "worker-1", DrainNodeOptions{IgnoreDaemonSets: true, DeleteEmptyDirData: false}); !errors.Is(err, ErrDrainBlocked) {
		t.Fatalf("expected ErrDrainBlocked for emptyDir pod, got %v", err)
	}

	// 3. Succeeds when IgnoreDaemonSets + DeleteEmptyDirData are enabled
	res, err := DrainNode(context.Background(), client, "worker-1", DrainNodeOptions{
		IgnoreDaemonSets:   true,
		DeleteEmptyDirData: true,
	})
	if err != nil {
		t.Fatalf("DrainNode failed: %v", err)
	}
	if !res.Cordoned || len(res.SkippedPods) != 1 || len(res.EvictedPods) != 1 || len(res.FailedPods) != 0 {
		t.Fatalf("unexpected drain result: %+v", res)
	}

	// 4. UpdateNodeMetadata rejects invalid taint effect
	badTaints := []NodeTaint{{Key: "gpu", Value: "a100", Effect: "InvalidEffect"}}
	if _, err := UpdateNodeMetadata(context.Background(), client, "worker-1", nil, &badTaints); !errors.Is(err, ErrInvalidNodeTaint) {
		t.Fatalf("expected ErrInvalidNodeTaint, got %v", err)
	}

	// 5. UpdateNodeMetadata updates labels & taints cleanly
	newLabels := map[string]string{"role": "gpu", "tier": "inference"}
	newTaints := []NodeTaint{{Key: "gpu", Value: "a100", Effect: "NoSchedule"}}
	updated, err := UpdateNodeMetadata(context.Background(), client, "worker-1", &newLabels, &newTaints)
	if err != nil {
		t.Fatalf("UpdateNodeMetadata failed: %v", err)
	}
	if updated.Labels["tier"] != "inference" || len(updated.Taints) != 1 || updated.Taints[0].Key != "gpu" {
		t.Fatalf("unexpected updated node: %+v", updated)
	}
}

func TestParseMultiDocYAMLAndResourceCRUD(t *testing.T) {
	multiYAML := `apiVersion: v1
kind: ConfigMap
metadata:
  name: app-cfg
data:
  ENV: prod
---
apiVersion: v1
kind: Service
metadata:
  name: app-svc
spec:
  ports:
    - port: 80
`
	objs, err := ParseMultiDocYAML(multiYAML)
	if err != nil {
		t.Fatalf("ParseMultiDocYAML failed: %v", err)
	}
	if len(objs) != 2 || objs[0].GetKind() != "ConfigMap" || objs[1].GetKind() != "Service" {
		t.Fatalf("unexpected parsed docs: %+v", objs)
	}

	if _, err := ParseMultiDocYAML("kind: ConfigMap\nmetadata:\n  name: no-version\n"); !errors.Is(err, ErrInvalidYAMLPayload) {
		t.Fatalf("expected ErrInvalidYAMLPayload for missing apiVersion, got %v", err)
	}

	// Resource CRUD: ConfigMap & Secret KV update + Service delete
	client := fake.NewClientset(
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "cfg", Namespace: "default"}, Data: map[string]string{"a": "1"}},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "sec", Namespace: "default"}, Data: map[string][]byte{"k": []byte("old")}},
		&corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "svc", Namespace: "default"}, Spec: corev1.ServiceSpec{ClusterIP: "10.96.0.10"}},
	)

	cm, err := UpdateConfigMapData(context.Background(), client, "default", "cfg", map[string]string{"a": "2", "b": "3"})
	if err != nil || cm.Data["a"] != "2" || cm.Data["b"] != "3" {
		t.Fatalf("UpdateConfigMapData failed: cm=%+v err=%v", cm, err)
	}

	sec, err := UpdateSecretData(context.Background(), client, "default", "sec", map[string]string{"token": "xyz"})
	if err != nil || sec.DataCount != 1 {
		t.Fatalf("UpdateSecretData failed: sec=%+v err=%v", sec, err)
	}

	if err := DeleteService(context.Background(), client, "default", "svc"); err != nil {
		t.Fatalf("DeleteService failed: %v", err)
	}
}

func TestDrainNode_RetriesPDBAndWaitsForTermination(t *testing.T) {
	oldRetry, oldPoll := drainPDBRetryInterval, drainPollInterval
	drainPDBRetryInterval = 15 * time.Millisecond
	drainPollInterval = 10 * time.Millisecond
	defer func() {
		drainPDBRetryInterval = oldRetry
		drainPollInterval = oldPoll
	}()

	isCtrl := true
	node := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "worker-2"}}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "web-1",
			Namespace: "default",
			OwnerReferences: []metav1.OwnerReference{
				{Kind: "ReplicaSet", Name: "web-rs", Controller: &isCtrl},
			},
		},
		Spec: corev1.PodSpec{NodeName: "worker-2"},
	}
	client := fake.NewClientset(node, pod)

	var attempts atomic.Int32
	client.PrependReactor("create", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if action.GetSubresource() != "eviction" {
			return false, nil, nil
		}
		if attempts.Add(1) <= 2 {
			return true, nil, apierrors.NewTooManyRequests("Cannot evict pod as it would violate the pod's disruption budget.", 1)
		}
		// 延迟 30ms 再删除 Pod，验证 DrainNode 确实在等待 Pod 终止
		go func() {
			time.Sleep(30 * time.Millisecond)
			_ = client.Tracker().Delete(corev1.SchemeGroupVersion.WithResource("pods"), "default", "web-1")
		}()
		return true, action.(k8stesting.CreateAction).GetObject(), nil
	})

	res, err := DrainNode(context.Background(), client, "worker-2", DrainNodeOptions{TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("DrainNode failed: %v", err)
	}
	if attempts.Load() != 3 {
		t.Fatalf("expected 3 eviction attempts (2 PDB 429s + 1 success), got %d", attempts.Load())
	}
	if len(res.EvictedPods) != 1 || len(res.FailedPods) != 0 {
		t.Fatalf("unexpected drain result: %+v", res)
	}
	if _, getErr := client.CoreV1().Pods("default").Get(context.Background(), "web-1", metav1.GetOptions{}); !apierrors.IsNotFound(getErr) {
		t.Fatalf("expected pod to be completely terminated before DrainNode returned, getErr=%v", getErr)
	}
}

func TestApplySecretYAML_RejectsTransientGetError(t *testing.T) {
	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "prod-secret", Namespace: "default", ResourceVersion: "10"},
		Data:       map[string][]byte{"db_pass": []byte("super-secret-value")},
	}
	client := fake.NewClientset(sec)

	var updated atomic.Bool
	client.PrependReactor("get", "secrets", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewInternalError(errors.New("transient apiserver timeout"))
	})
	client.PrependReactor("update", "secrets", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		updated.Store(true)
		return false, nil, nil
	})

	yamlDoc := `apiVersion: v1
kind: Secret
metadata:
  name: prod-secret
  namespace: default
  resourceVersion: "10"
stringData:
  db_pass: "***REDACTED***"
`
	if _, err := ApplySecretYAML(context.Background(), client, "default", "prod-secret", yamlDoc); err == nil {
		t.Fatalf("expected ApplySecretYAML to fail when Get returns transient error")
	}
	if updated.Load() {
		t.Fatalf("ApplySecretYAML must NOT call Update when Get fails (risk of overwriting secret with ***REDACTED***)")
	}
}

func TestDrainNode_NoSemaphoreStarvationAndUsesListNotGet(t *testing.T) {
	oldRetry, oldPoll := drainPDBRetryInterval, drainPollInterval
	drainPDBRetryInterval = 200 * time.Millisecond
	drainPollInterval = 15 * time.Millisecond
	defer func() {
		drainPDBRetryInterval = oldRetry
		drainPollInterval = oldPoll
	}()

	isCtrl := true
	node := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "worker-starve"}}
	objs := []runtime.Object{node}
	// 8 PDB-blocked pods (equal to maxConcurrentEvictions) + 4 normal pods
	for i := 0; i < maxConcurrentEvictions; i++ {
		objs = append(objs, &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      fmt.Sprintf("pdb-%d", i),
				Namespace: "default",
				OwnerReferences: []metav1.OwnerReference{
					{Kind: "ReplicaSet", Name: "pdb-rs", Controller: &isCtrl},
				},
			},
			Spec: corev1.PodSpec{NodeName: "worker-starve"},
		})
	}
	for i := 0; i < 4; i++ {
		objs = append(objs, &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      fmt.Sprintf("ok-%d", i),
				Namespace: "default",
				OwnerReferences: []metav1.OwnerReference{
					{Kind: "ReplicaSet", Name: "ok-rs", Controller: &isCtrl},
				},
			},
			Spec: corev1.PodSpec{NodeName: "worker-starve"},
		})
	}
	// Pod on another node to verify Go-side nodeName filter in checkPending
	objs = append(objs, &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "other-node-pod", Namespace: "default"},
		Spec:       corev1.PodSpec{NodeName: "worker-other"},
	})

	client := fake.NewClientset(objs...)

	var okEvicted atomic.Int32
	var podGetCalls atomic.Int32
	client.PrependReactor("get", "pods", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		podGetCalls.Add(1)
		return false, nil, nil
	})
	client.PrependReactor("create", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if action.GetSubresource() != "eviction" {
			return false, nil, nil
		}
		metaObj := action.(k8stesting.CreateAction).GetObject().(metav1.Object)
		if strings.HasPrefix(metaObj.GetName(), "pdb-") {
			return true, nil, apierrors.NewTooManyRequests("pdb blocked", 1)
		}
		okEvicted.Add(1)
		_ = client.Tracker().Delete(corev1.SchemeGroupVersion.WithResource("pods"), action.GetNamespace(), metaObj.GetName())
		return true, action.(k8stesting.CreateAction).GetObject(), nil
	})

	// Short timeout: PDB pods will sleep 200ms and timeout, while ok-* pods MUST finish well before timeout
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	res, err := DrainNode(ctx, client, "worker-starve", DrainNodeOptions{TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("DrainNode returned unexpected error: %v", err)
	}
	if okEvicted.Load() != 4 {
		t.Fatalf("expected all 4 non-PDB pods to be evicted without semaphore starvation, got %d", okEvicted.Load())
	}
	if len(res.EvictedPods) != 4 {
		t.Fatalf("expected 4 evicted pods, got %+v", res.EvictedPods)
	}
	if len(res.FailedPods) != maxConcurrentEvictions {
		t.Fatalf("expected %d PDB-blocked failed pods, got %d", maxConcurrentEvictions, len(res.FailedPods))
	}
	if podGetCalls.Load() != 0 {
		t.Fatalf("expected checkPending to use List instead of per-pod Get, got %d Get calls", podGetCalls.Load())
	}
}

func TestUpdateNodeMetadata_ProtectsSystemLabelsAndTaintsAndDeduplicates(t *testing.T) {
	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name: "worker-sec",
			Labels: map[string]string{
				"kubernetes.io/hostname":         "real-host",
				"node-role.kubernetes.io/worker": "",
				"topology.kubernetes.io/zone":    "us-east-1a",
				"custom-old":                     "old-val",
			},
		},
		Spec: corev1.NodeSpec{
			Taints: []corev1.Taint{
				{Key: "node.kubernetes.io/unschedulable", Effect: corev1.TaintEffectNoSchedule},
			},
		},
	}
	client := fake.NewClientset(node)

	labels := map[string]string{
		"kubernetes.io/hostname":                "spoofed-host",
		"node-role.kubernetes.io/control-plane": "true",
		"env":                                   "prod",
	}
	taints := []NodeTaint{
		{Key: "node.kubernetes.io/unschedulable", Value: "spoof", Effect: "NoSchedule"},
		{Key: "node.kubernetes.io/not-ready", Value: "fake", Effect: "NoExecute"},
		{Key: "gpu", Value: "a100", Effect: "NoSchedule"},
		{Key: "gpu", Value: "h100", Effect: "NoSchedule"}, // duplicate Key+Effect
		{Key: "gpu", Value: "h100", Effect: "NoExecute"},  // different Effect -> kept
	}

	summary, err := UpdateNodeMetadata(context.Background(), client, "worker-sec", &labels, &taints)
	if err != nil {
		t.Fatalf("UpdateNodeMetadata failed: %v", err)
	}
	if summary.Labels["kubernetes.io/hostname"] != "real-host" {
		t.Fatalf("protected label was overwritten: %+v", summary.Labels)
	}
	if _, injected := summary.Labels["node-role.kubernetes.io/control-plane"]; injected {
		t.Fatalf("protected system label should not be injectable: %+v", summary.Labels)
	}
	if summary.Labels["env"] != "prod" {
		t.Fatalf("expected custom label env=prod, got %+v", summary.Labels)
	}
	if _, oldExists := summary.Labels["custom-old"]; oldExists {
		t.Fatalf("expected removed custom label to be cleared, got %+v", summary.Labels)
	}

	// Expected taints: gpu:NoSchedule (deduped to h100), gpu:NoExecute, and preserved node.kubernetes.io/unschedulable (empty value)
	if len(summary.Taints) != 3 {
		t.Fatalf("expected 3 taints (2 deduped user + 1 preserved system), got %+v", summary.Taints)
	}
	var sawSys, sawFakeSys, sawGPUNoSched, sawGPUNoExec bool
	for _, tt := range summary.Taints {
		switch {
		case tt.Key == "node.kubernetes.io/unschedulable" && tt.Value == "":
			sawSys = true
		case tt.Key == "node.kubernetes.io/not-ready":
			sawFakeSys = true
		case tt.Key == "gpu" && tt.Effect == "NoSchedule" && tt.Value == "h100":
			sawGPUNoSched = true
		case tt.Key == "gpu" && tt.Effect == "NoExecute":
			sawGPUNoExec = true
		}
	}
	if !sawSys || sawFakeSys || !sawGPUNoSched || !sawGPUNoExec {
		t.Fatalf("unexpected merged taints: %+v", summary.Taints)
	}
}

func TestApplyUnstructuredObjects_RemovesReadOnlyMetadataFields(t *testing.T) {
	scheme := runtime.NewScheme()
	dynClient := dynamicfake.NewSimpleDynamicClient(scheme)

	var appliedObj *unstructured.Unstructured
	dynClient.PrependReactor("patch", "configmaps", func(action k8stesting.Action) (bool, runtime.Object, error) {
		pa := action.(k8stesting.PatchAction)
		obj := &unstructured.Unstructured{}
		if err := obj.UnmarshalJSON(pa.GetPatch()); err != nil {
			return true, nil, err
		}
		appliedObj = obj
		return true, obj, nil
	})

	mapper := apimeta.NewDefaultRESTMapper([]schema.GroupVersion{{Group: "", Version: "v1"}})
	mapper.Add(schema.GroupVersionKind{Group: "", Version: "v1", Kind: "ConfigMap"}, apimeta.RESTScopeNamespace)

	rawYAML := `apiVersion: v1
kind: ConfigMap
metadata:
  name: test-cm
  namespace: default
  resourceVersion: "12345"
  uid: "abc-uid"
  creationTimestamp: "2026-01-01T00:00:00Z"
  generation: 3
  selfLink: "/api/v1/namespaces/default/configmaps/test-cm"
  managedFields:
    - manager: kubectl
data:
  key: val
status:
  phase: Active
`
	objs, err := ParseMultiDocYAML(rawYAML)
	if err != nil {
		t.Fatalf("ParseMultiDocYAML failed: %v", err)
	}

	_, err = applyUnstructuredObjects(context.Background(), dynClient, mapper, objs, "default", false, nil)
	if err != nil {
		t.Fatalf("applyUnstructuredObjects failed: %v", err)
	}
	if appliedObj == nil {
		t.Fatalf("expected patch reactor to capture applied object")
	}
	metaMap, _, _ := unstructured.NestedMap(appliedObj.Object, "metadata")
	for _, field := range []string{"managedFields", "resourceVersion", "uid", "creationTimestamp", "generation", "selfLink"} {
		if _, exists := metaMap[field]; exists {
			t.Fatalf("expected metadata.%s to be removed, still present in %+v", field, metaMap)
		}
	}
	if _, exists := appliedObj.Object["status"]; exists {
		t.Fatalf("expected status to be removed")
	}
}
