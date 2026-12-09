package kubeclient

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	batchv1 "k8s.io/api/batch/v1"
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
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

// VolumeSnapshotAPIGroup 及相关 CRD 名称常量。
const (
	VolumeSnapshotAPIGroup       = "snapshot.storage.k8s.io"
	volumeSnapshotsCRDName       = "volumesnapshots." + VolumeSnapshotAPIGroup
	volumeSnapshotClassesCRDName = "volumesnapshotclasses." + VolumeSnapshotAPIGroup
	defaultStorageClassAnn       = "storageclass.kubernetes.io/is-default-class"
	betaDefaultStorageClassAnn   = "storageclass.beta.kubernetes.io/is-default-class"
	defaultIngressClassAnn       = "ingressclass.kubernetes.io/is-default-class"
	defaultSnapshotClassAnn      = "snapshot.storage.kubernetes.io/is-default-class"
)

// ErrVolumeSnapshotNotInstalled 表示目标集群未安装 VolumeSnapshot 对应 CRD。
var (
	ErrVolumeSnapshotNotInstalled = errors.New("volumesnapshot crd not installed")
	vsSpec                        = vsResSpec{"volumesnapshots", "VolumeSnapshot", "volumesnapshot", true}
	vscSpec                       = vsResSpec{"volumesnapshotclasses", "VolumeSnapshotClass", "volumesnapshotclass", false}
)

type (
	vsResSpec struct {
		resource, kind, label string
		namespaced            bool
	}
	// ResourceReferenceItem 描述引用了指定 ConfigMap / Secret 的集群工作负载、Pod 或 Ingress。
	ResourceReferenceItem struct {
		Kind          string `json:"kind"`
		Name          string `json:"name"`
		Namespace     string `json:"namespace"`
		ReferenceType string `json:"reference_type"`
		Detail        string `json:"detail,omitempty"`
	}
	// PVSummary 表示集群级 PersistentVolume 列表项。
	PVSummary struct {
		Name          string            `json:"name"`
		Capacity      string            `json:"capacity"`
		AccessModes   []string          `json:"access_modes"`
		ReclaimPolicy string            `json:"reclaim_policy"`
		Status        string            `json:"status"`
		ClaimRef      string            `json:"claim_ref,omitempty"`
		StorageClass  string            `json:"storage_class,omitempty"`
		VolumeMode    string            `json:"volume_mode"`
		Reason        string            `json:"reason,omitempty"`
		Labels        map[string]string `json:"labels"`
		CreatedAt     time.Time         `json:"created_at"`
	}
	// PVDetail 表示 PersistentVolume 详情与 YAML。
	PVDetail struct {
		PVSummary
		MountOptions []string          `json:"mount_options,omitempty"`
		SourceType   string            `json:"source_type,omitempty"`
		Annotations  map[string]string `json:"annotations"`
		YAML         string            `json:"yaml"`
	}
	// VolumeSnapshotStatus 描述目标集群 VolumeSnapshot CRD 安装能力。
	VolumeSnapshotStatus struct {
		Installed                bool   `json:"installed"`
		VolumeSnapshotVersion    string `json:"volume_snapshot_version,omitempty"`
		VolumeSnapshotClassVersion string `json:"volume_snapshot_class_version,omitempty"`
	}
	// VolumeSnapshotSummary 表示命名空间级 VolumeSnapshot 列表项。
	VolumeSnapshotSummary struct {
		Name                       string            `json:"name"`
		Namespace                  string            `json:"namespace"`
		APIVersion                 string            `json:"api_version"`
		VolumeSnapshotClassName    string            `json:"volume_snapshot_class_name"`
		SourcePVCName              string            `json:"source_pvc_name,omitempty"`
		SourceSnapshotContentName  string            `json:"source_snapshot_content_name,omitempty"`
		BoundSnapshotContentName   string            `json:"bound_snapshot_content_name,omitempty"`
		ReadyToUse                 bool              `json:"ready_to_use"`
		RestoreSize                string            `json:"restore_size,omitempty"`
		CreationTime               *time.Time        `json:"creation_time,omitempty"`
		ErrorMessage               string            `json:"error_message,omitempty"`
		Labels                     map[string]string `json:"labels"`
		CreatedAt                  time.Time         `json:"created_at"`
	}
	// VolumeSnapshotDetail 表示 VolumeSnapshot 详情与 YAML。
	VolumeSnapshotDetail struct {
		VolumeSnapshotSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// VolumeSnapshotClassSummary 表示集群级 VolumeSnapshotClass 列表项。
	VolumeSnapshotClassSummary struct {
		Name           string            `json:"name"`
		APIVersion     string            `json:"api_version"`
		Driver         string            `json:"driver"`
		DeletionPolicy string            `json:"deletion_policy"`
		IsDefault      bool              `json:"is_default"`
		Labels         map[string]string `json:"labels"`
		CreatedAt      time.Time         `json:"created_at"`
	}
	// VolumeSnapshotClassDetail 表示 VolumeSnapshotClass 详情与 YAML。
	VolumeSnapshotClassDetail struct {
		VolumeSnapshotClassSummary
		Parameters  map[string]string `json:"parameters"`
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// CSIDriverSummary 表示集群级 CSIDriver 列表项。
	CSIDriverSummary struct {
		Name                 string            `json:"name"`
		AttachRequired       bool              `json:"attach_required"`
		PodInfoOnMount       bool              `json:"pod_info_on_mount"`
		StorageCapacity      bool              `json:"storage_capacity"`
		FSGroupPolicy        string            `json:"fs_group_policy,omitempty"`
		VolumeLifecycleModes []string          `json:"volume_lifecycle_modes,omitempty"`
		Labels               map[string]string `json:"labels"`
		CreatedAt            time.Time         `json:"created_at"`
	}
	// CSIDriverDetail 表示 CSIDriver 详情与 YAML。
	CSIDriverDetail struct {
		CSIDriverSummary
		RequiresRepublish bool              `json:"requires_republish"`
		SELinuxMount      bool              `json:"selinux_mount"`
		Annotations       map[string]string `json:"annotations"`
		YAML              string            `json:"yaml"`
	}
	// HPASummary 表示 HorizontalPodAutoscaler 列表项。
	HPASummary struct {
		Name            string            `json:"name"`
		Namespace       string            `json:"namespace"`
		TargetKind      string            `json:"target_kind"`
		TargetName      string            `json:"target_name"`
		MinReplicas     int32             `json:"min_replicas"`
		MaxReplicas     int32             `json:"max_replicas"`
		CurrentReplicas int32             `json:"current_replicas"`
		DesiredReplicas int32             `json:"desired_replicas"`
		MetricsSummary  []string          `json:"metrics_summary"`
		Labels          map[string]string `json:"labels"`
		CreatedAt       time.Time         `json:"created_at"`
	}
	// HPADetail 表示 HorizontalPodAutoscaler 详情与 YAML。
	HPADetail struct {
		HPASummary
		Conditions  []WorkloadCondition `json:"conditions,omitempty"`
		Annotations map[string]string   `json:"annotations"`
		YAML        string              `json:"yaml"`
	}
	// PDBSummary 表示 PodDisruptionBudget 列表项。
	PDBSummary struct {
		Name               string            `json:"name"`
		Namespace          string            `json:"namespace"`
		MinAvailable       string            `json:"min_available,omitempty"`
		MaxUnavailable     string            `json:"max_unavailable,omitempty"`
		CurrentHealthy     int32             `json:"current_healthy"`
		DesiredHealthy     int32             `json:"desired_healthy"`
		DisruptionsAllowed int32             `json:"disruptions_allowed"`
		ExpectedPods       int32             `json:"expected_pods"`
		Selector           string            `json:"selector"`
		Labels             map[string]string `json:"labels"`
		CreatedAt          time.Time         `json:"created_at"`
	}
	// PDBDetail 表示 PodDisruptionBudget 详情与 YAML。
	PDBDetail struct {
		PDBSummary
		UnhealthyPodEvictionPolicy string              `json:"unhealthy_pod_eviction_policy,omitempty"`
		Conditions                 []WorkloadCondition `json:"conditions,omitempty"`
		Annotations                map[string]string   `json:"annotations"`
		YAML                       string              `json:"yaml"`
	}
	// NetworkPolicySummary 表示 NetworkPolicy 列表项。
	NetworkPolicySummary struct {
		Name              string            `json:"name"`
		Namespace         string            `json:"namespace"`
		PodSelector       string            `json:"pod_selector"`
		PolicyTypes       []string          `json:"policy_types"`
		IngressRulesCount int               `json:"ingress_rules_count"`
		EgressRulesCount  int               `json:"egress_rules_count"`
		Labels            map[string]string `json:"labels"`
		CreatedAt         time.Time         `json:"created_at"`
	}
	// NetworkPolicyRuleInfo 描述 NetworkPolicy 单条入站或出站规则摘要。
	NetworkPolicyRuleInfo struct {
		Ports []string `json:"ports"`
		Peers []string `json:"peers"`
	}
	// NetworkPolicyDetail 表示 NetworkPolicy 详情与 YAML。
	NetworkPolicyDetail struct {
		NetworkPolicySummary
		IngressRules []NetworkPolicyRuleInfo `json:"ingress_rules,omitempty"`
		EgressRules  []NetworkPolicyRuleInfo `json:"egress_rules,omitempty"`
		Annotations  map[string]string       `json:"annotations"`
		YAML         string                  `json:"yaml"`
	}
	// IngressClassSummary 表示集群级 IngressClass 列表项。
	IngressClassSummary struct {
		Name                string            `json:"name"`
		Controller          string            `json:"controller"`
		IsDefault           bool              `json:"is_default"`
		ParametersKind      string            `json:"parameters_kind,omitempty"`
		ParametersName      string            `json:"parameters_name,omitempty"`
		ParametersNamespace string            `json:"parameters_namespace,omitempty"`
		Labels              map[string]string `json:"labels"`
		CreatedAt           time.Time         `json:"created_at"`
	}
	// IngressClassDetail 表示 IngressClass 详情与 YAML。
	IngressClassDetail struct {
		IngressClassSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// EndpointSliceSummary 表示 discovery.k8s.io/v1 EndpointSlice 列表项。
	EndpointSliceSummary struct {
		Name           string            `json:"name"`
		Namespace      string            `json:"namespace"`
		ServiceName    string            `json:"service_name"`
		AddressType    string            `json:"address_type"`
		Ports          []string          `json:"ports"`
		EndpointsCount int               `json:"endpoints_count"`
		ReadyCount     int               `json:"ready_count"`
		Labels         map[string]string `json:"labels"`
		CreatedAt      time.Time         `json:"created_at"`
	}
	// EndpointSliceEndpointInfo 描述 EndpointSlice 内单个端点的状态与目标引用。
	EndpointSliceEndpointInfo struct {
		Addresses   []string `json:"addresses"`
		Ready       bool     `json:"ready"`
		Serving     bool     `json:"serving"`
		Terminating bool     `json:"terminating"`
		NodeName    string   `json:"node_name,omitempty"`
		Zone        string   `json:"zone,omitempty"`
		TargetKind  string   `json:"target_kind,omitempty"`
		TargetName  string   `json:"target_name,omitempty"`
	}
	// EndpointSliceDetail 表示 EndpointSlice 只读详情与 YAML。
	EndpointSliceDetail struct {
		EndpointSliceSummary
		Endpoints   []EndpointSliceEndpointInfo `json:"endpoints"`
		Annotations map[string]string           `json:"annotations"`
		YAML        string                      `json:"yaml"`
	}
	// ServiceAccountSummary 表示 ServiceAccount 列表项。
	ServiceAccountSummary struct {
		Name             string            `json:"name"`
		Namespace        string            `json:"namespace"`
		SecretsCount     int               `json:"secrets_count"`
		ImagePullSecrets []string          `json:"image_pull_secrets"`
		AutomountToken   *bool             `json:"automount_token,omitempty"`
		Labels           map[string]string `json:"labels"`
		CreatedAt        time.Time         `json:"created_at"`
	}
	// ServiceAccountDetail 表示 ServiceAccount 详情与 YAML。
	ServiceAccountDetail struct {
		ServiceAccountSummary
		SecretNames []string          `json:"secret_names,omitempty"`
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// PolicyRuleSummary 描述 Role / ClusterRole 单条 RBAC 授权规则。
	PolicyRuleSummary struct {
		APIGroups       []string `json:"api_groups"`
		Resources       []string `json:"resources"`
		ResourceNames   []string `json:"resource_names,omitempty"`
		Verbs           []string `json:"verbs"`
		NonResourceURLs []string `json:"non_resource_urls,omitempty"`
	}
	// K8sRoleSummary 表示 Role 或 ClusterRole 列表项。
	K8sRoleSummary struct {
		Name       string            `json:"name"`
		Namespace  string            `json:"namespace,omitempty"`
		RulesCount int               `json:"rules_count"`
		Labels     map[string]string `json:"labels"`
		CreatedAt  time.Time         `json:"created_at"`
	}
	// K8sRoleDetail 表示 Role 或 ClusterRole 详情与 YAML。
	K8sRoleDetail struct {
		K8sRoleSummary
		Rules             []PolicyRuleSummary `json:"rules"`
		AggregationLabels []string            `json:"aggregation_labels,omitempty"`
		Annotations       map[string]string   `json:"annotations"`
		YAML              string              `json:"yaml"`
	}
	// RBACSubjectSummary 描述 RoleBinding / ClusterRoleBinding 的绑定主体。
	RBACSubjectSummary struct {
		Kind      string `json:"kind"`
		Name      string `json:"name"`
		Namespace string `json:"namespace,omitempty"`
		APIGroup  string `json:"api_group,omitempty"`
	}
	// K8sRoleBindingSummary 表示 RoleBinding 或 ClusterRoleBinding 列表项。
	K8sRoleBindingSummary struct {
		Name          string               `json:"name"`
		Namespace     string               `json:"namespace,omitempty"`
		RoleRefKind   string               `json:"role_ref_kind"`
		RoleRefName   string               `json:"role_ref_name"`
		SubjectsCount int                  `json:"subjects_count"`
		Subjects      []RBACSubjectSummary `json:"subjects"`
		Labels        map[string]string    `json:"labels"`
		CreatedAt     time.Time            `json:"created_at"`
	}
	// K8sRoleBindingDetail 表示 RoleBinding 或 ClusterRoleBinding 详情与 YAML。
	K8sRoleBindingDetail struct {
		K8sRoleBindingSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// ReplicaSetSummary 表示 ReplicaSet 列表项。
	ReplicaSetSummary struct {
		Name              string            `json:"name"`
		Namespace         string            `json:"namespace"`
		DesiredReplicas   int32             `json:"desired_replicas"`
		ReadyReplicas     int32             `json:"ready_replicas"`
		AvailableReplicas int32             `json:"available_replicas"`
		OwnerKind         string            `json:"owner_kind,omitempty"`
		OwnerName         string            `json:"owner_name,omitempty"`
		Revision          string            `json:"revision,omitempty"`
		Images            []string          `json:"images"`
		Selector          string            `json:"selector"`
		Labels            map[string]string `json:"labels"`
		CreatedAt         time.Time         `json:"created_at"`
	}
	// ReplicaSetDetail 表示 ReplicaSet 详情与 YAML。
	ReplicaSetDetail struct {
		ReplicaSetSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// ResourceQuotaItemEntry 描述 ResourceQuota 单项资源配额与使用量。
	ResourceQuotaItemEntry struct {
		Resource string `json:"resource"`
		Hard     string `json:"hard"`
		Used     string `json:"used"`
	}
	// ResourceQuotaSummary 表示 ResourceQuota 列表项。
	ResourceQuotaSummary struct {
		Name       string                   `json:"name"`
		Namespace  string                   `json:"namespace"`
		Scopes     []string                 `json:"scopes"`
		ItemsCount int                      `json:"items_count"`
		Entries    []ResourceQuotaItemEntry `json:"entries"`
		Labels     map[string]string        `json:"labels"`
		CreatedAt  time.Time                `json:"created_at"`
	}
	// ResourceQuotaDetail 表示 ResourceQuota 详情与 YAML。
	ResourceQuotaDetail struct {
		ResourceQuotaSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// LimitRangeItemEntry 描述 LimitRange 单条资源限制约束。
	LimitRangeItemEntry struct {
		Type                 string            `json:"type"`
		Default              map[string]string `json:"default,omitempty"`
		DefaultRequest       map[string]string `json:"default_request,omitempty"`
		Min                  map[string]string `json:"min,omitempty"`
		Max                  map[string]string `json:"max,omitempty"`
		MaxLimitRequestRatio map[string]string `json:"max_limit_request_ratio,omitempty"`
	}
	// LimitRangeSummary 表示 LimitRange 列表项。
	LimitRangeSummary struct {
		Name        string                `json:"name"`
		Namespace   string                `json:"namespace"`
		LimitsCount int                   `json:"limits_count"`
		Items       []LimitRangeItemEntry `json:"items"`
		Labels      map[string]string     `json:"labels"`
		CreatedAt   time.Time             `json:"created_at"`
	}
	// LimitRangeDetail 表示 LimitRange 详情与 YAML。
	LimitRangeDetail struct {
		LimitRangeSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// PriorityClassSummary 表示集群级 PriorityClass 列表项。
	PriorityClassSummary struct {
		Name             string            `json:"name"`
		Value            int32             `json:"value"`
		GlobalDefault    bool              `json:"global_default"`
		PreemptionPolicy string            `json:"preemption_policy,omitempty"`
		Description      string            `json:"description,omitempty"`
		Labels           map[string]string `json:"labels"`
		CreatedAt        time.Time         `json:"created_at"`
	}
	// PriorityClassDetail 表示 PriorityClass 详情与 YAML。
	PriorityClassDetail struct {
		PriorityClassSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// RuntimeClassSummary 表示集群级 RuntimeClass 列表项。
	RuntimeClassSummary struct {
		Name           string            `json:"name"`
		Handler        string            `json:"handler"`
		OverheadCPU    string            `json:"overhead_cpu,omitempty"`
		OverheadMemory string            `json:"overhead_memory,omitempty"`
		NodeSelector   map[string]string `json:"node_selector,omitempty"`
		Labels         map[string]string `json:"labels"`
		CreatedAt      time.Time         `json:"created_at"`
	}
	// RuntimeClassToleration 描述 RuntimeClass 调度容忍配置。
	RuntimeClassToleration struct {
		Key               string `json:"key,omitempty"`
		Operator          string `json:"operator,omitempty"`
		Value             string `json:"value,omitempty"`
		Effect            string `json:"effect,omitempty"`
		TolerationSeconds *int64 `json:"toleration_seconds,omitempty"`
	}
	// RuntimeClassDetail 表示 RuntimeClass 详情与 YAML。
	RuntimeClassDetail struct {
		RuntimeClassSummary
		Tolerations []RuntimeClassToleration `json:"tolerations,omitempty"`
		Annotations map[string]string        `json:"annotations"`
		YAML        string                   `json:"yaml"`
	}
	// LeaseSummary 表示 coordination.k8s.io/v1 Lease 列表项。
	LeaseSummary struct {
		Name                 string            `json:"name"`
		Namespace            string            `json:"namespace"`
		HolderIdentity       string            `json:"holder_identity,omitempty"`
		LeaseDurationSeconds *int32            `json:"lease_duration_seconds,omitempty"`
		AcquireTime          *time.Time        `json:"acquire_time,omitempty"`
		RenewTime            *time.Time        `json:"renew_time,omitempty"`
		LeaseTransitions     *int32            `json:"lease_transitions,omitempty"`
		Labels               map[string]string `json:"labels"`
		CreatedAt            time.Time         `json:"created_at"`
	}
	// LeaseDetail 表示 Lease 详情与 YAML。
	LeaseDetail struct {
		LeaseSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// WebhookSummaryEntry 描述 Mutating/ValidatingWebhookConfiguration 内单个 Webhook 条目。
	WebhookSummaryEntry struct {
		Name                    string   `json:"name"`
		ClientConfig            string   `json:"client_config"`
		FailurePolicy           string   `json:"failure_policy,omitempty"`
		SideEffects             string   `json:"side_effects,omitempty"`
		AdmissionReviewVersions []string `json:"admission_review_versions,omitempty"`
		TimeoutSeconds          *int32   `json:"timeout_seconds,omitempty"`
		RulesCount              int      `json:"rules_count"`
		Rules                   []string `json:"rules,omitempty"`
	}
	// WebhookConfigurationSummary 表示 Mutating/ValidatingWebhookConfiguration 列表项。
	WebhookConfigurationSummary struct {
		Name          string                `json:"name"`
		Kind          string                `json:"kind"`
		WebhooksCount int                   `json:"webhooks_count"`
		Webhooks      []WebhookSummaryEntry `json:"webhooks"`
		Labels        map[string]string     `json:"labels"`
		CreatedAt     time.Time             `json:"created_at"`
	}
	// WebhookConfigurationDetail 表示 Mutating/ValidatingWebhookConfiguration 详情与 YAML。
	WebhookConfigurationDetail struct {
		WebhookConfigurationSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
)

func (s VolumeSnapshotSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func (s HPASummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func (s PDBSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func (s NetworkPolicySummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func (s EndpointSliceSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func (s ServiceAccountSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func (s K8sRoleSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func (s K8sRoleBindingSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func (s ReplicaSetSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func (s ResourceQuotaSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func (s LimitRangeSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func (s LeaseSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}

// ---- R3.6: PVC Resize / StorageClass SetDefault / ConfigMap & Secret References ----

// ResizePVC 扩容指定 PVC 的存储请求容量（不允许缩容）。
func ResizePVC(ctx context.Context, c kubernetes.Interface, ns, name, storageSize string) (PVCDetail, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return PVCDetail{}, err
	}
	name = strings.TrimSpace(name)
	qty, err := resource.ParseQuantity(strings.TrimSpace(storageSize))
	if err != nil || qty.Sign() <= 0 {
		return PVCDetail{}, fmt.Errorf("%w: storage=%q", ErrInvalidResourceQuantity, storageSize)
	}
	_, err = retryUpdate(ctx, name, c.CoreV1().PersistentVolumeClaims(ns), func(pvc *corev1.PersistentVolumeClaim) (*corev1.PersistentVolumeClaim, error) {
		if curReq, ok := pvc.Spec.Resources.Requests[corev1.ResourceStorage]; ok && qty.Cmp(curReq) < 0 {
			return nil, fmt.Errorf("%w: requested storage %s cannot be smaller than current %s", ErrInvalidResourceQuantity, qty.String(), curReq.String())
		}
		updated := pvc.DeepCopy()
		if updated.Spec.Resources.Requests == nil {
			updated.Spec.Resources.Requests = corev1.ResourceList{}
		}
		updated.Spec.Resources.Requests[corev1.ResourceStorage] = qty
		return updated, nil
	})
	if err != nil {
		return PVCDetail{}, err
	}
	return GetPVC(ctx, c, ns, name)
}

// SetDefaultStorageClass 将指定 StorageClass 设为集群默认存储类，并清除其余 StorageClass 的默认标记。
func SetDefaultStorageClass(ctx context.Context, c kubernetes.Interface, name string) (StorageClassDetail, error) {
	name = strings.TrimSpace(name)
	if _, err := c.StorageV1().StorageClasses().Get(ctx, name, metav1.GetOptions{}); err != nil {
		return StorageClassDetail{}, err
	}
	list, err := c.StorageV1().StorageClasses().List(ctx, metav1.ListOptions{})
	if err != nil {
		return StorageClassDetail{}, err
	}
	for i := range list.Items {
		sc := &list.Items[i]
		if sc.Name == name {
			continue
		}
		if sc.Annotations[defaultStorageClassAnn] == "true" || sc.Annotations[betaDefaultStorageClassAnn] == "true" {
			if _, err := retryUpdate(ctx, sc.Name, c.StorageV1().StorageClasses(), func(cur *storagev1.StorageClass) (*storagev1.StorageClass, error) {
				cp := cur.DeepCopy()
				if cp.Annotations != nil {
					delete(cp.Annotations, defaultStorageClassAnn)
					delete(cp.Annotations, betaDefaultStorageClassAnn)
				}
				return cp, nil
			}); err != nil {
				return StorageClassDetail{}, err
			}
		}
	}
	if _, err := retryUpdate(ctx, name, c.StorageV1().StorageClasses(), func(cur *storagev1.StorageClass) (*storagev1.StorageClass, error) {
		cp := cur.DeepCopy()
		if cp.Annotations == nil {
			cp.Annotations = make(map[string]string)
		}
		cp.Annotations[defaultStorageClassAnn] = "true"
		delete(cp.Annotations, betaDefaultStorageClassAnn)
		return cp, nil
	}); err != nil {
		return StorageClassDetail{}, err
	}
	return GetStorageClass(ctx, c, name)
}

func scanPodSpecReferences(kind, ns, name, targetKind, targetName string, spec corev1.PodSpec) []ResourceReferenceItem {
	var out []ResourceReferenceItem
	add := func(refType, detail string) {
		out = append(out, ResourceReferenceItem{
			Kind:          kind,
			Name:          name,
			Namespace:     ns,
			ReferenceType: refType,
			Detail:        detail,
		})
	}
	for _, v := range spec.Volumes {
		if targetKind == "ConfigMap" && v.ConfigMap != nil && v.ConfigMap.Name == targetName {
			add("volume", v.Name)
		}
		if targetKind == "Secret" && v.Secret != nil && v.Secret.SecretName == targetName {
			add("volume", v.Name)
		}
		if v.Projected != nil {
			for _, src := range v.Projected.Sources {
				if targetKind == "ConfigMap" && src.ConfigMap != nil && src.ConfigMap.Name == targetName {
					add("projectedVolume", v.Name)
				}
				if targetKind == "Secret" && src.Secret != nil && src.Secret.Name == targetName {
					add("projectedVolume", v.Name)
				}
			}
		}
	}
	if targetKind == "Secret" {
		for _, ips := range spec.ImagePullSecrets {
			if ips.Name == targetName {
				add("imagePullSecret", ips.Name)
			}
		}
	}
	scanContainers := func(containers []corev1.Container) {
		for _, ctr := range containers {
			for _, ef := range ctr.EnvFrom {
				if targetKind == "ConfigMap" && ef.ConfigMapRef != nil && ef.ConfigMapRef.Name == targetName {
					add("envFrom", ctr.Name)
				}
				if targetKind == "Secret" && ef.SecretRef != nil && ef.SecretRef.Name == targetName {
					add("envFrom", ctr.Name)
				}
			}
			for _, ev := range ctr.Env {
				if ev.ValueFrom == nil {
					continue
				}
				if targetKind == "ConfigMap" && ev.ValueFrom.ConfigMapKeyRef != nil && ev.ValueFrom.ConfigMapKeyRef.Name == targetName {
					add("env", fmt.Sprintf("%s:%s", ctr.Name, ev.Name))
				}
				if targetKind == "Secret" && ev.ValueFrom.SecretKeyRef != nil && ev.ValueFrom.SecretKeyRef.Name == targetName {
					add("env", fmt.Sprintf("%s:%s", ctr.Name, ev.Name))
				}
			}
		}
	}
	scanContainers(spec.InitContainers)
	scanContainers(spec.Containers)
	for _, ec := range spec.EphemeralContainers {
		for _, ef := range ec.EnvFrom {
			if targetKind == "ConfigMap" && ef.ConfigMapRef != nil && ef.ConfigMapRef.Name == targetName {
				add("envFrom", ec.Name)
			}
			if targetKind == "Secret" && ef.SecretRef != nil && ef.SecretRef.Name == targetName {
				add("envFrom", ec.Name)
			}
		}
		for _, ev := range ec.Env {
			if ev.ValueFrom == nil {
				continue
			}
			if targetKind == "ConfigMap" && ev.ValueFrom.ConfigMapKeyRef != nil && ev.ValueFrom.ConfigMapKeyRef.Name == targetName {
				add("env", fmt.Sprintf("%s:%s", ec.Name, ev.Name))
			}
			if targetKind == "Secret" && ev.ValueFrom.SecretKeyRef != nil && ev.ValueFrom.SecretKeyRef.Name == targetName {
				add("env", fmt.Sprintf("%s:%s", ec.Name, ev.Name))
			}
		}
	}
	return out
}

func collectNamespaceReferences(ctx context.Context, c kubernetes.Interface, ns, targetKind, targetName string) ([]ResourceReferenceItem, error) {
	var (
		pods   *corev1.PodList
		deps   *appsv1.DeploymentList
		stss   *appsv1.StatefulSetList
		dss    *appsv1.DaemonSetList
		jobs   *batchv1.JobList
		cjs    *batchv1.CronJobList
		ings   *networkingv1.IngressList
	)
	runParallel(
		func() { pods, _ = c.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{}) },
		func() { deps, _ = c.AppsV1().Deployments(ns).List(ctx, metav1.ListOptions{}) },
		func() { stss, _ = c.AppsV1().StatefulSets(ns).List(ctx, metav1.ListOptions{}) },
		func() { dss, _ = c.AppsV1().DaemonSets(ns).List(ctx, metav1.ListOptions{}) },
		func() { jobs, _ = c.BatchV1().Jobs(ns).List(ctx, metav1.ListOptions{}) },
		func() { cjs, _ = c.BatchV1().CronJobs(ns).List(ctx, metav1.ListOptions{}) },
		func() {
			if targetKind == "Secret" {
				ings, _ = c.NetworkingV1().Ingresses(ns).List(ctx, metav1.ListOptions{})
			}
		},
	)
	refs := make([]ResourceReferenceItem, 0)
	if pods != nil {
		for i := range pods.Items {
			p := &pods.Items[i]
			refs = append(refs, scanPodSpecReferences("Pod", p.Namespace, p.Name, targetKind, targetName, p.Spec)...)
		}
	}
	if deps != nil {
		for i := range deps.Items {
			d := &deps.Items[i]
			refs = append(refs, scanPodSpecReferences("Deployment", d.Namespace, d.Name, targetKind, targetName, d.Spec.Template.Spec)...)
		}
	}
	if stss != nil {
		for i := range stss.Items {
			s := &stss.Items[i]
			refs = append(refs, scanPodSpecReferences("StatefulSet", s.Namespace, s.Name, targetKind, targetName, s.Spec.Template.Spec)...)
		}
	}
	if dss != nil {
		for i := range dss.Items {
			d := &dss.Items[i]
			refs = append(refs, scanPodSpecReferences("DaemonSet", d.Namespace, d.Name, targetKind, targetName, d.Spec.Template.Spec)...)
		}
	}
	if jobs != nil {
		for i := range jobs.Items {
			j := &jobs.Items[i]
			refs = append(refs, scanPodSpecReferences("Job", j.Namespace, j.Name, targetKind, targetName, j.Spec.Template.Spec)...)
		}
	}
	if cjs != nil {
		for i := range cjs.Items {
			cj := &cjs.Items[i]
			refs = append(refs, scanPodSpecReferences("CronJob", cj.Namespace, cj.Name, targetKind, targetName, cj.Spec.JobTemplate.Spec.Template.Spec)...)
		}
	}
	if ings != nil {
		for i := range ings.Items {
			ing := &ings.Items[i]
			for _, tls := range ing.Spec.TLS {
				if tls.SecretName == targetName {
					refs = append(refs, ResourceReferenceItem{
						Kind:          "Ingress",
						Name:          ing.Name,
						Namespace:     ing.Namespace,
						ReferenceType: "tls",
						Detail:        strings.Join(tls.Hosts, ","),
					})
				}
			}
		}
	}
	// Deduplicate identical (Kind, Namespace, Name, ReferenceType, Detail)
	seen := make(map[string]bool, len(refs))
	deduped := make([]ResourceReferenceItem, 0, len(refs))
	for _, r := range refs {
		k := r.Kind + "\x00" + r.Namespace + "\x00" + r.Name + "\x00" + r.ReferenceType + "\x00" + r.Detail
		if !seen[k] {
			seen[k] = true
			deduped = append(deduped, r)
		}
	}
	slices.SortFunc(deduped, func(a, b ResourceReferenceItem) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ReferenceType, b.ReferenceType), cmp.Compare(a.Detail, b.Detail))
	})
	return deduped, nil
}

// GetConfigMapReferences 扫描同一命名空间内引用了指定 ConfigMap 的 Pod、工作负载。
func GetConfigMapReferences(ctx context.Context, c kubernetes.Interface, ns, name string) ([]ResourceReferenceItem, error) {
	if _, err := getNSObj(ctx, ns, name, c.CoreV1().ConfigMaps(ns)); err != nil {
		return nil, err
	}
	return collectNamespaceReferences(ctx, c, ns, "ConfigMap", strings.TrimSpace(name))
}

// GetSecretReferences 扫描同一命名空间内引用了指定 Secret 的 Pod、工作负载与 Ingress TLS。
func GetSecretReferences(ctx context.Context, c kubernetes.Interface, ns, name string) ([]ResourceReferenceItem, error) {
	if _, err := getNSObj(ctx, ns, name, c.CoreV1().Secrets(ns)); err != nil {
		return nil, err
	}
	return collectNamespaceReferences(ctx, c, ns, "Secret", strings.TrimSpace(name))
}

// ---- R4.2: PV, VolumeSnapshot, VolumeSnapshotClass, CSIDriver ----

func toPVSummary(pv *corev1.PersistentVolume) PVSummary {
	claimRef := ""
	if pv.Spec.ClaimRef != nil {
		claimRef = cmp.Or(cond(pv.Spec.ClaimRef.Namespace != "", pv.Spec.ClaimRef.Namespace+"/"+pv.Spec.ClaimRef.Name, pv.Spec.ClaimRef.Name), "")
	}
	return PVSummary{
		Name:          pv.Name,
		Capacity:      quantityString(pv.Spec.Capacity, corev1.ResourceStorage),
		AccessModes:   mapSlice(pv.Spec.AccessModes, func(m *corev1.PersistentVolumeAccessMode) string { return cmp.Or(pvcAccessModeShortNames[*m], string(*m)) }),
		ReclaimPolicy: cmp.Or(string(pv.Spec.PersistentVolumeReclaimPolicy), string(corev1.PersistentVolumeReclaimRetain)),
		Status:        cond(pv.DeletionTimestamp != nil, "Terminating", cmp.Or(string(pv.Status.Phase), string(corev1.VolumeAvailable))),
		ClaimRef:      claimRef,
		StorageClass:  pv.Spec.StorageClassName,
		VolumeMode:    ptrStrOr(pv.Spec.VolumeMode, corev1.PersistentVolumeFilesystem),
		Reason:        pv.Status.Reason,
		Labels:        copyStringMap(pv.Labels),
		CreatedAt:     pv.CreationTimestamp.Time,
	}
}

func pvSourceType(pv *corev1.PersistentVolume) string {
	s := pv.Spec.PersistentVolumeSource
	switch {
	case s.CSI != nil:
		return "CSI (" + s.CSI.Driver + ")"
	case s.NFS != nil:
		return "NFS"
	case s.HostPath != nil:
		return "HostPath"
	case s.Local != nil:
		return "Local"
	case s.ISCSI != nil:
		return "iSCSI"
	default:
		return ""
	}
}

func buildPVDetail(pv *corev1.PersistentVolume, rawYAML string) PVDetail {
	return PVDetail{
		PVSummary:    toPVSummary(pv),
		MountOptions: append([]string{}, pv.Spec.MountOptions...),
		SourceType:   pvSourceType(pv),
		Annotations:  copyStringMap(pv.Annotations),
		YAML:         rawYAML,
	}
}

// ListPVs 查询集群级 PersistentVolume 列表。
func ListPVs(ctx context.Context, c kubernetes.Interface) ([]PVSummary, error) {
	list, err := c.CoreV1().PersistentVolumes().List(ctx, metav1.ListOptions{})
	return mapErr(list, err, func(l *corev1.PersistentVolumeList) []PVSummary {
		items := mapSlice(l.Items, toPVSummary)
		slices.SortFunc(items, func(a, b PVSummary) int { return cmp.Compare(a.Name, b.Name) })
		return items
	})
}

// GetPV 获取单个 PersistentVolume 详情与 YAML。
func GetPV(ctx context.Context, c kubernetes.Interface, name string) (PVDetail, error) {
	return getTypedDetail[corev1.PersistentVolume](ctx, "", name, "v1", "PersistentVolume", false, true, c.CoreV1().PersistentVolumes(), func(pv *corev1.PersistentVolume, y string) (PVDetail, error) {
		return buildPVDetail(pv, y), nil
	})
}

// ApplyPVYAML 严格校验并更新 PersistentVolume YAML（支持可选 dryRun）。
func ApplyPVYAML(ctx context.Context, c kubernetes.Interface, name, rawYAML string, dryRun ...bool) (PVDetail, error) {
	return applyTypedYAMLWithDryRun[corev1.PersistentVolume](ctx, "", name, rawYAML, "PersistentVolume", false, c.CoreV1().PersistentVolumes(), nil, nil,
		func() (PVDetail, error) { return GetPV(ctx, c, name) },
		func(o *corev1.PersistentVolume) (PVDetail, error) {
			y, _ := marshalCleanYAML(o, "v1", "PersistentVolume")
			return buildPVDetail(o, y), nil
		}, dryRun...)
}

// DeletePV 删除集群级 PersistentVolume。
func DeletePV(ctx context.Context, c kubernetes.Interface, name string) error {
	return c.CoreV1().PersistentVolumes().Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

// DetectVolumeSnapshotCapabilities 根据集群 CRD 列表探测 VolumeSnapshot / VolumeSnapshotClass 版本能力。
func DetectVolumeSnapshotCapabilities(crds []CRDSummary) VolumeSnapshotStatus {
	var st VolumeSnapshotStatus
	for _, crd := range crds {
		if crd.Group != VolumeSnapshotAPIGroup {
			continue
		}
		ver := cmp.Or(cond(slices.Contains(crd.Versions, "v1"), "v1", ""), cond(slices.Contains(crd.Versions, "v1beta1"), "v1beta1", ""), crd.PreferredVersion)
		if ver == "" && len(crd.Versions) > 0 {
			ver = crd.Versions[0]
		}
		switch crd.Name {
		case volumeSnapshotsCRDName:
			st.VolumeSnapshotVersion = ver
		case volumeSnapshotClassesCRDName:
			st.VolumeSnapshotClassVersion = ver
		}
	}
	st.Installed = st.VolumeSnapshotVersion != "" || st.VolumeSnapshotClassVersion != ""
	return st
}

// GetVolumeSnapshotStatus 探测集群是否安装了 VolumeSnapshot CRD。
func GetVolumeSnapshotStatus(ctx context.Context, dyn dynamic.Interface) (VolumeSnapshotStatus, error) {
	if dyn == nil {
		return VolumeSnapshotStatus{}, errors.New("dynamic client is nil")
	}
	crds, err := ListCRDs(ctx, dyn)
	if err != nil {
		return VolumeSnapshotStatus{}, err
	}
	return DetectVolumeSnapshotCapabilities(crds), nil
}

func vsResourceClient(dyn dynamic.Interface, version string, spec vsResSpec, ns, name string, isList, requireName bool) (gwClient, error) {
	if dyn == nil {
		return gwClient{}, errors.New("dynamic client is nil")
	}
	if strings.TrimSpace(version) == "" {
		return gwClient{}, ErrVolumeSnapshotNotInstalled
	}
	res := dyn.Resource(schema.GroupVersionResource{Group: VolumeSnapshotAPIGroup, Version: version, Resource: spec.resource})
	var rc dynamic.ResourceInterface = res
	if spec.namespaced {
		targetNS, err := ns, error(nil)
		if isList {
			targetNS, err = resolveListNamespace(ns)
		} else {
			err = ValidateNamespaceName(ns)
		}
		if err != nil {
			return gwClient{}, err
		}
		rc = res.Namespace(targetNS)
	}
	if requireName {
		if name = strings.TrimSpace(name); name == "" {
			return gwClient{}, errors.New(spec.label + " name is required")
		}
	}
	return gwClient{rc, name}, nil
}

func buildVolumeSnapshotSummary(o *uObj) VolumeSnapshotSummary {
	var creationTime *time.Time
	if raw := uStr(o.Object, "status", "creationTime"); raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			creationTime = &t
		}
	}
	ready, _, _ := unstructured.NestedBool(o.Object, "status", "readyToUse")
	return VolumeSnapshotSummary{
		Name:                      o.GetName(),
		Namespace:                 o.GetNamespace(),
		APIVersion:                o.GetAPIVersion(),
		VolumeSnapshotClassName:   uStr(o.Object, "spec", "volumeSnapshotClassName"),
		SourcePVCName:             uStr(o.Object, "spec", "source", "persistentVolumeClaimName"),
		SourceSnapshotContentName: uStr(o.Object, "spec", "source", "volumeSnapshotContentName"),
		BoundSnapshotContentName:  uStr(o.Object, "status", "boundVolumeSnapshotContentName"),
		ReadyToUse:                ready,
		RestoreSize:               uStr(o.Object, "status", "restoreSize"),
		CreationTime:              creationTime,
		ErrorMessage:              uStr(o.Object, "status", "error", "message"),
		Labels:                    copyStringMap(o.GetLabels()),
		CreatedAt:                 o.GetCreationTimestamp().Time,
	}
}

func buildVolumeSnapshotClassSummary(o *uObj) VolumeSnapshotClassSummary {
	anns := o.GetAnnotations()
	return VolumeSnapshotClassSummary{
		Name:           o.GetName(),
		APIVersion:     o.GetAPIVersion(),
		Driver:         uStr(o.Object, "driver"),
		DeletionPolicy: uStr(o.Object, "deletionPolicy"),
		IsDefault:      anns[defaultSnapshotClassAnn] == "true",
		Labels:         copyStringMap(o.GetLabels()),
		CreatedAt:      o.GetCreationTimestamp().Time,
	}
}

func applySnapshotUnstructured[D any](ctx context.Context, dyn dynamic.Interface, ver string, spec vsResSpec, ns, name, yamlContent string, wrap func(*uObj, map[string]string, string) D, dryRun ...bool) (D, error) {
	gc, err := vsResourceClient(dyn, ver, spec, ns, name, false, false)
	return flatMapErr(gc, err, func(c gwClient) (D, error) {
		if strings.TrimSpace(yamlContent) == "" {
			var zero D
			return zero, fmt.Errorf("%w: yaml 不能为空", ErrInvalidYAMLPayload)
		}
		obj, err := unmarshalYAMLMap(yamlContent, false, "yaml 内容为空")
		return flatMapErr(obj, err, func(o *uObj) (D, error) {
			k, av, n, oNS := strings.TrimSpace(o.GetKind()), strings.TrimSpace(o.GetAPIVersion()), strings.TrimSpace(o.GetName()), strings.TrimSpace(o.GetNamespace())
			for _, chk := range []struct {
				bad bool
				msg string
			}{
				{k != "" && k != spec.kind, "kind 必须为 " + spec.kind},
				{av != "" && !strings.HasPrefix(av, VolumeSnapshotAPIGroup+"/"), "apiVersion 必须属于 " + VolumeSnapshotAPIGroup},
				{n != "" && n != name, "metadata.name 不允许修改"},
				{spec.namespaced && oNS != "" && oNS != ns, "metadata.namespace 不允许修改"},
				{!spec.namespaced && oNS != "", "集群级资源不允许设置 metadata.namespace"},
			} {
				if chk.bad {
					var zero D
					return zero, fmt.Errorf("%w: %s", ErrInvalidYAMLPayload, chk.msg)
				}
			}
			o.SetManagedFields(nil)
			if k == "" {
				o.SetKind(spec.kind)
			}
			if av == "" {
				o.SetAPIVersion(VolumeSnapshotAPIGroup + "/" + ver)
			}
			o.SetName(name)
			if spec.namespaced {
				o.SetNamespace(ns)
			} else {
				unstructured.RemoveNestedField(o.Object, "metadata", "namespace")
			}
			u, err := updateUnstructuredWithRV(ctx, c.rc, name, o, dryRun...)
			return flatMapErr(u, err, func(uo *uObj) (D, error) { return wrapUnstructuredDetail(uo, wrap) })
		})
	})
}

// ListVolumeSnapshots 查询命名空间（或 _all）下的 VolumeSnapshot 列表。
func ListVolumeSnapshots(ctx context.Context, dyn dynamic.Interface, ver, ns string) ([]VolumeSnapshotSummary, error) {
	gc, err := vsResourceClient(dyn, ver, vsSpec, ns, "", true, false)
	return flatMapErr(gc, err, func(c gwClient) ([]VolumeSnapshotSummary, error) {
		return listUnstructured(ctx, c.rc, buildVolumeSnapshotSummary, func(a, b VolumeSnapshotSummary) int {
			return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
		})
	})
}

// GetVolumeSnapshot 获取单个 VolumeSnapshot 详情与 YAML。
func GetVolumeSnapshot(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) (VolumeSnapshotDetail, error) {
	gc, err := vsResourceClient(dyn, ver, vsSpec, ns, name, false, true)
	return flatMapErr(gc, err, func(c gwClient) (VolumeSnapshotDetail, error) {
		obj, err := c.rc.Get(ctx, c.name, metav1.GetOptions{})
		return flatMapErr(obj, err, func(o *uObj) (VolumeSnapshotDetail, error) {
			return wrapUnstructuredDetail(o, func(u *uObj, a map[string]string, y string) VolumeSnapshotDetail {
				return VolumeSnapshotDetail{buildVolumeSnapshotSummary(u), a, y}
			})
		})
	})
}

// ApplyVolumeSnapshotYAML 更新命名空间级 VolumeSnapshot YAML（支持可选 dryRun）。
func ApplyVolumeSnapshotYAML(ctx context.Context, dyn dynamic.Interface, ver, ns, name, yamlContent string, dryRun ...bool) (VolumeSnapshotDetail, error) {
	return applySnapshotUnstructured(ctx, dyn, ver, vsSpec, ns, name, yamlContent, func(u *uObj, a map[string]string, y string) VolumeSnapshotDetail {
		return VolumeSnapshotDetail{buildVolumeSnapshotSummary(u), a, y}
	}, dryRun...)
}

// DeleteVolumeSnapshot 删除指定 VolumeSnapshot。
func DeleteVolumeSnapshot(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) error {
	gc, err := vsResourceClient(dyn, ver, vsSpec, ns, name, false, true)
	if err != nil {
		return err
	}
	return gc.rc.Delete(ctx, gc.name, metav1.DeleteOptions{})
}

// ListVolumeSnapshotClasses 查询集群级 VolumeSnapshotClass 列表。
func ListVolumeSnapshotClasses(ctx context.Context, dyn dynamic.Interface, ver string) ([]VolumeSnapshotClassSummary, error) {
	gc, err := vsResourceClient(dyn, ver, vscSpec, "", "", true, false)
	return flatMapErr(gc, err, func(c gwClient) ([]VolumeSnapshotClassSummary, error) {
		return listUnstructured(ctx, c.rc, buildVolumeSnapshotClassSummary, func(a, b VolumeSnapshotClassSummary) int {
			return cmp.Or(boolFirstCmp(a.IsDefault, b.IsDefault, true), cmp.Compare(a.Name, b.Name))
		})
	})
}

// GetVolumeSnapshotClass 获取单个 VolumeSnapshotClass 详情与 YAML。
func GetVolumeSnapshotClass(ctx context.Context, dyn dynamic.Interface, ver, name string) (VolumeSnapshotClassDetail, error) {
	gc, err := vsResourceClient(dyn, ver, vscSpec, "", name, false, true)
	return flatMapErr(gc, err, func(c gwClient) (VolumeSnapshotClassDetail, error) {
		obj, err := c.rc.Get(ctx, c.name, metav1.GetOptions{})
		return flatMapErr(obj, err, func(o *uObj) (VolumeSnapshotClassDetail, error) {
			return wrapUnstructuredDetail(o, wrapVolumeSnapshotClassDetail)
		})
	})
}

func wrapVolumeSnapshotClassDetail(u *uObj, a map[string]string, y string) VolumeSnapshotClassDetail {
	params := make(map[string]string)
	if raw, ok, _ := unstructured.NestedStringMap(u.Object, "parameters"); ok {
		params = raw
	}
	return VolumeSnapshotClassDetail{buildVolumeSnapshotClassSummary(u), params, a, y}
}

// ApplyVolumeSnapshotClassYAML 更新集群级 VolumeSnapshotClass YAML（支持可选 dryRun）。
func ApplyVolumeSnapshotClassYAML(ctx context.Context, dyn dynamic.Interface, ver, name, yamlContent string, dryRun ...bool) (VolumeSnapshotClassDetail, error) {
	return applySnapshotUnstructured(ctx, dyn, ver, vscSpec, "", name, yamlContent, wrapVolumeSnapshotClassDetail, dryRun...)
}

// DeleteVolumeSnapshotClass 删除集群级 VolumeSnapshotClass。
func DeleteVolumeSnapshotClass(ctx context.Context, dyn dynamic.Interface, ver, name string) error {
	gc, err := vsResourceClient(dyn, ver, vscSpec, "", name, false, true)
	if err != nil {
		return err
	}
	return gc.rc.Delete(ctx, gc.name, metav1.DeleteOptions{})
}

func toCSIDriverSummary(d *storagev1.CSIDriver) CSIDriverSummary {
	modes := make([]string, 0, len(d.Spec.VolumeLifecycleModes))
	for _, m := range d.Spec.VolumeLifecycleModes {
		modes = append(modes, string(m))
	}
	fsPolicy := ""
	if d.Spec.FSGroupPolicy != nil {
		fsPolicy = string(*d.Spec.FSGroupPolicy)
	}
	return CSIDriverSummary{
		Name:                 d.Name,
		AttachRequired:       derefOr(d.Spec.AttachRequired, true),
		PodInfoOnMount:       ptrTrue(d.Spec.PodInfoOnMount),
		StorageCapacity:      ptrTrue(d.Spec.StorageCapacity),
		FSGroupPolicy:        fsPolicy,
		VolumeLifecycleModes: modes,
		Labels:               copyStringMap(d.Labels),
		CreatedAt:            d.CreationTimestamp.Time,
	}
}

func buildCSIDriverDetail(d *storagev1.CSIDriver, rawYAML string) CSIDriverDetail {
	return CSIDriverDetail{
		CSIDriverSummary:  toCSIDriverSummary(d),
		RequiresRepublish: ptrTrue(d.Spec.RequiresRepublish),
		SELinuxMount:      ptrTrue(d.Spec.SELinuxMount),
		Annotations:       copyStringMap(d.Annotations),
		YAML:              rawYAML,
	}
}

// ListCSIDrivers 查询集群级 CSIDriver 列表。
func ListCSIDrivers(ctx context.Context, c kubernetes.Interface) ([]CSIDriverSummary, error) {
	list, err := c.StorageV1().CSIDrivers().List(ctx, metav1.ListOptions{})
	return mapErr(list, err, func(l *storagev1.CSIDriverList) []CSIDriverSummary {
		items := mapSlice(l.Items, toCSIDriverSummary)
		slices.SortFunc(items, func(a, b CSIDriverSummary) int { return cmp.Compare(a.Name, b.Name) })
		return items
	})
}

// GetCSIDriver 获取单个 CSIDriver 详情与 YAML。
func GetCSIDriver(ctx context.Context, c kubernetes.Interface, name string) (CSIDriverDetail, error) {
	return getTypedDetail[storagev1.CSIDriver](ctx, "", name, "storage.k8s.io/v1", "CSIDriver", false, true, c.StorageV1().CSIDrivers(), func(d *storagev1.CSIDriver, y string) (CSIDriverDetail, error) {
		return buildCSIDriverDetail(d, y), nil
	})
}

// ApplyCSIDriverYAML 严格校验并更新 CSIDriver YAML（支持可选 dryRun）。
func ApplyCSIDriverYAML(ctx context.Context, c kubernetes.Interface, name, rawYAML string, dryRun ...bool) (CSIDriverDetail, error) {
	return applyTypedYAMLWithDryRun[storagev1.CSIDriver](ctx, "", name, rawYAML, "CSIDriver", false, c.StorageV1().CSIDrivers(), nil, nil,
		func() (CSIDriverDetail, error) { return GetCSIDriver(ctx, c, name) },
		func(o *storagev1.CSIDriver) (CSIDriverDetail, error) {
			y, _ := marshalCleanYAML(o, "storage.k8s.io/v1", "CSIDriver")
			return buildCSIDriverDetail(o, y), nil
		}, dryRun...)
}

// DeleteCSIDriver 删除集群级 CSIDriver。
func DeleteCSIDriver(ctx context.Context, c kubernetes.Interface, name string) error {
	return c.StorageV1().CSIDrivers().Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

// ---- R4.3: HPA & PDB ----

func summarizeHPAMetricTarget(t autoscalingv2.MetricTarget) string {
	switch t.Type {
	case autoscalingv2.UtilizationMetricType:
		if t.AverageUtilization != nil {
			return fmt.Sprintf("%d%%", *t.AverageUtilization)
		}
	case autoscalingv2.AverageValueMetricType:
		if t.AverageValue != nil {
			return t.AverageValue.String()
		}
	case autoscalingv2.ValueMetricType:
		if t.Value != nil {
			return t.Value.String()
		}
	}
	return string(t.Type)
}

func toHPASummary(hpa *autoscalingv2.HorizontalPodAutoscaler) HPASummary {
	metrics := make([]string, 0, len(hpa.Spec.Metrics))
	for _, m := range hpa.Spec.Metrics {
		switch m.Type {
		case autoscalingv2.ResourceMetricSourceType:
			if m.Resource != nil {
				metrics = append(metrics, fmt.Sprintf("%s:%s", m.Resource.Name, summarizeHPAMetricTarget(m.Resource.Target)))
			}
		case autoscalingv2.PodsMetricSourceType:
			if m.Pods != nil {
				metrics = append(metrics, fmt.Sprintf("pods/%s:%s", m.Pods.Metric.Name, summarizeHPAMetricTarget(m.Pods.Target)))
			}
		case autoscalingv2.ObjectMetricSourceType:
			if m.Object != nil {
				metrics = append(metrics, fmt.Sprintf("object/%s:%s", m.Object.Metric.Name, summarizeHPAMetricTarget(m.Object.Target)))
			}
		case autoscalingv2.ExternalMetricSourceType:
			if m.External != nil {
				metrics = append(metrics, fmt.Sprintf("external/%s:%s", m.External.Metric.Name, summarizeHPAMetricTarget(m.External.Target)))
			}
		case autoscalingv2.ContainerResourceMetricSourceType:
			if m.ContainerResource != nil {
				metrics = append(metrics, fmt.Sprintf("%s/%s:%s", m.ContainerResource.Container, m.ContainerResource.Name, summarizeHPAMetricTarget(m.ContainerResource.Target)))
			}
		}
	}
	return HPASummary{
		Name:            hpa.Name,
		Namespace:       hpa.Namespace,
		TargetKind:      hpa.Spec.ScaleTargetRef.Kind,
		TargetName:      hpa.Spec.ScaleTargetRef.Name,
		MinReplicas:     derefOr(hpa.Spec.MinReplicas, 1),
		MaxReplicas:     hpa.Spec.MaxReplicas,
		CurrentReplicas: hpa.Status.CurrentReplicas,
		DesiredReplicas: hpa.Status.DesiredReplicas,
		MetricsSummary:  metrics,
		Labels:          copyStringMap(hpa.Labels),
		CreatedAt:       hpa.CreationTimestamp.Time,
	}
}

func buildHPADetail(hpa *autoscalingv2.HorizontalPodAutoscaler, rawYAML string) HPADetail {
	conds := make([]WorkloadCondition, 0, len(hpa.Status.Conditions))
	for _, c := range hpa.Status.Conditions {
		conds = append(conds, WorkloadCondition{string(c.Type), string(c.Status), c.Reason, c.Message})
	}
	return HPADetail{toHPASummary(hpa), conds, copyStringMap(hpa.Annotations), rawYAML}
}

// ListHPAs 查询命名空间（或 _all）下的 HorizontalPodAutoscaler 列表。
func ListHPAs(ctx context.Context, c kubernetes.Interface, ns string) ([]HPASummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{}, c.AutoscalingV2().HorizontalPodAutoscalers, func(l *autoscalingv2.HorizontalPodAutoscalerList) []autoscalingv2.HorizontalPodAutoscaler {
		return l.Items
	}, toHPASummary, sortCreatedNSName[HPASummary])
}

// GetHPA 获取单个 HorizontalPodAutoscaler 详情与 YAML。
func GetHPA(ctx context.Context, c kubernetes.Interface, ns, name string) (HPADetail, error) {
	return getTypedDetail[autoscalingv2.HorizontalPodAutoscaler](ctx, ns, name, "autoscaling/v2", "HorizontalPodAutoscaler", true, true, c.AutoscalingV2().HorizontalPodAutoscalers(ns), func(hpa *autoscalingv2.HorizontalPodAutoscaler, y string) (HPADetail, error) {
		return buildHPADetail(hpa, y), nil
	})
}

// ApplyHPAYAML 严格校验并更新 HorizontalPodAutoscaler YAML（支持可选 dryRun）。
func ApplyHPAYAML(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, dryRun ...bool) (HPADetail, error) {
	return applyTypedYAMLWithDryRun[autoscalingv2.HorizontalPodAutoscaler](ctx, ns, name, rawYAML, "HorizontalPodAutoscaler", true, c.AutoscalingV2().HorizontalPodAutoscalers(ns), nil, nil,
		func() (HPADetail, error) { return GetHPA(ctx, c, ns, name) },
		func(o *autoscalingv2.HorizontalPodAutoscaler) (HPADetail, error) {
			y, _ := marshalCleanYAML(o, "autoscaling/v2", "HorizontalPodAutoscaler")
			return buildHPADetail(o, y), nil
		}, dryRun...)
}

// DeleteHPA 删除指定 HorizontalPodAutoscaler。
func DeleteHPA(ctx context.Context, c kubernetes.Interface, ns, name string) error {
	return deleteNSObj(ctx, ns, name, c.AutoscalingV2().HorizontalPodAutoscalers(ns))
}

func toPDBSummary(pdb *policyv1.PodDisruptionBudget) PDBSummary {
	minAvail, maxUnavail := "", ""
	if pdb.Spec.MinAvailable != nil {
		minAvail = pdb.Spec.MinAvailable.String()
	}
	if pdb.Spec.MaxUnavailable != nil {
		maxUnavail = pdb.Spec.MaxUnavailable.String()
	}
	return PDBSummary{
		Name:               pdb.Name,
		Namespace:          pdb.Namespace,
		MinAvailable:       minAvail,
		MaxUnavailable:     maxUnavail,
		CurrentHealthy:     pdb.Status.CurrentHealthy,
		DesiredHealthy:     pdb.Status.DesiredHealthy,
		DisruptionsAllowed: pdb.Status.DisruptionsAllowed,
		ExpectedPods:       pdb.Status.ExpectedPods,
		Selector:           formatLabelSelector(pdb.Spec.Selector),
		Labels:             copyStringMap(pdb.Labels),
		CreatedAt:          pdb.CreationTimestamp.Time,
	}
}

func buildPDBDetail(pdb *policyv1.PodDisruptionBudget, rawYAML string) PDBDetail {
	policy := ""
	if pdb.Spec.UnhealthyPodEvictionPolicy != nil {
		policy = string(*pdb.Spec.UnhealthyPodEvictionPolicy)
	}
	conds := make([]WorkloadCondition, 0, len(pdb.Status.Conditions))
	for _, c := range pdb.Status.Conditions {
		conds = append(conds, WorkloadCondition{c.Type, string(c.Status), c.Reason, c.Message})
	}
	return PDBDetail{toPDBSummary(pdb), policy, conds, copyStringMap(pdb.Annotations), rawYAML}
}

// ListPDBs 查询命名空间（或 _all）下的 PodDisruptionBudget 列表。
func ListPDBs(ctx context.Context, c kubernetes.Interface, ns string) ([]PDBSummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{}, c.PolicyV1().PodDisruptionBudgets, func(l *policyv1.PodDisruptionBudgetList) []policyv1.PodDisruptionBudget {
		return l.Items
	}, toPDBSummary, sortCreatedNSName[PDBSummary])
}

// GetPDB 获取单个 PodDisruptionBudget 详情与 YAML。
func GetPDB(ctx context.Context, c kubernetes.Interface, ns, name string) (PDBDetail, error) {
	return getTypedDetail[policyv1.PodDisruptionBudget](ctx, ns, name, "policy/v1", "PodDisruptionBudget", true, true, c.PolicyV1().PodDisruptionBudgets(ns), func(pdb *policyv1.PodDisruptionBudget, y string) (PDBDetail, error) {
		return buildPDBDetail(pdb, y), nil
	})
}

// ApplyPDBYAML 严格校验并更新 PodDisruptionBudget YAML（支持可选 dryRun）。
func ApplyPDBYAML(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, dryRun ...bool) (PDBDetail, error) {
	return applyTypedYAMLWithDryRun[policyv1.PodDisruptionBudget](ctx, ns, name, rawYAML, "PodDisruptionBudget", true, c.PolicyV1().PodDisruptionBudgets(ns), nil, nil,
		func() (PDBDetail, error) { return GetPDB(ctx, c, ns, name) },
		func(o *policyv1.PodDisruptionBudget) (PDBDetail, error) {
			y, _ := marshalCleanYAML(o, "policy/v1", "PodDisruptionBudget")
			return buildPDBDetail(o, y), nil
		}, dryRun...)
}

// DeletePDB 删除指定 PodDisruptionBudget。
func DeletePDB(ctx context.Context, c kubernetes.Interface, ns, name string) error {
	return deleteNSObj(ctx, ns, name, c.PolicyV1().PodDisruptionBudgets(ns))
}

// ---- R4.4: NetworkPolicy, IngressClass, EndpointSlice ----

func formatNetworkPolicyPorts(ports []networkingv1.NetworkPolicyPort) []string {
	out := make([]string, 0, len(ports))
	for _, p := range ports {
		proto := "TCP"
		if p.Protocol != nil {
			proto = string(*p.Protocol)
		}
		if p.Port != nil {
			if p.EndPort != nil {
				out = append(out, fmt.Sprintf("%s:%s-%d", proto, p.Port.String(), *p.EndPort))
			} else {
				out = append(out, fmt.Sprintf("%s:%s", proto, p.Port.String()))
			}
		} else {
			out = append(out, proto+":*")
		}
	}
	return out
}

func formatNetworkPolicyPeers(peers []networkingv1.NetworkPolicyPeer) []string {
	out := make([]string, 0, len(peers))
	for _, peer := range peers {
		var parts []string
		if peer.PodSelector != nil {
			if s := formatLabelSelector(peer.PodSelector); s != "" {
				parts = append(parts, "pod("+s+")")
			} else {
				parts = append(parts, "pod(*)")
			}
		}
		if peer.NamespaceSelector != nil {
			if s := formatLabelSelector(peer.NamespaceSelector); s != "" {
				parts = append(parts, "ns("+s+")")
			} else {
				parts = append(parts, "ns(*)")
			}
		}
		if peer.IPBlock != nil {
			if len(peer.IPBlock.Except) > 0 {
				parts = append(parts, fmt.Sprintf("cidr(%s except %s)", peer.IPBlock.CIDR, strings.Join(peer.IPBlock.Except, ",")))
			} else {
				parts = append(parts, "cidr("+peer.IPBlock.CIDR+")")
			}
		}
		if len(parts) > 0 {
			out = append(out, strings.Join(parts, " & "))
		}
	}
	return out
}

func toNetworkPolicySummary(np *networkingv1.NetworkPolicy) NetworkPolicySummary {
	policyTypes := make([]string, 0, len(np.Spec.PolicyTypes))
	for _, pt := range np.Spec.PolicyTypes {
		policyTypes = append(policyTypes, string(pt))
	}
	podSel := formatLabelSelector(&np.Spec.PodSelector)
	if podSel == "" {
		podSel = "<all pods>"
	}
	return NetworkPolicySummary{
		Name:              np.Name,
		Namespace:         np.Namespace,
		PodSelector:       podSel,
		PolicyTypes:       policyTypes,
		IngressRulesCount: len(np.Spec.Ingress),
		EgressRulesCount:  len(np.Spec.Egress),
		Labels:            copyStringMap(np.Labels),
		CreatedAt:         np.CreationTimestamp.Time,
	}
}

func buildNetworkPolicyDetail(np *networkingv1.NetworkPolicy, rawYAML string) NetworkPolicyDetail {
	ingressRules := make([]NetworkPolicyRuleInfo, 0, len(np.Spec.Ingress))
	for _, r := range np.Spec.Ingress {
		ingressRules = append(ingressRules, NetworkPolicyRuleInfo{
			Ports: formatNetworkPolicyPorts(r.Ports),
			Peers: formatNetworkPolicyPeers(r.From),
		})
	}
	egressRules := make([]NetworkPolicyRuleInfo, 0, len(np.Spec.Egress))
	for _, r := range np.Spec.Egress {
		egressRules = append(egressRules, NetworkPolicyRuleInfo{
			Ports: formatNetworkPolicyPorts(r.Ports),
			Peers: formatNetworkPolicyPeers(r.To),
		})
	}
	return NetworkPolicyDetail{
		NetworkPolicySummary: toNetworkPolicySummary(np),
		IngressRules:         ingressRules,
		EgressRules:          egressRules,
		Annotations:          copyStringMap(np.Annotations),
		YAML:                 rawYAML,
	}
}

// ListNetworkPolicies 查询命名空间（或 _all）下的 NetworkPolicy 列表。
func ListNetworkPolicies(ctx context.Context, c kubernetes.Interface, ns string) ([]NetworkPolicySummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{}, c.NetworkingV1().NetworkPolicies, func(l *networkingv1.NetworkPolicyList) []networkingv1.NetworkPolicy {
		return l.Items
	}, toNetworkPolicySummary, sortCreatedNSName[NetworkPolicySummary])
}

// GetNetworkPolicy 获取单个 NetworkPolicy 详情与 YAML。
func GetNetworkPolicy(ctx context.Context, c kubernetes.Interface, ns, name string) (NetworkPolicyDetail, error) {
	return getTypedDetail[networkingv1.NetworkPolicy](ctx, ns, name, "networking.k8s.io/v1", "NetworkPolicy", true, true, c.NetworkingV1().NetworkPolicies(ns), func(np *networkingv1.NetworkPolicy, y string) (NetworkPolicyDetail, error) {
		return buildNetworkPolicyDetail(np, y), nil
	})
}

// ApplyNetworkPolicyYAML 严格校验并更新 NetworkPolicy YAML（支持可选 dryRun）。
func ApplyNetworkPolicyYAML(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, dryRun ...bool) (NetworkPolicyDetail, error) {
	return applyTypedYAMLWithDryRun[networkingv1.NetworkPolicy](ctx, ns, name, rawYAML, "NetworkPolicy", true, c.NetworkingV1().NetworkPolicies(ns), nil, nil,
		func() (NetworkPolicyDetail, error) { return GetNetworkPolicy(ctx, c, ns, name) },
		func(o *networkingv1.NetworkPolicy) (NetworkPolicyDetail, error) {
			y, _ := marshalCleanYAML(o, "networking.k8s.io/v1", "NetworkPolicy")
			return buildNetworkPolicyDetail(o, y), nil
		}, dryRun...)
}

// DeleteNetworkPolicy 删除指定 NetworkPolicy。
func DeleteNetworkPolicy(ctx context.Context, c kubernetes.Interface, ns, name string) error {
	return deleteNSObj(ctx, ns, name, c.NetworkingV1().NetworkPolicies(ns))
}

func toIngressClassSummary(ic *networkingv1.IngressClass) IngressClassSummary {
	var pKind, pName, pNS string
	if ic.Spec.Parameters != nil {
		pKind = ic.Spec.Parameters.Kind
		pName = ic.Spec.Parameters.Name
		if ic.Spec.Parameters.Namespace != nil {
			pNS = *ic.Spec.Parameters.Namespace
		}
	}
	return IngressClassSummary{
		Name:                ic.Name,
		Controller:          ic.Spec.Controller,
		IsDefault:           ic.Annotations[defaultIngressClassAnn] == "true",
		ParametersKind:      pKind,
		ParametersName:      pName,
		ParametersNamespace: pNS,
		Labels:              copyStringMap(ic.Labels),
		CreatedAt:           ic.CreationTimestamp.Time,
	}
}

func buildIngressClassDetail(ic *networkingv1.IngressClass, rawYAML string) IngressClassDetail {
	return IngressClassDetail{toIngressClassSummary(ic), copyStringMap(ic.Annotations), rawYAML}
}

// ListIngressClasses 查询集群级 IngressClass 列表。
func ListIngressClasses(ctx context.Context, c kubernetes.Interface) ([]IngressClassSummary, error) {
	list, err := c.NetworkingV1().IngressClasses().List(ctx, metav1.ListOptions{})
	return mapErr(list, err, func(l *networkingv1.IngressClassList) []IngressClassSummary {
		items := mapSlice(l.Items, toIngressClassSummary)
		slices.SortFunc(items, func(a, b IngressClassSummary) int {
			return cmp.Or(boolFirstCmp(a.IsDefault, b.IsDefault, true), cmp.Compare(a.Name, b.Name))
		})
		return items
	})
}

// GetIngressClass 获取单个 IngressClass 详情与 YAML。
func GetIngressClass(ctx context.Context, c kubernetes.Interface, name string) (IngressClassDetail, error) {
	return getTypedDetail[networkingv1.IngressClass](ctx, "", name, "networking.k8s.io/v1", "IngressClass", false, true, c.NetworkingV1().IngressClasses(), func(ic *networkingv1.IngressClass, y string) (IngressClassDetail, error) {
		return buildIngressClassDetail(ic, y), nil
	})
}

// ApplyIngressClassYAML 严格校验并更新 IngressClass YAML（支持可选 dryRun）。
func ApplyIngressClassYAML(ctx context.Context, c kubernetes.Interface, name, rawYAML string, dryRun ...bool) (IngressClassDetail, error) {
	return applyTypedYAMLWithDryRun[networkingv1.IngressClass](ctx, "", name, rawYAML, "IngressClass", false, c.NetworkingV1().IngressClasses(), nil, nil,
		func() (IngressClassDetail, error) { return GetIngressClass(ctx, c, name) },
		func(o *networkingv1.IngressClass) (IngressClassDetail, error) {
			y, _ := marshalCleanYAML(o, "networking.k8s.io/v1", "IngressClass")
			return buildIngressClassDetail(o, y), nil
		}, dryRun...)
}

// DeleteIngressClass 删除集群级 IngressClass。
func DeleteIngressClass(ctx context.Context, c kubernetes.Interface, name string) error {
	return c.NetworkingV1().IngressClasses().Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

func toEndpointSliceSummary(es *discoveryv1.EndpointSlice) EndpointSliceSummary {
	ports := make([]string, 0, len(es.Ports))
	for _, p := range es.Ports {
		proto := "TCP"
		if p.Protocol != nil {
			proto = string(*p.Protocol)
		}
		portNum := int32(0)
		if p.Port != nil {
			portNum = *p.Port
		}
		label := fmt.Sprintf("%s/%d", proto, portNum)
		if p.Name != nil && *p.Name != "" {
			label = fmt.Sprintf("%s(%s/%d)", *p.Name, proto, portNum)
		}
		ports = append(ports, label)
	}
	readyCount := 0
	for _, ep := range es.Endpoints {
		if derefOr(ep.Conditions.Ready, true) {
			readyCount++
		}
	}
	return EndpointSliceSummary{
		Name:           es.Name,
		Namespace:      es.Namespace,
		ServiceName:    es.Labels["kubernetes.io/service-name"],
		AddressType:    string(es.AddressType),
		Ports:          ports,
		EndpointsCount: len(es.Endpoints),
		ReadyCount:     readyCount,
		Labels:         copyStringMap(es.Labels),
		CreatedAt:      es.CreationTimestamp.Time,
	}
}

// ListEndpointSlices 只读查询命名空间（或 _all）下的 EndpointSlice 列表。
func ListEndpointSlices(ctx context.Context, c kubernetes.Interface, ns string) ([]EndpointSliceSummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{}, c.DiscoveryV1().EndpointSlices, func(l *discoveryv1.EndpointSliceList) []discoveryv1.EndpointSlice {
		return l.Items
	}, toEndpointSliceSummary, sortCreatedNSName[EndpointSliceSummary])
}

// GetEndpointSlice 只读获取单个 EndpointSlice 详情与 YAML。
func GetEndpointSlice(ctx context.Context, c kubernetes.Interface, ns, name string) (EndpointSliceDetail, error) {
	return getTypedDetail[discoveryv1.EndpointSlice](ctx, ns, name, "discovery.k8s.io/v1", "EndpointSlice", true, true, c.DiscoveryV1().EndpointSlices(ns), func(es *discoveryv1.EndpointSlice, y string) (EndpointSliceDetail, error) {
		eps := make([]EndpointSliceEndpointInfo, 0, len(es.Endpoints))
		for _, ep := range es.Endpoints {
			var targetKind, targetName string
			if ep.TargetRef != nil {
				targetKind, targetName = ep.TargetRef.Kind, ep.TargetRef.Name
			}
			eps = append(eps, EndpointSliceEndpointInfo{
				Addresses:   append([]string{}, ep.Addresses...),
				Ready:       derefOr(ep.Conditions.Ready, true),
				Serving:     derefOr(ep.Conditions.Serving, false),
				Terminating: derefOr(ep.Conditions.Terminating, false),
				NodeName:    derefOr(ep.NodeName, ""),
				Zone:        derefOr(ep.Zone, ""),
				TargetKind:  targetKind,
				TargetName:  targetName,
			})
		}
		return EndpointSliceDetail{toEndpointSliceSummary(es), eps, copyStringMap(es.Annotations), y}, nil
	})
}

// ---- R4.5: K8s Native RBAC (ServiceAccount, Role, ClusterRole, RoleBinding, ClusterRoleBinding) ----

func toServiceAccountSummary(sa *corev1.ServiceAccount) ServiceAccountSummary {
	ips := make([]string, 0, len(sa.ImagePullSecrets))
	for _, s := range sa.ImagePullSecrets {
		ips = append(ips, s.Name)
	}
	return ServiceAccountSummary{
		Name:             sa.Name,
		Namespace:        sa.Namespace,
		SecretsCount:     len(sa.Secrets),
		ImagePullSecrets: ips,
		AutomountToken:   sa.AutomountServiceAccountToken,
		Labels:           copyStringMap(sa.Labels),
		CreatedAt:        sa.CreationTimestamp.Time,
	}
}

func buildServiceAccountDetail(sa *corev1.ServiceAccount, rawYAML string) ServiceAccountDetail {
	secretNames := make([]string, 0, len(sa.Secrets))
	for _, s := range sa.Secrets {
		secretNames = append(secretNames, s.Name)
	}
	return ServiceAccountDetail{toServiceAccountSummary(sa), secretNames, copyStringMap(sa.Annotations), rawYAML}
}

// ListServiceAccounts 查询命名空间（或 _all）下的 ServiceAccount 列表。
func ListServiceAccounts(ctx context.Context, c kubernetes.Interface, ns string) ([]ServiceAccountSummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{}, c.CoreV1().ServiceAccounts, func(l *corev1.ServiceAccountList) []corev1.ServiceAccount {
		return l.Items
	}, toServiceAccountSummary, sortCreatedNSName[ServiceAccountSummary])
}

// GetServiceAccount 获取单个 ServiceAccount 详情与 YAML。
func GetServiceAccount(ctx context.Context, c kubernetes.Interface, ns, name string) (ServiceAccountDetail, error) {
	return getTypedDetail[corev1.ServiceAccount](ctx, ns, name, "v1", "ServiceAccount", true, true, c.CoreV1().ServiceAccounts(ns), func(sa *corev1.ServiceAccount, y string) (ServiceAccountDetail, error) {
		return buildServiceAccountDetail(sa, y), nil
	})
}

// ApplyServiceAccountYAML 严格校验并更新 ServiceAccount YAML（支持可选 dryRun）。
func ApplyServiceAccountYAML(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, dryRun ...bool) (ServiceAccountDetail, error) {
	return applyTypedYAMLWithDryRun[corev1.ServiceAccount](ctx, ns, name, rawYAML, "ServiceAccount", true, c.CoreV1().ServiceAccounts(ns), nil, nil,
		func() (ServiceAccountDetail, error) { return GetServiceAccount(ctx, c, ns, name) },
		func(o *corev1.ServiceAccount) (ServiceAccountDetail, error) {
			y, _ := marshalCleanYAML(o, "v1", "ServiceAccount")
			return buildServiceAccountDetail(o, y), nil
		}, dryRun...)
}

// DeleteServiceAccount 删除指定 ServiceAccount。
func DeleteServiceAccount(ctx context.Context, c kubernetes.Interface, ns, name string) error {
	return deleteNSObj(ctx, ns, name, c.CoreV1().ServiceAccounts(ns))
}

func mapPolicyRules(in []rbacv1.PolicyRule) []PolicyRuleSummary {
	out := make([]PolicyRuleSummary, 0, len(in))
	for _, r := range in {
		out = append(out, PolicyRuleSummary{
			APIGroups:       append([]string{}, r.APIGroups...),
			Resources:       append([]string{}, r.Resources...),
			ResourceNames:   append([]string{}, r.ResourceNames...),
			Verbs:           append([]string{}, r.Verbs...),
			NonResourceURLs: append([]string{}, r.NonResourceURLs...),
		})
	}
	return out
}

func toRoleSummary(r *rbacv1.Role) K8sRoleSummary {
	return K8sRoleSummary{r.Name, r.Namespace, len(r.Rules), copyStringMap(r.Labels), r.CreationTimestamp.Time}
}

func buildRoleDetail(r *rbacv1.Role, rawYAML string) K8sRoleDetail {
	return K8sRoleDetail{toRoleSummary(r), mapPolicyRules(r.Rules), nil, copyStringMap(r.Annotations), rawYAML}
}

// ListRoles 查询命名空间（或 _all）下的 Role 列表。
func ListRoles(ctx context.Context, c kubernetes.Interface, ns string) ([]K8sRoleSummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{}, c.RbacV1().Roles, func(l *rbacv1.RoleList) []rbacv1.Role { return l.Items }, toRoleSummary, sortCreatedNSName[K8sRoleSummary])
}

// GetRole 获取单个 Role 详情与 YAML。
func GetRole(ctx context.Context, c kubernetes.Interface, ns, name string) (K8sRoleDetail, error) {
	return getTypedDetail[rbacv1.Role](ctx, ns, name, "rbac.authorization.k8s.io/v1", "Role", true, true, c.RbacV1().Roles(ns), func(r *rbacv1.Role, y string) (K8sRoleDetail, error) {
		return buildRoleDetail(r, y), nil
	})
}

// ApplyRoleYAML 严格校验并更新 Role YAML（支持可选 dryRun）。
func ApplyRoleYAML(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, dryRun ...bool) (K8sRoleDetail, error) {
	return applyTypedYAMLWithDryRun[rbacv1.Role](ctx, ns, name, rawYAML, "Role", true, c.RbacV1().Roles(ns), nil, nil,
		func() (K8sRoleDetail, error) { return GetRole(ctx, c, ns, name) },
		func(o *rbacv1.Role) (K8sRoleDetail, error) {
			y, _ := marshalCleanYAML(o, "rbac.authorization.k8s.io/v1", "Role")
			return buildRoleDetail(o, y), nil
		}, dryRun...)
}

// DeleteRole 删除指定 Role。
func DeleteRole(ctx context.Context, c kubernetes.Interface, ns, name string) error {
	return deleteNSObj(ctx, ns, name, c.RbacV1().Roles(ns))
}

func toClusterRoleSummary(r *rbacv1.ClusterRole) K8sRoleSummary {
	return K8sRoleSummary{r.Name, "", len(r.Rules), copyStringMap(r.Labels), r.CreationTimestamp.Time}
}

func buildClusterRoleDetail(r *rbacv1.ClusterRole, rawYAML string) K8sRoleDetail {
	var agg []string
	if r.AggregationRule != nil {
		for i := range r.AggregationRule.ClusterRoleSelectors {
			if s := formatLabelSelector(&r.AggregationRule.ClusterRoleSelectors[i]); s != "" {
				agg = append(agg, s)
			}
		}
	}
	return K8sRoleDetail{toClusterRoleSummary(r), mapPolicyRules(r.Rules), agg, copyStringMap(r.Annotations), rawYAML}
}

// ListClusterRoles 查询集群级 ClusterRole 列表。
func ListClusterRoles(ctx context.Context, c kubernetes.Interface) ([]K8sRoleSummary, error) {
	list, err := c.RbacV1().ClusterRoles().List(ctx, metav1.ListOptions{})
	return mapErr(list, err, func(l *rbacv1.ClusterRoleList) []K8sRoleSummary {
		items := mapSlice(l.Items, toClusterRoleSummary)
		slices.SortFunc(items, func(a, b K8sRoleSummary) int { return cmp.Compare(a.Name, b.Name) })
		return items
	})
}

// GetClusterRole 获取单个 ClusterRole 详情与 YAML。
func GetClusterRole(ctx context.Context, c kubernetes.Interface, name string) (K8sRoleDetail, error) {
	return getTypedDetail[rbacv1.ClusterRole](ctx, "", name, "rbac.authorization.k8s.io/v1", "ClusterRole", false, true, c.RbacV1().ClusterRoles(), func(r *rbacv1.ClusterRole, y string) (K8sRoleDetail, error) {
		return buildClusterRoleDetail(r, y), nil
	})
}

// ApplyClusterRoleYAML 严格校验并更新 ClusterRole YAML（支持可选 dryRun）。
func ApplyClusterRoleYAML(ctx context.Context, c kubernetes.Interface, name, rawYAML string, dryRun ...bool) (K8sRoleDetail, error) {
	return applyTypedYAMLWithDryRun[rbacv1.ClusterRole](ctx, "", name, rawYAML, "ClusterRole", false, c.RbacV1().ClusterRoles(), nil, nil,
		func() (K8sRoleDetail, error) { return GetClusterRole(ctx, c, name) },
		func(o *rbacv1.ClusterRole) (K8sRoleDetail, error) {
			y, _ := marshalCleanYAML(o, "rbac.authorization.k8s.io/v1", "ClusterRole")
			return buildClusterRoleDetail(o, y), nil
		}, dryRun...)
}

// DeleteClusterRole 删除集群级 ClusterRole。
func DeleteClusterRole(ctx context.Context, c kubernetes.Interface, name string) error {
	return c.RbacV1().ClusterRoles().Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

func mapRBACSubjects(in []rbacv1.Subject) []RBACSubjectSummary {
	out := make([]RBACSubjectSummary, 0, len(in))
	for _, s := range in {
		out = append(out, RBACSubjectSummary{s.Kind, s.Name, s.Namespace, s.APIGroup})
	}
	return out
}

func toRoleBindingSummary(rb *rbacv1.RoleBinding) K8sRoleBindingSummary {
	return K8sRoleBindingSummary{
		Name:          rb.Name,
		Namespace:     rb.Namespace,
		RoleRefKind:   rb.RoleRef.Kind,
		RoleRefName:   rb.RoleRef.Name,
		SubjectsCount: len(rb.Subjects),
		Subjects:      mapRBACSubjects(rb.Subjects),
		Labels:        copyStringMap(rb.Labels),
		CreatedAt:     rb.CreationTimestamp.Time,
	}
}

func buildRoleBindingDetail(rb *rbacv1.RoleBinding, rawYAML string) K8sRoleBindingDetail {
	return K8sRoleBindingDetail{toRoleBindingSummary(rb), copyStringMap(rb.Annotations), rawYAML}
}

// ListRoleBindings 查询命名空间（或 _all）下的 RoleBinding 列表。
func ListRoleBindings(ctx context.Context, c kubernetes.Interface, ns string) ([]K8sRoleBindingSummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{}, c.RbacV1().RoleBindings, func(l *rbacv1.RoleBindingList) []rbacv1.RoleBinding {
		return l.Items
	}, toRoleBindingSummary, sortCreatedNSName[K8sRoleBindingSummary])
}

// GetRoleBinding 获取单个 RoleBinding 详情与 YAML。
func GetRoleBinding(ctx context.Context, c kubernetes.Interface, ns, name string) (K8sRoleBindingDetail, error) {
	return getTypedDetail[rbacv1.RoleBinding](ctx, ns, name, "rbac.authorization.k8s.io/v1", "RoleBinding", true, true, c.RbacV1().RoleBindings(ns), func(rb *rbacv1.RoleBinding, y string) (K8sRoleBindingDetail, error) {
		return buildRoleBindingDetail(rb, y), nil
	})
}

// ApplyRoleBindingYAML 严格校验并更新 RoleBinding YAML（支持可选 dryRun）。
func ApplyRoleBindingYAML(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, dryRun ...bool) (K8sRoleBindingDetail, error) {
	return applyTypedYAMLWithDryRun[rbacv1.RoleBinding](ctx, ns, name, rawYAML, "RoleBinding", true, c.RbacV1().RoleBindings(ns), nil, nil,
		func() (K8sRoleBindingDetail, error) { return GetRoleBinding(ctx, c, ns, name) },
		func(o *rbacv1.RoleBinding) (K8sRoleBindingDetail, error) {
			y, _ := marshalCleanYAML(o, "rbac.authorization.k8s.io/v1", "RoleBinding")
			return buildRoleBindingDetail(o, y), nil
		}, dryRun...)
}

// DeleteRoleBinding 删除指定 RoleBinding。
func DeleteRoleBinding(ctx context.Context, c kubernetes.Interface, ns, name string) error {
	return deleteNSObj(ctx, ns, name, c.RbacV1().RoleBindings(ns))
}

func toClusterRoleBindingSummary(crb *rbacv1.ClusterRoleBinding) K8sRoleBindingSummary {
	return K8sRoleBindingSummary{
		Name:          crb.Name,
		RoleRefKind:   crb.RoleRef.Kind,
		RoleRefName:   crb.RoleRef.Name,
		SubjectsCount: len(crb.Subjects),
		Subjects:      mapRBACSubjects(crb.Subjects),
		Labels:        copyStringMap(crb.Labels),
		CreatedAt:     crb.CreationTimestamp.Time,
	}
}

func buildClusterRoleBindingDetail(crb *rbacv1.ClusterRoleBinding, rawYAML string) K8sRoleBindingDetail {
	return K8sRoleBindingDetail{toClusterRoleBindingSummary(crb), copyStringMap(crb.Annotations), rawYAML}
}

// ListClusterRoleBindings 查询集群级 ClusterRoleBinding 列表。
func ListClusterRoleBindings(ctx context.Context, c kubernetes.Interface) ([]K8sRoleBindingSummary, error) {
	list, err := c.RbacV1().ClusterRoleBindings().List(ctx, metav1.ListOptions{})
	return mapErr(list, err, func(l *rbacv1.ClusterRoleBindingList) []K8sRoleBindingSummary {
		items := mapSlice(l.Items, toClusterRoleBindingSummary)
		slices.SortFunc(items, func(a, b K8sRoleBindingSummary) int { return cmp.Compare(a.Name, b.Name) })
		return items
	})
}

// GetClusterRoleBinding 获取单个 ClusterRoleBinding 详情与 YAML。
func GetClusterRoleBinding(ctx context.Context, c kubernetes.Interface, name string) (K8sRoleBindingDetail, error) {
	return getTypedDetail[rbacv1.ClusterRoleBinding](ctx, "", name, "rbac.authorization.k8s.io/v1", "ClusterRoleBinding", false, true, c.RbacV1().ClusterRoleBindings(), func(crb *rbacv1.ClusterRoleBinding, y string) (K8sRoleBindingDetail, error) {
		return buildClusterRoleBindingDetail(crb, y), nil
	})
}

// ApplyClusterRoleBindingYAML 严格校验并更新 ClusterRoleBinding YAML（支持可选 dryRun）。
func ApplyClusterRoleBindingYAML(ctx context.Context, c kubernetes.Interface, name, rawYAML string, dryRun ...bool) (K8sRoleBindingDetail, error) {
	return applyTypedYAMLWithDryRun[rbacv1.ClusterRoleBinding](ctx, "", name, rawYAML, "ClusterRoleBinding", false, c.RbacV1().ClusterRoleBindings(), nil, nil,
		func() (K8sRoleBindingDetail, error) { return GetClusterRoleBinding(ctx, c, name) },
		func(o *rbacv1.ClusterRoleBinding) (K8sRoleBindingDetail, error) {
			y, _ := marshalCleanYAML(o, "rbac.authorization.k8s.io/v1", "ClusterRoleBinding")
			return buildClusterRoleBindingDetail(o, y), nil
		}, dryRun...)
}

// DeleteClusterRoleBinding 删除集群级 ClusterRoleBinding。
func DeleteClusterRoleBinding(ctx context.Context, c kubernetes.Interface, name string) error {
	return c.RbacV1().ClusterRoleBindings().Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

// ---- R4.6: ReplicaSet, ResourceQuota, LimitRange, PriorityClass, RuntimeClass, Lease, Webhooks ----

func toReplicaSetSummary(rs *appsv1.ReplicaSet) ReplicaSetSummary {
	var ownerKind, ownerName string
	for _, ref := range rs.OwnerReferences {
		if ownerName == "" || ptrTrue(ref.Controller) {
			ownerKind, ownerName = ref.Kind, ref.Name
			if ptrTrue(ref.Controller) {
				break
			}
		}
	}
	return ReplicaSetSummary{
		Name:              rs.Name,
		Namespace:         rs.Namespace,
		DesiredReplicas:   derefOr(rs.Spec.Replicas, 1),
		ReadyReplicas:     rs.Status.ReadyReplicas,
		AvailableReplicas: rs.Status.AvailableReplicas,
		OwnerKind:         ownerKind,
		OwnerName:         ownerName,
		Revision:          rs.Annotations[deploymentRevisionAnnotation],
		Images:            extractImages(rs.Spec.Template.Spec.Containers),
		Selector:          formatLabelSelector(rs.Spec.Selector),
		Labels:            copyStringMap(rs.Labels),
		CreatedAt:         rs.CreationTimestamp.Time,
	}
}

func buildReplicaSetDetail(rs *appsv1.ReplicaSet, rawYAML string) ReplicaSetDetail {
	return ReplicaSetDetail{toReplicaSetSummary(rs), copyStringMap(rs.Annotations), rawYAML}
}

// ListReplicaSets 查询命名空间（或 _all）下的 ReplicaSet 列表。
func ListReplicaSets(ctx context.Context, c kubernetes.Interface, ns string) ([]ReplicaSetSummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{}, c.AppsV1().ReplicaSets, func(l *appsv1.ReplicaSetList) []appsv1.ReplicaSet {
		return l.Items
	}, toReplicaSetSummary, sortCreatedNSName[ReplicaSetSummary])
}

// GetReplicaSet 获取单个 ReplicaSet 详情与 YAML。
func GetReplicaSet(ctx context.Context, c kubernetes.Interface, ns, name string) (ReplicaSetDetail, error) {
	return getTypedDetail[appsv1.ReplicaSet](ctx, ns, name, "apps/v1", "ReplicaSet", true, true, c.AppsV1().ReplicaSets(ns), func(rs *appsv1.ReplicaSet, y string) (ReplicaSetDetail, error) {
		return buildReplicaSetDetail(rs, y), nil
	})
}

// ApplyReplicaSetYAML 严格校验并更新 ReplicaSet YAML（支持可选 dryRun）。
func ApplyReplicaSetYAML(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, dryRun ...bool) (ReplicaSetDetail, error) {
	return applyTypedYAMLWithDryRun[appsv1.ReplicaSet](ctx, ns, name, rawYAML, "ReplicaSet", true, c.AppsV1().ReplicaSets(ns), nil, nil,
		func() (ReplicaSetDetail, error) { return GetReplicaSet(ctx, c, ns, name) },
		func(o *appsv1.ReplicaSet) (ReplicaSetDetail, error) {
			y, _ := marshalCleanYAML(o, "apps/v1", "ReplicaSet")
			return buildReplicaSetDetail(o, y), nil
		}, dryRun...)
}

// DeleteReplicaSet 删除指定 ReplicaSet。
func DeleteReplicaSet(ctx context.Context, c kubernetes.Interface, ns, name string) error {
	return deleteNSObj(ctx, ns, name, c.AppsV1().ReplicaSets(ns))
}

func toResourceQuotaSummary(rq *corev1.ResourceQuota) ResourceQuotaSummary {
	hardMap := cond(len(rq.Status.Hard) > 0, rq.Status.Hard, rq.Spec.Hard)
	keys := make([]string, 0, len(hardMap))
	for k := range hardMap {
		keys = append(keys, string(k))
	}
	slices.Sort(keys)
	entries := make([]ResourceQuotaItemEntry, 0, len(keys))
	for _, k := range keys {
		rk := corev1.ResourceName(k)
		hardVal := hardMap[rk]
		usedVal := rq.Status.Used[rk]
		entries = append(entries, ResourceQuotaItemEntry{
			Resource: k,
			Hard:     hardVal.String(),
			Used:     usedVal.String(),
		})
	}
	scopes := make([]string, 0, len(rq.Spec.Scopes))
	for _, s := range rq.Spec.Scopes {
		scopes = append(scopes, string(s))
	}
	return ResourceQuotaSummary{
		Name:       rq.Name,
		Namespace:  rq.Namespace,
		Scopes:     scopes,
		ItemsCount: len(entries),
		Entries:    entries,
		Labels:     copyStringMap(rq.Labels),
		CreatedAt:  rq.CreationTimestamp.Time,
	}
}

func buildResourceQuotaDetail(rq *corev1.ResourceQuota, rawYAML string) ResourceQuotaDetail {
	return ResourceQuotaDetail{toResourceQuotaSummary(rq), copyStringMap(rq.Annotations), rawYAML}
}

// ListResourceQuotas 查询命名空间（或 _all）下的 ResourceQuota 列表。
func ListResourceQuotas(ctx context.Context, c kubernetes.Interface, ns string) ([]ResourceQuotaSummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{}, c.CoreV1().ResourceQuotas, func(l *corev1.ResourceQuotaList) []corev1.ResourceQuota {
		return l.Items
	}, toResourceQuotaSummary, sortCreatedNSName[ResourceQuotaSummary])
}

// GetResourceQuota 获取单个 ResourceQuota 详情与 YAML。
func GetResourceQuota(ctx context.Context, c kubernetes.Interface, ns, name string) (ResourceQuotaDetail, error) {
	return getTypedDetail[corev1.ResourceQuota](ctx, ns, name, "v1", "ResourceQuota", true, true, c.CoreV1().ResourceQuotas(ns), func(rq *corev1.ResourceQuota, y string) (ResourceQuotaDetail, error) {
		return buildResourceQuotaDetail(rq, y), nil
	})
}

// ApplyResourceQuotaYAML 严格校验并更新 ResourceQuota YAML（支持可选 dryRun）。
func ApplyResourceQuotaYAML(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, dryRun ...bool) (ResourceQuotaDetail, error) {
	return applyTypedYAMLWithDryRun[corev1.ResourceQuota](ctx, ns, name, rawYAML, "ResourceQuota", true, c.CoreV1().ResourceQuotas(ns), nil, nil,
		func() (ResourceQuotaDetail, error) { return GetResourceQuota(ctx, c, ns, name) },
		func(o *corev1.ResourceQuota) (ResourceQuotaDetail, error) {
			y, _ := marshalCleanYAML(o, "v1", "ResourceQuota")
			return buildResourceQuotaDetail(o, y), nil
		}, dryRun...)
}

// DeleteResourceQuota 删除指定 ResourceQuota。
func DeleteResourceQuota(ctx context.Context, c kubernetes.Interface, ns, name string) error {
	return deleteNSObj(ctx, ns, name, c.CoreV1().ResourceQuotas(ns))
}

func resourceListStrings(rl corev1.ResourceList) map[string]string {
	if len(rl) == 0 {
		return nil
	}
	out := make(map[string]string, len(rl))
	for k, v := range rl {
		out[string(k)] = v.String()
	}
	return out
}

func toLimitRangeSummary(lr *corev1.LimitRange) LimitRangeSummary {
	items := make([]LimitRangeItemEntry, 0, len(lr.Spec.Limits))
	for _, l := range lr.Spec.Limits {
		items = append(items, LimitRangeItemEntry{
			Type:                 string(l.Type),
			Default:              resourceListStrings(l.Default),
			DefaultRequest:       resourceListStrings(l.DefaultRequest),
			Min:                  resourceListStrings(l.Min),
			Max:                  resourceListStrings(l.Max),
			MaxLimitRequestRatio: resourceListStrings(l.MaxLimitRequestRatio),
		})
	}
	return LimitRangeSummary{
		Name:        lr.Name,
		Namespace:   lr.Namespace,
		LimitsCount: len(items),
		Items:       items,
		Labels:      copyStringMap(lr.Labels),
		CreatedAt:   lr.CreationTimestamp.Time,
	}
}

func buildLimitRangeDetail(lr *corev1.LimitRange, rawYAML string) LimitRangeDetail {
	return LimitRangeDetail{toLimitRangeSummary(lr), copyStringMap(lr.Annotations), rawYAML}
}

// ListLimitRanges 查询命名空间（或 _all）下的 LimitRange 列表。
func ListLimitRanges(ctx context.Context, c kubernetes.Interface, ns string) ([]LimitRangeSummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{}, c.CoreV1().LimitRanges, func(l *corev1.LimitRangeList) []corev1.LimitRange {
		return l.Items
	}, toLimitRangeSummary, sortCreatedNSName[LimitRangeSummary])
}

// GetLimitRange 获取单个 LimitRange 详情与 YAML。
func GetLimitRange(ctx context.Context, c kubernetes.Interface, ns, name string) (LimitRangeDetail, error) {
	return getTypedDetail[corev1.LimitRange](ctx, ns, name, "v1", "LimitRange", true, true, c.CoreV1().LimitRanges(ns), func(lr *corev1.LimitRange, y string) (LimitRangeDetail, error) {
		return buildLimitRangeDetail(lr, y), nil
	})
}

// ApplyLimitRangeYAML 严格校验并更新 LimitRange YAML（支持可选 dryRun）。
func ApplyLimitRangeYAML(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, dryRun ...bool) (LimitRangeDetail, error) {
	return applyTypedYAMLWithDryRun[corev1.LimitRange](ctx, ns, name, rawYAML, "LimitRange", true, c.CoreV1().LimitRanges(ns), nil, nil,
		func() (LimitRangeDetail, error) { return GetLimitRange(ctx, c, ns, name) },
		func(o *corev1.LimitRange) (LimitRangeDetail, error) {
			y, _ := marshalCleanYAML(o, "v1", "LimitRange")
			return buildLimitRangeDetail(o, y), nil
		}, dryRun...)
}

// DeleteLimitRange 删除指定 LimitRange。
func DeleteLimitRange(ctx context.Context, c kubernetes.Interface, ns, name string) error {
	return deleteNSObj(ctx, ns, name, c.CoreV1().LimitRanges(ns))
}

func toPriorityClassSummary(pc *schedulingv1.PriorityClass) PriorityClassSummary {
	policy := ""
	if pc.PreemptionPolicy != nil {
		policy = string(*pc.PreemptionPolicy)
	}
	return PriorityClassSummary{
		Name:             pc.Name,
		Value:            pc.Value,
		GlobalDefault:    pc.GlobalDefault,
		PreemptionPolicy: policy,
		Description:      pc.Description,
		Labels:           copyStringMap(pc.Labels),
		CreatedAt:        pc.CreationTimestamp.Time,
	}
}

func buildPriorityClassDetail(pc *schedulingv1.PriorityClass, rawYAML string) PriorityClassDetail {
	return PriorityClassDetail{toPriorityClassSummary(pc), copyStringMap(pc.Annotations), rawYAML}
}

// ListPriorityClasses 查询集群级 PriorityClass 列表。
func ListPriorityClasses(ctx context.Context, c kubernetes.Interface) ([]PriorityClassSummary, error) {
	list, err := c.SchedulingV1().PriorityClasses().List(ctx, metav1.ListOptions{})
	return mapErr(list, err, func(l *schedulingv1.PriorityClassList) []PriorityClassSummary {
		items := mapSlice(l.Items, toPriorityClassSummary)
		slices.SortFunc(items, func(a, b PriorityClassSummary) int {
			return cmp.Or(cmp.Compare(b.Value, a.Value), cmp.Compare(a.Name, b.Name))
		})
		return items
	})
}

// GetPriorityClass 获取单个 PriorityClass 详情与 YAML。
func GetPriorityClass(ctx context.Context, c kubernetes.Interface, name string) (PriorityClassDetail, error) {
	return getTypedDetail[schedulingv1.PriorityClass](ctx, "", name, "scheduling.k8s.io/v1", "PriorityClass", false, true, c.SchedulingV1().PriorityClasses(), func(pc *schedulingv1.PriorityClass, y string) (PriorityClassDetail, error) {
		return buildPriorityClassDetail(pc, y), nil
	})
}

// ApplyPriorityClassYAML 严格校验并更新 PriorityClass YAML（支持可选 dryRun）。
func ApplyPriorityClassYAML(ctx context.Context, c kubernetes.Interface, name, rawYAML string, dryRun ...bool) (PriorityClassDetail, error) {
	return applyTypedYAMLWithDryRun[schedulingv1.PriorityClass](ctx, "", name, rawYAML, "PriorityClass", false, c.SchedulingV1().PriorityClasses(), nil, nil,
		func() (PriorityClassDetail, error) { return GetPriorityClass(ctx, c, name) },
		func(o *schedulingv1.PriorityClass) (PriorityClassDetail, error) {
			y, _ := marshalCleanYAML(o, "scheduling.k8s.io/v1", "PriorityClass")
			return buildPriorityClassDetail(o, y), nil
		}, dryRun...)
}

// DeletePriorityClass 删除集群级 PriorityClass。
func DeletePriorityClass(ctx context.Context, c kubernetes.Interface, name string) error {
	return c.SchedulingV1().PriorityClasses().Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

func toRuntimeClassSummary(rc *nodev1.RuntimeClass) RuntimeClassSummary {
	var ohCPU, ohMem string
	if rc.Overhead != nil && len(rc.Overhead.PodFixed) > 0 {
		ohCPU = quantityString(rc.Overhead.PodFixed, corev1.ResourceCPU)
		ohMem = quantityString(rc.Overhead.PodFixed, corev1.ResourceMemory)
	}
	var nodeSel map[string]string
	if rc.Scheduling != nil {
		nodeSel = copyStringMap(rc.Scheduling.NodeSelector)
	}
	return RuntimeClassSummary{
		Name:           rc.Name,
		Handler:        rc.Handler,
		OverheadCPU:    ohCPU,
		OverheadMemory: ohMem,
		NodeSelector:   nodeSel,
		Labels:         copyStringMap(rc.Labels),
		CreatedAt:      rc.CreationTimestamp.Time,
	}
}

func buildRuntimeClassDetail(rc *nodev1.RuntimeClass, rawYAML string) RuntimeClassDetail {
	var tolerations []RuntimeClassToleration
	if rc.Scheduling != nil {
		for _, t := range rc.Scheduling.Tolerations {
			tolerations = append(tolerations, RuntimeClassToleration{
				Key:               t.Key,
				Operator:          string(t.Operator),
				Value:             t.Value,
				Effect:            string(t.Effect),
				TolerationSeconds: t.TolerationSeconds,
			})
		}
	}
	return RuntimeClassDetail{toRuntimeClassSummary(rc), tolerations, copyStringMap(rc.Annotations), rawYAML}
}

// ListRuntimeClasses 查询集群级 RuntimeClass 列表。
func ListRuntimeClasses(ctx context.Context, c kubernetes.Interface) ([]RuntimeClassSummary, error) {
	list, err := c.NodeV1().RuntimeClasses().List(ctx, metav1.ListOptions{})
	return mapErr(list, err, func(l *nodev1.RuntimeClassList) []RuntimeClassSummary {
		items := mapSlice(l.Items, toRuntimeClassSummary)
		slices.SortFunc(items, func(a, b RuntimeClassSummary) int { return cmp.Compare(a.Name, b.Name) })
		return items
	})
}

// GetRuntimeClass 获取单个 RuntimeClass 详情与 YAML。
func GetRuntimeClass(ctx context.Context, c kubernetes.Interface, name string) (RuntimeClassDetail, error) {
	return getTypedDetail[nodev1.RuntimeClass](ctx, "", name, "node.k8s.io/v1", "RuntimeClass", false, true, c.NodeV1().RuntimeClasses(), func(rc *nodev1.RuntimeClass, y string) (RuntimeClassDetail, error) {
		return buildRuntimeClassDetail(rc, y), nil
	})
}

// ApplyRuntimeClassYAML 严格校验并更新 RuntimeClass YAML（支持可选 dryRun）。
func ApplyRuntimeClassYAML(ctx context.Context, c kubernetes.Interface, name, rawYAML string, dryRun ...bool) (RuntimeClassDetail, error) {
	return applyTypedYAMLWithDryRun[nodev1.RuntimeClass](ctx, "", name, rawYAML, "RuntimeClass", false, c.NodeV1().RuntimeClasses(), nil, nil,
		func() (RuntimeClassDetail, error) { return GetRuntimeClass(ctx, c, name) },
		func(o *nodev1.RuntimeClass) (RuntimeClassDetail, error) {
			y, _ := marshalCleanYAML(o, "node.k8s.io/v1", "RuntimeClass")
			return buildRuntimeClassDetail(o, y), nil
		}, dryRun...)
}

// DeleteRuntimeClass 删除集群级 RuntimeClass。
func DeleteRuntimeClass(ctx context.Context, c kubernetes.Interface, name string) error {
	return c.NodeV1().RuntimeClasses().Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

func microTimePtr(t *metav1.MicroTime) *time.Time {
	if t == nil {
		return nil
	}
	v := t.Time
	return &v
}

func toLeaseSummary(l *coordinationv1.Lease) LeaseSummary {
	return LeaseSummary{
		Name:                 l.Name,
		Namespace:            l.Namespace,
		HolderIdentity:       derefOr(l.Spec.HolderIdentity, ""),
		LeaseDurationSeconds: l.Spec.LeaseDurationSeconds,
		AcquireTime:          microTimePtr(l.Spec.AcquireTime),
		RenewTime:            microTimePtr(l.Spec.RenewTime),
		LeaseTransitions:     l.Spec.LeaseTransitions,
		Labels:               copyStringMap(l.Labels),
		CreatedAt:            l.CreationTimestamp.Time,
	}
}

// ListLeases 只读查询命名空间（或 _all）下的 Lease 列表。
func ListLeases(ctx context.Context, c kubernetes.Interface, ns string) ([]LeaseSummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{}, c.CoordinationV1().Leases, func(l *coordinationv1.LeaseList) []coordinationv1.Lease {
		return l.Items
	}, toLeaseSummary, sortCreatedNSName[LeaseSummary])
}

// GetLease 只读获取单个 Lease 详情与 YAML。
func GetLease(ctx context.Context, c kubernetes.Interface, ns, name string) (LeaseDetail, error) {
	return getTypedDetail[coordinationv1.Lease](ctx, ns, name, "coordination.k8s.io/v1", "Lease", true, true, c.CoordinationV1().Leases(ns), func(l *coordinationv1.Lease, y string) (LeaseDetail, error) {
		return LeaseDetail{toLeaseSummary(l), copyStringMap(l.Annotations), y}, nil
	})
}

// DeleteLease 删除指定 Lease。
func DeleteLease(ctx context.Context, c kubernetes.Interface, ns, name string) error {
	return deleteNSObj(ctx, ns, name, c.CoordinationV1().Leases(ns))
}

func formatWebhookClientConfig(cfg admissionregistrationv1.WebhookClientConfig) string {
	if cfg.Service != nil {
		port := int32(443)
		if cfg.Service.Port != nil {
			port = *cfg.Service.Port
		}
		path := derefOr(cfg.Service.Path, "")
		return fmt.Sprintf("service://%s/%s:%d%s", cfg.Service.Namespace, cfg.Service.Name, port, path)
	}
	if cfg.URL != nil {
		return *cfg.URL
	}
	return ""
}

func formatWebhookRules(rules []admissionregistrationv1.RuleWithOperations) []string {
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		ops := make([]string, 0, len(r.Operations))
		for _, op := range r.Operations {
			ops = append(ops, string(op))
		}
		groups := cond(len(r.APIGroups) > 0, strings.Join(r.APIGroups, ","), "*")
		res := cond(len(r.Resources) > 0, strings.Join(r.Resources, ","), "*")
		out = append(out, fmt.Sprintf("[%s] %s/%s", strings.Join(ops, ","), groups, res))
	}
	return out
}

func toMutatingWebhookSummary(wh *admissionregistrationv1.MutatingWebhookConfiguration) WebhookConfigurationSummary {
	entries := make([]WebhookSummaryEntry, 0, len(wh.Webhooks))
	for _, w := range wh.Webhooks {
		fp, se := "", ""
		if w.FailurePolicy != nil {
			fp = string(*w.FailurePolicy)
		}
		if w.SideEffects != nil {
			se = string(*w.SideEffects)
		}
		entries = append(entries, WebhookSummaryEntry{
			Name:                    w.Name,
			ClientConfig:            formatWebhookClientConfig(w.ClientConfig),
			FailurePolicy:           fp,
			SideEffects:             se,
			AdmissionReviewVersions: append([]string{}, w.AdmissionReviewVersions...),
			TimeoutSeconds:          w.TimeoutSeconds,
			RulesCount:              len(w.Rules),
			Rules:                   formatWebhookRules(w.Rules),
		})
	}
	return WebhookConfigurationSummary{wh.Name, "MutatingWebhookConfiguration", len(entries), entries, copyStringMap(wh.Labels), wh.CreationTimestamp.Time}
}

func toValidatingWebhookSummary(wh *admissionregistrationv1.ValidatingWebhookConfiguration) WebhookConfigurationSummary {
	entries := make([]WebhookSummaryEntry, 0, len(wh.Webhooks))
	for _, w := range wh.Webhooks {
		fp, se := "", ""
		if w.FailurePolicy != nil {
			fp = string(*w.FailurePolicy)
		}
		if w.SideEffects != nil {
			se = string(*w.SideEffects)
		}
		entries = append(entries, WebhookSummaryEntry{
			Name:                    w.Name,
			ClientConfig:            formatWebhookClientConfig(w.ClientConfig),
			FailurePolicy:           fp,
			SideEffects:             se,
			AdmissionReviewVersions: append([]string{}, w.AdmissionReviewVersions...),
			TimeoutSeconds:          w.TimeoutSeconds,
			RulesCount:              len(w.Rules),
			Rules:                   formatWebhookRules(w.Rules),
		})
	}
	return WebhookConfigurationSummary{wh.Name, "ValidatingWebhookConfiguration", len(entries), entries, copyStringMap(wh.Labels), wh.CreationTimestamp.Time}
}

// ListMutatingWebhooks 查询集群级 MutatingWebhookConfiguration 列表。
func ListMutatingWebhooks(ctx context.Context, c kubernetes.Interface) ([]WebhookConfigurationSummary, error) {
	list, err := c.AdmissionregistrationV1().MutatingWebhookConfigurations().List(ctx, metav1.ListOptions{})
	return mapErr(list, err, func(l *admissionregistrationv1.MutatingWebhookConfigurationList) []WebhookConfigurationSummary {
		items := mapSlice(l.Items, toMutatingWebhookSummary)
		slices.SortFunc(items, func(a, b WebhookConfigurationSummary) int { return cmp.Compare(a.Name, b.Name) })
		return items
	})
}

// GetMutatingWebhook 获取单个 MutatingWebhookConfiguration 详情与 YAML。
func GetMutatingWebhook(ctx context.Context, c kubernetes.Interface, name string) (WebhookConfigurationDetail, error) {
	return getTypedDetail[admissionregistrationv1.MutatingWebhookConfiguration](ctx, "", name, "admissionregistration.k8s.io/v1", "MutatingWebhookConfiguration", false, true, c.AdmissionregistrationV1().MutatingWebhookConfigurations(), func(wh *admissionregistrationv1.MutatingWebhookConfiguration, y string) (WebhookConfigurationDetail, error) {
		return WebhookConfigurationDetail{toMutatingWebhookSummary(wh), copyStringMap(wh.Annotations), y}, nil
	})
}

// ApplyMutatingWebhookYAML 严格校验并更新 MutatingWebhookConfiguration YAML（支持可选 dryRun）。
func ApplyMutatingWebhookYAML(ctx context.Context, c kubernetes.Interface, name, rawYAML string, dryRun ...bool) (WebhookConfigurationDetail, error) {
	return applyTypedYAMLWithDryRun[admissionregistrationv1.MutatingWebhookConfiguration](ctx, "", name, rawYAML, "MutatingWebhookConfiguration", false, c.AdmissionregistrationV1().MutatingWebhookConfigurations(), nil, nil,
		func() (WebhookConfigurationDetail, error) { return GetMutatingWebhook(ctx, c, name) },
		func(o *admissionregistrationv1.MutatingWebhookConfiguration) (WebhookConfigurationDetail, error) {
			y, _ := marshalCleanYAML(o, "admissionregistration.k8s.io/v1", "MutatingWebhookConfiguration")
			return WebhookConfigurationDetail{toMutatingWebhookSummary(o), copyStringMap(o.Annotations), y}, nil
		}, dryRun...)
}

// DeleteMutatingWebhook 删除集群级 MutatingWebhookConfiguration。
func DeleteMutatingWebhook(ctx context.Context, c kubernetes.Interface, name string) error {
	return c.AdmissionregistrationV1().MutatingWebhookConfigurations().Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

// ListValidatingWebhooks 查询集群级 ValidatingWebhookConfiguration 列表。
func ListValidatingWebhooks(ctx context.Context, c kubernetes.Interface) ([]WebhookConfigurationSummary, error) {
	list, err := c.AdmissionregistrationV1().ValidatingWebhookConfigurations().List(ctx, metav1.ListOptions{})
	return mapErr(list, err, func(l *admissionregistrationv1.ValidatingWebhookConfigurationList) []WebhookConfigurationSummary {
		items := mapSlice(l.Items, toValidatingWebhookSummary)
		slices.SortFunc(items, func(a, b WebhookConfigurationSummary) int { return cmp.Compare(a.Name, b.Name) })
		return items
	})
}

// GetValidatingWebhook 获取单个 ValidatingWebhookConfiguration 详情与 YAML。
func GetValidatingWebhook(ctx context.Context, c kubernetes.Interface, name string) (WebhookConfigurationDetail, error) {
	return getTypedDetail[admissionregistrationv1.ValidatingWebhookConfiguration](ctx, "", name, "admissionregistration.k8s.io/v1", "ValidatingWebhookConfiguration", false, true, c.AdmissionregistrationV1().ValidatingWebhookConfigurations(), func(wh *admissionregistrationv1.ValidatingWebhookConfiguration, y string) (WebhookConfigurationDetail, error) {
		return WebhookConfigurationDetail{toValidatingWebhookSummary(wh), copyStringMap(wh.Annotations), y}, nil
	})
}

// ApplyValidatingWebhookYAML 严格校验并更新 ValidatingWebhookConfiguration YAML（支持可选 dryRun）。
func ApplyValidatingWebhookYAML(ctx context.Context, c kubernetes.Interface, name, rawYAML string, dryRun ...bool) (WebhookConfigurationDetail, error) {
	return applyTypedYAMLWithDryRun[admissionregistrationv1.ValidatingWebhookConfiguration](ctx, "", name, rawYAML, "ValidatingWebhookConfiguration", false, c.AdmissionregistrationV1().ValidatingWebhookConfigurations(), nil, nil,
		func() (WebhookConfigurationDetail, error) { return GetValidatingWebhook(ctx, c, name) },
		func(o *admissionregistrationv1.ValidatingWebhookConfiguration) (WebhookConfigurationDetail, error) {
			y, _ := marshalCleanYAML(o, "admissionregistration.k8s.io/v1", "ValidatingWebhookConfiguration")
			return WebhookConfigurationDetail{toValidatingWebhookSummary(o), copyStringMap(o.Annotations), y}, nil
		}, dryRun...)
}

// DeleteValidatingWebhook 删除集群级 ValidatingWebhookConfiguration。
func DeleteValidatingWebhook(ctx context.Context, c kubernetes.Interface, name string) error {
	return c.AdmissionregistrationV1().ValidatingWebhookConfigurations().Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}
