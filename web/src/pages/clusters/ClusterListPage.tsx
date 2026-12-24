import { useCallback, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { ListChecks, Plus, RefreshCw, Server } from 'lucide-react';
import { toast } from 'sonner';
import { clustersApi, type Cluster, type ClusterOverviewSummary } from '@/api/modules/clusters';
import { tasksApi } from '@/api/modules/tasks';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { invalidateClusterContextCache } from '@/hooks/use-cluster-namespace-context';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';
import { ROUTE_PATHS } from '@/config/paths';
import { buildClusterDiagnoseLaunch } from '@/lib/ai-diagnose';
import { calcUsagePercent, formatBytes, formatCPUMilli, formatDateTime, progressVariantForPercent } from '@/lib/format';
import { sortRequestKey, toSortParams, type TableSortState } from '@/lib/table-sort';
import { PageHeader } from '@/components/rbac/shared';
import { ClusterEnvBadge, ClusterKpiGrid, ClusterOnboardingCard } from '@/components/clusters/cluster-ui';
import { AutoRefreshControl, K8sDataTable, SearchInput, SelectFilter, type AutoRefreshInterval, type K8sColumn } from '@/components/k8s/K8sPrimitives';
import { Button } from '@/components/ui/button';
import { LabelWithTooltip } from '@/components/ui/info-tooltip';
import { TruncatedText } from '@/components/ui/truncated-tooltip';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { Card, CardContent } from '@/components/ui/card';
import { Progress } from '@/components/ui/progress';
import { StatusBadge } from '@/components/ui/status-badge';
import { EmptyState } from '@/components/ui/empty-state';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { ClusterActionMenu, ClusterDeleteDialog, ClusterEditDialog, ClusterImportSheet } from '@/components/resource-actions';

const emptySummary: ClusterOverviewSummary = {
  total_clusters: 0, ready_clusters: 0, abnormal_clusters: 0, disabled_clusters: 0,
  total_nodes: 0, ready_nodes: 0, total_pods: 0,
  cpu_capacity_milli: 0, cpu_allocatable_milli: 0, cpu_requested_milli: 0,
  memory_capacity_bytes: 0, memory_allocatable_bytes: 0, memory_requested_bytes: 0,
};

function UsageCell({ label, pct }: { label: string; pct: number }) {
  return (
    <div className="space-y-1">
      <div className="flex justify-between text-xs tabular-nums"><span>{label}</span><span className="text-muted-foreground">{pct}%</span></div>
      <Progress value={pct} variant={progressVariantForPercent(pct)} className="h-1.5" />
    </div>
  );
}

export default function ClusterListPage() {
  const { t, i18n } = useTranslation();
  const navigate = useNavigate();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'clusters.write');
  const canReadNamespaces = can(identity, 'namespaces.read');
  const canUseAI = can(identity, 'ai.use');

  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [envFilter, setEnvFilter] = useState('all');
  const [statusFilter, setStatusFilter] = useState('all');
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const [sheetOpen, setSheetOpen] = useState(false);
  const [sheetMode, setSheetMode] = useState<'create' | 'credential'>('create');
  const [credentialTarget, setCredentialTarget] = useState<Cluster | null>(null);
  const [editTarget, setEditTarget] = useState<Cluster | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<Cluster | null>(null);

  const fetcher = useCallback(
    () => clustersApi.list({
      page, page_size: pageSize, search: debouncedSearch.trim() || undefined,
      environment: envFilter === 'all' ? undefined : envFilter,
      status: statusFilter === 'all' ? undefined : statusFilter,
      ...toSortParams(sort),
    }),
    [page, pageSize, debouncedSearch, envFilter, statusFilter, sort],
  );
  const { data, loading, error, refetch } = useFetchData(fetcher, { requestKey: `${page}:${pageSize}:${debouncedSearch}:${envFilter}:${statusFilter}:${sortRequestKey(sort)}` });

  const items = data?.items ?? [];
  const total = data?.total ?? 0;
  const summary = data?.summary ?? emptySummary;
  const hasFilters = Boolean(search.trim()) || envFilter !== 'all' || statusFilter !== 'all';

  const openCreate = () => { setSheetMode('create'); setCredentialTarget(null); setSheetOpen(true); };
  const handleSyncCluster = async (c: Cluster) => {
    try {
      const synced = await clustersApi.sync(c.id);
      invalidateClusterContextCache();
      if (!synced.enabled || synced.status === 'unreachable') {
        toast.error(synced.status_message || t('clusters.toast.syncUnreachable', { defaultValue: 'Cluster is unreachable during sync' }));
      } else if (synced.status === 'degraded') {
        toast.warning(synced.status_message || t('clusters.toast.syncDegraded', { defaultValue: 'Cluster synchronized with degraded health' }));
      } else {
        toast.success(t('clusters.toast.synced'));
      }
      void refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };
  const handleAsyncSyncCluster = async (c: Cluster) => {
    try {
      const task = await tasksApi.submitClusterSync(c.id);
      toast.success(
        t('clusters.toast.asyncSyncSubmitted', { defaultValue: 'Async cluster sync task submitted ({{taskId}})', taskId: task.task_id }),
        {
          action: {
            label: t('k8sResources.applyYaml.viewTask', { defaultValue: 'View in Task Center' }),
            onClick: () => navigate(ROUTE_PATHS.TASKS),
          },
        },
      );
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };
  const runClusterOp = async (op: () => Promise<unknown>, toastKey: string) => {
    try {
      await op();
      invalidateClusterContextCache();
      toast.success(t(toastKey));
      void refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const columns: K8sColumn<Cluster>[] = [
    {
      header: <LabelWithTooltip label={t('clusters.columns.cluster')} tooltip={t('clusters.columns.clusterHelp')} />, headClassName: 'w-[17%]',
      render: (c) => (
        <div className="flex min-w-0 flex-col gap-0.5">
          <div className="flex min-w-0 items-center gap-2">
            <Link to={`${ROUTE_PATHS.CLUSTERS}/${c.id}`} className="truncate font-semibold text-primary hover:text-primary/80 hover:underline">{c.name}</Link>
            <ClusterEnvBadge environment={c.environment} />
          </div>
          <span className="truncate font-mono text-xs text-muted-foreground">{c.code}{c.region ? ` · ${c.region}` : ''}</span>
        </div>
      ),
    },
    {
      header: t('clusters.columns.status'), headClassName: 'w-[10%]',
      sortKey: 'status', sortValue: (c) => (c.enabled ? c.status : 'disabled'),
      render: (c) => {
        const eff = c.enabled ? c.status : 'disabled';
        return (
          <div className="flex flex-col items-start gap-1">
            <StatusBadge status={eff} dot label={t(`clusters.status.${eff}`)} />
            {c.enabled && c.api_latency_ms > 0 && eff !== 'unreachable' && (
              <TooltipProvider delayDuration={150}>
                <Tooltip>
                  <TooltipTrigger asChild>
                    <button type="button" aria-label={t('clusters.columns.apiLatencyTooltip', { ms: c.api_latency_ms })} className="cursor-help border-b border-dotted border-muted-foreground/50 text-[11px] text-muted-foreground tabular-nums transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring">
                      {c.api_latency_ms} ms
                    </button>
                  </TooltipTrigger>
                  <TooltipContent side="bottom" sideOffset={4}>{t('clusters.columns.apiLatencyTooltip', { ms: c.api_latency_ms })}</TooltipContent>
                </Tooltip>
              </TooltipProvider>
            )}
            {c.status_message && eff !== 'ready' && <TruncatedText text={c.status_message} className="text-[11px] text-muted-foreground" />}
          </div>
        );
      },
    },
    { header: t('clusters.columns.version'), headClassName: 'w-[11%]', cellClassName: 'truncate font-mono text-xs', sortKey: 'kubernetes_version', sortValue: (c) => c.kubernetes_version || '', render: (c) => c.kubernetes_version || '—' },
    { header: <LabelWithTooltip label={t('clusters.columns.nodes')} tooltip={t('clusters.columns.nodesHelp')} />, headClassName: 'w-[8%]', cellClassName: 'text-sm tabular-nums', render: (c) => `${c.node_ready_count} / ${c.node_count}` },
    { header: <LabelWithTooltip label={t('clusters.columns.cpu')} tooltip={t('clusters.columns.cpuHelp')} />, headClassName: 'w-[16%]', render: (c) => <UsageCell label={formatCPUMilli(c.cpu_requested_milli)} pct={calcUsagePercent(c.cpu_requested_milli, c.cpu_allocatable_milli)} /> },
    { header: <LabelWithTooltip label={t('clusters.columns.memory')} tooltip={t('clusters.columns.memoryHelp')} />, headClassName: 'w-[16%]', render: (c) => <UsageCell label={formatBytes(c.memory_requested_bytes)} pct={calcUsagePercent(c.memory_requested_bytes, c.memory_allocatable_bytes)} /> },
    { header: t('clusters.columns.lastSynced'), headClassName: 'w-[13%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', sortKey: 'last_synced_at', sortValue: (c) => c.last_synced_at || '', render: (c) => formatDateTime(c.last_synced_at) },
    {
      header: t('clusters.columns.actions'), headClassName: 'w-[9%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (c) => (
        <div className="inline-flex items-center justify-end gap-1">
          {c.enabled && (
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-8 w-8"
              title={t('clusters.actions.asyncSync', { defaultValue: 'Async Sync in Task Center' })}
              aria-label={t('clusters.actions.asyncSync', { defaultValue: 'Async Sync in Task Center' })}
              onClick={() => void handleAsyncSyncCluster(c)}
            >
              <ListChecks className="h-4 w-4" />
            </Button>
          )}
          <ClusterActionMenu
            cluster={c} canWrite={canWrite} canReadNamespaces={canReadNamespaces}
            onViewDetail={(x) => navigate(`${ROUTE_PATHS.CLUSTERS}/${x.id}`)}
            onOpenNamespaces={(x) => navigate(`${ROUTE_PATHS.NAMESPACES}?cluster=${x.id}`)}
            onDiagnose={canUseAI ? (x) => launchAiPrompt(buildClusterDiagnoseLaunch({ clusterId: x.id, clusterName: x.name, lang: i18n.language })) : undefined}
            onSync={(x) => void handleSyncCluster(x)}
            onEdit={setEditTarget}
            onRotateCredential={(x) => { setSheetMode('credential'); setCredentialTarget(x); setSheetOpen(true); }}
            onToggleEnabled={(x) => void runClusterOp(() => clustersApi.patch(x.id, { enabled: !x.enabled, version: x.version }), 'clusters.toast.updated')}
            onRemove={setDeleteTarget}
          />
        </div>
      ),
    },
  ];

  return (
    <div className="ui-page-stack">
      <PageHeader title={t('clusters.title')} description={t('clusters.subtitle')}>
        <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void refetch()} />
        <Button variant="outline" onClick={() => void refetch()} disabled={loading}>
          <RefreshCw className={`mr-1.5 h-4 w-4 ${loading ? 'animate-spin' : ''}`} />{t('common.actions.refresh')}
        </Button>
        {canWrite && <Button onClick={openCreate}><Plus className="mr-1.5 h-4 w-4" />{t('clusters.importBtn')}</Button>}
      </PageHeader>

      <ClusterKpiGrid summary={summary} />
      {error && <div className="rounded-md border border-destructive/40 bg-destructive/10 px-4 py-3 text-sm text-destructive">{error.message}</div>}

      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b bg-muted/15 p-4 sm:flex-row sm:items-center">
          <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t('clusters.searchPlaceholder')} className="flex-1" />
          <SelectFilter
            value={envFilter} onChange={(v) => { setEnvFilter(v); setPage(1); }} ariaLabel={t('clusters.allEnvironments')} width="w-full sm:w-44"
            options={[{ value: 'all', label: t('clusters.allEnvironments') }, ...(['prod', 'staging', 'test', 'dev'] as const).map((e) => ({ value: e, label: t(`clusters.env.${e}`) }))]}
          />
          <SelectFilter
            value={statusFilter} onChange={(v) => { setStatusFilter(v); setPage(1); }} ariaLabel={t('clusters.allStatuses')} width="w-full sm:w-44"
            options={[{ value: 'all', label: t('clusters.allStatuses') }, ...(['ready', 'degraded', 'unreachable', 'disabled', 'unknown'] as const).map((s) => ({ value: s, label: t(`clusters.status.${s}`) }))]}
          />
        </div>
        <CardContent className="p-0">
          {!loading && items.length === 0 ? (
            hasFilters
              ? <EmptyState icon={<Server className="h-6 w-6 text-muted-foreground" />} title={t('clusters.emptyTitle')} description={t('clusters.emptyDescription')} />
              : <ClusterOnboardingCard title={t('clusters.emptyTitle')} description={t('clusters.emptyDescription')} actionLabel={canWrite ? t('clusters.importBtn') : undefined} onAction={canWrite ? openCreate : undefined} />
          ) : (
            <K8sDataTable columns={columns} items={items} rowKey={(c) => c.id} loading={loading} minWidth="min-w-[1100px] table-fixed" sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} emptyIcon={<Server className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('clusters.emptyTitle')} emptyDescription={t('clusters.emptyDescription')} />
          )}
          {total > 0 && <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />}
        </CardContent>
      </Card>

      <ClusterImportSheet
        open={sheetOpen} mode={sheetMode} targetCluster={credentialTarget} onOpenChange={setSheetOpen}
        onTestConnection={(input) => clustersApi.testConnection(input)}
        onCreate={async (input) => { await clustersApi.create(input); invalidateClusterContextCache(); toast.success(t('clusters.toast.imported')); await refetch(); }}
        onRotateCredential={async (id, input) => { await clustersApi.updateCredential(id, input); invalidateClusterContextCache(); toast.success(t('clusters.toast.credentialUpdated')); await refetch(); }}
      />
      <ClusterEditDialog cluster={editTarget} open={Boolean(editTarget)} onOpenChange={(o) => !o && setEditTarget(null)} onSave={async (id, p) => { await clustersApi.patch(id, p); invalidateClusterContextCache(); toast.success(t('clusters.toast.updated')); await refetch(); }} />
      <ClusterDeleteDialog cluster={deleteTarget} open={Boolean(deleteTarget)} onOpenChange={(o) => !o && setDeleteTarget(null)} onConfirm={async (c) => { await clustersApi.remove(c.id, c.version); invalidateClusterContextCache(); toast.success(t('clusters.toast.removed')); await refetch(); }} />
    </div>
  );
}
