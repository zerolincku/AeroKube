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

func (s *ClusterService) activeClusterDynamicClient(ctx context.Context, clusterID string) (string, dynamic.Interface, error) {
	cluster, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return "", nil, err
	}
	rawCfg, err := s.cipher.Decrypt(cluster.KubeconfigEncrypted)
	if err != nil {
		return "", nil, response.Internal("解密集群凭证失败", err)
	}
	restCfg, _, err := kubeclient.ParseAndValidateKubeconfig(rawCfg, cluster.ProxyURL, cluster.InsecureSkipTLSVerify, 30*time.Second)
	if err != nil {
		return "", nil, mapKubeconfigErr(err)
	}
	dynClient, err := handle.DynamicClient(restCfg)
	if err != nil {
		return "", nil, response.Internal("初始化 Kubernetes Dynamic 客户端失败", err)
	}
	return cluster.Code, dynClient, nil
}

const crdListCacheTTL = 30 * time.Second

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

	_, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	crds, err := kubeclient.ListCRDs(ctx, dynClient)
	if err != nil {
		return nil, mapResourceErr(err)
	}

	s.crdCacheMu.Lock()
	if s.crdCache == nil {
		s.crdCache = make(map[string]crdListCacheEntry)
	}
	s.crdCache[clusterID] = crdListCacheEntry{
		items:     crds,
		expiresAt: time.Now().Add(crdListCacheTTL),
	}
	s.crdCacheMu.Unlock()
	return crds, nil
}

// ListCRDs 分页列出集群内全部已安装的 CustomResourceDefinition（带 30s 轻量缓存避免翻页重复拉取全量 OpenAPI Schema）。
func (s *ClusterService) ListCRDs(ctx context.Context, clusterID string, query model.CRDQuery) (model.RBACPage[model.CRDItem], error) {
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return model.RBACPage[model.CRDItem]{}, err
	}

	q := strings.ToLower(strings.TrimSpace(query.Q))
	groupFilter := strings.ToLower(strings.TrimSpace(query.Group))
	scopeFilter := strings.ToLower(strings.TrimSpace(query.Scope))

	filtered := make([]model.CRDItem, 0, len(crds))
	for _, c := range crds {
		if groupFilter != "" && strings.ToLower(c.Group) != groupFilter {
			continue
		}
		if scopeFilter != "" && strings.ToLower(c.Scope) != scopeFilter {
			continue
		}
		if q != "" &&
			!strings.Contains(strings.ToLower(c.Name), q) &&
			!strings.Contains(strings.ToLower(c.Group), q) &&
			!strings.Contains(strings.ToLower(c.Kind), q) &&
			!containsAnyLower(c.ShortNames, q) {
			continue
		}
		filtered = append(filtered, toModelCRDItem(c))
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// ListCustomObjects 分页列出指定 CRD 下的全部 CR 实例。
func (s *ClusterService) ListCustomObjects(ctx context.Context, clusterID, crdName string, query model.CustomObjectQuery) (model.RBACPage[model.CustomObjectItem], error) {
	scope, err := s.requireNamespaceRead(ctx, clusterID, query.Namespace)
	if err != nil {
		return model.RBACPage[model.CustomObjectItem]{}, err
	}
	_, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return model.RBACPage[model.CustomObjectItem]{}, err
	}
	crd, err := kubeclient.GetCRD(ctx, dynClient, crdName)
	if err != nil {
		return model.RBACPage[model.CustomObjectItem]{}, mapResourceErr(err)
	}
	if !strings.EqualFold(crd.Scope, "Namespaced") && !scope.CanReadAllNamespaces(clusterID) {
		return model.RBACPage[model.CustomObjectItem]{}, response.Forbidden("无权读取集群级自定义资源")
	}
	objs, err := kubeclient.ListCustomObjects(ctx, dynClient, crd, query.Version, query.Namespace)
	if err != nil {
		return model.RBACPage[model.CustomObjectItem]{}, mapResourceErr(err)
	}

	q := strings.ToLower(strings.TrimSpace(query.Q))
	filtered := make([]model.CustomObjectItem, 0, len(objs))
	for _, o := range objs {
		if o.Namespace != "" && !scope.CanReadNamespace(clusterID, o.Namespace) {
			continue
		}
		if q != "" &&
			!strings.Contains(strings.ToLower(o.Name), q) &&
			!strings.Contains(strings.ToLower(o.Namespace), q) &&
			!strings.Contains(strings.ToLower(o.Status), q) {
			continue
		}
		filtered = append(filtered, toModelCustomObjectItem(o))
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// GetCustomObject 获取指定 CRD 下的单个 CR 实例详情与原生 YAML。
func (s *ClusterService) GetCustomObject(ctx context.Context, clusterID, crdName, version, namespace, objectName string) (model.CustomObjectDetail, error) {
	_, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return model.CustomObjectDetail{}, err
	}
	crd, err := kubeclient.GetCRD(ctx, dynClient, crdName)
	if err != nil {
		return model.CustomObjectDetail{}, mapResourceErr(err)
	}
	if strings.EqualFold(crd.Scope, "Namespaced") {
		if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
			return model.CustomObjectDetail{}, err
		}
	} else {
		scope, err := s.requireClusterRead(ctx, clusterID)
		if err != nil {
			return model.CustomObjectDetail{}, err
		}
		if !scope.CanReadAllNamespaces(clusterID) {
			return model.CustomObjectDetail{}, response.Forbidden("无权读取集群级自定义资源")
		}
	}
	detail, err := kubeclient.GetCustomObject(ctx, dynClient, crd, version, namespace, objectName)
	if err != nil {
		return model.CustomObjectDetail{}, mapResourceErr(err)
	}
	return toModelCustomObjectDetail(detail), nil
}

// GetCustomObjectTopology 构建以指定 CRD CR 实例为中心的多层资源关系拓扑图。
func (s *ClusterService) GetCustomObjectTopology(ctx context.Context, clusterID, crdName, version, namespace, objectName string) (model.WorkloadTopology, error) {
	_, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	crd, err := kubeclient.GetCRD(ctx, dynClient, crdName)
	if err != nil {
		return model.WorkloadTopology{}, mapResourceErr(err)
	}
	var scope UserDataScope
	if strings.EqualFold(crd.Scope, "Namespaced") {
		scope, err = s.requireNamespaceRead(ctx, clusterID, namespace)
		if err != nil {
			return model.WorkloadTopology{}, err
		}
	} else {
		scope, err = s.requireClusterRead(ctx, clusterID)
		if err != nil {
			return model.WorkloadTopology{}, err
		}
		if !scope.CanReadAllNamespaces(clusterID) {
			return model.WorkloadTopology{}, response.Forbidden("无权读取集群级自定义资源")
		}
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.WorkloadTopology{}, err
	}
	topo, err := kubeclient.GetCustomObjectTopology(ctx, client, dynClient, crd, version, namespace, objectName)
	if err != nil {
		return model.WorkloadTopology{}, mapResourceErr(err)
	}
	return filterTopologyByScope(toModelTopology(topo), clusterID, scope), nil
}

// ApplyCustomObjectYAML 在线更新指定 CR 实例的 YAML 并写入审计日志。
func (s *ClusterService) ApplyCustomObjectYAML(ctx context.Context, clusterID, crdName, version, namespace, objectName string, input model.ResourceYAMLInput) (model.CustomObjectDetail, error) {
	clusterCode, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return model.CustomObjectDetail{}, err
	}
	crd, err := kubeclient.GetCRD(ctx, dynClient, crdName)
	if err != nil {
		return model.CustomObjectDetail{}, mapResourceErr(err)
	}
	if strings.EqualFold(crd.Scope, "Namespaced") {
		if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
			return model.CustomObjectDetail{}, err
		}
	} else {
		if err := s.requireClusterWrite(ctx, clusterID); err != nil {
			return model.CustomObjectDetail{}, err
		}
	}
	detail, err := kubeclient.ApplyCustomObjectYAML(ctx, dynClient, crd, version, namespace, objectName, input.YAML)
	if err != nil {
		return model.CustomObjectDetail{}, mapResourceErr(err)
	}
	target := fmt.Sprintf("%s/%s/%s", clusterCode, crdName, objectName)
	if detail.Namespace != "" {
		target = fmt.Sprintf("%s/%s/%s/%s", clusterCode, crdName, detail.Namespace, objectName)
	}
	_ = s.store.RecordAudit(ctx, "crds.object.apply", target, map[string]any{
		"target_snapshot": map[string]any{
			"cluster":   clusterCode,
			"crd":       crdName,
			"kind":      crd.Kind,
			"namespace": detail.Namespace,
			"name":      objectName,
		},
	})
	return toModelCustomObjectDetail(detail), nil
}

// DeleteCustomObject 删除指定 CR 实例并写入审计日志。
func (s *ClusterService) DeleteCustomObject(ctx context.Context, clusterID, crdName, version, namespace, objectName string) error {
	clusterCode, dynClient, err := s.activeClusterDynamicClient(ctx, clusterID)
	if err != nil {
		return err
	}
	crd, err := kubeclient.GetCRD(ctx, dynClient, crdName)
	if err != nil {
		return mapResourceErr(err)
	}
	if strings.EqualFold(crd.Scope, "Namespaced") {
		if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
			return err
		}
	} else {
		if err := s.requireClusterWrite(ctx, clusterID); err != nil {
			return err
		}
	}
	if err := kubeclient.DeleteCustomObject(ctx, dynClient, crd, version, namespace, objectName); err != nil {
		return mapResourceErr(err)
	}
	target := fmt.Sprintf("%s/%s/%s", clusterCode, crdName, objectName)
	if namespace != "" && strings.EqualFold(crd.Scope, "Namespaced") {
		target = fmt.Sprintf("%s/%s/%s/%s", clusterCode, crdName, namespace, objectName)
	}
	_ = s.store.RecordAudit(ctx, "crds.object.delete", target, map[string]any{
		"target_snapshot": map[string]any{
			"cluster":   clusterCode,
			"crd":       crdName,
			"kind":      crd.Kind,
			"namespace": namespace,
			"name":      objectName,
		},
	})
	return nil
}

func containsAnyLower(items []string, needle string) bool {
	for _, s := range items {
		if strings.Contains(strings.ToLower(s), needle) {
			return true
		}
	}
	return false
}

func toModelCRDItem(c kubeclient.CRDSummary) model.CRDItem {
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
		CreatedAt:        c.CreatedAt,
	}
}

func toModelCustomObjectItem(o kubeclient.CustomObjectSummary) model.CustomObjectItem {
	return model.CustomObjectItem{
		Name:       o.Name,
		Namespace:  o.Namespace,
		APIVersion: o.APIVersion,
		Kind:       o.Kind,
		Status:     o.Status,
		Labels:     nonNilMap(o.Labels),
		CreatedAt:  o.CreatedAt,
	}
}

func toModelCustomObjectDetail(d kubeclient.CustomObjectDetail) model.CustomObjectDetail {
	return model.CustomObjectDetail{
		CustomObjectItem: toModelCustomObjectItem(d.CustomObjectSummary),
		Annotations:      nonNilMap(d.Annotations),
		YAML:             d.YAML,
	}
}
