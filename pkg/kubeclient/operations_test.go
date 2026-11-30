package kubeclient

import (
	"context"
	"errors"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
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
