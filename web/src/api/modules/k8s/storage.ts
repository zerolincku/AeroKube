import { apiClient } from '@/api/client';
import type { Page } from '@/api/modules/rbac';
import {
  nsBase,
  type IngressDetail,
  type IngressItem,
  type PVCDetail,
  type PVCItem,
  type StorageClassDetail,
  type StorageClassItem,
} from './types';

export const storageIngressApi = {
  listIngresses: (
    clusterId: string,
    namespace: string,
    params: { page?: number; page_size?: number; search?: string } = {},
  ) =>
    apiClient.get<Page<IngressItem>>(`${nsBase(clusterId, namespace)}/ingresses`, { params }),

  getIngress: (clusterId: string, namespace: string, name: string) =>
    apiClient.get<IngressDetail>(
      `${nsBase(clusterId, namespace)}/ingresses/${encodeURIComponent(name)}`,
    ),

  applyIngressYAML: (clusterId: string, namespace: string, name: string, yaml: string) =>
    apiClient.put<IngressDetail>(
      `${nsBase(clusterId, namespace)}/ingresses/${encodeURIComponent(name)}/yaml`,
      { yaml },
      { skipGlobalError: true },
    ),

  deleteIngress: (clusterId: string, namespace: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(
      `${nsBase(clusterId, namespace)}/ingresses/${encodeURIComponent(name)}`,
      { skipGlobalError: true },
    ),

  listPVCs: (
    clusterId: string,
    namespace: string,
    params: { page?: number; page_size?: number; search?: string; status?: string } = {},
  ) =>
    apiClient.get<Page<PVCItem>>(`${nsBase(clusterId, namespace)}/pvcs`, { params }),

  getPVC: (clusterId: string, namespace: string, name: string) =>
    apiClient.get<PVCDetail>(`${nsBase(clusterId, namespace)}/pvcs/${encodeURIComponent(name)}`),

  applyPVCYAML: (clusterId: string, namespace: string, name: string, yaml: string) =>
    apiClient.put<PVCDetail>(
      `${nsBase(clusterId, namespace)}/pvcs/${encodeURIComponent(name)}/yaml`,
      { yaml },
      { skipGlobalError: true },
    ),

  deletePVC: (clusterId: string, namespace: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(
      `${nsBase(clusterId, namespace)}/pvcs/${encodeURIComponent(name)}`,
      { skipGlobalError: true },
    ),

  listStorageClasses: (
    clusterId: string,
    params: { page?: number; page_size?: number; search?: string } = {},
  ) =>
    apiClient.get<Page<StorageClassItem>>(
      `/clusters/${clusterId}/storageclasses`,
      { params },
    ),

  getStorageClass: (clusterId: string, name: string) =>
    apiClient.get<StorageClassDetail>(
      `/clusters/${clusterId}/storageclasses/${encodeURIComponent(name)}`,
    ),

  applyStorageClassYAML: (clusterId: string, name: string, yaml: string) =>
    apiClient.put<StorageClassDetail>(
      `/clusters/${clusterId}/storageclasses/${encodeURIComponent(name)}/yaml`,
      { yaml },
      { skipGlobalError: true },
    ),

  deleteStorageClass: (clusterId: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(
      `/clusters/${clusterId}/storageclasses/${encodeURIComponent(name)}`,
      { skipGlobalError: true },
    ),
};
