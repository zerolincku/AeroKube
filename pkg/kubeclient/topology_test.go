package kubeclient

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	policyv1 "k8s.io/api/policy/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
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

func TestWorkloadTopologyExtendedResources(t *testing.T) {
	stsUID := types.UID("sts-topo-uid")
	replicas := int32(2)
	minAvail := intstr.FromInt32(1)
	sts := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "redis", Namespace: "prod", UID: stsUID},
		Spec: appsv1.StatefulSetSpec{
			Replicas: &replicas,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "redis"}},
				Spec: corev1.PodSpec{
					Volumes: []corev1.Volume{
						{
							Name: "proj-vol",
							VolumeSource: corev1.VolumeSource{
								Projected: &corev1.ProjectedVolumeSource{
									Sources: []corev1.VolumeProjection{
										{ConfigMap: &corev1.ConfigMapProjection{LocalObjectReference: corev1.LocalObjectReference{Name: "redis-cfg"}}},
										{Secret: &corev1.SecretProjection{LocalObjectReference: corev1.LocalObjectReference{Name: "redis-sec"}}},
									},
								},
							},
						},
					},
				},
			},
			VolumeClaimTemplates: []corev1.PersistentVolumeClaim{
				{ObjectMeta: metav1.ObjectMeta{Name: "data"}},
			},
		},
	}
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "data-redis-0", Namespace: "prod"},
		Status: corev1.PersistentVolumeClaimStatus{
			Phase:    corev1.ClaimBound,
			Capacity: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("10Gi")},
		},
	}
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "redis-svc", Namespace: "prod"},
		Spec:       corev1.ServiceSpec{Selector: map[string]string{"app": "redis"}, ClusterIP: "10.43.0.20"},
	}
	minRep := int32(1)
	hpa := &autoscalingv2.HorizontalPodAutoscaler{
		ObjectMeta: metav1.ObjectMeta{Name: "redis-hpa", Namespace: "prod"},
		Spec: autoscalingv2.HorizontalPodAutoscalerSpec{
			ScaleTargetRef: autoscalingv2.CrossVersionObjectReference{Kind: "StatefulSet", Name: "redis"},
			MinReplicas:    &minRep,
			MaxReplicas:    5,
		},
	}
	pdb := &policyv1.PodDisruptionBudget{
		ObjectMeta: metav1.ObjectMeta{Name: "redis-pdb", Namespace: "prod"},
		Spec: policyv1.PodDisruptionBudgetSpec{
			Selector:     &metav1.LabelSelector{MatchLabels: map[string]string{"app": "redis"}},
			MinAvailable: &minAvail,
		},
	}

	gc := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "gateway.networking.k8s.io/v1",
		"kind":       "GatewayClass",
		"metadata":   map[string]any{"name": "cilium"},
		"spec":       map[string]any{"controllerName": "io.cilium/gateway-controller"},
	}}
	gw := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "gateway.networking.k8s.io/v1",
		"kind":       "Gateway",
		"metadata":   map[string]any{"name": "prod-gw", "namespace": "prod"},
		"spec":       map[string]any{"gatewayClassName": "cilium"},
	}}
	hr := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "gateway.networking.k8s.io/v1",
		"kind":       "HTTPRoute",
		"metadata":   map[string]any{"name": "redis-route", "namespace": "prod"},
		"spec": map[string]any{
			"hostnames":  []any{"redis.example.com"},
			"parentRefs": []any{map[string]any{"name": "prod-gw"}},
			"rules": []any{map[string]any{
				"backendRefs": []any{map[string]any{"name": "redis-svc", "port": int64(6379)}},
			}},
		},
	}}

	scheme := runtime.NewScheme()
	dynClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "httproutes"}:     "HTTPRouteList",
		{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gateways"}:       "GatewayList",
		{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gatewayclasses"}: "GatewayClassList",
	}, gc, hr)
	if _, err := dynClient.Resource(schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gateways"}).Namespace("prod").Create(context.Background(), gw, metav1.CreateOptions{}); err != nil {
		t.Fatalf("seed gateway: %v", err)
	}

	client := fake.NewClientset(sts, pvc, svc, hpa, pdb)
	topo, err := GetWorkloadTopology(context.Background(), client, "prod", WorkloadKindStatefulSets, "redis", dynClient)
	if err != nil {
		t.Fatalf("GetWorkloadTopology failed: %v", err)
	}
	kinds := map[string]bool{}
	for _, n := range topo.Nodes {
		kinds[n.Kind] = true
	}
	for _, want := range []string{"StatefulSet", "PVC", "ConfigMap", "Secret", "Service", "HorizontalPodAutoscaler", "PodDisruptionBudget", "HTTPRoute", "Gateway", "GatewayClass"} {
		if !kinds[want] {
			t.Errorf("expected topology node kind %q, got kinds=%v", want, kinds)
		}
	}
}

func TestTopologyTruncationCap(t *testing.T) {
	depUID := types.UID("dep-cap-uid")
	rsUID := types.UID("rs-cap-uid")
	isCtrl := true
	rsReplicas := int32(maxTopologyNodes + 20)
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "big", Namespace: "prod", UID: depUID}}
	rs := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{Name: "big-rs", Namespace: "prod", UID: rsUID, OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: "big", UID: depUID, Controller: &isCtrl}}},
		Spec:       appsv1.ReplicaSetSpec{Replicas: &rsReplicas},
	}
	objs := []runtime.Object{dep, rs}
	for i := 0; i < maxTopologyNodes+20; i++ {
		objs = append(objs, &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:            fmt.Sprintf("big-pod-%03d", i),
				Namespace:       "prod",
				OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "big-rs", UID: rsUID, Controller: &isCtrl}},
			},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		})
	}
	client := fake.NewClientset(objs...)
	topo, err := GetWorkloadTopology(context.Background(), client, "prod", WorkloadKindDeployments, "big")
	if err != nil {
		t.Fatalf("GetWorkloadTopology failed: %v", err)
	}
	if !topo.Truncated {
		t.Fatalf("expected Truncated=true when node count reaches %d", maxTopologyNodes)
	}
	if len(topo.Nodes) != maxTopologyNodes {
		t.Fatalf("expected nodes capped at %d, got %d", maxTopologyNodes, len(topo.Nodes))
	}
}
