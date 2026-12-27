import { apiClient, LONG_OP_TIMEOUT, SKIP_ERR } from '@/api/client';
import type { Page } from '@/api/modules/rbac';
import { clusterCrud, enc, nsBase, nsCrud, type ListParams } from './types';
import type {
  HelmReleaseDetail, HelmReleaseItem, HelmReleaseRevisionItem, HelmReleaseRollbackInput,
  K8sRoleBindingDetail, K8sRoleBindingItem, K8sRoleDetail, K8sRoleItem,
  LeaseDetail, LeaseItem, PriorityClassDetail, PriorityClassItem,
  RuntimeClassDetail, RuntimeClassItem, ServiceAccountDetail, ServiceAccountItem,
  WebhookConfigurationDetail, WebhookConfigurationItem,
} from './extendedTypes';

const sa = nsCrud<ServiceAccountItem, ServiceAccountDetail>('serviceaccounts');
const role = nsCrud<K8sRoleItem, K8sRoleDetail>('roles');
const clusterRole = clusterCrud<K8sRoleItem, K8sRoleDetail>('clusterroles');
const roleBinding = nsCrud<K8sRoleBindingItem, K8sRoleBindingDetail>('rolebindings');
const clusterRoleBinding = clusterCrud<K8sRoleBindingItem, K8sRoleBindingDetail>('clusterrolebindings');

export const k8sRbacApi = {
  listServiceAccounts: sa.list,
  getServiceAccount: sa.get,
  applyServiceAccountYAML: sa.applyYAML,
  deleteServiceAccount: sa.delete,
  listK8sRoles: role.list,
  getK8sRole: role.get,
  applyK8sRoleYAML: role.applyYAML,
  deleteK8sRole: role.delete,
  listK8sClusterRoles: clusterRole.list,
  getK8sClusterRole: clusterRole.get,
  applyK8sClusterRoleYAML: clusterRole.applyYAML,
  deleteK8sClusterRole: clusterRole.delete,
  listK8sRoleBindings: roleBinding.list,
  getK8sRoleBinding: roleBinding.get,
  applyK8sRoleBindingYAML: roleBinding.applyYAML,
  deleteK8sRoleBinding: roleBinding.delete,
  listK8sClusterRoleBindings: clusterRoleBinding.list,
  getK8sClusterRoleBinding: clusterRoleBinding.get,
  applyK8sClusterRoleBindingYAML: clusterRoleBinding.applyYAML,
  deleteK8sClusterRoleBinding: clusterRoleBinding.delete,
};

const pc = clusterCrud<PriorityClassItem, PriorityClassDetail>('priorityclasses');
const rc = clusterCrud<RuntimeClassItem, RuntimeClassDetail>('runtimeclasses');
const mw = clusterCrud<WebhookConfigurationItem, WebhookConfigurationDetail>('mutatingwebhookconfigurations');
const vw = clusterCrud<WebhookConfigurationItem, WebhookConfigurationDetail>('validatingwebhookconfigurations');

export const governanceApi = {
  listPriorityClasses: pc.list,
  getPriorityClass: pc.get,
  applyPriorityClassYAML: pc.applyYAML,
  deletePriorityClass: pc.delete,
  listRuntimeClasses: rc.list,
  getRuntimeClass: rc.get,
  applyRuntimeClassYAML: rc.applyYAML,
  deleteRuntimeClass: rc.delete,
  listLeases: (cid: string, ns: string, params: ListParams = {}) =>
    apiClient.get<Page<LeaseItem>>(`${nsBase(cid, ns)}/leases`, { params }),
  getLease: (cid: string, ns: string, name: string) =>
    apiClient.get<LeaseDetail>(`${nsBase(cid, ns)}/leases/${enc(name)}`),
  deleteLease: (cid: string, ns: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(`${nsBase(cid, ns)}/leases/${enc(name)}`, SKIP_ERR),
  listMutatingWebhooks: mw.list,
  getMutatingWebhook: mw.get,
  applyMutatingWebhookYAML: mw.applyYAML,
  deleteMutatingWebhook: mw.delete,
  listValidatingWebhooks: vw.list,
  getValidatingWebhook: vw.get,
  applyValidatingWebhookYAML: vw.applyYAML,
  deleteValidatingWebhook: vw.delete,
};

const helmUrl = (cid: string, ns: string, releaseName?: string) =>
  `${nsBase(cid, ns)}/helm-releases${releaseName ? `/${enc(releaseName)}` : ''}`;

export const helmReleasesApi = {
  listHelmReleases: (cid: string, ns: string, params: ListParams = {}) =>
    apiClient.get<Page<HelmReleaseItem>>(helmUrl(cid, ns), { params }),
  getHelmRelease: (cid: string, ns: string, releaseName: string) =>
    apiClient.get<HelmReleaseDetail>(helmUrl(cid, ns, releaseName)),
  getHelmReleaseHistory: async (cid: string, ns: string, releaseName: string) => {
    const res = await apiClient.get<{ items: HelmReleaseRevisionItem[] }>(`${helmUrl(cid, ns, releaseName)}/history`);
    return res.items ?? [];
  },
  rollbackHelmRelease: (cid: string, ns: string, releaseName: string, input: HelmReleaseRollbackInput) =>
    apiClient.post<HelmReleaseDetail>(`${helmUrl(cid, ns, releaseName)}/rollback`, input, { ...SKIP_ERR, timeout: LONG_OP_TIMEOUT }),
  uninstallHelmRelease: (cid: string, ns: string, releaseName: string) =>
    apiClient.delete<{ deleted: boolean }>(helmUrl(cid, ns, releaseName), { ...SKIP_ERR, timeout: LONG_OP_TIMEOUT }),
};
