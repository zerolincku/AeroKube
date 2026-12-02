import { apiClient } from '@/api/client';

export type ClusterEnvironment = 'dev' | 'test' | 'staging' | 'prod';
export type ClusterStatus = 'ready' | 'degraded' | 'unreachable' | 'disabled' | 'unknown';

export interface Cluster {
  id: string;
  code: string;
  name: string;
  description: string;
  environment: ClusterEnvironment;
  region: string;
  labels: Record<string, string>;
  connection_mode: 'direct' | 'agent';
  api_server_url: string;
  proxy_url: string;
  insecure_skip_tls_verify: boolean;
  cluster_uid: string;
  enabled: boolean;
  status: ClusterStatus;
  status_message: string;
  kubernetes_version: string;
  node_count: number;
  node_ready_count: number;
  namespace_count: number;
  pod_count: number;
  cpu_capacity_milli: number;
  cpu_allocatable_milli: number;
  cpu_requested_milli: number;
  memory_capacity_bytes: number;
  memory_allocatable_bytes: number;
  memory_requested_bytes: number;
  api_latency_ms: number;
  last_synced_at: string | null;
  created_by?: string;
  version: number;
  created_at: string;
  updated_at: string;
}

export interface ClusterOverviewSummary {
  total_clusters: number;
  ready_clusters: number;
  abnormal_clusters: number;
  disabled_clusters: number;
  total_nodes: number;
  ready_nodes: number;
  total_pods: number;
  cpu_capacity_milli: number;
  cpu_allocatable_milli: number;
  cpu_requested_milli: number;
  memory_capacity_bytes: number;
  memory_allocatable_bytes: number;
  memory_requested_bytes: number;
}

export interface ClusterListResult {
  items: Cluster[];
  total: number;
  page: number;
  page_size: number;
  summary: ClusterOverviewSummary;
}

export interface ClusterQuery {
  page?: number;
  page_size?: number;
  search?: string;
  environment?: string;
  status?: string;
}

export interface ClusterTestConnectionInput {
  kubeconfig: string;
  proxy_url?: string;
  insecure_skip_tls_verify?: boolean;
  exclude_cluster_id?: string;
}

export interface ClusterTestConnectionResult {
  reachable: boolean;
  api_server_url: string;
  kubernetes_version: string;
  cluster_uid: string;
  node_count: number;
  node_ready_count: number;
  namespace_count: number;
  pod_count: number;
  api_latency_ms: number;
  status: string;
  message: string;
  duplicate_cluster_code?: string;
  duplicate_cluster_name?: string;
}

export interface ClusterCreateInput {
  code: string;
  name: string;
  description?: string;
  environment: ClusterEnvironment;
  region?: string;
  labels?: Record<string, string>;
  kubeconfig: string;
  proxy_url?: string;
  insecure_skip_tls_verify?: boolean;
}

export interface ClusterPatchInput {
  name?: string;
  description?: string;
  environment?: ClusterEnvironment;
  region?: string;
  labels?: Record<string, string>;
  proxy_url?: string;
  insecure_skip_tls_verify?: boolean;
  enabled?: boolean;
  version: number;
}

export interface ClusterCredentialInput {
  kubeconfig: string;
  proxy_url?: string;
  insecure_skip_tls_verify?: boolean;
  version: number;
}

export interface NodeTaint {
  key: string;
  value?: string;
  effect: string;
}

export interface ClusterNode {
  name: string;
  roles: string[];
  status: string;
  unschedulable: boolean;
  taints?: NodeTaint[];
  internal_ip: string;
  kubelet_version: string;
  container_runtime: string;
  os_image: string;
  kernel_version: string;
  architecture: string;
  pod_count: number;
  pod_capacity: number;
  cpu_capacity_milli: number;
  cpu_allocatable_milli: number;
  cpu_requested_milli: number;
  memory_capacity_bytes: number;
  memory_allocatable_bytes: number;
  memory_requested_bytes: number;
  labels: Record<string, string>;
  created_at: string;
}

export interface NodeDrainInput {
  ignore_daemonsets: boolean;
  delete_emptydir_data: boolean;
  force: boolean;
  grace_period_seconds?: number;
  timeout_seconds?: number;
}

export interface NodeDrainPodFailure {
  namespace: string;
  name: string;
  reason: string;
}

export interface NodeDrainResult {
  node: string;
  cordoned: boolean;
  evicted_pods: string[];
  skipped_pods: string[];
  failed_pods: NodeDrainPodFailure[];
}

export interface NodeMetadataInput {
  labels?: Record<string, string>;
  taints?: NodeTaint[];
}

export interface NodeSSHProfile {
  saved: boolean;
  host: string;
  port: number;
  username: string;
  auth_type: 'password' | 'key';
  has_secret: boolean;
  has_passphrase: boolean;
}

export interface RemoteFileEntry {
  name: string;
  path: string;
  mode: string;
  size: number;
  mod_time: string;
  is_dir: boolean;
  is_symlink: boolean;
}

export interface RemoteFileListResult {
  path: string;
  items: RemoteFileEntry[];
}

export interface RemoteFileUploadResult {
  path: string;
  size: number;
}

export const clustersApi = {
  testConnection: (data: ClusterTestConnectionInput) =>
    apiClient.post<ClusterTestConnectionResult>('/clusters/test-connection', data, { skipGlobalError: true }),

  list: (params?: ClusterQuery) =>
    apiClient.get<ClusterListResult>('/clusters', { params, skipGlobalError: true }),

  get: (clusterId: string) =>
    apiClient.get<Cluster>(`/clusters/${encodeURIComponent(clusterId)}`, { skipGlobalError: true }),

  create: (data: ClusterCreateInput) =>
    apiClient.post<Cluster>('/clusters', data, { skipGlobalError: true }),

  patch: (clusterId: string, data: ClusterPatchInput) =>
    apiClient.patch<Cluster>(`/clusters/${encodeURIComponent(clusterId)}`, data, { skipGlobalError: true }),

  updateCredential: (clusterId: string, data: ClusterCredentialInput) =>
    apiClient.put<Cluster>(`/clusters/${encodeURIComponent(clusterId)}/credential`, data, { skipGlobalError: true }),

  sync: (clusterId: string) =>
    apiClient.post<Cluster>(`/clusters/${encodeURIComponent(clusterId)}/sync`, {}, { skipGlobalError: true }),

  remove: (clusterId: string, version: number) =>
    apiClient.delete<{ deleted: boolean }>(`/clusters/${encodeURIComponent(clusterId)}`, {
      data: { version },
      skipGlobalError: true,
    }),

  listNodes: async (clusterId: string): Promise<ClusterNode[]> => {
    const res = await apiClient.get<{ items: ClusterNode[] }>(`/clusters/${encodeURIComponent(clusterId)}/nodes`, {
      skipGlobalError: true,
    });
    return res.items ?? [];
  },

  cordonNode: (clusterId: string, nodeName: string, unschedulable: boolean) =>
    apiClient.put<ClusterNode>(
      `/clusters/${encodeURIComponent(clusterId)}/nodes/${encodeURIComponent(nodeName)}/cordon`,
      { unschedulable },
      { skipGlobalError: true },
    ),

  drainNode: (clusterId: string, nodeName: string, input: NodeDrainInput) =>
    apiClient.post<NodeDrainResult>(
      `/clusters/${encodeURIComponent(clusterId)}/nodes/${encodeURIComponent(nodeName)}/drain`,
      input,
      { skipGlobalError: true },
    ),

  updateNodeMetadata: (clusterId: string, nodeName: string, input: NodeMetadataInput) =>
    apiClient.patch<ClusterNode>(
      `/clusters/${encodeURIComponent(clusterId)}/nodes/${encodeURIComponent(nodeName)}/metadata`,
      input,
      { skipGlobalError: true },
    ),

  getNodeSSHProfile: (clusterId: string, nodeName: string) =>
    apiClient.get<NodeSSHProfile>(
      `/clusters/${encodeURIComponent(clusterId)}/nodes/${encodeURIComponent(nodeName)}/ssh/profile`,
      { skipGlobalError: true },
    ),

  deleteNodeSSHProfile: (clusterId: string, nodeName: string) =>
    apiClient.delete<{ deleted: boolean }>(
      `/clusters/${encodeURIComponent(clusterId)}/nodes/${encodeURIComponent(nodeName)}/ssh/profile`,
      { skipGlobalError: true },
    ),

  listNodeSSHFiles: (clusterId: string, nodeName: string, dirPath: string) =>
    apiClient.get<RemoteFileListResult>(
      `/clusters/${encodeURIComponent(clusterId)}/nodes/${encodeURIComponent(nodeName)}/ssh/files`,
      { params: { path: dirPath }, skipGlobalError: true },
    ),

  uploadNodeSSHFile: (
    clusterId: string,
    nodeName: string,
    destDir: string,
    file: File,
    onProgress?: (percent: number) => void,
  ) => {
    const form = new FormData();
    form.append('path', destDir);
    form.append('file', file);
    return apiClient.post<RemoteFileUploadResult>(
      `/clusters/${encodeURIComponent(clusterId)}/nodes/${encodeURIComponent(nodeName)}/ssh/files/upload`,
      form,
      {
        skipGlobalError: true,
        headers: { 'Content-Type': 'multipart/form-data' },
        onUploadProgress: (evt) => {
          if (onProgress && evt.total) {
            onProgress(Math.min(100, Math.round((evt.loaded * 100) / evt.total)));
          }
        },
      },
    );
  },

  downloadNodeSSHFile: (clusterId: string, nodeName: string, filePath: string) =>
    apiClient.get<Blob>(
      `/clusters/${encodeURIComponent(clusterId)}/nodes/${encodeURIComponent(nodeName)}/ssh/files/download`,
      { params: { path: filePath }, responseType: 'blob', skipGlobalError: true },
    ),
};
