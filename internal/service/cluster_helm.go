package service

import (
	"context"
	"fmt"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
)

// ListHelmReleases 查询命名空间（或 _all）下的 Helm Releases 分页列表（支持状态与名称检索）。
func (s *ClusterService) ListHelmReleases(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.HelmReleaseItem], error) {
	search, statusFilter := strings.ToLower(strings.TrimSpace(query.Search)), strings.ToLower(strings.TrimSpace(query.Status))
	return listNSResource(ctx, s, clusterID, namespace, query.Page, query.PageSize, 20, query.SortBy, query.SortOrder,
		func(h *kubeclient.ClusterHandle) ([]kubeclient.HelmReleaseSummary, error) {
			return kubeclient.ListHelmReleases(ctx, h.Client(), namespace)
		},
		toModelHelmReleaseItem, func(it model.HelmReleaseItem) string { return it.Namespace },
		func(it model.HelmReleaseItem) bool {
			return (statusFilter == "" || strings.ToLower(it.Status) == statusFilter) &&
				containsAnyFold(search, it.Name, it.Namespace, it.Chart, it.ChartVersion, it.AppVersion)
		})
}

// GetHelmRelease 获取指定 Helm Release 的当前版本详情、Values 与 Manifest。
func (s *ClusterService) GetHelmRelease(ctx context.Context, clusterID, namespace, releaseName string) (model.HelmReleaseDetail, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) (kubeclient.HelmReleaseDetail, error) {
			return kubeclient.GetHelmRelease(ctx, c, namespace, releaseName)
		}, toModelHelmReleaseDetail)
}

// GetHelmReleaseHistory 获取指定 Helm Release 的历史修订列表。
func (s *ClusterService) GetHelmReleaseHistory(ctx context.Context, clusterID, namespace, releaseName string) ([]model.HelmReleaseRevisionItem, error) {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return nil, err
	}
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	items, err := kubeclient.GetHelmReleaseHistory(ctx, client, namespace, releaseName)
	if err != nil {
		return nil, mapExtendedErr(err)
	}
	return mapSlice(items, func(it kubeclient.HelmReleaseRevisionItem) model.HelmReleaseRevisionItem {
		return model.HelmReleaseRevisionItem(it)
	}), nil
}

func (s *ClusterService) helmManifestValidator(ctx context.Context, clusterID string, scope UserDataScope) kubeclient.HelmTargetValidator {
	actor, hasActor := model.UserFromContext(ctx)
	checkRBAC := s.authorizer != nil && hasActor && strings.TrimSpace(actor.UserID) != ""
	checkedPerms := make(map[string]bool)
	type userPermAuth interface {
		AuthorizeUser(context.Context, string, string) error
	}
	return func(gvk schema.GroupVersionKind, targetNS string, clusterScoped bool) error {
		if !scope.Unrestricted {
			if clusterScoped && !scope.CanWriteCluster(clusterID) {
				return response.Forbidden("无权操作集群级资源 " + gvk.Kind)
			}
			if !clusterScoped && !scope.CanWriteNamespace(clusterID, targetNS) {
				return response.Forbidden(fmt.Sprintf("无权在命名空间 %q 操作资源 %s", targetNS, gvk.Kind))
			}
		}
		if perm := requiredApplyPermission(gvk, clusterScoped); checkRBAC && !checkedPerms[perm] {
			var authErr error
			if ua, ok := s.authorizer.(userPermAuth); strings.TrimSpace(actor.SessionHash) == "" && ok {
				authErr = ua.AuthorizeUser(ctx, actor.UserID, perm)
			} else {
				authErr = s.authorizer.Authorize(ctx, perm)
			}
			if authErr != nil {
				return response.Forbidden(fmt.Sprintf("操作资源 %s 缺少所需权限 %s", gvk.Kind, perm))
			}
			checkedPerms[perm] = true
		}
		return nil
	}
}

// RollbackHelmRelease 回滚指定 Helm Release 到目标历史版本（逐文档校验命名空间范围与 per-GVK 权限）并记录审计日志。
func (s *ClusterService) RollbackHelmRelease(ctx context.Context, clusterID, namespace, releaseName string, in model.HelmReleaseRollbackInput) (model.HelmReleaseDetail, error) {
	scope, err := s.requireScope(ctx, func(sc UserDataScope) bool { return sc.CanWriteNamespace(clusterID, namespace) }, fmt.Sprintf("无权修改命名空间 %q 的资源数据", namespace))
	if err != nil {
		return model.HelmReleaseDetail{}, err
	}
	cluster, handle, restCfg, err := s.activeClusterRestConfig(ctx, clusterID)
	if err != nil {
		return model.HelmReleaseDetail{}, err
	}
	dyn, err := handle.DynamicClient(restCfg)
	if err != nil {
		return model.HelmReleaseDetail{}, mapExtendedErr(err)
	}
	detail, err := kubeclient.RollbackHelmRelease(ctx, handle.Client(), dyn, nil, namespace, releaseName, in.Revision, s.helmManifestValidator(ctx, clusterID, scope))
	if err != nil {
		return model.HelmReleaseDetail{}, mapExtendedErr(err)
	}
	s.auditResource(ctx, "helm.release.rollback", cluster.Code, namespace, "helm-releases", "HelmRelease", releaseName, map[string]any{
		"target_revision": in.Revision,
		"new_revision":    detail.Revision,
	})
	return toModelHelmReleaseDetail(detail), nil
}

// UninstallHelmRelease 卸载指定 Helm Release（逐文档校验命名空间范围与 per-GVK 权限，清理 Manifest 资源与 Release 存储记录）并写入审计日志。
func (s *ClusterService) UninstallHelmRelease(ctx context.Context, clusterID, namespace, releaseName string) error {
	scope, err := s.requireScope(ctx, func(sc UserDataScope) bool { return sc.CanWriteNamespace(clusterID, namespace) }, fmt.Sprintf("无权修改命名空间 %q 的资源数据", namespace))
	if err != nil {
		return err
	}
	cluster, handle, restCfg, err := s.activeClusterRestConfig(ctx, clusterID)
	if err != nil {
		return err
	}
	dyn, err := handle.DynamicClient(restCfg)
	if err != nil {
		return mapExtendedErr(err)
	}
	if err := kubeclient.UninstallHelmRelease(ctx, handle.Client(), dyn, nil, namespace, releaseName, s.helmManifestValidator(ctx, clusterID, scope)); err != nil {
		return mapExtendedErr(err)
	}
	s.auditResource(ctx, "helm.release.uninstall", cluster.Code, namespace, "helm-releases", "HelmRelease", releaseName, nil)
	return nil
}

func toModelHelmReleaseItem(r kubeclient.HelmReleaseSummary) model.HelmReleaseItem {
	return model.HelmReleaseItem(r)
}

func toModelHelmReleaseDetail(d kubeclient.HelmReleaseDetail) model.HelmReleaseDetail {
	return model.HelmReleaseDetail{
		HelmReleaseItem:   toModelHelmReleaseItem(d.HelmReleaseSummary),
		FirstDeployed:     d.FirstDeployed,
		Notes:             d.Notes,
		ValuesYAML:        d.ValuesYAML,
		DefaultValuesYAML: d.DefaultValuesYAML,
		Manifest:          d.Manifest,
		Resources: mapSlice(d.Resources, func(r kubeclient.HelmReleaseResourceRef) model.HelmReleaseResourceRef {
			return model.HelmReleaseResourceRef(r)
		}),
		HistoryCount: d.HistoryCount,
	}
}
