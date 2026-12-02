import { apiClient } from '@/api/client';
import type { Page } from '@/api/modules/rbac';
import type { RemoteFileListResult, RemoteFileUploadResult } from '@/api/modules/clusters';

export type WorkloadKind = 'deployments' | 'statefulsets' | 'daemonsets' | 'jobs' | 'cronjobs';

export interface WorkloadContainerSpec {
  name: string;
  image: string;
  ports: string[];
  init?: boolean;
  cpu_request?: string;
  cpu_limit?: string;
  memory_request?: string;
  memory_limit?: string;
}

export interface K8sCondition {
  type: string;
  status: string;
  reason?: string;
  message?: string;
}

export interface WorkloadItem {
  kind: WorkloadKind;
  name: string;
  namespace: string;
  status: string;
  desired_replicas: number;
  ready_replicas: number;
  updated_replicas: number;
  available_replicas: number;
  images: string[];
  labels: Record<string, string>;
  selector: string;
  strategy: string;
  service_name?: string;
  paused?: boolean;
  restarted_at?: string;
  schedule?: string;
  concurrency_policy?: string;
  active_jobs?: number;
  succeeded?: number;
  failed?: number;
  start_time?: string;
  completion_time?: string;
  last_schedule_time?: string;
  last_successful_time?: string;
  created_at: string;
}

export interface WorkloadDetail extends WorkloadItem {
  annotations: Record<string, string>;
  containers: WorkloadContainerSpec[];
  conditions: K8sCondition[];
  yaml: string;
}

export interface DeploymentRevisionItem {
  revision: number;
  replica_set: string;
  images: string[];
  replicas: number;
  ready: number;
  current: boolean;
  change_cause?: string;
  created_at: string;
}

export interface PodContainerStatus {
  name: string;
  image: string;
  ready: boolean;
  restart_count: number;
  state: string;
  reason?: string;
  message?: string;
  init?: boolean;
  cpu_request_milli?: number;
  cpu_limit_milli?: number;
  memory_request_bytes?: number;
  memory_limit_bytes?: number;
}

export interface PodItem {
  name: string;
  namespace: string;
  status: string;
  phase: string;
  ready_containers: number;
  total_containers: number;
  restarts: number;
  pod_ip: string;
  host_ip: string;
  node_name: string;
  qos_class: string;
  owner_kind?: string;
  owner_name?: string;
  cpu_request_milli?: number;
  cpu_limit_milli?: number;
  memory_request_bytes?: number;
  memory_limit_bytes?: number;
  containers: PodContainerStatus[];
  labels: Record<string, string>;
  created_at: string;
}

export interface PodDetail extends PodItem {
  annotations: Record<string, string>;
  conditions: K8sCondition[];
  reason?: string;
  message?: string;
  yaml: string;
}

export interface PodLogsResult {
  pod_name: string;
  namespace: string;
  container: string;
  tail_lines: number;
  truncated: boolean;
  content: string;
}

export interface K8sEventItem {
  name: string;
  namespace: string;
  type: string;
  reason: string;
  message: string;
  count: number;
  source: string;
  involved_kind: string;
  involved_name: string;
  first_seen: string;
  last_seen: string;
}

export interface ServicePortItem {
  name?: string;
  protocol: string;
  port: number;
  target_port: string;
  node_port?: number;
}

export interface ServiceEndpointAddress {
  ip: string;
  node_name?: string;
  pod_name?: string;
  ready: boolean;
}

export interface ServiceItem {
  name: string;
  namespace: string;
  type: string;
  cluster_ip: string;
  external_ips: string[];
  ports: ServicePortItem[];
  selector: Record<string, string>;
  labels: Record<string, string>;
  created_at: string;
}

export interface ServiceDetail extends ServiceItem {
  session_affinity: string;
  annotations: Record<string, string>;
  endpoints: ServiceEndpointAddress[];
  yaml: string;
}

export interface ConfigMapItem {
  name: string;
  namespace: string;
  keys: string[];
  binary_keys: string[];
  data_count: number;
  immutable: boolean;
  labels: Record<string, string>;
  created_at: string;
}

export interface ConfigMapDetail extends ConfigMapItem {
  annotations: Record<string, string>;
  data: Record<string, string>;
  yaml: string;
}

export interface SecretItem {
  name: string;
  namespace: string;
  type: string;
  keys: string[];
  data_count: number;
  immutable: boolean;
  labels: Record<string, string>;
  created_at: string;
}

export interface SecretDetail extends SecretItem {
  annotations: Record<string, string>;
  yaml: string;
}

export interface SecretRevealEntry {
  key: string;
  value: string;
  binary: boolean;
}

export interface SecretRevealResult {
  name: string;
  namespace: string;
  type: string;
  entries: SecretRevealEntry[];
}

export interface IngressRuleItem {
  host: string;
  path: string;
  path_type: string;
  service_name: string;
  service_port: string;
}

export interface IngressItem {
  name: string;
  namespace: string;
  ingress_class: string;
  hosts: string[];
  addresses: string[];
  tls: boolean;
  rules: IngressRuleItem[];
  labels: Record<string, string>;
  created_at: string;
}

export interface IngressDetail extends IngressItem {
  tls_hosts: string[];
  annotations: Record<string, string>;
  yaml: string;
}

export interface PVCItem {
  name: string;
  namespace: string;
  status: string;
  volume_name: string;
  storage_class: string;
  capacity: string;
  access_modes: string[];
  volume_mode: string;
  mounted_by: string[];
  labels: Record<string, string>;
  created_at: string;
}

export interface PVCDetail extends PVCItem {
  annotations: Record<string, string>;
  yaml: string;
}

export interface StorageClassItem {
  name: string;
  provisioner: string;
  reclaim_policy: string;
  volume_binding_mode: string;
  allow_volume_expansion: boolean;
  is_default: boolean;
  labels: Record<string, string>;
  created_at: string;
}

export interface StorageClassDetail extends StorageClassItem {
  parameters: Record<string, string>;
  mount_options: string[];
  annotations: Record<string, string>;
  yaml: string;
}

export interface ApplyYAMLItemResult {
  api_version: string;
  kind: string;
  namespace?: string;
  name: string;
  action: string;
}

export interface ApplyYAMLResult {
  dry_run: boolean;
  items: ApplyYAMLItemResult[];
}

export interface CRDItem {
  name: string;
  group: string;
  kind: string;
  plural: string;
  scope: string;
  preferred_version: string;
  versions: string[];
  short_names: string[];
  categories: string[];
  established: boolean;
  created_at: string;
}

export interface CustomObjectItem {
  name: string;
  namespace?: string;
  api_version: string;
  kind: string;
  status?: string;
  labels: Record<string, string>;
  created_at: string;
}

export interface CustomObjectDetail extends CustomObjectItem {
  annotations: Record<string, string>;
  yaml: string;
}

export interface NodeUsageMetric {
  name: string;
  cpu_milli: number;
  memory_bytes: number;
  timestamp: string;
  window?: string;
}

export interface NodeMetricsSnapshot {
  available: boolean;
  items: Record<string, NodeUsageMetric>;
}

export interface ContainerUsageMetric {
  name: string;
  cpu_milli: number;
  memory_bytes: number;
}

export interface PodUsageMetric {
  name: string;
  namespace: string;
  cpu_milli: number;
  memory_bytes: number;
  containers: ContainerUsageMetric[];
  timestamp: string;
}

export interface PodMetricsSnapshot {
  available: boolean;
  items: Record<string, PodUsageMetric>;
}

export interface TopologyNode {
  id: string;
  kind: string;
  name: string;
  namespace?: string;
  status: 'healthy' | 'warning' | 'error' | 'neutral' | string;
  subtitle?: string;
  layer: number;
  crd_name?: string;
  crd_version?: string;
}

export interface TopologyEdge {
  source: string;
  target: string;
  label?: string;
}

export interface WorkloadTopology {
  root_id: string;
  nodes: TopologyNode[];
  edges: TopologyEdge[];
}

function nsBase(clusterId: string, namespace: string) {
  return `/clusters/${clusterId}/namespaces/${encodeURIComponent(namespace)}`;
}

export const k8sResourcesApi = {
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
