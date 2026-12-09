export type WorkloadKind = 'deployments' | 'statefulsets' | 'daemonsets' | 'jobs' | 'cronjobs';

export interface K8sClusterMeta { name: string; labels: Record<string, string>; created_at: string; }
export interface K8sNamespacedMeta extends K8sClusterMeta { namespace: string; }
export type K8sDetail<T, Extra = unknown> = T & { annotations: Record<string, string>; yaml: string } & Extra;

export interface WorkloadContainerSpec {
  name: string; image: string; ports: string[]; init?: boolean;
  cpu_request?: string; cpu_limit?: string; memory_request?: string; memory_limit?: string;
}
export interface K8sCondition { type: string; status: string; reason?: string; message?: string; }

export interface WorkloadItem extends K8sNamespacedMeta {
  kind: WorkloadKind; status: string;
  desired_replicas: number; ready_replicas: number; updated_replicas: number; available_replicas: number;
  images: string[]; selector: string; strategy: string;
  service_name?: string; paused?: boolean; restarted_at?: string;
  schedule?: string; concurrency_policy?: string; active_jobs?: number; succeeded?: number; failed?: number;
  start_time?: string; completion_time?: string; last_schedule_time?: string; last_successful_time?: string;
}
export type WorkloadDetail = K8sDetail<WorkloadItem, { containers: WorkloadContainerSpec[]; conditions: K8sCondition[] }>;

export interface DeploymentRevisionItem {
  revision: number; replica_set: string; images: string[]; replicas: number; ready: number;
  current: boolean; change_cause?: string; created_at: string;
}

export interface PodContainerStatus {
  name: string; image: string; ready: boolean; restart_count: number; state: string;
  reason?: string; message?: string; init?: boolean;
  cpu_request_milli?: number; cpu_limit_milli?: number; memory_request_bytes?: number; memory_limit_bytes?: number;
}
export interface PodItem extends K8sNamespacedMeta {
  status: string; phase: string; ready_containers: number; total_containers: number; restarts: number;
  pod_ip: string; host_ip: string; node_name: string; qos_class: string;
  owner_kind?: string; owner_name?: string;
  cpu_request_milli?: number; cpu_limit_milli?: number; memory_request_bytes?: number; memory_limit_bytes?: number;
  containers: PodContainerStatus[];
}
export type PodDetail = K8sDetail<PodItem, { conditions: K8sCondition[]; reason?: string; message?: string }>;

export interface PodLogsResult {
  pod_name: string; namespace: string; container: string; tail_lines: number; truncated: boolean; content: string;
}
export interface K8sEventItem {
  name: string; namespace: string; type: string; reason: string; message: string; count: number;
  source: string; involved_kind: string; involved_name: string; first_seen: string; last_seen: string;
}

export interface ServicePortItem { name?: string; protocol: string; port: number; target_port: string; node_port?: number; }
export interface ServiceEndpointAddress { ip: string; node_name?: string; pod_name?: string; ready: boolean; }
export interface ServiceItem extends K8sNamespacedMeta {
  type: string; cluster_ip: string; external_ips: string[]; ports: ServicePortItem[]; selector: Record<string, string>;
}
export type ServiceDetail = K8sDetail<ServiceItem, { session_affinity: string; endpoints: ServiceEndpointAddress[] }>;

export interface ConfigMapItem extends K8sNamespacedMeta {
  keys: string[]; binary_keys: string[]; data_count: number; immutable: boolean;
}
export type ConfigMapDetail = K8sDetail<ConfigMapItem, { data: Record<string, string> }>;

export interface SecretItem extends K8sNamespacedMeta {
  type: string; keys: string[]; data_count: number; immutable: boolean;
}
export type SecretDetail = K8sDetail<SecretItem>;
export interface SecretRevealEntry { key: string; value: string; binary: boolean; }
export interface SecretRevealResult { name: string; namespace: string; type: string; entries: SecretRevealEntry[]; }

export interface IngressRuleItem { host: string; path: string; path_type: string; service_name: string; service_port: string; }
export interface IngressItem extends K8sNamespacedMeta {
  ingress_class: string; hosts: string[]; addresses: string[]; tls: boolean; rules: IngressRuleItem[];
}
export type IngressDetail = K8sDetail<IngressItem, { tls_hosts: string[] }>;

export interface PVCItem extends K8sNamespacedMeta {
  status: string; volume_name: string; storage_class: string; capacity: string;
  access_modes: string[]; volume_mode: string; mounted_by: string[];
}
export type PVCDetail = K8sDetail<PVCItem>;

export interface StorageClassItem extends K8sClusterMeta {
  provisioner: string; reclaim_policy: string; volume_binding_mode: string;
  allow_volume_expansion: boolean; is_default: boolean;
}
export type StorageClassDetail = K8sDetail<StorageClassItem, { parameters: Record<string, string>; mount_options: string[] }>;

export interface ApplyYAMLItemResult { api_version: string; kind: string; namespace?: string; name: string; action: string; }
export interface ApplyYAMLResult { dry_run: boolean; items: ApplyYAMLItemResult[]; }

export interface CRDItem {
  name: string; group: string; kind: string; plural: string; scope: string;
  preferred_version: string; versions: string[]; short_names: string[]; categories: string[];
  established: boolean; created_at: string;
}
export interface CustomObjectItem extends K8sClusterMeta { namespace?: string; api_version: string; kind: string; status?: string; }
export type CustomObjectDetail = K8sDetail<CustomObjectItem>;

export interface ContainerUsageMetric { name: string; cpu_milli: number; memory_bytes: number; }
export interface NodeUsageMetric extends ContainerUsageMetric { timestamp: string; window?: string; }
export interface NodeMetricsSnapshot { available: boolean; items: Record<string, NodeUsageMetric>; }
export interface PodUsageMetric extends ContainerUsageMetric { namespace: string; containers: ContainerUsageMetric[]; timestamp: string; }
export interface PodMetricsSnapshot { available: boolean; items: Record<string, PodUsageMetric>; }

export interface TopologyNode {
  id: string; kind: string; name: string; namespace?: string;
  status: 'healthy' | 'warning' | 'error' | 'neutral' | string;
  subtitle?: string; layer: number; crd_name?: string; crd_version?: string;
}
export interface TopologyEdge { source: string; target: string; label?: string; }
export interface WorkloadTopology { root_id: string; nodes: TopologyNode[]; edges: TopologyEdge[]; }

export interface GatewayAPICapabilities {
  installed: boolean; gateway_class_version: string; gateway_version: string; http_route_version: string;
}
export interface GatewayClassItem extends K8sClusterMeta {
  api_version: string; controller_name: string; description: string;
  accepted: boolean; status_reason: string; status_message: string;
}
export type GatewayClassDetail = K8sDetail<GatewayClassItem>;
export interface GatewayListenerInfo {
  name: string; protocol: string; port: number; hostname: string; tls_mode: string; attached_routes: number;
}
export interface GatewayItem extends K8sNamespacedMeta {
  api_version: string; gateway_class_name: string; listeners: GatewayListenerInfo[]; addresses: string[];
  programmed: boolean; accepted: boolean; attached_routes: number; status_reason: string; status_message: string;
}
export type GatewayDetail = K8sDetail<GatewayItem>;
export interface GatewayParentRefInfo {
  name: string; namespace: string; section_name: string; accepted: boolean; resolved_refs: boolean;
}
export interface HTTPRouteBackendInfo { kind: string; name: string; namespace: string; port: number; weight: number; }
export interface HTTPRouteRuleInfo { matches: string[]; backends: HTTPRouteBackendInfo[]; }
export interface HTTPRouteItem extends K8sNamespacedMeta {
  api_version: string; hostnames: string[]; parent_refs: GatewayParentRefInfo[];
  rules: HTTPRouteRuleInfo[]; accepted: boolean; resolved_refs: boolean;
}
export type HTTPRouteDetail = K8sDetail<HTTPRouteItem>;

export const enc = encodeURIComponent;
export const nsBase = (clusterId: string, namespace: string) =>
  `/clusters/${clusterId}/namespaces/${enc(namespace)}`;
