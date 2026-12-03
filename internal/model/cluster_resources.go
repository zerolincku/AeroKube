package model

import "time"

// ResourceListQuery 定义命名空间内工作负载、服务与配置列表的通用查询参数。
type ResourceListQuery struct {
	Page     int    `form:"page"`
	PageSize int    `form:"page_size"`
	Search   string `form:"search"`
	Status   string `form:"status"`
}

// WorkloadContainerSpec 描述工作负载容器规格摘要。
type WorkloadContainerSpec struct {
	Name          string   `json:"name"`
	Image         string   `json:"image"`
	Ports         []string `json:"ports"`
	Init          bool     `json:"init,omitempty"`
	CPURequest    string   `json:"cpu_request,omitempty"`
	CPULimit      string   `json:"cpu_limit,omitempty"`
	MemoryRequest string   `json:"memory_request,omitempty"`
	MemoryLimit   string   `json:"memory_limit,omitempty"`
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
	Annotations map[string]string       `json:"annotations"`
	Containers  []WorkloadContainerSpec `json:"containers"`
	Conditions  []K8sCondition          `json:"conditions"`
	YAML        string                  `json:"yaml"`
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

// ResourceYAMLInput 定义在线编辑应用 YAML 的请求体。
type ResourceYAMLInput struct {
	YAML string `json:"yaml"`
}

// DeploymentRevisionItem 描述 Deployment 历史版本条目。
type DeploymentRevisionItem struct {
	Revision    int64     `json:"revision"`
	ReplicaSet  string    `json:"replica_set"`
	Images      []string  `json:"images"`
	Replicas    int32     `json:"replicas"`
	Ready       int32     `json:"ready"`
	Current     bool      `json:"current"`
	ChangeCause string    `json:"change_cause,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// PodQuery 定义 Pod 列表过滤条件。
type PodQuery struct {
	Page          int    `form:"page"`
	PageSize      int    `form:"page_size"`
	Search        string `form:"search"`
	Status        string `form:"status"`
	NodeName      string `form:"node"`
	LabelSelector string `form:"label_selector"`
}

// PodContainerStatus 描述 Pod 内单个容器的实时状态。
type PodContainerStatus struct {
	Name               string `json:"name"`
	Image              string `json:"image"`
	Ready              bool   `json:"ready"`
	RestartCount       int32  `json:"restart_count"`
	State              string `json:"state"`
	Reason             string `json:"reason,omitempty"`
	Message            string `json:"message,omitempty"`
	Init               bool   `json:"init,omitempty"`
	CPURequestMilli    int64  `json:"cpu_request_milli,omitempty"`
	CPULimitMilli      int64  `json:"cpu_limit_milli,omitempty"`
	MemoryRequestBytes int64  `json:"memory_request_bytes,omitempty"`
	MemoryLimitBytes   int64  `json:"memory_limit_bytes,omitempty"`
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
	Containers         []PodContainerStatus `json:"containers"`
	Labels             map[string]string    `json:"labels"`
	CreatedAt          time.Time            `json:"created_at"`
}

// PodDetail 表示单个 Pod 详情、调度条件与干净 YAML。
type PodDetail struct {
	PodItem
	Annotations map[string]string `json:"annotations"`
	Conditions  []K8sCondition    `json:"conditions"`
	Reason      string            `json:"reason,omitempty"`
	Message     string            `json:"message,omitempty"`
	YAML        string            `json:"yaml"`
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

// ServiceDetail 表示 Service 完整详情（含 Endpoints）。
type ServiceDetail struct {
	ServiceItem
	SessionAffinity string                   `json:"session_affinity"`
	Annotations     map[string]string        `json:"annotations"`
	Endpoints       []ServiceEndpointAddress `json:"endpoints"`
	YAML            string                   `json:"yaml"`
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

// IngressDetail 表示 Ingress 详情与 YAML。
type IngressDetail struct {
	IngressItem
	TLSHosts    []string          `json:"tls_hosts"`
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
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
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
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
	Data map[string]string `json:"data"`
}

// CRDQuery 定义集群级 CRD 列表查询参数。
type CRDQuery struct {
	Q        string `form:"q"`
	Group    string `form:"group"`
	Scope    string `form:"scope"`
	Page     int    `form:"page"`
	PageSize int    `form:"page_size"`
}

// CRDItem 表示集群内已安装的 CustomResourceDefinition 列表项。
type CRDItem struct {
	Name             string    `json:"name"`
	Group            string    `json:"group"`
	Kind             string    `json:"kind"`
	Plural           string    `json:"plural"`
	Scope            string    `json:"scope"`
	PreferredVersion string    `json:"preferred_version"`
	Versions         []string  `json:"versions"`
	ShortNames       []string  `json:"short_names"`
	Categories       []string  `json:"categories"`
	Established      bool      `json:"established"`
	CreatedAt        time.Time `json:"created_at"`
}

// CustomObjectQuery 定义指定 CRD 下 CR 实例列表的查询参数。
type CustomObjectQuery struct {
	Namespace string `form:"namespace"`
	Version   string `form:"version"`
	Q         string `form:"q"`
	Page      int    `form:"page"`
	PageSize  int    `form:"page_size"`
}

// CustomObjectItem 表示单个 CR 自定义资源实例列表项。
type CustomObjectItem struct {
	Name       string            `json:"name"`
	Namespace  string            `json:"namespace,omitempty"`
	APIVersion string            `json:"api_version"`
	Kind       string            `json:"kind"`
	Status     string            `json:"status,omitempty"`
	Labels     map[string]string `json:"labels"`
	CreatedAt  time.Time         `json:"created_at"`
}

// CustomObjectDetail 表示单个 CR 自定义资源实例详情与原生 YAML。
type CustomObjectDetail struct {
	CustomObjectItem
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
	RootID string         `json:"root_id"`
	Nodes  []TopologyNode `json:"nodes"`
	Edges  []TopologyEdge `json:"edges"`
}
