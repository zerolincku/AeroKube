package kubeclient

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestPodExtendedResourcesAndNetworkInfo(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "train-worker-0",
			Namespace: "ai",
			Annotations: map[string]string{
				"kubernetes.io/ingress-bandwidth": "10G",
				"kubernetes.io/egress-bandwidth":  "10G",
				"k8s.v1.cni.cncf.io/networks":     "rdma-net-0, sriov-net-1",
				"k8s.v1.cni.cncf.io/network-status": `[
					{"name":"cilium","interface":"eth0","ips":["10.244.1.12"],"mac":"aa:bb:cc:dd:ee:01","default":true},
					{"name":"ai/rdma-net-0","interface":"net1","ips":["192.168.100.12"],"mac":"aa:bb:cc:dd:ee:02","device-info":{"pci":{"pci-address":"0000:81:00.1"}}}
				]`,
			},
		},
		Spec: corev1.PodSpec{
			HostNetwork: false,
			DNSPolicy:   corev1.DNSClusterFirst,
			Containers: []corev1.Container{{
				Name:  "trainer",
				Image: "nvcr.io/nvidia/pytorch:24.09",
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceCPU:              resource.MustParse("8"),
						corev1.ResourceMemory:           resource.MustParse("32Gi"),
						corev1.ResourceEphemeralStorage: resource.MustParse("20Gi"),
						"nvidia.com/gpu":                resource.MustParse("2"),
						"rdma/hca":                      resource.MustParse("1"),
						"hugepages-2Mi":                 resource.MustParse("2Gi"),
					},
					Limits: corev1.ResourceList{
						corev1.ResourceCPU:              resource.MustParse("16"),
						corev1.ResourceMemory:           resource.MustParse("64Gi"),
						corev1.ResourceEphemeralStorage: resource.MustParse("40Gi"),
						"nvidia.com/gpu":                resource.MustParse("2"),
						"rdma/hca":                      resource.MustParse("1"),
						"hugepages-2Mi":                 resource.MustParse("2Gi"),
					},
				},
			}},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, PodIP: "10.244.1.12"},
	}

	detail := buildPodDetail(pod, "apiVersion: v1\nkind: Pod\n")
	if detail.ExtendedRequests["nvidia.com/gpu"] != "2" || detail.ExtendedRequests["rdma/hca"] != "1" || detail.ExtendedRequests["hugepages-2Mi"] != "2Gi" {
		t.Fatalf("unexpected pod ExtendedRequests: %+v", detail.ExtendedRequests)
	}
	if detail.ExtendedLimits["nvidia.com/gpu"] != "2" || detail.ExtendedLimits["rdma/hca"] != "1" {
		t.Fatalf("unexpected pod ExtendedLimits: %+v", detail.ExtendedLimits)
	}
	if len(detail.Containers) != 1 || detail.Containers[0].EphemeralStorageLimit != "40Gi" || detail.Containers[0].ExtendedLimits["rdma/hca"] != "1" {
		t.Fatalf("unexpected container resources: %+v", detail.Containers)
	}
	if detail.NetworkInfo == nil {
		t.Fatal("expected NetworkInfo to be parsed")
	}
	if detail.NetworkInfo.IngressBandwidth != "10G" || detail.NetworkInfo.EgressBandwidth != "10G" {
		t.Fatalf("unexpected bandwidth: %+v", detail.NetworkInfo)
	}
	if len(detail.NetworkInfo.RequestedNetworks) != 2 || len(detail.NetworkInfo.Interfaces) != 2 {
		t.Fatalf("unexpected Multus interfaces: %+v", detail.NetworkInfo)
	}
	if detail.NetworkInfo.Interfaces[1].PCIAddr != "0000:81:00.1" {
		t.Fatalf("expected PCI address on net1, got %+v", detail.NetworkInfo.Interfaces[1])
	}
}

func TestManagedQuotaExtendedResourcesRoundTrip(t *testing.T) {
	ctx := context.Background()
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "gpu-team"}}
	client := fake.NewClientset(ns)

	cfg := QuotaConfig{
		Enabled:       true,
		CPURequest:    "16",
		CPULimit:      "32",
		MemoryRequest: "64Gi",
		MemoryLimit:   "128Gi",
		PodLimit:      50,
		ExtendedHard: map[string]string{
			"requests.nvidia.com/gpu": "8",
			"requests.rdma/hca":       "4",
			"requests.hugepages-2Mi":  "16Gi",
		},
	}
	if err := UpsertOrDeleteManagedQuota(ctx, client, "gpu-team", cfg); err != nil {
		t.Fatalf("UpsertOrDeleteManagedQuota failed: %v", err)
	}

	detail, err := GetNamespaceExtendedDetail(ctx, client, "gpu-team")
	if err != nil {
		t.Fatalf("GetNamespaceExtendedDetail failed: %v", err)
	}
	if detail.ManagedQuota.ExtendedHard["requests.nvidia.com/gpu"] != "8" ||
		detail.ManagedQuota.ExtendedHard["requests.rdma/hca"] != "4" ||
		detail.ManagedQuota.ExtendedHard["requests.hugepages-2Mi"] != "16Gi" {
		t.Fatalf("unexpected ManagedQuota.ExtendedHard: %+v", detail.ManagedQuota.ExtendedHard)
	}
	if len(detail.ExtendedQuotas) != 3 {
		t.Fatalf("expected 3 ExtendedQuotas, got %+v", detail.ExtendedQuotas)
	}
	if detail.GPULimit != 8 {
		t.Fatalf("expected legacy GPULimit=8, got %d", detail.GPULimit)
	}
}
