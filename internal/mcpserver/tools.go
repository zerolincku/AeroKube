package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"aero-kube/internal/model"
)

func decodeArgs[T any](raw json.RawMessage) (T, error) {
	var out T
	if len(raw) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("参数解析失败: %w", err)
	}
	return out, nil
}

func objSchema(props map[string]any, required ...string) map[string]any {
	schema := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func intProp(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

func boolProp(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

func readAnn(title string) ToolAnnotations {
	return ToolAnnotations{Title: title, ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true}
}

func writeAnn(title string) ToolAnnotations {
	return ToolAnnotations{Title: title, ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false}
}

func openWorldWriteAnn(title string) ToolAnnotations {
	ann := writeAnn(title)
	ann.OpenWorldHint = true
	return ann
}

func destructiveAnn(title string) ToolAnnotations {
	return ToolAnnotations{Title: title, ReadOnlyHint: false, DestructiveHint: true, IdempotentHint: false}
}

func (s *Server) registerDefaultTools() {
	// ======================== A. 只读诊断工具 ========================
	s.registerTool(toolDefinition{
		permission: "clusters.read",
		descriptor: ToolDescriptor{
			Name:        "list_clusters",
			Description: "列出当前用户有权访问的 Kubernetes 集群列表、状态与全局容量统计",
			InputSchema: objSchema(map[string]any{
				"search":      strProp("按集群名称或编码模糊筛选"),
				"environment": strProp("环境筛选: dev/test/staging/prod"),
				"page":        intProp("页码，默认 1"),
				"page_size":   intProp("每页数量，默认 20"),
			}),
			Annotations: readAnn("列出集群"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				Search      string `json:"search"`
				Environment string `json:"environment"`
				Page        int    `json:"page"`
				PageSize    int    `json:"page_size"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.List(ctx, model.ClusterQuery{
				Search:      in.Search,
				Environment: in.Environment,
				Page:        in.Page,
				PageSize:    in.PageSize,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "clusters.read",
		descriptor: ToolDescriptor{
			Name:        "get_cluster",
			Description: "获取指定集群的详细信息与连接状态",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
			}, "cluster_id"),
			Annotations: readAnn("获取集群详情"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.Get(ctx, in.ClusterID)
		},
	})

	s.registerTool(toolDefinition{
		permission: "clusters.read",
		descriptor: ToolDescriptor{
			Name:        "list_nodes",
			Description: "列出集群所有节点的状态、角色、标签、污点与资源容量",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
			}, "cluster_id"),
			Annotations: readAnn("列出集群节点"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.ListNodes(ctx, in.ClusterID)
		},
	})

	s.registerTool(toolDefinition{
		permission: "clusters.read",
		descriptor: ToolDescriptor{
			Name:        "get_node_metrics",
			Description: "获取集群节点的 Metrics Server 实时 CPU 与内存使用水位",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
			}, "cluster_id"),
			Annotations: readAnn("获取节点实时指标"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.GetNodeMetrics(ctx, in.ClusterID)
		},
	})

	s.registerTool(toolDefinition{
		permission: "namespaces.read",
		descriptor: ToolDescriptor{
			Name:        "list_namespaces",
			Description: "列出集群内当前用户可见的 Namespace 及资源配额使用率",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"search":     strProp("名称筛选"),
				"page":       intProp("页码"),
				"page_size":  intProp("每页数量"),
			}, "cluster_id"),
			Annotations: readAnn("列出命名空间"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Search    string `json:"search"`
				Page      int    `json:"page"`
				PageSize  int    `json:"page_size"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.ListNamespaces(ctx, in.ClusterID, model.NamespaceQuery{
				Search:   in.Search,
				Page:     in.Page,
				PageSize: in.PageSize,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "namespaces.read",
		descriptor: ToolDescriptor{
			Name:        "get_namespace",
			Description: "获取单个命名空间详情、ResourceQuota 与 LimitRange 配置",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
			}, "cluster_id", "namespace"),
			Annotations: readAnn("获取命名空间详情"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.GetNamespace(ctx, in.ClusterID, in.Namespace)
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.read",
		descriptor: ToolDescriptor{
			Name:        "list_workloads",
			Description: "列出指定命名空间下的工作负载（deployments/statefulsets/daemonsets/jobs/cronjobs）",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"kind":       strProp("工作负载类型: deployments/statefulsets/daemonsets/jobs/cronjobs"),
				"search":     strProp("名称关键字"),
				"page":       intProp("页码"),
				"page_size":  intProp("每页数量"),
			}, "cluster_id", "namespace", "kind"),
			Annotations: readAnn("列出工作负载"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				Kind      string `json:"kind"`
				Search    string `json:"search"`
				Page      int    `json:"page"`
				PageSize  int    `json:"page_size"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.ListWorkloads(ctx, in.ClusterID, in.Namespace, in.Kind, model.ResourceListQuery{
				Search:   in.Search,
				Page:     in.Page,
				PageSize: in.PageSize,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.read",
		descriptor: ToolDescriptor{
			Name:        "get_workload",
			Description: "获取指定工作负载的详细配置、副本状态与 YAML",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"kind":       strProp("deployments/statefulsets/daemonsets/jobs/cronjobs"),
				"name":       strProp("工作负载名称"),
			}, "cluster_id", "namespace", "kind", "name"),
			Annotations: readAnn("获取工作负载详情"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				Kind      string `json:"kind"`
				Name      string `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.GetWorkload(ctx, in.ClusterID, in.Namespace, in.Kind, in.Name)
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.read",
		descriptor: ToolDescriptor{
			Name:        "get_workload_topology",
			Description: "获取工作负载关联的 Service/Ingress/Pod/PVC/ConfigMap/Secret 资源关系拓扑图",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"kind":       strProp("deployments/statefulsets/daemonsets/jobs/cronjobs"),
				"name":       strProp("工作负载名称"),
			}, "cluster_id", "namespace", "kind", "name"),
			Annotations: readAnn("获取工作负载拓扑图"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				Kind      string `json:"kind"`
				Name      string `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.GetWorkloadTopology(ctx, in.ClusterID, in.Namespace, in.Kind, in.Name)
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.read",
		descriptor: ToolDescriptor{
			Name:        "list_deployment_revisions",
			Description: "查看 Deployment 的历史 ReplicaSet 版本列表，用于版本回滚评估",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"name":       strProp("Deployment 名称"),
			}, "cluster_id", "namespace", "name"),
			Annotations: readAnn("查看 Deployment 历史版本"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				Name      string `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.ListDeploymentRevisions(ctx, in.ClusterID, in.Namespace, in.Name)
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.read",
		descriptor: ToolDescriptor{
			Name:        "list_pods",
			Description: "列出指定命名空间下的 Pod 列表，支持按状态、节点和关键字过滤",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"search":     strProp("Pod 名称关键字"),
				"status":     strProp("状态过滤（如 Running/Pending/Failed/CrashLoopBackOff）"),
				"node_name":  strProp("所在节点名称"),
				"page":       intProp("页码"),
				"page_size":  intProp("每页数量"),
			}, "cluster_id", "namespace"),
			Annotations: readAnn("列出 Pod"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				Search    string `json:"search"`
				Status    string `json:"status"`
				NodeName  string `json:"node_name"`
				Page      int    `json:"page"`
				PageSize  int    `json:"page_size"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.ListPods(ctx, in.ClusterID, in.Namespace, model.PodQuery{
				Search:   in.Search,
				Status:   in.Status,
				NodeName: in.NodeName,
				Page:     in.Page,
				PageSize: in.PageSize,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.read",
		descriptor: ToolDescriptor{
			Name:        "get_pod",
			Description: "获取单个 Pod 的容器状态、重启原因、探针与 YAML 详情",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"pod_name":   strProp("Pod 名称"),
			}, "cluster_id", "namespace", "pod_name"),
			Annotations: readAnn("获取 Pod 详情"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				PodName   string `json:"pod_name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.GetPod(ctx, in.ClusterID, in.Namespace, in.PodName)
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.read",
		descriptor: ToolDescriptor{
			Name:        "get_pod_topology",
			Description: "获取单个 Pod 关联的上游控制器与网络存储资源拓扑图",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"pod_name":   strProp("Pod 名称"),
			}, "cluster_id", "namespace", "pod_name"),
			Annotations: readAnn("获取 Pod 拓扑图"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				PodName   string `json:"pod_name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.GetPodTopology(ctx, in.ClusterID, in.Namespace, in.PodName)
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.read",
		descriptor: ToolDescriptor{
			Name:        "get_pod_logs",
			Description: "获取 Pod 容器日志，支持指定容器名、尾部行数及上一次崩溃日志(previous)",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"pod_name":   strProp("Pod 名称"),
				"container":  strProp("容器名称（单容器可省略）"),
				"tail_lines": intProp("返回末尾行数，默认 200，最大 5000"),
				"previous":   boolProp("是否查看上一次已退出容器的日志"),
			}, "cluster_id", "namespace", "pod_name"),
			Annotations: readAnn("获取 Pod 日志"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				PodName   string `json:"pod_name"`
				Container string `json:"container"`
				TailLines int64  `json:"tail_lines"`
				Previous  bool   `json:"previous"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if in.TailLines <= 0 {
				in.TailLines = 200
			}
			if in.TailLines > 5000 {
				in.TailLines = 5000
			}
			return s.clusters.GetPodLogs(ctx, in.ClusterID, in.Namespace, in.PodName, model.PodLogsQuery{
				Container: in.Container,
				TailLines: in.TailLines,
				Previous:  in.Previous,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.read",
		descriptor: ToolDescriptor{
			Name:        "get_pod_metrics",
			Description: "获取命名空间下所有 Pod 的实时 CPU/内存使用指标",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
			}, "cluster_id", "namespace"),
			Annotations: readAnn("获取 Pod 实时指标"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.GetPodMetrics(ctx, in.ClusterID, in.Namespace)
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.read",
		descriptor: ToolDescriptor{
			Name:        "list_events",
			Description: "查询命名空间内的 Kubernetes Events，支持按对象名称、类型或 Warning 级别筛选",
			InputSchema: objSchema(map[string]any{
				"cluster_id":    strProp("集群 UUID"),
				"namespace":     strProp("命名空间名称"),
				"involved_name": strProp("关联对象名称（如 Pod 或 Deployment 名称）"),
				"involved_kind": strProp("关联对象类型（如 Pod/Deployment/Node）"),
				"event_type":    strProp("事件类型: Warning/Normal"),
				"page":          intProp("页码"),
				"page_size":     intProp("每页数量"),
			}, "cluster_id", "namespace"),
			Annotations: readAnn("查询集群事件"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID    string `json:"cluster_id"`
				Namespace    string `json:"namespace"`
				InvolvedName string `json:"involved_name"`
				InvolvedKind string `json:"involved_kind"`
				EventType    string `json:"event_type"`
				Page         int    `json:"page"`
				PageSize     int    `json:"page_size"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.ListEvents(ctx, in.ClusterID, in.Namespace, model.EventQuery{
				InvolvedName: in.InvolvedName,
				InvolvedKind: in.InvolvedKind,
				Type:         in.EventType,
				Page:         in.Page,
				PageSize:     in.PageSize,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "resources.read",
		descriptor: ToolDescriptor{
			Name:        "get_gateway_api_status",
			Description: "探测集群是否安装了 Kubernetes Gateway API（gateway.networking.k8s.io，如 Envoy Gateway）及各资源版本（GatewayClass/Gateway/HTTPRoute）",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
			}, "cluster_id"),
			Annotations: readAnn("探测集群 Gateway API 能力"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.GetGatewayAPIStatus(ctx, in.ClusterID)
		},
	})

	s.registerTool(toolDefinition{
		permission: "resources.read",
		descriptor: ToolDescriptor{
			Name:        "list_resources",
			Description: "列出网络/网关/配置/存储资源（kind 支持: services/ingresses/httproutes/gateways/gatewayclasses/configmaps/secrets/pvcs/storageclasses）",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间（storageclasses/gatewayclasses 可省略，_all 表示全部）"),
				"kind":       strProp("services/ingresses/httproutes/gateways/gatewayclasses/configmaps/secrets/pvcs/storageclasses"),
				"search":     strProp("名称关键字"),
				"page":       intProp("页码"),
				"page_size":  intProp("每页数量"),
			}, "cluster_id", "kind"),
			Annotations: readAnn("列出网络网关配置与存储资源"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				Kind      string `json:"kind"`
				Search    string `json:"search"`
				Page      int    `json:"page"`
				PageSize  int    `json:"page_size"`
			}](raw)
			if err != nil {
				return nil, err
			}
			q := model.ResourceListQuery{Search: in.Search, Page: in.Page, PageSize: in.PageSize}
			switch strings.ToLower(strings.TrimSpace(in.Kind)) {
			case "services", "service":
				return s.clusters.ListServices(ctx, in.ClusterID, in.Namespace, q)
			case "ingresses", "ingress":
				return s.clusters.ListIngresses(ctx, in.ClusterID, in.Namespace, q)
			case "httproutes", "httproute":
				return s.clusters.ListHTTPRoutes(ctx, in.ClusterID, in.Namespace, q)
			case "gateways", "gateway":
				return s.clusters.ListGateways(ctx, in.ClusterID, in.Namespace, q)
			case "gatewayclasses", "gatewayclass":
				return s.clusters.ListGatewayClasses(ctx, in.ClusterID, q)
			case "configmaps", "configmap":
				return s.clusters.ListConfigMaps(ctx, in.ClusterID, in.Namespace, q)
			case "secrets", "secret":
				return s.clusters.ListSecrets(ctx, in.ClusterID, in.Namespace, q)
			case "pvcs", "pvc":
				return s.clusters.ListPVCs(ctx, in.ClusterID, in.Namespace, q)
			case "storageclasses", "storageclass":
				return s.clusters.ListStorageClasses(ctx, in.ClusterID, q)
			default:
				return nil, fmt.Errorf("不支持的资源类型: %s", in.Kind)
			}
		},
	})

	s.registerTool(toolDefinition{
		permission: "resources.read",
		descriptor: ToolDescriptor{
			Name:        "get_resource",
			Description: "获取单个网络/网关/配置/存储资源详情（Secret 自动脱敏，不返回明文）",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间（storageclasses/gatewayclasses 可省略）"),
				"kind":       strProp("services/ingresses/httproutes/gateways/gatewayclasses/configmaps/secrets/pvcs/storageclasses"),
				"name":       strProp("资源名称"),
			}, "cluster_id", "kind", "name"),
			Annotations: readAnn("获取资源详情"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				Kind      string `json:"kind"`
				Name      string `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			switch strings.ToLower(strings.TrimSpace(in.Kind)) {
			case "services", "service":
				return s.clusters.GetService(ctx, in.ClusterID, in.Namespace, in.Name)
			case "ingresses", "ingress":
				return s.clusters.GetIngress(ctx, in.ClusterID, in.Namespace, in.Name)
			case "httproutes", "httproute":
				return s.clusters.GetHTTPRoute(ctx, in.ClusterID, in.Namespace, in.Name)
			case "gateways", "gateway":
				return s.clusters.GetGateway(ctx, in.ClusterID, in.Namespace, in.Name)
			case "gatewayclasses", "gatewayclass":
				return s.clusters.GetGatewayClass(ctx, in.ClusterID, in.Name)
			case "configmaps", "configmap":
				return s.clusters.GetConfigMap(ctx, in.ClusterID, in.Namespace, in.Name)
			case "secrets", "secret":
				return s.clusters.GetSecretMasked(ctx, in.ClusterID, in.Namespace, in.Name)
			case "pvcs", "pvc":
				return s.clusters.GetPVC(ctx, in.ClusterID, in.Namespace, in.Name)
			case "storageclasses", "storageclass":
				return s.clusters.GetStorageClass(ctx, in.ClusterID, in.Name)
			default:
				return nil, fmt.Errorf("不支持的资源类型: %s", in.Kind)
			}
		},
	})

	s.registerTool(toolDefinition{
		permission: "resources.read",
		descriptor: ToolDescriptor{
			Name:        "list_crds",
			Description: "列出集群内的 CustomResourceDefinitions (CRD)",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"search":     strProp("名称或 Group 关键字"),
				"page":       intProp("页码"),
				"page_size":  intProp("每页数量"),
			}, "cluster_id"),
			Annotations: readAnn("列出 CRD"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Search    string `json:"search"`
				Page      int    `json:"page"`
				PageSize  int    `json:"page_size"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.ListCRDs(ctx, in.ClusterID, model.CRDQuery{
				Q:        in.Search,
				Page:     in.Page,
				PageSize: in.PageSize,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "resources.read",
		descriptor: ToolDescriptor{
			Name:        "list_custom_objects",
			Description: "列出指定 CRD 下的自定义资源实例（CustomObjects）",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"crd_name":   strProp("CRD 完整名称"),
				"namespace":  strProp("命名空间（集群级 CRD 可留空）"),
				"search":     strProp("名称关键字"),
				"page":       intProp("页码"),
				"page_size":  intProp("每页数量"),
			}, "cluster_id", "crd_name"),
			Annotations: readAnn("列出自定义资源实例"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				CRDName   string `json:"crd_name"`
				Namespace string `json:"namespace"`
				Search    string `json:"search"`
				Page      int    `json:"page"`
				PageSize  int    `json:"page_size"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.ListCustomObjects(ctx, in.ClusterID, in.CRDName, model.CustomObjectQuery{
				Namespace: in.Namespace,
				Q:         in.Search,
				Page:      in.Page,
				PageSize:  in.PageSize,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "resources.read",
		descriptor: ToolDescriptor{
			Name:        "get_custom_object",
			Description: "获取指定 CRD 单个自定义资源实例（CustomObject）的完整详情与 YAML（例如 Envoy BackendTrafficPolicy / SecurityPolicy / ArgoCD Application）",
			InputSchema: objSchema(map[string]any{
				"cluster_id":  strProp("集群 UUID"),
				"crd_name":    strProp("CRD 完整名称（例如 backendtrafficpolicies.gateway.envoyproxy.io）"),
				"version":     strProp("API 版本（可选，留空自动使用 CRD 首选版本）"),
				"namespace":   strProp("命名空间（集群级 CRD 可留空）"),
				"object_name": strProp("CR 实例名称"),
			}, "cluster_id", "crd_name", "object_name"),
			Annotations: readAnn("获取自定义资源详情"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID  string `json:"cluster_id"`
				CRDName    string `json:"crd_name"`
				Version    string `json:"version"`
				Namespace  string `json:"namespace"`
				ObjectName string `json:"object_name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.GetCustomObject(ctx, in.ClusterID, in.CRDName, in.Version, in.Namespace, in.ObjectName)
		},
	})

	s.registerTool(toolDefinition{
		permission: "resources.read",
		descriptor: ToolDescriptor{
			Name:        "get_custom_object_topology",
			Description: "获取指定自定义资源实例（CustomObject）的关联资源关系拓扑图",
			InputSchema: objSchema(map[string]any{
				"cluster_id":  strProp("集群 UUID"),
				"crd_name":    strProp("CRD 完整名称"),
				"version":     strProp("API 版本（可选，留空自动使用 CRD 首选版本）"),
				"namespace":   strProp("命名空间（集群级 CRD 可留空）"),
				"object_name": strProp("CR 实例名称"),
			}, "cluster_id", "crd_name", "object_name"),
			Annotations: readAnn("获取自定义资源拓扑"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID  string `json:"cluster_id"`
				CRDName    string `json:"crd_name"`
				Version    string `json:"version"`
				Namespace  string `json:"namespace"`
				ObjectName string `json:"object_name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.GetCustomObjectTopology(ctx, in.ClusterID, in.CRDName, in.Version, in.Namespace, in.ObjectName)
		},
	})

	s.registerTool(toolDefinition{
		permission: "resources.write",
		descriptor: ToolDescriptor{
			Name:        "delete_custom_object",
			Description: "删除指定的自定义资源实例（CustomObject，高危操作）",
			InputSchema: objSchema(map[string]any{
				"cluster_id":  strProp("集群 UUID"),
				"crd_name":    strProp("CRD 完整名称"),
				"version":     strProp("API 版本（可选，留空自动使用 CRD 首选版本）"),
				"namespace":   strProp("命名空间（集群级 CRD 可留空）"),
				"object_name": strProp("CR 实例名称"),
			}, "cluster_id", "crd_name", "object_name"),
			Annotations: destructiveAnn("删除自定义资源实例"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID  string `json:"cluster_id"`
				CRDName    string `json:"crd_name"`
				Version    string `json:"version"`
				Namespace  string `json:"namespace"`
				ObjectName string `json:"object_name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if err := s.clusters.DeleteCustomObject(ctx, in.ClusterID, in.CRDName, in.Version, in.Namespace, in.ObjectName); err != nil {
				return nil, err
			}
			return map[string]any{"deleted": true, "crd_name": in.CRDName, "object_name": in.ObjectName}, nil
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.write",
		descriptor: ToolDescriptor{
			Name:        "dry_run_apply_yaml",
			Description: "对多文档 YAML 执行服务端 Dry-Run 预检，不会对集群产生真实写入",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("默认命名空间（可选）"),
				"yaml":       strProp("待预检的 YAML 内容"),
			}, "cluster_id", "yaml"),
			Annotations: readAnn("YAML 预检 (Dry-Run)"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				YAML      string `json:"yaml"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.ApplyClusterYAML(ctx, in.ClusterID, model.ApplyYAMLInput{
				YAML:             in.YAML,
				DefaultNamespace: in.Namespace,
				DryRun:           true,
			})
		},
	})

	// ======================== B. 受控运维写工具 ========================
	s.registerTool(toolDefinition{
		permission: "workloads.write",
		descriptor: ToolDescriptor{
			Name:        "scale_workload",
			Description: "调整 Deployment 或 StatefulSet 的副本数",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"kind":       strProp("deployments 或 statefulsets"),
				"name":       strProp("工作负载名称"),
				"replicas":   intProp("目标副本数（>= 0）"),
			}, "cluster_id", "namespace", "kind", "name", "replicas"),
			Annotations: writeAnn("工作负载扩缩容"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				Kind      string `json:"kind"`
				Name      string `json:"name"`
				Replicas  int32  `json:"replicas"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.ScaleWorkload(ctx, in.ClusterID, in.Namespace, in.Kind, in.Name, model.WorkloadScaleInput{
				Replicas: in.Replicas,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.write",
		descriptor: ToolDescriptor{
			Name:        "restart_workload",
			Description: "对 Deployment/StatefulSet/DaemonSet 触发滚动重启",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"kind":       strProp("deployments/statefulsets/daemonsets"),
				"name":       strProp("工作负载名称"),
			}, "cluster_id", "namespace", "kind", "name"),
			Annotations: writeAnn("工作负载滚动重启"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				Kind      string `json:"kind"`
				Name      string `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.RestartWorkload(ctx, in.ClusterID, in.Namespace, in.Kind, in.Name)
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.write",
		descriptor: ToolDescriptor{
			Name:        "suspend_workload",
			Description: "暂停或恢复 CronJob / Job 的调度执行",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"kind":       strProp("cronjobs 或 jobs"),
				"name":       strProp("工作负载名称"),
				"suspended":  boolProp("true 为暂停，false 为恢复"),
			}, "cluster_id", "namespace", "kind", "name", "suspended"),
			Annotations: writeAnn("暂停/恢复工作负载"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				Kind      string `json:"kind"`
				Name      string `json:"name"`
				Suspended bool   `json:"suspended"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.SetWorkloadSuspended(ctx, in.ClusterID, in.Namespace, in.Kind, in.Name, model.WorkloadSuspendInput{
				Suspended: in.Suspended,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.write",
		descriptor: ToolDescriptor{
			Name:        "trigger_cronjob",
			Description: "立即手动触发一次 CronJob",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"name":       strProp("CronJob 名称"),
			}, "cluster_id", "namespace", "name"),
			Annotations: writeAnn("手动触发 CronJob"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				Name      string `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.TriggerCronJob(ctx, in.ClusterID, in.Namespace, "cronjobs", in.Name)
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.write",
		descriptor: ToolDescriptor{
			Name:        "rollback_deployment",
			Description: "将 Deployment 回滚到指定的历史 revision 版本号（0 表示回滚到上一版）",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"name":       strProp("Deployment 名称"),
				"revision":   intProp("目标 Revision 编号（可选，0 为上一版本）"),
			}, "cluster_id", "namespace", "name"),
			Annotations: writeAnn("Deployment 版本回滚"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				Name      string `json:"name"`
				Revision  int64  `json:"revision"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.RollbackDeployment(ctx, in.ClusterID, in.Namespace, in.Name, model.WorkloadRollbackInput{
				Revision: in.Revision,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "clusters.write",
		descriptor: ToolDescriptor{
			Name:        "cordon_node",
			Description: "封锁节点（禁止新 Pod 调度）或解除封锁（恢复调度）",
			InputSchema: objSchema(map[string]any{
				"cluster_id":    strProp("集群 UUID"),
				"node_name":     strProp("节点名称"),
				"unschedulable": boolProp("true 为封锁，false 为恢复调度"),
			}, "cluster_id", "node_name", "unschedulable"),
			Annotations: writeAnn("节点封锁/解封"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID     string `json:"cluster_id"`
				NodeName      string `json:"node_name"`
				Unschedulable bool   `json:"unschedulable"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.SetNodeUnschedulable(ctx, in.ClusterID, in.NodeName, model.NodeCordonInput{
				Unschedulable: in.Unschedulable,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.write",
		descriptor: ToolDescriptor{
			Name:        "update_configmap_data",
			Description: "更新指定 ConfigMap 的键值数据",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"name":       strProp("ConfigMap 名称"),
				"data":       map[string]any{"type": "object", "description": "完整键值对（string -> string）"},
			}, "cluster_id", "namespace", "name", "data"),
			Annotations: writeAnn("更新 ConfigMap 配置"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string            `json:"cluster_id"`
				Namespace string            `json:"namespace"`
				Name      string            `json:"name"`
				Data      map[string]string `json:"data"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.UpdateConfigMapData(ctx, in.ClusterID, in.Namespace, in.Name, model.ResourceDataInput{
				Data: in.Data,
			})
		},
	})

	// ======================== C. 高危/破坏性写工具 ========================
	s.registerTool(toolDefinition{
		permission: "workloads.write",
		descriptor: ToolDescriptor{
			Name:        "delete_pod",
			Description: "删除指定 Pod（由控制器管理的 Pod 将被自动重建）",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"pod_name":   strProp("Pod 名称"),
			}, "cluster_id", "namespace", "pod_name"),
			Annotations: destructiveAnn("删除 Pod"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				PodName   string `json:"pod_name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if err := s.clusters.DeletePod(ctx, in.ClusterID, in.Namespace, in.PodName); err != nil {
				return nil, err
			}
			return map[string]any{"deleted": true, "pod": in.PodName}, nil
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.write",
		descriptor: ToolDescriptor{
			Name:        "delete_workload",
			Description: "删除指定工作负载（高危操作）",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"kind":       strProp("deployments/statefulsets/daemonsets/jobs/cronjobs"),
				"name":       strProp("工作负载名称"),
			}, "cluster_id", "namespace", "kind", "name"),
			Annotations: destructiveAnn("删除工作负载"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				Kind      string `json:"kind"`
				Name      string `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if err := s.clusters.DeleteWorkload(ctx, in.ClusterID, in.Namespace, in.Kind, in.Name); err != nil {
				return nil, err
			}
			return map[string]any{"deleted": true, "kind": in.Kind, "name": in.Name}, nil
		},
	})

	s.registerTool(toolDefinition{
		permission: "clusters.write",
		descriptor: ToolDescriptor{
			Name:        "drain_node",
			Description: "封锁并驱逐节点上的工作负载（高危运维操作）",
			InputSchema: objSchema(map[string]any{
				"cluster_id":           strProp("集群 UUID"),
				"node_name":            strProp("节点名称"),
				"ignore_daemonsets":    boolProp("是否忽略 DaemonSet，默认 true"),
				"delete_emptydir_data": boolProp("是否允许删除 emptyDir 数据，默认 false"),
				"force":                boolProp("是否强制驱逐孤立 Pod，默认 false"),
			}, "cluster_id", "node_name"),
			Annotations: destructiveAnn("驱逐节点 (Drain)"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID          string `json:"cluster_id"`
				NodeName           string `json:"node_name"`
				IgnoreDaemonSets   *bool  `json:"ignore_daemonsets"`
				DeleteEmptyDirData *bool  `json:"delete_emptydir_data"`
				Force              *bool  `json:"force"`
			}](raw)
			if err != nil {
				return nil, err
			}
			ignoreDS := true
			if in.IgnoreDaemonSets != nil {
				ignoreDS = *in.IgnoreDaemonSets
			}
			delEmpty := false
			if in.DeleteEmptyDirData != nil {
				delEmpty = *in.DeleteEmptyDirData
			}
			force := false
			if in.Force != nil {
				force = *in.Force
			}
			return s.clusters.DrainNode(ctx, in.ClusterID, in.NodeName, model.NodeDrainInput{
				IgnoreDaemonSets:   ignoreDS,
				DeleteEmptyDirData: delEmpty,
				Force:              force,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.write",
		descriptor: ToolDescriptor{
			Name:        "apply_cluster_yaml",
			Description: "向集群正式应用多文档 YAML 清单（高危操作，建议先执行 dry_run_apply_yaml 预检）",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("默认命名空间（可选）"),
				"yaml":       strProp("完整 YAML 内容"),
			}, "cluster_id", "yaml"),
			Annotations: destructiveAnn("应用 YAML 清单"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				YAML      string `json:"yaml"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.ApplyClusterYAML(ctx, in.ClusterID, model.ApplyYAMLInput{
				YAML:             in.YAML,
				DefaultNamespace: in.Namespace,
				DryRun:           false,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "workloads.write",
		descriptor: ToolDescriptor{
			Name:        "delete_resource",
			Description: "删除指定的网络/网关/配置/存储资源（高危操作）",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间（storageclasses/gatewayclasses 可省略）"),
				"kind":       strProp("services/ingresses/httproutes/gateways/gatewayclasses/configmaps/secrets/pvcs/storageclasses"),
				"name":       strProp("资源名称"),
			}, "cluster_id", "kind", "name"),
			Annotations: destructiveAnn("删除 K8s 资源"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				Kind      string `json:"kind"`
				Name      string `json:"name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			var errDel error
			switch strings.ToLower(strings.TrimSpace(in.Kind)) {
			case "services", "service":
				errDel = s.clusters.DeleteService(ctx, in.ClusterID, in.Namespace, in.Name)
			case "ingresses", "ingress":
				errDel = s.clusters.DeleteIngress(ctx, in.ClusterID, in.Namespace, in.Name)
			case "httproutes", "httproute":
				errDel = s.clusters.DeleteHTTPRoute(ctx, in.ClusterID, in.Namespace, in.Name)
			case "gateways", "gateway":
				errDel = s.clusters.DeleteGateway(ctx, in.ClusterID, in.Namespace, in.Name)
			case "gatewayclasses", "gatewayclass":
				errDel = s.clusters.DeleteGatewayClass(ctx, in.ClusterID, in.Name)
			case "configmaps", "configmap":
				errDel = s.clusters.DeleteConfigMap(ctx, in.ClusterID, in.Namespace, in.Name)
			case "secrets", "secret":
				errDel = s.clusters.DeleteSecret(ctx, in.ClusterID, in.Namespace, in.Name)
			case "pvcs", "pvc":
				errDel = s.clusters.DeletePVC(ctx, in.ClusterID, in.Namespace, in.Name)
			case "storageclasses", "storageclass":
				errDel = s.clusters.DeleteStorageClass(ctx, in.ClusterID, in.Name)
			default:
				return nil, fmt.Errorf("不支持的资源类型: %s", in.Kind)
			}
			if errDel != nil {
				return nil, errDel
			}
			return map[string]any{"deleted": true, "kind": in.Kind, "name": in.Name}, nil
		},
	})

	// ======================== D. 节点宿主机 SSH 与容器命令执行工具 ========================
	s.registerTool(toolDefinition{
		permission: "nodes.ssh",
		descriptor: ToolDescriptor{
			Name:        "get_node_ssh_profile",
			Description: "查询目标节点是否已保存 SSH 连接配置（返回主机、端口、用户名与认证类型，不返回密钥明文）",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"node_name":  strProp("节点名称"),
			}, "cluster_id", "node_name"),
			Annotations: readAnn("查询节点 SSH 配置"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				NodeName  string `json:"node_name"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.GetNodeSSHProfile(ctx, in.ClusterID, in.NodeName)
		},
	})

	s.registerTool(toolDefinition{
		permission: "nodes.ssh",
		descriptor: ToolDescriptor{
			Name:        "list_node_ssh_files",
			Description: "通过已保存的节点 SSH 凭证列出宿主机指定目录下的文件",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"node_name":  strProp("节点名称"),
				"path":       strProp("宿主机绝对路径，默认 /"),
			}, "cluster_id", "node_name"),
			Annotations: readAnn("浏览节点宿主机文件"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				NodeName  string `json:"node_name"`
				Path      string `json:"path"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.ListNodeSSHFiles(ctx, in.ClusterID, in.NodeName, in.Path)
		},
	})

	s.registerTool(toolDefinition{
		permission: "nodes.ssh",
		descriptor: ToolDescriptor{
			Name:        "exec_node_ssh_command",
			Description: "通过已保存的节点 SSH 凭证直接连接目标服务器并执行 Shell 命令（需提前在节点 WebSSH 中保存过连接凭证），返回 stdout/stderr/exit_code",
			InputSchema: objSchema(map[string]any{
				"cluster_id":      strProp("集群 UUID"),
				"node_name":       strProp("目标节点名称"),
				"command":         strProp("要在宿主机上执行的 Shell 命令（例如 df -h, nvidia-smi, systemctl status kubelet 等）"),
				"timeout_seconds": intProp("命令超时时间（秒），默认 60，最大 300"),
			}, "cluster_id", "node_name", "command"),
			Annotations: destructiveAnn("节点服务器执行 SSH 命令"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID      string `json:"cluster_id"`
				NodeName       string `json:"node_name"`
				Command        string `json:"command"`
				TimeoutSeconds int    `json:"timeout_seconds"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.ExecNodeSSHCommand(ctx, in.ClusterID, in.NodeName, in.Command, in.TimeoutSeconds)
		},
	})

	s.registerTool(toolDefinition{
		permission: "pods.exec",
		descriptor: ToolDescriptor{
			Name:        "list_pod_files",
			Description: "列出指定 Pod 容器内某个目录下的文件列表",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"namespace":  strProp("命名空间名称"),
				"pod_name":   strProp("Pod 名称"),
				"container":  strProp("容器名称（单容器可省略）"),
				"path":       strProp("容器内目录路径，默认 /"),
			}, "cluster_id", "namespace", "pod_name"),
			Annotations: readAnn("浏览容器文件"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				PodName   string `json:"pod_name"`
				Container string `json:"container"`
				Path      string `json:"path"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.ListPodFiles(ctx, in.ClusterID, in.Namespace, in.PodName, in.Container, in.Path)
		},
	})

	s.registerTool(toolDefinition{
		permission: "pods.exec",
		descriptor: ToolDescriptor{
			Name:        "exec_pod_command",
			Description: "在指定 Pod 容器内执行非交互式 Shell 命令并返回 stdout/stderr/exit_code",
			InputSchema: objSchema(map[string]any{
				"cluster_id":      strProp("集群 UUID"),
				"namespace":       strProp("命名空间名称"),
				"pod_name":        strProp("Pod 名称"),
				"container":       strProp("容器名称（单容器可省略）"),
				"command":         strProp("要在容器内执行的命令"),
				"timeout_seconds": intProp("超时时间（秒），默认 60，最大 300"),
			}, "cluster_id", "namespace", "pod_name", "command"),
			Annotations: destructiveAnn("Pod 容器内执行命令"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID      string `json:"cluster_id"`
				Namespace      string `json:"namespace"`
				PodName        string `json:"pod_name"`
				Container      string `json:"container"`
				Command        string `json:"command"`
				TimeoutSeconds int    `json:"timeout_seconds"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.ExecPodCommand(ctx, in.ClusterID, in.Namespace, in.PodName, in.Container, in.Command, in.TimeoutSeconds)
		},
	})

	s.registerTool(toolDefinition{
		permission: "clusters.write",
		descriptor: ToolDescriptor{
			Name:        "update_node_metadata",
			Description: "更新集群节点的标签（Labels）和污点（Taints）",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"node_name":  strProp("节点名称"),
				"labels":     map[string]any{"type": "object", "description": "完整标签键值对"},
				"taints":     map[string]any{"type": "array", "description": "污点列表 [{key, value, effect}]"},
			}, "cluster_id", "node_name"),
			Annotations: writeAnn("更新节点标签与污点"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string             `json:"cluster_id"`
				NodeName  string             `json:"node_name"`
				Labels    *map[string]string `json:"labels"`
				Taints    *[]model.NodeTaint `json:"taints"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.UpdateNodeMetadata(ctx, in.ClusterID, in.NodeName, model.NodeMetadataInput{
				Labels: in.Labels,
				Taints: in.Taints,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "namespaces.write",
		descriptor: ToolDescriptor{
			Name:        "create_namespace",
			Description: "在指定集群中创建新的 Kubernetes Namespace",
			InputSchema: objSchema(map[string]any{
				"cluster_id":  strProp("集群 UUID"),
				"name":        strProp("命名空间名称（小写字母、数字和连字符）"),
				"alias":       strProp("显示别名（可选）"),
				"description": strProp("说明备注（可选）"),
				"labels":      map[string]any{"type": "object", "description": "自定义标签（可选）"},
			}, "cluster_id", "name"),
			Annotations: writeAnn("创建命名空间"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID   string            `json:"cluster_id"`
				Name        string            `json:"name"`
				Alias       string            `json:"alias"`
				Description string            `json:"description"`
				Labels      map[string]string `json:"labels"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.CreateNamespace(ctx, in.ClusterID, model.NamespaceCreateInput{
				Name:        in.Name,
				DisplayName: in.Alias,
				Description: in.Description,
				Labels:      in.Labels,
			})
		},
	})

	s.registerTool(toolDefinition{
		permission: "namespaces.write",
		descriptor: ToolDescriptor{
			Name:        "update_namespace_quota",
			Description: "配置或关闭指定命名空间的 ResourceQuota 与默认 LimitRange 资源配额",
			InputSchema: objSchema(map[string]any{
				"cluster_id":             strProp("集群 UUID"),
				"namespace":              strProp("命名空间名称"),
				"enabled":                boolProp("是否启用受管配额（false 将移除受管 ResourceQuota/LimitRange）"),
				"cpu_request":            strProp("CPU Request 总上限（如 4 / 4000m）"),
				"cpu_limit":              strProp("CPU Limit 总上限（如 8）"),
				"memory_request":         strProp("内存 Request 总上限（如 8Gi）"),
				"memory_limit":           strProp("内存 Limit 总上限（如 16Gi）"),
				"pod_limit":              intProp("Pod 数量上限"),
				"default_cpu_request":    strProp("容器默认 CPU Request（如 100m）"),
				"default_cpu_limit":      strProp("容器默认 CPU Limit（如 500m）"),
				"default_memory_request": strProp("容器默认内存 Request（如 128Mi）"),
				"default_memory_limit":   strProp("容器默认内存 Limit（如 512Mi）"),
			}, "cluster_id", "namespace", "enabled"),
			Annotations: writeAnn("更新命名空间配额"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Namespace string `json:"namespace"`
				model.NamespaceQuotaConfig
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.UpdateNamespaceQuota(ctx, in.ClusterID, in.Namespace, in.NamespaceQuotaConfig)
		},
	})

	// ======================== E. 集群纳管与生命周期管理 ========================
	s.registerTool(toolDefinition{
		permission: "clusters.read",
		descriptor: ToolDescriptor{
			Name:        "sync_cluster",
			Description: "立即同步指定集群的健康状态、Kubernetes 版本、节点数量与资源水位快照",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
			}, "cluster_id"),
			Annotations: readAnn("同步集群状态快照"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.Sync(ctx, in.ClusterID)
		},
	})
	s.registerTool(toolDefinition{
		permission: "clusters.write",
		descriptor: ToolDescriptor{
			Name:        "test_cluster_connection",
			Description: "测试指定 KubeConfig 的连通性、Kubernetes 版本、节点数及是否重复纳管（只读探测，不会落库）",
			InputSchema: objSchema(map[string]any{
				"kubeconfig":               strProp("完整 KubeConfig YAML 文本（注意 server 地址须为控制面可达地址，不能是 127.0.0.1）"),
				"proxy_url":                strProp("可选 HTTP/HTTPS/SOCKS5 代理地址"),
				"insecure_skip_tls_verify": boolProp("是否跳过 TLS 证书校验，默认 false"),
				"exclude_cluster_id":       strProp("可选，更新已有集群凭证时排除该集群 UUID 的重复检测"),
			}, "kubeconfig"),
			Annotations: openWorldWriteAnn("测试集群连通性"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[model.ClusterTestConnectionInput](raw)
			if err != nil {
				return nil, err
			}
			return s.clusters.TestConnection(ctx, in)
		},
	})

	s.registerTool(toolDefinition{
		permission: "clusters.write",
		descriptor: ToolDescriptor{
			Name:        "create_cluster",
			Description: "将一个新的 Kubernetes 集群通过 KubeConfig 纳管添加到 AeroKube 平台（建议先用 test_cluster_connection 预检）",
			InputSchema: objSchema(map[string]any{
				"code":                     strProp("集群唯一编码（小写字母开头，仅含小写字母/数字/连字符，如 dev-150）"),
				"name":                     strProp("集群显示名称（如 150 集群）"),
				"environment":              strProp("环境标识: dev / test / staging / prod，默认 dev"),
				"kubeconfig":               strProp("完整 KubeConfig YAML 文本"),
				"description":              strProp("可选说明备注"),
				"region":                   strProp("可选地域/机房标识"),
				"labels":                   map[string]any{"type": "object", "description": "可选集群标签键值对"},
				"proxy_url":                strProp("可选代理地址"),
				"insecure_skip_tls_verify": boolProp("是否跳过 TLS 证书校验，默认 false"),
			}, "code", "name", "kubeconfig"),
			Annotations: writeAnn("添加纳管集群"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[model.ClusterCreateInput](raw)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(in.Environment) == "" {
				in.Environment = "dev"
			}
			return s.clusters.Create(ctx, in)
		},
	})

	s.registerTool(toolDefinition{
		permission: "clusters.write",
		descriptor: ToolDescriptor{
			Name:        "update_cluster",
			Description: "更新已纳管集群的名称、环境、备注、地域、标签、代理或启用状态",
			InputSchema: objSchema(map[string]any{
				"cluster_id":               strProp("集群 UUID"),
				"name":                     strProp("新的集群名称（可选）"),
				"description":              strProp("新的说明备注（可选）"),
				"environment":              strProp("新的环境标识: dev / test / staging / prod（可选）"),
				"region":                   strProp("新的地域标识（可选）"),
				"labels":                   map[string]any{"type": "object", "description": "新的标签键值对（可选）"},
				"proxy_url":                strProp("新的代理地址（可选）"),
				"insecure_skip_tls_verify": boolProp("是否跳过 TLS 校验（可选）"),
				"enabled":                  boolProp("是否启用巡检纳管（可选）"),
				"version":                  intProp("乐观锁版本号（可选，留空自动获取最新版本）"),
			}, "cluster_id"),
			Annotations: writeAnn("更新集群配置"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				model.ClusterPatchInput
			}](raw)
			if err != nil {
				return nil, err
			}
			if in.Version <= 0 {
				curr, gErr := s.clusters.Get(ctx, in.ClusterID)
				if gErr != nil {
					return nil, gErr
				}
				in.Version = curr.Version
			}
			return s.clusters.Patch(ctx, in.ClusterID, in.ClusterPatchInput)
		},
	})

	s.registerTool(toolDefinition{
		permission: "clusters.write",
		descriptor: ToolDescriptor{
			Name:        "update_cluster_credential",
			Description: "更新/轮换已纳管集群的 KubeConfig 凭证",
			InputSchema: objSchema(map[string]any{
				"cluster_id":               strProp("集群 UUID"),
				"kubeconfig":               strProp("新的完整 KubeConfig YAML 文本"),
				"proxy_url":                strProp("可选新的代理地址"),
				"insecure_skip_tls_verify": boolProp("可选是否跳过 TLS 校验"),
				"version":                  intProp("乐观锁版本号（可选，留空自动获取最新版本）"),
			}, "cluster_id", "kubeconfig"),
			Annotations: writeAnn("更新集群凭证"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				model.ClusterCredentialInput
			}](raw)
			if err != nil {
				return nil, err
			}
			if in.Version <= 0 {
				curr, gErr := s.clusters.Get(ctx, in.ClusterID)
				if gErr != nil {
					return nil, gErr
				}
				in.Version = curr.Version
			}
			return s.clusters.UpdateCredential(ctx, in.ClusterID, in.ClusterCredentialInput)
		},
	})

	s.registerTool(toolDefinition{
		permission: "clusters.write",
		descriptor: ToolDescriptor{
			Name:        "delete_cluster",
			Description: "从 AeroKube 平台移除纳管集群（高危操作，仅解绑平台记录不会销毁目标集群）",
			InputSchema: objSchema(map[string]any{
				"cluster_id": strProp("集群 UUID"),
				"version":    intProp("乐观锁版本号（可选，留空自动获取最新版本）"),
			}, "cluster_id"),
			Annotations: destructiveAnn("移除纳管集群"),
		},
		handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			in, err := decodeArgs[struct {
				ClusterID string `json:"cluster_id"`
				Version   int64  `json:"version"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if in.Version <= 0 {
				curr, gErr := s.clusters.Get(ctx, in.ClusterID)
				if gErr != nil {
					return nil, gErr
				}
				in.Version = curr.Version
			}
			if err := s.clusters.Delete(ctx, in.ClusterID, in.Version); err != nil {
				return nil, err
			}
			return map[string]any{"deleted": true, "cluster_id": in.ClusterID}, nil
		},
	})
}
