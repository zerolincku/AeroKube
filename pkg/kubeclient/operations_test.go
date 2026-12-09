package kubeclient

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	restfake "k8s.io/client-go/rest/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestSetNodeUnschedulableAndTaints(t *testing.T) {
	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: "worker-1"},
		Spec: corev1.NodeSpec{
			Unschedulable: false,
			Taints: []corev1.Taint{
				{Key: "gpu", Value: "a100", Effect: corev1.TaintEffectNoSchedule},
			},
		},
		Status: corev1.NodeStatus{
			Conditions: []corev1.NodeCondition{
				{Type: corev1.NodeReady, Status: corev1.ConditionTrue},
			},
		},
	}
	client := fake.NewClientset(node)

	cordoned, err := SetNodeUnschedulable(context.Background(), client, "worker-1", true)
	if err != nil {
		t.Fatalf("cordon failed: %v", err)
	}
	if !cordoned.Unschedulable {
		t.Fatalf("expected node to be unschedulable after cordon")
	}
	if len(cordoned.Taints) != 1 || cordoned.Taints[0].Key != "gpu" || cordoned.Taints[0].Value != "a100" {
		t.Fatalf("unexpected taints: %+v", cordoned.Taints)
	}

	uncordoned, err := SetNodeUnschedulable(context.Background(), client, "worker-1", false)
	if err != nil {
		t.Fatalf("uncordon failed: %v", err)
	}
	if uncordoned.Unschedulable {
		t.Fatalf("expected node to be schedulable after uncordon")
	}
}

func TestGetNodeDetail(t *testing.T) {
	createdAt := metav1.NewTime(time.Date(2026, 11, 1, 8, 30, 0, 0, time.UTC))
	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "master-01",
			CreationTimestamp: createdAt,
			Labels: map[string]string{
				"node-role.kubernetes.io/control-plane": "",
				"kubernetes.io/arch":                    "amd64",
			},
			Annotations: map[string]string{
				"node.alpha.kubernetes.io/ttl": "0",
			},
		},
		Spec: corev1.NodeSpec{
			Unschedulable: true,
			PodCIDR:       "10.244.0.0/24",
			PodCIDRs:      []string{"10.244.0.0/24"},
			ProviderID:    "k3s://master-01",
			Taints: []corev1.Taint{
				{Key: "node-role.kubernetes.io/control-plane", Effect: corev1.TaintEffectNoSchedule},
			},
		},
		Status: corev1.NodeStatus{
			Addresses: []corev1.NodeAddress{
				{Type: corev1.NodeInternalIP, Address: "192.168.1.10"},
				{Type: corev1.NodeExternalIP, Address: "1.2.3.4"},
				{Type: corev1.NodeHostName, Address: "master-01.internal"},
			},
			Capacity: corev1.ResourceList{
				corev1.ResourceCPU:              resource.MustParse("4"),
				corev1.ResourceMemory:           resource.MustParse("8Gi"),
				corev1.ResourcePods:             resource.MustParse("110"),
				corev1.ResourceEphemeralStorage: resource.MustParse("100Gi"),
			},
			Allocatable: corev1.ResourceList{
				corev1.ResourceCPU:              resource.MustParse("3800m"),
				corev1.ResourceMemory:           resource.MustParse("7Gi"),
				corev1.ResourcePods:             resource.MustParse("110"),
				corev1.ResourceEphemeralStorage: resource.MustParse("90Gi"),
			},
			NodeInfo: corev1.NodeSystemInfo{
				OSImage:                 "Ubuntu 24.04.1 LTS",
				OperatingSystem:         "linux",
				KernelVersion:           "6.8.0-45-generic",
				ContainerRuntimeVersion: "containerd://1.7.20",
				KubeletVersion:          "v1.31.2",
				KubeProxyVersion:        "v1.31.2", //nolint:staticcheck // SA1019: verify backward-compatible field mapping
				Architecture:            "amd64",
				MachineID:               "machine-001",
				SystemUUID:              "uuid-001",
				BootID:                  "boot-001",
			},
			Conditions: []corev1.NodeCondition{
				{Type: corev1.NodeReady, Status: corev1.ConditionTrue, Reason: "KubeletReady", Message: "kubelet is posting ready status"},
				{Type: corev1.NodeMemoryPressure, Status: corev1.ConditionFalse, Reason: "KubeletHasSufficientMemory"},
			},
			Images: []corev1.ContainerImage{
				{Names: []string{"registry.k8s.io/pause@sha256:abc", "registry.k8s.io/pause:3.9"}, SizeBytes: 744000},
				{Names: []string{"docker.io/library/nginx@sha256:def", "docker.io/library/nginx:1.27"}, SizeBytes: 188000000},
			},
		},
	}
	activePod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "api-1", Namespace: "default"},
		Spec: corev1.PodSpec{
			NodeName: "master-01",
			Containers: []corev1.Container{
				{
					Name: "api",
					Resources: corev1.ResourceRequirements{
						Requests: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("500m"),
							corev1.ResourceMemory: resource.MustParse("256Mi"),
						},
						Limits: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("1"),
							corev1.ResourceMemory: resource.MustParse("512Mi"),
						},
					},
				},
			},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	finishedPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "job-done", Namespace: "default"},
		Spec:       corev1.PodSpec{NodeName: "master-01"},
		Status:     corev1.PodStatus{Phase: corev1.PodSucceeded},
	}

	client := fake.NewClientset(node, activePod, finishedPod)
	detail, err := GetNode(context.Background(), client, "master-01")
	if err != nil {
		t.Fatalf("GetNode failed: %v", err)
	}
	if detail.Name != "master-01" || detail.Status != "Ready" || !detail.Unschedulable {
		t.Fatalf("unexpected basic status: %+v", detail.NodeSummary)
	}
	if detail.InternalIP != "192.168.1.10" || detail.ExternalIP != "1.2.3.4" || detail.Hostname != "master-01.internal" {
		t.Fatalf("unexpected addresses: internal=%q external=%q host=%q", detail.InternalIP, detail.ExternalIP, detail.Hostname)
	}
	if detail.OSImage != "Ubuntu 24.04.1 LTS" || detail.OperatingSystem != "linux" || detail.KernelVersion != "6.8.0-45-generic" {
		t.Fatalf("unexpected OS/kernel fields: %+v", detail.NodeSummary)
	}
	if detail.ContainerRuntime != "containerd://1.7.20" || detail.KubeletVersion != "v1.31.2" || detail.KubeProxyVersion != "v1.31.2" || detail.Architecture != "amd64" {
		t.Fatalf("unexpected runtime/version fields: %+v", detail.NodeSummary)
	}
	if detail.PodCount != 1 || detail.CPURequestedMilli != 500 || detail.CPULimitMilli != 1000 {
		t.Fatalf("unexpected pod resource aggregation: pods=%d cpuReq=%d cpuLim=%d", detail.PodCount, detail.CPURequestedMilli, detail.CPULimitMilli)
	}
	if detail.PodCIDR != "10.244.0.0/24" || detail.ProviderID != "k3s://master-01" || len(detail.Conditions) != 2 {
		t.Fatalf("unexpected detail fields: cidr=%q provider=%q conds=%d", detail.PodCIDR, detail.ProviderID, len(detail.Conditions))
	}
	if len(detail.Images) != 2 || detail.Images[0].Names[0] != "docker.io/library/nginx:1.27" || detail.Images[0].SizeBytes != 188000000 {
		t.Fatalf("expected images sorted by size desc with tag before digest, got %+v", detail.Images)
	}
	if detail.Images[0].Names[1] != "docker.io/library/nginx@sha256:def" || detail.Images[1].Names[0] != "registry.k8s.io/pause:3.9" {
		t.Fatalf("unexpected image name ordering: %+v", detail.Images)
	}
	if !strings.Contains(detail.YAML, "kind: Node") || !strings.Contains(detail.YAML, "name: master-01") {
		t.Fatalf("unexpected node yaml: %s", detail.YAML)
	}
}

func TestListIngressesPVCsAndStorageClasses(t *testing.T) {
	pathType := networkingv1.PathTypePrefix
	ingressClass := "nginx"
	scName := "local-path"
	reclaim := corev1.PersistentVolumeReclaimDelete
	bindMode := storagev1.VolumeBindingWaitForFirstConsumer
	allowExp := true

	client := fake.NewClientset(
		&networkingv1.Ingress{
			ObjectMeta: metav1.ObjectMeta{Name: "web-ing", Namespace: "default"},
			Spec: networkingv1.IngressSpec{
				IngressClassName: &ingressClass,
				TLS:              []networkingv1.IngressTLS{{Hosts: []string{"app.example.com"}}},
				Rules: []networkingv1.IngressRule{
					{
						Host: "app.example.com",
						IngressRuleValue: networkingv1.IngressRuleValue{
							HTTP: &networkingv1.HTTPIngressRuleValue{
								Paths: []networkingv1.HTTPIngressPath{
									{
										Path:     "/",
										PathType: &pathType,
										Backend: networkingv1.IngressBackend{
											Service: &networkingv1.IngressServiceBackend{
												Name: "web-svc",
												Port: networkingv1.ServiceBackendPort{Number: 80},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
		&corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{Name: "data-pvc", Namespace: "default"},
			Spec: corev1.PersistentVolumeClaimSpec{
				StorageClassName: &scName,
				AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
				VolumeName:       "pv-001",
			},
			Status: corev1.PersistentVolumeClaimStatus{
				Phase: corev1.ClaimBound,
				Capacity: corev1.ResourceList{
					corev1.ResourceStorage: resource.MustParse("20Gi"),
				},
			},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "db-0", Namespace: "default"},
			Spec: corev1.PodSpec{
				Volumes: []corev1.Volume{
					{
						Name: "data",
						VolumeSource: corev1.VolumeSource{
							PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "data-pvc"},
						},
					},
				},
			},
		},
		&storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{
				Name: scName,
				Annotations: map[string]string{
					"storageclass.kubernetes.io/is-default-class": "true",
				},
			},
			Provisioner:          "rancher.io/local-path",
			ReclaimPolicy:        &reclaim,
			VolumeBindingMode:    &bindMode,
			AllowVolumeExpansion: &allowExp,
		},
	)

	ings, err := ListIngresses(context.Background(), client, "default")
	if err != nil {
		t.Fatalf("ListIngresses failed: %v", err)
	}
	if len(ings) != 1 || ings[0].IngressClass != "nginx" || !ings[0].TLS || len(ings[0].Rules) != 1 {
		t.Fatalf("unexpected ingresses: %+v", ings)
	}

	pvcs, err := ListPVCs(context.Background(), client, "default")
	if err != nil {
		t.Fatalf("ListPVCs failed: %v", err)
	}
	if len(pvcs) != 1 || pvcs[0].Capacity != "20Gi" || len(pvcs[0].MountedBy) != 1 || pvcs[0].MountedBy[0] != "db-0" {
		t.Fatalf("unexpected pvcs: %+v", pvcs)
	}

	scs, err := ListStorageClasses(context.Background(), client)
	if err != nil {
		t.Fatalf("ListStorageClasses failed: %v", err)
	}
	if len(scs) != 1 || !scs[0].IsDefault || !scs[0].AllowVolumeExpansion {
		t.Fatalf("unexpected storageclasses: %+v", scs)
	}
}

func TestDeletePodDeploymentRollbackAndApplyYAML(t *testing.T) {
	deployUID := types.UID("deploy-uid-1")
	replicas := int32(2)
	isController := true
	now := metav1.NewTime(time.Now())

	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "web",
			Namespace: "default",
			UID:       deployUID,
			Annotations: map[string]string{
				"deployment.kubernetes.io/revision": "2",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web"}},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{Name: "nginx", Image: "nginx:1.27"}},
				},
			},
		},
	}

	rs1 := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "web-rev1",
			Namespace:         "default",
			Labels:            map[string]string{"app": "web"},
			CreationTimestamp: now,
			Annotations: map[string]string{
				"deployment.kubernetes.io/revision": "1",
				"kubernetes.io/change-cause":        "initial release",
			},
			OwnerReferences: []metav1.OwnerReference{
				{Kind: "Deployment", Name: "web", UID: deployUID, Controller: &isController},
			},
		},
		Spec: appsv1.ReplicaSetSpec{
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"app":               "web",
						"pod-template-hash": "abc123",
					},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{Name: "nginx", Image: "nginx:1.25"}},
				},
			},
		},
	}

	rs2 := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "web-rev2",
			Namespace:         "default",
			Labels:            map[string]string{"app": "web"},
			CreationTimestamp: now,
			Annotations: map[string]string{
				"deployment.kubernetes.io/revision": "2",
			},
			OwnerReferences: []metav1.OwnerReference{
				{Kind: "Deployment", Name: "web", UID: deployUID, Controller: &isController},
			},
		},
		Spec: appsv1.ReplicaSetSpec{
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web", "pod-template-hash": "def456"}},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{Name: "nginx", Image: "nginx:1.27"}},
				},
			},
		},
	}

	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "web-pod-1", Namespace: "default"},
	}

	client := fake.NewClientset(deploy, rs1, rs2, pod)

	// 1. DeletePod
	if err := DeletePod(context.Background(), client, "default", "web-pod-1"); err != nil {
		t.Fatalf("DeletePod failed: %v", err)
	}

	// 2. ListDeploymentRevisions
	revs, err := ListDeploymentRevisions(context.Background(), client, "default", "web")
	if err != nil {
		t.Fatalf("ListDeploymentRevisions failed: %v", err)
	}
	if len(revs) != 2 || revs[0].Revision != 2 || !revs[0].Current || revs[1].Revision != 1 {
		t.Fatalf("unexpected revisions: %+v", revs)
	}

	// 2b. RollbackDeployment rejects rolling back to the current active revision
	if _, err := RollbackDeployment(context.Background(), client, "default", "web", 2); !errors.Is(err, ErrRollbackSameRevision) {
		t.Fatalf("expected ErrRollbackSameRevision for active revision 2, got %v", err)
	}

	// 3. RollbackDeployment to revision 1
	rolled, err := RollbackDeployment(context.Background(), client, "default", "web", 1)
	if err != nil {
		t.Fatalf("RollbackDeployment failed: %v", err)
	}
	if len(rolled.Images) != 1 || rolled.Images[0] != "nginx:1.25" {
		t.Fatalf("expected rolled back image nginx:1.25, got %+v", rolled.Images)
	}
	gotDeploy, err := client.AppsV1().Deployments("default").Get(context.Background(), "web", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get deployment failed: %v", err)
	}
	if _, exists := gotDeploy.Spec.Template.Labels["pod-template-hash"]; exists {
		t.Fatalf("expected pod-template-hash to be stripped on rollback")
	}

	// 4. ApplyWorkloadYAML valid update
	validYAML := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
  namespace: default
spec:
  replicas: 3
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
	applied, err := ApplyWorkloadYAML(context.Background(), client, WorkloadKindDeployments, "default", "web", validYAML)
	if err != nil {
		t.Fatalf("ApplyWorkloadYAML failed: %v", err)
	}
	if applied.DesiredReplicas != 3 || len(applied.Images) != 1 || applied.Images[0] != "nginx:1.28" {
		t.Fatalf("unexpected applied workload: %+v", applied)
	}

	// 5. ApplyWorkloadYAML rejects mismatched name
	badYAML := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: other-name
  namespace: default
spec:
  replicas: 1
`
	if _, err := ApplyWorkloadYAML(context.Background(), client, WorkloadKindDeployments, "default", "web", badYAML); !errors.Is(err, ErrInvalidYAMLPayload) {
		t.Fatalf("expected ErrInvalidYAMLPayload for mismatched name, got %v", err)
	}

	// 6. ApplyWorkloadYAML rejects misspelled unknown fields (strict unmarshal)
	typoYAML := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
  namespace: default
spec:
  repliacs: 5
`
	if _, err := ApplyWorkloadYAML(context.Background(), client, WorkloadKindDeployments, "default", "web", typoYAML); !errors.Is(err, ErrInvalidYAMLPayload) {
		t.Fatalf("expected ErrInvalidYAMLPayload for unknown field typo, got %v", err)
	}

	// 7. ApplyWorkloadYAML rejects mismatched Kind
	wrongKindYAML := `apiVersion: v1
kind: Service
metadata:
  name: web
  namespace: default
`
	if _, err := ApplyWorkloadYAML(context.Background(), client, WorkloadKindDeployments, "default", "web", wrongKindYAML); !errors.Is(err, ErrInvalidYAMLPayload) {
		t.Fatalf("expected ErrInvalidYAMLPayload for wrong kind, got %v", err)
	}
}

func TestIngressDefaultBackendAndPVCDedup(t *testing.T) {
	client := fake.NewClientset(
		&networkingv1.Ingress{
			ObjectMeta: metav1.ObjectMeta{Name: "catchall-ing", Namespace: "default"},
			Spec: networkingv1.IngressSpec{
				DefaultBackend: &networkingv1.IngressBackend{
					Service: &networkingv1.IngressServiceBackend{
						Name: "fallback-svc",
						Port: networkingv1.ServiceBackendPort{Number: 8080},
					},
				},
			},
		},
		&corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{Name: "shared-pvc", Namespace: "default"},
			Status:     corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "worker-0", Namespace: "default"},
			Spec: corev1.PodSpec{
				Volumes: []corev1.Volume{
					{Name: "v1", VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "shared-pvc"}}},
					{Name: "v2", VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "shared-pvc"}}},
				},
			},
		},
	)

	ings, err := ListIngresses(context.Background(), client, "default")
	if err != nil {
		t.Fatalf("ListIngresses failed: %v", err)
	}
	if len(ings) != 1 || len(ings[0].Rules) != 1 || ings[0].Rules[0].PathType != "DefaultBackend" || ings[0].Rules[0].ServiceName != "fallback-svc" {
		t.Fatalf("expected DefaultBackend rule, got %+v", ings)
	}

	pvcs, err := ListPVCs(context.Background(), client, "default")
	if err != nil {
		t.Fatalf("ListPVCs failed: %v", err)
	}
	if len(pvcs) != 1 || len(pvcs[0].MountedBy) != 1 || pvcs[0].MountedBy[0] != "worker-0" {
		t.Fatalf("expected deduplicated MountedBy=[worker-0], got %+v", pvcs)
	}
}

func TestRollbackDeployment_MissingCurRevFallsBackToSecondHighest(t *testing.T) {
	deployUID := types.UID("deploy-uid-no-rev")
	isCtrl := true
	replicas := int32(1)

	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "api",
			Namespace: "default",
			UID:       deployUID,
			// Intentionally missing deployment.kubernetes.io/revision annotation (curRev == 0)
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "api"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "api"}},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "api", Image: "api:v3"}}},
			},
		},
	}
	makeRS := func(name, rev, img string) *appsv1.ReplicaSet {
		return &appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{
				Name:        name,
				Namespace:   "default",
				Labels:      map[string]string{"app": "api"},
				Annotations: map[string]string{deploymentRevisionAnnotation: rev},
				OwnerReferences: []metav1.OwnerReference{
					{Kind: "Deployment", Name: "api", UID: deployUID, Controller: &isCtrl},
				},
			},
			Spec: appsv1.ReplicaSetSpec{
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "api"}},
					Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "api", Image: img}}},
				},
			},
		}
	}

	client := fake.NewClientset(deploy, makeRS("api-r1", "1", "api:v1"), makeRS("api-r2", "2", "api:v2"), makeRS("api-r3", "3", "api:v3"))
	rolled, err := RollbackDeployment(context.Background(), client, "default", "api", 0)
	if err != nil {
		t.Fatalf("RollbackDeployment with curRev==0 failed: %v", err)
	}
	if len(rolled.Images) != 1 || rolled.Images[0] != "api:v2" {
		t.Fatalf("expected rollback to second-highest revision (api:v2), got %+v", rolled.Images)
	}
}

func TestApplyWorkloadYAML_PropagatesGetError(t *testing.T) {
	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"},
	}
	client := fake.NewClientset(deploy)
	var updated atomic.Bool
	client.PrependReactor("get", "deployments", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewInternalError(errors.New("transient apiserver error"))
	})
	client.PrependReactor("update", "deployments", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		updated.Store(true)
		return false, nil, nil
	})

	yamlDoc := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
  namespace: default
spec:
  replicas: 2
`
	if _, err := ApplyWorkloadYAML(context.Background(), client, WorkloadKindDeployments, "default", "web", yamlDoc); err == nil {
		t.Fatalf("expected ApplyWorkloadYAML to propagate Get error")
	}
	if updated.Load() {
		t.Fatalf("ApplyWorkloadYAML must not call Update when Get fails")
	}
}

func TestChannelSizeQueueObservesContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan TerminalSize)
	q := NewChannelSizeQueue(ctx, ch)

	go func() {
		time.Sleep(15 * time.Millisecond)
		cancel()
	}()

	done := make(chan *struct{}, 1)
	go func() {
		if sz := q.Next(); sz != nil {
			t.Errorf("expected nil on context cancel, got %+v", sz)
		}
		done <- &struct{}{}
	}()

	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("ChannelSizeQueue.Next() did not unblock on context cancellation")
	}
}

func TestExecPodValidationAndGetError(t *testing.T) {
	client := fake.NewClientset()
	cfg := &rest.Config{Host: "https://127.0.0.1:6443"}

	if err := ExecPod(context.Background(), cfg, client, "INVALID_NS!", "pod-1", "app", nil, nil, io.Discard, nil, nil); err == nil {
		t.Fatalf("expected invalid namespace to be rejected")
	}
	if err := ExecPod(context.Background(), cfg, client, "default", "missing-pod", "", nil, nil, io.Discard, nil, nil); !apierrors.IsNotFound(err) {
		t.Fatalf("expected NotFound error from Pods.Get when container is empty, got %v", err)
	}
}

func TestCleanPosixPathAndLimitedBuffer(t *testing.T) {
	for _, bad := range []string{"/tmp/a\x00b", "/tmp/a\nb", "/tmp/a\rb"} {
		if _, err := cleanPosixPath(bad); err == nil {
			t.Fatalf("expected cleanPosixPath(%q) to fail", bad)
		}
	}
	if got, err := cleanPosixPath("var/log/../tmp"); err != nil || got != "/var/tmp" {
		t.Fatalf("unexpected cleanPosixPath result: (%q, %v)", got, err)
	}

	lb := &limitedBuffer{limit: 32}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				_, _ = lb.Write([]byte("abcdefgh"))
				_ = lb.String()
				_ = lb.Truncated()
			}
		}()
	}
	wg.Wait()
	if !lb.Truncated() || len(lb.Bytes()) != 32 {
		t.Fatalf("expected truncated 32-byte limitedBuffer, truncated=%v len=%d", lb.Truncated(), len(lb.Bytes()))
	}
}

func TestPodLogsSanitizeAndStreamTruncation(t *testing.T) {
	longLine := strings.Repeat("A", 300*1024) + "\nshort-line\n"
	var capturedQuery string

	httpClient := restfake.CreateHTTPClient(func(req *http.Request) (*http.Response, error) {
		capturedQuery = req.URL.RawQuery
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"text/plain"}},
			Body:       io.NopCloser(bytes.NewBufferString(longLine)),
		}, nil
	})
	client, err := kubernetes.NewForConfigAndClient(&rest.Config{Host: "https://127.0.0.1:6443"}, httpClient)
	if err != nil {
		t.Fatalf("NewForConfigAndClient failed: %v", err)
	}

	// 1. GetPodLogs: sets limitBytes=maxPodLogBytes+1 and strips SinceSeconds <= 0
	zero := int64(0)
	res, err := GetPodLogs(context.Background(), client, "default", "log-pod", PodLogsParams{
		Container:    "app",
		SinceSeconds: &zero,
	})
	if err != nil {
		t.Fatalf("GetPodLogs failed: %v", err)
	}
	if strings.Contains(capturedQuery, "sinceSeconds=") {
		t.Fatalf("expected SinceSeconds<=0 to be omitted from query, got %q", capturedQuery)
	}
	if !strings.Contains(capturedQuery, "limitBytes=1048577") {
		t.Fatalf("expected limitBytes=1048577 in query, got %q", capturedQuery)
	}
	if res.Truncated || !strings.HasSuffix(res.Content, "short-line\n") {
		t.Fatalf("unexpected GetPodLogs result: truncated=%v len=%d", res.Truncated, len(res.Content))
	}

	// 2. StreamPodLogs: truncates lines > 256 KiB and appends "... [truncated]\n"
	var lines []string
	err = StreamPodLogs(context.Background(), client, "default", "log-pod", PodLogsParams{
		Container:    "app",
		SinceSeconds: &zero,
	}, func(line string) error {
		lines = append(lines, line)
		return nil
	})
	if err != nil {
		t.Fatalf("StreamPodLogs failed: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("expected 2 streamed lines, got %d", len(lines))
	}
	if !strings.HasSuffix(lines[0], "... [truncated]\n") {
		t.Fatalf("expected oversized line to end with '... [truncated]\\n', got suffix %q", lines[0][len(lines[0])-25:])
	}
	if lines[1] != "short-line\n" {
		t.Fatalf("expected second line to be 'short-line\\n', got %q", lines[1])
	}
}

func TestListEventsSeriesLastObservedTime(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	tSeries := time.Date(2026, 12, 1, 10, 5, 0, 0, time.UTC)
	tLegacy := time.Date(2026, 12, 1, 10, 10, 0, 0, time.UTC)

	client := fake.NewClientset(
		&corev1.Event{
			ObjectMeta: metav1.ObjectMeta{Name: "ev-series", Namespace: "default"},
			EventTime:  metav1.NewMicroTime(t0),
			Series: &corev1.EventSeries{
				Count:            4,
				LastObservedTime: metav1.NewMicroTime(tSeries),
			},
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "web-1"},
			Reason:         "Pulled",
		},
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "ev-legacy", Namespace: "default"},
			FirstTimestamp: metav1.NewTime(t0),
			LastTimestamp:  metav1.NewTime(tLegacy),
			Count:          2,
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "web-1"},
			Reason:         "Started",
		},
	)

	items, err := ListEvents(context.Background(), client, "default", "Pod", "web-1")
	if err != nil {
		t.Fatalf("ListEvents failed: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 events, got %d", len(items))
	}
	byName := make(map[string]K8sEventItem, len(items))
	for _, it := range items {
		byName[it.Name] = it
	}
	if got := byName["ev-series"]; !got.LastSeen.Equal(tSeries) || got.Count != 4 || !got.FirstSeen.Equal(t0) {
		t.Fatalf("expected series event LastSeen=%v Count=4 FirstSeen=%v, got %+v", tSeries, t0, got)
	}
	if got := byName["ev-legacy"]; !got.LastSeen.Equal(tLegacy) {
		t.Fatalf("expected legacy event LastSeen=%v, got %+v", tLegacy, got)
	}
}

func TestComputePodDisplayStatus_SafeNotReady(t *testing.T) {
	cases := []struct {
		name string
		pod  *corev1.Pod
		want string
	}{
		{
			name: "synthetic running pod with empty conditions and empty container statuses stays Running",
			pod: &corev1.Pod{
				Status: corev1.PodStatus{Phase: corev1.PodRunning},
			},
			want: "Running",
		},
		{
			name: "running pod with PodReady=True and ready container is Running",
			pod: &corev1.Pod{
				Status: corev1.PodStatus{
					Phase: corev1.PodRunning,
					Conditions: []corev1.PodCondition{
						{Type: corev1.PodReady, Status: corev1.ConditionTrue},
					},
					ContainerStatuses: []corev1.ContainerStatus{
						{Name: "app", Ready: true, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}},
					},
				},
			},
			want: "Running",
		},
		{
			name: "running pod with PodReady=False condition becomes NotReady",
			pod: &corev1.Pod{
				Status: corev1.PodStatus{
					Phase: corev1.PodRunning,
					Conditions: []corev1.PodCondition{
						{Type: corev1.PodReady, Status: corev1.ConditionFalse},
					},
				},
			},
			want: "NotReady",
		},
		{
			name: "running pod with unready running container becomes NotReady even without conditions",
			pod: &corev1.Pod{
				Status: corev1.PodStatus{
					Phase: corev1.PodRunning,
					ContainerStatuses: []corev1.ContainerStatus{
						{Name: "app", Ready: false, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}},
					},
				},
			},
			want: "NotReady",
		},
		{
			name: "running pod with CrashLoopBackOff container preserves CrashLoopBackOff",
			pod: &corev1.Pod{
				Status: corev1.PodStatus{
					Phase: corev1.PodRunning,
					Conditions: []corev1.PodCondition{
						{Type: corev1.PodReady, Status: corev1.ConditionFalse},
					},
					ContainerStatuses: []corev1.ContainerStatus{
						{Name: "app", Ready: false, State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}},
					},
				},
			},
			want: "CrashLoopBackOff",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := computePodDisplayStatus(tc.pod); got != tc.want {
				t.Fatalf("computePodDisplayStatus() = %q, want %q", got, tc.want)
			}
		})
	}
}
