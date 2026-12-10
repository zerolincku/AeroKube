import type { AIQuickLaunchRequest } from '@/store/slices/aiSlice';

type LaunchPayload = Omit<AIQuickLaunchRequest, 'id'>;

function isEnglish(lang?: string): boolean {
  return Boolean(lang && lang.toLowerCase().startsWith('en'));
}

export function buildClusterDiagnoseLaunch({
  clusterId,
  clusterName,
  lang,
}: {
  clusterId: string;
  clusterName?: string;
  lang?: string;
}): LaunchPayload {
  const label = clusterName?.trim() || clusterId;
  if (isEnglish(lang)) {
    return {
      title: `AI Diagnose · ${label}`,
      mode: 'read_only',
      clusterId,
      namespace: '',
      newSession: true,
      prompt: [
        `Perform a comprehensive read-only health diagnosis for Kubernetes cluster "${label}" (cluster_id: ${clusterId}).`,
        'Use read-only MCP tools only (such as get_cluster_diagnostics, list_nodes, get_node_metrics, list_cluster_events with event_type=Warning, and list_pods across namespaces). Do not make any mutations.',
        'Structure the report with:',
        '1. Overall Health & Control Plane (API server, core components, certificate expiry, kubelet skew)',
        '2. Node Readiness, Resource Utilization & Pressure Conditions',
        '3. Abnormal / Restarting Pods & Root Cause Analysis',
        '4. Recent Warning Events Summary',
        '5. Prioritized Troubleshooting & Remediation Recommendations',
      ].join('\n'),
    };
  }
  return {
    title: `一键诊断 · ${label}`,
    mode: 'read_only',
    clusterId,
    namespace: '',
    newSession: true,
    prompt: [
      `请对 Kubernetes 集群「${label}」（cluster_id: ${clusterId}）执行一次全面的一键只读健康诊断。`,
      '请仅调用只读 MCP 工具（如 get_cluster_diagnostics、list_nodes、get_node_metrics、list_cluster_events 筛选 Warning 事件、list_pods 排查异常容器组），禁止执行任何变更操作。',
      '请按以下结构输出诊断报告：',
      '1. 集群控制面与核心组件健康度（含证书有效期、Kubelet 版本偏差）',
      '2. 节点就绪态、资源水位（CPU/内存/超售）与压力告警',
      '3. 异常或高重启 Pod 根因定位',
      '4. 近期 Warning 告警事件归类摘要',
      '5. 按优先级排序的排查步骤与优化建议',
    ].join('\n'),
  };
}

export function buildNodeDiagnoseLaunch({
  clusterId,
  nodeName,
  lang,
}: {
  clusterId: string;
  nodeName: string;
  lang?: string;
}): LaunchPayload {
  if (isEnglish(lang)) {
    return {
      title: `AI Diagnose · Node ${nodeName}`,
      mode: 'read_only',
      clusterId,
      namespace: '',
      newSession: true,
      prompt: [
        `Perform a read-only diagnosis for Kubernetes Node "${nodeName}" (cluster_id: ${clusterId}).`,
        'Inspect node conditions, taints/cordon state, CPU/memory/GPU requests & live metrics, node events, and abnormal Pods scheduled on this node using read-only MCP tools only (get_node, get_node_metrics, list_node_events, list_pods).',
        'Summarize findings and prioritized next steps without making any changes.',
      ].join('\n'),
    };
  }
  return {
    title: `AI 诊断 · 节点 ${nodeName}`,
    mode: 'read_only',
    clusterId,
    namespace: '',
    newSession: true,
    prompt: [
      `请对集群节点「${nodeName}」（cluster_id: ${clusterId}）执行只读健康诊断。`,
      '请仅使用只读 MCP 工具（get_node、get_node_metrics、list_node_events、list_pods 按节点筛选），排查节点条件/压力状态、污点与封锁状态、CPU/内存/GPU 水位、近期节点事件及该节点上的异常 Pod，并给出按优先级排序的排查建议（不执行任何变更）。',
    ].join('\n'),
  };
}

export function buildNamespaceDiagnoseLaunch({
  clusterId,
  namespace,
  lang,
}: {
  clusterId: string;
  namespace: string;
  lang?: string;
}): LaunchPayload {
  if (isEnglish(lang)) {
    return {
      title: `AI Diagnose · NS ${namespace}`,
      mode: 'read_only',
      clusterId,
      namespace,
      newSession: true,
      prompt: [
        `Perform a read-only health diagnosis for Namespace "${namespace}" (cluster_id: ${clusterId}).`,
        'Use read-only MCP tools only (get_namespace, list_pods, list_workloads, list_events with event_type=Warning, list_resources for pvcs/resourcequotas) to check quota utilization, abnormal workloads/Pods, pending PVCs, and recent Warning events.',
        'Summarize findings and prioritized recommendations without modifying anything.',
      ].join('\n'),
    };
  }
  return {
    title: `AI 诊断 · 命名空间 ${namespace}`,
    mode: 'read_only',
    clusterId,
    namespace,
    newSession: true,
    prompt: [
      `请对命名空间「${namespace}」（cluster_id: ${clusterId}）执行只读健康诊断。`,
      '请仅使用只读 MCP 工具（get_namespace、list_pods、list_workloads、list_events 筛选 Warning、list_resources 检查 PVC/配额），排查资源配额水位、异常工作负载/Pod、未绑定存储卷与近期告警事件，并给出优先级建议（不执行任何变更）。',
    ].join('\n'),
  };
}

export function buildWorkloadDiagnoseLaunch({
  clusterId,
  namespace,
  kind,
  name,
  lang,
}: {
  clusterId: string;
  namespace: string;
  kind: string;
  name: string;
  lang?: string;
}): LaunchPayload {
  if (isEnglish(lang)) {
    return {
      title: `AI Diagnose · ${name}`,
      mode: 'read_only',
      clusterId,
      namespace,
      newSession: true,
      prompt: [
        `Perform a read-only diagnosis for Kubernetes workload "${kind}/${name}" in namespace "${namespace}" (cluster_id: ${clusterId}).`,
        'Use read-only MCP tools only (get_workload, get_workload_topology, list_pods, list_events, and get_pod_logs for any unhealthy Pod) to analyze rollout/replica status, pod template configuration, probes/resources, associated Service/PVC/HPA/PDB, and recent errors.',
        'Provide root cause analysis and actionable recommendations without making any changes.',
      ].join('\n'),
    };
  }
  return {
    title: `AI 诊断 · ${name}`,
    mode: 'read_only',
    clusterId,
    namespace,
    newSession: true,
    prompt: [
      `请对命名空间「${namespace}」下的工作负载「${kind}/${name}」（cluster_id: ${clusterId}）执行只读健康诊断。`,
      '请仅使用只读 MCP 工具（get_workload、get_workload_topology、list_pods、list_events，以及对异常 Pod 调用 get_pod_logs），排查副本就绪与滚动发布状态、容器规格/探针/资源配额、关联网络存储与近期报错，输出根因定位和修复建议（不执行任何变更）。',
    ].join('\n'),
  };
}

export function buildPodDiagnoseLaunch({
  clusterId,
  namespace,
  podName,
  lang,
}: {
  clusterId: string;
  namespace: string;
  podName: string;
  lang?: string;
}): LaunchPayload {
  if (isEnglish(lang)) {
    return {
      title: `AI Diagnose · Pod ${podName}`,
      mode: 'read_only',
      clusterId,
      namespace,
      newSession: true,
      prompt: [
        `Perform a read-only root-cause diagnosis for Pod "${namespace}/${podName}" (cluster_id: ${clusterId}).`,
        'Use read-only MCP tools only (get_pod, get_pod_logs including previous if restarted, list_events, get_pod_topology) to analyze container states, termination/exit codes, probes, resource limits, events, and logs.',
        'Provide a concise root cause analysis and actionable remediation suggestions without modifying the cluster.',
      ].join('\n'),
    };
  }
  return {
    title: `AI 诊断 · Pod ${podName}`,
    mode: 'read_only',
    clusterId,
    namespace,
    newSession: true,
    prompt: [
      `请对容器组「${namespace}/${podName}」（cluster_id: ${clusterId}）执行只读根因诊断。`,
      '请仅使用只读 MCP 工具（get_pod、get_pod_logs 如有重启一并检查 previous 日志、list_events、get_pod_topology），分析容器状态、退出码/重启原因、探针配置、资源配额、关联事件与日志报错，输出清晰根因定位和修复建议（不执行任何变更）。',
    ].join('\n'),
  };
}

export function buildCustomObjectDiagnoseLaunch({
  clusterId,
  crdName,
  kind,
  version,
  namespace,
  objectName,
  lang,
}: {
  clusterId: string;
  crdName: string;
  kind: string;
  version?: string;
  namespace?: string;
  objectName: string;
  lang?: string;
}): LaunchPayload {
  const scopeLabel = namespace ? `${namespace}/${objectName}` : objectName;
  if (isEnglish(lang)) {
    return {
      title: `AI Diagnose · ${kind} ${objectName}`,
      mode: 'read_only',
      clusterId,
      namespace: namespace || '',
      newSession: true,
      prompt: [
        `Perform a read-only diagnosis for Custom Resource ${kind} "${scopeLabel}" (crd_name: ${crdName}${version ? `, version: ${version}` : ''}, cluster_id: ${clusterId}).`,
        'Use read-only MCP tools only (get_custom_object, get_custom_object_topology, list_events or list_cluster_events) to inspect spec/status conditions, owned child workloads/Pods, and any reconciliation warnings or errors.',
        'Provide root cause analysis and recommendations without making any mutations.',
      ].join('\n'),
    };
  }
  return {
    title: `AI 诊断 · ${kind} ${objectName}`,
    mode: 'read_only',
    clusterId,
    namespace: namespace || '',
    newSession: true,
    prompt: [
      `请对自定义资源 ${kind}「${scopeLabel}」（crd_name: ${crdName}${version ? `，version: ${version}` : ''}，cluster_id: ${clusterId}）执行只读诊断。`,
      '请仅使用只读 MCP 工具（get_custom_object、get_custom_object_topology、list_events / list_cluster_events），排查 spec 与 status conditions、关联下级资源/Pod 状态以及控制器调谐告警，给出根因分析与建议（不执行任何变更）。',
    ].join('\n'),
  };
}

export function buildHelmReleaseDiagnoseLaunch({
  clusterId,
  namespace,
  releaseName,
  lang,
}: {
  clusterId: string;
  namespace: string;
  releaseName: string;
  lang?: string;
}): LaunchPayload {
  if (isEnglish(lang)) {
    return {
      title: `AI Diagnose · Helm ${releaseName}`,
      mode: 'read_only',
      clusterId,
      namespace,
      newSession: true,
      prompt: [
        `Perform a read-only health diagnosis for Helm Release "${namespace}/${releaseName}" (cluster_id: ${clusterId}).`,
        'Use read-only MCP tools only (get_helm_release, list_pods, list_events) to inspect release status, values, managed resources, unhealthy Pods, and recent events.',
        'Summarize findings and recommendations without modifying the cluster.',
      ].join('\n'),
    };
  }
  return {
    title: `AI 诊断 · Helm ${releaseName}`,
    mode: 'read_only',
    clusterId,
    namespace,
    newSession: true,
    prompt: [
      `请对 Helm 发布「${namespace}/${releaseName}」（cluster_id: ${clusterId}）执行只读健康诊断。`,
      '请仅使用只读 MCP 工具（get_helm_release、list_pods、list_events），检查发布状态、Values 配置、托管资源运行情况、关联异常 Pod 与近期告警事件，输出排查结论和建议（不执行任何变更）。',
    ].join('\n'),
  };
}

export function buildResourceDiagnoseLaunch({
  clusterId,
  namespace,
  kind,
  kindLabel,
  name,
  lang,
}: {
  clusterId: string;
  namespace?: string;
  kind: string;
  kindLabel?: string;
  name: string;
  lang?: string;
}): LaunchPayload {
  const displayKind = kindLabel || kind;
  const target = namespace ? `${namespace}/${name}` : name;
  if (isEnglish(lang)) {
    return {
      title: `AI Diagnose · ${displayKind} ${name}`,
      mode: 'read_only',
      clusterId,
      namespace: namespace || '',
      newSession: true,
      prompt: [
        `Perform a read-only configuration and health diagnosis for Kubernetes resource ${displayKind} "${target}" (kind: ${kind}, cluster_id: ${clusterId}).`,
        'Use read-only MCP tools only (get_resource, list_events or list_cluster_events, and related read-only queries as needed) to check status, configuration pitfalls, selector/target bindings, and recent Warning events.',
        'Summarize findings and actionable suggestions without making any changes.',
      ].join('\n'),
    };
  }
  return {
    title: `AI 诊断 · ${displayKind} ${name}`,
    mode: 'read_only',
    clusterId,
    namespace: namespace || '',
    newSession: true,
    prompt: [
      `请对 Kubernetes 资源 ${displayKind}「${target}」（kind: ${kind}，cluster_id: ${clusterId}）执行只读配置与健康诊断。`,
      '请仅使用只读 MCP 工具（get_resource、list_events / list_cluster_events 及必要的关联只读查询），检查资源状态、配置合理性、选择器/后端关联情况与近期告警事件，输出清晰诊断结论和优化建议（不执行任何变更）。',
    ].join('\n'),
  };
}
