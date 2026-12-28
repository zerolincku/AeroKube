import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import {
  DeploymentListPage,
  StatefulSetListPage,
  CronJobListPage,
} from '@/pages/workloads/WorkloadListPage';
import PodListPage from '@/pages/workloads/PodListPage';
import { SecretListPage } from '@/pages/resources/NetworkConfigPage';
import { clustersApi, type Cluster } from '@/api/modules/clusters';
import { namespacesApi, type ClusterNamespace } from '@/api/modules/namespaces';
import { k8sResourcesApi } from '@/api/modules/k8sResources';
import { useStore } from '@/store/useStore';
import { identity } from './rbac-fixtures';

const sampleCluster: Cluster = {
  id: '11111111-1111-1111-1111-111111111111',
  code: 'demo-cluster',
  name: 'Demo Cluster',
  description: '',
  environment: 'dev',
  region: 'local',
  labels: {},
  connection_mode: 'direct',
  api_server_url: 'https://10.0.0.1:6443',
  proxy_url: '',
  insecure_skip_tls_verify: true,
  cluster_uid: 'uid-demo',
  enabled: true,
  status: 'ready',
  status_message: '',
  kubernetes_version: 'v1.34.9',
  node_count: 2,
  node_ready_count: 2,
  namespace_count: 3,
  pod_count: 10,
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

describe('Workloads, Pods/Logs/Events, and Services/Config/Secret pages', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    useStore.setState({
      activeClusterId: '',
      activeNamespace: '',
      identity: {
        ...identity,
        permissions: [
          'clusters.read',
          'namespaces.read',
          'workloads.read',
          'workloads.write',
          'resources.write',
          'resources.secrets.write',
          'pods.exec',
          'resources.read',
          'resources.secrets.read',
        ],
      },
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
        total_nodes: 2,
        ready_nodes: 2,
        total_pods: 10,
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

  it('lists deployments and performs scale and rollout restart', async () => {
    const user = userEvent.setup();
    vi.spyOn(k8sResourcesApi, 'listWorkloads').mockResolvedValue({
      items: [
        {
          kind: 'deployments',
          name: 'api-gateway',
          namespace: 'default',
          status: 'Running',
          desired_replicas: 2,
          ready_replicas: 2,
          updated_replicas: 2,
          available_replicas: 2,
          images: ['registry.example.com:5000/vllm/vllm-openai:v0.19.0-x86_64'],
          labels: { app: 'api-gateway' },
          selector: 'app=api-gateway',
          strategy: 'RollingUpdate',
          created_at: '2026-11-30T08:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });
    const scaleSpy = vi.spyOn(k8sResourcesApi, 'scaleWorkload').mockResolvedValue({
      kind: 'deployments',
      name: 'api-gateway',
      namespace: 'default',
      status: 'Updating',
      desired_replicas: 4,
      ready_replicas: 2,
      updated_replicas: 2,
      available_replicas: 2,
      images: ['nginx:1.27'],
      labels: {},
      selector: 'app=api-gateway',
      strategy: 'RollingUpdate',
      created_at: '2026-11-30T08:00:00Z',
    });
    const restartSpy = vi.spyOn(k8sResourcesApi, 'restartWorkload').mockResolvedValue({
      kind: 'deployments',
      name: 'api-gateway',
      namespace: 'default',
      status: 'Updating',
      desired_replicas: 2,
      ready_replicas: 2,
      updated_replicas: 2,
      available_replicas: 2,
      images: ['nginx:1.27'],
      labels: {},
      selector: 'app=api-gateway',
      strategy: 'RollingUpdate',
      restarted_at: '2026-11-30T09:00:00Z',
      created_at: '2026-11-30T08:00:00Z',
    });

    render(
      <MemoryRouter initialEntries={[`/deployments?cluster=${sampleCluster.id}&namespace=default`]}>
        <Routes>
          <Route path="/deployments" element={<DeploymentListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('api-gateway')).toBeInTheDocument();
    expect(screen.queryByRole('tablist')).not.toBeInTheDocument();
    const imageBadge = screen.getByText('registry.example.com:5000/vllm/vllm-openai:v0.19.0-x86_64');
    await user.hover(imageBadge);
    expect(await screen.findByRole('tooltip')).toHaveTextContent(
      'registry.example.com:5000/vllm/vllm-openai:v0.19.0-x86_64',
    );
    await user.unhover(imageBadge);

    await user.click(screen.getByRole('button', { name: /More actions for api-gateway/i }));
    await user.click(await screen.findByRole('menuitem', { name: /Scale Replicas/i }));
    const replicaInput = screen.getByLabelText(/Desired Replicas/i);
    await user.clear(replicaInput);
    await user.type(replicaInput, '4');
    await user.click(screen.getByRole('button', { name: /Apply Replicas/i }));

    await waitFor(() =>
      expect(scaleSpy).toHaveBeenCalledWith(sampleCluster.id, 'default', 'deployments', 'api-gateway', 4),
    );

    await user.click(screen.getByRole('button', { name: /More actions for api-gateway/i }));
    await user.click(await screen.findByRole('menuitem', { name: /Rollout Restart/i }));
    await user.click(await screen.findByRole('button', { name: /Restart Workload/i }));

    await waitFor(() =>
      expect(restartSpy).toHaveBeenCalledWith(sampleCluster.id, 'default', 'deployments', 'api-gateway'),
    );
  });

  it('optimistically updates workload row after scale before refetch settles', async () => {
    const user = userEvent.setup();
    let resolveDelayedRefetch!: (
      value: Awaited<ReturnType<typeof k8sResourcesApi.listWorkloads>>,
    ) => void;
    const listSpy = vi
      .spyOn(k8sResourcesApi, 'listWorkloads')
      .mockResolvedValueOnce({
        items: [
          {
            kind: 'deployments',
            name: 'api-gateway',
            namespace: 'default',
            status: 'Healthy',
            desired_replicas: 2,
            ready_replicas: 2,
            updated_replicas: 2,
            available_replicas: 2,
            images: ['nginx:1.27'],
            labels: {},
            selector: 'app=api-gateway',
            strategy: 'RollingUpdate',
            created_at: '2026-11-30T08:00:00Z',
          },
        ],
        total: 1,
        page: 1,
        page_size: 20,
      })
      .mockImplementationOnce(
        () =>
          new Promise<Awaited<ReturnType<typeof k8sResourcesApi.listWorkloads>>>((resolve) => {
            resolveDelayedRefetch = resolve;
          }),
      );
    vi.spyOn(k8sResourcesApi, 'scaleWorkload').mockResolvedValue({
      kind: 'deployments',
      name: 'api-gateway',
      namespace: 'default',
      status: 'Updating',
      desired_replicas: 5,
      ready_replicas: 2,
      updated_replicas: 2,
      available_replicas: 2,
      images: ['nginx:1.27'],
      labels: {},
      selector: 'app=api-gateway',
      strategy: 'RollingUpdate',
      created_at: '2026-11-30T08:00:00Z',
    });

    render(
      <MemoryRouter initialEntries={[`/deployments?cluster=${sampleCluster.id}&namespace=default`]}>
        <Routes>
          <Route path="/deployments" element={<DeploymentListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    const hasReplicaCell = (expected: string) => (_content: string, node: Element | null) =>
      node?.tagName === 'TD' && node.textContent?.replace(/\s+/g, ' ').trim() === expected;

    expect(await screen.findByText(hasReplicaCell('2 / 2'))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /More actions for api-gateway/i }));
    await user.click(await screen.findByRole('menuitem', { name: /Scale Replicas/i }));
    const replicaInput = screen.getByLabelText(/Desired Replicas/i);
    await user.clear(replicaInput);
    await user.type(replicaInput, '5');
    await user.click(screen.getByRole('button', { name: /Apply Replicas/i }));

    // 即使后台 refetch 尚未返回，界面应已通过乐观更新立即显示 2 / 5
    expect(await screen.findByText(hasReplicaCell('2 / 5'))).toBeInTheDocument();
    expect(listSpy).toHaveBeenCalledTimes(2);
    resolveDelayedRefetch({
      items: [
        {
          kind: 'deployments',
          name: 'api-gateway',
          namespace: 'default',
          status: 'Updating',
          desired_replicas: 5,
          ready_replicas: 2,
          updated_replicas: 2,
          available_replicas: 2,
          images: ['nginx:1.27'],
          labels: {},
          selector: 'app=api-gateway',
          strategy: 'RollingUpdate',
          created_at: '2026-11-30T08:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });
    expect(await screen.findByText(hasReplicaCell('2 / 5'))).toBeInTheDocument();
  });

  it('displays pods, container logs, and namespace events', async () => {
    const user = userEvent.setup();
    vi.spyOn(k8sResourcesApi, 'listPods').mockResolvedValue({
      items: [
        {
          name: 'api-gateway-7d8f9',
          namespace: 'default',
          status: 'Running',
          phase: 'Running',
          ready_containers: 1,
          total_containers: 1,
          restarts: 1,
          pod_ip: '10.42.0.18',
          host_ip: '192.168.1.10',
          node_name: 'k3s-node-1',
          qos_class: 'Burstable',
          owner_kind: 'ReplicaSet',
          owner_name: 'api-gateway-abc',
          containers: [
            {
              name: 'nginx',
              image: 'nginx:1.27',
              ready: true,
              restart_count: 1,
              state: 'Running',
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
    vi.spyOn(k8sResourcesApi, 'getPod').mockResolvedValue({
      name: 'api-gateway-7d8f9',
      namespace: 'default',
      status: 'Running',
      phase: 'Running',
      ready_containers: 1,
      total_containers: 1,
      restarts: 1,
      pod_ip: '10.42.0.18',
      host_ip: '192.168.1.10',
      node_name: 'k3s-node-1',
      qos_class: 'Burstable',
      containers: [
        { name: 'nginx', image: 'nginx:1.27', ready: true, restart_count: 1, state: 'Running' },
      ],
      labels: {},
      annotations: {},
      conditions: [],
      yaml: 'kind: Pod',
      created_at: '2026-11-30T08:00:00Z',
    });
    vi.spyOn(k8sResourcesApi, 'getPodLogs').mockResolvedValue({
      pod_name: 'api-gateway-7d8f9',
      namespace: 'default',
      container: 'nginx',
      tail_lines: 200,
      truncated: false,
      content: '2026-11-30 GET /healthz 200 OK',
    });
    vi.spyOn(k8sResourcesApi, 'listEvents').mockResolvedValue({
      items: [
        {
          name: 'api-gateway-7d8f9.ev',
          namespace: 'default',
          type: 'Warning',
          reason: 'BackOff',
          message: 'Back-off restarting failed container',
          count: 2,
          source: 'kubelet',
          involved_kind: 'Pod',
          involved_name: 'api-gateway-7d8f9',
          first_seen: '2026-11-30T08:00:00Z',
          last_seen: '2026-11-30T08:05:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 50,
    });

    render(
      <MemoryRouter initialEntries={[`/pods?cluster=${sampleCluster.id}&namespace=default`]}>
        <Routes>
          <Route path="/pods" element={<PodListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('api-gateway-7d8f9')).toBeInTheDocument();
    expect(screen.getByText('10.42.0.18')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /More actions for api-gateway-7d8f9/i }));
    await user.click(await screen.findByRole('menuitem', { name: /View Logs/i }));
    expect(await screen.findByText(/GET \/healthz 200 OK/i)).toBeInTheDocument();
  });

  it('keeps secrets masked by default and reveals values only on demand', async () => {
    const user = userEvent.setup();
    vi.spyOn(k8sResourcesApi, 'listSecrets').mockResolvedValue({
      items: [
        {
          name: 'db-secret',
          namespace: 'default',
          type: 'Opaque',
          keys: ['password'],
          data_count: 1,
          immutable: false,
          labels: {},
          created_at: '2026-11-30T08:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });
    vi.spyOn(k8sResourcesApi, 'getSecretMasked').mockResolvedValue({
      name: 'db-secret',
      namespace: 'default',
      type: 'Opaque',
      keys: ['password'],
      data_count: 1,
      immutable: false,
      labels: {},
      annotations: {},
      yaml: 'stringData:\n  password: ***REDACTED***',
      created_at: '2026-11-30T08:00:00Z',
    });
    const revealSpy = vi.spyOn(k8sResourcesApi, 'revealSecret').mockResolvedValue({
      name: 'db-secret',
      namespace: 'default',
      type: 'Opaque',
      entries: [{ key: 'password', value: 's3cr3t-pass', binary: false }],
    });

    render(
      <MemoryRouter initialEntries={[`/secrets?cluster=${sampleCluster.id}&namespace=default`]}>
        <Routes>
          <Route path="/secrets" element={<SecretListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('db-secret')).toBeInTheDocument();
    expect(screen.getAllByText('default').length).toBeGreaterThan(0);

    await user.click(screen.getByRole('button', { name: /Secret · db-secret/i }));
    expect(await screen.findByText('••••••••••••••••••••••••')).toBeInTheDocument();
    expect(screen.queryByText('s3cr3t-pass')).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /Reveal Values/i }));
    await waitFor(() =>
      expect(revealSpy).toHaveBeenCalledWith(sampleCluster.id, 'default', 'db-secret'),
    );
    expect(await screen.findByText('s3cr3t-pass')).toBeInTheDocument();
  });

  it('defaults to all namespaces (_all) and routes row actions to each item namespace', async () => {
    const user = userEvent.setup();
    const listWorkloadsSpy = vi.spyOn(k8sResourcesApi, 'listWorkloads').mockResolvedValue({
      items: [
        {
          kind: 'deployments',
          name: 'billing-api',
          namespace: 'prod',
          status: 'Running',
          desired_replicas: 1,
          ready_replicas: 1,
          updated_replicas: 1,
          available_replicas: 1,
          images: ['nginx:1.27'],
          labels: {},
          selector: 'app=billing-api',
          strategy: 'RollingUpdate',
          created_at: '2026-11-30T08:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });
    const scaleSpy = vi.spyOn(k8sResourcesApi, 'scaleWorkload').mockResolvedValue({
      kind: 'statefulsets',
      name: 'billing-api',
      namespace: 'prod',
      status: 'Updating',
      desired_replicas: 3,
      ready_replicas: 1,
      updated_replicas: 1,
      available_replicas: 1,
      images: ['nginx:1.27'],
      labels: {},
      selector: 'app=billing-api',
      strategy: 'RollingUpdate',
      created_at: '2026-11-30T08:00:00Z',
    });

    render(
      <MemoryRouter initialEntries={[`/statefulsets?cluster=${sampleCluster.id}`]}>
        <Routes>
          <Route path="/statefulsets" element={<StatefulSetListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('billing-api')).toBeInTheDocument();
    expect(screen.getByText('prod')).toBeInTheDocument();
    expect(listWorkloadsSpy).toHaveBeenCalledWith(
      sampleCluster.id,
      '_all',
      'statefulsets',
      expect.any(Object),
    );

    await user.click(screen.getByRole('button', { name: /More actions for billing-api/i }));
    await user.click(await screen.findByRole('menuitem', { name: /Scale Replicas/i }));
    const replicaInput = screen.getByLabelText(/Desired Replicas/i);
    await user.clear(replicaInput);
    await user.type(replicaInput, '3');
    await user.click(screen.getByRole('button', { name: /Apply Replicas/i }));

    await waitFor(() =>
      expect(scaleSpy).toHaveBeenCalledWith(sampleCluster.id, 'prod', 'statefulsets', 'billing-api', 3),
    );
  });

  it('aggregates deployment, replicaset, and pod events in WorkloadDetailSheet', async () => {
    const user = userEvent.setup();
    vi.spyOn(k8sResourcesApi, 'listWorkloads').mockResolvedValue({
      items: [
        {
          kind: 'deployments',
          name: 'qwen-guard',
          namespace: 'default',
          status: 'Failed',
          desired_replicas: 1,
          ready_replicas: 0,
          updated_replicas: 1,
          available_replicas: 0,
          images: ['vllm:latest'],
          labels: {},
          selector: 'app=qwen-guard',
          strategy: 'RollingUpdate',
          created_at: '2026-11-30T08:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });
    vi.spyOn(k8sResourcesApi, 'getWorkload').mockResolvedValue({
      kind: 'deployments',
      name: 'qwen-guard',
      namespace: 'default',
      status: 'Failed',
      desired_replicas: 1,
      ready_replicas: 0,
      updated_replicas: 1,
      available_replicas: 0,
      images: ['vllm:latest'],
      labels: {},
      selector: 'app=qwen-guard',
      strategy: 'RollingUpdate',
      annotations: {},
      containers: [{ name: 'init-weights', image: 'busybox', ports: [], init: true }],
      conditions: [],
      yaml: 'kind: Deployment',
      created_at: '2026-11-30T08:00:00Z',
    });
    vi.spyOn(k8sResourcesApi, 'listPods').mockResolvedValue({
      items: [
        {
          name: 'qwen-guard-7b9d-xyz',
          namespace: 'default',
          status: 'Pending',
          phase: 'Pending',
          ready_containers: 0,
          total_containers: 1,
          restarts: 0,
          pod_ip: '',
          host_ip: '',
          node_name: '',
          qos_class: 'Burstable',
          containers: [],
          labels: { app: 'qwen-guard' },
          created_at: '2026-11-30T08:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 100,
    });
    vi.spyOn(k8sResourcesApi, 'listEvents').mockResolvedValue({
      items: [
        {
          name: 'ev-pod',
          namespace: 'default',
          type: 'Warning',
          reason: 'FailedScheduling',
          message: '0/2 nodes are available: Insufficient nvidia.com/gpu',
          count: 3,
          source: 'default-scheduler',
          involved_kind: 'Pod',
          involved_name: 'qwen-guard-7b9d-xyz',
          first_seen: '2026-11-30T08:00:00Z',
          last_seen: '2026-11-30T08:05:00Z',
        },
        {
          name: 'ev-other',
          namespace: 'default',
          type: 'Warning',
          reason: 'OtherPodFailure',
          message: 'unrelated pod event',
          count: 1,
          source: 'kubelet',
          involved_kind: 'Pod',
          involved_name: 'unrelated-pod',
          first_seen: '2026-11-30T08:00:00Z',
          last_seen: '2026-11-30T08:06:00Z',
        },
      ],
      total: 2,
      page: 1,
      page_size: 200,
    });

    render(
      <MemoryRouter initialEntries={[`/deployments?cluster=${sampleCluster.id}&namespace=default`]}>
        <Routes>
          <Route path="/deployments" element={<DeploymentListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    await user.click(await screen.findByText('qwen-guard'));
    expect(await screen.findByText('init-weights')).toBeInTheDocument();
    await user.click(await screen.findByRole('tab', { name: /Events \(1\)/i }));
    expect(await screen.findByText(/Insufficient nvidia\.com\/gpu/i)).toBeInTheDocument();
    expect(screen.queryByText('unrelated pod event')).not.toBeInTheDocument();
  });

  it('triggers and suspends a CronJob from CronJobListPage', async () => {
    const user = userEvent.setup();
    vi.spyOn(k8sResourcesApi, 'listWorkloads').mockResolvedValue({
      items: [
        {
          kind: 'cronjobs',
          name: 'nightly-backup',
          namespace: 'prod',
          status: 'Running',
          desired_replicas: 0,
          ready_replicas: 0,
          updated_replicas: 0,
          available_replicas: 0,
          images: ['restic:0.17'],
          labels: {},
          selector: '',
          strategy: 'Forbid',
          schedule: '0 2 * * *',
          active_jobs: 0,
          paused: false,
          created_at: '2026-11-30T08:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });
    const triggerSpy = vi.spyOn(k8sResourcesApi, 'triggerCronJob').mockResolvedValue({
      kind: 'jobs',
      name: 'nightly-backup-manual-123',
      namespace: 'prod',
      status: 'Running',
      desired_replicas: 1,
      ready_replicas: 0,
      updated_replicas: 0,
      available_replicas: 0,
      images: ['restic:0.17'],
      labels: {},
      selector: 'job-name=nightly-backup-manual-123',
      strategy: 'NonIndexed',
      created_at: '2026-11-30T09:00:00Z',
    });
    const suspendSpy = vi.spyOn(k8sResourcesApi, 'setWorkloadSuspended').mockResolvedValue({
      kind: 'cronjobs',
      name: 'nightly-backup',
      namespace: 'prod',
      status: 'Paused',
      desired_replicas: 0,
      ready_replicas: 0,
      updated_replicas: 0,
      available_replicas: 0,
      images: ['restic:0.17'],
      labels: {},
      selector: '',
      strategy: 'Forbid',
      schedule: '0 2 * * *',
      paused: true,
      created_at: '2026-11-30T08:00:00Z',
    });

    render(
      <MemoryRouter initialEntries={[`/cronjobs?cluster=${sampleCluster.id}`]}>
        <Routes>
          <Route path="/cronjobs" element={<CronJobListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('nightly-backup')).toBeInTheDocument();
    expect(screen.getByText('0 2 * * *')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /More actions for nightly-backup/i }));
    await user.click(await screen.findByRole('menuitem', { name: /Trigger Now/i }));
    await waitFor(() => expect(triggerSpy).toHaveBeenCalledWith(sampleCluster.id, 'prod', 'nightly-backup'));

    await user.click(screen.getByRole('button', { name: /More actions for nightly-backup/i }));
    await user.click(await screen.findByRole('menuitem', { name: /Suspend/i }));
    await waitFor(() =>
      expect(suspendSpy).toHaveBeenCalledWith(sampleCluster.id, 'prod', 'cronjobs', 'nightly-backup', true),
    );
  });
});
