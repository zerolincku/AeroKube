package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"aero-kube/internal/model"
)

func regTool[T any](s *Server, perm, name, desc string, schema map[string]any, ann ToolAnnotations, fn func(context.Context, T) (any, error)) {
	regToolAnyPerm(s, []string{perm}, name, desc, schema, ann, fn)
}

func regToolAnyPerm[T any](s *Server, perms []string, name, desc string, schema map[string]any, ann ToolAnnotations, fn func(context.Context, T) (any, error)) {
	var single string
	var anyPerms []string
	if len(perms) == 1 {
		single = perms[0]
	} else if len(perms) > 1 {
		anyPerms = perms
	}
	s.registerTool(toolDefinition{
		permission:     single,
		anyPermissions: anyPerms,
		descriptor:     ToolDescriptor{Name: name, Description: desc, InputSchema: schema, Annotations: ann},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var in T
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &in); err != nil {
					return nil, fmt.Errorf("参数解析失败: %w", err)
				}
			}
			return fn(ctx, in)
		},
	})
}

func objSchema(specs ...string) map[string]any {
	props := make(map[string]any, len(specs))
	var required []string
	for _, spec := range specs {
		if req := strings.HasPrefix(spec, "*"); req {
			spec = spec[1:]
			name, _, _ := strings.Cut(spec, ":")
			required = append(required, name)
		}
		name, rest, _ := strings.Cut(spec, ":")
		typ, desc := "string", rest
		if t, d, ok := strings.Cut(rest, ":"); ok {
			switch t {
			case "int":
				typ, desc = "integer", d
			case "bool":
				typ, desc = "boolean", d
			case "object", "array", "string":
				typ, desc = t, d
			}
		}
		props[name] = map[string]any{"type": typ, "description": desc}
	}
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func readAnn(t string) ToolAnnotations {
	return ToolAnnotations{Title: t, ReadOnlyHint: true, IdempotentHint: true}
}
func writeAnn(t string) ToolAnnotations { return ToolAnnotations{Title: t} }
func openWorldWriteAnn(t string) ToolAnnotations {
	return ToolAnnotations{Title: t, OpenWorldHint: true}
}
func destructiveAnn(t string) ToolAnnotations {
	return ToolAnnotations{Title: t, DestructiveHint: true}
}

type resKindOps struct {
	readPerm  string
	writePerm string
	list      func(context.Context, string, string, model.ResourceListQuery) (any, error)
	get       func(context.Context, string, string, string) (any, error)
	del       func(context.Context, string, string, string) error
}

func nsResOps[L, D any](
	readPerm, writePerm string,
	list func(context.Context, string, string, model.ResourceListQuery) (L, error),
	get func(context.Context, string, string, string) (D, error),
	del func(context.Context, string, string, string) error,
) resKindOps {
	return resKindOps{
		readPerm:  readPerm,
		writePerm: writePerm,
		list: func(c context.Context, cid, ns string, q model.ResourceListQuery) (any, error) {
			return list(c, cid, ns, q)
		},
		get: func(c context.Context, cid, ns, n string) (any, error) { return get(c, cid, ns, n) },
		del: del,
	}
}

func clusterResOps[L, D any](
	readPerm, writePerm string,
	list func(context.Context, string, model.ResourceListQuery) (L, error),
	get func(context.Context, string, string) (D, error),
	del func(context.Context, string, string) error,
) resKindOps {
	return resKindOps{
		readPerm:  readPerm,
		writePerm: writePerm,
		list:      func(c context.Context, cid, _ string, q model.ResourceListQuery) (any, error) { return list(c, cid, q) },
		get:       func(c context.Context, cid, _, n string) (any, error) { return get(c, cid, n) },
		del:       func(c context.Context, cid, _, n string) error { return del(c, cid, n) },
	}
}

func delOK(err error, kvs ...any) (any, error) {
	if err != nil {
		return nil, err
	}
	out := map[string]any{"deleted": true}
	for i := 0; i+1 < len(kvs); i += 2 {
		out[kvs[i].(string)] = kvs[i+1]
	}
	return out, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

type commonToolArg struct {
	ClusterID          string             `json:"cluster_id"`
	Namespace          string             `json:"namespace"`
	Kind               string             `json:"kind"`
	Name               string             `json:"name"`
	PodName            string             `json:"pod_name"`
	NodeName           string             `json:"node_name"`
	CRDName            string             `json:"crd_name"`
	ObjectName         string             `json:"object_name"`
	ReleaseName        string             `json:"release_name"`
	Version            string             `json:"version"`
	Container          string             `json:"container"`
	Path               string             `json:"path"`
	Command            string             `json:"command"`
	TimeoutSeconds     int                `json:"timeout_seconds"`
	Search             string             `json:"search"`
	Group              string             `json:"group"`
	Scope              string             `json:"scope"`
	Environment        string             `json:"environment"`
	Status             string             `json:"status"`
	Statuses           []string           `json:"statuses"`
	InvolvedName       string             `json:"involved_name"`
	InvolvedKind       string             `json:"involved_kind"`
	EventType          string             `json:"event_type"`
	YAML               string             `json:"yaml"`
	DryRun             bool               `json:"dry_run"`
	Alias              string             `json:"alias"`
	Description        string             `json:"description"`
	Page               int                `json:"page"`
	PageSize           int                `json:"page_size"`
	TailLines          int64              `json:"tail_lines"`
	Previous           bool               `json:"previous"`
	Replicas           int32              `json:"replicas"`
	Suspended          bool               `json:"suspended"`
	Revision           int64              `json:"revision"`
	Unschedulable      bool               `json:"unschedulable"`
	IgnoreDaemonSets   *bool              `json:"ignore_daemonsets"`
	DeleteEmptyDirData *bool              `json:"delete_emptydir_data"`
	Force              *bool              `json:"force"`
	Data               map[string]string  `json:"data"`
	Labels             *map[string]string `json:"labels"`
	Taints             *[]model.NodeTaint `json:"taints"`
}

func (s *Server) ensureClusterVersion(ctx context.Context, clusterID string, ver int64) (int64, error) {
	if ver > 0 {
		return ver, nil
	}
	curr, err := s.clusters.Get(ctx, clusterID)
	return curr.Version, err
}

func (s *Server) registerDefaultTools() {
	c := s.clusters
	cID, nsReq := "*cluster_id:集群 UUID", "*namespace:命名空间名称"
	wkKind := "*kind:deployments/statefulsets/daemonsets/jobs/cronjobs"
	resKind := "*kind:services/ingresses/configmaps/secrets/pvcs/storageclasses/pvs/volumesnapshots/volumesnapshotclasses/csidrivers/hpas/pdbs/replicasets/networkpolicies/ingressclasses/endpointslices/grpcroutes/tcproutes/tlsroutes/referencegrants/backendtlspolicies/serviceaccounts/roles/clusterroles/rolebindings/clusterrolebindings/resourcequotas/limitranges/priorityclasses/runtimeclasses/leases/mutatingwebhookconfigurations/validatingwebhookconfigurations/httproutes/gateways/gatewayclasses"
	pageSpec, sizeSpec := "page:int:页码", "page_size:int:每页数量"

	// A. 只读诊断工具
	regTool(s, "clusters.read", "list_clusters", "列出当前用户有权访问的 Kubernetes 集群列表、状态与全局容量统计",
		objSchema("search:按集群名称或编码模糊筛选", "environment:环境筛选: dev/test/staging/prod", "page:int:页码，默认 1", "page_size:int:每页数量，默认 20"),
		readAnn("列出集群"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.List(ctx, model.ClusterQuery{Search: in.Search, Environment: in.Environment, Page: in.Page, PageSize: in.PageSize})
		})
	regTool(s, "clusters.read", "get_cluster", "获取指定集群的详细信息与连接状态",
		objSchema(cID), readAnn("获取集群详情"), func(ctx context.Context, in commonToolArg) (any, error) { return c.Get(ctx, in.ClusterID) })
	regTool(s, "clusters.read", "list_nodes", "列出集群所有节点的状态、角色、标签、污点与资源容量",
		objSchema(cID), readAnn("列出集群节点"), func(ctx context.Context, in commonToolArg) (any, error) { return c.ListNodes(ctx, in.ClusterID) })
	regTool(s, "clusters.read", "get_node", "获取单个集群节点的完整详情、操作系统/内核/运行时/kubelet/kube-proxy 版本、运行条件、污点、标签、kubelet 上报的节点缓存镜像列表（来自 Node.status.images，受 kubelet nodeStatusMaxImages 限制默认仅前 50 个，非宿主机全量镜像）与 YAML",
		objSchema(cID, "*node_name:节点名称"), readAnn("获取节点详情"), func(ctx context.Context, in commonToolArg) (any, error) {
			detail, err := c.GetNode(ctx, in.ClusterID, in.NodeName)
			if err != nil {
				return nil, err
			}
			return struct {
				model.ClusterNodeDetail
				ImagesSource string `json:"images_source"`
				ImagesNote   string `json:"images_note"`
			}{
				ClusterNodeDetail: detail,
				ImagesSource:      "kubelet:node.status.images",
				ImagesNote:        "images 来自 Kubernetes API 中 kubelet 上报的 Node.status.images（按大小排序，默认受 kubelet 参数 nodeStatusMaxImages=50 限制，可能不包含宿主机容器运行时中的全部镜像）；如需查看完整宿主机镜像，请通过节点 SSH 执行 crictl images / ctr -n k8s.io images ls / docker images。",
			}, nil
		})
	regTool(s, "clusters.read", "get_node_metrics", "获取集群节点的 Metrics Server 实时 CPU 与内存使用水位",
		objSchema(cID), readAnn("获取节点实时指标"), func(ctx context.Context, in commonToolArg) (any, error) { return c.GetNodeMetrics(ctx, in.ClusterID) })
	regTool(s, "clusters.read", "get_cluster_diagnostics", "执行集群综合健康诊断（APIServer 连通性、TLS 证书、控制面 /readyz?verbose、CoreDNS/MetricsServer/GatewayAPI/默认 StorageClass、客户端证书到期预警、Kubelet 版本偏差及资源超售聚合）",
		objSchema(cID), readAnn("集群健康诊断"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetClusterDiagnostics(ctx, in.ClusterID)
		})
	regTool(s, "clusters.read", "list_cluster_events", "跨命名空间查询集群事件中心（支持按命名空间、资源类型/名称、Warning/Normal 与关键字筛选）",
		objSchema(cID, "namespace:命名空间（可选，留空或 _all 表示全集群）", "involved_kind:关联资源类型（如 Pod/Node/Deployment）", "involved_name:关联资源名称", "event_type:事件类型: Warning/Normal", "search:关键字筛选", pageSpec, sizeSpec),
		readAnn("查询集群事件中心"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListClusterEvents(ctx, in.ClusterID, model.ClusterEventQuery{
				Namespace: in.Namespace, InvolvedKind: in.InvolvedKind, InvolvedName: in.InvolvedName,
				Type: in.EventType, Search: in.Search, Page: in.Page, PageSize: in.PageSize,
			})
		})
	regTool(s, "clusters.read", "list_node_events", "查询指定节点的 Kubernetes 事件列表（不需要全命名空间权限）",
		objSchema(cID, "*node_name:节点名称", "event_type:事件类型: Warning/Normal", "search:关键字筛选", pageSpec, sizeSpec),
		readAnn("查询节点事件"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListNodeEvents(ctx, in.ClusterID, in.NodeName, model.EventQuery{Type: in.EventType, Search: in.Search, Page: in.Page, PageSize: in.PageSize})
		})
	regTool(s, "clusters.read", "preview_node_drain", "预检节点排空 (Drain) 受影响的 Pod、emptyDir、DaemonSet、孤立 Pod 及匹配的 PodDisruptionBudget",
		objSchema(cID, "*node_name:节点名称"), readAnn("节点排空预检"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.PreviewNodeDrain(ctx, in.ClusterID, in.NodeName)
		})
	regTool(s, "namespaces.read", "list_namespaces", "列出集群内当前用户可见的 Namespace 及资源配额使用率",
		objSchema(cID, "search:名称筛选", pageSpec, sizeSpec), readAnn("列出命名空间"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListNamespaces(ctx, in.ClusterID, model.NamespaceQuery{Search: in.Search, Page: in.Page, PageSize: in.PageSize})
		})
	regTool(s, "namespaces.read", "get_namespace", "获取单个命名空间详情、ResourceQuota 与 LimitRange 配置",
		objSchema(cID, nsReq), readAnn("获取命名空间详情"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetNamespace(ctx, in.ClusterID, in.Namespace)
		})
	regTool(s, "workloads.read", "list_workloads", "列出指定命名空间下的工作负载（deployments/statefulsets/daemonsets/jobs/cronjobs）",
		objSchema(cID, nsReq, "*kind:工作负载类型: deployments/statefulsets/daemonsets/jobs/cronjobs", "search:名称关键字", pageSpec, sizeSpec),
		readAnn("列出工作负载"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListWorkloads(ctx, in.ClusterID, in.Namespace, in.Kind, model.ResourceListQuery{Search: in.Search, Page: in.Page, PageSize: in.PageSize})
		})
	regTool(s, "workloads.read", "get_workload", "获取指定工作负载的详细配置、副本状态与 YAML",
		objSchema(cID, nsReq, wkKind, "*name:工作负载名称"), readAnn("获取工作负载详情"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetWorkload(ctx, in.ClusterID, in.Namespace, in.Kind, in.Name)
		})
	regTool(s, "workloads.read", "get_workload_topology", "获取工作负载关联的 Service/Ingress/Pod/PVC/ConfigMap/Secret 资源关系拓扑图",
		objSchema(cID, nsReq, wkKind, "*name:工作负载名称"), readAnn("获取工作负载拓扑图"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetWorkloadTopology(ctx, in.ClusterID, in.Namespace, in.Kind, in.Name)
		})
	regTool(s, "workloads.read", "list_deployment_revisions", "查看 Deployment 的历史 ReplicaSet 版本列表，用于版本回滚评估",
		objSchema(cID, nsReq, "*name:Deployment 名称"), readAnn("查看 Deployment 历史版本"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListDeploymentRevisions(ctx, in.ClusterID, in.Namespace, in.Name)
		})
	regTool(s, "workloads.read", "list_pods", "列出指定命名空间下的 Pod 列表，支持按状态、节点和关键字过滤",
		objSchema(cID, nsReq, "search:Pod 名称关键字", "status:状态过滤（如 Running/Pending/Failed/CrashLoopBackOff）", "node_name:所在节点名称", pageSpec, sizeSpec),
		readAnn("列出 Pod"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListPods(ctx, in.ClusterID, in.Namespace, model.PodQuery{Search: in.Search, Status: in.Status, NodeName: in.NodeName, Page: in.Page, PageSize: in.PageSize})
		})
	regTool(s, "workloads.read", "get_pod", "获取单个 Pod 的容器状态、重启原因、探针与 YAML 详情",
		objSchema(cID, nsReq, "*pod_name:Pod 名称"), readAnn("获取 Pod 详情"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetPod(ctx, in.ClusterID, in.Namespace, in.PodName)
		})
	regTool(s, "workloads.read", "get_pod_topology", "获取单个 Pod 关联的上游控制器与网络存储资源拓扑图",
		objSchema(cID, nsReq, "*pod_name:Pod 名称"), readAnn("获取 Pod 拓扑图"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetPodTopology(ctx, in.ClusterID, in.Namespace, in.PodName)
		})
	regTool(s, "workloads.read", "get_pod_logs", "获取 Pod 容器日志，支持指定容器名、尾部行数及上一次崩溃日志(previous)",
		objSchema(cID, nsReq, "*pod_name:Pod 名称", "container:容器名称（单容器可省略）", "tail_lines:int:返回末尾行数，默认 200，最大 5000", "previous:bool:是否查看上一次已退出容器的日志"),
		readAnn("获取 Pod 日志"), func(ctx context.Context, in commonToolArg) (any, error) {
			if in.TailLines <= 0 {
				in.TailLines = 200
			}
			return c.GetPodLogs(ctx, in.ClusterID, in.Namespace, in.PodName, model.PodLogsQuery{Container: in.Container, TailLines: min(in.TailLines, 5000), Previous: in.Previous})
		})
	regTool(s, "workloads.read", "get_pod_metrics", "获取命名空间下所有 Pod 的实时 CPU/内存使用指标",
		objSchema(cID, nsReq), readAnn("获取 Pod 实时指标"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetPodMetrics(ctx, in.ClusterID, in.Namespace)
		})
	regTool(s, "workloads.read", "list_events", "查询命名空间内的 Kubernetes Events，支持按对象名称、类型或 Warning 级别筛选",
		objSchema(cID, nsReq, "involved_name:关联对象名称（如 Pod 或 Deployment 名称）", "involved_kind:关联对象类型（如 Pod/Deployment/Node）", "event_type:事件类型: Warning/Normal", pageSpec, sizeSpec),
		readAnn("查询集群事件"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListEvents(ctx, in.ClusterID, in.Namespace, model.EventQuery{InvolvedName: in.InvolvedName, InvolvedKind: in.InvolvedKind, Type: in.EventType, Page: in.Page, PageSize: in.PageSize})
		})
	regTool(s, "resources.read", "get_gateway_api_status", "探测集群是否安装了 Kubernetes Gateway API（gateway.networking.k8s.io）及各资源版本（GatewayClass/Gateway/HTTPRoute/GRPCRoute/TCPRoute/TLSRoute/ReferenceGrant/BackendTLSPolicy）",
		objSchema(cID), readAnn("探测集群 Gateway API 能力"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetGatewayAPIStatus(ctx, in.ClusterID)
		})
	regTool(s, "resources.read", "get_volumesnapshot_status", "探测集群是否安装了 CSI VolumeSnapshot CRD (snapshot.storage.k8s.io)",
		objSchema(cID), readAnn("探测 VolumeSnapshot 能力"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetVolumeSnapshotStatus(ctx, in.ClusterID)
		})

	resKindMap := map[string]resKindOps{
		"services":                       nsResOps("resources.read", "resources.write", c.ListServices, c.GetService, c.DeleteService),
		"ingresses":                      nsResOps("resources.read", "resources.write", c.ListIngresses, c.GetIngress, c.DeleteIngress),
		"httproutes":                     nsResOps("resources.read", "resources.write", c.ListHTTPRoutes, c.GetHTTPRoute, c.DeleteHTTPRoute),
		"grpcroutes":                     nsResOps("resources.read", "resources.write", c.ListGRPCRoutes, c.GetGRPCRoute, c.DeleteGRPCRoute),
		"tcproutes":                      nsResOps("resources.read", "resources.write", c.ListTCPRoutes, c.GetTCPRoute, c.DeleteTCPRoute),
		"tlsroutes":                      nsResOps("resources.read", "resources.write", c.ListTLSRoutes, c.GetTLSRoute, c.DeleteTLSRoute),
		"referencegrants":                nsResOps("resources.read", "resources.write", c.ListReferenceGrants, c.GetReferenceGrant, c.DeleteReferenceGrant),
		"backendtlspolicies":             nsResOps("resources.read", "resources.write", c.ListBackendTLSPolicies, c.GetBackendTLSPolicy, c.DeleteBackendTLSPolicy),
		"gateways":                       nsResOps("resources.read", "resources.write", c.ListGateways, c.GetGateway, c.DeleteGateway),
		"gatewayclasses":                 clusterResOps("resources.read", "resources.write", c.ListGatewayClasses, c.GetGatewayClass, c.DeleteGatewayClass),
		"configmaps":                     nsResOps("resources.read", "resources.write", c.ListConfigMaps, c.GetConfigMap, c.DeleteConfigMap),
		"secrets":                        nsResOps("resources.read", "resources.secrets.write", c.ListSecrets, c.GetSecretMasked, c.DeleteSecret),
		"pvcs":                           nsResOps("resources.read", "resources.write", c.ListPVCs, c.GetPVC, c.DeletePVC),
		"storageclasses":                 clusterResOps("resources.read", "resources.write", c.ListStorageClasses, c.GetStorageClass, c.DeleteStorageClass),
		"pvs":                            clusterResOps("clusters.read", "clusters.write", c.ListPVs, c.GetPV, c.DeletePV),
		"volumesnapshots":                nsResOps("resources.read", "resources.write", c.ListVolumeSnapshots, c.GetVolumeSnapshot, c.DeleteVolumeSnapshot),
		"volumesnapshotclasses":          clusterResOps("resources.read", "resources.write", c.ListVolumeSnapshotClasses, c.GetVolumeSnapshotClass, c.DeleteVolumeSnapshotClass),
		"csidrivers":                     clusterResOps("resources.read", "resources.write", c.ListCSIDrivers, c.GetCSIDriver, c.DeleteCSIDriver),
		"hpas":                           nsResOps("workloads.read", "workloads.write", c.ListHPAs, c.GetHPA, c.DeleteHPA),
		"pdbs":                           nsResOps("workloads.read", "workloads.write", c.ListPDBs, c.GetPDB, c.DeletePDB),
		"replicasets":                    nsResOps("workloads.read", "workloads.write", c.ListReplicaSets, c.GetReplicaSet, c.DeleteReplicaSet),
		"networkpolicies":                nsResOps("resources.read", "resources.write", c.ListNetworkPolicies, c.GetNetworkPolicy, c.DeleteNetworkPolicy),
		"ingressclasses":                 clusterResOps("resources.read", "resources.write", c.ListIngressClasses, c.GetIngressClass, c.DeleteIngressClass),
		"endpointslices":                 nsResOps("resources.read", "resources.write", c.ListEndpointSlices, c.GetEndpointSlice, nil),
		"serviceaccounts":                nsResOps("clusters.read", "clusters.write", c.ListServiceAccounts, c.GetServiceAccount, c.DeleteServiceAccount),
		"roles":                          nsResOps("clusters.read", "clusters.write", c.ListK8sRoles, c.GetK8sRole, c.DeleteK8sRole),
		"clusterroles":                   clusterResOps("clusters.read", "clusters.write", c.ListK8sClusterRoles, c.GetK8sClusterRole, c.DeleteK8sClusterRole),
		"rolebindings":                   nsResOps("clusters.read", "clusters.write", c.ListK8sRoleBindings, c.GetK8sRoleBinding, c.DeleteK8sRoleBinding),
		"clusterrolebindings":            clusterResOps("clusters.read", "clusters.write", c.ListK8sClusterRoleBindings, c.GetK8sClusterRoleBinding, c.DeleteK8sClusterRoleBinding),
		"resourcequotas":                 nsResOps("resources.read", "resources.write", c.ListResourceQuotas, c.GetResourceQuota, c.DeleteResourceQuota),
		"limitranges":                    nsResOps("resources.read", "resources.write", c.ListLimitRanges, c.GetLimitRange, c.DeleteLimitRange),
		"priorityclasses":                clusterResOps("clusters.read", "clusters.write", c.ListPriorityClasses, c.GetPriorityClass, c.DeletePriorityClass),
		"runtimeclasses":                 clusterResOps("clusters.read", "clusters.write", c.ListRuntimeClasses, c.GetRuntimeClass, c.DeleteRuntimeClass),
		"leases":                         nsResOps("clusters.read", "clusters.write", c.ListLeases, c.GetLease, c.DeleteLease),
		"mutatingwebhookconfigurations":  clusterResOps("clusters.read", "clusters.write", c.ListMutatingWebhooks, c.GetMutatingWebhook, c.DeleteMutatingWebhook),
		"validatingwebhookconfigurations": clusterResOps("clusters.read", "clusters.write", c.ListValidatingWebhooks, c.GetValidatingWebhook, c.DeleteValidatingWebhook),
	}
	resAliases := map[string]string{
		"persistentvolume":             "pvs",
		"persistentvolumes":            "pvs",
		"persistentvolumeclaim":        "pvcs",
		"persistentvolumeclaims":       "pvcs",
		"horizontalpodautoscaler":      "hpas",
		"horizontalpodautoscalers":     "hpas",
		"poddisruptionbudget":          "pdbs",
		"poddisruptionbudgets":         "pdbs",
		"networkpolicy":                "networkpolicies",
		"netpol":                       "networkpolicies",
		"backendtlspolicy":             "backendtlspolicies",
		"sa":                           "serviceaccounts",
		"quota":                        "resourcequotas",
		"mwc":                          "mutatingwebhookconfigurations",
		"vwc":                          "validatingwebhookconfigurations",
	}
	resolveRes := func(k string) (resKindOps, string, error) {
		k = strings.ToLower(strings.TrimSpace(k))
		if target, ok := resAliases[k]; ok {
			k = target
		}
		for _, cand := range []string{k, k + "s", k + "es"} {
			if ops, ok := resKindMap[cand]; ok {
				return ops, cand, nil
			}
		}
		return resKindOps{}, "", fmt.Errorf("不支持的资源类型: %s", k)
	}

	regToolAnyPerm(s, []string{"resources.read", "workloads.read", "clusters.read"}, "list_resources", "列出网络/网关/配置/存储/伸缩/RBAC/准入治理资源（kind 支持 services/ingresses/configmaps/secrets/pvcs/storageclasses/pvs/volumesnapshots/volumesnapshotclasses/csidrivers/hpas/pdbs/replicasets/networkpolicies/ingressclasses/endpointslices/grpcroutes/tcproutes/tlsroutes/referencegrants/backendtlspolicies/serviceaccounts/roles/clusterroles/rolebindings/clusterrolebindings/resourcequotas/limitranges/priorityclasses/runtimeclasses/leases/mutatingwebhookconfigurations/validatingwebhookconfigurations 等）",
		objSchema(cID, "namespace:命名空间（集群级资源可省略，_all 表示全部）", resKind, "search:名称关键字", "status:状态或类型筛选", pageSpec, sizeSpec),
		readAnn("列出 K8s 资源"), func(ctx context.Context, in commonToolArg) (any, error) {
			ops, _, err := resolveRes(in.Kind)
			if err != nil {
				return nil, err
			}
			if s.auth != nil && ops.readPerm != "" {
				if err := s.auth.Authorize(ctx, ops.readPerm); err != nil {
					return nil, err
				}
			}
			return ops.list(ctx, in.ClusterID, in.Namespace, model.ResourceListQuery{Search: in.Search, Status: in.Status, Page: in.Page, PageSize: in.PageSize})
		})
	regToolAnyPerm(s, []string{"resources.read", "workloads.read", "clusters.read"}, "get_resource", "获取单个 K8s 资源的详情与 YAML（Secret 自动脱敏，不返回明文）",
		objSchema(cID, "namespace:命名空间（集群级资源可省略）", resKind, "*name:资源名称"),
		readAnn("获取资源详情"), func(ctx context.Context, in commonToolArg) (any, error) {
			ops, _, err := resolveRes(in.Kind)
			if err != nil {
				return nil, err
			}
			if s.auth != nil && ops.readPerm != "" {
				if err := s.auth.Authorize(ctx, ops.readPerm); err != nil {
					return nil, err
				}
			}
			return ops.get(ctx, in.ClusterID, in.Namespace, in.Name)
		})
	regTool(s, "resources.read", "list_crds", "列出集群内的 CustomResourceDefinitions (CRD)",
		objSchema(cID, "search:名称或 Group 关键字", "group:按 API Group 精确筛选", "scope:按作用域筛选 (Namespaced / Cluster)", pageSpec, sizeSpec), readAnn("列出 CRD"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListCRDs(ctx, in.ClusterID, model.CRDQuery{Q: in.Search, Group: in.Group, Scope: in.Scope, Page: in.Page, PageSize: in.PageSize})
		})
	regTool(s, "resources.read", "get_crd", "获取指定 CRD 的 OpenAPIV3Schema、additionalPrinterColumns 与原生 YAML",
		objSchema(cID, "*crd_name:CRD 完整名称"), readAnn("获取 CRD 详情"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetCRD(ctx, in.ClusterID, in.CRDName)
		})
	regTool(s, "clusters.write", "delete_crd", "删除指定 CustomResourceDefinition（高危操作，会级联删除所有 CR 实例）",
		objSchema(cID, "*crd_name:CRD 完整名称"), destructiveAnn("删除 CRD"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return delOK(c.DeleteCRD(ctx, in.ClusterID, in.CRDName), "crd_name", in.CRDName)
		})
	regTool(s, "resources.read", "list_custom_objects", "列出指定 CRD 下的自定义资源实例（CustomObjects）",
		objSchema(cID, "*crd_name:CRD 完整名称", "namespace:命名空间（集群级 CRD 可留空）", "search:名称关键字", pageSpec, sizeSpec),
		readAnn("列出自定义资源实例"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListCustomObjects(ctx, in.ClusterID, in.CRDName, model.CustomObjectQuery{Namespace: in.Namespace, Q: in.Search, Page: in.Page, PageSize: in.PageSize})
		})

	crSchema := objSchema(cID, "*crd_name:CRD 完整名称", "version:API 版本（可选，留空自动使用 CRD 首选版本）", "namespace:命名空间（集群级 CRD 可留空）", "*object_name:CR 实例名称")
	regTool(s, "resources.read", "get_custom_object", "获取指定 CRD 单个自定义资源实例（CustomObject）的完整详情与 YAML（例如 Envoy BackendTrafficPolicy / SecurityPolicy / ArgoCD Application）",
		crSchema, readAnn("获取自定义资源详情"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetCustomObject(ctx, in.ClusterID, in.CRDName, in.Version, in.Namespace, in.ObjectName)
		})
	regTool(s, "resources.read", "get_custom_object_topology", "获取指定自定义资源实例（CustomObject）的关联资源关系拓扑图",
		crSchema, readAnn("获取自定义资源拓扑"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetCustomObjectTopology(ctx, in.ClusterID, in.CRDName, in.Version, in.Namespace, in.ObjectName)
		})
	regTool(s, "resources.write", "delete_custom_object", "删除指定的自定义资源实例（CustomObject，高危操作）",
		crSchema, destructiveAnn("删除自定义资源实例"), func(ctx context.Context, in commonToolArg) (any, error) {
			return delOK(c.DeleteCustomObject(ctx, in.ClusterID, in.CRDName, in.Version, in.Namespace, in.ObjectName), "crd_name", in.CRDName, "object_name", in.ObjectName)
		})
	regTool(s, "workloads.write", "dry_run_apply_yaml", "对多文档 YAML 执行服务端 Dry-Run 预检，不会对集群产生真实写入",
		objSchema(cID, "namespace:默认命名空间（可选）", "*yaml:待预检的 YAML 内容"), readAnn("YAML 预检 (Dry-Run)"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ApplyClusterYAML(ctx, in.ClusterID, model.ApplyYAMLInput{YAML: in.YAML, DefaultNamespace: in.Namespace, DryRun: true})
		})

	// B. 受控运维写工具
	regTool(s, "workloads.write", "scale_workload", "调整 Deployment 或 StatefulSet 的副本数",
		objSchema(cID, nsReq, "*kind:deployments 或 statefulsets", "*name:工作负载名称", "*replicas:int:目标副本数（>= 0）"),
		writeAnn("工作负载扩缩容"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ScaleWorkload(ctx, in.ClusterID, in.Namespace, in.Kind, in.Name, model.WorkloadScaleInput{Replicas: in.Replicas})
		})
	regTool(s, "workloads.write", "restart_workload", "对 Deployment/StatefulSet/DaemonSet 触发滚动重启",
		objSchema(cID, nsReq, "*kind:deployments/statefulsets/daemonsets", "*name:工作负载名称"),
		writeAnn("工作负载滚动重启"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.RestartWorkload(ctx, in.ClusterID, in.Namespace, in.Kind, in.Name)
		})
	regTool(s, "workloads.write", "suspend_workload", "暂停或恢复 CronJob / Job 的调度执行",
		objSchema(cID, nsReq, "*kind:cronjobs 或 jobs", "*name:工作负载名称", "*suspended:bool:true 为暂停，false 为恢复"),
		writeAnn("暂停/恢复工作负载"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.SetWorkloadSuspended(ctx, in.ClusterID, in.Namespace, in.Kind, in.Name, model.WorkloadSuspendInput{Suspended: in.Suspended})
		})
	regTool(s, "workloads.write", "trigger_cronjob", "立即手动触发一次 CronJob",
		objSchema(cID, nsReq, "*name:CronJob 名称"), writeAnn("手动触发 CronJob"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return c.TriggerCronJob(ctx, in.ClusterID, in.Namespace, "cronjobs", in.Name)
		})
	regTool(s, "workloads.write", "rollback_deployment", "将 Deployment 回滚到指定的历史 revision 版本号（0 表示回滚到上一版）",
		objSchema(cID, nsReq, "*name:Deployment 名称", "revision:int:目标 Revision 编号（可选，0 为上一版本）"),
		writeAnn("Deployment 版本回滚"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.RollbackDeployment(ctx, in.ClusterID, in.Namespace, in.Name, model.WorkloadRollbackInput{Revision: in.Revision})
		})
	regTool(s, "workloads.write", "rollback_workload", "将 Deployment / StatefulSet / DaemonSet 回滚到指定历史 revision（0 表示上一版本）",
		objSchema(cID, nsReq, "*kind:deployments/statefulsets/daemonsets", "*name:工作负载名称", "revision:int:目标 Revision 编号（可选，0 为上一版本）"),
		writeAnn("工作负载版本回滚"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.RollbackWorkload(ctx, in.ClusterID, in.Namespace, in.Kind, in.Name, model.WorkloadRollbackInput{Revision: in.Revision})
		})
	regTool(s, "workloads.write", "rerun_job", "基于已有 Job 模板重新创建一个一次性 Job 执行",
		objSchema(cID, nsReq, "*name:源 Job 名称"), writeAnn("重新运行 Job"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return c.RerunJob(ctx, in.ClusterID, in.Namespace, in.Name)
		})
	regTool(s, "workloads.write", "cleanup_jobs", "批量清理命名空间中已结束的 Job（Completed / Failed）",
		objSchema(cID, nsReq, "statuses:array:可选状态列表，如 [\"Completed\", \"Failed\"]"),
		destructiveAnn("批量清理已结束 Job"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.CleanupJobs(ctx, in.ClusterID, in.Namespace, model.JobCleanupInput{Statuses: in.Statuses})
		})
	regTool(s, "clusters.write", "cordon_node", "封锁节点（禁止新 Pod 调度）或解除封锁（恢复调度）",
		objSchema(cID, "*node_name:节点名称", "*unschedulable:bool:true 为封锁，false 为恢复调度"),
		writeAnn("节点封锁/解封"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.SetNodeUnschedulable(ctx, in.ClusterID, in.NodeName, model.NodeCordonInput{Unschedulable: in.Unschedulable})
		})
	regTool(s, "resources.write", "update_configmap_data", "更新指定 ConfigMap 的键值数据",
		objSchema(cID, nsReq, "*name:ConfigMap 名称", "*data:object:完整键值对（string -> string）"),
		writeAnn("更新 ConfigMap 配置"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.UpdateConfigMapData(ctx, in.ClusterID, in.Namespace, in.Name, model.ResourceDataInput{Data: in.Data})
		})

	// C. 高危/破坏性写工具
	regTool(s, "workloads.write", "delete_pod", "删除指定 Pod（由控制器管理的 Pod 将被自动重建）",
		objSchema(cID, nsReq, "*pod_name:Pod 名称"), destructiveAnn("删除 Pod"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return delOK(c.DeletePod(ctx, in.ClusterID, in.Namespace, in.PodName), "pod", in.PodName)
		})
	regTool(s, "workloads.write", "delete_workload", "删除指定工作负载（高危操作）",
		objSchema(cID, nsReq, wkKind, "*name:工作负载名称"), destructiveAnn("删除工作负载"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return delOK(c.DeleteWorkload(ctx, in.ClusterID, in.Namespace, in.Kind, in.Name), "kind", in.Kind, "name", in.Name)
		})
	regTool(s, "clusters.write", "drain_node", "封锁并驱逐节点上的工作负载（高危运维操作）",
		objSchema(cID, "*node_name:节点名称", "ignore_daemonsets:bool:是否忽略 DaemonSet，默认 true", "delete_emptydir_data:bool:是否允许删除 emptyDir 数据，默认 false", "force:bool:是否强制驱逐孤立 Pod，默认 false"),
		destructiveAnn("驱逐节点 (Drain)"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.DrainNode(ctx, in.ClusterID, in.NodeName, model.NodeDrainInput{
				IgnoreDaemonSets: in.IgnoreDaemonSets == nil || *in.IgnoreDaemonSets, DeleteEmptyDirData: in.DeleteEmptyDirData != nil && *in.DeleteEmptyDirData, Force: in.Force != nil && *in.Force,
			})
		})
	regTool(s, "workloads.write", "apply_cluster_yaml", "向集群应用多文档 YAML 清单（支持可选 dry_run 预检；正式应用建议先 dry_run=true）",
		objSchema(cID, "namespace:默认命名空间（可选）", "*yaml:完整 YAML 内容", "dry_run:bool:可选，true 仅执行服务端 Dry-Run 预检不落库"), destructiveAnn("应用 YAML 清单"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ApplyClusterYAML(ctx, in.ClusterID, model.ApplyYAMLInput{YAML: in.YAML, DefaultNamespace: in.Namespace, DryRun: in.DryRun})
		})
	regToolAnyPerm(s, []string{"resources.write", "workloads.write", "clusters.write", "resources.secrets.write"}, "delete_resource", "删除指定的 K8s 资源（支持 services/ingresses/configmaps/secrets/pvcs/storageclasses/pvs/volumesnapshots/csidrivers/hpas/pdbs/replicasets/networkpolicies/ingressclasses/gateway 等；EndpointSlice 只读不可删）",
		objSchema(cID, "namespace:命名空间（集群级资源可省略）", resKind, "*name:资源名称"),
		destructiveAnn("删除 K8s 资源"), func(ctx context.Context, in commonToolArg) (any, error) {
			ops, canonKind, err := resolveRes(in.Kind)
			if err != nil {
				return nil, err
			}
			if ops.del == nil {
				return nil, fmt.Errorf("%s 为只读资源，不支持删除", canonKind)
			}
			if s.auth != nil && ops.writePerm != "" {
				if err := s.auth.Authorize(ctx, ops.writePerm); err != nil {
					return nil, err
				}
			}
			return delOK(ops.del(ctx, in.ClusterID, in.Namespace, in.Name), "kind", in.Kind, "name", in.Name)
		})

	// C2. R4 领域专用查询与 Helm 工具
	regTool(s, "clusters.read", "list_pvs", "列出集群级 PersistentVolume (PV)",
		objSchema(cID, "search:名称或绑定声明关键字", "status:状态筛选 (Available/Bound/Released/Failed)", pageSpec, sizeSpec),
		readAnn("列出 PV"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListPVs(ctx, in.ClusterID, model.ResourceListQuery{Search: in.Search, Status: in.Status, Page: in.Page, PageSize: in.PageSize})
		})
	regTool(s, "clusters.read", "get_pv", "获取单个 PersistentVolume 详情与 YAML",
		objSchema(cID, "*name:PV 名称"), readAnn("获取 PV 详情"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetPV(ctx, in.ClusterID, in.Name)
		})
	regTool(s, "resources.read", "list_volumesnapshots", "列出命名空间内的 VolumeSnapshot 卷快照",
		objSchema(cID, nsReq, "search:快照或源 PVC 名称", pageSpec, sizeSpec),
		readAnn("列出 VolumeSnapshot"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListVolumeSnapshots(ctx, in.ClusterID, in.Namespace, model.ResourceListQuery{Search: in.Search, Page: in.Page, PageSize: in.PageSize})
		})
	regTool(s, "resources.read", "get_volumesnapshot", "获取单个 VolumeSnapshot 详情与 YAML",
		objSchema(cID, nsReq, "*name:VolumeSnapshot 名称"), readAnn("获取 VolumeSnapshot 详情"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetVolumeSnapshot(ctx, in.ClusterID, in.Namespace, in.Name)
		})
	regTool(s, "resources.read", "list_csidrivers", "列出集群级 CSIDriver 存储驱动",
		objSchema(cID, "search:驱动名称关键字", pageSpec, sizeSpec),
		readAnn("列出 CSIDriver"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListCSIDrivers(ctx, in.ClusterID, model.ResourceListQuery{Search: in.Search, Page: in.Page, PageSize: in.PageSize})
		})
	regTool(s, "workloads.read", "list_hpas", "列出命名空间内的 HorizontalPodAutoscaler (HPA)",
		objSchema(cID, nsReq, "search:HPA 或目标工作负载名称", pageSpec, sizeSpec),
		readAnn("列出 HPA"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListHPAs(ctx, in.ClusterID, in.Namespace, model.ResourceListQuery{Search: in.Search, Page: in.Page, PageSize: in.PageSize})
		})
	regTool(s, "workloads.read", "get_hpa", "获取单个 HPA 扩缩容配置与当前指标状态",
		objSchema(cID, nsReq, "*name:HPA 名称"), readAnn("获取 HPA 详情"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetHPA(ctx, in.ClusterID, in.Namespace, in.Name)
		})
	regTool(s, "workloads.read", "list_pdbs", "列出命名空间内的 PodDisruptionBudget (PDB)",
		objSchema(cID, nsReq, "search:PDB 名称关键字", pageSpec, sizeSpec),
		readAnn("列出 PDB"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListPDBs(ctx, in.ClusterID, in.Namespace, model.ResourceListQuery{Search: in.Search, Page: in.Page, PageSize: in.PageSize})
		})
	regTool(s, "workloads.read", "get_pdb", "获取单个 PDB 详情与当前允许中断数",
		objSchema(cID, nsReq, "*name:PDB 名称"), readAnn("获取 PDB 详情"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetPDB(ctx, in.ClusterID, in.Namespace, in.Name)
		})
	regTool(s, "clusters.read", "list_k8s_rbac", "列出集群原生 K8s RBAC 资源（kind 支持 serviceaccounts/roles/clusterroles/rolebindings/clusterrolebindings）",
		objSchema(cID, "namespace:命名空间（clusterroles/clusterrolebindings 可省略）", "*kind:serviceaccounts/roles/clusterroles/rolebindings/clusterrolebindings", "search:名称或角色引用关键字", pageSpec, sizeSpec),
		readAnn("列出 K8s RBAC 资源"), func(ctx context.Context, in commonToolArg) (any, error) {
			q := model.ResourceListQuery{Search: in.Search, Page: in.Page, PageSize: in.PageSize}
			switch strings.ToLower(strings.TrimSpace(in.Kind)) {
			case "serviceaccounts", "serviceaccount", "sa":
				return c.ListServiceAccounts(ctx, in.ClusterID, in.Namespace, q)
			case "roles", "role":
				return c.ListK8sRoles(ctx, in.ClusterID, in.Namespace, q)
			case "clusterroles", "clusterrole":
				return c.ListK8sClusterRoles(ctx, in.ClusterID, q)
			case "rolebindings", "rolebinding":
				return c.ListK8sRoleBindings(ctx, in.ClusterID, in.Namespace, q)
			case "clusterrolebindings", "clusterrolebinding":
				return c.ListK8sClusterRoleBindings(ctx, in.ClusterID, q)
			default:
				return nil, fmt.Errorf("不支持的 K8s RBAC 资源类型: %s", in.Kind)
			}
		})
	regTool(s, "clusters.read", "get_k8s_rbac", "获取单个 K8s RBAC 资源详情与权限规则",
		objSchema(cID, "namespace:命名空间（clusterroles/clusterrolebindings 可省略）", "*kind:serviceaccounts/roles/clusterroles/rolebindings/clusterrolebindings", "*name:资源名称"),
		readAnn("获取 K8s RBAC 详情"), func(ctx context.Context, in commonToolArg) (any, error) {
			switch strings.ToLower(strings.TrimSpace(in.Kind)) {
			case "serviceaccounts", "serviceaccount", "sa":
				return c.GetServiceAccount(ctx, in.ClusterID, in.Namespace, in.Name)
			case "roles", "role":
				return c.GetK8sRole(ctx, in.ClusterID, in.Namespace, in.Name)
			case "clusterroles", "clusterrole":
				return c.GetK8sClusterRole(ctx, in.ClusterID, in.Name)
			case "rolebindings", "rolebinding":
				return c.GetK8sRoleBinding(ctx, in.ClusterID, in.Namespace, in.Name)
			case "clusterrolebindings", "clusterrolebinding":
				return c.GetK8sClusterRoleBinding(ctx, in.ClusterID, in.Name)
			default:
				return nil, fmt.Errorf("不支持的 K8s RBAC 资源类型: %s", in.Kind)
			}
		})
	regTool(s, "clusters.read", "list_governance_resources", "列出集群调度与准入治理资源（kind 支持 priorityclasses/runtimeclasses/leases/mutatingwebhookconfigurations/validatingwebhookconfigurations）",
		objSchema(cID, "namespace:命名空间（仅 leases 需要）", "*kind:priorityclasses/runtimeclasses/leases/mutatingwebhookconfigurations/validatingwebhookconfigurations", "search:名称或持有者关键字", pageSpec, sizeSpec),
		readAnn("列出集群治理资源"), func(ctx context.Context, in commonToolArg) (any, error) {
			q := model.ResourceListQuery{Search: in.Search, Page: in.Page, PageSize: in.PageSize}
			switch strings.ToLower(strings.TrimSpace(in.Kind)) {
			case "priorityclasses", "priorityclass":
				return c.ListPriorityClasses(ctx, in.ClusterID, q)
			case "runtimeclasses", "runtimeclass":
				return c.ListRuntimeClasses(ctx, in.ClusterID, q)
			case "leases", "lease":
				return c.ListLeases(ctx, in.ClusterID, in.Namespace, q)
			case "mutatingwebhookconfigurations", "mutatingwebhookconfiguration", "mwc":
				return c.ListMutatingWebhooks(ctx, in.ClusterID, q)
			case "validatingwebhookconfigurations", "validatingwebhookconfiguration", "vwc":
				return c.ListValidatingWebhooks(ctx, in.ClusterID, q)
			default:
				return nil, fmt.Errorf("不支持的治理资源类型: %s", in.Kind)
			}
		})
	regTool(s, "resources.read", "list_helm_releases", "列出命名空间内已部署的 Helm Releases",
		objSchema(cID, nsReq, "search:Release 或 Chart 名称", "status:状态筛选 (deployed/failed/superseded)", pageSpec, sizeSpec),
		readAnn("列出 Helm Releases"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListHelmReleases(ctx, in.ClusterID, in.Namespace, model.ResourceListQuery{Search: in.Search, Status: in.Status, Page: in.Page, PageSize: in.PageSize})
		})
	regTool(s, "resources.read", "get_helm_release", "获取 Helm Release 详情、用户 Values、Chart 默认值与 Manifest",
		objSchema(cID, nsReq, "*release_name:Helm Release 名称"),
		readAnn("获取 Helm Release 详情"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetHelmRelease(ctx, in.ClusterID, in.Namespace, firstNonEmpty(in.ReleaseName, in.Name))
		})
	regTool(s, "resources.write", "rollback_helm_release", "回滚 Helm Release 到指定历史修订版本",
		objSchema(cID, nsReq, "*release_name:Helm Release 名称", "*revision:int:目标修订版本号"),
		writeAnn("回滚 Helm Release"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.RollbackHelmRelease(ctx, in.ClusterID, in.Namespace, firstNonEmpty(in.ReleaseName, in.Name), model.HelmReleaseRollbackInput{Revision: int(in.Revision)})
		})
	regTool(s, "resources.write", "uninstall_helm_release", "卸载指定 Helm Release 并清理其托管资源（高危操作）",
		objSchema(cID, nsReq, "*release_name:Helm Release 名称"),
		destructiveAnn("卸载 Helm Release"), func(ctx context.Context, in commonToolArg) (any, error) {
			rel := firstNonEmpty(in.ReleaseName, in.Name)
			return delOK(c.UninstallHelmRelease(ctx, in.ClusterID, in.Namespace, rel), "release_name", rel)
		})

	// D. 节点宿主机 SSH 与容器命令执行工具
	regTool(s, "nodes.ssh", "get_node_ssh_profile", "查询目标节点是否已保存 SSH 连接配置（返回主机、端口、用户名与认证类型，不返回密钥明文）",
		objSchema(cID, "*node_name:节点名称"), readAnn("查询节点 SSH 配置"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return c.GetNodeSSHProfile(ctx, in.ClusterID, in.NodeName)
		})
	regTool(s, "nodes.ssh", "list_node_ssh_files", "通过已保存的节点 SSH 凭证列出宿主机指定目录下的文件",
		objSchema(cID, "*node_name:节点名称", "path:宿主机绝对路径，默认 /"), readAnn("浏览节点宿主机文件"),
		func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListNodeSSHFiles(ctx, in.ClusterID, in.NodeName, in.Path)
		})
	regTool(s, "nodes.ssh", "exec_node_ssh_command", "通过已保存的节点 SSH 凭证直接连接目标服务器并执行 Shell 命令（需提前在节点 WebSSH 中保存过连接凭证），返回 stdout/stderr/exit_code",
		objSchema(cID, "*node_name:目标节点名称", "*command:要在宿主机上执行的 Shell 命令（例如 df -h, nvidia-smi, systemctl status kubelet 等）", "timeout_seconds:int:命令超时时间（秒），默认 60，最大 300"),
		destructiveAnn("节点服务器执行 SSH 命令"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ExecNodeSSHCommand(ctx, in.ClusterID, in.NodeName, in.Command, in.TimeoutSeconds)
		})
	regTool(s, "pods.exec", "list_pod_files", "列出指定 Pod 容器内某个目录下的文件列表",
		objSchema(cID, nsReq, "*pod_name:Pod 名称", "container:容器名称（单容器可省略）", "path:容器内目录路径，默认 /"),
		readAnn("浏览容器文件"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ListPodFiles(ctx, in.ClusterID, in.Namespace, in.PodName, in.Container, in.Path)
		})
	regTool(s, "pods.exec", "exec_pod_command", "在指定 Pod 容器内执行非交互式 Shell 命令并返回 stdout/stderr/exit_code",
		objSchema(cID, nsReq, "*pod_name:Pod 名称", "container:容器名称（单容器可省略）", "*command:要在容器内执行的命令", "timeout_seconds:int:超时时间（秒），默认 60，最大 300"),
		destructiveAnn("Pod 容器内执行命令"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.ExecPodCommand(ctx, in.ClusterID, in.Namespace, in.PodName, in.Container, in.Command, in.TimeoutSeconds)
		})
	regTool(s, "clusters.write", "update_node_metadata", "更新集群节点的标签（Labels）和污点（Taints）",
		objSchema(cID, "*node_name:节点名称", "labels:object:完整标签键值对", "taints:array:污点列表 [{key, value, effect}]"),
		writeAnn("更新节点标签与污点"), func(ctx context.Context, in commonToolArg) (any, error) {
			return c.UpdateNodeMetadata(ctx, in.ClusterID, in.NodeName, model.NodeMetadataInput{Labels: in.Labels, Taints: in.Taints})
		})
	regTool(s, "namespaces.write", "create_namespace", "在指定集群中创建新的 Kubernetes Namespace",
		objSchema(cID, "*name:命名空间名称（小写字母、数字和连字符）", "alias:显示别名（可选）", "description:说明备注（可选）", "labels:object:自定义标签（可选）"),
		writeAnn("创建命名空间"), func(ctx context.Context, in commonToolArg) (any, error) {
			var labels map[string]string
			if in.Labels != nil {
				labels = *in.Labels
			}
			return c.CreateNamespace(ctx, in.ClusterID, model.NamespaceCreateInput{Name: in.Name, DisplayName: in.Alias, Description: in.Description, Labels: labels})
		})
	regTool(s, "namespaces.write", "update_namespace_quota", "配置或关闭指定命名空间的 ResourceQuota 与默认 LimitRange 资源配额",
		objSchema(cID, nsReq, "*enabled:bool:是否启用受管配额（false 将移除受管 ResourceQuota/LimitRange）",
			"cpu_request:CPU Request 总上限（如 4 / 4000m）", "cpu_limit:CPU Limit 总上限（如 8）",
			"memory_request:内存 Request 总上限（如 8Gi）", "memory_limit:内存 Limit 总上限（如 16Gi）", "pod_limit:int:Pod 数量上限",
			"default_cpu_request:容器默认 CPU Request（如 100m）", "default_cpu_limit:容器默认 CPU Limit（如 500m）",
			"default_memory_request:容器默认内存 Request（如 128Mi）", "default_memory_limit:容器默认内存 Limit（如 512Mi）"),
		writeAnn("更新命名空间配额"), func(ctx context.Context, in struct {
			ClusterID string `json:"cluster_id"`
			Namespace string `json:"namespace"`
			model.NamespaceQuotaConfig
		}) (any, error) {
			return c.UpdateNamespaceQuota(ctx, in.ClusterID, in.Namespace, in.NamespaceQuotaConfig)
		})

	// E. 集群纳管与生命周期管理
	regTool(s, "clusters.read", "sync_cluster", "立即同步指定集群的健康状态、Kubernetes 版本、节点数量与资源水位快照",
		objSchema(cID), readAnn("同步集群状态快照"), func(ctx context.Context, in commonToolArg) (any, error) { return c.Sync(ctx, in.ClusterID) })
	regTool(s, "clusters.write", "test_cluster_connection", "测试指定 KubeConfig 的连通性、Kubernetes 版本、节点数及是否重复纳管（只读探测，不会落库）",
		objSchema("*kubeconfig:完整 KubeConfig YAML 文本（注意 server 地址须为控制面可达地址，不能是 127.0.0.1）", "proxy_url:可选 HTTP/HTTPS/SOCKS5 代理地址", "insecure_skip_tls_verify:bool:是否跳过 TLS 证书校验，默认 false", "exclude_cluster_id:可选，更新已有集群凭证时排除该集群 UUID 的重复检测"),
		openWorldWriteAnn("测试集群连通性"), func(ctx context.Context, in model.ClusterTestConnectionInput) (any, error) {
			return c.TestConnection(ctx, in)
		})
	regTool(s, "clusters.write", "create_cluster", "将一个新的 Kubernetes 集群通过 KubeConfig 纳管添加到 AeroKube 平台（建议先用 test_cluster_connection 预检）",
		objSchema("*code:集群唯一编码（小写字母开头，仅含小写字母/数字/连字符，如 dev-cluster）", "*name:集群显示名称（如 开发集群）", "environment:环境标识: dev / test / staging / prod，默认 dev", "*kubeconfig:完整 KubeConfig YAML 文本", "description:可选说明备注", "region:可选地域/机房标识", "labels:object:可选集群标签键值对", "proxy_url:可选代理地址", "insecure_skip_tls_verify:bool:是否跳过 TLS 证书校验，默认 false"),
		writeAnn("添加纳管集群"), func(ctx context.Context, in model.ClusterCreateInput) (any, error) {
			if strings.TrimSpace(in.Environment) == "" {
				in.Environment = "dev"
			}
			return c.Create(ctx, in)
		})
	regTool(s, "clusters.write", "update_cluster", "更新已纳管集群的名称、环境、备注、地域、标签、代理或启用状态",
		objSchema(cID, "name:新的集群名称（可选）", "description:新的说明备注（可选）", "environment:新的环境标识: dev / test / staging / prod（可选）", "region:新的地域标识（可选）", "labels:object:新的标签键值对（可选）", "proxy_url:新的代理地址（可选）", "insecure_skip_tls_verify:bool:是否跳过 TLS 校验（可选）", "enabled:bool:是否启用巡检纳管（可选）", "version:int:乐观锁版本号（可选，留空自动获取最新版本）"),
		writeAnn("更新集群配置"), func(ctx context.Context, in struct {
			ClusterID string `json:"cluster_id"`
			model.ClusterPatchInput
		}) (any, error) {
			var err error
			if in.Version, err = s.ensureClusterVersion(ctx, in.ClusterID, in.Version); err != nil {
				return nil, err
			}
			return c.Patch(ctx, in.ClusterID, in.ClusterPatchInput)
		})
	regTool(s, "clusters.write", "update_cluster_credential", "更新/轮换已纳管集群的 KubeConfig 凭证",
		objSchema(cID, "*kubeconfig:新的完整 KubeConfig YAML 文本", "proxy_url:可选新的代理地址", "insecure_skip_tls_verify:bool:可选是否跳过 TLS 校验", "version:int:乐观锁版本号（可选，留空自动获取最新版本）"),
		writeAnn("更新集群凭证"), func(ctx context.Context, in struct {
			ClusterID string `json:"cluster_id"`
			model.ClusterCredentialInput
		}) (any, error) {
			var err error
			if in.Version, err = s.ensureClusterVersion(ctx, in.ClusterID, in.Version); err != nil {
				return nil, err
			}
			return c.UpdateCredential(ctx, in.ClusterID, in.ClusterCredentialInput)
		})
	regTool(s, "clusters.write", "delete_cluster", "从 AeroKube 平台移除纳管集群（高危操作，仅解绑平台记录不会销毁目标集群）",
		objSchema(cID, "version:int:乐观锁版本号（可选，留空自动获取最新版本）"),
		destructiveAnn("移除纳管集群"), func(ctx context.Context, in struct {
			ClusterID string `json:"cluster_id"`
			Version   int64  `json:"version"`
		}) (any, error) {
			ver, err := s.ensureClusterVersion(ctx, in.ClusterID, in.Version)
			if err != nil {
				return nil, err
			}
			return delOK(c.Delete(ctx, in.ClusterID, ver), "cluster_id", in.ClusterID)
		})
}
