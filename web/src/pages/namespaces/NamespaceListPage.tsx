import { useCallback, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Box, Eye, FolderGit2, Layers, Network, Pencil, Plus, RefreshCw, SlidersHorizontal, Sparkles, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import { namespacesApi, type ClusterNamespace } from '@/api/modules/namespaces';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { invalidateClusterContextCache, useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';
import { ROUTE_PATHS } from '@/config/paths';
import { buildNamespaceDiagnoseLaunch } from '@/lib/ai-diagnose';
import { calcUsagePercent, formatBytes, formatCPUMilli, formatDateTime, progressVariantForPercent } from '@/lib/format';
import { sortRequestKey, toSortParams, type TableSortState } from '@/lib/table-sort';
import { PageHeader } from '@/components/rbac/shared';
import { ClusterOnboardingCard } from '@/components/clusters/cluster-ui';
import { useHasGlobalScopeBar } from '@/components/clusters/TopNavScopeContext';
import { K8sLabelsCell } from '@/components/clusters/K8sLabelsCell';
import { AutoRefreshControl, K8sDataTable, SearchInput, SelectFilter, type AutoRefreshInterval, type K8sColumn } from '@/components/k8s/K8sPrimitives';
import { LabelWithTooltip } from '@/components/ui/info-tooltip';
import { TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent } from '@/components/ui/card';
import { Progress } from '@/components/ui/progress';
import { Switch } from '@/components/ui/switch';
import { Label } from '@/components/ui/label';
import { StatusBadge } from '@/components/ui/status-badge';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { ActionMenu, ActionMenuItem, ActionMenuSeparator } from '@/components/ActionMenu';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';
import { NamespaceDeleteDialog, NamespaceDetailSheet, NamespaceFormSheet, NamespaceQuotaSheet } from '@/components/resource-actions';

function QuotaCell({
  configured,
  reqUsed,
  reqHard,
  limUsed,
  limHard,
  fmt,
  unlimitedLabel,
}: {
  configured: boolean;
  reqUsed: number;
  reqHard: number;
  limUsed: number;
  limHard: number;
  fmt: (n: number) => string;
  unlimitedLabel: string;
}) {
  const hasReq = configured && reqHard > 0;
  const hasLim = configured && limHard > 0;
  if (!hasReq && !hasLim) {
    return <span className="text-xs text-muted-foreground">{unlimitedLabel}</span>;
  }
  const primaryUsed = hasReq ? reqUsed : limUsed;
  const primaryHard = hasReq ? reqHard : limHard;
  const pct = calcUsagePercent(primaryUsed, primaryHard);
  return (
    <div className="space-y-1 text-xs">
      <div className="flex items-baseline justify-between gap-1 font-mono">
        <span>
          {!hasReq && <span className="mr-1 text-[10px] text-muted-foreground">Lim</span>}
          {fmt(primaryUsed)}
        </span>
        <span className="text-muted-foreground">/ {fmt(primaryHard)}</span>
      </div>
      <Progress value={pct} variant={progressVariantForPercent(pct)} className="h-1.5" />
      {hasReq && hasLim && (
        <div className="font-mono text-[10px] text-muted-foreground">
          Lim: {fmt(limUsed)} / {fmt(limHard)}
        </div>
      )}
    </div>
  );
}

export default function NamespaceListPage() {
  const { t, i18n } = useTranslation();
  const navigate = useNavigate();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const hasGlobalScopeBar = useHasGlobalScopeBar();
  const canWrite = can(identity, 'namespaces.write');
  const canReadWorkloads = can(identity, 'workloads.read');
  const canReadResources = can(identity, 'resources.read');
  const canUseAI = can(identity, 'ai.use');

  const {
    clusters,
    clustersLoaded,
    clustersError,
    selectedClusterId,
    setClusterId,
  } = useClusterNamespaceContext({ loadNamespaces: false });

  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [statusFilter, setStatusFilter] = useState('all');
  const [hideSystem, setHideSystem] = useState(false);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const [formOpen, setFormOpen] = useState(false);
  const [formMode, setFormMode] = useState<'create' | 'edit'>('create');
  const [editTarget, setEditTarget] = useState<ClusterNamespace | null>(null);
  const [quotaTargetName, setQuotaTargetName] = useState<string | null>(null);
  const [detailTargetName, setDetailTargetName] = useState<string | null>(null);
  const [deleteTargetName, setDeleteTargetName] = useState<string | null>(null);

  const handleClusterSwitch = (nextId: string) => {
    setPage(1);
    setClusterId(nextId);
  };

  const nsFetcher = useCallback(async () => {
    if (!selectedClusterId) return { items: [] as ClusterNamespace[], total: 0, page: 1, page_size: pageSize };
    return namespacesApi.list(selectedClusterId, {
      page,
      page_size: pageSize,
      search: debouncedSearch.trim() || undefined,
      status: statusFilter === 'all' ? undefined : statusFilter,
      hide_system: hideSystem || undefined,
      ...toSortParams(sort),
    });
  }, [selectedClusterId, page, pageSize, debouncedSearch, statusFilter, hideSystem, sort]);

  const { data: nsData, loading: nsLoading, error: nsError, refetch: refetchNamespaces } = useFetchData(nsFetcher, {
    requestKey: `${selectedClusterId}:${page}:${pageSize}:${debouncedSearch}:${statusFilter}:${hideSystem}:${sortRequestKey(sort)}`,
  });

  if (clustersLoaded && clusters.length === 0 && !clustersError) {
    return (
      <div className="ui-page-stack">
        <PageHeader title={t('namespaces.title')} description={t('namespaces.subtitle')} />
        <Card><CardContent className="p-0"><ClusterOnboardingCard title={t('namespaces.noClustersTitle')} description={t('namespaces.noClustersDesc')} actionLabel={t('namespaces.goClusters')} onAction={() => navigate(ROUTE_PATHS.CLUSTERS)} /></CardContent></Card>
      </div>
    );
  }

  const items = nsData?.items ?? [];
  const total = nsData?.total ?? 0;
  const activeError = nsError ?? (clustersError ? new Error(clustersError) : null);
  const loading = !clustersLoaded || nsLoading;
  const unlimited = t('namespaces.unlimited');
  const goNs = (path: string, ns: string) => navigate(`${path}?cluster=${selectedClusterId}&namespace=${encodeURIComponent(ns)}`);

  const columns: K8sColumn<ClusterNamespace>[] = [
    {
      header: <LabelWithTooltip label={t('namespaces.columns.name')} tooltip={t('namespaces.columns.nameHelp')} />, headClassName: 'min-w-[200px]',
      render: (ns) => (
        <>
          <button type="button" onClick={() => setDetailTargetName(ns.name)} className="cursor-pointer text-left font-mono font-medium text-primary hover:text-primary/80 hover:underline">{ns.name}</button>
          {(ns.display_name || ns.description) && <TruncatedText text={[ns.display_name, ns.description].filter(Boolean).join(' · ')} className="mt-0.5 max-w-[260px] text-xs text-muted-foreground" />}
        </>
      ),
    },
    {
      header: t('namespaces.columns.status'), headClassName: 'min-w-[116px]',
      sortKey: 'status', sortValue: (ns) => ns.status,
      render: (ns) => {
        const s = ns.status.toLowerCase();
        return (
          <div className="flex flex-wrap items-center gap-1.5">
            <StatusBadge status={s} dot label={t(`namespaces.status.${s}`, { defaultValue: ns.status })} />
            {ns.is_system && <Badge variant="secondary" className="text-[10px]">{t('namespaces.systemBadge')}</Badge>}
          </div>
        );
      },
    },
    {
      header: <LabelWithTooltip label={t('namespaces.columns.cpuQuota')} tooltip={t('namespaces.columns.cpuQuotaHelp')} />, headClassName: 'w-44', cellClassName: 'w-44',
      render: (ns) => (
        <QuotaCell
          configured={ns.quota_usage.configured}
          reqUsed={ns.quota_usage.cpu_request_used_milli}
          reqHard={ns.quota_usage.cpu_request_hard_milli}
          limUsed={ns.quota_usage.cpu_limit_used_milli}
          limHard={ns.quota_usage.cpu_limit_hard_milli}
          fmt={formatCPUMilli}
          unlimitedLabel={unlimited}
        />
      ),
    },
    {
      header: <LabelWithTooltip label={t('namespaces.columns.memQuota')} tooltip={t('namespaces.columns.memQuotaHelp')} />, headClassName: 'w-44', cellClassName: 'w-44',
      render: (ns) => (
        <QuotaCell
          configured={ns.quota_usage.configured}
          reqUsed={ns.quota_usage.memory_request_used_bytes}
          reqHard={ns.quota_usage.memory_request_hard_bytes}
          limUsed={ns.quota_usage.memory_limit_used_bytes}
          limHard={ns.quota_usage.memory_limit_hard_bytes}
          fmt={formatBytes}
          unlimitedLabel={unlimited}
        />
      ),
    },
    { header: <LabelWithTooltip label={t('namespaces.columns.podsQuota')} tooltip={t('namespaces.columns.podsQuotaHelp')} />, headClassName: 'w-24', cellClassName: 'w-24 text-xs', render: (ns) => ns.quota_usage.configured && ns.quota_usage.pods_hard > 0 ? <span>{ns.quota_usage.pods_used} / {ns.quota_usage.pods_hard}</span> : <span className="text-muted-foreground">—</span> },
    {
      header: t('namespaces.detail.creator'), headClassName: 'w-28', cellClassName: 'w-28 truncate text-xs text-muted-foreground',
      sortKey: 'creator', sortValue: (ns) => ns.creator || '',
      render: (ns) => ns.creator || '—',
    },
    { header: <LabelWithTooltip label={t('namespaces.columns.labels')} tooltip={t('namespaces.columns.labelsHelp')} />, headClassName: 'w-[280px] max-w-[300px]', cellClassName: 'w-[280px] max-w-[300px]', render: (ns) => <K8sLabelsCell labels={ns.labels} maxVisible={2} /> },
    {
      header: t('namespaces.columns.createdAt'), headClassName: 'w-44', cellClassName: 'w-44 whitespace-nowrap text-xs text-muted-foreground',
      sortKey: 'created_at', sortValue: (ns) => ns.created_at || '',
      render: (ns) => formatDateTime(ns.created_at),
    },
    {
      header: t('namespaces.columns.actions'), headClassName: 'w-16 pr-4 text-right', cellClassName: 'w-16 pr-4 text-right',
      render: (ns) => (
        <ActionMenu ariaLabel={t('rbac.moreActions', { name: ns.name })} contentClassName="w-48">
          <ActionMenuItem icon={<Eye className="h-4 w-4" />} onClick={() => setDetailTargetName(ns.name)}>{t('namespaces.actions.viewDetail')}</ActionMenuItem>
          {canReadWorkloads && (
            <>
              <ActionMenuItem icon={<Layers className="h-4 w-4" />} onClick={() => goNs(ROUTE_PATHS.WORKLOADS, ns.name)}>{t('namespaces.actions.viewWorkloads')}</ActionMenuItem>
              <ActionMenuItem icon={<Box className="h-4 w-4" />} onClick={() => goNs(ROUTE_PATHS.PODS, ns.name)}>{t('namespaces.actions.viewPods')}</ActionMenuItem>
            </>
          )}
          {canReadResources && <ActionMenuItem icon={<Network className="h-4 w-4" />} onClick={() => goNs(ROUTE_PATHS.RESOURCES, ns.name)}>{t('namespaces.actions.viewResources')}</ActionMenuItem>}
          {canUseAI && selectedClusterId && (
            <ActionMenuItem icon={<Sparkles className="h-4 w-4 text-indigo-500" />} onClick={() => launchAiPrompt(buildNamespaceDiagnoseLaunch({ clusterId: selectedClusterId, namespace: ns.name, lang: i18n.language }))}>
              {t('ai.aiDiagnose')}
            </ActionMenuItem>
          )}
          {canWrite && (
            <>
              <ActionMenuSeparator />
              <ActionMenuItem icon={<Pencil className="h-4 w-4" />} onClick={() => { setFormMode('edit'); setEditTarget(ns); setFormOpen(true); }}>{t('namespaces.actions.editMeta')}</ActionMenuItem>
              <ActionMenuItem icon={<SlidersHorizontal className="h-4 w-4" />} onClick={() => setQuotaTargetName(ns.name)}>{t('namespaces.actions.configureQuota')}</ActionMenuItem>
              <ActionMenuSeparator />
              <ActionMenuItem disabled={ns.is_system} title={ns.is_system ? t('namespaces.actions.protectedTooltip') : undefined} variant="destructive" icon={<Trash2 className="h-4 w-4" />} onClick={() => !ns.is_system && setDeleteTargetName(ns.name)}>
                {t('namespaces.actions.delete')}
              </ActionMenuItem>
            </>
          )}
        </ActionMenu>
      ),
    },
  ];

  return (
    <div className="ui-page-stack">
      <PageHeader title={t('namespaces.title')} description={t('namespaces.subtitle')}>
        <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void refetchNamespaces()} />
        {!hasGlobalScopeBar && (
          <div className="w-60">
            <Select value={selectedClusterId} onValueChange={handleClusterSwitch}>
              <SelectTrigger aria-label={t('namespaces.selectCluster')} className="bg-background"><SelectValue placeholder={t('namespaces.selectCluster')} /></SelectTrigger>
              <SelectContent>{clusters.map((c) => <SelectItem key={c.id} value={c.id}>{c.name} ({c.code} · {t(`clusters.status.${c.status}`)})</SelectItem>)}</SelectContent>
            </Select>
          </div>
        )}
        <Button variant="outline" onClick={() => void refetchNamespaces()} disabled={loading}>
          <RefreshCw className={`mr-1.5 h-4 w-4 ${loading ? 'animate-spin' : ''}`} />{t('common.actions.refresh')}
        </Button>
        {canWrite && (
          <Button disabled={!selectedClusterId} onClick={() => { setFormMode('create'); setEditTarget(null); setFormOpen(true); }}>
            <Plus className="mr-1.5 h-4 w-4" />{t('namespaces.createBtn')}
          </Button>
        )}
      </PageHeader>

      {activeError && <div className="rounded-md border border-destructive/40 bg-destructive/10 px-4 py-3 text-sm text-destructive">{activeError.message}</div>}

      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b bg-muted/15 p-4 sm:flex-row sm:items-center sm:justify-between">
          <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t('namespaces.searchPlaceholder')} className="flex-1" />
          <SelectFilter
            value={statusFilter}
            onChange={(v) => { setStatusFilter(v); setPage(1); }}
            ariaLabel={t('clusters.allStatuses')}
            width="w-full sm:w-40"
            options={[
              { value: 'all', label: t('clusters.allStatuses') },
              { value: 'Active', label: t('namespaces.status.active') },
              { value: 'Terminating', label: t('namespaces.status.terminating') },
            ]}
          />
          <div className="flex items-center gap-2">
            <Switch id="hide-system-ns" checked={hideSystem} onCheckedChange={(c) => { setHideSystem(c); setPage(1); }} />
            <Label htmlFor="hide-system-ns" className="cursor-pointer text-xs font-normal">{t('namespaces.hideSystem')}</Label>
          </div>
        </div>
        <CardContent className="p-0">
          <K8sDataTable columns={columns} items={items} rowKey={(ns) => ns.name} loading={loading} minWidth="min-w-[1060px]" dimOnLoading sort={sort} onSortChange={(next) => { setSort(next); setPage(1); }} emptyIcon={<FolderGit2 className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('namespaces.emptyTitle')} emptyDescription={t('namespaces.emptyDescription')} />
          {total > 0 && <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />}
        </CardContent>
      </Card>

      <NamespaceFormSheet
        open={formOpen} mode={formMode} target={editTarget} onOpenChange={setFormOpen}
        onCreate={async (d) => {
          await namespacesApi.create(selectedClusterId, d);
          invalidateClusterContextCache(selectedClusterId);
          toast.success(t('namespaces.toast.created'));
          await refetchNamespaces();
        }}
        onPatch={async (n, d) => {
          await namespacesApi.patch(selectedClusterId, n, d);
          invalidateClusterContextCache(selectedClusterId);
          toast.success(t('namespaces.toast.updated'));
          await refetchNamespaces();
        }}
      />
      <NamespaceQuotaSheet
        clusterId={selectedClusterId}
        namespaceName={quotaTargetName}
        open={Boolean(quotaTargetName)}
        onOpenChange={(o) => !o && setQuotaTargetName(null)}
        onSave={async (n, cfg) => {
          await namespacesApi.updateQuota(selectedClusterId, n, cfg);
          invalidateClusterContextCache(selectedClusterId);
          toast.success(t('namespaces.toast.quotaSaved'));
          await refetchNamespaces();
        }}
      />
      <NamespaceDetailSheet
        clusterId={selectedClusterId}
        namespaceName={detailTargetName}
        open={Boolean(detailTargetName)}
        onOpenChange={(o) => !o && setDetailTargetName(null)}
        onUpdated={() => { invalidateClusterContextCache(selectedClusterId); void refetchNamespaces(); }}
        onNavigate={(path) => navigate(path)}
      />
      <NamespaceDeleteDialog
        namespaceName={deleteTargetName}
        open={Boolean(deleteTargetName)}
        onOpenChange={(o) => !o && setDeleteTargetName(null)}
        onConfirm={async (n) => {
          await namespacesApi.remove(selectedClusterId, n);
          invalidateClusterContextCache(selectedClusterId);
          toast.success(t('namespaces.toast.deleted'));
          await refetchNamespaces();
        }}
      />
    </div>
  );
}
