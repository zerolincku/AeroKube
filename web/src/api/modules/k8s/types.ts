import { apiClient, SKIP_ERR } from '@/api/client';
import type { Page } from '@/api/modules/rbac';

export type WorkloadKind = 'deployments' | 'statefulsets' | 'daemonsets' | 'jobs' | 'cronjobs';

export interface K8sClusterMeta { name: string; labels: Record<string, string>; created_at: string; }
export interface K8sNamespacedMeta extends K8sClusterMeta { namespace: string; }
export type K8sDetail<T, Extra = unknown> = T & { annotations: Record<string, string>; yaml: string } & Extra;

export interface ResourceYAMLInput {
  yaml: string;
  dry_run?: boolean;
}

export interface ResourceDataInput {
  data: Record<string, string>;
  binary_data?: Record<string, string>;
}

export interface ContainerEnvVar {
  name: string;
  value?: string;
  value_from?: string;
}

export interface ContainerEnvFromSource {
  kind: string;
  name: string;
  prefix?: string;
  optional?: boolean;
}

export interface ContainerProbeSpec {
  type: string;
  summary: string;
  initial_delay_seconds?: number;
  period_seconds?: number;
  timeout_seconds?: number;
  failure_threshold?: number;
  success_threshold?: number;
}

export interface ContainerVolumeMount {
  name: string;
  mount_path: string;
  sub_path?: string;
  read_only?: boolean;
}

export interface ContainerSecuritySummary {
  privileged?: boolean;
  run_as_user?: number;
  run_as_non_root?: boolean;
  read_only_root_filesystem?: boolean;
  allow_privilege_escalation?: boolean;
  capabilities_add?: string[];
  capabilities_drop?: string[];
}

export interface PodVolumeMountRef {
  container: string;
  mount_path: string;
  sub_path?: string;
  read_only?: boolean;
}

export interface PodVolumeSpec {
  name: string;
  type: string;
  source?: string;
  read_only?: boolean;
  mounts?: PodVolumeMountRef[];
}

export interface PodTolerationSpec {
  key?: string;
  operator?: string;
  value?: string;
  effect?: string;
  toleration_seconds?: number;
}

export interface VolumeClaimTemplateSpec {
  name: string;
  storage_class?: string;
  access_modes?: string[];
  storage?: string;
  bound_pvcs?: string[];
}

export interface WorkloadContainerSpec {
  name: string;
  image: string;
  image_pull_policy?: string;
  ports: string[];
  init?: boolean;
  sidecar?: boolean;
  command?: string[];
  args?: string[];
  env?: ContainerEnvVar[];
  env_from?: ContainerEnvFromSource[];
  liveness_probe?: ContainerProbeSpec;
  readiness_probe?: ContainerProbeSpec;
  startup_probe?: ContainerProbeSpec;
  volume_mounts?: ContainerVolumeMount[];
  security_context?: ContainerSecuritySummary;
  cpu_request?: string;
  cpu_limit?: string;
  memory_request?: string;
  memory_limit?: string;
  ephemeral_storage_request?: string;
  ephemeral_storage_limit?: string;
  gpu_limit?: string;
  extended_requests?: Record<string, string>;
  extended_limits?: Record<string, string>;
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

export type WorkloadDetail = K8sDetail<WorkloadItem, {
  containers: WorkloadContainerSpec[];
  conditions: K8sCondition[];
  volumes?: PodVolumeSpec[];
  max_surge?: string;
  max_unavailable?: string;
  pod_management_policy?: string;
  partition?: number;
  volume_claim_templates?: VolumeClaimTemplateSpec[];
  number_misscheduled?: number;
  number_unavailable?: number;
  parallelism?: number;
  backoff_limit?: number;
  active_deadline_seconds?: number;
  ttl_seconds_after_finished?: number;
  owner_cronjob?: string;
  timezone?: string;
  successful_jobs_history_limit?: number;
  failed_jobs_history_limit?: number;
  next_schedule_time?: string;
  node_selector?: Record<string, string>;
  affinity_summary?: string[];
  tolerations?: PodTolerationSpec[];
  service_account_name?: string;
}>;

export interface DeploymentRevisionItem {
  revision: number;
  replica_set: string;
  controller_revision?: string;
  kind?: string;
  images: string[];
  replicas: number;
  ready: number;
  current: boolean;
  change_cause?: string;
  pod_template_yaml?: string;
  created_at: string;
}

export interface ContainerTerminationInfo {
  reason?: string;
  message?: string;
  exit_code: number;
  signal?: number;
  started_at?: string;
  finished_at?: string;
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
  ephemeral?: boolean;
  exit_code?: number;
  started_at?: string;
  container_id?: string;
  last_termination_state?: ContainerTerminationInfo;
  cpu_request_milli?: number;
  cpu_limit_milli?: number;
  memory_request_bytes?: number;
  memory_limit_bytes?: number;
  ephemeral_storage_request?: string;
  ephemeral_storage_limit?: string;
  extended_requests?: Record<string, string>;
  extended_limits?: Record<string, string>;
}

export interface PodNetworkInterface {
  name: string;
  interface?: string;
  ips?: string[];
  mac?: string;
  default?: boolean;
  pci_address?: string;
}

export interface PodNetworkInfo {
  host_network?: boolean;
  dns_policy?: string;
  ingress_bandwidth?: string;
  egress_bandwidth?: string;
  requested_networks?: string[];
  interfaces?: PodNetworkInterface[];
}

export interface PodItem extends K8sNamespacedMeta {
  status: string; phase: string; ready_containers: number; total_containers: number; restarts: number;
  pod_ip: string; host_ip: string; node_name: string; qos_class: string;
  owner_kind?: string; owner_name?: string;
  cpu_request_milli?: number; cpu_limit_milli?: number; memory_request_bytes?: number; memory_limit_bytes?: number;
  extended_requests?: Record<string, string>;
  extended_limits?: Record<string, string>;
  containers: PodContainerStatus[];
}

export type PodDetail = K8sDetail<PodItem, {
  conditions: K8sCondition[];
  reason?: string;
  message?: string;
  pod_ips?: string[];
  host_ips?: string[];
  network_info?: PodNetworkInfo;
  start_time?: string;
  deletion_timestamp?: string;
  finalizers?: string[];
  service_account_name?: string;
  node_selector?: Record<string, string>;
  tolerations?: PodTolerationSpec[];
  volumes?: PodVolumeSpec[];
  ephemeral_containers?: PodContainerStatus[];
}>;

export interface PodLogsResult {
  pod_name: string; namespace: string; container: string; tail_lines: number; truncated: boolean; content: string;
}

export interface K8sEventItem {
  name: string; namespace: string; type: string; reason: string; message: string; count: number;
  source: string; involved_kind: string; involved_name: string; first_seen: string; last_seen: string;
}

export interface ServicePortItem { name?: string; protocol: string; port: number; target_port: string; node_port?: number; }
export interface ServiceEndpointAddress { ip: string; node_name?: string; pod_name?: string; ready: boolean; }
export interface ServiceMatchingPod { name: string; pod_ip?: string; node_name?: string; status: string; ready: boolean; }
export interface ServiceItem extends K8sNamespacedMeta {
  type: string; cluster_ip: string; external_ips: string[]; ports: ServicePortItem[]; selector: Record<string, string>;
}
export type ServiceDetail = K8sDetail<ServiceItem, {
  session_affinity: string;
  external_traffic_policy?: string;
  internal_traffic_policy?: string;
  ip_families?: string[];
  endpoints: ServiceEndpointAddress[];
  matching_pods?: ServiceMatchingPod[];
}>;

export interface ConfigMapItem extends K8sNamespacedMeta {
  keys: string[]; binary_keys: string[]; data_count: number; immutable: boolean;
}
export type ConfigMapDetail = K8sDetail<ConfigMapItem, {
  data: Record<string, string>;
  binary_data?: Record<string, string>;
}>;

export interface SecretItem extends K8sNamespacedMeta {
  type: string; keys: string[]; data_count: number; immutable: boolean;
}
export type SecretDetail = K8sDetail<SecretItem>;
export interface SecretRevealEntry { key: string; value: string; binary: boolean; }
export interface SecretRevealResult { name: string; namespace: string; type: string; entries: SecretRevealEntry[]; }

export interface IngressRuleItem { host: string; path: string; path_type: string; service_name: string; service_port: string; }
export interface IngressBackendHealth {
  service_name: string;
  service_port?: string;
  exists: boolean;
  ready_endpoints: number;
  total_endpoints: number;
}
export interface IngressItem extends K8sNamespacedMeta {
  ingress_class: string; hosts: string[]; addresses: string[]; tls: boolean; rules: IngressRuleItem[];
}
export type IngressDetail = K8sDetail<IngressItem, {
  tls_hosts: string[];
  tls_secrets?: string[];
  backend_healths?: IngressBackendHealth[];
}>;

export interface PVCItem extends K8sNamespacedMeta {
  status: string; volume_name: string; storage_class: string; capacity: string;
  access_modes: string[]; volume_mode: string; mounted_by: string[];
}
export type PVCDetail = K8sDetail<PVCItem, {
  requested_storage?: string;
  conditions?: K8sCondition[];
}>;

export interface StorageClassItem extends K8sClusterMeta {
  provisioner: string; reclaim_policy: string; volume_binding_mode: string;
  allow_volume_expansion: boolean; is_default: boolean;
}
export type StorageClassDetail = K8sDetail<StorageClassItem, { parameters: Record<string, string>; mount_options: string[] }>;

export interface ApplyYAMLItemResult { api_version: string; kind: string; namespace?: string; name: string; action: string; }
export interface ApplyYAMLResult { dry_run: boolean; items: ApplyYAMLItemResult[]; }

export interface CRDPrinterColumn {
  name: string;
  type: string;
  json_path: string;
  description?: string;
  priority?: number;
}

export interface CRDItem {
  name: string; group: string; kind: string; plural: string; scope: string;
  preferred_version: string; versions: string[]; short_names: string[]; categories: string[];
  established: boolean;
  additional_printer_columns?: CRDPrinterColumn[];
  created_at: string;
}

export interface CRDDetail extends CRDItem {
  openapi_v3_schema?: Record<string, unknown>;
  annotations: Record<string, string>;
  yaml: string;
}

export interface CustomObjectItem extends K8sClusterMeta {
  namespace?: string;
  api_version: string;
  kind: string;
  status?: string;
  printer_columns?: Record<string, string>;
}
export type CustomObjectDetail = K8sDetail<CustomObjectItem, {
  conditions?: K8sCondition[];
}>;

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
export interface WorkloadTopology { root_id: string; nodes: TopologyNode[]; edges: TopologyEdge[]; truncated?: boolean; }

export interface GatewayAPICapabilities {
  installed: boolean;
  gateway_class_version: string;
  gateway_version: string;
  http_route_version: string;
  grpc_route_version?: string;
  tcp_route_version?: string;
  tls_route_version?: string;
  reference_grant_version?: string;
  backend_tls_policy_version?: string;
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
  name: string;
  namespace: string;
  section_name: string;
  accepted: boolean;
  resolved_refs: boolean;
  status_reason?: string;
  status_message?: string;
}
export interface HTTPRouteBackendInfo { kind: string; name: string; namespace: string; port: number; weight: number; }
export interface HTTPRouteMatchInfo {
  path_type?: string;
  path: string;
  method?: string;
  headers?: string[];
  query_params?: string[];
}
export interface HTTPRouteFilterInfo {
  type: string;
  detail?: string;
}
export interface HTTPRouteRuleInfo {
  matches: string[];
  match_items?: HTTPRouteMatchInfo[];
  headers?: string[];
  query_params?: string[];
  filters?: string[];
  filter_items?: HTTPRouteFilterInfo[];
  timeouts?: string;
  backends: HTTPRouteBackendInfo[];
}
export interface HTTPRouteItem extends K8sNamespacedMeta {
  api_version: string; hostnames: string[]; parent_refs: GatewayParentRefInfo[];
  rules: HTTPRouteRuleInfo[]; accepted: boolean; resolved_refs: boolean;
}
export type HTTPRouteDetail = K8sDetail<HTTPRouteItem>;

export const enc = encodeURIComponent;
export const nsBase = (clusterId: string, namespace: string) =>
  `/clusters/${clusterId}/namespaces/${enc(namespace)}`;

export type ListParams = {
  page?: number;
  page_size?: number;
  search?: string;
  status?: string;
  sort_by?: string;
  sort_order?: 'asc' | 'desc';
};

export const toYamlBody = (input: string | ResourceYAMLInput, dryRun?: boolean): ResourceYAMLInput => {
  if (typeof input === 'string') {
    return dryRun ? { yaml: input, dry_run: true } : { yaml: input };
  }
  const effectiveDryRun = dryRun ?? input.dry_run;
  return effectiveDryRun ? { yaml: input.yaml, dry_run: true } : { yaml: input.yaml };
};

export const nsCrud = <Item, Detail, P = ListParams>(seg: string) => ({
  list: (cid: string, ns: string, params: P = {} as P) =>
    apiClient.get<Page<Item>>(`${nsBase(cid, ns)}/${seg}`, { params }),
  get: (cid: string, ns: string, name: string) =>
    apiClient.get<Detail>(`${nsBase(cid, ns)}/${seg}/${enc(name)}`),
  applyYAML: (cid: string, ns: string, name: string, yaml: string | ResourceYAMLInput, dryRun?: boolean) =>
    apiClient.put<Detail>(`${nsBase(cid, ns)}/${seg}/${enc(name)}/yaml`, toYamlBody(yaml, dryRun), SKIP_ERR),
  delete: (cid: string, ns: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(`${nsBase(cid, ns)}/${seg}/${enc(name)}`, SKIP_ERR),
});

export const clusterCrud = <Item, Detail, P = ListParams>(seg: string) => ({
  list: (cid: string, params: P = {} as P) =>
    apiClient.get<Page<Item>>(`/clusters/${cid}/${seg}`, { params }),
  get: (cid: string, name: string) =>
    apiClient.get<Detail>(`/clusters/${cid}/${seg}/${enc(name)}`),
  applyYAML: (cid: string, name: string, yaml: string | ResourceYAMLInput, dryRun?: boolean) =>
    apiClient.put<Detail>(`/clusters/${cid}/${seg}/${enc(name)}/yaml`, toYamlBody(yaml, dryRun), SKIP_ERR),
  delete: (cid: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(`/clusters/${cid}/${seg}/${enc(name)}`, SKIP_ERR),
});
