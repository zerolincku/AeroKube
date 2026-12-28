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

// InvalidateCRDCache 清除指定集群的 CRD 列表缓存（在新增/更新/删除 CRD 后调用）。
func (s *ClusterService) InvalidateCRDCache(clusterID string) {
	if s == nil {
		return
	}
	s.crdCacheMu.Lock()
	delete(s.crdCache, clusterID)
	s.crdCacheMu.Unlock()
}

func (s *ClusterService) resolveCRDForAccess(ctx context.Context, clusterID, crdName, namespace string, write bool) (string, dynamic.Interface, kubeclient.CRDSummary, UserDataScope, error) {
	code, dyn, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return "", nil, kubeclient.CRDSummary{}, UserDataScope{}, err
	}
	crdDetail, err := kubeclient.GetCRD(ctx, dyn, crdName)
	if err != nil {
		return "", nil, kubeclient.CRDSummary{}, UserDataScope{}, mapResourceErr(err)
	}
	crd := crdDetail.CRDSummary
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
		filtered = append(filtered, ToModelCRDItem(c))
	}
	return paginateSortedItems(filtered, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder), nil
}

// GetCRD 获取指定 CRD 的完整详情（含 OpenAPIV3Schema、additionalPrinterColumns 与原生 YAML）。
func (s *ClusterService) GetCRD(ctx context.Context, clusterID, crdName string) (model.CRDDetail, error) {
	if _, err := s.requireClusterRead(ctx, clusterID); err != nil {
		return model.CRDDetail{}, err
	}
	_, dyn, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return model.CRDDetail{}, err
	}
	detail, err := kubeclient.GetCRD(ctx, dyn, crdName)
	if err != nil {
		return model.CRDDetail{}, mapResourceErr(err)
	}
	return model.CRDDetail{
		CRDItem:         ToModelCRDItem(detail.CRDSummary),
		OpenAPIV3Schema: detail.OpenAPIV3Schema,
		Annotations:     nonNilMap(detail.Annotations),
		YAML:            detail.YAML,
	}, nil
}

// DeleteCRD 删除指定名称的 CustomResourceDefinition 并失效 CRD 缓存。
func (s *ClusterService) DeleteCRD(ctx context.Context, clusterID, crdName string) error {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return err
	}
	code, dyn, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return err
	}
	if err := kubeclient.DeleteCRD(ctx, dyn, crdName); err != nil {
		return mapResourceErr(err)
	}
	s.InvalidateCRDCache(clusterID)
	s.recordCRDAudit(ctx, "crds.delete", code, crdName, "CustomResourceDefinition", "", crdName)
	return nil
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
			filtered = append(filtered, ToModelCustomObjectItem(o))
		}
	}
	return paginateSortedItems(filtered, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder), nil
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

// ApplyCustomObjectYAML 在线更新指定 CR 实例的 YAML（支持 Dry-Run 预检），非 Dry-Run 时写入审计日志。
func (s *ClusterService) ApplyCustomObjectYAML(ctx context.Context, clusterID, crdName, version, namespace, objectName string, input model.ResourceYAMLInput) (model.CustomObjectDetail, error) {
	code, dyn, crd, _, err := s.resolveCRDForAccess(ctx, clusterID, crdName, namespace, true)
	if err != nil {
		return model.CustomObjectDetail{}, err
	}
	detail, err := kubeclient.ApplyCustomObjectYAML(ctx, dyn, crd, version, namespace, objectName, input.YAML, input.DryRun)
	if err != nil {
		return model.CustomObjectDetail{}, mapResourceErr(err)
	}
	if !input.DryRun {
		s.recordCRDAudit(ctx, "crds.object.apply", code, crdName, crd.Kind, detail.Namespace, objectName)
	}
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

// ToModelCRDItem 将 kubeclient.CRDSummary 转换为模型层 CRDItem。
func ToModelCRDItem(c kubeclient.CRDSummary) model.CRDItem {
	return model.CRDItem{
		Name:             c.Name,
		Group:            c.Group,
		Kind:             c.Kind,
		Plural:           c.Plural,
		Scope:            c.Scope,
		PreferredVersion: c.PreferredVersion,
		Versions:         nonNilSlice(c.Versions),
		ShortNames:       nonNilSlice(c.ShortNames),
		Categories:       nonNilSlice(c.Categories),
		Established:      c.Established,
		AdditionalPrinterColumns: mapSlice(c.AdditionalPrinterColumns, func(col kubeclient.CRDPrinterColumn) model.CRDPrinterColumn {
			return model.CRDPrinterColumn(col)
		}),
		CreatedAt: c.CreatedAt,
	}
}

// ToModelCustomObjectItem 将 kubeclient.CustomObjectSummary 转换为模型层 CustomObjectItem。
func ToModelCustomObjectItem(o kubeclient.CustomObjectSummary) model.CustomObjectItem {
	return model.CustomObjectItem{
		Name:           o.Name,
		Namespace:      o.Namespace,
		APIVersion:     o.APIVersion,
		Kind:           o.Kind,
		Status:         o.Status,
		PrinterColumns: o.PrinterColumns,
		Labels:         nonNilMap(o.Labels),
		CreatedAt:      o.CreatedAt,
	}
}

func toModelCustomObjectDetail(d kubeclient.CustomObjectDetail) model.CustomObjectDetail {
	return model.CustomObjectDetail{
		CustomObjectItem: ToModelCustomObjectItem(d.CustomObjectSummary),
		Conditions:       toModelConditions(d.Conditions),
		Annotations:      nonNilMap(d.Annotations),
		YAML:             d.YAML,
	}
}

// ---- Gateway API ----

var (
	pickGCVer   = func(c kubeclient.GatewayAPICapabilities) string { return c.GatewayClassVersion }
	pickGWVer   = func(c kubeclient.GatewayAPICapabilities) string { return c.GatewayVersion }
	pickHRVer   = func(c kubeclient.GatewayAPICapabilities) string { return c.HTTPRouteVersion }
	pickGRPCVer = func(c kubeclient.GatewayAPICapabilities) string { return c.GRPCRouteVersion }
	pickTCPVer  = func(c kubeclient.GatewayAPICapabilities) string { return c.TCPRouteVersion }
	pickTLSVer  = func(c kubeclient.GatewayAPICapabilities) string { return c.TLSRouteVersion }
	pickRGVer   = func(c kubeclient.GatewayAPICapabilities) string { return c.ReferenceGrantVersion }
	pickBTLSVer = func(c kubeclient.GatewayAPICapabilities) string { return c.BackendTLSPolicyVersion }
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
	return paginateSortedItems(filtered, q.Page, q.PageSize, 20, q.SortBy, q.SortOrder), nil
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
	ctx context.Context, s *ClusterService, clusterID, namespace, name, plural, kindName string, dryRun bool,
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
	if !dryRun {
		s.auditResource(ctx, "resources.yaml.update", code, namespace, plural, kindName, name, map[string]any{"api_version": apiVer})
	}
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
	caps := kubeclient.DetectGatewayAPICapabilities(crds)
	return model.GatewayAPICapabilities{
		Installed:               caps.Installed,
		GatewayClassVersion:     caps.GatewayClassVersion,
		GatewayVersion:          caps.GatewayVersion,
		HTTPRouteVersion:        caps.HTTPRouteVersion,
		GRPCRouteVersion:        caps.GRPCRouteVersion,
		TCPRouteVersion:         caps.TCPRouteVersion,
		TLSRouteVersion:         caps.TLSRouteVersion,
		ReferenceGrantVersion:   caps.ReferenceGrantVersion,
		BackendTLSPolicyVersion: caps.BackendTLSPolicyVersion,
	}, nil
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
	return applyGatewayResource(ctx, s, clusterID, "", name, "gatewayclasses", "GatewayClass", in.DryRun, pickGCVer,
		func(d dynamic.Interface, v string) (kubeclient.GatewayClassDetail, string, error) {
			res, err := kubeclient.ApplyGatewayClassYAML(ctx, d, v, name, in.YAML, in.DryRun)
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
	return applyGatewayResource(ctx, s, clusterID, namespace, name, "gateways", "Gateway", in.DryRun, pickGWVer,
		func(d dynamic.Interface, v string) (kubeclient.GatewayDetail, string, error) {
			res, err := kubeclient.ApplyGatewayYAML(ctx, d, v, namespace, name, in.YAML, in.DryRun)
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

// GetHTTPRouteTopology 构建单条 HTTPRoute 的全链路流量拓扑图。
func (s *ClusterService) GetHTTPRouteTopology(ctx context.Context, clusterID, namespace, name string) (model.WorkloadTopology, error) {
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	caps := kubeclient.DetectGatewayAPICapabilities(crds)
	if caps.HTTPRouteVersion == "" {
		return model.WorkloadTopology{}, response.NotFound("当前集群未安装 HTTPRoute CRD")
	}
	_, handle, restCfg, err := s.activeClusterRestConfig(ctx, clusterID)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	dyn, err := handle.DynamicClient(restCfg)
	if err != nil {
		return model.WorkloadTopology{}, response.Internal("初始化 Kubernetes Dynamic 客户端失败", err)
	}
	topo, err := kubeclient.GetHTTPRouteTopologyWithCache(ctx, handle.Client(), handle.Cache(), dyn, caps, namespace, name)
	if err != nil {
		return model.WorkloadTopology{}, mapResourceErr(err)
	}
	return filterTopologyByScope(toModelTopology(topo), clusterID, scope), nil
}

// GetGatewayAPITopology 构建集群或命名空间级别的 Gateway API 流量拓扑图。
func (s *ClusterService) GetGatewayAPITopology(ctx context.Context, clusterID, namespace string) (model.WorkloadTopology, error) {
	scope, err := s.requireScopeRead(ctx, clusterID, namespace)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	caps := kubeclient.DetectGatewayAPICapabilities(crds)
	if !caps.Installed {
		return model.WorkloadTopology{Nodes: []model.TopologyNode{}, Edges: []model.TopologyEdge{}}, nil
	}
	_, handle, restCfg, err := s.activeClusterRestConfig(ctx, clusterID)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	dyn, err := handle.DynamicClient(restCfg)
	if err != nil {
		return model.WorkloadTopology{}, response.Internal("初始化 Kubernetes Dynamic 客户端失败", err)
	}
	topo, err := kubeclient.GetGatewayAPITopologyWithCache(ctx, handle.Client(), handle.Cache(), dyn, caps, namespace)
	if err != nil {
		return model.WorkloadTopology{}, mapResourceErr(err)
	}
	return filterTopologyByScope(toModelTopology(topo), clusterID, scope), nil
}

// ApplyHTTPRouteYAML 更新命名空间级 HTTPRoute YAML。
func (s *ClusterService) ApplyHTTPRouteYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.HTTPRouteDetail, error) {
	return applyGatewayResource(ctx, s, clusterID, namespace, name, "httproutes", "HTTPRoute", in.DryRun, pickHRVer,
		func(d dynamic.Interface, v string) (kubeclient.HTTPRouteDetail, string, error) {
			res, err := kubeclient.ApplyHTTPRouteYAML(ctx, d, v, namespace, name, in.YAML, in.DryRun)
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

// ListGRPCRoutes 查询命名空间（或 _all）下的 GRPCRoute 列表。
func (s *ClusterService) ListGRPCRoutes(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.GRPCRouteItem], error) {
	return listGatewayResource(ctx, s, clusterID, namespace, query, pickGRPCVer,
		func(d dynamic.Interface, v string) ([]kubeclient.GRPCRouteSummary, error) {
			return kubeclient.ListGRPCRoutes(ctx, d, v, namespace)
		},
		toModelGRPCRouteItem, func(it model.GRPCRouteItem) string { return it.Namespace },
		func(it model.GRPCRouteItem, q string) bool {
			return containsAnyFold(q, it.Name, it.Namespace) || slicesContainsFold(it.Hostnames, q)
		})
}

// GetGRPCRoute 获取单个 GRPCRoute 详情与 YAML。
func (s *ClusterService) GetGRPCRoute(ctx context.Context, clusterID, namespace, name string) (model.GRPCRouteDetail, error) {
	return getGatewayResource(ctx, s, clusterID, namespace, "GRPCRoute", pickGRPCVer,
		func(d dynamic.Interface, v string) (kubeclient.GRPCRouteDetail, error) {
			return kubeclient.GetGRPCRoute(ctx, d, v, namespace, name)
		}, toModelGRPCRouteDetail)
}

// ApplyGRPCRouteYAML 更新命名空间级 GRPCRoute YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyGRPCRouteYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.GRPCRouteDetail, error) {
	return applyGatewayResource(ctx, s, clusterID, namespace, name, "grpcroutes", "GRPCRoute", in.DryRun, pickGRPCVer,
		func(d dynamic.Interface, v string) (kubeclient.GRPCRouteDetail, string, error) {
			res, err := kubeclient.ApplyGRPCRouteYAML(ctx, d, v, namespace, name, in.YAML, in.DryRun)
			return res, res.APIVersion, err
		}, toModelGRPCRouteDetail)
}

// DeleteGRPCRoute 删除指定 GRPCRoute。
func (s *ClusterService) DeleteGRPCRoute(ctx context.Context, clusterID, namespace, name string) error {
	return deleteGatewayResource(ctx, s, clusterID, namespace, name, "grpcroutes", "GRPCRoute", pickGRPCVer,
		func(d dynamic.Interface, v string) error { return kubeclient.DeleteGRPCRoute(ctx, d, v, namespace, name) })
}

// ListTCPRoutes 查询命名空间（或 _all）下的 TCPRoute 列表。
func (s *ClusterService) ListTCPRoutes(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.TCPRouteItem], error) {
	return listGatewayResource(ctx, s, clusterID, namespace, query, pickTCPVer,
		func(d dynamic.Interface, v string) ([]kubeclient.TCPRouteSummary, error) {
			return kubeclient.ListTCPRoutes(ctx, d, v, namespace)
		},
		toModelTCPRouteItem, func(it model.TCPRouteItem) string { return it.Namespace },
		func(it model.TCPRouteItem, q string) bool {
			return containsAnyFold(q, it.Name, it.Namespace)
		})
}

// GetTCPRoute 获取单个 TCPRoute 详情与 YAML。
func (s *ClusterService) GetTCPRoute(ctx context.Context, clusterID, namespace, name string) (model.TCPRouteDetail, error) {
	return getGatewayResource(ctx, s, clusterID, namespace, "TCPRoute", pickTCPVer,
		func(d dynamic.Interface, v string) (kubeclient.TCPRouteDetail, error) {
			return kubeclient.GetTCPRoute(ctx, d, v, namespace, name)
		}, toModelTCPRouteDetail)
}

// ApplyTCPRouteYAML 更新命名空间级 TCPRoute YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyTCPRouteYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.TCPRouteDetail, error) {
	return applyGatewayResource(ctx, s, clusterID, namespace, name, "tcproutes", "TCPRoute", in.DryRun, pickTCPVer,
		func(d dynamic.Interface, v string) (kubeclient.TCPRouteDetail, string, error) {
			res, err := kubeclient.ApplyTCPRouteYAML(ctx, d, v, namespace, name, in.YAML, in.DryRun)
			return res, res.APIVersion, err
		}, toModelTCPRouteDetail)
}

// DeleteTCPRoute 删除指定 TCPRoute。
func (s *ClusterService) DeleteTCPRoute(ctx context.Context, clusterID, namespace, name string) error {
	return deleteGatewayResource(ctx, s, clusterID, namespace, name, "tcproutes", "TCPRoute", pickTCPVer,
		func(d dynamic.Interface, v string) error { return kubeclient.DeleteTCPRoute(ctx, d, v, namespace, name) })
}

// ListTLSRoutes 查询命名空间（或 _all）下的 TLSRoute 列表。
func (s *ClusterService) ListTLSRoutes(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.TLSRouteItem], error) {
	return listGatewayResource(ctx, s, clusterID, namespace, query, pickTLSVer,
		func(d dynamic.Interface, v string) ([]kubeclient.TLSRouteSummary, error) {
			return kubeclient.ListTLSRoutes(ctx, d, v, namespace)
		},
		toModelTLSRouteItem, func(it model.TLSRouteItem) string { return it.Namespace },
		func(it model.TLSRouteItem, q string) bool {
			return containsAnyFold(q, it.Name, it.Namespace) || slicesContainsFold(it.Hostnames, q)
		})
}

// GetTLSRoute 获取单个 TLSRoute 详情与 YAML。
func (s *ClusterService) GetTLSRoute(ctx context.Context, clusterID, namespace, name string) (model.TLSRouteDetail, error) {
	return getGatewayResource(ctx, s, clusterID, namespace, "TLSRoute", pickTLSVer,
		func(d dynamic.Interface, v string) (kubeclient.TLSRouteDetail, error) {
			return kubeclient.GetTLSRoute(ctx, d, v, namespace, name)
		}, toModelTLSRouteDetail)
}

// ApplyTLSRouteYAML 更新命名空间级 TLSRoute YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyTLSRouteYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.TLSRouteDetail, error) {
	return applyGatewayResource(ctx, s, clusterID, namespace, name, "tlsroutes", "TLSRoute", in.DryRun, pickTLSVer,
		func(d dynamic.Interface, v string) (kubeclient.TLSRouteDetail, string, error) {
			res, err := kubeclient.ApplyTLSRouteYAML(ctx, d, v, namespace, name, in.YAML, in.DryRun)
			return res, res.APIVersion, err
		}, toModelTLSRouteDetail)
}

// DeleteTLSRoute 删除指定 TLSRoute。
func (s *ClusterService) DeleteTLSRoute(ctx context.Context, clusterID, namespace, name string) error {
	return deleteGatewayResource(ctx, s, clusterID, namespace, name, "tlsroutes", "TLSRoute", pickTLSVer,
		func(d dynamic.Interface, v string) error { return kubeclient.DeleteTLSRoute(ctx, d, v, namespace, name) })
}

// ListReferenceGrants 查询命名空间（或 _all）下的 ReferenceGrant 列表。
func (s *ClusterService) ListReferenceGrants(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ReferenceGrantItem], error) {
	return listGatewayResource(ctx, s, clusterID, namespace, query, pickRGVer,
		func(d dynamic.Interface, v string) ([]kubeclient.ReferenceGrantSummary, error) {
			return kubeclient.ListReferenceGrants(ctx, d, v, namespace)
		},
		toModelReferenceGrantItem, func(it model.ReferenceGrantItem) string { return it.Namespace },
		func(it model.ReferenceGrantItem, q string) bool {
			return containsAnyFold(q, it.Name, it.Namespace)
		})
}

// GetReferenceGrant 获取单个 ReferenceGrant 详情与 YAML。
func (s *ClusterService) GetReferenceGrant(ctx context.Context, clusterID, namespace, name string) (model.ReferenceGrantDetail, error) {
	return getGatewayResource(ctx, s, clusterID, namespace, "ReferenceGrant", pickRGVer,
		func(d dynamic.Interface, v string) (kubeclient.ReferenceGrantDetail, error) {
			return kubeclient.GetReferenceGrant(ctx, d, v, namespace, name)
		}, toModelReferenceGrantDetail)
}

// ApplyReferenceGrantYAML 更新命名空间级 ReferenceGrant YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyReferenceGrantYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.ReferenceGrantDetail, error) {
	return applyGatewayResource(ctx, s, clusterID, namespace, name, "referencegrants", "ReferenceGrant", in.DryRun, pickRGVer,
		func(d dynamic.Interface, v string) (kubeclient.ReferenceGrantDetail, string, error) {
			res, err := kubeclient.ApplyReferenceGrantYAML(ctx, d, v, namespace, name, in.YAML, in.DryRun)
			return res, res.APIVersion, err
		}, toModelReferenceGrantDetail)
}

// DeleteReferenceGrant 删除指定 ReferenceGrant。
func (s *ClusterService) DeleteReferenceGrant(ctx context.Context, clusterID, namespace, name string) error {
	return deleteGatewayResource(ctx, s, clusterID, namespace, name, "referencegrants", "ReferenceGrant", pickRGVer,
		func(d dynamic.Interface, v string) error { return kubeclient.DeleteReferenceGrant(ctx, d, v, namespace, name) })
}

// ListBackendTLSPolicies 查询命名空间（或 _all）下的 BackendTLSPolicy 列表。
func (s *ClusterService) ListBackendTLSPolicies(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.BackendTLSPolicyItem], error) {
	return listGatewayResource(ctx, s, clusterID, namespace, query, pickBTLSVer,
		func(d dynamic.Interface, v string) ([]kubeclient.BackendTLSPolicySummary, error) {
			return kubeclient.ListBackendTLSPolicies(ctx, d, v, namespace)
		},
		toModelBackendTLSPolicyItem, func(it model.BackendTLSPolicyItem) string { return it.Namespace },
		func(it model.BackendTLSPolicyItem, q string) bool {
			return containsAnyFold(q, it.Name, it.Namespace, it.Hostname) || slicesContainsFold(it.TargetRefs, q)
		})
}

// GetBackendTLSPolicy 获取单个 BackendTLSPolicy 详情与 YAML。
func (s *ClusterService) GetBackendTLSPolicy(ctx context.Context, clusterID, namespace, name string) (model.BackendTLSPolicyDetail, error) {
	return getGatewayResource(ctx, s, clusterID, namespace, "BackendTLSPolicy", pickBTLSVer,
		func(d dynamic.Interface, v string) (kubeclient.BackendTLSPolicyDetail, error) {
			return kubeclient.GetBackendTLSPolicy(ctx, d, v, namespace, name)
		}, toModelBackendTLSPolicyDetail)
}

// ApplyBackendTLSPolicyYAML 更新命名空间级 BackendTLSPolicy YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyBackendTLSPolicyYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.BackendTLSPolicyDetail, error) {
	return applyGatewayResource(ctx, s, clusterID, namespace, name, "backendtlspolicies", "BackendTLSPolicy", in.DryRun, pickBTLSVer,
		func(d dynamic.Interface, v string) (kubeclient.BackendTLSPolicyDetail, string, error) {
			res, err := kubeclient.ApplyBackendTLSPolicyYAML(ctx, d, v, namespace, name, in.YAML, in.DryRun)
			return res, res.APIVersion, err
		}, toModelBackendTLSPolicyDetail)
}

// DeleteBackendTLSPolicy 删除指定 BackendTLSPolicy。
func (s *ClusterService) DeleteBackendTLSPolicy(ctx context.Context, clusterID, namespace, name string) error {
	return deleteGatewayResource(ctx, s, clusterID, namespace, name, "backendtlspolicies", "BackendTLSPolicy", pickBTLSVer,
		func(d dynamic.Interface, v string) error {
			return kubeclient.DeleteBackendTLSPolicy(ctx, d, v, namespace, name)
		})
}

// ToModelGatewayParentRefInfo 将 kubeclient.GatewayParentRefInfo 转换为模型层 GatewayParentRefInfo。
func ToModelGatewayParentRefInfo(p kubeclient.GatewayParentRefInfo) model.GatewayParentRefInfo {
	return model.GatewayParentRefInfo{
		Name:          p.Name,
		Namespace:     p.Namespace,
		SectionName:   p.SectionName,
		Accepted:      p.Accepted,
		ResolvedRefs:  p.ResolvedRefs,
		StatusReason:  p.StatusReason,
		StatusMessage: p.StatusMessage,
	}
}

func toModelHTTPRouteItem(in kubeclient.HTTPRouteSummary) model.HTTPRouteItem {
	return model.HTTPRouteItem{
		Name: in.Name, Namespace: in.Namespace, APIVersion: in.APIVersion, Hostnames: nonNilSlice(in.Hostnames),
		ParentRefs: mapSlice(in.ParentRefs, ToModelGatewayParentRefInfo),
		Rules: mapSlice(in.Rules, func(r kubeclient.HTTPRouteRuleInfo) model.HTTPRouteRuleInfo {
			return model.HTTPRouteRuleInfo{
				Matches: nonNilSlice(r.Matches),
				MatchItems: mapSlice(r.MatchItems, func(m kubeclient.HTTPRouteMatchInfo) model.HTTPRouteMatchInfo {
					return model.HTTPRouteMatchInfo{
						PathType:    m.PathType,
						Path:        m.Path,
						Method:      m.Method,
						Headers:     nonNilSlice(m.Headers),
						QueryParams: nonNilSlice(m.QueryParams),
					}
				}),
				Headers:     nonNilSlice(r.Headers),
				QueryParams: nonNilSlice(r.QueryParams),
				Filters:     nonNilSlice(r.Filters),
				FilterItems: mapSlice(r.FilterItems, func(f kubeclient.HTTPRouteFilterInfo) model.HTTPRouteFilterInfo {
					return model.HTTPRouteFilterInfo(f)
				}),
				Timeouts: r.Timeouts,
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

func toModelGRPCRouteItem(in kubeclient.GRPCRouteSummary) model.GRPCRouteItem {
	return model.GRPCRouteItem{
		Name: in.Name, Namespace: in.Namespace, APIVersion: in.APIVersion, Hostnames: nonNilSlice(in.Hostnames),
		ParentRefs: mapSlice(in.ParentRefs, ToModelGatewayParentRefInfo),
		Rules: mapSlice(in.Rules, func(r kubeclient.GRPCRouteRuleInfo) model.GRPCRouteRuleInfo {
			return model.GRPCRouteRuleInfo{
				Matches: nonNilSlice(r.Matches),
				Headers: nonNilSlice(r.Headers),
				Filters: nonNilSlice(r.Filters),
				Backends: mapSlice(r.Backends, func(b kubeclient.HTTPRouteBackendInfo) model.HTTPRouteBackendInfo {
					return model.HTTPRouteBackendInfo(b)
				}),
			}
		}),
		Accepted: in.Accepted, ResolvedRefs: in.ResolvedRefs, Labels: nonNilMap(in.Labels), CreatedAt: in.CreatedAt,
	}
}

func toModelGRPCRouteDetail(in kubeclient.GRPCRouteDetail) model.GRPCRouteDetail {
	return model.GRPCRouteDetail{GRPCRouteItem: toModelGRPCRouteItem(in.GRPCRouteSummary), Annotations: nonNilMap(in.Annotations), YAML: in.YAML}
}

func toModelTCPRouteItem(in kubeclient.TCPRouteSummary) model.TCPRouteItem {
	return model.TCPRouteItem{
		Name: in.Name, Namespace: in.Namespace, APIVersion: in.APIVersion,
		ParentRefs: mapSlice(in.ParentRefs, ToModelGatewayParentRefInfo),
		Backends: mapSlice(in.Backends, func(b kubeclient.HTTPRouteBackendInfo) model.HTTPRouteBackendInfo {
			return model.HTTPRouteBackendInfo(b)
		}),
		Accepted: in.Accepted, ResolvedRefs: in.ResolvedRefs, Labels: nonNilMap(in.Labels), CreatedAt: in.CreatedAt,
	}
}

func toModelTCPRouteDetail(in kubeclient.TCPRouteDetail) model.TCPRouteDetail {
	return model.TCPRouteDetail{TCPRouteItem: toModelTCPRouteItem(in.TCPRouteSummary), Annotations: nonNilMap(in.Annotations), YAML: in.YAML}
}

func toModelTLSRouteItem(in kubeclient.TLSRouteSummary) model.TLSRouteItem {
	return model.TLSRouteItem{
		Name: in.Name, Namespace: in.Namespace, APIVersion: in.APIVersion, Hostnames: nonNilSlice(in.Hostnames),
		ParentRefs: mapSlice(in.ParentRefs, ToModelGatewayParentRefInfo),
		Backends: mapSlice(in.Backends, func(b kubeclient.HTTPRouteBackendInfo) model.HTTPRouteBackendInfo {
			return model.HTTPRouteBackendInfo(b)
		}),
		Accepted: in.Accepted, ResolvedRefs: in.ResolvedRefs, Labels: nonNilMap(in.Labels), CreatedAt: in.CreatedAt,
	}
}

func toModelTLSRouteDetail(in kubeclient.TLSRouteDetail) model.TLSRouteDetail {
	return model.TLSRouteDetail{TLSRouteItem: toModelTLSRouteItem(in.TLSRouteSummary), Annotations: nonNilMap(in.Annotations), YAML: in.YAML}
}

func toModelReferenceGrantItem(in kubeclient.ReferenceGrantSummary) model.ReferenceGrantItem {
	return model.ReferenceGrantItem{
		Name: in.Name, Namespace: in.Namespace, APIVersion: in.APIVersion,
		From: mapSlice(in.From, func(f kubeclient.ReferenceGrantFrom) model.ReferenceGrantFrom { return model.ReferenceGrantFrom(f) }),
		To:   mapSlice(in.To, func(t kubeclient.ReferenceGrantTo) model.ReferenceGrantTo { return model.ReferenceGrantTo(t) }),
		Labels: nonNilMap(in.Labels), CreatedAt: in.CreatedAt,
	}
}

func toModelReferenceGrantDetail(in kubeclient.ReferenceGrantDetail) model.ReferenceGrantDetail {
	return model.ReferenceGrantDetail{ReferenceGrantItem: toModelReferenceGrantItem(in.ReferenceGrantSummary), Annotations: nonNilMap(in.Annotations), YAML: in.YAML}
}

func toModelBackendTLSPolicyItem(in kubeclient.BackendTLSPolicySummary) model.BackendTLSPolicyItem {
	return model.BackendTLSPolicyItem{
		Name: in.Name, Namespace: in.Namespace, APIVersion: in.APIVersion,
		TargetRefs: nonNilSlice(in.TargetRefs), Hostname: in.Hostname, WellKnownCACert: in.WellKnownCACert,
		Accepted: in.Accepted, ResolvedRefs: in.ResolvedRefs, StatusReason: in.StatusReason, StatusMessage: in.StatusMessage,
		Labels: nonNilMap(in.Labels), CreatedAt: in.CreatedAt,
	}
}

func toModelBackendTLSPolicyDetail(in kubeclient.BackendTLSPolicyDetail) model.BackendTLSPolicyDetail {
	return model.BackendTLSPolicyDetail{
		BackendTLSPolicyItem: toModelBackendTLSPolicyItem(in.BackendTLSPolicySummary),
		CACertRefs:           nonNilSlice(in.CACertRefs),
		Annotations:          nonNilMap(in.Annotations),
		YAML:                 in.YAML,
	}
}
