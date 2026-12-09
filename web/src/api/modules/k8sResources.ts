export * from './k8s/types';
export * from './k8s/extendedTypes';
export { workloadsApi } from './k8s/workloads';
export type { PodLogsQueryParams, PodListQueryParams, EventListQueryParams } from './k8s/workloads';
export {
  networkConfigApi,
  storageIngressApi,
  extendedStorageApi,
  gatewayApi,
  networkSecurityApi,
  quotasLimitsApi,
  crdsApi,
} from './k8s/resources';
export { k8sRbacApi, governanceApi, helmReleasesApi } from './k8s/governance';

import { workloadsApi } from './k8s/workloads';
import {
  crdsApi,
  extendedStorageApi,
  gatewayApi,
  networkConfigApi,
  networkSecurityApi,
  quotasLimitsApi,
  storageIngressApi,
} from './k8s/resources';
import { governanceApi, helmReleasesApi, k8sRbacApi } from './k8s/governance';

export const k8sResourcesApi = {
  ...workloadsApi,
  ...networkConfigApi,
  ...storageIngressApi,
  ...extendedStorageApi,
  ...gatewayApi,
  ...networkSecurityApi,
  ...quotasLimitsApi,
  ...crdsApi,
  ...k8sRbacApi,
  ...governanceApi,
  ...helmReleasesApi,
};
