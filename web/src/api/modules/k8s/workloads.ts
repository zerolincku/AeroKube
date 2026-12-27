import { apiClient, LONG_OP_TIMEOUT, SKIP_ERR, TRANSFER_TIMEOUT } from '@/api/client';
import type { Page } from '@/api/modules/rbac';
import type { RemoteFileListResult, RemoteFileUploadResult } from '@/api/modules/clusters';
import {
  enc, nsBase, nsCrud, toYamlBody,
  type ApplyYAMLResult, type DeploymentRevisionItem, type K8sEventItem, type ListParams,
  type NodeMetricsSnapshot, type PodDetail, type PodItem, type PodLogsResult,
  type PodMetricsSnapshot, type ResourceYAMLInput, type WorkloadDetail, type WorkloadItem,
  type WorkloadKind, type WorkloadTopology,
} from './types';
import type {
  EphemeralContainerInput, HPADetail, HPAItem, JobCleanupInput, JobCleanupResult,
  PDBDetail, PDBItem, PodEvictResult, PortForwardHTTPInput, PortForwardHTTPResponse,
  QuickUpdateWorkloadInput, RemoteFileActionResult, RemoteFileContent, ReplicaSetDetail,
  ReplicaSetItem, WorkloadLogsQuery, WorkloadLogsResult,
} from './extendedTypes';

const wlUrl = (cid: string, ns: string, kind: WorkloadKind, name?: string) =>
  `${nsBase(cid, ns)}/workloads/${kind}${name ? `/${enc(name)}` : ''}`;
const podUrl = (cid: string, ns: string, name: string) => `${nsBase(cid, ns)}/pods/${enc(name)}`;

export type PodLogsQueryParams = {
  container?: string;
  tail_lines?: number;
  timestamps?: boolean;
  previous?: boolean;
  since_seconds?: number;
};

export type PodListQueryParams = ListParams & { node?: string; label_selector?: string };
export type EventListQueryParams = {
  page?: number;
  page_size?: number;
  type?: string;
  involved_kind?: string;
  involved_name?: string;
  search?: string;
  sort_by?: string;
  sort_order?: 'asc' | 'desc';
};

const hpa = nsCrud<HPAItem, HPADetail>('hpas');
const pdb = nsCrud<PDBItem, PDBDetail>('pdbs');
const rs = nsCrud<ReplicaSetItem, ReplicaSetDetail>('replicasets');

export const workloadsApi = {
  listWorkloads: (cid: string, ns: string, kind: WorkloadKind, params: ListParams = {}) =>
    apiClient.get<Page<WorkloadItem>>(wlUrl(cid, ns, kind), { params }),
  getWorkload: (cid: string, ns: string, kind: WorkloadKind, name: string) =>
    apiClient.get<WorkloadDetail>(wlUrl(cid, ns, kind, name)),
  getWorkloadTopology: (cid: string, ns: string, kind: WorkloadKind, name: string) =>
    apiClient.get<WorkloadTopology>(`${wlUrl(cid, ns, kind, name)}/topology`),
  scaleWorkload: (cid: string, ns: string, kind: WorkloadKind, name: string, replicas: number) =>
    apiClient.put<WorkloadItem>(`${wlUrl(cid, ns, kind, name)}/scale`, { replicas }, SKIP_ERR),
  restartWorkload: (cid: string, ns: string, kind: WorkloadKind, name: string) =>
    apiClient.post<WorkloadItem>(`${wlUrl(cid, ns, kind, name)}/restart`, undefined, SKIP_ERR),
  triggerCronJob: (cid: string, ns: string, name: string) =>
    apiClient.post<WorkloadItem>(`${wlUrl(cid, ns, 'cronjobs', name)}/trigger`, undefined, SKIP_ERR),
  setWorkloadSuspended: (cid: string, ns: string, kind: WorkloadKind, name: string, suspended: boolean) =>
    apiClient.put<WorkloadItem>(`${wlUrl(cid, ns, kind, name)}/suspend`, { suspended }, SKIP_ERR),
  listDeploymentRevisions: (cid: string, ns: string, name: string) =>
    apiClient.get<{ items: DeploymentRevisionItem[] }>(`${wlUrl(cid, ns, 'deployments', name)}/revisions`),
  rollbackDeployment: (cid: string, ns: string, name: string, revision: number) =>
    apiClient.post<WorkloadItem>(`${wlUrl(cid, ns, 'deployments', name)}/rollback`, { revision }, SKIP_ERR),
  listWorkloadRevisions: (cid: string, ns: string, kind: WorkloadKind, name: string) =>
    apiClient.get<{ items: DeploymentRevisionItem[] }>(`${wlUrl(cid, ns, kind, name)}/revisions`),
  rollbackWorkload: (cid: string, ns: string, kind: WorkloadKind, name: string, revision: number) =>
    apiClient.post<WorkloadItem>(`${wlUrl(cid, ns, kind, name)}/rollback`, { revision }, SKIP_ERR),
  applyWorkloadYAML: (cid: string, ns: string, kind: WorkloadKind, name: string, yaml: string | ResourceYAMLInput, dryRun?: boolean) =>
    apiClient.put<WorkloadDetail>(`${wlUrl(cid, ns, kind, name)}/yaml`, toYamlBody(yaml, dryRun), SKIP_ERR),
  deleteWorkload: (cid: string, ns: string, kind: WorkloadKind, name: string) =>
    apiClient.delete<{ deleted: boolean }>(wlUrl(cid, ns, kind, name), SKIP_ERR),
  applyClusterYAML: (cid: string, input: { yaml: string; default_namespace?: string; dry_run: boolean }) =>
    apiClient.post<ApplyYAMLResult>(`/clusters/${cid}/apply-yaml`, input, { ...SKIP_ERR, timeout: LONG_OP_TIMEOUT }),

  // R3.4 Workload server-side associations & quick ops
  listWorkloadPods: (cid: string, ns: string, kind: WorkloadKind, name: string, params: PodListQueryParams = {}) =>
    apiClient.get<Page<PodItem>>(`${wlUrl(cid, ns, kind, name)}/pods`, { params }),
  listWorkloadEvents: (cid: string, ns: string, kind: WorkloadKind, name: string, params: EventListQueryParams = {}) =>
    apiClient.get<Page<K8sEventItem>>(`${wlUrl(cid, ns, kind, name)}/events`, { params }),
  listCronJobJobs: (cid: string, ns: string, name: string, params: ListParams = {}) =>
    apiClient.get<Page<WorkloadItem>>(`${wlUrl(cid, ns, 'cronjobs', name)}/jobs`, { params }),
  rerunJob: (cid: string, ns: string, name: string) =>
    apiClient.post<WorkloadItem>(`${wlUrl(cid, ns, 'jobs', name)}/rerun`, undefined, SKIP_ERR),
  cleanupJobs: (cid: string, ns: string, input: JobCleanupInput = {}) =>
    apiClient.post<JobCleanupResult>(`${nsBase(cid, ns)}/jobs/cleanup`, input, SKIP_ERR),
  quickUpdateWorkload: (cid: string, ns: string, kind: WorkloadKind, name: string, input: QuickUpdateWorkloadInput) =>
    apiClient.patch<WorkloadDetail>(`${wlUrl(cid, ns, kind, name)}/quick-update`, input, SKIP_ERR),
  getWorkloadLogs: (cid: string, ns: string, kind: WorkloadKind, name: string, params: WorkloadLogsQuery = {}) =>
    apiClient.get<WorkloadLogsResult>(`${wlUrl(cid, ns, kind, name)}/logs`, { params }),

  // Pods & Day-2 ops
  listPods: (cid: string, ns: string, params: PodListQueryParams = {}) =>
    apiClient.get<Page<PodItem>>(`${nsBase(cid, ns)}/pods`, { params }),
  getPod: (cid: string, ns: string, name: string) => apiClient.get<PodDetail>(podUrl(cid, ns, name)),
  getPodTopology: (cid: string, ns: string, name: string) =>
    apiClient.get<WorkloadTopology>(`${podUrl(cid, ns, name)}/topology`),
  deletePod: (cid: string, ns: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(podUrl(cid, ns, name), SKIP_ERR),
  evictPod: (cid: string, ns: string, name: string) =>
    apiClient.post<PodEvictResult>(`${podUrl(cid, ns, name)}/evict`, undefined, SKIP_ERR),
  forceDeletePod: (cid: string, ns: string, name: string) =>
    apiClient.post<{ deleted: boolean }>(`${podUrl(cid, ns, name)}/force-delete`, undefined, SKIP_ERR),
  createPodEphemeralContainer: (cid: string, ns: string, name: string, input: EphemeralContainerInput) =>
    apiClient.post<PodDetail>(`${podUrl(cid, ns, name)}/ephemeral-containers`, input, SKIP_ERR),
  probePodPortForwardHTTP: (cid: string, ns: string, name: string, input: PortForwardHTTPInput) =>
    apiClient.post<PortForwardHTTPResponse>(`${podUrl(cid, ns, name)}/port-forward/http`, input, SKIP_ERR),
  portForwardPodWsPath: (cid: string, ns: string, name: string, port: number) =>
    `/api/v1${podUrl(cid, ns, name)}/port-forward?port=${encodeURIComponent(String(port))}`,

  // Logs & Events & Metrics
  getPodLogs: (cid: string, ns: string, name: string, params: PodLogsQueryParams = {}) =>
    apiClient.get<PodLogsResult>(`${podUrl(cid, ns, name)}/logs`, { params }),
  downloadPodLogs: (cid: string, ns: string, name: string, params: PodLogsQueryParams = {}) =>
    apiClient.get<Blob>(`${podUrl(cid, ns, name)}/logs/download`, { params, responseType: 'blob', timeout: TRANSFER_TIMEOUT, ...SKIP_ERR }),
  listEvents: (cid: string, ns: string, params: EventListQueryParams = {}) =>
    apiClient.get<Page<K8sEventItem>>(`${nsBase(cid, ns)}/events`, { params }),
  getNodeMetrics: (cid: string) => apiClient.get<NodeMetricsSnapshot>(`/clusters/${cid}/metrics/nodes`, SKIP_ERR),
  getPodMetrics: (cid: string, ns: string) => apiClient.get<PodMetricsSnapshot>(`${nsBase(cid, ns)}/metrics/pods`, SKIP_ERR),

  // Pod container files
  listPodFiles: (cid: string, ns: string, name: string, container: string, path: string) =>
    apiClient.get<RemoteFileListResult>(`${podUrl(cid, ns, name)}/files`, { params: { container: container || undefined, path }, ...SKIP_ERR }),
  uploadPodFile: (cid: string, ns: string, name: string, container: string, destDir: string, file: File, onProgress?: (p: number) => void) =>
    apiClient.upload<RemoteFileUploadResult>(`${podUrl(cid, ns, name)}/files/upload`, { container, path: destDir }, file, onProgress),
  downloadPodFile: (cid: string, ns: string, name: string, container: string, path: string) =>
    apiClient.get<Blob>(`${podUrl(cid, ns, name)}/files/download`, { params: { container: container || undefined, path }, responseType: 'blob', timeout: TRANSFER_TIMEOUT, ...SKIP_ERR }),
  mkdirPodFile: (cid: string, ns: string, name: string, container: string, path: string) =>
    apiClient.post<RemoteFileActionResult>(`${podUrl(cid, ns, name)}/files/mkdir`, { path, container: container || undefined }, SKIP_ERR),
  deletePodFile: (cid: string, ns: string, name: string, container: string, path: string) =>
    apiClient.delete<{ deleted: boolean }>(`${podUrl(cid, ns, name)}/files`, { params: { container: container || undefined, path }, ...SKIP_ERR }),
  renamePodFile: (cid: string, ns: string, name: string, container: string, oldPath: string, newPath: string) =>
    apiClient.post<RemoteFileActionResult>(`${podUrl(cid, ns, name)}/files/rename`, { old_path: oldPath, new_path: newPath, container: container || undefined }, SKIP_ERR),
  readPodFile: (cid: string, ns: string, name: string, container: string, path: string) =>
    apiClient.get<RemoteFileContent>(`${podUrl(cid, ns, name)}/files/read`, { params: { container: container || undefined, path }, ...SKIP_ERR }),
  writePodFile: (cid: string, ns: string, name: string, container: string, path: string, content: string) =>
    apiClient.put<RemoteFileContent>(`${podUrl(cid, ns, name)}/files/write`, { path, content, container: container || undefined }, SKIP_ERR),
  archivePodDownloadUrl: (cid: string, ns: string, name: string, container: string, path: string) => {
    const qs = new URLSearchParams({ path });
    if (container) qs.set('container', container);
    return `/api/v1${podUrl(cid, ns, name)}/files/archive?${qs.toString()}`;
  },
  downloadPodArchive: (cid: string, ns: string, name: string, container: string, path: string) =>
    apiClient.get<Blob>(`${podUrl(cid, ns, name)}/files/archive`, { params: { container: container || undefined, path }, responseType: 'blob', timeout: TRANSFER_TIMEOUT, ...SKIP_ERR }),

  // R4.3 HPA & PDB & R4.6 ReplicaSet
  listHPAs: hpa.list,
  getHPA: hpa.get,
  applyHPAYAML: hpa.applyYAML,
  deleteHPA: hpa.delete,
  listPDBs: pdb.list,
  getPDB: pdb.get,
  applyPDBYAML: pdb.applyYAML,
  deletePDB: pdb.delete,
  listReplicaSets: rs.list,
  getReplicaSet: rs.get,
  applyReplicaSetYAML: rs.applyYAML,
  deleteReplicaSet: rs.delete,
};
