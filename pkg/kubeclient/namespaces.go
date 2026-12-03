package kubeclient

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/yaml"
)

const (
	// AnnotationDisplayName 存储命名空间中文别名/展示名。
	AnnotationDisplayName = "aero-kube.io/display-name"
	// AnnotationDescription 存储命名空间备注说明。
	AnnotationDescription = "aero-kube.io/description"
	// AnnotationManagedBy 标识该资源由 AeroKube 创建。
	AnnotationManagedBy = "aero-kube.io/managed-by"
	// AnnotationCreator 记录创建该命名空间的平台用户名。
	AnnotationCreator = "aero-kube.io/creator"

	// ManagedQuotaName 是平台在命名空间下统一维护的受管 ResourceQuota 名称。
	ManagedQuotaName = "aero-kube-quota"
	// ManagedLimitRangeName 是平台在命名空间下统一维护的受管 LimitRange 名称。
	ManagedLimitRangeName = "aero-kube-limits"
)

var (
	dns1123LabelRegex = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

	// ErrProtectedNamespace 表示系统关键命名空间禁止删除。
	ErrProtectedNamespace = errors.New("system namespace is protected and cannot be deleted")
	// ErrInvalidNamespaceName 表示命名空间名称不符合 Kubernetes DNS-1123 规范。
	ErrInvalidNamespaceName = errors.New("namespace name must be a valid DNS-1123 label (1-63 lowercase alphanumeric or '-')")
	// ErrInvalidResourceQuantity 表示资源配额数值格式非法。
	ErrInvalidResourceQuantity = errors.New("invalid kubernetes resource quantity")
	// ErrInvalidQuotaRange 表示 ResourceQuota 或 LimitRange 的 Request 超过了 Limit。
	ErrInvalidQuotaRange = errors.New("resource request cannot exceed limit")
)

// QuotaConfig 定义命名空间级资源配额与容器默认限制输入/输出参数。
type QuotaConfig struct {
	Enabled           bool   `json:"enabled"`
	CPURequest        string `json:"cpu_request,omitempty"`
	CPULimit          string `json:"cpu_limit,omitempty"`
	MemoryRequest     string `json:"memory_request,omitempty"`
	MemoryLimit       string `json:"memory_limit,omitempty"`
	PodLimit          int64  `json:"pod_limit,omitempty"`
	DefaultCPURequest string `json:"default_cpu_request,omitempty"`
	DefaultCPULimit   string `json:"default_cpu_limit,omitempty"`
	DefaultMemRequest string `json:"default_memory_request,omitempty"`
	DefaultMemLimit   string `json:"default_memory_limit,omitempty"`
}

// QuotaUsageSummary 汇总命名空间下 ResourceQuota 的配额上限与实时已用量。
type QuotaUsageSummary struct {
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

// NamespaceSummary 表示列表页展示的原生命名空间摘要。
type NamespaceSummary struct {
	Name        string            `json:"name"`
	DisplayName string            `json:"display_name"`
	Description string            `json:"description"`
	Creator     string            `json:"creator"`
	Status      string            `json:"status"`
	IsSystem    bool              `json:"is_system"`
	Labels      map[string]string `json:"labels"`
	QuotaUsage  QuotaUsageSummary `json:"quota_usage"`
	CreatedAt   time.Time         `json:"created_at"`
}

// NamespaceDetail 表示命名空间完整详情（含受管配额配置与脱敏干净 YAML）。
type NamespaceDetail struct {
	NamespaceSummary
	Annotations  map[string]string `json:"annotations"`
	ManagedQuota QuotaConfig       `json:"managed_quota"`
	YAML         string            `json:"yaml"`
}

// CreateNamespaceParams 定义创建原生命名空间的参数。
type CreateNamespaceParams struct {
	Name        string
	DisplayName string
	Description string
	Creator     string
	Labels      map[string]string
	Quota       *QuotaConfig
}

// UpdateNamespaceParams 定义更新命名空间元数据的参数。
type UpdateNamespaceParams struct {
	DisplayName *string
	Description *string
	Labels      map[string]string
}

// IsProtectedNamespace 判断命名空间是否属于禁止删除的系统保护命名空间。
func IsProtectedNamespace(name string) bool {
	trimmed := strings.TrimSpace(name)
	switch trimmed {
	case "default", "kube-system", "kube-public", "kube-node-lease", "aero-kube-system":
		return true
	}
	return strings.HasPrefix(trimmed, "kube-")
}

// ValidateNamespaceName 校验名称是否满足 Kubernetes DNS-1123 Label 规则。
func ValidateNamespaceName(name string) error {
	if len(name) == 0 || len(name) > 63 || !dns1123LabelRegex.MatchString(name) {
		return ErrInvalidNamespaceName
	}
	return nil
}

// ListNamespaces 查询目标集群下的全部原生命名空间及其实时 ResourceQuota 使用率。
func ListNamespaces(ctx context.Context, client kubernetes.Interface) ([]NamespaceSummary, error) {
	var (
		nsList    *corev1.NamespaceList
		quotaList *corev1.ResourceQuotaList
		nsErr     error
		quotaErr  error
	)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		nsList, nsErr = client.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	}()
	go func() {
		defer wg.Done()
		quotaList, quotaErr = client.CoreV1().ResourceQuotas("").List(ctx, metav1.ListOptions{})
	}()
	wg.Wait()
	if nsErr != nil {
		return nil, nsErr
	}
	if quotaErr != nil {
		return nil, quotaErr
	}

	quotasByNS := make(map[string][]corev1.ResourceQuota)
	for i := range quotaList.Items {
		q := quotaList.Items[i]
		quotasByNS[q.Namespace] = append(quotasByNS[q.Namespace], q)
	}

	items := make([]NamespaceSummary, 0, len(nsList.Items))
	for i := range nsList.Items {
		ns := &nsList.Items[i]
		items = append(items, toNamespaceSummary(ns, quotasByNS[ns.Name]))
	}

	slices.SortFunc(items, func(a, b NamespaceSummary) int {
		if a.IsSystem != b.IsSystem {
			if a.IsSystem {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return items, nil
}

// GetNamespace 查询单个命名空间的完整详情与原生 YAML。
func GetNamespace(ctx context.Context, client kubernetes.Interface, name string) (NamespaceDetail, error) {
	var (
		ns       *corev1.Namespace
		quotas   *corev1.ResourceQuotaList
		limits   *corev1.LimitRangeList
		nsErr    error
		quotaErr error
		limitErr error
	)
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		ns, nsErr = client.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
	}()
	go func() {
		defer wg.Done()
		quotas, quotaErr = client.CoreV1().ResourceQuotas(name).List(ctx, metav1.ListOptions{})
	}()
	go func() {
		defer wg.Done()
		limits, limitErr = client.CoreV1().LimitRanges(name).List(ctx, metav1.ListOptions{})
	}()
	wg.Wait()
	if nsErr != nil {
		return NamespaceDetail{}, nsErr
	}
	if quotaErr != nil {
		return NamespaceDetail{}, quotaErr
	}
	if limitErr != nil {
		return NamespaceDetail{}, limitErr
	}

	summary := toNamespaceSummary(ns, quotas.Items)
	annotationsCopy := make(map[string]string, len(ns.Annotations))
	for k, v := range ns.Annotations {
		annotationsCopy[k] = v
	}

	cleanNS := ns.DeepCopy()
	cleanNS.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Namespace"}
	cleanNS.ManagedFields = nil
	yamlBytes, err := yaml.Marshal(cleanNS)
	if err != nil {
		return NamespaceDetail{}, fmt.Errorf("marshal namespace yaml: %w", err)
	}

	return NamespaceDetail{
		NamespaceSummary: summary,
		Annotations:      annotationsCopy,
		ManagedQuota:     extractManagedQuotaConfig(quotas.Items, limits.Items),
		YAML:             string(yamlBytes),
	}, nil
}

// CreateNamespace 创建原生命名空间，并在启用配额时联动创建受管 ResourceQuota 与 LimitRange。
func CreateNamespace(ctx context.Context, client kubernetes.Interface, params CreateNamespaceParams) (NamespaceDetail, error) {
	if err := ValidateNamespaceName(params.Name); err != nil {
		return NamespaceDetail{}, err
	}
	if params.Quota != nil && params.Quota.Enabled {
		if _, _, err := buildManagedQuotaObjects(params.Name, *params.Quota); err != nil {
			return NamespaceDetail{}, err
		}
	}

	labels := sanitizeMap(params.Labels)
	labels["kubernetes.io/metadata.name"] = params.Name

	annotations := map[string]string{
		AnnotationManagedBy: "aero-kube",
	}
	if v := strings.TrimSpace(params.DisplayName); v != "" {
		annotations[AnnotationDisplayName] = v
	}
	if v := strings.TrimSpace(params.Description); v != "" {
		annotations[AnnotationDescription] = v
	}
	if v := strings.TrimSpace(params.Creator); v != "" {
		annotations[AnnotationCreator] = v
	}

	nsObj := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name:        params.Name,
			Labels:      labels,
			Annotations: annotations,
		},
	}
	if _, err := client.CoreV1().Namespaces().Create(ctx, nsObj, metav1.CreateOptions{}); err != nil {
		return NamespaceDetail{}, err
	}

	if params.Quota != nil && params.Quota.Enabled {
		if err := UpsertOrDeleteManagedQuota(ctx, client, params.Name, *params.Quota); err != nil {
			rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_ = client.CoreV1().Namespaces().Delete(rollbackCtx, params.Name, metav1.DeleteOptions{})
			return NamespaceDetail{}, err
		}
	}
	return GetNamespace(ctx, client, params.Name)
}

// UpdateNamespaceMetadata 更新原生命名空间的别名、描述与用户标签（保留系统内置标签与其他控制器注解）。
func UpdateNamespaceMetadata(ctx context.Context, client kubernetes.Interface, name string, params UpdateNamespaceParams) (NamespaceDetail, error) {
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		ns, err := client.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		updated := ns.DeepCopy()
		if updated.Annotations == nil {
			updated.Annotations = make(map[string]string)
		}
		if params.DisplayName != nil {
			val := strings.TrimSpace(*params.DisplayName)
			if val == "" {
				delete(updated.Annotations, AnnotationDisplayName)
			} else {
				updated.Annotations[AnnotationDisplayName] = val
			}
		}
		if params.Description != nil {
			val := strings.TrimSpace(*params.Description)
			if val == "" {
				delete(updated.Annotations, AnnotationDescription)
			} else {
				updated.Annotations[AnnotationDescription] = val
			}
		}
		if params.Labels != nil {
			newLabels := sanitizeMap(params.Labels)
			// 保留 kubernetes.io/ 系统自动维护标签
			for k, v := range updated.Labels {
				if strings.HasPrefix(k, "kubernetes.io/") || strings.HasPrefix(k, "pod-security.kubernetes.io/") {
					if _, exists := newLabels[k]; !exists {
						newLabels[k] = v
					}
				}
			}
			updated.Labels = newLabels
		}

		_, err = client.CoreV1().Namespaces().Update(ctx, updated, metav1.UpdateOptions{})
		return err
	})
	if err != nil {
		return NamespaceDetail{}, err
	}
	return GetNamespace(ctx, client, name)
}

// UpsertOrDeleteManagedQuota 创建、更新或移除命名空间下由 AeroKube 受管的 ResourceQuota 与 LimitRange。
func UpsertOrDeleteManagedQuota(ctx context.Context, client kubernetes.Interface, namespace string, cfg QuotaConfig) error {
	if _, err := client.CoreV1().Namespaces().Get(ctx, namespace, metav1.GetOptions{}); err != nil {
		return err
	}

	if !cfg.Enabled {
		if err := client.CoreV1().ResourceQuotas(namespace).Delete(ctx, ManagedQuotaName, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
		if err := client.CoreV1().LimitRanges(namespace).Delete(ctx, ManagedLimitRangeName, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
		return nil
	}

	quotaObj, limitObj, err := buildManagedQuotaObjects(namespace, cfg)
	if err != nil {
		return err
	}

	if quotaObj != nil {
		if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
			existing, getErr := client.CoreV1().ResourceQuotas(namespace).Get(ctx, ManagedQuotaName, metav1.GetOptions{})
			if apierrors.IsNotFound(getErr) {
				_, createErr := client.CoreV1().ResourceQuotas(namespace).Create(ctx, quotaObj, metav1.CreateOptions{})
				return createErr
			}
			if getErr != nil {
				return getErr
			}
			copyObj := existing.DeepCopy()
			copyObj.Spec.Hard = quotaObj.Spec.Hard
			_, updateErr := client.CoreV1().ResourceQuotas(namespace).Update(ctx, copyObj, metav1.UpdateOptions{})
			return updateErr
		}); err != nil {
			return err
		}
	} else {
		if err := client.CoreV1().ResourceQuotas(namespace).Delete(ctx, ManagedQuotaName, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
	}

	if limitObj != nil {
		if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
			existing, getErr := client.CoreV1().LimitRanges(namespace).Get(ctx, ManagedLimitRangeName, metav1.GetOptions{})
			if apierrors.IsNotFound(getErr) {
				_, createErr := client.CoreV1().LimitRanges(namespace).Create(ctx, limitObj, metav1.CreateOptions{})
				return createErr
			}
			if getErr != nil {
				return getErr
			}
			copyObj := existing.DeepCopy()
			copyObj.Spec.Limits = limitObj.Spec.Limits
			_, updateErr := client.CoreV1().LimitRanges(namespace).Update(ctx, copyObj, metav1.UpdateOptions{})
			return updateErr
		}); err != nil {
			return err
		}
	} else {
		if err := client.CoreV1().LimitRanges(namespace).Delete(ctx, ManagedLimitRangeName, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
	}

	return nil
}

// DeleteNamespace 删除非系统保护的原生命名空间。
func DeleteNamespace(ctx context.Context, client kubernetes.Interface, name string) error {
	if IsProtectedNamespace(name) {
		return ErrProtectedNamespace
	}
	return client.CoreV1().Namespaces().Delete(ctx, name, metav1.DeleteOptions{})
}

func toNamespaceSummary(ns *corev1.Namespace, quotas []corev1.ResourceQuota) NamespaceSummary {
	labelsCopy := make(map[string]string, len(ns.Labels))
	for k, v := range ns.Labels {
		if k == "kubernetes.io/metadata.name" {
			continue
		}
		labelsCopy[k] = v
	}

	status := string(ns.Status.Phase)
	if status == "" {
		status = string(corev1.NamespaceActive)
	}

	return NamespaceSummary{
		Name:        ns.Name,
		DisplayName: ns.Annotations[AnnotationDisplayName],
		Description: ns.Annotations[AnnotationDescription],
		Creator:     ns.Annotations[AnnotationCreator],
		Status:      status,
		IsSystem:    IsProtectedNamespace(ns.Name),
		Labels:      labelsCopy,
		QuotaUsage:  summarizeQuotas(quotas),
		CreatedAt:   ns.CreationTimestamp.Time,
	}
}

func summarizeQuotas(quotas []corev1.ResourceQuota) QuotaUsageSummary {
	if len(quotas) == 0 {
		return QuotaUsageSummary{}
	}
	var s QuotaUsageSummary
	s.Configured = true

	// Kubernetes 在同一命名空间下的多个 ResourceQuota 同时生效：
	// - 硬上限取各配额非零项的最小值（最严格生效上限）
	// - 已用量取各配额中的最大值（同一空间对象用量不可累加，避免重复翻倍计算）
	minPos := func(cur, next int64) int64 {
		if next <= 0 {
			return cur
		}
		if cur == 0 || next < cur {
			return next
		}
		return cur
	}

	for i := range quotas {
		hard := quotas[i].Status.Hard
		if len(hard) == 0 {
			hard = quotas[i].Spec.Hard
		}
		used := quotas[i].Status.Used

		s.CPURequestHardMilli = minPos(s.CPURequestHardMilli, qtyMilli(hard, corev1.ResourceRequestsCPU, corev1.ResourceCPU))
		s.CPURequestUsedMilli = max(s.CPURequestUsedMilli, qtyMilli(used, corev1.ResourceRequestsCPU, corev1.ResourceCPU))
		s.CPULimitHardMilli = minPos(s.CPULimitHardMilli, qtyMilli(hard, corev1.ResourceLimitsCPU))
		s.CPULimitUsedMilli = max(s.CPULimitUsedMilli, qtyMilli(used, corev1.ResourceLimitsCPU))

		s.MemRequestHardBytes = minPos(s.MemRequestHardBytes, qtyBytes(hard, corev1.ResourceRequestsMemory, corev1.ResourceMemory))
		s.MemRequestUsedBytes = max(s.MemRequestUsedBytes, qtyBytes(used, corev1.ResourceRequestsMemory, corev1.ResourceMemory))
		s.MemLimitHardBytes = minPos(s.MemLimitHardBytes, qtyBytes(hard, corev1.ResourceLimitsMemory))
		s.MemLimitUsedBytes = max(s.MemLimitUsedBytes, qtyBytes(used, corev1.ResourceLimitsMemory))

		s.PodsHard = minPos(s.PodsHard, qtyValue(hard, corev1.ResourcePods, "count/pods"))
		s.PodsUsed = max(s.PodsUsed, qtyValue(used, corev1.ResourcePods, "count/pods"))
	}
	return s
}

func qtyMilli(list corev1.ResourceList, keys ...corev1.ResourceName) int64 {
	for _, k := range keys {
		if q, ok := list[k]; ok {
			return q.MilliValue()
		}
	}
	return 0
}

func qtyBytes(list corev1.ResourceList, keys ...corev1.ResourceName) int64 {
	for _, k := range keys {
		if q, ok := list[k]; ok {
			return q.Value()
		}
	}
	return 0
}

func qtyValue(list corev1.ResourceList, keys ...corev1.ResourceName) int64 {
	for _, k := range keys {
		if q, ok := list[k]; ok {
			return q.Value()
		}
	}
	return 0
}

func extractManagedQuotaConfig(quotas []corev1.ResourceQuota, limits []corev1.LimitRange) QuotaConfig {
	var cfg QuotaConfig
	for i := range quotas {
		if quotas[i].Name != ManagedQuotaName {
			continue
		}
		cfg.Enabled = true
		hard := quotas[i].Spec.Hard
		if q, ok := hard[corev1.ResourceRequestsCPU]; ok {
			cfg.CPURequest = q.String()
		}
		if q, ok := hard[corev1.ResourceLimitsCPU]; ok {
			cfg.CPULimit = q.String()
		}
		if q, ok := hard[corev1.ResourceRequestsMemory]; ok {
			cfg.MemoryRequest = q.String()
		}
		if q, ok := hard[corev1.ResourceLimitsMemory]; ok {
			cfg.MemoryLimit = q.String()
		}
		if q, ok := hard[corev1.ResourcePods]; ok {
			cfg.PodLimit = q.Value()
		}
		break
	}

	for i := range limits {
		if limits[i].Name != ManagedLimitRangeName {
			continue
		}
		for _, item := range limits[i].Spec.Limits {
			if item.Type != corev1.LimitTypeContainer {
				continue
			}
			cfg.Enabled = true
			if q, ok := item.DefaultRequest[corev1.ResourceCPU]; ok {
				cfg.DefaultCPURequest = q.String()
			}
			if q, ok := item.Default[corev1.ResourceCPU]; ok {
				cfg.DefaultCPULimit = q.String()
			}
			if q, ok := item.DefaultRequest[corev1.ResourceMemory]; ok {
				cfg.DefaultMemRequest = q.String()
			}
			if q, ok := item.Default[corev1.ResourceMemory]; ok {
				cfg.DefaultMemLimit = q.String()
			}
		}
		break
	}
	return cfg
}

func buildManagedQuotaObjects(namespace string, cfg QuotaConfig) (*corev1.ResourceQuota, *corev1.LimitRange, error) {
	hard := corev1.ResourceList{}
	addQty := func(name corev1.ResourceName, raw string) error {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil
		}
		q, err := resource.ParseQuantity(trimmed)
		if err != nil || q.Sign() <= 0 {
			return fmt.Errorf("%w: %s=%q", ErrInvalidResourceQuantity, name, raw)
		}
		hard[name] = q
		return nil
	}

	if err := addQty(corev1.ResourceRequestsCPU, cfg.CPURequest); err != nil {
		return nil, nil, err
	}
	if err := addQty(corev1.ResourceLimitsCPU, cfg.CPULimit); err != nil {
		return nil, nil, err
	}
	if err := addQty(corev1.ResourceRequestsMemory, cfg.MemoryRequest); err != nil {
		return nil, nil, err
	}
	if err := addQty(corev1.ResourceLimitsMemory, cfg.MemoryLimit); err != nil {
		return nil, nil, err
	}
	if cfg.PodLimit < 0 {
		return nil, nil, fmt.Errorf("%w: pod_limit=%d", ErrInvalidResourceQuantity, cfg.PodLimit)
	}
	if cfg.PodLimit > 0 {
		hard[corev1.ResourcePods] = *resource.NewQuantity(cfg.PodLimit, resource.DecimalSI)
	}
	if reqQ, hasReq := hard[corev1.ResourceRequestsCPU]; hasReq {
		if limQ, hasLim := hard[corev1.ResourceLimitsCPU]; hasLim && reqQ.Cmp(limQ) > 0 {
			return nil, nil, fmt.Errorf("%w: cpu_request (%s) > cpu_limit (%s)", ErrInvalidQuotaRange, reqQ.String(), limQ.String())
		}
	}
	if reqQ, hasReq := hard[corev1.ResourceRequestsMemory]; hasReq {
		if limQ, hasLim := hard[corev1.ResourceLimitsMemory]; hasLim && reqQ.Cmp(limQ) > 0 {
			return nil, nil, fmt.Errorf("%w: memory_request (%s) > memory_limit (%s)", ErrInvalidQuotaRange, reqQ.String(), limQ.String())
		}
	}

	var quotaObj *corev1.ResourceQuota
	if len(hard) > 0 {
		quotaObj = &corev1.ResourceQuota{
			ObjectMeta: metav1.ObjectMeta{
				Name:      ManagedQuotaName,
				Namespace: namespace,
				Annotations: map[string]string{
					AnnotationManagedBy: "aero-kube",
				},
			},
			Spec: corev1.ResourceQuotaSpec{Hard: hard},
		}
	}

	defaultReq := corev1.ResourceList{}
	defaultLim := corev1.ResourceList{}
	addLimit := func(target corev1.ResourceList, name corev1.ResourceName, raw string) error {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil
		}
		q, err := resource.ParseQuantity(trimmed)
		if err != nil || q.Sign() <= 0 {
			return fmt.Errorf("%w: default %s=%q", ErrInvalidResourceQuantity, name, raw)
		}
		target[name] = q
		return nil
	}
	if err := addLimit(defaultReq, corev1.ResourceCPU, cfg.DefaultCPURequest); err != nil {
		return nil, nil, err
	}
	if err := addLimit(defaultLim, corev1.ResourceCPU, cfg.DefaultCPULimit); err != nil {
		return nil, nil, err
	}
	if err := addLimit(defaultReq, corev1.ResourceMemory, cfg.DefaultMemRequest); err != nil {
		return nil, nil, err
	}
	if err := addLimit(defaultLim, corev1.ResourceMemory, cfg.DefaultMemLimit); err != nil {
		return nil, nil, err
	}
	if reqQ, hasReq := defaultReq[corev1.ResourceCPU]; hasReq {
		if limQ, hasLim := defaultLim[corev1.ResourceCPU]; hasLim && reqQ.Cmp(limQ) > 0 {
			return nil, nil, fmt.Errorf("%w: default_cpu_request (%s) > default_cpu_limit (%s)", ErrInvalidQuotaRange, reqQ.String(), limQ.String())
		}
	}
	if reqQ, hasReq := defaultReq[corev1.ResourceMemory]; hasReq {
		if limQ, hasLim := defaultLim[corev1.ResourceMemory]; hasLim && reqQ.Cmp(limQ) > 0 {
			return nil, nil, fmt.Errorf("%w: default_memory_request (%s) > default_memory_limit (%s)", ErrInvalidQuotaRange, reqQ.String(), limQ.String())
		}
	}

	var limitObj *corev1.LimitRange
	if len(defaultReq) > 0 || len(defaultLim) > 0 {
		limitObj = &corev1.LimitRange{
			ObjectMeta: metav1.ObjectMeta{
				Name:      ManagedLimitRangeName,
				Namespace: namespace,
				Annotations: map[string]string{
					AnnotationManagedBy: "aero-kube",
				},
			},
			Spec: corev1.LimitRangeSpec{
				Limits: []corev1.LimitRangeItem{
					{
						Type:           corev1.LimitTypeContainer,
						Default:        defaultLim,
						DefaultRequest: defaultReq,
					},
				},
			},
		}
	}

	return quotaObj, limitObj, nil
}

func sanitizeMap(in map[string]string) map[string]string {
	out := make(map[string]string)
	for k, v := range in {
		tk := strings.TrimSpace(k)
		if tk == "" {
			continue
		}
		out[tk] = strings.TrimSpace(v)
	}
	return out
}
