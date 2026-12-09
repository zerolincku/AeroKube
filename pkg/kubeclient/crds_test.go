package kubeclient

import (
	"context"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestCRDsAndCustomObjectsCRUD(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()

	crdObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "apiextensions.k8s.io/v1",
			"kind":       "CustomResourceDefinition",
			"metadata": map[string]any{
				"name": "inferenceservices.serving.kserve.io",
			},
			"spec": map[string]any{
				"group": "serving.kserve.io",
				"scope": "Namespaced",
				"names": map[string]any{
					"kind":       "InferenceService",
					"plural":     "inferenceservices",
					"shortNames": []any{"isvc"},
				},
				"versions": []any{
					map[string]any{
						"name":    "v1beta1",
						"served":  true,
						"storage": true,
					},
				},
			},
			"status": map[string]any{
				"conditions": []any{
					map[string]any{
						"type":   "Established",
						"status": "True",
					},
				},
			},
		},
	}

	isvcObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "serving.kserve.io/v1beta1",
			"kind":       "InferenceService",
			"metadata": map[string]any{
				"name":      "qwen-7b",
				"namespace": "ml",
				"labels": map[string]any{
					"app": "qwen",
				},
			},
			"spec": map[string]any{
				"predictor": map[string]any{"minReplicas": int64(1)},
			},
			"status": map[string]any{
				"conditions": []any{
					map[string]any{"type": "Ready", "status": "True"},
				},
			},
		},
	}

	dynClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		scheme,
		map[schema.GroupVersionResource]string{
			crdGVR: "CustomResourceDefinitionList",
			{Group: "serving.kserve.io", Version: "v1beta1", Resource: "inferenceservices"}: "InferenceServiceList",
		},
		crdObj,
		isvcObj,
	)

	crds, err := ListCRDs(ctx, dynClient)
	if err != nil {
		t.Fatalf("ListCRDs error: %v", err)
	}
	if len(crds) != 1 || crds[0].Kind != "InferenceService" || !crds[0].Established || crds[0].PreferredVersion != "v1beta1" {
		t.Fatalf("unexpected CRDs: %+v", crds)
	}

	objs, err := ListCustomObjects(ctx, dynClient, crds[0], "", "ml")
	if err != nil {
		t.Fatalf("ListCustomObjects error: %v", err)
	}
	if len(objs) != 1 || objs[0].Name != "qwen-7b" || objs[0].Status != "Ready" {
		t.Fatalf("unexpected custom objects: %+v", objs)
	}

	detail, err := GetCustomObject(ctx, dynClient, crds[0], "", "ml", "qwen-7b")
	if err != nil {
		t.Fatalf("GetCustomObject error: %v", err)
	}
	if !strings.Contains(detail.YAML, "qwen-7b") {
		t.Fatalf("expected YAML to contain qwen-7b, got: %s", detail.YAML)
	}

	updatedYAML := strings.Replace(detail.YAML, "minReplicas: 1", "minReplicas: 2", 1)
	updated, err := ApplyCustomObjectYAML(ctx, dynClient, crds[0], "", "ml", "qwen-7b", updatedYAML)
	if err != nil {
		t.Fatalf("ApplyCustomObjectYAML error: %v", err)
	}
	if !strings.Contains(updated.YAML, "minReplicas: 2") {
		t.Fatalf("expected updated YAML to contain minReplicas: 2, got: %s", updated.YAML)
	}

	wrongKindYAML := strings.Replace(detail.YAML, "kind: InferenceService", "kind: OtherKind", 1)
	if _, err := ApplyCustomObjectYAML(ctx, dynClient, crds[0], "", "ml", "qwen-7b", wrongKindYAML); err == nil {
		t.Fatalf("expected error for mismatched kind in ApplyCustomObjectYAML")
	}
	wrongAPIVersionYAML := strings.Replace(detail.YAML, "apiVersion: serving.kserve.io/v1beta1", "apiVersion: other.io/v1", 1)
	if _, err := ApplyCustomObjectYAML(ctx, dynClient, crds[0], "", "ml", "qwen-7b", wrongAPIVersionYAML); err == nil {
		t.Fatalf("expected error for mismatched apiVersion in ApplyCustomObjectYAML")
	}
	clusterCRD := crds[0]
	clusterCRD.Scope = "Cluster"
	if _, err := ApplyCustomObjectYAML(ctx, dynClient, clusterCRD, "", "", "qwen-7b", detail.YAML); err == nil {
		t.Fatalf("expected error when metadata.namespace is set on cluster-scoped CRD")
	}

	if err := DeleteCustomObject(ctx, dynClient, crds[0], "", "ml", "qwen-7b"); err != nil {
		t.Fatalf("DeleteCustomObject error: %v", err)
	}
	afterDelete, err := ListCustomObjects(ctx, dynClient, crds[0], "", "ml")
	if err != nil {
		t.Fatalf("ListCustomObjects after delete error: %v", err)
	}
	if len(afterDelete) != 0 {
		t.Fatalf("expected 0 objects after delete, got %d", len(afterDelete))
	}

	// Verify ResourceVersion backfill & strict YAML checks
	seeded := isvcObj.DeepCopy()
	seeded.SetResourceVersion("42")
	dynClient2 := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		scheme,
		map[schema.GroupVersionResource]string{
			crdGVR: "CustomResourceDefinitionList",
			{Group: "serving.kserve.io", Version: "v1beta1", Resource: "inferenceservices"}: "InferenceServiceList",
		},
		crdObj,
		seeded,
	)
	var seenRV string
	dynClient2.PrependReactor("update", "inferenceservices", func(action k8stesting.Action) (bool, runtime.Object, error) {
		upd := action.(k8stesting.UpdateAction)
		seenRV = upd.GetObject().(*unstructured.Unstructured).GetResourceVersion()
		return false, nil, nil
	})
	noRVYAML := `apiVersion: serving.kserve.io/v1beta1
kind: InferenceService
metadata:
  name: qwen-7b
  namespace: ml
spec:
  predictor:
    minReplicas: 3
`
	if _, err := ApplyCustomObjectYAML(ctx, dynClient2, crds[0], "", "ml", "qwen-7b", noRVYAML); err != nil {
		t.Fatalf("ApplyCustomObjectYAML without resourceVersion failed: %v", err)
	}
	if seenRV != "42" {
		t.Fatalf("expected backfilled resourceVersion '42', got %q", seenRV)
	}
	dupKeyYAML := noRVYAML + "spec:\n  predictor:\n    minReplicas: 4\n"
	if _, err := ApplyCustomObjectYAML(ctx, dynClient2, crds[0], "", "ml", "qwen-7b", dupKeyYAML); err == nil {
		t.Fatalf("expected duplicate top-level YAML key to be rejected")
	}
	badMetaYAML := strings.Replace(noRVYAML, "namespace: ml", "namespace: ml\n  namespce: typo", 1)
	if _, err := ApplyCustomObjectYAML(ctx, dynClient2, crds[0], "", "ml", "qwen-7b", badMetaYAML); err == nil {
		t.Fatalf("expected unknown metadata field to be rejected")
	}
	_ = metav1.ObjectMeta{}
}

func TestCRDDetailPrinterColumnsStatusAndDryRun(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	scheme := runtime.NewScheme()

	crdObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "apiextensions.k8s.io/v1",
			"kind":       "CustomResourceDefinition",
			"metadata": map[string]any{
				"name":        "certificates.cert-manager.io",
				"annotations": map[string]any{"cert-manager.io/version": "v1.15"},
			},
			"spec": map[string]any{
				"group": "cert-manager.io",
				"scope": "Namespaced",
				"names": map[string]any{
					"kind":   "Certificate",
					"plural": "certificates",
				},
				"versions": []any{
					map[string]any{
						"name":    "v1",
						"served":  true,
						"storage": true,
						"additionalPrinterColumns": []any{
							map[string]any{"name": "Ready", "type": "string", "jsonPath": `.status.conditions[?(@.type=="Ready")].status`},
							map[string]any{"name": "Secret", "type": "string", "jsonPath": ".spec.secretName"},
						},
						"schema": map[string]any{
							"openAPIV3Schema": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"spec": map[string]any{"type": "object"},
								},
							},
						},
					},
				},
			},
		},
	}

	certObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "cert-manager.io/v1",
			"kind":       "Certificate",
			"metadata":   map[string]any{"name": "tls-cert", "namespace": "default", "resourceVersion": "10"},
			"spec":       map[string]any{"secretName": "tls-secret"},
			"status": map[string]any{
				"conditions": []any{
					map[string]any{"type": "Available", "status": "True", "reason": "Issued", "message": "Certificate is up to date"},
					map[string]any{"type": "Ready", "status": "True"},
				},
			},
		},
	}

	dynClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		scheme,
		map[schema.GroupVersionResource]string{
			crdGVR: "CustomResourceDefinitionList",
			{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}: "CertificateList",
		},
		crdObj, certObj,
	)

	crdDetail, err := GetCRD(ctx, dynClient, "certificates.cert-manager.io")
	if err != nil {
		t.Fatalf("GetCRD failed: %v", err)
	}
	if len(crdDetail.AdditionalPrinterColumns) != 2 || crdDetail.OpenAPIV3Schema["type"] != "object" || !strings.Contains(crdDetail.YAML, "Certificate") {
		t.Fatalf("unexpected CRDDetail: %+v", crdDetail)
	}

	objs, err := ListCustomObjects(ctx, dynClient, crdDetail.CRDSummary, "", "default")
	if err != nil || len(objs) != 1 {
		t.Fatalf("ListCustomObjects failed: %+v err=%v", objs, err)
	}
	if objs[0].PrinterColumns["Secret"] != "tls-secret" || objs[0].PrinterColumns["Ready"] != "True" {
		t.Fatalf("unexpected printer columns: %+v", objs[0].PrinterColumns)
	}

	objDetail, err := GetCustomObject(ctx, dynClient, crdDetail.CRDSummary, "", "default", "tls-cert")
	if err != nil || len(objDetail.Conditions) != 2 || objDetail.Conditions[0].Reason != "Issued" {
		t.Fatalf("unexpected CustomObjectDetail conditions: %+v err=%v", objDetail, err)
	}

	var dryRunOpts []string
	dynClient.PrependReactor("update", "certificates", func(action k8stesting.Action) (bool, runtime.Object, error) {
		upd := action.(k8stesting.UpdateActionImpl)
		dryRunOpts = upd.UpdateOptions.DryRun
		return true, upd.GetObject(), nil
	})
	dryRes, err := ApplyCustomObjectYAML(ctx, dynClient, crdDetail.CRDSummary, "", "default", "tls-cert", strings.Replace(objDetail.YAML, "tls-secret", "tls-secret-v2", 1), true)
	if err != nil {
		t.Fatalf("ApplyCustomObjectYAML dryRun failed: %v", err)
	}
	if len(dryRunOpts) != 1 || dryRunOpts[0] != metav1.DryRunAll {
		t.Fatalf("expected DryRun=All, got %v", dryRunOpts)
	}
	if !strings.Contains(dryRes.YAML, "tls-secret-v2") {
		t.Fatalf("expected dryRun preview YAML to contain tls-secret-v2, got %s", dryRes.YAML)
	}

	// Test expanded status extraction
	for _, tc := range []struct {
		name  string
		conds []any
		want  string
	}{
		{"available", []any{map[string]any{"type": "Available", "status": "True"}}, "Available"},
		{"accepted", []any{map[string]any{"type": "Accepted", "status": "True"}}, "Accepted"},
		{"programmed", []any{map[string]any{"type": "Programmed", "status": "True"}}, "Programmed"},
		{"healthy", []any{map[string]any{"type": "Healthy", "status": "True"}}, "Healthy"},
		{"reconciled", []any{map[string]any{"type": "Reconciled", "status": "True"}}, "Reconciled"},
		{"degraded", []any{map[string]any{"type": "Ready", "status": "True"}, map[string]any{"type": "Degraded", "status": "True", "reason": "SyncError"}}, "SyncError"},
	} {
		u := &unstructured.Unstructured{Object: map[string]any{"status": map[string]any{"conditions": tc.conds}}}
		if got := extractCustomObjectStatus(u); got != tc.want {
			t.Fatalf("extractCustomObjectStatus(%s) = %q, want %q", tc.name, got, tc.want)
		}
	}

	if err := DeleteCRD(ctx, dynClient, "certificates.cert-manager.io"); err != nil {
		t.Fatalf("DeleteCRD failed: %v", err)
	}
	remaining, err := ListCRDs(ctx, dynClient)
	if err != nil || len(remaining) != 0 {
		t.Fatalf("expected 0 CRDs after DeleteCRD, got %d err=%v", len(remaining), err)
	}
}

func TestGatewayAPIExtraResourcesAndEnrichments(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	scheme := runtime.NewScheme()

	caps := DetectGatewayAPICapabilities([]CRDSummary{
		{Name: grpcRoutesCRDName, Group: GatewayAPIGroup, Versions: []string{"v1"}},
		{Name: tcpRoutesCRDName, Group: GatewayAPIGroup, Versions: []string{"v1alpha2"}},
		{Name: tlsRoutesCRDName, Group: GatewayAPIGroup, Versions: []string{"v1alpha2"}},
		{Name: referenceGrantsCRDName, Group: GatewayAPIGroup, Versions: []string{"v1beta1"}},
		{Name: backendTLSPoliciesCRDName, Group: GatewayAPIGroup, Versions: []string{"v1alpha3"}},
	})
	if !caps.Installed || caps.GRPCRouteVersion != "v1" || caps.TCPRouteVersion != "v1alpha2" ||
		caps.TLSRouteVersion != "v1alpha2" || caps.ReferenceGrantVersion != "v1beta1" || caps.BackendTLSPolicyVersion != "v1alpha3" {
		t.Fatalf("unexpected GatewayAPICapabilities: %+v", caps)
	}

	hrObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1",
			"kind":       "HTTPRoute",
			"metadata":   map[string]any{"name": "hr1", "namespace": "default", "resourceVersion": "1"},
			"spec": map[string]any{
				"parentRefs": []any{map[string]any{"name": "gw1", "sectionName": "https"}},
				"rules": []any{
					map[string]any{
						"matches": []any{
							map[string]any{
								"method":      "GET",
								"path":        map[string]any{"type": "PathPrefix", "value": "/api"},
								"headers":     []any{map[string]any{"name": "x-env", "value": "prod"}},
								"queryParams": []any{map[string]any{"name": "ver", "value": "2"}},
							},
						},
						"filters":     []any{map[string]any{"type": "RequestRedirect", "requestRedirect": map[string]any{"statusCode": int64(301)}}},
						"backendRefs": []any{map[string]any{"name": "api-svc", "port": int64(80)}},
					},
				},
			},
			"status": map[string]any{
				"parents": []any{
					map[string]any{
						"parentRef": map[string]any{"name": "gw1", "sectionName": "https"},
						"conditions": []any{
							map[string]any{"type": "Accepted", "status": "False", "reason": "NoMatchingParent", "message": "Listener not found"},
							map[string]any{"type": "ResolvedRefs", "status": "True"},
						},
					},
				},
			},
		},
	}
	grpcObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1",
			"kind":       "GRPCRoute",
			"metadata":   map[string]any{"name": "grpc1", "namespace": "default", "resourceVersion": "1"},
			"spec": map[string]any{
				"hostnames":  []any{"grpc.example.com"},
				"parentRefs": []any{map[string]any{"name": "gw1"}},
				"rules": []any{
					map[string]any{
						"matches":     []any{map[string]any{"method": map[string]any{"service": "helloworld.Greeter", "method": "SayHello"}}},
						"backendRefs": []any{map[string]any{"name": "grpc-svc", "port": int64(50051)}},
					},
				},
			},
		},
	}
	tcpObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1alpha2",
			"kind":       "TCPRoute",
			"metadata":   map[string]any{"name": "tcp1", "namespace": "default", "resourceVersion": "1"},
			"spec": map[string]any{
				"parentRefs": []any{map[string]any{"name": "gw1"}},
				"rules":      []any{map[string]any{"backendRefs": []any{map[string]any{"name": "db-svc", "port": int64(5432)}}}},
			},
		},
	}
	tlsObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1alpha2",
			"kind":       "TLSRoute",
			"metadata":   map[string]any{"name": "tls1", "namespace": "default", "resourceVersion": "1"},
			"spec": map[string]any{
				"hostnames":  []any{"tls.example.com"},
				"parentRefs": []any{map[string]any{"name": "gw1"}},
				"rules":      []any{map[string]any{"backendRefs": []any{map[string]any{"name": "tls-svc", "port": int64(8443)}}}},
			},
		},
	}
	rgObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1beta1",
			"kind":       "ReferenceGrant",
			"metadata":   map[string]any{"name": "rg1", "namespace": "backend", "resourceVersion": "1"},
			"spec": map[string]any{
				"from": []any{map[string]any{"group": GatewayAPIGroup, "kind": "HTTPRoute", "namespace": "default"}},
				"to":   []any{map[string]any{"group": "", "kind": "Service", "name": "api-svc"}},
			},
		},
	}
	btlsObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1alpha3",
			"kind":       "BackendTLSPolicy",
			"metadata":   map[string]any{"name": "btls1", "namespace": "default", "resourceVersion": "1"},
			"spec": map[string]any{
				"targetRefs": []any{map[string]any{"kind": "Service", "name": "api-svc"}},
				"validation": map[string]any{
					"hostname":          "api.internal",
					"caCertificateRefs": []any{map[string]any{"kind": "ConfigMap", "name": "ca-bundle"}},
				},
			},
		},
	}

	dynClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		scheme,
		map[schema.GroupVersionResource]string{
			{Group: GatewayAPIGroup, Version: "v1", Resource: "httproutes"}:                 "HTTPRouteList",
			{Group: GatewayAPIGroup, Version: "v1", Resource: "grpcroutes"}:                 "GRPCRouteList",
			{Group: GatewayAPIGroup, Version: "v1alpha2", Resource: "tcproutes"}:            "TCPRouteList",
			{Group: GatewayAPIGroup, Version: "v1alpha2", Resource: "tlsroutes"}:            "TLSRouteList",
			{Group: GatewayAPIGroup, Version: "v1beta1", Resource: "referencegrants"}:       "ReferenceGrantList",
			{Group: GatewayAPIGroup, Version: "v1alpha3", Resource: "backendtlspolicies"}: "BackendTLSPolicyList",
		},
		hrObj, grpcObj, tcpObj, tlsObj, rgObj, btlsObj,
	)

	hrDetail, err := GetHTTPRoute(ctx, dynClient, "v1", "default", "hr1")
	if err != nil {
		t.Fatalf("GetHTTPRoute failed: %v", err)
	}
	if len(hrDetail.Rules[0].Headers) != 1 || hrDetail.Rules[0].Headers[0] != "x-env=prod" ||
		len(hrDetail.Rules[0].QueryParams) != 1 || hrDetail.Rules[0].QueryParams[0] != "ver=2" ||
		len(hrDetail.Rules[0].Filters) != 1 || hrDetail.Rules[0].Filters[0] != "RequestRedirect(301)" ||
		hrDetail.ParentRefs[0].StatusReason != "NoMatchingParent" {
		t.Fatalf("unexpected enriched HTTPRoute: %+v", hrDetail)
	}

	if items, err := ListGRPCRoutes(ctx, dynClient, "v1", "default"); err != nil || len(items) != 1 || items[0].Rules[0].Matches[0] != "helloworld.Greeter/SayHello" {
		t.Fatalf("unexpected GRPCRoutes: %+v err=%v", items, err)
	}
	if items, err := ListTCPRoutes(ctx, dynClient, "v1alpha2", "default"); err != nil || len(items) != 1 || items[0].Backends[0].Port != 5432 {
		t.Fatalf("unexpected TCPRoutes: %+v err=%v", items, err)
	}
	if items, err := ListTLSRoutes(ctx, dynClient, "v1alpha2", "default"); err != nil || len(items) != 1 || items[0].Hostnames[0] != "tls.example.com" {
		t.Fatalf("unexpected TLSRoutes: %+v err=%v", items, err)
	}
	if items, err := ListReferenceGrants(ctx, dynClient, "v1beta1", "backend"); err != nil || len(items) != 1 || items[0].From[0].Namespace != "default" {
		t.Fatalf("unexpected ReferenceGrants: %+v err=%v", items, err)
	}
	if detail, err := GetBackendTLSPolicy(ctx, dynClient, "v1alpha3", "default", "btls1"); err != nil || detail.Hostname != "api.internal" || len(detail.CACertRefs) != 1 {
		t.Fatalf("unexpected BackendTLSPolicy: %+v err=%v", detail, err)
	}
	if err := DeleteGRPCRoute(ctx, dynClient, "v1", "default", "grpc1"); err != nil {
		t.Fatalf("DeleteGRPCRoute failed: %v", err)
	}
}
