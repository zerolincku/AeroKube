export * from './k8s/types';
export { workloadsApi } from './k8s/workloads';
export { networkConfigApi } from './k8s/networkConfig';
export { storageIngressApi } from './k8s/storage';
export { gatewayApi } from './k8s/gatewayApi';
export { crdsApi } from './k8s/crds';

import { workloadsApi } from './k8s/workloads';
import { networkConfigApi } from './k8s/networkConfig';
import { storageIngressApi } from './k8s/storage';
import { gatewayApi } from './k8s/gatewayApi';
import { crdsApi } from './k8s/crds';

export const k8sResourcesApi = {
  ...workloadsApi,
  ...networkConfigApi,
  ...storageIngressApi,
  ...gatewayApi,
  ...crdsApi,
};
