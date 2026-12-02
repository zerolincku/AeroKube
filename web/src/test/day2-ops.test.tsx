import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import NodeListPage from '@/pages/clusters/NodeListPage';
import {
  IngressListPage,
  PVCListPage,
  StorageClassListPage,
} from '@/pages/resources/StorageIngressPage';
import PodListPage from '@/pages/workloads/PodListPage';
import { clustersApi, type Cluster } from '@/api/modules/clusters';
import { namespacesApi, type ClusterNamespace } from '@/api/modules/namespaces';
import { k8sResourcesApi } from '@/api/modules/k8sResources';
import { useStore } from '@/store/useStore';
import { identity } from './rbac-fixtures';

const sampleCluster: Cluster = {
  id: '11111111-1111-1111-1111-111111111111',
  code: 'dev-113',
  name: '113 Cluster',
  description: '',
  environment: 'dev',
  region: 'local',
  labels: {},
  connection_mode: 'direct',
  api_server_url: 'https://10.0.0.1:6443',
  proxy_url: '',
  insecure_skip_tls_verify: true,
  cluster_uid: 'uid-113',
  enabled: true,
  status: 'ready',
  status_message: '',
  kubernetes_version: 'v1.34.9',
  node_count: 1,
  node_ready_count: 1,
  namespace_count: 1,
  pod_count: 2,
  cpu_capacity_milli: 8000,
  cpu_allocatable_milli: 8000,
  cpu_requested_milli: 2000,
  memory_capacity_bytes: 17179869184,
  memory_allocatable_bytes: 17179869184,
  memory_requested_bytes: 4294967296,
  api_latency_ms: 2,
  last_synced_at: '2026-11-30T08:00:00Z',
  version: 1,
  created_at: '2026-11-30T08:00:00Z',
  updated_at: '2026-11-30T08:00:00Z',
};

const sampleNamespace: ClusterNamespace = {
  name: 'default',
  display_name: 'Default',
  description: '',
  creator: 'admin',
  status: 'Active',
  is_system: false,
  labels: {},
  quota_usage: {
    configured: false,
    cpu_request_hard_milli: 0,
    cpu_request_used_milli: 0,
    cpu_limit_hard_milli: 0,
    cpu_limit_used_milli: 0,
    memory_request_hard_bytes: 0,
    memory_request_used_bytes: 0,
    memory_limit_hard_bytes: 0,
    memory_limit_used_bytes: 0,
    pods_hard: 0,
    pods_used: 0,
  },
  created_at: '2026-11-30T08:00:00Z',
};

describe('Day-2 Ops: Nodes, Storage/Ingress, and Pod deletion', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    useStore.setState({
      identity: {
        ...identity,
        permissions: [
          'clusters.read',
          'clusters.write',
          'nodes.ssh',
          'namespaces.read',
          'workloads.read',
          'workloads.write',
          'resources.write',
          'resources.secrets.write',
          'pods.exec',
          'resources.read',
        ],
      },
      activeClusterId: '',
      activeNamespace: '',
    });
    vi.spyOn(clustersApi, 'list').mockResolvedValue({
      items: [sampleCluster],
      total: 1,
      page: 1,
      page_size: 100,
      summary: {
        total_clusters: 1,
        ready_clusters: 1,
        abnormal_clusters: 0,
        disabled_clusters: 0,
        total_nodes: 1,
        ready_nodes: 1,
        total_pods: 2,
        cpu_capacity_milli: 8000,
        cpu_allocatable_milli: 8000,
        cpu_requested_milli: 2000,
        memory_capacity_bytes: 17179869184,
        memory_allocatable_bytes: 17179869184,
        memory_requested_bytes: 4294967296,
      },
    });
    vi.spyOn(namespacesApi, 'list').mockResolvedValue({
      items: [sampleNamespace],
      total: 1,
      page: 1,
      page_size: 200,
    });
  });

  it('renders Node taints and triggers cordonNode', async () => {
    vi.spyOn(clustersApi, 'listNodes').mockResolvedValue([
      {
        name: 'worker-01',
        roles: ['worker'],
        status: 'Ready',
        unschedulable: false,
        internal_ip: '10.0.0.11',
        kubelet_version: 'v1.34.9',
        os_image: 'Ubuntu',
        kernel_version: '6.8.0',
        container_runtime: 'containerd',
        architecture: 'amd64',
        cpu_capacity_milli: 4000,
        cpu_allocatable_milli: 4000,
        cpu_requested_milli: 1000,
        memory_capacity_bytes: 8589934592,
        memory_allocatable_bytes: 8589934592,
        memory_requested_bytes: 2147483648,
        pod_count: 5,
        pod_capacity: 110,
        labels: {},
        taints: [{ key: 'gpu', value: 'a100', effect: 'NoSchedule' }],
        created_at: '2026-11-30T08:00:00Z',
      },
    ]);
    const cordonSpy = vi.spyOn(clustersApi, 'cordonNode').mockResolvedValue({
      name: 'worker-01',
      roles: ['worker'],
      status: 'Ready',
      unschedulable: true,
      internal_ip: '10.0.0.11',
      kubelet_version: 'v1.34.9',
      os_image: 'Ubuntu',
      kernel_version: '6.8.0',
      container_runtime: 'containerd',
      architecture: 'amd64',
      cpu_capacity_milli: 4000,
      cpu_allocatable_milli: 4000,
      cpu_requested_milli: 1000,
      memory_capacity_bytes: 8589934592,
      memory_allocatable_bytes: 8589934592,
      memory_requested_bytes: 2147483648,
      pod_count: 5,
      pod_capacity: 110,
      labels: {},
      taints: [{ key: 'gpu', value: 'a100', effect: 'NoSchedule' }],
      created_at: '2026-11-30T08:00:00Z',
    });

    const user = userEvent.setup();
    render(
      <MemoryRouter initialEntries={['/nodes']}>
        <Routes>
          <Route path="/nodes" element={<NodeListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('worker-01')).toBeInTheDocument();
    expect(screen.getByText('gpu=a100:NoSchedule')).toBeInTheDocument();

    const moreBtn = screen.getByRole('button', { name: /worker-01/i });
    await user.click(moreBtn);
    const cordonItem = await screen.findByRole('menuitem', { name: /Cordon|禁止调度/i });
    await user.click(cordonItem);

    await waitFor(() => {
      expect(cordonSpy).toHaveBeenCalledWith(sampleCluster.id, 'worker-01', true);
    });
  });

  it('renders Ingress, PVC, and StorageClass pages', async () => {
    vi.spyOn(k8sResourcesApi, 'listIngresses').mockResolvedValue({
      items: [
        {
          name: 'api-ing',
          namespace: 'default',
          ingress_class: 'nginx',
          hosts: ['api.local'],
          addresses: ['10.0.0.100'],
          tls: true,
          rules: [
            {
              host: 'api.local',
              path: '/v1',
              path_type: 'Prefix',
              service_name: 'api-svc',
              service_port: '8080',
            },
          ],
          labels: {},
          created_at: '2026-11-30T08:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });
    vi.spyOn(k8sResourcesApi, 'listPVCs').mockResolvedValue({
      items: [
        {
          name: 'pg-data',
          namespace: 'default',
          status: 'Bound',
          volume_name: 'pv-pg',
          storage_class: 'local-path',
          capacity: '50Gi',
          access_modes: ['RWO'],
          volume_mode: 'Filesystem',
          mounted_by: ['pg-0'],
          labels: {},
          created_at: '2026-11-30T08:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });
    vi.spyOn(k8sResourcesApi, 'listStorageClasses').mockResolvedValue({
      items: [
        {
          name: 'local-path',
          provisioner: 'rancher.io/local-path',
          reclaim_policy: 'Delete',
          volume_binding_mode: 'WaitForFirstConsumer',
          allow_volume_expansion: true,
          is_default: true,
          labels: {},
          created_at: '2026-11-30T08:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });

    const { unmount } = render(
      <MemoryRouter initialEntries={['/ingresses']}>
        <Routes>
          <Route path="/ingresses" element={<IngressListPage />} />
        </Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText('api-ing')).toBeInTheDocument();
    expect(screen.getByText('api.local')).toBeInTheDocument();
    unmount();

    const pvcRender = render(
      <MemoryRouter initialEntries={['/pvcs']}>
        <Routes>
          <Route path="/pvcs" element={<PVCListPage />} />
        </Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText('pg-data')).toBeInTheDocument();
    expect(screen.getByText('50Gi')).toBeInTheDocument();
    expect(screen.getByText('pg-0')).toBeInTheDocument();
    pvcRender.unmount();

    render(
      <MemoryRouter initialEntries={['/storageclasses']}>
        <Routes>
          <Route path="/storageclasses" element={<StorageClassListPage />} />
        </Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText('local-path')).toBeInTheDocument();
    expect(screen.getByText('rancher.io/local-path')).toBeInTheDocument();
  });

  it('deletes a Pod after confirmation dialog', async () => {
    vi.spyOn(k8sResourcesApi, 'listPods').mockResolvedValue({
      items: [
        {
          name: 'web-abc',
          namespace: 'default',
          status: 'Running',
          phase: 'Running',
          ready_containers: 1,
          total_containers: 1,
          restarts: 0,
          pod_ip: '10.244.0.9',
          host_ip: '10.0.0.11',
          node_name: 'worker-01',
          qos_class: 'BestEffort',
          containers: [],
          labels: {},
          created_at: '2026-11-30T08:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });
    const deleteSpy = vi.spyOn(k8sResourcesApi, 'deletePod').mockResolvedValue({ deleted: true });

    const user = userEvent.setup();
    render(
      <MemoryRouter initialEntries={['/pods']}>
        <Routes>
          <Route path="/pods" element={<PodListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('web-abc')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /more actions|更多操作/i }));
    await user.click(await screen.findByRole('menuitem', { name: /Delete Pod|删除 Pod/i }));

    const confirmBtn = await screen.findByRole('button', { name: /Delete Pod|删除 Pod/i });
    await user.click(confirmBtn);

    await waitFor(() => {
      expect(deleteSpy).toHaveBeenCalledWith(sampleCluster.id, 'default', 'web-abc');
    });
  });
});
