import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { Server } from 'lucide-react';
import { ResourceDetailSheet } from '@/components/resource-actions/ResourceDetailSheets';
import { ResourceCreateWizardDialog } from '@/components/resource-actions/ResourceCreateWizardDialog';
import { PodLogStreamViewer } from '@/components/resource-actions/PodLogStreamViewer';
import { K8sDataTable, type K8sColumn } from '@/components/k8s/K8sPrimitives';
import { GatewayApiPanel, type GatewayApiTab } from '@/pages/resources/GatewayApiPanel';
import { VolumeSnapshotListPage } from '@/pages/resources/StorageExtendedPage';
import { ServiceListPage } from '@/pages/resources/NetworkConfigPage';
import { DeploymentListPage } from '@/pages/workloads/WorkloadListPage';
import NodeListPage from '@/pages/clusters/NodeListPage';
import PodListPage from '@/pages/workloads/PodListPage';
import { clustersApi, type Cluster, type ClusterNode } from '@/api/modules/clusters';
import { namespacesApi, type ClusterNamespace } from '@/api/modules/namespaces';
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

function tlv(tag: number, content: number[]): number[] {
  const len = content.length;
  if (len < 128) return [tag, len, ...content];
  if (len < 256) return [tag, 0x81, len, ...content];
  return [tag, 0x82, (len >> 8) & 0xff, len & 0xff, ...content];
}

function strBytes(s: string): number[] {
  return Array.from(new TextEncoder().encode(s));
}

function makeTestCertPem({
  cn,
  issuerCn,
  sanDns,
  notBeforeUtc = '250101000000Z',
  notAfterUtc = '280101000000Z',
  includeVersion = true,
  sigAlgOid = [0x06, 0x03, 0x2b, 0x65, 0x70], // Ed25519 (1.3.101.112)
}: {
  cn: string;
  issuerCn: string;
  sanDns?: string;
  notBeforeUtc?: string;
  notAfterUtc?: string;
  includeVersion?: boolean;
  sigAlgOid?: number[];
}): string {
  const cnOid = [0x06, 0x03, 0x55, 0x04, 0x03];
  const makeName = (val: string) => tlv(0x30, tlv(0x31, tlv(0x30, [...cnOid, ...tlv(0x0c, strBytes(val))])));
  const validity = tlv(0x30, [
    ...tlv(0x17, strBytes(notBeforeUtc)),
    ...tlv(0x17, strBytes(notAfterUtc)),
  ]);
  const tbsInner: number[] = [];
  if (includeVersion) tbsInner.push(...tlv(0xa0, [0x02, 0x01, 0x02]));
  tbsInner.push(0x02, 0x01, 0x01); // serial
  tbsInner.push(...tlv(0x30, sigAlgOid));
  tbsInner.push(...makeName(issuerCn));
  tbsInner.push(...validity);
  tbsInner.push(...makeName(cn));
  tbsInner.push(...tlv(0x30, [])); // spki
  if (sanDns) {
    const sanExtValue = tlv(0x04, tlv(0x30, tlv(0x82, strBytes(sanDns))));
    const sanExt = tlv(0x30, [0x06, 0x03, 0x55, 0x1d, 0x11, ...sanExtValue]);
    tbsInner.push(...tlv(0xa3, tlv(0x30, sanExt)));
  }
  const tbs = tlv(0x30, tbsInner);
  const cert = tlv(0x30, [...tbs, ...tlv(0x30, sigAlgOid), 0x03, 0x02, 0x00, 0x00]);
  const b64 = btoa(String.fromCharCode(...cert));
  return `-----BEGIN CERTIFICATE-----\n${b64}\n-----END CERTIFICATE-----`;
}

const makeCluster = (id: string, name: string): Cluster => ({
  id,
  code: id,
  name,
  description: '',
  environment: 'dev',
  region: 'local',
  labels: {},
  connection_mode: 'direct',
  api_server_url: 'https://10.0.0.1:6443',
  proxy_url: '',
  insecure_skip_tls_verify: true,
  cluster_uid: `uid-${id}`,
  enabled: true,
  status: 'ready',
  status_message: '',
  kubernetes_version: 'v1.32.0',
  node_count: 2,
  node_ready_count: 2,
  namespace_count: 2,
  pod_count: 5,
  cpu_capacity_milli: 8000,
  cpu_allocatable_milli: 8000,
  cpu_requested_milli: 2000,
  memory_capacity_bytes: 17179869184,
  memory_allocatable_bytes: 17179869184,
  memory_requested_bytes: 4294967296,
  api_latency_ms: 2,
  last_synced_at: '2026-12-01T00:00:00Z',
  version: 1,
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2026-12-01T00:00:00Z',
});

const makeNs = (name: string): ClusterNamespace => ({
  name,
  display_name: name,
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
  created_at: '2026-12-01T00:00:00Z',
});

const fullPerms = [
  'clusters.read',
  'clusters.write',
  'nodes.ssh',
  'namespaces.read',
  'namespaces.write',
  'workloads.read',
  'workloads.write',
  'pods.exec',
  'resources.read',
  'resources.write',
  'resources.secrets.read',
  'resources.secrets.write',
];

describe('Gate 2 Challenger Shard 2: Edge Cases, State & Resilience Probes', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    MockWebSocket.instances = [];
    useStore.setState({
      activeClusterId: '',
      activeNamespace: '',
      identity: {
        ...identity,
        permissions: fullPerms,
      },
    });
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  // ---------------------------------------------------------------------------
  // 1. Secret binary protection (ResourceDetailSheets.tsx)
  // ---------------------------------------------------------------------------
  describe('Probe 1: Secret binary protection', () => {
    it('never sends "" for binary keys (tls.der) when editing text keys, even after reveal/hide cycles', async () => {
      const user = userEvent.setup();
      vi.spyOn(k8sResourcesApi, 'getSecretMasked').mockResolvedValue({
        name: 'mixed-tls',
        namespace: 'default',
        type: 'kubernetes.io/tls',
        keys: ['tls.crt', 'tls.der', 'note'],
        data_count: 3,
        immutable: false,
        labels: {},
        annotations: {},
        yaml: 'kind: Secret',
        created_at: '2026-12-01T00:00:00Z',
      });
      const revealSpy = vi.spyOn(k8sResourcesApi, 'revealSecret').mockResolvedValue({
        name: 'mixed-tls',
        namespace: 'default',
        type: 'kubernetes.io/tls',
        entries: [
          { key: 'tls.crt', value: 'OLD-CRT', binary: false },
          { key: 'tls.der', value: '<binary 64 bytes>', binary: true },
          { key: 'note', value: 'hello', binary: false },
        ],
      });
      const updateSpy = vi.spyOn(k8sResourcesApi, 'updateSecretData').mockResolvedValue({
        name: 'mixed-tls',
        namespace: 'default',
        type: 'kubernetes.io/tls',
        keys: ['tls.crt', 'tls.der', 'note', 'added'],
        data_count: 4,
        immutable: false,
        labels: {},
        annotations: {},
        yaml: 'kind: Secret',
        created_at: '2026-12-01T00:00:00Z',
      });

      render(
        <ResourceDetailSheet
          open
          clusterId="c1"
          target={{ kind: 'secret', name: 'mixed-tls', namespace: 'default' }}
          canRevealSecret
          onOpenChange={() => {}}
        />,
      );

      // Reveal Values then Mask Values before editing
      await user.click(await screen.findByRole('button', { name: /Reveal Values/i }));
      await waitFor(() => expect(revealSpy).toHaveBeenCalledTimes(1));
      await user.click(screen.getByRole('button', { name: /Mask Values/i }));

      // Click Edit Data: must re-fetch revealed entries and protect tls.der
      await user.click(screen.getByRole('button', { name: /Edit Data/i }));
      await waitFor(() => expect(revealSpy).toHaveBeenCalledTimes(2));

      const derKeyInput = await screen.findByDisplayValue('tls.der');
      const derValInput = screen.getByDisplayValue('<binary 64 bytes>');
      expect(derKeyInput).toBeDisabled();
      expect(derValInput).toBeDisabled();
      expect(derValInput).toHaveAttribute('readonly');

      const noteInput = screen.getByDisplayValue('hello');
      await user.clear(noteInput);
      await user.type(noteInput, 'updated-note');

      // Add a new text entry
      await user.click(screen.getByRole('button', { name: /Add Entry/i }));
      const emptyKeyInputs = screen.getAllByPlaceholderText('Key');
      const emptyValInputs = screen.getAllByPlaceholderText('Value');
      await user.type(emptyKeyInputs[emptyKeyInputs.length - 1], 'added');
      await user.type(emptyValInputs[emptyValInputs.length - 1], 'new-val');

      await user.click(screen.getByRole('button', { name: /Save Changes/i }));

      await waitFor(() => {
        expect(updateSpy).toHaveBeenCalledWith('c1', 'default', 'mixed-tls', {
          'tls.crt': 'OLD-CRT',
          'tls.der': '<binary 64 bytes>',
          note: 'updated-note',
          added: 'new-val',
        });
      });
      const sentPayload = updateSpy.mock.calls[0][3];
      expect(sentPayload['tls.der']).not.toBe('');
      expect(sentPayload['tls.der']).toBe('<binary 64 bytes>');
    });
  });

  // ---------------------------------------------------------------------------
  // 2. Secret TLS X.509 parser & .dockerconfigjson viewer edge cases
  // ---------------------------------------------------------------------------
  describe('Probe 2: Secret TLS X.509 & .dockerconfigjson edge cases', () => {
    it('handles malformed PEM, invalid base64, non-RSA/ECDSA (Ed25519/v1) certs, and missing SANs without throwing', async () => {
      const user = userEvent.setup();
      const consoleErrSpy = vi.spyOn(console, 'error').mockImplementation(() => {});

      const malformedPem = [
        '-----BEGIN CERTIFICATE-----\n!!!not-valid-base64!!!\n-----END CERTIFICATE-----',
        `-----BEGIN CERTIFICATE-----\n${btoa('not-asn1-der')}\n-----END CERTIFICATE-----`,
        '-----BEGIN CERTIFICATE-----\ntruncated-without-end',
      ].join('\n');

      const ed25519V1NoSanPem = makeTestCertPem({
        cn: 'ed25519.internal',
        issuerCn: 'InternalRoot',
        includeVersion: false, // v1 cert without [0] EXPLICIT version
        notAfterUtc: '200101000000Z', // expired
      });

      const mixedValidChain = [
        '-----BEGIN CERTIFICATE-----\n!!!not-valid-base64!!!\n-----END CERTIFICATE-----',
        ed25519V1NoSanPem,
      ].join('\n');

      vi.spyOn(k8sResourcesApi, 'getSecretMasked').mockResolvedValue({
        name: 'edge-tls',
        namespace: 'default',
        type: 'kubernetes.io/tls',
        keys: ['tls.crt'],
        data_count: 1,
        immutable: false,
        labels: {},
        annotations: {},
        yaml: 'kind: Secret',
        created_at: '2026-12-01T00:00:00Z',
      });
      vi.spyOn(k8sResourcesApi, 'revealSecret')
        .mockResolvedValueOnce({
          name: 'edge-tls',
          namespace: 'default',
          type: 'kubernetes.io/tls',
          entries: [{ key: 'tls.crt', value: malformedPem, binary: false }],
        })
        .mockResolvedValueOnce({
          name: 'edge-tls',
          namespace: 'default',
          type: 'kubernetes.io/tls',
          entries: [{ key: 'tls.crt', value: mixedValidChain, binary: false }],
        });

      const view1 = render(
        <ResourceDetailSheet
          open
          clusterId="c1"
          target={{ kind: 'secret', name: 'edge-tls', namespace: 'default' }}
          canRevealSecret
          onOpenChange={() => {}}
        />,
      );

      await user.click(await screen.findByRole('button', { name: /Reveal\s+tls\.crt/i }));
      expect(screen.queryByText(/TLS Certificate \(X\.509\)/i)).not.toBeInTheDocument();
      expect(screen.getByText(/!!!not-valid-base64!!!/)).toBeInTheDocument();
      view1.unmount();

      render(
        <ResourceDetailSheet
          open
          clusterId="c1"
          target={{ kind: 'secret', name: 'edge-tls', namespace: 'default' }}
          canRevealSecret
          onOpenChange={() => {}}
        />,
      );

      await user.click(await screen.findByRole('button', { name: /Reveal\s+tls\.crt/i }));
      expect(await screen.findByText(/TLS Certificate \(X\.509\)/i)).toBeInTheDocument();
      expect(screen.getByText('ed25519.internal')).toBeInTheDocument();
      expect(screen.getByText('CN=InternalRoot')).toBeInTheDocument();
      expect(screen.getByText(/Expired/i)).toBeInTheDocument();
      expect(screen.queryByText('SANs')).not.toBeInTheDocument();
      expect(consoleErrSpy).not.toHaveBeenCalled();
    });

    it('handles malformed JSON, invalid shapes, and auth-only entries in .dockerconfigjson viewer', async () => {
      const user = userEvent.setup();
      const consoleErrSpy = vi.spyOn(console, 'error').mockImplementation(() => {});

      vi.spyOn(k8sResourcesApi, 'getSecretMasked').mockResolvedValue({
        name: 'regcred-edge',
        namespace: 'default',
        type: 'kubernetes.io/dockerconfigjson',
        keys: ['.dockerconfigjson'],
        data_count: 1,
        immutable: false,
        labels: {},
        annotations: {},
        yaml: 'kind: Secret',
        created_at: '2026-12-01T00:00:00Z',
      });

      // Case A: malformed JSON
      vi.spyOn(k8sResourcesApi, 'revealSecret')
        .mockResolvedValueOnce({
          name: 'regcred-edge',
          namespace: 'default',
          type: 'kubernetes.io/dockerconfigjson',
          entries: [{ key: '.dockerconfigjson', value: '{not-valid-json', binary: false }],
        })
        // Case B: valid JSON, non-object auths + missing username/email (auth-only)
        .mockResolvedValueOnce({
          name: 'regcred-edge',
          namespace: 'default',
          type: 'kubernetes.io/dockerconfigjson',
          entries: [
            {
              key: '.dockerconfigjson',
              value: JSON.stringify({
                auths: {
                  'registry.example.com': { auth: 'dXNlcjpwYXNz' },
                  'empty-null.io': null,
                },
              }),
              binary: false,
            },
          ],
        });

      const v1 = render(
        <ResourceDetailSheet
          open
          clusterId="c1"
          target={{ kind: 'secret', name: 'regcred-edge', namespace: 'default' }}
          canRevealSecret
          onOpenChange={() => {}}
        />,
      );
      await user.click(await screen.findByRole('button', { name: /Reveal\s+\.dockerconfigjson/i }));
      expect(screen.queryByText(/Docker Registry Credentials/i)).not.toBeInTheDocument();
      expect(screen.getByText('{not-valid-json')).toBeInTheDocument();
      v1.unmount();

      render(
        <ResourceDetailSheet
          open
          clusterId="c1"
          target={{ kind: 'secret', name: 'regcred-edge', namespace: 'default' }}
          canRevealSecret
          onOpenChange={() => {}}
        />,
      );
      await user.click(await screen.findByRole('button', { name: /Reveal\s+\.dockerconfigjson/i }));
      expect(await screen.findByText(/Docker Registry Credentials/i)).toBeInTheDocument();
      expect(screen.getByText('registry.example.com')).toBeInTheDocument();
      expect(screen.getByText('Auth Token Present')).toBeInTheDocument();
      expect(consoleErrSpy).not.toHaveBeenCalled();
    });
  });

  // ---------------------------------------------------------------------------
  // 3. ResourceCreateWizardDialog lossless YAML merge
  // ---------------------------------------------------------------------------
  describe('Probe 3: ResourceCreateWizardDialog lossless YAML merge', () => {
    it('preserves unmodeled metadata.annotations, spec.template.spec.dnsPolicy, and container envFrom across form edits', async () => {
      const user = userEvent.setup();
      const applySpy = vi.spyOn(k8sResourcesApi, 'applyClusterYAML').mockResolvedValue({
        dry_run: false,
        items: [{ api_version: 'apps/v1', kind: 'Deployment', namespace: 'default', name: 'demo-app', action: 'created' }],
      });

      render(
        <ResourceCreateWizardDialog
          open
          clusterId="c1"
          defaultNamespace="default"
          namespaces={['default', 'prod']}
          initialKind="Deployment"
          onOpenChange={() => {}}
        />,
      );

      const yamlEditor = screen.getByLabelText('YAML Editor') as HTMLTextAreaElement;

      const customYaml = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: custom-api
  namespace: prod
  annotations:
    custom.io/owner: platform-team
    prometheus.io/scrape: "true"
  labels:
    app: custom-api
spec:
  replicas: 2
  selector:
    matchLabels:
      app: custom-api
  template:
    metadata:
      labels:
        app: custom-api
    spec:
      dnsPolicy: ClusterFirstWithHostNet
      containers:
        - name: app
          image: nginx:1.26-alpine
          envFrom:
            - configMapRef:
                name: shared-env-cm
            - secretRef:
                name: shared-env-secret
`;

      fireEvent.change(yamlEditor, { target: { value: customYaml } });

      // Form reflects YAML edits
      const replicasInput = screen.getByLabelText(/Replicas|副本数/) as HTMLInputElement;
      const imageInput = screen.getByLabelText(/Container Image|镜像/) as HTMLInputElement;
      expect(replicasInput.value).toBe('2');
      expect(imageInput.value).toBe('nginx:1.26-alpine');

      // Now edit replicas AND image in the Form
      await user.clear(replicasInput);
      await user.type(replicasInput, '5');
      await user.clear(imageInput);
      await user.type(imageInput, 'nginx:1.27.3-alpine');

      // Verify YAML updated replicas & image AND kept all unmodeled fields
      expect(yamlEditor.value).toContain('replicas: 5');
      expect(yamlEditor.value).toContain('image: nginx:1.27.3-alpine');
      expect(yamlEditor.value).toContain('"custom.io/owner": platform-team');
      expect(yamlEditor.value).toContain('"prometheus.io/scrape": "true"');
      expect(yamlEditor.value).toContain('dnsPolicy: ClusterFirstWithHostNet');
      expect(yamlEditor.value).toContain('envFrom:');
      expect(yamlEditor.value).toContain('name: shared-env-cm');
      expect(yamlEditor.value).toContain('name: shared-env-secret');

      // Submit and verify merged YAML is sent
      await user.click(screen.getByRole('button', { name: /Create & Apply/i }));
      await waitFor(() => expect(applySpy).toHaveBeenCalledTimes(1));
      const submittedYaml = applySpy.mock.calls[0][1].yaml;
      expect(submittedYaml).toContain('replicas: 5');
      expect(submittedYaml).toContain('dnsPolicy: ClusterFirstWithHostNet');
      expect(submittedYaml).toContain('shared-env-cm');
    });
  });

  // ---------------------------------------------------------------------------
  // 4. PodLogStreamViewer probes
  // ---------------------------------------------------------------------------
  describe('Probe 4: PodLogStreamViewer resilience & edge cases', () => {
    it('handles regex special characters ([ and (), zero-length regex a*), ANSI edge sequences, >MAX_LOG_LINES truncation, and WS reconnect cleanup on unmount', async () => {
      const user = userEvent.setup();
      vi.stubGlobal('WebSocket', MockWebSocket as unknown as typeof WebSocket);
      const ticketSpy = vi.spyOn(authModule, 'issueWsTicket').mockResolvedValue('ticket-log');
      vi.spyOn(window, 'requestAnimationFrame').mockImplementation((cb) => {
        queueMicrotask(() => cb(0));
        return 1;
      });

      const ansiContent = [
        '\x1b[38;5;196m256color\x1b[0m \x1b[38;2;255;0;128mtruecolor\x1b[0m',
        '\x1b]0;pod-shell-title\x07after-osc-bel',
        '\x1b]8;;https://example.com\x1b\\osc-st-link\x1b]8;;\x1b\\',
        '\x1b[1;31mbold-red\x1b[22m-still-red\x1b[m-plain',
        'literal [bracket] and (paren) log line',
        'incomplete-esc-\x1b[',
      ].join('\n');

      vi.spyOn(k8sResourcesApi, 'getPodLogs').mockResolvedValue({
        pod_name: 'probe-pod',
        namespace: 'default',
        container: 'app',
        tail_lines: 200,
        truncated: false,
        content: ansiContent,
      });

      const consoleErrSpy = vi.spyOn(console, 'error').mockImplementation(() => {});

      const { unmount } = render(
        <PodLogStreamViewer
          clusterId="c1"
          namespace="default"
          podName="probe-pod"
          containers={[{ name: 'app', image: 'nginx', ready: true, restart_count: 0, state: 'Running' }]}
          selectedContainer="app"
          onSelectContainer={() => {}}
        />,
      );

      expect(await screen.findByText('256color')).toBeInTheDocument();
      expect(screen.getByText('truecolor')).toBeInTheDocument();
      expect(screen.getByText('after-osc-bel')).toBeInTheDocument();
      expect(screen.getByText('bold-red')).toHaveClass('font-bold', 'text-red-400');
      expect(screen.getByText('-still-red')).toHaveClass('text-red-400');
      expect(screen.getByText('-still-red')).not.toHaveClass('font-bold');

      // Plain text search with '[' and '(' (special regex chars)
      const searchBox = screen.getByPlaceholderText(/Search and highlight logs/i);
      fireEvent.change(searchBox, { target: { value: '[bracket]' } });
      expect(screen.getByText(/1\/1/)).toBeInTheDocument();
      fireEvent.change(searchBox, { target: { value: '(paren)' } });
      expect(screen.getByText(/1\/1/)).toBeInTheDocument();

      // Enable regex mode with invalid '[' and '(' -> must show invalid banner, not crash
      await user.click(screen.getByRole('button', { name: /Regular expression|pods\.logs\.regex/i }));
      await user.clear(searchBox);
      fireEvent.change(searchBox, { target: { value: '[' } });
      expect(await screen.findByText(/Invalid regex pattern/i)).toBeInTheDocument();

      fireEvent.change(searchBox, { target: { value: '(' } });
      expect(await screen.findByText(/Invalid regex pattern/i)).toBeInTheDocument();

      // Zero-length regex 'a*' must not infinite-loop
      fireEvent.change(searchBox, { target: { value: 'a*' } });
      expect(screen.queryByText(/Invalid regex pattern/i)).not.toBeInTheDocument();
      fireEvent.change(searchBox, { target: { value: '' } });

      // Follow logs & test multi-batch buffer truncation (> 5000 MAX_LOG_LINES)
      await user.click(screen.getByRole('switch', { name: /Follow/i }));
      await waitFor(() => expect(MockWebSocket.instances).toHaveLength(1));

      act(() => {
        MockWebSocket.instances[0].emitOpen();
        const batch1 = Array.from({ length: 3000 }, (_, i) => `log-row-${i}`).join('\n');
        MockWebSocket.instances[0].emitMessage({ type: 'log', data: batch1 });
      });
      expect(screen.queryByText(/exceeded 1 MiB and was truncated/i)).not.toBeInTheDocument();

      act(() => {
        const batch2 = Array.from({ length: 2500 }, (_, i) => `log-row-${3000 + i}`).join('\n');
        MockWebSocket.instances[0].emitMessage({ type: 'log', data: batch2 });
      });

      expect(await screen.findByText(/exceeded 1 MiB and was truncated/i)).toBeInTheDocument();
      // Oldest lines trimmed; newest line present; line count capped at 5000
      expect(screen.queryByText('log-row-0')).not.toBeInTheDocument();
      expect(screen.getByText('log-row-500')).toBeInTheDocument();
      expect(screen.getByText('log-row-5499')).toBeInTheDocument();

      // Switch to fake timers ONLY for the WS reconnect cleanup check
      vi.useFakeTimers();
      act(() => {
        MockWebSocket.instances[0].emitClose();
      });
      expect(screen.getByText(/Reconnecting/i)).toBeInTheDocument();
      const ticketCallsBeforeUnmount = ticketSpy.mock.calls.length;
      const wsCountBeforeUnmount = MockWebSocket.instances.length;

      unmount();

      await act(async () => {
        await vi.advanceTimersByTimeAsync(30_000);
      });
      expect(ticketSpy).toHaveBeenCalledTimes(ticketCallsBeforeUnmount);
      expect(MockWebSocket.instances).toHaveLength(wsCountBeforeUnmount);
      expect(consoleErrSpy).not.toHaveBeenCalled();
    }, 15_000);

    it('cancels in-flight WS ticket fetch if unmounted before ticket resolves', async () => {
      vi.stubGlobal('WebSocket', MockWebSocket as unknown as typeof WebSocket);
      let resolveTicket!: (v: string) => void;
      vi.spyOn(authModule, 'issueWsTicket').mockImplementation(
        () => new Promise<string>((r) => { resolveTicket = r; }),
      );
      vi.spyOn(k8sResourcesApi, 'getPodLogs').mockResolvedValue({
        pod_name: 'probe-pod',
        namespace: 'default',
        container: 'app',
        tail_lines: 200,
        truncated: false,
        content: '',
      });

      const user = userEvent.setup();
      const { unmount } = render(
        <PodLogStreamViewer
          clusterId="c1"
          namespace="default"
          podName="probe-pod"
          containers={[{ name: 'app', image: 'nginx', ready: true, restart_count: 0, state: 'Running' }]}
          selectedContainer="app"
          onSelectContainer={() => {}}
        />,
      );

      await user.click(screen.getByRole('switch', { name: /Follow/i }));
      await waitFor(() => expect(typeof resolveTicket).toBe('function'));
      unmount();

      await act(async () => {
        resolveTicket('late-ticket');
        await Promise.resolve();
      });
      expect(MockWebSocket.instances).toHaveLength(0);
    });
  });

  // ---------------------------------------------------------------------------
  // 5. K8sDataTable sort + selection invariant
  // ---------------------------------------------------------------------------
  describe('Probe 5: K8sDataTable sort & selection invariant', () => {
    it('sorts undefined, 0, negative, natural numeric, and string values across asc/desc/none', async () => {
      const user = userEvent.setup();
      type Item = { name: string; count?: number };
      const cols: K8sColumn<Item>[] = [
        { header: 'Name', sortKey: 'name', render: (r) => r.name },
        { header: 'Count', sortKey: 'count', sortValue: (r) => r.count as number, render: (r) => `${r.name}:${r.count ?? 'undef'}` },
      ];
      const items: Item[] = [
        { name: 'pod-10', count: 10 },
        { name: 'pod-2', count: 0 },
        { name: 'pod-missing', count: undefined },
        { name: 'pod-neg', count: -3 },
      ];

      render(
        <K8sDataTable
          columns={cols}
          items={items}
          rowKey={(r) => r.name}
          loading={false}
          emptyIcon={<Server />}
          emptyTitle="Empty"
          emptyDescription="Empty"
        />,
      );

      // Click Count -> asc: undefined (-1 first), then -3, 0, 10
      await user.click(screen.getByRole('button', { name: /Count/i }));
      let rows = screen.getAllByRole('row').slice(1);
      expect(rows.map((r) => r.textContent)).toEqual([
        expect.stringContaining('pod-missing:undef'),
        expect.stringContaining('pod-neg:-3'),
        expect.stringContaining('pod-2:0'),
        expect.stringContaining('pod-10:10'),
      ]);

      // Click Count -> desc: 10, 0, -3, undefined
      await user.click(screen.getByRole('button', { name: /Count/i }));
      rows = screen.getAllByRole('row').slice(1);
      expect(rows.map((r) => r.textContent)).toEqual([
        expect.stringContaining('pod-10:10'),
        expect.stringContaining('pod-2:0'),
        expect.stringContaining('pod-neg:-3'),
        expect.stringContaining('pod-missing:undef'),
      ]);

      // Click Name -> asc (natural numeric: pod-2 before pod-10)
      await user.click(screen.getByRole('button', { name: /Name/i }));
      rows = screen.getAllByRole('row').slice(1);
      expect(rows.map((r) => r.textContent)).toEqual([
        expect.stringContaining('pod-2'),
        expect.stringContaining('pod-10'),
        expect.stringContaining('pod-missing'),
        expect.stringContaining('pod-neg'),
      ]);
    });

    it('clears selectedKeys in GatewayApiPanel on cluster, namespace, page, and search changes', async () => {
      const user = userEvent.setup();
      vi.spyOn(k8sResourcesApi, 'listHTTPRoutes').mockImplementation(async (_cid, ns, q) => ({
        items: [
          {
            name: `route-${q?.page ?? 1}`,
            namespace: ns,
            api_version: 'gateway.networking.k8s.io/v1',
            hostnames: ['a.local'],
            parent_refs: [],
            rules: [],
            accepted: true,
            resolved_refs: true,
            labels: {},
            created_at: '2026-12-01T00:00:00Z',
          },
        ],
        total: 40,
        page: q?.page ?? 1,
        page_size: 20,
      }));
      const caps = { installed: true, gateway_class_version: 'v1', gateway_version: 'v1', http_route_version: 'v1' };

      const { rerender } = render(
        <MemoryRouter>
          <GatewayApiPanel tab="httproutes" clusterId="c1" namespace="default" canWrite capabilities={caps} capabilitiesLoading={false} refreshNonce={0} />
        </MemoryRouter>,
      );

      await screen.findByText('route-1');
      await user.click(screen.getByLabelText(/Select row default\/route-1/i));
      expect(screen.getByText(/1 selected/i)).toBeInTheDocument();

      // Page change clears selection
      await user.click(screen.getByRole('button', { name: '2' }));
      await screen.findByText('route-2');
      expect(screen.queryByText(/selected/i)).not.toBeInTheDocument();

      // Select on page 2, then namespace change clears selection
      await user.click(screen.getByLabelText(/Select row default\/route-2/i));
      expect(screen.getByText(/1 selected/i)).toBeInTheDocument();
      rerender(
        <MemoryRouter>
          <GatewayApiPanel tab="httproutes" clusterId="c1" namespace="prod" canWrite capabilities={caps} capabilitiesLoading={false} refreshNonce={0} />
        </MemoryRouter>,
      );
      await screen.findByText('route-1');
      expect(screen.queryByText(/selected/i)).not.toBeInTheDocument();

      // Select, then cluster change clears selection
      await user.click(screen.getByLabelText(/Select row prod\/route-1/i));
      expect(screen.getByText(/1 selected/i)).toBeInTheDocument();
      rerender(
        <MemoryRouter>
          <GatewayApiPanel tab="httproutes" clusterId="c2" namespace="prod" canWrite capabilities={caps} capabilitiesLoading={false} refreshNonce={0} />
        </MemoryRouter>,
      );
      await waitFor(() => expect(screen.queryByText(/selected/i)).not.toBeInTheDocument());

      // Select, then search change clears selection
      await user.click(screen.getByLabelText(/Select row prod\/route-1/i));
      expect(screen.getByText(/1 selected/i)).toBeInTheDocument();
      await user.type(screen.getByPlaceholderText(/Search HTTPRoute/i), 'api');
      await waitFor(() => expect(screen.queryByText(/selected/i)).not.toBeInTheDocument());
    });

    it('clears selectedKeys on page/search/cluster/namespace changes in ServiceListPage, DeploymentListPage, NodeListPage & PodListPage', async () => {
      const user = userEvent.setup();
      vi.spyOn(clustersApi, 'list').mockResolvedValue({
        items: [makeCluster('c1', 'Cluster 1'), makeCluster('c2', 'Cluster 2')],
        total: 2,
        page: 1,
        page_size: 100,
        summary: {
          total_clusters: 2,
          ready_clusters: 2,
          abnormal_clusters: 0,
          disabled_clusters: 0,
          total_nodes: 2,
          ready_nodes: 2,
          total_pods: 4,
          cpu_capacity_milli: 8000,
          cpu_allocatable_milli: 8000,
          cpu_requested_milli: 2000,
          memory_capacity_bytes: 17179869184,
          memory_allocatable_bytes: 17179869184,
          memory_requested_bytes: 4294967296,
        },
      });
      vi.spyOn(namespacesApi, 'list').mockResolvedValue({
        items: [makeNs('default'), makeNs('prod')],
        total: 2,
        page: 1,
        page_size: 200,
      });

      // ServiceListPage
      vi.spyOn(k8sResourcesApi, 'listServices').mockImplementation(async (_cid, ns, q) => ({
        items: [{ name: `svc-${q?.page ?? 1}`, namespace: ns, type: 'ClusterIP', cluster_ip: '10.0.0.1', external_ips: [], ports: [], selector: {}, labels: {}, created_at: '2026-12-01T00:00:00Z' }],
        total: 40,
        page: q?.page ?? 1,
        page_size: 20,
      }));
      const svcView = render(
        <MemoryRouter initialEntries={['/services?cluster=c1&namespace=default']}>
          <Routes><Route path="/services" element={<ServiceListPage />} /></Routes>
        </MemoryRouter>,
      );
      await screen.findByText('svc-1');
      await user.click(screen.getByLabelText(/Select row default\/svc-1/i));
      expect(screen.getByText(/1 selected/i)).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: '2' }));
      await screen.findByText('svc-2');
      expect(screen.queryByText(/selected/i)).not.toBeInTheDocument();
      svcView.unmount();

      // DeploymentListPage
      vi.spyOn(k8sResourcesApi, 'listWorkloads').mockImplementation(async (_cid, ns, _k, q) => ({
        items: [{ name: `dep-${q?.page ?? 1}`, namespace: ns, kind: 'deployments', desired_replicas: 1, ready_replicas: 1, available_replicas: 1, updated_replicas: 1, images: ['nginx'], selector: 'app=demo', strategy: 'RollingUpdate', status: 'Running', labels: {}, created_at: '2026-12-01T00:00:00Z' }],
        total: 40,
        page: q?.page ?? 1,
        page_size: 20,
      }));
      const depView = render(
        <MemoryRouter initialEntries={['/deployments?cluster=c1&namespace=default']}>
          <Routes><Route path="/deployments" element={<DeploymentListPage />} /></Routes>
        </MemoryRouter>,
      );
      await screen.findByText('dep-1');
      await user.click(screen.getByLabelText(/Select row default\/dep-1/i));
      expect(screen.getByText(/1 selected/i)).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: '2' }));
      await screen.findByText('dep-2');
      expect(screen.queryByText(/selected/i)).not.toBeInTheDocument();
      // Select on page 2, then switch namespace -> selection clears
      await user.click(screen.getByLabelText(/Select row default\/dep-2/i));
      expect(screen.getByText(/1 selected/i)).toBeInTheDocument();
      await user.click(screen.getByRole('combobox', { name: /Namespace/i }));
      await user.click(await screen.findByRole('option', { name: /^prod/i }));
      await screen.findByText('dep-1');
      expect(screen.queryByText(/selected/i)).not.toBeInTheDocument();
      // Select in prod, then switch cluster -> selection clears
      await user.click(screen.getByLabelText(/Select row prod\/dep-1/i));
      expect(screen.getByText(/1 selected/i)).toBeInTheDocument();
      await user.click(screen.getByRole('combobox', { name: /Cluster/i }));
      await user.click(await screen.findByRole('option', { name: /Cluster 2/i }));
      await waitFor(() => expect(screen.queryByText(/selected/i)).not.toBeInTheDocument());
      depView.unmount();

      // NodeListPage
      const nodes: ClusterNode[] = Array.from({ length: 25 }, (_, i) => ({
        name: `node-${i + 1}`,
        roles: ['worker'],
        status: 'Ready',
        unschedulable: false,
        internal_ip: `10.0.0.${i + 1}`,
        kubelet_version: 'v1.32.0',
        container_runtime: 'containerd',
        os_image: 'Ubuntu',
        kernel_version: '6.8.0',
        architecture: 'amd64',
        cpu_capacity_milli: 4000,
        cpu_allocatable_milli: 4000,
        cpu_requested_milli: 1000,
        memory_capacity_bytes: 8589934592,
        memory_allocatable_bytes: 8589934592,
        memory_requested_bytes: 1073741824,
        pod_count: 1,
        pod_capacity: 110,
        labels: {},
        created_at: '2026-12-01T00:00:00Z',
      }));
      vi.spyOn(clustersApi, 'listNodes').mockResolvedValue(nodes);
      vi.spyOn(k8sResourcesApi, 'getNodeMetrics').mockResolvedValue({ available: false, items: {} });

      const nodeView = render(
        <MemoryRouter initialEntries={['/nodes?cluster=c1']}>
          <Routes><Route path="/nodes" element={<NodeListPage />} /></Routes>
        </MemoryRouter>,
      );
      await screen.findByText('node-1');
      await user.click(screen.getByLabelText(/^Select row node-1$/i));
      expect(screen.getByText(/1 selected/i)).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: '2' }));
      await screen.findByText('node-21');
      expect(screen.queryByText(/selected/i)).not.toBeInTheDocument();
      // Select on page 2, then search clears selection
      await user.click(screen.getByLabelText(/^Select row node-21$/i));
      expect(screen.getByText(/1 selected/i)).toBeInTheDocument();
      await user.type(screen.getByPlaceholderText(/Search/i), 'node-1');
      await waitFor(() => expect(screen.queryByText(/selected/i)).not.toBeInTheDocument());
      nodeView.unmount();

      // PodListPage
      vi.spyOn(k8sResourcesApi, 'listPods').mockImplementation(async (_cid, ns, q) => ({
        items: [{ name: `pod-${q?.page ?? 1}`, namespace: ns, status: 'Running', phase: 'Running', ready_containers: 1, total_containers: 1, restarts: 0, node_name: 'node-1', pod_ip: '10.1.0.1', host_ip: '10.0.0.1', qos_class: 'BestEffort', containers: [], labels: {}, created_at: '2026-12-01T00:00:00Z' }],
        total: 40,
        page: q?.page ?? 1,
        page_size: 20,
      }));
      vi.spyOn(k8sResourcesApi, 'getPodMetrics').mockResolvedValue({ available: false, items: {} });

      render(
        <MemoryRouter initialEntries={['/pods?cluster=c1&namespace=default']}>
          <Routes><Route path="/pods" element={<PodListPage />} /></Routes>
        </MemoryRouter>,
      );
      await screen.findByText('pod-1');
      await user.click(screen.getByLabelText(/Select row default\/pod-1/i));
      expect(screen.getByText(/1 selected/i)).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: '2' }));
      await screen.findByText('pod-2');
      expect(screen.queryByText(/selected/i)).not.toBeInTheDocument();
      // Select on page 2, then search -> selection clears
      await user.click(screen.getByLabelText(/Select row default\/pod-2/i));
      expect(screen.getByText(/1 selected/i)).toBeInTheDocument();
      await user.type(screen.getByPlaceholderText(/Search/i), 'pod-1');
      await waitFor(() => expect(screen.queryByText(/selected/i)).not.toBeInTheDocument());
    }, 15_000);
  });

  // ---------------------------------------------------------------------------
  // 6. GatewayApiPanel & StorageExtendedPage (VolumeSnapshot) missing CRDs
  // ---------------------------------------------------------------------------
  describe('Probe 6: GatewayApiPanel & VolumeSnapshot missing CRDs graceful degradation', () => {
    it('renders clean EmptyState for every GatewayApiPanel tab when installed: false or empty list', async () => {
      const consoleErrSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
      const listHttpSpy = vi.spyOn(k8sResourcesApi, 'listHTTPRoutes').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 });

      const tabs: GatewayApiTab[] = [
        'httproutes', 'gateways', 'gatewayclasses', 'grpcroutes',
        'tcproutes', 'tlsroutes', 'referencegrants', 'backendtlspolicies',
      ];

      for (const tab of tabs) {
        const view = render(
          <MemoryRouter>
            <GatewayApiPanel
              tab={tab}
              clusterId="c1"
              namespace="default"
              canWrite
              capabilities={{ installed: false, gateway_class_version: '', gateway_version: '', http_route_version: '' }}
              capabilitiesLoading={false}
              refreshNonce={0}
            />
          </MemoryRouter>,
        );
        expect(await screen.findByText(/CRD not installed/i)).toBeInTheDocument();
        expect(screen.queryByRole('alert')).not.toBeInTheDocument();
        view.unmount();
      }

      // Never called listHTTPRoutes when installed: false
      expect(listHttpSpy).not.toHaveBeenCalled();

      // Installed: true with empty list also renders clean EmptyState
      render(
        <MemoryRouter>
          <GatewayApiPanel
            tab="httproutes"
            clusterId="c1"
            namespace="default"
            canWrite
            capabilities={{ installed: true, gateway_class_version: 'v1', gateway_version: 'v1', http_route_version: 'v1' }}
            capabilitiesLoading={false}
            refreshNonce={0}
          />
        </MemoryRouter>,
      );
      await waitFor(() => expect(listHttpSpy).toHaveBeenCalledTimes(1));
      expect(await screen.findByText(/No resources found|k8sResources\.emptyTitle/i)).toBeInTheDocument();
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
      expect(consoleErrSpy).not.toHaveBeenCalled();
    });

    it('renders clean EmptyState in VolumeSnapshotListPage when installed: false, status rejects, or list is empty', async () => {
      const user = userEvent.setup();
      const consoleErrSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
      vi.spyOn(clustersApi, 'list').mockResolvedValue({
        items: [makeCluster('c1', 'Cluster 1')],
        total: 1,
        page: 1,
        page_size: 100,
        summary: {
          total_clusters: 1, ready_clusters: 1, abnormal_clusters: 0, disabled_clusters: 0,
          total_nodes: 1, ready_nodes: 1, total_pods: 0,
          cpu_capacity_milli: 4000, cpu_allocatable_milli: 4000, cpu_requested_milli: 0,
          memory_capacity_bytes: 8589934592, memory_allocatable_bytes: 8589934592, memory_requested_bytes: 0,
        },
      });
      vi.spyOn(namespacesApi, 'list').mockResolvedValue({ items: [makeNs('default')], total: 1, page: 1, page_size: 200 });

      const listVsSpy = vi.spyOn(k8sResourcesApi, 'listVolumeSnapshots').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 });
      const listVscSpy = vi.spyOn(k8sResourcesApi, 'listVolumeSnapshotClasses').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 });

      // Case 1: status returns installed: false
      vi.spyOn(k8sResourcesApi, 'getVolumeSnapshotStatus').mockResolvedValueOnce({ installed: false });
      const v1 = render(
        <MemoryRouter initialEntries={['/volumesnapshots?cluster=c1&namespace=default']}>
          <Routes><Route path="/volumesnapshots" element={<VolumeSnapshotListPage />} /></Routes>
        </MemoryRouter>,
      );
      expect(await screen.findByText(/VolumeSnapshot CRDs not installed/i)).toBeInTheDocument();
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();

      // Switch to VolumeSnapshotClass tab while installed: false
      await user.click(screen.getByRole('button', { name: 'VolumeSnapshotClass' }));
      expect(await screen.findByText(/VolumeSnapshot CRDs not installed/i)).toBeInTheDocument();
      expect(listVsSpy).not.toHaveBeenCalled();
      expect(listVscSpy).not.toHaveBeenCalled();
      v1.unmount();

      // Case 2: status endpoint rejects -> graceful fallback
      vi.spyOn(k8sResourcesApi, 'getVolumeSnapshotStatus').mockRejectedValueOnce(new Error('500'));
      const v2 = render(
        <MemoryRouter initialEntries={['/volumesnapshots?cluster=c1&namespace=default']}>
          <Routes><Route path="/volumesnapshots" element={<VolumeSnapshotListPage />} /></Routes>
        </MemoryRouter>,
      );
      expect(await screen.findByText(/VolumeSnapshot CRDs not installed/i)).toBeInTheDocument();
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
      v2.unmount();

      // Case 3: installed: true with empty list
      vi.spyOn(k8sResourcesApi, 'getVolumeSnapshotStatus').mockResolvedValueOnce({
        installed: true,
        volume_snapshot_version: 'v1',
        volume_snapshot_class_version: 'v1',
      });
      render(
        <MemoryRouter initialEntries={['/volumesnapshots?cluster=c1&namespace=default']}>
          <Routes><Route path="/volumesnapshots" element={<VolumeSnapshotListPage />} /></Routes>
        </MemoryRouter>,
      );
      await waitFor(() => expect(listVsSpy).toHaveBeenCalledTimes(1));
      expect(await screen.findByText(/No resources found|k8sResources\.emptyTitle/i)).toBeInTheDocument();
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
      expect(consoleErrSpy).not.toHaveBeenCalled();
    });
  });
});
