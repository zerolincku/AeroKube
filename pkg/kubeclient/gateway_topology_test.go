package kubeclient

import (
	"context"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8sfake "k8s.io/client-go/kubernetes/fake"
)

func TestBuildHTTPRouteSummaryStructured(t *testing.T) {
	t.Parallel()

	hr := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1",
			"kind":       "HTTPRoute",
			"metadata":   map[string]any{"name": "kserve-route", "namespace": "default"},
			"spec": map[string]any{
				"hostnames": []any{"llm.example.com"},
				"rules": []any{
					map[string]any{
						"matches": []any{
							map[string]any{
								"path":    map[string]any{"type": "PathPrefix", "value": "/default/qwen/v1/completions"},
								"method":  "POST",
								"headers": []any{map[string]any{"name": "x-env", "value": "prod"}},
							},
						},
						"filters": []any{
							map[string]any{
								"type": "URLRewrite",
								"urlRewrite": map[string]any{
									"hostname": "internal.svc",
									"path":     map[string]any{"type": "ReplacePrefixMatch", "replacePrefixMatch": "/v1/completions"},
								},
							},
							map[string]any{
								"type": "RequestHeaderModifier",
								"requestHeaderModifier": map[string]any{
									"set":    []any{map[string]any{"name": "x-trace", "value": "1"}},
									"remove": []any{"x-debug"},
								},
							},
						},
						"timeouts": map[string]any{"request": "30s", "backendRequest": "25s"},
						"backendRefs": []any{
							map[string]any{"name": "qwen-svc", "port": int64(8000), "weight": int64(1)},
						},
					},
				},
			},
		},
	}

	s := buildHTTPRouteSummary(hr)
	if len(s.Rules) != 1 {
		t.Fatalf("expected 1 rule, got %d", len(s.Rules))
	}
	r := s.Rules[0]
	if len(r.MatchItems) != 1 || r.MatchItems[0].PathType != "PathPrefix" || r.MatchItems[0].Method != "POST" {
		t.Fatalf("unexpected match_items: %+v", r.MatchItems)
	}
	if len(r.MatchItems[0].Headers) != 1 || r.MatchItems[0].Headers[0] != "x-env=prod" {
		t.Fatalf("unexpected match headers: %+v", r.MatchItems[0].Headers)
	}
	if len(r.FilterItems) != 2 {
		t.Fatalf("expected 2 filter_items, got %+v", r.FilterItems)
	}
	if !strings.Contains(r.FilterItems[0].Detail, "prefix→/v1/completions") || !strings.Contains(r.FilterItems[0].Detail, "host→internal.svc") {
		t.Fatalf("expected URLRewrite detail, got %+v", r.FilterItems[0])
	}
	if r.FilterItems[1].Type != "RequestHeaderModifier" || !strings.Contains(r.FilterItems[1].Detail, "x-trace=1") || !strings.Contains(r.FilterItems[1].Detail, "-x-debug") {
		t.Fatalf("unexpected header modifier detail: %+v", r.FilterItems[1])
	}
	if r.Timeouts != "req=30s, backend=25s" {
		t.Fatalf("unexpected timeouts: %q", r.Timeouts)
	}
	if len(r.Filters) != 2 || !strings.Contains(r.Filters[0], "prefix→/v1/completions") {
		t.Fatalf("expected legacy filters enriched, got %+v", r.Filters)
	}
}

func TestGetHTTPRouteTopologyWithCache(t *testing.T) {
	t.Parallel()

	scheme := runtime.NewScheme()
	gvrList := map[schema.GroupVersionResource]string{
		{Group: GatewayAPIGroup, Version: "v1", Resource: "gatewayclasses"}:        "GatewayClassList",
		{Group: GatewayAPIGroup, Version: "v1", Resource: "gateways"}:              "GatewayList",
		{Group: GatewayAPIGroup, Version: "v1", Resource: "httproutes"}:            "HTTPRouteList",
		{Group: GatewayAPIGroup, Version: "v1beta1", Resource: "referencegrants"}:  "ReferenceGrantList",
	}
	gc := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1",
			"kind":       "GatewayClass",
			"metadata":   map[string]any{"name": "eg"},
			"spec":       map[string]any{"controllerName": "gateway.envoyproxy.io/controller"},
			"status":     map[string]any{"conditions": []any{map[string]any{"type": "Accepted", "status": "True"}}},
		},
	}
	gw := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1",
			"kind":       "Gateway",
			"metadata":   map[string]any{"name": "kserve-gw", "namespace": "kserve"},
			"spec": map[string]any{
				"gatewayClassName": "eg",
				"listeners":        []any{map[string]any{"name": "http", "protocol": "HTTP", "port": int64(80)}},
			},
			"status": map[string]any{
				"addresses":  []any{map[string]any{"value": "10.0.0.8"}},
				"conditions": []any{map[string]any{"type": "Accepted", "status": "True"}, map[string]any{"type": "Programmed", "status": "True"}},
			},
		},
	}
	hr := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1",
			"kind":       "HTTPRoute",
			"metadata":   map[string]any{"name": "qwen-route", "namespace": "default"},
			"spec": map[string]any{
				"parentRefs": []any{map[string]any{"name": "kserve-gw", "namespace": "kserve", "sectionName": "http"}},
				"rules": []any{
					map[string]any{
						"matches":     []any{map[string]any{"path": map[string]any{"type": "PathPrefix", "value": "/default/qwen/v1/completions"}}},
						"filters":     []any{map[string]any{"type": "URLRewrite", "urlRewrite": map[string]any{"path": map[string]any{"type": "ReplacePrefixMatch", "replacePrefixMatch": "/v1/completions"}}}},
						"backendRefs": []any{map[string]any{"name": "qwen-svc", "port": int64(8000), "weight": int64(1)}},
					},
					map[string]any{
						"matches":     []any{map[string]any{"path": map[string]any{"type": "PathPrefix", "value": "/default/qwen/v1/chat/completions"}}},
						"filters":     []any{map[string]any{"type": "URLRewrite", "urlRewrite": map[string]any{"path": map[string]any{"type": "ReplacePrefixMatch", "replacePrefixMatch": "/v1/chat/completions"}}}},
						"backendRefs": []any{map[string]any{"name": "qwen-svc", "port": int64(8000), "weight": int64(1)}},
					},
					map[string]any{
						"matches": []any{
							map[string]any{"path": map[string]any{"type": "Exact", "value": "/v1/completions"}},
							map[string]any{"path": map[string]any{"type": "Exact", "value": "/v1/chat/completions"}},
						},
						"backendRefs": []any{
							map[string]any{"name": "qwen-svc", "port": int64(8000), "weight": int64(80)},
							map[string]any{"name": "canary-svc", "namespace": "canary", "port": int64(8000), "weight": int64(20)},
						},
					},
				},
			},
			"status": map[string]any{
				"parents": []any{
					map[string]any{
						"parentRef":  map[string]any{"name": "kserve-gw", "namespace": "kserve", "sectionName": "http"},
						"conditions": []any{map[string]any{"type": "Accepted", "status": "True"}, map[string]any{"type": "ResolvedRefs", "status": "True"}},
					},
				},
			},
		},
	}

	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, gvrList, hr)
	ctx := t.Context()
	if _, err := dyn.Resource(schema.GroupVersionResource{Group: GatewayAPIGroup, Version: "v1", Resource: "gatewayclasses"}).Create(ctx, gc, metav1.CreateOptions{}); err != nil {
		t.Fatalf("seed gatewayclass: %v", err)
	}
	if _, err := dyn.Resource(schema.GroupVersionResource{Group: GatewayAPIGroup, Version: "v1", Resource: "gateways"}).Namespace("kserve").Create(ctx, gw, metav1.CreateOptions{}); err != nil {
		t.Fatalf("seed gateway: %v", err)
	}
	isController := true
	replicas := int32(1)
	k8sClient := k8sfake.NewSimpleClientset(
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "qwen-svc", Namespace: "default"},
			Spec:       corev1.ServiceSpec{Type: corev1.ServiceTypeClusterIP, Selector: map[string]string{"app": "qwen"}},
		},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "qwen-deploy", Namespace: "default"},
			Spec:       appsv1.DeploymentSpec{Replicas: &replicas},
			Status:     appsv1.DeploymentStatus{ReadyReplicas: 1},
		},
		&appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{
				Name:            "qwen-rs",
				Namespace:       "default",
				OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: "qwen-deploy", Controller: &isController}},
			},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:            "qwen-pod-0",
				Namespace:       "default",
				Labels:          map[string]string{"app": "qwen"},
				OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "qwen-rs", Controller: &isController}},
			},
			Status: corev1.PodStatus{
				Phase:      corev1.PodRunning,
				Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}},
			},
		},
	)

	caps := GatewayAPICapabilities{
		Installed:             true,
		GatewayClassVersion:   "v1",
		GatewayVersion:        "v1",
		HTTPRouteVersion:      "v1",
		ReferenceGrantVersion: "v1beta1",
	}

	topo, err := GetHTTPRouteTopologyWithCache(context.Background(), k8sClient, nil, dyn, caps, "default", "qwen-route")
	if err != nil {
		t.Fatalf("GetHTTPRouteTopologyWithCache failed: %v", err)
	}
	if topo.RootID != "HTTPRoute/default/qwen-route" {
		t.Fatalf("unexpected root_id: %s", topo.RootID)
	}

	nodeKinds := make(map[string]int)
	var missingGrantNode *TopologyNode
	for i := range topo.Nodes {
		n := &topo.Nodes[i]
		nodeKinds[n.Kind]++
		if n.Kind == "ReferenceGrant" {
			missingGrantNode = n
		}
	}
	if nodeKinds["GatewayClass"] != 1 || nodeKinds["Gateway"] != 1 || nodeKinds["HTTPRoute"] != 1 || nodeKinds["RouteRule"] != 2 || nodeKinds["Service"] != 2 || nodeKinds["Deployment"] != 1 || nodeKinds["Pod"] != 1 {
		t.Fatalf("unexpected node counts: %+v (nodes: %+v)", nodeKinds, topo.Nodes)
	}
	if missingGrantNode == nil || missingGrantNode.Status != "error" {
		t.Fatalf("expected missing ReferenceGrant error node for cross-ns backend, got %+v", missingGrantNode)
	}

	has80, has20 := false, false
	for _, e := range topo.Edges {
		if strings.Contains(e.Label, "80%") {
			has80 = true
		}
		if strings.Contains(e.Label, "20%") {
			has20 = true
		}
	}
	if !has80 || !has20 {
		t.Fatalf("expected 80%%/20%% weight edge labels, got %+v", topo.Edges)
	}

	globalTopo, err := GetGatewayAPITopologyWithCache(context.Background(), k8sClient, nil, dyn, caps, "_all")
	if err != nil {
		t.Fatalf("GetGatewayAPITopologyWithCache failed: %v", err)
	}
	if len(globalTopo.Nodes) < 4 || len(globalTopo.Edges) < 3 {
		t.Fatalf("expected populated global gateway topology, got %+v", globalTopo)
	}
}
