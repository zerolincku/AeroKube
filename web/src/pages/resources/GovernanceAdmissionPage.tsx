import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Clock, Cpu, FileCode2, Gauge, Layers, ShieldAlert, Trash2, Webhook } from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type K8sLimitRangeDetail, type K8sLimitRangeItem,
  type LeaseDetail, type LeaseItem,
  type PriorityClassDetail, type PriorityClassItem,
  type ResourceQuotaDetail, type ResourceQuotaItem,
  type RuntimeClassDetail, type RuntimeClassItem,
  type WebhookConfigurationDetail, type WebhookConfigurationItem,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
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
  K8sAnnotationsSection, K8sDataTable, K8sLabelsSection, OverflowPillList, RowInspectDeleteActions,
  SearchInput, YamlDetailSheet, type AutoRefreshInterval, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

// ---- Quotas & LimitRanges Page ----

type QuotaTab = 'resourcequotas' | 'limitranges';

export function QuotasLimitsPage() {
  const { t, i18n } = useTranslation();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'resources.write');
  const canUseAI = can(identity, 'ai.use');
  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const [tab, setTab] = useState<QuotaTab>('resourcequotas');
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

  const [inspectTarget, setInspectTarget] = useState<{ kind: QuotaTab; namespace: string; name: string } | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<{ kind: QuotaTab; namespace: string; name: string } | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [applyOpen, setApplyOpen] = useState(false);

  const fetcher = useCallback(async () => {
    if (!selectedClusterId || !selectedNamespace) return { tab, items: [] as (ResourceQuotaItem | K8sLimitRangeItem)[], total: 0 };
    const q = { page, page_size: pageSize, search: debouncedSearch.trim() || undefined, ...toSortParams(sort) };
    if (tab === 'resourcequotas') return { tab, ...(await k8sResourcesApi.listResourceQuotas(selectedClusterId, selectedNamespace, q)) };
    return { tab, ...(await k8sResourcesApi.listLimitRanges(selectedClusterId, selectedNamespace, q)) };
  }, [selectedClusterId, selectedNamespace, tab, page, pageSize, debouncedSearch, sort]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `quotas:${selectedClusterId}:${selectedNamespace}:${tab}:${page}:${pageSize}:${debouncedSearch}:${sortRequestKey(sort)}`,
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
      const ns = slash > 0 ? rowKey.slice(0, slash) : selectedNamespace;
      const name = slash > 0 ? rowKey.slice(slash + 1) : rowKey;
      try {
        if (tab === 'resourcequotas') await k8sResourcesApi.deleteResourceQuota(selectedClusterId, ns, name);
        else await k8sResourcesApi.deleteLimitRange(selectedClusterId, ns, name);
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

  const diagnoseQuotaResource = (kind: QuotaTab, namespace: string, name: string) => {
    if (!selectedClusterId) return;
    launchAiPrompt(buildResourceDiagnoseLaunch({
      clusterId: selectedClusterId,
      namespace,
      kind,
      kindLabel: kind === 'resourcequotas' ? 'ResourceQuota' : 'LimitRange',
      name,
      lang: i18n.language,
    }));
  };

  const rqCols: K8sColumn<ResourceQuotaItem>[] = [
    { header: t('workloads.columns.name'), headClassName: 'w-[19%]', sortKey: 'name', render: (rq) => <TruncatedText text={rq.name} mono onClick={() => setInspectTarget({ kind: 'resourcequotas', namespace: rq.namespace, name: rq.name })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[13%]', sortKey: 'namespace', render: (rq) => <TruncatedBadge variant="secondary" text={rq.namespace} className="font-mono text-[11px]" /> },
    {
      header: t('governance.quotas.entries', { defaultValue: 'Quota Usage' }), headClassName: 'w-[32%]',
      render: (rq) => (
        <OverflowPillList
          items={rq.entries} max={3} title={rq.name}
          renderItem={(e) => <TruncatedBadge key={e.resource} variant="outline" text={`${e.resource}: ${e.used}/${e.hard}`} className="font-mono text-[10px]" />}
        />
      ),
    },
    { header: t('governance.quotas.scopes', { defaultValue: 'Scopes' }), headClassName: 'w-[13%]', render: (rq) => rq.scopes.length ? rq.scopes.map((s) => <Badge key={s} variant="secondary" className="mr-1 text-[10px]">{s}</Badge>) : <span className="text-xs text-muted-foreground">—</span> },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[12%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (rq) => formatDateTime(rq.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[11%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (rq) => <RowInspectDeleteActions inspectLabel={rq.name} deleteLabel={t('k8sResources.actions.delete', { name: rq.name })} canWrite={canWrite} onDiagnose={canUseAI && selectedClusterId ? () => diagnoseQuotaResource('resourcequotas', rq.namespace, rq.name) : undefined} onInspect={() => setInspectTarget({ kind: 'resourcequotas', namespace: rq.namespace, name: rq.name })} onDelete={() => setDeleteTarget({ kind: 'resourcequotas', namespace: rq.namespace, name: rq.name })} /> },
  ];

  const lrCols: K8sColumn<K8sLimitRangeItem>[] = [
    { header: t('workloads.columns.name'), headClassName: 'w-[23%]', sortKey: 'name', render: (lr) => <TruncatedText text={lr.name} mono onClick={() => setInspectTarget({ kind: 'limitranges', namespace: lr.namespace, name: lr.name })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[15%]', sortKey: 'namespace', render: (lr) => <TruncatedBadge variant="secondary" text={lr.namespace} className="font-mono text-[11px]" /> },
    {
      header: t('governance.limitRanges.types', { defaultValue: 'Limit Items' }), headClassName: 'w-[32%]',
      render: (lr) => (
        <div className="flex flex-wrap gap-1">
          {lr.items.map((it, idx) => <Badge key={`${it.type}-${idx}`} variant="outline" className="font-mono text-[10px]">{it.type}</Badge>)}
        </div>
      ),
    },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[17%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (lr) => formatDateTime(lr.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[13%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (lr) => <RowInspectDeleteActions inspectLabel={lr.name} deleteLabel={t('k8sResources.actions.delete', { name: lr.name })} canWrite={canWrite} onDiagnose={canUseAI && selectedClusterId ? () => diagnoseQuotaResource('limitranges', lr.namespace, lr.name) : undefined} onInspect={() => setInspectTarget({ kind: 'limitranges', namespace: lr.namespace, name: lr.name })} onDelete={() => setDeleteTarget({ kind: 'limitranges', namespace: lr.namespace, name: lr.name })} /> },
  ];

  const rowKeyFn = (it: ResourceQuotaItem | K8sLimitRangeItem) => `${it.namespace}/${it.name}`;

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t('governance.quotas.title', { defaultValue: 'ResourceQuotas & LimitRanges' })}
        description={t('governance.quotas.subtitle', { defaultValue: 'Inspect and manage namespace ResourceQuotas and container/PVC LimitRanges.' })}
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void refetch()} disabled={!selectedClusterId} />
            <ClusterNamespaceSelector
              clusters={clusters} namespaces={namespaces} selectedClusterId={selectedClusterId}
              selectedNamespace={selectedNamespace} namespacesLoading={namespacesLoading}
              onClusterChange={(id) => { setClusterId(id); setPage(1); }}
              onNamespaceChange={(ns) => { setNamespace(ns); setPage(1); }}
              onRefresh={() => void refetch()} refreshing={loading}
            />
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
            ['resourcequotas', 'ResourceQuota'],
            ['limitranges', 'LimitRange'],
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

      <ErrorNotice error={error} retry={() => void refetch()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <Card className="overflow-hidden shadow-none">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b border-border/80 bg-card px-4 py-3.5">
            <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t('governance.quotas.searchPlaceholder', { defaultValue: 'Search quota or limit range name...' })} />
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

          {tab === 'resourcequotas' ? (
            <K8sDataTable columns={rqCols} items={items as ResourceQuotaItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[960px] table-fixed" emptyIcon={<Gauge className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
          ) : (
            <K8sDataTable columns={lrCols} items={items as K8sLimitRangeItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[820px] table-fixed" emptyIcon={<Gauge className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />
          )}

          {total > 0 && (
            <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />
          )}
        </Card>
      )}

      <YamlDetailSheet<ResourceQuotaDetail | K8sLimitRangeDetail>
        open={Boolean(inspectTarget)}
        loadKey={inspectTarget ? `${selectedClusterId}:${inspectTarget.kind}:${inspectTarget.namespace}:${inspectTarget.name}` : ''}
        title={inspectTarget?.name ?? ''}
        description={inspectTarget ? `${t('workloads.columns.namespace')}: ${inspectTarget.namespace}` : ''}
        resourceLabel={inspectTarget ? `${inspectTarget.kind}/${inspectTarget.name}` : undefined}
        canWrite={canWrite}
        onDiagnose={canUseAI && selectedClusterId && inspectTarget ? () => diagnoseQuotaResource(inspectTarget.kind, inspectTarget.namespace, inspectTarget.name) : undefined}
        successMessage={inspectTarget ? t('workloads.detail.yamlApplied', { name: inspectTarget.name }) : undefined}
        load={() => inspectTarget?.kind === 'resourcequotas'
          ? k8sResourcesApi.getResourceQuota(selectedClusterId, inspectTarget.namespace, inspectTarget.name)
          : k8sResourcesApi.getLimitRange(selectedClusterId, inspectTarget?.namespace ?? '', inspectTarget?.name ?? '')}
        save={(nextYaml) => inspectTarget?.kind === 'resourcequotas'
          ? k8sResourcesApi.applyResourceQuotaYAML(selectedClusterId, inspectTarget.namespace, inspectTarget.name, nextYaml)
          : k8sResourcesApi.applyLimitRangeYAML(selectedClusterId, inspectTarget?.namespace ?? '', inspectTarget?.name ?? '', nextYaml)}
        onDryRun={canWrite && inspectTarget ? async (nextYaml) => {
          if (inspectTarget.kind === 'resourcequotas') await k8sResourcesApi.applyResourceQuotaYAML(selectedClusterId, inspectTarget.namespace, inspectTarget.name, nextYaml, true);
          else await k8sResourcesApi.applyLimitRangeYAML(selectedClusterId, inspectTarget.namespace, inspectTarget.name, nextYaml, true);
          return t('yamlEditor.dryRunSuccess', { defaultValue: 'Dry-run validation passed without errors.' });
        } : undefined}
        renderSummary={(detail) => {
          if (!inspectTarget) return null;
          if (inspectTarget.kind === 'resourcequotas') {
            const rq = detail as ResourceQuotaDetail;
            return (
              <div className="space-y-4">
                {rq.scopes.length > 0 && (
                  <div className="flex flex-wrap gap-1.5 text-xs">
                    <span className="font-semibold text-muted-foreground">Scopes:</span>
                    {rq.scopes.map((s) => <Badge key={s} variant="secondary" className="text-[10px]">{s}</Badge>)}
                  </div>
                )}
                <div className="divide-y rounded-lg border text-xs">
                  {rq.entries.map((e) => (
                    <div key={e.resource} className="flex items-center justify-between px-3 py-2 font-mono">
                      <span className="font-semibold">{e.resource}</span>
                      <span>{e.used} / {e.hard}</span>
                    </div>
                  ))}
                </div>
                <K8sLabelsSection title={t('namespaces.columns.labels')} map={rq.labels} />
                <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={rq.annotations} />
              </div>
            );
          }
          const lr = detail as K8sLimitRangeDetail;
          return (
            <div className="space-y-4">
              {lr.items.map((it, idx) => (
                <div key={idx} className="space-y-2 rounded-lg border p-3 text-xs">
                  <Badge variant="secondary" className="font-mono text-[11px]">{it.type}</Badge>
                  <div className="grid gap-2 font-mono sm:grid-cols-2">
                    <div><span className="text-muted-foreground">Default:</span> {JSON.stringify(it.default ?? {})}</div>
                    <div><span className="text-muted-foreground">DefaultRequest:</span> {JSON.stringify(it.default_request ?? {})}</div>
                    <div><span className="text-muted-foreground">Min:</span> {JSON.stringify(it.min ?? {})}</div>
                    <div><span className="text-muted-foreground">Max:</span> {JSON.stringify(it.max ?? {})}</div>
                  </div>
                </div>
              ))}
              <K8sLabelsSection title={t('namespaces.columns.labels')} map={lr.labels} />
              <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={lr.annotations} />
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
            if (deleteTarget.kind === 'resourcequotas') await k8sResourcesApi.deleteResourceQuota(selectedClusterId, deleteTarget.namespace, deleteTarget.name);
            else await k8sResourcesApi.deleteLimitRange(selectedClusterId, deleteTarget.namespace, deleteTarget.name);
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

// ---- Cluster Governance & Admission Page ----

type GovernanceTab = 'priorityclasses' | 'runtimeclasses' | 'leases' | 'mutatingwebhooks' | 'validatingwebhooks';

const GOVERNANCE_TABS: { id: GovernanceTab; label: string; namespaced?: boolean }[] = [
  { id: 'priorityclasses', label: 'PriorityClass' },
  { id: 'runtimeclasses', label: 'RuntimeClass' },
  { id: 'leases', label: 'Lease', namespaced: true },
  { id: 'mutatingwebhooks', label: 'MutatingWebhook' },
  { id: 'validatingwebhooks', label: 'ValidatingWebhook' },
];

type GovernanceAnyItem = PriorityClassItem | RuntimeClassItem | LeaseItem | WebhookConfigurationItem;
type GovernanceAnyDetail = PriorityClassDetail | RuntimeClassDetail | LeaseDetail | WebhookConfigurationDetail;

const GOVERNANCE_DIAGNOSE_META: Record<GovernanceTab, { mcpKind: string; label: string }> = {
  priorityclasses: { mcpKind: 'priorityclasses', label: 'PriorityClass' },
  runtimeclasses: { mcpKind: 'runtimeclasses', label: 'RuntimeClass' },
  leases: { mcpKind: 'leases', label: 'Lease' },
  mutatingwebhooks: { mcpKind: 'mutatingwebhookconfigurations', label: 'MutatingWebhookConfiguration' },
  validatingwebhooks: { mcpKind: 'validatingwebhookconfigurations', label: 'ValidatingWebhookConfiguration' },
};

export function ClusterGovernancePage() {
  const { t, i18n } = useTranslation();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'clusters.write');
  const canUseAI = can(identity, 'ai.use');
  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const [tab, setTab] = useState<GovernanceTab>('priorityclasses');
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

  const [inspectTarget, setInspectTarget] = useState<{ kind: GovernanceTab; name: string; namespace?: string } | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<{ kind: GovernanceTab; name: string; namespace?: string } | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [applyOpen, setApplyOpen] = useState(false);

  const isNamespaced = tab === 'leases';

  const fetcher = useCallback(async () => {
    if (!selectedClusterId || (isNamespaced && !selectedNamespace)) {
      return { tab, items: [] as GovernanceAnyItem[], total: 0 };
    }
    const q = { page, page_size: pageSize, search: debouncedSearch.trim() || undefined, ...toSortParams(sort) };
    if (tab === 'priorityclasses') return { tab, ...(await k8sResourcesApi.listPriorityClasses(selectedClusterId, q)) };
    if (tab === 'runtimeclasses') return { tab, ...(await k8sResourcesApi.listRuntimeClasses(selectedClusterId, q)) };
    if (tab === 'leases') return { tab, ...(await k8sResourcesApi.listLeases(selectedClusterId, selectedNamespace, q)) };
    if (tab === 'mutatingwebhooks') return { tab, ...(await k8sResourcesApi.listMutatingWebhooks(selectedClusterId, q)) };
    return { tab, ...(await k8sResourcesApi.listValidatingWebhooks(selectedClusterId, q)) };
  }, [selectedClusterId, selectedNamespace, isNamespaced, tab, page, pageSize, debouncedSearch, sort]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `gov:${selectedClusterId}:${isNamespaced ? selectedNamespace : 'cluster'}:${tab}:${page}:${pageSize}:${debouncedSearch}:${sortRequestKey(sort)}`,
  });

  const items = data?.tab === tab ? data.items : [];
  const total = data?.tab === tab ? data.total : 0;

  const deleteByKind = async (kind: GovernanceTab, name: string, ns?: string) => {
    if (kind === 'priorityclasses') await k8sResourcesApi.deletePriorityClass(selectedClusterId, name);
    else if (kind === 'runtimeclasses') await k8sResourcesApi.deleteRuntimeClass(selectedClusterId, name);
    else if (kind === 'leases') await k8sResourcesApi.deleteLease(selectedClusterId, ns ?? '', name);
    else if (kind === 'mutatingwebhooks') await k8sResourcesApi.deleteMutatingWebhook(selectedClusterId, name);
    else await k8sResourcesApi.deleteValidatingWebhook(selectedClusterId, name);
  };

  const handleBatchDelete = async () => {
    if (!selectedClusterId || selectedKeys.size === 0) return;
    setBatchDeleting(true);
    let ok = 0;
    let failed = 0;
    for (const rowKey of Array.from(selectedKeys)) {
      const slash = rowKey.indexOf('/');
      const ns = isNamespaced && slash > 0 ? rowKey.slice(0, slash) : undefined;
      const name = isNamespaced && slash > 0 ? rowKey.slice(slash + 1) : rowKey;
      try {
        await deleteByKind(tab, name, ns);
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

  const diagnoseGovernanceResource = (kind: GovernanceTab, name: string, ns?: string) => {
    if (!selectedClusterId) return;
    const meta = GOVERNANCE_DIAGNOSE_META[kind];
    launchAiPrompt(buildResourceDiagnoseLaunch({
      clusterId: selectedClusterId,
      namespace: ns,
      kind: meta.mcpKind,
      kindLabel: meta.label,
      name,
      lang: i18n.language,
    }));
  };

  const actionsCell = (kind: GovernanceTab, name: string, ns?: string) => (
    <RowInspectDeleteActions
      inspectLabel={name} deleteLabel={t('k8sResources.actions.delete', { name })} canWrite={canWrite}
      onDiagnose={canUseAI && selectedClusterId ? () => diagnoseGovernanceResource(kind, name, ns) : undefined}
      onInspect={() => setInspectTarget({ kind, name, namespace: ns })}
      onDelete={() => setDeleteTarget({ kind, name, namespace: ns })}
    />
  );

  const pcCols: K8sColumn<PriorityClassItem>[] = [
    {
      header: t('workloads.columns.name'), headClassName: 'w-[23%]', sortKey: 'name',
      render: (pc) => (
        <div className="flex items-center gap-1.5">
          <TruncatedText text={pc.name} mono onClick={() => setInspectTarget({ kind: 'priorityclasses', name: pc.name })} className="font-medium hover:text-primary hover:underline" />
          {pc.global_default && <Badge variant="secondary" className="text-[10px]">Default</Badge>}
        </div>
      ),
    },
    { header: t('governance.pc.value', { defaultValue: 'Priority Value' }), headClassName: 'w-[13%]', sortKey: 'value', sortValue: (pc) => pc.value, cellClassName: 'font-mono text-xs font-semibold', render: (pc) => pc.value },
    { header: t('governance.pc.preemption', { defaultValue: 'Preemption' }), headClassName: 'w-[17%]', cellClassName: 'font-mono text-xs', render: (pc) => pc.preemption_policy || 'PreemptLowerPriority' },
    { header: t('clusters.form.description'), headClassName: 'w-[25%]', cellClassName: 'truncate text-xs text-muted-foreground', render: (pc) => pc.description || '—' },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[10%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (pc) => formatDateTime(pc.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[12%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (pc) => actionsCell('priorityclasses', pc.name) },
  ];

  const rcCols: K8sColumn<RuntimeClassItem>[] = [
    { header: t('workloads.columns.name'), headClassName: 'w-[24%]', sortKey: 'name', render: (rc) => <TruncatedText text={rc.name} mono onClick={() => setInspectTarget({ kind: 'runtimeclasses', name: rc.name })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('governance.rc.handler', { defaultValue: 'Handler' }), headClassName: 'w-[20%]', sortKey: 'handler', cellClassName: 'font-mono text-xs', render: (rc) => rc.handler },
    { header: t('governance.rc.overhead', { defaultValue: 'Pod Overhead' }), headClassName: 'w-[28%]', cellClassName: 'font-mono text-xs text-muted-foreground', render: (rc) => (rc.overhead_cpu || rc.overhead_memory) ? `CPU: ${rc.overhead_cpu || '—'} · Mem: ${rc.overhead_memory || '—'}` : '—' },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[15%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (rc) => formatDateTime(rc.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[13%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (rc) => actionsCell('runtimeclasses', rc.name) },
  ];

  const leaseCols: K8sColumn<LeaseItem>[] = [
    { header: t('workloads.columns.name'), headClassName: 'w-[19%]', sortKey: 'name', render: (l) => <TruncatedText text={l.name} mono onClick={() => setInspectTarget({ kind: 'leases', name: l.name, namespace: l.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[12%]', sortKey: 'namespace', render: (l) => <TruncatedBadge variant="secondary" text={l.namespace} className="font-mono text-[11px]" /> },
    { header: t('governance.lease.holder', { defaultValue: 'Holder Identity' }), headClassName: 'w-[25%]', sortKey: 'holder_identity', cellClassName: 'font-mono text-xs', render: (l) => <TruncatedText text={l.holder_identity || '—'} mono /> },
    { header: t('governance.lease.duration', { defaultValue: 'Duration (s)' }), headClassName: 'w-[9%]', cellClassName: 'font-mono text-xs', render: (l) => l.lease_duration_seconds ?? '—' },
    { header: t('governance.lease.renewTime', { defaultValue: 'Renew Time' }), headClassName: 'w-[14%]', sortKey: 'renew_time', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (l) => formatDateTime(l.renew_time) },
    { header: t('governance.lease.transitions', { defaultValue: 'Transitions' }), headClassName: 'w-[10%]', cellClassName: 'font-mono text-xs', render: (l) => l.lease_transitions ?? 0 },
    { header: t('workloads.columns.actions'), headClassName: 'w-[11%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (l) => actionsCell('leases', l.name, l.namespace) },
  ];

  const webhookCols = (kind: 'mutatingwebhooks' | 'validatingwebhooks'): K8sColumn<WebhookConfigurationItem>[] => [
    { header: t('workloads.columns.name'), headClassName: 'w-[26%]', sortKey: 'name', render: (w) => <TruncatedText text={w.name} mono onClick={() => setInspectTarget({ kind, name: w.name })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('governance.webhooks.count', { defaultValue: 'Webhooks' }), headClassName: 'w-[11%]', sortKey: 'webhooks_count', sortValue: (w) => w.webhooks_count, cellClassName: 'font-mono text-xs', render: (w) => w.webhooks_count },
    {
      header: t('governance.webhooks.entries', { defaultValue: 'Endpoints & Policies' }), headClassName: 'w-[37%]',
      render: (w) => (
        <OverflowPillList
          items={w.webhooks} max={2} title={w.name}
          renderItem={(wh) => <TruncatedBadge key={wh.name} variant="outline" text={`${wh.name} (${wh.failure_policy || 'Fail'})`} className="font-mono text-[10px]" />}
        />
      ),
    },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[14%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (w) => formatDateTime(w.created_at) },
    { header: t('workloads.columns.actions'), headClassName: 'w-[12%] pr-4 text-right', cellClassName: 'pr-4 text-right', render: (w) => actionsCell(kind, w.name) },
  ];

  const loadDetail = (kind: GovernanceTab, name: string, ns?: string): Promise<GovernanceAnyDetail> => {
    if (kind === 'priorityclasses') return k8sResourcesApi.getPriorityClass(selectedClusterId, name);
    if (kind === 'runtimeclasses') return k8sResourcesApi.getRuntimeClass(selectedClusterId, name);
    if (kind === 'leases') return k8sResourcesApi.getLease(selectedClusterId, ns ?? '', name);
    if (kind === 'mutatingwebhooks') return k8sResourcesApi.getMutatingWebhook(selectedClusterId, name);
    return k8sResourcesApi.getValidatingWebhook(selectedClusterId, name);
  };

  const applyDetail = (kind: GovernanceTab, name: string, nextYaml: string, dryRun?: boolean): Promise<GovernanceAnyDetail> => {
    if (kind === 'priorityclasses') return k8sResourcesApi.applyPriorityClassYAML(selectedClusterId, name, nextYaml, dryRun);
    if (kind === 'runtimeclasses') return k8sResourcesApi.applyRuntimeClassYAML(selectedClusterId, name, nextYaml, dryRun);
    if (kind === 'mutatingwebhooks') return k8sResourcesApi.applyMutatingWebhookYAML(selectedClusterId, name, nextYaml, dryRun);
    if (kind === 'validatingwebhooks') return k8sResourcesApi.applyValidatingWebhookYAML(selectedClusterId, name, nextYaml, dryRun);
    return Promise.reject(new Error('Lease is read-only'));
  };

  const renderSummary = (detail: GovernanceAnyDetail) => {
    if (!inspectTarget) return null;
    if (inspectTarget.kind === 'priorityclasses') {
      const pc = detail as PriorityClassDetail;
      return (
        <div className="space-y-4">
          <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-3">
            <div><dt className="text-muted-foreground">{t('governance.pc.value', { defaultValue: 'Priority Value' })}</dt><dd className="mt-1 font-mono font-semibold">{pc.value}</dd></div>
            <div><dt className="text-muted-foreground">{t('governance.pc.preemption', { defaultValue: 'Preemption' })}</dt><dd className="mt-1 font-mono">{pc.preemption_policy || 'PreemptLowerPriority'}</dd></div>
            <div><dt className="text-muted-foreground">GlobalDefault</dt><dd className="mt-1">{pc.global_default ? t('rbac.audit.yes') : t('rbac.audit.no')}</dd></div>
            {pc.description && <div className="sm:col-span-3"><dt className="text-muted-foreground">{t('clusters.form.description')}</dt><dd className="mt-1">{pc.description}</dd></div>}
          </dl>
          <K8sLabelsSection title={t('namespaces.columns.labels')} map={pc.labels} />
          <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={pc.annotations} />
        </div>
      );
    }
    if (inspectTarget.kind === 'runtimeclasses') {
      const rc = detail as RuntimeClassDetail;
      return (
        <div className="space-y-4">
          <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-3">
            <div><dt className="text-muted-foreground">{t('governance.rc.handler', { defaultValue: 'Handler' })}</dt><dd className="mt-1 font-mono font-semibold">{rc.handler}</dd></div>
            <div><dt className="text-muted-foreground">Overhead CPU</dt><dd className="mt-1 font-mono">{rc.overhead_cpu || '—'}</dd></div>
            <div><dt className="text-muted-foreground">Overhead Memory</dt><dd className="mt-1 font-mono">{rc.overhead_memory || '—'}</dd></div>
          </dl>
          <K8sLabelsSection title="NodeSelector" map={rc.node_selector} />
          <K8sLabelsSection title={t('namespaces.columns.labels')} map={rc.labels} />
          <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={rc.annotations} />
        </div>
      );
    }
    if (inspectTarget.kind === 'leases') {
      const l = detail as LeaseDetail;
      return (
        <div className="space-y-4">
          <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-2">
            <div><dt className="text-muted-foreground">{t('governance.lease.holder', { defaultValue: 'Holder Identity' })}</dt><dd className="mt-1 font-mono font-semibold break-all">{l.holder_identity || '—'}</dd></div>
            <div><dt className="text-muted-foreground">{t('governance.lease.duration', { defaultValue: 'Duration (s)' })}</dt><dd className="mt-1 font-mono">{l.lease_duration_seconds ?? '—'}</dd></div>
            <div><dt className="text-muted-foreground">Acquire Time</dt><dd className="mt-1">{formatDateTime(l.acquire_time)}</dd></div>
            <div><dt className="text-muted-foreground">{t('governance.lease.renewTime', { defaultValue: 'Renew Time' })}</dt><dd className="mt-1">{formatDateTime(l.renew_time)}</dd></div>
          </dl>
          <K8sLabelsSection title={t('namespaces.columns.labels')} map={l.labels} />
          <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={l.annotations} />
        </div>
      );
    }
    const w = detail as WebhookConfigurationDetail;
    return (
      <div className="space-y-4">
        <div className="divide-y rounded-lg border text-xs">
          {w.webhooks.map((wh) => (
            <div key={wh.name} className="space-y-1 px-3 py-2.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-mono font-semibold">{wh.name}</span>
                <div className="flex flex-wrap gap-1">
                  {wh.failure_policy && <Badge variant="outline" className="text-[10px]">{wh.failure_policy}</Badge>}
                  {wh.side_effects && <Badge variant="secondary" className="text-[10px]">{wh.side_effects}</Badge>}
                </div>
              </div>
              <div className="font-mono text-[11px] text-muted-foreground">Client: {wh.client_config}</div>
              {wh.rules && wh.rules.length > 0 && (
                <div className="font-mono text-[11px] text-muted-foreground">Rules: {wh.rules.join(' | ')}</div>
              )}
            </div>
          ))}
        </div>
        <K8sLabelsSection title={t('namespaces.columns.labels')} map={w.labels} />
        <K8sAnnotationsSection title={t('namespaces.detail.annotations')} map={w.annotations} />
      </div>
    );
  };

  const rowKeyFn = (it: GovernanceAnyItem) => ('namespace' in it && it.namespace ? `${it.namespace}/${it.name}` : it.name);
  const emptyIcon = tab === 'leases'
    ? <Clock className="h-6 w-6 text-muted-foreground" />
    : tab === 'runtimeclasses'
      ? <Cpu className="h-6 w-6 text-muted-foreground" />
      : tab === 'priorityclasses'
        ? <Layers className="h-6 w-6 text-muted-foreground" />
        : tab.includes('webhook')
          ? <Webhook className="h-6 w-6 text-muted-foreground" />
          : <ShieldAlert className="h-6 w-6 text-muted-foreground" />;

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t('governance.cluster.title', { defaultValue: 'Scheduling & Admission Governance' })}
        description={t('governance.cluster.subtitle', { defaultValue: 'Manage PriorityClasses, RuntimeClasses, leader-election Leases, and Mutating/Validating WebhookConfigurations.' })}
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void refetch()} disabled={!selectedClusterId} />
            {isNamespaced ? (
              <ClusterNamespaceSelector
                clusters={clusters} namespaces={namespaces} selectedClusterId={selectedClusterId}
                selectedNamespace={selectedNamespace} namespacesLoading={namespacesLoading}
                onClusterChange={(id) => { setClusterId(id); setPage(1); }}
                onNamespaceChange={(ns) => { setNamespace(ns); setPage(1); }}
                onRefresh={() => void refetch()} refreshing={loading}
              />
            ) : (
              <ClusterOnlySelector
                clusters={clusters} selectedClusterId={selectedClusterId}
                onClusterChange={(id) => { setClusterId(id); setPage(1); }}
                onRefresh={() => void refetch()} refreshing={loading}
                ariaLabel={t('namespaces.selectCluster')} refreshLabel={t('rbac.refresh')}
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
        <div className="inline-flex flex-wrap items-center rounded-lg border bg-muted/40 p-1">
          {GOVERNANCE_TABS.map((tItem) => (
            <button
              key={tItem.id} type="button" onClick={() => setTab(tItem.id)}
              className={`rounded-md px-3 py-1.5 text-xs font-medium transition-colors ${tab === tItem.id ? 'bg-background text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}`}
            >
              {tItem.label}
            </button>
          ))}
        </div>
      )}

      <ErrorNotice error={error} retry={() => void refetch()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <Card className="overflow-hidden shadow-none">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b border-border/80 bg-card px-4 py-3.5">
            <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t('governance.cluster.searchPlaceholder', { defaultValue: 'Search resource name, handler, or holder...' })} />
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

          {tab === 'priorityclasses' && <K8sDataTable columns={pcCols} items={items as PriorityClassItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[900px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}
          {tab === 'runtimeclasses' && <K8sDataTable columns={rcCols} items={items as RuntimeClassItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[820px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}
          {tab === 'leases' && <K8sDataTable columns={leaseCols} items={items as LeaseItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[960px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}
          {tab === 'mutatingwebhooks' && <K8sDataTable columns={webhookCols('mutatingwebhooks')} items={items as WebhookConfigurationItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[900px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}
          {tab === 'validatingwebhooks' && <K8sDataTable columns={webhookCols('validatingwebhooks')} items={items as WebhookConfigurationItem[]} rowKey={rowKeyFn} loading={loading} selectable={canWrite} selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} minWidth="min-w-[900px] table-fixed" emptyIcon={emptyIcon} emptyTitle={t('k8sResources.emptyTitle')} emptyDescription={t('k8sResources.emptyDescription')} />}

          {total > 0 && (
            <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />
          )}
        </Card>
      )}

      <YamlDetailSheet<GovernanceAnyDetail>
        open={Boolean(inspectTarget)}
        loadKey={inspectTarget ? `${selectedClusterId}:${inspectTarget.kind}:${inspectTarget.namespace ?? ''}:${inspectTarget.name}` : ''}
        title={inspectTarget?.name ?? ''}
        description={inspectTarget?.namespace ? `${t('workloads.columns.namespace')}: ${inspectTarget.namespace}` : t('k8sResources.gatewayApi.clusterScoped')}
        resourceLabel={inspectTarget ? `${inspectTarget.kind}/${inspectTarget.name}` : undefined}
        canWrite={canWrite && inspectTarget?.kind !== 'leases'}
        onDiagnose={canUseAI && selectedClusterId && inspectTarget ? () => diagnoseGovernanceResource(inspectTarget.kind, inspectTarget.name, inspectTarget.namespace) : undefined}
        successMessage={inspectTarget ? t('workloads.detail.yamlApplied', { name: inspectTarget.name }) : undefined}
        load={() => loadDetail(inspectTarget?.kind ?? tab, inspectTarget?.name ?? '', inspectTarget?.namespace)}
        save={(nextYaml) => applyDetail(inspectTarget?.kind ?? tab, inspectTarget?.name ?? '', nextYaml)}
        onDryRun={canWrite && inspectTarget && inspectTarget.kind !== 'leases' ? async (nextYaml) => {
          await applyDetail(inspectTarget.kind, inspectTarget.name, nextYaml, true);
          return t('yamlEditor.dryRunSuccess', { defaultValue: 'Dry-run validation passed without errors.' });
        } : undefined}
        renderSummary={renderSummary}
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
            await deleteByKind(deleteTarget.kind, deleteTarget.name, deleteTarget.namespace);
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
