package service

import (
	"context"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/pkg/kubeclient"
)

// ListIngresses 优先从 Per-Cluster Informer 缓存查询命名空间（或 _all）下的 Ingress 列表。
func (s *ClusterService) ListIngresses(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.IngressItem], error) {
	var page model.RBACPage[model.IngressItem]
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return page, err
	}
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return page, err
	}
	raw, err := handle.Cache().ListIngresses(ctx, namespace)
	if err != nil && shouldFallbackFromCache(ctx, err) {
		raw, err = kubeclient.ListIngresses(ctx, handle.Client(), namespace)
	}
	if err != nil {
		return page, mapResourceErr(err)
	}

	search := strings.ToLower(strings.TrimSpace(query.Search))
	filtered := make([]model.IngressItem, 0, len(raw))
	for i := range raw {
		item := toModelIngressItem(raw[i])
		if !scope.CanReadNamespace(clusterID, item.Namespace) {
			continue
		}
		if search != "" {
			matched := strings.Contains(strings.ToLower(item.Name), search) ||
				strings.Contains(strings.ToLower(item.Namespace), search) ||
				strings.Contains(strings.ToLower(item.IngressClass), search) ||
				slicesContainsFold(item.Hosts, search)
			if !matched {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// GetIngress 获取单个 Ingress 详情与 YAML。
func (s *ClusterService) GetIngress(ctx context.Context, clusterID, namespace, name string) (model.IngressDetail, error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return model.IngressDetail{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.IngressDetail{}, err
	}
	detail, err := kubeclient.GetIngress(ctx, client, namespace, name)
	if err != nil {
		return model.IngressDetail{}, mapResourceErr(err)
	}
	return model.IngressDetail{
		IngressItem: toModelIngressItem(detail.IngressSummary),
		TLSHosts:    nonNilSlice(detail.TLSHosts),
		Annotations: nonNilMap(detail.Annotations),
		YAML:        detail.YAML,
	}, nil
}

// ListPVCs 优先从 Per-Cluster Informer 缓存查询命名空间（或 _all）下的 PVC 列表。
func (s *ClusterService) ListPVCs(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.PVCItem], error) {
	var page model.RBACPage[model.PVCItem]
	scope, err := s.requireNamespaceRead(ctx, clusterID, namespace)
	if err != nil {
		return page, err
	}
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return page, err
	}
	raw, err := handle.Cache().ListPVCs(ctx, namespace)
	if err != nil && shouldFallbackFromCache(ctx, err) {
		raw, err = kubeclient.ListPVCs(ctx, handle.Client(), namespace)
	}
	if err != nil {
		return page, mapResourceErr(err)
	}

	search := strings.ToLower(strings.TrimSpace(query.Search))
	statusFilter := strings.ToLower(strings.TrimSpace(query.Status))
	filtered := make([]model.PVCItem, 0, len(raw))
	for i := range raw {
		item := toModelPVCItem(raw[i])
		if !scope.CanReadNamespace(clusterID, item.Namespace) {
			continue
		}
		if statusFilter != "" && strings.ToLower(item.Status) != statusFilter {
			continue
		}
		if search != "" {
			matched := strings.Contains(strings.ToLower(item.Name), search) ||
				strings.Contains(strings.ToLower(item.Namespace), search) ||
				strings.Contains(strings.ToLower(item.StorageClass), search) ||
				strings.Contains(strings.ToLower(item.VolumeName), search)
			if !matched {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// GetPVC 获取单个 PVC 详情与 YAML。
func (s *ClusterService) GetPVC(ctx context.Context, clusterID, namespace, name string) (model.PVCDetail, error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return model.PVCDetail{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.PVCDetail{}, err
	}
	detail, err := kubeclient.GetPVC(ctx, client, namespace, name)
	if err != nil {
		return model.PVCDetail{}, mapResourceErr(err)
	}
	return model.PVCDetail{
		PVCItem:     toModelPVCItem(detail.PVCSummary),
		Annotations: nonNilMap(detail.Annotations),
		YAML:        detail.YAML,
	}, nil
}

// ListStorageClasses 优先从 Per-Cluster Informer 缓存查询集群级 StorageClass 列表。
func (s *ClusterService) ListStorageClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.StorageClassItem], error) {
	var page model.RBACPage[model.StorageClassItem]
	_, handle, err := s.activeClusterHandle(ctx, clusterID)
	if err != nil {
		return page, err
	}
	raw, err := handle.Cache().ListStorageClasses(ctx)
	if err != nil && shouldFallbackFromCache(ctx, err) {
		raw, err = kubeclient.ListStorageClasses(ctx, handle.Client())
	}
	if err != nil {
		return page, mapResourceErr(err)
	}

	search := strings.ToLower(strings.TrimSpace(query.Search))
	filtered := make([]model.StorageClassItem, 0, len(raw))
	for i := range raw {
		item := toModelStorageClassItem(raw[i])
		if search != "" {
			matched := strings.Contains(strings.ToLower(item.Name), search) ||
				strings.Contains(strings.ToLower(item.Provisioner), search)
			if !matched {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return paginateItems(filtered, query.Page, query.PageSize, 20), nil
}

// GetStorageClass 获取单个 StorageClass 详情与 YAML。
func (s *ClusterService) GetStorageClass(ctx context.Context, clusterID, name string) (model.StorageClassDetail, error) {
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.StorageClassDetail{}, err
	}
	detail, err := kubeclient.GetStorageClass(ctx, client, name)
	if err != nil {
		return model.StorageClassDetail{}, mapResourceErr(err)
	}
	return model.StorageClassDetail{
		StorageClassItem: toModelStorageClassItem(detail.StorageClassSummary),
		Parameters:       nonNilMap(detail.Parameters),
		MountOptions:     nonNilSlice(detail.MountOptions),
		Annotations:      nonNilMap(detail.Annotations),
		YAML:             detail.YAML,
	}, nil
}

func toModelIngressItem(ing kubeclient.IngressSummary) model.IngressItem {
	rules := make([]model.IngressRuleItem, 0, len(ing.Rules))
	for _, r := range ing.Rules {
		rules = append(rules, model.IngressRuleItem{
			Host:        r.Host,
			Path:        r.Path,
			PathType:    r.PathType,
			ServiceName: r.ServiceName,
			ServicePort: r.ServicePort,
		})
	}
	return model.IngressItem{
		Name:         ing.Name,
		Namespace:    ing.Namespace,
		IngressClass: ing.IngressClass,
		Hosts:        nonNilSlice(ing.Hosts),
		Addresses:    nonNilSlice(ing.Addresses),
		TLS:          ing.TLS,
		Rules:        rules,
		Labels:       nonNilMap(ing.Labels),
		CreatedAt:    ing.CreatedAt,
	}
}

func toModelPVCItem(pvc kubeclient.PVCSummary) model.PVCItem {
	return model.PVCItem{
		Name:         pvc.Name,
		Namespace:    pvc.Namespace,
		Status:       pvc.Status,
		VolumeName:   pvc.VolumeName,
		StorageClass: pvc.StorageClass,
		Capacity:     pvc.Capacity,
		AccessModes:  nonNilSlice(pvc.AccessModes),
		VolumeMode:   pvc.VolumeMode,
		MountedBy:    nonNilSlice(pvc.MountedBy),
		Labels:       nonNilMap(pvc.Labels),
		CreatedAt:    pvc.CreatedAt,
	}
}

func toModelStorageClassItem(sc kubeclient.StorageClassSummary) model.StorageClassItem {
	return model.StorageClassItem{
		Name:                 sc.Name,
		Provisioner:          sc.Provisioner,
		ReclaimPolicy:        sc.ReclaimPolicy,
		VolumeBindingMode:    sc.VolumeBindingMode,
		AllowVolumeExpansion: sc.AllowVolumeExpansion,
		IsDefault:            sc.IsDefault,
		Labels:               nonNilMap(sc.Labels),
		CreatedAt:            sc.CreatedAt,
	}
}
