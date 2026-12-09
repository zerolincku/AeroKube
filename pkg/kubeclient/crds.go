package kubeclient

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"sigs.k8s.io/yaml"
)

// GatewayAPIGroup 及相关 CRD 名称常量。
const (
	GatewayAPIGroup       = "gateway.networking.k8s.io"
	gatewayClassesCRDName = "gatewayclasses." + GatewayAPIGroup
	gatewaysCRDName       = "gateways." + GatewayAPIGroup
	httpRoutesCRDName     = "httproutes." + GatewayAPIGroup
)

// ErrGatewayAPINotInstalled 表示目标集群未安装 Gateway API 对应 CRD。
var (
	ErrGatewayAPINotInstalled = errors.New("gateway api crd not installed")
	crdGVR                    = schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"}
	gwClassSpec               = gwResSpec{"gatewayclasses", "GatewayClass", "gatewayclass", false}
	gwSpec                    = gwResSpec{"gateways", "Gateway", "gateway", true}
	httpRouteSpec             = gwResSpec{"httproutes", "HTTPRoute", "httproute", true}
)

type (
	// CRDSummary 描述集群中已安装的 CustomResourceDefinition 元数据。
	CRDSummary struct {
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
	// CustomObjectSummary 描述单个 CR 自定义资源实例列表项。
	CustomObjectSummary struct {
		Name       string            `json:"name"`
		Namespace  string            `json:"namespace,omitempty"`
		APIVersion string            `json:"api_version"`
		Kind       string            `json:"kind"`
		Status     string            `json:"status,omitempty"`
		Labels     map[string]string `json:"labels"`
		CreatedAt  time.Time         `json:"created_at"`
	}
	// CustomObjectDetail 描述单个 CR 自定义资源实例完整详情与原生 YAML。
	CustomObjectDetail struct {
		CustomObjectSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// GatewayAPICapabilities 描述目标集群已安装的 Gateway API 版本能力。
	GatewayAPICapabilities struct {
		Installed           bool   `json:"installed"`
		GatewayClassVersion string `json:"gateway_class_version"`
		GatewayVersion      string `json:"gateway_version"`
		HTTPRouteVersion    string `json:"http_route_version"`
	}
	// GatewayClassSummary 描述 GatewayClass 列表摘要。
	GatewayClassSummary struct {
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
	GatewayClassDetail struct {
		GatewayClassSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// GatewayListenerInfo 描述 Gateway 的单个监听器配置。
	GatewayListenerInfo struct {
		Name           string `json:"name"`
		Protocol       string `json:"protocol"`
		Port           int64  `json:"port"`
		Hostname       string `json:"hostname"`
		TLSMode        string `json:"tls_mode"`
		AttachedRoutes int64  `json:"attached_routes"`
	}
	// GatewaySummary 描述 Gateway 列表摘要。
	GatewaySummary struct {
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
	GatewayDetail struct {
		GatewaySummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// GatewayParentRefInfo 描述 HTTPRoute 绑定的父网关及其挂载状态。
	GatewayParentRefInfo struct {
		Name         string `json:"name"`
		Namespace    string `json:"namespace"`
		SectionName  string `json:"section_name"`
		Accepted     bool   `json:"accepted"`
		ResolvedRefs bool   `json:"resolved_refs"`
	}
	// HTTPRouteBackendInfo 描述 HTTPRoute 转发后端目标。
	HTTPRouteBackendInfo struct {
		Kind      string `json:"kind"`
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
		Port      int64  `json:"port"`
		Weight    int64  `json:"weight"`
	}
	// HTTPRouteRuleInfo 描述 HTTPRoute 的单条路由转发规则。
	HTTPRouteRuleInfo struct {
		Matches  []string               `json:"matches"`
		Backends []HTTPRouteBackendInfo `json:"backends"`
	}
	// HTTPRouteSummary 描述 HTTPRoute 列表摘要。
	HTTPRouteSummary struct {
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
	HTTPRouteDetail struct {
		HTTPRouteSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	uObj      = unstructured.Unstructured
	crdClient struct {
		ri  dynamic.ResourceInterface
		gvr schema.GroupVersionResource
	}
	gwClient struct {
		rc   dynamic.ResourceInterface
		name string
	}
	gwResSpec struct {
		resource, kind, label string
		namespaced            bool
	}
)

func uStr(obj map[string]any, fields ...string) string {
	v, _, _ := unstructured.NestedString(obj, fields...)
	return v
}
func uInt64(obj map[string]any, fields ...string) (int64, bool) {
	v, ok, _ := unstructured.NestedInt64(obj, fields...)
	return v, ok
}
func uMaps(obj map[string]any, fields ...string) []map[string]any {
	raw, _, _ := unstructured.NestedSlice(obj, fields...)
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}
func unmarshalYAMLMap(rawYAML string, strict bool, emptyMsg string) (*uObj, error) {
	var raw map[string]any
	if err := cond(strict, yaml.UnmarshalStrict, yaml.Unmarshal)([]byte(rawYAML), &raw); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrInvalidYAMLPayload, emptyMsg)
	}
	return &uObj{Object: raw}, nil
}
func updateUnstructuredWithRV(ctx context.Context, ri dynamic.ResourceInterface, name string, obj *uObj) (*uObj, error) {
	if strings.TrimSpace(obj.GetResourceVersion()) == "" {
		cur, err := ri.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		obj.SetResourceVersion(cur.GetResourceVersion())
	}
	return ri.Update(ctx, obj, metav1.UpdateOptions{})
}
func listUnstructured[T any](ctx context.Context, ri dynamic.ResourceInterface, build func(*uObj) T, cmpFn func(T, T) int) ([]T, error) {
	list, err := ri.List(ctx, metav1.ListOptions{})
	return mapErr(list, err, func(l *unstructured.UnstructuredList) []T {
		items := mapSlice(l.Items, build)
		slices.SortFunc(items, cmpFn)
		return items
	})
}
func wrapUnstructuredDetail[D any](obj *uObj, wrap func(*uObj, map[string]string, string) D) (D, error) {
	clean := obj.DeepCopy()
	unstructured.RemoveNestedField(clean.Object, "metadata", "managedFields")
	raw, err := yaml.Marshal(clean.Object)
	return mapErr(raw, err, func(b []byte) D { return wrap(obj, copyStringMap(obj.GetAnnotations()), string(b)) })
}

// ListCRDs 列出集群内所有 CustomResourceDefinition。
func ListCRDs(ctx context.Context, dyn dynamic.Interface) ([]CRDSummary, error) {
	return listUnstructured(ctx, dyn.Resource(crdGVR), parseCRDSummary, func(a, b CRDSummary) int { return cmp.Or(cmp.Compare(a.Group, b.Group), cmp.Compare(a.Name, b.Name)) })
}

// GetCRD 获取指定名称的 CustomResourceDefinition 元数据。
func GetCRD(ctx context.Context, dyn dynamic.Interface, crdName string) (CRDSummary, error) {
	if crdName = strings.TrimSpace(crdName); crdName == "" {
		return CRDSummary{}, fmt.Errorf("%w: crd name is required", ErrInvalidYAMLPayload)
	}
	obj, err := dyn.Resource(crdGVR).Get(ctx, crdName, metav1.GetOptions{})
	return mapErr(obj, err, parseCRDSummary)
}

// ListCustomObjects 列出指定 CRD 下的全部 CR 实例。
func ListCustomObjects(ctx context.Context, dyn dynamic.Interface, crd CRDSummary, ver, ns string) ([]CustomObjectSummary, error) {
	cr, err := resolveCRDClient(dyn, crd, ver, ns, true)
	return flatMapErr(cr, err, func(c crdClient) ([]CustomObjectSummary, error) {
		return listUnstructured(ctx, c.ri, toCustomObjectSummary, func(a, b CustomObjectSummary) int {
			return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
		})
	})
}

// GetCustomObject 获取单个 CR 实例详情及原生 YAML。
func GetCustomObject(ctx context.Context, dyn dynamic.Interface, crd CRDSummary, ver, ns, name string) (CustomObjectDetail, error) {
	cr, err := resolveCRDClient(dyn, crd, ver, ns, false)
	return flatMapErr(cr, err, func(c crdClient) (CustomObjectDetail, error) {
		obj, err := c.ri.Get(ctx, strings.TrimSpace(name), metav1.GetOptions{})
		return flatMapErr(obj, err, func(o *uObj) (CustomObjectDetail, error) { return wrapUnstructuredDetail(o, wrapCustomObj) })
	})
}

// ApplyCustomObjectYAML 在线更新单个 CR 实例 YAML。
func ApplyCustomObjectYAML(ctx context.Context, dyn dynamic.Interface, crd CRDSummary, ver, ns, name, rawYAML string) (CustomObjectDetail, error) {
	cr, err := resolveCRDClient(dyn, crd, ver, ns, false)
	return flatMapErr(cr, err, func(cr crdClient) (CustomObjectDetail, error) {
		obj, err := unmarshalYAMLMap(rawYAML, true, "invalid custom resource YAML")
		if err != nil {
			return CustomObjectDetail{}, err
		}
		if metaRaw := obj.Object["metadata"]; metaRaw != nil {
			var strictMeta metav1.ObjectMeta
			mb, mErr := yaml.Marshal(metaRaw)
			if err := cmp.Or(mErr, yaml.UnmarshalStrict(mb, &strictMeta)); err != nil {
				return CustomObjectDetail{}, fmt.Errorf("%w: invalid metadata: %w", ErrInvalidYAMLPayload, err)
			}
		}
		checkOrSet := func(got, want, label string, set func(string)) error {
			if got = strings.TrimSpace(got); got == "" {
				if want != "" {
					set(want)
				}
				return nil
			}
			return cond(want != "" && got != want, fmt.Errorf("%w: %s (%s) does not match target (%s)", ErrInvalidYAMLPayload, label, got, want), nil)
		}
		targetName := strings.TrimSpace(name)
		obj.SetManagedFields(nil)
		if err := cmp.Or(checkOrSet(obj.GetKind(), crd.Kind, "kind", obj.SetKind), checkOrSet(obj.GetAPIVersion(), cr.gvr.GroupVersion().String(), "apiVersion", obj.SetAPIVersion), checkOrSet(obj.GetName(), targetName, "metadata.name", obj.SetName)); err != nil {
			return CustomObjectDetail{}, err
		}
		if strings.EqualFold(crd.Scope, "Namespaced") {
			if err := checkOrSet(obj.GetNamespace(), strings.TrimSpace(ns), "metadata.namespace", obj.SetNamespace); err != nil {
				return CustomObjectDetail{}, err
			}
		} else {
			if strings.TrimSpace(obj.GetNamespace()) != "" {
				return CustomObjectDetail{}, fmt.Errorf("%w: metadata.namespace is not allowed for cluster-scoped CRD %s", ErrInvalidYAMLPayload, crd.Name)
			}
			unstructured.RemoveNestedField(obj.Object, "metadata", "namespace")
		}
		updated, err := updateUnstructuredWithRV(ctx, cr.ri, targetName, obj)
		return flatMapErr(updated, err, func(o *uObj) (CustomObjectDetail, error) { return wrapUnstructuredDetail(o, wrapCustomObj) })
	})
}

// DeleteCustomObject 删除单个 CR 实例。
func DeleteCustomObject(ctx context.Context, dyn dynamic.Interface, crd CRDSummary, ver, ns, name string) error {
	cr, err := resolveCRDClient(dyn, crd, ver, ns, false)
	if err != nil {
		return err
	}
	return cr.ri.Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}
func resolveCRDClient(dyn dynamic.Interface, crd CRDSummary, version, namespace string, isList bool) (crdClient, error) {
	v := cmp.Or(strings.TrimSpace(version), crd.PreferredVersion)
	if v == "" || crd.Plural == "" {
		return crdClient{}, fmt.Errorf("%w: CRD %s has no served version", ErrInvalidYAMLPayload, crd.Name)
	}
	if len(crd.Versions) > 0 && !slices.Contains(crd.Versions, v) {
		return crdClient{}, fmt.Errorf("%w: version %s is not served by CRD %s", ErrInvalidYAMLPayload, v, crd.Name)
	}
	gvr := schema.GroupVersionResource{Group: crd.Group, Version: v, Resource: crd.Plural}
	if !strings.EqualFold(crd.Scope, "Namespaced") {
		return crdClient{dyn.Resource(gvr), gvr}, nil
	}
	ns := strings.TrimSpace(namespace)
	if isList {
		return crdClient{dyn.Resource(gvr).Namespace(cond(ns == "" || ns == AllNamespaces, metav1.NamespaceAll, ns)), gvr}, nil
	}
	if ns == "" || ns == AllNamespaces {
		return crdClient{}, fmt.Errorf("%w: namespace is required for namespaced custom resource", ErrInvalidNamespaceName)
	}
	if err := ValidateNamespaceName(ns); err != nil {
		return crdClient{}, err
	}
	return crdClient{dyn.Resource(gvr).Namespace(ns), gvr}, nil
}
func parseCRDSummary(o *uObj) CRDSummary {
	shortNames, _, _ := unstructured.NestedStringSlice(o.Object, "spec", "names", "shortNames")
	categories, _, _ := unstructured.NestedStringSlice(o.Object, "spec", "names", "categories")
	versions, preferred := make([]string, 0), ""
	for _, vm := range uMaps(o.Object, "spec", "versions") {
		vName, _ := vm["name"].(string)
		if served, _ := vm["served"].(bool); vName != "" && served {
			versions = append(versions, vName)
			if storage, _ := vm["storage"].(bool); storage {
				preferred = vName
			}
		}
	}
	if preferred == "" && len(versions) > 0 {
		preferred = versions[0]
	}
	established, _, _ := findConditionStatus(o.Object, "Established", "status", "conditions")
	return CRDSummary{o.GetName(), uStr(o.Object, "spec", "group"), uStr(o.Object, "spec", "names", "kind"), uStr(o.Object, "spec", "names", "plural"), uStr(o.Object, "spec", "scope"), preferred, versions, shortNames, categories, established, o.GetCreationTimestamp().Time}
}
func extractCustomObjectStatus(o *uObj) string {
	if s := cmp.Or(uStr(o.Object, "status", "phase"), uStr(o.Object, "status", "state")); s != "" {
		return s
	}
	for _, cm := range uMaps(o.Object, "status", "conditions") {
		if t := uStr(cm, "type"); strings.EqualFold(t, "Ready") || strings.EqualFold(t, "Synced") {
			return cond(strings.EqualFold(uStr(cm, "status"), "True"), "Ready", cmp.Or(uStr(cm, "reason"), "NotReady"))
		}
	}
	return ""
}
func toCustomObjectSummary(o *uObj) CustomObjectSummary {
	return CustomObjectSummary{o.GetName(), o.GetNamespace(), o.GetAPIVersion(), o.GetKind(), extractCustomObjectStatus(o), copyStringMap(o.GetLabels()), o.GetCreationTimestamp().Time}
}
func wrapCustomObj(o *uObj, a map[string]string, y string) CustomObjectDetail {
	return CustomObjectDetail{toCustomObjectSummary(o), a, y}
}
func wrapGWClass(o *uObj, a map[string]string, y string) GatewayClassDetail {
	return GatewayClassDetail{buildGatewayClassSummary(o), a, y}
}
func wrapGW(o *uObj, a map[string]string, y string) GatewayDetail {
	return GatewayDetail{buildGatewaySummary(o), a, y}
}
func wrapHTTPRoute(o *uObj, a map[string]string, y string) HTTPRouteDetail {
	return HTTPRouteDetail{buildHTTPRouteSummary(o), a, y}
}

// DetectGatewayAPICapabilities 根据集群已安装的 CRD 摘要探测 Gateway API 版本能力。
func DetectGatewayAPICapabilities(crds []CRDSummary) GatewayAPICapabilities {
	var caps GatewayAPICapabilities
	dsts := map[string]*string{gatewayClassesCRDName: &caps.GatewayClassVersion, gatewaysCRDName: &caps.GatewayVersion, httpRoutesCRDName: &caps.HTTPRouteVersion}
	for _, crd := range crds {
		if dst := dsts[crd.Name]; crd.Group == GatewayAPIGroup && dst != nil {
			ver := cmp.Or(cond(slices.Contains(crd.Versions, "v1"), "v1", ""), cond(slices.Contains(crd.Versions, "v1beta1"), "v1beta1", ""), crd.PreferredVersion)
			if ver == "" && len(crd.Versions) > 0 {
				ver = crd.Versions[0]
			}
			*dst = ver
		}
	}
	caps.Installed = caps.GatewayClassVersion != "" || caps.GatewayVersion != "" || caps.HTTPRouteVersion != ""
	return caps
}
func gatewayResourceClient(dyn dynamic.Interface, version string, spec gwResSpec, ns, name string, isList, requireName bool) (gwClient, error) {
	if dyn == nil {
		return gwClient{}, errors.New("dynamic client is nil")
	}
	if strings.TrimSpace(version) == "" {
		return gwClient{}, ErrGatewayAPINotInstalled
	}
	res := dyn.Resource(schema.GroupVersionResource{Group: GatewayAPIGroup, Version: version, Resource: spec.resource})
	var rc dynamic.ResourceInterface = res
	if spec.namespaced {
		targetNS, err := ns, error(nil)
		if isList {
			targetNS, err = resolveListNamespace(ns)
		} else {
			err = ValidateNamespaceName(ns)
		}
		if err != nil {
			return gwClient{}, err
		}
		rc = res.Namespace(targetNS)
	}
	if requireName {
		if name = strings.TrimSpace(name); name == "" {
			return gwClient{}, errors.New(spec.label + " name is required")
		}
	}
	return gwClient{rc, name}, nil
}
func listGatewayObjs[T any](ctx context.Context, dyn dynamic.Interface, ver string, spec gwResSpec, ns string, build func(*uObj) T, cmpFn func(T, T) int) ([]T, error) {
	gc, err := gatewayResourceClient(dyn, ver, spec, ns, "", true, false)
	return flatMapErr(gc, err, func(c gwClient) ([]T, error) { return listUnstructured(ctx, c.rc, build, cmpFn) })
}
func getGatewayObj[D any](ctx context.Context, dyn dynamic.Interface, ver string, spec gwResSpec, ns, name string, wrap func(*uObj, map[string]string, string) D) (D, error) {
	gc, err := gatewayResourceClient(dyn, ver, spec, ns, name, false, true)
	return flatMapErr(gc, err, func(c gwClient) (D, error) {
		obj, err := c.rc.Get(ctx, c.name, metav1.GetOptions{})
		return flatMapErr(obj, err, func(o *uObj) (D, error) { return wrapUnstructuredDetail(o, wrap) })
	})
}
func applyGatewayObj[D any](ctx context.Context, dyn dynamic.Interface, ver string, spec gwResSpec, ns, name, yamlContent string, wrap func(*uObj, map[string]string, string) D) (D, error) {
	gc, err := gatewayResourceClient(dyn, ver, spec, ns, name, false, false)
	return flatMapErr(gc, err, func(c gwClient) (D, error) {
		if strings.TrimSpace(yamlContent) == "" {
			var zero D
			return zero, fmt.Errorf("%w: yaml 不能为空", ErrInvalidYAMLPayload)
		}
		obj, err := unmarshalYAMLMap(yamlContent, false, "yaml 内容为空")
		return flatMapErr(obj, err, func(o *uObj) (D, error) {
			k, av, n, oNS := strings.TrimSpace(o.GetKind()), strings.TrimSpace(o.GetAPIVersion()), strings.TrimSpace(o.GetName()), strings.TrimSpace(o.GetNamespace())
			for _, chk := range []struct {
				bad bool
				msg string
			}{
				{k != "" && k != spec.kind, "kind 必须为 " + spec.kind},
				{av != "" && !strings.HasPrefix(av, GatewayAPIGroup+"/"), "apiVersion 必须属于 " + GatewayAPIGroup},
				{n != "" && n != name, "metadata.name 不允许修改"},
				{spec.namespaced && oNS != "" && oNS != ns, "metadata.namespace 不允许修改"},
				{!spec.namespaced && oNS != "", "集群级资源不允许设置 metadata.namespace"},
			} {
				if chk.bad {
					var zero D
					return zero, fmt.Errorf("%w: %s", ErrInvalidYAMLPayload, chk.msg)
				}
			}
			o.SetName(name)
			if spec.namespaced {
				o.SetNamespace(ns)
			} else {
				unstructured.RemoveNestedField(o.Object, "metadata", "namespace")
			}
			u, err := updateUnstructuredWithRV(ctx, c.rc, name, o)
			return flatMapErr(u, err, func(uo *uObj) (D, error) { return wrapUnstructuredDetail(uo, wrap) })
		})
	})
}
func deleteGatewayObj(ctx context.Context, dyn dynamic.Interface, ver string, spec gwResSpec, ns, name string) error {
	gc, err := gatewayResourceClient(dyn, ver, spec, ns, name, false, true)
	if err != nil {
		return err
	}
	return gc.rc.Delete(ctx, gc.name, metav1.DeleteOptions{})
}

// ListGatewayClasses 查询集群级 GatewayClass 列表。
func ListGatewayClasses(ctx context.Context, dyn dynamic.Interface, ver string) ([]GatewayClassSummary, error) {
	return listGatewayObjs(ctx, dyn, ver, gwClassSpec, "", buildGatewayClassSummary, func(a, b GatewayClassSummary) int { return cmp.Compare(a.Name, b.Name) })
}

// GetGatewayClass 查询单个 GatewayClass 详情与 YAML。
func GetGatewayClass(ctx context.Context, dyn dynamic.Interface, ver, name string) (GatewayClassDetail, error) {
	return getGatewayObj(ctx, dyn, ver, gwClassSpec, "", name, wrapGWClass)
}

// ApplyGatewayClassYAML 通过 YAML 更新集群级 GatewayClass。
func ApplyGatewayClassYAML(ctx context.Context, dyn dynamic.Interface, ver, name, yamlContent string) (GatewayClassDetail, error) {
	return applyGatewayObj(ctx, dyn, ver, gwClassSpec, "", name, yamlContent, wrapGWClass)
}

// DeleteGatewayClass 删除集群级 GatewayClass。
func DeleteGatewayClass(ctx context.Context, dyn dynamic.Interface, ver, name string) error {
	return deleteGatewayObj(ctx, dyn, ver, gwClassSpec, "", name)
}

// ListGateways 查询命名空间（或 _all）下的 Gateway 列表。
func ListGateways(ctx context.Context, dyn dynamic.Interface, ver, ns string) ([]GatewaySummary, error) {
	return listGatewayObjs(ctx, dyn, ver, gwSpec, ns, buildGatewaySummary, func(a, b GatewaySummary) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
}

// GetGateway 查询单个 Gateway 详情与 YAML。
func GetGateway(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) (GatewayDetail, error) {
	return getGatewayObj(ctx, dyn, ver, gwSpec, ns, name, wrapGW)
}

// ApplyGatewayYAML 通过 YAML 更新命名空间级 Gateway。
func ApplyGatewayYAML(ctx context.Context, dyn dynamic.Interface, ver, ns, name, yamlContent string) (GatewayDetail, error) {
	return applyGatewayObj(ctx, dyn, ver, gwSpec, ns, name, yamlContent, wrapGW)
}

// DeleteGateway 删除指定 Gateway。
func DeleteGateway(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) error {
	return deleteGatewayObj(ctx, dyn, ver, gwSpec, ns, name)
}

// ListHTTPRoutes 查询命名空间（或 _all）下的 HTTPRoute 列表。
func ListHTTPRoutes(ctx context.Context, dyn dynamic.Interface, ver, ns string) ([]HTTPRouteSummary, error) {
	return listGatewayObjs(ctx, dyn, ver, httpRouteSpec, ns, buildHTTPRouteSummary, func(a, b HTTPRouteSummary) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
}

// GetHTTPRoute 查询单个 HTTPRoute 详情与 YAML。
func GetHTTPRoute(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) (HTTPRouteDetail, error) {
	return getGatewayObj(ctx, dyn, ver, httpRouteSpec, ns, name, wrapHTTPRoute)
}

// ApplyHTTPRouteYAML 通过 YAML 更新命名空间级 HTTPRoute。
func ApplyHTTPRouteYAML(ctx context.Context, dyn dynamic.Interface, ver, ns, name, yamlContent string) (HTTPRouteDetail, error) {
	return applyGatewayObj(ctx, dyn, ver, httpRouteSpec, ns, name, yamlContent, wrapHTTPRoute)
}

// DeleteHTTPRoute 删除指定 HTTPRoute。
func DeleteHTTPRoute(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) error {
	return deleteGatewayObj(ctx, dyn, ver, httpRouteSpec, ns, name)
}
func buildGatewayClassSummary(o *uObj) GatewayClassSummary {
	accepted, reason, msg := findConditionStatus(o.Object, "Accepted", "status", "conditions")
	return GatewayClassSummary{o.GetName(), o.GetAPIVersion(), uStr(o.Object, "spec", "controllerName"), uStr(o.Object, "spec", "description"), accepted, reason, msg, copyStringMap(o.GetLabels()), o.GetCreationTimestamp().Time}
}
func buildGatewaySummary(o *uObj) GatewaySummary {
	attachedByListener, totalAttached := make(map[string]int64), int64(0)
	for _, m := range uMaps(o.Object, "status", "listeners") {
		attached, _ := uInt64(m, "attachedRoutes")
		attachedByListener[uStr(m, "name")], totalAttached = attached, totalAttached+attached
	}
	listeners, addresses := make([]GatewayListenerInfo, 0), make([]string, 0)
	for _, m := range uMaps(o.Object, "spec", "listeners") {
		lName := uStr(m, "name")
		port, _ := uInt64(m, "port")
		listeners = append(listeners, GatewayListenerInfo{lName, uStr(m, "protocol"), port, uStr(m, "hostname"), uStr(m, "tls", "mode"), attachedByListener[lName]})
	}
	for _, m := range uMaps(o.Object, "status", "addresses") {
		if val := uStr(m, "value"); val != "" {
			addresses = append(addresses, val)
		}
	}
	programmed, reason, msg := findConditionStatus(o.Object, "Programmed", "status", "conditions")
	accepted, accReason, accMsg := findConditionStatus(o.Object, "Accepted", "status", "conditions")
	if reason == "" {
		reason, msg = accReason, accMsg
	}
	return GatewaySummary{o.GetName(), o.GetNamespace(), o.GetAPIVersion(), uStr(o.Object, "spec", "gatewayClassName"), listeners, addresses, programmed, accepted, totalAttached, reason, msg, copyStringMap(o.GetLabels()), o.GetCreationTimestamp().Time}
}
func buildHTTPRouteSummary(o *uObj) HTTPRouteSummary {
	hostnames, _, _ := unstructured.NestedStringSlice(o.Object, "spec", "hostnames")
	type pKey struct{ ns, name, sec string }
	type pCond struct{ acc, res bool }
	statusMap := make(map[pKey]pCond)
	for _, m := range uMaps(o.Object, "status", "parents") {
		acc, _, _ := findConditionStatus(m, "Accepted", "conditions")
		res, _, _ := findConditionStatus(m, "ResolvedRefs", "conditions")
		statusMap[pKey{cmp.Or(uStr(m, "parentRef", "namespace"), o.GetNamespace()), uStr(m, "parentRef", "name"), uStr(m, "parentRef", "sectionName")}] = pCond{acc, res}
	}
	parentRefs, allAcc, allRes := make([]GatewayParentRefInfo, 0), len(statusMap) > 0, len(statusMap) > 0
	for _, m := range uMaps(o.Object, "spec", "parentRefs") {
		pName, pNS, pSec := uStr(m, "name"), cmp.Or(uStr(m, "namespace"), o.GetNamespace()), uStr(m, "sectionName")
		st := statusMap[pKey{pNS, pName, pSec}]
		allAcc, allRes, parentRefs = allAcc && st.acc, allRes && st.res, append(parentRefs, GatewayParentRefInfo{pName, pNS, pSec, st.acc, st.res})
	}
	rules := make([]HTTPRouteRuleInfo, 0)
	for _, rm := range uMaps(o.Object, "spec", "rules") {
		matches, backends := make([]string, 0), make([]HTTPRouteBackendInfo, 0)
		for _, mm := range uMaps(rm, "matches") {
			pt, label, method := uStr(mm, "path", "type"), cmp.Or(uStr(mm, "path", "value"), "/"), uStr(mm, "method")
			label = cond(pt != "" && pt != "PathPrefix", fmt.Sprintf("%s(%s)", label, pt), label)
			matches = append(matches, cond(method != "", method+" "+label, label))
		}
		for _, bm := range uMaps(rm, "backendRefs") {
			port, _ := uInt64(bm, "port")
			weight, ok := uInt64(bm, "weight")
			backends = append(backends, HTTPRouteBackendInfo{cmp.Or(uStr(bm, "kind"), "Service"), uStr(bm, "name"), cmp.Or(uStr(bm, "namespace"), o.GetNamespace()), port, cond(ok, weight, 1)})
		}
		rules = append(rules, HTTPRouteRuleInfo{cond(len(matches) > 0, matches, []string{"/"}), backends})
	}
	return HTTPRouteSummary{o.GetName(), o.GetNamespace(), o.GetAPIVersion(), cond(hostnames != nil, hostnames, []string{}), parentRefs, rules, allAcc && len(parentRefs) > 0, allRes && len(parentRefs) > 0, copyStringMap(o.GetLabels()), o.GetCreationTimestamp().Time}
}
func findConditionStatus(obj map[string]any, condType string, fields ...string) (bool, string, string) {
	for _, m := range uMaps(obj, fields...) {
		if uStr(m, "type") == condType {
			return strings.EqualFold(uStr(m, "status"), "True"), uStr(m, "reason"), uStr(m, "message")
		}
	}
	return false, "", ""
}
