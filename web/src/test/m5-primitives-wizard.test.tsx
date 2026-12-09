import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, renderHook, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { Server } from 'lucide-react';
import { calcOversubscriptionPercent, calcUsagePercent } from '@/lib/format';
import { ClusterKpiGrid } from '@/components/clusters/cluster-ui';
import {
  AutoRefreshControl,
  BatchActionBar,
  EventsListPanel,
  K8sDataTable,
  type AutoRefreshInterval,
  type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { LineNumberedYamlEditor, YamlEditorWithDiff } from '@/components/resource-actions/YamlEditorWithDiff';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import {
  createDefaultExtraContainer,
  createDefaultFormState,
  formStateToManifest,
  formStateToYaml,
  validateWizardFormState,
  yamlToFormState,
  type DeploymentFormState,
  type HPAFormState,
  type PVCFormState,
  type StorageClassFormState,
} from '@/lib/k8s-resource-wizard';
import { k8sResourcesApi } from '@/api/modules/k8sResources';
import { clustersApi } from '@/api/modules/clusters';
import { namespacesApi } from '@/api/modules/namespaces';
import { tasksApi } from '@/api/modules/tasks';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';

describe('M5 format & ClusterKpiGrid', () => {
  it('supports unclamped oversubscription percent while keeping default clamp', () => {
    expect(calcUsagePercent(150, 100)).toBe(100);
    expect(calcUsagePercent(150, 100, { clamp: false })).toBe(150);
    expect(calcOversubscriptionPercent(2400, 1000)).toBe(240);
  });

  it('renders disabled_clusters and total capacity in ClusterKpiGrid', () => {
    render(
      <ClusterKpiGrid
        summary={{
          total_clusters: 4,
          ready_clusters: 2,
          abnormal_clusters: 1,
          disabled_clusters: 1,
          total_nodes: 10,
          ready_nodes: 9,
          total_pods: 120,
          cpu_capacity_milli: 32000,
          cpu_allocatable_milli: 30000,
          cpu_requested_milli: 15000,
          memory_capacity_bytes: 68719476736,
          memory_allocatable_bytes: 64424509440,
          memory_requested_bytes: 32212254720,
        }}
      />,
    );
    expect(screen.getByText(/(Disabled|disabledClusters):\s*1/i)).toBeInTheDocument();
    expect(screen.getByText(/32 Core/)).toBeInTheDocument();
    expect(screen.getByText(/64 GiB/)).toBeInTheDocument();
  });
});

describe('M5 K8sPrimitives: sorting, selection, AutoRefresh, BatchActionBar, EventsListPanel', () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it('supports column sorting and multi-row selection in K8sDataTable', async () => {
    const user = userEvent.setup();
    const onSelectionChange = vi.fn();
    type Row = { name: string; count: number };
    const cols: K8sColumn<Row>[] = [
      { header: 'Name', sortKey: 'name', render: (r) => r.name },
      { header: 'Count', sortKey: 'count', sortValue: (r) => r.count, render: (r) => String(r.count) },
    ];
    const items: Row[] = [
      { name: 'beta', count: 2 },
      { name: 'alpha', count: 10 },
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
        selectable
        selectedKeys={new Set(['beta'])}
        onSelectionChange={onSelectionChange}
        defaultSort={{ key: 'name', dir: 'asc' }}
      />,
    );

    const rows = screen.getAllByRole('row');
    expect(rows[1]).toHaveTextContent('alpha');
    expect(rows[2]).toHaveTextContent('beta');

    await user.click(screen.getByRole('button', { name: /Count/i }));
    const sortedByCount = screen.getAllByRole('row');
    expect(sortedByCount[1]).toHaveTextContent('beta');

    await user.click(screen.getByLabelText(/Select all rows|k8sResources\.table\.selectAll/i));
    expect(onSelectionChange).toHaveBeenCalledWith(new Set(['beta', 'alpha']));
  });

  it('triggers onRefresh at interval in AutoRefreshControl and renders BatchActionBar', () => {
    vi.useFakeTimers();
    const onRefresh = vi.fn();
    const onClear = vi.fn();

    function Harness() {
      const [val, setVal] = useState<AutoRefreshInterval>('5000');
      return (
        <>
          <AutoRefreshControl value={val} onChange={setVal} onRefresh={onRefresh} />
          <BatchActionBar selectedCount={2} onClear={onClear}>
            <button type="button">Batch Delete</button>
          </BatchActionBar>
        </>
      );
    }

    render(<Harness />);
    expect(screen.getByText(/2 selected|k8sResources\.batch\.selectedCount/i)).toBeInTheDocument();
    act(() => {
      vi.advanceTimersByTime(5000);
    });
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });

  it('renders first_seen, involved badge, and involved_kind filter in EventsListPanel', async () => {
    const user = userEvent.setup();
    render(
      <EventsListPanel
        loading={false}
        events={[
          {
            name: 'ev-1',
            namespace: 'default',
            type: 'Warning',
            reason: 'FailedScheduling',
            message: 'Pod unschedulable',
            count: 3,
            source: 'default-scheduler',
            involved_kind: 'Pod',
            involved_name: 'web-1',
            first_seen: '2026-12-01T08:00:00Z',
            last_seen: '2026-12-01T08:05:00Z',
          },
          {
            name: 'ev-2',
            namespace: 'default',
            type: 'Normal',
            reason: 'ScalingReplicaSet',
            message: 'Scaled up replica set',
            count: 1,
            source: 'deployment-controller',
            involved_kind: 'Deployment',
            involved_name: 'web',
            first_seen: '2026-12-01T07:59:00Z',
            last_seen: '2026-12-01T08:01:00Z',
          },
        ]}
      />,
    );

    expect(screen.getByText('Pod/web-1')).toBeInTheDocument();
    expect(screen.getByText('Deployment/web')).toBeInTheDocument();
    expect(screen.getAllByText(/First:|pods\.eventColumns\.firstSeen/i).length).toBe(2);

    await user.click(screen.getByRole('combobox', { name: /Filter by resource kind|pods\.events\.filterInvolvedKind/i }));
    await user.click(await screen.findByRole('option', { name: 'Pod' }));
    expect(screen.getByText('Pod unschedulable')).toBeInTheDocument();
    expect(screen.queryByText('Scaled up replica set')).not.toBeInTheDocument();
  });
});

describe('M5 YamlEditorWithDiff & ApplyYamlDialog', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it('passes ariaLabel to LineNumberedYamlEditor and runs inline Dry-Run validation', async () => {
    const user = userEvent.setup();
    render(<LineNumberedYamlEditor value="kind: Pod" onChange={() => {}} ariaLabel="Custom Aria YAML" />);
    expect(screen.getByLabelText('Custom Aria YAML')).toBeInTheDocument();

    const onDryRun = vi.fn().mockResolvedValue('Dry-run validated OK');
    render(
      <YamlEditorWithDiff
        yaml={'kind: ConfigMap\nmetadata:\n  name: cm1\n'}
        canEdit
        onSave={async () => {}}
        onDryRun={onDryRun}
      />,
    );

    await user.click(screen.getByRole('button', { name: /Edit YAML/i }));
    await user.click(screen.getByRole('button', { name: /Dry-Run Validate/i }));
    expect(await screen.findByText('Dry-run validated OK')).toBeInTheDocument();
  });

  it('supports templates, file upload, dry-run badges with action/api_version, and async submit in ApplyYamlDialog', async () => {
    const user = userEvent.setup();
    vi.spyOn(k8sResourcesApi, 'applyClusterYAML').mockResolvedValue({
      dry_run: true,
      items: [
        { api_version: 'autoscaling/v2', kind: 'HorizontalPodAutoscaler', namespace: 'default', name: 'demo-hpa', action: 'created' },
      ],
    });
    const submitTaskSpy = vi.spyOn(tasksApi, 'submitApplyYAML').mockResolvedValue({
      id: 'task-1',
      task_id: 'task-1',
      type: 'apply_yaml',
      status: 'pending',
      target: 'cluster-1',
      progress: 0,
      created_at: '2026-12-01T00:00:00Z',
      updated_at: '2026-12-01T00:00:00Z',
    });

    render(
      <MemoryRouter>
        <ApplyYamlDialog open clusterId="cluster-1" defaultNamespace="default" onOpenChange={() => {}} />
      </MemoryRouter>,
    );

    await user.click(screen.getByRole('button', { name: '+HPA' }));
    await user.click(screen.getByRole('button', { name: /Dry-Run Validate/i }));
    expect(await screen.findByText(/autoscaling\/v2.*HorizontalPodAutoscaler.*demo-hpa.*created/)).toBeInTheDocument();

    const fileInput = screen.getByLabelText(/Upload YAML File|k8sResources\.applyYaml\.uploadFile/i) as HTMLInputElement;
    const yamlFile = new File(['apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: uploaded-cm\n'], 'cm.yaml', { type: 'text/yaml' });
    Object.defineProperty(yamlFile, 'text', { value: () => Promise.resolve('apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: uploaded-cm\n') });
    await user.upload(fileInput, yamlFile);
    await waitFor(() => {
      expect((screen.getByRole('textbox', { name: /Create \/ Apply Resources via YAML/i }) as HTMLTextAreaElement).value).toContain('uploaded-cm');
    });

    await user.click(screen.getByRole('checkbox', { name: /Run asynchronously|k8sResources\.applyYaml\.runAsyncLabel/i }));
    await user.click(screen.getByRole('button', { name: /^Apply YAML$/i }));
    await waitFor(() => {
      expect(submitTaskSpy).toHaveBeenCalledWith(expect.objectContaining({ cluster_id: 'cluster-1', default_namespace: 'default', dry_run: false }));
    });
  });
});

describe('M5 Wizard extensions & lossless merge', () => {
  it('preserves unmodeled YAML fields on lossless form-to-YAML merge and supports multi-container/initContainers/probes', () => {
    const customYaml = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: web-api
  namespace: prod
  annotations:
    custom.io/owner: team-a
spec:
  replicas: 2
  minReadySeconds: 15
  selector:
    matchLabels:
      app: web-api
  template:
    metadata:
      labels:
        app: web-api
    spec:
      terminationGracePeriodSeconds: 60
      nodeSelector:
        disktype: ssd
      containers:
        - name: app
          image: nginx:1.27
          workingDir: /srv/app
          startupProbe:
            exec:
              command:
                - cat
                - /tmp/ready
            initialDelaySeconds: 5
            periodSeconds: 5
        - name: sidecar
          image: busybox:1.36
      initContainers:
        - name: init-db
          image: alpine:3.20
`;
    const parsed = yamlToFormState(customYaml, 'default');
    expect(parsed.ok).toBe(true);
    if (!parsed.ok || parsed.state.kind !== 'Deployment') return;

    expect(parsed.state.additionalContainers).toHaveLength(1);
    expect(parsed.state.initContainers).toHaveLength(1);
    expect(parsed.state.startupProbe?.enabled).toBe(true);
    expect(parsed.state.startupProbe?.type).toBe('exec');
    expect(parsed.state.nodeSelector).toEqual([{ key: 'disktype', value: 'ssd' }]);

    const updatedState: DeploymentFormState = {
      ...parsed.state,
      replicas: '5',
      additionalContainers: [...(parsed.state.additionalContainers ?? []), createDefaultExtraContainer('metrics')],
    };
    const mergedManifest = formStateToManifest(updatedState, parsed.rawManifest);
    const mergedSpec = mergedManifest.spec as Record<string, unknown>;
    const tplSpec = (mergedSpec.template as Record<string, unknown>).spec as Record<string, unknown>;
    expect(mergedSpec.replicas).toBe(5);
    expect(mergedSpec.minReadySeconds).toBe(15);
    expect(tplSpec.terminationGracePeriodSeconds).toBe(60);
    expect((mergedManifest.metadata as Record<string, unknown>).annotations).toEqual({ 'custom.io/owner': 'team-a' });
    expect((tplSpec.containers as Array<Record<string, unknown>>)[0].workingDir).toBe('/srv/app');
    expect(tplSpec.containers as Array<Record<string, unknown>>).toHaveLength(3);
  });

  it('round-trips new wizard kinds (PVC, StorageClass, HPA) and validates invalid inputs', () => {
    const pvc = createDefaultFormState('PersistentVolumeClaim', 'data') as PVCFormState;
    pvc.storage = '50Gi';
    const pvcParsed = yamlToFormState(formStateToYaml(pvc));
    expect(pvcParsed.ok && pvcParsed.state.kind === 'PersistentVolumeClaim' && pvcParsed.state.storage).toBe('50Gi');

    const sc = createDefaultFormState('StorageClass') as StorageClassFormState;
    sc.isDefault = true;
    const scYaml = formStateToYaml(sc);
    expect(scYaml).not.toContain('namespace:');
    const scParsed = yamlToFormState(scYaml);
    expect(scParsed.ok && scParsed.state.kind === 'StorageClass' && scParsed.state.isDefault).toBe(true);

    const hpa = createDefaultFormState('HorizontalPodAutoscaler', 'prod') as HPAFormState;
    hpa.minReplicas = '5';
    hpa.maxReplicas = '2';
    expect(validateWizardFormState(hpa).some((i) => i.field === 'maxReplicas')).toBe(true);
  });
});

describe('M5 API split & useClusterNamespaceContext options', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it('exposes all extended APIs on k8sResourcesApi, clustersApi, and namespacesApi', () => {
    expect(typeof k8sResourcesApi.listHPAs).toBe('function');
    expect(typeof k8sResourcesApi.listPVs).toBe('function');
    expect(typeof k8sResourcesApi.listHelmReleases).toBe('function');
    expect(typeof k8sResourcesApi.listServiceAccounts).toBe('function');
    expect(typeof k8sResourcesApi.getCRD).toBe('function');
    expect(typeof k8sResourcesApi.probePodPortForwardHTTP).toBe('function');
    expect(typeof clustersApi.listNodeEvents).toBe('function');
    expect(typeof clustersApi.getDiagnostics).toBe('function');
    expect(typeof clustersApi.previewNodeDrain).toBe('function');
    expect(typeof clustersApi.resetNodeSSHHostKey).toBe('function');
    expect(typeof namespacesApi.getSummary).toBe('function');
    expect(typeof namespacesApi.updatePSA).toBe('function');
  });

  it('skips loading namespaces when loadNamespaces is false and exposes clustersError on failure', async () => {
    vi.spyOn(clustersApi, 'list').mockRejectedValue(new Error('network down'));
    const nsSpy = vi.spyOn(namespacesApi, 'list');

    const { result } = renderHook(() => useClusterNamespaceContext({ loadNamespaces: false }), {
      wrapper: ({ children }) => <MemoryRouter>{children}</MemoryRouter>,
    });

    await waitFor(() => {
      expect(result.current.clustersLoaded).toBe(true);
    });
    expect(result.current.clustersError).toBe('network down');
    expect(nsSpy).not.toHaveBeenCalled();
  });
});
