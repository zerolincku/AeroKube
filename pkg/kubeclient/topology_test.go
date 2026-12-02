package kubeclient

import (
	"context"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
)

func TestGetWorkloadTopologyFullChain(t *testing.T) {
	replicas := int32(1)
	depUID := types.UID("dep-uid-1")
	rsUID := types.UID("rs-uid-1")

	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "demo-web",
			Namespace: "prod",
			UID:       depUID,
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: "serving.kserve.io/v1alpha1",
					Kind:       "LLMInferenceService",
					Name:       "qwen3-0-6b",
					UID:        types.UID("llmisvc-uid-1"),
				},
			},
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "demo-web"}},
				Spec: corev1.PodSpec{
					ImagePullSecrets: []corev1.LocalObjectReference{{Name: "reg-cred"}},
					Containers: []corev1.Container{
						{
							Name:  "web",
							Image: "nginx:1.27",
							EnvFrom: []corev1.EnvFromSource{
								{ConfigMapRef: &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "app-cfg"}}},
							},
						},
					},
					Volumes: []corev1.Volume{
						{
							Name: "data",
							VolumeSource: corev1.VolumeSource{
								PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "web-pvc"},
							},
						},
					},
				},
			},
		},
		Status: appsv1.DeploymentStatus{ReadyReplicas: 1},
	}

	rs := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "demo-web-abc12",
			Namespace:       "prod",
			UID:             rsUID,
			OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: "demo-web", UID: depUID}},
		},
		Spec:   appsv1.ReplicaSetSpec{Replicas: &replicas},
		Status: appsv1.ReplicaSetStatus{Replicas: 1, ReadyReplicas: 1},
	}

	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "demo-web-abc12-xyz",
			Namespace:       "prod",
			Labels:          map[string]string{"app": "demo-web"},
			OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "demo-web-abc12", UID: rsUID}},
		},
		Spec: corev1.PodSpec{
			NodeName:         "worker-1",
			Volumes:          dep.Spec.Template.Spec.Volumes,
			ImagePullSecrets: dep.Spec.Template.Spec.ImagePullSecrets,
			Containers:       dep.Spec.Template.Spec.Containers,
		},
		Status: corev1.PodStatus{
			Phase:  corev1.PodRunning,
			PodIP:  "10.42.0.10",
			HostIP: "192.168.1.113",
		},
	}

	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "demo-web-svc", Namespace: "prod"},
		Spec: corev1.ServiceSpec{
			Type:      corev1.ServiceTypeClusterIP,
			ClusterIP: "10.43.0.10",
			Selector:  map[string]string{"app": "demo-web"},
		},
	}

	pathType := networkingv1.PathTypePrefix
	ing := &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: "demo-web-ing", Namespace: "prod"},
		Spec: networkingv1.IngressSpec{
			Rules: []networkingv1.IngressRule{
				{
					Host: "demo.example.com",
					IngressRuleValue: networkingv1.IngressRuleValue{
						HTTP: &networkingv1.HTTPIngressRuleValue{
							Paths: []networkingv1.HTTPIngressPath{
								{
									Path:     "/",
									PathType: &pathType,
									Backend: networkingv1.IngressBackend{
										Service: &networkingv1.IngressServiceBackend{
											Name: "demo-web-svc",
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
	}

	client := fake.NewClientset(dep, rs, pod, svc, ing)
	topo, err := GetWorkloadTopology(context.Background(), client, "prod", WorkloadKindDeployments, "demo-web")
	if err != nil {
		t.Fatalf("GetWorkloadTopology failed: %v", err)
	}

	if topo.RootID != "Deployment/prod/demo-web" {
		t.Fatalf("unexpected root_id: %s", topo.RootID)
	}
	kinds := map[string]bool{}
	for _, n := range topo.Nodes {
		kinds[n.Kind] = true
	}
	for _, want := range []string{"LLMInferenceService", "Ingress", "Service", "Deployment", "ReplicaSet", "Pod", "ConfigMap", "Secret", "PVC", "Node"} {
		if !kinds[want] {
			t.Errorf("expected topology node kind %q, got kinds=%v", want, kinds)
		}
	}
	if len(topo.Edges) < 7 {
		t.Errorf("expected at least 7 edges, got %d", len(topo.Edges))
	}

	podTopo, err := GetPodTopology(context.Background(), client, "prod", "demo-web-abc12-xyz")
	if err != nil {
		t.Fatalf("GetPodTopology failed: %v", err)
	}
	if podTopo.RootID != "Pod/prod/demo-web-abc12-xyz" {
		t.Fatalf("unexpected pod topology root_id: %s", podTopo.RootID)
	}
	podKinds := map[string]bool{}
	for _, n := range podTopo.Nodes {
		podKinds[n.Kind] = true
	}
	for _, want := range []string{"LLMInferenceService", "Ingress", "Service", "Deployment", "ReplicaSet", "Pod", "ConfigMap", "Secret", "PVC", "Node"} {
		if !podKinds[want] {
			t.Errorf("expected pod topology node kind %q, got kinds=%v", want, podKinds)
		}
	}
	if len(podTopo.Edges) < 7 {
		t.Errorf("expected at least 7 edges in pod topology, got %d", len(podTopo.Edges))
	}
}
