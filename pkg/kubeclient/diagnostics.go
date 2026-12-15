package kubeclient

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/yaml"
)

const (
	// PSALabelPrefix 定义 Kubernetes Pod Security Admission 标准标签前缀。
	PSALabelPrefix = "pod-security.kubernetes.io/"
	certWarnDays   = 30
)

var (
	// ErrInvalidPSAConfig 表示命名空间 Pod Security Admission 配置不合法。
	ErrInvalidPSAConfig = errors.New("invalid pod security admission configuration")
	kubeletVerRegex     = regexp.MustCompile(`v?(\d+)\.(\d+)`)
	psaVerRegex         = regexp.MustCompile(`^v1\.\d+$`)
	validPSAModes       = map[string]bool{"privileged": true, "baseline": true, "restricted": true}
)

type (
	// ConnectivityCheck 描述集群连通性分项诊断条目。
	ConnectivityCheck struct {
		Key       string `json:"key"`
		Name      string `json:"name"`
		Status    string `json:"status"`
		LatencyMs int64  `json:"latency_ms"`
		Message   string `json:"message,omitempty"`
	}
	// ControlPlaneCheck 描述 /readyz?verbose 返回的控制面单项探针结果。
	ControlPlaneCheck struct {
		Name    string `json:"name"`
		Status  string `json:"status"`
		Message string `json:"message,omitempty"`
	}
	// CoreComponentStatus 描述集群核心控制面与插件组件的健康汇总状态。
	CoreComponentStatus struct {
		Key     string `json:"key"`
		Name    string `json:"name"`
		Status  string `json:"status"`
		Version string `json:"version,omitempty"`
		Message string `json:"message,omitempty"`
	}
	// CertExpiryInfo 描述 KubeConfig 客户端 X.509 证书有效期与过期预警。
	CertExpiryInfo struct {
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
	// KubeletSkewInfo 描述集群各节点 Kubelet 版本分布及 Minor 版本偏差检查。
	KubeletSkewInfo struct {
		Versions   []string `json:"versions"`
		MinVersion string   `json:"min_version,omitempty"`
		MaxVersion string   `json:"max_version,omitempty"`
		MinorSkew  int      `json:"minor_skew"`
		HasSkew    bool     `json:"has_skew"`
		Message    string   `json:"message,omitempty"`
	}
	// ClusterDiagnostics 汇总集群控制面、连通性、核心组件、实时用量、证书及版本偏差诊断结果。
	ClusterDiagnostics struct {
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
	// NodeDrainPDBInfo 描述与节点待驱逐 Pod 匹配的 PodDisruptionBudget 状态。
	NodeDrainPDBInfo struct {
		Namespace          string `json:"namespace"`
		Name               string `json:"name"`
		DisruptionsAllowed int32  `json:"disruptions_allowed"`
		CurrentHealthy     int32  `json:"current_healthy"`
		DesiredHealthy     int32  `json:"desired_healthy"`
		Blocked            bool   `json:"blocked"`
	}
	// NodeDrainPodImpact 描述节点排空前单个 Pod 的受影响类型及限制提示。
	NodeDrainPodImpact struct {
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
	// NodeDrainPreview 汇总节点排空预检结果与风险警告。
	NodeDrainPreview struct {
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
	// NamespaceCondition 描述命名空间状态条件。
	NamespaceCondition struct {
		Type               string     `json:"type"`
		Status             string     `json:"status"`
		Reason             string     `json:"reason,omitempty"`
		Message            string     `json:"message,omitempty"`
		LastTransitionTime *time.Time `json:"last_transition_time,omitempty"`
	}
	// NamespaceObjectCountQuota 描述 ResourceQuota 对象数配额及已用量。
	NamespaceObjectCountQuota struct {
		Resource string `json:"resource"`
		Hard     int64  `json:"hard"`
		Used     int64  `json:"used"`
	}
	// NamespaceExtendedQuota 描述 ResourceQuota 中扩展资源（GPU/NPU/RDMA/大页/临时存储等）的配额上限与已用量。
	NamespaceExtendedQuota struct {
		Resource string `json:"resource"`
		Hard     string `json:"hard"`
		Used     string `json:"used"`
	}
	// LimitRangeItem 描述 LimitRange 中的单条资源上下限配置。
	LimitRangeItem struct {
		LimitRangeName       string            `json:"limit_range_name"`
		Type                 string            `json:"type"`
		Default              map[string]string `json:"default,omitempty"`
		DefaultRequest       map[string]string `json:"default_request,omitempty"`
		Min                  map[string]string `json:"min,omitempty"`
		Max                  map[string]string `json:"max,omitempty"`
		MaxLimitRequestRatio map[string]string `json:"max_limit_request_ratio,omitempty"`
	}
	// NamespaceResourceCount 描述命名空间内单类资源的计数与异常数。
	NamespaceResourceCount struct {
		Total    int `json:"total"`
		Abnormal int `json:"abnormal,omitempty"`
	}
	// NamespaceResourceSummary 汇总命名空间各类资源计数与异常统计。
	NamespaceResourceSummary struct {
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
	// ExtendedQuotaSummary 汇总命名空间的通用配额、存储、GPU、对象数与 Scopes。
	ExtendedQuotaSummary struct {
		Usage             QuotaUsageSummary
		StorageLimit      string
		StorageUsed       string
		StorageLimitBytes int64
		StorageUsedBytes  int64
		ObjectCounts      []NamespaceObjectCountQuota
		ExtendedQuotas    []NamespaceExtendedQuota
		GPULimit          int64
		GPUUsed           int64
		QuotaScopes       []string
	}
	// NamespaceExtendedDetail 包含命名空间基础详情与全部扩展资源/PSA/配额/终结器信息。
	NamespaceExtendedDetail struct {
		NamespaceDetail
		PSALabels         map[string]string           `json:"psa_labels,omitempty"`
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
	}
	// NamespacePSAConfig 定义命名空间 Pod Security Admission 标签更新参数。
	NamespacePSAConfig struct {
		Enforce        *string `json:"enforce,omitempty"`
		EnforceVersion *string `json:"enforce_version,omitempty"`
		Audit          *string `json:"audit,omitempty"`
		AuditVersion   *string `json:"audit_version,omitempty"`
		Warn           *string `json:"warn,omitempty"`
		WarnVersion    *string `json:"warn_version,omitempty"`
	}
)

// GetClusterDiagnostics 对目标集群执行分项连通性探测、控制面健康检查、资源统计、证书过期检查与 Kubelet 版本偏差分析。
func GetClusterDiagnostics(ctx context.Context, c kubernetes.Interface, restCfg *rest.Config) (ClusterDiagnostics, error) {
	var dyn dynamic.Interface
	if restCfg != nil {
		dyn, _ = dynamic.NewForConfig(restCfg)
	}
	return GetClusterDiagnosticsWithDynamic(ctx, c, dyn, restCfg)
}

// GetClusterDiagnosticsWithDynamic 支持传入显式 Dynamic 客户端以执行集群诊断（便于复用缓存客户端或单元测试注入 Fake Dynamic Client）。
func GetClusterDiagnosticsWithDynamic(ctx context.Context, c kubernetes.Interface, dyn dynamic.Interface, restCfg *rest.Config) (ClusterDiagnostics, error) {
	if c == nil {
		return ClusterDiagnostics{}, errors.New("kubernetes client is nil")
	}
	diag := ClusterDiagnostics{
		CheckedAt:      time.Now(),
		ReadyzStatus:   "unknown",
		PodPhaseCounts: map[string]int32{"Running": 0, "Pending": 0, "Succeeded": 0, "Failed": 0, "Unknown": 0},
	}
	if restCfg != nil {
		diag.APIServerURL = strings.TrimRight(restCfg.Host, "/")
	}

	// 1. KubeConfig 客户端证书过期解析
	diag.CertExpiry = InspectClientCertExpiry(restCfg)

	// 2. TCP 与服务端 TLS 握手检查
	tcpCheck, tlsCheck := checkAPIServerTransport(ctx, restCfg)

	// 3. Auth & Discovery (/version)
	authStart := time.Now()
	verInfo, verErr := c.Discovery().ServerVersion()
	authLatency := max(time.Since(authStart).Milliseconds(), 1)
	authCheck := ConnectivityCheck{Key: "auth", Name: "API 身份认证", LatencyMs: authLatency}
	discCheck := ConnectivityCheck{Key: "discovery", Name: "API Discovery", LatencyMs: authLatency}
	switch {
	case verErr == nil && verInfo != nil:
		diag.KubernetesVersion = verInfo.GitVersion
		authCheck.Status, authCheck.Message = "ok", "凭据认证通过"
		discCheck.Status, discCheck.Message = "ok", fmt.Sprintf("Kubernetes %s", verInfo.GitVersion)
	case apierrors.IsUnauthorized(verErr):
		authCheck.Status, authCheck.Message = "error", fmt.Sprintf("认证失败 (401): %v", verErr)
		discCheck.Status, discCheck.Message = "error", "因认证失败无法读取版本信息"
	case apierrors.IsForbidden(verErr):
		authCheck.Status, authCheck.Message = "ok", "身份认证通过，但 Discovery 权限受限 (403)"
		discCheck.Status, discCheck.Message = "skipped", fmt.Sprintf("权限受限 (403): %v", verErr)
	default:
		authCheck.Status, authCheck.Message = "error", verErr.Error()
		discCheck.Status, discCheck.Message = "error", verErr.Error()
	}

	// 4. 并行执行 /readyz?verbose、资源列表探测、Metrics Server、Gateway API CRD 与 StorageClass 检查
	var (
		nodesList   *corev1.NodeList
		nsList      *corev1.NamespaceList
		podList     *corev1.PodList
		ksPods      *corev1.PodList
		ksDeploys   *appsv1.DeploymentList
		ksLeases    *coordinationv1.LeaseList
		scList      *storagev1.StorageClassList
		nodeMetrics NodeMetricsSnapshot
		crdList     []CRDSummary

		nodesErr, nsErr, podsErr, metricsErr, scErr, crdErr error
		nodesMs, nsMs, podsMs, metricsMs                    int64
		readyzStatus, readyzMsg                             string
		cpChecks                                            []ControlPlaneCheck
	)

	runParallel(
		func() {
			readyzStatus, readyzMsg, cpChecks = probeReadyzVerbose(ctx, c)
		},
		func() {
			t := time.Now()
			nodesList, nodesErr = c.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
			nodesMs = max(time.Since(t).Milliseconds(), 1)
		},
		func() {
			t := time.Now()
			nsList, nsErr = c.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
			nsMs = max(time.Since(t).Milliseconds(), 1)
		},
		func() {
			t := time.Now()
			podList, podsErr = c.CoreV1().Pods("").List(ctx, metav1.ListOptions{})
			podsMs = max(time.Since(t).Milliseconds(), 1)
		},
		func() {
			ksPods, _ = c.CoreV1().Pods("kube-system").List(ctx, metav1.ListOptions{})
		},
		func() {
			ksDeploys, _ = c.AppsV1().Deployments("kube-system").List(ctx, metav1.ListOptions{})
		},
		func() {
			ksLeases, _ = c.CoordinationV1().Leases("kube-system").List(ctx, metav1.ListOptions{})
		},
		func() {
			scList, scErr = c.StorageV1().StorageClasses().List(ctx, metav1.ListOptions{})
		},
		func() {
			if dyn == nil {
				return
			}
			t := time.Now()
			nodeMetrics, metricsErr = GetNodeMetrics(ctx, dyn)
			metricsMs = max(time.Since(t).Milliseconds(), 1)
		},
		func() {
			if dyn == nil {
				return
			}
			crdList, crdErr = ListCRDs(ctx, dyn)
		},
	)

	nodesCheck := evalListConnectivity("nodes_list", "节点列表读取", nodesMs, nodesErr, func() string {
		return fmt.Sprintf("共 %d 个节点", len(nodesList.Items))
	})
	nsCheck := evalListConnectivity("namespaces_list", "命名空间读取", nsMs, nsErr, func() string {
		return fmt.Sprintf("共 %d 个命名空间", len(nsList.Items))
	})
	podsCheck := evalListConnectivity("pods_list", "Pod 列表读取", podsMs, podsErr, func() string {
		return fmt.Sprintf("共 %d 个 Pod", len(podList.Items))
	})
	metricsCheck := ConnectivityCheck{Key: "metrics_server", Name: "Metrics Server", LatencyMs: metricsMs}
	switch {
	case dyn == nil:
		metricsCheck.Status, metricsCheck.Message = "skipped", "未提供 Dynamic 客户端，跳过 Metrics Server 探测"
	case metricsErr != nil:
		metricsCheck.Status, metricsCheck.Message = "error", metricsErr.Error()
	case nodeMetrics.Available:
		metricsCheck.Status, metricsCheck.Message = "ok", fmt.Sprintf("已采集 %d 个节点实时指标", len(nodeMetrics.Items))
	default:
		metricsCheck.Status, metricsCheck.Message = "skipped", "Metrics Server 未安装或暂无节点指标"
	}

	diag.Checks = []ConnectivityCheck{tcpCheck, tlsCheck, authCheck, discCheck, nodesCheck, nsCheck, podsCheck, metricsCheck}
	diag.ReadyzStatus = readyzStatus
	diag.ReadyzMessage = readyzMsg
	diag.ControlPlane = cpChecks
	diag.MetricsAvailable = nodeMetrics.Available

	// 5. 聚合节点、Pod、容量、Limits、扩展资源及版本偏差
	if nodesList != nil {
		var podsPtrs []*corev1.Pod
		if podList != nil {
			podsPtrs = slicePointers(podList.Items)
		}
		summaries := buildNodeSummaries(slicePointers(nodesList.Items), podsPtrs)
		extCap := make(map[string]resource.Quantity)
		extAlloc := make(map[string]resource.Quantity)
		extReq := make(map[string]resource.Quantity)
		versions := make([]string, 0, len(nodesList.Items))
		for i := range nodesList.Items {
			n := &nodesList.Items[i]
			versions = append(versions, n.Status.NodeInfo.KubeletVersion)
			diag.NodeCount++
			if isNodeReady(n) {
				diag.NodeReadyCount++
			} else {
				diag.UnreadyNodeCount++
			}
			if n.Spec.Unschedulable {
				diag.CordonedNodeCount++
			}
			diag.PodCapacity += n.Status.Allocatable.Pods().Value()
			diag.CPUCapacityMilli += n.Status.Capacity.Cpu().MilliValue()
			diag.CPUAllocatableMilli += n.Status.Allocatable.Cpu().MilliValue()
			diag.MemoryCapacityBytes += n.Status.Capacity.Memory().Value()
			diag.MemoryAllocatableBytes += n.Status.Allocatable.Memory().Value()
			addResourceQuantities(extCap, n.Status.Capacity)
			addResourceQuantities(extAlloc, n.Status.Allocatable)
		}
		for _, s := range summaries {
			diag.CPURequestedMilli += s.CPURequestedMilli
			diag.CPULimitMilli += s.CPULimitMilli
			diag.MemoryRequestedBytes += s.MemoryRequestedBytes
			diag.MemoryLimitBytes += s.MemoryLimitBytes
			for k, raw := range s.ExtendedRequested {
				if q, err := resource.ParseQuantity(raw); err == nil {
					cur := extReq[k]
					cur.Add(q)
					extReq[k] = cur
				}
			}
		}
		diag.ExtendedCapacity = quantitiesToStringMap(extCap)
		diag.ExtendedAllocatable = quantitiesToStringMap(extAlloc)
		diag.ExtendedRequested = quantitiesToStringMap(extReq)
		diag.KubeletSkew = evaluateKubeletSkew(versions)
	}

	if podList != nil {
		for i := range podList.Items {
			p := &podList.Items[i]
			diag.PodCount++
			phase := string(p.Status.Phase)
			if _, ok := diag.PodPhaseCounts[phase]; ok {
				diag.PodPhaseCounts[phase]++
			} else {
				diag.PodPhaseCounts["Unknown"]++
			}
		}
	}

	if nodeMetrics.Available {
		for _, m := range nodeMetrics.Items {
			diag.CPUUsedMilli += m.CPUMilli
			diag.MemoryUsedBytes += m.MemoryBytes
		}
	}

	// 6. 核心组件健康汇总
	diag.CoreComponents = buildCoreComponentsStatus(cpChecks, ksPods, ksDeploys, ksLeases, nodeMetrics, dyn != nil, crdList, crdErr, scList, scErr)

	// 7. 计算整体状态
	switch {
	case authCheck.Status == "error" || (discCheck.Status == "error" && nodesCheck.Status == "error"):
		diag.OverallStatus = "unreachable"
	case diag.UnreadyNodeCount > 0 || diag.ReadyzStatus == "degraded" || diag.CertExpiry.Expired || slices.ContainsFunc(diag.Checks, func(c ConnectivityCheck) bool { return c.Status == "error" }):
		diag.OverallStatus = "degraded"
	default:
		diag.OverallStatus = "healthy"
	}

	return diag, nil
}

// InspectClientCertExpiry 解析 KubeConfig 中的内联客户端 TLS 证书并返回有效期与 30 天预警信息。
func InspectClientCertExpiry(restCfg *rest.Config) CertExpiryInfo {
	if restCfg == nil || len(restCfg.TLSClientConfig.CertData) == 0 {
		return CertExpiryInfo{HasClientCert: false, Message: "当前集群未使用内联客户端 TLS 证书（可能使用 Token 或代理认证）"}
	}
	var earliest *x509.Certificate
	restBytes := restCfg.TLSClientConfig.CertData
	for len(restBytes) > 0 {
		var block *pem.Block
		block, restBytes = pem.Decode(restBytes)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			continue
		}
		if earliest == nil || cert.NotAfter.Before(earliest.NotAfter) {
			earliest = cert
		}
	}
	if earliest == nil {
		return CertExpiryInfo{HasClientCert: false, CertExpiryWarning: true, Message: "客户端证书 PEM 解析失败"}
	}
	notBefore := earliest.NotBefore
	notAfter := earliest.NotAfter
	now := time.Now()
	expired := now.After(notAfter)
	days := int(math.Floor(notAfter.Sub(now).Hours() / 24))
	warn := expired || days < certWarnDays
	msg := fmt.Sprintf("客户端证书有效期至 %s（剩余 %d 天）", notAfter.Format("2006-01-02"), days)
	if expired {
		msg = fmt.Sprintf("客户端证书已于 %s 过期，请尽快轮换 KubeConfig", notAfter.Format("2006-01-02"))
	} else if warn {
		msg = fmt.Sprintf("客户端证书将在 %d 天内到期（%s），建议提前轮换 KubeConfig", max(days, 0), notAfter.Format("2006-01-02"))
	}
	return CertExpiryInfo{
		HasClientCert:      true,
		Subject:            earliest.Subject.String(),
		Issuer:             earliest.Issuer.String(),
		NotBefore:          &notBefore,
		ClientCertNotAfter: &notAfter,
		DaysUntilExpiry:    days,
		Expired:            expired,
		CertExpiryWarning:  warn,
		Message:            msg,
	}
}

func checkAPIServerTransport(ctx context.Context, restCfg *rest.Config) (ConnectivityCheck, ConnectivityCheck) {
	tcp := ConnectivityCheck{Key: "apiserver_tcp", Name: "APIServer TCP 连通性"}
	tlsChk := ConnectivityCheck{Key: "tls_cert", Name: "服务端 TLS 证书"}
	if restCfg == nil || strings.TrimSpace(restCfg.Host) == "" {
		tcp.Status, tcp.Message = "skipped", "未提供 APIServer 地址，跳过 TCP 探测"
		tlsChk.Status, tlsChk.Message = "skipped", "未提供 APIServer 地址，跳过 TLS 探测"
		return tcp, tlsChk
	}
	u, err := url.Parse(restCfg.Host)
	if err != nil || u.Host == "" {
		tcp.Status, tcp.Message = "error", fmt.Sprintf("APIServer URL 非法: %q", restCfg.Host)
		tlsChk.Status, tlsChk.Message = "skipped", "APIServer URL 非法，跳过 TLS 探测"
		return tcp, tlsChk
	}
	hostPort := u.Host
	if _, _, splitErr := net.SplitHostPort(hostPort); splitErr != nil {
		port := cond(strings.EqualFold(u.Scheme, "https"), "443", "80")
		hostPort = net.JoinHostPort(u.Hostname(), port)
	}
	dialCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	dialFn := restCfg.Dial
	if dialFn == nil {
		dialFn = (&net.Dialer{Timeout: 2 * time.Second}).DialContext
	}
	t0 := time.Now()
	conn, err := dialFn(dialCtx, "tcp", hostPort)
	tcp.LatencyMs = max(time.Since(t0).Milliseconds(), 1)
	if err != nil {
		tcp.Status, tcp.Message = "error", err.Error()
		tlsChk.Status, tlsChk.Message = "skipped", "TCP 连接失败，跳过 TLS 握手探测"
		return tcp, tlsChk
	}
	_ = conn.Close()
	tcp.Status, tcp.Message = "ok", fmt.Sprintf("成功连接 %s", hostPort)

	if !strings.EqualFold(u.Scheme, "https") {
		tlsChk.Status, tlsChk.Message = "skipped", "非 HTTPS 协议，无需 TLS 校验"
		return tcp, tlsChk
	}
	tlsCtx, tlsCancel := context.WithTimeout(ctx, 2*time.Second)
	defer tlsCancel()
	t1 := time.Now()
	rawConn, err := dialFn(tlsCtx, "tcp", hostPort)
	if err != nil {
		tlsChk.LatencyMs = max(time.Since(t1).Milliseconds(), 1)
		tlsChk.Status, tlsChk.Message = "error", err.Error()
		return tcp, tlsChk
	}
	tlsConn := tls.Client(rawConn, &tls.Config{InsecureSkipVerify: true, ServerName: u.Hostname()}) //nolint:gosec // inspect peer cert details and verify manually against CAData below
	err = tlsConn.HandshakeContext(tlsCtx)
	tlsChk.LatencyMs = max(time.Since(t1).Milliseconds(), 1)
	state := tlsConn.ConnectionState()
	_ = tlsConn.Close()
	if err != nil {
		tlsChk.Status, tlsChk.Message = "error", fmt.Sprintf("TLS 握手失败: %v", err)
		return tcp, tlsChk
	}
	if len(state.PeerCertificates) == 0 {
		tlsChk.Status, tlsChk.Message = "warning", "未返回服务端 TLS 证书"
		return tcp, tlsChk
	}
	leaf := state.PeerCertificates[0]
	if !restCfg.Insecure && len(restCfg.CAData) > 0 {
		roots := x509.NewCertPool()
		if roots.AppendCertsFromPEM(restCfg.CAData) {
			inters := x509.NewCertPool()
			for _, c := range state.PeerCertificates[1:] {
				inters.AddCert(c)
			}
			if _, vErr := leaf.Verify(x509.VerifyOptions{DNSName: u.Hostname(), Roots: roots, Intermediates: inters}); vErr != nil {
				tlsChk.Status, tlsChk.Message = "error", fmt.Sprintf("服务端证书链校验失败: %v", vErr)
				return tcp, tlsChk
			}
		}
	}
	days := int(math.Floor(time.Until(leaf.NotAfter).Hours() / 24))
	switch {
	case time.Now().After(leaf.NotAfter):
		tlsChk.Status, tlsChk.Message = "error", fmt.Sprintf("服务端证书已于 %s 过期", leaf.NotAfter.Format("2006-01-02"))
	case days < certWarnDays:
		tlsChk.Status, tlsChk.Message = "warning", fmt.Sprintf("服务端证书将在 %d 天后到期（%s）", max(days, 0), leaf.NotAfter.Format("2006-01-02"))
	default:
		tlsChk.Status, tlsChk.Message = "ok", fmt.Sprintf("TLS 证书有效，到期时间 %s（剩余 %d 天）", leaf.NotAfter.Format("2006-01-02"), days)
	}
	return tcp, tlsChk
}

func evalListConnectivity(key, name string, latencyMs int64, err error, okMsg func() string) ConnectivityCheck {
	chk := ConnectivityCheck{Key: key, Name: name, LatencyMs: latencyMs}
	switch {
	case err == nil:
		chk.Status, chk.Message = "ok", okMsg()
	case apierrors.IsForbidden(err) || apierrors.IsNotFound(err):
		chk.Status, chk.Message = "skipped", fmt.Sprintf("权限受限或端点不可用: %v", err)
	default:
		chk.Status, chk.Message = "error", err.Error()
	}
	return chk
}

func probeReadyzVerbose(ctx context.Context, c kubernetes.Interface) (status, message string, checks []ControlPlaneCheck) {
	rc := c.Discovery().RESTClient()
	if rc == nil {
		return "unknown", "当前客户端不支持 /readyz 原始探测", nil
	}
	raw, err := rc.Get().AbsPath("/readyz").Param("verbose", "").DoRaw(ctx)
	return parseReadyzOutput(raw, err)
}

func parseReadyzOutput(raw []byte, err error) (status, message string, checks []ControlPlaneCheck) {
	if err != nil && len(raw) == 0 {
		switch {
		case apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err):
			return "skipped", fmt.Sprintf("无权访问 /readyz?verbose: %v", err), nil
		case apierrors.IsNotFound(err) || strings.Contains(err.Error(), "404"):
			return "unknown", "目标 APIServer 未暴露 /readyz?verbose 端点", nil
		default:
			return "unknown", fmt.Sprintf("探测 /readyz?verbose 失败: %v", err), nil
		}
	}
	lines := strings.Split(string(raw), "\n")
	hasFailure := false
	for _, line := range lines {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "[+]"):
			restLine := strings.TrimPrefix(line, "[+]")
			name, msg, _ := strings.Cut(restLine, " ")
			checks = append(checks, ControlPlaneCheck{Name: strings.TrimSpace(name), Status: "ok", Message: strings.TrimSpace(msg)})
		case strings.HasPrefix(line, "[-]"):
			hasFailure = true
			restLine := strings.TrimPrefix(line, "[-]")
			name, msg, _ := strings.Cut(restLine, " ")
			checks = append(checks, ControlPlaneCheck{Name: strings.TrimSpace(name), Status: "error", Message: strings.TrimSpace(msg)})
		}
	}
	if len(checks) == 0 && err != nil {
		if apierrors.IsForbidden(err) {
			return "skipped", "无权访问 /readyz?verbose", nil
		}
		if apierrors.IsNotFound(err) {
			return "unknown", "目标 APIServer 未暴露 /readyz?verbose 端点", nil
		}
		return "degraded", err.Error(), nil
	}
	if hasFailure || err != nil {
		return "degraded", "部分控制面健康检查未通过", checks
	}
	return "ok", fmt.Sprintf("全部 %d 项控制面健康检查通过", len(checks)), checks
}

func buildCoreComponentsStatus(
	cpChecks []ControlPlaneCheck,
	ksPods *corev1.PodList,
	ksDeploys *appsv1.DeploymentList,
	ksLeases *coordinationv1.LeaseList,
	nodeMetrics NodeMetricsSnapshot,
	hasDyn bool,
	crds []CRDSummary,
	crdErr error,
	scList *storagev1.StorageClassList,
	scErr error,
) []CoreComponentStatus {
	out := make([]CoreComponentStatus, 0, 7)

	// 1. etcd
	etcd := CoreComponentStatus{Key: "etcd", Name: "etcd"}
	var etcdMatched bool
	for _, chk := range cpChecks {
		if strings.Contains(strings.ToLower(chk.Name), "etcd") {
			etcdMatched = true
			if chk.Status == "ok" {
				etcd.Status, etcd.Message = "healthy", cmp.Or(chk.Message, "readyz etcd check passed")
			} else {
				etcd.Status, etcd.Message = "unhealthy", cmp.Or(chk.Message, "readyz etcd check failed")
				break
			}
		}
	}
	if !etcdMatched {
		etcd = inspectKubeSystemPodComponent("etcd", "etcd", ksPods, func(p *corev1.Pod) bool {
			return p.Labels["component"] == "etcd" || strings.HasPrefix(p.Name, "etcd-")
		}, "受管控制面或未暴露 etcd Pod")
	}
	out = append(out, etcd)

	// 2. kube-scheduler
	out = append(out, inspectControlPlaneLeaderOrPod("kube-scheduler", "kube-scheduler", "kube-scheduler", ksPods, ksLeases, func(p *corev1.Pod) bool {
		return p.Labels["component"] == "kube-scheduler" || p.Labels["k8s-app"] == "kube-scheduler" || strings.HasPrefix(p.Name, "kube-scheduler-")
	}))

	// 3. kube-controller-manager
	out = append(out, inspectControlPlaneLeaderOrPod("kube-controller-manager", "kube-controller-manager", "kube-controller-manager", ksPods, ksLeases, func(p *corev1.Pod) bool {
		return p.Labels["component"] == "kube-controller-manager" || p.Labels["k8s-app"] == "kube-controller-manager" || strings.HasPrefix(p.Name, "kube-controller-manager-")
	}))

	// 4. CoreDNS
	coredns := CoreComponentStatus{Key: "coredns", Name: "CoreDNS"}
	if ksDeploys != nil {
		for i := range ksDeploys.Items {
			d := &ksDeploys.Items[i]
			if d.Name == "coredns" || d.Name == "kube-dns" || d.Labels["k8s-app"] == "kube-dns" {
				desired := int32(1)
				if d.Spec.Replicas != nil {
					desired = *d.Spec.Replicas
				}
				switch {
				case desired == 0:
					coredns.Status, coredns.Message = "unhealthy", "副本数被缩容至 0"
				case d.Status.ReadyReplicas >= desired:
					coredns.Status, coredns.Message = "healthy", fmt.Sprintf("%d/%d 副本就绪", d.Status.ReadyReplicas, desired)
				case d.Status.ReadyReplicas > 0:
					coredns.Status, coredns.Message = "degraded", fmt.Sprintf("%d/%d 副本就绪", d.Status.ReadyReplicas, desired)
				default:
					coredns.Status, coredns.Message = "unhealthy", fmt.Sprintf("0/%d 副本就绪", desired)
				}
				break
			}
		}
	}
	if coredns.Status == "" {
		coredns = inspectKubeSystemPodComponent("coredns", "CoreDNS", ksPods, func(p *corev1.Pod) bool {
			return p.Labels["k8s-app"] == "kube-dns" || strings.HasPrefix(p.Name, "coredns") || strings.HasPrefix(p.Name, "kube-dns")
		}, "未发现 CoreDNS/kube-dns 工作负载")
	}
	out = append(out, coredns)

	// 5. Metrics Server
	ms := CoreComponentStatus{Key: "metrics-server", Name: "Metrics Server"}
	switch {
	case nodeMetrics.Available:
		ms.Status, ms.Message = "healthy", fmt.Sprintf("已采集 %d 个节点实时指标", len(nodeMetrics.Items))
	case hasDeployInList(ksDeploys, "metrics-server"):
		ms.Status, ms.Message = "degraded", "已部署 metrics-server，但 metrics.k8s.io 暂不可用"
	case !hasDyn:
		ms.Status, ms.Message = "unknown", "未配置 Dynamic 客户端，无法检测 Metrics Server"
	default:
		ms.Status, ms.Message = "not_installed", "未安装 Metrics Server"
	}
	out = append(out, ms)

	// 6. Gateway API
	gw := CoreComponentStatus{Key: "gateway-api", Name: "Gateway API"}
	switch {
	case !hasDyn:
		gw.Status, gw.Message = "unknown", "未配置 Dynamic 客户端，无法检测 Gateway API CRD"
	case crdErr != nil:
		gw.Status, gw.Message = "unknown", fmt.Sprintf("CRD 读取受限: %v", crdErr)
	default:
		caps := DetectGatewayAPICapabilities(crds)
		if caps.Installed {
			gw.Status = "healthy"
			gw.Version = cmp.Or(caps.GatewayVersion, caps.HTTPRouteVersion, caps.GatewayClassVersion)
			gw.Message = fmt.Sprintf("GatewayClass=%s Gateway=%s HTTPRoute=%s", cmp.Or(caps.GatewayClassVersion, "-"), cmp.Or(caps.GatewayVersion, "-"), cmp.Or(caps.HTTPRouteVersion, "-"))
		} else {
			gw.Status, gw.Message = "not_installed", "集群未安装 Gateway API CRD"
		}
	}
	out = append(out, gw)

	// 7. Default StorageClass
	dsc := CoreComponentStatus{Key: "default-storageclass", Name: "默认 StorageClass"}
	switch {
	case scErr != nil:
		dsc.Status, dsc.Message = "unknown", fmt.Sprintf("StorageClass 读取失败: %v", scErr)
	case scList != nil:
		var defaults []string
		for i := range scList.Items {
			sc := &scList.Items[i]
			if sc.Annotations["storageclass.kubernetes.io/is-default-class"] == "true" || sc.Annotations["storageclass.beta.kubernetes.io/is-default-class"] == "true" {
				defaults = append(defaults, sc.Name)
			}
		}
		if len(defaults) > 0 {
			dsc.Status, dsc.Message = "healthy", strings.Join(defaults, ", ")
		} else {
			dsc.Status, dsc.Message = "not_installed", fmt.Sprintf("共 %d 个 StorageClass，但未设置默认类", len(scList.Items))
		}
	default:
		dsc.Status, dsc.Message = "unknown", "无法获取 StorageClass 列表"
	}
	out = append(out, dsc)

	return out
}

func hasDeployInList(list *appsv1.DeploymentList, name string) bool {
	if list == nil {
		return false
	}
	for i := range list.Items {
		if list.Items[i].Name == name {
			return true
		}
	}
	return false
}

func inspectKubeSystemPodComponent(key, name string, ksPods *corev1.PodList, match func(*corev1.Pod) bool, missingMsg string) CoreComponentStatus {
	st := CoreComponentStatus{Key: key, Name: name}
	if ksPods == nil {
		st.Status, st.Message = "unknown", missingMsg
		return st
	}
	var total, ready int
	for i := range ksPods.Items {
		p := &ksPods.Items[i]
		if !match(p) {
			continue
		}
		total++
		if isPodReady(p) {
			ready++
		}
	}
	if total == 0 {
		st.Status, st.Message = "unknown", missingMsg
		return st
	}
	if ready == total {
		st.Status, st.Message = "healthy", fmt.Sprintf("%d/%d Pod 就绪", ready, total)
	} else if ready > 0 {
		st.Status, st.Message = "degraded", fmt.Sprintf("%d/%d Pod 就绪", ready, total)
	} else {
		st.Status, st.Message = "unhealthy", fmt.Sprintf("0/%d Pod 就绪", total)
	}
	return st
}

func inspectControlPlaneLeaderOrPod(key, name, leaseName string, ksPods *corev1.PodList, ksLeases *coordinationv1.LeaseList, matchPod func(*corev1.Pod) bool) CoreComponentStatus {
	st := inspectKubeSystemPodComponent(key, name, ksPods, matchPod, "")
	if st.Status != "unknown" {
		return st
	}
	if ksLeases != nil {
		for i := range ksLeases.Items {
			l := &ksLeases.Items[i]
			if l.Name == leaseName {
				holder := derefOr(l.Spec.HolderIdentity, "")
				if l.Spec.RenewTime != nil && time.Since(l.Spec.RenewTime.Time) < 2*time.Minute {
					return CoreComponentStatus{Key: key, Name: name, Status: "healthy", Message: fmt.Sprintf("Leader Lease 活跃 (%s)", cmp.Or(holder, leaseName))}
				}
				return CoreComponentStatus{Key: key, Name: name, Status: "degraded", Message: "Leader Lease 租约已过期"}
			}
		}
	}
	st.Status, st.Message = "unknown", fmt.Sprintf("受管控制面或未暴露 %s 状态", name)
	return st
}

func isPodReady(pod *corev1.Pod) bool {
	if pod == nil || pod.Status.Phase != corev1.PodRunning {
		return false
	}
	return slices.ContainsFunc(pod.Status.Conditions, func(c corev1.PodCondition) bool {
		return c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue
	})
}

func addResourceQuantities(dst map[string]resource.Quantity, list corev1.ResourceList) {
	for k, q := range list {
		if isStandardNodeResource(k) || q.Sign() <= 0 {
			continue
		}
		cur := dst[string(k)]
		cur.Add(q)
		dst[string(k)] = cur
	}
}

func quantitiesToStringMap(src map[string]resource.Quantity) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for k, q := range src {
		if q.Sign() > 0 {
			out[k] = q.String()
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func parseKubeletMajorMinor(ver string) (major, minor int, ok bool) {
	m := kubeletVerRegex.FindStringSubmatch(strings.TrimSpace(ver))
	if len(m) != 3 {
		return 0, 0, false
	}
	maj, err1 := strconv.Atoi(m[1])
	minV, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return maj, minV, true
}

func evaluateKubeletSkew(rawVersions []string) KubeletSkewInfo {
	seen := make(map[string]bool)
	versions := make([]string, 0, len(rawVersions))
	for _, v := range rawVersions {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			versions = append(versions, v)
		}
	}
	if len(versions) == 0 {
		return KubeletSkewInfo{Versions: []string{}, Message: "暂无节点 Kubelet 版本信息"}
	}
	slices.SortFunc(versions, func(a, b string) int {
		amaj, amin, aok := parseKubeletMajorMinor(a)
		bmaj, bmin, bok := parseKubeletMajorMinor(b)
		if aok && bok {
			if c := cmp.Compare(amaj, bmaj); c != 0 {
				return c
			}
			if c := cmp.Compare(amin, bmin); c != 0 {
				return c
			}
		}
		return cmp.Compare(a, b)
	})
	minVer, maxVer := versions[0], versions[len(versions)-1]
	minMaj, minMin, ok1 := parseKubeletMajorMinor(minVer)
	maxMaj, maxMin, ok2 := parseKubeletMajorMinor(maxVer)
	minorSkew := 0
	if ok1 && ok2 {
		if maxMaj == minMaj {
			minorSkew = maxMin - minMin
		} else {
			minorSkew = (maxMaj-minMaj)*100 + (maxMin - minMin)
		}
	}
	hasSkew := minorSkew > 0
	var msg string
	switch {
	case minorSkew > 2:
		msg = fmt.Sprintf("检测到显著 Kubelet 次版本偏差（%s -> %s，相差 %d 个次版本），超出 Kubernetes 官方兼容窗口", minVer, maxVer, minorSkew)
	case minorSkew > 0:
		msg = fmt.Sprintf("存在跨次版本节点（%s ~ %s，相差 %d 个次版本）", minVer, maxVer, minorSkew)
	case len(versions) > 1:
		msg = fmt.Sprintf("所有节点处于同一次版本但补丁版本不同（%s ~ %s）", minVer, maxVer)
	default:
		msg = fmt.Sprintf("所有节点 Kubelet 版本一致（%s）", minVer)
	}
	return KubeletSkewInfo{
		Versions:   versions,
		MinVersion: minVer,
		MaxVersion: maxVer,
		MinorSkew:  minorSkew,
		HasSkew:    hasSkew,
		Message:    msg,
	}
}

// PreviewNodeDrain 在不实际修改集群的情况下预检节点排空（Drain）受影响的 Pod 与匹配的 PDB。
func PreviewNodeDrain(ctx context.Context, c kubernetes.Interface, nodeName string) (NodeDrainPreview, error) {
	if nodeName = strings.TrimSpace(nodeName); nodeName == "" {
		return NodeDrainPreview{}, errors.New("node name is required")
	}
	var (
		nodeObj *corev1.Node
		pods    []corev1.Pod
		pdbList *policyv1.PodDisruptionBudgetList
		nErr    error
		pErr    error
		pdbErr  error
	)
	runParallel(
		func() { nodeObj, nErr = c.CoreV1().Nodes().Get(ctx, nodeName, metav1.GetOptions{}) },
		func() { pods, pErr = listPodsOnNode(ctx, c, nodeName) },
		func() {
			pdbList, pdbErr = c.PolicyV1().PodDisruptionBudgets(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
		},
	)
	if err := cmp.Or(nErr, pErr); err != nil {
		return NodeDrainPreview{}, err
	}
	if pdbErr != nil && !apierrors.IsForbidden(pdbErr) && !apierrors.IsNotFound(pdbErr) {
		return NodeDrainPreview{}, pdbErr
	}

	pdbsByNS := make(map[string][]policyv1.PodDisruptionBudget)
	if pdbList != nil {
		for i := range pdbList.Items {
			pdb := pdbList.Items[i]
			pdbsByNS[pdb.Namespace] = append(pdbsByNS[pdb.Namespace], pdb)
		}
	}

	preview := NodeDrainPreview{
		Node:          nodeName,
		Unschedulable: nodeObj.Spec.Unschedulable,
		MatchingPDBs:  make([]NodeDrainPDBInfo, 0),
		Pods:          make([]NodeDrainPodImpact, 0, len(pods)),
		Warnings:      make([]string, 0),
	}
	seenPDBs := make(map[string]bool)

	for i := range pods {
		pod := &pods[i]
		owner := metav1.GetControllerOf(pod)
		var ownerKind, ownerName string
		if owner != nil {
			ownerKind, ownerName = owner.Kind, owner.Name
		}
		usesEmptyDir := slices.ContainsFunc(pod.Spec.Volumes, func(v corev1.Volume) bool { return v.EmptyDir != nil })
		impact := NodeDrainPodImpact{
			Namespace:    pod.Namespace,
			Name:         pod.Name,
			Phase:        string(pod.Status.Phase),
			OwnerKind:    ownerKind,
			OwnerName:    ownerName,
			UsesEmptyDir: usesEmptyDir,
		}

		switch {
		case isPodTerminated(pod):
			impact.Category = "terminated"
			impact.WillEvict = false
			impact.Note = "已终止 Pod，排空时自动跳过"
		case pod.Annotations[corev1.MirrorPodAnnotationKey] != "":
			impact.Category = "mirror"
			impact.IsMirror = true
			impact.WillEvict = false
			impact.Note = "静态/Mirror Pod 不受 API 驱逐控制，将自动跳过"
			preview.MirrorPods++
		case owner != nil && owner.Kind == "DaemonSet":
			impact.Category = "daemonset"
			impact.IsDaemonSet = true
			impact.RequiresIgnoreDaemonSets = true
			impact.WillEvict = false
			impact.Note = "DaemonSet 托管 Pod，需开启 ignore_daemonsets"
			preview.DaemonSetPods++
		default:
			impact.WillEvict = true
			if owner == nil {
				impact.Category = "unmanaged"
				impact.IsUnmanaged = true
				impact.RequiresForce = true
				impact.Note = "无控制器托管的孤立 Pod，需开启 force"
				preview.UnmanagedPods++
			} else {
				impact.Category = "evictable"
			}
			if usesEmptyDir {
				impact.RequiresDeleteEmptyDir = true
				preview.EmptyDirPods++
				if impact.Note == "" {
					impact.Note = "挂载了 emptyDir 临时卷，需开启 delete_emptydir_data"
				} else {
					impact.Note += "；且挂载了 emptyDir 临时卷"
				}
			}
			preview.EvictablePods++
		}

		if impact.WillEvict {
			for _, pdb := range pdbsByNS[pod.Namespace] {
				if pdb.Spec.Selector == nil {
					continue
				}
				sel, err := metav1.LabelSelectorAsSelector(pdb.Spec.Selector)
				if err != nil || !sel.Matches(labels.Set(pod.Labels)) {
					continue
				}
				impact.MatchingPDBs = append(impact.MatchingPDBs, pdb.Name)
				blocked := pdb.Status.DisruptionsAllowed <= 0
				if blocked {
					impact.PDBBlocked = true
				}
				key := pdb.Namespace + "/" + pdb.Name
				if !seenPDBs[key] {
					seenPDBs[key] = true
					preview.MatchingPDBs = append(preview.MatchingPDBs, NodeDrainPDBInfo{
						Namespace:          pdb.Namespace,
						Name:               pdb.Name,
						DisruptionsAllowed: pdb.Status.DisruptionsAllowed,
						CurrentHealthy:     pdb.Status.CurrentHealthy,
						DesiredHealthy:     pdb.Status.DesiredHealthy,
						Blocked:            blocked,
					})
				}
			}
			if impact.PDBBlocked {
				preview.PDBBlockedPods++
			}
		}
		preview.Pods = append(preview.Pods, impact)
	}
	preview.TotalPods = len(preview.Pods)

	slices.SortFunc(preview.Pods, func(a, b NodeDrainPodImpact) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
	slices.SortFunc(preview.MatchingPDBs, func(a, b NodeDrainPDBInfo) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})

	if preview.DaemonSetPods > 0 {
		preview.Warnings = append(preview.Warnings, fmt.Sprintf("存在 %d 个 DaemonSet Pod，排空时需勾选忽略 DaemonSet", preview.DaemonSetPods))
	}
	if preview.EmptyDirPods > 0 {
		preview.Warnings = append(preview.Warnings, fmt.Sprintf("存在 %d 个使用 emptyDir 本地临时存储的 Pod，驱逐将清除其本地数据", preview.EmptyDirPods))
	}
	if preview.UnmanagedPods > 0 {
		preview.Warnings = append(preview.Warnings, fmt.Sprintf("存在 %d 个无控制器托管的孤立 Pod，需勾选强制驱逐", preview.UnmanagedPods))
	}
	if preview.PDBBlockedPods > 0 {
		preview.Warnings = append(preview.Warnings, fmt.Sprintf("存在 %d 个 Pod 受 PodDisruptionBudget 保护（当前允许中断数为 0），排空可能会等待或超时", preview.PDBBlockedPods))
	}
	return preview, nil
}

// ApplyNodeYAML 严格校验并更新单个 Node 资源 YAML（支持 dryRun 预检）。
func ApplyNodeYAML(ctx context.Context, c kubernetes.Interface, nodeName, rawYAML string, dryRun bool) (NodeDetail, error) {
	nodeName = strings.TrimSpace(nodeName)
	trimmed := strings.TrimSpace(rawYAML)
	if nodeName == "" || trimmed == "" {
		return NodeDetail{}, ErrInvalidYAMLPayload
	}
	var raw corev1.Node
	if err := yaml.UnmarshalStrict([]byte(trimmed), &raw); err != nil {
		return NodeDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
	}
	if err := verifyTargetIdentity(raw.Kind, "Node", raw.Name, raw.Namespace, nodeName, ""); err != nil {
		return NodeDetail{}, err
	}
	raw.SetManagedFields(nil)
	if raw.ResourceVersion == "" {
		cur, err := c.CoreV1().Nodes().Get(ctx, nodeName, metav1.GetOptions{})
		if err != nil {
			return NodeDetail{}, err
		}
		raw.SetResourceVersion(cur.GetResourceVersion())
	}
	var opts metav1.UpdateOptions
	if dryRun {
		opts.DryRun = []string{metav1.DryRunAll}
	}
	updated, err := c.CoreV1().Nodes().Update(ctx, &raw, opts)
	if err != nil {
		return NodeDetail{}, err
	}
	if !dryRun {
		return GetNode(ctx, c, nodeName)
	}
	pods, _ := listPodsOnNode(ctx, c, nodeName)
	return buildNodeDetailFromObject(updated, pods)
}

func buildNodeDetailFromObject(node *corev1.Node, pods []corev1.Pod) (NodeDetail, error) {
	rawYAML, err := marshalCleanYAML(node, "v1", "Node")
	if err != nil {
		return NodeDetail{}, err
	}
	podPtrs := slicePointers(pods)
	summary := buildNodeSummaries([]*corev1.Node{node}, podPtrs)[0]
	addresses := make([]NodeAddress, 0, len(node.Status.Addresses))
	var externalIP, hostname string
	for _, a := range node.Status.Addresses {
		addresses = append(addresses, NodeAddress{Type: string(a.Type), Address: a.Address})
		switch a.Type {
		case corev1.NodeExternalIP:
			externalIP = cmp.Or(externalIP, a.Address)
		case corev1.NodeHostName:
			hostname = cmp.Or(hostname, a.Address)
		}
	}
	podCIDRs := slices.Clone(node.Spec.PodCIDRs)
	if len(podCIDRs) == 0 && node.Spec.PodCIDR != "" {
		podCIDRs = []string{node.Spec.PodCIDR}
	} else if podCIDRs == nil {
		podCIDRs = []string{}
	}
	conditions := mapSlice(node.Status.Conditions, func(condItem *corev1.NodeCondition) NodeCondition {
		return NodeCondition{
			Type:               string(condItem.Type),
			Status:             string(condItem.Status),
			Reason:             condItem.Reason,
			Message:            condItem.Message,
			LastHeartbeatTime:  condItem.LastHeartbeatTime.Time,
			LastTransitionTime: condItem.LastTransitionTime.Time,
		}
	})
	images := make([]NodeImage, 0, len(node.Status.Images))
	for i := range node.Status.Images {
		raw := node.Status.Images[i]
		names := make([]string, 0, len(raw.Names))
		var digests []string
		for _, n := range raw.Names {
			n = strings.TrimSpace(n)
			if n == "" {
				continue
			}
			if strings.Contains(n, "@sha256:") {
				digests = append(digests, n)
			} else {
				names = append(names, n)
			}
		}
		names = append(names, digests...)
		if len(names) > 0 {
			images = append(images, NodeImage{Names: names, SizeBytes: raw.SizeBytes})
		}
	}
	slices.SortFunc(images, func(a, b NodeImage) int {
		return cmp.Or(cmp.Compare(b.SizeBytes, a.SizeBytes), cmp.Compare(a.Names[0], b.Names[0]))
	})
	ni := node.Status.NodeInfo
	return NodeDetail{
		NodeSummary:                   summary,
		ExternalIP:                    externalIP,
		Hostname:                      hostname,
		Addresses:                     addresses,
		PodCIDR:                       node.Spec.PodCIDR,
		PodCIDRs:                      podCIDRs,
		ProviderID:                    node.Spec.ProviderID,
		MachineID:                     ni.MachineID,
		SystemUUID:                    ni.SystemUUID,
		BootID:                        ni.BootID,
		EphemeralStorageCapacityBytes: node.Status.Capacity.StorageEphemeral().Value(),
		EphemeralStorageAllocBytes:    node.Status.Allocatable.StorageEphemeral().Value(),
		Conditions:                    conditions,
		Images:                        images,
		YAML:                          rawYAML,
	}, nil
}

// ExtractNamespacePSALabels 提取命名空间标签中的 Pod Security Admission (pod-security.kubernetes.io/*) 配置。
func ExtractNamespacePSALabels(lbls map[string]string) map[string]string {
	var out map[string]string
	for k, v := range lbls {
		if strings.HasPrefix(k, PSALabelPrefix) {
			if out == nil {
				out = make(map[string]string)
			}
			out[k] = v
		}
	}
	return out
}

func resourceListToStringMap(rl corev1.ResourceList) map[string]string {
	if len(rl) == 0 {
		return nil
	}
	out := make(map[string]string, len(rl))
	for k, q := range rl {
		out[string(k)] = q.String()
	}
	return out
}

// ListAllLimitRanges 解析命名空间下全部 LimitRange 对象的所有条目的上下限与默认规则。
func ListAllLimitRanges(limits []corev1.LimitRange) []LimitRangeItem {
	if len(limits) == 0 {
		return nil
	}
	sorted := slices.Clone(limits)
	slices.SortFunc(sorted, func(a, b corev1.LimitRange) int { return cmp.Compare(a.Name, b.Name) })
	out := make([]LimitRangeItem, 0, len(sorted))
	for i := range sorted {
		lr := &sorted[i]
		for _, item := range lr.Spec.Limits {
			out = append(out, LimitRangeItem{
				LimitRangeName:       lr.Name,
				Type:                 string(item.Type),
				Default:              resourceListToStringMap(item.Default),
				DefaultRequest:       resourceListToStringMap(item.DefaultRequest),
				Min:                  resourceListToStringMap(item.Min),
				Max:                  resourceListToStringMap(item.Max),
				MaxLimitRequestRatio: resourceListToStringMap(item.MaxLimitRequestRatio),
			})
		}
	}
	return out
}

// SummarizeAllResourceQuotas 全面汇总命名空间下所有 ResourceQuota 的算力、存储、GPU、对象数量与 Scopes。
func SummarizeAllResourceQuotas(quotas []corev1.ResourceQuota) ExtendedQuotaSummary {
	if len(quotas) == 0 {
		return ExtendedQuotaSummary{}
	}
	ext := ExtendedQuotaSummary{Usage: summarizeQuotas(quotas)}
	type countAgg struct {
		hard int64
		used int64
	}
	type extQuotaAgg struct {
		hard    resource.Quantity
		hasHard bool
		used    resource.Quantity
		hasUsed bool
	}
	objCounts := make(map[string]*countAgg)
	extQuotas := make(map[string]*extQuotaAgg)
	scopeSet := make(map[string]bool)

	for i := range quotas {
		q := &quotas[i]
		for _, sc := range q.Spec.Scopes {
			if s := string(sc); s != "" {
				scopeSet[s] = true
			}
		}
		hard := cond(len(q.Status.Hard) > 0, q.Status.Hard, q.Spec.Hard)
		used := q.Status.Used

		if stHard := qtyLookup(hard, false, corev1.ResourceRequestsStorage, corev1.ResourceStorage); stHard > 0 && (ext.StorageLimitBytes <= 0 || stHard < ext.StorageLimitBytes) {
			ext.StorageLimitBytes = stHard
			ext.StorageLimit = cmp.Or(quantityString(hard, corev1.ResourceRequestsStorage), quantityString(hard, corev1.ResourceStorage))
		}
		if stUsed := qtyLookup(used, false, corev1.ResourceRequestsStorage, corev1.ResourceStorage); stUsed > ext.StorageUsedBytes {
			ext.StorageUsedBytes = stUsed
			ext.StorageUsed = cmp.Or(quantityString(used, corev1.ResourceRequestsStorage), quantityString(used, corev1.ResourceStorage))
		}

		gpuKeys := []corev1.ResourceName{"requests.nvidia.com/gpu", "limits.nvidia.com/gpu", "nvidia.com/gpu"}
		if gHard := qtyLookup(hard, false, gpuKeys...); gHard > 0 && (ext.GPULimit <= 0 || gHard < ext.GPULimit) {
			ext.GPULimit = gHard
		}
		if gUsed := qtyLookup(used, false, gpuKeys...); gUsed > ext.GPUUsed {
			ext.GPUUsed = gUsed
		}

		for resName, qty := range hard {
			if isObjectCountQuotaResource(resName) {
				k := string(resName)
				agg := objCounts[k]
				if agg == nil {
					agg = &countAgg{}
					objCounts[k] = agg
				}
				if val := qty.Value(); val > 0 && (agg.hard <= 0 || val < agg.hard) {
					agg.hard = val
				}
				continue
			}
			if !isStandardQuotaResource(resName) && qty.Sign() > 0 {
				k := string(resName)
				agg := extQuotas[k]
				if agg == nil {
					agg = &extQuotaAgg{}
					extQuotas[k] = agg
				}
				if !agg.hasHard || qty.Cmp(agg.hard) < 0 {
					agg.hard = qty.DeepCopy()
					agg.hasHard = true
				}
			}
		}
		for resName, qty := range used {
			if isObjectCountQuotaResource(resName) {
				k := string(resName)
				agg := objCounts[k]
				if agg == nil {
					agg = &countAgg{}
					objCounts[k] = agg
				}
				agg.used = max(agg.used, qty.Value())
				continue
			}
			if !isStandardQuotaResource(resName) {
				k := string(resName)
				agg := extQuotas[k]
				if agg == nil {
					agg = &extQuotaAgg{}
					extQuotas[k] = agg
				}
				if !agg.hasUsed || qty.Cmp(agg.used) > 0 {
					agg.used = qty.DeepCopy()
					agg.hasUsed = true
				}
			}
		}
	}

	if ext.StorageLimitBytes > 0 && ext.StorageUsed == "" {
		ext.StorageUsed = "0"
	}
	if len(objCounts) > 0 {
		keys := sortedMapKeys(objCounts)
		ext.ObjectCounts = make([]NamespaceObjectCountQuota, 0, len(keys))
		for _, k := range keys {
			ext.ObjectCounts = append(ext.ObjectCounts, NamespaceObjectCountQuota{
				Resource: k,
				Hard:     objCounts[k].hard,
				Used:     objCounts[k].used,
			})
		}
	}
	if len(extQuotas) > 0 {
		keys := sortedMapKeys(extQuotas)
		ext.ExtendedQuotas = make([]NamespaceExtendedQuota, 0, len(keys))
		for _, k := range keys {
			agg := extQuotas[k]
			if !agg.hasHard {
				continue
			}
			usedStr := "0"
			if agg.hasUsed {
				usedStr = agg.used.String()
			}
			ext.ExtendedQuotas = append(ext.ExtendedQuotas, NamespaceExtendedQuota{
				Resource: k,
				Hard:     agg.hard.String(),
				Used:     usedStr,
			})
		}
	}
	if len(scopeSet) > 0 {
		ext.QuotaScopes = sortedMapKeys(scopeSet)
	}
	return ext
}

func isManagedCoreQuotaKey(name corev1.ResourceName) bool {
	switch name {
	case corev1.ResourceRequestsCPU, corev1.ResourceLimitsCPU,
		corev1.ResourceRequestsMemory, corev1.ResourceLimitsMemory,
		corev1.ResourcePods:
		return true
	default:
		return false
	}
}

func isStandardQuotaResource(name corev1.ResourceName) bool {
	switch name {
	case corev1.ResourceCPU, corev1.ResourceRequestsCPU, corev1.ResourceLimitsCPU,
		corev1.ResourceMemory, corev1.ResourceRequestsMemory, corev1.ResourceLimitsMemory,
		corev1.ResourcePods,
		corev1.ResourceStorage, corev1.ResourceRequestsStorage:
		return true
	default:
		return false
	}
}

func isObjectCountQuotaResource(name corev1.ResourceName) bool {
	s := string(name)
	if strings.HasPrefix(s, "count/") {
		return true
	}
	switch name {
	case corev1.ResourceServices, corev1.ResourceServicesLoadBalancers, corev1.ResourceServicesNodePorts,
		corev1.ResourceConfigMaps, corev1.ResourceSecrets, corev1.ResourcePersistentVolumeClaims,
		corev1.ResourceReplicationControllers, corev1.ResourceQuotas:
		return true
	default:
		return false
	}
}

// BuildNamespaceResourceSummary 并行统计命名空间下各类工作负载、网络、存储与配置资源的数量与异常数。
func BuildNamespaceResourceSummary(ctx context.Context, c kubernetes.Interface, ns string) (NamespaceResourceSummary, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return NamespaceResourceSummary{}, err
	}
	var (
		deps   *appsv1.DeploymentList
		stss   *appsv1.StatefulSetList
		dss    *appsv1.DaemonSetList
		jobs   *batchv1.JobList
		cjs    *batchv1.CronJobList
		pods   *corev1.PodList
		svcs   *corev1.ServiceList
		pvcs   *corev1.PersistentVolumeClaimList
		secs   *corev1.SecretList
		cms    *corev1.ConfigMapList
		podErr error
	)
	runParallel(
		func() { deps, _ = c.AppsV1().Deployments(ns).List(ctx, metav1.ListOptions{}) },
		func() { stss, _ = c.AppsV1().StatefulSets(ns).List(ctx, metav1.ListOptions{}) },
		func() { dss, _ = c.AppsV1().DaemonSets(ns).List(ctx, metav1.ListOptions{}) },
		func() { jobs, _ = c.BatchV1().Jobs(ns).List(ctx, metav1.ListOptions{}) },
		func() { cjs, _ = c.BatchV1().CronJobs(ns).List(ctx, metav1.ListOptions{}) },
		func() { pods, podErr = c.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{}) },
		func() { svcs, _ = c.CoreV1().Services(ns).List(ctx, metav1.ListOptions{}) },
		func() { pvcs, _ = c.CoreV1().PersistentVolumeClaims(ns).List(ctx, metav1.ListOptions{}) },
		func() { secs, _ = c.CoreV1().Secrets(ns).List(ctx, metav1.ListOptions{}) },
		func() { cms, _ = c.CoreV1().ConfigMaps(ns).List(ctx, metav1.ListOptions{}) },
	)
	if podErr != nil && !apierrors.IsForbidden(podErr) && !apierrors.IsNotFound(podErr) {
		return NamespaceResourceSummary{}, podErr
	}
	var sum NamespaceResourceSummary
	if deps != nil {
		sum.Deployments.Total = len(deps.Items)
		for i := range deps.Items {
			d := &deps.Items[i]
			desired := derefOr(d.Spec.Replicas, 1)
			if desired > 0 && (d.Status.ReadyReplicas < desired || d.Status.UnavailableReplicas > 0) {
				sum.Deployments.Abnormal++
			}
		}
	}
	if stss != nil {
		sum.StatefulSets.Total = len(stss.Items)
		for i := range stss.Items {
			s := &stss.Items[i]
			desired := derefOr(s.Spec.Replicas, 1)
			if desired > 0 && s.Status.ReadyReplicas < desired {
				sum.StatefulSets.Abnormal++
			}
		}
	}
	if dss != nil {
		sum.DaemonSets.Total = len(dss.Items)
		for i := range dss.Items {
			ds := &dss.Items[i]
			if ds.Status.DesiredNumberScheduled > 0 && (ds.Status.NumberUnavailable > 0 || ds.Status.NumberReady < ds.Status.DesiredNumberScheduled) {
				sum.DaemonSets.Abnormal++
			}
		}
	}
	if jobs != nil {
		sum.Jobs.Total = len(jobs.Items)
		for i := range jobs.Items {
			if jobs.Items[i].Status.Failed > 0 {
				sum.Jobs.Abnormal++
			}
		}
	}
	if cjs != nil {
		sum.CronJobs.Total = len(cjs.Items)
	}
	if pods != nil {
		sum.Pods.Total = len(pods.Items)
		for i := range pods.Items {
			p := &pods.Items[i]
			st := computePodDisplayStatus(p)
			if st != "Running" && st != "Completed" && st != "Succeeded" {
				sum.Pods.Abnormal++
			}
		}
	}
	if svcs != nil {
		sum.Services.Total = len(svcs.Items)
	}
	if pvcs != nil {
		sum.PVCs.Total = len(pvcs.Items)
		for i := range pvcs.Items {
			pvc := &pvcs.Items[i]
			if pvc.DeletionTimestamp != nil || pvc.Status.Phase != corev1.ClaimBound {
				sum.PVCs.Abnormal++
			}
		}
	}
	if secs != nil {
		sum.Secrets.Total = len(secs.Items)
	}
	if cms != nil {
		sum.ConfigMaps.Total = len(cms.Items)
	}
	return sum, nil
}

// GetNamespaceExtendedDetail 查询命名空间完整详情，包含全部 LimitRange、扩展 ResourceQuota、Finalizers、Conditions、PSA 标签及资源统计。
func GetNamespaceExtendedDetail(ctx context.Context, c kubernetes.Interface, name string) (NamespaceExtendedDetail, error) {
	if err := ValidateNamespaceName(name); err != nil {
		return NamespaceExtendedDetail{}, err
	}
	var (
		ns      *corev1.Namespace
		quotas  *corev1.ResourceQuotaList
		limits  *corev1.LimitRangeList
		summary NamespaceResourceSummary
		nsErr   error
		qErr    error
		lErr    error
		sErr    error
	)
	runParallel(
		func() { ns, nsErr = c.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{}) },
		func() { quotas, qErr = c.CoreV1().ResourceQuotas(name).List(ctx, metav1.ListOptions{}) },
		func() { limits, lErr = c.CoreV1().LimitRanges(name).List(ctx, metav1.ListOptions{}) },
		func() { summary, sErr = BuildNamespaceResourceSummary(ctx, c, name) },
	)
	if err := cmp.Or(nsErr, qErr, lErr); err != nil {
		return NamespaceExtendedDetail{}, err
	}
	var sumPtr *NamespaceResourceSummary
	if sErr == nil {
		sumPtr = &summary
	}
	return BuildNamespaceExtendedDetail(ns, quotas.Items, limits.Items, sumPtr)
}

// BuildNamespaceExtendedDetail 根据原生 Namespace、ResourceQuota、LimitRange 及资源摘要构建扩展命名空间详情。
func BuildNamespaceExtendedDetail(ns *corev1.Namespace, quotas []corev1.ResourceQuota, limits []corev1.LimitRange, summary *NamespaceResourceSummary) (NamespaceExtendedDetail, error) {
	rawYAML, err := marshalCleanYAML(ns, "v1", "Namespace")
	if err != nil {
		return NamespaceExtendedDetail{}, err
	}
	var cfg QuotaConfig
	if i := slices.IndexFunc(quotas, func(q corev1.ResourceQuota) bool { return q.Name == ManagedQuotaName }); i >= 0 {
		h := quotas[i].Spec.Hard
		cfg.Enabled, cfg.PodLimit = true, qtyLookup(h, false, corev1.ResourcePods)
		cfg.CPURequest, cfg.CPULimit = quantityString(h, corev1.ResourceRequestsCPU), quantityString(h, corev1.ResourceLimitsCPU)
		cfg.MemoryRequest, cfg.MemoryLimit = quantityString(h, corev1.ResourceRequestsMemory), quantityString(h, corev1.ResourceLimitsMemory)
		for resName, qty := range h {
			if isManagedCoreQuotaKey(resName) || qty.Sign() <= 0 {
				continue
			}
			if cfg.ExtendedHard == nil {
				cfg.ExtendedHard = make(map[string]string)
			}
			cfg.ExtendedHard[string(resName)] = qty.String()
		}
	}
	if i := slices.IndexFunc(limits, func(l corev1.LimitRange) bool { return l.Name == ManagedLimitRangeName }); i >= 0 {
		for _, item := range limits[i].Spec.Limits {
			if item.Type == corev1.LimitTypeContainer {
				cfg.Enabled = true
				cfg.DefaultCPURequest, cfg.DefaultCPULimit = quantityString(item.DefaultRequest, corev1.ResourceCPU), quantityString(item.Default, corev1.ResourceCPU)
				cfg.DefaultMemRequest, cfg.DefaultMemLimit = quantityString(item.DefaultRequest, corev1.ResourceMemory), quantityString(item.Default, corev1.ResourceMemory)
			}
		}
	}
	finalizers := make([]string, 0, len(ns.Spec.Finalizers))
	for _, f := range ns.Spec.Finalizers {
		finalizers = append(finalizers, string(f))
	}
	conditions := make([]NamespaceCondition, 0, len(ns.Status.Conditions))
	for i := range ns.Status.Conditions {
		c := &ns.Status.Conditions[i]
		var lt *time.Time
		if !c.LastTransitionTime.IsZero() {
			t := c.LastTransitionTime.Time
			lt = &t
		}
		conditions = append(conditions, NamespaceCondition{
			Type:               string(c.Type),
			Status:             string(c.Status),
			Reason:             c.Reason,
			Message:            c.Message,
			LastTransitionTime: lt,
		})
	}
	extQuota := SummarizeAllResourceQuotas(quotas)
	baseSummary := toNamespaceSummary(ns, quotas)
	baseSummary.QuotaUsage = extQuota.Usage
	return NamespaceExtendedDetail{
		NamespaceDetail: NamespaceDetail{
			NamespaceSummary: baseSummary,
			Annotations:      copyStringMap(ns.Annotations),
			ManagedQuota:     cfg,
			YAML:             rawYAML,
		},
		PSALabels:         ExtractNamespacePSALabels(ns.Labels),
		Finalizers:        finalizers,
		Conditions:        conditions,
		StorageLimit:      extQuota.StorageLimit,
		StorageUsed:       extQuota.StorageUsed,
		StorageLimitBytes: extQuota.StorageLimitBytes,
		StorageUsedBytes:  extQuota.StorageUsedBytes,
		ObjectCounts:      extQuota.ObjectCounts,
		ExtendedQuotas:    extQuota.ExtendedQuotas,
		GPULimit:          extQuota.GPULimit,
		GPUUsed:           extQuota.GPUUsed,
		QuotaScopes:       extQuota.QuotaScopes,
		LimitRanges:       ListAllLimitRanges(limits),
		ResourceSummary:   summary,
	}, nil
}

// ApplyNamespaceYAML 严格校验并更新 Namespace YAML（支持 dryRun 预检）。
func ApplyNamespaceYAML(ctx context.Context, c kubernetes.Interface, name, rawYAML string, dryRun bool) (NamespaceExtendedDetail, error) {
	if err := ValidateNamespaceName(name); err != nil {
		return NamespaceExtendedDetail{}, err
	}
	trimmed := strings.TrimSpace(rawYAML)
	if trimmed == "" {
		return NamespaceExtendedDetail{}, ErrInvalidYAMLPayload
	}
	var raw corev1.Namespace
	if err := yaml.UnmarshalStrict([]byte(trimmed), &raw); err != nil {
		return NamespaceExtendedDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
	}
	if err := verifyTargetIdentity(raw.Kind, "Namespace", raw.Name, raw.Namespace, name, ""); err != nil {
		return NamespaceExtendedDetail{}, err
	}
	raw.SetManagedFields(nil)
	if raw.ResourceVersion == "" {
		cur, err := c.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return NamespaceExtendedDetail{}, err
		}
		raw.SetResourceVersion(cur.GetResourceVersion())
	}
	var opts metav1.UpdateOptions
	if dryRun {
		opts.DryRun = []string{metav1.DryRunAll}
	}
	updated, err := c.CoreV1().Namespaces().Update(ctx, &raw, opts)
	if err != nil {
		return NamespaceExtendedDetail{}, err
	}
	if !dryRun {
		return GetNamespaceExtendedDetail(ctx, c, name)
	}
	quotas, _ := c.CoreV1().ResourceQuotas(name).List(ctx, metav1.ListOptions{})
	limits, _ := c.CoreV1().LimitRanges(name).List(ctx, metav1.ListOptions{})
	var qItems []corev1.ResourceQuota
	var lItems []corev1.LimitRange
	if quotas != nil {
		qItems = quotas.Items
	}
	if limits != nil {
		lItems = limits.Items
	}
	return BuildNamespaceExtendedDetail(updated, qItems, lItems, nil)
}

func validatePSAMode(ptr *string, field string) error {
	if ptr == nil {
		return nil
	}
	v := strings.TrimSpace(*ptr)
	if v == "" || validPSAModes[v] {
		return nil
	}
	return fmt.Errorf("%w: %s must be privileged, baseline, restricted, or empty", ErrInvalidPSAConfig, field)
}

func validatePSAVersion(ptr *string, field string) error {
	if ptr == nil {
		return nil
	}
	v := strings.TrimSpace(*ptr)
	if v == "" || v == "latest" || psaVerRegex.MatchString(v) {
		return nil
	}
	return fmt.Errorf("%w: %s must be 'latest', 'v1.<minor>', or empty", ErrInvalidPSAConfig, field)
}

// UpdateNamespacePSA 安全更新命名空间的 Pod Security Admission (enforce/audit/warn) 标签及版本。
func UpdateNamespacePSA(ctx context.Context, c kubernetes.Interface, name string, psa NamespacePSAConfig) (NamespaceExtendedDetail, error) {
	if err := ValidateNamespaceName(name); err != nil {
		return NamespaceExtendedDetail{}, err
	}
	if err := cmp.Or(
		validatePSAMode(psa.Enforce, "enforce"),
		validatePSAMode(psa.Audit, "audit"),
		validatePSAMode(psa.Warn, "warn"),
		validatePSAVersion(psa.EnforceVersion, "enforce_version"),
		validatePSAVersion(psa.AuditVersion, "audit_version"),
		validatePSAVersion(psa.WarnVersion, "warn_version"),
	); err != nil {
		return NamespaceExtendedDetail{}, err
	}
	_, err := retryUpdate(ctx, name, c.CoreV1().Namespaces(), func(ns *corev1.Namespace) (*corev1.Namespace, error) {
		updated := ns.DeepCopy()
		if updated.Labels == nil {
			updated.Labels = make(map[string]string)
		}
		applyPSALabel := func(modePtr, verPtr *string, modeKey, verKey string) {
			if modePtr != nil {
				if v := strings.TrimSpace(*modePtr); v == "" {
					delete(updated.Labels, modeKey)
					if verPtr == nil {
						delete(updated.Labels, verKey)
					}
				} else {
					updated.Labels[modeKey] = v
				}
			}
			if verPtr != nil {
				if v := strings.TrimSpace(*verPtr); v == "" {
					delete(updated.Labels, verKey)
				} else {
					updated.Labels[verKey] = v
				}
			}
		}
		applyPSALabel(psa.Enforce, psa.EnforceVersion, PSALabelPrefix+"enforce", PSALabelPrefix+"enforce-version")
		applyPSALabel(psa.Audit, psa.AuditVersion, PSALabelPrefix+"audit", PSALabelPrefix+"audit-version")
		applyPSALabel(psa.Warn, psa.WarnVersion, PSALabelPrefix+"warn", PSALabelPrefix+"warn-version")
		return updated, nil
	})
	if err != nil {
		return NamespaceExtendedDetail{}, err
	}
	return GetNamespaceExtendedDetail(ctx, c, name)
}
