import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { ResourceDetailSheet } from '@/components/resource-actions/ResourceDetailSheets';
import { ServiceListPage, SecretListPage } from '@/pages/resources/NetworkConfigPage';
import { IngressListPage, PVCListPage, StorageClassListPage } from '@/pages/resources/StorageIngressPage';
import { GatewayApiPanel } from '@/pages/resources/GatewayApiPanel';
import CRDListPage from '@/pages/resources/CRDListPage';
import { HelmReleasesPage } from '@/pages/resources/HelmReleasesPage';
import { K8sRbacPage } from '@/pages/resources/K8sRbacPage';
import { VolumeSnapshotListPage } from '@/pages/resources/StorageExtendedPage';
import { EndpointSliceListPage, NetworkPolicyListPage } from '@/pages/resources/NetworkSecurityPage';
import { ClusterGovernancePage } from '@/pages/resources/GovernanceAdmissionPage';
import { clustersApi, type Cluster } from '@/api/modules/clusters';
import { namespacesApi, type ClusterNamespace } from '@/api/modules/namespaces';
import { k8sResourcesApi } from '@/api/modules/k8sResources';
import { useStore } from '@/store/useStore';
import { identity } from './rbac-fixtures';

const sampleCluster: Cluster = {
  id: 'c1',
  code: 'dev-c1',
  name: 'Dev Cluster',
  description: '',
  environment: 'dev',
  region: 'local',
  labels: {},
  connection_mode: 'direct',
  api_server_url: 'https://10.0.0.1:6443',
  proxy_url: '',
  insecure_skip_tls_verify: true,
  cluster_uid: 'uid-c1',
  enabled: true,
  status: 'ready',
  status_message: '',
  kubernetes_version: 'v1.32.0',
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
  last_synced_at: '2026-12-01T00:00:00Z',
  version: 1,
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2026-12-01T00:00:00Z',
};

const sampleNs: ClusterNamespace = {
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
  created_at: '2026-12-01T00:00:00Z',
};

// Minimal DER TLV encoder to construct an authentic X.509 PEM cert for unit testing
function tlv(tag: number, content: number[]): number[] {
  const len = content.length;
  if (len < 128) return [tag, len, ...content];
  const lenBytes: number[] = [];
  let rem = len;
  while (rem > 0) {
    lenBytes.unshift(rem & 0xff);
    rem = Math.floor(rem / 256);
  }
  return [tag, 0x80 | lenBytes.length, ...lenBytes, ...content];
}
function strBytes(s: string): number[] {
  return Array.from(new TextEncoder().encode(s));
}
function makeTestCertPem(cn: string, issuerCn: string, sanDns: string, notAfterUtc: string): string {
  const cnOid = [0x06, 0x03, 0x55, 0x04, 0x03];
  const makeName = (val: string) => tlv(0x30, tlv(0x31, tlv(0x30, [...cnOid, ...tlv(0x0c, strBytes(val))])));
  const validity = tlv(0x30, [
    ...tlv(0x17, strBytes('250101000000Z')),
    ...tlv(0x17, strBytes(notAfterUtc)),
  ]);
  const sanExtValue = tlv(0x04, tlv(0x30, tlv(0x82, strBytes(sanDns))));
  const sanExt = tlv(0x30, [0x06, 0x03, 0x55, 0x1d, 0x11, ...sanExtValue]);
  const extensions = tlv(0xa3, tlv(0x30, sanExt));
  const tbs = tlv(0x30, [
    ...tlv(0xa0, [0x02, 0x01, 0x02]), // v3
    0x02, 0x01, 0x01, // serial
    ...tlv(0x30, [0x06, 0x03, 0x2a, 0x03, 0x04]), // sig alg
    ...makeName(issuerCn),
    ...validity,
    ...makeName(cn),
    ...tlv(0x30, []), // spki
    ...extensions,
  ]);
  const cert = tlv(0x30, [...tbs, ...tlv(0x30, []), 0x03, 0x02, 0x00, 0x00]);
  const b64 = btoa(String.fromCharCode(...cert));
  return `-----BEGIN CERTIFICATE-----\n${b64}\n-----END CERTIFICATE-----`;
}

function LocationProbe() {
  const loc = useLocation();
  return <div data-testid="location-probe">{`${loc.pathname}${loc.search}`}</div>;
}

describe('Milestone M7: Network, Storage, Gateway, CRD, RBAC, Governance & Helm', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    useStore.setState({
      activeClusterId: '',
      activeNamespace: '',
      identity: {
        ...identity,
        permissions: [
          'clusters.read',
          'clusters.write',
          'namespaces.read',
          'workloads.read',
          'resources.read',
          'resources.write',
          'resources.secrets.read',
          'resources.secrets.write',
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
      items: [sampleNs],
      total: 1,
      page: 1,
      page_size: 200,
    });
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('R1.4: GatewayApiPanel uses namespace= param and resets page on cluster/namespace/tab change', async () => {
    const user = userEvent.setup();
    const listHttpSpy = vi.spyOn(k8sResourcesApi, 'listHTTPRoutes').mockResolvedValue({
      items: [
        {
          name: 'api-route',
          namespace: 'default',
          api_version: 'gateway.networking.k8s.io/v1',
          hostnames: ['api.local'],
          parent_refs: [{ name: 'gw-main', namespace: 'default', section_name: 'https', accepted: true, resolved_refs: true }],
          rules: [{ matches: ['/v1'], backends: [{ kind: 'Service', name: 'backend-svc', namespace: 'prod', port: 8080, weight: 100 }] }],
          accepted: true,
          resolved_refs: true,
          labels: {},
          created_at: '2026-12-01T00:00:00Z',
        },
      ],
      total: 25,
      page: 1,
      page_size: 20,
    });

    const caps = {
      installed: true,
      gateway_class_version: 'v1',
      gateway_version: 'v1',
      http_route_version: 'v1',
    };

    const { rerender } = render(
      <MemoryRouter initialEntries={['/ingresses']}>
        <LocationProbe />
        <GatewayApiPanel
          tab="httproutes"
          clusterId="c1"
          namespace="default"
          canWrite
          capabilities={caps}
          capabilitiesLoading={false}
          refreshNonce={0}
        />
      </MemoryRouter>,
    );

    expect(await screen.findByText('api-route')).toBeInTheDocument();
    // Move to page 2
    await user.click(screen.getByRole('button', { name: '2' }));
    await waitFor(() => expect(listHttpSpy).toHaveBeenLastCalledWith('c1', 'default', expect.objectContaining({ page: 2 })));

    // Changing namespace resets page back to 1
    rerender(
      <MemoryRouter initialEntries={['/ingresses']}>
        <LocationProbe />
        <GatewayApiPanel
          tab="httproutes"
          clusterId="c1"
          namespace="prod"
          canWrite
          capabilities={caps}
          capabilitiesLoading={false}
          refreshNonce={0}
        />
      </MemoryRouter>,
    );
    await waitFor(() => expect(listHttpSpy).toHaveBeenLastCalledWith('c1', 'prod', expect.objectContaining({ page: 1 })));

    // Compact rule summary badge is shown and clicking Service backend link navigates with &namespace= and &search=
    expect(await screen.findByText(/1 rules · 1 svc/i)).toBeInTheDocument();
    await user.click(await screen.findByRole('button', { name: /backend-svc:8080/i }));
    expect(screen.getByTestId('location-probe')).toHaveTextContent('/services?cluster=c1&namespace=prod&search=backend-svc');
  });

  it('R1.4 & R2.6: NetworkConfigPage reads URL search, filters Service/Secret type, and shows external_ips + port names', async () => {
    const user = userEvent.setup();
    const listSvcSpy = vi.spyOn(k8sResourcesApi, 'listServices').mockResolvedValue({
      items: [
        {
          name: 'edge-lb',
          namespace: 'default',
          type: 'LoadBalancer',
          cluster_ip: '10.96.0.10',
          external_ips: ['203.0.113.10'],
          ports: [{ name: 'https', protocol: 'TCP', port: 443, target_port: '8443', node_port: 30443 }],
          selector: { app: 'edge' },
          labels: {},
          created_at: '2026-12-01T00:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });

    const { unmount } = render(
      <MemoryRouter initialEntries={['/services?cluster=c1&namespace=default&search=edge-lb']}>
        <Routes>
          <Route path="/services" element={<ServiceListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('edge-lb')).toBeInTheDocument();
    expect(screen.getByText('203.0.113.10')).toBeInTheDocument();
    expect(screen.getByText(/https: 443:8443\/TCP \(30443\)/)).toBeInTheDocument();
    expect(listSvcSpy).toHaveBeenCalledWith('c1', 'default', expect.objectContaining({ search: 'edge-lb' }));

    await user.click(screen.getByRole('combobox', { name: 'Type' }));
    await user.click(await screen.findByRole('option', { name: 'LoadBalancer' }));
    await waitFor(() => expect(listSvcSpy).toHaveBeenLastCalledWith('c1', 'default', expect.objectContaining({ status: 'LoadBalancer' })));
    unmount();

    const listSecSpy = vi.spyOn(k8sResourcesApi, 'listSecrets').mockResolvedValue({
      items: [],
      total: 0,
      page: 1,
      page_size: 20,
    });
    render(
      <MemoryRouter initialEntries={['/secrets?cluster=c1&namespace=default']}>
        <Routes>
          <Route path="/secrets" element={<SecretListPage />} />
        </Routes>
      </MemoryRouter>,
    );
    await waitFor(() => expect(listSecSpy).toHaveBeenCalled());
    await user.click(screen.getByRole('combobox', { name: 'Type' }));
    await user.click(await screen.findByRole('option', { name: 'kubernetes.io/tls' }));
    await waitFor(() => expect(listSecSpy).toHaveBeenLastCalledWith('c1', 'default', expect.objectContaining({ status: 'kubernetes.io/tls' })));
  });

  it('R1.4 & R3.6: StorageIngressPage jumps to Service with search=, resizes PVC, and sets default StorageClass', async () => {
    const user = userEvent.setup();
    vi.spyOn(k8sResourcesApi, 'getGatewayAPIStatus').mockResolvedValue({
      installed: false,
      gateway_class_version: '',
      gateway_version: '',
      http_route_version: '',
    });
    vi.spyOn(k8sResourcesApi, 'listIngresses').mockResolvedValue({
      items: [
        {
          name: 'web-ing',
          namespace: 'default',
          ingress_class: 'nginx',
          hosts: ['app.example.com'],
          addresses: ['1.2.3.4'],
          tls: true,
          rules: [{ host: 'app.example.com', path: '/api', path_type: 'Prefix', service_name: 'api-svc', service_port: '80' }],
          labels: {},
          created_at: '2026-12-01T00:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });

    const { unmount } = render(
      <MemoryRouter initialEntries={['/ingresses?cluster=c1&namespace=default']}>
        <LocationProbe />
        <Routes>
          <Route path="/ingresses" element={<IngressListPage />} />
          <Route path="/services" element={<div />} />
        </Routes>
      </MemoryRouter>,
    );

    await user.click(await screen.findByRole('button', { name: /\/api → api-svc:80/i }));
    expect(screen.getByTestId('location-probe')).toHaveTextContent('/services?cluster=c1&namespace=default&search=api-svc');
    unmount();

    // PVC Resize
    vi.spyOn(k8sResourcesApi, 'listPVCs').mockResolvedValue({
      items: [
        {
          name: 'pg-data',
          namespace: 'default',
          status: 'Bound',
          volume_name: 'pv-001',
          storage_class: 'gp3',
          capacity: '10Gi',
          access_modes: ['RWO'],
          volume_mode: 'Filesystem',
          mounted_by: ['pg-0'],
          labels: {},
          created_at: '2026-12-01T00:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });
    const resizeSpy = vi.spyOn(k8sResourcesApi, 'resizePVC').mockResolvedValue({
      name: 'pg-data',
      namespace: 'default',
      status: 'Bound',
      volume_name: 'pv-001',
      storage_class: 'gp3',
      capacity: '20Gi',
      requested_storage: '20Gi',
      access_modes: ['RWO'],
      volume_mode: 'Filesystem',
      mounted_by: ['pg-0'],
      labels: {},
      annotations: {},
      yaml: 'kind: PersistentVolumeClaim',
      created_at: '2026-12-01T00:00:00Z',
    });

    const pvcView = render(
      <MemoryRouter initialEntries={['/pvcs?cluster=c1&namespace=default']}>
        <Routes>
          <Route path="/pvcs" element={<PVCListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    await user.click(await screen.findByRole('button', { name: /More actions for pg-data|更多操作/i }));
    await user.click(await screen.findByRole('menuitem', { name: /Resize PVC|k8sResources\.pvcDetail\.resizeAction/i }));
    const sizeInput = await screen.findByLabelText(/Target Storage Size|k8sResources\.pvcDetail\.newSize/i);
    await user.clear(sizeInput);
    await user.type(sizeInput, '20Gi');
    await user.click(screen.getByRole('button', { name: /Expand PVC|k8sResources\.pvcDetail\.resizeConfirm/i }));
    await waitFor(() => expect(resizeSpy).toHaveBeenCalledWith('c1', 'default', 'pg-data', '20Gi'));
    pvcView.unmount();

    // StorageClass Set Default
    vi.spyOn(k8sResourcesApi, 'listStorageClasses').mockResolvedValue({
      items: [
        {
          name: 'fast-ssd',
          provisioner: 'ebs.csi.aws.com',
          reclaim_policy: 'Delete',
          volume_binding_mode: 'WaitForFirstConsumer',
          allow_volume_expansion: true,
          is_default: false,
          labels: {},
          created_at: '2026-12-01T00:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });
    const setDefaultSpy = vi.spyOn(k8sResourcesApi, 'setDefaultStorageClass').mockResolvedValue({
      name: 'fast-ssd',
      provisioner: 'ebs.csi.aws.com',
      reclaim_policy: 'Delete',
      volume_binding_mode: 'WaitForFirstConsumer',
      allow_volume_expansion: true,
      is_default: true,
      parameters: {},
      mount_options: [],
      labels: {},
      annotations: {},
      yaml: 'kind: StorageClass',
      created_at: '2026-12-01T00:00:00Z',
    });

    render(
      <MemoryRouter initialEntries={['/storageclasses?cluster=c1']}>
        <Routes>
          <Route path="/storageclasses" element={<StorageClassListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    await user.click(await screen.findByRole('button', { name: /More actions for fast-ssd|更多操作/i }));
    await user.click(await screen.findByRole('menuitem', { name: /Set as Default|k8sResources\.scDetail\.setDefault/i }));
    await waitFor(() => expect(setDefaultSpy).toHaveBeenCalledWith('c1', 'fast-ssd'));
  });

  it('R3.6: ResourceDetailSheets decodes TLS certs, dockerconfigjson, per-key reveal, ConfigMap binaryData & reverse references', async () => {
    const user = userEvent.setup();
    const pem = makeTestCertPem('api.example.com', 'AeroCA', 'api.example.com', '280101000000Z');

    vi.spyOn(k8sResourcesApi, 'getSecretMasked').mockResolvedValue({
      name: 'tls-secret',
      namespace: 'default',
      type: 'kubernetes.io/tls',
      keys: ['tls.crt', 'tls.key'],
      data_count: 2,
      immutable: false,
      labels: {},
      annotations: {},
      yaml: 'kind: Secret',
      created_at: '2026-12-01T00:00:00Z',
    });
    vi.spyOn(k8sResourcesApi, 'revealSecret').mockResolvedValue({
      name: 'tls-secret',
      namespace: 'default',
      type: 'kubernetes.io/tls',
      entries: [
        { key: 'tls.crt', value: pem, binary: false },
        { key: 'tls.key', value: 'PRIVATE-KEY-DATA', binary: false },
      ],
    });
    const secRefsSpy = vi.spyOn(k8sResourcesApi, 'getSecretReferences').mockResolvedValue({
      kind: 'Secret',
      name: 'tls-secret',
      namespace: 'default',
      items: [{ kind: 'Ingress', name: 'web-ing', namespace: 'default', reference_type: 'TLS' }],
    });

    const secView = render(
      <ResourceDetailSheet
        open
        clusterId="c1"
        target={{ kind: 'secret', name: 'tls-secret', namespace: 'default' }}
        canRevealSecret
        onOpenChange={() => {}}
      />,
    );

    // Per-key reveal for tls.crt only
    await user.click(await screen.findByRole('button', { name: /(Reveal|k8sResources\.detail\.revealKey)\s+tls\.crt/i }));
    expect(await screen.findByText(/TLS Certificate \(X\.509\)|k8sResources\.detail\.tlsCertificateTitle/i)).toBeInTheDocument();
    expect(screen.getByText('api.example.com')).toBeInTheDocument();
    expect(screen.getByText('CN=AeroCA')).toBeInTheDocument();
    expect(screen.getByText('DNS:api.example.com')).toBeInTheDocument();
    // tls.key remains masked
    expect(screen.getByText('••••••••••••••••••••••••')).toBeInTheDocument();

    // Base64 toggle
    await user.click(screen.getByRole('button', { name: 'Base64' }));
    expect(screen.getByRole('button', { name: /Raw|k8sResources\.detail\.rawView/i })).toBeInTheDocument();

    // Reverse References tab
    await user.click(screen.getByRole('tab', { name: /References|k8sResources\.detail\.tabReferences/i }));
    await waitFor(() => expect(secRefsSpy).toHaveBeenCalledWith('c1', 'default', 'tls-secret'));
    expect(await screen.findByText('web-ing')).toBeInTheDocument();
    secView.unmount();

    // dockerconfigjson viewer
    vi.spyOn(k8sResourcesApi, 'getSecretMasked').mockResolvedValue({
      name: 'regcred',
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
    vi.spyOn(k8sResourcesApi, 'revealSecret').mockResolvedValue({
      name: 'regcred',
      namespace: 'default',
      type: 'kubernetes.io/dockerconfigjson',
      entries: [
        {
          key: '.dockerconfigjson',
          value: JSON.stringify({ auths: { 'ghcr.io': { username: 'octocat', email: 'ci@example.com', auth: 'dG9rZW4=' } } }),
          binary: false,
        },
      ],
    });

    const dockerView = render(
      <ResourceDetailSheet
        open
        clusterId="c1"
        target={{ kind: 'secret', name: 'regcred', namespace: 'default' }}
        canRevealSecret
        onOpenChange={() => {}}
      />,
    );
    await user.click(await screen.findByRole('button', { name: /(Reveal|k8sResources\.detail\.revealKey)\s+\.dockerconfigjson/i }));
    expect(await screen.findByText('ghcr.io')).toBeInTheDocument();
    expect(screen.getByText('octocat')).toBeInTheDocument();
    dockerView.unmount();

    // ConfigMap binaryData delete
    vi.spyOn(k8sResourcesApi, 'getConfigMap').mockResolvedValue({
      name: 'app-cfg',
      namespace: 'default',
      keys: ['app.conf'],
      binary_keys: ['logo.png'],
      data_count: 2,
      immutable: false,
      labels: {},
      annotations: {},
      data: { 'app.conf': 'port=8080' },
      binary_data: { 'logo.png': 'AQID' },
      yaml: 'kind: ConfigMap',
      created_at: '2026-12-01T00:00:00Z',
    });
    const updateCmSpy = vi.spyOn(k8sResourcesApi, 'updateConfigMapData').mockResolvedValue({
      name: 'app-cfg',
      namespace: 'default',
      keys: ['app.conf'],
      binary_keys: [],
      data_count: 1,
      immutable: false,
      labels: {},
      annotations: {},
      data: { 'app.conf': 'port=8080' },
      yaml: 'kind: ConfigMap',
      created_at: '2026-12-01T00:00:00Z',
    });

    render(
      <ResourceDetailSheet
        open
        clusterId="c1"
        target={{ kind: 'configmap', name: 'app-cfg', namespace: 'default' }}
        canRevealSecret
        onOpenChange={() => {}}
      />,
    );
    expect(await screen.findByText(/Binary Data \(1\)|k8sResources\.detail\.binaryDataTitle/i)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Delete logo\.png/i }));
    await waitFor(() => expect(updateCmSpy).toHaveBeenCalledWith('c1', 'default', 'app-cfg', { 'app.conf': 'port=8080' }, {}));
  });

  it('R3.6: ResourceDetailSheets renders Service traffic policies, ip_families, matching_pods, clickable endpoints & Events tab', async () => {
    const user = userEvent.setup();
    vi.spyOn(k8sResourcesApi, 'getService').mockResolvedValue({
      name: 'web-svc',
      namespace: 'default',
      type: 'LoadBalancer',
      cluster_ip: '10.96.0.20',
      external_ips: ['203.0.113.20'],
      ports: [{ name: 'http', protocol: 'TCP', port: 80, target_port: '8080' }],
      selector: { app: 'web' },
      session_affinity: 'None',
      external_traffic_policy: 'Local',
      internal_traffic_policy: 'Cluster',
      ip_families: ['IPv4', 'IPv6'],
      endpoints: [{ ip: '10.42.0.9', pod_name: 'web-pod-1', node_name: 'node-a', ready: true }],
      matching_pods: [{ name: 'web-pod-1', pod_ip: '10.42.0.9', node_name: 'node-a', status: 'Running', ready: true }],
      labels: {},
      annotations: {},
      yaml: 'kind: Service',
      created_at: '2026-12-01T00:00:00Z',
    });
    const listSvcEventsSpy = vi.spyOn(k8sResourcesApi, 'listEvents').mockResolvedValue({
      items: [
        {
          name: 'svc-ev',
          namespace: 'default',
          type: 'Normal',
          reason: 'EnsuringLoadBalancer',
          message: 'Ensuring load balancer',
          count: 1,
          source: 'service-controller',
          involved_kind: 'Service',
          involved_name: 'web-svc',
          first_seen: '2026-12-01T00:00:00Z',
          last_seen: '2026-12-01T00:01:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 50,
    });

    render(
      <MemoryRouter initialEntries={['/services']}>
        <LocationProbe />
        <ResourceDetailSheet
          open
          clusterId="c1"
          target={{ kind: 'service', name: 'web-svc', namespace: 'default' }}
          canRevealSecret
          onOpenChange={() => {}}
        />
      </MemoryRouter>,
    );

    expect(await screen.findByText('Local')).toBeInTheDocument();
    expect(screen.getByText('IPv4, IPv6')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /\(web-pod-1\)/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'web-pod-1' })).toBeInTheDocument();

    await user.click(screen.getByRole('tab', { name: /Events|workloads\.detail\.tabEvents/i }));
    await waitFor(() => expect(listSvcEventsSpy).toHaveBeenCalledWith('c1', 'default', expect.objectContaining({ involved_kind: 'Service', involved_name: 'web-svc' })));
    expect(await screen.findByText('Ensuring load balancer')).toBeInTheDocument();
  });

  it('R3.6: CRDListPage renders CRD detail schema, dynamic printer columns, and cluster/namespaced CR events', async () => {
    const user = userEvent.setup();
    vi.spyOn(k8sResourcesApi, 'listCRDs').mockResolvedValue({
      items: [
        {
          name: 'certificates.cert-manager.io',
          group: 'cert-manager.io',
          kind: 'Certificate',
          plural: 'certificates',
          scope: 'Namespaced',
          preferred_version: 'v1',
          versions: ['v1'],
          short_names: ['cert'],
          categories: ['cert-manager'],
          established: true,
          additional_printer_columns: [
            { name: 'Ready', type: 'string', json_path: '.status.conditions[0].status' },
            { name: 'Secret', type: 'string', json_path: '.spec.secretName' },
          ],
          created_at: '2026-12-01T00:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });
    vi.spyOn(k8sResourcesApi, 'listCustomObjects').mockResolvedValue({
      items: [
        {
          name: 'api-cert',
          namespace: 'default',
          api_version: 'cert-manager.io/v1',
          kind: 'Certificate',
          status: 'Ready',
          printer_columns: { Ready: 'True', Secret: 'api-tls' },
          labels: {},
          created_at: '2026-12-01T00:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });
    vi.spyOn(k8sResourcesApi, 'getCustomObject').mockResolvedValue({
      name: 'api-cert',
      namespace: 'default',
      api_version: 'cert-manager.io/v1',
      kind: 'Certificate',
      status: 'Ready',
      printer_columns: { Ready: 'True', Secret: 'api-tls' },
      conditions: [{ type: 'Ready', status: 'True', message: 'Certificate is up to date' }],
      labels: { env: 'prod' },
      annotations: {},
      yaml: 'kind: Certificate',
      created_at: '2026-12-01T00:00:00Z',
    });
    const listEventsSpy = vi.spyOn(k8sResourcesApi, 'listEvents').mockResolvedValue({
      items: [
        {
          name: 'cert-ev',
          namespace: 'default',
          type: 'Normal',
          reason: 'Issuing',
          message: 'Issuing certificate as Secret does not exist',
          count: 1,
          source: 'cert-manager',
          involved_kind: 'Certificate',
          involved_name: 'api-cert',
          first_seen: '2026-12-01T00:00:00Z',
          last_seen: '2026-12-01T00:01:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 50,
    });

    render(
      <MemoryRouter initialEntries={['/crds?cluster=c1']}>
        <Routes>
          <Route path="/crds" element={<CRDListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText('certificates')).toBeInTheDocument();
    expect(screen.getByText('cert')).toBeInTheDocument();

    // Open CR list for Certificate
    await user.click(screen.getByRole('button', { name: 'Certificate' }));
    expect(await screen.findByText('api-cert')).toBeInTheDocument();
    // Dynamic printer columns rendered
    expect(screen.getByText('api-tls')).toBeInTheDocument();

    // Inspect CR & check Events tab
    await user.click(screen.getByRole('button', { name: 'api-cert' }));
    expect(await screen.findByText('Certificate is up to date')).toBeInTheDocument();
    await user.click(screen.getByRole('tab', { name: 'Events' }));
    await waitFor(() => expect(listEventsSpy).toHaveBeenCalledWith('c1', 'default', expect.objectContaining({ involved_kind: 'Certificate', involved_name: 'api-cert' })));
    expect(await screen.findByText(/Issuing certificate as Secret does not exist/)).toBeInTheDocument();
  });

  it('R4.2 & R4.4: gracefully degrades when VolumeSnapshot or Gateway API CRDs are absent without error alerts', async () => {
    vi.spyOn(k8sResourcesApi, 'getVolumeSnapshotStatus').mockResolvedValue({ installed: false });

    const vsView = render(
      <MemoryRouter initialEntries={['/volumesnapshots?cluster=c1']}>
        <Routes>
          <Route path="/volumesnapshots" element={<VolumeSnapshotListPage />} />
        </Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText(/VolumeSnapshot CRDs not installed|storageExt\.snapshot\.notInstalledTitle/i)).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    vsView.unmount();

    render(
      <MemoryRouter>
        <GatewayApiPanel
          tab="grpcroutes"
          clusterId="c1"
          namespace="default"
          canWrite
          capabilities={{ installed: true, gateway_class_version: 'v1', gateway_version: 'v1', http_route_version: 'v1' }}
          capabilitiesLoading={false}
          refreshNonce={0}
        />
      </MemoryRouter>,
    );
    expect(await screen.findByText(/GRPCRoute CRD not installed|k8sResources\.gatewayApi\.notInstalledKindTitle/i)).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('R4.4, R4.5, R4.6, R4.7: renders HelmReleasesPage (with rollback), K8sRbacPage, NetworkSecurityPage & ClusterGovernancePage', async () => {
    const user = userEvent.setup();
    vi.spyOn(k8sResourcesApi, 'listHelmReleases').mockResolvedValue({
      items: [
        {
          name: 'ingress-nginx',
          namespace: 'default',
          revision: 2,
          status: 'deployed',
          chart: 'ingress-nginx',
          chart_version: '4.11.0',
          app_version: '1.11.0',
          updated: '2026-12-01T00:00:00Z',
          storage_type: 'secret',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    });
    vi.spyOn(k8sResourcesApi, 'getHelmRelease').mockResolvedValue({
      name: 'ingress-nginx',
      namespace: 'default',
      revision: 2,
      status: 'deployed',
      chart: 'ingress-nginx',
      chart_version: '4.11.0',
      app_version: '1.11.0',
      updated: '2026-12-01T00:00:00Z',
      storage_type: 'secret',
      values_yaml: 'controller:\n  replicaCount: 2\n',
      manifest: 'kind: Deployment\nmetadata:\n  name: ingress-nginx\n',
      resources: [{ api_version: 'apps/v1', kind: 'Deployment', namespace: 'default', name: 'ingress-nginx' }],
      history_count: 2,
    });
    vi.spyOn(k8sResourcesApi, 'getHelmReleaseHistory').mockResolvedValue([
      { revision: 2, status: 'deployed', chart: 'ingress-nginx', chart_version: '4.11.0', updated: '2026-12-01T00:00:00Z', storage_type: 'secret' },
      { revision: 1, status: 'superseded', chart: 'ingress-nginx', chart_version: '4.10.0', updated: '2026-11-30T00:00:00Z', storage_type: 'secret' },
    ]);
    const rollbackSpy = vi.spyOn(k8sResourcesApi, 'rollbackHelmRelease').mockResolvedValue({
      name: 'ingress-nginx',
      namespace: 'default',
      revision: 3,
      status: 'deployed',
      chart: 'ingress-nginx',
      chart_version: '4.10.0',
      updated: '2026-12-01T01:00:00Z',
      storage_type: 'secret',
      values_yaml: '',
      manifest: '',
      resources: [],
      history_count: 3,
    });

    const helmView = render(
      <MemoryRouter initialEntries={['/helm-releases?cluster=c1&namespace=default']}>
        <Routes>
          <Route path="/helm-releases" element={<HelmReleasesPage />} />
        </Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText('ingress-nginx-4.11.0')).toBeInTheDocument();
    await user.click(screen.getByText('ingress-nginx'));
    await user.click(await screen.findByRole('tab', { name: /History \(2\)|helm\.detail\.tabHistory/i }));
    await user.click(await screen.findByRole('button', { name: /Rollback/i }));
    await user.click(screen.getByRole('dialog').querySelector('button:last-child')!);
    await waitFor(() => expect(rollbackSpy).toHaveBeenCalledWith('c1', 'default', 'ingress-nginx', { revision: 1 }));
    helmView.unmount();

    // K8sRbacPage
    vi.spyOn(k8sResourcesApi, 'listServiceAccounts').mockResolvedValue({
      items: [{ name: 'builder-sa', namespace: 'default', secrets_count: 1, image_pull_secrets: ['regcred'], labels: {}, created_at: '2026-12-01T00:00:00Z' }],
      total: 1,
      page: 1,
      page_size: 20,
    });
    const rbacView = render(
      <MemoryRouter initialEntries={['/k8s-rbac?cluster=c1&namespace=default']}>
        <Routes>
          <Route path="/k8s-rbac" element={<K8sRbacPage />} />
        </Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText('builder-sa')).toBeInTheDocument();
    rbacView.unmount();

    // NetworkPolicy + EndpointSlice + ClusterGovernance
    vi.spyOn(k8sResourcesApi, 'listNetworkPolicies').mockResolvedValue({
      items: [{ name: 'deny-all', namespace: 'default', pod_selector: '*', policy_types: ['Ingress'], ingress_rules_count: 0, egress_rules_count: 0, labels: {}, created_at: '2026-12-01T00:00:00Z' }],
      total: 1,
      page: 1,
      page_size: 20,
    });
    const npView = render(
      <MemoryRouter initialEntries={['/networkpolicies?cluster=c1&namespace=default']}>
        <Routes>
          <Route path="/networkpolicies" element={<NetworkPolicyListPage />} />
        </Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText('deny-all')).toBeInTheDocument();
    npView.unmount();

    vi.spyOn(k8sResourcesApi, 'listEndpointSlices').mockResolvedValue({
      items: [{ name: 'web-abc', namespace: 'default', service_name: 'web', address_type: 'IPv4', ports: ['80/TCP'], endpoints_count: 2, ready_count: 2, labels: {}, created_at: '2026-12-01T00:00:00Z' }],
      total: 1,
      page: 1,
      page_size: 20,
    });
    const esView = render(
      <MemoryRouter initialEntries={['/endpointslices?cluster=c1&namespace=default']}>
        <Routes>
          <Route path="/endpointslices" element={<EndpointSliceListPage />} />
        </Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText('web-abc')).toBeInTheDocument();
    esView.unmount();

    vi.spyOn(k8sResourcesApi, 'listPriorityClasses').mockResolvedValue({
      items: [{ name: 'high-priority', value: 1000000, global_default: false, labels: {}, created_at: '2026-12-01T00:00:00Z' }],
      total: 1,
      page: 1,
      page_size: 20,
    });
    render(
      <MemoryRouter initialEntries={['/governance?cluster=c1']}>
        <Routes>
          <Route path="/governance" element={<ClusterGovernancePage />} />
        </Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText('high-priority')).toBeInTheDocument();
  });

  it('R3.6 & R4.2 repair: ignores unclosed PEM BEGIN block, decodes multi-octet ASN.1 lengths (>255B), and avoids VolumeSnapshot version shadowing', async () => {
    const user = userEvent.setup();
    // Long SAN DNS name (>260 bytes) forces 2-octet ASN.1 DER length (0x82 ...) on SAN, TBS, and outer Certificate SEQUENCE
    const longSan = `${'sub-'.repeat(65)}multi-octet.example.com`;
    const validPem = makeTestCertPem('multi.example.com', 'MultiOctetCA', longSan, '280601000000Z');
    const pemWithUnclosedHeader = `-----BEGIN CERTIFICATE-----\nTRUNCATEDUNCLOSEDHEADER\n${validPem}`;

    vi.spyOn(k8sResourcesApi, 'getSecretMasked').mockResolvedValue({
      name: 'tls-multi-octet',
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
    vi.spyOn(k8sResourcesApi, 'revealSecret').mockResolvedValue({
      name: 'tls-multi-octet',
      namespace: 'default',
      type: 'kubernetes.io/tls',
      entries: [{ key: 'tls.crt', value: pemWithUnclosedHeader, binary: false }],
    });
    vi.spyOn(k8sResourcesApi, 'getSecretReferences').mockResolvedValue({
      kind: 'Secret',
      name: 'tls-multi-octet',
      namespace: 'default',
      items: [],
    });

    const secView = render(
      <ResourceDetailSheet
        open
        clusterId="c1"
        target={{ kind: 'secret', name: 'tls-multi-octet', namespace: 'default' }}
        canRevealSecret
        onOpenChange={() => {}}
      />,
    );

    await user.click(await screen.findByRole('button', { name: /(Reveal|k8sResources\.detail\.revealKey)\s+tls\.crt/i }));
    expect(await screen.findByText('multi.example.com')).toBeInTheDocument();
    expect(screen.getByText('CN=MultiOctetCA')).toBeInTheDocument();
    expect(screen.getByText(`DNS:${longSan}`)).toBeInTheDocument();
    secView.unmount();

    // VolumeSnapshotClass CRD installed, VolumeSnapshot CRD missing -> Snapshots tab must not be shadowed by installed=true
    vi.spyOn(k8sResourcesApi, 'getVolumeSnapshotStatus').mockResolvedValue({
      installed: true,
      volume_snapshot_version: '',
      volume_snapshot_class_version: 'v1',
    });
    const listVsSpy = vi.spyOn(k8sResourcesApi, 'listVolumeSnapshots').mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 });
    const listVscSpy = vi.spyOn(k8sResourcesApi, 'listVolumeSnapshotClasses').mockResolvedValue({
      items: [{ name: 'csi-snapclass', api_version: 'snapshot.storage.k8s.io/v1', driver: 'ebs.csi.aws.com', deletion_policy: 'Delete', is_default: true, labels: {}, created_at: '2026-12-01T00:00:00Z' }],
      total: 1,
      page: 1,
      page_size: 20,
    });

    render(
      <MemoryRouter initialEntries={['/volume-snapshots?cluster=c1&namespace=default']}>
        <Routes>
          <Route path="/volume-snapshots" element={<VolumeSnapshotListPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText(/VolumeSnapshot CRDs not installed|storageExt\.snapshot\.notInstalledTitle/i)).toBeInTheDocument();
    expect(listVsSpy).not.toHaveBeenCalled();

    await user.click(screen.getByRole('button', { name: 'VolumeSnapshotClass' }));
    await waitFor(() => expect(listVscSpy).toHaveBeenCalled());
    expect(await screen.findByText('csi-snapclass')).toBeInTheDocument();
  });
});
