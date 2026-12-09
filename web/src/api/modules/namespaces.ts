import { apiClient, SKIP_ERR } from '@/api/client';

export interface NamespaceQuotaConfig {
  enabled: boolean;
  cpu_request?: string; cpu_limit?: string; memory_request?: string; memory_limit?: string; pod_limit?: number;
  default_cpu_request?: string; default_cpu_limit?: string; default_memory_request?: string; default_memory_limit?: string;
}
export interface NamespaceQuotaUsage {
  configured: boolean;
  cpu_request_hard_milli: number; cpu_request_used_milli: number; cpu_limit_hard_milli: number; cpu_limit_used_milli: number;
  memory_request_hard_bytes: number; memory_request_used_bytes: number; memory_limit_hard_bytes: number; memory_limit_used_bytes: number;
  pods_hard: number; pods_used: number;
}
export interface ClusterNamespace {
  name: string; display_name: string; description: string; creator: string; status: string;
  is_system: boolean; labels: Record<string, string>; quota_usage: NamespaceQuotaUsage; created_at: string;
}
export interface ClusterNamespaceDetail extends ClusterNamespace {
  annotations: Record<string, string>; managed_quota: NamespaceQuotaConfig; yaml: string;
}
export interface NamespacePage { items: ClusterNamespace[]; total: number; page: number; page_size: number; }
export interface NamespaceQuery { page?: number; page_size?: number; search?: string; status?: string; hide_system?: boolean; }
export interface NamespaceCreateInput {
  name: string; display_name?: string; description?: string; labels?: Record<string, string>; quota?: NamespaceQuotaConfig;
}
export interface NamespacePatchInput { display_name?: string; description?: string; labels?: Record<string, string>; }

const enc = encodeURIComponent;
const url = (cid: string, name?: string, sub = '') =>
  `/clusters/${enc(cid)}/namespaces${name ? `/${enc(name)}${sub}` : ''}`;

export const namespacesApi = {
  list: (cid: string, params?: NamespaceQuery) => apiClient.get<NamespacePage>(url(cid), { params, ...SKIP_ERR }),
  get: (cid: string, name: string) => apiClient.get<ClusterNamespaceDetail>(url(cid, name), SKIP_ERR),
  create: (cid: string, data: NamespaceCreateInput) => apiClient.post<ClusterNamespaceDetail>(url(cid), data, SKIP_ERR),
  patch: (cid: string, name: string, data: NamespacePatchInput) => apiClient.patch<ClusterNamespaceDetail>(url(cid, name), data, SKIP_ERR),
  updateQuota: (cid: string, name: string, data: NamespaceQuotaConfig) => apiClient.put<ClusterNamespaceDetail>(url(cid, name, '/quota'), data, SKIP_ERR),
  remove: (cid: string, name: string) => apiClient.delete<{ deleted: boolean }>(url(cid, name), SKIP_ERR),
};
