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
