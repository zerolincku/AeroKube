import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ResourceDetailSheet } from '@/components/resource-actions/ResourceDetailSheets';
import { NamespaceDetailSheet } from '@/components/resource-actions/NamespaceDetailSheet';
import { NamespaceQuotaSheet } from '@/components/resource-actions/NamespaceQuotaSheet';
import { NamespaceFormSheet } from '@/components/resource-actions/NamespaceFormSheet';
import { NodeWebSshSheet } from '@/components/resource-actions/NodeWebSshSheet';
import { RemoteFileManagerDialog } from '@/components/resource-actions/RemoteFileManagerDialog';
import { PodLogStreamViewer } from '@/components/resource-actions/PodLogStreamViewer';
import { POD_SHELL_OPTIONS } from '@/components/resource-actions/terminal-utils';
import { clustersApi, type ClusterNode } from '@/api/modules/clusters';
import { namespacesApi } from '@/api/modules/namespaces';
import { k8sResourcesApi } from '@/api/modules/k8sResources';
import * as authModule from '@/api/modules/auth';
import { useStore } from '@/store/useStore';
import { identity } from './rbac-fixtures';

class MockWebSocket {
  static instances: MockWebSocket[] = [];
  static OPEN = 1;
  static CLOSED = 3;

  url: string;
  readyState = 0;
  sent: string[] = [];
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;

  constructor(url: string) {
    this.url = url;
    MockWebSocket.instances.push(this);
  }

  send(data: string) {
    this.sent.push(data);
  }

  close() {
    this.readyState = MockWebSocket.CLOSED;
  }

  emitOpen() {
    this.readyState = MockWebSocket.OPEN;
    this.onopen?.(new Event('open'));
  }

  emitMessage(payload: unknown) {
    this.onmessage?.(new MessageEvent('message', { data: JSON.stringify(payload) }));
  }

  emitClose() {
    this.readyState = MockWebSocket.CLOSED;
    this.onclose?.(new CloseEvent('close'));
  }
}

describe('M1 R1 Bugfixes & Quick Wins', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    MockWebSocket.instances = [];
    useStore.setState({
      identity: {
        ...identity,
        permissions: [
          'clusters.read',
          'clusters.write',
          'nodes.ssh',
          'namespaces.read',
          'namespaces.write',
          'workloads.read',
          'pods.exec',
          'resources.read',
          'resources.write',
          'resources.secrets.read',
          'resources.secrets.write',
        ],
      },
    });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('R1.1 & R2.6: preserves binary Secret entries as read-only and renders Service/Secret fields', async () => {
    const user = userEvent.setup();
    vi.spyOn(k8sResourcesApi, 'getSecretMasked').mockResolvedValue({
      name: 'tls-cert',
      namespace: 'default',
      type: 'kubernetes.io/tls',
      keys: ['tls.crt', 'keystore.p12'],
      data_count: 2,
      immutable: true,
      labels: { env: 'prod' },
      annotations: { 'cert-manager.io/issuer': 'letsencrypt' },
      yaml: 'kind: Secret',
      created_at: '2026-12-01T00:00:00Z',
    });
    vi.spyOn(k8sResourcesApi, 'revealSecret').mockResolvedValue({
      name: 'tls-cert',
      namespace: 'default',
      type: 'kubernetes.io/tls',
      entries: [
        { key: 'tls.crt', value: 'CERT-TEXT', binary: false },
        { key: 'keystore.p12', value: '<binary 128 bytes>', binary: true },
      ],
    });
    const updateSpy = vi.spyOn(k8sResourcesApi, 'updateSecretData').mockResolvedValue({
      name: 'tls-cert',
      namespace: 'default',
      type: 'kubernetes.io/tls',
      keys: ['tls.crt', 'keystore.p12'],
      data_count: 2,
      immutable: true,
      labels: { env: 'prod' },
      annotations: { 'cert-manager.io/issuer': 'letsencrypt' },
      yaml: 'kind: Secret',
      created_at: '2026-12-01T00:00:00Z',
    });

    render(
      <ResourceDetailSheet
        open
        clusterId="c1"
        target={{ kind: 'secret', name: 'tls-cert', namespace: 'default' }}
        canRevealSecret
        onOpenChange={() => {}}
      />,
    );

    expect(await screen.findByText('kubernetes.io/tls')).toBeInTheDocument();
    expect(screen.getByText('env=prod')).toBeInTheDocument();
    expect(screen.getByText('cert-manager.io/issuer')).toBeInTheDocument();
    expect(screen.getByText('letsencrypt')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /Edit Data/i }));

    const binaryKeyInput = await screen.findByDisplayValue('keystore.p12');
    const binaryValInput = screen.getByDisplayValue('<binary 128 bytes>');
    expect(binaryKeyInput).toBeDisabled();
    expect(binaryValInput).toBeDisabled();

    const textValInput = screen.getByDisplayValue('CERT-TEXT');
    expect(textValInput).toBeEnabled();
    await user.clear(textValInput);
    await user.type(textValInput, 'UPDATED-CERT');

    await user.click(screen.getByRole('button', { name: /Save Changes/i }));

    await waitFor(() => {
      expect(updateSpy).toHaveBeenCalledWith('c1', 'default', 'tls-cert', {
        'tls.crt': 'UPDATED-CERT',
        'keystore.p12': '<binary 128 bytes>',
      });
    });
  });

  it('R1.3a & R2.3: NamespaceDetailSheet displays error with retry and shows Limit-only quota + is_system badge', async () => {
    const user = userEvent.setup();
    const getSpy = vi
      .spyOn(namespacesApi, 'get')
      .mockRejectedValueOnce(new Error('Cluster unreachable'))
      .mockResolvedValueOnce({
        name: 'kube-system',
        display_name: 'Kube System',
        description: '',
        creator: 'system',
        status: 'Active',
        is_system: true,
        labels: {},
        annotations: {},
        managed_quota: { enabled: false },
        quota_usage: {
          configured: true,
          cpu_request_hard_milli: 0,
          cpu_request_used_milli: 0,
          cpu_limit_hard_milli: 4000,
          cpu_limit_used_milli: 1000,
          memory_request_hard_bytes: 0,
          memory_request_used_bytes: 0,
          memory_limit_hard_bytes: 4294967296,
          memory_limit_used_bytes: 1073741824,
          pods_hard: 0,
          pods_used: 0,
        },
        yaml: 'kind: Namespace',
        created_at: '2026-12-01T00:00:00Z',
      });

    render(
      <NamespaceDetailSheet
        clusterId="c1"
        namespaceName="kube-system"
        open
        onOpenChange={() => {}}
      />,
    );

    expect(await screen.findByText('Cluster unreachable')).toBeInTheDocument();
    expect(screen.queryByText(/Loading/i)).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /Reload|Retry/i }));

    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(2));
    expect(await screen.findByText('System')).toBeInTheDocument();
    expect(screen.getByText('CPU Limit')).toBeInTheDocument();
    expect(screen.getByText('Memory Limit')).toBeInTheDocument();
    expect(screen.queryByText('Unlimited')).not.toBeInTheDocument();
  });

  it('R1.5a: NamespaceQuotaSheet does not backfill defaults on partial quota', async () => {
    const user = userEvent.setup();
    vi.spyOn(namespacesApi, 'get').mockResolvedValue({
      name: 'payments',
      display_name: '',
      description: '',
      creator: 'admin',
      status: 'Active',
      is_system: false,
      labels: {},
      annotations: {},
      managed_quota: {
        enabled: true,
        cpu_request: '1',
      },
      quota_usage: {
        configured: true,
        cpu_request_hard_milli: 1000,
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
      yaml: 'kind: Namespace',
      created_at: '2026-12-01T00:00:00Z',
    });
    const onSave = vi.fn().mockResolvedValue(undefined);

    render(
      <NamespaceQuotaSheet
        clusterId="c1"
        namespaceName="payments"
        open
        onOpenChange={() => {}}
        onSave={onSave}
      />,
    );

    const cpuReqInput = await screen.findByLabelText(/CPU Request Hard Limit/i);
    expect(cpuReqInput).toHaveValue('1');
    expect(screen.getByLabelText(/CPU Limit Hard Limit/i)).toHaveValue('');
    expect(screen.getByLabelText(/Memory Request Hard Limit/i)).toHaveValue('');
    expect(screen.getByLabelText(/Memory Limit Hard Limit/i)).toHaveValue('');
    expect(screen.getByLabelText(/Max Pods/i)).toHaveValue(null);

    await user.click(screen.getByRole('button', { name: /Save Quota Policy/i }));

    await waitFor(() => {
      expect(onSave).toHaveBeenCalledWith('payments', {
        enabled: true,
        cpu_request: '1',
        cpu_limit: undefined,
        memory_request: undefined,
        memory_limit: undefined,
        pod_limit: undefined,
        default_cpu_request: undefined,
        default_cpu_limit: undefined,
        default_memory_request: undefined,
        default_memory_limit: undefined,
      });
    });
  });

  it('R1.5b & R2.3: NamespaceFormSheet locks system labels in edit mode and exposes LimitRange defaults on create', async () => {
    const user = userEvent.setup();
    const onPatch = vi.fn().mockResolvedValue(undefined);
    const { rerender } = render(
      <NamespaceFormSheet
        open
        mode="edit"
        target={{
          name: 'app-prod',
          display_name: 'App Prod',
          description: '',
          creator: 'admin',
          status: 'Active',
          is_system: false,
          labels: {
            'kubernetes.io/metadata.name': 'app-prod',
            'pod-security.kubernetes.io/enforce': 'restricted',
            team: 'core',
          },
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
          created_at: '2026-12-01T00:00:00Z',
        }}
        onOpenChange={() => {}}
        onCreate={vi.fn()}
        onPatch={onPatch}
      />,
    );

    expect(screen.getByDisplayValue('kubernetes.io/metadata.name')).toBeDisabled();
    expect(screen.getByDisplayValue('pod-security.kubernetes.io/enforce')).toBeDisabled();
    expect(screen.getByDisplayValue('team')).toBeEnabled();

    const onCreate = vi.fn().mockResolvedValue(undefined);
    rerender(
      <NamespaceFormSheet
        open
        mode="create"
        target={null}
        onOpenChange={() => {}}
        onCreate={onCreate}
        onPatch={onPatch}
      />,
    );

    await user.type(screen.getByLabelText(/Namespace Name/i), 'billing');
    await user.click(screen.getByRole('switch', { name: /Enable ResourceQuota/i }));
    await user.type(screen.getByLabelText(/Default Container CPU Request/i), '200m');
    await user.type(screen.getByLabelText(/Default Container Memory Limit/i), '1Gi');
    await user.click(screen.getByRole('button', { name: /Create Namespace/i }));

    await waitFor(() => {
      expect(onCreate).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'billing',
          quota: expect.objectContaining({
            enabled: true,
            default_cpu_request: '200m',
            default_memory_limit: '1Gi',
          }),
        }),
      );
    });
  });

  it('R1.5c: NodeWebSshSheet does not optimistically mark saved before auth succeeds and gates File Manager on saved && has_secret', async () => {
    const user = userEvent.setup();
    vi.stubGlobal('WebSocket', MockWebSocket as unknown as typeof WebSocket);
    vi.spyOn(authModule, 'issueWsTicket').mockResolvedValue('ticket-123');

    const getProfileSpy = vi
      .spyOn(clustersApi, 'getNodeSSHProfile')
      .mockResolvedValueOnce({
        saved: false,
        host: '',
        port: 22,
        username: 'root',
        auth_type: 'password',
        has_secret: false,
        has_passphrase: false,
      })
      .mockResolvedValueOnce({
        saved: true,
        host: '10.0.0.10',
        port: 22,
        username: 'root',
        auth_type: 'password',
        has_secret: true,
        has_passphrase: false,
      });

    const node: ClusterNode = {
      name: 'worker-01',
      roles: ['worker'],
      status: 'Ready',
      unschedulable: false,
      internal_ip: '10.0.0.10',
      kubelet_version: 'v1.32.0',
      container_runtime: 'containerd',
      os_image: 'Ubuntu',
      kernel_version: '6.8.0',
      architecture: 'amd64',
      cpu_capacity_milli: 4000,
      cpu_allocatable_milli: 4000,
      cpu_requested_milli: 0,
      memory_capacity_bytes: 8589934592,
      memory_allocatable_bytes: 8589934592,
      memory_requested_bytes: 0,
      pod_count: 1,
      pod_capacity: 110,
      labels: {},
      created_at: '2026-12-01T00:00:00Z',
    };

    render(<NodeWebSshSheet open clusterId="c1" node={node} onOpenChange={() => {}} />);

    await waitFor(() => expect(getProfileSpy).toHaveBeenCalledTimes(1));

    const filesBtn = screen.getByRole('button', { name: /Files/i });
    expect(filesBtn).toBeDisabled();

    await user.type(screen.getByLabelText(/SSH Password/i), 'secret-pass');
    await user.click(screen.getByRole('button', { name: /Connect/i }));

    await waitFor(() => expect(MockWebSocket.instances).toHaveLength(1));
    // Even if onOpen fires, if status isn't connected + profile reloaded, no optimistic enabling occurred before reload
    act(() => {
      MockWebSocket.instances[0].emitOpen();
    });

    await waitFor(() => expect(getProfileSpy).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(screen.getByRole('button', { name: /Files/i })).toBeEnabled());
  });

  it('R1.5j & R3.5: RemoteFileManagerDialog hides download for symlinks and supports breadcrumbs, search, overwrite confirm, and optional callbacks', async () => {
    const user = userEvent.setup();
    const listFiles = vi.fn().mockResolvedValue({
      path: '/var/log',
      items: [
        { name: 'app.log', path: '/var/log/app.log', mode: '-rw-r--r--', size: 120, mod_time: '2026-12-01', is_dir: false, is_symlink: false },
        { name: 'current', path: '/var/log/current', mode: 'lrwxrwxrwx', size: 0, mod_time: '2026-12-01', is_dir: false, is_symlink: true },
      ],
    });
    const uploadFile = vi.fn().mockResolvedValue({ path: '/var/log/app.log', size: 5 });
    const downloadFile = vi.fn().mockResolvedValue(new Blob(['hello']));
    const onMkdir = vi.fn().mockResolvedValue(undefined);

    render(
      <RemoteFileManagerDialog
        open
        onOpenChange={() => {}}
        title="Files"
        initialPath="/var/log"
        listFiles={listFiles}
        uploadFile={uploadFile}
        downloadFile={downloadFile}
        onMkdir={onMkdir}
      />,
    );

    expect(await screen.findByText('app.log')).toBeInTheDocument();
    expect(screen.getByText('current')).toBeInTheDocument();
    expect(screen.getByText(/Symlink|fileTransfer\.symlinkLabel/i)).toBeInTheDocument();
    // Only 1 download button (for app.log, not for symlink current)
    expect(screen.getAllByRole('button', { name: /^Download$/i })).toHaveLength(1);

    // Breadcrumbs click
    await user.click(screen.getByRole('button', { name: 'var' }));
    await waitFor(() => expect(listFiles).toHaveBeenCalledWith('/var'));

    // Search filter
    await user.type(screen.getByPlaceholderText(/Filter files|fileTransfer\.searchPlaceholder/i), 'app');
    expect(screen.getByText('app.log')).toBeInTheDocument();
    expect(screen.queryByText('current')).not.toBeInTheDocument();

    // Optional mkdir
    await user.click(screen.getByRole('button', { name: /New Folder|fileTransfer\.newFolder/i }));
    await user.type(screen.getByPlaceholderText(/Folder name|fileTransfer\.newFolderPlaceholder/i), 'archive');
    await user.click(screen.getByRole('button', { name: /Confirm/i }));
    await waitFor(() => expect(onMkdir).toHaveBeenCalledWith('/var/log/archive'));

    // Overwrite confirmation when uploading existing filename
    const fileInput = document.querySelector('input[type="file"]') as HTMLInputElement;
    const conflictFile = new File(['data'], 'app.log', { type: 'text/plain' });
    fireEvent.change(fileInput, { target: { files: [conflictFile] } });
    expect(await screen.findByText(/already exist and will be overwritten: app\.log|fileTransfer\.overwriteConfirm/i)).toBeInTheDocument();
    expect(uploadFile).not.toHaveBeenCalled();

    await user.click(screen.getByRole('button', { name: /Overwrite & Upload|fileTransfer\.overwriteBtn/i }));
    await waitFor(() => expect(uploadFile).toHaveBeenCalledTimes(1));
  });

  it('R1.5k, R2.5 & R3.5: PodLogStreamViewer handles >5000 lines truncation cleanly, supports 2000 tailLines, ANSI colors, regex search, wrap & fullscreen', async () => {
    const user = userEvent.setup();
    vi.stubGlobal('WebSocket', MockWebSocket as unknown as typeof WebSocket);
    vi.spyOn(authModule, 'issueWsTicket').mockResolvedValue('ticket-log');
    vi.spyOn(window, 'requestAnimationFrame').mockImplementation((cb) => {
      cb(0);
      return 1;
    });

    vi.spyOn(k8sResourcesApi, 'getPodLogs').mockResolvedValue({
      pod_name: 'api-0',
      namespace: 'default',
      container: 'app',
      tail_lines: 200,
      truncated: false,
      content: '\x1b[31mERROR\x1b[0m startup failed\nINFO ready on :8080\n',
    });

    const consoleErrSpy = vi.spyOn(console, 'error').mockImplementation(() => {});

    render(
      <PodLogStreamViewer
        clusterId="c1"
        namespace="default"
        podName="api-0"
        containers={[{ name: 'app', image: 'nginx', ready: true, restart_count: 0, state: 'Running' }]}
        selectedContainer="app"
        onSelectContainer={() => {}}
      />,
    );

    const errToken = await screen.findByText('ERROR');
    expect(errToken).toHaveClass('text-red-400');

    // Tail lines includes 2000
    await user.click(screen.getByRole('combobox', { name: /Tail Lines/i }));
    expect(await screen.findByRole('option', { name: /2000/i })).toBeInTheDocument();
    await user.keyboard('{Escape}');

    // Regex search + navigation
    await user.click(screen.getByRole('button', { name: /Regular expression|pods\.logs\.regex/i }));
    await user.type(screen.getByPlaceholderText(/Search and highlight logs/i), 'ERR.*');
    expect(screen.getByText(/1\/1/)).toBeInTheDocument();

    // Word wrap & fullscreen
    const wrapBtn = screen.getByRole('button', { name: /Wrap|pods\.logs\.wordWrap/i });
    expect(wrapBtn).toHaveAttribute('aria-pressed', 'true');
    await user.click(wrapBtn);
    expect(wrapBtn).toHaveAttribute('aria-pressed', 'false');

    await user.click(screen.getByRole('button', { name: /Fullscreen/i }));
    expect(screen.getByRole('button', { name: /Exit fullscreen/i })).toBeInTheDocument();

    // Follow stream & push > 5000 lines without updater side-effect
    await user.click(screen.getByRole('switch', { name: /Follow/i }));
    await waitFor(() => expect(MockWebSocket.instances).toHaveLength(1));
    act(() => {
      MockWebSocket.instances[0].emitOpen();
      const bigChunk = Array.from({ length: 5005 }, (_, i) => `line-${i}`).join('\n');
      MockWebSocket.instances[0].emitMessage({ type: 'log', data: bigChunk });
    });

    expect(await screen.findByText(/exceeded 1 MiB and was truncated/i)).toBeInTheDocument();
    expect(consoleErrSpy).not.toHaveBeenCalled();
  });

  it('R2.5: POD_SHELL_OPTIONS includes /bin/zsh', () => {
    expect(POD_SHELL_OPTIONS).toContain('/bin/zsh');
  });
});
