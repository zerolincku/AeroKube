import { apiClient, SKIP_ERR } from '@/api/client';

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
export interface ClusterQuery { page?: number; page_size?: number; search?: string; environment?: string; status?: string; }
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
export interface ClusterNode extends ResourceCapacity {
  name: string; roles: string[]; status: string; unschedulable: boolean; taints?: NodeTaint[];
  internal_ip: string; kubelet_version: string; kube_proxy_version?: string; container_runtime: string;
  os_image: string; operating_system?: string; kernel_version: string; architecture: string;
  pod_count: number; pod_capacity: number; labels: Record<string, string>; created_at: string;
}
export interface ClusterNodeDetail extends ClusterNode {
  external_ip?: string; hostname?: string; addresses: NodeAddress[];
  pod_cidr?: string; pod_cidrs: string[]; provider_id?: string;
  machine_id?: string; system_uuid?: string; boot_id?: string;
  ephemeral_storage_capacity_bytes: number; ephemeral_storage_allocatable_bytes: number;
  cpu_limit_milli: number; memory_limit_bytes: number;
  conditions: NodeCondition[]; annotations: Record<string, string>; yaml: string;
}
export interface NodeDrainInput {
  ignore_daemonsets: boolean; delete_emptydir_data: boolean; force: boolean;
  grace_period_seconds?: number; timeout_seconds?: number;
}
export interface NodeDrainPodFailure { namespace: string; name: string; reason: string; }
export interface NodeDrainResult {
  node: string; cordoned: boolean; evicted_pods: string[]; skipped_pods: string[]; failed_pods: NodeDrainPodFailure[];
}
export interface NodeMetadataInput { labels?: Record<string, string>; taints?: NodeTaint[]; }
export interface NodeSSHProfile {
  saved: boolean; host: string; port: number; username: string; auth_type: 'password' | 'key';
  has_secret: boolean; has_passphrase: boolean;
}
export interface RemoteFileEntry {
  name: string; path: string; mode: string; size: number; mod_time: string; is_dir: boolean; is_symlink: boolean;
}
export interface RemoteFileListResult { path: string; items: RemoteFileEntry[]; }
export interface RemoteFileUploadResult { path: string; size: number; }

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
  listNodes: async (cid: string) => (await apiClient.get<{ items: ClusterNode[] }>(cUrl(cid, '/nodes'), SKIP_ERR)).items ?? [],
  getNode: (cid: string, node: string) => apiClient.get<ClusterNodeDetail>(nUrl(cid, node), SKIP_ERR),
  cordonNode: (cid: string, node: string, unschedulable: boolean) => apiClient.put<ClusterNode>(nUrl(cid, node, '/cordon'), { unschedulable }, SKIP_ERR),
  drainNode: (cid: string, node: string, input: NodeDrainInput) => apiClient.post<NodeDrainResult>(nUrl(cid, node, '/drain'), input, SKIP_ERR),
  updateNodeMetadata: (cid: string, node: string, input: NodeMetadataInput) => apiClient.patch<ClusterNode>(nUrl(cid, node, '/metadata'), input, SKIP_ERR),
  getNodeSSHProfile: (cid: string, node: string) => apiClient.get<NodeSSHProfile>(nUrl(cid, node, '/ssh/profile'), SKIP_ERR),
  deleteNodeSSHProfile: (cid: string, node: string) => apiClient.delete<{ deleted: boolean }>(nUrl(cid, node, '/ssh/profile'), SKIP_ERR),
  listNodeSSHFiles: (cid: string, node: string, path: string) => apiClient.get<RemoteFileListResult>(nUrl(cid, node, '/ssh/files'), { params: { path }, ...SKIP_ERR }),
  uploadNodeSSHFile: (cid: string, node: string, destDir: string, file: File, onProgress?: (p: number) => void) =>
    apiClient.upload<RemoteFileUploadResult>(nUrl(cid, node, '/ssh/files/upload'), { path: destDir }, file, onProgress),
  downloadNodeSSHFile: (cid: string, node: string, path: string) =>
    apiClient.get<Blob>(nUrl(cid, node, '/ssh/files/download'), { params: { path }, responseType: 'blob', ...SKIP_ERR }),
};
