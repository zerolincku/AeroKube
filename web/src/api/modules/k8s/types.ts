export type WorkloadKind = 'deployments' | 'statefulsets' | 'daemonsets' | 'jobs' | 'cronjobs';

export interface WorkloadContainerSpec {
  name: string;
  image: string;
  ports: string[];
  init?: boolean;
  cpu_request?: string;
  cpu_limit?: string;
  memory_request?: string;
  memory_limit?: string;
}

export interface K8sCondition {
  type: string;
  status: string;
  reason?: string;
  message?: string;
}

export interface WorkloadItem {
  kind: WorkloadKind;
  name: string;
  namespace: string;
  status: string;
  desired_replicas: number;
  ready_replicas: number;
  updated_replicas: number;
  available_replicas: number;
  images: string[];
  labels: Record<string, string>;
  selector: string;
  strategy: string;
  service_name?: string;
  paused?: boolean;
  restarted_at?: string;
  schedule?: string;
  concurrency_policy?: string;
  active_jobs?: number;
  succeeded?: number;
  failed?: number;
  start_time?: string;
  completion_time?: string;
  last_schedule_time?: string;
  last_successful_time?: string;
  created_at: string;
}

export interface WorkloadDetail extends WorkloadItem {
  annotations: Record<string, string>;
  containers: WorkloadContainerSpec[];
  conditions: K8sCondition[];
  yaml: string;
}

export interface DeploymentRevisionItem {
  revision: number;
  replica_set: string;
  images: string[];
  replicas: number;
  ready: number;
  current: boolean;
  change_cause?: string;
  created_at: string;
}

export interface PodContainerStatus {
  name: string;
  image: string;
  ready: boolean;
  restart_count: number;
  state: string;
  reason?: string;
  message?: string;
  init?: boolean;
  cpu_request_milli?: number;
  cpu_limit_milli?: number;
  memory_request_bytes?: number;
  memory_limit_bytes?: number;
}

export interface PodItem {
  name: string;
  namespace: string;
  status: string;
  phase: string;
  ready_containers: number;
  total_containers: number;
  restarts: number;
  pod_ip: string;
  host_ip: string;
  node_name: string;
  qos_class: string;
  owner_kind?: string;
  owner_name?: string;
  cpu_request_milli?: number;
  cpu_limit_milli?: number;
  memory_request_bytes?: number;
  memory_limit_bytes?: number;
  containers: PodContainerStatus[];
  labels: Record<string, string>;
  created_at: string;
}

export interface PodDetail extends PodItem {
  annotations: Record<string, string>;
  conditions: K8sCondition[];
  reason?: string;
  message?: string;
  yaml: string;
}

export interface PodLogsResult {
  pod_name: string;
  namespace: string;
  container: string;
  tail_lines: number;
  truncated: boolean;
  content: string;
}

export interface K8sEventItem {
  name: string;
  namespace: string;
  type: string;
  reason: string;
  message: string;
  count: number;
  source: string;
  involved_kind: string;
  involved_name: string;
  first_seen: string;
  last_seen: string;
}

export interface ServicePortItem {
  name?: string;
  protocol: string;
  port: number;
  target_port: string;
  node_port?: number;
}

export interface ServiceEndpointAddress {
  ip: string;
  node_name?: string;
  pod_name?: string;
  ready: boolean;
}

export interface ServiceItem {
  name: string;
  namespace: string;
  type: string;
  cluster_ip: string;
  external_ips: string[];
  ports: ServicePortItem[];
  selector: Record<string, string>;
  labels: Record<string, string>;
  created_at: string;
}

export interface ServiceDetail extends ServiceItem {
  session_affinity: string;
  annotations: Record<string, string>;
  endpoints: ServiceEndpointAddress[];
  yaml: string;
}

export interface ConfigMapItem {
  name: string;
  namespace: string;
  keys: string[];
  binary_keys: string[];
  data_count: number;
  immutable: boolean;
  labels: Record<string, string>;
  created_at: string;
}

export interface ConfigMapDetail extends ConfigMapItem {
  annotations: Record<string, string>;
  data: Record<string, string>;
  yaml: string;
}

export interface SecretItem {
  name: string;
  namespace: string;
  type: string;
  keys: string[];
  data_count: number;
  immutable: boolean;
  labels: Record<string, string>;
  created_at: string;
}

export interface SecretDetail extends SecretItem {
  annotations: Record<string, string>;
  yaml: string;
}

export interface SecretRevealEntry {
  key: string;
  value: string;
  binary: boolean;
}

export interface SecretRevealResult {
  name: string;
  namespace: string;
  type: string;
  entries: SecretRevealEntry[];
}

export interface IngressRuleItem {
  host: string;
  path: string;
  path_type: string;
  service_name: string;
  service_port: string;
}

export interface IngressItem {
  name: string;
  namespace: string;
  ingress_class: string;
  hosts: string[];
  addresses: string[];
  tls: boolean;
  rules: IngressRuleItem[];
  labels: Record<string, string>;
  created_at: string;
}

export interface IngressDetail extends IngressItem {
  tls_hosts: string[];
  annotations: Record<string, string>;
  yaml: string;
}

export interface PVCItem {
  name: string;
  namespace: string;
  status: string;
  volume_name: string;
  storage_class: string;
  capacity: string;
  access_modes: string[];
  volume_mode: string;
  mounted_by: string[];
  labels: Record<string, string>;
  created_at: string;
}

export interface PVCDetail extends PVCItem {
  annotations: Record<string, string>;
  yaml: string;
}

export interface StorageClassItem {
  name: string;
  provisioner: string;
  reclaim_policy: string;
  volume_binding_mode: string;
  allow_volume_expansion: boolean;
  is_default: boolean;
  labels: Record<string, string>;
  created_at: string;
}

export interface StorageClassDetail extends StorageClassItem {
  parameters: Record<string, string>;
  mount_options: string[];
  annotations: Record<string, string>;
  yaml: string;
}

export interface ApplyYAMLItemResult {
  api_version: string;
  kind: string;
  namespace?: string;
  name: string;
  action: string;
}

export interface ApplyYAMLResult {
  dry_run: boolean;
  items: ApplyYAMLItemResult[];
}

export interface CRDItem {
  name: string;
  group: string;
  kind: string;
  plural: string;
  scope: string;
  preferred_version: string;
  versions: string[];
  short_names: string[];
  categories: string[];
  established: boolean;
  created_at: string;
}

export interface CustomObjectItem {
  name: string;
  namespace?: string;
  api_version: string;
  kind: string;
  status?: string;
  labels: Record<string, string>;
  created_at: string;
}

export interface CustomObjectDetail extends CustomObjectItem {
  annotations: Record<string, string>;
  yaml: string;
}

export interface NodeUsageMetric {
  name: string;
  cpu_milli: number;
  memory_bytes: number;
  timestamp: string;
  window?: string;
}

export interface NodeMetricsSnapshot {
  available: boolean;
  items: Record<string, NodeUsageMetric>;
}

export interface ContainerUsageMetric {
  name: string;
  cpu_milli: number;
  memory_bytes: number;
}

export interface PodUsageMetric {
  name: string;
  namespace: string;
  cpu_milli: number;
  memory_bytes: number;
  containers: ContainerUsageMetric[];
  timestamp: string;
}

export interface PodMetricsSnapshot {
  available: boolean;
  items: Record<string, PodUsageMetric>;
}

export interface TopologyNode {
  id: string;
  kind: string;
  name: string;
  namespace?: string;
  status: 'healthy' | 'warning' | 'error' | 'neutral' | string;
  subtitle?: string;
  layer: number;
  crd_name?: string;
  crd_version?: string;
}

export interface TopologyEdge {
  source: string;
  target: string;
  label?: string;
}

export interface WorkloadTopology {
  root_id: string;
  nodes: TopologyNode[];
  edges: TopologyEdge[];
}

export interface GatewayAPICapabilities {
  installed: boolean;
  gateway_class_version: string;
  gateway_version: string;
  http_route_version: string;
}

export interface GatewayClassItem {
  name: string;
  api_version: string;
  controller_name: string;
  description: string;
  accepted: boolean;
  status_reason: string;
  status_message: string;
  labels: Record<string, string>;
  created_at: string;
}

export interface GatewayClassDetail extends GatewayClassItem {
  annotations: Record<string, string>;
  yaml: string;
}

export interface GatewayListenerInfo {
  name: string;
  protocol: string;
  port: number;
  hostname: string;
  tls_mode: string;
  attached_routes: number;
}

export interface GatewayItem {
  name: string;
  namespace: string;
  api_version: string;
  gateway_class_name: string;
  listeners: GatewayListenerInfo[];
  addresses: string[];
  programmed: boolean;
  accepted: boolean;
  attached_routes: number;
  status_reason: string;
  status_message: string;
  labels: Record<string, string>;
  created_at: string;
}

export interface GatewayDetail extends GatewayItem {
  annotations: Record<string, string>;
  yaml: string;
}

export interface GatewayParentRefInfo {
  name: string;
  namespace: string;
  section_name: string;
  accepted: boolean;
  resolved_refs: boolean;
}

export interface HTTPRouteBackendInfo {
  kind: string;
  name: string;
  namespace: string;
  port: number;
  weight: number;
}

export interface HTTPRouteRuleInfo {
  matches: string[];
  backends: HTTPRouteBackendInfo[];
}

export interface HTTPRouteItem {
  name: string;
  namespace: string;
  api_version: string;
  hostnames: string[];
  parent_refs: GatewayParentRefInfo[];
  rules: HTTPRouteRuleInfo[];
  accepted: boolean;
  resolved_refs: boolean;
  labels: Record<string, string>;
  created_at: string;
}

export interface HTTPRouteDetail extends HTTPRouteItem {
  annotations: Record<string, string>;
  yaml: string;
}

export function nsBase(clusterId: string, namespace: string) {
  return `/clusters/${clusterId}/namespaces/${encodeURIComponent(namespace)}`;
}

