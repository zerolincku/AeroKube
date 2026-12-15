package service

import (
	"context"
	"errors"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

// ---- Exported R3.6 Detail Mappers (reused by M8 cluster_resources.go) ----

// ToModelServiceDetail 将 kubeclient.ServiceDetail 转换为包含 R3.6 流量策略与匹配 Pod 的 model.ServiceDetail。
func ToModelServiceDetail(d kubeclient.ServiceDetail) model.ServiceDetail {
	return model.ServiceDetail{
		ServiceItem:           toModelServiceItem(d.ServiceSummary),
		SessionAffinity:       d.SessionAffinity,
		ExternalTrafficPolicy: d.ExternalTrafficPolicy,
		InternalTrafficPolicy: d.InternalTrafficPolicy,
		IPFamilies:            nonNilSlice(d.IPFamilies),
		Annotations:           nonNilMap(d.Annotations),
		Endpoints: mapSlice(d.Endpoints, func(ep kubeclient.ServiceEndpointAddress) model.ServiceEndpointAddress {
			return model.ServiceEndpointAddress(ep)
		}),
		MatchingPods: mapSlice(d.MatchingPods, func(p kubeclient.ServiceMatchingPod) model.ServiceMatchingPod {
			return model.ServiceMatchingPod(p)
		}),
		YAML: d.YAML,
	}
}

// ToModelConfigMapDetail 将 kubeclient.ConfigMapDetail 转换为包含 Base64 BinaryData 的 model.ConfigMapDetail。
func ToModelConfigMapDetail(d kubeclient.ConfigMapDetail) model.ConfigMapDetail {
	var binData map[string]string
	if len(d.BinaryData) > 0 {
		binData = nonNilMap(d.BinaryData)
	}
	return model.ConfigMapDetail{
		ConfigMapItem: toModelConfigMapItem(d.ConfigMapSummary),
		Annotations:   nonNilMap(d.Annotations),
		Data:          nonNilMap(d.Data),
		BinaryData:    binData,
		YAML:          d.YAML,
	}
}

// ToModelIngressDetail 将 kubeclient.IngressDetail 转换为包含 TLS Secrets 与后端健康的 model.IngressDetail。
func ToModelIngressDetail(d kubeclient.IngressDetail) model.IngressDetail {
	return model.IngressDetail{
		IngressItem: toModelIngressItem(d.IngressSummary),
		TLSHosts:    nonNilSlice(d.TLSHosts),
		TLSSecrets:  nonNilSlice(d.TLSSecrets),
		BackendHealths: mapSlice(d.BackendHealths, func(b kubeclient.IngressBackendHealth) model.IngressBackendHealth {
			return model.IngressBackendHealth(b)
		}),
		Annotations: nonNilMap(d.Annotations),
		YAML:        d.YAML,
	}
}

// ToModelPVCDetail 将 kubeclient.PVCDetail 转换为包含 RequestedStorage 与 Conditions 的 model.PVCDetail。
func ToModelPVCDetail(d kubeclient.PVCDetail) model.PVCDetail {
	return model.PVCDetail{
		PVCItem:          toModelPVCItem(d.PVCSummary),
		RequestedStorage: d.RequestedStorage,
		Conditions:       toModelConditions(d.Conditions),
		Annotations:      nonNilMap(d.Annotations),
		YAML:             d.YAML,
	}
}

// ---- Generic Extended Resource Helpers ----

func listClusterResource[Raw, Out any](
	ctx context.Context, s *ClusterService, clusterID string, q model.ResourceListQuery,
	fetch func(context.Context, kubernetes.Interface) ([]Raw, error), conv func(Raw) Out, match func(Out, string) bool,
) (model.RBACPage[Out], error) {
	if _, err := s.requireClusterRead(ctx, clusterID); err != nil {
		return model.RBACPage[Out]{}, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.RBACPage[Out]{}, err
	}
	raw, err := fetch(ctx, client)
	if err != nil {
		return model.RBACPage[Out]{}, mapResourceErr(err)
	}
	search := strings.ToLower(strings.TrimSpace(q.Search))
	filtered := make([]Out, 0, len(raw))
	for i := range raw {
		if it := conv(raw[i]); search == "" || match(it, search) {
			filtered = append(filtered, it)
		}
	}
	return paginateSortedItems(filtered, q.Page, q.PageSize, 20, q.SortBy, q.SortOrder), nil
}

func getClusterResource[Raw, Out any](
	ctx context.Context, s *ClusterService, clusterID string,
	fetch func(kubernetes.Interface) (Raw, error), conv func(Raw) Out,
) (Out, error) {
	var zero Out
	if _, err := s.requireClusterRead(ctx, clusterID); err != nil {
		return zero, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return zero, err
	}
	detail, err := fetch(client)
	if err != nil {
		return zero, mapResourceErr(err)
	}
	return conv(detail), nil
}

func applyYAMLDryRunAware[Raw, Out any](
	ctx context.Context, s *ClusterService, clusterID, namespace, name, plural, kind string, dryRun bool,
	op func(kubernetes.Interface) (Raw, error), conv func(Raw) Out, cacheRes ...kubeclient.CacheResource,
) (Out, error) {
	var zero Out
	if err := s.requireScopeWrite(ctx, clusterID, namespace); err != nil {
		return zero, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return zero, err
	}
	detail, err := op(client)
	if err != nil {
		return zero, mapResourceErr(err)
	}
	if !dryRun {
		if len(cacheRes) > 0 {
			s.invalidateHandleCache(cluster, namespace, cacheRes...)
		}
		s.auditResource(ctx, "resources.yaml.apply", cluster.Code, namespace, plural, kind, name, nil)
	}
	return conv(detail), nil
}

func mapExtendedErr(err error) error {
	if errors.Is(err, kubeclient.ErrVolumeSnapshotNotInstalled) {
		return response.NotFound("当前集群未安装 VolumeSnapshot CRD")
	}
	if errors.Is(err, kubeclient.ErrHelmRevisionNotFound) {
		return response.NotFound("未找到目标 Helm Release 历史版本")
	}
	return mapResourceErr(err)
}

// ---- R3.6: PVC Resize / StorageClass SetDefault / References ----

// ResizePVC 扩容指定 PVC 的存储容量并写入审计日志。
func (s *ClusterService) ResizePVC(ctx context.Context, clusterID, namespace, name string, in model.PVCResizeInput) (model.PVCDetail, error) {
	return applyScopedResource(ctx, s, clusterID, namespace, name, "pvcs", "PersistentVolumeClaim", "resources.pvc.resize",
		func(c kubernetes.Interface) (kubeclient.PVCDetail, map[string]any, error) {
			d, err := kubeclient.ResizePVC(ctx, c, namespace, name, in.Storage)
			return d, map[string]any{"storage": in.Storage}, err
		}, ToModelPVCDetail, kubeclient.CacheResourcePVCs)
}

// SetDefaultStorageClass 将指定 StorageClass 设为默认存储类并写入审计日志。
func (s *ClusterService) SetDefaultStorageClass(ctx context.Context, clusterID, name string) (model.StorageClassDetail, error) {
	return applyScopedResource(ctx, s, clusterID, "", name, "storageclasses", "StorageClass", "resources.storageclass.set_default",
		func(c kubernetes.Interface) (kubeclient.StorageClassDetail, map[string]any, error) {
			d, err := kubeclient.SetDefaultStorageClass(ctx, c, name)
			return d, map[string]any{"is_default": d.IsDefault}, err
		}, toModelStorageClassDetail, kubeclient.CacheResourceStorageClasses)
}

// GetConfigMapReferences 扫描引用了指定 ConfigMap 的工作负载与 Pod。
func (s *ClusterService) GetConfigMapReferences(ctx context.Context, clusterID, namespace, name string) (model.ResourceReferencesResult, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) ([]kubeclient.ResourceReferenceItem, error) {
			return kubeclient.GetConfigMapReferences(ctx, c, namespace, name)
		},
		func(items []kubeclient.ResourceReferenceItem) model.ResourceReferencesResult {
			return model.ResourceReferencesResult{
				Kind:      "ConfigMap",
				Name:      name,
				Namespace: namespace,
				Items: mapSlice(items, func(it kubeclient.ResourceReferenceItem) model.ResourceReferenceItem {
					return model.ResourceReferenceItem(it)
				}),
			}
		})
}

// GetSecretReferences 扫描引用了指定 Secret 的工作负载、Pod 与 Ingress TLS。
func (s *ClusterService) GetSecretReferences(ctx context.Context, clusterID, namespace, name string) (model.ResourceReferencesResult, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) ([]kubeclient.ResourceReferenceItem, error) {
			return kubeclient.GetSecretReferences(ctx, c, namespace, name)
		},
		func(items []kubeclient.ResourceReferenceItem) model.ResourceReferencesResult {
			return model.ResourceReferencesResult{
				Kind:      "Secret",
				Name:      name,
				Namespace: namespace,
				Items: mapSlice(items, func(it kubeclient.ResourceReferenceItem) model.ResourceReferenceItem {
					return model.ResourceReferenceItem(it)
				}),
			}
		})
}

// ---- R4.2: PV, VolumeSnapshot, VolumeSnapshotClass, CSIDriver ----

// ListPVs 查询集群级 PersistentVolume 分页列表。
func (s *ClusterService) ListPVs(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.PVItem], error) {
	statusFilter := strings.ToLower(strings.TrimSpace(query.Status))
	return listClusterResource(ctx, s, clusterID, query, kubeclient.ListPVs, toModelPVItem, func(it model.PVItem, q string) bool {
		return (statusFilter == "" || strings.ToLower(it.Status) == statusFilter) && containsAnyFold(q, it.Name, it.StorageClass, it.ClaimRef)
	})
}

// GetPV 获取单个 PersistentVolume 详情与 YAML。
func (s *ClusterService) GetPV(ctx context.Context, clusterID, name string) (model.PVDetail, error) {
	return getClusterResource(ctx, s, clusterID, func(c kubernetes.Interface) (kubeclient.PVDetail, error) {
		return kubeclient.GetPV(ctx, c, name)
	}, toModelPVDetail)
}

// ApplyPVYAML 更新 PersistentVolume YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyPVYAML(ctx context.Context, clusterID, name string, in model.ResourceYAMLInput) (model.PVDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, "", name, "pvs", "PersistentVolume", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.PVDetail, error) {
			return kubeclient.ApplyPVYAML(ctx, c, name, in.YAML, in.DryRun)
		}, toModelPVDetail)
}

// DeletePV 删除集群级 PersistentVolume。
func (s *ClusterService) DeletePV(ctx context.Context, clusterID, name string) error {
	return s.deleteScopedResource(ctx, clusterID, "", name, "pvs", "PersistentVolume", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeletePV(ctx, c, name) })
}

func (s *ClusterService) resolveVolumeSnapshotAPI(ctx context.Context, clusterID, kindName string, pick func(kubeclient.VolumeSnapshotStatus) string) (string, string, dynamic.Interface, error) {
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return "", "", nil, err
	}
	ver := pick(kubeclient.DetectVolumeSnapshotCapabilities(crds))
	if ver == "" {
		if kindName != "" {
			return "", "", nil, response.NotFound("当前集群未安装 " + kindName + " CRD")
		}
		return "", "", nil, nil
	}
	code, dyn, err := s.activeClusterDynamicClient(ctx, clusterID)
	return code, ver, dyn, err
}

// GetVolumeSnapshotStatus 探测目标集群是否安装 VolumeSnapshot CRD。
func (s *ClusterService) GetVolumeSnapshotStatus(ctx context.Context, clusterID string) (model.VolumeSnapshotStatus, error) {
	if _, err := s.requireClusterRead(ctx, clusterID); err != nil {
		return model.VolumeSnapshotStatus{}, err
	}
	crds, err := s.getCachedCRDs(ctx, clusterID)
	if err != nil {
		return model.VolumeSnapshotStatus{}, err
	}
	st := kubeclient.DetectVolumeSnapshotCapabilities(crds)
	return model.VolumeSnapshotStatus(st), nil
}

// ListVolumeSnapshots 查询命名空间（或 _all）下的 VolumeSnapshot 分页列表（未安装 CRD 时优雅返回空分页）。
func (s *ClusterService) ListVolumeSnapshots(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.VolumeSnapshotItem], error) {
	scope, err := s.requireScopeRead(ctx, clusterID, namespace)
	if err != nil {
		return model.RBACPage[model.VolumeSnapshotItem]{}, err
	}
	_, ver, dyn, err := s.resolveVolumeSnapshotAPI(ctx, clusterID, "", func(st kubeclient.VolumeSnapshotStatus) string { return st.VolumeSnapshotVersion })
	if err != nil || ver == "" {
		return paginateItems([]model.VolumeSnapshotItem{}, query.Page, query.PageSize, 20), err
	}
	raw, err := kubeclient.ListVolumeSnapshots(ctx, dyn, ver, namespace)
	if err != nil {
		return model.RBACPage[model.VolumeSnapshotItem]{}, mapExtendedErr(err)
	}
	search := strings.ToLower(strings.TrimSpace(query.Search))
	filtered := make([]model.VolumeSnapshotItem, 0, len(raw))
	for _, r := range raw {
		it := toModelVolumeSnapshotItem(r)
		if scope.CanReadNamespace(clusterID, it.Namespace) && containsAnyFold(search, it.Name, it.Namespace, it.SourcePVCName, it.VolumeSnapshotClassName) {
			filtered = append(filtered, it)
		}
	}
	return paginateSortedItems(filtered, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder), nil
}

// GetVolumeSnapshot 获取单个 VolumeSnapshot 详情与 YAML。
func (s *ClusterService) GetVolumeSnapshot(ctx context.Context, clusterID, namespace, name string) (model.VolumeSnapshotDetail, error) {
	if _, err := s.requireScopeRead(ctx, clusterID, namespace); err != nil {
		return model.VolumeSnapshotDetail{}, err
	}
	_, ver, dyn, err := s.resolveVolumeSnapshotAPI(ctx, clusterID, "VolumeSnapshot", func(st kubeclient.VolumeSnapshotStatus) string { return st.VolumeSnapshotVersion })
	if err != nil {
		return model.VolumeSnapshotDetail{}, err
	}
	d, err := kubeclient.GetVolumeSnapshot(ctx, dyn, ver, namespace, name)
	if err != nil {
		return model.VolumeSnapshotDetail{}, mapExtendedErr(err)
	}
	return toModelVolumeSnapshotDetail(d), nil
}

// ApplyVolumeSnapshotYAML 更新 VolumeSnapshot YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyVolumeSnapshotYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.VolumeSnapshotDetail, error) {
	if err := s.requireScopeWrite(ctx, clusterID, namespace); err != nil {
		return model.VolumeSnapshotDetail{}, err
	}
	code, ver, dyn, err := s.resolveVolumeSnapshotAPI(ctx, clusterID, "VolumeSnapshot", func(st kubeclient.VolumeSnapshotStatus) string { return st.VolumeSnapshotVersion })
	if err != nil {
		return model.VolumeSnapshotDetail{}, err
	}
	d, err := kubeclient.ApplyVolumeSnapshotYAML(ctx, dyn, ver, namespace, name, in.YAML, in.DryRun)
	if err != nil {
		return model.VolumeSnapshotDetail{}, mapExtendedErr(err)
	}
	if !in.DryRun {
		s.auditResource(ctx, "resources.yaml.apply", code, namespace, "volumesnapshots", "VolumeSnapshot", name, nil)
	}
	return toModelVolumeSnapshotDetail(d), nil
}

// DeleteVolumeSnapshot 删除指定 VolumeSnapshot。
func (s *ClusterService) DeleteVolumeSnapshot(ctx context.Context, clusterID, namespace, name string) error {
	if err := s.requireScopeWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	code, ver, dyn, err := s.resolveVolumeSnapshotAPI(ctx, clusterID, "VolumeSnapshot", func(st kubeclient.VolumeSnapshotStatus) string { return st.VolumeSnapshotVersion })
	if err != nil {
		return err
	}
	if err := kubeclient.DeleteVolumeSnapshot(ctx, dyn, ver, namespace, name); err != nil {
		return mapExtendedErr(err)
	}
	s.auditResource(ctx, "resources.delete", code, namespace, "volumesnapshots", "VolumeSnapshot", name, nil)
	return nil
}

// ListVolumeSnapshotClasses 查询集群级 VolumeSnapshotClass 分页列表（未安装 CRD 时优雅返回空分页）。
func (s *ClusterService) ListVolumeSnapshotClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.VolumeSnapshotClassItem], error) {
	if _, err := s.requireClusterRead(ctx, clusterID); err != nil {
		return model.RBACPage[model.VolumeSnapshotClassItem]{}, err
	}
	_, ver, dyn, err := s.resolveVolumeSnapshotAPI(ctx, clusterID, "", func(st kubeclient.VolumeSnapshotStatus) string { return st.VolumeSnapshotClassVersion })
	if err != nil || ver == "" {
		return paginateItems([]model.VolumeSnapshotClassItem{}, query.Page, query.PageSize, 20), err
	}
	raw, err := kubeclient.ListVolumeSnapshotClasses(ctx, dyn, ver)
	if err != nil {
		return model.RBACPage[model.VolumeSnapshotClassItem]{}, mapExtendedErr(err)
	}
	search := strings.ToLower(strings.TrimSpace(query.Search))
	filtered := make([]model.VolumeSnapshotClassItem, 0, len(raw))
	for _, r := range raw {
		if it := toModelVolumeSnapshotClassItem(r); containsAnyFold(search, it.Name, it.Driver) {
			filtered = append(filtered, it)
		}
	}
	return paginateSortedItems(filtered, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder), nil
}

// GetVolumeSnapshotClass 获取单个 VolumeSnapshotClass 详情与 YAML。
func (s *ClusterService) GetVolumeSnapshotClass(ctx context.Context, clusterID, name string) (model.VolumeSnapshotClassDetail, error) {
	if _, err := s.requireClusterRead(ctx, clusterID); err != nil {
		return model.VolumeSnapshotClassDetail{}, err
	}
	_, ver, dyn, err := s.resolveVolumeSnapshotAPI(ctx, clusterID, "VolumeSnapshotClass", func(st kubeclient.VolumeSnapshotStatus) string { return st.VolumeSnapshotClassVersion })
	if err != nil {
		return model.VolumeSnapshotClassDetail{}, err
	}
	d, err := kubeclient.GetVolumeSnapshotClass(ctx, dyn, ver, name)
	if err != nil {
		return model.VolumeSnapshotClassDetail{}, mapExtendedErr(err)
	}
	return toModelVolumeSnapshotClassDetail(d), nil
}

// ApplyVolumeSnapshotClassYAML 更新 VolumeSnapshotClass YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyVolumeSnapshotClassYAML(ctx context.Context, clusterID, name string, in model.ResourceYAMLInput) (model.VolumeSnapshotClassDetail, error) {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return model.VolumeSnapshotClassDetail{}, err
	}
	code, ver, dyn, err := s.resolveVolumeSnapshotAPI(ctx, clusterID, "VolumeSnapshotClass", func(st kubeclient.VolumeSnapshotStatus) string { return st.VolumeSnapshotClassVersion })
	if err != nil {
		return model.VolumeSnapshotClassDetail{}, err
	}
	d, err := kubeclient.ApplyVolumeSnapshotClassYAML(ctx, dyn, ver, name, in.YAML, in.DryRun)
	if err != nil {
		return model.VolumeSnapshotClassDetail{}, mapExtendedErr(err)
	}
	if !in.DryRun {
		s.auditResource(ctx, "resources.yaml.apply", code, "", "volumesnapshotclasses", "VolumeSnapshotClass", name, nil)
	}
	return toModelVolumeSnapshotClassDetail(d), nil
}

// DeleteVolumeSnapshotClass 删除集群级 VolumeSnapshotClass。
func (s *ClusterService) DeleteVolumeSnapshotClass(ctx context.Context, clusterID, name string) error {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return err
	}
	code, ver, dyn, err := s.resolveVolumeSnapshotAPI(ctx, clusterID, "VolumeSnapshotClass", func(st kubeclient.VolumeSnapshotStatus) string { return st.VolumeSnapshotClassVersion })
	if err != nil {
		return err
	}
	if err := kubeclient.DeleteVolumeSnapshotClass(ctx, dyn, ver, name); err != nil {
		return mapExtendedErr(err)
	}
	s.auditResource(ctx, "resources.delete", code, "", "volumesnapshotclasses", "VolumeSnapshotClass", name, nil)
	return nil
}

// ListCSIDrivers 查询集群级 CSIDriver 分页列表。
func (s *ClusterService) ListCSIDrivers(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.CSIDriverItem], error) {
	return listClusterResource(ctx, s, clusterID, query, kubeclient.ListCSIDrivers, toModelCSIDriverItem, func(it model.CSIDriverItem, q string) bool {
		return containsAnyFold(q, it.Name, it.FSGroupPolicy)
	})
}

// GetCSIDriver 获取单个 CSIDriver 详情与 YAML。
func (s *ClusterService) GetCSIDriver(ctx context.Context, clusterID, name string) (model.CSIDriverDetail, error) {
	return getClusterResource(ctx, s, clusterID, func(c kubernetes.Interface) (kubeclient.CSIDriverDetail, error) {
		return kubeclient.GetCSIDriver(ctx, c, name)
	}, toModelCSIDriverDetail)
}

// ApplyCSIDriverYAML 更新 CSIDriver YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyCSIDriverYAML(ctx context.Context, clusterID, name string, in model.ResourceYAMLInput) (model.CSIDriverDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, "", name, "csidrivers", "CSIDriver", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.CSIDriverDetail, error) {
			return kubeclient.ApplyCSIDriverYAML(ctx, c, name, in.YAML, in.DryRun)
		}, toModelCSIDriverDetail)
}

// DeleteCSIDriver 删除集群级 CSIDriver。
func (s *ClusterService) DeleteCSIDriver(ctx context.Context, clusterID, name string) error {
	return s.deleteScopedResource(ctx, clusterID, "", name, "csidrivers", "CSIDriver", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteCSIDriver(ctx, c, name) })
}

// ---- R4.3: HPA & PDB ----

// ListHPAs 查询命名空间（或 _all）下的 HorizontalPodAutoscaler 分页列表。
func (s *ClusterService) ListHPAs(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.HPAItem], error) {
	search := strings.ToLower(strings.TrimSpace(query.Search))
	return listNSResource(ctx, s, clusterID, namespace, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder,
		func(h *kubeclient.ClusterHandle) ([]kubeclient.HPASummary, error) {
			return kubeclient.ListHPAs(ctx, h.Client(), namespace)
		},
		toModelHPAItem, func(it model.HPAItem) string { return it.Namespace },
		func(it model.HPAItem) bool {
			return containsAnyFold(search, it.Name, it.Namespace, it.TargetName, it.TargetKind)
		})
}

// GetHPA 获取单个 HPA 详情与 YAML。
func (s *ClusterService) GetHPA(ctx context.Context, clusterID, namespace, name string) (model.HPADetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.HPADetail, error) {
			return kubeclient.GetHPA(ctx, c, namespace, name)
		}, toModelHPADetail)
}

// ApplyHPAYAML 更新 HPA YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyHPAYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.HPADetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, namespace, name, "hpas", "HorizontalPodAutoscaler", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.HPADetail, error) {
			return kubeclient.ApplyHPAYAML(ctx, c, namespace, name, in.YAML, in.DryRun)
		}, toModelHPADetail)
}

// DeleteHPA 删除指定 HPA。
func (s *ClusterService) DeleteHPA(ctx context.Context, clusterID, namespace, name string) error {
	return s.deleteScopedResource(ctx, clusterID, namespace, name, "hpas", "HorizontalPodAutoscaler", "workloads.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteHPA(ctx, c, namespace, name) })
}

// ListPDBs 查询命名空间（或 _all）下的 PodDisruptionBudget 分页列表。
func (s *ClusterService) ListPDBs(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.PDBItem], error) {
	search := strings.ToLower(strings.TrimSpace(query.Search))
	return listNSResource(ctx, s, clusterID, namespace, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder,
		func(h *kubeclient.ClusterHandle) ([]kubeclient.PDBSummary, error) {
			return kubeclient.ListPDBs(ctx, h.Client(), namespace)
		},
		toModelPDBItem, func(it model.PDBItem) string { return it.Namespace },
		func(it model.PDBItem) bool {
			return containsAnyFold(search, it.Name, it.Namespace, it.Selector)
		})
}

// GetPDB 获取单个 PDB 详情与 YAML。
func (s *ClusterService) GetPDB(ctx context.Context, clusterID, namespace, name string) (model.PDBDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.PDBDetail, error) {
			return kubeclient.GetPDB(ctx, c, namespace, name)
		}, toModelPDBDetail)
}

// ApplyPDBYAML 更新 PDB YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyPDBYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.PDBDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, namespace, name, "pdbs", "PodDisruptionBudget", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.PDBDetail, error) {
			return kubeclient.ApplyPDBYAML(ctx, c, namespace, name, in.YAML, in.DryRun)
		}, toModelPDBDetail)
}

// DeletePDB 删除指定 PDB。
func (s *ClusterService) DeletePDB(ctx context.Context, clusterID, namespace, name string) error {
	return s.deleteScopedResource(ctx, clusterID, namespace, name, "pdbs", "PodDisruptionBudget", "workloads.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeletePDB(ctx, c, namespace, name) })
}

// ---- R4.4: NetworkPolicy, IngressClass, EndpointSlice ----

// ListNetworkPolicies 查询命名空间（或 _all）下的 NetworkPolicy 分页列表。
func (s *ClusterService) ListNetworkPolicies(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.NetworkPolicyItem], error) {
	search := strings.ToLower(strings.TrimSpace(query.Search))
	return listNSResource(ctx, s, clusterID, namespace, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder,
		func(h *kubeclient.ClusterHandle) ([]kubeclient.NetworkPolicySummary, error) {
			return kubeclient.ListNetworkPolicies(ctx, h.Client(), namespace)
		},
		toModelNetworkPolicyItem, func(it model.NetworkPolicyItem) string { return it.Namespace },
		func(it model.NetworkPolicyItem) bool {
			return containsAnyFold(search, it.Name, it.Namespace, it.PodSelector)
		})
}

// GetNetworkPolicy 获取单个 NetworkPolicy 详情与 YAML。
func (s *ClusterService) GetNetworkPolicy(ctx context.Context, clusterID, namespace, name string) (model.NetworkPolicyDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.NetworkPolicyDetail, error) {
			return kubeclient.GetNetworkPolicy(ctx, c, namespace, name)
		}, toModelNetworkPolicyDetail)
}

// ApplyNetworkPolicyYAML 更新 NetworkPolicy YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyNetworkPolicyYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.NetworkPolicyDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, namespace, name, "networkpolicies", "NetworkPolicy", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.NetworkPolicyDetail, error) {
			return kubeclient.ApplyNetworkPolicyYAML(ctx, c, namespace, name, in.YAML, in.DryRun)
		}, toModelNetworkPolicyDetail)
}

// DeleteNetworkPolicy 删除指定 NetworkPolicy。
func (s *ClusterService) DeleteNetworkPolicy(ctx context.Context, clusterID, namespace, name string) error {
	return s.deleteScopedResource(ctx, clusterID, namespace, name, "networkpolicies", "NetworkPolicy", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteNetworkPolicy(ctx, c, namespace, name) })
}

// ListIngressClasses 查询集群级 IngressClass 分页列表。
func (s *ClusterService) ListIngressClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.IngressClassItem], error) {
	return listClusterResource(ctx, s, clusterID, query, kubeclient.ListIngressClasses, toModelIngressClassItem, func(it model.IngressClassItem, q string) bool {
		return containsAnyFold(q, it.Name, it.Controller)
	})
}

// GetIngressClass 获取单个 IngressClass 详情与 YAML。
func (s *ClusterService) GetIngressClass(ctx context.Context, clusterID, name string) (model.IngressClassDetail, error) {
	return getClusterResource(ctx, s, clusterID, func(c kubernetes.Interface) (kubeclient.IngressClassDetail, error) {
		return kubeclient.GetIngressClass(ctx, c, name)
	}, toModelIngressClassDetail)
}

// ApplyIngressClassYAML 更新 IngressClass YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyIngressClassYAML(ctx context.Context, clusterID, name string, in model.ResourceYAMLInput) (model.IngressClassDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, "", name, "ingressclasses", "IngressClass", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.IngressClassDetail, error) {
			return kubeclient.ApplyIngressClassYAML(ctx, c, name, in.YAML, in.DryRun)
		}, toModelIngressClassDetail)
}

// DeleteIngressClass 删除集群级 IngressClass。
func (s *ClusterService) DeleteIngressClass(ctx context.Context, clusterID, name string) error {
	return s.deleteScopedResource(ctx, clusterID, "", name, "ingressclasses", "IngressClass", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteIngressClass(ctx, c, name) })
}

// ListEndpointSlices 只读查询命名空间（或 _all）下的 EndpointSlice 分页列表。
func (s *ClusterService) ListEndpointSlices(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.EndpointSliceItem], error) {
	search := strings.ToLower(strings.TrimSpace(query.Search))
	return listNSResource(ctx, s, clusterID, namespace, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder,
		func(h *kubeclient.ClusterHandle) ([]kubeclient.EndpointSliceSummary, error) {
			return kubeclient.ListEndpointSlices(ctx, h.Client(), namespace)
		},
		toModelEndpointSliceItem, func(it model.EndpointSliceItem) string { return it.Namespace },
		func(it model.EndpointSliceItem) bool {
			return containsAnyFold(search, it.Name, it.Namespace, it.ServiceName, it.AddressType)
		})
}

// GetEndpointSlice 只读获取单个 EndpointSlice 详情与 YAML。
func (s *ClusterService) GetEndpointSlice(ctx context.Context, clusterID, namespace, name string) (model.EndpointSliceDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.EndpointSliceDetail, error) {
			return kubeclient.GetEndpointSlice(ctx, c, namespace, name)
		}, toModelEndpointSliceDetail)
}

// ---- R4.5: K8s Native RBAC ----

// ListServiceAccounts 查询命名空间（或 _all）下的 ServiceAccount 分页列表。
func (s *ClusterService) ListServiceAccounts(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ServiceAccountItem], error) {
	search := strings.ToLower(strings.TrimSpace(query.Search))
	return listNSResource(ctx, s, clusterID, namespace, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder,
		func(h *kubeclient.ClusterHandle) ([]kubeclient.ServiceAccountSummary, error) {
			return kubeclient.ListServiceAccounts(ctx, h.Client(), namespace)
		},
		toModelServiceAccountItem, func(it model.ServiceAccountItem) string { return it.Namespace },
		func(it model.ServiceAccountItem) bool {
			return containsAnyFold(search, it.Name, it.Namespace)
		})
}

// GetServiceAccount 获取单个 ServiceAccount 详情与 YAML。
func (s *ClusterService) GetServiceAccount(ctx context.Context, clusterID, namespace, name string) (model.ServiceAccountDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.ServiceAccountDetail, error) {
			return kubeclient.GetServiceAccount(ctx, c, namespace, name)
		}, toModelServiceAccountDetail)
}

// ApplyServiceAccountYAML 更新 ServiceAccount YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyServiceAccountYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.ServiceAccountDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, namespace, name, "serviceaccounts", "ServiceAccount", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.ServiceAccountDetail, error) {
			return kubeclient.ApplyServiceAccountYAML(ctx, c, namespace, name, in.YAML, in.DryRun)
		}, toModelServiceAccountDetail)
}

// DeleteServiceAccount 删除指定 ServiceAccount。
func (s *ClusterService) DeleteServiceAccount(ctx context.Context, clusterID, namespace, name string) error {
	return s.deleteScopedResource(ctx, clusterID, namespace, name, "serviceaccounts", "ServiceAccount", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteServiceAccount(ctx, c, namespace, name) })
}

// ListK8sRoles 查询命名空间（或 _all）下的 K8s Role 分页列表。
func (s *ClusterService) ListK8sRoles(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.K8sRoleItem], error) {
	search := strings.ToLower(strings.TrimSpace(query.Search))
	return listNSResource(ctx, s, clusterID, namespace, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder,
		func(h *kubeclient.ClusterHandle) ([]kubeclient.K8sRoleSummary, error) {
			return kubeclient.ListRoles(ctx, h.Client(), namespace)
		},
		toModelK8sRoleItem, func(it model.K8sRoleItem) string { return it.Namespace },
		func(it model.K8sRoleItem) bool {
			return containsAnyFold(search, it.Name, it.Namespace)
		})
}

// GetK8sRole 获取单个 K8s Role 详情与 YAML。
func (s *ClusterService) GetK8sRole(ctx context.Context, clusterID, namespace, name string) (model.K8sRoleDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.K8sRoleDetail, error) {
			return kubeclient.GetRole(ctx, c, namespace, name)
		}, toModelK8sRoleDetail)
}

// ApplyK8sRoleYAML 更新 K8s Role YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyK8sRoleYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.K8sRoleDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, namespace, name, "roles", "Role", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.K8sRoleDetail, error) {
			return kubeclient.ApplyRoleYAML(ctx, c, namespace, name, in.YAML, in.DryRun)
		}, toModelK8sRoleDetail)
}

// DeleteK8sRole 删除指定 K8s Role。
func (s *ClusterService) DeleteK8sRole(ctx context.Context, clusterID, namespace, name string) error {
	return s.deleteScopedResource(ctx, clusterID, namespace, name, "roles", "Role", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteRole(ctx, c, namespace, name) })
}

// ListK8sClusterRoles 查询集群级 ClusterRole 分页列表。
func (s *ClusterService) ListK8sClusterRoles(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.K8sRoleItem], error) {
	return listClusterResource(ctx, s, clusterID, query, kubeclient.ListClusterRoles, toModelK8sRoleItem, func(it model.K8sRoleItem, q string) bool {
		return containsAnyFold(q, it.Name)
	})
}

// GetK8sClusterRole 获取单个 ClusterRole 详情与 YAML。
func (s *ClusterService) GetK8sClusterRole(ctx context.Context, clusterID, name string) (model.K8sRoleDetail, error) {
	return getClusterResource(ctx, s, clusterID, func(c kubernetes.Interface) (kubeclient.K8sRoleDetail, error) {
		return kubeclient.GetClusterRole(ctx, c, name)
	}, toModelK8sRoleDetail)
}

// ApplyK8sClusterRoleYAML 更新 ClusterRole YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyK8sClusterRoleYAML(ctx context.Context, clusterID, name string, in model.ResourceYAMLInput) (model.K8sRoleDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, "", name, "clusterroles", "ClusterRole", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.K8sRoleDetail, error) {
			return kubeclient.ApplyClusterRoleYAML(ctx, c, name, in.YAML, in.DryRun)
		}, toModelK8sRoleDetail)
}

// DeleteK8sClusterRole 删除集群级 ClusterRole。
func (s *ClusterService) DeleteK8sClusterRole(ctx context.Context, clusterID, name string) error {
	return s.deleteScopedResource(ctx, clusterID, "", name, "clusterroles", "ClusterRole", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteClusterRole(ctx, c, name) })
}

// ListK8sRoleBindings 查询命名空间（或 _all）下的 RoleBinding 分页列表。
func (s *ClusterService) ListK8sRoleBindings(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.K8sRoleBindingItem], error) {
	search := strings.ToLower(strings.TrimSpace(query.Search))
	return listNSResource(ctx, s, clusterID, namespace, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder,
		func(h *kubeclient.ClusterHandle) ([]kubeclient.K8sRoleBindingSummary, error) {
			return kubeclient.ListRoleBindings(ctx, h.Client(), namespace)
		},
		toModelK8sRoleBindingItem, func(it model.K8sRoleBindingItem) string { return it.Namespace },
		func(it model.K8sRoleBindingItem) bool {
			return containsAnyFold(search, it.Name, it.Namespace, it.RoleRefName)
		})
}

// GetK8sRoleBinding 获取单个 RoleBinding 详情与 YAML。
func (s *ClusterService) GetK8sRoleBinding(ctx context.Context, clusterID, namespace, name string) (model.K8sRoleBindingDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.K8sRoleBindingDetail, error) {
			return kubeclient.GetRoleBinding(ctx, c, namespace, name)
		}, toModelK8sRoleBindingDetail)
}

// ApplyK8sRoleBindingYAML 更新 RoleBinding YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyK8sRoleBindingYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.K8sRoleBindingDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, namespace, name, "rolebindings", "RoleBinding", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.K8sRoleBindingDetail, error) {
			return kubeclient.ApplyRoleBindingYAML(ctx, c, namespace, name, in.YAML, in.DryRun)
		}, toModelK8sRoleBindingDetail)
}

// DeleteK8sRoleBinding 删除指定 RoleBinding。
func (s *ClusterService) DeleteK8sRoleBinding(ctx context.Context, clusterID, namespace, name string) error {
	return s.deleteScopedResource(ctx, clusterID, namespace, name, "rolebindings", "RoleBinding", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteRoleBinding(ctx, c, namespace, name) })
}

// ListK8sClusterRoleBindings 查询集群级 ClusterRoleBinding 分页列表。
func (s *ClusterService) ListK8sClusterRoleBindings(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.K8sRoleBindingItem], error) {
	return listClusterResource(ctx, s, clusterID, query, kubeclient.ListClusterRoleBindings, toModelK8sRoleBindingItem, func(it model.K8sRoleBindingItem, q string) bool {
		return containsAnyFold(q, it.Name, it.RoleRefName)
	})
}

// GetK8sClusterRoleBinding 获取单个 ClusterRoleBinding 详情与 YAML。
func (s *ClusterService) GetK8sClusterRoleBinding(ctx context.Context, clusterID, name string) (model.K8sRoleBindingDetail, error) {
	return getClusterResource(ctx, s, clusterID, func(c kubernetes.Interface) (kubeclient.K8sRoleBindingDetail, error) {
		return kubeclient.GetClusterRoleBinding(ctx, c, name)
	}, toModelK8sRoleBindingDetail)
}

// ApplyK8sClusterRoleBindingYAML 更新 ClusterRoleBinding YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyK8sClusterRoleBindingYAML(ctx context.Context, clusterID, name string, in model.ResourceYAMLInput) (model.K8sRoleBindingDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, "", name, "clusterrolebindings", "ClusterRoleBinding", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.K8sRoleBindingDetail, error) {
			return kubeclient.ApplyClusterRoleBindingYAML(ctx, c, name, in.YAML, in.DryRun)
		}, toModelK8sRoleBindingDetail)
}

// DeleteK8sClusterRoleBinding 删除集群级 ClusterRoleBinding。
func (s *ClusterService) DeleteK8sClusterRoleBinding(ctx context.Context, clusterID, name string) error {
	return s.deleteScopedResource(ctx, clusterID, "", name, "clusterrolebindings", "ClusterRoleBinding", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteClusterRoleBinding(ctx, c, name) })
}

// ---- R4.6: ReplicaSet, ResourceQuota, LimitRange, PriorityClass, RuntimeClass, Lease, Webhooks ----

// ListReplicaSets 查询命名空间（或 _all）下的 ReplicaSet 分页列表。
func (s *ClusterService) ListReplicaSets(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ReplicaSetItem], error) {
	search := strings.ToLower(strings.TrimSpace(query.Search))
	return listNSResource(ctx, s, clusterID, namespace, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder,
		func(h *kubeclient.ClusterHandle) ([]kubeclient.ReplicaSetSummary, error) {
			return kubeclient.ListReplicaSets(ctx, h.Client(), namespace)
		},
		toModelReplicaSetItem, func(it model.ReplicaSetItem) string { return it.Namespace },
		func(it model.ReplicaSetItem) bool {
			return containsAnyFold(search, it.Name, it.Namespace, it.OwnerName) || slicesContainsFold(it.Images, search)
		})
}

// GetReplicaSet 获取单个 ReplicaSet 详情与 YAML。
func (s *ClusterService) GetReplicaSet(ctx context.Context, clusterID, namespace, name string) (model.ReplicaSetDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.ReplicaSetDetail, error) {
			return kubeclient.GetReplicaSet(ctx, c, namespace, name)
		}, toModelReplicaSetDetail)
}

// ApplyReplicaSetYAML 更新 ReplicaSet YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyReplicaSetYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.ReplicaSetDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, namespace, name, "replicasets", "ReplicaSet", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.ReplicaSetDetail, error) {
			return kubeclient.ApplyReplicaSetYAML(ctx, c, namespace, name, in.YAML, in.DryRun)
		}, toModelReplicaSetDetail, kubeclient.CacheResourceReplicaSets)
}

// DeleteReplicaSet 删除指定 ReplicaSet。
func (s *ClusterService) DeleteReplicaSet(ctx context.Context, clusterID, namespace, name string) error {
	return s.deleteScopedResource(ctx, clusterID, namespace, name, "replicasets", "ReplicaSet", "workloads.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteReplicaSet(ctx, c, namespace, name) }, kubeclient.CacheResourceReplicaSets)
}

// ListResourceQuotas 查询命名空间（或 _all）下的 ResourceQuota 分页列表。
func (s *ClusterService) ListResourceQuotas(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ResourceQuotaItem], error) {
	search := strings.ToLower(strings.TrimSpace(query.Search))
	return listNSResource(ctx, s, clusterID, namespace, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder,
		func(h *kubeclient.ClusterHandle) ([]kubeclient.ResourceQuotaSummary, error) {
			return kubeclient.ListResourceQuotas(ctx, h.Client(), namespace)
		},
		toModelResourceQuotaItem, func(it model.ResourceQuotaItem) string { return it.Namespace },
		func(it model.ResourceQuotaItem) bool {
			return containsAnyFold(search, it.Name, it.Namespace)
		})
}

// GetResourceQuota 获取单个 ResourceQuota 详情与 YAML。
func (s *ClusterService) GetResourceQuota(ctx context.Context, clusterID, namespace, name string) (model.ResourceQuotaDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.ResourceQuotaDetail, error) {
			return kubeclient.GetResourceQuota(ctx, c, namespace, name)
		}, toModelResourceQuotaDetail)
}

// ApplyResourceQuotaYAML 更新 ResourceQuota YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyResourceQuotaYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.ResourceQuotaDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, namespace, name, "resourcequotas", "ResourceQuota", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.ResourceQuotaDetail, error) {
			return kubeclient.ApplyResourceQuotaYAML(ctx, c, namespace, name, in.YAML, in.DryRun)
		}, toModelResourceQuotaDetail, kubeclient.CacheResourceResourceQuotas)
}

// DeleteResourceQuota 删除指定 ResourceQuota。
func (s *ClusterService) DeleteResourceQuota(ctx context.Context, clusterID, namespace, name string) error {
	return s.deleteScopedResource(ctx, clusterID, namespace, name, "resourcequotas", "ResourceQuota", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteResourceQuota(ctx, c, namespace, name) }, kubeclient.CacheResourceResourceQuotas)
}

// ListLimitRanges 查询命名空间（或 _all）下的 LimitRange 分页列表。
func (s *ClusterService) ListLimitRanges(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.K8sLimitRangeItem], error) {
	search := strings.ToLower(strings.TrimSpace(query.Search))
	return listNSResource(ctx, s, clusterID, namespace, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder,
		func(h *kubeclient.ClusterHandle) ([]kubeclient.LimitRangeSummary, error) {
			return kubeclient.ListLimitRanges(ctx, h.Client(), namespace)
		},
		toModelLimitRangeItem, func(it model.K8sLimitRangeItem) string { return it.Namespace },
		func(it model.K8sLimitRangeItem) bool {
			return containsAnyFold(search, it.Name, it.Namespace)
		})
}

// GetLimitRange 获取单个 LimitRange 详情与 YAML。
func (s *ClusterService) GetLimitRange(ctx context.Context, clusterID, namespace, name string) (model.K8sLimitRangeDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.LimitRangeDetail, error) {
			return kubeclient.GetLimitRange(ctx, c, namespace, name)
		}, toModelLimitRangeDetail)
}

// ApplyLimitRangeYAML 更新 LimitRange YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyLimitRangeYAML(ctx context.Context, clusterID, namespace, name string, in model.ResourceYAMLInput) (model.K8sLimitRangeDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, namespace, name, "limitranges", "LimitRange", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.LimitRangeDetail, error) {
			return kubeclient.ApplyLimitRangeYAML(ctx, c, namespace, name, in.YAML, in.DryRun)
		}, toModelLimitRangeDetail)
}

// DeleteLimitRange 删除指定 LimitRange。
func (s *ClusterService) DeleteLimitRange(ctx context.Context, clusterID, namespace, name string) error {
	return s.deleteScopedResource(ctx, clusterID, namespace, name, "limitranges", "LimitRange", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteLimitRange(ctx, c, namespace, name) })
}

// ListPriorityClasses 查询集群级 PriorityClass 分页列表。
func (s *ClusterService) ListPriorityClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.PriorityClassItem], error) {
	return listClusterResource(ctx, s, clusterID, query, kubeclient.ListPriorityClasses, toModelPriorityClassItem, func(it model.PriorityClassItem, q string) bool {
		return containsAnyFold(q, it.Name, it.Description)
	})
}

// GetPriorityClass 获取单个 PriorityClass 详情与 YAML。
func (s *ClusterService) GetPriorityClass(ctx context.Context, clusterID, name string) (model.PriorityClassDetail, error) {
	return getClusterResource(ctx, s, clusterID, func(c kubernetes.Interface) (kubeclient.PriorityClassDetail, error) {
		return kubeclient.GetPriorityClass(ctx, c, name)
	}, toModelPriorityClassDetail)
}

// ApplyPriorityClassYAML 更新 PriorityClass YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyPriorityClassYAML(ctx context.Context, clusterID, name string, in model.ResourceYAMLInput) (model.PriorityClassDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, "", name, "priorityclasses", "PriorityClass", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.PriorityClassDetail, error) {
			return kubeclient.ApplyPriorityClassYAML(ctx, c, name, in.YAML, in.DryRun)
		}, toModelPriorityClassDetail)
}

// DeletePriorityClass 删除集群级 PriorityClass。
func (s *ClusterService) DeletePriorityClass(ctx context.Context, clusterID, name string) error {
	return s.deleteScopedResource(ctx, clusterID, "", name, "priorityclasses", "PriorityClass", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeletePriorityClass(ctx, c, name) })
}

// ListRuntimeClasses 查询集群级 RuntimeClass 分页列表。
func (s *ClusterService) ListRuntimeClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.RuntimeClassItem], error) {
	return listClusterResource(ctx, s, clusterID, query, kubeclient.ListRuntimeClasses, toModelRuntimeClassItem, func(it model.RuntimeClassItem, q string) bool {
		return containsAnyFold(q, it.Name, it.Handler)
	})
}

// GetRuntimeClass 获取单个 RuntimeClass 详情与 YAML。
func (s *ClusterService) GetRuntimeClass(ctx context.Context, clusterID, name string) (model.RuntimeClassDetail, error) {
	return getClusterResource(ctx, s, clusterID, func(c kubernetes.Interface) (kubeclient.RuntimeClassDetail, error) {
		return kubeclient.GetRuntimeClass(ctx, c, name)
	}, toModelRuntimeClassDetail)
}

// ApplyRuntimeClassYAML 更新 RuntimeClass YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyRuntimeClassYAML(ctx context.Context, clusterID, name string, in model.ResourceYAMLInput) (model.RuntimeClassDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, "", name, "runtimeclasses", "RuntimeClass", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.RuntimeClassDetail, error) {
			return kubeclient.ApplyRuntimeClassYAML(ctx, c, name, in.YAML, in.DryRun)
		}, toModelRuntimeClassDetail)
}

// DeleteRuntimeClass 删除集群级 RuntimeClass。
func (s *ClusterService) DeleteRuntimeClass(ctx context.Context, clusterID, name string) error {
	return s.deleteScopedResource(ctx, clusterID, "", name, "runtimeclasses", "RuntimeClass", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteRuntimeClass(ctx, c, name) })
}

// ListLeases 只读查询命名空间（或 _all）下的 Lease 分页列表。
func (s *ClusterService) ListLeases(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.LeaseItem], error) {
	search := strings.ToLower(strings.TrimSpace(query.Search))
	return listNSResource(ctx, s, clusterID, namespace, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder,
		func(h *kubeclient.ClusterHandle) ([]kubeclient.LeaseSummary, error) {
			return kubeclient.ListLeases(ctx, h.Client(), namespace)
		},
		toModelLeaseItem, func(it model.LeaseItem) string { return it.Namespace },
		func(it model.LeaseItem) bool {
			return containsAnyFold(search, it.Name, it.Namespace, it.HolderIdentity)
		})
}

// GetLease 只读获取单个 Lease 详情与 YAML。
func (s *ClusterService) GetLease(ctx context.Context, clusterID, namespace, name string) (model.LeaseDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.LeaseDetail, error) {
			return kubeclient.GetLease(ctx, c, namespace, name)
		}, toModelLeaseDetail)
}

// DeleteLease 删除指定 Lease。
func (s *ClusterService) DeleteLease(ctx context.Context, clusterID, namespace, name string) error {
	return s.deleteScopedResource(ctx, clusterID, namespace, name, "leases", "Lease", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteLease(ctx, c, namespace, name) })
}

// ListMutatingWebhooks 查询集群级 MutatingWebhookConfiguration 分页列表。
func (s *ClusterService) ListMutatingWebhooks(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.WebhookConfigurationItem], error) {
	return listClusterResource(ctx, s, clusterID, query, kubeclient.ListMutatingWebhooks, toModelWebhookConfigItem, func(it model.WebhookConfigurationItem, q string) bool {
		return containsAnyFold(q, it.Name)
	})
}

// GetMutatingWebhook 获取单个 MutatingWebhookConfiguration 详情与 YAML。
func (s *ClusterService) GetMutatingWebhook(ctx context.Context, clusterID, name string) (model.WebhookConfigurationDetail, error) {
	return getClusterResource(ctx, s, clusterID, func(c kubernetes.Interface) (kubeclient.WebhookConfigurationDetail, error) {
		return kubeclient.GetMutatingWebhook(ctx, c, name)
	}, toModelWebhookConfigDetail)
}

// ApplyMutatingWebhookYAML 更新 MutatingWebhookConfiguration YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyMutatingWebhookYAML(ctx context.Context, clusterID, name string, in model.ResourceYAMLInput) (model.WebhookConfigurationDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, "", name, "mutatingwebhookconfigurations", "MutatingWebhookConfiguration", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.WebhookConfigurationDetail, error) {
			return kubeclient.ApplyMutatingWebhookYAML(ctx, c, name, in.YAML, in.DryRun)
		}, toModelWebhookConfigDetail)
}

// DeleteMutatingWebhook 删除集群级 MutatingWebhookConfiguration。
func (s *ClusterService) DeleteMutatingWebhook(ctx context.Context, clusterID, name string) error {
	return s.deleteScopedResource(ctx, clusterID, "", name, "mutatingwebhookconfigurations", "MutatingWebhookConfiguration", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteMutatingWebhook(ctx, c, name) })
}

// ListValidatingWebhooks 查询集群级 ValidatingWebhookConfiguration 分页列表。
func (s *ClusterService) ListValidatingWebhooks(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.WebhookConfigurationItem], error) {
	return listClusterResource(ctx, s, clusterID, query, kubeclient.ListValidatingWebhooks, toModelWebhookConfigItem, func(it model.WebhookConfigurationItem, q string) bool {
		return containsAnyFold(q, it.Name)
	})
}

// GetValidatingWebhook 获取单个 ValidatingWebhookConfiguration 详情与 YAML。
func (s *ClusterService) GetValidatingWebhook(ctx context.Context, clusterID, name string) (model.WebhookConfigurationDetail, error) {
	return getClusterResource(ctx, s, clusterID, func(c kubernetes.Interface) (kubeclient.WebhookConfigurationDetail, error) {
		return kubeclient.GetValidatingWebhook(ctx, c, name)
	}, toModelWebhookConfigDetail)
}

// ApplyValidatingWebhookYAML 更新 ValidatingWebhookConfiguration YAML（支持 Dry-Run）。
func (s *ClusterService) ApplyValidatingWebhookYAML(ctx context.Context, clusterID, name string, in model.ResourceYAMLInput) (model.WebhookConfigurationDetail, error) {
	return applyYAMLDryRunAware(ctx, s, clusterID, "", name, "validatingwebhookconfigurations", "ValidatingWebhookConfiguration", in.DryRun,
		func(c kubernetes.Interface) (kubeclient.WebhookConfigurationDetail, error) {
			return kubeclient.ApplyValidatingWebhookYAML(ctx, c, name, in.YAML, in.DryRun)
		}, toModelWebhookConfigDetail)
}

// DeleteValidatingWebhook 删除集群级 ValidatingWebhookConfiguration。
func (s *ClusterService) DeleteValidatingWebhook(ctx context.Context, clusterID, name string) error {
	return s.deleteScopedResource(ctx, clusterID, "", name, "validatingwebhookconfigurations", "ValidatingWebhookConfiguration", "resources.delete",
		func(c kubernetes.Interface) error { return kubeclient.DeleteValidatingWebhook(ctx, c, name) })
}

// ---- Mappers ----

func toModelPVItem(p kubeclient.PVSummary) model.PVItem {
	m := model.PVItem(p)
	m.AccessModes, m.Labels = nonNilSlice(m.AccessModes), nonNilMap(m.Labels)
	return m
}
func toModelPVDetail(d kubeclient.PVDetail) model.PVDetail {
	return model.PVDetail{PVItem: toModelPVItem(d.PVSummary), MountOptions: nonNilSlice(d.MountOptions), SourceType: d.SourceType, Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}
func toModelVolumeSnapshotItem(v kubeclient.VolumeSnapshotSummary) model.VolumeSnapshotItem {
	m := model.VolumeSnapshotItem(v)
	m.Labels = nonNilMap(m.Labels)
	return m
}
func toModelVolumeSnapshotDetail(d kubeclient.VolumeSnapshotDetail) model.VolumeSnapshotDetail {
	return model.VolumeSnapshotDetail{VolumeSnapshotItem: toModelVolumeSnapshotItem(d.VolumeSnapshotSummary), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}
func toModelVolumeSnapshotClassItem(v kubeclient.VolumeSnapshotClassSummary) model.VolumeSnapshotClassItem {
	m := model.VolumeSnapshotClassItem(v)
	m.Labels = nonNilMap(m.Labels)
	return m
}
func toModelVolumeSnapshotClassDetail(d kubeclient.VolumeSnapshotClassDetail) model.VolumeSnapshotClassDetail {
	return model.VolumeSnapshotClassDetail{VolumeSnapshotClassItem: toModelVolumeSnapshotClassItem(d.VolumeSnapshotClassSummary), Parameters: nonNilMap(d.Parameters), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}
func toModelCSIDriverItem(c kubeclient.CSIDriverSummary) model.CSIDriverItem {
	m := model.CSIDriverItem(c)
	m.VolumeLifecycleModes, m.Labels = nonNilSlice(m.VolumeLifecycleModes), nonNilMap(m.Labels)
	return m
}
func toModelCSIDriverDetail(d kubeclient.CSIDriverDetail) model.CSIDriverDetail {
	return model.CSIDriverDetail{CSIDriverItem: toModelCSIDriverItem(d.CSIDriverSummary), RequiresRepublish: d.RequiresRepublish, SELinuxMount: d.SELinuxMount, Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}
func toModelHPAItem(h kubeclient.HPASummary) model.HPAItem {
	m := model.HPAItem(h)
	m.MetricsSummary, m.Labels = nonNilSlice(m.MetricsSummary), nonNilMap(m.Labels)
	return m
}
func toModelHPADetail(d kubeclient.HPADetail) model.HPADetail {
	return model.HPADetail{HPAItem: toModelHPAItem(d.HPASummary), Conditions: toModelConditions(d.Conditions), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}
func toModelPDBItem(p kubeclient.PDBSummary) model.PDBItem {
	m := model.PDBItem(p)
	m.Labels = nonNilMap(m.Labels)
	return m
}
func toModelPDBDetail(d kubeclient.PDBDetail) model.PDBDetail {
	return model.PDBDetail{PDBItem: toModelPDBItem(d.PDBSummary), UnhealthyPodEvictionPolicy: d.UnhealthyPodEvictionPolicy, Conditions: toModelConditions(d.Conditions), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}
func toModelNetworkPolicyItem(n kubeclient.NetworkPolicySummary) model.NetworkPolicyItem {
	m := model.NetworkPolicyItem(n)
	m.PolicyTypes, m.Labels = nonNilSlice(m.PolicyTypes), nonNilMap(m.Labels)
	return m
}
func toModelNetworkPolicyDetail(d kubeclient.NetworkPolicyDetail) model.NetworkPolicyDetail {
	mapRule := func(r kubeclient.NetworkPolicyRuleInfo) model.NetworkPolicyRuleInfo {
		return model.NetworkPolicyRuleInfo{Ports: nonNilSlice(r.Ports), Peers: nonNilSlice(r.Peers)}
	}
	return model.NetworkPolicyDetail{
		NetworkPolicyItem: toModelNetworkPolicyItem(d.NetworkPolicySummary),
		IngressRules:      mapSlice(d.IngressRules, mapRule),
		EgressRules:       mapSlice(d.EgressRules, mapRule),
		Annotations:       nonNilMap(d.Annotations),
		YAML:              d.YAML,
	}
}
func toModelIngressClassItem(c kubeclient.IngressClassSummary) model.IngressClassItem {
	m := model.IngressClassItem(c)
	m.Labels = nonNilMap(m.Labels)
	return m
}
func toModelIngressClassDetail(d kubeclient.IngressClassDetail) model.IngressClassDetail {
	return model.IngressClassDetail{IngressClassItem: toModelIngressClassItem(d.IngressClassSummary), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}
func toModelEndpointSliceItem(e kubeclient.EndpointSliceSummary) model.EndpointSliceItem {
	m := model.EndpointSliceItem(e)
	m.Ports, m.Labels = nonNilSlice(m.Ports), nonNilMap(m.Labels)
	return m
}
func toModelEndpointSliceDetail(d kubeclient.EndpointSliceDetail) model.EndpointSliceDetail {
	return model.EndpointSliceDetail{
		EndpointSliceItem: toModelEndpointSliceItem(d.EndpointSliceSummary),
		Endpoints: mapSlice(d.Endpoints, func(ep kubeclient.EndpointSliceEndpointInfo) model.EndpointSliceEndpointInfo {
			return model.EndpointSliceEndpointInfo{
				Addresses: nonNilSlice(ep.Addresses), Ready: ep.Ready, Serving: ep.Serving, Terminating: ep.Terminating,
				NodeName: ep.NodeName, Zone: ep.Zone, TargetKind: ep.TargetKind, TargetName: ep.TargetName,
			}
		}),
		Annotations: nonNilMap(d.Annotations), YAML: d.YAML,
	}
}
func toModelServiceAccountItem(sa kubeclient.ServiceAccountSummary) model.ServiceAccountItem {
	m := model.ServiceAccountItem(sa)
	m.ImagePullSecrets, m.Labels = nonNilSlice(m.ImagePullSecrets), nonNilMap(m.Labels)
	return m
}
func toModelServiceAccountDetail(d kubeclient.ServiceAccountDetail) model.ServiceAccountDetail {
	return model.ServiceAccountDetail{ServiceAccountItem: toModelServiceAccountItem(d.ServiceAccountSummary), SecretNames: nonNilSlice(d.SecretNames), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}
func toModelK8sRoleItem(r kubeclient.K8sRoleSummary) model.K8sRoleItem {
	m := model.K8sRoleItem(r)
	m.Labels = nonNilMap(m.Labels)
	return m
}
func toModelK8sRoleDetail(d kubeclient.K8sRoleDetail) model.K8sRoleDetail {
	return model.K8sRoleDetail{
		K8sRoleItem: toModelK8sRoleItem(d.K8sRoleSummary),
		Rules: mapSlice(d.Rules, func(r kubeclient.PolicyRuleSummary) model.PolicyRuleItem {
			return model.PolicyRuleItem{
				APIGroups: nonNilSlice(r.APIGroups), Resources: nonNilSlice(r.Resources),
				ResourceNames: nonNilSlice(r.ResourceNames), Verbs: nonNilSlice(r.Verbs), NonResourceURLs: nonNilSlice(r.NonResourceURLs),
			}
		}),
		AggregationLabels: nonNilSlice(d.AggregationLabels),
		Annotations:       nonNilMap(d.Annotations), YAML: d.YAML,
	}
}
func toModelK8sRoleBindingItem(rb kubeclient.K8sRoleBindingSummary) model.K8sRoleBindingItem {
	return model.K8sRoleBindingItem{
		Name: rb.Name, Namespace: rb.Namespace, RoleRefKind: rb.RoleRefKind, RoleRefName: rb.RoleRefName,
		SubjectsCount: rb.SubjectsCount,
		Subjects:      mapSlice(rb.Subjects, func(sub kubeclient.RBACSubjectSummary) model.RBACSubjectItem { return model.RBACSubjectItem(sub) }),
		Labels:        nonNilMap(rb.Labels), CreatedAt: rb.CreatedAt,
	}
}
func toModelK8sRoleBindingDetail(d kubeclient.K8sRoleBindingDetail) model.K8sRoleBindingDetail {
	return model.K8sRoleBindingDetail{K8sRoleBindingItem: toModelK8sRoleBindingItem(d.K8sRoleBindingSummary), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}
func toModelReplicaSetItem(r kubeclient.ReplicaSetSummary) model.ReplicaSetItem {
	m := model.ReplicaSetItem(r)
	m.Images, m.Labels = nonNilSlice(m.Images), nonNilMap(m.Labels)
	return m
}
func toModelReplicaSetDetail(d kubeclient.ReplicaSetDetail) model.ReplicaSetDetail {
	return model.ReplicaSetDetail{ReplicaSetItem: toModelReplicaSetItem(d.ReplicaSetSummary), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}
func toModelResourceQuotaItem(q kubeclient.ResourceQuotaSummary) model.ResourceQuotaItem {
	return model.ResourceQuotaItem{
		Name: q.Name, Namespace: q.Namespace, Scopes: nonNilSlice(q.Scopes), ItemsCount: q.ItemsCount,
		Entries: mapSlice(q.Entries, func(e kubeclient.ResourceQuotaItemEntry) model.ResourceQuotaEntry { return model.ResourceQuotaEntry(e) }),
		Labels:  nonNilMap(q.Labels), CreatedAt: q.CreatedAt,
	}
}
func toModelResourceQuotaDetail(d kubeclient.ResourceQuotaDetail) model.ResourceQuotaDetail {
	return model.ResourceQuotaDetail{ResourceQuotaItem: toModelResourceQuotaItem(d.ResourceQuotaSummary), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}
func toModelLimitRangeItem(l kubeclient.LimitRangeSummary) model.K8sLimitRangeItem {
	return model.K8sLimitRangeItem{
		Name: l.Name, Namespace: l.Namespace, LimitsCount: l.LimitsCount,
		Items: mapSlice(l.Items, func(it kubeclient.LimitRangeItemEntry) model.LimitRangeEntry { return model.LimitRangeEntry(it) }),
		Labels: nonNilMap(l.Labels), CreatedAt: l.CreatedAt,
	}
}
func toModelLimitRangeDetail(d kubeclient.LimitRangeDetail) model.K8sLimitRangeDetail {
	return model.K8sLimitRangeDetail{K8sLimitRangeItem: toModelLimitRangeItem(d.LimitRangeSummary), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}
func toModelPriorityClassItem(p kubeclient.PriorityClassSummary) model.PriorityClassItem {
	m := model.PriorityClassItem(p)
	m.Labels = nonNilMap(m.Labels)
	return m
}
func toModelPriorityClassDetail(d kubeclient.PriorityClassDetail) model.PriorityClassDetail {
	return model.PriorityClassDetail{PriorityClassItem: toModelPriorityClassItem(d.PriorityClassSummary), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}
func toModelRuntimeClassItem(r kubeclient.RuntimeClassSummary) model.RuntimeClassItem {
	m := model.RuntimeClassItem(r)
	m.NodeSelector, m.Labels = nonNilMap(m.NodeSelector), nonNilMap(m.Labels)
	return m
}
func toModelRuntimeClassDetail(d kubeclient.RuntimeClassDetail) model.RuntimeClassDetail {
	return model.RuntimeClassDetail{
		RuntimeClassItem: toModelRuntimeClassItem(d.RuntimeClassSummary),
		Tolerations:      mapSlice(d.Tolerations, func(t kubeclient.RuntimeClassToleration) model.RuntimeClassToleration { return model.RuntimeClassToleration(t) }),
		Annotations:      nonNilMap(d.Annotations), YAML: d.YAML,
	}
}
func toModelLeaseItem(l kubeclient.LeaseSummary) model.LeaseItem {
	m := model.LeaseItem(l)
	m.Labels = nonNilMap(m.Labels)
	return m
}
func toModelLeaseDetail(d kubeclient.LeaseDetail) model.LeaseDetail {
	return model.LeaseDetail{LeaseItem: toModelLeaseItem(d.LeaseSummary), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}
func toModelWebhookConfigItem(w kubeclient.WebhookConfigurationSummary) model.WebhookConfigurationItem {
	return model.WebhookConfigurationItem{
		Name: w.Name, Kind: w.Kind, WebhooksCount: w.WebhooksCount,
		Webhooks: mapSlice(w.Webhooks, func(e kubeclient.WebhookSummaryEntry) model.WebhookEntry {
			return model.WebhookEntry{
				Name: e.Name, ClientConfig: e.ClientConfig, FailurePolicy: e.FailurePolicy, SideEffects: e.SideEffects,
				AdmissionReviewVersions: nonNilSlice(e.AdmissionReviewVersions), TimeoutSeconds: e.TimeoutSeconds,
				RulesCount: e.RulesCount, Rules: nonNilSlice(e.Rules),
			}
		}),
		Labels: nonNilMap(w.Labels), CreatedAt: w.CreatedAt,
	}
}
func toModelWebhookConfigDetail(d kubeclient.WebhookConfigurationDetail) model.WebhookConfigurationDetail {
	return model.WebhookConfigurationDetail{WebhookConfigurationItem: toModelWebhookConfigItem(d.WebhookConfigurationSummary), Annotations: nonNilMap(d.Annotations), YAML: d.YAML}
}
