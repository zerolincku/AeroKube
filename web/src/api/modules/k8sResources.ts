import { apiClient } from '@/api/client';
import type { Page } from '@/api/modules/rbac';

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

export interface PodContainerStatus {
  name: string;
  image: string;
  ready: boolean;
  restart_count: number;
  state: string;
  reason?: string;
  message?: string;
  init?: boolean;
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
};
