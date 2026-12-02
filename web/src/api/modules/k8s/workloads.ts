import { apiClient } from '@/api/client';
import type { Page } from '@/api/modules/rbac';
import type { RemoteFileListResult, RemoteFileUploadResult } from '@/api/modules/clusters';
import {
  nsBase,
  type ApplyYAMLResult,
  type DeploymentRevisionItem,
  type K8sEventItem,
  type NodeMetricsSnapshot,
  type PodDetail,
  type PodItem,
  type PodLogsResult,
  type PodMetricsSnapshot,
  type WorkloadDetail,
  type WorkloadItem,
  type WorkloadKind,
  type WorkloadTopology,
} from './types';

export const workloadsApi = {
  listWorkloads: (
    clusterId: string,
    namespace: string,
    kind: WorkloadKind,
    params: { page?: number; page_size?: number; search?: string; status?: string } = {},
  ) =>
    apiClient.get<Page<WorkloadItem>>(
      `${nsBase(clusterId, namespace)}/workloads/${kind}`,
      { params },
    ),

  getWorkload: (clusterId: string, namespace: string, kind: WorkloadKind, name: string) =>
    apiClient.get<WorkloadDetail>(
      `${nsBase(clusterId, namespace)}/workloads/${kind}/${encodeURIComponent(name)}`,
    ),

  getWorkloadTopology: (clusterId: string, namespace: string, kind: WorkloadKind, name: string) =>
    apiClient.get<WorkloadTopology>(
      `${nsBase(clusterId, namespace)}/workloads/${kind}/${encodeURIComponent(name)}/topology`,
    ),

  scaleWorkload: (
    clusterId: string,
    namespace: string,
    kind: WorkloadKind,
    name: string,
    replicas: number,
  ) =>
    apiClient.put<WorkloadItem>(
      `${nsBase(clusterId, namespace)}/workloads/${kind}/${encodeURIComponent(name)}/scale`,
      { replicas },
      { skipGlobalError: true },
    ),

  restartWorkload: (clusterId: string, namespace: string, kind: WorkloadKind, name: string) =>
    apiClient.post<WorkloadItem>(
      `${nsBase(clusterId, namespace)}/workloads/${kind}/${encodeURIComponent(name)}/restart`,
      undefined,
      { skipGlobalError: true },
    ),

  triggerCronJob: (clusterId: string, namespace: string, name: string) =>
    apiClient.post<WorkloadItem>(
      `${nsBase(clusterId, namespace)}/workloads/cronjobs/${encodeURIComponent(name)}/trigger`,
      undefined,
      { skipGlobalError: true },
    ),

  setWorkloadSuspended: (
    clusterId: string,
    namespace: string,
    kind: WorkloadKind,
    name: string,
    suspended: boolean,
  ) =>
    apiClient.put<WorkloadItem>(
      `${nsBase(clusterId, namespace)}/workloads/${kind}/${encodeURIComponent(name)}/suspend`,
      { suspended },
      { skipGlobalError: true },
    ),

  listDeploymentRevisions: (clusterId: string, namespace: string, name: string) =>
    apiClient.get<{ items: DeploymentRevisionItem[] }>(
      `${nsBase(clusterId, namespace)}/workloads/deployments/${encodeURIComponent(name)}/revisions`,
    ),

  rollbackDeployment: (
    clusterId: string,
    namespace: string,
    name: string,
    revision: number,
  ) =>
    apiClient.post<WorkloadItem>(
      `${nsBase(clusterId, namespace)}/workloads/deployments/${encodeURIComponent(name)}/rollback`,
      { revision },
      { skipGlobalError: true },
    ),

  applyWorkloadYAML: (
    clusterId: string,
    namespace: string,
    kind: WorkloadKind,
    name: string,
    yaml: string,
  ) =>
    apiClient.put<WorkloadDetail>(
      `${nsBase(clusterId, namespace)}/workloads/${kind}/${encodeURIComponent(name)}/yaml`,
      { yaml },
      { skipGlobalError: true },
    ),

  deleteWorkload: (
    clusterId: string,
    namespace: string,
    kind: WorkloadKind,
    name: string,
  ) =>
    apiClient.delete<{ deleted: boolean }>(
      `${nsBase(clusterId, namespace)}/workloads/${kind}/${encodeURIComponent(name)}`,
      { skipGlobalError: true },
    ),

  applyClusterYAML: (
    clusterId: string,
    input: { yaml: string; default_namespace?: string; dry_run: boolean },
  ) =>
    apiClient.post<ApplyYAMLResult>(
      `/clusters/${clusterId}/apply-yaml`,
      input,
      { skipGlobalError: true },
    ),

  listPods: (
    clusterId: string,
    namespace: string,
    params: {
      page?: number;
      page_size?: number;
      search?: string;
      status?: string;
      node?: string;
      label_selector?: string;
    } = {},
  ) =>
    apiClient.get<Page<PodItem>>(`${nsBase(clusterId, namespace)}/pods`, { params }),

  getPod: (clusterId: string, namespace: string, podName: string) =>
    apiClient.get<PodDetail>(
      `${nsBase(clusterId, namespace)}/pods/${encodeURIComponent(podName)}`,
    ),

  getPodTopology: (clusterId: string, namespace: string, podName: string) =>
    apiClient.get<WorkloadTopology>(
      `${nsBase(clusterId, namespace)}/pods/${encodeURIComponent(podName)}/topology`,
    ),

  deletePod: (clusterId: string, namespace: string, podName: string) =>
    apiClient.delete<{ deleted: boolean }>(
      `${nsBase(clusterId, namespace)}/pods/${encodeURIComponent(podName)}`,
      { skipGlobalError: true },
    ),

  getPodLogs: (
    clusterId: string,
    namespace: string,
    podName: string,
    params: {
      container?: string;
      tail_lines?: number;
      timestamps?: boolean;
      previous?: boolean;
    } = {},
  ) =>
    apiClient.get<PodLogsResult>(
      `${nsBase(clusterId, namespace)}/pods/${encodeURIComponent(podName)}/logs`,
      { params },
    ),

  listEvents: (
    clusterId: string,
    namespace: string,
    params: {
      page?: number;
      page_size?: number;
      type?: string;
      involved_kind?: string;
      involved_name?: string;
      search?: string;
    } = {},
  ) =>
    apiClient.get<Page<K8sEventItem>>(`${nsBase(clusterId, namespace)}/events`, { params }),

  getNodeMetrics: (clusterId: string) =>
    apiClient.get<NodeMetricsSnapshot>(`/clusters/${clusterId}/metrics/nodes`, {
      skipGlobalError: true,
    }),

  getPodMetrics: (clusterId: string, namespace: string) =>
    apiClient.get<PodMetricsSnapshot>(`${nsBase(clusterId, namespace)}/metrics/pods`, {
      skipGlobalError: true,
    }),

  listPodFiles: (
    clusterId: string,
    namespace: string,
    podName: string,
    container: string,
    dirPath: string,
  ) =>
    apiClient.get<RemoteFileListResult>(
      `${nsBase(clusterId, namespace)}/pods/${encodeURIComponent(podName)}/files`,
      { params: { container: container || undefined, path: dirPath }, skipGlobalError: true },
    ),

  uploadPodFile: (
    clusterId: string,
    namespace: string,
    podName: string,
    container: string,
    destDir: string,
    file: File,
    onProgress?: (percent: number) => void,
  ) => {
    const form = new FormData();
    if (container) form.append('container', container);
    form.append('path', destDir);
    form.append('file', file);
    return apiClient.post<RemoteFileUploadResult>(
      `${nsBase(clusterId, namespace)}/pods/${encodeURIComponent(podName)}/files/upload`,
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

  downloadPodFile: (
    clusterId: string,
    namespace: string,
    podName: string,
    container: string,
    filePath: string,
  ) =>
    apiClient.get<Blob>(
      `${nsBase(clusterId, namespace)}/pods/${encodeURIComponent(podName)}/files/download`,
      {
        params: { container: container || undefined, path: filePath },
        responseType: 'blob',
        skipGlobalError: true,
      },
    ),
};
