package kubeclient

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	nodev1 "k8s.io/api/node/v1"
	policyv1 "k8s.io/api/policy/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	schedulingv1 "k8s.io/api/scheduling/v1"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/intstr"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestResourcesR36AndDryRun(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	localPolicy := corev1.ServiceInternalTrafficPolicyLocal
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "prod", ResourceVersion: "1"},
		Spec: corev1.ServiceSpec{
			Type:                  corev1.ServiceTypeLoadBalancer,
			ClusterIP:             "10.96.0.10",
			ExternalTrafficPolicy: corev1.ServiceExternalTrafficPolicyLocal,
			InternalTrafficPolicy: &localPolicy,
			IPFamilies:            []corev1.IPFamily{corev1.IPv4Protocol, corev1.IPv6Protocol},
			Selector:              map[string]string{"app": "web"},
			Ports:                 []corev1.ServicePort{{Name: "http", Port: 80, TargetPort: intstr.FromInt32(8080)}},
		},
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "web-0", Namespace: "prod", Labels: map[string]string{"app": "web"}},
		Spec:       corev1.PodSpec{NodeName: "node-a", Containers: []corev1.Container{{Name: "c", Image: "nginx"}}},
		Status: corev1.PodStatus{
			Phase:      corev1.PodRunning,
			PodIP:      "10.244.0.5",
			Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}},
		},
	}
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "app-cfg", Namespace: "prod", ResourceVersion: "2"},
		Data:       map[string]string{"ENV": "prod"},
		BinaryData: map[string][]byte{"cert.der": {0x01, 0x02, 0x03}},
	}
	pathPrefix := networkingv1.PathTypePrefix
	ing := &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: "web-ing", Namespace: "prod"},
		Spec: networkingv1.IngressSpec{
			TLS: []networkingv1.IngressTLS{{Hosts: []string{"web.example.com"}, SecretName: "web-tls"}},
			Rules: []networkingv1.IngressRule{{
				Host: "web.example.com",
				IngressRuleValue: networkingv1.IngressRuleValue{
					HTTP: &networkingv1.HTTPIngressRuleValue{
						Paths: []networkingv1.HTTPIngressPath{{
							Path:     "/",
							PathType: &pathPrefix,
							Backend:  networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{Name: "web", Port: networkingv1.ServiceBackendPort{Number: 80}}},
						}},
					},
				},
			}},
		},
	}
	readyTrue := true
	epSlice := &discoveryv1.EndpointSlice{
		ObjectMeta: metav1.ObjectMeta{Name: "web-es", Namespace: "prod", Labels: map[string]string{"kubernetes.io/service-name": "web"}},
		Endpoints:  []discoveryv1.Endpoint{{Addresses: []string{"10.244.0.5"}, Conditions: discoveryv1.EndpointConditions{Ready: &readyTrue}}},
	}
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "data-pvc", Namespace: "prod", ResourceVersion: "3"},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			Resources:   corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("10Gi")}},
		},
		Status: corev1.PersistentVolumeClaimStatus{
			Phase:      corev1.ClaimBound,
			Capacity:   corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("8Gi")},
			Conditions: []corev1.PersistentVolumeClaimCondition{{Type: corev1.PersistentVolumeClaimResizing, Status: corev1.ConditionTrue, Reason: "Resizing"}},
		},
	}
	sc1 := &storagev1.StorageClass{
		ObjectMeta:  metav1.ObjectMeta{Name: "sc-a", Annotations: map[string]string{defaultStorageClassAnn: "true"}},
		Provisioner: "csi.example.io",
	}
	sc2 := &storagev1.StorageClass{
		ObjectMeta:  metav1.ObjectMeta{Name: "sc-b"},
		Provisioner: "csi.example.io",
	}
	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web-dep", Namespace: "prod"},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					Volumes: []corev1.Volume{
						{Name: "cfg", VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: "app-cfg"}}}},
					},
					Containers: []corev1.Container{{
						Name:    "web",
						Image:   "nginx",
						EnvFrom: []corev1.EnvFromSource{{ConfigMapRef: &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "app-cfg"}}}},
					}},
				},
			},
		},
	}
	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "web-tls", Namespace: "prod"},
		Type:       corev1.SecretTypeTLS,
		Data:       map[string][]byte{"tls.crt": []byte("cert")},
	}

	client := fake.NewClientset(svc, pod, cm, ing, epSlice, pvc, sc1, sc2, dep, sec)

	// ServiceDetail R3.6
	svcDetail, err := GetService(ctx, client, "prod", "web")
	if err != nil {
		t.Fatalf("GetService failed: %v", err)
	}
	if svcDetail.ExternalTrafficPolicy != "Local" || svcDetail.InternalTrafficPolicy != "Local" ||
		len(svcDetail.IPFamilies) != 2 || len(svcDetail.MatchingPods) != 1 || svcDetail.MatchingPods[0].Name != "web-0" {
		t.Fatalf("unexpected ServiceDetail R3.6 fields: %+v", svcDetail)
	}

	// ConfigMap BinaryData + nil preservation
	cmDetail, err := GetConfigMap(ctx, client, "prod", "app-cfg")
	if err != nil || cmDetail.BinaryData["cert.der"] != base64.StdEncoding.EncodeToString([]byte{0x01, 0x02, 0x03}) {
		t.Fatalf("unexpected ConfigMap BinaryData: %+v err=%v", cmDetail.BinaryData, err)
	}
	// Passing nil BinaryData preserves existing binary data
	cmUpdated, err := UpdateConfigMapData(ctx, client, "prod", "app-cfg", map[string]string{"ENV": "staging"})
	if err != nil || cmUpdated.Data["ENV"] != "staging" || cmUpdated.BinaryData["cert.der"] == "" {
		t.Fatalf("expected BinaryData preserved when nil passed: %+v err=%v", cmUpdated, err)
	}
	// Passing explicit BinaryData replaces binary data
	cmUpdated2, err := UpdateConfigMapData(ctx, client, "prod", "app-cfg", map[string]string{"ENV": "staging"}, map[string]string{"new.bin": base64.StdEncoding.EncodeToString([]byte("abc"))})
	if err != nil || len(cmUpdated2.BinaryData) != 1 || cmUpdated2.BinaryData["new.bin"] == "" {
		t.Fatalf("expected BinaryData updated: %+v err=%v", cmUpdated2, err)
	}

	// IngressDetail TLS secrets & backend health
	ingDetail, err := GetIngress(ctx, client, "prod", "web-ing")
	if err != nil {
		t.Fatalf("GetIngress failed: %v", err)
	}
	if len(ingDetail.TLSSecrets) != 1 || ingDetail.TLSSecrets[0] != "web-tls" ||
		len(ingDetail.BackendHealths) != 1 || !ingDetail.BackendHealths[0].Exists || ingDetail.BackendHealths[0].ReadyEndpoints != 1 {
		t.Fatalf("unexpected IngressDetail R3.6 fields: %+v", ingDetail)
	}

	// PVCDetail & ResizePVC
	pvcDetail, err := GetPVC(ctx, client, "prod", "data-pvc")
	if err != nil || pvcDetail.RequestedStorage != "10Gi" || len(pvcDetail.Conditions) != 1 {
		t.Fatalf("unexpected PVCDetail R3.6 fields: %+v err=%v", pvcDetail, err)
	}
	if _, err := ResizePVC(ctx, client, "prod", "data-pvc", "5Gi"); !errors.Is(err, ErrInvalidResourceQuantity) {
		t.Fatalf("expected ErrInvalidResourceQuantity when shrinking PVC, got %v", err)
	}
	resized, err := ResizePVC(ctx, client, "prod", "data-pvc", "20Gi")
	if err != nil || resized.RequestedStorage != "20Gi" {
		t.Fatalf("ResizePVC failed: %+v err=%v", resized, err)
	}

	// SetDefaultStorageClass
	scDetail, err := SetDefaultStorageClass(ctx, client, "sc-b")
	if err != nil || !scDetail.IsDefault {
		t.Fatalf("SetDefaultStorageClass failed: %+v err=%v", scDetail, err)
	}
	scOld, _ := GetStorageClass(ctx, client, "sc-a")
	if scOld.IsDefault {
		t.Fatalf("expected sc-a to no longer be default")
	}

	// ConfigMap & Secret references
	cmRefs, err := GetConfigMapReferences(ctx, client, "prod", "app-cfg")
	if err != nil || len(cmRefs) < 2 {
		t.Fatalf("expected >=2 references for app-cfg, got %+v err=%v", cmRefs, err)
	}
	secRefs, err := GetSecretReferences(ctx, client, "prod", "web-tls")
	if err != nil || len(secRefs) != 1 || secRefs[0].Kind != "Ingress" {
		t.Fatalf("expected 1 Ingress reference for web-tls, got %+v err=%v", secRefs, err)
	}

	// DryRun on ApplyConfigMapYAML
	var seenDryRun []string
	client.PrependReactor("update", "configmaps", func(action k8stesting.Action) (bool, runtime.Object, error) {
		upd := action.(k8stesting.UpdateActionImpl)
		seenDryRun = upd.UpdateOptions.DryRun
		return true, upd.GetObject(), nil
	})
	dryCM, err := ApplyConfigMapYAML(ctx, client, "prod", "app-cfg", "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: app-cfg\n  namespace: prod\n  resourceVersion: \"2\"\ndata:\n  ENV: dryrun\n", true)
	if err != nil || len(seenDryRun) != 1 || seenDryRun[0] != metav1.DryRunAll || dryCM.Data["ENV"] != "dryrun" {
		t.Fatalf("ApplyConfigMapYAML dryRun failed: dryRun=%v cm=%+v err=%v", seenDryRun, dryCM, err)
	}
}

func TestExtendedResourcesR42ToR46(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	minRep := int32(2)
	minAvail := intstr.FromInt32(1)
	leaseDur := int32(15)
	now := metav1.NewMicroTime(time.Now())
	failPolicy := admissionregistrationv1.Fail
	sideEffects := admissionregistrationv1.SideEffectClassNone
	attachReq := true

	pv := &corev1.PersistentVolume{
		ObjectMeta: metav1.ObjectMeta{Name: "pv-1", ResourceVersion: "1"},
		Spec: corev1.PersistentVolumeSpec{
			Capacity:         corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("50Gi")},
			AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			StorageClassName: "fast",
		},
		Status: corev1.PersistentVolumeStatus{Phase: corev1.VolumeAvailable},
	}
	csi := &storagev1.CSIDriver{
		ObjectMeta: metav1.ObjectMeta{Name: "csi.example.io"},
		Spec:       storagev1.CSIDriverSpec{AttachRequired: &attachReq},
	}
	hpa := &autoscalingv2.HorizontalPodAutoscaler{
		ObjectMeta: metav1.ObjectMeta{Name: "web-hpa", Namespace: "prod"},
		Spec: autoscalingv2.HorizontalPodAutoscalerSpec{
			ScaleTargetRef: autoscalingv2.CrossVersionObjectReference{Kind: "Deployment", Name: "web"},
			MinReplicas:    &minRep,
			MaxReplicas:    10,
		},
		Status: autoscalingv2.HorizontalPodAutoscalerStatus{CurrentReplicas: 2, DesiredReplicas: 3},
	}
	pdb := &policyv1.PodDisruptionBudget{
		ObjectMeta: metav1.ObjectMeta{Name: "web-pdb", Namespace: "prod"},
		Spec: policyv1.PodDisruptionBudgetSpec{
			MinAvailable: &minAvail,
			Selector:     &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
		},
		Status: policyv1.PodDisruptionBudgetStatus{CurrentHealthy: 2, DesiredHealthy: 1, DisruptionsAllowed: 1},
	}
	np := &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: "deny-all", Namespace: "prod"},
		Spec: networkingv1.NetworkPolicySpec{
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
			Ingress:     []networkingv1.NetworkPolicyIngressRule{{From: []networkingv1.NetworkPolicyPeer{{IPBlock: &networkingv1.IPBlock{CIDR: "10.0.0.0/8"}}}}},
		},
	}
	ic := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: "nginx", Annotations: map[string]string{defaultIngressClassAnn: "true"}},
		Spec:       networkingv1.IngressClassSpec{Controller: "k8s.io/ingress-nginx"},
	}
	ready := true
	es := &discoveryv1.EndpointSlice{
		ObjectMeta:  metav1.ObjectMeta{Name: "web-es", Namespace: "prod", Labels: map[string]string{"kubernetes.io/service-name": "web"}},
		AddressType: discoveryv1.AddressTypeIPv4,
		Endpoints:   []discoveryv1.Endpoint{{Addresses: []string{"10.244.1.2"}, Conditions: discoveryv1.EndpointConditions{Ready: &ready}}},
	}
	sa := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "app-sa", Namespace: "prod"}}
	role := &rbacv1.Role{
		ObjectMeta: metav1.ObjectMeta{Name: "pod-reader", Namespace: "prod"},
		Rules:      []rbacv1.PolicyRule{{APIGroups: []string{""}, Resources: []string{"pods"}, Verbs: []string{"get", "list"}}},
	}
	crole := &rbacv1.ClusterRole{
		ObjectMeta: metav1.ObjectMeta{Name: "node-reader"},
		Rules:      []rbacv1.PolicyRule{{APIGroups: []string{""}, Resources: []string{"nodes"}, Verbs: []string{"get"}}},
	}
	rb := &rbacv1.RoleBinding{
		ObjectMeta: metav1.ObjectMeta{Name: "read-pods", Namespace: "prod"},
		RoleRef:    rbacv1.RoleRef{Kind: "Role", Name: "pod-reader"},
		Subjects:   []rbacv1.Subject{{Kind: "ServiceAccount", Name: "app-sa", Namespace: "prod"}},
	}
	crb := &rbacv1.ClusterRoleBinding{
		ObjectMeta: metav1.ObjectMeta{Name: "read-nodes"},
		RoleRef:    rbacv1.RoleRef{Kind: "ClusterRole", Name: "node-reader"},
		Subjects:   []rbacv1.Subject{{Kind: "ServiceAccount", Name: "app-sa", Namespace: "prod"}},
	}
	rs := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{Name: "web-rs", Namespace: "prod"},
		Spec:       appsv1.ReplicaSetSpec{Replicas: &minRep, Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}}},
		Status:     appsv1.ReplicaSetStatus{ReadyReplicas: 2},
	}
	rq := &corev1.ResourceQuota{
		ObjectMeta: metav1.ObjectMeta{Name: "ns-quota", Namespace: "prod"},
		Spec:       corev1.ResourceQuotaSpec{Hard: corev1.ResourceList{corev1.ResourcePods: resource.MustParse("20")}},
	}
	lr := &corev1.LimitRange{
		ObjectMeta: metav1.ObjectMeta{Name: "ns-limits", Namespace: "prod"},
		Spec:       corev1.LimitRangeSpec{Limits: []corev1.LimitRangeItem{{Type: corev1.LimitTypeContainer, Default: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m")}}}},
	}
	pc := &schedulingv1.PriorityClass{ObjectMeta: metav1.ObjectMeta{Name: "high-prio"}, Value: 100000}
	rc := &nodev1.RuntimeClass{ObjectMeta: metav1.ObjectMeta{Name: "kata"}, Handler: "kata-runtime"}
	holder := "node-1"
	lease := &coordinationv1.Lease{
		ObjectMeta: metav1.ObjectMeta{Name: "kube-ctrl", Namespace: "kube-system"},
		Spec:       coordinationv1.LeaseSpec{HolderIdentity: &holder, LeaseDurationSeconds: &leaseDur, RenewTime: &now},
	}
	mwh := &admissionregistrationv1.MutatingWebhookConfiguration{
		ObjectMeta: metav1.ObjectMeta{Name: "mutator"},
		Webhooks:   []admissionregistrationv1.MutatingWebhook{{Name: "m.example.io", FailurePolicy: &failPolicy, SideEffects: &sideEffects}},
	}
	vwh := &admissionregistrationv1.ValidatingWebhookConfiguration{
		ObjectMeta: metav1.ObjectMeta{Name: "validator"},
		Webhooks:   []admissionregistrationv1.ValidatingWebhook{{Name: "v.example.io", FailurePolicy: &failPolicy, SideEffects: &sideEffects}},
	}

	client := fake.NewClientset(pv, csi, hpa, pdb, np, ic, es, sa, role, crole, rb, crb, rs, rq, lr, pc, rc, lease, mwh, vwh)

	if pvs, err := ListPVs(ctx, client); err != nil || len(pvs) != 1 || pvs[0].Capacity != "50Gi" {
		t.Fatalf("ListPVs failed: %+v err=%v", pvs, err)
	}
	if _, err := GetPV(ctx, client, "pv-1"); err != nil {
		t.Fatalf("GetPV failed: %v", err)
	}
	if csis, err := ListCSIDrivers(ctx, client); err != nil || len(csis) != 1 {
		t.Fatalf("ListCSIDrivers failed: %+v err=%v", csis, err)
	}
	if hpas, err := ListHPAs(ctx, client, "prod"); err != nil || len(hpas) != 1 || hpas[0].MaxReplicas != 10 {
		t.Fatalf("ListHPAs failed: %+v err=%v", hpas, err)
	}
	if pdbs, err := ListPDBs(ctx, client, "prod"); err != nil || len(pdbs) != 1 || pdbs[0].DisruptionsAllowed != 1 {
		t.Fatalf("ListPDBs failed: %+v err=%v", pdbs, err)
	}
	if nps, err := ListNetworkPolicies(ctx, client, "prod"); err != nil || len(nps) != 1 || nps[0].IngressRulesCount != 1 {
		t.Fatalf("ListNetworkPolicies failed: %+v err=%v", nps, err)
	}
	if ics, err := ListIngressClasses(ctx, client); err != nil || len(ics) != 1 || !ics[0].IsDefault {
		t.Fatalf("ListIngressClasses failed: %+v err=%v", ics, err)
	}
	if ess, err := ListEndpointSlices(ctx, client, "prod"); err != nil || len(ess) != 1 || ess[0].ReadyCount != 1 {
		t.Fatalf("ListEndpointSlices failed: %+v err=%v", ess, err)
	}
	if sas, err := ListServiceAccounts(ctx, client, "prod"); err != nil || len(sas) != 1 {
		t.Fatalf("ListServiceAccounts failed: %+v err=%v", sas, err)
	}
	if roles, err := ListRoles(ctx, client, "prod"); err != nil || len(roles) != 1 || roles[0].RulesCount != 1 {
		t.Fatalf("ListRoles failed: %+v err=%v", roles, err)
	}
	if croles, err := ListClusterRoles(ctx, client); err != nil || len(croles) != 1 {
		t.Fatalf("ListClusterRoles failed: %+v err=%v", croles, err)
	}
	if rbs, err := ListRoleBindings(ctx, client, "prod"); err != nil || len(rbs) != 1 || rbs[0].RoleRefName != "pod-reader" {
		t.Fatalf("ListRoleBindings failed: %+v err=%v", rbs, err)
	}
	if crbs, err := ListClusterRoleBindings(ctx, client); err != nil || len(crbs) != 1 {
		t.Fatalf("ListClusterRoleBindings failed: %+v err=%v", crbs, err)
	}
	if rss, err := ListReplicaSets(ctx, client, "prod"); err != nil || len(rss) != 1 {
		t.Fatalf("ListReplicaSets failed: %+v err=%v", rss, err)
	}
	if rqs, err := ListResourceQuotas(ctx, client, "prod"); err != nil || len(rqs) != 1 || rqs[0].ItemsCount != 1 {
		t.Fatalf("ListResourceQuotas failed: %+v err=%v", rqs, err)
	}
	if lrs, err := ListLimitRanges(ctx, client, "prod"); err != nil || len(lrs) != 1 || lrs[0].LimitsCount != 1 {
		t.Fatalf("ListLimitRanges failed: %+v err=%v", lrs, err)
	}
	if pcs, err := ListPriorityClasses(ctx, client); err != nil || len(pcs) != 1 || pcs[0].Value != 100000 {
		t.Fatalf("ListPriorityClasses failed: %+v err=%v", pcs, err)
	}
	if rcs, err := ListRuntimeClasses(ctx, client); err != nil || len(rcs) != 1 || rcs[0].Handler != "kata-runtime" {
		t.Fatalf("ListRuntimeClasses failed: %+v err=%v", rcs, err)
	}
	if leases, err := ListLeases(ctx, client, "kube-system"); err != nil || len(leases) != 1 || leases[0].HolderIdentity != "node-1" {
		t.Fatalf("ListLeases failed: %+v err=%v", leases, err)
	}
	if mwhs, err := ListMutatingWebhooks(ctx, client); err != nil || len(mwhs) != 1 {
		t.Fatalf("ListMutatingWebhooks failed: %+v err=%v", mwhs, err)
	}
	if vwhs, err := ListValidatingWebhooks(ctx, client); err != nil || len(vwhs) != 1 {
		t.Fatalf("ListValidatingWebhooks failed: %+v err=%v", vwhs, err)
	}

	// VolumeSnapshot dynamic CRD probe + CRUD
	scheme := runtime.NewScheme()
	vsCRD := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "apiextensions.k8s.io/v1",
			"kind":       "CustomResourceDefinition",
			"metadata":   map[string]any{"name": volumeSnapshotsCRDName},
			"spec": map[string]any{
				"group": VolumeSnapshotAPIGroup,
				"scope": "Namespaced",
				"names": map[string]any{"kind": "VolumeSnapshot", "plural": "volumesnapshots"},
				"versions": []any{map[string]any{"name": "v1", "served": true, "storage": true}},
			},
		},
	}
	vscCRD := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "apiextensions.k8s.io/v1",
			"kind":       "CustomResourceDefinition",
			"metadata":   map[string]any{"name": volumeSnapshotClassesCRDName},
			"spec": map[string]any{
				"group": VolumeSnapshotAPIGroup,
				"scope": "Cluster",
				"names": map[string]any{"kind": "VolumeSnapshotClass", "plural": "volumesnapshotclasses"},
				"versions": []any{map[string]any{"name": "v1", "served": true, "storage": true}},
			},
		},
	}
	vsObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "snapshot.storage.k8s.io/v1",
			"kind":       "VolumeSnapshot",
			"metadata":   map[string]any{"name": "snap-1", "namespace": "prod", "resourceVersion": "1"},
			"spec":       map[string]any{"volumeSnapshotClassName": "csi-snap", "source": map[string]any{"persistentVolumeClaimName": "data-pvc"}},
			"status":     map[string]any{"readyToUse": true, "restoreSize": "10Gi"},
		},
	}
	vscObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion":     "snapshot.storage.k8s.io/v1",
			"kind":           "VolumeSnapshotClass",
			"metadata":       map[string]any{"name": "csi-snap", "resourceVersion": "1", "annotations": map[string]any{defaultSnapshotClassAnn: "true"}},
			"driver":         "csi.example.io",
			"deletionPolicy": "Delete",
		},
	}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		scheme,
		map[schema.GroupVersionResource]string{
			crdGVR: "CustomResourceDefinitionList",
			{Group: VolumeSnapshotAPIGroup, Version: "v1", Resource: "volumesnapshots"}:      "VolumeSnapshotList",
			{Group: VolumeSnapshotAPIGroup, Version: "v1", Resource: "volumesnapshotclasses"}: "VolumeSnapshotClassList",
		},
		vsCRD, vscCRD, vsObj, vscObj,
	)
	vsStatus, err := GetVolumeSnapshotStatus(ctx, dyn)
	if err != nil || !vsStatus.Installed || vsStatus.VolumeSnapshotVersion != "v1" || vsStatus.VolumeSnapshotClassVersion != "v1" {
		t.Fatalf("unexpected VolumeSnapshotStatus: %+v err=%v", vsStatus, err)
	}
	snaps, err := ListVolumeSnapshots(ctx, dyn, "v1", "prod")
	if err != nil || len(snaps) != 1 || !snaps[0].ReadyToUse || snaps[0].SourcePVCName != "data-pvc" {
		t.Fatalf("ListVolumeSnapshots failed: %+v err=%v", snaps, err)
	}
	snapClasses, err := ListVolumeSnapshotClasses(ctx, dyn, "v1")
	if err != nil || len(snapClasses) != 1 || !snapClasses[0].IsDefault {
		t.Fatalf("ListVolumeSnapshotClasses failed: %+v err=%v", snapClasses, err)
	}
	if _, err := ApplyVolumeSnapshotYAML(ctx, dyn, "v1", "prod", "snap-1", strings.Replace("apiVersion: snapshot.storage.k8s.io/v1\nkind: VolumeSnapshot\nmetadata:\n  name: snap-1\n  namespace: prod\n  resourceVersion: \"1\"\nspec:\n  volumeSnapshotClassName: csi-snap-2\n", "\r", "", -1), true); err != nil {
		t.Fatalf("ApplyVolumeSnapshotYAML dryRun failed: %v", err)
	}
	if err := DeleteVolumeSnapshot(ctx, dyn, "v1", "prod", "snap-1"); err != nil {
		t.Fatalf("DeleteVolumeSnapshot failed: %v", err)
	}
}
