package kubeclient

import (
	"context"
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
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

	client := fake.NewClientset(node, dsPod, appPod)

	// 1. Blocks if IgnoreDaemonSets is false
	if _, err := DrainNode(context.Background(), client, "worker-1", DrainNodeOptions{IgnoreDaemonSets: false}); !errors.Is(err, ErrDrainBlocked) {
		t.Fatalf("expected ErrDrainBlocked for DaemonSet pod, got %v", err)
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
	if !res.Cordoned || len(res.SkippedPods) != 1 || len(res.EvictedPods) != 1 {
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
