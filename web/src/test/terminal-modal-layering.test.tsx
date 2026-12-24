import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { PodDetailSheet } from '@/components/resource-actions/PodDetailSheet';
import { NodeWebSshSheet } from '@/components/resource-actions/NodeWebSshSheet';
import { k8sResourcesApi, type PodDetail } from '@/api/modules/k8sResources';
import { clustersApi, type ClusterNode } from '@/api/modules/clusters';
import * as authModule from '@/api/modules/auth';
import { useStore } from '@/store/useStore';
import { identity } from './rbac-fixtures';

class MockWebSocket {
  static instances: MockWebSocket[] = [];
  static OPEN = 1;
  static CLOSED = 3;

  url: string;
  readyState = 0;
  closed = false;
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
    this.closed = true;
    this.readyState = MockWebSocket.CLOSED;
  }

  emitOpen() {
    this.readyState = MockWebSocket.OPEN;
    this.onopen?.(new Event('open'));
  }
}

const samplePodDetail: PodDetail = {
  name: 'demo-pod-1',
  namespace: 'default',
  status: 'Running',
  phase: 'Running',
  pod_ip: '10.244.0.12',
  host_ip: '10.0.0.10',
  node_name: 'worker-01',
  qos_class: 'Burstable',
  owner_kind: 'ReplicaSet',
  owner_name: 'demo-rs',
  ready_containers: 1,
  total_containers: 1,
  restarts: 0,
  created_at: '2026-12-01T00:00:00Z',
  labels: { app: 'demo' },
  annotations: {},
  containers: [
    {
      name: 'main',
      image: 'nginx:latest',
      ready: true,
      restart_count: 0,
      state: 'Running',
      init: false,
    },
  ],
  conditions: [{ type: 'Ready', status: 'True' }],
  yaml: 'apiVersion: v1\nkind: Pod\nmetadata:\n  name: demo-pod-1\n',
};

const sampleNode: ClusterNode = {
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

describe('Terminal modal layering inside Radix Sheet', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    MockWebSocket.instances = [];
    vi.stubGlobal('WebSocket', MockWebSocket as unknown as typeof WebSocket);
    vi.spyOn(authModule, 'issueWsTicket').mockResolvedValue('ticket-xyz');
    vi.spyOn(k8sResourcesApi, 'getPod').mockResolvedValue(samplePodDetail);
    vi.spyOn(k8sResourcesApi, 'listEvents').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 100 });
    useStore.setState({
      identity: {
        ...identity,
        permissions: ['clusters.read', 'workloads.read', 'pods.exec', 'nodes.ssh'],
      },
    });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('keeps PodWebTerminalModal interactive and closable when opened from PodDetailSheet', async () => {
    const user = userEvent.setup();
    const onSheetOpenChange = vi.fn();

    render(
      <PodDetailSheet
        open
        clusterId="c1"
        namespace="default"
        podName="demo-pod-1"
        initialTab="info"
        onOpenChange={onSheetOpenChange}
      />,
    );

    // Wait for PodDetailSheet to load container info
    const containerRow = await screen.findByText('nginx:latest');
    const terminalBtn = within(containerRow.closest('div')!.parentElement!).getByRole('button', { name: /Terminal/i });

    // Sheet's DismissableLayer disables pointer events on document.body
    expect(document.body.style.pointerEvents).toBe('none');

    await user.click(terminalBtn);

    // Terminal modal should open as a top-level Radix dialog with pointer-events enabled
    const terminalDialog = await screen.findByRole('dialog', { name: 'default/demo-pod-1' });
    expect(getComputedStyle(terminalDialog).pointerEvents).toBe('auto');

    // Wait for WS auto-connect and simulate open
    await waitFor(() => expect(MockWebSocket.instances).toHaveLength(1));
    act(() => {
      MockWebSocket.instances[0].emitOpen();
    });

    // Pressing Escape inside an active terminal must not close the terminal or the underlying sheet
    await user.keyboard('{Escape}');
    expect(screen.getByRole('dialog', { name: 'default/demo-pod-1' })).toBeInTheDocument();
    expect(onSheetOpenChange).not.toHaveBeenCalled();

    // Clicking the modal close (×) button must succeed despite body pointer-events: none
    const closeBtn = within(terminalDialog).getByRole('button', { name: /Cancel/i });
    await user.click(closeBtn);

    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: 'default/demo-pod-1' })).not.toBeInTheDocument();
    });
    expect(MockWebSocket.instances[0].closed).toBe(true);
    expect(onSheetOpenChange).not.toHaveBeenCalled();

    // Underlying PodDetailSheet regains pointer interactivity
    const sheetDialog = screen.getByRole('dialog');
    expect(getComputedStyle(sheetDialog).pointerEvents).toBe('auto');
  });

  it('keeps PodXtermTerminal fullscreen interactive and exitable inside PodDetailSheet', async () => {
    const user = userEvent.setup();
    const onSheetOpenChange = vi.fn();

    render(
      <PodDetailSheet
        open
        clusterId="c1"
        namespace="default"
        podName="demo-pod-1"
        initialTab="terminal"
        onOpenChange={onSheetOpenChange}
      />,
    );

    const enterFullscreenBtn = await screen.findByRole('button', { name: /Fullscreen terminal/i });
    await user.click(enterFullscreenBtn);

    const fullscreenDialog = await screen.findByRole('dialog', { name: 'demo-pod-1' });
    expect(getComputedStyle(fullscreenDialog).pointerEvents).toBe('auto');

    const exitFullscreenBtn = within(fullscreenDialog).getByRole('button', { name: /Exit Fullscreen/i });
    await user.click(exitFullscreenBtn);

    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: 'demo-pod-1' })).not.toBeInTheDocument();
    });
    expect(onSheetOpenChange).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: /Fullscreen terminal/i })).toBeInTheDocument();
  });

  it('allows Escape to close NodeWebSshSheet only on the auth panel, not during active terminal session', async () => {
    const user = userEvent.setup();
    vi.spyOn(clustersApi, 'getNodeSSHProfile').mockResolvedValue({
      saved: false,
      host: '',
      port: 22,
      username: 'root',
      auth_type: 'password',
      has_secret: false,
      has_passphrase: false,
    });

    const onAuthClose = vi.fn();
    const { unmount } = render(
      <NodeWebSshSheet open clusterId="c1" node={sampleNode} onOpenChange={onAuthClose} />,
    );

    await screen.findByLabelText(/SSH Password/i);
    await user.keyboard('{Escape}');
    expect(onAuthClose).toHaveBeenCalledWith(false);
    unmount();

    const onSessionClose = vi.fn();
    render(<NodeWebSshSheet open clusterId="c1" node={sampleNode} onOpenChange={onSessionClose} />);

    await user.type(await screen.findByLabelText(/SSH Password/i), 'secret');
    await user.click(screen.getByRole('button', { name: /Connect/i }));

    await waitFor(() => expect(MockWebSocket.instances).toHaveLength(1));
    act(() => {
      MockWebSocket.instances[0].emitOpen();
    });

    await user.keyboard('{Escape}');
    expect(onSessionClose).not.toHaveBeenCalled();

    const sshDialog = screen.getByRole('dialog');
    const viewport = sshDialog.querySelector('[data-slot="terminal-viewport"]');
    expect(viewport).not.toBeNull();
    expect(viewport?.className).toContain('aero-xterm');
    expect(viewport?.className).not.toMatch(/\bp-\d/);
    expect(viewport?.parentElement?.className).toContain('p-2.5');

    await user.click(within(sshDialog).getByRole('button', { name: /Cancel/i }));
    expect(onSessionClose).toHaveBeenCalledWith(false);
    expect(MockWebSocket.instances[0].closed).toBe(true);
  });
});
