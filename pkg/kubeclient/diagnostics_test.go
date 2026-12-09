package kubeclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"
)

func generateTestCertPEM(t *testing.T, notBefore, notAfter time.Time) []byte {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "aero-kube-client"},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestListNodesAndGetNode_ExtendedFields(t *testing.T) {
	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name:        "gpu-node-1",
			Annotations: map[string]string{"owner": "ml-team", "node.alpha.kubernetes.io/ttl": "0"},
		},
		Status: corev1.NodeStatus{
			Conditions: []corev1.NodeCondition{
				{Type: corev1.NodeReady, Status: corev1.ConditionTrue},
				{Type: corev1.NodeMemoryPressure, Status: corev1.ConditionTrue},
				{Type: corev1.NodeDiskPressure, Status: corev1.ConditionFalse},
				{Type: corev1.NodePIDPressure, Status: corev1.ConditionTrue},
				{Type: corev1.NodeNetworkUnavailable, Status: corev1.ConditionTrue},
			},
			Capacity: corev1.ResourceList{
				corev1.ResourceCPU:              resource.MustParse("8"),
				corev1.ResourceMemory:           resource.MustParse("32Gi"),
				corev1.ResourcePods:             resource.MustParse("110"),
				corev1.ResourceEphemeralStorage: resource.MustParse("100Gi"),
				"nvidia.com/gpu":                resource.MustParse("2"),
				"hugepages-2Mi":                 resource.MustParse("1Gi"),
				"hugepages-1Gi":                 resource.MustParse("0"),
			},
			Allocatable: corev1.ResourceList{
				corev1.ResourceCPU:              resource.MustParse("7800m"),
				corev1.ResourceMemory:           resource.MustParse("30Gi"),
				corev1.ResourcePods:             resource.MustParse("110"),
				corev1.ResourceEphemeralStorage: resource.MustParse("90Gi"),
				"nvidia.com/gpu":                resource.MustParse("2"),
				"hugepages-2Mi":                 resource.MustParse("1Gi"),
			},
			VolumesAttached: []corev1.AttachedVolume{
				{Name: "kubernetes.io/csi/ebs.csi.aws.com^vol-123", DevicePath: "/dev/nvme1n1"},
			},
			VolumesInUse: []corev1.UniqueVolumeName{
				"kubernetes.io/csi/ebs.csi.aws.com^vol-123",
			},
		},
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "train-0", Namespace: "ml"},
		Spec: corev1.PodSpec{
			NodeName: "gpu-node-1",
			Containers: []corev1.Container{{
				Name: "trainer",
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse("2"),
						corev1.ResourceMemory: resource.MustParse("4Gi"),
					},
					Limits: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse("4"),
						corev1.ResourceMemory: resource.MustParse("8Gi"),
						"nvidia.com/gpu":      resource.MustParse("1"),
					},
				},
			}},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}

	client := fake.NewClientset(node, pod)
	nodes, err := ListNodes(context.Background(), client)
	if err != nil || len(nodes) != 1 {
		t.Fatalf("ListNodes failed: err=%v len=%d", err, len(nodes))
	}
	n := nodes[0]
	if !n.MemoryPressure || n.DiskPressure || !n.PIDPressure || !n.NetworkUnavailable {
		t.Fatalf("unexpected pressure flags: %+v", n)
	}
	if n.CPULimitMilli != 4000 || n.MemoryLimitBytes != 8*1024*1024*1024 {
		t.Fatalf("unexpected limits aggregation: cpu=%d mem=%d", n.CPULimitMilli, n.MemoryLimitBytes)
	}
	if n.ExtendedCapacity["nvidia.com/gpu"] != "2" || n.ExtendedAllocatable["nvidia.com/gpu"] != "2" || n.ExtendedRequested["nvidia.com/gpu"] != "1" {
		t.Fatalf("unexpected GPU extended resources: cap=%v alloc=%v req=%v", n.ExtendedCapacity, n.ExtendedAllocatable, n.ExtendedRequested)
	}
	if _, zeroPresent := n.ExtendedCapacity["hugepages-1Gi"]; zeroPresent {
		t.Fatalf("expected zero hugepages-1Gi to be omitted, got %v", n.ExtendedCapacity)
	}
	if len(n.VolumesAttached) != 1 || n.VolumesAttached[0].DevicePath != "/dev/nvme1n1" || len(n.VolumesInUse) != 1 {
		t.Fatalf("unexpected volume fields: attached=%+v inUse=%+v", n.VolumesAttached, n.VolumesInUse)
	}
	if n.Annotations["owner"] != "ml-team" {
		t.Fatalf("expected annotations on NodeSummary, got %v", n.Annotations)
	}

	detail, err := GetNode(context.Background(), client, "gpu-node-1")
	if err != nil {
		t.Fatalf("GetNode failed: %v", err)
	}
	if !detail.MemoryPressure || detail.ExtendedRequested["nvidia.com/gpu"] != "1" || len(detail.VolumesAttached) != 1 {
		t.Fatalf("unexpected GetNode extended fields: %+v", detail)
	}
}

func TestUpdateNodeMetadataWithAnnotations_ProtectsSystemAnnotations(t *testing.T) {
	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name: "worker-ann",
			Annotations: map[string]string{
				"kubeadm.alpha.kubernetes.io/cri-socket":   "unix:///run/containerd/containerd.sock",
				"node.alpha.kubernetes.io/ttl":             "0",
				"volumes.kubernetes.io/controller-managed": "true",
				"csi.volume.kubernetes.io/nodeid":          "worker-ann",
				"kubernetes.io/hostname":                   "worker-ann",
				"custom/old":                               "remove-me",
			},
		},
	}
	client := fake.NewClientset(node)
	newAnns := map[string]string{
		"kubeadm.alpha.kubernetes.io/cri-socket": "spoofed",
		"kubernetes.io/hostname":                 "spoofed",
		"custom/new":                             "keep-me",
	}
	updated, err := UpdateNodeMetadataWithAnnotations(context.Background(), client, "worker-ann", nil, &newAnns, nil)
	if err != nil {
		t.Fatalf("UpdateNodeMetadataWithAnnotations failed: %v", err)
	}
	if updated.Annotations["kubeadm.alpha.kubernetes.io/cri-socket"] != "unix:///run/containerd/containerd.sock" {
		t.Fatalf("protected kubeadm annotation was overwritten: %v", updated.Annotations)
	}
	if updated.Annotations["csi.volume.kubernetes.io/nodeid"] != "worker-ann" || updated.Annotations["volumes.kubernetes.io/controller-managed"] != "true" {
		t.Fatalf("protected CSI/volume annotations lost: %v", updated.Annotations)
	}
	if updated.Annotations["custom/new"] != "keep-me" {
		t.Fatalf("expected custom annotation to be updated: %v", updated.Annotations)
	}
	if _, exists := updated.Annotations["custom/old"]; exists {
		t.Fatalf("expected removed custom annotation to be deleted: %v", updated.Annotations)
	}
}

func TestGetClusterDiagnostics_ChecksCertExpirySkewAndComponents(t *testing.T) {
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer tlsSrv.Close()

	now := time.Now()
	soonCert := generateTestCertPEM(t, now.Add(-24*time.Hour), now.Add(10*24*time.Hour))

	isDefault := "true"
	replicas := int32(2)
	renewTime := metav1.NewMicroTime(now.Add(-10 * time.Second))
	holder := "master-1"

	client := fake.NewClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system"}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "default"}},
		&corev1.Node{
			ObjectMeta: metav1.ObjectMeta{Name: "node-1"},
			Status: corev1.NodeStatus{
				NodeInfo:   corev1.NodeSystemInfo{KubeletVersion: "v1.29.4"},
				Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
				Capacity: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("4"),
					corev1.ResourceMemory: resource.MustParse("8Gi"),
					corev1.ResourcePods:   resource.MustParse("110"),
					"nvidia.com/gpu":      resource.MustParse("1"),
				},
				Allocatable: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("4"),
					corev1.ResourceMemory: resource.MustParse("8Gi"),
					corev1.ResourcePods:   resource.MustParse("110"),
					"nvidia.com/gpu":      resource.MustParse("1"),
				},
			},
		},
		&corev1.Node{
			ObjectMeta: metav1.ObjectMeta{Name: "node-2"},
			Spec:       corev1.NodeSpec{Unschedulable: true},
			Status: corev1.NodeStatus{
				NodeInfo:   corev1.NodeSystemInfo{KubeletVersion: "v1.31.1"},
				Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionFalse}},
				Capacity: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("4"),
					corev1.ResourceMemory: resource.MustParse("8Gi"),
					corev1.ResourcePods:   resource.MustParse("110"),
				},
				Allocatable: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("4"),
					corev1.ResourceMemory: resource.MustParse("8Gi"),
					corev1.ResourcePods:   resource.MustParse("110"),
				},
			},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "etcd-master", Namespace: "kube-system", Labels: map[string]string{"component": "etcd"}},
			Spec: corev1.PodSpec{
				NodeName: "node-1",
				Containers: []corev1.Container{{
					Name: "etcd",
					Resources: corev1.ResourceRequirements{
						Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("200m"), corev1.ResourceMemory: resource.MustParse("256Mi")},
						Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1"), corev1.ResourceMemory: resource.MustParse("1Gi")},
					},
				}},
			},
			Status: corev1.PodStatus{
				Phase:      corev1.PodRunning,
				Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}},
			},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "pending-job", Namespace: "default"},
			Spec:       corev1.PodSpec{NodeName: "node-1"},
			Status:     corev1.PodStatus{Phase: corev1.PodPending},
		},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "coredns", Namespace: "kube-system"},
			Spec:       appsv1.DeploymentSpec{Replicas: &replicas},
			Status:     appsv1.DeploymentStatus{ReadyReplicas: 2},
		},
		&coordinationv1.Lease{
			ObjectMeta: metav1.ObjectMeta{Name: "kube-scheduler", Namespace: "kube-system"},
			Spec:       coordinationv1.LeaseSpec{HolderIdentity: &holder, RenewTime: &renewTime},
		},
		&storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{Name: "local-path", Annotations: map[string]string{"storageclass.kubernetes.io/is-default-class": isDefault}},
		},
	)

	scheme := runtime.NewScheme()
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		nodeMetricsGVR: "NodeMetricsList",
		crdGVR:         "CustomResourceDefinitionList",
	},
		&unstructured.Unstructured{
			Object: map[string]any{
				"apiVersion": "apiextensions.k8s.io/v1",
				"kind":       "CustomResourceDefinition",
				"metadata":   map[string]any{"name": gatewaysCRDName},
				"spec": map[string]any{
					"group":    GatewayAPIGroup,
					"scope":    "Namespaced",
					"names":    map[string]any{"kind": "Gateway", "plural": "gateways"},
					"versions": []any{map[string]any{"name": "v1", "served": true, "storage": true}},
				},
			},
		},
	)
	if _, err := dyn.Resource(nodeMetricsGVR).Create(context.Background(), &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "metrics.k8s.io/v1beta1",
			"kind":       "NodeMetrics",
			"metadata":   map[string]any{"name": "node-1"},
			"usage":      map[string]any{"cpu": "500m", "memory": "1Gi"},
		},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create node metric: %v", err)
	}

	restCfg := &rest.Config{
		Host:            tlsSrv.URL,
		TLSClientConfig: rest.TLSClientConfig{Insecure: true, CertData: soonCert},
	}

	diag, err := GetClusterDiagnosticsWithDynamic(context.Background(), client, dyn, restCfg)
	if err != nil {
		t.Fatalf("GetClusterDiagnosticsWithDynamic failed: %v", err)
	}
	if diag.OverallStatus != "degraded" {
		t.Fatalf("expected degraded overall status (1 unready node), got %q", diag.OverallStatus)
	}
	if !diag.CertExpiry.HasClientCert || !diag.CertExpiry.CertExpiryWarning || diag.CertExpiry.Expired {
		t.Fatalf("expected client cert warning within 30d, got %+v", diag.CertExpiry)
	}
	if !diag.KubeletSkew.HasSkew || diag.KubeletSkew.MinorSkew != 2 || diag.KubeletSkew.MinVersion != "v1.29.4" || diag.KubeletSkew.MaxVersion != "v1.31.1" {
		t.Fatalf("unexpected kubelet skew: %+v", diag.KubeletSkew)
	}
	if diag.UnreadyNodeCount != 1 || diag.CordonedNodeCount != 1 || diag.PodPhaseCounts["Running"] != 1 || diag.PodPhaseCounts["Pending"] != 1 {
		t.Fatalf("unexpected node/pod summary: %+v", diag)
	}
	if !diag.MetricsAvailable || diag.CPUUsedMilli != 500 || diag.ExtendedCapacity["nvidia.com/gpu"] != "1" {
		t.Fatalf("unexpected metrics/extended fields: %+v", diag)
	}
	if len(diag.Checks) != 8 {
		t.Fatalf("expected 8 connectivity checks, got %d", len(diag.Checks))
	}
	compStatus := make(map[string]string)
	for _, c := range diag.CoreComponents {
		compStatus[c.Key] = c.Status
	}
	if compStatus["etcd"] != "healthy" || compStatus["kube-scheduler"] != "healthy" || compStatus["coredns"] != "healthy" ||
		compStatus["metrics-server"] != "healthy" || compStatus["gateway-api"] != "healthy" || compStatus["default-storageclass"] != "healthy" {
		t.Fatalf("unexpected core components status: %+v", compStatus)
	}
}

func TestPreviewNodeDrainAndApplyNodeYAML(t *testing.T) {
	isCtrl := true
	node := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "worker-drain"}}
	dsPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "ds-1",
			Namespace:       "kube-system",
			OwnerReferences: []metav1.OwnerReference{{Kind: "DaemonSet", Name: "ds", Controller: &isCtrl}},
		},
		Spec: corev1.PodSpec{NodeName: "worker-drain"},
	}
	edPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "app-1",
			Namespace:       "default",
			Labels:          map[string]string{"app": "web"},
			OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "web-rs", Controller: &isCtrl}},
		},
		Spec: corev1.PodSpec{
			NodeName: "worker-drain",
			Volumes:  []corev1.Volume{{Name: "cache", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}},
		},
	}
	unmPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "solo-1", Namespace: "default"},
		Spec:       corev1.PodSpec{NodeName: "worker-drain"},
	}
	mirrorPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "static-1", Namespace: "kube-system", Annotations: map[string]string{corev1.MirrorPodAnnotationKey: "hash"}},
		Spec:       corev1.PodSpec{NodeName: "worker-drain"},
	}
	pdb := &policyv1.PodDisruptionBudget{
		ObjectMeta: metav1.ObjectMeta{Name: "web-pdb", Namespace: "default"},
		Spec:       policyv1.PodDisruptionBudgetSpec{Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}}},
		Status:     policyv1.PodDisruptionBudgetStatus{DisruptionsAllowed: 0, CurrentHealthy: 1, DesiredHealthy: 1},
	}

	client := fake.NewClientset(node, dsPod, edPod, unmPod, mirrorPod, pdb)
	preview, err := PreviewNodeDrain(context.Background(), client, "worker-drain")
	if err != nil {
		t.Fatalf("PreviewNodeDrain failed: %v", err)
	}
	if preview.TotalPods != 4 || preview.DaemonSetPods != 1 || preview.EmptyDirPods != 1 || preview.UnmanagedPods != 1 || preview.MirrorPods != 1 || preview.PDBBlockedPods != 1 {
		t.Fatalf("unexpected drain preview counts: %+v", preview)
	}
	if len(preview.MatchingPDBs) != 1 || !preview.MatchingPDBs[0].Blocked {
		t.Fatalf("expected matching blocked PDB, got %+v", preview.MatchingPDBs)
	}

	// DryRun reactor check
	var sawDryRun bool
	client.PrependReactor("update", "nodes", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if ua, ok := action.(k8stesting.UpdateActionImpl); ok {
			for _, dr := range ua.UpdateOptions.DryRun {
				if dr == metav1.DryRunAll {
					sawDryRun = true
					return true, ua.GetObject(), nil
				}
			}
		}
		return false, nil, nil
	})
	nodeYAML := `apiVersion: v1
kind: Node
metadata:
  name: worker-drain
  labels:
    tier: batch
`
	dryRes, err := ApplyNodeYAML(context.Background(), client, "worker-drain", nodeYAML, true)
	if err != nil || !sawDryRun || dryRes.Labels["tier"] != "batch" {
		t.Fatalf("ApplyNodeYAML dryRun failed: sawDryRun=%v err=%v res=%+v", sawDryRun, err, dryRes)
	}
	persisted, _ := GetNode(context.Background(), client, "worker-drain")
	if persisted.Labels["tier"] != "" {
		t.Fatalf("dryRun should not persist changes, got labels=%v", persisted.Labels)
	}
	appliedRes, err := ApplyNodeYAML(context.Background(), client, "worker-drain", nodeYAML, false)
	if err != nil || appliedRes.Labels["tier"] != "batch" {
		t.Fatalf("ApplyNodeYAML apply failed: err=%v res=%+v", err, appliedRes)
	}
}

func TestNamespaceExtendedHelpersAndPSA(t *testing.T) {
	desired := int32(2)
	ns := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "prod-ns",
			Labels: map[string]string{PSALabelPrefix + "enforce": "baseline", PSALabelPrefix + "enforce-version": "v1.30"},
		},
		Spec: corev1.NamespaceSpec{Finalizers: []corev1.FinalizerName{corev1.FinalizerKubernetes}},
		Status: corev1.NamespaceStatus{
			Phase: corev1.NamespaceTerminating,
			Conditions: []corev1.NamespaceCondition{{
				Type: corev1.NamespaceDeletionContentFailure, Status: corev1.ConditionTrue, Reason: "ContentDeletionFailed", Message: "waiting for pods",
			}},
		},
	}
	rq := &corev1.ResourceQuota{
		ObjectMeta: metav1.ObjectMeta{Name: "custom-quota", Namespace: "prod-ns"},
		Spec: corev1.ResourceQuotaSpec{
			Scopes: []corev1.ResourceQuotaScope{corev1.ResourceQuotaScopeNotTerminating},
			Hard: corev1.ResourceList{
				corev1.ResourceRequestsStorage: resource.MustParse("50Gi"),
				"requests.nvidia.com/gpu":      resource.MustParse("4"),
				"count/configmaps":             resource.MustParse("20"),
			},
		},
		Status: corev1.ResourceQuotaStatus{
			Hard: corev1.ResourceList{
				corev1.ResourceRequestsStorage: resource.MustParse("50Gi"),
				"requests.nvidia.com/gpu":      resource.MustParse("4"),
				"count/configmaps":             resource.MustParse("20"),
			},
			Used: corev1.ResourceList{
				corev1.ResourceRequestsStorage: resource.MustParse("10Gi"),
				"requests.nvidia.com/gpu":      resource.MustParse("1"),
				"count/configmaps":             resource.MustParse("3"),
			},
		},
	}
	lr := &corev1.LimitRange{
		ObjectMeta: metav1.ObjectMeta{Name: "custom-limits", Namespace: "prod-ns"},
		Spec: corev1.LimitRangeSpec{
			Limits: []corev1.LimitRangeItem{{
				Type:           corev1.LimitTypeContainer,
				Default:        corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m")},
				DefaultRequest: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m")},
				Max:            corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("2Gi")},
			}},
		},
	}
	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "prod-ns"},
		Spec:       appsv1.DeploymentSpec{Replicas: &desired},
		Status:     appsv1.DeploymentStatus{ReadyReplicas: 1, UnavailableReplicas: 1},
	}
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "pending-pvc", Namespace: "prod-ns"},
		Status:     corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimPending},
	}

	client := fake.NewClientset(ns, rq, lr, dep, pvc)
	ext, err := GetNamespaceExtendedDetail(context.Background(), client, "prod-ns")
	if err != nil {
		t.Fatalf("GetNamespaceExtendedDetail failed: %v", err)
	}
	if ext.PSALabels[PSALabelPrefix+"enforce"] != "baseline" || len(ext.Finalizers) != 1 || len(ext.Conditions) != 1 {
		t.Fatalf("unexpected PSA/finalizer/condition fields: %+v", ext)
	}
	if ext.StorageLimit != "50Gi" || ext.StorageUsed != "10Gi" || ext.GPULimit != 4 || ext.GPUUsed != 1 || len(ext.QuotaScopes) != 1 {
		t.Fatalf("unexpected extended quota fields: %+v", ext)
	}
	if len(ext.ObjectCounts) != 1 || ext.ObjectCounts[0].Resource != "count/configmaps" || ext.ObjectCounts[0].Hard != 20 || ext.ObjectCounts[0].Used != 3 {
		t.Fatalf("unexpected object counts: %+v", ext.ObjectCounts)
	}
	if len(ext.LimitRanges) != 1 || ext.LimitRanges[0].LimitRangeName != "custom-limits" {
		t.Fatalf("unexpected limit ranges: %+v", ext.LimitRanges)
	}
	if ext.ResourceSummary == nil || ext.ResourceSummary.Deployments.Total != 1 || ext.ResourceSummary.Deployments.Abnormal != 1 || ext.ResourceSummary.PVCs.Abnormal != 1 {
		t.Fatalf("unexpected resource summary: %+v", ext.ResourceSummary)
	}

	// Invalid PSA mode rejected
	badMode := "super-strict"
	if _, err := UpdateNamespacePSA(context.Background(), client, "prod-ns", NamespacePSAConfig{Enforce: &badMode}); !errors.Is(err, ErrInvalidPSAConfig) {
		t.Fatalf("expected ErrInvalidPSAConfig for bad mode, got %v", err)
	}
	// Valid PSA update + clear version
	restricted := "restricted"
	clear := ""
	warnMode := "warn"
	_ = warnMode
	updated, err := UpdateNamespacePSA(context.Background(), client, "prod-ns", NamespacePSAConfig{
		Enforce:        &restricted,
		EnforceVersion: &clear,
		Audit:          &restricted,
	})
	if err != nil {
		t.Fatalf("UpdateNamespacePSA failed: %v", err)
	}
	if updated.PSALabels[PSALabelPrefix+"enforce"] != "restricted" || updated.PSALabels[PSALabelPrefix+"audit"] != "restricted" {
		t.Fatalf("unexpected updated PSA labels: %v", updated.PSALabels)
	}
	if _, hasVer := updated.PSALabels[PSALabelPrefix+"enforce-version"]; hasVer {
		t.Fatalf("expected enforce-version to be cleared, got %v", updated.PSALabels)
	}

	// ApplyNamespaceYAML
	nsYAML := `apiVersion: v1
kind: Namespace
metadata:
  name: prod-ns
  annotations:
    description: updated
`
	appliedNS, err := ApplyNamespaceYAML(context.Background(), client, "prod-ns", nsYAML, false)
	if err != nil || !strings.Contains(appliedNS.YAML, "description: updated") {
		t.Fatalf("ApplyNamespaceYAML failed: err=%v yaml=%s", err, appliedNS.YAML)
	}

	// Readyz forbidden/404 graceful check + verbose parsing
	if st, _, _ := probeReadyzVerbose(context.Background(), client); st != "unknown" {
		t.Fatalf("expected fake client readyz status unknown, got %q", st)
	}
	if st, _, _ := parseReadyzOutput(nil, apierrors.NewForbidden(schema.GroupResource{}, "", nil)); st != "skipped" {
		t.Fatalf("expected 403 readyz status skipped, got %q", st)
	}
	if st, _, _ := parseReadyzOutput(nil, apierrors.NewNotFound(schema.GroupResource{}, "")); st != "unknown" {
		t.Fatalf("expected 404 readyz status unknown, got %q", st)
	}
	st, _, cpChecks := parseReadyzOutput([]byte("[+]ping ok\n[+]etcd ok\n[-]informer-sync failed\nreadyz check failed\n"), errors.New("500"))
	if st != "degraded" || len(cpChecks) != 3 || cpChecks[2].Status != "error" {
		t.Fatalf("unexpected parsed readyz checks: st=%q checks=%+v", st, cpChecks)
	}
	// Cert expiry branches: valid (>30d) & expired
	validCert := generateTestCertPEM(t, time.Now().Add(-time.Hour), time.Now().Add(90*24*time.Hour))
	validInfo := InspectClientCertExpiry(&rest.Config{TLSClientConfig: rest.TLSClientConfig{CertData: validCert}})
	if !validInfo.HasClientCert || validInfo.CertExpiryWarning || validInfo.Expired {
		t.Fatalf("expected valid cert without warning, got %+v", validInfo)
	}
	expiredCert := generateTestCertPEM(t, time.Now().Add(-48*time.Hour), time.Now().Add(-time.Hour))
	expiredInfo := InspectClientCertExpiry(&rest.Config{TLSClientConfig: rest.TLSClientConfig{CertData: expiredCert}})
	if !expiredInfo.HasClientCert || !expiredInfo.CertExpiryWarning || !expiredInfo.Expired {
		t.Fatalf("expected expired cert warning, got %+v", expiredInfo)
	}
}
