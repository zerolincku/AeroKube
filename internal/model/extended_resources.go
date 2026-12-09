package model

import "time"

// PVCResizeInput 定义 PVC 存储扩容请求参数。
type PVCResizeInput struct {
	Storage string `json:"storage" binding:"required"`
}

// ResourceReferenceItem 描述引用了指定 ConfigMap 或 Secret 的资源对象。
type ResourceReferenceItem struct {
	Kind          string `json:"kind"`
	Name          string `json:"name"`
	Namespace     string `json:"namespace"`
	ReferenceType string `json:"reference_type"`
	Detail        string `json:"detail,omitempty"`
}

// ResourceReferencesResult 汇总 ConfigMap 或 Secret 的反向引用列表。
type ResourceReferencesResult struct {
	Kind      string                  `json:"kind"`
	Name      string                  `json:"name"`
	Namespace string                  `json:"namespace"`
	Items     []ResourceReferenceItem `json:"items"`
}

// ---- R4.2: PV, VolumeSnapshot, VolumeSnapshotClass, CSIDriver ----

// PVItem 表示集群级 PersistentVolume 列表项。
type PVItem struct {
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
type PVDetail struct {
	PVItem
	MountOptions []string          `json:"mount_options,omitempty"`
	SourceType   string            `json:"source_type,omitempty"`
	Annotations  map[string]string `json:"annotations"`
	YAML         string            `json:"yaml"`
}

// VolumeSnapshotStatus 描述目标集群 VolumeSnapshot CRD 安装能力。
type VolumeSnapshotStatus struct {
	Installed                  bool   `json:"installed"`
	VolumeSnapshotVersion      string `json:"volume_snapshot_version,omitempty"`
	VolumeSnapshotClassVersion string `json:"volume_snapshot_class_version,omitempty"`
}

// VolumeSnapshotItem 表示命名空间级 VolumeSnapshot 列表项。
type VolumeSnapshotItem struct {
	Name                      string            `json:"name"`
	Namespace                 string            `json:"namespace"`
	APIVersion                string            `json:"api_version"`
	VolumeSnapshotClassName   string            `json:"volume_snapshot_class_name"`
	SourcePVCName             string            `json:"source_pvc_name,omitempty"`
	SourceSnapshotContentName string            `json:"source_snapshot_content_name,omitempty"`
	BoundSnapshotContentName  string            `json:"bound_snapshot_content_name,omitempty"`
	ReadyToUse                bool              `json:"ready_to_use"`
	RestoreSize               string            `json:"restore_size,omitempty"`
	CreationTime              *time.Time        `json:"creation_time,omitempty"`
	ErrorMessage              string            `json:"error_message,omitempty"`
	Labels                    map[string]string `json:"labels"`
	CreatedAt                 time.Time         `json:"created_at"`
}

// VolumeSnapshotDetail 表示 VolumeSnapshot 详情与 YAML。
type VolumeSnapshotDetail struct {
	VolumeSnapshotItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// VolumeSnapshotClassItem 表示集群级 VolumeSnapshotClass 列表项。
type VolumeSnapshotClassItem struct {
	Name           string            `json:"name"`
	APIVersion     string            `json:"api_version"`
	Driver         string            `json:"driver"`
	DeletionPolicy string            `json:"deletion_policy"`
	IsDefault      bool              `json:"is_default"`
	Labels         map[string]string `json:"labels"`
	CreatedAt      time.Time         `json:"created_at"`
}

// VolumeSnapshotClassDetail 表示 VolumeSnapshotClass 详情与 YAML。
type VolumeSnapshotClassDetail struct {
	VolumeSnapshotClassItem
	Parameters  map[string]string `json:"parameters"`
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// CSIDriverItem 表示集群级 CSIDriver 列表项。
type CSIDriverItem struct {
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
type CSIDriverDetail struct {
	CSIDriverItem
	RequiresRepublish bool              `json:"requires_republish"`
	SELinuxMount      bool              `json:"selinux_mount"`
	Annotations       map[string]string `json:"annotations"`
	YAML              string            `json:"yaml"`
}

// ---- R4.3: HPA & PDB ----

// HPAItem 表示 HorizontalPodAutoscaler 列表项。
type HPAItem struct {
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
type HPADetail struct {
	HPAItem
	Conditions  []K8sCondition    `json:"conditions,omitempty"`
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// PDBItem 表示 PodDisruptionBudget 列表项。
type PDBItem struct {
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
type PDBDetail struct {
	PDBItem
	UnhealthyPodEvictionPolicy string            `json:"unhealthy_pod_eviction_policy,omitempty"`
	Conditions                 []K8sCondition    `json:"conditions,omitempty"`
	Annotations                map[string]string `json:"annotations"`
	YAML                       string            `json:"yaml"`
}

// ---- R4.4: NetworkPolicy, IngressClass, EndpointSlice & Gateway API Extras ----

// NetworkPolicyItem 表示 NetworkPolicy 列表项。
type NetworkPolicyItem struct {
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
type NetworkPolicyRuleInfo struct {
	Ports []string `json:"ports"`
	Peers []string `json:"peers"`
}

// NetworkPolicyDetail 表示 NetworkPolicy 详情与 YAML。
type NetworkPolicyDetail struct {
	NetworkPolicyItem
	IngressRules []NetworkPolicyRuleInfo `json:"ingress_rules,omitempty"`
	EgressRules  []NetworkPolicyRuleInfo `json:"egress_rules,omitempty"`
	Annotations  map[string]string       `json:"annotations"`
	YAML         string                  `json:"yaml"`
}

// IngressClassItem 表示集群级 IngressClass 列表项。
type IngressClassItem struct {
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
type IngressClassDetail struct {
	IngressClassItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// EndpointSliceItem 表示只读 EndpointSlice 列表项。
type EndpointSliceItem struct {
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
type EndpointSliceEndpointInfo struct {
	Addresses   []string `json:"addresses"`
	Ready       bool     `json:"ready"`
	Serving     bool     `json:"serving"`
	Terminating bool     `json:"terminating"`
	NodeName    string   `json:"node_name,omitempty"`
	Zone        string   `json:"zone,omitempty"`
	TargetKind  string   `json:"target_kind,omitempty"`
	TargetName  string   `json:"target_name,omitempty"`
}

// EndpointSliceDetail 表示只读 EndpointSlice 详情与 YAML。
type EndpointSliceDetail struct {
	EndpointSliceItem
	Endpoints   []EndpointSliceEndpointInfo `json:"endpoints"`
	Annotations map[string]string           `json:"annotations"`
	YAML        string                      `json:"yaml"`
}

// GRPCRouteRuleInfo 描述 GRPCRoute 的单条路由转发规则。
type GRPCRouteRuleInfo struct {
	Matches  []string               `json:"matches"`
	Headers  []string               `json:"headers,omitempty"`
	Filters  []string               `json:"filters,omitempty"`
	Backends []HTTPRouteBackendInfo `json:"backends"`
}

// GRPCRouteItem 描述命名空间级 GRPCRoute 列表项。
type GRPCRouteItem struct {
	Name         string                 `json:"name"`
	Namespace    string                 `json:"namespace"`
	APIVersion   string                 `json:"api_version"`
	Hostnames    []string               `json:"hostnames"`
	ParentRefs   []GatewayParentRefInfo `json:"parent_refs"`
	Rules        []GRPCRouteRuleInfo    `json:"rules"`
	Accepted     bool                   `json:"accepted"`
	ResolvedRefs bool                   `json:"resolved_refs"`
	Labels       map[string]string      `json:"labels"`
	CreatedAt    time.Time              `json:"created_at"`
}

// GRPCRouteDetail 描述单个 GRPCRoute 详情与 YAML。
type GRPCRouteDetail struct {
	GRPCRouteItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// TCPRouteItem 描述命名空间级 TCPRoute 列表项。
type TCPRouteItem struct {
	Name         string                 `json:"name"`
	Namespace    string                 `json:"namespace"`
	APIVersion   string                 `json:"api_version"`
	ParentRefs   []GatewayParentRefInfo `json:"parent_refs"`
	Backends     []HTTPRouteBackendInfo `json:"backends"`
	Accepted     bool                   `json:"accepted"`
	ResolvedRefs bool                   `json:"resolved_refs"`
	Labels       map[string]string      `json:"labels"`
	CreatedAt    time.Time              `json:"created_at"`
}

// TCPRouteDetail 描述单个 TCPRoute 详情与 YAML。
type TCPRouteDetail struct {
	TCPRouteItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// TLSRouteItem 描述命名空间级 TLSRoute 列表项。
type TLSRouteItem struct {
	Name         string                 `json:"name"`
	Namespace    string                 `json:"namespace"`
	APIVersion   string                 `json:"api_version"`
	Hostnames    []string               `json:"hostnames"`
	ParentRefs   []GatewayParentRefInfo `json:"parent_refs"`
	Backends     []HTTPRouteBackendInfo `json:"backends"`
	Accepted     bool                   `json:"accepted"`
	ResolvedRefs bool                   `json:"resolved_refs"`
	Labels       map[string]string      `json:"labels"`
	CreatedAt    time.Time              `json:"created_at"`
}

// TLSRouteDetail 描述单个 TLSRoute 详情与 YAML。
type TLSRouteDetail struct {
	TLSRouteItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// ReferenceGrantFrom 描述 ReferenceGrant 的来源范围。
type ReferenceGrantFrom struct {
	Group     string `json:"group"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
}

// ReferenceGrantTo 描述 ReferenceGrant 的目标资源范围。
type ReferenceGrantTo struct {
	Group string `json:"group"`
	Kind  string `json:"kind"`
	Name  string `json:"name,omitempty"`
}

// ReferenceGrantItem 描述命名空间级 ReferenceGrant 列表项。
type ReferenceGrantItem struct {
	Name       string               `json:"name"`
	Namespace  string               `json:"namespace"`
	APIVersion string               `json:"api_version"`
	From       []ReferenceGrantFrom `json:"from"`
	To         []ReferenceGrantTo   `json:"to"`
	Labels     map[string]string    `json:"labels"`
	CreatedAt  time.Time            `json:"created_at"`
}

// ReferenceGrantDetail 描述单个 ReferenceGrant 详情与 YAML。
type ReferenceGrantDetail struct {
	ReferenceGrantItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// BackendTLSPolicyItem 描述命名空间级 BackendTLSPolicy 列表项。
type BackendTLSPolicyItem struct {
	Name            string            `json:"name"`
	Namespace       string            `json:"namespace"`
	APIVersion      string            `json:"api_version"`
	TargetRefs      []string          `json:"target_refs"`
	Hostname        string            `json:"hostname"`
	WellKnownCACert string            `json:"well_known_ca_certs,omitempty"`
	Accepted        bool              `json:"accepted"`
	ResolvedRefs    bool              `json:"resolved_refs"`
	StatusReason    string            `json:"status_reason,omitempty"`
	StatusMessage   string            `json:"status_message,omitempty"`
	Labels          map[string]string `json:"labels"`
	CreatedAt       time.Time         `json:"created_at"`
}

// BackendTLSPolicyDetail 描述单个 BackendTLSPolicy 详情与 YAML。
type BackendTLSPolicyDetail struct {
	BackendTLSPolicyItem
	CACertRefs  []string          `json:"ca_cert_refs,omitempty"`
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// ---- R4.5: K8s RBAC ----

// ServiceAccountItem 表示 ServiceAccount 列表项。
type ServiceAccountItem struct {
	Name             string            `json:"name"`
	Namespace        string            `json:"namespace"`
	SecretsCount     int               `json:"secrets_count"`
	ImagePullSecrets []string          `json:"image_pull_secrets"`
	AutomountToken   *bool             `json:"automount_token,omitempty"`
	Labels           map[string]string `json:"labels"`
	CreatedAt        time.Time         `json:"created_at"`
}

// ServiceAccountDetail 表示 ServiceAccount 详情与 YAML。
type ServiceAccountDetail struct {
	ServiceAccountItem
	SecretNames []string          `json:"secret_names,omitempty"`
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// PolicyRuleItem 描述 Role / ClusterRole 单条 RBAC 授权规则。
type PolicyRuleItem struct {
	APIGroups       []string `json:"api_groups"`
	Resources       []string `json:"resources"`
	ResourceNames   []string `json:"resource_names,omitempty"`
	Verbs           []string `json:"verbs"`
	NonResourceURLs []string `json:"non_resource_urls,omitempty"`
}

// K8sRoleItem 表示 Role 或 ClusterRole 列表项。
type K8sRoleItem struct {
	Name       string            `json:"name"`
	Namespace  string            `json:"namespace,omitempty"`
	RulesCount int               `json:"rules_count"`
	Labels     map[string]string `json:"labels"`
	CreatedAt  time.Time         `json:"created_at"`
}

// K8sRoleDetail 表示 Role 或 ClusterRole 详情与 YAML。
type K8sRoleDetail struct {
	K8sRoleItem
	Rules             []PolicyRuleItem  `json:"rules"`
	AggregationLabels []string          `json:"aggregation_labels,omitempty"`
	Annotations       map[string]string `json:"annotations"`
	YAML              string            `json:"yaml"`
}

// RBACSubjectItem 描述 RoleBinding / ClusterRoleBinding 的绑定主体。
type RBACSubjectItem struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
	APIGroup  string `json:"api_group,omitempty"`
}

// K8sRoleBindingItem 表示 RoleBinding 或 ClusterRoleBinding 列表项。
type K8sRoleBindingItem struct {
	Name          string            `json:"name"`
	Namespace     string            `json:"namespace,omitempty"`
	RoleRefKind   string            `json:"role_ref_kind"`
	RoleRefName   string            `json:"role_ref_name"`
	SubjectsCount int               `json:"subjects_count"`
	Subjects      []RBACSubjectItem `json:"subjects"`
	Labels        map[string]string `json:"labels"`
	CreatedAt     time.Time         `json:"created_at"`
}

// K8sRoleBindingDetail 表示 RoleBinding 或 ClusterRoleBinding 详情与 YAML。
type K8sRoleBindingDetail struct {
	K8sRoleBindingItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// ---- R4.6: Governance & Scheduling ----

// ReplicaSetItem 表示 ReplicaSet 列表项。
type ReplicaSetItem struct {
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
type ReplicaSetDetail struct {
	ReplicaSetItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// ResourceQuotaEntry 描述 ResourceQuota 单项资源配额与使用量。
type ResourceQuotaEntry struct {
	Resource string `json:"resource"`
	Hard     string `json:"hard"`
	Used     string `json:"used"`
}

// ResourceQuotaItem 表示 ResourceQuota 列表项。
type ResourceQuotaItem struct {
	Name       string               `json:"name"`
	Namespace  string               `json:"namespace"`
	Scopes     []string             `json:"scopes"`
	ItemsCount int                  `json:"items_count"`
	Entries    []ResourceQuotaEntry `json:"entries"`
	Labels     map[string]string    `json:"labels"`
	CreatedAt  time.Time            `json:"created_at"`
}

// ResourceQuotaDetail 表示 ResourceQuota 详情与 YAML。
type ResourceQuotaDetail struct {
	ResourceQuotaItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// LimitRangeEntry 描述 LimitRange 单条资源限制约束。
type LimitRangeEntry struct {
	Type                 string            `json:"type"`
	Default              map[string]string `json:"default,omitempty"`
	DefaultRequest       map[string]string `json:"default_request,omitempty"`
	Min                  map[string]string `json:"min,omitempty"`
	Max                  map[string]string `json:"max,omitempty"`
	MaxLimitRequestRatio map[string]string `json:"max_limit_request_ratio,omitempty"`
}

// K8sLimitRangeItem 表示 LimitRange 列表项。
type K8sLimitRangeItem struct {
	Name        string            `json:"name"`
	Namespace   string            `json:"namespace"`
	LimitsCount int               `json:"limits_count"`
	Items       []LimitRangeEntry `json:"items"`
	Labels      map[string]string `json:"labels"`
	CreatedAt   time.Time         `json:"created_at"`
}

// K8sLimitRangeDetail 表示 LimitRange 详情与 YAML。
type K8sLimitRangeDetail struct {
	K8sLimitRangeItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// PriorityClassItem 表示集群级 PriorityClass 列表项。
type PriorityClassItem struct {
	Name             string            `json:"name"`
	Value            int32             `json:"value"`
	GlobalDefault    bool              `json:"global_default"`
	PreemptionPolicy string            `json:"preemption_policy,omitempty"`
	Description      string            `json:"description,omitempty"`
	Labels           map[string]string `json:"labels"`
	CreatedAt        time.Time         `json:"created_at"`
}

// PriorityClassDetail 表示 PriorityClass 详情与 YAML。
type PriorityClassDetail struct {
	PriorityClassItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// RuntimeClassItem 表示集群级 RuntimeClass 列表项。
type RuntimeClassItem struct {
	Name           string            `json:"name"`
	Handler        string            `json:"handler"`
	OverheadCPU    string            `json:"overhead_cpu,omitempty"`
	OverheadMemory string            `json:"overhead_memory,omitempty"`
	NodeSelector   map[string]string `json:"node_selector,omitempty"`
	Labels         map[string]string `json:"labels"`
	CreatedAt      time.Time         `json:"created_at"`
}

// RuntimeClassToleration 描述 RuntimeClass 调度容忍配置。
type RuntimeClassToleration struct {
	Key               string `json:"key,omitempty"`
	Operator          string `json:"operator,omitempty"`
	Value             string `json:"value,omitempty"`
	Effect            string `json:"effect,omitempty"`
	TolerationSeconds *int64 `json:"toleration_seconds,omitempty"`
}

// RuntimeClassDetail 表示 RuntimeClass 详情与 YAML。
type RuntimeClassDetail struct {
	RuntimeClassItem
	Tolerations []RuntimeClassToleration `json:"tolerations,omitempty"`
	Annotations map[string]string        `json:"annotations"`
	YAML        string                   `json:"yaml"`
}

// LeaseItem 表示 Lease 列表项。
type LeaseItem struct {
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
type LeaseDetail struct {
	LeaseItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// WebhookEntry 描述 Mutating/ValidatingWebhookConfiguration 内单个 Webhook 条目。
type WebhookEntry struct {
	Name                    string   `json:"name"`
	ClientConfig            string   `json:"client_config"`
	FailurePolicy           string   `json:"failure_policy,omitempty"`
	SideEffects             string   `json:"side_effects,omitempty"`
	AdmissionReviewVersions []string `json:"admission_review_versions,omitempty"`
	TimeoutSeconds          *int32   `json:"timeout_seconds,omitempty"`
	RulesCount              int      `json:"rules_count"`
	Rules                   []string `json:"rules,omitempty"`
}

// WebhookConfigurationItem 表示 Mutating/ValidatingWebhookConfiguration 列表项。
type WebhookConfigurationItem struct {
	Name          string            `json:"name"`
	Kind          string            `json:"kind"`
	WebhooksCount int               `json:"webhooks_count"`
	Webhooks      []WebhookEntry    `json:"webhooks"`
	Labels        map[string]string `json:"labels"`
	CreatedAt     time.Time         `json:"created_at"`
}

// WebhookConfigurationDetail 表示 Mutating/ValidatingWebhookConfiguration 详情与 YAML。
type WebhookConfigurationDetail struct {
	WebhookConfigurationItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// ---- R4.7: Helm Releases ----

// HelmReleaseResourceRef 描述 Helm Release Manifest 中包含的单个 Kubernetes 资源引用。
type HelmReleaseResourceRef struct {
	APIVersion string `json:"api_version"`
	Kind       string `json:"kind"`
	Namespace  string `json:"namespace,omitempty"`
	Name       string `json:"name"`
}

// HelmReleaseItem 表示 Helm Release 列表项。
type HelmReleaseItem struct {
	Name         string    `json:"name"`
	Namespace    string    `json:"namespace"`
	Revision     int       `json:"revision"`
	Status       string    `json:"status"`
	Chart        string    `json:"chart"`
	ChartVersion string    `json:"chart_version"`
	AppVersion   string    `json:"app_version,omitempty"`
	Description  string    `json:"description,omitempty"`
	Updated      time.Time `json:"updated"`
	StorageType  string    `json:"storage_type"`
}

// HelmReleaseRevisionItem 表示 Helm Release 的单个历史版本记录。
type HelmReleaseRevisionItem struct {
	Revision     int       `json:"revision"`
	Status       string    `json:"status"`
	Chart        string    `json:"chart"`
	ChartVersion string    `json:"chart_version"`
	AppVersion   string    `json:"app_version,omitempty"`
	Description  string    `json:"description,omitempty"`
	Updated      time.Time `json:"updated"`
	StorageType  string    `json:"storage_type"`
}

// HelmReleaseDetail 表示单个 Helm Release 详情、Values 与 Manifest。
type HelmReleaseDetail struct {
	HelmReleaseItem
	FirstDeployed     *time.Time               `json:"first_deployed,omitempty"`
	Notes             string                   `json:"notes,omitempty"`
	ValuesYAML        string                   `json:"values_yaml"`
	DefaultValuesYAML string                   `json:"default_values_yaml,omitempty"`
	Manifest          string                   `json:"manifest"`
	Resources         []HelmReleaseResourceRef `json:"resources"`
	HistoryCount      int                      `json:"history_count"`
}

// HelmReleaseRollbackInput 定义 Helm Release 回滚请求参数（revision <= 0 表示回滚到上一版本）。
type HelmReleaseRollbackInput struct {
	Revision int `json:"revision"`
}
