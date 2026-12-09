package model

// JobCleanupInput 定义批量清理已结束 Job 的请求参数。
type JobCleanupInput struct {
	Statuses []string `json:"statuses,omitempty"` // completed | failed，为空时默认同时清理两者
}

// JobCleanupResult 描述批量清理 Job 的执行结果。
type JobCleanupResult struct {
	DeletedCount int      `json:"deleted_count"`
	DeletedJobs  []string `json:"deleted_jobs"`
	FailedJobs   []string `json:"failed_jobs,omitempty"`
}

// WorkloadQuickEnvVar 描述工作负载快捷更新中的环境变量键值。
type WorkloadQuickEnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// WorkloadQuickContainerUpdate 描述单个容器的快捷更新参数（镜像、拉取策略、资源配额、环境变量）。
type WorkloadQuickContainerUpdate struct {
	Name            string                 `json:"name"`
	Image           string                 `json:"image,omitempty"`
	ImagePullPolicy string                 `json:"image_pull_policy,omitempty"`
	CPURequest      *string                `json:"cpu_request,omitempty"`
	CPULimit        *string                `json:"cpu_limit,omitempty"`
	MemoryRequest   *string                `json:"memory_request,omitempty"`
	MemoryLimit     *string                `json:"memory_limit,omitempty"`
	Env             *[]WorkloadQuickEnvVar `json:"env,omitempty"`
}

// QuickUpdateWorkloadInput 定义工作负载快捷更新请求体。
type QuickUpdateWorkloadInput struct {
	Replicas   *int32                         `json:"replicas,omitempty"`
	Paused     *bool                          `json:"paused,omitempty"`
	Containers []WorkloadQuickContainerUpdate `json:"containers,omitempty"`
}

// PodEvictResult 描述 PDB 感知安全驱逐 Pod 的结果。
type PodEvictResult struct {
	Namespace string `json:"namespace"`
	PodName   string `json:"pod_name"`
	Evicted   bool   `json:"evicted"`
}

// EphemeralContainerInput 定义向 Pod 注入临时调试容器（ephemeralContainers）的参数。
type EphemeralContainerInput struct {
	Name            string   `json:"name,omitempty"`
	Image           string   `json:"image"`
	TargetContainer string   `json:"target_container,omitempty"`
	Command         []string `json:"command,omitempty"`
	Args            []string `json:"args,omitempty"`
	ImagePullPolicy string   `json:"image_pull_policy,omitempty"`
	Stdin           bool     `json:"stdin,omitempty"`
	TTY             bool     `json:"tty,omitempty"`
}

// PortForwardHTTPInput 定义通过 Pod Port-Forward SPDY 隧道发起 HTTP 探测的请求参数。
type PortForwardHTTPInput struct {
	Port    int               `json:"port"`
	Method  string            `json:"method,omitempty"`
	Path    string            `json:"path,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

// PortForwardHTTPResponse 返回 Pod Port-Forward HTTP 探测的响应状态、Header、Body 与耗时。
type PortForwardHTTPResponse struct {
	StatusCode int                 `json:"status_code"`
	Headers    map[string][]string `json:"headers"`
	Body       string              `json:"body"`
	Truncated  bool                `json:"truncated,omitempty"`
	LatencyMs  int64               `json:"latency_ms"`
}

// RemoteFileMkdirInput 定义远程目录创建请求体。
type RemoteFileMkdirInput struct {
	Path      string `json:"path"`
	Container string `json:"container,omitempty"`
}

// RemoteFileRenameInput 定义远程文件或目录重命名/移动请求体。
type RemoteFileRenameInput struct {
	OldPath   string `json:"old_path"`
	NewPath   string `json:"new_path"`
	Container string `json:"container,omitempty"`
}

// RemoteFileActionResult 描述远程文件目录创建或重命名结果。
type RemoteFileActionResult struct {
	Path string `json:"path"`
}

// RemoteFileContent 描述远程小文本文件读取或写入载荷。
type RemoteFileContent struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Size      int64  `json:"size,omitempty"`
	Container string `json:"container,omitempty"`
}

// WorkloadLogsQuery 定义工作负载级多 Pod 聚合日志查询参数。
type WorkloadLogsQuery struct {
	Container    string `form:"container"`
	TailLines    int64  `form:"tail_lines"`
	Timestamps   bool   `form:"timestamps"`
	Previous     bool   `form:"previous"`
	SinceSeconds *int64 `form:"since_seconds"`
}

// WorkloadLogItem 描述多 Pod 聚合日志中的单容器日志片段。
type WorkloadLogItem struct {
	PodName   string `json:"pod_name"`
	Container string `json:"container"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated,omitempty"`
	Error     string `json:"error,omitempty"`
}

// WorkloadLogsResult 汇总工作负载级多 Pod 聚合日志输出。
type WorkloadLogsResult struct {
	Kind      string            `json:"kind"`
	Name      string            `json:"name"`
	Namespace string            `json:"namespace"`
	TailLines int64             `json:"tail_lines"`
	TotalPods int               `json:"total_pods"`
	Truncated bool              `json:"truncated"`
	Content   string            `json:"content"`
	Items     []WorkloadLogItem `json:"items"`
}
