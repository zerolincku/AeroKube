import { apiClient, SKIP_ERR } from '@/api/client';
import { toYamlBody, type ResourceYAMLInput } from './k8s/types';

export interface NamespaceQuotaConfig {
  enabled: boolean;
  cpu_request?: string; cpu_limit?: string; memory_request?: string; memory_limit?: string; pod_limit?: number;
  default_cpu_request?: string; default_cpu_limit?: string; default_memory_request?: string; default_memory_limit?: string;
  extended_hard?: Record<string, string>;
}
export interface NamespaceQuotaUsage {
  configured: boolean;
  cpu_request_hard_milli: number; cpu_request_used_milli: number; cpu_limit_hard_milli: number; cpu_limit_used_milli: number;
  memory_request_hard_bytes: number; memory_request_used_bytes: number; memory_limit_hard_bytes: number; memory_limit_used_bytes: number;
  pods_hard: number; pods_used: number;
}
export interface NamespaceCondition {
  type: string; status: string; reason?: string; message?: string; last_transition_time?: string;
}
export interface NamespaceObjectCountQuota {
  resource: string; hard: number; used: number;
}
export interface NamespaceExtendedQuota {
  resource: string; hard: string; used: string;
}
export interface LimitRangeItem {
  limit_range_name: string;
  type: string;
  default?: Record<string, string>;
  default_request?: Record<string, string>;
  min?: Record<string, string>;
  max?: Record<string, string>;
  max_limit_request_ratio?: Record<string, string>;
}
export interface NamespaceResourceCount {
  total: number;
  abnormal?: number;
}
export interface NamespaceResourceSummary {
  deployments: NamespaceResourceCount;
  statefulsets: NamespaceResourceCount;
  daemonsets: NamespaceResourceCount;
  jobs: NamespaceResourceCount;
  cronjobs: NamespaceResourceCount;
  pods: NamespaceResourceCount;
  services: NamespaceResourceCount;
  pvcs: NamespaceResourceCount;
  secrets: NamespaceResourceCount;
  configmaps: NamespaceResourceCount;
}
export interface NamespacePSAInput {
  enforce?: string;
  enforce_version?: string;
  audit?: string;
  audit_version?: string;
  warn?: string;
  warn_version?: string;
}
export interface ClusterNamespace {
  name: string; display_name: string; description: string; creator: string; status: string;
  is_system: boolean; labels: Record<string, string>; psa_labels?: Record<string, string>;
  quota_usage: NamespaceQuotaUsage; created_at: string;
}
export interface ClusterNamespaceDetail extends ClusterNamespace {
  annotations: Record<string, string>;
  managed_quota: NamespaceQuotaConfig;
  finalizers?: string[];
  conditions?: NamespaceCondition[];
  storage_limit?: string;
  storage_used?: string;
  storage_limit_bytes?: number;
  storage_used_bytes?: number;
  object_counts?: NamespaceObjectCountQuota[];
  extended_quotas?: NamespaceExtendedQuota[];
  gpu_limit?: number;
  gpu_used?: number;
  quota_scopes?: string[];
  limit_ranges?: LimitRangeItem[];
  resource_summary?: NamespaceResourceSummary;
  yaml: string;
}
export interface NamespacePage { items: ClusterNamespace[]; total: number; page: number; page_size: number; }
export interface NamespaceQuery { page?: number; page_size?: number; search?: string; status?: string; hide_system?: boolean; sort_by?: string; sort_order?: 'asc' | 'desc'; }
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
  getSummary: (cid: string, name: string) => apiClient.get<NamespaceResourceSummary>(url(cid, name, '/summary'), SKIP_ERR),
  create: (cid: string, data: NamespaceCreateInput) => apiClient.post<ClusterNamespaceDetail>(url(cid), data, SKIP_ERR),
  patch: (cid: string, name: string, data: NamespacePatchInput) => apiClient.patch<ClusterNamespaceDetail>(url(cid, name), data, SKIP_ERR),
  updateQuota: (cid: string, name: string, data: NamespaceQuotaConfig) => apiClient.put<ClusterNamespaceDetail>(url(cid, name, '/quota'), data, SKIP_ERR),
  applyYAML: (cid: string, name: string, yaml: string | ResourceYAMLInput, dryRun?: boolean) =>
    apiClient.put<ClusterNamespaceDetail>(url(cid, name, '/yaml'), toYamlBody(yaml, dryRun), SKIP_ERR),
  updatePSA: (cid: string, name: string, data: NamespacePSAInput) =>
    apiClient.put<ClusterNamespaceDetail>(url(cid, name, '/psa'), data, SKIP_ERR),
  remove: (cid: string, name: string) => apiClient.delete<{ deleted: boolean }>(url(cid, name), SKIP_ERR),
};
