package kubeclient

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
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

func TestTopologyWithCacheZeroAPIServerCalls(t *testing.T) {
	replicas := int32(1)
	depUID := types.UID("dep-uid-cache")
	rsUID := types.UID("rs-uid-cache")

	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "cache-app",
			Namespace: "prod",
			UID:       depUID,
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "cache-app"}},
			},
		},
		Status: appsv1.DeploymentStatus{ReadyReplicas: 1},
	}
	rs := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "cache-app-rs",
			Namespace:       "prod",
			UID:             rsUID,
			OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: "cache-app", UID: depUID}},
		},
		Spec:   appsv1.ReplicaSetSpec{Replicas: &replicas},
		Status: appsv1.ReplicaSetStatus{ReadyReplicas: 1},
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "cache-app-pod",
			Namespace:       "prod",
			Labels:          map[string]string{"app": "cache-app"},
			OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "cache-app-rs", UID: rsUID}},
		},
		Spec:   corev1.PodSpec{NodeName: "node-1"},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "cache-svc", Namespace: "prod"},
		Spec:       corev1.ServiceSpec{Selector: map[string]string{"app": "cache-app"}},
	}

	client := fake.NewClientset(dep, rs, pod, svc)
	cc := NewClusterCache(client, 0, 2*time.Second)
	defer cc.Close()

	// 先完成一次预热（允许 Informer 发起初始 List-Watch）
	if err := cc.EnsureSynced(context.Background(),
		CacheResourceDeployments,
		CacheResourceReplicaSets,
		CacheResourcePods,
		CacheResourceServices,
		CacheResourceIngresses,
	); err != nil {
		t.Fatalf("EnsureSynced failed: %v", err)
	}

	var apiHits atomic.Int32
	client.PrependReactor("*", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if action.GetVerb() == "get" || action.GetVerb() == "list" {
			apiHits.Add(1)
		}
		return false, nil, nil
	})

	topo, err := GetWorkloadTopologyWithCache(context.Background(), client, cc, "prod", WorkloadKindDeployments, "cache-app")
	if err != nil {
		t.Fatalf("GetWorkloadTopologyWithCache failed: %v", err)
	}
	podTopo, err := GetPodTopologyWithCache(context.Background(), client, cc, "prod", "cache-app-pod")
	if err != nil {
		t.Fatalf("GetPodTopologyWithCache failed: %v", err)
	}
	if apiHits.Load() != 0 {
		t.Fatalf("expected 0 APIServer get/list calls with warm ClusterCache, got %d", apiHits.Load())
	}
	if len(topo.Nodes) < 4 || len(podTopo.Nodes) < 4 {
		t.Fatalf("expected full cached topology nodes, got workload=%d pod=%d", len(topo.Nodes), len(podTopo.Nodes))
	}
}

func TestCustomObjectTopologyClusterScopedPagination(t *testing.T) {
	crUID := types.UID("cr-cluster-uid")
	depUID := types.UID("cr-dep-uid")
	crObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "example.io/v1",
			"kind":       "TenantApp",
			"metadata": map[string]any{
				"name": "global-app",
				"uid":  string(crUID),
			},
		},
	}
	dynClient := dynamicfake.NewSimpleDynamicClient(runtime.NewScheme(), crObj)
	crd := CRDSummary{
		Name:             "tenantapps.example.io",
		Group:            "example.io",
		Scope:            "Cluster",
		Kind:             "TenantApp",
		Plural:           "tenantapps",
		PreferredVersion: "v1",
		Versions:         []string{"v1"},
	}

	replicas := int32(1)
	rsUID := types.UID("cr-rs-uid")
	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "cr-worker",
			Namespace:       "team-x",
			UID:             depUID,
			OwnerReferences: []metav1.OwnerReference{{Kind: "TenantApp", Name: "global-app", UID: crUID}},
		},
	}
	rs := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "cr-worker-rs",
			Namespace:       "team-x",
			UID:             rsUID,
			OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: "cr-worker", UID: depUID}},
		},
		Spec:   appsv1.ReplicaSetSpec{Replicas: &replicas},
		Status: appsv1.ReplicaSetStatus{ReadyReplicas: 1},
	}

	// 构造 505 个 Pod（其中第 505 个位于第 2 页且归属于 CR -> Deployment -> ReplicaSet），验证分页 Continue 循环不截断于 500 条
	pods := make([]corev1.Pod, 0, 505)
	for i := 0; i < 504; i++ {
		pods = append(pods, corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      fmt.Sprintf("unrelated-%03d", i),
				Namespace: "default",
			},
		})
	}
	pods = append(pods, corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "cr-pod-505",
			Namespace:       "team-x",
			OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "cr-worker-rs", UID: rsUID}},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	})

	client := fake.NewClientset(dep, rs)
	// 通过显式模拟分页 Reactor 返回 page-1 (500条 + Continue="p2") 与 page-2 (5条)
	var podPageCalls atomic.Int32
	client.PrependReactor("list", "pods", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		callIdx := podPageCalls.Add(1)
		if callIdx == 1 {
			return true, &corev1.PodList{
				ListMeta: metav1.ListMeta{Continue: "p2"},
				Items:    pods[:500],
			}, nil
		}
		return true, &corev1.PodList{
			ListMeta: metav1.ListMeta{},
			Items:    pods[500:],
		}, nil
	})

	topo, err := GetCustomObjectTopologyWithCache(context.Background(), client, nil, dynClient, crd, "v1", "", "global-app")
	if err != nil {
		t.Fatalf("GetCustomObjectTopologyWithCache failed: %v", err)
	}
	if podPageCalls.Load() != 2 {
		t.Fatalf("expected 2 paginated pod list calls via Continue token, got %d", podPageCalls.Load())
	}
	found505 := false
	for _, n := range topo.Nodes {
		if n.Kind == "Pod" && n.Name == "cr-pod-505" {
			found505 = true
			break
		}
	}
	if !found505 {
		t.Fatalf("expected pod cr-pod-505 from page 2 to be included in topology, got nodes=%#v", topo.Nodes)
	}
}
