package kubeclient

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
)

func TestGetNodeAndPodMetrics(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()

	nodeMetric := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "metrics.k8s.io/v1beta1",
			"kind":       "NodeMetrics",
			"metadata": map[string]any{
				"name": "k3s-master",
			},
			"timestamp": "2026-12-01T09:00:00Z",
			"window":    "30s",
			"usage": map[string]any{
				"cpu":    "250000000n", // 250m
				"memory": "1048576Ki",  // 1 GiB
			},
		},
	}

	podMetric := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "metrics.k8s.io/v1beta1",
			"kind":       "PodMetrics",
			"metadata": map[string]any{
				"name":      "nginx-abc",
				"namespace": "default",
			},
			"timestamp": "2026-12-01T09:00:00Z",
			"containers": []any{
				map[string]any{
					"name": "nginx",
					"usage": map[string]any{
						"cpu":    "120m",
						"memory": "64Mi",
					},
				},
				map[string]any{
					"name": "sidecar",
					"usage": map[string]any{
						"cpu":    "30m",
						"memory": "32Mi",
					},
				},
			},
		},
	}

	dynClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		scheme,
		map[schema.GroupVersionResource]string{
			nodeMetricsGVR: "NodeMetricsList",
			podMetricsGVR:  "PodMetricsList",
		},
	)
	if _, err := dynClient.Resource(nodeMetricsGVR).Create(ctx, nodeMetric, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create nodeMetric: %v", err)
	}
	if _, err := dynClient.Resource(podMetricsGVR).Namespace("default").Create(ctx, podMetric, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create podMetric: %v", err)
	}

	nodeSnap, err := GetNodeMetrics(ctx, dynClient)
	if err != nil {
		t.Fatalf("GetNodeMetrics error: %v", err)
	}
	if !nodeSnap.Available || len(nodeSnap.Items) != 1 {
		t.Fatalf("unexpected node metrics snapshot: %+v", nodeSnap)
	}
	nm := nodeSnap.Items["k3s-master"]
	if nm.CPUMilli != 250 || nm.MemoryBytes != 1024*1024*1024 {
		t.Fatalf("unexpected parsed node metric: %+v", nm)
	}

	podSnap, err := GetPodMetrics(ctx, dynClient, "default")
	if err != nil {
		t.Fatalf("GetPodMetrics error: %v", err)
	}
	if !podSnap.Available || len(podSnap.Items) != 1 {
		t.Fatalf("unexpected pod metrics snapshot: %+v", podSnap)
	}
	pm := podSnap.Items["default/nginx-abc"]
	if pm.CPUMilli != 150 || pm.MemoryBytes != 96*1024*1024 || len(pm.Containers) != 2 {
		t.Fatalf("unexpected parsed pod metric: %+v", pm)
	}
}
