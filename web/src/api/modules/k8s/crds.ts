import { apiClient } from '@/api/client';
import type { Page } from '@/api/modules/rbac';
import type {
  CRDItem,
  CustomObjectDetail,
  CustomObjectItem,
  WorkloadTopology,
} from './types';

export const crdsApi = {
  listCRDs: (
    clusterId: string,
    params: { page?: number; page_size?: number; q?: string; group?: string; scope?: string } = {},
  ) =>
    apiClient.get<Page<CRDItem>>(`/clusters/${clusterId}/crds`, { params }),

  listCustomObjects: (
    clusterId: string,
    crdName: string,
    params: { page?: number; page_size?: number; namespace?: string; version?: string; q?: string } = {},
  ) =>
    apiClient.get<Page<CustomObjectItem>>(
      `/clusters/${clusterId}/crds/${encodeURIComponent(crdName)}/objects`,
      { params },
    ),

  getCustomObject: (
    clusterId: string,
    crdName: string,
    objectName: string,
    params: { namespace?: string; version?: string } = {},
  ) =>
    apiClient.get<CustomObjectDetail>(
      `/clusters/${clusterId}/crds/${encodeURIComponent(crdName)}/objects/${encodeURIComponent(objectName)}`,
      { params },
    ),

  getCustomObjectTopology: (
    clusterId: string,
    crdName: string,
    objectName: string,
    params: { namespace?: string; version?: string } = {},
  ) =>
    apiClient.get<WorkloadTopology>(
      `/clusters/${clusterId}/crds/${encodeURIComponent(crdName)}/objects/${encodeURIComponent(objectName)}/topology`,
      { params },
    ),

  applyCustomObjectYAML: (
    clusterId: string,
    crdName: string,
    objectName: string,
    yaml: string,
    params: { namespace?: string; version?: string } = {},
  ) =>
    apiClient.put<CustomObjectDetail>(
      `/clusters/${clusterId}/crds/${encodeURIComponent(crdName)}/objects/${encodeURIComponent(objectName)}/yaml`,
      { yaml },
      { params, skipGlobalError: true },
    ),

  deleteCustomObject: (
    clusterId: string,
    crdName: string,
    objectName: string,
    params: { namespace?: string; version?: string } = {},
  ) =>
    apiClient.delete<{ deleted: boolean }>(
      `/clusters/${clusterId}/crds/${encodeURIComponent(crdName)}/objects/${encodeURIComponent(objectName)}`,
      { params, skipGlobalError: true },
    ),
};
