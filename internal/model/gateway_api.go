package model

import "time"

// GatewayAPICapabilities 描述目标集群已安装的 Gateway API 版本能力。
type GatewayAPICapabilities struct {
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

// GatewayClassItem 描述集群级 GatewayClass 列表项。
type GatewayClassItem struct {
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
	GatewayClassItem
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

// GatewayItem 描述命名空间级 Gateway 列表项。
type GatewayItem struct {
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
	GatewayItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// GatewayParentRefInfo 描述 HTTPRoute 绑定的父网关及其状态。
type GatewayParentRefInfo struct {
	Name          string `json:"name"`
	Namespace     string `json:"namespace"`
	SectionName   string `json:"section_name"`
	Accepted      bool   `json:"accepted"`
	ResolvedRefs  bool   `json:"resolved_refs"`
	StatusReason  string `json:"status_reason,omitempty"`
	StatusMessage string `json:"status_message,omitempty"`
}

// HTTPRouteBackendInfo 描述 HTTPRoute 转发后端目标。
type HTTPRouteBackendInfo struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Port      int64  `json:"port"`
	Weight    int64  `json:"weight"`
}

// HTTPRouteMatchInfo 描述 HTTPRoute 单条 match 的结构化匹配条件。
type HTTPRouteMatchInfo struct {
	PathType    string   `json:"path_type,omitempty"`
	Path        string   `json:"path"`
	Method      string   `json:"method,omitempty"`
	Headers     []string `json:"headers,omitempty"`
	QueryParams []string `json:"query_params,omitempty"`
}

// HTTPRouteFilterInfo 描述 HTTPRoute 单条 filter 的结构化配置摘要。
type HTTPRouteFilterInfo struct {
	Type   string `json:"type"`
	Detail string `json:"detail,omitempty"`
}

// HTTPRouteRuleInfo 描述 HTTPRoute 的单条路由转发规则。
type HTTPRouteRuleInfo struct {
	Matches     []string               `json:"matches"`
	MatchItems  []HTTPRouteMatchInfo   `json:"match_items,omitempty"`
	Headers     []string               `json:"headers,omitempty"`
	QueryParams []string               `json:"query_params,omitempty"`
	Filters     []string               `json:"filters,omitempty"`
	FilterItems []HTTPRouteFilterInfo  `json:"filter_items,omitempty"`
	Timeouts    string                 `json:"timeouts,omitempty"`
	Backends    []HTTPRouteBackendInfo `json:"backends"`
}

// HTTPRouteItem 描述命名空间级 HTTPRoute 列表项。
type HTTPRouteItem struct {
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
	HTTPRouteItem
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}
