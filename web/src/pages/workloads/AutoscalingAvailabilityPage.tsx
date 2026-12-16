import { useCallback, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { ExternalLink, FileCode2, Layers, Scale, ShieldCheck, Sparkles, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi, type HPADetail, type HPAItem, type PDBDetail, type PDBItem,
  type ReplicaSetDetail, type ReplicaSetItem, type WorkloadKind,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { buildResourceDiagnoseLaunch } from '@/lib/ai-diagnose';
import { formatDateTime } from '@/lib/format';
import { sortRequestKey, toSortParams, type TableSortState } from '@/lib/table-sort';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ClusterNamespaceSelector, NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { ResourceCreateWizardDialog } from '@/components/resource-actions/ResourceCreateWizardDialog';
import { WorkloadDetailSheet } from '@/components/resource-actions/WorkloadDetailSheet';
import { PodDetailSheet } from '@/components/resource-actions/PodDetailSheet';
import {
  AutoRefreshControl, BatchActionBar, ConfirmDeleteDialog, K8sAnnotationsSection, K8sDataTable,
  K8sLabelsSection, OverflowPillList, RowInspectDeleteActions, SearchInput, YamlDetailSheet,
  type AutoRefreshInterval, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';

type AutoKind = 'hpas' | 'pdbs' | 'replicasets';

function SummaryFields({ items, labels, annotations }: { items: Array<[string, ReactNode]>; labels?: Record<string, string>; annotations?: Record<string, string> }) {
  const { t } = useTranslation();
  return (
    <div className="space-y-4">
      <dl className="grid gap-3 rounded-lg border p-3.5 text-xs sm:grid-cols-2">
        {items.map(([k, v]) => (
          <div key={k} className="min-w-0">
            <dt className="text-muted-foreground">{k}</dt>
            <dd className="mt-1 break-all font-mono font-medium text-foreground">{v}</dd>
          </div>
        ))}
      </dl>
      <K8sLabelsSection title={t('namespaces.columns.labels')} map={labels} />
      <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={annotations} />
    </div>
  );
}

const TARGET_WORKLOAD_KIND: Record<string, WorkloadKind> = {
  Deployment: 'deployments',
  StatefulSet: 'statefulsets',
  DaemonSet: 'daemonsets',
};

const AUTO_KIND_LABELS: Record<AutoKind, string> = {
  hpas: 'HorizontalPodAutoscaler',
  pdbs: 'PodDisruptionBudget',
  replicasets: 'ReplicaSet',
};

function AutoscalingView({ kind }: { kind: AutoKind }) {
  const { t, i18n } = useTranslation();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'workloads.write');
  const canUseAI = can(identity, 'ai.use');
  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const [selectedKeys, setSelectedKeys] = useState<Set<string>>(() => new Set());
  const [batchBusy, setBatchBusy] = useState(false);

  const [inspectTarget, setInspectTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [applyOpen, setApplyOpen] = useState(false);
  const [wizardOpen, setWizardOpen] = useState(false);

  const [workloadJump, setWorkloadJump] = useState<{ kind: WorkloadKind; name: string; namespace: string } | null>(null);
  const [logPod, setLogPod] = useState<{ name: string; namespace: string } | null>(null);

  const fetchItems = useCallback(async () => {
    if (!selectedClusterId || !selectedNamespace) {
      return { items: [] as Array<HPAItem | PDBItem | ReplicaSetItem>, total: 0, page: 1, page_size: pageSize };
    }
    const params = { page, page_size: pageSize, search: debouncedSearch.trim() || undefined, ...toSortParams(sort) };
    if (kind === 'hpas') return k8sResourcesApi.listHPAs(selectedClusterId, selectedNamespace, params);
    if (kind === 'pdbs') return k8sResourcesApi.listPDBs(selectedClusterId, selectedNamespace, params);
    return k8sResourcesApi.listReplicaSets(selectedClusterId, selectedNamespace, params);
  }, [selectedClusterId, selectedNamespace, kind, page, pageSize, debouncedSearch, sort]);

  const { data, loading, error, refetch } = useFetchData(fetchItems, {
    requestKey: `${kind}:${selectedClusterId}:${selectedNamespace}:${page}:${pageSize}:${debouncedSearch}:${sortRequestKey(sort)}`,
  });

  const items = data?.items ?? [];
  const total = data?.total ?? 0;

  const deleteOne = async (ns: string, name: string) => {
    if (kind === 'hpas') return k8sResourcesApi.deleteHPA(selectedClusterId, ns, name);
    if (kind === 'pdbs') return k8sResourcesApi.deletePDB(selectedClusterId, ns, name);
    return k8sResourcesApi.deleteReplicaSet(selectedClusterId, ns, name);
  };

  const handleBatchDelete = async () => {
    if (!selectedClusterId || selectedKeys.size === 0) return;
    setBatchBusy(true);
    try {
      const targets = Array.from(selectedKeys).map((k) => {
        const idx = k.indexOf('/');
        return { namespace: k.slice(0, idx), name: k.slice(idx + 1) };
      });
      const res = await Promise.allSettled(targets.map((x) => deleteOne(x.namespace, x.name)));
      const failed = res.filter((r) => r.status === 'rejected').length;
      const ok = res.length - failed;
      if (ok > 0) toast.success(t('k8sResources.toast.batchDeleted', { defaultValue: 'Deleted {{count}} resource(s)', count: ok }));
      if (failed > 0) toast.error(t('k8sResources.toast.batchPartialFailed', { defaultValue: '{{count}} resource(s) failed', count: failed }));
      setSelectedKeys(new Set());
      await refetch();
    } finally {
      setBatchBusy(false);
    }
  };

  const diagnoseResource = (name: string, namespace: string) => {
    if (!selectedClusterId) return;
    launchAiPrompt(buildResourceDiagnoseLaunch({
      clusterId: selectedClusterId,
      namespace,
      kind,
      kindLabel: AUTO_KIND_LABELS[kind],
      name,
      lang: i18n.language,
    }));
  };

  const hpaColumns: K8sColumn<HPAItem>[] = [
    {
      header: t('workloads.columns.name'), headClassName: 'w-[17%]',
      sortKey: 'name', sortValue: (x) => x.name,
      render: (x) => <TruncatedText text={x.name} mono onClick={() => setInspectTarget({ name: x.name, namespace: x.namespace })} className="font-medium hover:text-primary hover:underline" />,
    },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[11%]', sortKey: 'namespace', sortValue: (x) => x.namespace, render: (x) => <TruncatedBadge variant="secondary" text={x.namespace} className="font-mono text-[11px] font-normal" /> },
    {
      header: t('autoscaling.columns.target', { defaultValue: 'Scale Target' }), headClassName: 'w-[17%]', cellClassName: 'overflow-hidden',
      render: (x) => {
        const label = `${x.target_kind}/${x.target_name}`;
        const wk = TARGET_WORKLOAD_KIND[x.target_kind];
        return wk ? (
          <button
            type="button"
            title={label}
            onClick={() => setWorkloadJump({ kind: wk, name: x.target_name, namespace: x.namespace })}
            className="inline-flex max-w-full min-w-0 items-center gap-1 font-mono text-xs text-primary hover:underline"
          >
            <span className="truncate">{label}</span>
            <ExternalLink className="h-3 w-3 shrink-0" />
          </button>
        ) : (
          <TruncatedText text={label} mono className="text-xs" />
        );
      },
    },
    {
      header: t('autoscaling.columns.replicas', { defaultValue: 'Current / Desired' }), headClassName: 'w-[11%]', cellClassName: 'font-mono text-xs',
      sortKey: 'current_replicas', sortValue: (x) => x.current_replicas,
      render: (x) => `${x.current_replicas} / ${x.desired_replicas}`,
    },
    {
      header: t('autoscaling.columns.minMax', { defaultValue: 'Min - Max' }), headClassName: 'w-[10%]', cellClassName: 'font-mono text-xs',
      render: (x) => `${x.min_replicas} - ${x.max_replicas}`,
    },
    {
      header: t('autoscaling.columns.metrics', { defaultValue: 'Metrics' }), headClassName: 'w-[14%]', cellClassName: 'overflow-hidden',
      render: (x) => <OverflowPillList items={x.metrics_summary} max={2} renderItem={(m) => <TruncatedBadge key={m} text={m} className="font-mono text-[10px] font-normal" />} />,
    },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[10%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', sortKey: 'created_at', sortValue: (x) => x.created_at, render: (x) => formatDateTime(x.created_at) },
    {
      header: t('workloads.columns.actions'), headClassName: 'w-[10%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (x) => (
        <RowInspectDeleteActions
          inspectLabel={t('crds.actions.inspectYaml')}
          deleteLabel={t('k8sResources.actions.delete', { name: x.name })}
          canWrite={canWrite}
          onDiagnose={canUseAI && selectedClusterId ? () => diagnoseResource(x.name, x.namespace) : undefined}
          onInspect={() => setInspectTarget({ name: x.name, namespace: x.namespace })}
          onDelete={() => setDeleteTarget({ name: x.name, namespace: x.namespace })}
        />
      ),
    },
  ];

  const pdbColumns: K8sColumn<PDBItem>[] = [
    {
      header: t('workloads.columns.name'), headClassName: 'w-[17%]',
      sortKey: 'name', sortValue: (x) => x.name,
      render: (x) => <TruncatedText text={x.name} mono onClick={() => setInspectTarget({ name: x.name, namespace: x.namespace })} className="font-medium hover:text-primary hover:underline" />,
    },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[11%]', sortKey: 'namespace', sortValue: (x) => x.namespace, render: (x) => <TruncatedBadge variant="secondary" text={x.namespace} className="font-mono text-[11px] font-normal" /> },
    {
      header: t('autoscaling.columns.healthy', { defaultValue: 'Healthy / Desired' }), headClassName: 'w-[14%]', cellClassName: 'font-mono text-xs',
      sortKey: 'current_healthy', sortValue: (x) => x.current_healthy,
      render: (x) => `${x.current_healthy} / ${x.desired_healthy} (exp ${x.expected_pods})`,
    },
    {
      header: t('autoscaling.columns.disruptionsAllowed', { defaultValue: 'Allowed Disruptions' }), headClassName: 'w-[13%]',
      sortKey: 'disruptions_allowed', sortValue: (x) => x.disruptions_allowed,
      render: (x) => (
        <Badge variant={x.disruptions_allowed === 0 ? 'destructive' : 'secondary'} className="font-mono text-xs">
          {x.disruptions_allowed}
        </Badge>
      ),
    },
    {
      header: t('autoscaling.columns.budget', { defaultValue: 'MinAvail / MaxUnavail' }), headClassName: 'w-[13%]', cellClassName: 'font-mono text-xs',
      render: (x) => `${x.min_available || '—'} / ${x.max_unavailable || '—'}`,
    },
    { header: t('workloads.detail.selector'), headClassName: 'w-[12%]', cellClassName: 'truncate font-mono text-xs text-muted-foreground', render: (x) => x.selector || '—' },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[10%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', sortKey: 'created_at', sortValue: (x) => x.created_at, render: (x) => formatDateTime(x.created_at) },
    {
      header: t('workloads.columns.actions'), headClassName: 'w-[10%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (x) => (
        <RowInspectDeleteActions
          inspectLabel={t('crds.actions.inspectYaml')}
          deleteLabel={t('k8sResources.actions.delete', { name: x.name })}
          canWrite={canWrite}
          onDiagnose={canUseAI && selectedClusterId ? () => diagnoseResource(x.name, x.namespace) : undefined}
          onInspect={() => setInspectTarget({ name: x.name, namespace: x.namespace })}
          onDelete={() => setDeleteTarget({ name: x.name, namespace: x.namespace })}
        />
      ),
    },
  ];

  const rsColumns: K8sColumn<ReplicaSetItem>[] = [
    {
      header: t('workloads.columns.name'), headClassName: 'w-[17%]',
      sortKey: 'name', sortValue: (x) => x.name,
      render: (x) => <TruncatedText text={x.name} mono onClick={() => setInspectTarget({ name: x.name, namespace: x.namespace })} className="font-medium hover:text-primary hover:underline" />,
    },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[11%]', sortKey: 'namespace', sortValue: (x) => x.namespace, render: (x) => <TruncatedBadge variant="secondary" text={x.namespace} className="font-mono text-[11px] font-normal" /> },
    {
      header: t('workloads.columns.replicas'), headClassName: 'w-[12%]', cellClassName: 'font-mono text-xs',
      sortKey: 'ready_replicas', sortValue: (x) => x.ready_replicas,
      render: (x) => `${x.ready_replicas} / ${x.desired_replicas} (avail ${x.available_replicas})`,
    },
    {
      header: t('pods.detail.owner'), headClassName: 'w-[15%]', cellClassName: 'overflow-hidden',
      render: (x) => {
        if (!x.owner_kind || !x.owner_name) return <span className="text-xs text-muted-foreground">—</span>;
        const label = `${x.owner_kind}/${x.owner_name}`;
        const wk = TARGET_WORKLOAD_KIND[x.owner_kind];
        return wk ? (
          <button
            type="button"
            title={label}
            onClick={() => setWorkloadJump({ kind: wk, name: x.owner_name!, namespace: x.namespace })}
            className="inline-flex max-w-full min-w-0 items-center gap-1 font-mono text-xs text-primary hover:underline"
          >
            <span className="truncate">{label}</span>
            <ExternalLink className="h-3 w-3 shrink-0" />
          </button>
        ) : (
          <TruncatedText text={label} mono className="text-xs" />
        );
      },
    },
    { header: t('autoscaling.columns.revision', { defaultValue: 'Revision' }), headClassName: 'w-[8%]', cellClassName: 'font-mono text-xs', render: (x) => x.revision ? `#${x.revision}` : '—' },
    {
      header: t('workloads.columns.images'), headClassName: 'w-[17%]',
      render: (x) => <OverflowPillList items={x.images} max={2} layout="col" renderItem={(img) => <TruncatedBadge key={img} text={img} className="font-mono text-[10px]" />} />,
    },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[10%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', sortKey: 'created_at', sortValue: (x) => x.created_at, render: (x) => formatDateTime(x.created_at) },
    {
      header: t('workloads.columns.actions'), headClassName: 'w-[10%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (x) => (
        <RowInspectDeleteActions
          inspectLabel={t('crds.actions.inspectYaml')}
          deleteLabel={t('k8sResources.actions.delete', { name: x.name })}
          canWrite={canWrite}
          onDiagnose={canUseAI && selectedClusterId ? () => diagnoseResource(x.name, x.namespace) : undefined}
          onInspect={() => setInspectTarget({ name: x.name, namespace: x.namespace })}
          onDelete={() => setDeleteTarget({ name: x.name, namespace: x.namespace })}
        />
      ),
    },
  ];

  const meta = {
    hpas: {
      title: t('autoscaling.pages.hpas.title', { defaultValue: 'HorizontalPodAutoscalers (HPA)' }),
      subtitle: t('autoscaling.pages.hpas.subtitle', { defaultValue: 'Manage autoscaling targets, min/max replicas, and CPU/memory/custom metric thresholds.' }),
      search: t('autoscaling.pages.hpas.search', { defaultValue: 'Search HPA name or target...' }),
      icon: Scale,
      wizardKind: 'HorizontalPodAutoscaler' as const,
    },
    pdbs: {
      title: t('autoscaling.pages.pdbs.title', { defaultValue: 'PodDisruptionBudgets (PDB)' }),
      subtitle: t('autoscaling.pages.pdbs.subtitle', { defaultValue: 'Inspect voluntary eviction disruption budgets, healthy replica counts, and selectors.' }),
      search: t('autoscaling.pages.pdbs.search', { defaultValue: 'Search PDB name or selector...' }),
      icon: ShieldCheck,
      wizardKind: 'PodDisruptionBudget' as const,
    },
    replicasets: {
      title: t('autoscaling.pages.replicasets.title', { defaultValue: 'ReplicaSets' }),
      subtitle: t('autoscaling.pages.replicasets.subtitle', { defaultValue: 'Inspect ReplicaSet revisions, Deployment ownership, replica readiness, and Pod template images.' }),
      search: t('autoscaling.pages.replicasets.search', { defaultValue: 'Search ReplicaSet name or owner...' }),
      icon: Layers,
      wizardKind: undefined,
    },
  }[kind];

  const Icon = meta.icon;

  return (
    <div className="ui-page-stack">
      <PageHeader title={meta.title} description={meta.subtitle}>
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void refetch()} />
            <ClusterNamespaceSelector
              clusters={clusters} namespaces={namespaces} selectedClusterId={selectedClusterId}
              selectedNamespace={selectedNamespace} namespacesLoading={namespacesLoading}
              onClusterChange={(id) => { setClusterId(id); setPage(1); setSelectedKeys(new Set()); }}
              onNamespaceChange={(ns) => { setNamespace(ns); setPage(1); setSelectedKeys(new Set()); }}
              onRefresh={() => void refetch()} refreshing={loading}
            />
            {canWrite && selectedClusterId && (
              <>
                <Button size="sm" variant="outline" onClick={() => setApplyOpen(true)}>
                  <FileCode2 className="mr-1.5 h-4 w-4" />{t('k8sResources.applyYaml.button')}
                </Button>
                {meta.wizardKind && (
                  <Button size="sm" onClick={() => setWizardOpen(true)}>
                    <Sparkles className="mr-1.5 h-4 w-4" />{t('k8sResources.wizard.button')}
                  </Button>
                )}
              </>
            )}
          </div>
        )}
      </PageHeader>

      <ErrorNotice error={error} retry={() => void refetch()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <Card className="overflow-hidden">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b border-border/80 bg-card px-4 py-3.5">
            <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); setSelectedKeys(new Set()); }} placeholder={meta.search} />
          </div>

          {canWrite && selectedKeys.size > 0 && (
            <div className="border-b px-4 py-2">
              <BatchActionBar selectedCount={selectedKeys.size} onClear={() => setSelectedKeys(new Set())}>
                <Button type="button" size="sm" variant="destructive" className="h-7 text-xs" disabled={batchBusy} onClick={() => void handleBatchDelete()}>
                  <Trash2 className="mr-1 h-3.5 w-3.5" />{t('k8sResources.deleteDialog.confirm')}
                </Button>
              </BatchActionBar>
            </div>
          )}

          {kind === 'hpas' && (
            <K8sDataTable
              columns={hpaColumns}
              items={items as HPAItem[]}
              rowKey={(x) => `${x.namespace}/${x.name}`}
              loading={loading}
              minWidth="min-w-[1060px] table-fixed"
              dimOnLoading
              sort={sort}
              onSortChange={(next) => { setSort(next); setPage(1); }}
              selectable={canWrite}
              selectedKeys={selectedKeys}
              onSelectionChange={setSelectedKeys}
              emptyIcon={<Icon className="h-6 w-6 text-muted-foreground" />}
              emptyTitle={t('k8sResources.emptyTitle')}
              emptyDescription={t('k8sResources.emptyDescription')}
            />
          )}
          {kind === 'pdbs' && (
            <K8sDataTable
              columns={pdbColumns}
              items={items as PDBItem[]}
              rowKey={(x) => `${x.namespace}/${x.name}`}
              loading={loading}
              minWidth="min-w-[1060px] table-fixed"
              dimOnLoading
              sort={sort}
              onSortChange={(next) => { setSort(next); setPage(1); }}
              selectable={canWrite}
              selectedKeys={selectedKeys}
              onSelectionChange={setSelectedKeys}
              emptyIcon={<Icon className="h-6 w-6 text-muted-foreground" />}
              emptyTitle={t('k8sResources.emptyTitle')}
              emptyDescription={t('k8sResources.emptyDescription')}
            />
          )}
          {kind === 'replicasets' && (
            <K8sDataTable
              columns={rsColumns}
              items={items as ReplicaSetItem[]}
              rowKey={(x) => `${x.namespace}/${x.name}`}
              loading={loading}
              minWidth="min-w-[1080px] table-fixed"
              dimOnLoading
              sort={sort}
              onSortChange={(next) => { setSort(next); setPage(1); }}
              selectable={canWrite}
              selectedKeys={selectedKeys}
              onSelectionChange={setSelectedKeys}
              emptyIcon={<Icon className="h-6 w-6 text-muted-foreground" />}
              emptyTitle={t('k8sResources.emptyTitle')}
              emptyDescription={t('k8sResources.emptyDescription')}
            />
          )}

          {total > 0 && (
            <ServerPaginationBar
              page={page}
              pageSize={pageSize}
              total={total}
              onPageChange={(p) => { setPage(p); setSelectedKeys(new Set()); }}
              onPageSizeChange={(n) => { setPageSize(n); setPage(1); setSelectedKeys(new Set()); }}
              className="bg-background px-5"
            />
          )}
        </Card>
      )}

      {kind === 'hpas' && (
        <YamlDetailSheet<HPADetail>
          open={Boolean(inspectTarget)}
          loadKey={inspectTarget ? `hpa:${selectedClusterId}:${inspectTarget.namespace}:${inspectTarget.name}` : ''}
          title={inspectTarget ? `HPA · ${inspectTarget.name}` : ''}
          description={inspectTarget?.namespace}
          resourceLabel={inspectTarget ? `HorizontalPodAutoscaler/${inspectTarget.name}` : undefined}
          canWrite={canWrite}
          onDiagnose={canUseAI && selectedClusterId && inspectTarget ? () => diagnoseResource(inspectTarget.name, inspectTarget.namespace) : undefined}
          load={() => k8sResourcesApi.getHPA(selectedClusterId, inspectTarget!.namespace, inspectTarget!.name)}
          save={(yaml) => k8sResourcesApi.applyHPAYAML(selectedClusterId, inspectTarget!.namespace, inspectTarget!.name, yaml)}
          onDryRun={async (yaml) => { await k8sResourcesApi.applyHPAYAML(selectedClusterId, inspectTarget!.namespace, inspectTarget!.name, yaml, true); }}
          successMessage={t('workloads.detail.yamlApplied', { name: inspectTarget?.name ?? '' })}
          onOpenChange={(o) => { if (!o) setInspectTarget(null); }}
          onSaved={() => void refetch()}
          renderSummary={(d) => (
            <SummaryFields
              labels={d.labels}
              annotations={d.annotations}
              items={[
                ['Scale Target', `${d.target_kind}/${d.target_name}`],
                ['Current / Desired', `${d.current_replicas} / ${d.desired_replicas}`],
                ['Min / Max', `${d.min_replicas} - ${d.max_replicas}`],
                ['Metrics', d.metrics_summary.join(', ') || '—'],
                ['Created', formatDateTime(d.created_at)],
              ]}
            />
          )}
        />
      )}

      {kind === 'pdbs' && (
        <YamlDetailSheet<PDBDetail>
          open={Boolean(inspectTarget)}
          loadKey={inspectTarget ? `pdb:${selectedClusterId}:${inspectTarget.namespace}:${inspectTarget.name}` : ''}
          title={inspectTarget ? `PDB · ${inspectTarget.name}` : ''}
          description={inspectTarget?.namespace}
          resourceLabel={inspectTarget ? `PodDisruptionBudget/${inspectTarget.name}` : undefined}
          canWrite={canWrite}
          onDiagnose={canUseAI && selectedClusterId && inspectTarget ? () => diagnoseResource(inspectTarget.name, inspectTarget.namespace) : undefined}
          load={() => k8sResourcesApi.getPDB(selectedClusterId, inspectTarget!.namespace, inspectTarget!.name)}
          save={(yaml) => k8sResourcesApi.applyPDBYAML(selectedClusterId, inspectTarget!.namespace, inspectTarget!.name, yaml)}
          onDryRun={async (yaml) => { await k8sResourcesApi.applyPDBYAML(selectedClusterId, inspectTarget!.namespace, inspectTarget!.name, yaml, true); }}
          successMessage={t('workloads.detail.yamlApplied', { name: inspectTarget?.name ?? '' })}
          onOpenChange={(o) => { if (!o) setInspectTarget(null); }}
          onSaved={() => void refetch()}
          renderSummary={(d) => (
            <SummaryFields
              labels={d.labels}
              annotations={d.annotations}
              items={[
                ['Healthy / Desired', `${d.current_healthy} / ${d.desired_healthy}`],
                ['Disruptions Allowed', String(d.disruptions_allowed)],
                ['Expected Pods', String(d.expected_pods)],
                ['MinAvailable / MaxUnavailable', `${d.min_available || '—'} / ${d.max_unavailable || '—'}`],
                ['Selector', d.selector || '—'],
                ['Eviction Policy', d.unhealthy_pod_eviction_policy || '—'],
              ]}
            />
          )}
        />
      )}

      {kind === 'replicasets' && (
        <YamlDetailSheet<ReplicaSetDetail>
          open={Boolean(inspectTarget)}
          loadKey={inspectTarget ? `rs:${selectedClusterId}:${inspectTarget.namespace}:${inspectTarget.name}` : ''}
          title={inspectTarget ? `ReplicaSet · ${inspectTarget.name}` : ''}
          description={inspectTarget?.namespace}
          resourceLabel={inspectTarget ? `ReplicaSet/${inspectTarget.name}` : undefined}
          canWrite={canWrite}
          onDiagnose={canUseAI && selectedClusterId && inspectTarget ? () => diagnoseResource(inspectTarget.name, inspectTarget.namespace) : undefined}
          load={() => k8sResourcesApi.getReplicaSet(selectedClusterId, inspectTarget!.namespace, inspectTarget!.name)}
          save={(yaml) => k8sResourcesApi.applyReplicaSetYAML(selectedClusterId, inspectTarget!.namespace, inspectTarget!.name, yaml)}
          onDryRun={async (yaml) => { await k8sResourcesApi.applyReplicaSetYAML(selectedClusterId, inspectTarget!.namespace, inspectTarget!.name, yaml, true); }}
          successMessage={t('workloads.detail.yamlApplied', { name: inspectTarget?.name ?? '' })}
          onOpenChange={(o) => { if (!o) setInspectTarget(null); }}
          onSaved={() => void refetch()}
          renderSummary={(d) => (
            <SummaryFields
              labels={d.labels}
              annotations={d.annotations}
              items={[
                ['Replicas (Ready/Desired/Avail)', `${d.ready_replicas} / ${d.desired_replicas} / ${d.available_replicas}`],
                ['Owner', d.owner_kind && d.owner_name ? `${d.owner_kind}/${d.owner_name}` : '—'],
                ['Revision', d.revision || '—'],
                ['Selector', d.selector || '—'],
                ['Images', d.images.join(', ') || '—'],
                ['Created', formatDateTime(d.created_at)],
              ]}
            />
          )}
        />
      )}

      <ConfirmDeleteDialog
        open={Boolean(deleteTarget)}
        title={t('k8sResources.deleteDialog.title')}
        description={t('k8sResources.deleteDialog.description', { name: deleteTarget?.name ?? '' })}
        confirmLabel={t('k8sResources.deleteDialog.confirm')}
        busy={deleting}
        onClose={() => setDeleteTarget(null)}
        onConfirm={async () => {
          if (!deleteTarget || !selectedClusterId) return;
          setDeleting(true);
          try {
            await deleteOne(deleteTarget.namespace, deleteTarget.name);
            toast.success(t('k8sResources.toast.deleted', { name: deleteTarget.name }));
            setDeleteTarget(null);
            await refetch();
          } catch (err) {
            toast.error(err instanceof Error ? err.message : t('common.error'));
          } finally {
            setDeleting(false);
          }
        }}
      />

      <ApplyYamlDialog open={applyOpen} clusterId={selectedClusterId} defaultNamespace={selectedNamespace} onOpenChange={setApplyOpen} onApplied={() => void refetch()} />
      {meta.wizardKind && (
        <ResourceCreateWizardDialog
          open={wizardOpen}
          clusterId={selectedClusterId}
          defaultNamespace={selectedNamespace}
          namespaces={namespaces.map((n) => n.name)}
          initialKind={meta.wizardKind}
          onOpenChange={setWizardOpen}
          onCreated={() => void refetch()}
        />
      )}

      <WorkloadDetailSheet
        open={Boolean(workloadJump)}
        clusterId={selectedClusterId}
        namespace={workloadJump?.namespace ?? ''}
        kind={workloadJump?.kind ?? 'deployments'}
        workloadName={workloadJump?.name ?? ''}
        onOpenChange={(o) => { if (!o) setWorkloadJump(null); }}
        onOpenPodLogs={(podName) => {
          if (workloadJump) setLogPod({ name: podName, namespace: workloadJump.namespace });
        }}
        onUpdated={() => void refetch()}
      />
      <PodDetailSheet
        open={Boolean(logPod)}
        clusterId={selectedClusterId}
        namespace={logPod?.namespace ?? ''}
        podName={logPod?.name ?? ''}
        initialTab="logs"
        onOpenChange={(o) => { if (!o) setLogPod(null); }}
      />
    </div>
  );
}

export function HpaListPage() { return <AutoscalingView key="hpas" kind="hpas" />; }
export function PdbListPage() { return <AutoscalingView key="pdbs" kind="pdbs" />; }
export function ReplicaSetListPage() { return <AutoscalingView key="replicasets" kind="replicasets" />; }
export default HpaListPage;
