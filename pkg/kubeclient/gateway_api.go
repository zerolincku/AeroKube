package kubeclient

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"sigs.k8s.io/yaml"
)

const (
	// GatewayAPIGroup 是 Kubernetes Gateway API 的标准 API Group。
	GatewayAPIGroup = "gateway.networking.k8s.io"

	gatewayClassesCRDName = "gatewayclasses." + GatewayAPIGroup
	gatewaysCRDName       = "gateways." + GatewayAPIGroup
	httpRoutesCRDName     = "httproutes." + GatewayAPIGroup
)

// ErrGatewayAPINotInstalled 表示目标集群未安装 Gateway API 对应 CRD。
var ErrGatewayAPINotInstalled = errors.New("gateway api crd not installed")

// GatewayAPICapabilities 描述目标集群已安装的 Gateway API 版本能力。
type GatewayAPICapabilities struct {
	Installed           bool   `json:"installed"`
	GatewayClassVersion string `json:"gateway_class_version"`
	GatewayVersion      string `json:"gateway_version"`
	HTTPRouteVersion    string `json:"http_route_version"`
}

// GatewayClassSummary 描述 GatewayClass 列表摘要。
type GatewayClassSummary struct {
	Name           string            `json:"name"`
	APIVersion     string            `json:"api_version"`
	ControllerName string            `json:"controller_name"`
	Description    string            `json:"description"`
	Accepted       bool              `json:"accepted"`
	StatusReason   string            `json:"status_reason"`
	StatusMessage  string            `json:"status_message"`
	Labels         map[string]string `json:"labels"`
	CreatedAt      time.Time         `json:"created_at"`
}

// GatewayClassDetail 描述单个 GatewayClass 详情与 YAML。
type GatewayClassDetail struct {
	GatewayClassSummary
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// GatewayListenerInfo 描述 Gateway 的单个监听器配置。
type GatewayListenerInfo struct {
	Name           string `json:"name"`
	Protocol       string `json:"protocol"`
	Port           int64  `json:"port"`
	Hostname       string `json:"hostname"`
	TLSMode        string `json:"tls_mode"`
	AttachedRoutes int64  `json:"attached_routes"`
}

// GatewaySummary 描述 Gateway 列表摘要。
type GatewaySummary struct {
	Name             string                `json:"name"`
	Namespace        string                `json:"namespace"`
	APIVersion       string                `json:"api_version"`
	GatewayClassName string                `json:"gateway_class_name"`
	Listeners        []GatewayListenerInfo `json:"listeners"`
	Addresses        []string              `json:"addresses"`
	Programmed       bool                  `json:"programmed"`
	Accepted         bool                  `json:"accepted"`
	AttachedRoutes   int64                 `json:"attached_routes"`
	StatusReason     string                `json:"status_reason"`
	StatusMessage    string                `json:"status_message"`
	Labels           map[string]string     `json:"labels"`
	CreatedAt        time.Time             `json:"created_at"`
}

// GatewayDetail 描述单个 Gateway 详情与 YAML。
type GatewayDetail struct {
	GatewaySummary
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// GatewayParentRefInfo 描述 HTTPRoute 绑定的父网关及其挂载状态。
type GatewayParentRefInfo struct {
	Name         string `json:"name"`
	Namespace    string `json:"namespace"`
	SectionName  string `json:"section_name"`
	Accepted     bool   `json:"accepted"`
	ResolvedRefs bool   `json:"resolved_refs"`
}

// HTTPRouteBackendInfo 描述 HTTPRoute 转发后端目标。
type HTTPRouteBackendInfo struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Port      int64  `json:"port"`
	Weight    int64  `json:"weight"`
}

// HTTPRouteRuleInfo 描述 HTTPRoute 的单条路由转发规则。
type HTTPRouteRuleInfo struct {
	Matches  []string               `json:"matches"`
	Backends []HTTPRouteBackendInfo `json:"backends"`
}

// HTTPRouteSummary 描述 HTTPRoute 列表摘要。
type HTTPRouteSummary struct {
	Name         string                 `json:"name"`
	Namespace    string                 `json:"namespace"`
	APIVersion   string                 `json:"api_version"`
	Hostnames    []string               `json:"hostnames"`
	ParentRefs   []GatewayParentRefInfo `json:"parent_refs"`
	Rules        []HTTPRouteRuleInfo    `json:"rules"`
	Accepted     bool                   `json:"accepted"`
	ResolvedRefs bool                   `json:"resolved_refs"`
	Labels       map[string]string      `json:"labels"`
	CreatedAt    time.Time              `json:"created_at"`
}

// HTTPRouteDetail 描述单个 HTTPRoute 详情与 YAML。
type HTTPRouteDetail struct {
	HTTPRouteSummary
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// DetectGatewayAPICapabilities 根据集群已安装的 CRD 摘要探测 Gateway API 版本能力。
func DetectGatewayAPICapabilities(crds []CRDSummary) GatewayAPICapabilities {
	var caps GatewayAPICapabilities
	for i := range crds {
		crd := crds[i]
		if crd.Group != GatewayAPIGroup {
			continue
		}
		ver := pickPreferredGatewayVersion(crd)
		if ver == "" {
			continue
		}
		switch crd.Name {
		case gatewayClassesCRDName:
			caps.GatewayClassVersion = ver
		case gatewaysCRDName:
			caps.GatewayVersion = ver
		case httpRoutesCRDName:
			caps.HTTPRouteVersion = ver
		}
	}
	caps.Installed = caps.GatewayClassVersion != "" || caps.GatewayVersion != "" || caps.HTTPRouteVersion != ""
	return caps
}

func pickPreferredGatewayVersion(crd CRDSummary) string {
	for _, preferred := range []string{"v1", "v1beta1"} {
		for _, v := range crd.Versions {
			if v == preferred {
				return preferred
			}
		}
	}
	if crd.PreferredVersion != "" {
		return crd.PreferredVersion
	}
	if len(crd.Versions) > 0 {
		return crd.Versions[0]
	}
	return ""
}

// ListGatewayClasses 查询集群级 GatewayClass 列表。
func ListGatewayClasses(ctx context.Context, dynClient dynamic.Interface, version string) ([]GatewayClassSummary, error) {
	if dynClient == nil {
		return nil, errors.New("dynamic client is nil")
	}
	if strings.TrimSpace(version) == "" {
		return nil, ErrGatewayAPINotInstalled
	}
	gvr := schema.GroupVersionResource{Group: GatewayAPIGroup, Version: version, Resource: "gatewayclasses"}
	list, err := dynClient.Resource(gvr).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	items := make([]GatewayClassSummary, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, buildGatewayClassSummary(&list.Items[i]))
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, nil
}

// GetGatewayClass 查询单个 GatewayClass 详情与 YAML。
func GetGatewayClass(ctx context.Context, dynClient dynamic.Interface, version, name string) (GatewayClassDetail, error) {
	if dynClient == nil {
		return GatewayClassDetail{}, errors.New("dynamic client is nil")
	}
	if strings.TrimSpace(version) == "" {
		return GatewayClassDetail{}, ErrGatewayAPINotInstalled
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return GatewayClassDetail{}, errors.New("gatewayclass name is required")
	}
	gvr := schema.GroupVersionResource{Group: GatewayAPIGroup, Version: version, Resource: "gatewayclasses"}
	obj, err := dynClient.Resource(gvr).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return GatewayClassDetail{}, err
	}
	return buildGatewayClassDetail(obj)
}

// ApplyGatewayClassYAML 通过 YAML 更新集群级 GatewayClass。
func ApplyGatewayClassYAML(ctx context.Context, dynClient dynamic.Interface, version, name, yamlContent string) (GatewayClassDetail, error) {
	if dynClient == nil {
		return GatewayClassDetail{}, errors.New("dynamic client is nil")
	}
	if strings.TrimSpace(version) == "" {
		return GatewayClassDetail{}, ErrGatewayAPINotInstalled
	}
	obj, err := parseGatewayYAML(yamlContent, "GatewayClass", "", name, false)
	if err != nil {
		return GatewayClassDetail{}, err
	}
	gvr := schema.GroupVersionResource{Group: GatewayAPIGroup, Version: version, Resource: "gatewayclasses"}
	res := dynClient.Resource(gvr)
	if obj.GetResourceVersion() == "" {
		cur, getErr := res.Get(ctx, name, metav1.GetOptions{})
		if getErr != nil {
			return GatewayClassDetail{}, getErr
		}
		obj.SetResourceVersion(cur.GetResourceVersion())
	}
	updated, err := res.Update(ctx, obj, metav1.UpdateOptions{})
	if err != nil {
		return GatewayClassDetail{}, err
	}
	return buildGatewayClassDetail(updated)
}

// DeleteGatewayClass 删除集群级 GatewayClass。
func DeleteGatewayClass(ctx context.Context, dynClient dynamic.Interface, version, name string) error {
	if dynClient == nil {
		return errors.New("dynamic client is nil")
	}
	if strings.TrimSpace(version) == "" {
		return ErrGatewayAPINotInstalled
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("gatewayclass name is required")
	}
	gvr := schema.GroupVersionResource{Group: GatewayAPIGroup, Version: version, Resource: "gatewayclasses"}
	return dynClient.Resource(gvr).Delete(ctx, name, metav1.DeleteOptions{})
}

// ListGateways 查询命名空间（或 _all）下的 Gateway 列表。
func ListGateways(ctx context.Context, dynClient dynamic.Interface, version, namespace string) ([]GatewaySummary, error) {
	if dynClient == nil {
		return nil, errors.New("dynamic client is nil")
	}
	if strings.TrimSpace(version) == "" {
		return nil, ErrGatewayAPINotInstalled
	}
	ns, err := resolveListNamespace(namespace)
	if err != nil {
		return nil, err
	}
	gvr := schema.GroupVersionResource{Group: GatewayAPIGroup, Version: version, Resource: "gateways"}
	list, err := dynClient.Resource(gvr).Namespace(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	items := make([]GatewaySummary, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, buildGatewaySummary(&list.Items[i]))
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Namespace != items[j].Namespace {
			return items[i].Namespace < items[j].Namespace
		}
		return items[i].Name < items[j].Name
	})
	return items, nil
}

// GetGateway 查询单个 Gateway 详情与 YAML。
func GetGateway(ctx context.Context, dynClient dynamic.Interface, version, namespace, name string) (GatewayDetail, error) {
	if dynClient == nil {
		return GatewayDetail{}, errors.New("dynamic client is nil")
	}
	if strings.TrimSpace(version) == "" {
		return GatewayDetail{}, ErrGatewayAPINotInstalled
	}
	if err := ValidateNamespaceName(namespace); err != nil {
		return GatewayDetail{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return GatewayDetail{}, errors.New("gateway name is required")
	}
	gvr := schema.GroupVersionResource{Group: GatewayAPIGroup, Version: version, Resource: "gateways"}
	obj, err := dynClient.Resource(gvr).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return GatewayDetail{}, err
	}
	return buildGatewayDetail(obj)
}

// ApplyGatewayYAML 通过 YAML 更新命名空间级 Gateway。
func ApplyGatewayYAML(ctx context.Context, dynClient dynamic.Interface, version, namespace, name, yamlContent string) (GatewayDetail, error) {
	if dynClient == nil {
		return GatewayDetail{}, errors.New("dynamic client is nil")
	}
	if strings.TrimSpace(version) == "" {
		return GatewayDetail{}, ErrGatewayAPINotInstalled
	}
	if err := ValidateNamespaceName(namespace); err != nil {
		return GatewayDetail{}, err
	}
	obj, err := parseGatewayYAML(yamlContent, "Gateway", namespace, name, true)
	if err != nil {
		return GatewayDetail{}, err
	}
	gvr := schema.GroupVersionResource{Group: GatewayAPIGroup, Version: version, Resource: "gateways"}
	res := dynClient.Resource(gvr).Namespace(namespace)
	if obj.GetResourceVersion() == "" {
		cur, getErr := res.Get(ctx, name, metav1.GetOptions{})
		if getErr != nil {
			return GatewayDetail{}, getErr
		}
		obj.SetResourceVersion(cur.GetResourceVersion())
	}
	updated, err := res.Update(ctx, obj, metav1.UpdateOptions{})
	if err != nil {
		return GatewayDetail{}, err
	}
	return buildGatewayDetail(updated)
}

// DeleteGateway 删除指定 Gateway。
func DeleteGateway(ctx context.Context, dynClient dynamic.Interface, version, namespace, name string) error {
	if dynClient == nil {
		return errors.New("dynamic client is nil")
	}
	if strings.TrimSpace(version) == "" {
		return ErrGatewayAPINotInstalled
	}
	if err := ValidateNamespaceName(namespace); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("gateway name is required")
	}
	gvr := schema.GroupVersionResource{Group: GatewayAPIGroup, Version: version, Resource: "gateways"}
	return dynClient.Resource(gvr).Namespace(namespace).Delete(ctx, name, metav1.DeleteOptions{})
}

// ListHTTPRoutes 查询命名空间（或 _all）下的 HTTPRoute 列表。
func ListHTTPRoutes(ctx context.Context, dynClient dynamic.Interface, version, namespace string) ([]HTTPRouteSummary, error) {
	if dynClient == nil {
		return nil, errors.New("dynamic client is nil")
	}
	if strings.TrimSpace(version) == "" {
		return nil, ErrGatewayAPINotInstalled
	}
	ns, err := resolveListNamespace(namespace)
	if err != nil {
		return nil, err
	}
	gvr := schema.GroupVersionResource{Group: GatewayAPIGroup, Version: version, Resource: "httproutes"}
	list, err := dynClient.Resource(gvr).Namespace(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	items := make([]HTTPRouteSummary, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, buildHTTPRouteSummary(&list.Items[i]))
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Namespace != items[j].Namespace {
			return items[i].Namespace < items[j].Namespace
		}
		return items[i].Name < items[j].Name
	})
	return items, nil
}

// GetHTTPRoute 查询单个 HTTPRoute 详情与 YAML。
func GetHTTPRoute(ctx context.Context, dynClient dynamic.Interface, version, namespace, name string) (HTTPRouteDetail, error) {
	if dynClient == nil {
		return HTTPRouteDetail{}, errors.New("dynamic client is nil")
	}
	if strings.TrimSpace(version) == "" {
		return HTTPRouteDetail{}, ErrGatewayAPINotInstalled
	}
	if err := ValidateNamespaceName(namespace); err != nil {
		return HTTPRouteDetail{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return HTTPRouteDetail{}, errors.New("httproute name is required")
	}
	gvr := schema.GroupVersionResource{Group: GatewayAPIGroup, Version: version, Resource: "httproutes"}
	obj, err := dynClient.Resource(gvr).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return HTTPRouteDetail{}, err
	}
	return buildHTTPRouteDetail(obj)
}

// ApplyHTTPRouteYAML 通过 YAML 更新命名空间级 HTTPRoute。
func ApplyHTTPRouteYAML(ctx context.Context, dynClient dynamic.Interface, version, namespace, name, yamlContent string) (HTTPRouteDetail, error) {
	if dynClient == nil {
		return HTTPRouteDetail{}, errors.New("dynamic client is nil")
	}
	if strings.TrimSpace(version) == "" {
		return HTTPRouteDetail{}, ErrGatewayAPINotInstalled
	}
	if err := ValidateNamespaceName(namespace); err != nil {
		return HTTPRouteDetail{}, err
	}
	obj, err := parseGatewayYAML(yamlContent, "HTTPRoute", namespace, name, true)
	if err != nil {
		return HTTPRouteDetail{}, err
	}
	gvr := schema.GroupVersionResource{Group: GatewayAPIGroup, Version: version, Resource: "httproutes"}
	res := dynClient.Resource(gvr).Namespace(namespace)
	if obj.GetResourceVersion() == "" {
		cur, getErr := res.Get(ctx, name, metav1.GetOptions{})
		if getErr != nil {
			return HTTPRouteDetail{}, getErr
		}
		obj.SetResourceVersion(cur.GetResourceVersion())
	}
	updated, err := res.Update(ctx, obj, metav1.UpdateOptions{})
	if err != nil {
		return HTTPRouteDetail{}, err
	}
	return buildHTTPRouteDetail(updated)
}

// DeleteHTTPRoute 删除指定 HTTPRoute。
func DeleteHTTPRoute(ctx context.Context, dynClient dynamic.Interface, version, namespace, name string) error {
	if dynClient == nil {
		return errors.New("dynamic client is nil")
	}
	if strings.TrimSpace(version) == "" {
		return ErrGatewayAPINotInstalled
	}
	if err := ValidateNamespaceName(namespace); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("httproute name is required")
	}
	gvr := schema.GroupVersionResource{Group: GatewayAPIGroup, Version: version, Resource: "httproutes"}
	return dynClient.Resource(gvr).Namespace(namespace).Delete(ctx, name, metav1.DeleteOptions{})
}

func parseGatewayYAML(yamlContent, expectedKind, expectedNamespace, expectedName string, namespaced bool) (*unstructured.Unstructured, error) {
	if strings.TrimSpace(yamlContent) == "" {
		return nil, fmt.Errorf("%w: yaml 不能为空", ErrInvalidYAMLPayload)
	}
	var raw map[string]any
	if err := yaml.Unmarshal([]byte(yamlContent), &raw); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: yaml 内容为空", ErrInvalidYAMLPayload)
	}
	obj := &unstructured.Unstructured{Object: raw}
	if k := strings.TrimSpace(obj.GetKind()); k != "" && k != expectedKind {
		return nil, fmt.Errorf("%w: kind 必须为 %s", ErrInvalidYAMLPayload, expectedKind)
	}
	if av := strings.TrimSpace(obj.GetAPIVersion()); av != "" && !strings.HasPrefix(av, GatewayAPIGroup+"/") {
		return nil, fmt.Errorf("%w: apiVersion 必须属于 %s", ErrInvalidYAMLPayload, GatewayAPIGroup)
	}
	if n := strings.TrimSpace(obj.GetName()); n != "" && n != expectedName {
		return nil, fmt.Errorf("%w: metadata.name 不允许修改", ErrInvalidYAMLPayload)
	}
	obj.SetName(expectedName)
	if namespaced {
		if ns := strings.TrimSpace(obj.GetNamespace()); ns != "" && ns != expectedNamespace {
			return nil, fmt.Errorf("%w: metadata.namespace 不允许修改", ErrInvalidYAMLPayload)
		}
		obj.SetNamespace(expectedNamespace)
	} else {
		if ns := strings.TrimSpace(obj.GetNamespace()); ns != "" {
			return nil, fmt.Errorf("%w: 集群级资源不允许设置 metadata.namespace", ErrInvalidYAMLPayload)
		}
		unstructured.RemoveNestedField(obj.Object, "metadata", "namespace")
	}
	return obj, nil
}

func marshalCleanUnstructuredYAML(obj *unstructured.Unstructured) (string, error) {
	clean := obj.DeepCopy()
	unstructured.RemoveNestedField(clean.Object, "metadata", "managedFields")
	raw, err := yaml.Marshal(clean.Object)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func buildGatewayClassSummary(obj *unstructured.Unstructured) GatewayClassSummary {
	controllerName, _, _ := unstructured.NestedString(obj.Object, "spec", "controllerName")
	description, _, _ := unstructured.NestedString(obj.Object, "spec", "description")
	accepted, reason, msg := findConditionStatus(obj.Object, "Accepted", "status", "conditions")
	return GatewayClassSummary{
		Name:           obj.GetName(),
		APIVersion:     obj.GetAPIVersion(),
		ControllerName: controllerName,
		Description:    description,
		Accepted:       accepted,
		StatusReason:   reason,
		StatusMessage:  msg,
		Labels:         copyStringMap(obj.GetLabels()),
		CreatedAt:      obj.GetCreationTimestamp().Time,
	}
}

func buildGatewayClassDetail(obj *unstructured.Unstructured) (GatewayClassDetail, error) {
	rawYAML, err := marshalCleanUnstructuredYAML(obj)
	if err != nil {
		return GatewayClassDetail{}, err
	}
	return GatewayClassDetail{
		GatewayClassSummary: buildGatewayClassSummary(obj),
		Annotations:         copyStringMap(obj.GetAnnotations()),
		YAML:                rawYAML,
	}, nil
}

func buildGatewaySummary(obj *unstructured.Unstructured) GatewaySummary {
	className, _, _ := unstructured.NestedString(obj.Object, "spec", "gatewayClassName")

	// 解析 status.listeners 获取每个 listener 的 attachedRoutes 数量
	attachedByListener := make(map[string]int64)
	var totalAttached int64
	if rawStatusListeners, ok, _ := unstructured.NestedSlice(obj.Object, "status", "listeners"); ok {
		for _, item := range rawStatusListeners {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			lName, _, _ := unstructured.NestedString(m, "name")
			attached, _, _ := unstructured.NestedInt64(m, "attachedRoutes")
			attachedByListener[lName] = attached
			totalAttached += attached
		}
	}

	listeners := make([]GatewayListenerInfo, 0)
	if rawListeners, ok, _ := unstructured.NestedSlice(obj.Object, "spec", "listeners"); ok {
		for _, item := range rawListeners {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			lName, _, _ := unstructured.NestedString(m, "name")
			protocol, _, _ := unstructured.NestedString(m, "protocol")
			port, _, _ := unstructured.NestedInt64(m, "port")
			hostname, _, _ := unstructured.NestedString(m, "hostname")
			tlsMode, _, _ := unstructured.NestedString(m, "tls", "mode")
			listeners = append(listeners, GatewayListenerInfo{
				Name:           lName,
				Protocol:       protocol,
				Port:           port,
				Hostname:       hostname,
				TLSMode:        tlsMode,
				AttachedRoutes: attachedByListener[lName],
			})
		}
	}

	addresses := make([]string, 0)
	if rawAddrs, ok, _ := unstructured.NestedSlice(obj.Object, "status", "addresses"); ok {
		for _, item := range rawAddrs {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if val, _, _ := unstructured.NestedString(m, "value"); val != "" {
				addresses = append(addresses, val)
			}
		}
	}

	programmed, progReason, progMsg := findConditionStatus(obj.Object, "Programmed", "status", "conditions")
	accepted, accReason, accMsg := findConditionStatus(obj.Object, "Accepted", "status", "conditions")
	reason, msg := progReason, progMsg
	if reason == "" {
		reason, msg = accReason, accMsg
	}

	return GatewaySummary{
		Name:             obj.GetName(),
		Namespace:        obj.GetNamespace(),
		APIVersion:       obj.GetAPIVersion(),
		GatewayClassName: className,
		Listeners:        listeners,
		Addresses:        addresses,
		Programmed:       programmed,
		Accepted:         accepted,
		AttachedRoutes:   totalAttached,
		StatusReason:     reason,
		StatusMessage:    msg,
		Labels:           copyStringMap(obj.GetLabels()),
		CreatedAt:        obj.GetCreationTimestamp().Time,
	}
}

func buildGatewayDetail(obj *unstructured.Unstructured) (GatewayDetail, error) {
	rawYAML, err := marshalCleanUnstructuredYAML(obj)
	if err != nil {
		return GatewayDetail{}, err
	}
	return GatewayDetail{
		GatewaySummary: buildGatewaySummary(obj),
		Annotations:    copyStringMap(obj.GetAnnotations()),
		YAML:           rawYAML,
	}, nil
}

func buildHTTPRouteSummary(obj *unstructured.Unstructured) HTTPRouteSummary {
	hostnames, _, _ := unstructured.NestedStringSlice(obj.Object, "spec", "hostnames")
	if hostnames == nil {
		hostnames = []string{}
	}

	// 建立 parentRef 状态索引（按 namespace/name/sectionName）
	type parentKey struct {
		ns      string
		name    string
		section string
	}
	type parentCond struct {
		accepted     bool
		resolvedRefs bool
	}
	parentStatusMap := make(map[parentKey]parentCond)
	if rawParents, ok, _ := unstructured.NestedSlice(obj.Object, "status", "parents"); ok {
		for _, item := range rawParents {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			pName, _, _ := unstructured.NestedString(m, "parentRef", "name")
			pNS, _, _ := unstructured.NestedString(m, "parentRef", "namespace")
			if pNS == "" {
				pNS = obj.GetNamespace()
			}
			pSec, _, _ := unstructured.NestedString(m, "parentRef", "sectionName")
			acc, _, _ := findConditionStatus(m, "Accepted", "conditions")
			res, _, _ := findConditionStatus(m, "ResolvedRefs", "conditions")
			parentStatusMap[parentKey{ns: pNS, name: pName, section: pSec}] = parentCond{
				accepted:     acc,
				resolvedRefs: res,
			}
		}
	}

	parentRefs := make([]GatewayParentRefInfo, 0)
	allAccepted := len(parentStatusMap) > 0
	allResolved := len(parentStatusMap) > 0
	if rawRefs, ok, _ := unstructured.NestedSlice(obj.Object, "spec", "parentRefs"); ok {
		for _, item := range rawRefs {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			pName, _, _ := unstructured.NestedString(m, "name")
			pNS, _, _ := unstructured.NestedString(m, "namespace")
			if pNS == "" {
				pNS = obj.GetNamespace()
			}
			pSec, _, _ := unstructured.NestedString(m, "sectionName")
			st := parentStatusMap[parentKey{ns: pNS, name: pName, section: pSec}]
			if !st.accepted {
				allAccepted = false
			}
			if !st.resolvedRefs {
				allResolved = false
			}
			parentRefs = append(parentRefs, GatewayParentRefInfo{
				Name:         pName,
				Namespace:    pNS,
				SectionName:  pSec,
				Accepted:     st.accepted,
				ResolvedRefs: st.resolvedRefs,
			})
		}
	}
	if len(parentRefs) == 0 {
		allAccepted = false
		allResolved = false
	}

	rules := make([]HTTPRouteRuleInfo, 0)
	if rawRules, ok, _ := unstructured.NestedSlice(obj.Object, "spec", "rules"); ok {
		for _, item := range rawRules {
			rm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			matches := make([]string, 0)
			if rawMatches, ok, _ := unstructured.NestedSlice(rm, "matches"); ok {
				for _, mi := range rawMatches {
					mm, ok := mi.(map[string]any)
					if !ok {
						continue
					}
					method, _, _ := unstructured.NestedString(mm, "method")
					pathType, _, _ := unstructured.NestedString(mm, "path", "type")
					pathVal, _, _ := unstructured.NestedString(mm, "path", "value")
					if pathVal == "" {
						pathVal = "/"
					}
					label := pathVal
					if pathType != "" && pathType != "PathPrefix" {
						label = fmt.Sprintf("%s(%s)", pathVal, pathType)
					}
					if method != "" {
						label = method + " " + label
					}
					matches = append(matches, label)
				}
			}
			if len(matches) == 0 {
				matches = append(matches, "/")
			}

			backends := make([]HTTPRouteBackendInfo, 0)
			if rawBackends, ok, _ := unstructured.NestedSlice(rm, "backendRefs"); ok {
				for _, bi := range rawBackends {
					bm, ok := bi.(map[string]any)
					if !ok {
						continue
					}
					bKind, _, _ := unstructured.NestedString(bm, "kind")
					if bKind == "" {
						bKind = "Service"
					}
					bName, _, _ := unstructured.NestedString(bm, "name")
					bNS, _, _ := unstructured.NestedString(bm, "namespace")
					if bNS == "" {
						bNS = obj.GetNamespace()
					}
					bPort, _, _ := unstructured.NestedInt64(bm, "port")
					bWeight, hasWeight, _ := unstructured.NestedInt64(bm, "weight")
					if !hasWeight {
						bWeight = 1
					}
					backends = append(backends, HTTPRouteBackendInfo{
						Kind:      bKind,
						Name:      bName,
						Namespace: bNS,
						Port:      bPort,
						Weight:    bWeight,
					})
				}
			}
			rules = append(rules, HTTPRouteRuleInfo{
				Matches:  matches,
				Backends: backends,
			})
		}
	}

	return HTTPRouteSummary{
		Name:         obj.GetName(),
		Namespace:    obj.GetNamespace(),
		APIVersion:   obj.GetAPIVersion(),
		Hostnames:    hostnames,
		ParentRefs:   parentRefs,
		Rules:        rules,
		Accepted:     allAccepted,
		ResolvedRefs: allResolved,
		Labels:       copyStringMap(obj.GetLabels()),
		CreatedAt:    obj.GetCreationTimestamp().Time,
	}
}

func buildHTTPRouteDetail(obj *unstructured.Unstructured) (HTTPRouteDetail, error) {
	rawYAML, err := marshalCleanUnstructuredYAML(obj)
	if err != nil {
		return HTTPRouteDetail{}, err
	}
	return HTTPRouteDetail{
		HTTPRouteSummary: buildHTTPRouteSummary(obj),
		Annotations:      copyStringMap(obj.GetAnnotations()),
		YAML:             rawYAML,
	}, nil
}

func findConditionStatus(obj map[string]any, condType string, fields ...string) (bool, string, string) {
	rawConds, ok, _ := unstructured.NestedSlice(obj, fields...)
	if !ok {
		return false, "", ""
	}
	for _, item := range rawConds {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		t, _, _ := unstructured.NestedString(m, "type")
		if t != condType {
			continue
		}
		status, _, _ := unstructured.NestedString(m, "status")
		reason, _, _ := unstructured.NestedString(m, "reason")
		msg, _, _ := unstructured.NestedString(m, "message")
		return strings.EqualFold(status, "True"), reason, msg
	}
	return false, "", ""
}
