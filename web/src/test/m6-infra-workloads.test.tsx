import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { toast } from 'sonner';
import ClusterListPage from '@/pages/clusters/ClusterListPage';
import ClusterDetailPage from '@/pages/clusters/ClusterDetailPage';
import NodeListPage from '@/pages/clusters/NodeListPage';
import NamespaceListPage from '@/pages/namespaces/NamespaceListPage';
import { StatefulSetListPage, DeploymentListPage } from '@/pages/workloads/WorkloadListPage';
import PodListPage from '@/pages/workloads/PodListPage';
import { ClusterEventsPage } from '@/pages/events/ClusterEventsPage';
import { HpaListPage, PdbListPage, ReplicaSetListPage } from '@/pages/workloads/AutoscalingAvailabilityPage';
import { ClusterImportSheet } from '@/components/resource-actions/ClusterImportSheet';
import { NodeWebSshSheet } from '@/components/resource-actions/NodeWebSshSheet';
import { NamespaceDetailSheet } from '@/components/resource-actions/NamespaceDetailSheet';
import { WorkloadDetailSheet } from '@/components/resource-actions/WorkloadDetailSheet';
import { PodDetailSheet } from '@/components/resource-actions/PodDetailSheet';
import { PodLogStreamViewer } from '@/components/resource-actions/PodLogStreamViewer';
import { WorkloadTopologyGraph } from '@/components/resource-actions/WorkloadTopologyGraph';
import { filterExecutableContainers } from '@/components/resource-actions/TerminalChrome';
import { clustersApi, type Cluster, type ClusterNode } from '@/api/modules/clusters';
import { namespacesApi } from '@/api/modules/namespaces';
import { tasksApi } from '@/api/modules/tasks';
import { k8sResourcesApi } from '@/api/modules/k8sResources';
import { useStore } from '@/store/useStore';
import { identity } from './rbac-fixtures';

const sampleCluster: Cluster = {
  id: 'c1',
  code: 'prod-01',
  name: 'Prod 01',
  description: '',
  environment: 'prod',
  region: 'cn-shanghai',
  labels: { tier: 'core' },
  connection_mode: 'agent',
  api_server_url: 'https://10.0.0.10:6443',
  proxy_url: 'http://proxy.internal:7890',
  insecure_skip_tls_verify: false,
  cluster_uid: 'uid-c1',
  enabled: true,
  status: 'ready',
  status_message: '',
  kubernetes_version: 'v1.32.2',
  node_count: 2,
  node_ready_count: 2,
  namespace_count: 5,
  pod_count: 20,
  cpu_capacity_milli: 8000,
  cpu_allocatable_milli: 7600,
  cpu_requested_milli: 2000,
  memory_capacity_bytes: 17179869184,
  memory_allocatable_bytes: 16106127360,
  memory_requested_bytes: 4294967296,
  api_latency_ms: 8,
  last_synced_at: '2026-12-01T08:00:00Z',
  version: 1,
  created_at: '2026-12-01T08:00:00Z',
  updated_at: '2026-12-01T08:00:00Z',
};

const sampleNode: ClusterNode = {
  name: 'node-01',
  roles: ['worker'],
  status: 'Ready',
  unschedulable: false,
  memory_pressure: true,
  internal_ip: '10.0.0.11',
  kubelet_version: 'v1.32.2',
  container_runtime: 'containerd://1.7.20',
  os_image: 'Ubuntu 24.04',
  kernel_version: '6.8.0',
  architecture: 'amd64',
  cpu_capacity_milli: 4000,
  cpu_allocatable_milli: 4000,
  cpu_requested_milli: 2000,
  cpu_limit_milli: 6000,
  memory_capacity_bytes: 8589934592,
  memory_allocatable_bytes: 8589934592,
  memory_requested_bytes: 2147483648,
  memory_limit_bytes: 4294967296,
  pod_count: 10,
  pod_capacity: 110,
  labels: { 'kubernetes.io/hostname': 'node-01', team: 'infra' },
  taints: [{ key: 'node.kubernetes.io/unreachable', effect: 'NoSchedule' }, { key: 'gpu', value: 'a100', effect: 'NoSchedule' }],
  created_at: '2026-12-01T08:00:00Z',
};

describe('M6 Infra, Workloads, Pods, Events & Autoscaling', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    useStore.setState({
      identity: {
        ...identity,
        permissions: [
          'clusters.read', 'clusters.write', 'nodes.ssh',
          'namespaces.read', 'namespaces.write',
          'workloads.read', 'workloads.write', 'pods.exec',
          'resources.read', 'resources.write',
        ],
      },
      activeClusterId: 'c1',
      activeNamespace: 'default',
    });
    vi.spyOn(clustersApi, 'list').mockResolvedValue({
      items: [sampleCluster],
      total: 1,
      page: 1,
      page_size: 20,
      summary: {
        total_clusters: 1, ready_clusters: 1, abnormal_clusters: 0, disabled_clusters: 0,
        total_nodes: 2, ready_nodes: 2, total_pods: 20,
        cpu_capacity_milli: 8000, cpu_allocatable_milli: 7600, cpu_requested_milli: 2000,
        memory_capacity_bytes: 17179869184, memory_allocatable_bytes: 16106127360, memory_requested_bytes: 4294967296,
      },
    });
    vi.spyOn(namespacesApi, 'list').mockResolvedValue({
      items: [
        {
          name: 'default',
          display_name: 'Default',
          description: '',
          creator: 'alice',
          status: 'Active',
          is_system: false,
          labels: {},
          quota_usage: {
            configured: true,
            cpu_request_hard_milli: 0, cpu_request_used_milli: 0,
            cpu_limit_hard_milli: 4000, cpu_limit_used_milli: 1000,
            memory_request_hard_bytes: 0, memory_request_used_bytes: 0,
            memory_limit_hard_bytes: 4294967296, memory_limit_used_bytes: 1073741824,
            pods_hard: 20, pods_used: 5,
          },
          created_at: '2026-12-01T08:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });
  });

  it('R1.3b, R2.1 & R2.7: ClusterImportSheet degraded precheck, ClusterListPage sync status check & async sync', async () => {
    const user = userEvent.setup();
    const errToastSpy = vi.spyOn(toast, 'error').mockImplementation(() => '');
    const warnToastSpy = vi.spyOn(toast, 'warning').mockImplementation(() => '');

    vi.spyOn(clustersApi, 'sync')
      .mockResolvedValueOnce({ ...sampleCluster, status: 'unreachable', status_message: 'timeout dial' })
      .mockResolvedValueOnce({ ...sampleCluster, status: 'degraded', status_message: '1 node NotReady' });
    const asyncSpy = vi.spyOn(tasksApi, 'submitClusterSync').mockResolvedValue({
      id: 't1', task_id: 'task-sync-1', type: 'cluster_sync', status: 'pending', target: 'c1', progress: 0,
      created_at: '2026-12-01T08:00:00Z', updated_at: '2026-12-01T08:00:00Z',
    });

    const { unmount } = render(
      <MemoryRouter initialEntries={['/clusters']}>
        <Routes>
          <Route path="/clusters" element={<ClusterListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('Prod 01')).toBeInTheDocument();

    // Async sync button
    await user.click(screen.getByRole('button', { name: /Async Sync|clusters\.actions\.asyncSync/i }));
    await waitFor(() => expect(asyncSpy).toHaveBeenCalledWith('c1'));

    // Sync unreachable -> toast.error
    await user.click(screen.getByRole('button', { name: /More actions/i }));
    await user.click(await screen.findByRole('menuitem', { name: /Sync Status Now/i }));
    await waitFor(() => expect(errToastSpy).toHaveBeenCalledWith('timeout dial'));

    // Sync degraded -> toast.warning
    await user.click(screen.getByRole('button', { name: /More actions/i }));
    await user.click(await screen.findByRole('menuitem', { name: /Sync Status Now/i }));
    await waitFor(() => expect(warnToastSpy).toHaveBeenCalledWith('1 node NotReady'));

    unmount();

    // ClusterImportSheet degraded precheck shows namespace_count, pod_count, cluster_uid
    const testConn = vi.fn().mockResolvedValue({
      reachable: true,
      api_server_url: 'https://10.0.0.20:6443',
      kubernetes_version: 'v1.32.2',
      cluster_uid: 'uid-degraded-1',
      node_count: 3,
      node_ready_count: 2,
      namespace_count: 9,
      pod_count: 77,
      api_latency_ms: 15,
      status: 'degraded',
      message: '1 node NotReady',
    });
    render(
      <ClusterImportSheet
        open
        mode="create"
        onOpenChange={() => {}}
        onTestConnection={testConn}
        onCreate={vi.fn()}
        onRotateCredential={vi.fn()}
      />,
    );
    await user.type(screen.getByLabelText(/KubeConfig YAML/i), 'apiVersion: v1\nkind: Config');
    await user.click(screen.getByRole('button', { name: /Test Connection/i }));
    expect(await screen.findByText(/1 node NotReady/)).toBeInTheDocument();
    expect(screen.getByText(/UID: uid-degraded-1/)).toBeInTheDocument();
    expect(screen.getByText(/Namespaces: 9|clusters\.form\.precheckNamespaces/)).toBeInTheDocument();
    expect(screen.getByText(/Pods: 77|clusters\.form\.precheckPods/)).toBeInTheDocument();
  });

  it('R3.1 & R2.1: ClusterDetailPage renders diagnostics, cert warning, kubelet skew, connection_mode, proxy_url', async () => {
    vi.spyOn(clustersApi, 'get').mockResolvedValue(sampleCluster);
    vi.spyOn(clustersApi, 'listNodes').mockResolvedValue([sampleNode]);
    vi.spyOn(k8sResourcesApi, 'getNodeMetrics').mockResolvedValue({ available: false, items: {} });
    vi.spyOn(clustersApi, 'getDiagnostics').mockResolvedValue({
      cluster_id: 'c1',
      cluster_name: 'Prod 01',
      checked_at: '2026-12-01T08:00:00Z',
      overall_status: 'degraded',
      api_server_url: 'https://10.0.0.10:6443',
      readyz_status: 'ok',
      checks: [{ key: 'apiserver_tcp', name: 'API Server TCP', status: 'ok', latency_ms: 4 }],
      control_plane: [{ name: 'etcd', status: 'ok' }],
      core_components: [{ key: 'coredns', name: 'CoreDNS', status: 'ok', version: '1.11.3' }],
      cert_expiry: { has_client_cert: true, days_until_expiry: 10, expired: false, cert_expiry_warning: true, message: 'Cert expires in 10 days' },
      kubelet_skew: { versions: ['v1.31.0', 'v1.32.2'], min_version: 'v1.31.0', max_version: 'v1.32.2', minor_skew: 1, has_skew: true, message: 'Kubelet skew detected' },
      metrics_available: true,
      node_count: 2, node_ready_count: 2, unready_node_count: 0, cordoned_node_count: 0,
      pod_count: 20, pod_capacity: 220, pod_phase_counts: { Running: 18, Pending: 2 },
      cpu_capacity_milli: 8000, cpu_allocatable_milli: 7600, cpu_requested_milli: 2000, cpu_limit_milli: 9000, cpu_used_milli: 1200,
      memory_capacity_bytes: 17179869184, memory_allocatable_bytes: 16106127360, memory_requested_bytes: 4294967296, memory_limit_bytes: 8589934592, memory_used_bytes: 2147483648,
    });

    render(
      <MemoryRouter initialEntries={['/clusters/c1']}>
        <Routes>
          <Route path="/clusters/:clusterId" element={<ClusterDetailPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('Cert expires in 10 days')).toBeInTheDocument();
    expect(screen.getByText('Kubelet skew detected')).toBeInTheDocument();
    expect(screen.getByText('CoreDNS')).toBeInTheDocument();
    expect(screen.getByText(/Agent Tunnel|clusters\.detail\.modeAgent/i)).toBeInTheDocument();
    expect(screen.getByText('http://proxy.internal:7890')).toBeInTheDocument();
  });

  it('R1.2b, R1.5b, R2.2 & R3.2: NodeListPage SSH perm isolation, locked system labels/taints, drain preview/async & host key reset', async () => {
    const user = userEvent.setup();
    // User with ONLY clusters.read + nodes.ssh (no clusters.write!)
    useStore.setState({
      identity: { ...identity, permissions: ['clusters.read', 'nodes.ssh'] },
    });
    vi.spyOn(clustersApi, 'listNodes').mockResolvedValue([sampleNode]);
    vi.spyOn(k8sResourcesApi, 'getNodeMetrics').mockResolvedValue({ available: false, items: {} });

    const { unmount } = render(
      <MemoryRouter initialEntries={['/nodes']}>
        <Routes>
          <Route path="/nodes" element={<NodeListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('node-01')).toBeInTheDocument();
    // 150% oversubscription should NOT be clamped to 100%
    expect(screen.getAllByText(/150%/).length).toBeGreaterThanOrEqual(2);

    await user.click(screen.getByRole('button', { name: /More actions/i }));
    expect(await screen.findByRole('menuitem', { name: /SSH Terminal/i })).toBeInTheDocument();
    expect(screen.queryByRole('menuitem', { name: /Cordon/i })).not.toBeInTheDocument();
    unmount();

    // Now test with clusters.write: locked system labels/taints & drain preview + async
    useStore.setState({
      identity: { ...identity, permissions: ['clusters.read', 'clusters.write', 'nodes.ssh'] },
    });
    vi.spyOn(clustersApi, 'previewNodeDrain').mockResolvedValue({
      node: 'node-01', unschedulable: false, total_pods: 3, evictable_pods: 2,
      daemonset_pods: 1, emptydir_pods: 1, unmanaged_pods: 0, mirror_pods: 0, pdb_blocked_pods: 0,
      matching_pdbs: [],
      pods: [{ namespace: 'default', name: 'web-0', phase: 'Running', category: 'evictable', will_evict: true }],
      warnings: ['1 Pod uses emptyDir'],
    });
    const asyncDrainSpy = vi.spyOn(tasksApi, 'submitNodeDrain').mockResolvedValue({
      id: 't2', task_id: 'task-drain-1', type: 'node_drain', status: 'pending', target: 'node-01', progress: 0,
      created_at: '2026-12-01T08:00:00Z', updated_at: '2026-12-01T08:00:00Z',
    });

    const { unmount: unmount2 } = render(
      <MemoryRouter initialEntries={['/nodes']}>
        <Routes>
          <Route path="/nodes" element={<NodeListPage />} />
        </Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText('node-01')).toBeInTheDocument();

    // Meta dialog locks system taint & label
    await user.click(screen.getByRole('button', { name: /More actions/i }));
    await user.click(await screen.findByRole('menuitem', { name: /Edit Labels \/ Taints/i }));
    expect(await screen.findByDisplayValue('node.kubernetes.io/unreachable')).toBeDisabled();
    expect(screen.getByDisplayValue('gpu')).toBeEnabled();
    await user.click(screen.getByRole('tab', { name: /Labels/i }));
    expect(screen.getByDisplayValue('kubernetes.io/hostname')).toBeDisabled();
    expect(screen.getByDisplayValue('team')).toBeEnabled();
    await user.keyboard('{Escape}');

    // Drain dialog shows preview + timeout_seconds + async submit
    await user.click(screen.getByRole('button', { name: /More actions/i }));
    await user.click(await screen.findByRole('menuitem', { name: /Drain Node/i }));
    expect(await screen.findByText('1 Pod uses emptyDir')).toBeInTheDocument();
    expect(screen.getByLabelText(/Timeout/i)).toHaveValue(300);
    await user.click(screen.getByLabelText(/Run asynchronously in Task Center|nodes\.drainDialog\.runAsyncLabel/i));
    await user.click(screen.getByRole('button', { name: /Submit Async Drain|nodes\.drainDialog\.submitAsync/i }));
    await waitFor(() => expect(asyncDrainSpy).toHaveBeenCalledWith(expect.objectContaining({
      cluster_id: 'c1',
      node_name: 'node-01',
      timeout_seconds: 300,
    })));
    unmount2();

    // NodeWebSshSheet host_key_fingerprint + resetNodeSSHHostKey
    vi.spyOn(clustersApi, 'getNodeSSHProfile').mockResolvedValue({
      saved: true, host: '10.0.0.11', port: 22, username: 'root', auth_type: 'password',
      has_secret: true, has_passphrase: false, host_key_fingerprint: 'SHA256:abcdef12345',
    });
    const resetSpy = vi.spyOn(clustersApi, 'resetNodeSSHHostKey').mockResolvedValue({
      saved: true, host: '10.0.0.11', port: 22, username: 'root', auth_type: 'password',
      has_secret: true, has_passphrase: false, host_key_fingerprint: '',
    });
    render(<NodeWebSshSheet open clusterId="c1" node={sampleNode} onOpenChange={() => {}} />);
    expect(await screen.findByText('SHA256:abcdef12345')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Reset HostKey|nodes\.ssh\.resetHostKey/i }));
    await waitFor(() => expect(resetSpy).toHaveBeenCalledWith('c1', 'node-01'));
  });

  it('R2.3 & R3.3: NamespaceListPage Limit-only & creator; NamespaceDetailSheet summary & PSA', async () => {
    const user = userEvent.setup();
    const { unmount } = render(
      <MemoryRouter initialEntries={['/namespaces?cluster=c1']}>
        <Routes>
          <Route path="/namespaces" element={<NamespaceListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('default')).toBeInTheDocument();
    expect(screen.getByText('alice')).toBeInTheDocument();
    expect(screen.queryByText('Unlimited')).not.toBeInTheDocument();
    unmount();

    vi.spyOn(namespacesApi, 'get').mockResolvedValue({
      name: 'old-ns',
      display_name: '',
      description: '',
      creator: 'admin',
      status: 'Terminating',
      is_system: false,
      labels: { 'pod-security.kubernetes.io/enforce': 'baseline' },
      psa_labels: { 'pod-security.kubernetes.io/enforce': 'baseline' },
      annotations: {},
      managed_quota: { enabled: false },
      quota_usage: {
        configured: false,
        cpu_request_hard_milli: 0, cpu_request_used_milli: 0,
        cpu_limit_hard_milli: 0, cpu_limit_used_milli: 0,
        memory_request_hard_bytes: 0, memory_request_used_bytes: 0,
        memory_limit_hard_bytes: 0, memory_limit_used_bytes: 0,
        pods_hard: 0, pods_used: 0,
      },
      finalizers: ['kubernetes'],
      conditions: [{ type: 'NamespaceContentRemaining', status: 'True', reason: 'SomeResourcesRemain', message: '1 pod left' }],
      resource_summary: {
        deployments: { total: 2, abnormal: 1 },
        statefulsets: { total: 0 },
        daemonsets: { total: 0 },
        jobs: { total: 0 },
        cronjobs: { total: 0 },
        pods: { total: 3 },
        services: { total: 1 },
        pvcs: { total: 1 },
        secrets: { total: 2 },
        configmaps: { total: 1 },
      },
      yaml: 'kind: Namespace',
      created_at: '2026-12-01T08:00:00Z',
    });
    const psaSpy = vi.spyOn(namespacesApi, 'updatePSA').mockResolvedValue({} as never);

    render(<NamespaceDetailSheet open clusterId="c1" namespaceName="old-ns" onOpenChange={() => {}} />);
    expect(await screen.findByText(/Finalizers:/)).toBeInTheDocument();
    expect(screen.getByText('kubernetes')).toBeInTheDocument();
    expect(screen.getByText('1 !')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /Configure PSA|namespaces\.detail\.configurePsa/i }));
    await user.click(screen.getByRole('button', { name: /Save Changes/i }));
    await waitFor(() => expect(psaSpy).toHaveBeenCalledWith('c1', 'old-ns', expect.objectContaining({ enforce: 'baseline' })));
  });

  it('R1.5e & R3.4: StatefulSetListPage excludes paused/failed; WorkloadDetailSheet uses server-side endpoints & quickUpdateWorkload', async () => {
    const user = userEvent.setup();
    vi.spyOn(k8sResourcesApi, 'listWorkloads').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 });

    const { unmount } = render(
      <MemoryRouter initialEntries={['/statefulsets?cluster=c1&namespace=default']}>
        <Routes>
          <Route path="/statefulsets" element={<StatefulSetListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    const statusGroup = await screen.findByRole('radiogroup', { name: /Status/i });
    const updatingRadio = within(statusGroup).getByRole('radio', { name: /Updating/i });
    expect(updatingRadio).toBeInTheDocument();
    expect(within(statusGroup).getByRole('radio', { name: /Stopped/i })).toBeInTheDocument();
    expect(within(statusGroup).queryByRole('radio', { name: /Paused/i })).not.toBeInTheDocument();
    expect(within(statusGroup).queryByRole('radio', { name: /Failed/i })).not.toBeInTheDocument();
    await user.click(updatingRadio);
    expect(updatingRadio).toHaveAttribute('aria-checked', 'true');
    unmount();

    vi.spyOn(k8sResourcesApi, 'getWorkload').mockResolvedValue({
      kind: 'deployments',
      name: 'web',
      namespace: 'default',
      status: 'Running',
      desired_replicas: 2,
      ready_replicas: 2,
      updated_replicas: 2,
      available_replicas: 2,
      images: ['nginx:1.27'],
      selector: 'app=web',
      strategy: 'RollingUpdate',
      max_surge: '25%',
      max_unavailable: '0',
      service_account_name: 'web-sa',
      containers: [{ name: 'web', image: 'nginx:1.27', ports: ['80/TCP'], command: ['/bin/sh'], env: [{ name: 'PORT', value: '80' }] }],
      conditions: [],
      labels: { app: 'web' },
      annotations: { 'deployment.kubernetes.io/revision': '2' },
      yaml: 'kind: Deployment',
      created_at: '2026-12-01T08:00:00Z',
    });
    const wlPodsSpy = vi.spyOn(k8sResourcesApi, 'listWorkloadPods').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 200 });
    const wlEventsSpy = vi.spyOn(k8sResourcesApi, 'listWorkloadEvents').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 200 });
    const wlRevSpy = vi.spyOn(k8sResourcesApi, 'listWorkloadRevisions').mockResolvedValue({ items: [] });
    vi.spyOn(k8sResourcesApi, 'listHPAs').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 100 });
    vi.spyOn(k8sResourcesApi, 'listPDBs').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 100 });
    const quickSpy = vi.spyOn(k8sResourcesApi, 'quickUpdateWorkload').mockResolvedValue({
      kind: 'deployments', name: 'web', namespace: 'default', status: 'Running',
      desired_replicas: 3, ready_replicas: 3, updated_replicas: 3, available_replicas: 3,
      images: ['nginx:1.28'], selector: 'app=web', strategy: 'RollingUpdate',
      containers: [{ name: 'web', image: 'nginx:1.28', ports: ['80/TCP'] }], conditions: [],
      labels: {}, annotations: {}, yaml: 'kind: Deployment', created_at: '2026-12-01T08:00:00Z',
    });

    render(
      <WorkloadDetailSheet
        open
        clusterId="c1"
        namespace="default"
        kind="deployments"
        workloadName="web"
        onOpenChange={() => {}}
        onOpenPodLogs={() => {}}
      />,
    );

    expect(await screen.findByText('web-sa')).toBeInTheDocument();
    await waitFor(() => {
      expect(wlPodsSpy).toHaveBeenCalled();
      expect(wlEventsSpy).toHaveBeenCalled();
      expect(wlRevSpy).toHaveBeenCalled();
    });

    await user.click(screen.getByRole('button', { name: /Quick Update|workloads\.actions\.quickUpdate/i }));
    await user.click(screen.getByRole('button', { name: /Save Changes/i }));
    await waitFor(() => expect(quickSpy).toHaveBeenCalledWith('c1', 'default', 'deployments', 'web', expect.any(Object)));
  });

  it('R1.5d, R2.5 & R3.5: PodListPage NotReady & static Req/Lim; PodDetailSheet OOMKilled/evict/probe; PodLogStreamViewer since_seconds & download; TerminalChrome filters completed init', async () => {
    const user = userEvent.setup();
    vi.spyOn(k8sResourcesApi, 'listPods').mockResolvedValue({
      items: [{
        name: 'api-0', namespace: 'default', status: 'NotReady', phase: 'Running',
        ready_containers: 0, total_containers: 1, restarts: 2,
        pod_ip: '10.244.0.9', host_ip: '10.0.0.11', node_name: 'node-01', qos_class: 'Burstable',
        cpu_request_milli: 250, cpu_limit_milli: 500, memory_request_bytes: 134217728, memory_limit_bytes: 268435456,
        containers: [], labels: {}, created_at: '2026-12-01T08:00:00Z',
      }],
      total: 1, page: 1, page_size: 20,
    });
    vi.spyOn(k8sResourcesApi, 'getPodMetrics').mockResolvedValue({ available: false, items: {} });

    const { unmount } = render(
      <MemoryRouter initialEntries={['/pods?cluster=c1&namespace=default']}>
        <Routes>
          <Route path="/pods" element={<PodListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('api-0')).toBeInTheDocument();
    expect(screen.getByText(/250m\/500m/)).toBeInTheDocument();
    const statusCombo = screen.getByRole('combobox', { name: /Status/i });
    await user.click(statusCombo);
    expect(await screen.findByRole('option', { name: /NotReady/i })).toBeInTheDocument();
    await user.keyboard('{Escape}');
    unmount();

    // PodDetailSheet last_termination_state + evictPod + probePodPortForwardHTTP
    vi.spyOn(k8sResourcesApi, 'getPod').mockResolvedValue({
      name: 'api-0', namespace: 'default', status: 'NotReady', phase: 'Running',
      reason: 'ContainersNotReady', message: 'container web is not ready',
      ready_containers: 0, total_containers: 1, restarts: 2,
      pod_ip: '10.244.0.9', host_ip: '10.0.0.11', node_name: 'node-01', qos_class: 'Burstable',
      containers: [{
        name: 'web', image: 'nginx:1.27', ready: false, restart_count: 2, state: 'Waiting', reason: 'CrashLoopBackOff',
        last_termination_state: { reason: 'OOMKilled', exit_code: 137, finished_at: '2026-12-01T08:05:00Z' },
      }],
      conditions: [{ type: 'Ready', status: 'False', reason: 'ContainersNotReady', message: 'not ready' }],
      labels: {}, annotations: {}, yaml: 'kind: Pod', created_at: '2026-12-01T08:00:00Z',
    });
    vi.spyOn(k8sResourcesApi, 'listEvents').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 100 });
    const probeSpy = vi.spyOn(k8sResourcesApi, 'probePodPortForwardHTTP').mockResolvedValue({
      status_code: 200, headers: {}, body: 'ok', latency_ms: 4,
    });

    const { unmount: unmount2 } = render(<PodDetailSheet open clusterId="c1" namespace="default" podName="api-0" onOpenChange={() => {}} />);
    expect(await screen.findByText(/OOMKilled/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Port-Forward|pods\.actions\.portForward/i }));
    await user.click(await screen.findByRole('button', { name: /Send HTTP Probe|pods\.portForward\.sendProbe/i }));
    await waitFor(() => expect(probeSpy).toHaveBeenCalledWith('c1', 'default', 'api-0', expect.objectContaining({ port: 80, method: 'GET', path: '/' })));
    expect(await screen.findByText('HTTP 200')).toBeInTheDocument();
    unmount2();

    // PodLogStreamViewer since_seconds & downloadPodLogs
    const getLogsSpy = vi.spyOn(k8sResourcesApi, 'getPodLogs').mockResolvedValue({
      pod_name: 'api-0', namespace: 'default', container: 'web', tail_lines: 200, truncated: false, content: 'hello\n',
    });
    const dlSpy = vi.spyOn(k8sResourcesApi, 'downloadPodLogs').mockResolvedValue(new Blob(['hello\n']));
    render(
      <PodLogStreamViewer
        clusterId="c1" namespace="default" podName="api-0"
        containers={[{ name: 'web', image: 'nginx', ready: true, restart_count: 0, state: 'Running' }]}
        selectedContainer="web" onSelectContainer={() => {}}
      />,
    );
    await waitFor(() => expect(getLogsSpy).toHaveBeenCalled());
    await user.click(screen.getByRole('combobox', { name: /Time range|pods\.logs\.since/i }));
    await user.click(await screen.findByRole('option', { name: '1h' }));
    await waitFor(() => expect(getLogsSpy).toHaveBeenLastCalledWith('c1', 'default', 'api-0', expect.objectContaining({ since_seconds: 3600 })));
    await user.click(screen.getByRole('button', { name: /Export \.log/i }));
    await waitFor(() => expect(dlSpy).toHaveBeenCalled());

    // filterExecutableContainers excludes completed init containers
    const filtered = filterExecutableContainers([
      { name: 'init-db', image: 'busybox', ready: false, restart_count: 0, state: 'Terminated', init: true, exit_code: 0 },
      { name: 'app', image: 'nginx', ready: true, restart_count: 0, state: 'Running' },
    ]);
    expect(filtered.map((c) => c.name)).toEqual(['app']);
  });

  it('R4.1, R4.3 & R4.6: ClusterEventsPage, HpaListPage, PdbListPage, ReplicaSetListPage render cleanly', async () => {
    const evSpy = vi.spyOn(clustersApi, 'listClusterEvents').mockResolvedValue({
      items: [{
        name: 'ev-1', namespace: 'default', type: 'Warning', reason: 'BackOff', message: 'Back-off restarting failed container',
        count: 3, source: 'kubelet', involved_kind: 'Pod', involved_name: 'api-0',
        first_seen: '2026-12-01T08:00:00Z', last_seen: '2026-12-01T08:05:00Z',
      }],
      total: 1, page: 1, page_size: 50,
    });
    vi.spyOn(k8sResourcesApi, 'listHPAs').mockResolvedValue({
      items: [{ name: 'web-hpa', namespace: 'default', target_kind: 'Deployment', target_name: 'web', min_replicas: 2, max_replicas: 10, current_replicas: 3, desired_replicas: 3, metrics_summary: ['cpu: 45%/70%'], labels: {}, created_at: '2026-12-01T08:00:00Z' }],
      total: 1, page: 1, page_size: 20,
    });
    vi.spyOn(k8sResourcesApi, 'listPDBs').mockResolvedValue({
      items: [{ name: 'web-pdb', namespace: 'default', min_available: '1', current_healthy: 2, desired_healthy: 1, disruptions_allowed: 1, expected_pods: 2, selector: 'app=web', labels: {}, created_at: '2026-12-01T08:00:00Z' }],
      total: 1, page: 1, page_size: 20,
    });
    vi.spyOn(k8sResourcesApi, 'listReplicaSets').mockResolvedValue({
      items: [{ name: 'web-abc12', namespace: 'default', desired_replicas: 2, ready_replicas: 2, available_replicas: 2, owner_kind: 'Deployment', owner_name: 'web', revision: '2', images: ['nginx:1.27'], selector: 'app=web', labels: {}, created_at: '2026-12-01T08:00:00Z' }],
      total: 1, page: 1, page_size: 20,
    });

    const r1 = render(
      <MemoryRouter initialEntries={['/events?cluster=c1&namespace=_all']}>
        <Routes><Route path="/events" element={<ClusterEventsPage />} /></Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText('Back-off restarting failed container')).toBeInTheDocument();
    expect(evSpy).toHaveBeenCalled();
    r1.unmount();

    const r2 = render(
      <MemoryRouter initialEntries={['/hpas?cluster=c1&namespace=default']}>
        <Routes><Route path="/hpas" element={<HpaListPage />} /></Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText('web-hpa')).toBeInTheDocument();
    r2.unmount();

    const r3 = render(
      <MemoryRouter initialEntries={['/pdbs?cluster=c1&namespace=default']}>
        <Routes><Route path="/pdbs" element={<PdbListPage />} /></Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText('web-pdb')).toBeInTheDocument();
    r3.unmount();

    const r4 = render(
      <MemoryRouter initialEntries={['/replicasets?cluster=c1&namespace=default']}>
        <Routes><Route path="/replicasets" element={<ReplicaSetListPage />} /></Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText('web-abc12')).toBeInTheDocument();
    r4.unmount();

    // Ensure DeploymentListPage import is also exercised
    expect(DeploymentListPage).toBeTypeOf('function');
  });

  it('Gate 2 Regressions: topology click after pan, PodListPage clears URL filters, PodLogStreamViewer __all__ & compound SGR, ClusterEventsPage/NamespaceDetailSheet RBAC', async () => {
    const user = userEvent.setup();

    // (a) WorkloadTopologyGraph: panning canvas does not suppress subsequent node click
    vi.spyOn(k8sResourcesApi, 'getWorkloadTopology').mockResolvedValue({
      root_id: 'dep-web',
      nodes: [
        { id: 'dep-web', kind: 'Deployment', name: 'web', namespace: 'default', layer: 2, status: 'healthy' },
        { id: 'pod-0', kind: 'Pod', name: 'web-pod-0', namespace: 'default', layer: 4, status: 'healthy' },
      ],
      edges: [{ source: 'dep-web', target: 'pod-0', label: 'owns' }],
    });
    const onInspectPod = vi.fn();
    const t1 = render(
      <WorkloadTopologyGraph
        clusterId="c1"
        namespace="default"
        kind="deployments"
        workloadName="web"
        onInspectPod={onInspectPod}
      />,
    );
    const podNode = await screen.findByText('web-pod-0');
    const nodeCard = podNode.closest('[data-topo-node]') as HTMLElement;
    const canvas = nodeCard.closest('.overflow-auto') as HTMLElement;
    fireEvent.mouseDown(canvas, { button: 0, clientX: 100, clientY: 100 });
    fireEvent.mouseMove(canvas, { clientX: 140, clientY: 120 });
    fireEvent.mouseUp(canvas);
    await new Promise((r) => setTimeout(r, 30));
    await user.click(nodeCard);
    expect(onInspectPod).toHaveBeenCalledWith('web-pod-0', 'default');
    t1.unmount();

    // (b) PodListPage: clearing URL-seeded node and label_selector via inputs clears API params
    const listPodsSpy = vi.spyOn(k8sResourcesApi, 'listPods').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 });
    vi.spyOn(k8sResourcesApi, 'getPodMetrics').mockResolvedValue({ available: false, items: {} });
    const t2 = render(
      <MemoryRouter initialEntries={['/pods?cluster=c1&namespace=default&node=node-01&label_selector=app%3Dweb']}>
        <Routes>
          <Route path="/pods" element={<PodListPage />} />
        </Routes>
      </MemoryRouter>,
    );
    await waitFor(() => expect(listPodsSpy).toHaveBeenCalledWith('c1', 'default', expect.objectContaining({
      node: 'node-01',
      label_selector: 'app=web',
    })));
    const nodeFilterInput = screen.getByPlaceholderText(/Filter node\.\.\.|pods\.filters\.nodePlaceholder/i);
    const selectorFilterInput = screen.getByPlaceholderText(/app=nginx,\.\.\.|pods\.filters\.selectorPlaceholder/i);
    await user.clear(nodeFilterInput);
    await user.clear(selectorFilterInput);
    await waitFor(() => expect(listPodsSpy).toHaveBeenLastCalledWith('c1', 'default', expect.objectContaining({
      node: undefined,
      label_selector: undefined,
    })), { timeout: 2000 });
    t2.unmount();

    // (c) PodLogStreamViewer: __all__ stays local (no leak to onSelectContainer), polls when follow=true, compound SGR \x1b[31;0;32m
    const getLogsSpy = vi.spyOn(k8sResourcesApi, 'getPodLogs').mockResolvedValue({
      pod_name: 'api-0',
      namespace: 'default',
      container: 'web',
      tail_lines: 200,
      truncated: false,
      content: '\x1b[31;0;32mgreen-after-reset\x1b[0m\n',
    });
    const dlSpy = vi.spyOn(k8sResourcesApi, 'downloadPodLogs').mockResolvedValue(new Blob(['ok']));
    const onSelectContainer = vi.fn();
    const t3 = render(
      <PodLogStreamViewer
        clusterId="c1"
        namespace="default"
        podName="api-0"
        containers={[
          { name: 'web', image: 'nginx', ready: true, restart_count: 0, state: 'Running' },
          { name: 'sidecar', image: 'envoy', ready: true, restart_count: 0, state: 'Running' },
        ]}
        selectedContainer="web"
        onSelectContainer={onSelectContainer}
      />,
    );
    const colored = await screen.findByText('green-after-reset');
    expect(colored).toHaveClass('text-emerald-400');

    await user.click(screen.getByRole('combobox', { name: /Container/i }));
    await user.click(await screen.findByRole('option', { name: /All Containers|pods\.logs\.allContainers/i }));
    await waitFor(() => expect(getLogsSpy).toHaveBeenLastCalledWith('c1', 'default', 'api-0', expect.objectContaining({
      container: '__all__',
    })));
    expect(onSelectContainer).not.toHaveBeenCalledWith('__all__');

    // Follow in __all__ mode triggers snapshot polling instead of WS
    const callCountBeforeFollow = getLogsSpy.mock.calls.length;
    await user.click(screen.getByRole('switch', { name: /Follow/i }));
    await waitFor(() => expect(getLogsSpy.mock.calls.length).toBeGreaterThan(callCountBeforeFollow));

    await user.click(screen.getByRole('button', { name: /Export \.log/i }));
    await waitFor(() => expect(dlSpy).toHaveBeenCalledWith('c1', 'default', 'api-0', expect.objectContaining({
      container: '__all__',
    })));
    t3.unmount();

    // (d) ClusterEventsPage RBAC gating & ReplicaSet jump + NamespaceDetailSheet RBAC gating
    useStore.setState({
      identity: { ...identity, permissions: ['clusters.read', 'workloads.read'] },
    });
    vi.spyOn(clustersApi, 'listClusterEvents').mockResolvedValue({
      items: [
        {
          name: 'ev-pvc', namespace: 'default', type: 'Warning', reason: 'WaitForFirstConsumer',
          message: 'waiting for pod', count: 1, source: 'pvc', involved_kind: 'PersistentVolumeClaim', involved_name: 'data-pvc',
          first_seen: '2026-12-01T08:00:00Z', last_seen: '2026-12-01T08:01:00Z',
        },
        {
          name: 'ev-rs', namespace: 'default', type: 'Normal', reason: 'SuccessfulCreate',
          message: 'created pod', count: 1, source: 'rs', involved_kind: 'ReplicaSet', involved_name: 'web-rs-1',
          first_seen: '2026-12-01T08:00:00Z', last_seen: '2026-12-01T08:02:00Z',
        },
      ],
      total: 2, page: 1, page_size: 50,
    });

    const t4 = render(
      <MemoryRouter initialEntries={['/events?cluster=c1&namespace=default']}>
        <Routes>
          <Route path="/events" element={<ClusterEventsPage />} />
          <Route path="/replicasets" element={<div>ReplicaSets Target Route</div>} />
        </Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText('data-pvc')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /data-pvc/i })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /web-rs-1/i }));
    expect(await screen.findByText('ReplicaSets Target Route')).toBeInTheDocument();
    t4.unmount();

    vi.spyOn(namespacesApi, 'get').mockResolvedValue({
      name: 'default', display_name: '', description: '', creator: 'admin', status: 'Active',
      is_system: false, labels: {}, annotations: {}, managed_quota: { enabled: false },
      quota_usage: {
        configured: false, cpu_request_hard_milli: 0, cpu_request_used_milli: 0,
        cpu_limit_hard_milli: 0, cpu_limit_used_milli: 0, memory_request_hard_bytes: 0,
        memory_request_used_bytes: 0, memory_limit_hard_bytes: 0, memory_limit_used_bytes: 0,
        pods_hard: 0, pods_used: 0,
      },
      resource_summary: {
        deployments: { total: 2 },
        statefulsets: { total: 0 },
        daemonsets: { total: 0 },
        jobs: { total: 0 },
        cronjobs: { total: 0 },
        pods: { total: 0 },
        services: { total: 3 },
        pvcs: { total: 0 },
        secrets: { total: 4 },
        configmaps: { total: 0 },
      },
      yaml: 'kind: Namespace',
      created_at: '2026-12-01T08:00:00Z',
    });
    render(
      <MemoryRouter>
        <NamespaceDetailSheet open clusterId="c1" namespaceName="default" onOpenChange={() => {}} />
      </MemoryRouter>,
    );
    expect(await screen.findByRole('link', { name: /Deployments/i })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: /Services/i })).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: /Secrets/i })).not.toBeInTheDocument();
  });
});
