import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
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

    const moreBtn = screen.getByRole('button', { name: /more actions|更多操作/i });
    await user.click(moreBtn);
    const cordonItem = await screen.findByRole('menuitem', { name: /Cordon|禁止调度/i });
    await user.click(cordonItem);

    await waitFor(() => {
      expect(cordonSpy).toHaveBeenCalledWith(sampleCluster.id, 'worker-01', true);
    });
  });

  it('opens NodeDetailSheet and renders complete basic info, conditions, pods, events, and YAML', async () => {
    vi.spyOn(clustersApi, 'listNodes').mockResolvedValue([
      {
        name: 'master-01',
        roles: ['control-plane'],
        status: 'Ready',
        unschedulable: true,
        internal_ip: '192.168.1.10',
        kubelet_version: 'v1.31.2',
        kube_proxy_version: 'v1.31.2',
        os_image: 'Ubuntu 24.04.1 LTS',
        operating_system: 'linux',
        kernel_version: '6.8.0-45-generic',
        container_runtime: 'containerd://1.7.20',
        architecture: 'amd64',
        cpu_capacity_milli: 4000,
        cpu_allocatable_milli: 3800,
        cpu_requested_milli: 1000,
        memory_capacity_bytes: 8589934592,
        memory_allocatable_bytes: 7516192768,
        memory_requested_bytes: 2147483648,
        pod_count: 1,
        pod_capacity: 110,
        labels: { 'node-role.kubernetes.io/control-plane': '' },
        taints: [{ key: 'node-role.kubernetes.io/control-plane', effect: 'NoSchedule' }],
        created_at: '2026-11-01T08:30:00Z',
      },
    ]);
    vi.spyOn(k8sResourcesApi, 'getNodeMetrics').mockResolvedValue({ available: false, items: {} });
    const getNodeSpy = vi.spyOn(clustersApi, 'getNode').mockResolvedValue({
      name: 'master-01',
      roles: ['control-plane'],
      status: 'Ready',
      unschedulable: true,
      internal_ip: '192.168.1.10',
      external_ip: '1.2.3.4',
      hostname: 'master-01.internal',
      addresses: [
        { type: 'InternalIP', address: '192.168.1.10' },
        { type: 'ExternalIP', address: '1.2.3.4' },
      ],
      kubelet_version: 'v1.31.2',
      kube_proxy_version: 'v1.31.2',
      container_runtime: 'containerd://1.7.20',
      os_image: 'Ubuntu 24.04.1 LTS',
      operating_system: 'linux',
      kernel_version: '6.8.0-45-generic',
      architecture: 'amd64',
      pod_cidr: '10.244.0.0/24',
      pod_cidrs: ['10.244.0.0/24'],
      provider_id: 'k3s://master-01',
      ephemeral_storage_capacity_bytes: 107374182400,
      ephemeral_storage_allocatable_bytes: 96636764160,
      cpu_capacity_milli: 4000,
      cpu_allocatable_milli: 3800,
      cpu_requested_milli: 1000,
      cpu_limit_milli: 2000,
      memory_capacity_bytes: 8589934592,
      memory_allocatable_bytes: 7516192768,
      memory_requested_bytes: 2147483648,
      memory_limit_bytes: 4294967296,
      pod_count: 1,
      pod_capacity: 110,
      labels: { 'node-role.kubernetes.io/control-plane': '' },
      annotations: {
        'node.alpha.kubernetes.io/ttl': '0',
        'k3s.io/node-args': JSON.stringify([
          'agent',
          '--node-ip',
          '192.168.1.122',
          '--kubelet-arg',
          'eviction-hard=memory.available<200Mi,nodefs.available<1Gi,nodefs.inodesFree<5%',
          '--server',
          'https://192.168.1.150:6443',
        ]),
      },
      taints: [{ key: 'node-role.kubernetes.io/control-plane', effect: 'NoSchedule' }],
      conditions: [
        { type: 'Ready', status: 'True', reason: 'KubeletReady', message: 'kubelet is posting ready status' },
      ],
      images: [
        { names: ['docker.io/library/nginx:1.27', 'docker.io/library/nginx@sha256:def'], size_bytes: 188000000 },
        { names: ['registry.k8s.io/pause:3.9'], size_bytes: 744000 },
      ],
      created_at: '2026-11-01T08:30:00Z',
      yaml: 'apiVersion: v1\nkind: Node\nmetadata:\n  name: master-01\n',
    });
    vi.spyOn(k8sResourcesApi, 'listPods').mockResolvedValue({
      items: [
        {
          name: 'coredns-01',
          namespace: 'kube-system',
          status: 'Running',
          phase: 'Running',
          ready_containers: 1,
          total_containers: 1,
          restarts: 0,
          pod_ip: '10.244.0.2',
          host_ip: '192.168.1.10',
          node_name: 'master-01',
          qos_class: 'Burstable',
          containers: [],
          labels: {},
          created_at: '2026-11-01T08:35:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 100,
    });
    const nodeEventsSpy = vi.spyOn(clustersApi, 'listNodeEvents').mockResolvedValue({
      items: [
        {
          name: 'ev-node-1',
          namespace: 'default',
          type: 'Normal',
          reason: 'NodeReady',
          message: 'Node master-01 status is now: NodeReady',
          count: 1,
          source: 'kubelet',
          involved_kind: 'Node',
          involved_name: 'master-01',
          first_seen: '2026-11-01T08:30:00Z',
          last_seen: '2026-11-01T08:31:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 100,
    });

    const user = userEvent.setup();
    render(
      <MemoryRouter initialEntries={['/nodes']}>
        <Routes>
          <Route path="/nodes" element={<NodeListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    const nodeButton = await screen.findByRole('button', { name: 'master-01' });
    await user.click(nodeButton);

    await waitFor(() => {
      expect(getNodeSpy).toHaveBeenCalledWith(sampleCluster.id, 'master-01');
    });

    const dialog = await screen.findByRole('dialog');
    expect(await within(dialog).findByText('Ubuntu 24.04.1 LTS')).toBeInTheDocument();
    expect(within(dialog).getByText('linux')).toBeInTheDocument();
    expect(within(dialog).getByText('6.8.0-45-generic')).toBeInTheDocument();
    expect(within(dialog).getByText('containerd://1.7.20')).toBeInTheDocument();
    expect(within(dialog).getAllByText('v1.31.2').length).toBeGreaterThanOrEqual(2);
    expect(within(dialog).getByText('amd64')).toBeInTheDocument();
    expect(within(dialog).getByText('10.244.0.0/24')).toBeInTheDocument();
    expect(within(dialog).getByText('KubeletReady')).toBeInTheDocument();
    expect(within(dialog).getByText('k3s.io/node-args')).toBeInTheDocument();
    const expandBtn = within(dialog).getByRole('button', { name: /Expand|展开/i });
    await user.click(expandBtn);
    expect(within(dialog).getByRole('button', { name: /Collapse|收起/i })).toBeInTheDocument();

    await user.click(screen.getByRole('tab', { name: /Pods|容器组/i }));
    expect(await screen.findByText('coredns-01')).toBeInTheDocument();

    await user.click(screen.getByRole('tab', { name: /Events|事件/i }));
    expect(await screen.findByText('Node master-01 status is now: NodeReady')).toBeInTheDocument();
    expect(nodeEventsSpy).toHaveBeenCalledWith(sampleCluster.id, 'master-01', expect.objectContaining({ page: 1 }));

    await user.click(screen.getByRole('tab', { name: /Images|镜像/i }));
    expect(await screen.findByText('docker.io/library/nginx:1.27')).toBeInTheDocument();
    expect(screen.getByText('registry.k8s.io/pause:3.9')).toBeInTheDocument();
    expect(screen.getByText(/Node\.status\.images/)).toBeInTheDocument();
    await user.type(screen.getByRole('textbox', { name: /Search image|搜索镜像/i }), 'pause');
    expect(screen.queryByText('docker.io/library/nginx:1.27')).not.toBeInTheDocument();
    expect(screen.getByText('registry.k8s.io/pause:3.9')).toBeInTheDocument();

    await user.click(screen.getByRole('tab', { name: /YAML/i }));
    expect(await screen.findByText('apiVersion')).toBeInTheDocument();
    expect(screen.getByText('metadata')).toBeInTheDocument();
    expect(screen.getAllByText('Node').length).toBeGreaterThanOrEqual(2);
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
