import type {
  GatewayParentRefInfo,
  HTTPRouteBackendInfo,
  K8sClusterMeta,
  K8sCondition,
  K8sDetail,
  K8sNamespacedMeta,
} from './types';

// ---- R3.4 & R3.5 Workload / Pod / File Ops ----

export interface JobCleanupInput {
  statuses?: string[];
}

export interface JobCleanupResult {
  deleted_count: number;
  deleted_jobs: string[];
  failed_jobs?: string[];
}

export interface WorkloadQuickEnvVar {
  name: string;
  value: string;
}

export interface WorkloadQuickContainerUpdate {
  name: string;
  image?: string;
  image_pull_policy?: string;
  cpu_request?: string;
  cpu_limit?: string;
  memory_request?: string;
  memory_limit?: string;
  env?: WorkloadQuickEnvVar[];
}

export interface QuickUpdateWorkloadInput {
  replicas?: number;
  paused?: boolean;
  containers?: WorkloadQuickContainerUpdate[];
}

export interface PodEvictResult {
  namespace: string;
  pod_name: string;
  evicted: boolean;
}

export interface EphemeralContainerInput {
  name?: string;
  image: string;
  target_container?: string;
  command?: string[];
  args?: string[];
  image_pull_policy?: string;
  stdin?: boolean;
  tty?: boolean;
}

export interface PortForwardHTTPInput {
  port: number;
  method?: string;
  path?: string;
  headers?: Record<string, string>;
  body?: string;
}

export interface PortForwardHTTPResponse {
  status_code: number;
  headers: Record<string, string[]>;
  body: string;
  truncated?: boolean;
  latency_ms: number;
}

export interface RemoteFileMkdirInput {
  path: string;
  container?: string;
}

export interface RemoteFileRenameInput {
  old_path: string;
  new_path: string;
  container?: string;
}

export interface RemoteFileActionResult {
  path: string;
}

export interface RemoteFileContent {
  path: string;
  content: string;
  size?: number;
  container?: string;
}

export interface WorkloadLogsQuery {
  container?: string;
  tail_lines?: number;
  timestamps?: boolean;
  previous?: boolean;
  since_seconds?: number;
}

export interface WorkloadLogItem {
  pod_name: string;
  container: string;
  content: string;
  truncated?: boolean;
  error?: string;
}

export interface WorkloadLogsResult {
  kind: string;
  name: string;
  namespace: string;
  tail_lines: number;
  total_pods: number;
  truncated: boolean;
  content: string;
  items: WorkloadLogItem[];
}

// ---- R3.6 PVC Resize & Reverse References ----

export interface PVCResizeInput {
  storage: string;
}

export interface ResourceReferenceItem {
  kind: string;
  name: string;
  namespace: string;
  reference_type: string;
  detail?: string;
}

export interface ResourceReferencesResult {
  kind: string;
  name: string;
  namespace: string;
  items: ResourceReferenceItem[];
}

// ---- R4.2: PV, VolumeSnapshot, VolumeSnapshotClass, CSIDriver ----

export interface PVItem extends K8sClusterMeta {
  capacity: string;
  access_modes: string[];
  reclaim_policy: string;
  status: string;
  claim_ref?: string;
  storage_class?: string;
  volume_mode: string;
  reason?: string;
}

export type PVDetail = K8sDetail<PVItem, {
  mount_options?: string[];
  source_type?: string;
}>;

export interface VolumeSnapshotStatus {
  installed: boolean;
  volume_snapshot_version?: string;
  volume_snapshot_class_version?: string;
}

export interface VolumeSnapshotItem extends K8sNamespacedMeta {
  api_version: string;
  volume_snapshot_class_name: string;
  source_pvc_name?: string;
  source_snapshot_content_name?: string;
  bound_snapshot_content_name?: string;
  ready_to_use: boolean;
  restore_size?: string;
  creation_time?: string;
  error_message?: string;
}

export type VolumeSnapshotDetail = K8sDetail<VolumeSnapshotItem>;

export interface VolumeSnapshotClassItem extends K8sClusterMeta {
  api_version: string;
  driver: string;
  deletion_policy: string;
  is_default: boolean;
}

export type VolumeSnapshotClassDetail = K8sDetail<VolumeSnapshotClassItem, {
  parameters: Record<string, string>;
}>;

export interface CSIDriverItem extends K8sClusterMeta {
  attach_required: boolean;
  pod_info_on_mount: boolean;
  storage_capacity: boolean;
  fs_group_policy?: string;
  volume_lifecycle_modes?: string[];
}

export type CSIDriverDetail = K8sDetail<CSIDriverItem, {
  requires_republish: boolean;
  selinux_mount: boolean;
}>;

// ---- R4.3: HPA & PDB ----

export interface HPAItem extends K8sNamespacedMeta {
  target_kind: string;
  target_name: string;
  min_replicas: number;
  max_replicas: number;
  current_replicas: number;
  desired_replicas: number;
  metrics_summary: string[];
}

export type HPADetail = K8sDetail<HPAItem, {
  conditions?: K8sCondition[];
}>;

export interface PDBItem extends K8sNamespacedMeta {
  min_available?: string;
  max_unavailable?: string;
  current_healthy: number;
  desired_healthy: number;
  disruptions_allowed: number;
  expected_pods: number;
  selector: string;
}

export type PDBDetail = K8sDetail<PDBItem, {
  unhealthy_pod_eviction_policy?: string;
  conditions?: K8sCondition[];
}>;

// ---- R4.4: NetworkPolicy, IngressClass, EndpointSlice & Gateway API Extras ----

export interface NetworkPolicyItem extends K8sNamespacedMeta {
  pod_selector: string;
  policy_types: string[];
  ingress_rules_count: number;
  egress_rules_count: number;
}

export interface NetworkPolicyRuleInfo {
  ports: string[];
  peers: string[];
}

export type NetworkPolicyDetail = K8sDetail<NetworkPolicyItem, {
  ingress_rules?: NetworkPolicyRuleInfo[];
  egress_rules?: NetworkPolicyRuleInfo[];
}>;

export interface IngressClassItem extends K8sClusterMeta {
  controller: string;
  is_default: boolean;
  parameters_kind?: string;
  parameters_name?: string;
  parameters_namespace?: string;
}

export type IngressClassDetail = K8sDetail<IngressClassItem>;

export interface EndpointSliceItem extends K8sNamespacedMeta {
  service_name: string;
  address_type: string;
  ports: string[];
  endpoints_count: number;
  ready_count: number;
}

export interface EndpointSliceEndpointInfo {
  addresses: string[];
  ready: boolean;
  serving: boolean;
  terminating: boolean;
  node_name?: string;
  zone?: string;
  target_kind?: string;
  target_name?: string;
}

export type EndpointSliceDetail = K8sDetail<EndpointSliceItem, {
  endpoints: EndpointSliceEndpointInfo[];
}>;

export interface GRPCRouteRuleInfo {
  matches: string[];
  headers?: string[];
  filters?: string[];
  backends: HTTPRouteBackendInfo[];
}

export interface GRPCRouteItem extends K8sNamespacedMeta {
  api_version: string;
  hostnames: string[];
  parent_refs: GatewayParentRefInfo[];
  rules: GRPCRouteRuleInfo[];
  accepted: boolean;
  resolved_refs: boolean;
}

export type GRPCRouteDetail = K8sDetail<GRPCRouteItem>;

export interface TCPRouteItem extends K8sNamespacedMeta {
  api_version: string;
  parent_refs: GatewayParentRefInfo[];
  backends: HTTPRouteBackendInfo[];
  accepted: boolean;
  resolved_refs: boolean;
}

export type TCPRouteDetail = K8sDetail<TCPRouteItem>;

export interface TLSRouteItem extends K8sNamespacedMeta {
  api_version: string;
  hostnames: string[];
  parent_refs: GatewayParentRefInfo[];
  backends: HTTPRouteBackendInfo[];
  accepted: boolean;
  resolved_refs: boolean;
}

export type TLSRouteDetail = K8sDetail<TLSRouteItem>;

export interface ReferenceGrantFrom {
  group: string;
  kind: string;
  namespace: string;
}

export interface ReferenceGrantTo {
  group: string;
  kind: string;
  name?: string;
}

export interface ReferenceGrantItem extends K8sNamespacedMeta {
  api_version: string;
  from: ReferenceGrantFrom[];
  to: ReferenceGrantTo[];
}

export type ReferenceGrantDetail = K8sDetail<ReferenceGrantItem>;

export interface BackendTLSPolicyItem extends K8sNamespacedMeta {
  api_version: string;
  target_refs: string[];
  hostname: string;
  well_known_ca_certs?: string;
  accepted: boolean;
  resolved_refs: boolean;
  status_reason?: string;
  status_message?: string;
}

export type BackendTLSPolicyDetail = K8sDetail<BackendTLSPolicyItem, {
  ca_cert_refs?: string[];
}>;

// ---- R4.5: K8s RBAC ----

export interface ServiceAccountItem extends K8sNamespacedMeta {
  secrets_count: number;
  image_pull_secrets: string[];
  automount_token?: boolean;
}

export type ServiceAccountDetail = K8sDetail<ServiceAccountItem, {
  secret_names?: string[];
}>;

export interface PolicyRuleItem {
  api_groups: string[];
  resources: string[];
  resource_names?: string[];
  verbs: string[];
  non_resource_urls?: string[];
}

export interface K8sRoleItem extends K8sClusterMeta {
  namespace?: string;
  rules_count: number;
}

export type K8sRoleDetail = K8sDetail<K8sRoleItem, {
  rules: PolicyRuleItem[];
  aggregation_labels?: string[];
}>;

export interface RBACSubjectItem {
  kind: string;
  name: string;
  namespace?: string;
  api_group?: string;
}

export interface K8sRoleBindingItem extends K8sClusterMeta {
  namespace?: string;
  role_ref_kind: string;
  role_ref_name: string;
  subjects_count: number;
  subjects: RBACSubjectItem[];
}

export type K8sRoleBindingDetail = K8sDetail<K8sRoleBindingItem>;

// ---- R4.6: Governance & Scheduling ----

export interface ReplicaSetItem extends K8sNamespacedMeta {
  desired_replicas: number;
  ready_replicas: number;
  available_replicas: number;
  owner_kind?: string;
  owner_name?: string;
  revision?: string;
  images: string[];
  selector: string;
}

export type ReplicaSetDetail = K8sDetail<ReplicaSetItem>;

export interface ResourceQuotaEntry {
  resource: string;
  hard: string;
  used: string;
}

export interface ResourceQuotaItem extends K8sNamespacedMeta {
  scopes: string[];
  items_count: number;
  entries: ResourceQuotaEntry[];
}

export type ResourceQuotaDetail = K8sDetail<ResourceQuotaItem>;

export interface LimitRangeEntry {
  type: string;
  default?: Record<string, string>;
  default_request?: Record<string, string>;
  min?: Record<string, string>;
  max?: Record<string, string>;
  max_limit_request_ratio?: Record<string, string>;
}

export interface K8sLimitRangeItem extends K8sNamespacedMeta {
  limits_count: number;
  items: LimitRangeEntry[];
}

export type K8sLimitRangeDetail = K8sDetail<K8sLimitRangeItem>;

export interface PriorityClassItem extends K8sClusterMeta {
  value: number;
  global_default: boolean;
  preemption_policy?: string;
  description?: string;
}

export type PriorityClassDetail = K8sDetail<PriorityClassItem>;

export interface RuntimeClassToleration {
  key?: string;
  operator?: string;
  value?: string;
  effect?: string;
  toleration_seconds?: number;
}

export interface RuntimeClassItem extends K8sClusterMeta {
  handler: string;
  overhead_cpu?: string;
  overhead_memory?: string;
  node_selector?: Record<string, string>;
}

export type RuntimeClassDetail = K8sDetail<RuntimeClassItem, {
  tolerations?: RuntimeClassToleration[];
}>;

export interface LeaseItem extends K8sNamespacedMeta {
  holder_identity?: string;
  lease_duration_seconds?: number;
  acquire_time?: string;
  renew_time?: string;
  lease_transitions?: number;
}

export type LeaseDetail = K8sDetail<LeaseItem>;

export interface WebhookEntry {
  name: string;
  client_config: string;
  failure_policy?: string;
  side_effects?: string;
  admission_review_versions?: string[];
  timeout_seconds?: number;
  rules_count: number;
  rules?: string[];
}

export interface WebhookConfigurationItem extends K8sClusterMeta {
  kind: string;
  webhooks_count: number;
  webhooks: WebhookEntry[];
}

export type WebhookConfigurationDetail = K8sDetail<WebhookConfigurationItem>;

// ---- R4.7: Helm Releases ----

export interface HelmReleaseResourceRef {
  api_version: string;
  kind: string;
  namespace?: string;
  name: string;
}

export interface HelmReleaseItem {
  name: string;
  namespace: string;
  revision: number;
  status: string;
  chart: string;
  chart_version: string;
  app_version?: string;
  description?: string;
  updated: string;
  storage_type: string;
}

export interface HelmReleaseRevisionItem {
  revision: number;
  status: string;
  chart: string;
  chart_version: string;
  app_version?: string;
  description?: string;
  updated: string;
  storage_type: string;
}

export interface HelmReleaseDetail extends HelmReleaseItem {
  first_deployed?: string;
  notes?: string;
  values_yaml: string;
  default_values_yaml?: string;
  manifest: string;
  resources: HelmReleaseResourceRef[];
  history_count: number;
}

export interface HelmReleaseRollbackInput {
  revision: number;
}
