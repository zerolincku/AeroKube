import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router-dom';
import { Activity, Box, Eye, Network, SquareTerminal, Terminal, Trash2, X } from 'lucide-react';
import { toast } from 'sonner';
import { k8sResourcesApi, type K8sEventItem, type PodItem, type PodMetricsSnapshot, type PodUsageMetric } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { formatBytes, formatCPUMilli, formatDateTime } from '@/lib/format';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ClusterNamespaceSelector, NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';
import { PodDetailSheet, type PodDetailTab } from '@/components/resource-actions/PodDetailSheet';
import { PodWebTerminalModal } from '@/components/resource-actions/PodWebTerminalModal';
import {
  ConfirmDeleteDialog, K8sDataTable, SearchInput, SelectFilter, TopologyDialog, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Card } from '@/components/ui/card';
import { StatusBadge } from '@/components/ui/status-badge';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { ActionMenu, ActionMenuItem, ActionMenuSeparator } from '@/components/ActionMenu';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

const POD_STATUSES = ['Running', 'Pending', 'Terminating', 'CrashLoopBackOff', 'ImagePullBackOff', 'Succeeded', 'Failed'] as const;

function PodMetricCell({ pod, liveMetric }: { pod: PodItem; liveMetric?: PodUsageMetric }) {
  const { t } = useTranslation();
  const fmtReqLim = (req?: number, lim?: number, fmt?: (n: number) => string) =>
    `${req ? fmt!(req) : t('metrics.tooltip.unset')} / ${lim ? fmt!(lim) : t('metrics.tooltip.unlimited')}`;

  return (
    <TooltipProvider delayDuration={150}>
      <Tooltip>
        <TooltipTrigger asChild>
          {liveMetric ? (
            <div className="inline-block cursor-help space-y-0.5">
              <div className="text-emerald-600 dark:text-emerald-400">{formatCPUMilli(liveMetric.cpu_milli)}</div>
              <div className="text-muted-foreground">{formatBytes(liveMetric.memory_bytes)}</div>
            </div>
          ) : (
            <span className="cursor-help text-muted-foreground">—</span>
          )}
        </TooltipTrigger>
        <TooltipContent side="top" align="start" className="w-72 space-y-2 p-3 text-xs">
          <div className="font-semibold">{t('metrics.tooltip.podTitle')}</div>
          <div className="space-y-1.5 font-mono text-[11px]">
            <div className="space-y-0.5">
              <div className="flex items-center justify-between gap-3">
                <span className="font-semibold">CPU</span>
                {liveMetric && <span className="font-semibold">{t('metrics.liveLabel')} {formatCPUMilli(liveMetric.cpu_milli)}</span>}
              </div>
              <div className="flex items-center justify-between gap-3 opacity-85">
                <span>Request / Limit</span><span>{fmtReqLim(pod.cpu_request_milli, pod.cpu_limit_milli, formatCPUMilli)}</span>
              </div>
            </div>
            <div className="space-y-0.5 border-t border-background/20 pt-1.5">
              <div className="flex items-center justify-between gap-3">
                <span className="font-semibold">Memory</span>
                {liveMetric && <span className="font-semibold">{t('metrics.liveLabel')} {formatBytes(liveMetric.memory_bytes)}</span>}
              </div>
              <div className="flex items-center justify-between gap-3 opacity-85">
                <span>Request / Limit</span><span>{fmtReqLim(pod.memory_request_bytes, pod.memory_limit_bytes, formatBytes)}</span>
              </div>
            </div>
          </div>
          {liveMetric?.containers && liveMetric.containers.length > 0 && (
            <div className="space-y-1 border-t border-background/20 pt-1.5">
              <div className="text-[11px] font-medium opacity-80">{t('metrics.tooltip.podContainers')}</div>
              <div className="space-y-1 font-mono text-[11px]">
                {liveMetric.containers.map((c) => {
                  const spec = pod.containers.find((pc) => !pc.init && pc.name === c.name);
                  return (
                    <div key={c.name} className="space-y-0.5">
                      <div className="flex items-center justify-between gap-2">
                        <span className="truncate font-medium opacity-90">{c.name}</span>
                        <span className="shrink-0">{formatCPUMilli(c.cpu_milli)} · {formatBytes(c.memory_bytes)}</span>
                      </div>
                      {spec && (spec.cpu_request_milli || spec.cpu_limit_milli || spec.memory_request_bytes || spec.memory_limit_bytes) ? (
                        <div className="flex items-center justify-between gap-2 text-[10px] opacity-70">
                          <span>Req / Lim</span>
                          <span>
                            {spec.cpu_request_milli ? formatCPUMilli(spec.cpu_request_milli) : '—'}/{spec.cpu_limit_milli ? formatCPUMilli(spec.cpu_limit_milli) : '∞'}
                            {' · '}
                            {spec.memory_request_bytes ? formatBytes(spec.memory_request_bytes) : '—'}/{spec.memory_limit_bytes ? formatBytes(spec.memory_limit_bytes) : '∞'}
                          </span>
                        </div>
                      ) : null}
                    </div>
                  );
                })}
              </div>
            </div>
          )}
          {liveMetric?.timestamp && (
            <div className="border-t border-background/20 pt-1.5 text-[10px] opacity-75">
              {t('metrics.tooltip.sampledAt', { time: formatDateTime(liveMetric.timestamp) })}
            </div>
          )}
        </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  );
}

export default function PodListPage() {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const canWrite = can(identity, 'workloads.write');
  const canExec = can(identity, 'pods.exec');
  const [searchParams, setSearchParams] = useSearchParams();
  const labelSelector = searchParams.get('label_selector') ?? '';
  const nodeFilter = searchParams.get('node') ?? '';
  const initialView = searchParams.get('view') === 'events' ? 'events' : 'pods';

  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const [view, setView] = useState<'pods' | 'events'>(initialView);
  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [statusFilter, setStatusFilter] = useState('all');
  const [eventTypeFilter, setEventTypeFilter] = useState('all');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(initialView === 'events' ? 50 : 20);
  const [inspectPod, setInspectPod] = useState<{ name: string; namespace: string; tab: PodDetailTab } | null>(null);
  const [topologyTarget, setTopologyTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [terminalPod, setTerminalPod] = useState<PodItem | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [deleting, setDeleting] = useState(false);

  const clearParam = (key: string) => {
    const next = new URLSearchParams(searchParams);
    next.delete(key);
    setSearchParams(next);
    setPage(1);
  };

  const fetchPodOrEvents = useCallback(async () => {
    const emptyMetrics: PodMetricsSnapshot = { available: false, items: {} };
    if (!selectedClusterId || !selectedNamespace) return { pods: [] as PodItem[], events: [] as K8sEventItem[], total: 0, podMetrics: emptyMetrics };
    if (view === 'pods') {
      const [res, metricsRes] = await Promise.all([
        k8sResourcesApi.listPods(selectedClusterId, selectedNamespace, {
          page, page_size: pageSize, search: debouncedSearch.trim() || undefined,
          status: statusFilter === 'all' ? undefined : statusFilter,
          node: nodeFilter || undefined, label_selector: labelSelector || undefined,
        }),
        k8sResourcesApi.getPodMetrics(selectedClusterId, selectedNamespace).catch(() => emptyMetrics),
      ]);
      return { pods: res.items, events: [] as K8sEventItem[], total: res.total, podMetrics: metricsRes };
    }
    const res = await k8sResourcesApi.listEvents(selectedClusterId, selectedNamespace, {
      page, page_size: pageSize, type: eventTypeFilter === 'all' ? undefined : eventTypeFilter, search: debouncedSearch.trim() || undefined,
    });
    return { pods: [] as PodItem[], events: res.items, total: res.total, podMetrics: emptyMetrics };
  }, [selectedClusterId, selectedNamespace, view, page, pageSize, debouncedSearch, statusFilter, eventTypeFilter, nodeFilter, labelSelector]);

  const { data: pageData, loading, error, refetch: loadData, mutate } = useFetchData(fetchPodOrEvents, {
    requestKey: `${selectedClusterId}:${selectedNamespace}:${view}:${page}:${pageSize}:${debouncedSearch}:${statusFilter}:${eventTypeFilter}:${nodeFilter}:${labelSelector}`,
  });

  const pods = pageData?.pods ?? [];
  const events = pageData?.events ?? [];
  const total = pageData?.total ?? 0;
  const podMetrics = pageData?.podMetrics;
  const showPodMetrics = Boolean(podMetrics?.available);

  const podCols: K8sColumn<PodItem>[] = [
    {
      header: t('pods.columns.name'), headClassName: 'w-[20%]',
      render: (pod) => (
        <>
          <TruncatedText text={pod.name} mono onClick={() => setInspectPod({ name: pod.name, namespace: pod.namespace, tab: 'info' })} className="font-medium hover:text-primary hover:underline" />
          {pod.owner_kind && pod.owner_name && <TruncatedText text={`${pod.owner_kind}/${pod.owner_name}`} mono className="mt-0.5 text-[11px] text-muted-foreground" />}
        </>
      ),
    },
    { header: t('pods.columns.namespace'), headClassName: 'w-[12%]', render: (p) => <TruncatedBadge variant="secondary" text={p.namespace} className="font-mono text-[11px] font-normal" /> },
    {
      header: t('pods.columns.status'), headClassName: 'w-[12%]',
      render: (p) => { const s = p.status.toLowerCase(); return <StatusBadge status={s} dot label={t(`pods.status.${s}`, { defaultValue: p.status })} />; },
    },
    { header: t('pods.columns.ready'), headClassName: 'w-[8%]', cellClassName: 'font-mono text-xs', render: (p) => `${p.ready_containers} / ${p.total_containers}` },
    { header: t('pods.columns.restarts'), headClassName: 'w-[6%]', cellClassName: 'font-mono text-xs', render: (p) => <span className={p.restarts > 0 ? 'font-semibold text-amber-600 dark:text-amber-400' : ''}>{p.restarts}</span> },
    ...(showPodMetrics ? [{ header: t('metrics.cpuMemColumn'), headClassName: 'w-[12%]', cellClassName: 'font-mono text-[11px]', render: (p: PodItem) => <PodMetricCell pod={p} liveMetric={podMetrics?.items[`${p.namespace}/${p.name}`]} /> }] : []),
    { header: t('pods.columns.podIP'), headClassName: 'w-[11%]', cellClassName: 'truncate font-mono text-xs text-muted-foreground', render: (p) => p.pod_ip || '—' },
    { header: t('pods.columns.node'), headClassName: 'w-[11%]', cellClassName: 'text-xs text-muted-foreground', render: (p) => <TruncatedText text={p.node_name || '—'} mono /> },
    { header: t('pods.columns.createdAt'), headClassName: 'w-[12%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (p) => formatDateTime(p.created_at) },
    {
      header: t('pods.columns.actions'), headClassName: 'w-[6%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (pod) => (
        <ActionMenu ariaLabel={t('rbac.moreActions', { name: pod.name })}>
          <ActionMenuItem icon={<Terminal className="h-4 w-4" />} onClick={() => setInspectPod({ name: pod.name, namespace: pod.namespace, tab: 'logs' })}>{t('pods.actions.logs')}</ActionMenuItem>
          {canExec && <ActionMenuItem icon={<SquareTerminal className="h-4 w-4" />} onClick={() => setTerminalPod(pod)}>{t('pods.actions.terminal')}</ActionMenuItem>}
          <ActionMenuItem icon={<Activity className="h-4 w-4" />} onClick={() => setInspectPod({ name: pod.name, namespace: pod.namespace, tab: 'events' })}>{t('pods.actions.events')}</ActionMenuItem>
          <ActionMenuItem icon={<Eye className="h-4 w-4" />} onClick={() => setInspectPod({ name: pod.name, namespace: pod.namespace, tab: 'info' })}>{t('pods.actions.detail')}</ActionMenuItem>
          <ActionMenuItem icon={<Network className="h-4 w-4" />} onClick={() => setTopologyTarget({ name: pod.name, namespace: pod.namespace })}>{t('workloads.detail.tabTopology')}</ActionMenuItem>
          {canWrite && (
            <>
              <ActionMenuSeparator />
              <ActionMenuItem variant="destructive" icon={<Trash2 className="h-4 w-4" />} onClick={() => setDeleteTarget({ name: pod.name, namespace: pod.namespace })}>{t('pods.actions.delete')}</ActionMenuItem>
            </>
          )}
        </ActionMenu>
      ),
    },
  ];

  const eventCols: K8sColumn<K8sEventItem>[] = [
    { header: t('pods.eventColumns.type'), headClassName: 'w-[9%]', render: (ev) => <StatusBadge status={ev.type.toLowerCase()} dot label={ev.type} /> },
    { header: t('pods.eventColumns.namespace'), headClassName: 'w-[11%]', render: (ev) => <TruncatedBadge variant="secondary" text={ev.namespace} className="font-mono text-[11px] font-normal" /> },
    {
      header: t('pods.eventColumns.reason'), headClassName: 'w-[20%]',
      render: (ev) => (<><div className="truncate font-mono text-xs font-semibold">{ev.reason}</div><div className="mt-0.5 truncate font-mono text-[11px] text-muted-foreground">{ev.involved_kind}/{ev.involved_name}</div></>),
    },
    { header: t('pods.eventColumns.message'), headClassName: 'w-[30%]', cellClassName: 'text-xs leading-relaxed whitespace-normal', render: (ev) => ev.message },
    { header: t('pods.eventColumns.count'), headClassName: 'w-[6%]', cellClassName: 'font-mono text-xs', render: (ev) => `×${ev.count}` },
    { header: t('pods.eventColumns.source'), headClassName: 'w-[11%]', cellClassName: 'truncate font-mono text-xs text-muted-foreground', render: (ev) => ev.source || '—' },
    { header: t('pods.eventColumns.lastSeen'), headClassName: 'w-[13%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (ev) => formatDateTime(ev.last_seen) },
  ];

  return (
    <div className="ui-page-stack">
      <PageHeader title={t('pods.title')} description={t('pods.subtitle')}>
        {clusters.length > 0 && (
          <ClusterNamespaceSelector
            clusters={clusters} namespaces={namespaces} selectedClusterId={selectedClusterId}
            selectedNamespace={selectedNamespace} namespacesLoading={namespacesLoading}
            onClusterChange={(id) => { setClusterId(id); setPage(1); }}
            onNamespaceChange={(ns) => { setNamespace(ns); setPage(1); }}
            onRefresh={() => void loadData()} refreshing={loading}
          />
        )}
      </PageHeader>

      <ErrorNotice error={error} retry={() => void loadData()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <Card className="overflow-hidden">
          <div className="flex flex-col gap-3 border-b bg-muted/20 p-4 lg:flex-row lg:items-center lg:justify-between">
            <div className="flex min-w-0 flex-1 flex-wrap items-center gap-3">
              <Tabs value={view} onValueChange={(next) => { setView(next as 'pods' | 'events'); setPage(1); }}>
                <TabsList>
                  <TabsTrigger value="pods">{t('pods.viewPods')}</TabsTrigger>
                  <TabsTrigger value="events">{t('pods.viewEvents')}</TabsTrigger>
                </TabsList>
              </Tabs>
              {nodeFilter && view === 'pods' && (
                <Badge variant="secondary" className="max-w-full gap-1.5 font-mono text-xs sm:max-w-[260px]">
                  <span className="truncate" title={nodeFilter}>{t('pods.nodeFilter', { node: nodeFilter })}</span>
                  <button type="button" aria-label={t('pods.clearFilter')} onClick={() => clearParam('node')} className="shrink-0 rounded-full p-0.5 hover:bg-muted"><X className="h-3 w-3" /></button>
                </Badge>
              )}
              {labelSelector && view === 'pods' && (
                <TooltipProvider delayDuration={150}>
                  <Tooltip>
                    <TooltipTrigger asChild>
                      <Badge variant="secondary" className="max-w-full cursor-help gap-1.5 font-mono text-xs sm:max-w-[360px]">
                        <span className="truncate">{t('pods.selectorFilter', { selector: labelSelector })}</span>
                        <button type="button" aria-label={t('pods.clearFilter')} onClick={() => clearParam('label_selector')} className="shrink-0 rounded-full p-0.5 hover:bg-muted"><X className="h-3 w-3" /></button>
                      </Badge>
                    </TooltipTrigger>
                    <TooltipContent side="bottom" align="start" className="max-w-md break-all font-mono text-xs">
                      {labelSelector.split(',').map((pair, idx) => <div key={idx}>{pair}</div>)}
                    </TooltipContent>
                  </Tooltip>
                </TooltipProvider>
              )}
            </div>
            <div className="flex shrink-0 flex-wrap items-center gap-2.5">
              <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={view === 'pods' ? t('pods.searchPlaceholder') : t('pods.eventsSearchPlaceholder')} />
              {view === 'pods' ? (
                <SelectFilter
                  value={statusFilter} onChange={(v) => { setStatusFilter(v); setPage(1); }} ariaLabel={t('pods.columns.status')}
                  options={[{ value: 'all', label: t('pods.allStatuses') }, ...POD_STATUSES.map((s) => ({ value: s, label: t(`pods.status.${s.toLowerCase()}`) }))]}
                />
              ) : (
                <SelectFilter
                  value={eventTypeFilter} onChange={(v) => { setEventTypeFilter(v); setPage(1); }} ariaLabel={t('pods.eventColumns.type')} width="w-36"
                  options={[{ value: 'all', label: t('pods.allEventTypes') }, { value: 'Warning', label: t('pods.eventTypes.warning') }, { value: 'Normal', label: t('pods.eventTypes.normal') }]}
                />
              )}
            </div>
          </div>

          {view === 'pods' ? (
            <K8sDataTable columns={podCols} items={pods} rowKey={(p) => `${p.namespace}/${p.name}`} loading={loading} minWidth="min-w-[1140px] table-fixed" dimOnLoading emptyIcon={<Box className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('pods.emptyTitle')} emptyDescription={t('pods.emptyDescription')} />
          ) : (
            <K8sDataTable columns={eventCols} items={events} rowKey={(ev) => `${ev.namespace}/${ev.name}`} loading={loading} minWidth="min-w-[1080px] table-fixed" emptyIcon={<Activity className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('pods.emptyEventsTitle')} emptyDescription={t('pods.emptyEventsDescription')} />
          )}

          {total > 0 && <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />}
        </Card>
      )}

      <PodDetailSheet open={Boolean(inspectPod)} clusterId={selectedClusterId} namespace={inspectPod?.namespace ?? ''} podName={inspectPod?.name ?? ''} initialTab={inspectPod?.tab ?? 'info'} onOpenChange={(o) => { if (!o) setInspectPod(null); }} />
      <PodWebTerminalModal open={Boolean(terminalPod)} clusterId={selectedClusterId} namespace={terminalPod?.namespace ?? ''} podName={terminalPod?.name ?? ''} initialContainers={terminalPod?.containers} onOpenChange={(o) => { if (!o) setTerminalPod(null); }} />

      <TopologyDialog
        open={Boolean(topologyTarget)} clusterId={selectedClusterId} namespace={topologyTarget?.namespace}
        titleSuffix={topologyTarget?.name ?? ''} podName={topologyTarget?.name}
        onClose={() => setTopologyTarget(null)}
        onInspectPod={(podName, podNs) => setInspectPod({ name: podName, namespace: podNs || topologyTarget?.namespace || '', tab: 'logs' })}
      />

      <ConfirmDeleteDialog
        open={Boolean(deleteTarget)}
        title={t('pods.deleteDialog.title')}
        description={t('pods.deleteDialog.description', { name: deleteTarget?.name ?? '', namespace: deleteTarget?.namespace ?? '' })}
        confirmLabel={t('pods.actions.delete')}
        busy={deleting}
        onClose={() => setDeleteTarget(null)}
        onConfirm={async () => {
          if (!deleteTarget || !selectedClusterId) return;
          setDeleting(true);
          try {
            await k8sResourcesApi.deletePod(selectedClusterId, deleteTarget.namespace, deleteTarget.name);
            mutate((prev) => {
              if (!prev) return prev;
              const nextPods = prev.pods.filter((p) => !(p.namespace === deleteTarget.namespace && p.name === deleteTarget.name));
              return { ...prev, pods: nextPods, total: Math.max(0, prev.total - (prev.pods.length - nextPods.length)) };
            });
            toast.success(t('pods.toast.deleted', { name: deleteTarget.name }));
            setDeleteTarget(null);
            void loadData();
          } catch (err) {
            toast.error(err instanceof Error ? err.message : t('common.error'));
          } finally {
            setDeleting(false);
          }
        }}
      />
    </div>
  );
}
