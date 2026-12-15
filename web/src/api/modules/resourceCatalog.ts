import { apiClient, SKIP_ERR } from '@/api/client';

export type ExtendedResourceCategory = 'accelerator' | 'network' | 'memory' | 'storage' | 'other';
export type ExtendedResourceMatchType = 'exact' | 'prefix';
export type ExtendedResourceValueFormat = 'count' | 'bytes' | 'mib' | 'percent' | 'bandwidth' | 'raw';
export type ExtendedResourceDisplayMode = 'slot' | 'bar' | 'badge';
export type ExtendedResourceColorTone = 'violet' | 'emerald' | 'sky' | 'amber' | 'rose' | 'indigo' | 'cyan' | 'slate';

export interface ExtendedResourceDefinition {
  id: string;
  resource_key: string;
  match_type: ExtendedResourceMatchType;
  display_name: string;
  display_name_zh: string;
  short_name: string;
  category: ExtendedResourceCategory;
  vendor: string;
  unit: string;
  value_format: ExtendedResourceValueFormat;
  display_mode: ExtendedResourceDisplayMode;
  color_tone: ExtendedResourceColorTone;
  quota_key: string;
  node_label_keys: string[];
  description: string;
  sort_order: number;
  builtin: boolean;
  enabled: boolean;
  version: number;
  created_at?: string;
  updated_at?: string;
}

export interface ExtendedResourceQuery {
  category?: ExtendedResourceCategory | '';
  search?: string;
  enabled?: boolean;
}

export interface CreateExtendedResourceInput {
  resource_key: string;
  match_type?: ExtendedResourceMatchType;
  display_name: string;
  display_name_zh?: string;
  short_name?: string;
  category: ExtendedResourceCategory;
  vendor?: string;
  unit?: string;
  value_format?: ExtendedResourceValueFormat;
  display_mode?: ExtendedResourceDisplayMode;
  color_tone?: ExtendedResourceColorTone;
  quota_key?: string;
  node_label_keys?: string[];
  description?: string;
  sort_order?: number;
  enabled?: boolean;
}

export interface UpdateExtendedResourceInput {
  resource_key?: string;
  match_type?: ExtendedResourceMatchType;
  display_name?: string;
  display_name_zh?: string;
  short_name?: string;
  category?: ExtendedResourceCategory;
  vendor?: string;
  unit?: string;
  value_format?: ExtendedResourceValueFormat;
  display_mode?: ExtendedResourceDisplayMode;
  color_tone?: ExtendedResourceColorTone;
  quota_key?: string;
  node_label_keys?: string[];
  description?: string;
  sort_order?: number;
  enabled?: boolean;
  version: number;
}

export interface ExtendedResourceResetResult {
  restored_count: number;
  items: ExtendedResourceDefinition[];
}

export const resourceCatalogApi = {
  list: (params?: ExtendedResourceQuery) =>
    apiClient.get<{ items: ExtendedResourceDefinition[] }>('/resource-catalog', { params, ...SKIP_ERR }),
  get: (id: string) =>
    apiClient.get<ExtendedResourceDefinition>(`/resource-catalog/${encodeURIComponent(id)}`, SKIP_ERR),
  create: (data: CreateExtendedResourceInput) =>
    apiClient.post<ExtendedResourceDefinition>('/resource-catalog', data, SKIP_ERR),
  update: (id: string, data: UpdateExtendedResourceInput) =>
    apiClient.patch<ExtendedResourceDefinition>(`/resource-catalog/${encodeURIComponent(id)}`, data, SKIP_ERR),
  remove: (id: string) =>
    apiClient.delete<{ deleted: boolean }>(`/resource-catalog/${encodeURIComponent(id)}`, SKIP_ERR),
  resetBuiltins: () =>
    apiClient.post<ExtendedResourceResetResult>('/resource-catalog/reset-builtins', undefined, SKIP_ERR),
};
