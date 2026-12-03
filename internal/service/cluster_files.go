package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"aero-kube/internal/model"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"
	"aero-kube/pkg/sshclient"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	k8sexec "k8s.io/client-go/util/exec"
)

func (s *ClusterService) resolveSavedNodeSSHConfig(ctx context.Context, clusterID, nodeName string) (model.Cluster, sshclient.Config, error) {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return model.Cluster{}, sshclient.Config{}, err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return model.Cluster{}, sshclient.Config{}, err
	}
	profileStore, ok := s.store.(NodeSSHProfileStore)
	if !ok {
		return model.Cluster{}, sshclient.Config{}, response.BadRequest("当前存储未启用节点 SSH 凭证管理", nil)
	}
	rec, err := profileStore.GetNodeSSHProfile(ctx, clusterID, nodeName)
	if err != nil || rec.SecretEncrypted == "" {
		return model.Cluster{}, sshclient.Config{}, response.BadRequest("请先在 WebSSH 终端中勾选「记住连接信息」并成功连接一次，再使用文件传输功能", nil)
	}

	hostIP := strings.TrimSpace(rec.Host)
	if hostIP == "" {
		if node, nErr := client.CoreV1().Nodes().Get(ctx, nodeName, metav1.GetOptions{}); nErr == nil {
			for _, addr := range node.Status.Addresses {
				if addr.Type == "InternalIP" && addr.Address != "" {
					hostIP = addr.Address
					break
				}
			}
			if hostIP == "" {
				for _, addr := range node.Status.Addresses {
					if addr.Type == "ExternalIP" && addr.Address != "" {
						hostIP = addr.Address
						break
					}
				}
			}
		}
	}
	if hostIP == "" {
		return model.Cluster{}, sshclient.Config{}, response.BadRequest("无法解析目标节点的 SSH 主机地址", nil)
	}

	rawSecret, b64Err := base64.StdEncoding.DecodeString(rec.SecretEncrypted)
	if b64Err != nil {
		return model.Cluster{}, sshclient.Config{}, response.Internal("解码已保存 SSH 凭证失败", b64Err)
	}
	decryptedSecret, decErr := s.cipher.Decrypt(rawSecret)
	if decErr != nil {
		return model.Cluster{}, sshclient.Config{}, response.Internal("解密已保存 SSH 凭证失败", decErr)
	}

	cfg := sshclient.Config{
		Host:                       hostIP,
		Port:                       rec.Port,
		Username:                   rec.Username,
		ExpectedHostKeyFingerprint: rec.HostKeyFingerprint,
		Timeout:                    15 * time.Second,
	}
	if cfg.Port <= 0 {
		cfg.Port = 22
	}
	if strings.TrimSpace(cfg.Username) == "" {
		cfg.Username = "root"
	}
	if rec.AuthType == "key" {
		cfg.PrivateKey = string(decryptedSecret)
		if rec.PassphraseEncrypted != "" {
			if rawPass, pErr := base64.StdEncoding.DecodeString(rec.PassphraseEncrypted); pErr == nil {
				if decPass, dErr := s.cipher.Decrypt(rawPass); dErr == nil {
					cfg.Passphrase = string(decPass)
				}
			}
		}
	} else {
		cfg.Password = string(decryptedSecret)
	}
	if err := cfg.Validate(); err != nil {
		return model.Cluster{}, sshclient.Config{}, response.BadRequest(err.Error(), nil)
	}
	return cluster, cfg, nil
}

// ListNodeSSHFiles 列出目标节点指定目录下的文件列表。
func (s *ClusterService) ListNodeSSHFiles(ctx context.Context, clusterID, nodeName, dirPath string) (model.RemoteFileListResult, error) {
	_, cfg, err := s.resolveSavedNodeSSHConfig(ctx, clusterID, nodeName)
	if err != nil {
		return model.RemoteFileListResult{}, err
	}
	cleaned, entries, err := sshclient.ListFiles(ctx, cfg, dirPath)
	if err != nil {
		return model.RemoteFileListResult{}, response.BadRequest(err.Error(), nil)
	}
	items := make([]model.RemoteFileEntry, 0, len(entries))
	for _, e := range entries {
		items = append(items, model.RemoteFileEntry{
			Name:      e.Name,
			Path:      e.Path,
			Mode:      e.Mode,
			Size:      e.Size,
			ModTime:   e.ModTime,
			IsDir:     e.IsDir,
			IsSymlink: e.IsSymlink,
		})
	}
	return model.RemoteFileListResult{Path: cleaned, Items: items}, nil
}

// UploadNodeSSHFile 流式上传文件到目标节点指定目录并写入审计日志。
func (s *ClusterService) UploadNodeSSHFile(ctx context.Context, clusterID, nodeName, destDir, fileName string, reader io.Reader, size int64) (model.RemoteFileUploadResult, error) {
	cluster, cfg, err := s.resolveSavedNodeSSHConfig(ctx, clusterID, nodeName)
	if err != nil {
		return model.RemoteFileUploadResult{}, err
	}
	destPath, err := sshclient.UploadFile(ctx, cfg, destDir, fileName, reader)
	if err != nil {
		return model.RemoteFileUploadResult{}, response.BadRequest(err.Error(), nil)
	}
	_ = s.store.RecordAudit(ctx, "nodes.ssh.file.upload", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
		"target_snapshot": map[string]any{
			"cluster": cluster.Code,
			"node":    nodeName,
			"path":    destPath,
			"size":    size,
		},
	})
	return model.RemoteFileUploadResult{Path: destPath, Size: size}, nil
}

// DownloadNodeSSHFile 从目标节点流式下载指定文件并写入审计日志。
func (s *ClusterService) DownloadNodeSSHFile(ctx context.Context, clusterID, nodeName, filePath string, writer io.Writer) (string, error) {
	cluster, cfg, err := s.resolveSavedNodeSSHConfig(ctx, clusterID, nodeName)
	if err != nil {
		return "", err
	}
	cleaned := sshclient.CleanRemotePath(filePath)
	if err := sshclient.DownloadFile(ctx, cfg, cleaned, writer); err != nil {
		return "", response.BadRequest(err.Error(), nil)
	}
	_ = s.store.RecordAudit(ctx, "nodes.ssh.file.download", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
		"target_snapshot": map[string]any{
			"cluster": cluster.Code,
			"node":    nodeName,
			"path":    cleaned,
		},
	})
	return path.Base(cleaned), nil
}

func (s *ClusterService) resolvePodExecClient(ctx context.Context, clusterID, namespace string) (model.Cluster, *rest.Config, kubernetes.Interface, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.Cluster{}, nil, nil, err
	}
	cluster, err := s.store.GetByID(ctx, clusterID)
	if err != nil {
		return model.Cluster{}, nil, nil, mapStoreErr(err)
	}
	if !cluster.Enabled || cluster.Status == "disabled" {
		return model.Cluster{}, nil, nil, response.BadRequest("目标集群已停用，无法操作容器文件", nil)
	}
	rawCfg, err := s.cipher.Decrypt(cluster.KubeconfigEncrypted)
	if err != nil {
		return model.Cluster{}, nil, nil, response.Internal("解密集群凭证失败", err)
	}
	restCfg, _, err := kubeclient.ParseAndValidateKubeconfig(rawCfg, cluster.ProxyURL, cluster.InsecureSkipTLSVerify, 0)
	if err != nil {
		return model.Cluster{}, nil, nil, mapKubeconfigErr(err)
	}
	client, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		return model.Cluster{}, nil, nil, response.Internal("初始化 Kubernetes 客户端失败", err)
	}
	return cluster, restCfg, client, nil
}

// ListPodFiles 列出指定 Pod 容器内的目录文件列表。
func (s *ClusterService) ListPodFiles(ctx context.Context, clusterID, namespace, podName, container, dirPath string) (model.RemoteFileListResult, error) {
	_, restCfg, client, err := s.resolvePodExecClient(ctx, clusterID, namespace)
	if err != nil {
		return model.RemoteFileListResult{}, err
	}
	cleaned, entries, err := kubeclient.ListPodFiles(ctx, restCfg, client, namespace, podName, container, dirPath)
	if err != nil {
		return model.RemoteFileListResult{}, response.BadRequest(err.Error(), nil)
	}
	items := make([]model.RemoteFileEntry, 0, len(entries))
	for _, e := range entries {
		items = append(items, model.RemoteFileEntry{
			Name:      e.Name,
			Path:      e.Path,
			Mode:      e.Mode,
			Size:      e.Size,
			ModTime:   e.ModTime,
			IsDir:     e.IsDir,
			IsSymlink: e.IsSymlink,
		})
	}
	return model.RemoteFileListResult{Path: cleaned, Items: items}, nil
}

// UploadPodFile 流式上传文件到指定 Pod 容器目录并写入审计日志。
func (s *ClusterService) UploadPodFile(ctx context.Context, clusterID, namespace, podName, container, destDir, fileName string, reader io.Reader, size int64) (model.RemoteFileUploadResult, error) {
	cluster, restCfg, client, err := s.resolvePodExecClient(ctx, clusterID, namespace)
	if err != nil {
		return model.RemoteFileUploadResult{}, err
	}
	destPath, err := kubeclient.UploadPodFile(ctx, restCfg, client, namespace, podName, container, destDir, fileName, reader)
	if err != nil {
		return model.RemoteFileUploadResult{}, response.BadRequest(err.Error(), nil)
	}
	_ = s.store.RecordAudit(ctx, "pods.file.upload", fmt.Sprintf("%s/%s/%s", cluster.Code, namespace, podName), map[string]any{
		"target_snapshot": map[string]any{
			"cluster":   cluster.Code,
			"namespace": namespace,
			"pod":       podName,
			"container": container,
			"path":      destPath,
			"size":      size,
		},
	})
	return model.RemoteFileUploadResult{Path: destPath, Size: size}, nil
}

// DownloadPodFile 流式下载指定 Pod 容器内的普通文件并写入审计日志。
func (s *ClusterService) DownloadPodFile(ctx context.Context, clusterID, namespace, podName, container, filePath string, writer io.Writer) (string, error) {
	cluster, restCfg, client, err := s.resolvePodExecClient(ctx, clusterID, namespace)
	if err != nil {
		return "", err
	}
	cleaned := sshclient.CleanRemotePath(filePath)
	if err := kubeclient.DownloadPodFile(ctx, restCfg, client, namespace, podName, container, cleaned, writer); err != nil {
		return "", response.BadRequest(err.Error(), nil)
	}
	_ = s.store.RecordAudit(ctx, "pods.file.download", fmt.Sprintf("%s/%s/%s", cluster.Code, namespace, podName), map[string]any{
		"target_snapshot": map[string]any{
			"cluster":   cluster.Code,
			"namespace": namespace,
			"pod":       podName,
			"container": container,
			"path":      cleaned,
		},
	})
	return path.Base(cleaned), nil
}

// ExecNodeSSHCommand 使用已保存的节点 SSH 凭证在宿主机执行单条非交互命令（受 nodes.ssh 权限保护并记录审计）。
func (s *ClusterService) ExecNodeSSHCommand(ctx context.Context, clusterID, nodeName, command string, timeoutSeconds int) (model.RemoteCommandResult, error) {
	cluster, cfg, err := s.resolveSavedNodeSSHConfig(ctx, clusterID, nodeName)
	if err != nil {
		return model.RemoteCommandResult{}, err
	}
	if timeoutSeconds <= 0 {
		timeoutSeconds = 60
	}
	if timeoutSeconds > 300 {
		timeoutSeconds = 300
	}
	execCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSeconds)*time.Second)
	defer cancel()

	res, execErr := sshclient.ExecCommand(execCtx, cfg, command)
	if execErr != nil {
		_ = s.store.RecordAudit(ctx, "clusters.node.ssh.exec", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
			"cluster_id": cluster.ID,
			"node_name":  nodeName,
			"host":       cfg.Host,
			"username":   cfg.Username,
			"command":    command,
			"error":      execErr.Error(),
		})
		return model.RemoteCommandResult{}, response.BadRequest("节点 SSH 命令执行失败: "+execErr.Error(), nil)
	}
	_ = s.store.RecordAudit(ctx, "clusters.node.ssh.exec", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
		"cluster_id": cluster.ID,
		"node_name":  nodeName,
		"host":       cfg.Host,
		"username":   cfg.Username,
		"command":    command,
		"exit_code":  res.ExitCode,
	})
	return model.RemoteCommandResult{
		Target:    fmt.Sprintf("%s@%s:%d (%s)", cfg.Username, cfg.Host, cfg.Port, nodeName),
		Command:   command,
		ExitCode:  res.ExitCode,
		Stdout:    res.Stdout,
		Stderr:    res.Stderr,
		Truncated: res.Truncated,
	}, nil
}

// ExecPodCommand 在指定 Pod 容器内执行单条非交互命令（受 pods.exec 权限保护并记录审计）。
func (s *ClusterService) ExecPodCommand(ctx context.Context, clusterID, namespace, podName, container, command string, timeoutSeconds int) (model.RemoteCommandResult, error) {
	cluster, restCfg, client, err := s.resolvePodExecClient(ctx, clusterID, namespace)
	if err != nil {
		return model.RemoteCommandResult{}, err
	}
	if timeoutSeconds <= 0 {
		timeoutSeconds = 60
	}
	if timeoutSeconds > 300 {
		timeoutSeconds = 300
	}
	execCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSeconds)*time.Second)
	defer cancel()

	resolvedContainer, stdout, stderr, truncated, execErr := kubeclient.ExecPodCommand(execCtx, restCfg, client, namespace, podName, container, command)
	exitCode := 0
	if execErr != nil {
		var codeExitErr k8sexec.CodeExitError
		var exitErr k8sexec.ExitError
		switch {
		case errors.As(execErr, &codeExitErr):
			exitCode = codeExitErr.ExitStatus()
		case errors.As(execErr, &exitErr):
			exitCode = exitErr.ExitStatus()
		default:
			exitCode = 1
		}
		if stderr == "" {
			stderr = execErr.Error()
		}
	}
	_ = s.store.RecordAudit(ctx, "pods.exec.command", fmt.Sprintf("%s/%s/%s", cluster.Code, namespace, podName), map[string]any{
		"cluster_id": cluster.ID,
		"namespace":  namespace,
		"pod_name":   podName,
		"container":  resolvedContainer,
		"command":    command,
		"exit_code":  exitCode,
	})
	return model.RemoteCommandResult{
		Target:    fmt.Sprintf("%s/%s", namespace, podName),
		Container: resolvedContainer,
		Command:   command,
		ExitCode:  exitCode,
		Stdout:    stdout,
		Stderr:    stderr,
		Truncated: truncated,
	}, nil
}
