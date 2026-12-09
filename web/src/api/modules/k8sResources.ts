import { apiClient, SKIP_ERR } from '@/api/client';
import type { Page } from '@/api/modules/rbac';
import type { RemoteFileListResult, RemoteFileUploadResult } from '@/api/modules/clusters';
import {
  enc, nsBase,
  type ApplyYAMLResult, type ConfigMapDetail, type ConfigMapItem, type CRDItem,
  type CustomObjectDetail, type CustomObjectItem, type DeploymentRevisionItem,
  type GatewayAPICapabilities, type GatewayClassDetail, type GatewayClassItem,
  type GatewayDetail, type GatewayItem, type HTTPRouteDetail, type HTTPRouteItem,
  type IngressDetail, type IngressItem, type K8sEventItem, type NodeMetricsSnapshot,
  type PodDetail, type PodItem, type PodLogsResult, type PodMetricsSnapshot,
  type PVCDetail, type PVCItem, type SecretDetail, type SecretItem, type SecretRevealResult,
  type ServiceDetail, type ServiceItem, type StorageClassDetail, type StorageClassItem,
  type WorkloadDetail, type WorkloadItem, type WorkloadKind, type WorkloadTopology,
} from './k8s/types';

export * from './k8s/types';

type ListParams = { page?: number; page_size?: number; search?: string; status?: string };
type CRDObjectParams = { namespace?: string; version?: string };

const nsCrud = <Item, Detail, P = ListParams>(seg: string) => ({
  list: (cid: string, ns: string, params: P = {} as P) =>
    apiClient.get<Page<Item>>(`${nsBase(cid, ns)}/${seg}`, { params }),
  get: (cid: string, ns: string, name: string) =>
    apiClient.get<Detail>(`${nsBase(cid, ns)}/${seg}/${enc(name)}`),
  applyYAML: (cid: string, ns: string, name: string, yaml: string) =>
    apiClient.put<Detail>(`${nsBase(cid, ns)}/${seg}/${enc(name)}/yaml`, { yaml }, SKIP_ERR),
  delete: (cid: string, ns: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(`${nsBase(cid, ns)}/${seg}/${enc(name)}`, SKIP_ERR),
});

const clusterCrud = <Item, Detail, P = ListParams>(seg: string) => ({
  list: (cid: string, params: P = {} as P) =>
    apiClient.get<Page<Item>>(`/clusters/${cid}/${seg}`, { params }),
  get: (cid: string, name: string) =>
    apiClient.get<Detail>(`/clusters/${cid}/${seg}/${enc(name)}`),
  applyYAML: (cid: string, name: string, yaml: string) =>
    apiClient.put<Detail>(`/clusters/${cid}/${seg}/${enc(name)}/yaml`, { yaml }, SKIP_ERR),
  delete: (cid: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(`/clusters/${cid}/${seg}/${enc(name)}`, SKIP_ERR),
});

const wlUrl = (cid: string, ns: string, kind: WorkloadKind, name?: string) =>
  `${nsBase(cid, ns)}/workloads/${kind}${name ? `/${enc(name)}` : ''}`;
const podUrl = (cid: string, ns: string, name: string) => `${nsBase(cid, ns)}/pods/${enc(name)}`;
const crdObjUrl = (cid: string, crd: string, obj?: string) =>
  `/clusters/${cid}/crds/${enc(crd)}/objects${obj ? `/${enc(obj)}` : ''}`;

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
  applyWorkloadYAML: (cid: string, ns: string, kind: WorkloadKind, name: string, yaml: string) =>
    apiClient.put<WorkloadDetail>(`${wlUrl(cid, ns, kind, name)}/yaml`, { yaml }, SKIP_ERR),
  deleteWorkload: (cid: string, ns: string, kind: WorkloadKind, name: string) =>
    apiClient.delete<{ deleted: boolean }>(wlUrl(cid, ns, kind, name), SKIP_ERR),
  applyClusterYAML: (cid: string, input: { yaml: string; default_namespace?: string; dry_run: boolean }) =>
    apiClient.post<ApplyYAMLResult>(`/clusters/${cid}/apply-yaml`, input, SKIP_ERR),
  listPods: (cid: string, ns: string, params: ListParams & { node?: string; label_selector?: string } = {}) =>
    apiClient.get<Page<PodItem>>(`${nsBase(cid, ns)}/pods`, { params }),
  getPod: (cid: string, ns: string, name: string) => apiClient.get<PodDetail>(podUrl(cid, ns, name)),
  getPodTopology: (cid: string, ns: string, name: string) =>
    apiClient.get<WorkloadTopology>(`${podUrl(cid, ns, name)}/topology`),
  deletePod: (cid: string, ns: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(podUrl(cid, ns, name), SKIP_ERR),
  getPodLogs: (cid: string, ns: string, name: string, params: { container?: string; tail_lines?: number; timestamps?: boolean; previous?: boolean } = {}) =>
    apiClient.get<PodLogsResult>(`${podUrl(cid, ns, name)}/logs`, { params }),
  listEvents: (cid: string, ns: string, params: { page?: number; page_size?: number; type?: string; involved_kind?: string; involved_name?: string; search?: string } = {}) =>
    apiClient.get<Page<K8sEventItem>>(`${nsBase(cid, ns)}/events`, { params }),
  getNodeMetrics: (cid: string) => apiClient.get<NodeMetricsSnapshot>(`/clusters/${cid}/metrics/nodes`, SKIP_ERR),
  getPodMetrics: (cid: string, ns: string) => apiClient.get<PodMetricsSnapshot>(`${nsBase(cid, ns)}/metrics/pods`, SKIP_ERR),
  listPodFiles: (cid: string, ns: string, name: string, container: string, path: string) =>
    apiClient.get<RemoteFileListResult>(`${podUrl(cid, ns, name)}/files`, { params: { container: container || undefined, path }, ...SKIP_ERR }),
  uploadPodFile: (cid: string, ns: string, name: string, container: string, destDir: string, file: File, onProgress?: (p: number) => void) =>
    apiClient.upload<RemoteFileUploadResult>(`${podUrl(cid, ns, name)}/files/upload`, { container, path: destDir }, file, onProgress),
  downloadPodFile: (cid: string, ns: string, name: string, container: string, path: string) =>
    apiClient.get<Blob>(`${podUrl(cid, ns, name)}/files/download`, { params: { container: container || undefined, path }, responseType: 'blob', ...SKIP_ERR }),
};

const svc = nsCrud<ServiceItem, ServiceDetail>('services');
const cm = nsCrud<ConfigMapItem, ConfigMapDetail>('configmaps');
const sec = nsCrud<SecretItem, SecretDetail>('secrets');

export const networkConfigApi = {
  listServices: svc.list, getService: svc.get, applyServiceYAML: svc.applyYAML, deleteService: svc.delete,
  listConfigMaps: cm.list, getConfigMap: cm.get, applyConfigMapYAML: cm.applyYAML, deleteConfigMap: cm.delete,
  updateConfigMapData: (cid: string, ns: string, name: string, data: Record<string, string>) =>
    apiClient.put<ConfigMapDetail>(`${nsBase(cid, ns)}/configmaps/${enc(name)}/data`, { data }, SKIP_ERR),
  listSecrets: sec.list, getSecretMasked: sec.get, applySecretYAML: sec.applyYAML, deleteSecret: sec.delete,
  revealSecret: (cid: string, ns: string, name: string) =>
    apiClient.post<SecretRevealResult>(`${nsBase(cid, ns)}/secrets/${enc(name)}/reveal`, undefined, SKIP_ERR),
  updateSecretData: (cid: string, ns: string, name: string, data: Record<string, string>) =>
    apiClient.put<SecretDetail>(`${nsBase(cid, ns)}/secrets/${enc(name)}/data`, { data }, SKIP_ERR),
};

const ing = nsCrud<IngressItem, IngressDetail>('ingresses');
const pvc = nsCrud<PVCItem, PVCDetail>('pvcs');
const sc = clusterCrud<StorageClassItem, StorageClassDetail>('storageclasses');

export const storageIngressApi = {
  listIngresses: ing.list, getIngress: ing.get, applyIngressYAML: ing.applyYAML, deleteIngress: ing.delete,
  listPVCs: pvc.list, getPVC: pvc.get, applyPVCYAML: pvc.applyYAML, deletePVC: pvc.delete,
  listStorageClasses: sc.list, getStorageClass: sc.get, applyStorageClassYAML: sc.applyYAML, deleteStorageClass: sc.delete,
};

const gc = clusterCrud<GatewayClassItem, GatewayClassDetail>('gatewayclasses');
const gw = nsCrud<GatewayItem, GatewayDetail>('gateways');
const hr = nsCrud<HTTPRouteItem, HTTPRouteDetail>('httproutes');

export const gatewayApi = {
  getGatewayAPIStatus: (cid: string) => apiClient.get<GatewayAPICapabilities>(`/clusters/${cid}/gateway-api/status`, SKIP_ERR),
  listGatewayClasses: gc.list, getGatewayClass: gc.get, applyGatewayClassYAML: gc.applyYAML, deleteGatewayClass: gc.delete,
  listGateways: gw.list, getGateway: gw.get, applyGatewayYAML: gw.applyYAML, deleteGateway: gw.delete,
  listHTTPRoutes: hr.list, getHTTPRoute: hr.get, applyHTTPRouteYAML: hr.applyYAML, deleteHTTPRoute: hr.delete,
};

export const crdsApi = {
  listCRDs: (cid: string, params: { page?: number; page_size?: number; q?: string; group?: string; scope?: string } = {}) =>
    apiClient.get<Page<CRDItem>>(`/clusters/${cid}/crds`, { params }),
  listCustomObjects: (cid: string, crd: string, params: { page?: number; page_size?: number; namespace?: string; version?: string; q?: string } = {}) =>
    apiClient.get<Page<CustomObjectItem>>(crdObjUrl(cid, crd), { params }),
  getCustomObject: (cid: string, crd: string, obj: string, params: CRDObjectParams = {}) =>
    apiClient.get<CustomObjectDetail>(crdObjUrl(cid, crd, obj), { params }),
  getCustomObjectTopology: (cid: string, crd: string, obj: string, params: CRDObjectParams = {}) =>
    apiClient.get<WorkloadTopology>(`${crdObjUrl(cid, crd, obj)}/topology`, { params }),
  applyCustomObjectYAML: (cid: string, crd: string, obj: string, yaml: string, params: CRDObjectParams = {}) =>
    apiClient.put<CustomObjectDetail>(`${crdObjUrl(cid, crd, obj)}/yaml`, { yaml }, { params, ...SKIP_ERR }),
  deleteCustomObject: (cid: string, crd: string, obj: string, params: CRDObjectParams = {}) =>
    apiClient.delete<{ deleted: boolean }>(crdObjUrl(cid, crd, obj), { params, ...SKIP_ERR }),
};

export const k8sResourcesApi = {
  ...workloadsApi,
  ...networkConfigApi,
  ...storageIngressApi,
  ...gatewayApi,
  ...crdsApi,
};
