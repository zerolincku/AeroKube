package model

import "time"

// ResourceListQuery 定义命名空间内工作负载、服务与配置列表的通用查询参数。
type ResourceListQuery struct {
	Page      int    `form:"page"`
	PageSize  int    `form:"page_size"`
	Search    string `form:"search"`
	Status    string `form:"status"`
	SortBy    string `form:"sort_by"`
	SortOrder string `form:"sort_order"`
}

// ContainerEnvVar 描述容器环境变量（支持直填值或 ConfigMap/Secret/FieldRef 来源）。
type ContainerEnvVar struct {
	Name      string `json:"name"`
	Value     string `json:"value,omitempty"`
	ValueFrom string `json:"value_from,omitempty"`
}

// ContainerEnvFromSource 描述容器批量引入环境变量的 ConfigMap/Secret 来源。
type ContainerEnvFromSource struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Prefix   string `json:"prefix,omitempty"`
	Optional bool   `json:"optional,omitempty"`
}

// ContainerProbeSpec 描述容器存活性、就绪性或启动探针摘要。
type ContainerProbeSpec struct {
	Type                string `json:"type"`
	Summary             string `json:"summary"`
	InitialDelaySeconds int32  `json:"initial_delay_seconds,omitempty"`
	PeriodSeconds       int32  `json:"period_seconds,omitempty"`
	TimeoutSeconds      int32  `json:"timeout_seconds,omitempty"`
	FailureThreshold    int32  `json:"failure_threshold,omitempty"`
	SuccessThreshold    int32  `json:"success_threshold,omitempty"`
}

// ContainerVolumeMount 描述容器挂载卷路径配置。
type ContainerVolumeMount struct {
	Name      string `json:"name"`
	MountPath string `json:"mount_path"`
	SubPath   string `json:"sub_path,omitempty"`
	ReadOnly  bool   `json:"read_only,omitempty"`
}

// ContainerSecuritySummary 描述容器安全上下文摘要。
type ContainerSecuritySummary struct {
	Privileged               *bool    `json:"privileged,omitempty"`
	RunAsUser                *int64   `json:"run_as_user,omitempty"`
	RunAsNonRoot             *bool    `json:"run_as_non_root,omitempty"`
	ReadOnlyRootFilesystem   *bool    `json:"read_only_root_filesystem,omitempty"`
	AllowPrivilegeEscalation *bool    `json:"allow_privilege_escalation,omitempty"`
	CapabilitiesAdd          []string `json:"capabilities_add,omitempty"`
	CapabilitiesDrop         []string `json:"capabilities_drop,omitempty"`
}

// PodVolumeMountRef 描述数据卷在具体容器内的挂载路径与读写权限。
type PodVolumeMountRef struct {
	Container string `json:"container"`
	MountPath string `json:"mount_path"`
	SubPath   string `json:"sub_path,omitempty"`
	ReadOnly  bool   `json:"read_only,omitempty"`
}

// PodVolumeSpec 描述 Pod 模板或 Pod 声明的数据卷摘要。
type PodVolumeSpec struct {
	Name     string              `json:"name"`
	Type     string              `json:"type"`
	Source   string              `json:"source,omitempty"`
	ReadOnly bool                `json:"read_only,omitempty"`
	Mounts   []PodVolumeMountRef `json:"mounts,omitempty"`
}

// PodTolerationSpec 描述 Pod 容忍调度规则。
type PodTolerationSpec struct {
	Key               string `json:"key,omitempty"`
	Operator          string `json:"operator,omitempty"`
	Value             string `json:"value,omitempty"`
	Effect            string `json:"effect,omitempty"`
	TolerationSeconds *int64 `json:"toleration_seconds,omitempty"`
}

// VolumeClaimTemplateSpec 描述 StatefulSet 的 PVC 模板摘要。
type VolumeClaimTemplateSpec struct {
	Name         string   `json:"name"`
	StorageClass string   `json:"storage_class,omitempty"`
	AccessModes  []string `json:"access_modes,omitempty"`
	Storage      string   `json:"storage,omitempty"`
	BoundPVCs    []string `json:"bound_pvcs,omitempty"`
}

// WorkloadContainerSpec 描述工作负载容器规格摘要。
type WorkloadContainerSpec struct {
	Name                    string                    `json:"name"`
	Image                   string                    `json:"image"`
	ImagePullPolicy         string                    `json:"image_pull_policy,omitempty"`
	Ports                   []string                  `json:"ports"`
	Init                    bool                      `json:"init,omitempty"`
	Sidecar                 bool                      `json:"sidecar,omitempty"`
	Command                 []string                  `json:"command,omitempty"`
	Args                    []string                  `json:"args,omitempty"`
	Env                     []ContainerEnvVar         `json:"env,omitempty"`
	EnvFrom                 []ContainerEnvFromSource  `json:"env_from,omitempty"`
	LivenessProbe           *ContainerProbeSpec       `json:"liveness_probe,omitempty"`
	ReadinessProbe          *ContainerProbeSpec       `json:"readiness_probe,omitempty"`
	StartupProbe            *ContainerProbeSpec       `json:"startup_probe,omitempty"`
	VolumeMounts            []ContainerVolumeMount    `json:"volume_mounts,omitempty"`
	SecurityContext         *ContainerSecuritySummary `json:"security_context,omitempty"`
	CPURequest              string                    `json:"cpu_request,omitempty"`
	CPULimit                string                    `json:"cpu_limit,omitempty"`
	MemoryRequest           string                    `json:"memory_request,omitempty"`
	MemoryLimit             string                    `json:"memory_limit,omitempty"`
	EphemeralStorageRequest string                    `json:"ephemeral_storage_request,omitempty"`
	EphemeralStorageLimit   string                    `json:"ephemeral_storage_limit,omitempty"`
	GPULimit                string                    `json:"gpu_limit,omitempty"`
	ExtendedRequests        map[string]string         `json:"extended_requests,omitempty"`
	ExtendedLimits          map[string]string         `json:"extended_limits,omitempty"`
}

// K8sCondition 描述 Kubernetes 控制器或 Pod 的状态条件。
type K8sCondition struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// WorkloadItem 表示 Deployment / StatefulSet / DaemonSet 列表项。
type WorkloadItem struct {
	Kind               string            `json:"kind"`
	Name               string            `json:"name"`
	Namespace          string            `json:"namespace"`
	Status             string            `json:"status"`
	DesiredReplicas    int32             `json:"desired_replicas"`
	ReadyReplicas      int32             `json:"ready_replicas"`
	UpdatedReplicas    int32             `json:"updated_replicas"`
	AvailableReplicas  int32             `json:"available_replicas"`
	Images             []string          `json:"images"`
	Labels             map[string]string `json:"labels"`
	Selector           string            `json:"selector"`
	Strategy           string            `json:"strategy"`
	ServiceName        string            `json:"service_name,omitempty"`
	Paused             bool              `json:"paused,omitempty"`
	RestartedAt        string            `json:"restarted_at,omitempty"`
	Schedule           string            `json:"schedule,omitempty"`
	ConcurrencyPolicy  string            `json:"concurrency_policy,omitempty"`
	ActiveJobs         int32             `json:"active_jobs,omitempty"`
	Succeeded          int32             `json:"succeeded,omitempty"`
	Failed             int32             `json:"failed,omitempty"`
	StartTime          *time.Time        `json:"start_time,omitempty"`
	CompletionTime     *time.Time        `json:"completion_time,omitempty"`
	LastScheduleTime   *time.Time        `json:"last_schedule_time,omitempty"`
	LastSuccessfulTime *time.Time        `json:"last_successful_time,omitempty"`
	CreatedAt          time.Time         `json:"created_at"`
}

// WorkloadDetail 表示单个工作负载的详情与干净 YAML。
type WorkloadDetail struct {
	WorkloadItem
	Annotations                map[string]string         `json:"annotations"`
	Containers                 []WorkloadContainerSpec   `json:"containers"`
	Conditions                 []K8sCondition            `json:"conditions"`
	Volumes                    []PodVolumeSpec           `json:"volumes,omitempty"`
	MaxSurge                   string                    `json:"max_surge,omitempty"`
	MaxUnavailable             string                    `json:"max_unavailable,omitempty"`
	PodManagementPolicy        string                    `json:"pod_management_policy,omitempty"`
	Partition                  *int32                    `json:"partition,omitempty"`
	VolumeClaimTemplates       []VolumeClaimTemplateSpec `json:"volume_claim_templates,omitempty"`
	NumberMisscheduled         int32                     `json:"number_misscheduled,omitempty"`
	NumberUnavailable          int32                     `json:"number_unavailable,omitempty"`
	Parallelism                *int32                    `json:"parallelism,omitempty"`
	BackoffLimit               *int32                    `json:"backoff_limit,omitempty"`
	ActiveDeadlineSeconds      *int64                    `json:"active_deadline_seconds,omitempty"`
	TTLSecondsAfterFinished    *int32                    `json:"ttl_seconds_after_finished,omitempty"`
	OwnerCronJob               string                    `json:"owner_cronjob,omitempty"`
	TimeZone                   string                    `json:"timezone,omitempty"`
	SuccessfulJobsHistoryLimit *int32                    `json:"successful_jobs_history_limit,omitempty"`
	FailedJobsHistoryLimit     *int32                    `json:"failed_jobs_history_limit,omitempty"`
	NextScheduleTime           *time.Time                `json:"next_schedule_time,omitempty"`
	NodeSelector               map[string]string         `json:"node_selector,omitempty"`
	AffinitySummary            []string                  `json:"affinity_summary,omitempty"`
	Tolerations                []PodTolerationSpec       `json:"tolerations,omitempty"`
	ServiceAccountName         string                    `json:"service_account_name,omitempty"`
	YAML                       string                    `json:"yaml"`
}

// WorkloadScaleInput 定义工作负载扩缩容参数。
type WorkloadScaleInput struct {
	Replicas int32 `json:"replicas"`
}

// WorkloadSuspendInput 定义工作负载暂停/恢复调度参数。
type WorkloadSuspendInput struct {
	Suspended bool `json:"suspended"`
}

// WorkloadRollbackInput 定义 Deployment 版本回滚参数（revision <= 0 表示回滚到上一版本）。
type WorkloadRollbackInput struct {
	Revision int64 `json:"revision"`
}

// ResourceYAMLInput 定义在线编辑应用 YAML 的请求体（支持 Dry-Run 预检）。
type ResourceYAMLInput struct {
	YAML   string `json:"yaml"`
	DryRun bool   `json:"dry_run,omitempty"`
}

// DeploymentRevisionItem 描述 Deployment / StatefulSet / DaemonSet 历史版本条目。
type DeploymentRevisionItem struct {
	Revision           int64     `json:"revision"`
	ReplicaSet         string    `json:"replica_set"`
	ControllerRevision string    `json:"controller_revision,omitempty"`
	Kind               string    `json:"kind,omitempty"`
	Images             []string  `json:"images"`
	Replicas           int32     `json:"replicas"`
	Ready              int32     `json:"ready"`
	Current            bool      `json:"current"`
	ChangeCause        string    `json:"change_cause,omitempty"`
	PodTemplateYAML    string    `json:"pod_template_yaml,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
}

// PodQuery 定义 Pod 列表过滤条件。
type PodQuery struct {
	Page          int    `form:"page"`
	PageSize      int    `form:"page_size"`
	Search        string `form:"search"`
	Status        string `form:"status"`
	NodeName      string `form:"node"`
	LabelSelector string `form:"label_selector"`
	SortBy        string `form:"sort_by"`
	SortOrder     string `form:"sort_order"`
}

// ContainerTerminationInfo 描述容器最近一次终止原因与退出码。
type ContainerTerminationInfo struct {
	Reason     string     `json:"reason,omitempty"`
	Message    string     `json:"message,omitempty"`
	ExitCode   int32      `json:"exit_code"`
	Signal     int32      `json:"signal,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// PodContainerStatus 描述 Pod 内单个容器的实时状态。
type PodContainerStatus struct {
	Name                 string                    `json:"name"`
	Image                string                    `json:"image"`
	Ready                bool                      `json:"ready"`
	RestartCount         int32                     `json:"restart_count"`
	State                string                    `json:"state"`
	Reason               string                    `json:"reason,omitempty"`
	Message              string                    `json:"message,omitempty"`
	Init                 bool                      `json:"init,omitempty"`
	Ephemeral            bool                      `json:"ephemeral,omitempty"`
	ExitCode             *int32                    `json:"exit_code,omitempty"`
	StartedAt            *time.Time                `json:"started_at,omitempty"`
	ContainerID          string                    `json:"container_id,omitempty"`
	LastTerminationState *ContainerTerminationInfo `json:"last_termination_state,omitempty"`
	CPURequestMilli         int64                     `json:"cpu_request_milli,omitempty"`
	CPULimitMilli           int64                     `json:"cpu_limit_milli,omitempty"`
	MemoryRequestBytes      int64                     `json:"memory_request_bytes,omitempty"`
	MemoryLimitBytes        int64                     `json:"memory_limit_bytes,omitempty"`
	EphemeralStorageRequest string                    `json:"ephemeral_storage_request,omitempty"`
	EphemeralStorageLimit   string                    `json:"ephemeral_storage_limit,omitempty"`
	ExtendedRequests        map[string]string         `json:"extended_requests,omitempty"`
	ExtendedLimits          map[string]string         `json:"extended_limits,omitempty"`
}

// PodNetworkInterface 描述 Multus / CNI 附加网络接口状态。
type PodNetworkInterface struct {
	Name      string   `json:"name"`
	Interface string   `json:"interface,omitempty"`
	IPs       []string `json:"ips,omitempty"`
	MAC       string   `json:"mac,omitempty"`
	Default   bool     `json:"default,omitempty"`
	PCIAddr   string   `json:"pci_address,omitempty"`
}

// PodNetworkInfo 描述 Pod 级网络配置、带宽限速与多网卡信息。
type PodNetworkInfo struct {
	HostNetwork       bool                  `json:"host_network,omitempty"`
	DNSPolicy         string                `json:"dns_policy,omitempty"`
	IngressBandwidth  string                `json:"ingress_bandwidth,omitempty"`
	EgressBandwidth   string                `json:"egress_bandwidth,omitempty"`
	RequestedNetworks []string              `json:"requested_networks,omitempty"`
	Interfaces        []PodNetworkInterface `json:"interfaces,omitempty"`
}

// PodItem 表示 Pod 列表项。
type PodItem struct {
	Name               string               `json:"name"`
	Namespace          string               `json:"namespace"`
	Status             string               `json:"status"`
	Phase              string               `json:"phase"`
	ReadyContainers    int                  `json:"ready_containers"`
	TotalContainers    int                  `json:"total_containers"`
	Restarts           int32                `json:"restarts"`
	PodIP              string               `json:"pod_ip"`
	HostIP             string               `json:"host_ip"`
	NodeName           string               `json:"node_name"`
	QoSClass           string               `json:"qos_class"`
	OwnerKind          string               `json:"owner_kind,omitempty"`
	OwnerName          string               `json:"owner_name,omitempty"`
	CPURequestMilli    int64                `json:"cpu_request_milli"`
	CPULimitMilli      int64                `json:"cpu_limit_milli"`
	MemoryRequestBytes int64                `json:"memory_request_bytes"`
	MemoryLimitBytes   int64                `json:"memory_limit_bytes"`
	ExtendedRequests   map[string]string    `json:"extended_requests,omitempty"`
	ExtendedLimits     map[string]string    `json:"extended_limits,omitempty"`
	Containers         []PodContainerStatus `json:"containers"`
	Labels             map[string]string    `json:"labels"`
	CreatedAt          time.Time            `json:"created_at"`
}

// PodDetail 表示单个 Pod 详情、调度条件与干净 YAML。
type PodDetail struct {
	PodItem
	Annotations         map[string]string    `json:"annotations"`
	Conditions          []K8sCondition       `json:"conditions"`
	Reason              string               `json:"reason,omitempty"`
	Message             string               `json:"message,omitempty"`
	PodIPs              []string             `json:"pod_ips,omitempty"`
	HostIPs             []string             `json:"host_ips,omitempty"`
	NetworkInfo         *PodNetworkInfo      `json:"network_info,omitempty"`
	StartTime           *time.Time           `json:"start_time,omitempty"`
	DeletionTimestamp   *time.Time           `json:"deletion_timestamp,omitempty"`
	Finalizers          []string             `json:"finalizers,omitempty"`
	ServiceAccountName  string               `json:"service_account_name,omitempty"`
	NodeSelector        map[string]string    `json:"node_selector,omitempty"`
	Tolerations         []PodTolerationSpec  `json:"tolerations,omitempty"`
	Volumes             []PodVolumeSpec      `json:"volumes,omitempty"`
	EphemeralContainers []PodContainerStatus `json:"ephemeral_containers,omitempty"`
	YAML                string               `json:"yaml"`
}

// PodLogsQuery 定义容器日志查询参数。
type PodLogsQuery struct {
	Container    string `form:"container"`
	TailLines    int64  `form:"tail_lines"`
	Timestamps   bool   `form:"timestamps"`
	Previous     bool   `form:"previous"`
	SinceSeconds *int64 `form:"since_seconds"`
}

// PodLogsResult 表示容器日志输出。
type PodLogsResult struct {
	PodName   string `json:"pod_name"`
	Namespace string `json:"namespace"`
	Container string `json:"container"`
	TailLines int64  `json:"tail_lines"`
	Truncated bool   `json:"truncated"`
	Content   string `json:"content"`
}

// EventQuery 定义事件流过滤参数。
type EventQuery struct {
	Page         int    `form:"page"`
	PageSize     int    `form:"page_size"`
	Type         string `form:"type"`
	InvolvedKind string `form:"involved_kind"`
	InvolvedName string `form:"involved_name"`
	Search       string `form:"search"`
	SortBy       string `form:"sort_by"`
	SortOrder    string `form:"sort_order"`
}

// K8sEventItem 表示 Kubernetes Event 诊断记录。
type K8sEventItem struct {
	Name         string    `json:"name"`
	Namespace    string    `json:"namespace"`
	Type         string    `json:"type"`
	Reason       string    `json:"reason"`
	Message      string    `json:"message"`
	Count        int32     `json:"count"`
	Source       string    `json:"source"`
	InvolvedKind string    `json:"involved_kind"`
	InvolvedName string    `json:"involved_name"`
	FirstSeen    time.Time `json:"first_seen"`
	LastSeen     time.Time `json:"last_seen"`
}

// ServicePortItem 描述 Service 端口映射。
type ServicePortItem struct {
	Name       string `json:"name,omitempty"`
	Protocol   string `json:"protocol"`
	Port       int32  `json:"port"`
	TargetPort string `json:"target_port"`
	NodePort   int32  `json:"node_port,omitempty"`
}

// ServiceEndpointAddress 描述 Service 后端关联端点。
type ServiceEndpointAddress struct {
	IP       string `json:"ip"`
	NodeName string `json:"node_name,omitempty"`
	PodName  string `json:"pod_name,omitempty"`
	Ready    bool   `json:"ready"`
}

// ServiceItem 表示 Service 列表项。
type ServiceItem struct {
	Name        string            `json:"name"`
	Namespace   string            `json:"namespace"`
	Type        string            `json:"type"`
	ClusterIP   string            `json:"cluster_ip"`
	ExternalIPs []string          `json:"external_ips"`
	Ports       []ServicePortItem `json:"ports"`
	Selector    map[string]string `json:"selector"`
	Labels      map[string]string `json:"labels"`
	CreatedAt   time.Time         `json:"created_at"`
}

// ServiceMatchingPod 描述与 Service Selector 匹配的 Pod 摘要。
type ServiceMatchingPod struct {
	Name     string `json:"name"`
	PodIP    string `json:"pod_ip,omitempty"`
	NodeName string `json:"node_name,omitempty"`
	Status   string `json:"status"`
	Ready    bool   `json:"ready"`
}

// ServiceDetail 表示 Service 完整详情（含 Endpoints）。
type ServiceDetail struct {
	ServiceItem
	SessionAffinity       string                   `json:"session_affinity"`
	ExternalTrafficPolicy string                   `json:"external_traffic_policy,omitempty"`
	InternalTrafficPolicy string                   `json:"internal_traffic_policy,omitempty"`
	IPFamilies            []string                 `json:"ip_families,omitempty"`
	Annotations           map[string]string        `json:"annotations"`
	Endpoints             []ServiceEndpointAddress `json:"endpoints"`
	MatchingPods          []ServiceMatchingPod     `json:"matching_pods,omitempty"`
	YAML                  string                   `json:"yaml"`
}

// ConfigMapItem 表示 ConfigMap 列表项。
type ConfigMapItem struct {
	Name       string            `json:"name"`
	Namespace  string            `json:"namespace"`
	Keys       []string          `json:"keys"`
	BinaryKeys []string          `json:"binary_keys"`
	DataCount  int               `json:"data_count"`
	Immutable  bool              `json:"immutable"`
	Labels     map[string]string `json:"labels"`
	CreatedAt  time.Time         `json:"created_at"`
}

// ConfigMapDetail 表示 ConfigMap 完整配置键值与 YAML。
type ConfigMapDetail struct {
	ConfigMapItem
	Annotations map[string]string `json:"annotations"`
	Data        map[string]string `json:"data"`
	BinaryData  map[string]string `json:"binary_data,omitempty"`
	YAML        string            `json:"yaml"`
}

// SecretItem 表示默认脱敏的 Secret 列表项。
type SecretItem struct {
	Name      string            `json:"name"`
	Namespace string            `json:"namespace"`
	Type      string            `json:"type"`
	Keys      []string          `json:"keys"`
	DataCount int               `json:"data_count"`
	Immutable bool              `json:"immutable"`
	Labels    map[string]string `json:"labels"`
	CreatedAt time.Time         `json:"created_at"`
}

// SecretDetail 表示默认脱敏的 Secret 详情。
type SecretDetail struct {
	SecretItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// SecretRevealEntry 表示按需揭示的单条 Secret 明文。
type SecretRevealEntry struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Binary bool   `json:"binary"`
}

// SecretRevealResult 表示按需查看的 Secret 键值列表。
type SecretRevealResult struct {
	Name      string              `json:"name"`
	Namespace string              `json:"namespace"`
	Type      string              `json:"type"`
	Entries   []SecretRevealEntry `json:"entries"`
}

// IngressRuleItem 描述单条 Ingress HTTP 转发规则。
type IngressRuleItem struct {
	Host        string `json:"host"`
	Path        string `json:"path"`
	PathType    string `json:"path_type"`
	ServiceName string `json:"service_name"`
	ServicePort string `json:"service_port"`
}

// IngressItem 表示 Ingress 列表项。
type IngressItem struct {
	Name         string            `json:"name"`
	Namespace    string            `json:"namespace"`
	IngressClass string            `json:"ingress_class"`
	Hosts        []string          `json:"hosts"`
	Addresses    []string          `json:"addresses"`
	TLS          bool              `json:"tls"`
	Rules        []IngressRuleItem `json:"rules"`
	Labels       map[string]string `json:"labels"`
	CreatedAt    time.Time         `json:"created_at"`
}

// IngressBackendHealth 描述 Ingress 后端 Service 的健康可达检查结果。
type IngressBackendHealth struct {
	ServiceName    string `json:"service_name"`
	ServicePort    string `json:"service_port,omitempty"`
	Exists         bool   `json:"exists"`
	ReadyEndpoints int    `json:"ready_endpoints"`
	TotalEndpoints int    `json:"total_endpoints"`
}

// IngressDetail 表示 Ingress 详情与 YAML。
type IngressDetail struct {
	IngressItem
	TLSHosts       []string               `json:"tls_hosts"`
	TLSSecrets     []string               `json:"tls_secrets,omitempty"`
	BackendHealths []IngressBackendHealth `json:"backend_healths,omitempty"`
	Annotations    map[string]string      `json:"annotations"`
	YAML           string                 `json:"yaml"`
}

// PVCItem 表示 PersistentVolumeClaim 列表项。
type PVCItem struct {
	Name         string            `json:"name"`
	Namespace    string            `json:"namespace"`
	Status       string            `json:"status"`
	VolumeName   string            `json:"volume_name"`
	StorageClass string            `json:"storage_class"`
	Capacity     string            `json:"capacity"`
	AccessModes  []string          `json:"access_modes"`
	VolumeMode   string            `json:"volume_mode"`
	MountedBy    []string          `json:"mounted_by"`
	Labels       map[string]string `json:"labels"`
	CreatedAt    time.Time         `json:"created_at"`
}

// PVCDetail 表示 PVC 详情与 YAML。
type PVCDetail struct {
	PVCItem
	RequestedStorage string            `json:"requested_storage,omitempty"`
	Conditions       []K8sCondition    `json:"conditions,omitempty"`
	Annotations      map[string]string `json:"annotations"`
	YAML             string            `json:"yaml"`
}

// StorageClassItem 表示集群级 StorageClass 列表项。
type StorageClassItem struct {
	Name                 string            `json:"name"`
	Provisioner          string            `json:"provisioner"`
	ReclaimPolicy        string            `json:"reclaim_policy"`
	VolumeBindingMode    string            `json:"volume_binding_mode"`
	AllowVolumeExpansion bool              `json:"allow_volume_expansion"`
	IsDefault            bool              `json:"is_default"`
	Labels               map[string]string `json:"labels"`
	CreatedAt            time.Time         `json:"created_at"`
}

// StorageClassDetail 表示 StorageClass 详情与 YAML。
type StorageClassDetail struct {
	StorageClassItem
	Parameters   map[string]string `json:"parameters"`
	MountOptions []string          `json:"mount_options"`
	Annotations  map[string]string `json:"annotations"`
	YAML         string            `json:"yaml"`
}

// TerminalSize 表示 Pod Web Terminal 窗口尺寸。
type TerminalSize struct {
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

// ApplyYAMLInput 定义集群级多文档 YAML 创建/应用请求（支持 Dry-Run 预检）。
type ApplyYAMLInput struct {
	YAML             string `json:"yaml"`
	DefaultNamespace string `json:"default_namespace,omitempty"`
	DryRun           bool   `json:"dry_run"`
}

// ApplyYAMLItemResult 描述多文档 YAML 中单个资源的预检或应用结果。
type ApplyYAMLItemResult struct {
	APIVersion string `json:"api_version"`
	Kind       string `json:"kind"`
	Namespace  string `json:"namespace,omitempty"`
	Name       string `json:"name"`
	Action     string `json:"action"`
}

// ApplyYAMLResult 汇总多文档 YAML Apply/Dry-Run 响应。
type ApplyYAMLResult struct {
	DryRun bool                  `json:"dry_run"`
	Items  []ApplyYAMLItemResult `json:"items"`
}

// ResourceDataInput 定义 ConfigMap / Secret 可视化键值对更新参数。
type ResourceDataInput struct {
	Data       map[string]string `json:"data"`
	BinaryData map[string]string `json:"binary_data,omitempty"`
}

// CRDQuery 定义集群级 CRD 列表查询参数。
type CRDQuery struct {
	Q         string `form:"q"`
	Group     string `form:"group"`
	Scope     string `form:"scope"`
	Page      int    `form:"page"`
	PageSize  int    `form:"page_size"`
	SortBy    string `form:"sort_by"`
	SortOrder string `form:"sort_order"`
}

// CRDPrinterColumn 描述 CRD 定义的 additionalPrinterColumns 列定义。
type CRDPrinterColumn struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	JSONPath    string `json:"json_path"`
	Description string `json:"description,omitempty"`
	Priority    int32  `json:"priority,omitempty"`
}

// CRDItem 表示集群内已安装的 CustomResourceDefinition 列表项。
type CRDItem struct {
	Name                     string             `json:"name"`
	Group                    string             `json:"group"`
	Kind                     string             `json:"kind"`
	Plural                   string             `json:"plural"`
	Scope                    string             `json:"scope"`
	PreferredVersion         string             `json:"preferred_version"`
	Versions                 []string           `json:"versions"`
	ShortNames               []string           `json:"short_names"`
	Categories               []string           `json:"categories"`
	Established              bool               `json:"established"`
	AdditionalPrinterColumns []CRDPrinterColumn `json:"additional_printer_columns,omitempty"`
	CreatedAt                time.Time          `json:"created_at"`
}

// CRDDetail 表示单个 CustomResourceDefinition 的完整详情（含 Schema、打印列与原生 YAML）。
type CRDDetail struct {
	CRDItem
	OpenAPIV3Schema map[string]any    `json:"openapi_v3_schema,omitempty"`
	Annotations     map[string]string `json:"annotations"`
	YAML            string            `json:"yaml"`
}

// CustomObjectQuery 定义指定 CRD 下 CR 实例列表的查询参数。
type CustomObjectQuery struct {
	Namespace string `form:"namespace"`
	Version   string `form:"version"`
	Q         string `form:"q"`
	Page      int    `form:"page"`
	PageSize  int    `form:"page_size"`
	SortBy    string `form:"sort_by"`
	SortOrder string `form:"sort_order"`
}

// CustomObjectItem 表示单个 CR 自定义资源实例列表项。
type CustomObjectItem struct {
	Name           string            `json:"name"`
	Namespace      string            `json:"namespace,omitempty"`
	APIVersion     string            `json:"api_version"`
	Kind           string            `json:"kind"`
	Status         string            `json:"status,omitempty"`
	PrinterColumns map[string]string `json:"printer_columns,omitempty"`
	Labels         map[string]string `json:"labels"`
	CreatedAt      time.Time         `json:"created_at"`
}

// CustomObjectDetail 表示单个 CR 自定义资源实例详情与原生 YAML。
type CustomObjectDetail struct {
	CustomObjectItem
	Conditions  []K8sCondition    `json:"conditions,omitempty"`
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// NodeUsageMetric 表示单个节点的实时 CPU 与内存用量。
type NodeUsageMetric struct {
	Name        string    `json:"name"`
	CPUMilli    int64     `json:"cpu_milli"`
	MemoryBytes int64     `json:"memory_bytes"`
	Timestamp   time.Time `json:"timestamp"`
	Window      string    `json:"window,omitempty"`
}

// NodeMetricsSnapshot 汇总集群节点实时指标（Metrics Server 未安装时 Available=false）。
type NodeMetricsSnapshot struct {
	Available bool                       `json:"available"`
	Items     map[string]NodeUsageMetric `json:"items"`
}

// ContainerUsageMetric 表示单个容器的实时 CPU 与内存用量。
type ContainerUsageMetric struct {
	Name        string `json:"name"`
	CPUMilli    int64  `json:"cpu_milli"`
	MemoryBytes int64  `json:"memory_bytes"`
}

// PodUsageMetric 表示单个 Pod 的实时 CPU 与内存聚合用量。
type PodUsageMetric struct {
	Name        string                 `json:"name"`
	Namespace   string                 `json:"namespace"`
	CPUMilli    int64                  `json:"cpu_milli"`
	MemoryBytes int64                  `json:"memory_bytes"`
	Containers  []ContainerUsageMetric `json:"containers"`
	Timestamp   time.Time              `json:"timestamp"`
}

// PodMetricsSnapshot 汇总命名空间（或 _all）Pod 实时指标，Key 为 "namespace/name"。
type PodMetricsSnapshot struct {
	Available bool                      `json:"available"`
	Items     map[string]PodUsageMetric `json:"items"`
}

// TopologyNode 表示资源关系拓扑图中的单个 Kubernetes 资源节点。
type TopologyNode struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Namespace  string `json:"namespace,omitempty"`
	Status     string `json:"status"`
	Subtitle   string `json:"subtitle,omitempty"`
	Layer      int    `json:"layer"`
	CRDName    string `json:"crd_name,omitempty"`
	CRDVersion string `json:"crd_version,omitempty"`
}

// TopologyEdge 表示拓扑图中两个资源之间的有向依赖关系。
type TopologyEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Label  string `json:"label,omitempty"`
}

// WorkloadTopology 汇总以指定工作负载为中心的多层资源关系拓扑图。
type WorkloadTopology struct {
	RootID    string         `json:"root_id"`
	Nodes     []TopologyNode `json:"nodes"`
	Edges     []TopologyEdge `json:"edges"`
	Truncated bool           `json:"truncated,omitempty"`
}
