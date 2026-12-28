package kubeclient

import (
	"bytes"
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
	"k8s.io/client-go/util/jsonpath"
	"sigs.k8s.io/yaml"
)

// GatewayAPIGroup 及相关 CRD 名称常量。
const (
	GatewayAPIGroup           = "gateway.networking.k8s.io"
	gatewayClassesCRDName     = "gatewayclasses." + GatewayAPIGroup
	gatewaysCRDName           = "gateways." + GatewayAPIGroup
	httpRoutesCRDName         = "httproutes." + GatewayAPIGroup
	grpcRoutesCRDName         = "grpcroutes." + GatewayAPIGroup
	tcpRoutesCRDName          = "tcproutes." + GatewayAPIGroup
	tlsRoutesCRDName          = "tlsroutes." + GatewayAPIGroup
	referenceGrantsCRDName    = "referencegrants." + GatewayAPIGroup
	backendTLSPoliciesCRDName = "backendtlspolicies." + GatewayAPIGroup
)

// ErrGatewayAPINotInstalled 表示目标集群未安装 Gateway API 对应 CRD。
var (
	ErrGatewayAPINotInstalled = errors.New("gateway api crd not installed")
	crdGVR                    = schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"}
	gwClassSpec               = gwResSpec{"gatewayclasses", "GatewayClass", "gatewayclass", false}
	gwSpec                    = gwResSpec{"gateways", "Gateway", "gateway", true}
	httpRouteSpec             = gwResSpec{"httproutes", "HTTPRoute", "httproute", true}
	grpcRouteSpec             = gwResSpec{"grpcroutes", "GRPCRoute", "grpcroute", true}
	tcpRouteSpec              = gwResSpec{"tcproutes", "TCPRoute", "tcproute", true}
	tlsRouteSpec              = gwResSpec{"tlsroutes", "TLSRoute", "tlsroute", true}
	referenceGrantSpec        = gwResSpec{"referencegrants", "ReferenceGrant", "referencegrant", true}
	backendTLSPolicySpec      = gwResSpec{"backendtlspolicies", "BackendTLSPolicy", "backendtlspolicy", true}
)

type (
	// CRDPrinterColumn 描述 CRD 定义的 additionalPrinterColumns 列定义。
	CRDPrinterColumn struct {
		Name        string `json:"name"`
		Type        string `json:"type"`
		JSONPath    string `json:"json_path"`
		Description string `json:"description,omitempty"`
		Priority    int32  `json:"priority,omitempty"`
	}
	// CRDSummary 描述集群中已安装的 CustomResourceDefinition 元数据。
	CRDSummary struct {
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
	// CRDDetail 描述单个 CustomResourceDefinition 的完整详情（含 Schema、打印列与原生 YAML）。
	CRDDetail struct {
		CRDSummary
		OpenAPIV3Schema map[string]any    `json:"openapi_v3_schema,omitempty"`
		Annotations     map[string]string `json:"annotations"`
		YAML            string            `json:"yaml"`
	}
	// CustomObjectSummary 描述单个 CR 自定义资源实例列表项。
	CustomObjectSummary struct {
		Name           string            `json:"name"`
		Namespace      string            `json:"namespace,omitempty"`
		APIVersion     string            `json:"api_version"`
		Kind           string            `json:"kind"`
		Status         string            `json:"status,omitempty"`
		PrinterColumns map[string]string `json:"printer_columns,omitempty"`
		Labels         map[string]string `json:"labels"`
		CreatedAt      time.Time         `json:"created_at"`
	}
	// CustomObjectDetail 描述单个 CR 自定义资源实例完整详情与原生 YAML。
	CustomObjectDetail struct {
		CustomObjectSummary
		Conditions  []WorkloadCondition `json:"conditions,omitempty"`
		Annotations map[string]string   `json:"annotations"`
		YAML        string              `json:"yaml"`
	}
	// GatewayAPICapabilities 描述目标集群已安装的 Gateway API 版本能力。
	GatewayAPICapabilities struct {
		Installed               bool   `json:"installed"`
		GatewayClassVersion     string `json:"gateway_class_version"`
		GatewayVersion          string `json:"gateway_version"`
		HTTPRouteVersion        string `json:"http_route_version"`
		GRPCRouteVersion        string `json:"grpc_route_version,omitempty"`
		TCPRouteVersion         string `json:"tcp_route_version,omitempty"`
		TLSRouteVersion         string `json:"tls_route_version,omitempty"`
		ReferenceGrantVersion   string `json:"reference_grant_version,omitempty"`
		BackendTLSPolicyVersion string `json:"backend_tls_policy_version,omitempty"`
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
	// GatewayParentRefInfo 描述 Route 绑定的父网关及其挂载状态。
	GatewayParentRefInfo struct {
		Name          string `json:"name"`
		Namespace     string `json:"namespace"`
		SectionName   string `json:"section_name"`
		Accepted      bool   `json:"accepted"`
		ResolvedRefs  bool   `json:"resolved_refs"`
		StatusReason  string `json:"status_reason,omitempty"`
		StatusMessage string `json:"status_message,omitempty"`
	}
	// HTTPRouteBackendInfo 描述 Route 转发后端目标。
	HTTPRouteBackendInfo struct {
		Kind      string `json:"kind"`
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
		Port      int64  `json:"port"`
		Weight    int64  `json:"weight"`
	}
	// HTTPRouteMatchInfo 描述 HTTPRoute 单条 match 的结构化匹配条件。
	HTTPRouteMatchInfo struct {
		PathType    string   `json:"path_type,omitempty"`
		Path        string   `json:"path"`
		Method      string   `json:"method,omitempty"`
		Headers     []string `json:"headers,omitempty"`
		QueryParams []string `json:"query_params,omitempty"`
	}
	// HTTPRouteFilterInfo 描述 HTTPRoute 单条 filter 的结构化配置摘要。
	HTTPRouteFilterInfo struct {
		Type   string `json:"type"`
		Detail string `json:"detail,omitempty"`
	}
	// HTTPRouteRuleInfo 描述 HTTPRoute 的单条路由转发规则。
	HTTPRouteRuleInfo struct {
		Matches     []string               `json:"matches"`
		MatchItems  []HTTPRouteMatchInfo   `json:"match_items,omitempty"`
		Headers     []string               `json:"headers,omitempty"`
		QueryParams []string               `json:"query_params,omitempty"`
		Filters     []string               `json:"filters,omitempty"`
		FilterItems []HTTPRouteFilterInfo  `json:"filter_items,omitempty"`
		Timeouts    string                 `json:"timeouts,omitempty"`
		Backends    []HTTPRouteBackendInfo `json:"backends"`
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
	// GRPCRouteRuleInfo 描述 GRPCRoute 的单条路由转发规则。
	GRPCRouteRuleInfo struct {
		Matches  []string               `json:"matches"`
		Headers  []string               `json:"headers,omitempty"`
		Filters  []string               `json:"filters,omitempty"`
		Backends []HTTPRouteBackendInfo `json:"backends"`
	}
	// GRPCRouteSummary 描述 GRPCRoute 列表摘要。
	GRPCRouteSummary struct {
		Name         string                 `json:"name"`
		Namespace    string                 `json:"namespace"`
		APIVersion   string                 `json:"api_version"`
		Hostnames    []string               `json:"hostnames"`
		ParentRefs   []GatewayParentRefInfo `json:"parent_refs"`
		Rules        []GRPCRouteRuleInfo    `json:"rules"`
		Accepted     bool                   `json:"accepted"`
		ResolvedRefs bool                   `json:"resolved_refs"`
		Labels       map[string]string      `json:"labels"`
		CreatedAt    time.Time              `json:"created_at"`
	}
	// GRPCRouteDetail 描述单个 GRPCRoute 详情与 YAML。
	GRPCRouteDetail struct {
		GRPCRouteSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// TCPRouteSummary 描述 TCPRoute 列表摘要。
	TCPRouteSummary struct {
		Name         string                 `json:"name"`
		Namespace    string                 `json:"namespace"`
		APIVersion   string                 `json:"api_version"`
		ParentRefs   []GatewayParentRefInfo `json:"parent_refs"`
		Backends     []HTTPRouteBackendInfo `json:"backends"`
		Accepted     bool                   `json:"accepted"`
		ResolvedRefs bool                   `json:"resolved_refs"`
		Labels       map[string]string      `json:"labels"`
		CreatedAt    time.Time              `json:"created_at"`
	}
	// TCPRouteDetail 描述单个 TCPRoute 详情与 YAML。
	TCPRouteDetail struct {
		TCPRouteSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// TLSRouteSummary 描述 TLSRoute 列表摘要。
	TLSRouteSummary struct {
		Name         string                 `json:"name"`
		Namespace    string                 `json:"namespace"`
		APIVersion   string                 `json:"api_version"`
		Hostnames    []string               `json:"hostnames"`
		ParentRefs   []GatewayParentRefInfo `json:"parent_refs"`
		Backends     []HTTPRouteBackendInfo `json:"backends"`
		Accepted     bool                   `json:"accepted"`
		ResolvedRefs bool                   `json:"resolved_refs"`
		Labels       map[string]string      `json:"labels"`
		CreatedAt    time.Time              `json:"created_at"`
	}
	// TLSRouteDetail 描述单个 TLSRoute 详情与 YAML。
	TLSRouteDetail struct {
		TLSRouteSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// ReferenceGrantFrom 描述 ReferenceGrant 允许发起跨命名空间引用的来源类型。
	ReferenceGrantFrom struct {
		Group     string `json:"group"`
		Kind      string `json:"kind"`
		Namespace string `json:"namespace"`
	}
	// ReferenceGrantTo 描述 ReferenceGrant 允许被跨命名空间引用的目标资源。
	ReferenceGrantTo struct {
		Group string `json:"group"`
		Kind  string `json:"kind"`
		Name  string `json:"name,omitempty"`
	}
	// ReferenceGrantSummary 描述 ReferenceGrant 列表摘要。
	ReferenceGrantSummary struct {
		Name       string               `json:"name"`
		Namespace  string               `json:"namespace"`
		APIVersion string               `json:"api_version"`
		From       []ReferenceGrantFrom `json:"from"`
		To         []ReferenceGrantTo   `json:"to"`
		Labels     map[string]string    `json:"labels"`
		CreatedAt  time.Time            `json:"created_at"`
	}
	// ReferenceGrantDetail 描述单个 ReferenceGrant 详情与 YAML。
	ReferenceGrantDetail struct {
		ReferenceGrantSummary
		Annotations map[string]string `json:"annotations"`
		YAML        string            `json:"yaml"`
	}
	// BackendTLSPolicySummary 描述 BackendTLSPolicy 列表摘要。
	BackendTLSPolicySummary struct {
		Name            string            `json:"name"`
		Namespace       string            `json:"namespace"`
		APIVersion      string            `json:"api_version"`
		TargetRefs      []string          `json:"target_refs"`
		Hostname        string            `json:"hostname"`
		WellKnownCACert string            `json:"well_known_ca_certs,omitempty"`
		Accepted        bool              `json:"accepted"`
		ResolvedRefs    bool              `json:"resolved_refs"`
		StatusReason    string            `json:"status_reason,omitempty"`
		StatusMessage   string            `json:"status_message,omitempty"`
		Labels          map[string]string `json:"labels"`
		CreatedAt       time.Time         `json:"created_at"`
	}
	// BackendTLSPolicyDetail 描述单个 BackendTLSPolicy 详情与 YAML。
	BackendTLSPolicyDetail struct {
		BackendTLSPolicySummary
		CACertRefs  []string          `json:"ca_cert_refs,omitempty"`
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
	compiledPrinterCol struct {
		name string
		jp   *jsonpath.JSONPath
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
func updateUnstructuredWithRV(ctx context.Context, ri dynamic.ResourceInterface, name string, obj *uObj, dryRun ...bool) (*uObj, error) {
	if strings.TrimSpace(obj.GetResourceVersion()) == "" {
		cur, err := ri.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		obj.SetResourceVersion(cur.GetResourceVersion())
	}
	opts := metav1.UpdateOptions{}
	if len(dryRun) > 0 && dryRun[0] {
		opts.DryRun = []string{metav1.DryRunAll}
	}
	return ri.Update(ctx, obj, opts)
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

// GetCRD 获取指定名称的 CustomResourceDefinition 完整详情（含 Schema、打印列与原生 YAML）。
func GetCRD(ctx context.Context, dyn dynamic.Interface, crdName string) (CRDDetail, error) {
	if crdName = strings.TrimSpace(crdName); crdName == "" {
		return CRDDetail{}, fmt.Errorf("%w: crd name is required", ErrInvalidYAMLPayload)
	}
	obj, err := dyn.Resource(crdGVR).Get(ctx, crdName, metav1.GetOptions{})
	return flatMapErr(obj, err, func(o *uObj) (CRDDetail, error) {
		return wrapUnstructuredDetail(o, wrapCRDDetail)
	})
}

// DeleteCRD 删除指定名称的 CustomResourceDefinition。
func DeleteCRD(ctx context.Context, dyn dynamic.Interface, crdName string) error {
	if crdName = strings.TrimSpace(crdName); crdName == "" {
		return fmt.Errorf("%w: crd name is required", ErrInvalidYAMLPayload)
	}
	return dyn.Resource(crdGVR).Delete(ctx, crdName, metav1.DeleteOptions{})
}

func wrapCRDDetail(o *uObj, anns map[string]string, rawYAML string) CRDDetail {
	summary := parseCRDSummary(o)
	var schemaMap map[string]any
	for _, vm := range uMaps(o.Object, "spec", "versions") {
		if vName, _ := vm["name"].(string); vName == summary.PreferredVersion {
			if m, ok, _ := unstructured.NestedMap(vm, "schema", "openAPIV3Schema"); ok {
				schemaMap = m
			}
			break
		}
	}
	return CRDDetail{
		CRDSummary:      summary,
		OpenAPIV3Schema: schemaMap,
		Annotations:     anns,
		YAML:            rawYAML,
	}
}

func compilePrinterColumns(cols []CRDPrinterColumn) []compiledPrinterCol {
	if len(cols) == 0 {
		return nil
	}
	out := make([]compiledPrinterCol, 0, len(cols))
	for _, col := range cols {
		expr := strings.TrimSpace(col.JSONPath)
		if col.Name == "" || expr == "" {
			continue
		}
		if !strings.HasPrefix(expr, "{") {
			expr = "{" + expr + "}"
		}
		jp := jsonpath.New(col.Name).AllowMissingKeys(true)
		if err := jp.Parse(expr); err == nil {
			out = append(out, compiledPrinterCol{name: col.Name, jp: jp})
		}
	}
	return out
}

func evalPrinterColumns(obj *uObj, cols []compiledPrinterCol) map[string]string {
	if len(cols) == 0 {
		return nil
	}
	out := make(map[string]string, len(cols))
	for _, col := range cols {
		var buf bytes.Buffer
		if err := col.jp.Execute(&buf, obj.Object); err == nil {
			if val := strings.TrimSpace(buf.String()); val != "" {
				out[col.name] = val
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ListCustomObjects 列出指定 CRD 下的全部 CR 实例并求值 additionalPrinterColumns。
func ListCustomObjects(ctx context.Context, dyn dynamic.Interface, crd CRDSummary, ver, ns string) ([]CustomObjectSummary, error) {
	cr, err := resolveCRDClient(dyn, crd, ver, ns, true)
	return flatMapErr(cr, err, func(c crdClient) ([]CustomObjectSummary, error) {
		compiled := compilePrinterColumns(crd.AdditionalPrinterColumns)
		return listUnstructured(ctx, c.ri, func(o *uObj) CustomObjectSummary {
			s := toCustomObjectSummary(o)
			s.PrinterColumns = evalPrinterColumns(o, compiled)
			return s
		}, func(a, b CustomObjectSummary) int {
			return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
		})
	})
}

// GetCustomObject 获取单个 CR 实例详情及原生 YAML。
func GetCustomObject(ctx context.Context, dyn dynamic.Interface, crd CRDSummary, ver, ns, name string) (CustomObjectDetail, error) {
	cr, err := resolveCRDClient(dyn, crd, ver, ns, false)
	return flatMapErr(cr, err, func(c crdClient) (CustomObjectDetail, error) {
		obj, err := c.ri.Get(ctx, strings.TrimSpace(name), metav1.GetOptions{})
		compiled := compilePrinterColumns(crd.AdditionalPrinterColumns)
		return flatMapErr(obj, err, func(o *uObj) (CustomObjectDetail, error) {
			return wrapUnstructuredDetail(o, func(u *uObj, a map[string]string, y string) CustomObjectDetail {
				d := wrapCustomObj(u, a, y)
				d.PrinterColumns = evalPrinterColumns(u, compiled)
				return d
			})
		})
	})
}

// ApplyCustomObjectYAML 在线更新单个 CR 实例 YAML（支持可选 dryRun 参数）。
func ApplyCustomObjectYAML(ctx context.Context, dyn dynamic.Interface, crd CRDSummary, ver, ns, name, rawYAML string, dryRun ...bool) (CustomObjectDetail, error) {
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
		updated, err := updateUnstructuredWithRV(ctx, cr.ri, targetName, obj, dryRun...)
		compiled := compilePrinterColumns(crd.AdditionalPrinterColumns)
		return flatMapErr(updated, err, func(o *uObj) (CustomObjectDetail, error) {
			return wrapUnstructuredDetail(o, func(u *uObj, a map[string]string, y string) CustomObjectDetail {
				d := wrapCustomObj(u, a, y)
				d.PrinterColumns = evalPrinterColumns(u, compiled)
				return d
			})
		})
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

func parseCRDPrinterColumns(vm map[string]any) []CRDPrinterColumn {
	rawCols := uMaps(vm, "additionalPrinterColumns")
	if len(rawCols) == 0 {
		return nil
	}
	cols := make([]CRDPrinterColumn, 0, len(rawCols))
	for _, cm := range rawCols {
		colName, jp := uStr(cm, "name"), uStr(cm, "jsonPath")
		if colName == "" || jp == "" {
			continue
		}
		prio, _ := uInt64(cm, "priority")
		cols = append(cols, CRDPrinterColumn{
			Name:        colName,
			Type:        uStr(cm, "type"),
			JSONPath:    jp,
			Description: uStr(cm, "description"),
			Priority:    int32(prio),
		})
	}
	return cols
}

func parseCRDSummary(o *uObj) CRDSummary {
	shortNames, _, _ := unstructured.NestedStringSlice(o.Object, "spec", "names", "shortNames")
	categories, _, _ := unstructured.NestedStringSlice(o.Object, "spec", "names", "categories")
	versions, preferred := make([]string, 0), ""
	colsByVersion := make(map[string][]CRDPrinterColumn)
	for _, vm := range uMaps(o.Object, "spec", "versions") {
		vName, _ := vm["name"].(string)
		if served, _ := vm["served"].(bool); vName != "" && served {
			versions = append(versions, vName)
			if storage, _ := vm["storage"].(bool); storage {
				preferred = vName
			}
			if cols := parseCRDPrinterColumns(vm); len(cols) > 0 {
				colsByVersion[vName] = cols
			}
		}
	}
	if preferred == "" && len(versions) > 0 {
		preferred = versions[0]
	}
	printerCols := colsByVersion[preferred]
	if len(printerCols) == 0 {
		for _, v := range versions {
			if c := colsByVersion[v]; len(c) > 0 {
				printerCols = c
				break
			}
		}
	}
	established, _, _ := findConditionStatus(o.Object, "Established", "status", "conditions")
	return CRDSummary{
		Name:                     o.GetName(),
		Group:                    uStr(o.Object, "spec", "group"),
		Kind:                     uStr(o.Object, "spec", "names", "kind"),
		Plural:                   uStr(o.Object, "spec", "names", "plural"),
		Scope:                    uStr(o.Object, "spec", "scope"),
		PreferredVersion:         preferred,
		Versions:                 versions,
		ShortNames:               shortNames,
		Categories:               categories,
		Established:              established,
		AdditionalPrinterColumns: printerCols,
		CreatedAt:                o.GetCreationTimestamp().Time,
	}
}
func extractCustomObjectStatus(o *uObj) string {
	if s := cmp.Or(uStr(o.Object, "status", "phase"), uStr(o.Object, "status", "state"), uStr(o.Object, "status", "health", "status")); s != "" {
		return s
	}
	conds := uMaps(o.Object, "status", "conditions")
	for _, cm := range conds {
		if strings.EqualFold(uStr(cm, "type"), "Degraded") && strings.EqualFold(uStr(cm, "status"), "True") {
			return cmp.Or(uStr(cm, "reason"), "Degraded")
		}
	}
	priority := []struct {
		typ       string
		trueLabel string
	}{
		{"Ready", "Ready"},
		{"Synced", "Ready"},
		{"Available", "Available"},
		{"Accepted", "Accepted"},
		{"Programmed", "Programmed"},
		{"Healthy", "Healthy"},
		{"Reconciled", "Reconciled"},
	}
	for _, p := range priority {
		for _, cm := range conds {
			if strings.EqualFold(uStr(cm, "type"), p.typ) {
				if strings.EqualFold(uStr(cm, "status"), "True") {
					return p.trueLabel
				}
				return cmp.Or(uStr(cm, "reason"), "Not"+p.typ)
			}
		}
	}
	return ""
}
func toCustomObjectSummary(o *uObj) CustomObjectSummary {
	return CustomObjectSummary{
		Name:       o.GetName(),
		Namespace:  o.GetNamespace(),
		APIVersion: o.GetAPIVersion(),
		Kind:       o.GetKind(),
		Status:     extractCustomObjectStatus(o),
		Labels:     copyStringMap(o.GetLabels()),
		CreatedAt:  o.GetCreationTimestamp().Time,
	}
}
func wrapCustomObj(o *uObj, a map[string]string, y string) CustomObjectDetail {
	rawConds := uMaps(o.Object, "status", "conditions")
	var conds []WorkloadCondition
	if len(rawConds) > 0 {
		conds = make([]WorkloadCondition, 0, len(rawConds))
		for _, cm := range rawConds {
			conds = append(conds, WorkloadCondition{
				Type:    uStr(cm, "type"),
				Status:  uStr(cm, "status"),
				Reason:  uStr(cm, "reason"),
				Message: uStr(cm, "message"),
			})
		}
	}
	return CustomObjectDetail{
		CustomObjectSummary: toCustomObjectSummary(o),
		Conditions:          conds,
		Annotations:         a,
		YAML:                y,
	}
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
func wrapGRPCRoute(o *uObj, a map[string]string, y string) GRPCRouteDetail {
	return GRPCRouteDetail{buildGRPCRouteSummary(o), a, y}
}
func wrapTCPRoute(o *uObj, a map[string]string, y string) TCPRouteDetail {
	return TCPRouteDetail{buildTCPRouteSummary(o), a, y}
}
func wrapTLSRoute(o *uObj, a map[string]string, y string) TLSRouteDetail {
	return TLSRouteDetail{buildTLSRouteSummary(o), a, y}
}
func wrapReferenceGrant(o *uObj, a map[string]string, y string) ReferenceGrantDetail {
	return ReferenceGrantDetail{buildReferenceGrantSummary(o), a, y}
}
func wrapBackendTLSPolicy(o *uObj, a map[string]string, y string) BackendTLSPolicyDetail {
	return BackendTLSPolicyDetail{buildBackendTLSPolicySummary(o), extractBackendTLSPolicyCertRefs(o), a, y}
}

// DetectGatewayAPICapabilities 根据集群已安装的 CRD 摘要探测 Gateway API 版本能力。
func DetectGatewayAPICapabilities(crds []CRDSummary) GatewayAPICapabilities {
	var caps GatewayAPICapabilities
	dsts := map[string]*string{
		gatewayClassesCRDName:     &caps.GatewayClassVersion,
		gatewaysCRDName:           &caps.GatewayVersion,
		httpRoutesCRDName:         &caps.HTTPRouteVersion,
		grpcRoutesCRDName:         &caps.GRPCRouteVersion,
		tcpRoutesCRDName:          &caps.TCPRouteVersion,
		tlsRoutesCRDName:          &caps.TLSRouteVersion,
		referenceGrantsCRDName:    &caps.ReferenceGrantVersion,
		backendTLSPoliciesCRDName: &caps.BackendTLSPolicyVersion,
	}
	for _, crd := range crds {
		if dst := dsts[crd.Name]; crd.Group == GatewayAPIGroup && dst != nil {
			ver := cmp.Or(
				cond(slices.Contains(crd.Versions, "v1"), "v1", ""),
				cond(slices.Contains(crd.Versions, "v1beta1"), "v1beta1", ""),
				cond(slices.Contains(crd.Versions, "v1alpha3"), "v1alpha3", ""),
				cond(slices.Contains(crd.Versions, "v1alpha2"), "v1alpha2", ""),
				crd.PreferredVersion,
			)
			if ver == "" && len(crd.Versions) > 0 {
				ver = crd.Versions[0]
			}
			*dst = ver
		}
	}
	caps.Installed = caps.GatewayClassVersion != "" || caps.GatewayVersion != "" || caps.HTTPRouteVersion != "" ||
		caps.GRPCRouteVersion != "" || caps.TCPRouteVersion != "" || caps.TLSRouteVersion != "" ||
		caps.ReferenceGrantVersion != "" || caps.BackendTLSPolicyVersion != ""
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
func applyGatewayObj[D any](ctx context.Context, dyn dynamic.Interface, ver string, spec gwResSpec, ns, name, yamlContent string, wrap func(*uObj, map[string]string, string) D, dryRun ...bool) (D, error) {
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
			o.SetManagedFields(nil)
			if k == "" {
				o.SetKind(spec.kind)
			}
			if av == "" {
				o.SetAPIVersion(GatewayAPIGroup + "/" + ver)
			}
			o.SetName(name)
			if spec.namespaced {
				o.SetNamespace(ns)
			} else {
				unstructured.RemoveNestedField(o.Object, "metadata", "namespace")
			}
			u, err := updateUnstructuredWithRV(ctx, c.rc, name, o, dryRun...)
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

// ApplyGatewayClassYAML 通过 YAML 更新集群级 GatewayClass（支持可选 dryRun 参数）。
func ApplyGatewayClassYAML(ctx context.Context, dyn dynamic.Interface, ver, name, yamlContent string, dryRun ...bool) (GatewayClassDetail, error) {
	return applyGatewayObj(ctx, dyn, ver, gwClassSpec, "", name, yamlContent, wrapGWClass, dryRun...)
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

// ApplyGatewayYAML 通过 YAML 更新命名空间级 Gateway（支持可选 dryRun 参数）。
func ApplyGatewayYAML(ctx context.Context, dyn dynamic.Interface, ver, ns, name, yamlContent string, dryRun ...bool) (GatewayDetail, error) {
	return applyGatewayObj(ctx, dyn, ver, gwSpec, ns, name, yamlContent, wrapGW, dryRun...)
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

// ApplyHTTPRouteYAML 通过 YAML 更新命名空间级 HTTPRoute（支持可选 dryRun 参数）。
func ApplyHTTPRouteYAML(ctx context.Context, dyn dynamic.Interface, ver, ns, name, yamlContent string, dryRun ...bool) (HTTPRouteDetail, error) {
	return applyGatewayObj(ctx, dyn, ver, httpRouteSpec, ns, name, yamlContent, wrapHTTPRoute, dryRun...)
}

// DeleteHTTPRoute 删除指定 HTTPRoute。
func DeleteHTTPRoute(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) error {
	return deleteGatewayObj(ctx, dyn, ver, httpRouteSpec, ns, name)
}

// ListGRPCRoutes 查询命名空间（或 _all）下的 GRPCRoute 列表。
func ListGRPCRoutes(ctx context.Context, dyn dynamic.Interface, ver, ns string) ([]GRPCRouteSummary, error) {
	return listGatewayObjs(ctx, dyn, ver, grpcRouteSpec, ns, buildGRPCRouteSummary, func(a, b GRPCRouteSummary) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
}

// GetGRPCRoute 查询单个 GRPCRoute 详情与 YAML。
func GetGRPCRoute(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) (GRPCRouteDetail, error) {
	return getGatewayObj(ctx, dyn, ver, grpcRouteSpec, ns, name, wrapGRPCRoute)
}

// ApplyGRPCRouteYAML 通过 YAML 更新命名空间级 GRPCRoute（支持可选 dryRun 参数）。
func ApplyGRPCRouteYAML(ctx context.Context, dyn dynamic.Interface, ver, ns, name, yamlContent string, dryRun ...bool) (GRPCRouteDetail, error) {
	return applyGatewayObj(ctx, dyn, ver, grpcRouteSpec, ns, name, yamlContent, wrapGRPCRoute, dryRun...)
}

// DeleteGRPCRoute 删除指定 GRPCRoute。
func DeleteGRPCRoute(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) error {
	return deleteGatewayObj(ctx, dyn, ver, grpcRouteSpec, ns, name)
}

// ListTCPRoutes 查询命名空间（或 _all）下的 TCPRoute 列表。
func ListTCPRoutes(ctx context.Context, dyn dynamic.Interface, ver, ns string) ([]TCPRouteSummary, error) {
	return listGatewayObjs(ctx, dyn, ver, tcpRouteSpec, ns, buildTCPRouteSummary, func(a, b TCPRouteSummary) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
}

// GetTCPRoute 查询单个 TCPRoute 详情与 YAML。
func GetTCPRoute(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) (TCPRouteDetail, error) {
	return getGatewayObj(ctx, dyn, ver, tcpRouteSpec, ns, name, wrapTCPRoute)
}

// ApplyTCPRouteYAML 通过 YAML 更新命名空间级 TCPRoute（支持可选 dryRun 参数）。
func ApplyTCPRouteYAML(ctx context.Context, dyn dynamic.Interface, ver, ns, name, yamlContent string, dryRun ...bool) (TCPRouteDetail, error) {
	return applyGatewayObj(ctx, dyn, ver, tcpRouteSpec, ns, name, yamlContent, wrapTCPRoute, dryRun...)
}

// DeleteTCPRoute 删除指定 TCPRoute。
func DeleteTCPRoute(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) error {
	return deleteGatewayObj(ctx, dyn, ver, tcpRouteSpec, ns, name)
}

// ListTLSRoutes 查询命名空间（或 _all）下的 TLSRoute 列表。
func ListTLSRoutes(ctx context.Context, dyn dynamic.Interface, ver, ns string) ([]TLSRouteSummary, error) {
	return listGatewayObjs(ctx, dyn, ver, tlsRouteSpec, ns, buildTLSRouteSummary, func(a, b TLSRouteSummary) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
}

// GetTLSRoute 查询单个 TLSRoute 详情与 YAML。
func GetTLSRoute(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) (TLSRouteDetail, error) {
	return getGatewayObj(ctx, dyn, ver, tlsRouteSpec, ns, name, wrapTLSRoute)
}

// ApplyTLSRouteYAML 通过 YAML 更新命名空间级 TLSRoute（支持可选 dryRun 参数）。
func ApplyTLSRouteYAML(ctx context.Context, dyn dynamic.Interface, ver, ns, name, yamlContent string, dryRun ...bool) (TLSRouteDetail, error) {
	return applyGatewayObj(ctx, dyn, ver, tlsRouteSpec, ns, name, yamlContent, wrapTLSRoute, dryRun...)
}

// DeleteTLSRoute 删除指定 TLSRoute。
func DeleteTLSRoute(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) error {
	return deleteGatewayObj(ctx, dyn, ver, tlsRouteSpec, ns, name)
}

// ListReferenceGrants 查询命名空间（或 _all）下的 ReferenceGrant 列表。
func ListReferenceGrants(ctx context.Context, dyn dynamic.Interface, ver, ns string) ([]ReferenceGrantSummary, error) {
	return listGatewayObjs(ctx, dyn, ver, referenceGrantSpec, ns, buildReferenceGrantSummary, func(a, b ReferenceGrantSummary) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
}

// GetReferenceGrant 查询单个 ReferenceGrant 详情与 YAML。
func GetReferenceGrant(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) (ReferenceGrantDetail, error) {
	return getGatewayObj(ctx, dyn, ver, referenceGrantSpec, ns, name, wrapReferenceGrant)
}

// ApplyReferenceGrantYAML 通过 YAML 更新命名空间级 ReferenceGrant（支持可选 dryRun 参数）。
func ApplyReferenceGrantYAML(ctx context.Context, dyn dynamic.Interface, ver, ns, name, yamlContent string, dryRun ...bool) (ReferenceGrantDetail, error) {
	return applyGatewayObj(ctx, dyn, ver, referenceGrantSpec, ns, name, yamlContent, wrapReferenceGrant, dryRun...)
}

// DeleteReferenceGrant 删除指定 ReferenceGrant。
func DeleteReferenceGrant(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) error {
	return deleteGatewayObj(ctx, dyn, ver, referenceGrantSpec, ns, name)
}

// ListBackendTLSPolicies 查询命名空间（或 _all）下的 BackendTLSPolicy 列表。
func ListBackendTLSPolicies(ctx context.Context, dyn dynamic.Interface, ver, ns string) ([]BackendTLSPolicySummary, error) {
	return listGatewayObjs(ctx, dyn, ver, backendTLSPolicySpec, ns, buildBackendTLSPolicySummary, func(a, b BackendTLSPolicySummary) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
}

// GetBackendTLSPolicy 查询单个 BackendTLSPolicy 详情与 YAML。
func GetBackendTLSPolicy(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) (BackendTLSPolicyDetail, error) {
	return getGatewayObj(ctx, dyn, ver, backendTLSPolicySpec, ns, name, wrapBackendTLSPolicy)
}

// ApplyBackendTLSPolicyYAML 通过 YAML 更新命名空间级 BackendTLSPolicy（支持可选 dryRun 参数）。
func ApplyBackendTLSPolicyYAML(ctx context.Context, dyn dynamic.Interface, ver, ns, name, yamlContent string, dryRun ...bool) (BackendTLSPolicyDetail, error) {
	return applyGatewayObj(ctx, dyn, ver, backendTLSPolicySpec, ns, name, yamlContent, wrapBackendTLSPolicy, dryRun...)
}

// DeleteBackendTLSPolicy 删除指定 BackendTLSPolicy。
func DeleteBackendTLSPolicy(ctx context.Context, dyn dynamic.Interface, ver, ns, name string) error {
	return deleteGatewayObj(ctx, dyn, ver, backendTLSPolicySpec, ns, name)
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

func extractRouteParentRefs(o *uObj) ([]GatewayParentRefInfo, bool, bool) {
	type pKey struct{ ns, name, sec string }
	type pCond struct {
		acc, res    bool
		reason, msg string
	}
	statusMap := make(map[pKey]pCond)
	for _, m := range uMaps(o.Object, "status", "parents") {
		acc, accReason, accMsg := findConditionStatus(m, "Accepted", "conditions")
		res, resReason, resMsg := findConditionStatus(m, "ResolvedRefs", "conditions")
		reason, msg := accReason, accMsg
		if (acc && !res && resReason != "") || reason == "" {
			reason, msg = resReason, resMsg
		}
		statusMap[pKey{cmp.Or(uStr(m, "parentRef", "namespace"), o.GetNamespace()), uStr(m, "parentRef", "name"), uStr(m, "parentRef", "sectionName")}] = pCond{acc, res, reason, msg}
	}
	parentRefs, allAcc, allRes := make([]GatewayParentRefInfo, 0), len(statusMap) > 0, len(statusMap) > 0
	for _, m := range uMaps(o.Object, "spec", "parentRefs") {
		pName, pNS, pSec := uStr(m, "name"), cmp.Or(uStr(m, "namespace"), o.GetNamespace()), uStr(m, "sectionName")
		st := statusMap[pKey{pNS, pName, pSec}]
		allAcc, allRes = allAcc && st.acc, allRes && st.res
		parentRefs = append(parentRefs, GatewayParentRefInfo{
			Name:          pName,
			Namespace:     pNS,
			SectionName:   pSec,
			Accepted:      st.acc,
			ResolvedRefs:  st.res,
			StatusReason:  st.reason,
			StatusMessage: st.msg,
		})
	}
	return parentRefs, allAcc && len(parentRefs) > 0, allRes && len(parentRefs) > 0
}

func parseRouteBackendRefs(defaultNS string, ruleMap map[string]any) []HTTPRouteBackendInfo {
	backends := make([]HTTPRouteBackendInfo, 0)
	for _, bm := range uMaps(ruleMap, "backendRefs") {
		port, _ := uInt64(bm, "port")
		weight, ok := uInt64(bm, "weight")
		backends = append(backends, HTTPRouteBackendInfo{
			Kind:      cmp.Or(uStr(bm, "kind"), "Service"),
			Name:      uStr(bm, "name"),
			Namespace: cmp.Or(uStr(bm, "namespace"), defaultNS),
			Port:      port,
			Weight:    cond(ok, weight, 1),
		})
	}
	return backends
}

func parseHeaderModifierDetail(fm map[string]any, key string) string {
	var parts []string
	for _, op := range []struct{ field, prefix string }{{"set", "="}, {"add", "+"}} {
		for _, hm := range uMaps(fm, key, op.field) {
			if name := uStr(hm, "name"); name != "" {
				parts = append(parts, fmt.Sprintf("%s%s%s", name, op.prefix, uStr(hm, "value")))
			}
		}
	}
	if rem, _, _ := unstructured.NestedStringSlice(fm, key, "remove"); len(rem) > 0 {
		for _, r := range rem {
			if r = strings.TrimSpace(r); r != "" {
				parts = append(parts, "-"+r)
			}
		}
	}
	return strings.Join(parts, ", ")
}

func parseRouteFilterItems(ruleMap map[string]any) ([]string, []HTTPRouteFilterInfo) {
	rawFilters := uMaps(ruleMap, "filters")
	if len(rawFilters) == 0 {
		return nil, nil
	}
	labels := make([]string, 0, len(rawFilters))
	items := make([]HTTPRouteFilterInfo, 0, len(rawFilters))
	for _, fm := range rawFilters {
		fType := uStr(fm, "type")
		if fType == "" {
			continue
		}
		var detail string
		switch fType {
		case "RequestRedirect":
			var parts []string
			if sc, ok := uInt64(fm, "requestRedirect", "statusCode"); ok && sc > 0 {
				parts = append(parts, fmt.Sprintf("%d", sc))
			}
			scheme := uStr(fm, "requestRedirect", "scheme")
			host := uStr(fm, "requestRedirect", "hostname")
			rp := cmp.Or(uStr(fm, "requestRedirect", "path", "replaceFullPath"), uStr(fm, "requestRedirect", "path", "replacePrefixMatch"))
			if target := strings.TrimSpace(cond(scheme != "", scheme+"://", "") + host + rp); target != "" {
				parts = append(parts, target)
			}
			detail = strings.Join(parts, " ")
		case "RequestMirror":
			if target := uStr(fm, "requestMirror", "backendRef", "name"); target != "" {
				if port, ok := uInt64(fm, "requestMirror", "backendRef", "port"); ok && port > 0 {
					detail = fmt.Sprintf("%s:%d", target, port)
				} else {
					detail = target
				}
			}
		case "URLRewrite":
			var parts []string
			if host := uStr(fm, "urlRewrite", "hostname"); host != "" {
				parts = append(parts, "host→"+host)
			}
			switch uStr(fm, "urlRewrite", "path", "type") {
			case "ReplacePrefixMatch":
				parts = append(parts, "prefix→"+cmp.Or(uStr(fm, "urlRewrite", "path", "replacePrefixMatch"), "/"))
			case "ReplaceFullPath":
				parts = append(parts, "full→"+cmp.Or(uStr(fm, "urlRewrite", "path", "replaceFullPath"), "/"))
			}
			detail = strings.Join(parts, ", ")
		case "RequestHeaderModifier":
			detail = parseHeaderModifierDetail(fm, "requestHeaderModifier")
		case "ResponseHeaderModifier":
			detail = parseHeaderModifierDetail(fm, "responseHeaderModifier")
		}
		items = append(items, HTTPRouteFilterInfo{Type: fType, Detail: detail})
		if detail != "" {
			labels = append(labels, fmt.Sprintf("%s(%s)", fType, detail))
		} else {
			labels = append(labels, fType)
		}
	}
	return labels, items
}

func parseRouteFilters(ruleMap map[string]any) []string {
	labels, _ := parseRouteFilterItems(ruleMap)
	return labels
}

func parseRouteTimeouts(ruleMap map[string]any) string {
	var parts []string
	if req := uStr(ruleMap, "timeouts", "request"); req != "" {
		parts = append(parts, "req="+req)
	}
	if be := uStr(ruleMap, "timeouts", "backendRequest"); be != "" {
		parts = append(parts, "backend="+be)
	}
	return strings.Join(parts, ", ")
}

func parseMatchKeyValues(maps []map[string]any) []string {
	out := make([]string, 0, len(maps))
	for _, m := range maps {
		if name := uStr(m, "name"); name != "" {
			op := cond(uStr(m, "type") == "RegularExpression", "~=", "=")
			out = append(out, name+op+uStr(m, "value"))
		}
	}
	return out
}

func buildHTTPRouteSummary(o *uObj) HTTPRouteSummary {
	hostnames, _, _ := unstructured.NestedStringSlice(o.Object, "spec", "hostnames")
	parentRefs, accepted, resolved := extractRouteParentRefs(o)
	rules := make([]HTTPRouteRuleInfo, 0)
	for _, rm := range uMaps(o.Object, "spec", "rules") {
		matches, headers, queryParams := make([]string, 0), make([]string, 0), make([]string, 0)
		matchItems := make([]HTTPRouteMatchInfo, 0)
		for _, mm := range uMaps(rm, "matches") {
			pt, pathVal, method := cmp.Or(uStr(mm, "path", "type"), "PathPrefix"), cmp.Or(uStr(mm, "path", "value"), "/"), uStr(mm, "method")
			label := cond(pt != "" && pt != "PathPrefix", fmt.Sprintf("%s(%s)", pathVal, pt), pathVal)
			matches = append(matches, cond(method != "", method+" "+label, label))
			mHeaders := parseMatchKeyValues(uMaps(mm, "headers"))
			mQuery := parseMatchKeyValues(uMaps(mm, "queryParams"))
			headers = append(headers, mHeaders...)
			queryParams = append(queryParams, mQuery...)
			matchItems = append(matchItems, HTTPRouteMatchInfo{
				PathType:    pt,
				Path:        pathVal,
				Method:      method,
				Headers:     cond(len(mHeaders) > 0, mHeaders, nil),
				QueryParams: cond(len(mQuery) > 0, mQuery, nil),
			})
		}
		if len(matchItems) == 0 {
			matchItems = append(matchItems, HTTPRouteMatchInfo{PathType: "PathPrefix", Path: "/"})
		}
		filterLabels, filterItems := parseRouteFilterItems(rm)
		rules = append(rules, HTTPRouteRuleInfo{
			Matches:     cond(len(matches) > 0, matches, []string{"/"}),
			MatchItems:  matchItems,
			Headers:     headers,
			QueryParams: queryParams,
			Filters:     filterLabels,
			FilterItems: filterItems,
			Timeouts:    parseRouteTimeouts(rm),
			Backends:    parseRouteBackendRefs(o.GetNamespace(), rm),
		})
	}
	return HTTPRouteSummary{o.GetName(), o.GetNamespace(), o.GetAPIVersion(), cond(hostnames != nil, hostnames, []string{}), parentRefs, rules, accepted, resolved, copyStringMap(o.GetLabels()), o.GetCreationTimestamp().Time}
}

func buildGRPCRouteSummary(o *uObj) GRPCRouteSummary {
	hostnames, _, _ := unstructured.NestedStringSlice(o.Object, "spec", "hostnames")
	parentRefs, accepted, resolved := extractRouteParentRefs(o)
	rules := make([]GRPCRouteRuleInfo, 0)
	for _, rm := range uMaps(o.Object, "spec", "rules") {
		matches, headers := make([]string, 0), make([]string, 0)
		for _, mm := range uMaps(rm, "matches") {
			svc, method := uStr(mm, "method", "service"), uStr(mm, "method", "method")
			switch {
			case svc != "" && method != "":
				matches = append(matches, svc+"/"+method)
			case svc != "":
				matches = append(matches, svc+"/*")
			case method != "":
				matches = append(matches, "*/"+method)
			}
			for _, hm := range uMaps(mm, "headers") {
				if hName := uStr(hm, "name"); hName != "" {
					op := cond(uStr(hm, "type") == "RegularExpression", "~=", "=")
					headers = append(headers, hName+op+uStr(hm, "value"))
				}
			}
		}
		rules = append(rules, GRPCRouteRuleInfo{
			Matches:  cond(len(matches) > 0, matches, []string{"*"}),
			Headers:  headers,
			Filters:  parseRouteFilters(rm),
			Backends: parseRouteBackendRefs(o.GetNamespace(), rm),
		})
	}
	return GRPCRouteSummary{o.GetName(), o.GetNamespace(), o.GetAPIVersion(), cond(hostnames != nil, hostnames, []string{}), parentRefs, rules, accepted, resolved, copyStringMap(o.GetLabels()), o.GetCreationTimestamp().Time}
}

func buildTCPRouteSummary(o *uObj) TCPRouteSummary {
	parentRefs, accepted, resolved := extractRouteParentRefs(o)
	backends := make([]HTTPRouteBackendInfo, 0)
	for _, rm := range uMaps(o.Object, "spec", "rules") {
		backends = append(backends, parseRouteBackendRefs(o.GetNamespace(), rm)...)
	}
	return TCPRouteSummary{o.GetName(), o.GetNamespace(), o.GetAPIVersion(), parentRefs, backends, accepted, resolved, copyStringMap(o.GetLabels()), o.GetCreationTimestamp().Time}
}

func buildTLSRouteSummary(o *uObj) TLSRouteSummary {
	hostnames, _, _ := unstructured.NestedStringSlice(o.Object, "spec", "hostnames")
	parentRefs, accepted, resolved := extractRouteParentRefs(o)
	backends := make([]HTTPRouteBackendInfo, 0)
	for _, rm := range uMaps(o.Object, "spec", "rules") {
		backends = append(backends, parseRouteBackendRefs(o.GetNamespace(), rm)...)
	}
	return TLSRouteSummary{o.GetName(), o.GetNamespace(), o.GetAPIVersion(), cond(hostnames != nil, hostnames, []string{}), parentRefs, backends, accepted, resolved, copyStringMap(o.GetLabels()), o.GetCreationTimestamp().Time}
}

func buildReferenceGrantSummary(o *uObj) ReferenceGrantSummary {
	from := make([]ReferenceGrantFrom, 0)
	for _, fm := range uMaps(o.Object, "spec", "from") {
		from = append(from, ReferenceGrantFrom{
			Group:     uStr(fm, "group"),
			Kind:      uStr(fm, "kind"),
			Namespace: uStr(fm, "namespace"),
		})
	}
	to := make([]ReferenceGrantTo, 0)
	for _, tm := range uMaps(o.Object, "spec", "to") {
		to = append(to, ReferenceGrantTo{
			Group: uStr(tm, "group"),
			Kind:  uStr(tm, "kind"),
			Name:  uStr(tm, "name"),
		})
	}
	return ReferenceGrantSummary{o.GetName(), o.GetNamespace(), o.GetAPIVersion(), from, to, copyStringMap(o.GetLabels()), o.GetCreationTimestamp().Time}
}

func extractBackendTLSPolicyCertRefs(o *uObj) []string {
	refs := make([]string, 0)
	for _, cm := range uMaps(o.Object, "spec", "validation", "caCertificateRefs") {
		kind := cmp.Or(uStr(cm, "kind"), "ConfigMap")
		if name := uStr(cm, "name"); name != "" {
			refs = append(refs, kind+"/"+name)
		}
	}
	return refs
}

func buildBackendTLSPolicySummary(o *uObj) BackendTLSPolicySummary {
	targetRefs := make([]string, 0)
	for _, tm := range uMaps(o.Object, "spec", "targetRefs") {
		kind := cmp.Or(uStr(tm, "kind"), "Service")
		if name := uStr(tm, "name"); name != "" {
			if sec := uStr(tm, "sectionName"); sec != "" {
				targetRefs = append(targetRefs, fmt.Sprintf("%s/%s:%s", kind, name, sec))
			} else {
				targetRefs = append(targetRefs, kind+"/"+name)
			}
		}
	}
	ancestors := uMaps(o.Object, "status", "ancestors")
	accepted, resolved := len(ancestors) > 0, len(ancestors) > 0
	var reason, msg string
	for _, am := range ancestors {
		acc, accReason, accMsg := findConditionStatus(am, "Accepted", "conditions")
		res, resReason, resMsg := findConditionStatus(am, "ResolvedRefs", "conditions")
		accepted = accepted && acc
		resolved = resolved && res
		if reason == "" {
			reason, msg = cmp.Or(accReason, resReason), cmp.Or(accMsg, resMsg)
		}
	}
	return BackendTLSPolicySummary{
		Name:            o.GetName(),
		Namespace:       o.GetNamespace(),
		APIVersion:      o.GetAPIVersion(),
		TargetRefs:      targetRefs,
		Hostname:        uStr(o.Object, "spec", "validation", "hostname"),
		WellKnownCACert: uStr(o.Object, "spec", "validation", "wellKnownCACertificates"),
		Accepted:        accepted,
		ResolvedRefs:    resolved,
		StatusReason:    reason,
		StatusMessage:   msg,
		Labels:          copyStringMap(o.GetLabels()),
		CreatedAt:       o.GetCreationTimestamp().Time,
	}
}

func findConditionStatus(obj map[string]any, condType string, fields ...string) (bool, string, string) {
	for _, m := range uMaps(obj, fields...) {
		if uStr(m, "type") == condType {
			return strings.EqualFold(uStr(m, "status"), "True"), uStr(m, "reason"), uStr(m, "message")
		}
	}
	return false, "", ""
}
