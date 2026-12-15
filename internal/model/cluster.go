package model

import "time"

// Cluster 表示集群公开视图（绝不包含 kubeconfig 明文或密文）。
type Cluster struct {
	ID                     string            `json:"id"`
	Code                   string            `json:"code"`
	Name                   string            `json:"name"`
	Description            string            `json:"description"`
	Environment            string            `json:"environment"`
	Region                 string            `json:"region"`
	Labels                 map[string]string `json:"labels"`
	ConnectionMode         string            `json:"connection_mode"`
	APIServerURL           string            `json:"api_server_url"`
	ProxyURL               string            `json:"proxy_url"`
	InsecureSkipTLSVerify  bool              `json:"insecure_skip_tls_verify"`
	ClusterUID             string            `json:"cluster_uid"`
	Enabled                bool              `json:"enabled"`
	Status                 string            `json:"status"`
	StatusMessage          string            `json:"status_message"`
	KubernetesVersion      string            `json:"kubernetes_version"`
	NodeCount              int32             `json:"node_count"`
	NodeReadyCount         int32             `json:"node_ready_count"`
	NamespaceCount         int32             `json:"namespace_count"`
	PodCount               int32             `json:"pod_count"`
	CPUCapacityMilli       int64             `json:"cpu_capacity_milli"`
	CPUAllocatableMilli    int64             `json:"cpu_allocatable_milli"`
	CPURequestedMilli      int64             `json:"cpu_requested_milli"`
	MemoryCapacityBytes    int64             `json:"memory_capacity_bytes"`
	MemoryAllocatableBytes int64             `json:"memory_allocatable_bytes"`
	MemoryRequestedBytes   int64             `json:"memory_requested_bytes"`
	APILatencyMs           int32             `json:"api_latency_ms"`
	LastSyncedAt           *time.Time        `json:"last_synced_at"`
	CreatedBy              *string           `json:"created_by,omitempty"`
	Version                int64             `json:"version"`
	CreatedAt              time.Time         `json:"created_at"`
	UpdatedAt              time.Time         `json:"updated_at"`

	// KubeconfigEncrypted 仅供仓储与业务层内部解密使用，禁止参与 JSON 序列化。
	KubeconfigEncrypted []byte `json:"-"`
}

// ClusterOverviewSummary 汇总平台全部活跃集群的资源与健康统计。
type ClusterOverviewSummary struct {
	TotalClusters        int64 `json:"total_clusters"`
	ReadyClusters        int64 `json:"ready_clusters"`
	AbnormalClusters     int64 `json:"abnormal_clusters"`
	DisabledClusters     int64 `json:"disabled_clusters"`
	TotalNodes           int64 `json:"total_nodes"`
	ReadyNodes           int64 `json:"ready_nodes"`
	TotalPods            int64 `json:"total_pods"`
	CPUCapacityMilli     int64 `json:"cpu_capacity_milli"`
	CPUAllocatableMilli  int64 `json:"cpu_allocatable_milli"`
	CPURequestedMilli    int64 `json:"cpu_requested_milli"`
	MemoryCapacityBytes  int64 `json:"memory_capacity_bytes"`
	MemoryAllocBytes     int64 `json:"memory_allocatable_bytes"`
	MemoryRequestedBytes int64 `json:"memory_requested_bytes"`
}

// ClusterQuery 定义集群分页与过滤参数。
type ClusterQuery struct {
	Page        int    `form:"page"`
	PageSize    int    `form:"page_size"`
	Search      string `form:"search"`
	Environment string `form:"environment"`
	Status      string `form:"status"`
	SortBy      string `form:"sort_by"`
	SortOrder   string `form:"sort_order"`

	// 以下内部字段由 Service 数据范围校验注入，禁止从外部请求参数绑定。
	FilterAllowedIDs  bool     `form:"-" json:"-"`
	AllowedClusterIDs []string `form:"-" json:"-"`
}

// ClusterListResult 返回分页集群列表及全局统计概览。
type ClusterListResult struct {
	Items    []Cluster              `json:"items"`
	Total    int64                  `json:"total"`
	Page     int                    `json:"page"`
	PageSize int                    `json:"page_size"`
	Summary  ClusterOverviewSummary `json:"summary"`
}

// ClusterTestConnectionInput 定义导入前或更新凭证前的连通性预检参数。
type ClusterTestConnectionInput struct {
	Kubeconfig            string `json:"kubeconfig"`
	ProxyURL              string `json:"proxy_url,omitempty"`
	InsecureSkipTLSVerify bool   `json:"insecure_skip_tls_verify,omitempty"`
	ExcludeClusterID      string `json:"exclude_cluster_id,omitempty"`
}

// ClusterTestConnectionResult 返回连通性预检结果。
type ClusterTestConnectionResult struct {
	Reachable            bool   `json:"reachable"`
	APIServerURL         string `json:"api_server_url"`
	KubernetesVersion    string `json:"kubernetes_version"`
	ClusterUID           string `json:"cluster_uid"`
	NodeCount            int32  `json:"node_count"`
	NodeReadyCount       int32  `json:"node_ready_count"`
	NamespaceCount       int32  `json:"namespace_count"`
	PodCount             int32  `json:"pod_count"`
	APILatencyMs         int32  `json:"api_latency_ms"`
	Status               string `json:"status"`
	Message              string `json:"message"`
	DuplicateClusterCode string `json:"duplicate_cluster_code,omitempty"`
	DuplicateClusterName string `json:"duplicate_cluster_name,omitempty"`
}

// ClusterCreateInput 定义导入直连集群参数。
type ClusterCreateInput struct {
	Code                  string            `json:"code"`
	Name                  string            `json:"name"`
	Description           string            `json:"description,omitempty"`
	Environment           string            `json:"environment"`
	Region                string            `json:"region,omitempty"`
	Labels                map[string]string `json:"labels,omitempty"`
	Kubeconfig            string            `json:"kubeconfig"`
	ProxyURL              string            `json:"proxy_url,omitempty"`
	InsecureSkipTLSVerify bool              `json:"insecure_skip_tls_verify,omitempty"`
}

// ClusterPatchInput 定义更新集群元数据与启停状态参数。
type ClusterPatchInput struct {
	Name                  *string            `json:"name,omitempty"`
	Description           *string            `json:"description,omitempty"`
	Environment           *string            `json:"environment,omitempty"`
	Region                *string            `json:"region,omitempty"`
	Labels                *map[string]string `json:"labels,omitempty"`
	ProxyURL              *string            `json:"proxy_url,omitempty"`
	InsecureSkipTLSVerify *bool              `json:"insecure_skip_tls_verify,omitempty"`
	Enabled               *bool              `json:"enabled,omitempty"`
	Version               int64              `json:"version"`
}

// ClusterCredentialInput 定义轮换集群直连 KubeConfig 凭证参数。
type ClusterCredentialInput struct {
	Kubeconfig            string  `json:"kubeconfig"`
	ProxyURL              *string `json:"proxy_url,omitempty"`
	InsecureSkipTLSVerify *bool   `json:"insecure_skip_tls_verify,omitempty"`
	Version               int64   `json:"version"`
}

// ClusterDeleteInput 定义乐观锁保护的集群移除参数。
type ClusterDeleteInput struct {
	Version int64 `json:"version"`
}

// NodeTaint 描述节点上的 Kubernetes 污点规则。
type NodeTaint struct {
	Key    string `json:"key"`
	Value  string `json:"value,omitempty"`
	Effect string `json:"effect"`
}

// NodeCordonInput 定义节点禁止/恢复调度输入参数。
type NodeCordonInput struct {
	Unschedulable bool `json:"unschedulable"`
}

// NodeAttachedVolume 描述节点已挂接的存储卷条目（Node.status.volumesAttached）。
type NodeAttachedVolume struct {
	Name       string `json:"name"`
	DevicePath string `json:"device_path"`
}

// ClusterNode 表示集群节点实时运行信息。
type ClusterNode struct {
	Name                   string               `json:"name"`
	Roles                  []string             `json:"roles"`
	Status                 string               `json:"status"`
	Unschedulable          bool                 `json:"unschedulable"`
	MemoryPressure         bool                 `json:"memory_pressure"`
	DiskPressure           bool                 `json:"disk_pressure"`
	PIDPressure            bool                 `json:"pid_pressure"`
	NetworkUnavailable     bool                 `json:"network_unavailable"`
	Taints                 []NodeTaint          `json:"taints"`
	InternalIP             string               `json:"internal_ip"`
	KubeletVersion         string               `json:"kubelet_version"`
	KubeProxyVersion       string               `json:"kube_proxy_version"`
	ContainerRuntime       string               `json:"container_runtime"`
	OSImage                string               `json:"os_image"`
	OperatingSystem        string               `json:"operating_system"`
	KernelVersion          string               `json:"kernel_version"`
	Architecture           string               `json:"architecture"`
	PodCount               int32                `json:"pod_count"`
	PodCapacity            int64                `json:"pod_capacity"`
	CPUCapacityMilli       int64                `json:"cpu_capacity_milli"`
	CPUAllocatableMilli    int64                `json:"cpu_allocatable_milli"`
	CPURequestedMilli      int64                `json:"cpu_requested_milli"`
	CPULimitMilli          int64                `json:"cpu_limit_milli"`
	MemoryCapacityBytes    int64                `json:"memory_capacity_bytes"`
	MemoryAllocatableBytes int64                `json:"memory_allocatable_bytes"`
	MemoryRequestedBytes   int64                `json:"memory_requested_bytes"`
	MemoryLimitBytes       int64                `json:"memory_limit_bytes"`
	ExtendedCapacity       map[string]string    `json:"extended_capacity,omitempty"`
	ExtendedAllocatable    map[string]string    `json:"extended_allocatable,omitempty"`
	ExtendedRequested      map[string]string    `json:"extended_requested,omitempty"`
	VolumesAttached        []NodeAttachedVolume `json:"volumes_attached,omitempty"`
	VolumesInUse           []string             `json:"volumes_in_use,omitempty"`
	Labels                 map[string]string    `json:"labels"`
	Annotations            map[string]string    `json:"annotations,omitempty"`
	CreatedAt              time.Time            `json:"created_at"`
}

// NodeAddress 描述节点网络地址条目（InternalIP / ExternalIP / Hostname 等）。
type NodeAddress struct {
	Type    string `json:"type"`
	Address string `json:"address"`
}

// NodeCondition 描述节点健康与压力状态条件。
type NodeCondition struct {
	Type               string    `json:"type"`
	Status             string    `json:"status"`
	Reason             string    `json:"reason,omitempty"`
	Message            string    `json:"message,omitempty"`
	LastHeartbeatTime  time.Time `json:"last_heartbeat_time,omitempty"`
	LastTransitionTime time.Time `json:"last_transition_time,omitempty"`
}

// NodeImage 描述 kubelet 通过 Node.status.images 上报的节点缓存镜像条目。
type NodeImage struct {
	Names     []string `json:"names"`
	SizeBytes int64    `json:"size_bytes"`
}

// ClusterNodeDetail 表示单个集群节点的完整详情、状态条件、网络存储信息、kubelet 上报镜像与干净 YAML。
type ClusterNodeDetail struct {
	ClusterNode
	ExternalIP                    string          `json:"external_ip,omitempty"`
	Hostname                      string          `json:"hostname,omitempty"`
	Addresses                     []NodeAddress   `json:"addresses"`
	PodCIDR                       string          `json:"pod_cidr,omitempty"`
	PodCIDRs                      []string        `json:"pod_cidrs"`
	ProviderID                    string          `json:"provider_id,omitempty"`
	MachineID                     string          `json:"machine_id,omitempty"`
	SystemUUID                    string          `json:"system_uuid,omitempty"`
	BootID                        string          `json:"boot_id,omitempty"`
	EphemeralStorageCapacityBytes int64           `json:"ephemeral_storage_capacity_bytes"`
	EphemeralStorageAllocBytes    int64           `json:"ephemeral_storage_allocatable_bytes"`
	Conditions                    []NodeCondition `json:"conditions"`
	Images                        []NodeImage     `json:"images"`
	YAML                          string          `json:"yaml"`
}

// NamespaceQuotaConfig 表示命名空间受管配额与默认限制配置。
type NamespaceQuotaConfig struct {
	Enabled           bool   `json:"enabled"`
	CPURequest        string `json:"cpu_request,omitempty"`
	CPULimit          string `json:"cpu_limit,omitempty"`
	MemoryRequest     string `json:"memory_request,omitempty"`
	MemoryLimit       string `json:"memory_limit,omitempty"`
	PodLimit          int64  `json:"pod_limit,omitempty"`
	DefaultCPURequest string            `json:"default_cpu_request,omitempty"`
	DefaultCPULimit   string            `json:"default_cpu_limit,omitempty"`
	DefaultMemRequest string            `json:"default_memory_request,omitempty"`
	DefaultMemLimit   string            `json:"default_memory_limit,omitempty"`
	ExtendedHard      map[string]string `json:"extended_hard,omitempty"`
}

// NamespaceQuotaUsage 汇总命名空间实时配额使用情况。
type NamespaceQuotaUsage struct {
	Configured          bool  `json:"configured"`
	CPURequestHardMilli int64 `json:"cpu_request_hard_milli"`
	CPURequestUsedMilli int64 `json:"cpu_request_used_milli"`
	CPULimitHardMilli   int64 `json:"cpu_limit_hard_milli"`
	CPULimitUsedMilli   int64 `json:"cpu_limit_used_milli"`
	MemRequestHardBytes int64 `json:"memory_request_hard_bytes"`
	MemRequestUsedBytes int64 `json:"memory_request_used_bytes"`
	MemLimitHardBytes   int64 `json:"memory_limit_hard_bytes"`
	MemLimitUsedBytes   int64 `json:"memory_limit_used_bytes"`
	PodsHard            int64 `json:"pods_hard"`
	PodsUsed            int64 `json:"pods_used"`
}

// NamespaceCondition 描述命名空间状态条件（用于 Terminating 排障）。
type NamespaceCondition struct {
	Type               string     `json:"type"`
	Status             string     `json:"status"`
	Reason             string     `json:"reason,omitempty"`
	Message            string     `json:"message,omitempty"`
	LastTransitionTime *time.Time `json:"last_transition_time,omitempty"`
}

// NamespaceObjectCountQuota 描述 ResourceQuota 中单类对象数量配额与已用量。
type NamespaceObjectCountQuota struct {
	Resource string `json:"resource"`
	Hard     int64  `json:"hard"`
	Used     int64  `json:"used"`
}

// NamespaceExtendedQuota 描述 ResourceQuota 中扩展资源（GPU/NPU/RDMA/大页/临时存储等）的配额与已用量。
type NamespaceExtendedQuota struct {
	Resource string `json:"resource"`
	Hard     string `json:"hard"`
	Used     string `json:"used"`
}

// LimitRangeItem 描述 LimitRange 中的单条资源上下限与默认规则。
type LimitRangeItem struct {
	LimitRangeName       string            `json:"limit_range_name"`
	Type                 string            `json:"type"`
	Default              map[string]string `json:"default,omitempty"`
	DefaultRequest       map[string]string `json:"default_request,omitempty"`
	Min                  map[string]string `json:"min,omitempty"`
	Max                  map[string]string `json:"max,omitempty"`
	MaxLimitRequestRatio map[string]string `json:"max_limit_request_ratio,omitempty"`
}

// NamespaceResourceCount 描述命名空间内单类资源的计数与异常数。
type NamespaceResourceCount struct {
	Total    int `json:"total"`
	Abnormal int `json:"abnormal,omitempty"`
}

// NamespaceResourceSummary 汇总命名空间内各类工作负载与网络存储配置资源的数量及异常统计。
type NamespaceResourceSummary struct {
	Deployments  NamespaceResourceCount `json:"deployments"`
	StatefulSets NamespaceResourceCount `json:"statefulsets"`
	DaemonSets   NamespaceResourceCount `json:"daemonsets"`
	Jobs         NamespaceResourceCount `json:"jobs"`
	CronJobs     NamespaceResourceCount `json:"cronjobs"`
	Pods         NamespaceResourceCount `json:"pods"`
	Services     NamespaceResourceCount `json:"services"`
	PVCs         NamespaceResourceCount `json:"pvcs"`
	Secrets      NamespaceResourceCount `json:"secrets"`
	ConfigMaps   NamespaceResourceCount `json:"configmaps"`
}

// ClusterNamespace 表示集群原生命名空间列表项。
type ClusterNamespace struct {
	Name        string              `json:"name"`
	DisplayName string              `json:"display_name"`
	Description string              `json:"description"`
	Creator     string              `json:"creator"`
	Status      string              `json:"status"`
	IsSystem    bool                `json:"is_system"`
	Labels      map[string]string   `json:"labels"`
	PSALabels   map[string]string   `json:"psa_labels,omitempty"`
	QuotaUsage  NamespaceQuotaUsage `json:"quota_usage"`
	CreatedAt   time.Time           `json:"created_at"`
}

// ClusterNamespaceDetail 表示原生命名空间详情与 YAML。
type ClusterNamespaceDetail struct {
	ClusterNamespace
	Annotations       map[string]string           `json:"annotations"`
	ManagedQuota      NamespaceQuotaConfig        `json:"managed_quota"`
	Finalizers        []string                    `json:"finalizers,omitempty"`
	Conditions        []NamespaceCondition        `json:"conditions,omitempty"`
	StorageLimit      string                      `json:"storage_limit,omitempty"`
	StorageUsed       string                      `json:"storage_used,omitempty"`
	StorageLimitBytes int64                       `json:"storage_limit_bytes,omitempty"`
	StorageUsedBytes  int64                       `json:"storage_used_bytes,omitempty"`
	ObjectCounts      []NamespaceObjectCountQuota `json:"object_counts,omitempty"`
	ExtendedQuotas    []NamespaceExtendedQuota    `json:"extended_quotas,omitempty"`
	GPULimit          int64                       `json:"gpu_limit,omitempty"`
	GPUUsed           int64                       `json:"gpu_used,omitempty"`
	QuotaScopes       []string                    `json:"quota_scopes,omitempty"`
	LimitRanges       []LimitRangeItem            `json:"limit_ranges,omitempty"`
	ResourceSummary   *NamespaceResourceSummary   `json:"resource_summary,omitempty"`
	YAML              string                      `json:"yaml"`
}

// NamespaceQuery 定义命名空间列表查询与过滤条件。
type NamespaceQuery struct {
	Page       int    `form:"page"`
	PageSize   int    `form:"page_size"`
	Search     string `form:"search"`
	Status     string `form:"status"`
	HideSystem bool   `form:"hide_system"`
	SortBy     string `form:"sort_by"`
	SortOrder  string `form:"sort_order"`
}

// NamespaceCreateInput 定义创建集群原生命名空间参数。
type NamespaceCreateInput struct {
	Name        string                `json:"name"`
	DisplayName string                `json:"display_name,omitempty"`
	Description string                `json:"description,omitempty"`
	Labels      map[string]string     `json:"labels,omitempty"`
	Quota       *NamespaceQuotaConfig `json:"quota,omitempty"`
}

// NamespacePatchInput 定义更新原生命名空间元数据参数。
type NamespacePatchInput struct {
	DisplayName *string            `json:"display_name,omitempty"`
	Description *string            `json:"description,omitempty"`
	Labels      *map[string]string `json:"labels,omitempty"`
}

// NodeDrainInput 定义节点安全排空（Drain）请求参数。
type NodeDrainInput struct {
	IgnoreDaemonSets   bool   `json:"ignore_daemonsets"`
	DeleteEmptyDirData bool   `json:"delete_emptydir_data"`
	Force              bool   `json:"force"`
	GracePeriodSeconds *int64 `json:"grace_period_seconds,omitempty"`
	TimeoutSeconds     int    `json:"timeout_seconds,omitempty"`
}

// NodeDrainPodFailure 描述单个 Pod 驱逐失败明细。
type NodeDrainPodFailure struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Reason    string `json:"reason"`
}

// NodeDrainResult 描述节点排空执行结果。
type NodeDrainResult struct {
	Node        string                `json:"node"`
	Cordoned    bool                  `json:"cordoned"`
	EvictedPods []string              `json:"evicted_pods"`
	SkippedPods []string              `json:"skipped_pods"`
	FailedPods  []NodeDrainPodFailure `json:"failed_pods"`
}

// NodeMetadataInput 定义在线更新节点 Labels、Annotations 与 Taints 的参数。
type NodeMetadataInput struct {
	Labels      *map[string]string `json:"labels,omitempty"`
	Annotations *map[string]string `json:"annotations,omitempty"`
	Taints      *[]NodeTaint       `json:"taints,omitempty"`
}

// NodeSSHInput 定义直连节点 WebSSH 的认证与终端参数（支持自定义主机 IP 与加密凭证记忆）。
type NodeSSHInput struct {
	Host           string `json:"host,omitempty"`
	Port           int    `json:"port"`
	Username       string `json:"username"`
	AuthType       string `json:"auth_type,omitempty"` // password | key
	Password       string `json:"password,omitempty"`
	PrivateKey     string `json:"private_key,omitempty"`
	Passphrase     string `json:"passphrase,omitempty"`
	Remember       bool   `json:"remember,omitempty"`
	UseSavedSecret bool   `json:"use_saved_secret,omitempty"`
	Cols           uint16 `json:"cols"`
	Rows           uint16 `json:"rows"`
}

// NodeSSHProfile 返回给前端的已记忆 SSH 连接信息（绝不回显密码或私钥明文）。
type NodeSSHProfile struct {
	Saved              bool   `json:"saved"`
	Host               string `json:"host"`
	Port               int    `json:"port"`
	Username           string `json:"username"`
	AuthType           string `json:"auth_type"`
	HasSecret          bool   `json:"has_secret"`
	HasPassphrase      bool   `json:"has_passphrase"`
	HostKeyFingerprint string `json:"host_key_fingerprint,omitempty"`
}

// NodeSSHProfileRecord 为数据库持久化模型，密码与私钥均以 AES-GCM 密文存储。
type NodeSSHProfileRecord struct {
	ClusterID           string
	NodeName            string
	Host                string
	Port                int
	Username            string
	AuthType            string
	SecretEncrypted     string
	PassphraseEncrypted string
	HostKeyFingerprint  string
	UpdatedBy           *string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}
