package kubeclient

import (
	"context"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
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
}
