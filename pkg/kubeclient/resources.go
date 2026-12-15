package kubeclient

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/yaml"
)

// 命名空间平台注解与受管配额对象名称常量。
const (
	AnnotationDisplayName = "aero-kube.io/display-name"
	AnnotationDescription = "aero-kube.io/description"
	AnnotationManagedBy   = "aero-kube.io/managed-by"
	AnnotationCreator     = "aero-kube.io/creator"
	ManagedQuotaName      = "aero-kube-quota"
	ManagedLimitRangeName = "aero-kube-limits"
	secretRedactedValue   = "***REDACTED***"
)

// 命名空间与资源配额校验哨兵错误及内部映射。
var (
	dns1123LabelRegex          = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	ErrProtectedNamespace      = errors.New("system namespace is protected and cannot be deleted")
	ErrInvalidNamespaceName    = errors.New("namespace name must be a valid DNS-1123 label (1-63 lowercase alphanumeric or '-')")
	ErrInvalidResourceQuantity = errors.New("invalid kubernetes resource quantity")
	ErrInvalidQuotaRange       = errors.New("resource request cannot exceed limit")
	pvcAccessModeShortNames    = map[corev1.PersistentVolumeAccessMode]string{corev1.ReadWriteOnce: "RWO", corev1.ReadOnlyMany: "ROX", corev1.ReadWriteMany: "RWX", corev1.ReadWriteOncePod: "RWOP"}
)

type (
	// QuotaConfig 定义命名空间级资源配额与容器默认限制输入/输出参数。
	QuotaConfig struct {
		Enabled           bool              `json:"enabled"`
		CPURequest        string            `json:"cpu_request,omitempty"`
		CPULimit          string            `json:"cpu_limit,omitempty"`
		MemoryRequest     string            `json:"memory_request,omitempty"`
		MemoryLimit       string            `json:"memory_limit,omitempty"`
		PodLimit          int64             `json:"pod_limit,omitempty"`
		DefaultCPURequest string            `json:"default_cpu_request,omitempty"`
		DefaultCPULimit   string            `json:"default_cpu_limit,omitempty"`
		DefaultMemRequest string            `json:"default_memory_request,omitempty"`
		DefaultMemLimit   string            `json:"default_memory_limit,omitempty"`
		ExtendedHard      map[string]string `json:"extended_hard,omitempty"`
	}
	// QuotaUsageSummary 汇总命名空间下 ResourceQuota 的配额上限与实时已用量。
	QuotaUsageSummary struct {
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
	NamespaceSummary struct {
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
	// NamespaceDetail 表示命名空间完整详情。
	NamespaceDetail struct {
		NamespaceSummary
		Annotations  map[string]string `json:"annotations"`
		ManagedQuota QuotaConfig       `json:"managed_quota"`
		YAML         string            `json:"yaml"`
	}
	// CreateNamespaceParams 定义创建原生命名空间的参数。
	CreateNamespaceParams struct {
		Name, DisplayName, Description, Creator string
		Labels                                  map[string]string
		Quota                                   *QuotaConfig
	}
	// UpdateNamespaceParams 定义更新命名空间元数据的参数。
	UpdateNamespaceParams struct {
		DisplayName, Description *string
		Labels                   map[string]string
	}
	// ServicePortItem 描述 Service 暴露的端口映射规则。
	ServicePortItem struct {
		Name       string `json:"name,omitempty"`
		Protocol   string `json:"protocol"`
		Port       int32  `json:"port"`
		TargetPort string `json:"target_port"`
		NodePort   int32  `json:"node_port,omitempty"`
	}
	// ServiceEndpointAddress 描述 Service 后端关联 Pod IP 与所在节点。
	ServiceEndpointAddress struct {
		IP       string `json:"ip"`
		NodeName string `json:"node_name,omitempty"`
		PodName  string `json:"pod_name,omitempty"`
		Ready    bool   `json:"ready"`
	}
	// ServiceSummary 表示 Service 列表项。
	ServiceSummary struct {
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
	ServiceMatchingPod struct {
		Name     string `json:"name"`
		PodIP    string `json:"pod_ip,omitempty"`
		NodeName string `json:"node_name,omitempty"`
		Status   string `json:"status"`
		Ready    bool   `json:"ready"`
	}
	// ServiceDetail 表示 Service 详情，含 Endpoints 就绪后端列表和干净 YAML。
	ServiceDetail struct {
		ServiceSummary
		SessionAffinity       string                   `json:"session_affinity"`
		ExternalTrafficPolicy string                   `json:"external_traffic_policy,omitempty"`
		InternalTrafficPolicy string                   `json:"internal_traffic_policy,omitempty"`
		IPFamilies            []string                 `json:"ip_families,omitempty"`
		Annotations           map[string]string        `json:"annotations"`
		Endpoints             []ServiceEndpointAddress `json:"endpoints"`
		MatchingPods          []ServiceMatchingPod     `json:"matching_pods,omitempty"`
		YAML                  string                   `json:"yaml"`
	}
	// ConfigMapSummary 表示 ConfigMap 列表项。
	ConfigMapSummary struct {
		Name       string            `json:"name"`
		Namespace  string            `json:"namespace"`
		Keys       []string          `json:"keys"`
		BinaryKeys []string          `json:"binary_keys"`
		DataCount  int               `json:"data_count"`
		Immutable  bool              `json:"immutable"`
		Labels     map[string]string `json:"labels"`
		CreatedAt  time.Time         `json:"created_at"`
	}
	// ConfigMapDetail 表示 ConfigMap 完整键值对详情与 YAML。
	ConfigMapDetail struct {
		ConfigMapSummary
		Annotations map[string]string `json:"annotations"`
		Data        map[string]string `json:"data"`
		BinaryData  map[string]string `json:"binary_data,omitempty"`
		YAML        string            `json:"yaml"`
	}
	// SecretSummary 表示默认脱敏的 Secret 列表项。
	SecretSummary struct {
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
	SecretDetail struct {
		SecretSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// SecretRevealEntry 表示按需解密查看的单条 Secret 键值。
	SecretRevealEntry struct {
		Key    string `json:"key"`
		Value  string `json:"value"`
		Binary bool   `json:"binary"`
	}
	// SecretRevealResult 表示按需揭示后的 Secret 明文条目列表。
	SecretRevealResult struct {
		Name      string              `json:"name"`
		Namespace string              `json:"namespace"`
		Type      string              `json:"type"`
		Entries   []SecretRevealEntry `json:"entries"`
	}
	// IngressRuleItem 描述单条 Ingress HTTP 路由转发规则。
	IngressRuleItem struct {
		Host        string `json:"host"`
		Path        string `json:"path"`
		PathType    string `json:"path_type"`
		ServiceName string `json:"service_name"`
		ServicePort string `json:"service_port"`
	}
	// IngressSummary 表示 networking.k8s.io/v1 Ingress 列表摘要。
	IngressSummary struct {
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
	IngressBackendHealth struct {
		ServiceName    string `json:"service_name"`
		ServicePort    string `json:"service_port,omitempty"`
		Exists         bool   `json:"exists"`
		ReadyEndpoints int    `json:"ready_endpoints"`
		TotalEndpoints int    `json:"total_endpoints"`
	}
	// IngressDetail 表示 Ingress 详情与干净 YAML。
	IngressDetail struct {
		IngressSummary
		TLSHosts       []string               `json:"tls_hosts"`
		TLSSecrets     []string               `json:"tls_secrets,omitempty"`
		BackendHealths []IngressBackendHealth `json:"backend_healths,omitempty"`
		Annotations    map[string]string      `json:"annotations"`
		YAML           string                 `json:"yaml"`
	}
	// PVCSummary 表示 PersistentVolumeClaim 列表摘要。
	PVCSummary struct {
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
	// PVCDetail 表示 PVC 详情与干净 YAML。
	PVCDetail struct {
		PVCSummary
		RequestedStorage string              `json:"requested_storage,omitempty"`
		Conditions       []WorkloadCondition `json:"conditions,omitempty"`
		Annotations      map[string]string   `json:"annotations"`
		YAML             string              `json:"yaml"`
	}
	// StorageClassSummary 表示集群级 StorageClass 列表摘要。
	StorageClassSummary struct {
		Name                 string            `json:"name"`
		Provisioner          string            `json:"provisioner"`
		ReclaimPolicy        string            `json:"reclaim_policy"`
		VolumeBindingMode    string            `json:"volume_binding_mode"`
		AllowVolumeExpansion bool              `json:"allow_volume_expansion"`
		IsDefault            bool              `json:"is_default"`
		Labels               map[string]string `json:"labels"`
		CreatedAt            time.Time         `json:"created_at"`
	}
	// StorageClassDetail 表示 StorageClass 详情与干净 YAML。
	StorageClassDetail struct {
		StorageClassSummary
		Parameters   map[string]string `json:"parameters"`
		MountOptions []string          `json:"mount_options"`
		Annotations  map[string]string `json:"annotations"`
		YAML         string            `json:"yaml"`
	}
	createdNSNamed interface {
		createdNSName() (time.Time, string, string)
	}
	k8sObject interface {
		metav1.Object
		schema.ObjectKind
		runtime.Object
	}
	k8sObjPtr[T any] interface {
		*T
		k8sObject
	}
	k8sGetter[T any] interface {
		Get(context.Context, string, metav1.GetOptions) (*T, error)
	}
	k8sLister[L any] interface {
		List(context.Context, metav1.ListOptions) (*L, error)
	}
	k8sDeleter interface {
		Delete(context.Context, string, metav1.DeleteOptions) error
	}
	k8sPatcher[T any] interface {
		Patch(context.Context, string, types.PatchType, []byte, metav1.PatchOptions, ...string) (*T, error)
	}
	k8sGetUpdater[T any] interface {
		k8sGetter[T]
		Update(context.Context, *T, metav1.UpdateOptions) (*T, error)
	}
	k8sCRUD[T any] interface {
		k8sGetUpdater[T]
		k8sDeleter
		Create(context.Context, *T, metav1.CreateOptions) (*T, error)
	}
)

func (s ServiceSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func (s ConfigMapSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func (s SecretSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func (s IngressSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func (s PVCSummary) createdNSName() (time.Time, string, string) {
	return s.CreatedAt, s.Namespace, s.Name
}
func cond[T any](ok bool, a, b T) T {
	if ok {
		return a
	}
	return b
}
func derefOr[T any](p *T, def T) T {
	if p != nil {
		return *p
	}
	return def
}
func mapErr[In, Out any](v In, err error, fn func(In) Out) (Out, error) {
	if err != nil {
		var zero Out
		return zero, err
	}
	return fn(v), nil
}
func flatMapErr[In, Out any](v In, err error, fn func(In) (Out, error)) (Out, error) {
	if err != nil {
		var zero Out
		return zero, err
	}
	return fn(v)
}
func ptrTrue(p *bool) bool                        { return p != nil && *p }
func ptrStrOr[T ~string](p *T, fallback T) string { return string(cmp.Or(derefOr(p, ""), fallback)) }
func isPodTerminated(p *corev1.Pod) bool {
	return p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed
}
func boolFirstCmp(a, b, trueFirst bool) int { return cond(a == b, 0, cond(a == trueFirst, -1, 1)) }
func runParallel(fns ...func()) {
	var wg sync.WaitGroup
	wg.Add(len(fns))
	for _, fn := range fns {
		go func(f func()) { defer wg.Done(); f() }(fn)
	}
	wg.Wait()
}
func marshalCleanYAML(obj k8sObject, apiVersion, kind string) (string, error) {
	clean := obj.DeepCopyObject().(k8sObject)
	clean.SetManagedFields(nil)
	gv, _ := schema.ParseGroupVersion(apiVersion)
	clean.SetGroupVersionKind(gv.WithKind(kind))
	raw, err := yaml.Marshal(clean)
	if err != nil {
		return "", fmt.Errorf("marshal %s yaml: %w", strings.ToLower(kind), err)
	}
	return string(raw), nil
}
func mapSlice[In, Out any](in []In, fn func(*In) Out) []Out {
	out := make([]Out, len(in))
	for i := range in {
		out[i] = fn(&in[i])
	}
	return out
}
func mapPtrSlice[In, Out any](in []*In, fn func(*In) Out) []Out {
	out := make([]Out, len(in))
	for i, item := range in {
		out[i] = fn(item)
	}
	return out
}
func slicePointers[T any](items []T) []*T {
	out := make([]*T, len(items))
	for i := range items {
		out[i] = &items[i]
	}
	return out
}
func sortByCreatedNSName[T any](items []T, meta func(T) (time.Time, string, string)) {
	slices.SortFunc(items, func(a, b T) int {
		ta, nsa, na := meta(a)
		tb, nsb, nb := meta(b)
		return cmp.Or(tb.Compare(ta), cmp.Compare(nsa, nsb), cmp.Compare(na, nb))
	})
}
func sortCreatedNSName[T createdNSNamed](items []T) {
	sortByCreatedNSName(items, func(v T) (time.Time, string, string) { return v.createdNSName() })
}
func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
func sanitizeMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		if tk := strings.TrimSpace(k); tk != "" {
			out[tk] = strings.TrimSpace(v)
		}
	}
	return out
}
func qtyLookup(list corev1.ResourceList, milli bool, keys ...corev1.ResourceName) int64 {
	for _, k := range keys {
		if q, ok := list[k]; ok {
			return cond(milli, q.MilliValue(), q.Value())
		}
	}
	return 0
}
func listNSClient[L, In, Out any, C k8sLister[L]](ctx context.Context, ns string, opts metav1.ListOptions, clientOf func(string) C, itemsOf func(*L) []In, convert func(*In) Out, sortFn func([]Out)) ([]Out, error) {
	targetNS, err := resolveListNamespace(ns)
	return flatMapErr(targetNS, err, func(t string) ([]Out, error) {
		list, err := clientOf(t).List(ctx, opts)
		return mapErr(list, err, func(l *L) []Out {
			items := mapSlice(itemsOf(l), convert)
			if sortFn != nil {
				sortFn(items)
			}
			return items
		})
	})
}
func getNSObj[T any](ctx context.Context, ns, name string, g k8sGetter[T]) (*T, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return nil, err
	}
	return g.Get(ctx, strings.TrimSpace(name), metav1.GetOptions{})
}
func deleteNSObj(ctx context.Context, ns, name string, d k8sDeleter) error {
	if err := ValidateNamespaceName(ns); err != nil {
		return err
	}
	return d.Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}
func retryUpdate[T any](ctx context.Context, name string, rc k8sGetUpdater[T], mutate func(*T) (*T, error)) (*T, error) {
	var saved *T
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		cur, err := rc.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		next, err := mutate(cur)
		if err != nil {
			return err
		}
		saved, err = rc.Update(ctx, next, metav1.UpdateOptions{})
		return err
	})
	return saved, err
}
func retryUpdateNS[T, D any](ctx context.Context, ns, name string, rc k8sGetUpdater[T], mutate func(*T) *T, detail func() (D, error)) (D, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		var zero D
		return zero, err
	}
	u, err := retryUpdate(ctx, strings.TrimSpace(name), rc, func(cur *T) (*T, error) { return mutate(cur), nil })
	return flatMapErr(u, err, func(*T) (D, error) { return detail() })
}
func getTypedDetail[T any, PT k8sObjPtr[T], D any](ctx context.Context, ns, name, apiVer, kind string, namespaced, ignoreYAMLErr bool, g k8sGetter[T], build func(PT, string) (D, error)) (D, error) {
	var zero D
	if namespaced && ValidateNamespaceName(ns) != nil {
		return zero, ErrInvalidNamespaceName
	}
	obj, err := g.Get(ctx, strings.TrimSpace(name), metav1.GetOptions{})
	return flatMapErr(obj, err, func(o *T) (D, error) {
		rawYAML, yErr := marshalCleanYAML(PT(o), apiVer, kind)
		if yErr != nil && !ignoreYAMLErr {
			return zero, yErr
		}
		return build(PT(o), rawYAML)
	})
}
func applyTypedYAML[T any, PT k8sObjPtr[T], D any](ctx context.Context, ns, name, rawYAML, expectedKind string, namespaced bool, rc k8sGetUpdater[T], needCur func(PT) bool, mergeCur func(obj, cur PT) error, fetchDetail func() (D, error)) (D, error) {
	return applyTypedYAMLWithDryRun(ctx, ns, name, rawYAML, expectedKind, namespaced, rc, needCur, mergeCur, fetchDetail, nil)
}

func applyTypedYAMLWithDryRun[T any, PT k8sObjPtr[T], D any](ctx context.Context, ns, name, rawYAML, expectedKind string, namespaced bool, rc k8sGetUpdater[T], needCur func(PT) bool, mergeCur func(obj, cur PT) error, fetchDetail func() (D, error), buildDryRun func(PT) (D, error), dryRun ...bool) (D, error) {
	var zero D
	if namespaced && ValidateNamespaceName(ns) != nil {
		return zero, ErrInvalidNamespaceName
	}
	trimmed, name := strings.TrimSpace(rawYAML), strings.TrimSpace(name)
	if trimmed == "" {
		return zero, ErrInvalidYAMLPayload
	}
	var raw T
	if err := yaml.UnmarshalStrict([]byte(trimmed), &raw); err != nil {
		return zero, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
	}
	obj := PT(&raw)
	if err := verifyTargetIdentity(obj.GroupVersionKind().Kind, expectedKind, obj.GetName(), obj.GetNamespace(), name, ns); err != nil {
		return zero, err
	}
	if namespaced {
		obj.SetNamespace(ns)
	}
	obj.SetManagedFields(nil)
	if obj.GetResourceVersion() == "" || (needCur != nil && needCur(obj)) {
		cur, err := rc.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return zero, err
		}
		if cur != nil {
			obj.SetResourceVersion(cmp.Or(obj.GetResourceVersion(), PT(cur).GetResourceVersion()))
			if mergeCur != nil {
				if err := mergeCur(obj, PT(cur)); err != nil {
					return zero, err
				}
			}
		}
	}
	isDryRun := len(dryRun) > 0 && dryRun[0]
	opts := metav1.UpdateOptions{}
	if isDryRun {
		opts.DryRun = []string{metav1.DryRunAll}
	}
	u, err := rc.Update(ctx, (*T)(obj), opts)
	if err != nil {
		return zero, err
	}
	if isDryRun && buildDryRun != nil {
		target := PT(u)
		if u == nil {
			target = obj
		}
		return buildDryRun(target)
	}
	return fetchDetail()
}
func listPodsPtrs(ctx context.Context, c kubernetes.Interface, ns string) []*corev1.Pod {
	if pl, _ := c.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{}); pl != nil {
		return slicePointers(pl.Items)
	}
	return nil
}

// IsProtectedNamespace 判断命名空间是否属于禁止删除的系统保护命名空间。
func IsProtectedNamespace(name string) bool {
	t := strings.TrimSpace(name)
	return t == "default" || t == "aero-kube-system" || strings.HasPrefix(t, "kube-")
}

// ValidateNamespaceName 校验名称是否满足 Kubernetes DNS-1123 Label 规则。
func ValidateNamespaceName(name string) error {
	return cond(len(name) > 0 && len(name) <= 63 && dns1123LabelRegex.MatchString(name), nil, ErrInvalidNamespaceName)
}
func buildNamespaceSummaries(nsList []*corev1.Namespace, quotas []*corev1.ResourceQuota) []NamespaceSummary {
	quotasByNS := make(map[string][]corev1.ResourceQuota)
	for _, q := range quotas {
		quotasByNS[q.Namespace] = append(quotasByNS[q.Namespace], *q)
	}
	items := mapPtrSlice(nsList, func(ns *corev1.Namespace) NamespaceSummary { return toNamespaceSummary(ns, quotasByNS[ns.Name]) })
	slices.SortFunc(items, func(a, b NamespaceSummary) int {
		return cmp.Or(boolFirstCmp(a.IsSystem, b.IsSystem, false), cmp.Compare(a.Name, b.Name))
	})
	return items
}

// ListNamespaces 查询目标集群下的全部原生命名空间及其实时 ResourceQuota 使用率。
func ListNamespaces(ctx context.Context, c kubernetes.Interface) ([]NamespaceSummary, error) {
	var nsList *corev1.NamespaceList
	var quotaList *corev1.ResourceQuotaList
	var nsErr, qErr error
	runParallel(
		func() { nsList, nsErr = c.CoreV1().Namespaces().List(ctx, metav1.ListOptions{}) },
		func() { quotaList, qErr = c.CoreV1().ResourceQuotas("").List(ctx, metav1.ListOptions{}) },
	)
	return mapErr(struct{}{}, cmp.Or(nsErr, qErr), func(struct{}) []NamespaceSummary {
		return buildNamespaceSummaries(slicePointers(nsList.Items), slicePointers(quotaList.Items))
	})
}

// GetNamespace 查询单个命名空间的完整详情与原生 YAML。
func GetNamespace(ctx context.Context, c kubernetes.Interface, name string) (NamespaceDetail, error) {
	var ns *corev1.Namespace
	var quotas *corev1.ResourceQuotaList
	var limits *corev1.LimitRangeList
	var nsErr, qErr, lErr error
	runParallel(
		func() { ns, nsErr = c.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{}) },
		func() { quotas, qErr = c.CoreV1().ResourceQuotas(name).List(ctx, metav1.ListOptions{}) },
		func() { limits, lErr = c.CoreV1().LimitRanges(name).List(ctx, metav1.ListOptions{}) },
	)
	return flatMapErr(struct{}{}, cmp.Or(nsErr, qErr, lErr), func(struct{}) (NamespaceDetail, error) {
		ext, err := BuildNamespaceExtendedDetail(ns, quotas.Items, limits.Items, nil)
		if err != nil {
			return NamespaceDetail{}, err
		}
		return ext.NamespaceDetail, nil
	})
}

// CreateNamespace 创建原生命名空间，并在启用配额时联动创建受管 ResourceQuota 与 LimitRange。
func CreateNamespace(ctx context.Context, c kubernetes.Interface, p CreateNamespaceParams) (NamespaceDetail, error) {
	if err := ValidateNamespaceName(p.Name); err != nil {
		return NamespaceDetail{}, err
	}
	if p.Quota != nil && p.Quota.Enabled {
		if _, _, err := buildManagedQuotaObjects(p.Name, *p.Quota); err != nil {
			return NamespaceDetail{}, err
		}
	}
	lbls, anns := sanitizeMap(p.Labels), map[string]string{AnnotationManagedBy: "aero-kube"}
	lbls["kubernetes.io/metadata.name"] = p.Name
	for k, v := range map[string]string{AnnotationDisplayName: p.DisplayName, AnnotationDescription: p.Description, AnnotationCreator: p.Creator} {
		if v = strings.TrimSpace(v); v != "" {
			anns[k] = v
		}
	}
	if _, err := c.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: p.Name, Labels: lbls, Annotations: anns}}, metav1.CreateOptions{}); err != nil {
		return NamespaceDetail{}, err
	}
	if p.Quota != nil && p.Quota.Enabled {
		if err := UpsertOrDeleteManagedQuota(ctx, c, p.Name, *p.Quota); err != nil {
			rbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_ = c.CoreV1().Namespaces().Delete(rbCtx, p.Name, metav1.DeleteOptions{})
			return NamespaceDetail{}, err
		}
	}
	return GetNamespace(ctx, c, p.Name)
}

// UpdateNamespaceMetadata 更新原生命名空间的别名、描述与用户标签。
func UpdateNamespaceMetadata(ctx context.Context, c kubernetes.Interface, name string, p UpdateNamespaceParams) (NamespaceDetail, error) {
	u, err := retryUpdate(ctx, name, c.CoreV1().Namespaces(), func(ns *corev1.Namespace) (*corev1.Namespace, error) {
		updated := ns.DeepCopy()
		if updated.Annotations == nil {
			updated.Annotations = make(map[string]string)
		}
		for key, ptr := range map[string]*string{AnnotationDisplayName: p.DisplayName, AnnotationDescription: p.Description} {
			if ptr != nil {
				if val := strings.TrimSpace(*ptr); val == "" {
					delete(updated.Annotations, key)
				} else {
					updated.Annotations[key] = val
				}
			}
		}
		if p.Labels != nil {
			newLabels := sanitizeMap(p.Labels)
			for k, v := range updated.Labels {
				if _, exists := newLabels[k]; !exists && (strings.HasPrefix(k, "kubernetes.io/") || strings.HasPrefix(k, "pod-security.kubernetes.io/")) {
					newLabels[k] = v
				}
			}
			updated.Labels = newLabels
		}
		return updated, nil
	})
	return flatMapErr(u, err, func(*corev1.Namespace) (NamespaceDetail, error) { return GetNamespace(ctx, c, name) })
}
func upsertOrDeleteManaged[T any](ctx context.Context, name string, desired *T, rc k8sCRUD[T], merge func(cur, want *T) *T) error {
	if desired == nil {
		err := rc.Delete(ctx, name, metav1.DeleteOptions{})
		return cond(apierrors.IsNotFound(err), nil, err)
	}
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		cur, err := rc.Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			_, err = rc.Create(ctx, desired, metav1.CreateOptions{})
			return err
		}
		if err != nil {
			return err
		}
		_, err = rc.Update(ctx, merge(cur, desired), metav1.UpdateOptions{})
		return err
	})
}

// UpsertOrDeleteManagedQuota 创建、更新或移除命名空间下受管的 ResourceQuota 与 LimitRange。
func UpsertOrDeleteManagedQuota(ctx context.Context, c kubernetes.Interface, ns string, cfg QuotaConfig) error {
	if _, err := c.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{}); err != nil {
		return err
	}
	var quotaObj *corev1.ResourceQuota
	var limitObj *corev1.LimitRange
	if cfg.Enabled {
		var err error
		if quotaObj, limitObj, err = buildManagedQuotaObjects(ns, cfg); err != nil {
			return err
		}
	}
	if err := upsertOrDeleteManaged(ctx, ManagedQuotaName, quotaObj, c.CoreV1().ResourceQuotas(ns), func(cur, want *corev1.ResourceQuota) *corev1.ResourceQuota {
		cp := cur.DeepCopy()
		cp.Spec.Hard = want.Spec.Hard
		return cp
	}); err != nil {
		return err
	}
	return upsertOrDeleteManaged(ctx, ManagedLimitRangeName, limitObj, c.CoreV1().LimitRanges(ns), func(cur, want *corev1.LimitRange) *corev1.LimitRange {
		cp := cur.DeepCopy()
		cp.Spec.Limits = want.Spec.Limits
		return cp
	})
}

// DeleteNamespace 删除非系统保护的原生命名空间。
func DeleteNamespace(ctx context.Context, c kubernetes.Interface, name string) error {
	if IsProtectedNamespace(name) {
		return ErrProtectedNamespace
	}
	return c.CoreV1().Namespaces().Delete(ctx, name, metav1.DeleteOptions{})
}
func toNamespaceSummary(ns *corev1.Namespace, quotas []corev1.ResourceQuota) NamespaceSummary {
	lbls := copyStringMap(ns.Labels)
	delete(lbls, "kubernetes.io/metadata.name")
	return NamespaceSummary{ns.Name, ns.Annotations[AnnotationDisplayName], ns.Annotations[AnnotationDescription], ns.Annotations[AnnotationCreator], cmp.Or(string(ns.Status.Phase), string(corev1.NamespaceActive)), IsProtectedNamespace(ns.Name), lbls, summarizeQuotas(quotas), ns.CreationTimestamp.Time}
}
func summarizeQuotas(quotas []corev1.ResourceQuota) QuotaUsageSummary {
	if len(quotas) == 0 {
		return QuotaUsageSummary{}
	}
	s := QuotaUsageSummary{Configured: true}
	update := func(hardDst, usedDst *int64, hard, used corev1.ResourceList, milli bool, keys ...corev1.ResourceName) {
		if next := qtyLookup(hard, milli, keys...); next > 0 && (*hardDst <= 0 || next < *hardDst) {
			*hardDst = next
		}
		*usedDst = max(*usedDst, qtyLookup(used, milli, keys...))
	}
	for i := range quotas {
		hard, used := cond(len(quotas[i].Status.Hard) > 0, quotas[i].Status.Hard, quotas[i].Spec.Hard), quotas[i].Status.Used
		update(&s.CPURequestHardMilli, &s.CPURequestUsedMilli, hard, used, true, corev1.ResourceRequestsCPU, corev1.ResourceCPU)
		update(&s.CPULimitHardMilli, &s.CPULimitUsedMilli, hard, used, true, corev1.ResourceLimitsCPU)
		update(&s.MemRequestHardBytes, &s.MemRequestUsedBytes, hard, used, false, corev1.ResourceRequestsMemory, corev1.ResourceMemory)
		update(&s.MemLimitHardBytes, &s.MemLimitUsedBytes, hard, used, false, corev1.ResourceLimitsMemory)
		update(&s.PodsHard, &s.PodsUsed, hard, used, false, corev1.ResourcePods, "count/pods")
	}
	return s
}
func buildManagedQuotaObjects(ns string, cfg QuotaConfig) (*corev1.ResourceQuota, *corev1.LimitRange, error) {
	hard, defReq, defLim := corev1.ResourceList{}, corev1.ResourceList{}, corev1.ResourceList{}
	for _, e := range []struct {
		target     corev1.ResourceList
		key        corev1.ResourceName
		label, raw string
	}{
		{hard, corev1.ResourceRequestsCPU, string(corev1.ResourceRequestsCPU), cfg.CPURequest}, {hard, corev1.ResourceLimitsCPU, string(corev1.ResourceLimitsCPU), cfg.CPULimit},
		{hard, corev1.ResourceRequestsMemory, string(corev1.ResourceRequestsMemory), cfg.MemoryRequest}, {hard, corev1.ResourceLimitsMemory, string(corev1.ResourceLimitsMemory), cfg.MemoryLimit},
		{defReq, corev1.ResourceCPU, "default cpu", cfg.DefaultCPURequest}, {defLim, corev1.ResourceCPU, "default cpu", cfg.DefaultCPULimit},
		{defReq, corev1.ResourceMemory, "default memory", cfg.DefaultMemRequest}, {defLim, corev1.ResourceMemory, "default memory", cfg.DefaultMemLimit},
	} {
		if trimmed := strings.TrimSpace(e.raw); trimmed != "" {
			q, err := resource.ParseQuantity(trimmed)
			if err != nil || q.Sign() <= 0 {
				return nil, nil, fmt.Errorf("%w: %s=%q", ErrInvalidResourceQuantity, e.label, e.raw)
			}
			e.target[e.key] = q
		}
	}
	if cfg.PodLimit < 0 {
		return nil, nil, fmt.Errorf("%w: pod_limit=%d", ErrInvalidResourceQuantity, cfg.PodLimit)
	}
	if cfg.PodLimit > 0 {
		hard[corev1.ResourcePods] = *resource.NewQuantity(cfg.PodLimit, resource.DecimalSI)
	}
	for rawKey, rawVal := range cfg.ExtendedHard {
		k := strings.TrimSpace(rawKey)
		v := strings.TrimSpace(rawVal)
		if k == "" || v == "" {
			continue
		}
		resName := corev1.ResourceName(k)
		if isManagedCoreQuotaKey(resName) {
			continue
		}
		q, err := resource.ParseQuantity(v)
		if err != nil || q.Sign() <= 0 {
			return nil, nil, fmt.Errorf("%w: %s=%q", ErrInvalidResourceQuantity, k, rawVal)
		}
		hard[resName] = q
	}
	for _, c := range []struct {
		rl, ll     corev1.ResourceList
		rk, lk     corev1.ResourceName
		rLbl, lLbl string
	}{
		{hard, hard, corev1.ResourceRequestsCPU, corev1.ResourceLimitsCPU, "cpu_request", "cpu_limit"},
		{hard, hard, corev1.ResourceRequestsMemory, corev1.ResourceLimitsMemory, "memory_request", "memory_limit"},
		{defReq, defLim, corev1.ResourceCPU, corev1.ResourceCPU, "default_cpu_request", "default_cpu_limit"},
		{defReq, defLim, corev1.ResourceMemory, corev1.ResourceMemory, "default_memory_request", "default_memory_limit"},
	} {
		if reqQ, ok := c.rl[c.rk]; ok {
			if limQ, ok := c.ll[c.lk]; ok && reqQ.Cmp(limQ) > 0 {
				return nil, nil, fmt.Errorf("%w: %s (%s) > %s (%s)", ErrInvalidQuotaRange, c.rLbl, reqQ.String(), c.lLbl, limQ.String())
			}
		}
	}
	var quotaObj *corev1.ResourceQuota
	if len(hard) > 0 {
		quotaObj = &corev1.ResourceQuota{ObjectMeta: metav1.ObjectMeta{Name: ManagedQuotaName, Namespace: ns, Annotations: map[string]string{AnnotationManagedBy: "aero-kube"}}, Spec: corev1.ResourceQuotaSpec{Hard: hard}}
	}
	var limitObj *corev1.LimitRange
	if len(defReq) > 0 || len(defLim) > 0 {
		limitObj = &corev1.LimitRange{ObjectMeta: metav1.ObjectMeta{Name: ManagedLimitRangeName, Namespace: ns, Annotations: map[string]string{AnnotationManagedBy: "aero-kube"}}, Spec: corev1.LimitRangeSpec{Limits: []corev1.LimitRangeItem{{Type: corev1.LimitTypeContainer, Default: defLim, DefaultRequest: defReq}}}}
	}
	return quotaObj, limitObj, nil
}

// ListServices 查询命名空间（或 _all）下的 Service 列表。
func ListServices(ctx context.Context, c kubernetes.Interface, ns string) ([]ServiceSummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{}, c.CoreV1().Services, func(l *corev1.ServiceList) []corev1.Service { return l.Items }, toServiceSummary, sortCreatedNSName[ServiceSummary])
}

func listServiceEndpoints(ctx context.Context, c kubernetes.Interface, ns, name string) ([]ServiceEndpointAddress, error) {
	endpoints := make([]ServiceEndpointAddress, 0)
	addEP := func(ip string, node *string, ref *corev1.ObjectReference, ready bool) {
		podName := ""
		if ref != nil && ref.Kind == "Pod" {
			podName = ref.Name
		}
		endpoints = append(endpoints, ServiceEndpointAddress{ip, derefOr(node, ""), podName, ready})
	}
	trimmed := strings.TrimSpace(name)
	if esList, esErr := c.DiscoveryV1().EndpointSlices(ns).List(ctx, metav1.ListOptions{LabelSelector: labels.Set{"kubernetes.io/service-name": trimmed}.AsSelector().String()}); esErr == nil && esList != nil {
		type epKey struct {
			ip    string
			ready bool
		}
		seen := make(map[epKey]bool)
		for i := range esList.Items {
			for _, ep := range esList.Items[i].Endpoints {
				ready := derefOr(ep.Conditions.Ready, true)
				for _, addr := range ep.Addresses {
					if k := (epKey{addr, ready}); !seen[k] {
						seen[k] = true
						addEP(addr, ep.NodeName, ep.TargetRef, ready)
					}
				}
			}
		}
	} else if esErr != nil && !apierrors.IsNotFound(esErr) && !apierrors.IsForbidden(esErr) && !apierrors.IsMethodNotSupported(esErr) {
		return nil, esErr
	}
	if len(endpoints) == 0 {
		if ep, epErr := c.CoreV1().Endpoints(ns).Get(ctx, trimmed, metav1.GetOptions{}); epErr == nil && ep != nil {
			for _, s := range ep.Subsets {
				for _, a := range s.Addresses {
					addEP(a.IP, a.NodeName, a.TargetRef, true)
				}
				for _, a := range s.NotReadyAddresses {
					addEP(a.IP, a.NodeName, a.TargetRef, false)
				}
			}
		} else if epErr != nil && !apierrors.IsNotFound(epErr) && !apierrors.IsForbidden(epErr) {
			return nil, epErr
		}
	}
	return endpoints, nil
}

func buildServiceDetail(ctx context.Context, c kubernetes.Interface, svc *corev1.Service, rawYAML string) (ServiceDetail, error) {
	endpoints, err := listServiceEndpoints(ctx, c, svc.Namespace, svc.Name)
	if err != nil {
		return ServiceDetail{}, err
	}
	ipFamilies := make([]string, 0, len(svc.Spec.IPFamilies))
	for _, fam := range svc.Spec.IPFamilies {
		ipFamilies = append(ipFamilies, string(fam))
	}
	var matchingPods []ServiceMatchingPod
	if len(svc.Spec.Selector) > 0 {
		if pl, pErr := c.CoreV1().Pods(svc.Namespace).List(ctx, metav1.ListOptions{LabelSelector: labels.SelectorFromSet(svc.Spec.Selector).String()}); pErr == nil && pl != nil {
			matchingPods = make([]ServiceMatchingPod, 0, len(pl.Items))
			for i := range pl.Items {
				p := &pl.Items[i]
				ready := slices.ContainsFunc(p.Status.Conditions, func(cond corev1.PodCondition) bool {
					return cond.Type == corev1.PodReady && cond.Status == corev1.ConditionTrue
				})
				matchingPods = append(matchingPods, ServiceMatchingPod{
					Name:     p.Name,
					PodIP:    p.Status.PodIP,
					NodeName: p.Spec.NodeName,
					Status:   computePodDisplayStatus(p),
					Ready:    ready,
				})
			}
			slices.SortFunc(matchingPods, func(a, b ServiceMatchingPod) int { return cmp.Compare(a.Name, b.Name) })
		}
	}
	internalPolicy := ""
	if svc.Spec.InternalTrafficPolicy != nil {
		internalPolicy = string(*svc.Spec.InternalTrafficPolicy)
	}
	return ServiceDetail{
		ServiceSummary:        toServiceSummary(svc),
		SessionAffinity:       string(svc.Spec.SessionAffinity),
		ExternalTrafficPolicy: string(svc.Spec.ExternalTrafficPolicy),
		InternalTrafficPolicy: internalPolicy,
		IPFamilies:            ipFamilies,
		Annotations:           copyStringMap(svc.Annotations),
		Endpoints:             endpoints,
		MatchingPods:          matchingPods,
		YAML:                  rawYAML,
	}, nil
}

// GetService 获取单个 Service 详情、关联 Endpoints 与干净 YAML。
func GetService(ctx context.Context, c kubernetes.Interface, ns, name string) (ServiceDetail, error) {
	return getTypedDetail[corev1.Service](ctx, ns, name, "v1", "Service", true, false, c.CoreV1().Services(ns), func(svc *corev1.Service, y string) (ServiceDetail, error) {
		return buildServiceDetail(ctx, c, svc, y)
	})
}

// ListConfigMaps 查询命名空间（或 _all）下的 ConfigMap 列表。
func ListConfigMaps(ctx context.Context, c kubernetes.Interface, ns string) ([]ConfigMapSummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{}, c.CoreV1().ConfigMaps, func(l *corev1.ConfigMapList) []corev1.ConfigMap { return l.Items }, toConfigMapSummary, sortCreatedNSName[ConfigMapSummary])
}

func buildConfigMapDetail(cm *corev1.ConfigMap, rawYAML string) ConfigMapDetail {
	var binData map[string]string
	if len(cm.BinaryData) > 0 {
		binData = make(map[string]string, len(cm.BinaryData))
		for k, v := range cm.BinaryData {
			binData[k] = base64.StdEncoding.EncodeToString(v)
		}
	}
	return ConfigMapDetail{
		ConfigMapSummary: toConfigMapSummary(cm),
		Annotations:      copyStringMap(cm.Annotations),
		Data:             copyStringMap(cm.Data),
		BinaryData:       binData,
		YAML:             rawYAML,
	}
}

// GetConfigMap 获取 ConfigMap 完整数据与干净 YAML。
func GetConfigMap(ctx context.Context, c kubernetes.Interface, ns, name string) (ConfigMapDetail, error) {
	return getTypedDetail[corev1.ConfigMap](ctx, ns, name, "v1", "ConfigMap", true, false, c.CoreV1().ConfigMaps(ns), func(cm *corev1.ConfigMap, y string) (ConfigMapDetail, error) {
		return buildConfigMapDetail(cm, y), nil
	})
}

// ListSecrets 查询命名空间（或 _all）下的 Secret 脱敏摘要列表。
func ListSecrets(ctx context.Context, c kubernetes.Interface, ns string) ([]SecretSummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{}, c.CoreV1().Secrets, func(l *corev1.SecretList) []corev1.Secret { return l.Items }, toSecretSummary, sortCreatedNSName[SecretSummary])
}

func buildSecretMaskedDetail(s *corev1.Secret) (SecretDetail, error) {
	clean, anns := s.DeepCopy(), copyStringMap(s.Annotations)
	if len(clean.Data)+len(clean.StringData) > 0 {
		redacted := make(map[string]string, len(clean.Data)+len(clean.StringData))
		for k := range clean.Data {
			redacted[k] = secretRedactedValue
		}
		for k := range clean.StringData {
			redacted[k] = secretRedactedValue
		}
		clean.StringData, clean.Data = redacted, nil
	}
	if _, ok := anns[corev1.LastAppliedConfigAnnotation]; ok {
		clean.Annotations[corev1.LastAppliedConfigAnnotation], anns[corev1.LastAppliedConfigAnnotation] = secretRedactedValue, secretRedactedValue
	}
	y, yErr := marshalCleanYAML(clean, "v1", "Secret")
	return mapErr(y, yErr, func(raw string) SecretDetail { return SecretDetail{toSecretSummary(s), anns, raw} })
}

// GetSecretMasked 获取默认脱敏的 Secret 详情。
func GetSecretMasked(ctx context.Context, c kubernetes.Interface, ns, name string) (SecretDetail, error) {
	secret, err := getNSObj(ctx, ns, name, c.CoreV1().Secrets(ns))
	return flatMapErr(secret, err, buildSecretMaskedDetail)
}

// RevealSecretValues 按需解码读取 Secret 键值对。
func RevealSecretValues(ctx context.Context, c kubernetes.Interface, ns, name string) (SecretRevealResult, error) {
	secret, err := getNSObj(ctx, ns, name, c.CoreV1().Secrets(ns))
	return mapErr(secret, err, func(s *corev1.Secret) SecretRevealResult {
		entries := mapSlice(sortedMapKeys(s.Data), func(k *string) SecretRevealEntry {
			raw := s.Data[*k]
			return cond(utf8.Valid(raw), SecretRevealEntry{Key: *k, Value: string(raw)}, SecretRevealEntry{*k, fmt.Sprintf("<binary %d bytes>", len(raw)), true})
		})
		return SecretRevealResult{s.Name, s.Namespace, string(s.Type), entries}
	})
}

// ListIngresses 查询命名空间（或 _all）下的 Ingress 列表。
func ListIngresses(ctx context.Context, c kubernetes.Interface, ns string) ([]IngressSummary, error) {
	return listNSClient(ctx, ns, metav1.ListOptions{}, c.NetworkingV1().Ingresses, func(l *networkingv1.IngressList) []networkingv1.Ingress { return l.Items }, toIngressSummary, sortCreatedNSName[IngressSummary])
}

func buildIngressDetail(ctx context.Context, c kubernetes.Interface, ing *networkingv1.Ingress, rawYAML string) IngressDetail {
	tlsHosts := make([]string, 0)
	tlsSecrets := make([]string, 0)
	seenSecrets := make(map[string]bool)
	for _, t := range ing.Spec.TLS {
		tlsHosts = append(tlsHosts, t.Hosts...)
		if sn := strings.TrimSpace(t.SecretName); sn != "" && !seenSecrets[sn] {
			seenSecrets[sn] = true
			tlsSecrets = append(tlsSecrets, sn)
		}
	}
	summary := toIngressSummary(ing)
	type svcProbe struct {
		exists     bool
		ready, tot int
	}
	probes := make(map[string]svcProbe)
	seenPair := make(map[string]bool)
	backendHealths := make([]IngressBackendHealth, 0, len(summary.Rules))
	for _, r := range summary.Rules {
		if r.ServiceName == "" {
			continue
		}
		pairKey := r.ServiceName + ":" + r.ServicePort
		if seenPair[pairKey] {
			continue
		}
		seenPair[pairKey] = true
		p, ok := probes[r.ServiceName]
		if !ok {
			if _, sErr := c.CoreV1().Services(ing.Namespace).Get(ctx, r.ServiceName, metav1.GetOptions{}); sErr == nil {
				p.exists = true
			}
			if eps, epErr := listServiceEndpoints(ctx, c, ing.Namespace, r.ServiceName); epErr == nil {
				p.tot = len(eps)
				for _, ep := range eps {
					if ep.Ready {
						p.ready++
					}
				}
			}
			probes[r.ServiceName] = p
		}
		backendHealths = append(backendHealths, IngressBackendHealth{
			ServiceName:    r.ServiceName,
			ServicePort:    r.ServicePort,
			Exists:         p.exists,
			ReadyEndpoints: p.ready,
			TotalEndpoints: p.tot,
		})
	}
	return IngressDetail{
		IngressSummary: summary,
		TLSHosts:       tlsHosts,
		TLSSecrets:     tlsSecrets,
		BackendHealths: backendHealths,
		Annotations:    copyStringMap(ing.Annotations),
		YAML:           rawYAML,
	}
}

// GetIngress 获取单个 Ingress 详情与干净 YAML。
func GetIngress(ctx context.Context, c kubernetes.Interface, ns, name string) (IngressDetail, error) {
	return getTypedDetail[networkingv1.Ingress](ctx, ns, name, "networking.k8s.io/v1", "Ingress", true, true, c.NetworkingV1().Ingresses(ns), func(ing *networkingv1.Ingress, y string) (IngressDetail, error) {
		return buildIngressDetail(ctx, c, ing, y), nil
	})
}

// ListPVCs 查询命名空间（或 _all）下的 PVC 列表并关联挂载它的活跃 Pod。
func ListPVCs(ctx context.Context, c kubernetes.Interface, ns string) ([]PVCSummary, error) {
	targetNS, err := resolveListNamespace(ns)
	return flatMapErr(targetNS, err, func(t string) ([]PVCSummary, error) {
		list, err := c.CoreV1().PersistentVolumeClaims(t).List(ctx, metav1.ListOptions{})
		return mapErr(list, err, func(l *corev1.PersistentVolumeClaimList) []PVCSummary {
			return buildPVCSummaries(slicePointers(l.Items), listPodsPtrs(ctx, c, t))
		})
	})
}

func buildPVCDetail(ctx context.Context, c kubernetes.Interface, pvc *corev1.PersistentVolumeClaim, rawYAML string) PVCDetail {
	conds := make([]WorkloadCondition, 0, len(pvc.Status.Conditions))
	for _, condItem := range pvc.Status.Conditions {
		conds = append(conds, WorkloadCondition{
			Type:    string(condItem.Type),
			Status:  string(condItem.Status),
			Reason:  condItem.Reason,
			Message: condItem.Message,
		})
	}
	return PVCDetail{
		PVCSummary:       buildPVCSummaries([]*corev1.PersistentVolumeClaim{pvc}, listPodsPtrs(ctx, c, pvc.Namespace))[0],
		RequestedStorage: quantityString(pvc.Spec.Resources.Requests, corev1.ResourceStorage),
		Conditions:       conds,
		Annotations:      copyStringMap(pvc.Annotations),
		YAML:             rawYAML,
	}
}

// GetPVC 获取单个 PVC 详情与干净 YAML。
func GetPVC(ctx context.Context, c kubernetes.Interface, ns, name string) (PVCDetail, error) {
	return getTypedDetail[corev1.PersistentVolumeClaim](ctx, ns, name, "v1", "PersistentVolumeClaim", true, true, c.CoreV1().PersistentVolumeClaims(ns), func(pvc *corev1.PersistentVolumeClaim, y string) (PVCDetail, error) {
		return buildPVCDetail(ctx, c, pvc, y), nil
	})
}

// ListStorageClasses 查询集群级 StorageClass 列表。
func ListStorageClasses(ctx context.Context, c kubernetes.Interface) ([]StorageClassSummary, error) {
	list, err := c.StorageV1().StorageClasses().List(ctx, metav1.ListOptions{})
	return mapErr(list, err, func(l *storagev1.StorageClassList) []StorageClassSummary {
		items := mapSlice(l.Items, toStorageClassSummary)
		sortStorageClasses(items)
		return items
	})
}

func buildStorageClassDetail(sc *storagev1.StorageClass, rawYAML string) StorageClassDetail {
	return StorageClassDetail{toStorageClassSummary(sc), copyStringMap(sc.Parameters), append([]string{}, sc.MountOptions...), copyStringMap(sc.Annotations), rawYAML}
}

// GetStorageClass 获取单个 StorageClass 详情与干净 YAML。
func GetStorageClass(ctx context.Context, c kubernetes.Interface, name string) (StorageClassDetail, error) {
	return getTypedDetail[storagev1.StorageClass](ctx, "", name, "storage.k8s.io/v1", "StorageClass", false, true, c.StorageV1().StorageClasses(), func(sc *storagev1.StorageClass, y string) (StorageClassDetail, error) {
		return buildStorageClassDetail(sc, y), nil
	})
}

// DeleteWorkload 删除指定工作负载。
func DeleteWorkload(ctx context.Context, c kubernetes.Interface, kind WorkloadKind, ns, name string) error {
	if err := ValidateNamespaceName(ns); err != nil {
		return err
	}
	ops, err := getWorkloadOps(kind)
	if err != nil {
		return err
	}
	policy := metav1.DeletePropagationBackground
	return ops.del(c, ns).Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{PropagationPolicy: &policy})
}

// DeleteService 删除指定命名空间下的 Service。
func DeleteService(ctx context.Context, c kubernetes.Interface, ns, name string) error {
	return deleteNSObj(ctx, ns, name, c.CoreV1().Services(ns))
}

// DeleteIngress 删除指定命名空间下的 Ingress。
func DeleteIngress(ctx context.Context, c kubernetes.Interface, ns, name string) error {
	return deleteNSObj(ctx, ns, name, c.NetworkingV1().Ingresses(ns))
}

// DeleteConfigMap 删除指定命名空间下的 ConfigMap。
func DeleteConfigMap(ctx context.Context, c kubernetes.Interface, ns, name string) error {
	return deleteNSObj(ctx, ns, name, c.CoreV1().ConfigMaps(ns))
}

// DeleteSecret 删除指定命名空间下的 Secret。
func DeleteSecret(ctx context.Context, c kubernetes.Interface, ns, name string) error {
	return deleteNSObj(ctx, ns, name, c.CoreV1().Secrets(ns))
}

// DeletePVC 删除指定命名空间下的 PersistentVolumeClaim。
func DeletePVC(ctx context.Context, c kubernetes.Interface, ns, name string) error {
	return deleteNSObj(ctx, ns, name, c.CoreV1().PersistentVolumeClaims(ns))
}

// DeleteStorageClass 删除集群级 StorageClass。
func DeleteStorageClass(ctx context.Context, c kubernetes.Interface, name string) error {
	return c.StorageV1().StorageClasses().Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

// ApplyServiceYAML 严格校验并更新 Service YAML（支持可选 dryRun 参数）。
func ApplyServiceYAML(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, dryRun ...bool) (ServiceDetail, error) {
	return applyTypedYAMLWithDryRun[corev1.Service](ctx, ns, name, rawYAML, "Service", true, c.CoreV1().Services(ns),
		func(o *corev1.Service) bool { return o.Spec.ClusterIP == "" || len(o.Spec.ClusterIPs) == 0 },
		func(o, cur *corev1.Service) error {
			o.Spec.ClusterIP = cmp.Or(o.Spec.ClusterIP, cur.Spec.ClusterIP)
			if len(o.Spec.ClusterIPs) == 0 && len(cur.Spec.ClusterIPs) > 0 {
				o.Spec.ClusterIPs = append([]string(nil), cur.Spec.ClusterIPs...)
			}
			return nil
		},
		func() (ServiceDetail, error) { return GetService(ctx, c, ns, name) },
		func(o *corev1.Service) (ServiceDetail, error) {
			y, err := marshalCleanYAML(o, "v1", "Service")
			if err != nil {
				return ServiceDetail{}, err
			}
			return buildServiceDetail(ctx, c, o, y)
		}, dryRun...)
}

// ApplyIngressYAML 严格校验并更新 Ingress YAML（支持可选 dryRun 参数）。
func ApplyIngressYAML(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, dryRun ...bool) (IngressDetail, error) {
	return applyTypedYAMLWithDryRun[networkingv1.Ingress](ctx, ns, name, rawYAML, "Ingress", true, c.NetworkingV1().Ingresses(ns), nil, nil,
		func() (IngressDetail, error) { return GetIngress(ctx, c, ns, name) },
		func(o *networkingv1.Ingress) (IngressDetail, error) {
			y, _ := marshalCleanYAML(o, "networking.k8s.io/v1", "Ingress")
			return buildIngressDetail(ctx, c, o, y), nil
		}, dryRun...)
}

// ApplyConfigMapYAML 严格校验并更新 ConfigMap YAML（支持可选 dryRun 参数）。
func ApplyConfigMapYAML(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, dryRun ...bool) (ConfigMapDetail, error) {
	return applyTypedYAMLWithDryRun[corev1.ConfigMap](ctx, ns, name, rawYAML, "ConfigMap", true, c.CoreV1().ConfigMaps(ns), nil, nil,
		func() (ConfigMapDetail, error) { return GetConfigMap(ctx, c, ns, name) },
		func(o *corev1.ConfigMap) (ConfigMapDetail, error) {
			y, err := marshalCleanYAML(o, "v1", "ConfigMap")
			if err != nil {
				return ConfigMapDetail{}, err
			}
			return buildConfigMapDetail(o, y), nil
		}, dryRun...)
}

// ApplySecretYAML 严格校验并更新 Secret YAML，自动保护脱敏占位符不被回写覆盖生产密钥（支持可选 dryRun 参数）。
func ApplySecretYAML(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, dryRun ...bool) (SecretDetail, error) {
	return applyTypedYAMLWithDryRun[corev1.Secret](ctx, ns, name, rawYAML, "Secret", true, c.CoreV1().Secrets(ns), func(*corev1.Secret) bool { return true }, func(obj, cur *corev1.Secret) error {
		restore := func(k string) error {
			orig, ok := cur.Data[k]
			if !ok {
				return fmt.Errorf("%w: secret key %q contains redacted placeholder without existing value", ErrInvalidYAMLPayload, k)
			}
			if obj.Data == nil {
				obj.Data = make(map[string][]byte)
			}
			obj.Data[k] = append([]byte(nil), orig...)
			return nil
		}
		for k, v := range obj.StringData {
			if v == secretRedactedValue {
				if err := restore(k); err != nil {
					return err
				}
				delete(obj.StringData, k)
			}
		}
		for k, v := range obj.Data {
			if string(v) == secretRedactedValue {
				if err := restore(k); err != nil {
					return err
				}
			}
		}
		if obj.Annotations[corev1.LastAppliedConfigAnnotation] == secretRedactedValue {
			if origAnn, ok := cur.Annotations[corev1.LastAppliedConfigAnnotation]; ok {
				obj.Annotations[corev1.LastAppliedConfigAnnotation] = origAnn
			} else {
				delete(obj.Annotations, corev1.LastAppliedConfigAnnotation)
			}
		}
		return nil
	},
		func() (SecretDetail, error) { return GetSecretMasked(ctx, c, ns, name) },
		buildSecretMaskedDetail, dryRun...)
}

// ApplyPVCYAML 严格校验并更新 PVC YAML（支持可选 dryRun 参数）。
func ApplyPVCYAML(ctx context.Context, c kubernetes.Interface, ns, name, rawYAML string, dryRun ...bool) (PVCDetail, error) {
	return applyTypedYAMLWithDryRun[corev1.PersistentVolumeClaim](ctx, ns, name, rawYAML, "PersistentVolumeClaim", true, c.CoreV1().PersistentVolumeClaims(ns), nil, nil,
		func() (PVCDetail, error) { return GetPVC(ctx, c, ns, name) },
		func(o *corev1.PersistentVolumeClaim) (PVCDetail, error) {
			y, _ := marshalCleanYAML(o, "v1", "PersistentVolumeClaim")
			return buildPVCDetail(ctx, c, o, y), nil
		}, dryRun...)
}

// ApplyStorageClassYAML 严格校验并更新 StorageClass YAML（支持可选 dryRun 参数）。
func ApplyStorageClassYAML(ctx context.Context, c kubernetes.Interface, name, rawYAML string, dryRun ...bool) (StorageClassDetail, error) {
	return applyTypedYAMLWithDryRun[storagev1.StorageClass](ctx, "", name, rawYAML, "StorageClass", false, c.StorageV1().StorageClasses(), nil, nil,
		func() (StorageClassDetail, error) { return GetStorageClass(ctx, c, name) },
		func(o *storagev1.StorageClass) (StorageClassDetail, error) {
			y, _ := marshalCleanYAML(o, "storage.k8s.io/v1", "StorageClass")
			return buildStorageClassDetail(o, y), nil
		}, dryRun...)
}

// UpdateConfigMapData 可视化替换 ConfigMap 的字符串与可选二进制（Base64 编码）键值对；binaryData 为 nil 时保留原有 BinaryData。
func UpdateConfigMapData(ctx context.Context, c kubernetes.Interface, ns, name string, data map[string]string, binaryData ...map[string]string) (ConfigMapDetail, error) {
	var decodedBin map[string][]byte
	hasBinaryUpdate := len(binaryData) > 0 && binaryData[0] != nil
	if hasBinaryUpdate {
		decodedBin = make(map[string][]byte, len(binaryData[0]))
		for k, v := range binaryData[0] {
			k = strings.TrimSpace(k)
			if k == "" {
				continue
			}
			rawBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(v))
			if err != nil {
				return ConfigMapDetail{}, fmt.Errorf("%w: invalid base64 value for binary_data key %q: %w", ErrInvalidYAMLPayload, k, err)
			}
			decodedBin[k] = rawBytes
		}
	}
	return retryUpdateNS(ctx, ns, name, c.CoreV1().ConfigMaps(ns), func(cm *corev1.ConfigMap) *corev1.ConfigMap {
		updated, clean := cm.DeepCopy(), make(map[string]string, len(data))
		for k, v := range data {
			if k = strings.TrimSpace(k); k != "" {
				clean[k] = v
			}
		}
		updated.Data = clean
		if hasBinaryUpdate {
			updated.BinaryData = decodedBin
		}
		return updated
	}, func() (ConfigMapDetail, error) { return GetConfigMap(ctx, c, ns, name) })
}

// UpdateSecretData 可视化更新 Secret 的明文键值对。
func UpdateSecretData(ctx context.Context, c kubernetes.Interface, ns, name string, data map[string]string) (SecretDetail, error) {
	return retryUpdateNS(ctx, ns, name, c.CoreV1().Secrets(ns), func(sec *corev1.Secret) *corev1.Secret {
		updated, nextData := sec.DeepCopy(), make(map[string][]byte, len(data))
		for k, v := range data {
			if k = strings.TrimSpace(k); k != "" {
				orig, exists := sec.Data[k]
				nextData[k] = cond(exists && (v == secretRedactedValue || (strings.HasPrefix(v, "<binary ") && strings.HasSuffix(v, " bytes>"))), append([]byte(nil), orig...), []byte(v))
			}
		}
		updated.Data, updated.StringData = nextData, nil
		return updated
	}, func() (SecretDetail, error) { return GetSecretMasked(ctx, c, ns, name) })
}
func toServiceSummary(svc *corev1.Service) ServiceSummary {
	ports := mapSlice(svc.Spec.Ports, func(p *corev1.ServicePort) ServicePortItem {
		t := p.TargetPort.String()
		return ServicePortItem{p.Name, cmp.Or(string(p.Protocol), "TCP"), p.Port, cond(t == "" || t == "0", strconv.Itoa(int(p.Port)), t), p.NodePort}
	})
	extIPs := append([]string{}, svc.Spec.ExternalIPs...)
	for _, ing := range svc.Status.LoadBalancer.Ingress {
		if addr := cmp.Or(ing.IP, ing.Hostname); addr != "" {
			extIPs = append(extIPs, addr)
		}
	}
	if svc.Spec.ExternalName != "" {
		extIPs = append(extIPs, svc.Spec.ExternalName)
	}
	return ServiceSummary{svc.Name, svc.Namespace, cmp.Or(string(svc.Spec.Type), string(corev1.ServiceTypeClusterIP)), svc.Spec.ClusterIP, extIPs, ports, copyStringMap(svc.Spec.Selector), copyStringMap(svc.Labels), svc.CreationTimestamp.Time}
}
func toConfigMapSummary(cm *corev1.ConfigMap) ConfigMapSummary {
	keys, binKeys := sortedMapKeys(cm.Data), sortedMapKeys(cm.BinaryData)
	return ConfigMapSummary{cm.Name, cm.Namespace, keys, binKeys, len(keys) + len(binKeys), ptrTrue(cm.Immutable), copyStringMap(cm.Labels), cm.CreationTimestamp.Time}
}
func toSecretSummary(s *corev1.Secret) SecretSummary {
	keys := sortedMapKeys(s.Data)
	return SecretSummary{s.Name, s.Namespace, string(s.Type), keys, len(keys), ptrTrue(s.Immutable), copyStringMap(s.Labels), s.CreationTimestamp.Time}
}
func toIngressSummary(ing *networkingv1.Ingress) IngressSummary {
	portStr := func(p networkingv1.ServiceBackendPort) string {
		return cmp.Or(p.Name, cond(p.Number > 0, strconv.Itoa(int(p.Number)), ""))
	}
	hostSet, hosts, rules := make(map[string]bool), make([]string, 0), make([]IngressRuleItem, 0)
	for _, r := range ing.Spec.Rules {
		if r.Host != "" && !hostSet[r.Host] {
			hostSet[r.Host], hosts = true, append(hosts, r.Host)
		}
		if r.HTTP != nil {
			for _, p := range r.HTTP.Paths {
				svcName, svcPort := "", ""
				if p.Backend.Service != nil {
					svcName, svcPort = p.Backend.Service.Name, portStr(p.Backend.Service.Port)
				}
				rules = append(rules, IngressRuleItem{r.Host, p.Path, ptrStrOr(p.PathType, networkingv1.PathTypePrefix), svcName, svcPort})
			}
		}
	}
	if ing.Spec.DefaultBackend != nil && ing.Spec.DefaultBackend.Service != nil {
		svc := ing.Spec.DefaultBackend.Service
		rules = append(rules, IngressRuleItem{"*", "/*", "DefaultBackend", svc.Name, portStr(svc.Port)})
	}
	addrs := make([]string, 0, len(ing.Status.LoadBalancer.Ingress))
	for _, lb := range ing.Status.LoadBalancer.Ingress {
		if addr := cmp.Or(lb.IP, lb.Hostname); addr != "" {
			addrs = append(addrs, addr)
		}
	}
	className := ing.Annotations["kubernetes.io/ingress.class"]
	if ing.Spec.IngressClassName != nil {
		className = *ing.Spec.IngressClassName
	}
	return IngressSummary{ing.Name, ing.Namespace, className, hosts, addrs, len(ing.Spec.TLS) > 0, rules, copyStringMap(ing.Labels), ing.CreationTimestamp.Time}
}
func buildPVCSummaries(pvcs []*corev1.PersistentVolumeClaim, pods []*corev1.Pod) []PVCSummary {
	mountedBy, seen := make(map[string][]string), make(map[string]bool)
	for _, pod := range pods {
		if !isPodTerminated(pod) {
			for _, v := range pod.Spec.Volumes {
				if v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName != "" {
					if key, dedup := pod.Namespace+"/"+v.PersistentVolumeClaim.ClaimName, pod.Namespace+"/"+v.PersistentVolumeClaim.ClaimName+"\x00"+pod.Name; !seen[dedup] {
						seen[dedup], mountedBy[key] = true, append(mountedBy[key], pod.Name)
					}
				}
			}
		}
	}
	items := mapPtrSlice(pvcs, func(pvc *corev1.PersistentVolumeClaim) PVCSummary {
		mounted := append([]string{}, mountedBy[pvc.Namespace+"/"+pvc.Name]...)
		slices.Sort(mounted)
		storageClass := pvc.Annotations["volume.beta.kubernetes.io/storage-class"]
		if pvc.Spec.StorageClassName != nil {
			storageClass = *pvc.Spec.StorageClassName
		}
		return PVCSummary{
			pvc.Name, pvc.Namespace, cond(pvc.DeletionTimestamp != nil, "Terminating", cmp.Or(string(pvc.Status.Phase), string(corev1.ClaimPending))), pvc.Spec.VolumeName,
			storageClass,
			cmp.Or(quantityString(pvc.Status.Capacity, corev1.ResourceStorage), quantityString(pvc.Spec.Resources.Requests, corev1.ResourceStorage)),
			mapSlice(pvc.Spec.AccessModes, func(m *corev1.PersistentVolumeAccessMode) string {
				return cmp.Or(pvcAccessModeShortNames[*m], string(*m))
			}),
			ptrStrOr(pvc.Spec.VolumeMode, corev1.PersistentVolumeFilesystem), mounted, copyStringMap(pvc.Labels), pvc.CreationTimestamp.Time,
		}
	})
	sortCreatedNSName(items)
	return items
}
func toStorageClassSummary(sc *storagev1.StorageClass) StorageClassSummary {
	isDef := sc.Annotations["storageclass.kubernetes.io/is-default-class"] == "true" || sc.Annotations["storageclass.beta.kubernetes.io/is-default-class"] == "true"
	return StorageClassSummary{sc.Name, sc.Provisioner, ptrStrOr(sc.ReclaimPolicy, corev1.PersistentVolumeReclaimDelete), ptrStrOr(sc.VolumeBindingMode, storagev1.VolumeBindingImmediate), ptrTrue(sc.AllowVolumeExpansion), isDef, copyStringMap(sc.Labels), sc.CreationTimestamp.Time}
}
func sortStorageClasses(items []StorageClassSummary) {
	slices.SortFunc(items, func(a, b StorageClassSummary) int {
		return cmp.Or(boolFirstCmp(a.IsDefault, b.IsDefault, true), cmp.Compare(a.Name, b.Name))
	})
}
