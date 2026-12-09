package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"

	"k8s.io/client-go/dynamic"
)

const crdListCacheTTL = 30 * time.Second

func (s *ClusterService) activeClusterDynamicClient(ctx context.Context, clusterID string) (string, dynamic.Interface, error) {
	cluster, handle, restCfg, err := s.activeClusterRestConfig(ctx, clusterID)
	if err != nil {
		return "", nil, err
	}
	dyn, err := handle.DynamicClient(restCfg)
	if err != nil {
		return "", nil, response.Internal("初始化 Kubernetes Dynamic 客户端失败", err)
	}
	return cluster.Code, dyn, nil
}

func (s *ClusterService) getCachedCRDs(ctx context.Context, clusterID string) ([]kubeclient.CRDSummary, error) {
	if _, err := s.requireClusterRead(ctx, clusterID); err != nil {
		return nil, err
	}
	now := time.Now()
	s.crdCacheMu.RLock()
	if entry, ok := s.crdCache[clusterID]; ok && now.Before(entry.expiresAt) {
		items := entry.items
		s.crdCacheMu.RUnlock()
		return items, nil
	}
	s.crdCacheMu.RUnlock()

	_, dyn, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	crds, err := kubeclient.ListCRDs(ctx, dyn)
	if err != nil {
		return nil, mapResourceErr(err)
	}
	s.crdCacheMu.Lock()
	if s.crdCache == nil {
		s.crdCache = make(map[string]crdListCacheEntry)
	}
	s.crdCache[clusterID] = crdListCacheEntry{items: crds, expiresAt: time.Now().Add(crdListCacheTTL)}
	s.crdCacheMu.Unlock()
	return crds, nil
}

func (s *ClusterService) resolveCRDForAccess(ctx context.Context, clusterID, crdName, namespace string, write bool) (string, dynamic.Interface, kubeclient.CRDSummary, UserDataScope, error) {
	code, dyn, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return "", nil, kubeclient.CRDSummary{}, UserDataScope{}, err
	}
	crd, err := kubeclient.GetCRD(ctx, dyn, crdName)
	if err != nil {
		return "", nil, kubeclient.CRDSummary{}, UserDataScope{}, mapResourceErr(err)
	}
	isNamespaced := strings.EqualFold(crd.Scope, "Namespaced")
	if write {
		if isNamespaced {
			return code, dyn, crd, UserDataScope{}, s.requireNamespaceWrite(ctx, clusterID, namespace)
		}
		return code, dyn, crd, UserDataScope{}, s.requireClusterWrite(ctx, clusterID)
	}
	if isNamespaced {
		scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
		return code, dyn, crd, scope, err
	}
	scope, err := s.requireClusterRead(ctx, clusterID)
	if err == nil && !scope.CanReadAllNamespaces(clusterID) {
		err = response.Forbidden("无权读取集群级自定义资源")
	}
	return code, dyn, crd, scope, err
}

// ListCRDs 分页列出集群内全部已安装的 CustomResourceDefinition（带 30s 轻量缓存避免翻页重复拉取全量 OpenAPI Schema）。
func (s *ClusterService) ListCRDs(ctx context.Context, clusterID string, query model.CRDQuery) (model.RBACPage[model.CRDItem], error) {
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return model.RBACPage[model.CRDItem]{}, err
	}
	q, groupFilter, scopeFilter := strings.ToLower(strings.TrimSpace(query.Q)), strings.ToLower(strings.TrimSpace(query.Group)), strings.ToLower(strings.TrimSpace(query.Scope))
	filtered := make([]model.CRDItem, 0, len(crds))
	for _, c := range crds {
		if (groupFilter != "" && strings.ToLower(c.Group) != groupFilter) || (scopeFilter != "" && strings.ToLower(c.Scope) != scopeFilter) {
			continue
		}
		if q != "" && !containsAnyFold(q, c.Name, c.Group, c.Kind) && !slicesContainsFold(c.ShortNames, q) {
			continue
		}
		m := model.CRDItem(c)
		m.Versions, m.ShortNames, m.Categories = nonNilSlice(m.Versions), nonNilSlice(m.ShortNames), nonNilSlice(m.Categories)
		filtered = append(filtered, m)
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// ListCustomObjects 分页列出指定 CRD 下的全部 CR 实例。
func (s *ClusterService) ListCustomObjects(ctx context.Context, clusterID, crdName string, query model.CustomObjectQuery) (model.RBACPage[model.CustomObjectItem], error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, query.Namespace); err != nil {
		return model.RBACPage[model.CustomObjectItem]{}, err
	}
	_, dyn, crd, scope, err := s.resolveCRDForAccess(ctx, clusterID, crdName, query.Namespace, false)
	if err != nil {
		return model.RBACPage[model.CustomObjectItem]{}, err
	}
	objs, err := kubeclient.ListCustomObjects(ctx, dyn, crd, query.Version, query.Namespace)
	if err != nil {
		return model.RBACPage[model.CustomObjectItem]{}, mapResourceErr(err)
	}
	q := strings.ToLower(strings.TrimSpace(query.Q))
	filtered := make([]model.CustomObjectItem, 0, len(objs))
	for _, o := range objs {
		if (o.Namespace == "" || scope.CanReadNamespace(clusterID, o.Namespace)) && containsAnyFold(q, o.Name, o.Namespace, o.Status) {
			filtered = append(filtered, toModelCustomObjectItem(o))
		}
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// GetCustomObject 获取指定 CRD 下的单个 CR 实例详情与原生 YAML。
func (s *ClusterService) GetCustomObject(ctx context.Context, clusterID, crdName, version, namespace, objectName string) (model.CustomObjectDetail, error) {
	_, dyn, crd, _, err := s.resolveCRDForAccess(ctx, clusterID, crdName, namespace, false)
	if err != nil {
		return model.CustomObjectDetail{}, err
	}
	detail, err := kubeclient.GetCustomObject(ctx, dyn, crd, version, namespace, objectName)
	if err != nil {
		return model.CustomObjectDetail{}, mapResourceErr(err)
	}
	return toModelCustomObjectDetail(detail), nil
}

// GetCustomObjectTopology 构建以指定 CRD CR 实例为中心的多层资源关系拓扑图。
func (s *ClusterService) GetCustomObjectTopology(ctx context.Context, clusterID, crdName, version, namespace, objectName string) (model.WorkloadTopology, error) {
	_, dyn, crd, scope, err := s.resolveCRDForAccess(ctx, clusterID, crdName, namespace, false)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	topo, err := kubeclient.GetCustomObjectTopologyWithCache(ctx, handle.Client(), handle.Cache(), dyn, crd, version, namespace, objectName)
	if err != nil {
		return model.WorkloadTopology{}, mapResourceErr(err)
	}
	return filterTopologyByScope(toModelTopology(topo), clusterID, scope), nil
}

func (s *ClusterService) recordCRDAudit(ctx context.Context, action, code, crdName, kind, namespace, objectName string) {
	target := fmt.Sprintf("%s/%s/%s", code, crdName, objectName)
	if namespace != "" {
		target = fmt.Sprintf("%s/%s/%s/%s", code, crdName, namespace, objectName)
	}
	_ = s.store.RecordAudit(ctx, action, target, map[string]any{
		"target_snapshot": map[string]any{"cluster": code, "crd": crdName, "kind": kind, "namespace": namespace, "name": objectName},
	})
}

// ApplyCustomObjectYAML 在线更新指定 CR 实例的 YAML 并写入审计日志。
func (s *ClusterService) ApplyCustomObjectYAML(ctx context.Context, clusterID, crdName, version, namespace, objectName string, input model.ResourceYAMLInput) (model.CustomObjectDetail, error) {
	code, dyn, crd, _, err := s.resolveCRDForAccess(ctx, clusterID, crdName, namespace, true)
	if err != nil {
		return model.CustomObjectDetail{}, err
	}
	detail, err := kubeclient.ApplyCustomObjectYAML(ctx, dyn, crd, version, namespace, objectName, input.YAML)
	if err != nil {
		return model.CustomObjectDetail{}, mapResourceErr(err)
	}
	s.recordCRDAudit(ctx, "crds.object.apply", code, crdName, crd.Kind, detail.Namespace, objectName)
	return toModelCustomObjectDetail(detail), nil
}

// DeleteCustomObject 删除指定 CR 实例并写入审计日志。
func (s *ClusterService) DeleteCustomObject(ctx context.Context, clusterID, crdName, version, namespace, objectName string) error {
	code, dyn, crd, _, err := s.resolveCRDForAccess(ctx, clusterID, crdName, namespace, true)
	if err != nil {
		return err
	}
	if err := kubeclient.DeleteCustomObject(ctx, dyn, crd, version, namespace, objectName); err != nil {
		return mapResourceErr(err)
	}
	ns := ""
	if strings.EqualFold(crd.Scope, "Namespaced") {
		ns = namespace
	}
	s.recordCRDAudit(ctx, "crds.object.delete", code, crdName, crd.Kind, ns, objectName)
	return nil
}

func toModelCustomObjectItem(o kubeclient.CustomObjectSummary) model.CustomObjectItem {
	m := model.CustomObjectItem(o)
	m.Labels = nonNilMap(m.Labels)
	return m
}

func toModelCustomObjectDetail(d kubeclient.CustomObjectDetail) model.CustomObjectDetail {
	return model.CustomObjectDetail{CustomObjectItem: toModelCustomObjectItem(d.CustomObjectSummary), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}

// ---- Gateway API ----

var (
	pickGCVer = func(c kubeclient.GatewayAPICapabilities) string { return c.GatewayClassVersion }
	pickGWVer = func(c kubeclient.GatewayAPICapabilities) string { return c.GatewayVersion }
	pickHRVer = func(c kubeclient.GatewayAPICapabilities) string { return c.HTTPRouteVersion }
)

func (s *ClusterService) resolveGatewayAPI(ctx context.Context, clusterID, kindName string, pick func(kubeclient.GatewayAPICapabilities) string) (string, string, dynamic.Interface, error) {
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return "", "", nil, err
	}
	ver := pick(kubeclient.DetectGatewayAPICapabilities(crds))
	if ver == "" {
		if kindName != "" {
			return "", "", nil, response.NotFound("当前集群未安装 " + kindName + " CRD")
		}
		return "", "", nil, nil
	}
	code, dyn, err := s.activeClusterDynamicClient(ctx, clusterID)
	return code, ver, dyn, err
}

func listGatewayResource[Raw, Out any](
	ctx context.Context, s *ClusterService, clusterID, namespace string, q model.ResourceListQuery,
	pick func(kubeclient.GatewayAPICapabilities) string, fetch func(dynamic.Interface, string) ([]Raw, error),
	conv func(Raw) Out, nsOf func(Out) string, match func(Out, string) bool,
) (model.RBACPage[Out], error) {
	scope, err := s.requireScopeRead(ctx, clusterID, namespace)
	if err != nil {
		return model.RBACPage[Out]{}, err
	}
	_, ver, dyn, err := s.resolveGatewayAPI(ctx, clusterID, "", pick)
	if err != nil || ver == "" {
		return paginateItems([]Out{}, q.Page, q.PageSize, 20), err
	}
	raw, err := fetch(dyn, ver)
	if err != nil {
		return model.RBACPage[Out]{}, mapResourceErr(err)
	}
	search := strings.ToLower(strings.TrimSpace(q.Search))
	filtered := make([]Out, 0, len(raw))
	for i := range raw {
		if it := conv(raw[i]); (nsOf == nil || scope.CanReadNamespace(clusterID, nsOf(it))) && (search == "" || match(it, search)) {
			filtered = append(filtered, it)
		}
	}
	return paginateItems(filtered, q.Page, q.PageSize, 20), nil
}

func getGatewayResource[Raw, Out any](
	ctx context.Context, s *ClusterService, clusterID, namespace, kindName string,
	pick func(kubeclient.GatewayAPICapabilities) string, fetch func(dynamic.Interface, string) (Raw, error), conv func(Raw) Out,
) (Out, error) {
	var zero Out
	if _, err := s.requireScopeRead(ctx, clusterID, namespace); err != nil {
		return zero, err
	}
	_, ver, dyn, err := s.resolveGatewayAPI(ctx, clusterID, kindName, pick)
	if err != nil {
		return zero, err
	}
	d, err := fetch(dyn, ver)
	if err != nil {
		return zero, mapResourceErr(err)
	}
	return conv(d), nil
}

func applyGatewayResource[Raw, Out any](
	ctx context.Context, s *ClusterService, clusterID, namespace, name, plural, kindName string,
	pick func(kubeclient.GatewayAPICapabilities) string, applyFn func(dynamic.Interface, string) (Raw, string, error), conv func(Raw) Out,
) (Out, error) {
	var zero Out
	if err := s.requireScopeWrite(ctx, clusterID, namespace); err != nil {
		return zero, err
	}
	code, ver, dyn, err := s.resolveGatewayAPI(ctx, clusterID, kindName, pick)
	if err != nil {
		return zero, err
	}
	d, apiVer, err := applyFn(dyn, ver)
	if err != nil {
		return zero, mapResourceErr(err)
	}
	s.auditResource(ctx, "resources.yaml.update", code, namespace, plural, kindName, name, map[string]any{"api_version": apiVer})
	return conv(d), nil
}

func deleteGatewayResource(
	ctx context.Context, s *ClusterService, clusterID, namespace, name, plural, kindName string,
	pick func(kubeclient.GatewayAPICapabilities) string, delFn func(dynamic.Interface, string) error,
) error {
	if err := s.requireScopeWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	code, ver, dyn, err := s.resolveGatewayAPI(ctx, clusterID, kindName, pick)
	if err != nil {
		return err
	}
	if err := delFn(dyn, ver); err != nil {
		return mapResourceErr(err)
	}
	s.auditResource(ctx, "resources.delete", code, namespace, plural, kindName, name, nil)
	return nil
}

// GetGatewayAPIStatus 探测目标集群已安装的 Gateway API 版本能力（复用 30s CRD 缓存）。
func (s *ClusterService) GetGatewayAPIStatus(ctx context.Context, clusterID string) (model.GatewayAPICapabilities, error) {
	if _, err := s.requireClusterRead(ctx, clusterID); err != nil {
		return model.GatewayAPICapabilities{}, err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return model.GatewayAPICapabilities{}, err
	}
	return model.GatewayAPICapabilities(kubeclient.DetectGatewayAPICapabilities(crds)), nil
}

// ListGatewayClasses 查询集群级 GatewayClass 列表（未安装 CRD 时优雅返回空分页）。
func (s *ClusterService) ListGatewayClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.GatewayClassItem], error) {
	return listGatewayResource(ctx, s, clusterID, "", query, pickGCVer,
		func(d dynamic.Interface, v string) ([]kubeclient.GatewayClassSummary, error) {
			return kubeclient.ListGatewayClasses(ctx, d, v)
		},
		toModelGatewayClassItem, nil, func(it model.GatewayClassItem, q string) bool {
			return containsAnyFold(q, it.Name, it.ControllerName, it.Description)
		})
}

// GetGatewayClass 查询单个 GatewayClass 详情与 YAML。
func (s *ClusterService) GetGatewayClass(ctx context.Context, clusterID, name string) (model.GatewayClassDetail, error) {
	return getGatewayResource(ctx, s, clusterID, "", "GatewayClass", pickGCVer,
		func(d dynamic.Interface, v string) (kubeclient.GatewayClassDetail, error) {
			return kubeclient.GetGatewayClass(ctx, d, v, name)
		}, toModelGatewayClassDetail)
}

// ApplyGatewayClassYAML 更新集群级 GatewayClass YAML。
func (s *ClusterService) ApplyGatewayClassYAML(ctx context.Context, clusterID, name string, in model.ResourceYAMLInput) (model.GatewayClassDetail, error) {
	return applyGatewayResource(ctx, s, clusterID, "", name, "gatewayclasses", "GatewayClass", pickGCVer,
		func(d dynamic.Interface, v string) (kubeclient.GatewayClassDetail, string, error) {
			res, err := kubeclient.ApplyGatewayClassYAML(ctx, d, v, name, in.YAML)
			return res, res.APIVersion, err
		}, toModelGatewayClassDetail)
}

// DeleteGatewayClass 删除集群级 GatewayClass。
func (s *ClusterService) DeleteGatewayClass(ctx context.Context, clusterID, name string) error {
	return deleteGatewayResource(ctx, s, clusterID, "", name, "gatewayclasses", "GatewayClass", pickGCVer,
		func(d dynamic.Interface, v string) error { return kubeclient.DeleteGatewayClass(ctx, d, v, name) })
}

// ListGateways 查询命名空间（或 _all）下的 Gateway 列表。
func (s *ClusterService) ListGateways(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.GatewayItem], error) {
	return listGatewayResource(ctx, s, clusterID, namespace, query, pickGWVer,
		func(d dynamic.Interface, v string) ([]kubeclient.GatewaySummary, error) {
			return kubeclient.ListGateways(ctx, d, v, namespace)
		},
		toModelGatewayItem, func(it model.GatewayItem) string { return it.Namespace },
		func(it model.GatewayItem, q string) bool {
			return containsAnyFold(q, it.Name, it.Namespace, it.GatewayClassName) || slicesContainsFold(it.Addresses, q)
		})
}

// GetGateway 获取单个 Gateway 详情与 YAML。
func (s *ClusterService) GetGateway(ctx context.Context, clusterID, namespace, name string) (model.GatewayDetail, error) {
	return getGatewayResource(ctx, s, clusterID, namespace, "Gateway", pickGWVer,
		func(d dynamic.Interface, v string) (kubeclient.GatewayDetail, error) {
			return kubeclient.GetGateway(ctx, d, v, namespace, name)
		}, toModelGatewayDetail)
}

// ApplyGatewayYAML 更新命名空间级 Gateway YAML。
func (s *ClusterService) ApplyGatewayYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.GatewayDetail, error) {
	return applyGatewayResource(ctx, s, clusterID, namespace, name, "gateways", "Gateway", pickGWVer,
		func(d dynamic.Interface, v string) (kubeclient.GatewayDetail, string, error) {
			res, err := kubeclient.ApplyGatewayYAML(ctx, d, v, namespace, name, in.YAML)
			return res, res.APIVersion, err
		}, toModelGatewayDetail)
}

// DeleteGateway 删除指定 Gateway。
func (s *ClusterService) DeleteGateway(ctx context.Context, clusterID, namespace, name string) error {
	return deleteGatewayResource(ctx, s, clusterID, namespace, name, "gateways", "Gateway", pickGWVer,
		func(d dynamic.Interface, v string) error { return kubeclient.DeleteGateway(ctx, d, v, namespace, name) })
}

// ListHTTPRoutes 查询命名空间（或 _all）下的 HTTPRoute 列表。
func (s *ClusterService) ListHTTPRoutes(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.HTTPRouteItem], error) {
	return listGatewayResource(ctx, s, clusterID, namespace, query, pickHRVer,
		func(d dynamic.Interface, v string) ([]kubeclient.HTTPRouteSummary, error) {
			return kubeclient.ListHTTPRoutes(ctx, d, v, namespace)
		},
		toModelHTTPRouteItem, func(it model.HTTPRouteItem) string { return it.Namespace },
		func(it model.HTTPRouteItem, q string) bool {
			return containsAnyFold(q, it.Name, it.Namespace) || slicesContainsFold(it.Hostnames, q) || httpRouteMatchesSearch(it, q)
		})
}

// GetHTTPRoute 获取单个 HTTPRoute 详情与 YAML。
func (s *ClusterService) GetHTTPRoute(ctx context.Context, clusterID, namespace, name string) (model.HTTPRouteDetail, error) {
	return getGatewayResource(ctx, s, clusterID, namespace, "HTTPRoute", pickHRVer,
		func(d dynamic.Interface, v string) (kubeclient.HTTPRouteDetail, error) {
			return kubeclient.GetHTTPRoute(ctx, d, v, namespace, name)
		}, toModelHTTPRouteDetail)
}

// ApplyHTTPRouteYAML 更新命名空间级 HTTPRoute YAML。
func (s *ClusterService) ApplyHTTPRouteYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.HTTPRouteDetail, error) {
	return applyGatewayResource(ctx, s, clusterID, namespace, name, "httproutes", "HTTPRoute", pickHRVer,
		func(d dynamic.Interface, v string) (kubeclient.HTTPRouteDetail, string, error) {
			res, err := kubeclient.ApplyHTTPRouteYAML(ctx, d, v, namespace, name, in.YAML)
			return res, res.APIVersion, err
		}, toModelHTTPRouteDetail)
}

// DeleteHTTPRoute 删除指定 HTTPRoute。
func (s *ClusterService) DeleteHTTPRoute(ctx context.Context, clusterID, namespace, name string) error {
	return deleteGatewayResource(ctx, s, clusterID, namespace, name, "httproutes", "HTTPRoute", pickHRVer,
		func(d dynamic.Interface, v string) error {
			return kubeclient.DeleteHTTPRoute(ctx, d, v, namespace, name)
		})
}

func httpRouteMatchesSearch(item model.HTTPRouteItem, search string) bool {
	for _, p := range item.ParentRefs {
		if strings.Contains(strings.ToLower(p.Name), search) {
			return true
		}
	}
	for _, r := range item.Rules {
		if slicesContainsFold(r.Matches, search) {
			return true
		}
		for _, b := range r.Backends {
			if strings.Contains(strings.ToLower(b.Name), search) {
				return true
			}
		}
	}
	return false
}

func toModelGatewayClassItem(in kubeclient.GatewayClassSummary) model.GatewayClassItem {
	m := model.GatewayClassItem(in)
	m.Labels = nonNilMap(m.Labels)
	return m
}

func toModelGatewayClassDetail(in kubeclient.GatewayClassDetail) model.GatewayClassDetail {
	return model.GatewayClassDetail{GatewayClassItem: toModelGatewayClassItem(in.GatewayClassSummary), Annotations: nonNilMap(in.Annotations), YAML: in.YAML}
}

func toModelGatewayItem(in kubeclient.GatewaySummary) model.GatewayItem {
	return model.GatewayItem{
		Name: in.Name, Namespace: in.Namespace, APIVersion: in.APIVersion, GatewayClassName: in.GatewayClassName,
		Listeners: mapSlice(in.Listeners, func(l kubeclient.GatewayListenerInfo) model.GatewayListenerInfo { return model.GatewayListenerInfo(l) }),
		Addresses: nonNilSlice(in.Addresses), Programmed: in.Programmed, Accepted: in.Accepted,
		AttachedRoutes: in.AttachedRoutes, StatusReason: in.StatusReason, StatusMessage: in.StatusMessage, Labels: nonNilMap(in.Labels), CreatedAt: in.CreatedAt,
	}
}

func toModelGatewayDetail(in kubeclient.GatewayDetail) model.GatewayDetail {
	return model.GatewayDetail{GatewayItem: toModelGatewayItem(in.GatewaySummary), Annotations: nonNilMap(in.Annotations), YAML: in.YAML}
}

func toModelHTTPRouteItem(in kubeclient.HTTPRouteSummary) model.HTTPRouteItem {
	return model.HTTPRouteItem{
		Name: in.Name, Namespace: in.Namespace, APIVersion: in.APIVersion, Hostnames: nonNilSlice(in.Hostnames),
		ParentRefs: mapSlice(in.ParentRefs, func(p kubeclient.GatewayParentRefInfo) model.GatewayParentRefInfo {
			return model.GatewayParentRefInfo(p)
		}),
		Rules: mapSlice(in.Rules, func(r kubeclient.HTTPRouteRuleInfo) model.HTTPRouteRuleInfo {
			return model.HTTPRouteRuleInfo{
				Matches: nonNilSlice(r.Matches),
				Backends: mapSlice(r.Backends, func(b kubeclient.HTTPRouteBackendInfo) model.HTTPRouteBackendInfo {
					return model.HTTPRouteBackendInfo(b)
				}),
			}
		}),
		Accepted: in.Accepted, ResolvedRefs: in.ResolvedRefs, Labels: nonNilMap(in.Labels), CreatedAt: in.CreatedAt,
	}
}

func toModelHTTPRouteDetail(in kubeclient.HTTPRouteDetail) model.HTTPRouteDetail {
	return model.HTTPRouteDetail{HTTPRouteItem: toModelHTTPRouteItem(in.HTTPRouteSummary), Annotations: nonNilMap(in.Annotations), YAML: in.YAML}
}
