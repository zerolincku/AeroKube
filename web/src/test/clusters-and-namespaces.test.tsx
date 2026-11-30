import { describe, expect, it, vi, beforeEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import i18n from '@/i18n';
import ClusterListPage from '@/pages/clusters/ClusterListPage';
import ClusterDetailPage from '@/pages/clusters/ClusterDetailPage';
import NamespaceListPage from '@/pages/namespaces/NamespaceListPage';
import { clustersApi, type Cluster } from '@/api/modules/clusters';
import { namespacesApi } from '@/api/modules/namespaces';
import { useStore } from '@/store/useStore';
import { identity } from './rbac-fixtures';

const sampleCluster: Cluster = {
  id: '11111111-1111-1111-1111-111111111111',
  code: 'prod-hz-01',
  name: 'Prod East Cluster',
  description: 'Core production cluster',
  environment: 'prod',
  region: 'cn-hangzhou',
  labels: {},
  connection_mode: 'direct',
  api_server_url: 'https://10.0.0.10:6443',
  proxy_url: '',
  insecure_skip_tls_verify: false,
  cluster_uid: 'uid-prod-001',
  enabled: true,
  status: 'ready',
  status_message: '',
  kubernetes_version: 'v1.32.2',
  node_count: 3,
  node_ready_count: 3,
  namespace_count: 6,
  pod_count: 42,
  cpu_capacity_milli: 16000,
  cpu_allocatable_milli: 15000,
  cpu_requested_milli: 4500,
  memory_capacity_bytes: 34359738368,
  memory_allocatable_bytes: 32212254720,
  memory_requested_bytes: 8589934592,
  api_latency_ms: 9,
  last_synced_at: '2026-11-30T04:00:00Z',
  version: 1,
  created_at: '2026-11-30T03:00:00Z',
  updated_at: '2026-11-30T04:00:00Z',
};

describe('Clusters and Native Namespaces pages', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    useStore.setState({
      identity: {
        ...identity,
        permissions: [
          'clusters.read',
          'clusters.write',
          'namespaces.read',
          'namespaces.write',
        ],
      },
    });
  });

  it('renders cluster list and runs connection precheck before importing', async () => {
    const user = userEvent.setup();
    vi.spyOn(clustersApi, 'list').mockResolvedValue({
      items: [sampleCluster],
      total: 1,
      page: 1,
      page_size: 20,
      summary: {
        total_clusters: 1,
        ready_clusters: 1,
        abnormal_clusters: 0,
        disabled_clusters: 0,
        total_nodes: 3,
        ready_nodes: 3,
        total_pods: 42,
        cpu_capacity_milli: 16000,
        cpu_allocatable_milli: 15000,
        cpu_requested_milli: 4500,
        memory_capacity_bytes: 34359738368,
        memory_allocatable_bytes: 32212254720,
        memory_requested_bytes: 8589934592,
      },
    });

    const testConnSpy = vi.spyOn(clustersApi, 'testConnection').mockResolvedValue({
      reachable: true,
      api_server_url: 'https://10.0.0.20:6443',
      kubernetes_version: 'v1.33.0',
      cluster_uid: 'uid-new-002',
      node_count: 2,
      node_ready_count: 2,
      namespace_count: 4,
      pod_count: 10,
      api_latency_ms: 6,
      status: 'ready',
      message: '',
    });

    const createSpy = vi.spyOn(clustersApi, 'create').mockResolvedValue(sampleCluster);

    render(
      <MemoryRouter initialEntries={['/clusters']}>
        <Routes>
          <Route path="/clusters" element={<ClusterListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('Prod East Cluster')).toBeInTheDocument();
    expect(screen.getByText('v1.32.2')).toBeInTheDocument();
    const latencyTrigger = screen.getByRole('button', { name: /API Server probe latency: 9 ms/i });
    expect(latencyTrigger).toHaveTextContent('9 ms');
    await user.hover(latencyTrigger);
    expect(await screen.findByRole('tooltip')).toHaveTextContent(/API Server probe latency: 9 ms/i);

    await user.click(screen.getByRole('button', { name: /Import Cluster/i }));
    await user.type(screen.getByLabelText(/Cluster Name/i), 'Dev Local');
    await user.click(screen.getByRole('switch', { name: /Insecure Skip TLS Verify/i }));
    await user.type(screen.getByLabelText(/KubeConfig YAML/i), 'apiVersion: v1\nkind: Config');

    await user.click(screen.getByRole('button', { name: /Test Connection/i }));
    await waitFor(() =>
      expect(testConnSpy).toHaveBeenCalledWith(
        expect.objectContaining({
          kubeconfig: 'apiVersion: v1\nkind: Config',
          insecure_skip_tls_verify: true,
        }),
      ),
    );
    expect(await screen.findByText(/v1\.33\.0/)).toBeInTheDocument();

    await user.click(screen.getAllByRole('button', { name: /Import Cluster/i }).at(-1)!);
    await waitFor(() =>
      expect(createSpy).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Dev Local',
          code: 'dev-local',
          insecure_skip_tls_verify: true,
        }),
      ),
    );
  });

  it('renders cluster detail status alert, TLS mode, and namespace shortcut', async () => {
    vi.spyOn(clustersApi, 'get').mockResolvedValue({
      ...sampleCluster,
      insecure_skip_tls_verify: true,
      status: 'degraded',
      status_message: '1 of 3 nodes NotReady',
      labels: { tier: 'core' },
    });
    vi.spyOn(clustersApi, 'list').mockResolvedValue({
      items: [sampleCluster],
      total: 1,
      page: 1,
      page_size: 100,
      summary: {
        total_clusters: 1,
        ready_clusters: 0,
        abnormal_clusters: 1,
        disabled_clusters: 0,
        total_nodes: 3,
        ready_nodes: 2,
        total_pods: 42,
        cpu_capacity_milli: 16000,
        cpu_allocatable_milli: 15000,
        cpu_requested_milli: 4500,
        memory_capacity_bytes: 34359738368,
        memory_allocatable_bytes: 32212254720,
        memory_requested_bytes: 8589934592,
      },
    });
    vi.spyOn(clustersApi, 'listNodes').mockResolvedValue([]);

    render(
      <MemoryRouter initialEntries={[`/clusters/${sampleCluster.id}`]}>
        <Routes>
          <Route path="/clusters/:clusterId" element={<ClusterDetailPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('1 of 3 nodes NotReady')).toBeInTheDocument();
    expect(screen.getByText('Insecure Skip TLS Verify')).toBeInTheDocument();
    expect(screen.getByText('tier=core')).toBeInTheDocument();
  });

  it('protects system namespaces from deletion and enforces name confirmation on business namespaces', async () => {
    const user = userEvent.setup();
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
        total_nodes: 3,
        ready_nodes: 3,
        total_pods: 42,
        cpu_capacity_milli: 16000,
        cpu_allocatable_milli: 15000,
        cpu_requested_milli: 4500,
        memory_capacity_bytes: 34359738368,
        memory_allocatable_bytes: 32212254720,
        memory_requested_bytes: 8589934592,
      },
    });

    vi.spyOn(namespacesApi, 'list').mockResolvedValue({
      items: [
        {
          name: 'order-service',
          display_name: 'Orders',
          description: 'Business namespace',
          creator: 'admin',
          status: 'Active',
          is_system: false,
          labels: {
            team: 'commerce',
            env: 'prod',
            owner: 'platform',
            tier: 'critical',
          },
          quota_usage: {
            configured: true,
            cpu_request_hard_milli: 4000,
            cpu_request_used_milli: 1000,
            cpu_limit_hard_milli: 8000,
            cpu_limit_used_milli: 2000,
            memory_request_hard_bytes: 8589934592,
            memory_request_used_bytes: 2147483648,
            memory_limit_hard_bytes: 17179869184,
            memory_limit_used_bytes: 4294967296,
            pods_hard: 50,
            pods_used: 8,
          },
          created_at: '2026-11-30T03:30:00Z',
        },
        {
          name: 'kube-system',
          display_name: '',
          description: '',
          creator: '',
          status: 'Active',
          is_system: true,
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
          created_at: '2026-11-30T03:00:00Z',
        },
      ],
      total: 2,
      page: 1,
      page_size: 20,
    });

    const removeSpy = vi.spyOn(namespacesApi, 'remove').mockResolvedValue({ deleted: true });

    render(
      <MemoryRouter initialEntries={[`/namespaces?cluster=${sampleCluster.id}`]}>
        <Routes>
          <Route path="/namespaces" element={<NamespaceListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('order-service')).toBeInTheDocument();
    expect(screen.getByText('kube-system')).toBeInTheDocument();

    // Hovering +2 label overflow badge reveals all hidden labels in HoverCard
    const overflowBadge = screen.getByRole('button', { name: /All Labels \(4\)/i });
    expect(overflowBadge).toHaveTextContent('+2');
    await user.hover(overflowBadge);
    expect(await screen.findByText(/critical/i)).toBeInTheDocument();

    // Open menu for kube-system: Delete must be disabled
    await user.click(screen.getByRole('button', { name: /More actions for kube-system/i }));
    const sysDeleteItem = await screen.findByRole('menuitem', { name: /Delete Namespace/i });
    expect(sysDeleteItem).toHaveAttribute('data-disabled');
    await user.keyboard('{Escape}');

    // Open menu for order-service: Delete requires typing exact name
    await user.click(screen.getByRole('button', { name: /More actions for order-service/i }));
    await user.click(await screen.findByRole('menuitem', { name: /Delete Namespace/i }));

    const confirmBtn = screen.getByRole('button', { name: /Delete Namespace/i });
    expect(confirmBtn).toBeDisabled();

    await user.type(screen.getByPlaceholderText(/Type order-service to confirm/i), 'order-service');
    expect(confirmBtn).toBeEnabled();
    await user.click(confirmBtn);

    await waitFor(() =>
      expect(removeSpy).toHaveBeenCalledWith(sampleCluster.id, 'order-service'),
    );
  });

  it('localizes Active and Terminating namespace statuses in zh-CN', async () => {
    await i18n.changeLanguage('zh-CN');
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
        total_nodes: 3,
        ready_nodes: 3,
        total_pods: 42,
        cpu_capacity_milli: 16000,
        cpu_allocatable_milli: 15000,
        cpu_requested_milli: 4500,
        memory_capacity_bytes: 34359738368,
        memory_allocatable_bytes: 32212254720,
        memory_requested_bytes: 8589934592,
      },
    });
    vi.spyOn(namespacesApi, 'list').mockResolvedValue({
      items: [
        {
          name: 'app-prod',
          display_name: '',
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
          created_at: '2026-11-30T03:30:00Z',
        },
        {
          name: 'old-ns',
          display_name: '',
          description: '',
          creator: 'admin',
          status: 'Terminating',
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
          created_at: '2026-11-30T03:00:00Z',
        },
      ],
      total: 2,
      page: 1,
      page_size: 20,
    });

    render(
      <MemoryRouter initialEntries={[`/namespaces?cluster=${sampleCluster.id}`]}>
        <Routes>
          <Route path="/namespaces" element={<NamespaceListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('正常')).toBeInTheDocument();
    expect(screen.getByText('删除中')).toBeInTheDocument();
  });
});
