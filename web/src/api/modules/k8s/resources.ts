import { apiClient, SKIP_ERR } from '@/api/client';
import type { Page } from '@/api/modules/rbac';
import {
  clusterCrud, enc, nsBase, nsCrud, toYamlBody,
  type ConfigMapDetail, type ConfigMapItem, type CRDDetail, type CRDItem,
  type CustomObjectDetail, type CustomObjectItem, type GatewayAPICapabilities,
  type GatewayClassDetail, type GatewayClassItem, type GatewayDetail, type GatewayItem,
  type HTTPRouteDetail, type HTTPRouteItem, type IngressDetail, type IngressItem,
  type ListParams, type PVCDetail, type PVCItem, type ResourceYAMLInput,
  type SecretDetail, type SecretItem, type SecretRevealResult, type ServiceDetail,
  type ServiceItem, type StorageClassDetail, type StorageClassItem, type WorkloadTopology,
} from './types';
import type {
  BackendTLSPolicyDetail, BackendTLSPolicyItem, CSIDriverDetail, CSIDriverItem,
  EndpointSliceDetail, EndpointSliceItem, GRPCRouteDetail, GRPCRouteItem,
  IngressClassDetail, IngressClassItem, K8sLimitRangeDetail, K8sLimitRangeItem,
  NetworkPolicyDetail, NetworkPolicyItem, PVDetail, PVItem, ReferenceGrantDetail,
  ReferenceGrantItem, ResourceQuotaDetail, ResourceQuotaItem, ResourceReferencesResult,
  TCPRouteDetail, TCPRouteItem, TLSRouteDetail, TLSRouteItem,
  VolumeSnapshotClassDetail, VolumeSnapshotClassItem, VolumeSnapshotDetail,
  VolumeSnapshotItem, VolumeSnapshotStatus,
} from './extendedTypes';

type CRDObjectParams = { namespace?: string; version?: string };

const svc = nsCrud<ServiceItem, ServiceDetail>('services');
const cm = nsCrud<ConfigMapItem, ConfigMapDetail>('configmaps');
const sec = nsCrud<SecretItem, SecretDetail>('secrets');

export const networkConfigApi = {
  listServices: svc.list,
  getService: svc.get,
  applyServiceYAML: svc.applyYAML,
  deleteService: svc.delete,
  listConfigMaps: cm.list,
  getConfigMap: cm.get,
  applyConfigMapYAML: cm.applyYAML,
  deleteConfigMap: cm.delete,
  updateConfigMapData: (cid: string, ns: string, name: string, data: Record<string, string>, binaryData?: Record<string, string>) =>
    apiClient.put<ConfigMapDetail>(
      `${nsBase(cid, ns)}/configmaps/${enc(name)}/data`,
      binaryData !== undefined ? { data, binary_data: binaryData } : { data },
      SKIP_ERR,
    ),
  getConfigMapReferences: (cid: string, ns: string, name: string) =>
    apiClient.get<ResourceReferencesResult>(`${nsBase(cid, ns)}/configmaps/${enc(name)}/references`, SKIP_ERR),
  listSecrets: sec.list,
  getSecretMasked: sec.get,
  applySecretYAML: sec.applyYAML,
  deleteSecret: sec.delete,
  revealSecret: (cid: string, ns: string, name: string) =>
    apiClient.post<SecretRevealResult>(`${nsBase(cid, ns)}/secrets/${enc(name)}/reveal`, undefined, SKIP_ERR),
  updateSecretData: (cid: string, ns: string, name: string, data: Record<string, string>, binaryData?: Record<string, string>) =>
    apiClient.put<SecretDetail>(
      `${nsBase(cid, ns)}/secrets/${enc(name)}/data`,
      binaryData !== undefined ? { data, binary_data: binaryData } : { data },
      SKIP_ERR,
    ),
  getSecretReferences: (cid: string, ns: string, name: string) =>
    apiClient.get<ResourceReferencesResult>(`${nsBase(cid, ns)}/secrets/${enc(name)}/references`, SKIP_ERR),
};

const ing = nsCrud<IngressItem, IngressDetail>('ingresses');
const pvc = nsCrud<PVCItem, PVCDetail>('pvcs');
const sc = clusterCrud<StorageClassItem, StorageClassDetail>('storageclasses');
const pv = clusterCrud<PVItem, PVDetail>('pvs');
const vs = nsCrud<VolumeSnapshotItem, VolumeSnapshotDetail>('volumesnapshots');
const vsc = clusterCrud<VolumeSnapshotClassItem, VolumeSnapshotClassDetail>('volumesnapshotclasses');
const csi = clusterCrud<CSIDriverItem, CSIDriverDetail>('csidrivers');

export const storageIngressApi = {
  listIngresses: ing.list,
  getIngress: ing.get,
  applyIngressYAML: ing.applyYAML,
  deleteIngress: ing.delete,
  listPVCs: pvc.list,
  getPVC: pvc.get,
  applyPVCYAML: pvc.applyYAML,
  deletePVC: pvc.delete,
  resizePVC: (cid: string, ns: string, name: string, storage: string) =>
    apiClient.post<PVCDetail>(`${nsBase(cid, ns)}/pvcs/${enc(name)}/resize`, { storage }, SKIP_ERR),
  listStorageClasses: sc.list,
  getStorageClass: sc.get,
  applyStorageClassYAML: sc.applyYAML,
  deleteStorageClass: sc.delete,
  setDefaultStorageClass: (cid: string, name: string) =>
    apiClient.post<StorageClassDetail>(`/clusters/${cid}/storageclasses/${enc(name)}/set-default`, undefined, SKIP_ERR),
};

export const extendedStorageApi = {
  listPVs: pv.list,
  getPV: pv.get,
  applyPVYAML: pv.applyYAML,
  deletePV: pv.delete,
  getVolumeSnapshotStatus: (cid: string) =>
    apiClient.get<VolumeSnapshotStatus>(`/clusters/${cid}/volumesnapshot/status`, SKIP_ERR),
  listVolumeSnapshots: vs.list,
  getVolumeSnapshot: vs.get,
  applyVolumeSnapshotYAML: vs.applyYAML,
  deleteVolumeSnapshot: vs.delete,
  listVolumeSnapshotClasses: vsc.list,
  getVolumeSnapshotClass: vsc.get,
  applyVolumeSnapshotClassYAML: vsc.applyYAML,
  deleteVolumeSnapshotClass: vsc.delete,
  listCSIDrivers: csi.list,
  getCSIDriver: csi.get,
  applyCSIDriverYAML: csi.applyYAML,
  deleteCSIDriver: csi.delete,
};

const gc = clusterCrud<GatewayClassItem, GatewayClassDetail>('gatewayclasses');
const gw = nsCrud<GatewayItem, GatewayDetail>('gateways');
const hr = nsCrud<HTTPRouteItem, HTTPRouteDetail>('httproutes');
const gr = nsCrud<GRPCRouteItem, GRPCRouteDetail>('grpcroutes');
const tr = nsCrud<TCPRouteItem, TCPRouteDetail>('tcproutes');
const tlr = nsCrud<TLSRouteItem, TLSRouteDetail>('tlsroutes');
const rg = nsCrud<ReferenceGrantItem, ReferenceGrantDetail>('referencegrants');
const btp = nsCrud<BackendTLSPolicyItem, BackendTLSPolicyDetail>('backendtlspolicies');

export const gatewayApi = {
  getGatewayAPIStatus: (cid: string) =>
    apiClient.get<GatewayAPICapabilities>(`/clusters/${cid}/gateway-api/status`, SKIP_ERR),
  getGatewayAPITopology: (cid: string, ns: string) =>
    apiClient.get<WorkloadTopology>(`${nsBase(cid, ns)}/gateway-api/topology`, SKIP_ERR),
  listGatewayClasses: gc.list,
  getGatewayClass: gc.get,
  applyGatewayClassYAML: gc.applyYAML,
  deleteGatewayClass: gc.delete,
  listGateways: gw.list,
  getGateway: gw.get,
  applyGatewayYAML: gw.applyYAML,
  deleteGateway: gw.delete,
  listHTTPRoutes: hr.list,
  getHTTPRoute: hr.get,
  getHTTPRouteTopology: (cid: string, ns: string, name: string) =>
    apiClient.get<WorkloadTopology>(`${nsBase(cid, ns)}/httproutes/${enc(name)}/topology`, SKIP_ERR),
  applyHTTPRouteYAML: hr.applyYAML,
  deleteHTTPRoute: hr.delete,
  listGRPCRoutes: gr.list,
  getGRPCRoute: gr.get,
  applyGRPCRouteYAML: gr.applyYAML,
  deleteGRPCRoute: gr.delete,
  listTCPRoutes: tr.list,
  getTCPRoute: tr.get,
  applyTCPRouteYAML: tr.applyYAML,
  deleteTCPRoute: tr.delete,
  listTLSRoutes: tlr.list,
  getTLSRoute: tlr.get,
  applyTLSRouteYAML: tlr.applyYAML,
  deleteTLSRoute: tlr.delete,
  listReferenceGrants: rg.list,
  getReferenceGrant: rg.get,
  applyReferenceGrantYAML: rg.applyYAML,
  deleteReferenceGrant: rg.delete,
  listBackendTLSPolicies: btp.list,
  getBackendTLSPolicy: btp.get,
  applyBackendTLSPolicyYAML: btp.applyYAML,
  deleteBackendTLSPolicy: btp.delete,
};

const np = nsCrud<NetworkPolicyItem, NetworkPolicyDetail>('networkpolicies');
const ic = clusterCrud<IngressClassItem, IngressClassDetail>('ingressclasses');

export const networkSecurityApi = {
  listNetworkPolicies: np.list,
  getNetworkPolicy: np.get,
  applyNetworkPolicyYAML: np.applyYAML,
  deleteNetworkPolicy: np.delete,
  listIngressClasses: ic.list,
  getIngressClass: ic.get,
  applyIngressClassYAML: ic.applyYAML,
  deleteIngressClass: ic.delete,
  listEndpointSlices: (cid: string, ns: string, params: ListParams = {}) =>
    apiClient.get<Page<EndpointSliceItem>>(`${nsBase(cid, ns)}/endpointslices`, { params }),
  getEndpointSlice: (cid: string, ns: string, name: string) =>
    apiClient.get<EndpointSliceDetail>(`${nsBase(cid, ns)}/endpointslices/${enc(name)}`),
};

const rq = nsCrud<ResourceQuotaItem, ResourceQuotaDetail>('resourcequotas');
const lr = nsCrud<K8sLimitRangeItem, K8sLimitRangeDetail>('limitranges');

export const quotasLimitsApi = {
  listResourceQuotas: rq.list,
  getResourceQuota: rq.get,
  applyResourceQuotaYAML: rq.applyYAML,
  deleteResourceQuota: rq.delete,
  listLimitRanges: lr.list,
  getLimitRange: lr.get,
  applyLimitRangeYAML: lr.applyYAML,
  deleteLimitRange: lr.delete,
};

const crdObjUrl = (cid: string, crd: string, obj?: string) =>
  `/clusters/${cid}/crds/${enc(crd)}/objects${obj ? `/${enc(obj)}` : ''}`;

export const crdsApi = {
  listCRDs: (cid: string, params: { page?: number; page_size?: number; q?: string; group?: string; scope?: string; sort_by?: string; sort_order?: 'asc' | 'desc' } = {}) =>
    apiClient.get<Page<CRDItem>>(`/clusters/${cid}/crds`, { params }),
  getCRD: (cid: string, crdName: string) =>
    apiClient.get<CRDDetail>(`/clusters/${cid}/crds/${enc(crdName)}`, SKIP_ERR),
  deleteCRD: (cid: string, crdName: string) =>
    apiClient.delete<{ deleted: boolean }>(`/clusters/${cid}/crds/${enc(crdName)}`, SKIP_ERR),
  listCustomObjects: (cid: string, crd: string, params: { page?: number; page_size?: number; namespace?: string; version?: string; q?: string; sort_by?: string; sort_order?: 'asc' | 'desc' } = {}) =>
    apiClient.get<Page<CustomObjectItem>>(crdObjUrl(cid, crd), { params }),
  getCustomObject: (cid: string, crd: string, obj: string, params: CRDObjectParams = {}) =>
    apiClient.get<CustomObjectDetail>(crdObjUrl(cid, crd, obj), { params }),
  getCustomObjectTopology: (cid: string, crd: string, obj: string, params: CRDObjectParams = {}) =>
    apiClient.get<WorkloadTopology>(`${crdObjUrl(cid, crd, obj)}/topology`, { params }),
  applyCustomObjectYAML: (cid: string, crd: string, obj: string, yaml: string | ResourceYAMLInput, params: CRDObjectParams = {}, dryRun?: boolean) =>
    apiClient.put<CustomObjectDetail>(`${crdObjUrl(cid, crd, obj)}/yaml`, toYamlBody(yaml, dryRun), { params, ...SKIP_ERR }),
  deleteCustomObject: (cid: string, crd: string, obj: string, params: CRDObjectParams = {}) =>
    apiClient.delete<{ deleted: boolean }>(crdObjUrl(cid, crd, obj), { params, ...SKIP_ERR }),
};
