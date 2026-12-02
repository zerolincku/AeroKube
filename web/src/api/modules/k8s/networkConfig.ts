import { apiClient } from '@/api/client';
import type { Page } from '@/api/modules/rbac';
import {
  nsBase,
  type ConfigMapDetail,
  type ConfigMapItem,
  type SecretDetail,
  type SecretItem,
  type SecretRevealResult,
  type ServiceDetail,
  type ServiceItem,
} from './types';

export const networkConfigApi = {
  listServices: (
    clusterId: string,
    namespace: string,
    params: { page?: number; page_size?: number; search?: string; status?: string } = {},
  ) =>
    apiClient.get<Page<ServiceItem>>(`${nsBase(clusterId, namespace)}/services`, { params }),

  getService: (clusterId: string, namespace: string, name: string) =>
    apiClient.get<ServiceDetail>(
      `${nsBase(clusterId, namespace)}/services/${encodeURIComponent(name)}`,
    ),

  applyServiceYAML: (clusterId: string, namespace: string, name: string, yaml: string) =>
    apiClient.put<ServiceDetail>(
      `${nsBase(clusterId, namespace)}/services/${encodeURIComponent(name)}/yaml`,
      { yaml },
      { skipGlobalError: true },
    ),

  deleteService: (clusterId: string, namespace: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(
      `${nsBase(clusterId, namespace)}/services/${encodeURIComponent(name)}`,
      { skipGlobalError: true },
    ),

  listConfigMaps: (
    clusterId: string,
    namespace: string,
    params: { page?: number; page_size?: number; search?: string } = {},
  ) =>
    apiClient.get<Page<ConfigMapItem>>(`${nsBase(clusterId, namespace)}/configmaps`, {
      params,
    }),

  getConfigMap: (clusterId: string, namespace: string, name: string) =>
    apiClient.get<ConfigMapDetail>(
      `${nsBase(clusterId, namespace)}/configmaps/${encodeURIComponent(name)}`,
    ),

  applyConfigMapYAML: (clusterId: string, namespace: string, name: string, yaml: string) =>
    apiClient.put<ConfigMapDetail>(
      `${nsBase(clusterId, namespace)}/configmaps/${encodeURIComponent(name)}/yaml`,
      { yaml },
      { skipGlobalError: true },
    ),

  updateConfigMapData: (
    clusterId: string,
    namespace: string,
    name: string,
    data: Record<string, string>,
  ) =>
    apiClient.put<ConfigMapDetail>(
      `${nsBase(clusterId, namespace)}/configmaps/${encodeURIComponent(name)}/data`,
      { data },
      { skipGlobalError: true },
    ),

  deleteConfigMap: (clusterId: string, namespace: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(
      `${nsBase(clusterId, namespace)}/configmaps/${encodeURIComponent(name)}`,
      { skipGlobalError: true },
    ),

  listSecrets: (
    clusterId: string,
    namespace: string,
    params: { page?: number; page_size?: number; search?: string; status?: string } = {},
  ) =>
    apiClient.get<Page<SecretItem>>(`${nsBase(clusterId, namespace)}/secrets`, { params }),

  getSecretMasked: (clusterId: string, namespace: string, name: string) =>
    apiClient.get<SecretDetail>(
      `${nsBase(clusterId, namespace)}/secrets/${encodeURIComponent(name)}`,
    ),

  revealSecret: (clusterId: string, namespace: string, name: string) =>
    apiClient.post<SecretRevealResult>(
      `${nsBase(clusterId, namespace)}/secrets/${encodeURIComponent(name)}/reveal`,
      undefined,
      { skipGlobalError: true },
    ),

  applySecretYAML: (clusterId: string, namespace: string, name: string, yaml: string) =>
    apiClient.put<SecretDetail>(
      `${nsBase(clusterId, namespace)}/secrets/${encodeURIComponent(name)}/yaml`,
      { yaml },
      { skipGlobalError: true },
    ),

  updateSecretData: (
    clusterId: string,
    namespace: string,
    name: string,
    data: Record<string, string>,
  ) =>
    apiClient.put<SecretDetail>(
      `${nsBase(clusterId, namespace)}/secrets/${encodeURIComponent(name)}/data`,
      { data },
      { skipGlobalError: true },
    ),

  deleteSecret: (clusterId: string, namespace: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(
      `${nsBase(clusterId, namespace)}/secrets/${encodeURIComponent(name)}`,
      { skipGlobalError: true },
    ),
};
