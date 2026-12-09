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
	"aero-kube/internal/repository"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"
	"aero-kube/pkg/sshclient"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	k8sexec "k8s.io/client-go/util/exec"
)

// NodeSSHProfileStore 定义节点加密 SSH 配置的可选持久化接口。
type NodeSSHProfileStore interface {
	GetNodeSSHProfile(ctx context.Context, clusterID, nodeName string) (model.NodeSSHProfileRecord, error)
	UpsertNodeSSHProfile(ctx context.Context, rec model.NodeSSHProfileRecord) error
	DeleteNodeSSHProfile(ctx context.Context, clusterID, nodeName string) error
}

// DeletePod 删除指定 Pod 并记录审计日志。
func (s *ClusterService) DeletePod(ctx context.Context, clusterID, namespace, podName string) error {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return err
	}
	if err := kubeclient.DeletePod(ctx, client, namespace, podName); err != nil {
		return mapResourceErr(err)
	}
	s.invalidateHandleCache(cluster, namespace, kubeclient.CacheResourcePods)
	_ = s.store.RecordAudit(ctx, "pods.delete", fmt.Sprintf("%s/%s/%s", cluster.Code, namespace, podName), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "pod": podName},
	})
	return nil
}

// ListDeploymentRevisions 查询 Deployment 关联的历史 ReplicaSet 版本列表。
func (s *ClusterService) ListDeploymentRevisions(ctx context.Context, clusterID, namespace, name string) ([]model.DeploymentRevisionItem, error) {
	return getScopedResource(ctx, s, clusterID, namespace,
		func(c kubernetes.Interface) ([]kubeclient.DeploymentRevision, error) {
			return kubeclient.ListDeploymentRevisions(ctx, c, namespace, name)
		},
		func(raw []kubeclient.DeploymentRevision) []model.DeploymentRevisionItem {
			return mapSlice(raw, func(r kubeclient.DeploymentRevision) model.DeploymentRevisionItem {
				m := model.DeploymentRevisionItem(r)
				m.Images = nonNilSlice(m.Images)
				return m
			})
		})
}

// RollbackDeployment 将 Deployment 回滚到指定（或上一）历史版本并写入审计日志。
func (s *ClusterService) RollbackDeployment(ctx context.Context, clusterID, namespace, name string, input model.WorkloadRollbackInput) (model.WorkloadItem, error) {
	return applyScopedResource(ctx, s, clusterID, namespace, name, "deployments", "deployments", "workloads.rollback",
		func(c kubernetes.Interface) (kubeclient.WorkloadSummary, map[string]any, error) {
			u, err := kubeclient.RollbackDeployment(ctx, c, namespace, name, input.Revision)
			return u, map[string]any{"revision": input.Revision}, err
		}, toModelWorkloadItem, workloadCacheResources(kubeclient.WorkloadKindDeployments)...)
}

// ApplyWorkloadYAML 在线更新工作负载 YAML 并记录操作审计。
func (s *ClusterService) ApplyWorkloadYAML(ctx context.Context, clusterID, namespace, kindRaw, name string, input model.ResourceYAMLInput) (model.WorkloadDetail, error) {
	kind, err := kubeclient.NormalizeWorkloadKind(kindRaw)
	if err != nil {
		return model.WorkloadDetail{}, mapResourceErr(err)
	}
	return applyScopedResource(ctx, s, clusterID, namespace, name, string(kind), string(kind), "workloads.yaml.apply",
		func(c kubernetes.Interface) (kubeclient.WorkloadDetail, map[string]any, error) {
			d, err := kubeclient.ApplyWorkloadYAML(ctx, c, kind, namespace, name, input.YAML)
			return d, nil, err
		}, toModelWorkloadDetail, workloadCacheResources(kind)...)
}

// StreamPodLogs 通过长连接客户端持续拉取 Pod 实时日志流（Follow=true）。
func (s *ClusterService) StreamPodLogs(ctx context.Context, clusterID, namespace, podName string, q model.PodLogsQuery, onLine func(line string) error) error {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return err
	}
	_, _, client, err := s.activeClusterWatchClients(ctx, clusterID, "目标集群已停用，无法打开实时日志流")
	if err != nil {
		return err
	}
	if err := kubeclient.StreamPodLogs(ctx, client, namespace, podName, kubeclient.PodLogsParams{
		Container: q.Container, TailLines: q.TailLines, Timestamps: q.Timestamps, Previous: q.Previous, SinceSeconds: q.SinceSeconds,
	}, onLine); err != nil {
		return mapResourceErr(err)
	}
	return nil
}

func resolvePodExecShell(shell string) ([]string, error) {
	switch s := strings.TrimSpace(shell); s {
	case "", "auto":
		return nil, nil
	case "/bin/bash", "/bin/sh", "/bin/ash", "/bin/zsh":
		return []string{s}, nil
	default:
		return nil, response.BadRequest("不支持的终端 Shell 类型，仅允许 auto、/bin/bash、/bin/sh、/bin/ash、/bin/zsh", nil)
	}
}

// ExecPod 在指定 Pod 容器内启动交互式终端会话，并在进入时写入审计日志。
func (s *ClusterService) ExecPod(ctx context.Context, clusterID, namespace, podName, container, shell string, stdin io.Reader, stdout, stderr io.Writer, resizeCh <-chan model.TerminalSize) error {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	command, err := resolvePodExecShell(shell)
	if err != nil {
		return err
	}
	cluster, restCfg, client, err := s.activeClusterWatchClients(ctx, clusterID, "目标集群已停用，无法打开 Pod 终端")
	if err != nil {
		return err
	}
	_ = s.store.RecordAudit(ctx, "pods.exec", fmt.Sprintf("%s/%s/%s", cluster.Code, namespace, podName), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "pod": podName, "container": container, "shell": shell},
	})
	kubeResize, stopResize := bridgeResizeChan(ctx, resizeCh, func(sz model.TerminalSize) kubeclient.TerminalSize { return kubeclient.TerminalSize(sz) })
	defer stopResize()
	if err := kubeclient.ExecPod(ctx, restCfg, client, namespace, podName, container, command, stdin, stdout, stderr, kubeResize); err != nil {
		return mapResourceErr(err)
	}
	return nil
}

// GetNodeSSHProfile 返回该节点已记住的 SSH 连接元数据（绝不回显密码或私钥）。
func (s *ClusterService) GetNodeSSHProfile(ctx context.Context, clusterID, nodeName string) (model.NodeSSHProfile, error) {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return model.NodeSSHProfile{}, err
	}
	if _, _, err := s.activeClusterClient(ctx, clusterID); err != nil {
		return model.NodeSSHProfile{}, err
	}
	def := model.NodeSSHProfile{Port: 22, Username: "root", AuthType: "password"}
	store, ok := s.store.(NodeSSHProfileStore)
	if !ok {
		return def, nil
	}
	rec, err := store.GetNodeSSHProfile(ctx, clusterID, nodeName)
	if errors.Is(err, repository.ErrNodeSSHProfileNotFound) {
		return def, nil
	}
	if err != nil {
		return model.NodeSSHProfile{}, response.Internal("读取节点 SSH 配置失败", err)
	}
	return model.NodeSSHProfile{
		Saved: true, Host: rec.Host, Port: rec.Port, Username: rec.Username, AuthType: rec.AuthType,
		HasSecret: rec.SecretEncrypted != "", HasPassphrase: rec.PassphraseEncrypted != "", HostKeyFingerprint: rec.HostKeyFingerprint,
	}, nil
}

// DeleteNodeSSHProfile 清除指定节点已保存的加密 SSH 凭证。
func (s *ClusterService) DeleteNodeSSHProfile(ctx context.Context, clusterID, nodeName string) error {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return err
	}
	cluster, _, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return err
	}
	store, ok := s.store.(NodeSSHProfileStore)
	if !ok {
		return nil
	}
	if err := store.DeleteNodeSSHProfile(ctx, clusterID, nodeName); err != nil {
		return response.Internal("清除节点 SSH 配置失败", err)
	}
	_ = s.store.RecordAudit(ctx, "clusters.node.ssh.profile.delete", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "node": nodeName},
	})
	return nil
}

func resolveNodeIP(node *corev1.Node) string {
	for _, want := range []corev1.NodeAddressType{corev1.NodeInternalIP, corev1.NodeExternalIP} {
		for _, addr := range node.Status.Addresses {
			if addr.Type == want && addr.Address != "" {
				return addr.Address
			}
		}
	}
	return ""
}

func (s *ClusterService) encryptB64(plain string) (string, error) {
	enc, err := s.cipher.Encrypt([]byte(plain))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(enc), nil
}

func (s *ClusterService) decryptB64(encoded string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	dec, err := s.cipher.Decrypt(raw)
	if err != nil {
		return "", err
	}
	return string(dec), nil
}

func (s *ClusterService) decryptSavedSSHSecret(rec model.NodeSSHProfileRecord) (authType, password, privateKey, passphrase string, err error) {
	dec, err := s.decryptB64(rec.SecretEncrypted)
	if err != nil {
		return "", "", "", "", response.Internal("解密已保存 SSH 凭证失败", err)
	}
	if rec.AuthType != "key" {
		return "password", dec, "", "", nil
	}
	if rec.PassphraseEncrypted != "" {
		passphrase, _ = s.decryptB64(rec.PassphraseEncrypted)
	}
	return "key", "", dec, passphrase, nil
}

// SSHNode 支持自定义主机 IP（缺省回退节点 InternalIP）与加密记忆凭证直连建立 SSH PTY 会话。
func (s *ClusterService) SSHNode(ctx context.Context, clusterID, nodeName string, input model.NodeSSHInput, stdin io.Reader, stdout, stderr io.Writer, resizeCh <-chan model.TerminalSize) error {
	if err := s.requireClusterWrite(ctx, clusterID); err != nil {
		return err
	}
	cluster, client, err := s.activeClusterClient(ctx, clusterID)
	if err != nil {
		return err
	}
	node, err := client.CoreV1().Nodes().Get(ctx, nodeName, metav1.GetOptions{})
	if err != nil {
		return mapK8sAPIErr(err)
	}
	hostIP := firstNonEmpty(input.Host, resolveNodeIP(node))
	if hostIP == "" {
		return response.BadRequest("请输入有效的 SSH 主机 IP，或检查节点 InternalIP 上报", nil)
	}
	port := input.Port
	if port <= 0 {
		port = 22
	}
	username, authType := firstNonEmpty(input.Username, "root"), strings.TrimSpace(input.AuthType)
	if authType != "key" {
		if strings.TrimSpace(input.PrivateKey) != "" {
			authType = "key"
		} else {
			authType = "password"
		}
	}
	password, privateKey, passphrase := input.Password, input.PrivateKey, input.Passphrase
	profileStore, hasProfileStore := s.store.(NodeSSHProfileStore)
	var existingRec model.NodeSSHProfileRecord
	hasExisting := false
	if hasProfileStore {
		if rec, recErr := profileStore.GetNodeSSHProfile(ctx, clusterID, nodeName); recErr == nil {
			existingRec, hasExisting = rec, true
		}
	}
	if password == "" && strings.TrimSpace(privateKey) == "" && input.UseSavedSecret && hasExisting && existingRec.SecretEncrypted != "" {
		var savedPass string
		authType, password, privateKey, savedPass, err = s.decryptSavedSSHSecret(existingRec)
		if err != nil {
			return err
		}
		if passphrase == "" {
			passphrase = savedPass
		}
	}
	var pendingProfile model.NodeSSHProfileRecord
	hasPending := false
	if input.Remember && hasProfileStore {
		var secretEnc, passEnc string
		switch {
		case authType == "key" && strings.TrimSpace(privateKey) != "":
			if secretEnc, err = s.encryptB64(privateKey); err != nil {
				return response.Internal("加密 SSH 私钥失败", err)
			}
			if passphrase != "" {
				if passEnc, err = s.encryptB64(passphrase); err != nil {
					return response.Internal("加密私钥口令失败", err)
				}
			}
		case authType == "password" && password != "":
			if secretEnc, err = s.encryptB64(password); err != nil {
				return response.Internal("加密 SSH 密码失败", err)
			}
		case hasExisting:
			secretEnc, passEnc = existingRec.SecretEncrypted, existingRec.PassphraseEncrypted
		}
		pendingProfile = model.NodeSSHProfileRecord{
			ClusterID: clusterID, NodeName: nodeName, Host: hostIP, Port: port,
			Username: username, AuthType: authType, SecretEncrypted: secretEnc, PassphraseEncrypted: passEnc,
		}
		if hasExisting && existingRec.Host == hostIP && existingRec.Port == port {
			pendingProfile.HostKeyFingerprint = existingRec.HostKeyFingerprint
		}
		hasPending = true
	}
	_ = s.store.RecordAudit(ctx, "clusters.node.ssh", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
		"target_snapshot": map[string]any{"cluster": cluster.Code, "node": nodeName, "host": hostIP, "port": port, "username": username, "auth_type": authType},
	})
	sshResize, stopResize := bridgeResizeChan(ctx, resizeCh, func(sz model.TerminalSize) sshclient.TerminalSize { return sshclient.TerminalSize(sz) })
	defer stopResize()

	expectedFP, observedFP := "", ""
	if hasExisting && existingRec.Host == hostIP && existingRec.Port == port {
		expectedFP = existingRec.HostKeyFingerprint
	}
	var onConnected func()
	if hasProfileStore && (hasPending || (hasExisting && expectedFP == "")) {
		onConnected = func() {
			rec := existingRec
			if hasPending {
				rec = pendingProfile
			} else if observedFP == "" {
				return
			}
			if rec.HostKeyFingerprint == "" && observedFP != "" {
				rec.HostKeyFingerprint = observedFP
			}
			_ = profileStore.UpsertNodeSSHProfile(ctx, rec)
		}
	}
	return sshclient.StartShell(ctx, sshclient.Config{
		Host: hostIP, Port: port, Username: username, Password: password, PrivateKey: privateKey, Passphrase: passphrase,
		ExpectedHostKeyFingerprint: expectedFP, OnConnected: onConnected, Cols: input.Cols, Rows: input.Rows,
		OnHostKey: func(fp string) {
			if fp != "" {
				observedFP = fp
			}
		},
	}, stdin, stdout, stderr, sshResize)
}

func bridgeResizeChan[T any](ctx context.Context, src <-chan model.TerminalSize, conv func(model.TerminalSize) T) (chan T, func()) {
	if src == nil {
		return nil, func() {}
	}
	bCtx, cancel := context.WithCancel(ctx)
	dst := make(chan T, 8)
	go func() {
		defer close(dst)
		for {
			select {
			case <-bCtx.Done():
				return
			case sz, ok := <-src:
				if !ok {
					return
				}
				select {
				case dst <- conv(sz):
				case <-bCtx.Done():
					return
				}
			}
		}
	}()
	return dst, cancel
}

// ---- Remote Files & Non-Interactive Command Exec ----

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
			hostIP = resolveNodeIP(node)
		}
	}
	if hostIP == "" {
		return model.Cluster{}, sshclient.Config{}, response.BadRequest("无法解析目标节点的 SSH 主机地址", nil)
	}
	_, password, privateKey, passphrase, err := s.decryptSavedSSHSecret(rec)
	if err != nil {
		return model.Cluster{}, sshclient.Config{}, err
	}
	cfg := sshclient.Config{
		Host: hostIP, Port: rec.Port, Username: firstNonEmpty(rec.Username, "root"),
		Password: password, PrivateKey: privateKey, Passphrase: passphrase,
		ExpectedHostKeyFingerprint: rec.HostKeyFingerprint, Timeout: 15 * time.Second,
	}
	if cfg.Port <= 0 {
		cfg.Port = 22
	}
	if err := cfg.Validate(); err != nil {
		return model.Cluster{}, sshclient.Config{}, response.BadRequest(err.Error(), nil)
	}
	return cluster, cfg, nil
}

func clampExecTimeout(sec int) time.Duration {
	if sec <= 0 {
		sec = 60
	}
	return time.Duration(min(sec, 300)) * time.Second
}

func (s *ClusterService) resolvePodExecClient(ctx context.Context, clusterID, namespace string) (model.Cluster, *rest.Config, kubernetes.Interface, error) {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.Cluster{}, nil, nil, err
	}
	return s.activeClusterWatchClients(ctx, clusterID, "目标集群已停用，无法操作容器文件")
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
	return model.RemoteFileListResult{Path: cleaned, Items: mapSlice(entries, func(e sshclient.FileEntry) model.RemoteFileEntry { return model.RemoteFileEntry(e) })}, nil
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
		"target_snapshot": map[string]any{"cluster": cluster.Code, "node": nodeName, "path": destPath, "size": size},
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
		"target_snapshot": map[string]any{"cluster": cluster.Code, "node": nodeName, "path": cleaned},
	})
	return path.Base(cleaned), nil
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
	return model.RemoteFileListResult{Path: cleaned, Items: mapSlice(entries, func(e kubeclient.PodFileEntry) model.RemoteFileEntry { return model.RemoteFileEntry(e) })}, nil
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
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "pod": podName, "container": container, "path": destPath, "size": size},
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
		"target_snapshot": map[string]any{"cluster": cluster.Code, "namespace": namespace, "pod": podName, "container": container, "path": cleaned},
	})
	return path.Base(cleaned), nil
}

// ExecNodeSSHCommand 使用已保存的节点 SSH 凭证在宿主机执行单条非交互命令（受 nodes.ssh 权限保护并记录审计）。
func (s *ClusterService) ExecNodeSSHCommand(ctx context.Context, clusterID, nodeName, command string, timeoutSeconds int) (model.RemoteCommandResult, error) {
	cluster, cfg, err := s.resolveSavedNodeSSHConfig(ctx, clusterID, nodeName)
	if err != nil {
		return model.RemoteCommandResult{}, err
	}
	execCtx, cancel := context.WithTimeout(ctx, clampExecTimeout(timeoutSeconds))
	defer cancel()
	res, execErr := sshclient.ExecCommand(execCtx, cfg, command)
	audit := map[string]any{"cluster_id": cluster.ID, "node_name": nodeName, "host": cfg.Host, "username": cfg.Username, "command": command}
	if execErr != nil {
		audit["error"] = execErr.Error()
		_ = s.store.RecordAudit(ctx, "clusters.node.ssh.exec", fmt.Sprintf("%s/%s", cluster.Code, nodeName), audit)
		return model.RemoteCommandResult{}, response.BadRequest("节点 SSH 命令执行失败: "+execErr.Error(), nil)
	}
	audit["exit_code"] = res.ExitCode
	_ = s.store.RecordAudit(ctx, "clusters.node.ssh.exec", fmt.Sprintf("%s/%s", cluster.Code, nodeName), audit)
	return model.RemoteCommandResult{
		Target:  fmt.Sprintf("%s@%s:%d (%s)", cfg.Username, cfg.Host, cfg.Port, nodeName),
		Command: command, ExitCode: res.ExitCode, Stdout: res.Stdout, Stderr: res.Stderr, Truncated: res.Truncated,
	}, nil
}

// ExecPodCommand 在指定 Pod 容器内执行单条非交互命令（受 pods.exec 权限保护并记录审计）。
func (s *ClusterService) ExecPodCommand(ctx context.Context, clusterID, namespace, podName, container, command string, timeoutSeconds int) (model.RemoteCommandResult, error) {
	cluster, restCfg, client, err := s.resolvePodExecClient(ctx, clusterID, namespace)
	if err != nil {
		return model.RemoteCommandResult{}, err
	}
	execCtx, cancel := context.WithTimeout(ctx, clampExecTimeout(timeoutSeconds))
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
		"cluster_id": cluster.ID, "namespace": namespace, "pod_name": podName, "container": resolvedContainer, "command": command, "exit_code": exitCode,
	})
	return model.RemoteCommandResult{
		Target: fmt.Sprintf("%s/%s", namespace, podName), Container: resolvedContainer,
		Command: command, ExitCode: exitCode, Stdout: stdout, Stderr: stderr, Truncated: truncated,
	}, nil
}
