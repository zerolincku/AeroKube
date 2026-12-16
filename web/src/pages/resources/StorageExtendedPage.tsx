import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { Camera, Cpu, FileCode2, HardDrive, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type CSIDriverDetail, type CSIDriverItem,
  type PVDetail, type PVItem,
  type VolumeSnapshotClassDetail, type VolumeSnapshotClassItem,
  type VolumeSnapshotDetail, type VolumeSnapshotItem, type VolumeSnapshotStatus,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { ROUTE_PATHS } from '@/config/paths';
import { useStore } from '@/store/useStore';
import { buildResourceDiagnoseLaunch } from '@/lib/ai-diagnose';
import { formatDateTime } from '@/lib/format';
import { sortRequestKey, toSortParams, type TableSortState } from '@/lib/table-sort';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { ClusterNamespaceSelector, NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';
import {
  AutoRefreshControl, BatchActionBar, ClusterOnlySelector, ConfirmDeleteDialog,
  K8sAnnotationsSection, K8sDataTable, K8sLabelsSection, RowInspectDeleteActions, SearchInput,
  SelectFilter, YamlDetailSheet, type AutoRefreshInterval, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { EmptyState } from '@/components/ui/empty-state';
import { StatusBadge } from '@/components/ui/status-badge';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

type SnapshotTab = 'volumesnapshots' | 'volumesnapshotclasses';

// ---- PV List Page ----

const PV_STATUSES = ['Available', 'Bound', 'Released', 'Failed'] as const;

export function PVListPage() {
  const { t, i18n } = useTranslation();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'clusters.write');
  const canUseAI = can(identity, 'ai.use');
  const { clusters, clustersLoaded, selectedClusterId, setClusterId } = useClusterNamespaceContext({ loadNamespaces: false });

  const urlSearch = searchParams.get('search') ?? '';
  const [prevUrlSearch, setPrevUrlSearch] = useState(urlSearch);
  const [search, setSearch] = useState(urlSearch);
  const debouncedSearch = useDebouncedValue(search, 250);
  const [statusFilter, setStatusFilter] = useState('all');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const selectionScopeKey = `${selectedClusterId}:${debouncedSearch}:${statusFilter}:${page}`;
  const [selectionState, setSelectionState] = useState<{ scopeKey: string; keys: Set<string> }>({
    scopeKey: selectionScopeKey,
    keys: new Set(),
  });
  const selectedKeys = selectionState.scopeKey === selectionScopeKey ? selectionState.keys : new Set<string>();
  const setSelectedKeys = useCallback(
    (next: Set<string>) => setSelectionState({ scopeKey: selectionScopeKey, keys: next }),
    [selectionScopeKey],
  );
  const [batchDeleteOpen, setBatchDeleteOpen] = useState(false);
  const [batchDeleting, setBatchDeleting] = useState(false);

  const [inspectName, setInspectName] = useState<string | null>(null);
  const [deleteName, setDeleteName] = useState<string | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [applyOpen, setApplyOpen] = useState(false);

  if (urlSearch !== prevUrlSearch) {
    setPrevUrlSearch(urlSearch);
    setSearch(urlSearch);
    setPage(1);
  }

  const fetcher = useCallback(async () => {
    if (!selectedClusterId) return { items: [] as PVItem[], total: 0 };
    return k8sResourcesApi.listPVs(selectedClusterId, {
      page,
      page_size: pageSize,
      search: debouncedSearch.trim() || undefined,
      status: statusFilter === 'all' ? undefined : statusFilter,
      ...toSortParams(sort),
    });
  }, [selectedClusterId, page, pageSize, debouncedSearch, statusFilter, sort]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `pvs:${selectedClusterId}:${page}:${pageSize}:${debouncedSearch}:${statusFilter}:${sortRequestKey(sort)}`,
  });

  const handleBatchDelete = async () => {
    if (!selectedClusterId || selectedKeys.size === 0) return;
    setBatchDeleting(true);
    let ok = 0;
    let failed = 0;
    for (const name of Array.from(selectedKeys)) {
      try {
        await k8sResourcesApi.deletePV(selectedClusterId, name);
        ok++;
      } catch {
        failed++;
      }
    }
    setBatchDeleting(false);
    setBatchDeleteOpen(false);
    setSelectedKeys(new Set());
    if (ok > 0) toast.success(t('k8sResources.batch.deletedCount', { defaultValue: 'Deleted {{count}} resource(s)', count: ok }));
    if (failed > 0) toast.error(t('k8sResources.batch.failedCount', { defaultValue: '{{count}} deletion(s) failed', count: failed }));
    void refetch();
  };

  const jumpClaimRef = (claimRef?: string) => {
    if (!claimRef) return;
    const slash = claimRef.indexOf('/');
    if (slash > 0) {
      const ns = claimRef.slice(0, slash);
      const name = claimRef.slice(slash + 1);
      navigate(`${ROUTE_PATHS.PVCS}?cluster=${encodeURIComponent(selectedClusterId)}&namespace=${encodeURIComponent(ns)}&search=${encodeURIComponent(name)}`);
    } else {
      navigate(`${ROUTE_PATHS.PVCS}?cluster=${encodeURIComponent(selectedClusterId)}&search=${encodeURIComponent(claimRef)}`);
    }
  };

  const diagnosePV = (name: string) => {
    if (!selectedClusterId) return;
    launchAiPrompt(buildResourceDiagnoseLaunch({
      clusterId: selectedClusterId,
      kind: 'pvs',
      kindLabel: 'PersistentVolume',
      name,
      lang: i18n.language,
    }));
  };

  const cols: K8sColumn<PVItem>[] = [
    { header: t('workloads.columns.name'), headClassName: 'w-[17%]', sortKey: 'name', render: (pv) => <TruncatedText text={pv.name} mono onClick={() => setInspectName(pv.name)} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.status'), headClassName: 'w-[10%]', sortKey: 'status', render: (pv) => <StatusBadge status={pv.status === 'Bound' || pv.status === 'Available' ? 'ready' : pv.status === 'Failed' ? 'failed' : 'pending'} dot label={pv.status} /> },
    { header: t('k8sResources.pvcColumns.capacity'), headClassName: 'w-[8%]', sortKey: 'capacity', cellClassName: 'font-mono text-xs font-medium', render: (pv) => pv.capacity || '—' },
    { header: t('k8sResources.pvcColumns.accessModes'), headClassName: 'w-[10%]', render: (pv) => <div className="flex flex-wrap gap-1">{pv.access_modes.map((m) => <Badge key={m} variant="outline" className="font-mono text-[10px]">{m}</Badge>)}</div> },
    { header: t('k8sResources.scColumns.reclaimPolicy'), headClassName: 'w-[9%]', sortKey: 'reclaim_policy', cellClassName: 'font-mono text-xs', render: (pv) => pv.reclaim_policy || '—' },
    { header: t('k8sResources.pvcColumns.storageClass'), headClassName: 'w-[12%]', sortKey: 'storage_class', cellClassName: 'font-mono text-xs text-muted-foreground', render: (pv) => <TruncatedText text={pv.storage_class || '—'} mono /> },
    {
      header: t('storageExt.pv.claimRef', { defaultValue: 'Claim' }), headClassName: 'w-[14%]',
      render: (pv) => pv.claim_ref ? (
        <button type="button" onClick={() => jumpClaimRef(pv.claim_ref)} className="max-w-full truncate font-mono text-xs text-primary hover:underline">
          {pv.claim_ref}
        </button>
      ) : <span className="text-xs text-muted-foreground">—</span>,
    },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[10%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (pv) => formatDateTime(pv.created_at) },
    {
      header: t('workloads.columns.actions'), headClassName: 'w-[10%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (pv) => (
        <RowInspectDeleteActions
          inspectLabel={pv.name} deleteLabel={t('k8sResources.actions.delete', { name: pv.name })} canWrite={canWrite}
          onDiagnose={canUseAI && selectedClusterId ? () => diagnosePV(pv.name) : undefined}
          onInspect={() => setInspectName(pv.name)} onDelete={() => setDeleteName(pv.name)}
        />
      ),
    },
  ];

  const items = data?.items ?? [];
  const total = data?.total ?? 0;

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t('storageExt.pv.title', { defaultValue: 'PersistentVolumes (PV)' })}
        description={t('storageExt.pv.subtitle', { defaultValue: 'Inspect cluster-wide PersistentVolumes, binding claims, reclaim policies, and storage classes.' })}
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void refetch()} disabled={!selectedClusterId} />
            <ClusterOnlySelector
              clusters={clusters} selectedClusterId={selectedClusterId}
              onClusterChange={(id) => { setClusterId(id); setPage(1); }}
              onRefresh={() => void refetch()} refreshing={loading}
              ariaLabel={t('namespaces.selectCluster')} refreshLabel={t('rbac.refresh')}
            />
            {canWrite && selectedClusterId && (
              <Button size="sm" onClick={() => setApplyOpen(true)}>
                <FileCode2 className="mr-1.5 h-4 w-4" />{t('k8sResources.applyYaml.button')}
              </Button>
            )}
          </div>
        )}
      </PageHeader>

      <ErrorNotice error={error} retry={() => void refetch()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <Card className="overflow-hidden shadow-none">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b border-border/80 bg-card px-4 py-3.5">
            <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t('storageExt.pv.searchPlaceholder', { defaultValue: 'Search PV name, claim, or StorageClass...' })} />
            <SelectFilter
              value={statusFilter} onChange={(v) => { setStatusFilter(v); setPage(1); }} ariaLabel={t('workloads.columns.status')}
              options={[{ value: 'all', label: t('workloads.allStatuses') }, ...PV_STATUSES.map((s) => ({ value: s, label: s }))]}
            />
          </div>

          {canWrite && selectedKeys.size > 0 && (
            <div className="border-b px-4 py-2.5">
              <BatchActionBar selectedCount={selectedKeys.size} onClear={() => setSelectedKeys(new Set())}>
                <Button type="button" size="sm" variant="destructive" className="h-7 px-2.5 text-xs" onClick={() => setBatchDeleteOpen(true)}>
                  <Trash2 className="mr-1 h-3.5 w-3.5" />{t('k8sResources.batch.deleteSelected', { defaultValue: 'Delete Selected' })}
                </Button>
              </BatchActionBar>
            </div>
          )}

          <K8sDataTable columns={cols} items={items} rowKey={(pv) => pv.name} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[1060px] table-fixed" emptyIcon={<HardDrive className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />

          {total > 0 && (
            <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />
          )}
        </Card>
      )}

      <YamlDetailSheet<PVDetail>
        open={Boolean(inspectName)}
        loadKey={inspectName ? `pv:${selectedClusterId}:${inspectName}` : ''}
        title={`PV / ${inspectName ?? ''}`}
        description={t('k8sResources.gatewayApi.clusterScoped')}
        resourceLabel={inspectName ? `pv/${inspectName}` : undefined}
        canWrite={canWrite}
        onDiagnose={canUseAI && selectedClusterId && inspectName ? () => diagnosePV(inspectName) : undefined}
        successMessage={inspectName ? t('workloads.detail.yamlApplied', { name: inspectName }) : undefined}
        load={() => k8sResourcesApi.getPV(selectedClusterId, inspectName ?? '')}
        save={(nextYaml) => k8sResourcesApi.applyPVYAML(selectedClusterId, inspectName ?? '', nextYaml)}
        onDryRun={canWrite && inspectName ? async (nextYaml) => {
          await k8sResourcesApi.applyPVYAML(selectedClusterId, inspectName, nextYaml, true);
          return t('yamlEditor.dryRunSuccess', { defaultValue: 'Dry-run validation passed without errors.' });
        } : undefined}
        renderSummary={(pv) => (
          <div className="space-y-4">
            <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-3">
              <div><dt className="text-muted-foreground">{t('workloads.columns.status')}</dt><dd className="mt-1"><StatusBadge status={pv.status === 'Bound' || pv.status === 'Available' ? 'ready' : 'pending'} dot label={pv.status} /></dd></div>
              <div><dt className="text-muted-foreground">{t('k8sResources.pvcColumns.capacity')}</dt><dd className="mt-1 font-mono font-medium">{pv.capacity || '—'}</dd></div>
              <div><dt className="text-muted-foreground">{t('k8sResources.scColumns.reclaimPolicy')}</dt><dd className="mt-1 font-mono">{pv.reclaim_policy || '—'}</dd></div>
              <div><dt className="text-muted-foreground">{t('k8sResources.pvcColumns.storageClass')}</dt><dd className="mt-1 font-mono">{pv.storage_class || '—'}</dd></div>
              <div><dt className="text-muted-foreground">{t('storageExt.pv.claimRef', { defaultValue: 'Claim' })}</dt><dd className="mt-1 font-mono">{pv.claim_ref ? <button type="button" onClick={() => jumpClaimRef(pv.claim_ref)} className="text-primary hover:underline">{pv.claim_ref}</button> : '—'}</dd></div>
              <div><dt className="text-muted-foreground">{t('storageExt.pv.sourceType', { defaultValue: 'Source Type' })}</dt><dd className="mt-1 font-mono">{pv.source_type || '—'}</dd></div>
              <div><dt className="text-muted-foreground">{t('k8sResources.pvcDetail.volumeMode', { defaultValue: 'Volume Mode' })}</dt><dd className="mt-1 font-mono">{pv.volume_mode || 'Filesystem'}</dd></div>
              <div><dt className="text-muted-foreground">{t('k8sResources.scDetail.mountOptions', { defaultValue: 'Mount Options' })}</dt><dd className="mt-1 font-mono">{pv.mount_options?.join(', ') || '—'}</dd></div>
              {pv.reason && <div><dt className="text-muted-foreground">Reason</dt><dd className="mt-1 font-mono">{pv.reason}</dd></div>}
            </dl>
            <K8sLabelsSection title={t('namespaces.columns.labels')} map={pv.labels} />
            <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={pv.annotations} />
          </div>
        )}
        onOpenChange={(o) => { if (!o) setInspectName(null); }}
        onSaved={() => void refetch()}
      />

      <ApplyYamlDialog open={applyOpen} clusterId={selectedClusterId} onOpenChange={setApplyOpen} onApplied={() => void refetch()} />

      <ConfirmDeleteDialog
        open={Boolean(deleteName)}
        title={t('k8sResources.deleteDialog.title')}
        description={t('k8sResources.deleteDialog.description', { name: deleteName ?? '' })}
        confirmLabel={t('k8sResources.deleteDialog.confirm')}
        busy={deleting}
        onClose={() => setDeleteName(null)}
        onConfirm={async () => {
          if (!deleteName || !selectedClusterId) return;
          setDeleting(true);
          try {
            await k8sResourcesApi.deletePV(selectedClusterId, deleteName);
            toast.success(t('k8sResources.toast.deleted', { name: deleteName }));
            setDeleteName(null);
            void refetch();
          } catch (err) {
            toast.error(err instanceof Error ? err.message : t('common.error'));
          } finally {
            setDeleting(false);
          }
        }}
      />

      <ConfirmDeleteDialog
        open={batchDeleteOpen}
        title={t('k8sResources.batch.deleteTitle', { defaultValue: 'Delete Selected Resources' })}
        description={t('k8sResources.batch.deleteConfirm', { defaultValue: 'Permanently delete {{count}} selected resource(s)?', count: selectedKeys.size })}
        confirmLabel={t('k8sResources.deleteDialog.confirm')}
        busy={batchDeleting}
        onClose={() => setBatchDeleteOpen(false)}
        onConfirm={handleBatchDelete}
      />
    </div>
  );
}

// ---- VolumeSnapshot & VolumeSnapshotClass Page ----

export function VolumeSnapshotListPage() {
  const { t, i18n } = useTranslation();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'resources.write');
  const canUseAI = can(identity, 'ai.use');
  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const [tab, setTab] = useState<SnapshotTab>('volumesnapshots');
  const [snapStatus, setSnapStatus] = useState<VolumeSnapshotStatus | null>(null);
  const [snapStatusLoading, setSnapStatusLoading] = useState(false);
  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const pageScopeKey = `${selectedClusterId}:${selectedNamespace}:${tab}`;
  const [pageState, setPageState] = useState({ scopeKey: pageScopeKey, page: 1 });
  const page = pageState.scopeKey === pageScopeKey ? pageState.page : 1;
  const setPage = useCallback(
    (next: number) => setPageState({ scopeKey: pageScopeKey, page: next }),
    [pageScopeKey],
  );
  const [pageSize, setPageSize] = useState(20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const selectionScopeKey = `${selectedClusterId}:${selectedNamespace}:${tab}:${debouncedSearch}:${page}`;
  const [selectionState, setSelectionState] = useState<{ scopeKey: string; keys: Set<string> }>({
    scopeKey: selectionScopeKey,
    keys: new Set(),
  });
  const selectedKeys = selectionState.scopeKey === selectionScopeKey ? selectionState.keys : new Set<string>();
  const setSelectedKeys = useCallback(
    (next: Set<string>) => setSelectionState({ scopeKey: selectionScopeKey, keys: next }),
    [selectionScopeKey],
  );
  const [batchDeleteOpen, setBatchDeleteOpen] = useState(false);
  const [batchDeleting, setBatchDeleting] = useState(false);

  const [inspectTarget, setInspectTarget] = useState<{ kind: SnapshotTab; name: string; namespace?: string } | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<{ kind: SnapshotTab; name: string; namespace?: string } | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [applyOpen, setApplyOpen] = useState(false);

  const isClusterScoped = tab === 'volumesnapshotclasses';

  useEffect(() => {
    if (!selectedClusterId) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setSnapStatusLoading(true);
      k8sResourcesApi.getVolumeSnapshotStatus(selectedClusterId)
        .then((res) => { if (active) setSnapStatus(res); })
        .catch(() => { if (active) setSnapStatus({ installed: false }); })
        .finally(() => { if (active) setSnapStatusLoading(false); });
    });
    return () => { active = false; };
  }, [selectedClusterId]);

  const tabInstalled = Boolean(
    snapStatus && (tab === 'volumesnapshots'
      ? snapStatus.volume_snapshot_version || (!snapStatus.volume_snapshot_class_version && snapStatus.installed)
      : snapStatus.volume_snapshot_class_version || (!snapStatus.volume_snapshot_version && snapStatus.installed)),
  );

  const fetcher = useCallback(async () => {
    if (!selectedClusterId || !tabInstalled || (!isClusterScoped && !selectedNamespace)) {
      return { tab, items: [] as (VolumeSnapshotItem | VolumeSnapshotClassItem)[], total: 0 };
    }
    const q = { page, page_size: pageSize, search: debouncedSearch.trim() || undefined, ...toSortParams(sort) };
    if (tab === 'volumesnapshots') return { tab, ...(await k8sResourcesApi.listVolumeSnapshots(selectedClusterId, selectedNamespace, q)) };
    return { tab, ...(await k8sResourcesApi.listVolumeSnapshotClasses(selectedClusterId, q)) };
  }, [selectedClusterId, selectedNamespace, isClusterScoped, tabInstalled, tab, page, pageSize, debouncedSearch, sort]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `vs:${selectedClusterId}:${isClusterScoped ? 'cluster' : selectedNamespace}:${tab}:${tabInstalled}:${page}:${pageSize}:${debouncedSearch}:${sortRequestKey(sort)}`,
  });

  const items = data?.tab === tab ? data.items : [];
  const total = data?.tab === tab ? data.total : 0;

  const handleBatchDelete = async () => {
    if (!selectedClusterId || selectedKeys.size === 0) return;
    setBatchDeleting(true);
    let ok = 0;
    let failed = 0;
    for (const rowKey of Array.from(selectedKeys)) {
      const slash = rowKey.indexOf('/');
      const ns = !isClusterScoped && slash > 0 ? rowKey.slice(0, slash) : '';
      const name = !isClusterScoped && slash > 0 ? rowKey.slice(slash + 1) : rowKey;
      try {
        if (tab === 'volumesnapshots') await k8sResourcesApi.deleteVolumeSnapshot(selectedClusterId, ns, name);
        else await k8sResourcesApi.deleteVolumeSnapshotClass(selectedClusterId, name);
        ok++;
      } catch {
        failed++;
      }
    }
    setBatchDeleting(false);
    setBatchDeleteOpen(false);
    setSelectedKeys(new Set());
    if (ok > 0) toast.success(t('k8sResources.batch.deletedCount', { defaultValue: 'Deleted {{count}} resource(s)', count: ok }));
    if (failed > 0) toast.error(t('k8sResources.batch.failedCount', { defaultValue: '{{count}} deletion(s) failed', count: failed }));
    void refetch();
  };

  const diagnoseSnapshotResource = (kind: SnapshotTab, name: string, namespace?: string) => {
    if (!selectedClusterId) return;
    launchAiPrompt(buildResourceDiagnoseLaunch({
      clusterId: selectedClusterId,
      namespace,
      kind,
      kindLabel: kind === 'volumesnapshots' ? 'VolumeSnapshot' : 'VolumeSnapshotClass',
      name,
      lang: i18n.language,
    }));
  };

  const vsCols: K8sColumn<VolumeSnapshotItem>[] = [
    { header: t('workloads.columns.name'), headClassName: 'w-[17%]', sortKey: 'name', render: (v) => <TruncatedText text={v.name} mono onClick={() => setInspectTarget({ kind: 'volumesnapshots', name: v.name, namespace: v.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[11%]', sortKey: 'namespace', render: (v) => <TruncatedBadge variant="secondary" text={v.namespace} className="font-mono text-[11px]" /> },
    { header: t('workloads.columns.status'), headClassName: 'w-[11%]', render: (v) => <StatusBadge status={v.ready_to_use ? 'ready' : v.error_message ? 'failed' : 'pending'} dot label={v.ready_to_use ? 'Ready' : v.error_message ? 'Error' : 'Pending'} /> },
    { header: t('storageExt.snapshot.sourcePvc', { defaultValue: 'Source PVC' }), headClassName: 'w-[15%]', cellClassName: 'font-mono text-xs', render: (v) => v.source_pvc_name || '—' },
    { header: t('storageExt.snapshot.className', { defaultValue: 'SnapshotClass' }), headClassName: 'w-[15%]', cellClassName: 'font-mono text-xs text-muted-foreground', render: (v) => v.volume_snapshot_class_name || '—' },
    { header: t('storageExt.snapshot.restoreSize', { defaultValue: 'Restore Size' }), headClassName: 'w-[10%]', cellClassName: 'font-mono text-xs', render: (v) => v.restore_size || '—' },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[11%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (v) => formatDateTime(v.created_at) },
    {
      header: t('workloads.columns.actions'), headClassName: 'w-[10%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (v) => <RowInspectDeleteActions inspectLabel={v.name} deleteLabel={t('k8sResources.actions.delete', { name: v.name })} canWrite={canWrite} onDiagnose={canUseAI && selectedClusterId ? () => diagnoseSnapshotResource('volumesnapshots', v.name, v.namespace) : undefined} onInspect={() => setInspectTarget({ kind: 'volumesnapshots', name: v.name, namespace: v.namespace })} onDelete={() => setDeleteTarget({ kind: 'volumesnapshots', name: v.name, namespace: v.namespace })} />,
    },
  ];

  const vscCols: K8sColumn<VolumeSnapshotClassItem>[] = [
    {
      header: t('workloads.columns.name'), headClassName: 'w-[24%]', sortKey: 'name',
      render: (c) => (
        <div className="flex items-center gap-1.5">
          <TruncatedText text={c.name} mono onClick={() => setInspectTarget({ kind: 'volumesnapshotclasses', name: c.name })} className="font-medium hover:text-primary hover:underline" />
          {c.is_default && <Badge variant="secondary" className="text-[10px]">{t('k8sResources.scDefault')}</Badge>}
        </div>
      ),
    },
    { header: t('storageExt.snapshot.driver', { defaultValue: 'Driver' }), headClassName: 'w-[32%]', sortKey: 'driver', cellClassName: 'font-mono text-xs text-muted-foreground', render: (c) => <TruncatedText text={c.driver} mono /> },
    { header: t('storageExt.snapshot.deletionPolicy', { defaultValue: 'Deletion Policy' }), headClassName: 'w-[15%]', cellClassName: 'font-mono text-xs', render: (c) => c.deletion_policy },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[16%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (c) => formatDateTime(c.created_at) },
    {
      header: t('workloads.columns.actions'), headClassName: 'w-[13%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (c) => <RowInspectDeleteActions inspectLabel={c.name} deleteLabel={t('k8sResources.actions.delete', { name: c.name })} canWrite={canWrite} onDiagnose={canUseAI && selectedClusterId ? () => diagnoseSnapshotResource('volumesnapshotclasses', c.name) : undefined} onInspect={() => setInspectTarget({ kind: 'volumesnapshotclasses', name: c.name })} onDelete={() => setDeleteTarget({ kind: 'volumesnapshotclasses', name: c.name })} />,
    },
  ];

  const rowKeyFn = (it: VolumeSnapshotItem | VolumeSnapshotClassItem) => ('namespace' in it ? `${it.namespace}/${it.name}` : it.name);

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t('storageExt.snapshot.title', { defaultValue: 'VolumeSnapshots' })}
        description={t('storageExt.snapshot.subtitle', { defaultValue: 'Manage CSI VolumeSnapshots and VolumeSnapshotClasses for point-in-time volume backups.' })}
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void refetch()} disabled={!selectedClusterId || !tabInstalled} />
            {isClusterScoped ? (
              <ClusterOnlySelector
                clusters={clusters} selectedClusterId={selectedClusterId}
                onClusterChange={(id) => { setClusterId(id); setPage(1); }}
                onRefresh={() => void refetch()} refreshing={loading}
                ariaLabel={t('namespaces.selectCluster')} refreshLabel={t('rbac.refresh')}
              />
            ) : (
              <ClusterNamespaceSelector
                clusters={clusters} namespaces={namespaces} selectedClusterId={selectedClusterId}
                selectedNamespace={selectedNamespace} namespacesLoading={namespacesLoading}
                onClusterChange={(id) => { setClusterId(id); setPage(1); }}
                onNamespaceChange={(ns) => { setNamespace(ns); setPage(1); }}
                onRefresh={() => void refetch()} refreshing={loading}
              />
            )}
            {canWrite && selectedClusterId && (
              <Button size="sm" onClick={() => setApplyOpen(true)}>
                <FileCode2 className="mr-1.5 h-4 w-4" />{t('k8sResources.applyYaml.button')}
              </Button>
            )}
          </div>
        )}
      </PageHeader>

      {clusters.length > 0 && (
        <div className="inline-flex items-center rounded-lg border bg-muted/40 p-1">
          {([
            ['volumesnapshots', 'VolumeSnapshot'],
            ['volumesnapshotclasses', 'VolumeSnapshotClass'],
          ] as const).map(([id, label]) => (
            <button
              key={id} type="button" onClick={() => setTab(id)}
              className={`rounded-md px-3 py-1.5 text-xs font-medium transition-colors ${tab === id ? 'bg-background text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}`}
            >
              {label}
            </button>
          ))}
        </div>
      )}

      {tabInstalled && <ErrorNotice error={error} retry={() => void refetch()} />}

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : !snapStatusLoading && !tabInstalled ? (
        <Card className="overflow-hidden shadow-none">
          <CardContent className="py-12">
            <EmptyState
              icon={<Camera className="h-6 w-6 text-muted-foreground" />}
              title={t('storageExt.snapshot.notInstalledTitle', { defaultValue: 'VolumeSnapshot CRDs not installed' })}
              description={t('storageExt.snapshot.notInstalledDesc', { defaultValue: 'No snapshot.storage.k8s.io CRDs were detected on this cluster. Install the CSI external-snapshotter CRDs to manage VolumeSnapshots here.' })}
            />
          </CardContent>
        </Card>
      ) : (
        <Card className="overflow-hidden shadow-none">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b border-border/80 bg-card px-4 py-3.5">
            <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t('storageExt.snapshot.searchPlaceholder', { defaultValue: 'Search snapshot name, PVC, or driver...' })} />
          </div>

          {canWrite && selectedKeys.size > 0 && (
            <div className="border-b px-4 py-2.5">
              <BatchActionBar selectedCount={selectedKeys.size} onClear={() => setSelectedKeys(new Set())}>
                <Button type="button" size="sm" variant="destructive" className="h-7 px-2.5 text-xs" onClick={() => setBatchDeleteOpen(true)}>
                  <Trash2 className="mr-1 h-3.5 w-3.5" />{t('k8sResources.batch.deleteSelected', { defaultValue: 'Delete Selected' })}
                </Button>
              </BatchActionBar>
            </div>
          )}

          {tab === 'volumesnapshots' ? (
            <K8sDataTable columns={vsCols} items={items as VolumeSnapshotItem[]} rowKey={rowKeyFn} loading={loading || snapStatusLoading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[1040px] table-fixed" emptyIcon={<Camera className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
          ) : (
            <K8sDataTable columns={vscCols} items={items as VolumeSnapshotClassItem[]} rowKey={rowKeyFn} loading={loading || snapStatusLoading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[820px] table-fixed" emptyIcon={<Camera className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
          )}

          {total > 0 && (
            <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />
          )}
        </Card>
      )}

      <YamlDetailSheet<VolumeSnapshotDetail | VolumeSnapshotClassDetail>
        open={Boolean(inspectTarget)}
        loadKey={inspectTarget ? `${selectedClusterId}:${inspectTarget.kind}:${inspectTarget.namespace ?? ''}:${inspectTarget.name}` : ''}
        title={inspectTarget?.name ?? ''}
        description={inspectTarget?.namespace ? `${t('workloads.columns.namespace')}: ${inspectTarget.namespace}` : t('k8sResources.gatewayApi.clusterScoped')}
        resourceLabel={inspectTarget ? `${inspectTarget.kind}/${inspectTarget.name}` : undefined}
        canWrite={canWrite}
        onDiagnose={canUseAI && selectedClusterId && inspectTarget ? () => diagnoseSnapshotResource(inspectTarget.kind, inspectTarget.name, inspectTarget.namespace) : undefined}
        successMessage={inspectTarget ? t('workloads.detail.yamlApplied', { name: inspectTarget.name }) : undefined}
        load={() => inspectTarget?.kind === 'volumesnapshots'
          ? k8sResourcesApi.getVolumeSnapshot(selectedClusterId, inspectTarget.namespace ?? '', inspectTarget.name)
          : k8sResourcesApi.getVolumeSnapshotClass(selectedClusterId, inspectTarget?.name ?? '')}
        save={(nextYaml) => inspectTarget?.kind === 'volumesnapshots'
          ? k8sResourcesApi.applyVolumeSnapshotYAML(selectedClusterId, inspectTarget.namespace ?? '', inspectTarget.name, nextYaml)
          : k8sResourcesApi.applyVolumeSnapshotClassYAML(selectedClusterId, inspectTarget?.name ?? '', nextYaml)}
        onDryRun={canWrite && inspectTarget ? async (nextYaml) => {
          if (inspectTarget.kind === 'volumesnapshots') await k8sResourcesApi.applyVolumeSnapshotYAML(selectedClusterId, inspectTarget.namespace ?? '', inspectTarget.name, nextYaml, true);
          else await k8sResourcesApi.applyVolumeSnapshotClassYAML(selectedClusterId, inspectTarget.name, nextYaml, true);
          return t('yamlEditor.dryRunSuccess', { defaultValue: 'Dry-run validation passed without errors.' });
        } : undefined}
        renderSummary={(detail) => {
          if (!inspectTarget) return null;
          if (inspectTarget.kind === 'volumesnapshots') {
            const v = detail as VolumeSnapshotDetail;
            return (
              <div className="space-y-4">
                <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-3">
                  <div><dt className="text-muted-foreground">{t('workloads.columns.status')}</dt><dd className="mt-1"><StatusBadge status={v.ready_to_use ? 'ready' : v.error_message ? 'failed' : 'pending'} dot label={v.ready_to_use ? 'Ready' : 'Pending'} /></dd></div>
                  <div><dt className="text-muted-foreground">{t('storageExt.snapshot.sourcePvc', { defaultValue: 'Source PVC' })}</dt><dd className="mt-1 font-mono">{v.source_pvc_name || '—'}</dd></div>
                  <div><dt className="text-muted-foreground">{t('storageExt.snapshot.restoreSize', { defaultValue: 'Restore Size' })}</dt><dd className="mt-1 font-mono">{v.restore_size || '—'}</dd></div>
                  <div><dt className="text-muted-foreground">{t('storageExt.snapshot.className', { defaultValue: 'SnapshotClass' })}</dt><dd className="mt-1 font-mono">{v.volume_snapshot_class_name || '—'}</dd></div>
                  <div><dt className="text-muted-foreground">SnapshotContent</dt><dd className="mt-1 font-mono">{v.bound_snapshot_content_name || v.source_snapshot_content_name || '—'}</dd></div>
                  <div><dt className="text-muted-foreground">{t('workloads.columns.createdAt')}</dt><dd className="mt-1">{formatDateTime(v.creation_time || v.created_at)}</dd></div>
                  {v.error_message && <div className="sm:col-span-3 text-destructive">{v.error_message}</div>}
                </dl>
                <K8sLabelsSection title={t('namespaces.columns.labels')} map={v.labels} />
                <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={v.annotations} />
              </div>
            );
          }
          const c = detail as VolumeSnapshotClassDetail;
          return (
            <div className="space-y-4">
              <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-3">
                <div><dt className="text-muted-foreground">{t('storageExt.snapshot.driver', { defaultValue: 'Driver' })}</dt><dd className="mt-1 font-mono">{c.driver}</dd></div>
                <div><dt className="text-muted-foreground">{t('storageExt.snapshot.deletionPolicy', { defaultValue: 'Deletion Policy' })}</dt><dd className="mt-1 font-mono">{c.deletion_policy}</dd></div>
                <div><dt className="text-muted-foreground">{t('k8sResources.scDefault')}</dt><dd className="mt-1">{c.is_default ? t('rbac.audit.yes') : t('rbac.audit.no')}</dd></div>
              </dl>
              <K8sLabelsSection title={t('k8sResources.scDetail.parameters', { defaultValue: 'Parameters' })} map={c.parameters} />
              <K8sLabelsSection title={t('namespaces.columns.labels')} map={c.labels} />
              <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={c.annotations} />
            </div>
          );
        }}
        onOpenChange={(o) => { if (!o) setInspectTarget(null); }}
        onSaved={() => void refetch()}
      />

      <ApplyYamlDialog open={applyOpen} clusterId={selectedClusterId} defaultNamespace={selectedNamespace} onOpenChange={setApplyOpen} onApplied={() => void refetch()} />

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
            if (deleteTarget.kind === 'volumesnapshots') await k8sResourcesApi.deleteVolumeSnapshot(selectedClusterId, deleteTarget.namespace ?? '', deleteTarget.name);
            else await k8sResourcesApi.deleteVolumeSnapshotClass(selectedClusterId, deleteTarget.name);
            toast.success(t('k8sResources.toast.deleted', { name: deleteTarget.name }));
            setDeleteTarget(null);
            void refetch();
          } catch (err) {
            toast.error(err instanceof Error ? err.message : t('common.error'));
          } finally {
            setDeleting(false);
          }
        }}
      />

      <ConfirmDeleteDialog
        open={batchDeleteOpen}
        title={t('k8sResources.batch.deleteTitle', { defaultValue: 'Delete Selected Resources' })}
        description={t('k8sResources.batch.deleteConfirm', { defaultValue: 'Permanently delete {{count}} selected resource(s)?', count: selectedKeys.size })}
        confirmLabel={t('k8sResources.deleteDialog.confirm')}
        busy={batchDeleting}
        onClose={() => setBatchDeleteOpen(false)}
        onConfirm={handleBatchDelete}
      />
    </div>
  );
}

// ---- CSIDriver List Page ----

export function CSIDriverListPage() {
  const { t, i18n } = useTranslation();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'resources.write');
  const canUseAI = can(identity, 'ai.use');
  const { clusters, clustersLoaded, selectedClusterId, setClusterId } = useClusterNamespaceContext({ loadNamespaces: false });

  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const selectionScopeKey = `${selectedClusterId}:${debouncedSearch}:${page}`;
  const [selectionState, setSelectionState] = useState<{ scopeKey: string; keys: Set<string> }>({
    scopeKey: selectionScopeKey,
    keys: new Set(),
  });
  const selectedKeys = selectionState.scopeKey === selectionScopeKey ? selectionState.keys : new Set<string>();
  const setSelectedKeys = useCallback(
    (next: Set<string>) => setSelectionState({ scopeKey: selectionScopeKey, keys: next }),
    [selectionScopeKey],
  );
  const [batchDeleteOpen, setBatchDeleteOpen] = useState(false);
  const [batchDeleting, setBatchDeleting] = useState(false);

  const [inspectName, setInspectName] = useState<string | null>(null);
  const [deleteName, setDeleteName] = useState<string | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [applyOpen, setApplyOpen] = useState(false);

  const fetcher = useCallback(async () => {
    if (!selectedClusterId) return { items: [] as CSIDriverItem[], total: 0 };
    return k8sResourcesApi.listCSIDrivers(selectedClusterId, { page, page_size: pageSize, search: debouncedSearch.trim() || undefined, ...toSortParams(sort) });
  }, [selectedClusterId, page, pageSize, debouncedSearch, sort]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `csidrivers:${selectedClusterId}:${page}:${pageSize}:${debouncedSearch}:${sortRequestKey(sort)}`,
  });

  const handleBatchDelete = async () => {
    if (!selectedClusterId || selectedKeys.size === 0) return;
    setBatchDeleting(true);
    let ok = 0;
    let failed = 0;
    for (const name of Array.from(selectedKeys)) {
      try {
        await k8sResourcesApi.deleteCSIDriver(selectedClusterId, name);
        ok++;
      } catch {
        failed++;
      }
    }
    setBatchDeleting(false);
    setBatchDeleteOpen(false);
    setSelectedKeys(new Set());
    if (ok > 0) toast.success(t('k8sResources.batch.deletedCount', { defaultValue: 'Deleted {{count}} resource(s)', count: ok }));
    if (failed > 0) toast.error(t('k8sResources.batch.failedCount', { defaultValue: '{{count}} deletion(s) failed', count: failed }));
    void refetch();
  };

  const diagnoseCSIDriver = (name: string) => {
    if (!selectedClusterId) return;
    launchAiPrompt(buildResourceDiagnoseLaunch({
      clusterId: selectedClusterId,
      kind: 'csidrivers',
      kindLabel: 'CSIDriver',
      name,
      lang: i18n.language,
    }));
  };

  const cols: K8sColumn<CSIDriverItem>[] = [
    { header: t('workloads.columns.name'), headClassName: 'w-[26%]', sortKey: 'name', render: (d) => <TruncatedText text={d.name} mono onClick={() => setInspectName(d.name)} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('storageExt.csi.attachRequired', { defaultValue: 'Attach Required' }), headClassName: 'w-[11%]', render: (d) => <Badge variant={d.attach_required ? 'secondary' : 'outline'} className="text-[10px]">{d.attach_required ? t('rbac.audit.yes') : t('rbac.audit.no')}</Badge> },
    { header: t('storageExt.csi.podInfoOnMount', { defaultValue: 'Pod Info On Mount' }), headClassName: 'w-[12%]', render: (d) => <Badge variant={d.pod_info_on_mount ? 'secondary' : 'outline'} className="text-[10px]">{d.pod_info_on_mount ? t('rbac.audit.yes') : t('rbac.audit.no')}</Badge> },
    { header: t('storageExt.csi.fsGroupPolicy', { defaultValue: 'FSGroup Policy' }), headClassName: 'w-[15%]', cellClassName: 'font-mono text-xs text-muted-foreground', render: (d) => d.fs_group_policy || '—' },
    { header: t('storageExt.csi.lifecycleModes', { defaultValue: 'Lifecycle Modes' }), headClassName: 'w-[15%]', render: (d) => <div className="flex flex-wrap gap-1">{d.volume_lifecycle_modes?.map((m) => <Badge key={m} variant="outline" className="font-mono text-[10px]">{m}</Badge>) || '—'}</div> },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[10%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (d) => formatDateTime(d.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[11%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (d) => <RowInspectDeleteActions inspectLabel={d.name} deleteLabel={t('k8sResources.actions.delete', { name: d.name })} canWrite={canWrite} onDiagnose={canUseAI && selectedClusterId ? () => diagnoseCSIDriver(d.name) : undefined} onInspect={() => setInspectName(d.name)} onDelete={() => setDeleteName(d.name)} /> },
  ];

  const items = data?.items ?? [];
  const total = data?.total ?? 0;

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t('storageExt.csi.title', { defaultValue: 'CSI Drivers' })}
        description={t('storageExt.csi.subtitle', { defaultValue: 'Inspect registered Container Storage Interface (CSI) drivers and volume lifecycle capabilities.' })}
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void refetch()} disabled={!selectedClusterId} />
            <ClusterOnlySelector
              clusters={clusters} selectedClusterId={selectedClusterId}
              onClusterChange={(id) => { setClusterId(id); setPage(1); }}
              onRefresh={() => void refetch()} refreshing={loading}
              ariaLabel={t('namespaces.selectCluster')} refreshLabel={t('rbac.refresh')}
            />
            {canWrite && selectedClusterId && (
              <Button size="sm" onClick={() => setApplyOpen(true)}>
                <FileCode2 className="mr-1.5 h-4 w-4" />{t('k8sResources.applyYaml.button')}
              </Button>
            )}
          </div>
        )}
      </PageHeader>

      <ErrorNotice error={error} retry={() => void refetch()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <Card className="overflow-hidden shadow-none">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b border-border/80 bg-card px-4 py-3.5">
            <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t('storageExt.csi.searchPlaceholder', { defaultValue: 'Search CSIDriver name or FSGroup policy...' })} />
          </div>

          {canWrite && selectedKeys.size > 0 && (
            <div className="border-b px-4 py-2.5">
              <BatchActionBar selectedCount={selectedKeys.size} onClear={() => setSelectedKeys(new Set())}>
                <Button type="button" size="sm" variant="destructive" className="h-7 px-2.5 text-xs" onClick={() => setBatchDeleteOpen(true)}>
                  <Trash2 className="mr-1 h-3.5 w-3.5" />{t('k8sResources.batch.deleteSelected', { defaultValue: 'Delete Selected' })}
                </Button>
              </BatchActionBar>
            </div>
          )}

          <K8sDataTable columns={cols} items={items} rowKey={(d) => d.name} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[960px] table-fixed" emptyIcon={<Cpu className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />

          {total > 0 && (
            <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />
          )}
        </Card>
      )}

      <YamlDetailSheet<CSIDriverDetail>
        open={Boolean(inspectName)}
        loadKey={inspectName ? `csi:${selectedClusterId}:${inspectName}` : ''}
        title={`CSIDriver / ${inspectName ?? ''}`}
        description={t('k8sResources.gatewayApi.clusterScoped')}
        resourceLabel={inspectName ? `csidriver/${inspectName}` : undefined}
        canWrite={canWrite}
        onDiagnose={canUseAI && selectedClusterId && inspectName ? () => diagnoseCSIDriver(inspectName) : undefined}
        successMessage={inspectName ? t('workloads.detail.yamlApplied', { name: inspectName }) : undefined}
        load={() => k8sResourcesApi.getCSIDriver(selectedClusterId, inspectName ?? '')}
        save={(nextYaml) => k8sResourcesApi.applyCSIDriverYAML(selectedClusterId, inspectName ?? '', nextYaml)}
        onDryRun={canWrite && inspectName ? async (nextYaml) => {
          await k8sResourcesApi.applyCSIDriverYAML(selectedClusterId, inspectName, nextYaml, true);
          return t('yamlEditor.dryRunSuccess', { defaultValue: 'Dry-run validation passed without errors.' });
        } : undefined}
        renderSummary={(d) => (
          <div className="space-y-4">
            <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-3">
              <div><dt className="text-muted-foreground">{t('storageExt.csi.attachRequired', { defaultValue: 'Attach Required' })}</dt><dd className="mt-1">{d.attach_required ? t('rbac.audit.yes') : t('rbac.audit.no')}</dd></div>
              <div><dt className="text-muted-foreground">{t('storageExt.csi.podInfoOnMount', { defaultValue: 'Pod Info On Mount' })}</dt><dd className="mt-1">{d.pod_info_on_mount ? t('rbac.audit.yes') : t('rbac.audit.no')}</dd></div>
              <div><dt className="text-muted-foreground">StorageCapacity</dt><dd className="mt-1">{d.storage_capacity ? t('rbac.audit.yes') : t('rbac.audit.no')}</dd></div>
              <div><dt className="text-muted-foreground">{t('storageExt.csi.fsGroupPolicy', { defaultValue: 'FSGroup Policy' })}</dt><dd className="mt-1 font-mono">{d.fs_group_policy || '—'}</dd></div>
              <div><dt className="text-muted-foreground">RequiresRepublish</dt><dd className="mt-1">{d.requires_republish ? t('rbac.audit.yes') : t('rbac.audit.no')}</dd></div>
              <div><dt className="text-muted-foreground">SELinuxMount</dt><dd className="mt-1">{d.selinux_mount ? t('rbac.audit.yes') : t('rbac.audit.no')}</dd></div>
            </dl>
            <K8sLabelsSection title={t('namespaces.columns.labels')} map={d.labels} />
            <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={d.annotations} />
          </div>
        )}
        onOpenChange={(o) => { if (!o) setInspectName(null); }}
        onSaved={() => void refetch()}
      />

      <ApplyYamlDialog open={applyOpen} clusterId={selectedClusterId} onOpenChange={setApplyOpen} onApplied={() => void refetch()} />

      <ConfirmDeleteDialog
        open={Boolean(deleteName)}
        title={t('k8sResources.deleteDialog.title')}
        description={t('k8sResources.deleteDialog.description', { name: deleteName ?? '' })}
        confirmLabel={t('k8sResources.deleteDialog.confirm')}
        busy={deleting}
        onClose={() => setDeleteName(null)}
        onConfirm={async () => {
          if (!deleteName || !selectedClusterId) return;
          setDeleting(true);
          try {
            await k8sResourcesApi.deleteCSIDriver(selectedClusterId, deleteName);
            toast.success(t('k8sResources.toast.deleted', { name: deleteName }));
            setDeleteName(null);
            void refetch();
          } catch (err) {
            toast.error(err instanceof Error ? err.message : t('common.error'));
          } finally {
            setDeleting(false);
          }
        }}
      />

      <ConfirmDeleteDialog
        open={batchDeleteOpen}
        title={t('k8sResources.batch.deleteTitle', { defaultValue: 'Delete Selected Resources' })}
        description={t('k8sResources.batch.deleteConfirm', { defaultValue: 'Permanently delete {{count}} selected resource(s)?', count: selectedKeys.size })}
        confirmLabel={t('k8sResources.deleteDialog.confirm')}
        busy={batchDeleting}
        onClose={() => setBatchDeleteOpen(false)}
        onConfirm={handleBatchDelete}
      />
    </div>
  );
}
