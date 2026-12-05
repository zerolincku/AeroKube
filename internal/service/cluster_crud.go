package service

import (
	"context"
	"fmt"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"

	apimeta "k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// DrainNode 执行节点安全排空（先 Cordon，再通过 Eviction API 逐一驱逐 Pod）并写入审计日志。
func (s *ClusterService) DrainNode(ctx context.Context, clusterID, nodeName string, input model.NodeDrainInput) (model.NodeDrainResult, error) {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return model.NodeDrainResult{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.NodeDrainResult{}, err
	}
	res, err := kubeclient.DrainNode(ctx, client, nodeName, kubeclient.DrainNodeOptions{
		IgnoreDaemonSets:   input.IgnoreDaemonSets,
		DeleteEmptyDirData: input.DeleteEmptyDirData,
		Force:              input.Force,
		GracePeriodSeconds: input.GracePeriodSeconds,
		TimeoutSeconds:     input.TimeoutSeconds,
	})
	if err != nil {
		return model.NodeDrainResult{}, mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceNodes, kubeclient.CacheResourcePods)
	failed := make([]model.NodeDrainPodFailure, 0, len(res.FailedPods))
	for _, f := range res.FailedPods {
		failed = append(failed, model.NodeDrainPodFailure{
			Namespace: f.Namespace,
			Name:      f.Name,
			Reason:    f.Reason,
		})
	}
	_ = s.store.RecordAudit(ctx, "clusters.node.drain", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
		"target_snapshot": map[string]any{
			"cluster":       cluster.Code,
			"node":          nodeName,
			"evicted_count": len(res.EvictedPods),
			"skipped_count": len(res.SkippedPods),
			"failed_count":  len(res.FailedPods),
		},
	})
	return model.NodeDrainResult{
		Node:        res.Node,
		Cordoned:    res.Cordoned,
		EvictedPods: nonNilSlice(res.EvictedPods),
		SkippedPods: nonNilSlice(res.SkippedPods),
		FailedPods:  failed,
	}, nil
}

// UpdateNodeMetadata 在线更新节点的 Labels 与 Taints 并写入审计日志。
func (s *ClusterService) UpdateNodeMetadata(ctx context.Context, clusterID, nodeName string, input model.NodeMetadataInput) (model.ClusterNode, error) {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return model.ClusterNode{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ClusterNode{}, err
	}
	var kubeTaints *[]kubeclient.NodeTaint
	if input.Taints != nil {
		list := make([]kubeclient.NodeTaint, 0, len(*input.Taints))
		for _, t := range *input.Taints {
			list = append(list, kubeclient.NodeTaint{Key: t.Key, Value: t.Value, Effect: t.Effect})
		}
		kubeTaints = &list
	}
	updated, err := kubeclient.UpdateNodeMetadata(ctx, client, nodeName, input.Labels, kubeTaints)
	if err != nil {
		return model.ClusterNode{}, mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceNodes)
	_ = s.store.RecordAudit(ctx, "clusters.node.update", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
		"target_snapshot": map[string]any{
			"cluster":      cluster.Code,
			"node":         nodeName,
			"taints_count": len(updated.Taints),
			"labels_count": len(updated.Labels),
		},
	})
	taints := make([]model.NodeTaint, 0, len(updated.Taints))
	for _, t := range updated.Taints {
		taints = append(taints, model.NodeTaint{Key: t.Key, Value: t.Value, Effect: t.Effect})
	}
	return model.ClusterNode{
		Name:                   updated.Name,
		Roles:                  nonNilSlice(updated.Roles),
		Status:                 updated.Status,
		Unschedulable:          updated.Unschedulable,
		Taints:                 taints,
		InternalIP:             updated.InternalIP,
		KubeletVersion:         updated.KubeletVersion,
		ContainerRuntime:       updated.ContainerRuntime,
		OSImage:                updated.OSImage,
		KernelVersion:          updated.KernelVersion,
		Architecture:           updated.Architecture,
		PodCount:               updated.PodCount,
		PodCapacity:            updated.PodCapacity,
		CPUCapacityMilli:       updated.CPUCapacityMilli,
		CPUAllocatableMilli:    updated.CPUAllocatableMilli,
		CPURequestedMilli:      updated.CPURequestedMilli,
		MemoryCapacityBytes:    updated.MemoryCapacityBytes,
		MemoryAllocatableBytes: updated.MemoryAllocatableBytes,
		MemoryRequestedBytes:   updated.MemoryRequestedBytes,
		Labels:                 nonNilMap(updated.Labels),
		CreatedAt:              updated.CreatedAt,
	}, nil
}

// requiredApplyPermission 根据资源的真实 GVK 与作用域（集群级/命名空间级）返回所需的细粒度 RBAC 权限码。
func requiredApplyPermission(gvk schema.GroupVersionKind, isClusterScoped bool) string {
	group := strings.ToLower(strings.TrimSpace(gvk.Group))
	kind := strings.ToLower(strings.TrimSpace(gvk.Kind))

	if group == "" {
		switch kind {
		case "secret":
			return "resources.secrets.write"
		case "namespace":
			return "namespaces.write"
		case "node", "persistentvolume", "serviceaccount":
			return "clusters.write"
		case "pod", "replicationcontroller":
			return "workloads.write"
		case "service", "configmap", "persistentvolumeclaim":
			return "resources.write"
		}
	}

	if group == "rbac.authorization.k8s.io" {
		return "clusters.write"
	}

	if isClusterScoped {
		switch {
		case group == "storage.k8s.io" && kind == "storageclass":
			return "resources.write"
		default:
			// 包含 ClusterRole/ClusterRoleBinding/MutatingWebhookConfiguration/ValidatingWebhookConfiguration/
			// CertificateSigningRequest/APIService/CustomResourceDefinition 及各类集群级 CRD
			return "clusters.write"
		}
	}

	switch group {
	case "apps", "batch", "autoscaling":
		return "workloads.write"
	case "policy":
		if kind == "poddisruptionbudget" {
			return "workloads.write"
		}
		return "resources.write"
	case "networking.k8s.io", "storage.k8s.io":
		return "resources.write"
	default:
		return "resources.write"
	}
}

// ApplyClusterYAML 通过 Server-Side Apply 执行多文档 YAML 创建/更新或 Dry-Run 预检（复用集群级 Discovery 缓存）。
// 所有文档均在解析真实 RESTMapping 后、提交任何写入前完成数据范围与细粒度 RBAC 权限全量预检。
func (s *ClusterService) ApplyClusterYAML(ctx context.Context, clusterID string, input model.ApplyYAMLInput) (model.ApplyYAMLResult, error) {
	scope, err := s.requireClusterRead(ctx, clusterID)
	if err != nil {
		return model.ApplyYAMLResult{}, err
	}
	cluster, handle, restCfg, err := s.activeClusterRestConfig(ctx, clusterID)
	if err != nil {
		return model.ApplyYAMLResult{}, err
	}

	actor, hasActor := model.UserFromContext(ctx)
	checkRBAC := s.authorizer != nil && hasActor && strings.TrimSpace(actor.UserID) != ""
	checkedPerms := make(map[string]bool)

	type userPermissionAuthorizer interface {
		AuthorizeUser(ctx context.Context, userID, permission string) error
	}

	validator := func(gvk schema.GroupVersionKind, mapping *apimeta.RESTMapping, ns string, _ *unstructured.Unstructured) error {
		isClusterScoped := mapping.Scope.Name() != apimeta.RESTScopeNameNamespace
		if !scope.Unrestricted {
			if isClusterScoped {
				if !scope.CanWriteCluster(clusterID) {
					return response.Forbidden("无权应用集群级资源 " + gvk.Kind)
				}
			} else if !scope.CanWriteNamespace(clusterID, ns) {
				return response.Forbidden(fmt.Sprintf("无权向命名空间 %q 应用资源 %s", ns, gvk.Kind))
			}
		}
		if checkRBAC {
			perm := requiredApplyPermission(gvk, isClusterScoped)
			if !checkedPerms[perm] {
				var authErr error
				if strings.TrimSpace(actor.SessionHash) == "" {
					if ua, ok := s.authorizer.(userPermissionAuthorizer); ok {
						authErr = ua.AuthorizeUser(ctx, actor.UserID, perm)
					} else {
						authErr = s.authorizer.Authorize(ctx, perm)
					}
				} else {
					authErr = s.authorizer.Authorize(ctx, perm)
				}
				if authErr != nil {
					return response.Forbidden(fmt.Sprintf("应用资源 %s 缺少所需权限 %s", gvk.Kind, perm))
				}
				checkedPerms[perm] = true
			}
		}
		return nil
	}

	res, err := handle.ApplyMultiDocYAMLWithValidator(ctx, restCfg, input.YAML, input.DefaultNamespace, input.DryRun, validator)
	if err != nil {
		return model.ApplyYAMLResult{}, mapResourceErr(err)
	}

	items := make([]model.ApplyYAMLItemResult, 0, len(res.Items))
	appliedRefs := make([]string, 0, len(res.Items))
	for _, it := range res.Items {
		items = append(items, model.ApplyYAMLItemResult{
			APIVersion: it.APIVersion,
			Kind:       it.Kind,
			Namespace:  it.Namespace,
			Name:       it.Name,
			Action:     it.Action,
		})
		if it.Namespace != "" {
			appliedRefs = append(appliedRefs, fmt.Sprintf("%s/%s/%s", it.Kind, it.Namespace, it.Name))
		} else {
			appliedRefs = append(appliedRefs, fmt.Sprintf("%s/%s", it.Kind, it.Name))
		}
	}

	if !input.DryRun {
		for _, it := range res.Items {
			if cacheRes := appliedCacheResources(it.Kind); len(cacheRes) > 0 {
				s.invalidateHandleCache(cluster, it.Namespace, cacheRes...)
			}
		}
		_ = s.store.RecordAudit(ctx, "resources.yaml.apply", cluster.Code, map[string]any{
			"target_snapshot": map[string]any{
				"cluster":   cluster.Code,
				"resources": appliedRefs,
			},
		})
	}

	return model.ApplyYAMLResult{
		DryRun: res.DryRun,
		Items:  items,
	}, nil
}

// DeleteWorkload 删除指定工作负载并记录审计日志。
func (s *ClusterService) DeleteWorkload(ctx context.Context, clusterID, namespace, kindRaw, name string) error {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return mapResourceErr(err)
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return err
	}
	if err := kubeclient.DeleteWorkload(ctx, client, kind, namespace, name); err != nil {
		return mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, workloadCacheResources(kind)...)
	_ = s.store.RecordAudit(ctx, "workloads.delete", fmt.Sprintf("%s/%s/%s/%s", cluster.Code, namespace, kind, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "kind": string(kind), "name": name},
	})
	return nil
}

// DeleteService 删除指定 Service 并记录审计。
func (s *ClusterService) DeleteService(ctx context.Context, clusterID, namespace, name string) error {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return err
	}
	if err := kubeclient.DeleteService(ctx, client, namespace, name); err != nil {
		return mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, kubeclient.CacheResourceServices)
	_ = s.store.RecordAudit(ctx, "resources.delete", fmt.Sprintf("%s/%s/services/%s", cluster.Code, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "kind": "Service", "name": name},
	})
	return nil
}

// DeleteIngress 删除指定 Ingress 并记录审计。
func (s *ClusterService) DeleteIngress(ctx context.Context, clusterID, namespace, name string) error {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return err
	}
	if err := kubeclient.DeleteIngress(ctx, client, namespace, name); err != nil {
		return mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, kubeclient.CacheResourceIngresses)
	_ = s.store.RecordAudit(ctx, "resources.delete", fmt.Sprintf("%s/%s/ingresses/%s", cluster.Code, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "kind": "Ingress", "name": name},
	})
	return nil
}

// DeleteConfigMap 删除指定 ConfigMap 并记录审计。
func (s *ClusterService) DeleteConfigMap(ctx context.Context, clusterID, namespace, name string) error {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return err
	}
	if err := kubeclient.DeleteConfigMap(ctx, client, namespace, name); err != nil {
		return mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, kubeclient.CacheResourceConfigMaps)
	_ = s.store.RecordAudit(ctx, "resources.delete", fmt.Sprintf("%s/%s/configmaps/%s", cluster.Code, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "kind": "ConfigMap", "name": name},
	})
	return nil
}

// DeleteSecret 删除指定 Secret 并记录审计。
func (s *ClusterService) DeleteSecret(ctx context.Context, clusterID, namespace, name string) error {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return err
	}
	if err := kubeclient.DeleteSecret(ctx, client, namespace, name); err != nil {
		return mapResourceErr(err)
	}
	_ = s.store.RecordAudit(ctx, "resources.delete", fmt.Sprintf("%s/%s/secrets/%s", cluster.Code, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "kind": "Secret", "name": name},
	})
	return nil
}

// DeletePVC 删除指定 PVC 并记录审计。
func (s *ClusterService) DeletePVC(ctx context.Context, clusterID, namespace, name string) error {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return err
	}
	if err := kubeclient.DeletePVC(ctx, client, namespace, name); err != nil {
		return mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, kubeclient.CacheResourcePVCs)
	_ = s.store.RecordAudit(ctx, "resources.delete", fmt.Sprintf("%s/%s/pvcs/%s", cluster.Code, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "kind": "PVC", "name": name},
	})
	return nil
}

// DeleteStorageClass 删除指定 StorageClass 并记录审计。
func (s *ClusterService) DeleteStorageClass(ctx context.Context, clusterID, name string) error {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return err
	}
	if err := kubeclient.DeleteStorageClass(ctx, client, name); err != nil {
		return mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceStorageClasses)
	_ = s.store.RecordAudit(ctx, "resources.delete", fmt.Sprintf("%s/storageclasses/%s", cluster.Code, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "kind": "StorageClass", "name": name},
	})
	return nil
}

// ApplyServiceYAML 在线更新 Service YAML 并记录审计。
func (s *ClusterService) ApplyServiceYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.ServiceDetail, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.ServiceDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ServiceDetail{}, err
	}
	detail, err := kubeclient.ApplyServiceYAML(ctx, client, namespace, name, input.YAML)
	if err != nil {
		return model.ServiceDetail{}, mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, kubeclient.CacheResourceServices)
	_ = s.store.RecordAudit(ctx, "resources.yaml.apply", fmt.Sprintf("%s/%s/services/%s", cluster.Code, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "kind": "Service", "name": name},
	})
	endpoints := make([]model.ServiceEndpointAddress, 0, len(detail.Endpoints))
	for _, ep := range detail.Endpoints {
		endpoints = append(endpoints, model.ServiceEndpointAddress{IP: ep.IP, NodeName: ep.NodeName, PodName: ep.PodName, Ready: ep.Ready})
	}
	return model.ServiceDetail{
		ServiceItem:     toModelServiceItem(detail.ServiceSummary),
		SessionAffinity: detail.SessionAffinity,
		Annotations:     nonNilMap(detail.Annotations),
		Endpoints:       endpoints,
		YAML:            detail.YAML,
	}, nil
}

// ApplyIngressYAML 在线更新 Ingress YAML 并记录审计。
func (s *ClusterService) ApplyIngressYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.IngressDetail, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.IngressDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.IngressDetail{}, err
	}
	detail, err := kubeclient.ApplyIngressYAML(ctx, client, namespace, name, input.YAML)
	if err != nil {
		return model.IngressDetail{}, mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, kubeclient.CacheResourceIngresses)
	_ = s.store.RecordAudit(ctx, "resources.yaml.apply", fmt.Sprintf("%s/%s/ingresses/%s", cluster.Code, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "kind": "Ingress", "name": name},
	})
	return model.IngressDetail{
		IngressItem: toModelIngressItem(detail.IngressSummary),
		TLSHosts:    nonNilSlice(detail.TLSHosts),
		Annotations: nonNilMap(detail.Annotations),
		YAML:        detail.YAML,
	}, nil
}

// ApplyConfigMapYAML 在线更新 ConfigMap YAML 并记录审计。
func (s *ClusterService) ApplyConfigMapYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.ConfigMapDetail, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.ConfigMapDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ConfigMapDetail{}, err
	}
	detail, err := kubeclient.ApplyConfigMapYAML(ctx, client, namespace, name, input.YAML)
	if err != nil {
		return model.ConfigMapDetail{}, mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, kubeclient.CacheResourceConfigMaps)
	_ = s.store.RecordAudit(ctx, "resources.yaml.apply", fmt.Sprintf("%s/%s/configmaps/%s", cluster.Code, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "kind": "ConfigMap", "name": name},
	})
	return model.ConfigMapDetail{
		ConfigMapItem: toModelConfigMapItem(detail.ConfigMapSummary),
		Annotations:   nonNilMap(detail.Annotations),
		Data:          nonNilMap(detail.Data),
		YAML:          detail.YAML,
	}, nil
}

// UpdateConfigMapData 可视化更新 ConfigMap 键值对并记录审计。
func (s *ClusterService) UpdateConfigMapData(ctx context.Context, clusterID, namespace, name string, input model.ResourceDataInput) (model.ConfigMapDetail, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.ConfigMapDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.ConfigMapDetail{}, err
	}
	detail, err := kubeclient.UpdateConfigMapData(ctx, client, namespace, name, input.Data)
	if err != nil {
		return model.ConfigMapDetail{}, mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, kubeclient.CacheResourceConfigMaps)
	_ = s.store.RecordAudit(ctx, "resources.config.update", fmt.Sprintf("%s/%s/configmaps/%s", cluster.Code, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "kind": "ConfigMap", "name": name, "keys_count": len(detail.Data)},
	})
	return model.ConfigMapDetail{
		ConfigMapItem: toModelConfigMapItem(detail.ConfigMapSummary),
		Annotations:   nonNilMap(detail.Annotations),
		Data:          nonNilMap(detail.Data),
		YAML:          detail.YAML,
	}, nil
}

// ApplySecretYAML 在线更新 Secret YAML 并记录审计。
func (s *ClusterService) ApplySecretYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.SecretDetail, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.SecretDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.SecretDetail{}, err
	}
	detail, err := kubeclient.ApplySecretYAML(ctx, client, namespace, name, input.YAML)
	if err != nil {
		return model.SecretDetail{}, mapResourceErr(err)
	}
	_ = s.store.RecordAudit(ctx, "resources.yaml.apply", fmt.Sprintf("%s/%s/secrets/%s", cluster.Code, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "kind": "Secret", "name": name},
	})
	return model.SecretDetail{
		SecretItem:  toModelSecretItem(detail.SecretSummary),
		Annotations: nonNilMap(detail.Annotations),
		YAML:        detail.YAML,
	}, nil
}

// UpdateSecretData 可视化更新 Secret 明文键值对并记录审计（不记录明文值）。
func (s *ClusterService) UpdateSecretData(ctx context.Context, clusterID, namespace, name string, input model.ResourceDataInput) (model.SecretDetail, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.SecretDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.SecretDetail{}, err
	}
	detail, err := kubeclient.UpdateSecretData(ctx, client, namespace, name, input.Data)
	if err != nil {
		return model.SecretDetail{}, mapResourceErr(err)
	}
	_ = s.store.RecordAudit(ctx, "resources.config.update", fmt.Sprintf("%s/%s/secrets/%s", cluster.Code, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "kind": "Secret", "name": name, "keys_count": detail.DataCount},
	})
	return model.SecretDetail{
		SecretItem:  toModelSecretItem(detail.SecretSummary),
		Annotations: nonNilMap(detail.Annotations),
		YAML:        detail.YAML,
	}, nil
}

// ApplyPVCYAML 在线更新 PVC YAML 并记录审计。
func (s *ClusterService) ApplyPVCYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.PVCDetail, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.PVCDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.PVCDetail{}, err
	}
	detail, err := kubeclient.ApplyPVCYAML(ctx, client, namespace, name, input.YAML)
	if err != nil {
		return model.PVCDetail{}, mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, kubeclient.CacheResourcePVCs)
	_ = s.store.RecordAudit(ctx, "resources.yaml.apply", fmt.Sprintf("%s/%s/pvcs/%s", cluster.Code, namespace, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "kind": "PVC", "name": name},
	})
	return model.PVCDetail{
		PVCItem:     toModelPVCItem(detail.PVCSummary),
		Annotations: nonNilMap(detail.Annotations),
		YAML:        detail.YAML,
	}, nil
}

// ApplyStorageClassYAML 在线更新 StorageClass YAML 并记录审计。
func (s *ClusterService) ApplyStorageClassYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.StorageClassDetail, error) {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return model.StorageClassDetail{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.StorageClassDetail{}, err
	}
	detail, err := kubeclient.ApplyStorageClassYAML(ctx, client, name, input.YAML)
	if err != nil {
		return model.StorageClassDetail{}, mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, "", kubeclient.CacheResourceStorageClasses)
	_ = s.store.RecordAudit(ctx, "resources.yaml.apply", fmt.Sprintf("%s/storageclasses/%s", cluster.Code, name), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "kind": "StorageClass", "name": name},
	})
	return model.StorageClassDetail{
		StorageClassItem: toModelStorageClassItem(detail.StorageClassSummary),
		Parameters:       nonNilMap(detail.Parameters),
		MountOptions:     nonNilSlice(detail.MountOptions),
		Annotations:      nonNilMap(detail.Annotations),
		YAML:             detail.YAML,
	}, nil
}
