package kubeclient

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
)

func TestDetectGatewayAPICapabilities(t *testing.T) {
	t.Parallel()

	caps := DetectGatewayAPICapabilities([]CRDSummary{
		{Name: "gatewayclasses.gateway.networking.k8s.io", Group: GatewayAPIGroup, Versions: []string{"v1beta1", "v1"}},
		{Name: "gateways.gateway.networking.k8s.io", Group: GatewayAPIGroup, Versions: []string{"v1beta1"}},
		{Name: "httproutes.gateway.networking.k8s.io", Group: GatewayAPIGroup, Versions: []string{"v1"}},
	})
	if !caps.Installed {
		t.Fatalf("expected Installed=true")
	}
	if caps.GatewayClassVersion != "v1" {
		t.Fatalf("expected v1 for GatewayClass, got %s", caps.GatewayClassVersion)
	}
	if caps.GatewayVersion != "v1beta1" {
		t.Fatalf("expected v1beta1 for Gateway, got %s", caps.GatewayVersion)
	}
	if caps.HTTPRouteVersion != "v1" {
		t.Fatalf("expected v1 for HTTPRoute, got %s", caps.HTTPRouteVersion)
	}

	empty := DetectGatewayAPICapabilities(nil)
	if empty.Installed {
		t.Fatalf("expected Installed=false when no gateway CRDs present")
	}
}

func TestGatewayAPIClientCRUD(t *testing.T) {
	t.Parallel()

	scheme := runtime.NewScheme()
	gcObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1",
			"kind":       "GatewayClass",
			"metadata": map[string]any{
				"name":            "eg",
				"resourceVersion": "1",
			},
			"spec": map[string]any{
				"controllerName": "gateway.envoyproxy.io/gatewayclass-controller",
				"description":    "Envoy Gateway Class",
			},
			"status": map[string]any{
				"conditions": []any{
					map[string]any{"type": "Accepted", "status": "True", "reason": "Accepted"},
				},
			},
		},
	}
	gwObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1",
			"kind":       "Gateway",
			"metadata": map[string]any{
				"name":            "public-gw",
				"namespace":       "default",
				"resourceVersion": "2",
			},
			"spec": map[string]any{
				"gatewayClassName": "eg",
				"listeners": []any{
					map[string]any{"name": "http", "protocol": "HTTP", "port": int64(80), "hostname": "*.example.com"},
				},
			},
			"status": map[string]any{
				"addresses": []any{
					map[string]any{"type": "IPAddress", "value": "10.0.0.10"},
				},
				"listeners": []any{
					map[string]any{"name": "http", "attachedRoutes": int64(3)},
				},
				"conditions": []any{
					map[string]any{"type": "Accepted", "status": "True", "reason": "Accepted"},
					map[string]any{"type": "Programmed", "status": "True", "reason": "Programmed"},
				},
			},
		},
	}
	hrObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1",
			"kind":       "HTTPRoute",
			"metadata": map[string]any{
				"name":            "api-route",
				"namespace":       "default",
				"resourceVersion": "3",
			},
			"spec": map[string]any{
				"hostnames": []any{"api.example.com"},
				"parentRefs": []any{
					map[string]any{"name": "public-gw", "sectionName": "http"},
				},
				"rules": []any{
					map[string]any{
						"matches": []any{
							map[string]any{
								"path": map[string]any{"type": "PathPrefix", "value": "/v1"},
							},
						},
						"backendRefs": []any{
							map[string]any{"name": "api-svc", "port": int64(8080), "weight": int64(100)},
						},
					},
				},
			},
			"status": map[string]any{
				"parents": []any{
					map[string]any{
						"parentRef": map[string]any{"name": "public-gw", "sectionName": "http"},
						"conditions": []any{
							map[string]any{"type": "Accepted", "status": "True"},
							map[string]any{"type": "ResolvedRefs", "status": "True"},
						},
					},
				},
			},
		},
	}

	dynClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		scheme,
		map[schema.GroupVersionResource]string{
			{Group: GatewayAPIGroup, Version: "v1", Resource: "gatewayclasses"}: "GatewayClassList",
			{Group: GatewayAPIGroup, Version: "v1", Resource: "gateways"}:       "GatewayList",
			{Group: GatewayAPIGroup, Version: "v1", Resource: "httproutes"}:     "HTTPRouteList",
		},
		gcObj, hrObj,
	)

	ctx := t.Context()
	// meta.UnsafeGuessKindToResource 将 Gateway 误复数化为 gatewaies，因此通过正确 GVR 写入测试对象。
	if _, err := dynClient.Resource(schema.GroupVersionResource{Group: GatewayAPIGroup, Version: "v1", Resource: "gateways"}).Namespace("default").Create(ctx, gwObj, metav1.CreateOptions{}); err != nil {
		t.Fatalf("seed gateway: %v", err)
	}

	classes, err := ListGatewayClasses(ctx, dynClient, "v1")
	if err != nil || len(classes) != 1 || !classes[0].Accepted || classes[0].ControllerName != "gateway.envoyproxy.io/gatewayclass-controller" {
		t.Fatalf("unexpected gatewayclasses: %+v err=%v", classes, err)
	}

	gateways, err := ListGateways(ctx, dynClient, "v1", "_all")
	if err != nil || len(gateways) != 1 || !gateways[0].Programmed || gateways[0].AttachedRoutes != 3 || len(gateways[0].Addresses) != 1 {
		t.Fatalf("unexpected gateways: %+v err=%v", gateways, err)
	}

	routes, err := ListHTTPRoutes(ctx, dynClient, "v1", "default")
	if err != nil || len(routes) != 1 || !routes[0].Accepted || !routes[0].ResolvedRefs || len(routes[0].Rules) != 1 {
		t.Fatalf("unexpected httproutes: %+v err=%v", routes, err)
	}
	if routes[0].Rules[0].Matches[0] != "/v1" || routes[0].Rules[0].Backends[0].Name != "api-svc" {
		t.Fatalf("unexpected rule parsing: %+v", routes[0].Rules[0])
	}

	updatedHR, err := ApplyHTTPRouteYAML(ctx, dynClient, "v1", "default", "api-route", `
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: api-route
  namespace: default
spec:
  hostnames:
    - api2.example.com
`)
	if err != nil || len(updatedHR.Hostnames) != 1 || updatedHR.Hostnames[0] != "api2.example.com" {
		t.Fatalf("unexpected updated httproute: %+v err=%v", updatedHR, err)
	}

	if err := DeleteHTTPRoute(ctx, dynClient, "v1", "default", "api-route"); err != nil {
		t.Fatalf("delete httproute failed: %v", err)
	}
}
