import { apiClient, SKIP_ERR, TRANSFER_TIMEOUT } from '@/api/client';
import type { Page } from '@/api/modules/rbac';
import { toYamlBody, type K8sEventItem, type ResourceYAMLInput } from './k8s/types';
import type {
  RemoteFileActionResult,
  RemoteFileContent,
  RemoteFileMkdirInput,
  RemoteFileRenameInput,
} from './k8s/extendedTypes';

export type {
  RemoteFileActionResult,
  RemoteFileContent,
  RemoteFileMkdirInput,
  RemoteFileRenameInput,
};

export type ClusterEnvironment = 'dev' | 'test' | 'staging' | 'prod';
export type ClusterStatus = 'ready' | 'degraded' | 'unreachable' | 'disabled' | 'unknown';

interface ResourceCapacity {
  cpu_capacity_milli: number; cpu_allocatable_milli: number; cpu_requested_milli: number;
  memory_capacity_bytes: number; memory_allocatable_bytes: number; memory_requested_bytes: number;
}

export interface Cluster extends ResourceCapacity {
  id: string; code: string; name: string; description: string; environment: ClusterEnvironment;
  region: string; labels: Record<string, string>; connection_mode: 'direct' | 'agent';
  api_server_url: string; proxy_url: string; insecure_skip_tls_verify: boolean; cluster_uid: string;
  enabled: boolean; status: ClusterStatus; status_message: string; kubernetes_version: string;
  node_count: number; node_ready_count: number; namespace_count: number; pod_count: number;
  api_latency_ms: number; last_synced_at: string | null; created_by?: string; version: number;
  created_at: string; updated_at: string;
}

export interface ClusterOverviewSummary extends ResourceCapacity {
  total_clusters: number; ready_clusters: number; abnormal_clusters: number; disabled_clusters: number;
  total_nodes: number; ready_nodes: number; total_pods: number;
}

export interface ClusterListResult {
  items: Cluster[]; total: number; page: number; page_size: number; summary: ClusterOverviewSummary;
}
export interface ClusterQuery { page?: number; page_size?: number; search?: string; environment?: string; status?: string; sort_by?: string; sort_order?: 'asc' | 'desc'; }
export interface ClusterTestConnectionInput {
  kubeconfig: string; proxy_url?: string; insecure_skip_tls_verify?: boolean; exclude_cluster_id?: string;
}
export interface ClusterTestConnectionResult {
  reachable: boolean; api_server_url: string; kubernetes_version: string; cluster_uid: string;
  node_count: number; node_ready_count: number; namespace_count: number; pod_count: number;
  api_latency_ms: number; status: string; message: string;
  duplicate_cluster_code?: string; duplicate_cluster_name?: string;
}
export interface ClusterCreateInput {
  code: string; name: string; description?: string; environment: ClusterEnvironment;
  region?: string; labels?: Record<string, string>; kubeconfig: string;
  proxy_url?: string; insecure_skip_tls_verify?: boolean;
}
export interface ClusterPatchInput {
  name?: string; description?: string; environment?: ClusterEnvironment; region?: string;
  labels?: Record<string, string>; proxy_url?: string; insecure_skip_tls_verify?: boolean;
  enabled?: boolean; version: number;
}
export interface ClusterCredentialInput {
  kubeconfig: string; proxy_url?: string; insecure_skip_tls_verify?: boolean; version: number;
}
export interface NodeTaint { key: string; value?: string; effect: string; }
export interface NodeAddress { type: string; address: string; }
export interface NodeCondition {
  type: string; status: string; reason?: string; message?: string;
  last_heartbeat_time?: string; last_transition_time?: string;
}
export interface NodeAttachedVolume { name: string; device_path: string; }

export interface ClusterNode extends ResourceCapacity {
  name: string; roles: string[]; status: string; unschedulable: boolean;
  memory_pressure?: boolean; disk_pressure?: boolean; pid_pressure?: boolean; network_unavailable?: boolean;
  taints?: NodeTaint[];
  internal_ip: string; kubelet_version: string; kube_proxy_version?: string; container_runtime: string;
  os_image: string; operating_system?: string; kernel_version: string; architecture: string;
  pod_count: number; pod_capacity: number;
  cpu_limit_milli?: number; memory_limit_bytes?: number;
  extended_capacity?: Record<string, string>;
  extended_allocatable?: Record<string, string>;
  extended_requested?: Record<string, string>;
  volumes_attached?: NodeAttachedVolume[];
  volumes_in_use?: string[];
  labels: Record<string, string>;
  annotations?: Record<string, string>;
  created_at: string;
}

export interface NodeImage { names: string[]; size_bytes: number; }
export interface ClusterNodeDetail extends ClusterNode {
  external_ip?: string; hostname?: string; addresses: NodeAddress[];
  pod_cidr?: string; pod_cidrs: string[]; provider_id?: string;
  machine_id?: string; system_uuid?: string; boot_id?: string;
  ephemeral_storage_capacity_bytes: number; ephemeral_storage_allocatable_bytes: number;
  cpu_limit_milli: number; memory_limit_bytes: number;
  conditions: NodeCondition[]; images?: NodeImage[]; annotations: Record<string, string>; yaml: string;
}

export interface NodeDrainInput {
  ignore_daemonsets: boolean; delete_emptydir_data: boolean; force: boolean;
  grace_period_seconds?: number; timeout_seconds?: number;
}
export interface NodeDrainPodFailure { namespace: string; name: string; reason: string; }
export interface NodeDrainResult {
  node: string; cordoned: boolean; evicted_pods: string[]; skipped_pods: string[]; failed_pods: NodeDrainPodFailure[];
}
export interface NodeDrainPDBInfo {
  namespace: string; name: string; disruptions_allowed: number;
  current_healthy: number; desired_healthy: number; blocked: boolean;
}
export interface NodeDrainPodImpact {
  namespace: string; name: string; phase: string;
  owner_kind?: string; owner_name?: string; category: string;
  will_evict: boolean; is_daemonset?: boolean; is_mirror?: boolean; is_unmanaged?: boolean;
  uses_emptydir?: boolean; requires_ignore_daemonsets?: boolean;
  requires_delete_emptydir_data?: boolean; requires_force?: boolean;
  pdb_blocked?: boolean; matching_pdbs?: string[]; note?: string;
}
export interface NodeDrainPreview {
  node: string; unschedulable: boolean; total_pods: number; evictable_pods: number;
  daemonset_pods: number; emptydir_pods: number; unmanaged_pods: number; mirror_pods: number;
  pdb_blocked_pods: number; matching_pdbs: NodeDrainPDBInfo[]; pods: NodeDrainPodImpact[];
  warnings: string[];
}

export interface NodeMetadataInput {
  labels?: Record<string, string>;
  annotations?: Record<string, string>;
  taints?: NodeTaint[];
}
export interface NodeSSHProfile {
  saved: boolean; host: string; port: number; username: string; auth_type: 'password' | 'key';
  has_secret: boolean; has_passphrase: boolean; host_key_fingerprint?: string;
}
export interface RemoteFileEntry {
  name: string; path: string; mode: string; size: number; mod_time: string; is_dir: boolean; is_symlink: boolean;
}
export interface RemoteFileListResult { path: string; items: RemoteFileEntry[]; }
export interface RemoteFileUploadResult { path: string; size: number; }

export interface ConnectivityCheck {
  key: string; name: string; status: string; latency_ms: number; message?: string;
}
export interface ControlPlaneCheck {
  name: string; status: string; message?: string;
}
export interface CoreComponentStatus {
  key: string; name: string; status: string; version?: string; message?: string;
}
export interface CertExpiryInfo {
  has_client_cert: boolean; subject?: string; issuer?: string;
  not_before?: string; client_cert_not_after?: string;
  days_until_expiry: number; expired: boolean; cert_expiry_warning: boolean; message?: string;
}
export interface KubeletSkewInfo {
  versions: string[]; min_version?: string; max_version?: string;
  minor_skew: number; has_skew: boolean; message?: string;
}
export interface ClusterDiagnostics {
  cluster_id: string; cluster_name: string; checked_at: string;
  overall_status: string; api_server_url: string; kubernetes_version?: string;
  readyz_status: string; readyz_message?: string;
  checks: ConnectivityCheck[];
  control_plane: ControlPlaneCheck[];
  core_components: CoreComponentStatus[];
  cert_expiry: CertExpiryInfo;
  kubelet_skew: KubeletSkewInfo;
  metrics_available: boolean;
  node_count: number; node_ready_count: number; unready_node_count: number; cordoned_node_count: number;
  pod_count: number; pod_capacity: number; pod_phase_counts: Record<string, number>;
  cpu_capacity_milli: number; cpu_allocatable_milli: number; cpu_requested_milli: number;
  cpu_limit_milli: number; cpu_used_milli: number;
  memory_capacity_bytes: number; memory_allocatable_bytes: number; memory_requested_bytes: number;
  memory_limit_bytes: number; memory_used_bytes: number;
  extended_capacity?: Record<string, string>;
  extended_allocatable?: Record<string, string>;
  extended_requested?: Record<string, string>;
}

export interface ClusterEventQuery {
  page?: number; page_size?: number; namespace?: string; type?: string;
  involved_kind?: string; involved_name?: string; search?: string;
  sort_by?: string; sort_order?: 'asc' | 'desc';
}
export interface NodeEventQuery {
  page?: number; page_size?: number; type?: string;
  involved_kind?: string; involved_name?: string; search?: string;
  sort_by?: string; sort_order?: 'asc' | 'desc';
}

const enc = encodeURIComponent;
const cUrl = (cid: string, sub = '') => `/clusters/${enc(cid)}${sub}`;
const nUrl = (cid: string, node: string, sub = '') => `/clusters/${enc(cid)}/nodes/${enc(node)}${sub}`;

export const clustersApi = {
  testConnection: (data: ClusterTestConnectionInput) => apiClient.post<ClusterTestConnectionResult>('/clusters/test-connection', data, SKIP_ERR),
  list: (params?: ClusterQuery) => apiClient.get<ClusterListResult>('/clusters', { params, ...SKIP_ERR }),
  get: (cid: string) => apiClient.get<Cluster>(cUrl(cid), SKIP_ERR),
  create: (data: ClusterCreateInput) => apiClient.post<Cluster>('/clusters', data, SKIP_ERR),
  patch: (cid: string, data: ClusterPatchInput) => apiClient.patch<Cluster>(cUrl(cid), data, SKIP_ERR),
  updateCredential: (cid: string, data: ClusterCredentialInput) => apiClient.put<Cluster>(cUrl(cid, '/credential'), data, SKIP_ERR),
  sync: (cid: string) => apiClient.post<Cluster>(cUrl(cid, '/sync'), {}, SKIP_ERR),
  remove: (cid: string, version: number) => apiClient.delete<{ deleted: boolean }>(cUrl(cid), { data: { version }, ...SKIP_ERR }),
  getDiagnostics: (cid: string) => apiClient.get<ClusterDiagnostics>(cUrl(cid, '/diagnostics'), SKIP_ERR),
  listClusterEvents: (cid: string, params?: ClusterEventQuery) =>
    apiClient.get<Page<K8sEventItem>>(cUrl(cid, '/events'), { params, ...SKIP_ERR }),
  listNodes: async (cid: string) => (await apiClient.get<{ items: ClusterNode[] }>(cUrl(cid, '/nodes'), SKIP_ERR)).items ?? [],
  getNode: (cid: string, node: string) => apiClient.get<ClusterNodeDetail>(nUrl(cid, node), SKIP_ERR),
  listNodeEvents: (cid: string, node: string, params?: NodeEventQuery) =>
    apiClient.get<Page<K8sEventItem>>(nUrl(cid, node, '/events'), { params, ...SKIP_ERR }),
  applyNodeYAML: (cid: string, node: string, yaml: string | ResourceYAMLInput, dryRun?: boolean) =>
    apiClient.put<ClusterNodeDetail>(nUrl(cid, node, '/yaml'), toYamlBody(yaml, dryRun), SKIP_ERR),
  cordonNode: (cid: string, node: string, unschedulable: boolean) => apiClient.put<ClusterNode>(nUrl(cid, node, '/cordon'), { unschedulable }, SKIP_ERR),
  previewNodeDrain: (cid: string, node: string) => apiClient.get<NodeDrainPreview>(nUrl(cid, node, '/drain-preview'), SKIP_ERR),
  drainNode: (cid: string, node: string, input: NodeDrainInput) => {
    const timeoutMs = Math.max((input.timeout_seconds ?? 60) + 30, 90) * 1000;
    return apiClient.post<NodeDrainResult>(nUrl(cid, node, '/drain'), input, { ...SKIP_ERR, timeout: timeoutMs });
  },
  updateNodeMetadata: (cid: string, node: string, input: NodeMetadataInput) => apiClient.patch<ClusterNode>(nUrl(cid, node, '/metadata'), input, SKIP_ERR),
  getNodeSSHProfile: (cid: string, node: string) => apiClient.get<NodeSSHProfile>(nUrl(cid, node, '/ssh/profile'), SKIP_ERR),
  deleteNodeSSHProfile: (cid: string, node: string) => apiClient.delete<{ deleted: boolean }>(nUrl(cid, node, '/ssh/profile'), SKIP_ERR),
  resetNodeSSHHostKey: (cid: string, node: string) => apiClient.post<NodeSSHProfile>(nUrl(cid, node, '/ssh/reset-host-key'), undefined, SKIP_ERR),
  listNodeSSHFiles: (cid: string, node: string, path: string) => apiClient.get<RemoteFileListResult>(nUrl(cid, node, '/ssh/files'), { params: { path }, ...SKIP_ERR }),
  uploadNodeSSHFile: (cid: string, node: string, destDir: string, file: File, onProgress?: (p: number) => void) =>
    apiClient.upload<RemoteFileUploadResult>(nUrl(cid, node, '/ssh/files/upload'), { path: destDir }, file, onProgress),
  downloadNodeSSHFile: (cid: string, node: string, path: string) =>
    apiClient.get<Blob>(nUrl(cid, node, '/ssh/files/download'), { params: { path }, responseType: 'blob', timeout: TRANSFER_TIMEOUT, ...SKIP_ERR }),
  mkdirNodeSSH: (cid: string, node: string, path: string) =>
    apiClient.post<RemoteFileActionResult>(nUrl(cid, node, '/ssh/files/mkdir'), { path }, SKIP_ERR),
  deleteNodeSSHFile: (cid: string, node: string, path: string) =>
    apiClient.delete<{ deleted: boolean }>(nUrl(cid, node, '/ssh/files'), { params: { path }, ...SKIP_ERR }),
  renameNodeSSHFile: (cid: string, node: string, oldPath: string, newPath: string) =>
    apiClient.post<RemoteFileActionResult>(nUrl(cid, node, '/ssh/files/rename'), { old_path: oldPath, new_path: newPath }, SKIP_ERR),
  readNodeSSHFile: (cid: string, node: string, path: string) =>
    apiClient.get<RemoteFileContent>(nUrl(cid, node, '/ssh/files/read'), { params: { path }, ...SKIP_ERR }),
  writeNodeSSHFile: (cid: string, node: string, path: string, content: string) =>
    apiClient.put<RemoteFileContent>(nUrl(cid, node, '/ssh/files/write'), { path, content }, SKIP_ERR),
  archiveNodeSSHDownloadUrl: (cid: string, node: string, path: string) =>
    `/api/v1${nUrl(cid, node, '/ssh/files/archive')}?path=${enc(path)}`,
  downloadNodeSSHArchive: (cid: string, node: string, path: string) =>
    apiClient.get<Blob>(nUrl(cid, node, '/ssh/files/archive'), { params: { path }, responseType: 'blob', timeout: TRANSFER_TIMEOUT, ...SKIP_ERR }),
};
