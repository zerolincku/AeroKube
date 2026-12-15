package model

import "time"

// ConnectivityCheck 描述集群连通性分项诊断检查结果。
type ConnectivityCheck struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	LatencyMs int64  `json:"latency_ms"`
	Message   string `json:"message,omitempty"`
}

// ControlPlaneCheck 描述 /readyz?verbose 控制面单项探针结果。
type ControlPlaneCheck struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

// CoreComponentStatus 描述集群核心组件与基础设施插件的健康状态。
type CoreComponentStatus struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Version string `json:"version,omitempty"`
	Message string `json:"message,omitempty"`
}

// CertExpiryInfo 描述 KubeConfig 客户端 X.509 证书有效期与过期预警信息。
type CertExpiryInfo struct {
	HasClientCert      bool       `json:"has_client_cert"`
	Subject            string     `json:"subject,omitempty"`
	Issuer             string     `json:"issuer,omitempty"`
	NotBefore          *time.Time `json:"not_before,omitempty"`
	ClientCertNotAfter *time.Time `json:"client_cert_not_after,omitempty"`
	DaysUntilExpiry    int        `json:"days_until_expiry"`
	Expired            bool       `json:"expired"`
	CertExpiryWarning  bool       `json:"cert_expiry_warning"`
	Message            string     `json:"message,omitempty"`
}

// KubeletSkewInfo 描述集群各节点 Kubelet 版本分布及 Minor 版本偏差检查结果。
type KubeletSkewInfo struct {
	Versions   []string `json:"versions"`
	MinVersion string   `json:"min_version,omitempty"`
	MaxVersion string   `json:"max_version,omitempty"`
	MinorSkew  int      `json:"minor_skew"`
	HasSkew    bool     `json:"has_skew"`
	Message    string   `json:"message,omitempty"`
}

// ClusterDiagnostics 汇总集群控制面健康、连通性分项诊断、实时资源水位、证书到期与版本偏差信息。
type ClusterDiagnostics struct {
	ClusterID              string                `json:"cluster_id"`
	ClusterName            string                `json:"cluster_name"`
	CheckedAt              time.Time             `json:"checked_at"`
	OverallStatus          string                `json:"overall_status"`
	APIServerURL           string                `json:"api_server_url"`
	KubernetesVersion      string                `json:"kubernetes_version,omitempty"`
	ReadyzStatus           string                `json:"readyz_status"`
	ReadyzMessage          string                `json:"readyz_message,omitempty"`
	Checks                 []ConnectivityCheck   `json:"checks"`
	ControlPlane           []ControlPlaneCheck   `json:"control_plane"`
	CoreComponents         []CoreComponentStatus `json:"core_components"`
	CertExpiry             CertExpiryInfo        `json:"cert_expiry"`
	KubeletSkew            KubeletSkewInfo       `json:"kubelet_skew"`
	MetricsAvailable       bool                  `json:"metrics_available"`
	NodeCount              int32                 `json:"node_count"`
	NodeReadyCount         int32                 `json:"node_ready_count"`
	UnreadyNodeCount       int32                 `json:"unready_node_count"`
	CordonedNodeCount      int32                 `json:"cordoned_node_count"`
	PodCount               int32                 `json:"pod_count"`
	PodCapacity            int64                 `json:"pod_capacity"`
	PodPhaseCounts         map[string]int32      `json:"pod_phase_counts"`
	CPUCapacityMilli       int64                 `json:"cpu_capacity_milli"`
	CPUAllocatableMilli    int64                 `json:"cpu_allocatable_milli"`
	CPURequestedMilli      int64                 `json:"cpu_requested_milli"`
	CPULimitMilli          int64                 `json:"cpu_limit_milli"`
	CPUUsedMilli           int64                 `json:"cpu_used_milli"`
	MemoryCapacityBytes    int64                 `json:"memory_capacity_bytes"`
	MemoryAllocatableBytes int64                 `json:"memory_allocatable_bytes"`
	MemoryRequestedBytes   int64                 `json:"memory_requested_bytes"`
	MemoryLimitBytes       int64                 `json:"memory_limit_bytes"`
	MemoryUsedBytes        int64                 `json:"memory_used_bytes"`
	ExtendedCapacity       map[string]string     `json:"extended_capacity,omitempty"`
	ExtendedAllocatable    map[string]string     `json:"extended_allocatable,omitempty"`
	ExtendedRequested      map[string]string     `json:"extended_requested,omitempty"`
}

// NodeDrainPDBInfo 描述节点排空预检中匹配到的 PodDisruptionBudget 状态。
type NodeDrainPDBInfo struct {
	Namespace          string `json:"namespace"`
	Name               string `json:"name"`
	DisruptionsAllowed int32  `json:"disruptions_allowed"`
	CurrentHealthy     int32  `json:"current_healthy"`
	DesiredHealthy     int32  `json:"desired_healthy"`
	Blocked            bool   `json:"blocked"`
}

// NodeDrainPodImpact 描述节点排空前单个 Pod 的受影响明细与约束提示。
type NodeDrainPodImpact struct {
	Namespace                string   `json:"namespace"`
	Name                     string   `json:"name"`
	Phase                    string   `json:"phase"`
	OwnerKind                string   `json:"owner_kind,omitempty"`
	OwnerName                string   `json:"owner_name,omitempty"`
	Category                 string   `json:"category"`
	WillEvict                bool     `json:"will_evict"`
	IsDaemonSet              bool     `json:"is_daemonset,omitempty"`
	IsMirror                 bool     `json:"is_mirror,omitempty"`
	IsUnmanaged              bool     `json:"is_unmanaged,omitempty"`
	UsesEmptyDir             bool     `json:"uses_emptydir,omitempty"`
	RequiresIgnoreDaemonSets bool     `json:"requires_ignore_daemonsets,omitempty"`
	RequiresDeleteEmptyDir   bool     `json:"requires_delete_emptydir_data,omitempty"`
	RequiresForce            bool     `json:"requires_force,omitempty"`
	PDBBlocked               bool     `json:"pdb_blocked,omitempty"`
	MatchingPDBs             []string `json:"matching_pdbs,omitempty"`
	Note                     string   `json:"note,omitempty"`
}

// NodeDrainPreview 汇总节点排空预检结果与风险提示列表。
type NodeDrainPreview struct {
	Node           string               `json:"node"`
	Unschedulable  bool                 `json:"unschedulable"`
	TotalPods      int                  `json:"total_pods"`
	EvictablePods  int                  `json:"evictable_pods"`
	DaemonSetPods  int                  `json:"daemonset_pods"`
	EmptyDirPods   int                  `json:"emptydir_pods"`
	UnmanagedPods  int                  `json:"unmanaged_pods"`
	MirrorPods     int                  `json:"mirror_pods"`
	PDBBlockedPods int                  `json:"pdb_blocked_pods"`
	MatchingPDBs   []NodeDrainPDBInfo   `json:"matching_pdbs"`
	Pods           []NodeDrainPodImpact `json:"pods"`
	Warnings       []string             `json:"warnings"`
}

// NamespacePSAInput 定义命名空间 Pod Security Admission (enforce/audit/warn) 配置输入。
type NamespacePSAInput struct {
	Enforce        *string `json:"enforce,omitempty"`
	EnforceVersion *string `json:"enforce_version,omitempty"`
	Audit          *string `json:"audit,omitempty"`
	AuditVersion   *string `json:"audit_version,omitempty"`
	Warn           *string `json:"warn,omitempty"`
	WarnVersion    *string `json:"warn_version,omitempty"`
}

// ClusterEventQuery 定义全集群事件中心的跨命名空间与多维度查询参数。
type ClusterEventQuery struct {
	Page         int    `form:"page"`
	PageSize     int    `form:"page_size"`
	Namespace    string `form:"namespace"`
	Type         string `form:"type"`
	InvolvedKind string `form:"involved_kind"`
	InvolvedName string `form:"involved_name"`
	Search       string `form:"search"`
	SortBy       string `form:"sort_by"`
	SortOrder    string `form:"sort_order"`
}

// ClusterEventList 表示分页后的集群或节点 Kubernetes 事件列表。
type ClusterEventList = RBACPage[K8sEventItem]
