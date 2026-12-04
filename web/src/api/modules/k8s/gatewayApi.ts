import { apiClient } from '@/api/client';
import type { Page } from '@/api/modules/rbac';
import {
  nsBase,
  type GatewayAPICapabilities,
  type GatewayClassDetail,
  type GatewayClassItem,
  type GatewayDetail,
  type GatewayItem,
  type HTTPRouteDetail,
  type HTTPRouteItem,
} from './types';

export const gatewayApi = {
  getGatewayAPIStatus: (clusterId: string) =>
    apiClient.get<GatewayAPICapabilities>(`/clusters/${clusterId}/gateway-api/status`, {
      skipGlobalError: true,
    }),

  listGatewayClasses: (
    clusterId: string,
    params: { page?: number; page_size?: number; search?: string } = {},
  ) =>
    apiClient.get<Page<GatewayClassItem>>(`/clusters/${clusterId}/gatewayclasses`, { params }),

  getGatewayClass: (clusterId: string, name: string) =>
    apiClient.get<GatewayClassDetail>(
      `/clusters/${clusterId}/gatewayclasses/${encodeURIComponent(name)}`,
    ),

  applyGatewayClassYAML: (clusterId: string, name: string, yaml: string) =>
    apiClient.put<GatewayClassDetail>(
      `/clusters/${clusterId}/gatewayclasses/${encodeURIComponent(name)}/yaml`,
      { yaml },
      { skipGlobalError: true },
    ),

  deleteGatewayClass: (clusterId: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(
      `/clusters/${clusterId}/gatewayclasses/${encodeURIComponent(name)}`,
      { skipGlobalError: true },
    ),

  listGateways: (
    clusterId: string,
    namespace: string,
    params: { page?: number; page_size?: number; search?: string } = {},
  ) =>
    apiClient.get<Page<GatewayItem>>(`${nsBase(clusterId, namespace)}/gateways`, { params }),

  getGateway: (clusterId: string, namespace: string, name: string) =>
    apiClient.get<GatewayDetail>(
      `${nsBase(clusterId, namespace)}/gateways/${encodeURIComponent(name)}`,
    ),

  applyGatewayYAML: (clusterId: string, namespace: string, name: string, yaml: string) =>
    apiClient.put<GatewayDetail>(
      `${nsBase(clusterId, namespace)}/gateways/${encodeURIComponent(name)}/yaml`,
      { yaml },
      { skipGlobalError: true },
    ),

  deleteGateway: (clusterId: string, namespace: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(
      `${nsBase(clusterId, namespace)}/gateways/${encodeURIComponent(name)}`,
      { skipGlobalError: true },
    ),

  listHTTPRoutes: (
    clusterId: string,
    namespace: string,
    params: { page?: number; page_size?: number; search?: string } = {},
  ) =>
    apiClient.get<Page<HTTPRouteItem>>(`${nsBase(clusterId, namespace)}/httproutes`, { params }),

  getHTTPRoute: (clusterId: string, namespace: string, name: string) =>
    apiClient.get<HTTPRouteDetail>(
      `${nsBase(clusterId, namespace)}/httproutes/${encodeURIComponent(name)}`,
    ),

  applyHTTPRouteYAML: (clusterId: string, namespace: string, name: string, yaml: string) =>
    apiClient.put<HTTPRouteDetail>(
      `${nsBase(clusterId, namespace)}/httproutes/${encodeURIComponent(name)}/yaml`,
      { yaml },
      { skipGlobalError: true },
    ),

  deleteHTTPRoute: (clusterId: string, namespace: string, name: string) =>
    apiClient.delete<{ deleted: boolean }>(
      `${nsBase(clusterId, namespace)}/httproutes/${encodeURIComponent(name)}`,
      { skipGlobalError: true },
    ),
};
