package service

import (
	"context"
	"fmt"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"
)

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
		Installed:           caps.Installed,
		GatewayClassVersion: caps.GatewayClassVersion,
		GatewayVersion:      caps.GatewayVersion,
		HTTPRouteVersion:    caps.HTTPRouteVersion,
	}, nil
}

// ListGatewayClasses 查询集群级 GatewayClass 列表（未安装 CRD 时优雅返回空分页）。
func (s *ClusterService) ListGatewayClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.GatewayClassItem], error) {
	var page model.RBACPage[model.GatewayClassItem]
	if _, err := s.requireClusterRead(ctx, clusterID); err != nil {
		return page, err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return page, err
	}
	caps := kubeclient.DetectGatewayAPICapabilities(crds)
	if caps.GatewayClassVersion == "" {
		return paginateItems([]model.GatewayClassItem{}, query.Page, query.PageSize, 20), nil
	}
	_, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return page, err
	}
	raw, err := kubeclient.ListGatewayClasses(ctx, dynClient, caps.GatewayClassVersion)
	if err != nil {
		return page, mapResourceErr(err)
	}
	search := strings.ToLower(strings.TrimSpace(query.Search))
	filtered := make([]model.GatewayClassItem, 0, len(raw))
	for i := range raw {
		item := toModelGatewayClassItem(raw[i])
		if search != "" {
			matched := strings.Contains(strings.ToLower(item.Name), search) ||
				strings.Contains(strings.ToLower(item.ControllerName), search) ||
				strings.Contains(strings.ToLower(item.Description), search)
			if !matched {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// GetGatewayClass 查询单个 GatewayClass 详情与 YAML。
func (s *ClusterService) GetGatewayClass(ctx context.Context, clusterID, name string) (model.GatewayClassDetail, error) {
	if _, err := s.requireClusterRead(ctx, clusterID); err != nil {
		return model.GatewayClassDetail{}, err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return model.GatewayClassDetail{}, err
	}
	caps := kubeclient.DetectGatewayAPICapabilities(crds)
	if caps.GatewayClassVersion == "" {
		return model.GatewayClassDetail{}, response.NotFound("当前集群未安装 GatewayClass CRD")
	}
	_, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return model.GatewayClassDetail{}, err
	}
	detail, err := kubeclient.GetGatewayClass(ctx, dynClient, caps.GatewayClassVersion, name)
	if err != nil {
		return model.GatewayClassDetail{}, mapResourceErr(err)
	}
	return toModelGatewayClassDetail(detail), nil
}

// ApplyGatewayClassYAML 更新集群级 GatewayClass YAML。
func (s *ClusterService) ApplyGatewayClassYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.GatewayClassDetail, error) {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return model.GatewayClassDetail{}, err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return model.GatewayClassDetail{}, err
	}
	caps := kubeclient.DetectGatewayAPICapabilities(crds)
	if caps.GatewayClassVersion == "" {
		return model.GatewayClassDetail{}, response.NotFound("当前集群未安装 GatewayClass CRD")
	}
	clusterCode, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return model.GatewayClassDetail{}, err
	}
	detail, err := kubeclient.ApplyGatewayClassYAML(ctx, dynClient, caps.GatewayClassVersion, name, input.YAML)
	if err != nil {
		return model.GatewayClassDetail{}, mapResourceErr(err)
	}
	_ = s.store.RecordAudit(ctx, "resources.yaml.update", fmt.Sprintf("%s/gatewayclasses/%s", clusterCode, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": clusterCode, "kind": "GatewayClass", "name": name, "api_version": detail.APIVersion},
	})
	return toModelGatewayClassDetail(detail), nil
}

// DeleteGatewayClass 删除集群级 GatewayClass。
func (s *ClusterService) DeleteGatewayClass(ctx context.Context, clusterID, name string) error {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return err
	}
	caps := kubeclient.DetectGatewayAPICapabilities(crds)
	if caps.GatewayClassVersion == "" {
		return response.NotFound("当前集群未安装 GatewayClass CRD")
	}
	clusterCode, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return err
	}
	if err := kubeclient.DeleteGatewayClass(ctx, dynClient, caps.GatewayClassVersion, name); err != nil {
		return mapResourceErr(err)
	}
	_ = s.store.RecordAudit(ctx, "resources.delete", fmt.Sprintf("%s/gatewayclasses/%s", clusterCode, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": clusterCode, "kind": "GatewayClass", "name": name},
	})
	return nil
}

// ListGateways 查询命名空间（或 _all）下的 Gateway 列表。
func (s *ClusterService) ListGateways(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.GatewayItem], error) {
	var page model.RBACPage[model.GatewayItem]
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return page, err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return page, err
	}
	caps := kubeclient.DetectGatewayAPICapabilities(crds)
	if caps.GatewayVersion == "" {
		return paginateItems([]model.GatewayItem{}, query.Page, query.PageSize, 20), nil
	}
	_, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return page, err
	}
	raw, err := kubeclient.ListGateways(ctx, dynClient, caps.GatewayVersion, namespace)
	if err != nil {
		return page, mapResourceErr(err)
	}
	search := strings.ToLower(strings.TrimSpace(query.Search))
	filtered := make([]model.GatewayItem, 0, len(raw))
	for i := range raw {
		item := toModelGatewayItem(raw[i])
		if !scope.CanReadNamespace(clusterID, item.Namespace) {
			continue
		}
		if search != "" {
			matched := strings.Contains(strings.ToLower(item.Name), search) ||
				strings.Contains(strings.ToLower(item.Namespace), search) ||
				strings.Contains(strings.ToLower(item.GatewayClassName), search) ||
				slicesContainsFold(item.Addresses, search)
			if !matched {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// GetGateway 获取单个 Gateway 详情与 YAML。
func (s *ClusterService) GetGateway(ctx context.Context, clusterID, namespace, name string) (model.GatewayDetail, error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return model.GatewayDetail{}, err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return model.GatewayDetail{}, err
	}
	caps := kubeclient.DetectGatewayAPICapabilities(crds)
	if caps.GatewayVersion == "" {
		return model.GatewayDetail{}, response.NotFound("当前集群未安装 Gateway CRD")
	}
	_, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return model.GatewayDetail{}, err
	}
	detail, err := kubeclient.GetGateway(ctx, dynClient, caps.GatewayVersion, namespace, name)
	if err != nil {
		return model.GatewayDetail{}, mapResourceErr(err)
	}
	return toModelGatewayDetail(detail), nil
}

// ApplyGatewayYAML 更新命名空间级 Gateway YAML。
func (s *ClusterService) ApplyGatewayYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.GatewayDetail, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.GatewayDetail{}, err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return model.GatewayDetail{}, err
	}
	caps := kubeclient.DetectGatewayAPICapabilities(crds)
	if caps.GatewayVersion == "" {
		return model.GatewayDetail{}, response.NotFound("当前集群未安装 Gateway CRD")
	}
	clusterCode, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return model.GatewayDetail{}, err
	}
	detail, err := kubeclient.ApplyGatewayYAML(ctx, dynClient, caps.GatewayVersion, namespace, name, input.YAML)
	if err != nil {
		return model.GatewayDetail{}, mapResourceErr(err)
	}
	_ = s.store.RecordAudit(ctx, "resources.yaml.update", fmt.Sprintf("%s/%s/gateways/%s", clusterCode, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": clusterCode, "namespace": namespace, "kind": "Gateway", "name": name, "api_version": detail.APIVersion},
	})
	return toModelGatewayDetail(detail), nil
}

// DeleteGateway 删除指定 Gateway。
func (s *ClusterService) DeleteGateway(ctx context.Context, clusterID, namespace, name string) error {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return err
	}
	caps := kubeclient.DetectGatewayAPICapabilities(crds)
	if caps.GatewayVersion == "" {
		return response.NotFound("当前集群未安装 Gateway CRD")
	}
	clusterCode, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return err
	}
	if err := kubeclient.DeleteGateway(ctx, dynClient, caps.GatewayVersion, namespace, name); err != nil {
		return mapResourceErr(err)
	}
	_ = s.store.RecordAudit(ctx, "resources.delete", fmt.Sprintf("%s/%s/gateways/%s", clusterCode, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": clusterCode, "namespace": namespace, "kind": "Gateway", "name": name},
	})
	return nil
}

// ListHTTPRoutes 查询命名空间（或 _all）下的 HTTPRoute 列表。
func (s *ClusterService) ListHTTPRoutes(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.HTTPRouteItem], error) {
	var page model.RBACPage[model.HTTPRouteItem]
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return page, err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return page, err
	}
	caps := kubeclient.DetectGatewayAPICapabilities(crds)
	if caps.HTTPRouteVersion == "" {
		return paginateItems([]model.HTTPRouteItem{}, query.Page, query.PageSize, 20), nil
	}
	_, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return page, err
	}
	raw, err := kubeclient.ListHTTPRoutes(ctx, dynClient, caps.HTTPRouteVersion, namespace)
	if err != nil {
		return page, mapResourceErr(err)
	}
	search := strings.ToLower(strings.TrimSpace(query.Search))
	filtered := make([]model.HTTPRouteItem, 0, len(raw))
	for i := range raw {
		item := toModelHTTPRouteItem(raw[i])
		if !scope.CanReadNamespace(clusterID, item.Namespace) {
			continue
		}
		if search != "" {
			matched := strings.Contains(strings.ToLower(item.Name), search) ||
				strings.Contains(strings.ToLower(item.Namespace), search) ||
				slicesContainsFold(item.Hostnames, search) ||
				httpRouteMatchesSearch(item, search)
			if !matched {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// GetHTTPRoute 获取单个 HTTPRoute 详情与 YAML。
func (s *ClusterService) GetHTTPRoute(ctx context.Context, clusterID, namespace, name string) (model.HTTPRouteDetail, error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return model.HTTPRouteDetail{}, err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return model.HTTPRouteDetail{}, err
	}
	caps := kubeclient.DetectGatewayAPICapabilities(crds)
	if caps.HTTPRouteVersion == "" {
		return model.HTTPRouteDetail{}, response.NotFound("当前集群未安装 HTTPRoute CRD")
	}
	_, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return model.HTTPRouteDetail{}, err
	}
	detail, err := kubeclient.GetHTTPRoute(ctx, dynClient, caps.HTTPRouteVersion, namespace, name)
	if err != nil {
		return model.HTTPRouteDetail{}, mapResourceErr(err)
	}
	return toModelHTTPRouteDetail(detail), nil
}

// ApplyHTTPRouteYAML 更新命名空间级 HTTPRoute YAML。
func (s *ClusterService) ApplyHTTPRouteYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.HTTPRouteDetail, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.HTTPRouteDetail{}, err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return model.HTTPRouteDetail{}, err
	}
	caps := kubeclient.DetectGatewayAPICapabilities(crds)
	if caps.HTTPRouteVersion == "" {
		return model.HTTPRouteDetail{}, response.NotFound("当前集群未安装 HTTPRoute CRD")
	}
	clusterCode, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return model.HTTPRouteDetail{}, err
	}
	detail, err := kubeclient.ApplyHTTPRouteYAML(ctx, dynClient, caps.HTTPRouteVersion, namespace, name, input.YAML)
	if err != nil {
		return model.HTTPRouteDetail{}, mapResourceErr(err)
	}
	_ = s.store.RecordAudit(ctx, "resources.yaml.update", fmt.Sprintf("%s/%s/httproutes/%s", clusterCode, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": clusterCode, "namespace": namespace, "kind": "HTTPRoute", "name": name, "api_version": detail.APIVersion},
	})
	return toModelHTTPRouteDetail(detail), nil
}

// DeleteHTTPRoute 删除指定 HTTPRoute。
func (s *ClusterService) DeleteHTTPRoute(ctx context.Context, clusterID, namespace, name string) error {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return err
	}
	caps := kubeclient.DetectGatewayAPICapabilities(crds)
	if caps.HTTPRouteVersion == "" {
		return response.NotFound("当前集群未安装 HTTPRoute CRD")
	}
	clusterCode, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return err
	}
	if err := kubeclient.DeleteHTTPRoute(ctx, dynClient, caps.HTTPRouteVersion, namespace, name); err != nil {
		return mapResourceErr(err)
	}
	_ = s.store.RecordAudit(ctx, "resources.delete", fmt.Sprintf("%s/%s/httproutes/%s", clusterCode, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": clusterCode, "namespace": namespace, "kind": "HTTPRoute", "name": name},
	})
	return nil
}

func httpRouteMatchesSearch(item model.HTTPRouteItem, search string) bool {
	for _, p := range item.ParentRefs {
		if strings.Contains(strings.ToLower(p.Name), search) {
			return true
		}
	}
	for _, r := range item.Rules {
		for _, m := range r.Matches {
			if strings.Contains(strings.ToLower(m), search) {
				return true
			}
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
	return model.GatewayClassItem{
		Name:           in.Name,
		APIVersion:     in.APIVersion,
		ControllerName: in.ControllerName,
		Description:    in.Description,
		Accepted:       in.Accepted,
		StatusReason:   in.StatusReason,
		StatusMessage:  in.StatusMessage,
		Labels:         nonNilMap(in.Labels),
		CreatedAt:      in.CreatedAt,
	}
}

func toModelGatewayClassDetail(in kubeclient.GatewayClassDetail) model.GatewayClassDetail {
	return model.GatewayClassDetail{
		GatewayClassItem: toModelGatewayClassItem(in.GatewayClassSummary),
		Annotations:      nonNilMap(in.Annotations),
		YAML:             in.YAML,
	}
}

func toModelGatewayItem(in kubeclient.GatewaySummary) model.GatewayItem {
	listeners := make([]model.GatewayListenerInfo, 0, len(in.Listeners))
	for _, l := range in.Listeners {
		listeners = append(listeners, model.GatewayListenerInfo{
			Name:           l.Name,
			Protocol:       l.Protocol,
			Port:           l.Port,
			Hostname:       l.Hostname,
			TLSMode:        l.TLSMode,
			AttachedRoutes: l.AttachedRoutes,
		})
	}
	return model.GatewayItem{
		Name:             in.Name,
		Namespace:        in.Namespace,
		APIVersion:       in.APIVersion,
		GatewayClassName: in.GatewayClassName,
		Listeners:        listeners,
		Addresses:        nonNilSlice(in.Addresses),
		Programmed:       in.Programmed,
		Accepted:         in.Accepted,
		AttachedRoutes:   in.AttachedRoutes,
		StatusReason:     in.StatusReason,
		StatusMessage:    in.StatusMessage,
		Labels:           nonNilMap(in.Labels),
		CreatedAt:        in.CreatedAt,
	}
}

func toModelGatewayDetail(in kubeclient.GatewayDetail) model.GatewayDetail {
	return model.GatewayDetail{
		GatewayItem: toModelGatewayItem(in.GatewaySummary),
		Annotations: nonNilMap(in.Annotations),
		YAML:        in.YAML,
	}
}

func toModelHTTPRouteItem(in kubeclient.HTTPRouteSummary) model.HTTPRouteItem {
	parents := make([]model.GatewayParentRefInfo, 0, len(in.ParentRefs))
	for _, p := range in.ParentRefs {
		parents = append(parents, model.GatewayParentRefInfo{
			Name:         p.Name,
			Namespace:    p.Namespace,
			SectionName:  p.SectionName,
			Accepted:     p.Accepted,
			ResolvedRefs: p.ResolvedRefs,
		})
	}
	rules := make([]model.HTTPRouteRuleInfo, 0, len(in.Rules))
	for _, r := range in.Rules {
		backends := make([]model.HTTPRouteBackendInfo, 0, len(r.Backends))
		for _, b := range r.Backends {
			backends = append(backends, model.HTTPRouteBackendInfo{
				Kind:      b.Kind,
				Name:      b.Name,
				Namespace: b.Namespace,
				Port:      b.Port,
				Weight:    b.Weight,
			})
		}
		rules = append(rules, model.HTTPRouteRuleInfo{
			Matches:  nonNilSlice(r.Matches),
			Backends: backends,
		})
	}
	return model.HTTPRouteItem{
		Name:         in.Name,
		Namespace:    in.Namespace,
		APIVersion:   in.APIVersion,
		Hostnames:    nonNilSlice(in.Hostnames),
		ParentRefs:   parents,
		Rules:        rules,
		Accepted:     in.Accepted,
		ResolvedRefs: in.ResolvedRefs,
		Labels:       nonNilMap(in.Labels),
		CreatedAt:    in.CreatedAt,
	}
}

func toModelHTTPRouteDetail(in kubeclient.HTTPRouteDetail) model.HTTPRouteDetail {
	return model.HTTPRouteDetail{
		HTTPRouteItem: toModelHTTPRouteItem(in.HTTPRouteSummary),
		Annotations:   nonNilMap(in.Annotations),
		YAML:          in.YAML,
	}
}
