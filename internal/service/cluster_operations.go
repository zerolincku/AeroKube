package service

import (
	"context"
	"fmt"
	"io"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"

	"k8s.io/client-go/kubernetes"
)

// DeletePod 删除指定 Pod 并记录审计日志。
func (s *ClusterService) DeletePod(ctx context.Context, clusterID, namespace, podName string) error {
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return err
	}
	if err := kubeclient.DeletePod(ctx, client, namespace, podName); err != nil {
		return mapResourceErr(err)
	}
	_ = s.store.RecordAudit(ctx, "pods.delete", fmt.Sprintf("%s/%s/%s", cluster.Code, namespace, podName), map[string]any{
		"target_snapshot": map[string]any{
			"cluster":   cluster.Code,
			"namespace": namespace,
			"pod":       podName,
		},
	})
	return nil
}

// ListDeploymentRevisions 查询 Deployment 关联的历史 ReplicaSet 版本列表。
func (s *ClusterService) ListDeploymentRevisions(ctx context.Context, clusterID, namespace, name string) ([]model.DeploymentRevisionItem, error) {
	_, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	raw, err := kubeclient.ListDeploymentRevisions(ctx, client, namespace, name)
	if err != nil {
		return nil, mapResourceErr(err)
	}
	out := make([]model.DeploymentRevisionItem, 0, len(raw))
	for _, r := range raw {
		out = append(out, model.DeploymentRevisionItem{
			Revision:    r.Revision,
			ReplicaSet:  r.ReplicaSet,
			Images:      nonNilSlice(r.Images),
			Replicas:    r.Replicas,
			Ready:       r.Ready,
			Current:     r.Current,
			ChangeCause: r.ChangeCause,
			CreatedAt:   r.CreatedAt,
		})
	}
	return out, nil
}

// RollbackDeployment 将 Deployment 回滚到指定（或上一）历史版本并写入审计日志。
func (s *ClusterService) RollbackDeployment(ctx context.Context, clusterID, namespace, name string, input model.WorkloadRollbackInput) (model.WorkloadItem, error) {
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.WorkloadItem{}, err
	}
	updated, err := kubeclient.RollbackDeployment(ctx, client, namespace, name, input.Revision)
	if err != nil {
		return model.WorkloadItem{}, mapResourceErr(err)
	}
	_ = s.store.RecordAudit(ctx, "workloads.rollback", fmt.Sprintf("%s/%s/deployments/%s", cluster.Code, namespace, name), map[string]any{
		"target_snapshot": map[string]any{
			"cluster":   cluster.Code,
			"namespace": namespace,
			"name":      name,
			"revision":  input.Revision,
		},
	})
	return toModelWorkloadItem(updated), nil
}

// ApplyWorkloadYAML 在线更新工作负载 YAML 并记录操作审计。
func (s *ClusterService) ApplyWorkloadYAML(ctx context.Context, clusterID, namespace, kindRaw, name string, input model.ResourceYAMLInput) (model.WorkloadDetail, error) {
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.WorkloadDetail{}, mapResourceErr(err)
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.WorkloadDetail{}, err
	}
	detail, err := kubeclient.ApplyWorkloadYAML(ctx, client, kind, namespace, name, input.YAML)
	if err != nil {
		return model.WorkloadDetail{}, mapResourceErr(err)
	}
	_ = s.store.RecordAudit(ctx, "workloads.yaml.apply", fmt.Sprintf("%s/%s/%s/%s", cluster.Code, namespace, kind, name), map[string]any{
		"target_snapshot": map[string]any{
			"cluster":   cluster.Code,
			"namespace": namespace,
			"kind":      string(kind),
			"name":      name,
		},
	})
	containers := make([]model.WorkloadContainerSpec, 0, len(detail.Containers))
	for _, c := range detail.Containers {
		containers = append(containers, model.WorkloadContainerSpec{
			Name:          c.Name,
			Image:         c.Image,
			Ports:         nonNilSlice(c.Ports),
			Init:          c.Init,
			CPURequest:    c.CPURequest,
			CPULimit:      c.CPULimit,
			MemoryRequest: c.MemoryRequest,
			MemoryLimit:   c.MemoryLimit,
		})
	}
	return model.WorkloadDetail{
		WorkloadItem: toModelWorkloadItem(detail.WorkloadSummary),
		Annotations:  nonNilMap(detail.Annotations),
		Containers:   containers,
		Conditions:   toModelConditions(detail.Conditions),
		YAML:         detail.YAML,
	}, nil
}

// ExecPod 在指定 Pod 容器内启动交互式终端会话，并在进入时写入审计日志。
func (s *ClusterService) ExecPod(
	ctx context.Context,
	clusterID string,
	namespace string,
	podName string,
	container string,
	stdin io.Reader,
	stdout io.Writer,
	stderr io.Writer,
	resizeCh <-chan model.TerminalSize,
) error {
	cluster, err := s.store.GetByID(ctx, clusterID)
	if err != nil {
		return mapStoreErr(err)
	}
	if !cluster.Enabled || cluster.Status == "disabled" {
		return response.BadRequest("目标集群已停用，无法打开 Pod 终端", nil)
	}
	rawCfg, err := s.cipher.Decrypt(cluster.KubeconfigEncrypted)
	if err != nil {
		return response.Internal("解密集群凭证失败", err)
	}
	restCfg, _, err := kubeclient.ParseAndValidateKubeconfig(rawCfg, cluster.ProxyURL, cluster.InsecureSkipTLSVerify, 0)
	if err != nil {
		return mapKubeconfigErr(err)
	}
	client, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		return response.Internal("初始化 Kubernetes 客户端失败", err)
	}

	_ = s.store.RecordAudit(ctx, "pods.exec", fmt.Sprintf("%s/%s/%s", cluster.Code, namespace, podName), map[string]any{
		"target_snapshot": map[string]any{
			"cluster":   cluster.Code,
			"namespace": namespace,
			"pod":       podName,
			"container": container,
		},
	})

	var kubeResize chan kubeclient.TerminalSize
	if resizeCh != nil {
		kubeResize = make(chan kubeclient.TerminalSize, 8)
		go func() {
			defer close(kubeResize)
			for {
				select {
				case <-ctx.Done():
					return
				case sz, ok := <-resizeCh:
					if !ok {
						return
					}
					select {
					case kubeResize <- kubeclient.TerminalSize{Cols: sz.Cols, Rows: sz.Rows}:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
	}

	if err := kubeclient.ExecPod(ctx, restCfg, client, namespace, podName, container, nil, stdin, stdout, stderr, kubeResize); err != nil {
		return mapResourceErr(err)
	}
	return nil
}
