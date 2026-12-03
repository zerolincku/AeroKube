package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/response"
	"aero-kube/pkg/kubeclient"
	"aero-kube/pkg/sshclient"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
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
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return nil, err
	}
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
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.WorkloadItem{}, err
	}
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
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return model.WorkloadDetail{}, err
	}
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

// StreamPodLogs 通过长连接客户端持续拉取 Pod 实时日志流（Follow=true）。
func (s *ClusterService) StreamPodLogs(
	ctx context.Context,
	clusterID string,
	namespace string,
	podName string,
	query model.PodLogsQuery,
	onLine func(line string) error,
) error {
	if _, err := s.requireNamespaceRead(ctx, clusterID, namespace); err != nil {
		return err
	}
	cluster, err := s.store.GetByID(ctx, clusterID)
	if err != nil {
		return mapStoreErr(err)
	}
	if !cluster.Enabled || cluster.Status == "disabled" {
		return response.BadRequest("目标集群已停用，无法打开实时日志流", nil)
	}
	rawCfg, err := s.cipher.Decrypt(cluster.KubeconfigEncrypted)
	if err != nil {
		return response.Internal("解密集群凭证失败", err)
	}
	// 日志长流不能设置短 HTTP Client Timeout，否则 15s 后会被主动切断
	restCfg, _, err := kubeclient.ParseAndValidateKubeconfig(rawCfg, cluster.ProxyURL, cluster.InsecureSkipTLSVerify, 0)
	if err != nil {
		return mapKubeconfigErr(err)
	}
	client, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		return response.Internal("初始化 Kubernetes 客户端失败", err)
	}
	if err := kubeclient.StreamPodLogs(ctx, client, namespace, podName, kubeclient.PodLogsParams{
		Container:    query.Container,
		TailLines:    query.TailLines,
		Timestamps:   query.Timestamps,
		Previous:     query.Previous,
		SinceSeconds: query.SinceSeconds,
	}, onLine); err != nil {
		return mapResourceErr(err)
	}
	return nil
}

// resolvePodExecShell 将前端传入的 shell 参数映射到白名单命令，防止任意命令注入。
func resolvePodExecShell(shell string) ([]string, error) {
	switch strings.TrimSpace(shell) {
	case "", "auto":
		return nil, nil
	case "/bin/bash":
		return []string{"/bin/bash"}, nil
	case "/bin/sh":
		return []string{"/bin/sh"}, nil
	case "/bin/ash":
		return []string{"/bin/ash"}, nil
	case "/bin/zsh":
		return []string{"/bin/zsh"}, nil
	default:
		return nil, response.BadRequest("不支持的终端 Shell 类型，仅允许 auto、/bin/bash、/bin/sh、/bin/ash、/bin/zsh", nil)
	}
}

// ExecPod 在指定 Pod 容器内启动交互式终端会话，并在进入时写入审计日志。
func (s *ClusterService) ExecPod(
	ctx context.Context,
	clusterID string,
	namespace string,
	podName string,
	container string,
	shell string,
	stdin io.Reader,
	stdout io.Writer,
	stderr io.Writer,
	resizeCh <-chan model.TerminalSize,
) error {
	if err := s.requireNamespaceWrite(ctx, clusterID, namespace); err != nil {
		return err
	}
	command, err := resolvePodExecShell(shell)
	if err != nil {
		return err
	}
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
			"shell":     shell,
		},
	})

	resizeCtx, cancelResize := context.WithCancel(ctx)
	defer cancelResize()
	var kubeResize chan kubeclient.TerminalSize
	if resizeCh != nil {
		kubeResize = make(chan kubeclient.TerminalSize, 8)
		go func() {
			defer close(kubeResize)
			for {
				select {
				case <-resizeCtx.Done():
					return
				case sz, ok := <-resizeCh:
					if !ok {
						return
					}
					select {
					case kubeResize <- kubeclient.TerminalSize{Cols: sz.Cols, Rows: sz.Rows}:
					case <-resizeCtx.Done():
						return
					}
				}
			}
		}()
	}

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
	store, ok := s.store.(NodeSSHProfileStore)
	if !ok {
		return model.NodeSSHProfile{Port: 22, Username: "root", AuthType: "password"}, nil
	}
	rec, err := store.GetNodeSSHProfile(ctx, clusterID, nodeName)
	if err != nil {
		if errors.Is(err, repository.ErrNodeSSHProfileNotFound) {
			return model.NodeSSHProfile{Port: 22, Username: "root", AuthType: "password"}, nil
		}
		return model.NodeSSHProfile{}, response.Internal("读取节点 SSH 配置失败", err)
	}
	return model.NodeSSHProfile{
		Saved:              true,
		Host:               rec.Host,
		Port:               rec.Port,
		Username:           rec.Username,
		AuthType:           rec.AuthType,
		HasSecret:          rec.SecretEncrypted != "",
		HasPassphrase:      rec.PassphraseEncrypted != "",
		HostKeyFingerprint: rec.HostKeyFingerprint,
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
		"target_snapshot": map[string]any{
			"cluster": cluster.Code,
			"node":    nodeName,
		},
	})
	return nil
}

// SSHNode 支持自定义主机 IP（缺省回退节点 InternalIP）与加密记忆凭证直连建立 SSH PTY 会话。
func (s *ClusterService) SSHNode(
	ctx context.Context,
	clusterID string,
	nodeName string,
	input model.NodeSSHInput,
	stdin io.Reader,
	stdout io.Writer,
	stderr io.Writer,
	resizeCh <-chan model.TerminalSize,
) error {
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

	hostIP := strings.TrimSpace(input.Host)
	if hostIP == "" {
		for _, addr := range node.Status.Addresses {
			if addr.Type == "InternalIP" && addr.Address != "" {
				hostIP = addr.Address
				break
			}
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
	if hostIP == "" {
		return response.BadRequest("请输入有效的 SSH 主机 IP，或检查节点 InternalIP 上报", nil)
	}

	port := input.Port
	if port <= 0 {
		port = 22
	}
	username := strings.TrimSpace(input.Username)
	if username == "" {
		username = "root"
	}

	authType := strings.TrimSpace(input.AuthType)
	if authType != "key" {
		if strings.TrimSpace(input.PrivateKey) != "" {
			authType = "key"
		} else {
			authType = "password"
		}
	}

	password := input.Password
	privateKey := input.PrivateKey
	passphrase := input.Passphrase

	// 若用户未重新输入密码/私钥且启用了已保存凭证，从服务端解密历史密文（明文永不下发到前端）
	profileStore, hasProfileStore := s.store.(NodeSSHProfileStore)
	var existingRec model.NodeSSHProfileRecord
	var hasExisting bool
	if hasProfileStore {
		if rec, recErr := profileStore.GetNodeSSHProfile(ctx, clusterID, nodeName); recErr == nil {
			existingRec = rec
			hasExisting = true
		}
	}

	if password == "" && strings.TrimSpace(privateKey) == "" && input.UseSavedSecret && hasExisting && existingRec.SecretEncrypted != "" {
		rawSecret, b64Err := base64.StdEncoding.DecodeString(existingRec.SecretEncrypted)
		if b64Err != nil {
			return response.Internal("解码已保存 SSH 凭证失败", b64Err)
		}
		decryptedSecret, decErr := s.cipher.Decrypt(rawSecret)
		if decErr != nil {
			return response.Internal("解密已保存 SSH 凭证失败", decErr)
		}
		if existingRec.AuthType == "key" {
			authType = "key"
			privateKey = string(decryptedSecret)
			if passphrase == "" && existingRec.PassphraseEncrypted != "" {
				if rawPass, pB64Err := base64.StdEncoding.DecodeString(existingRec.PassphraseEncrypted); pB64Err == nil {
					if decPass, pErr := s.cipher.Decrypt(rawPass); pErr == nil {
						passphrase = string(decPass)
					}
				}
			}
		} else {
			authType = "password"
			password = string(decryptedSecret)
		}
	}

	// 预加密待持久化的 SSH 凭证，仅在 SSH 握手与认证彻底成功后再落库（避免认证失败或恶意输入覆盖已保存的共享配置）
	var (
		pendingProfile    model.NodeSSHProfileRecord
		hasPendingProfile bool
	)
	if input.Remember && hasProfileStore {
		var secretEnc, passEnc string
		if authType == "key" && strings.TrimSpace(privateKey) != "" {
			enc, encErr := s.cipher.Encrypt([]byte(privateKey))
			if encErr != nil {
				return response.Internal("加密 SSH 私钥失败", encErr)
			}
			secretEnc = base64.StdEncoding.EncodeToString(enc)
			if passphrase != "" {
				pEnc, pErr := s.cipher.Encrypt([]byte(passphrase))
				if pErr != nil {
					return response.Internal("加密私钥口令失败", pErr)
				}
				passEnc = base64.StdEncoding.EncodeToString(pEnc)
			}
		} else if authType == "password" && password != "" {
			enc, encErr := s.cipher.Encrypt([]byte(password))
			if encErr != nil {
				return response.Internal("加密 SSH 密码失败", encErr)
			}
			secretEnc = base64.StdEncoding.EncodeToString(enc)
		} else if hasExisting {
			secretEnc = existingRec.SecretEncrypted
			passEnc = existingRec.PassphraseEncrypted
		}

		pendingProfile = model.NodeSSHProfileRecord{
			ClusterID:           clusterID,
			NodeName:            nodeName,
			Host:                hostIP,
			Port:                port,
			Username:            username,
			AuthType:            authType,
			SecretEncrypted:     secretEnc,
			PassphraseEncrypted: passEnc,
		}
		if hasExisting && existingRec.Host == hostIP && existingRec.Port == port {
			pendingProfile.HostKeyFingerprint = existingRec.HostKeyFingerprint
		}
		hasPendingProfile = true
	}

	// 审计日志仅记录连接元数据，严禁记录密码或私钥
	_ = s.store.RecordAudit(ctx, "clusters.node.ssh", fmt.Sprintf("%s/%s", cluster.Code, nodeName), map[string]any{
		"target_snapshot": map[string]any{
			"cluster":   cluster.Code,
			"node":      nodeName,
			"host":      hostIP,
			"port":      port,
			"username":  username,
			"auth_type": authType,
		},
	})

	resizeCtx, cancelResize := context.WithCancel(ctx)
	defer cancelResize()
	var sshResize chan sshclient.TerminalSize
	if resizeCh != nil {
		sshResize = make(chan sshclient.TerminalSize, 8)
		go func() {
			defer close(sshResize)
			for {
				select {
				case <-resizeCtx.Done():
					return
				case sz, ok := <-resizeCh:
					if !ok {
						return
					}
					select {
					case sshResize <- sshclient.TerminalSize{Cols: sz.Cols, Rows: sz.Rows}:
					case <-resizeCtx.Done():
						return
					}
				}
			}
		}()
	}

	// 若存在已保存配置且目标地址与端口一致，启用 TOFU 指纹强校验；首次连接时暂存指纹并在认证成功后一并持久化
	expectedFingerprint := ""
	if hasExisting && existingRec.Host == hostIP && existingRec.Port == port {
		expectedFingerprint = existingRec.HostKeyFingerprint
	}
	var observedFingerprint string
	onHostKey := func(fp string) {
		if fp != "" {
			observedFingerprint = fp
		}
	}
	var onConnected func()
	if hasProfileStore && (hasPendingProfile || (hasExisting && expectedFingerprint == "")) {
		onConnected = func() {
			if hasPendingProfile {
				rec := pendingProfile
				if rec.HostKeyFingerprint == "" && observedFingerprint != "" {
					rec.HostKeyFingerprint = observedFingerprint
				}
				_ = profileStore.UpsertNodeSSHProfile(ctx, rec)
				return
			}
			if hasExisting && expectedFingerprint == "" && observedFingerprint != "" {
				rec := existingRec
				rec.HostKeyFingerprint = observedFingerprint
				_ = profileStore.UpsertNodeSSHProfile(ctx, rec)
			}
		}
	}

	return sshclient.StartShell(ctx, sshclient.Config{
		Host:                       hostIP,
		Port:                       port,
		Username:                   username,
		Password:                   password,
		PrivateKey:                 privateKey,
		Passphrase:                 passphrase,
		ExpectedHostKeyFingerprint: expectedFingerprint,
		OnHostKey:                  onHostKey,
		OnConnected:                onConnected,
		Cols:                       input.Cols,
		Rows:                       input.Rows,
	}, stdin, stdout, stderr, sshResize)
}
