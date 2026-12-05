import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router-dom';
import {
  Activity,
  Box,
  Eye,
  Network,
  Search,
  SquareTerminal,
  Terminal,
  Trash2,
  X,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type K8sEventItem,
  type PodItem,
  type PodMetricsSnapshot,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { formatBytes, formatCPUMilli, formatDateTime } from '@/lib/format';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import {
  ClusterNamespaceSelector,
  NoActiveClusterCard,
} from '@/components/clusters/ClusterNamespaceSelector';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';
import {
  PodDetailSheet,
  type PodDetailTab,
} from '@/components/resource-actions/PodDetailSheet';
import { PodWebTerminalModal } from '@/components/resource-actions/PodWebTerminalModal';
import { WorkloadTopologyGraph } from '@/components/resource-actions/WorkloadTopologyGraph';
import { Badge } from '@/components/ui/badge';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { StatusBadge } from '@/components/ui/status-badge';
import { EmptyState } from '@/components/ui/empty-state';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { ActionMenu, ActionMenuItem, ActionMenuSeparator } from '@/components/ActionMenu';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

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
    clusters,
    clustersLoaded,
    namespaces,
    namespacesLoading,
    selectedClusterId,
    selectedNamespace,
    setClusterId,
    setNamespace,
  } = useClusterNamespaceContext();

  const [view, setView] = useState<'pods' | 'events'>(initialView);
  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [statusFilter, setStatusFilter] = useState('all');
  const [eventTypeFilter, setEventTypeFilter] = useState('all');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(initialView === 'events' ? 50 : 20);

  const [inspectPod, setInspectPod] = useState<{
    name: string;
    namespace: string;
    tab: PodDetailTab;
  } | null>(null);
  const [topologyTarget, setTopologyTarget] = useState<{
    name: string;
    namespace: string;
  } | null>(null);
  const [terminalPod, setTerminalPod] = useState<PodItem | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<{
    name: string;
    namespace: string;
  } | null>(null);
  const [deleting, setDeleting] = useState(false);

  const fetchPodOrEvents = useCallback(async () => {
    const emptyMetrics: PodMetricsSnapshot = { available: false, items: {} };
    if (!selectedClusterId || !selectedNamespace) {
      return { pods: [] as PodItem[], events: [] as K8sEventItem[], total: 0, podMetrics: emptyMetrics };
    }
    if (view === 'pods') {
      const [res, metricsRes] = await Promise.all([
        k8sResourcesApi.listPods(selectedClusterId, selectedNamespace, {
          page,
          page_size: pageSize,
          search: debouncedSearch.trim() || undefined,
          status: statusFilter === 'all' ? undefined : statusFilter,
          node: nodeFilter || undefined,
          label_selector: labelSelector || undefined,
        }),
        k8sResourcesApi.getPodMetrics(selectedClusterId, selectedNamespace).catch(() => emptyMetrics),
      ]);
      return { pods: res.items, events: [] as K8sEventItem[], total: res.total, podMetrics: metricsRes };
    }
    const res = await k8sResourcesApi.listEvents(selectedClusterId, selectedNamespace, {
      page,
      page_size: pageSize,
      type: eventTypeFilter === 'all' ? undefined : eventTypeFilter,
      search: debouncedSearch.trim() || undefined,
    });
    return { pods: [] as PodItem[], events: res.items, total: res.total, podMetrics: emptyMetrics };
  }, [
    selectedClusterId,
    selectedNamespace,
    view,
    page,
    pageSize,
    debouncedSearch,
    statusFilter,
    eventTypeFilter,
    nodeFilter,
    labelSelector,
  ]);

  const {
    data: pageData,
    loading,
    error,
    refetch: loadData,
    mutate: mutatePageData,
  } = useFetchData(fetchPodOrEvents, {
    requestKey: `${selectedClusterId}:${selectedNamespace}:${view}:${page}:${pageSize}:${debouncedSearch}:${statusFilter}:${eventTypeFilter}:${nodeFilter}:${labelSelector}`,
  });

  const pods = pageData?.pods ?? [];
  const events = pageData?.events ?? [];
  const total = pageData?.total ?? 0;
  const podMetrics = pageData?.podMetrics;
  const showPodMetrics = Boolean(podMetrics?.available);

  return (
    <div className="ui-page-stack">
      <PageHeader title={t('pods.title')} description={t('pods.subtitle')}>
        {clusters.length > 0 && (
          <ClusterNamespaceSelector
            clusters={clusters}
            namespaces={namespaces}
            selectedClusterId={selectedClusterId}
            selectedNamespace={selectedNamespace}
            namespacesLoading={namespacesLoading}
            onClusterChange={(id) => {
              setClusterId(id);
              setPage(1);
            }}
            onNamespaceChange={(ns) => {
              setNamespace(ns);
              setPage(1);
            }}
            onRefresh={() => void loadData()}
            refreshing={loading}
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
              <Tabs
                value={view}
                onValueChange={(next) => {
                  setView(next as 'pods' | 'events');
                  setPage(1);
                }}
              >
                <TabsList>
                  <TabsTrigger value="pods">{t('pods.viewPods')}</TabsTrigger>
                  <TabsTrigger value="events">{t('pods.viewEvents')}</TabsTrigger>
                </TabsList>
              </Tabs>

              {nodeFilter && view === 'pods' && (
                <Badge variant="secondary" className="max-w-full gap-1.5 font-mono text-xs sm:max-w-[260px]">
                  <span className="truncate" title={nodeFilter}>
                    {t('pods.nodeFilter', { node: nodeFilter })}
                  </span>
                  <button
                    type="button"
                    aria-label={t('pods.clearFilter')}
                    onClick={() => {
                      const next = new URLSearchParams(searchParams);
                      next.delete('node');
                      setSearchParams(next);
                      setPage(1);
                    }}
                    className="shrink-0 rounded-full p-0.5 hover:bg-muted"
                  >
                    <X className="h-3 w-3" />
                  </button>
                </Badge>
              )}

              {labelSelector && view === 'pods' && (
                <TooltipProvider delayDuration={150}>
                  <Tooltip>
                    <TooltipTrigger asChild>
                      <Badge
                        variant="secondary"
                        className="max-w-full cursor-help gap-1.5 font-mono text-xs sm:max-w-[360px]"
                      >
                        <span className="truncate">
                          {t('pods.selectorFilter', { selector: labelSelector })}
                        </span>
                        <button
                          type="button"
                          aria-label={t('pods.clearFilter')}
                          onClick={() => {
                            const next = new URLSearchParams(searchParams);
                            next.delete('label_selector');
                            setSearchParams(next);
                            setPage(1);
                          }}
                          className="shrink-0 rounded-full p-0.5 hover:bg-muted"
                        >
                          <X className="h-3 w-3" />
                        </button>
                      </Badge>
                    </TooltipTrigger>
                    <TooltipContent side="bottom" align="start" className="max-w-md break-all font-mono text-xs">
                      {labelSelector.split(',').map((pair, idx) => (
                        <div key={idx}>{pair}</div>
                      ))}
                    </TooltipContent>
                  </Tooltip>
                </TooltipProvider>
              )}
            </div>

            <div className="flex shrink-0 flex-wrap items-center gap-2.5">
              <div className="relative w-full sm:w-80">
                <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
                <Input
                  value={search}
                  onChange={(e) => {
                    setSearch(e.target.value);
                    setPage(1);
                  }}
                  placeholder={
                    view === 'pods'
                      ? t('pods.searchPlaceholder')
                      : t('pods.eventsSearchPlaceholder')
                  }
                  className="pl-9"
                />
              </div>

              {view === 'pods' ? (
                <div className="w-40">
                  <Select
                    value={statusFilter}
                    onValueChange={(val) => {
                      setStatusFilter(val);
                      setPage(1);
                    }}
                  >
                    <SelectTrigger aria-label={t('pods.columns.status')}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="all">{t('pods.allStatuses')}</SelectItem>
                      <SelectItem value="Running">{t('pods.status.running')}</SelectItem>
                      <SelectItem value="Pending">{t('pods.status.pending')}</SelectItem>
                      <SelectItem value="Terminating">{t('pods.status.terminating')}</SelectItem>
                      <SelectItem value="CrashLoopBackOff">{t('pods.status.crashloopbackoff')}</SelectItem>
                      <SelectItem value="ImagePullBackOff">{t('pods.status.imagepullbackoff')}</SelectItem>
                      <SelectItem value="Succeeded">{t('pods.status.succeeded')}</SelectItem>
                      <SelectItem value="Failed">{t('pods.status.failed')}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              ) : (
                <div className="w-36">
                  <Select
                    value={eventTypeFilter}
                    onValueChange={(val) => {
                      setEventTypeFilter(val);
                      setPage(1);
                    }}
                  >
                    <SelectTrigger aria-label={t('pods.eventColumns.type')}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="all">{t('pods.allEventTypes')}</SelectItem>
                      <SelectItem value="Warning">{t('pods.eventTypes.warning')}</SelectItem>
                      <SelectItem value="Normal">{t('pods.eventTypes.normal')}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              )}
            </div>
          </div>

          {view === 'pods' ? (
            !loading && pods.length === 0 ? (
              <CardContent className="py-12">
                <EmptyState
                  icon={<Box className="h-6 w-6 text-muted-foreground" />}
                  title={t('pods.emptyTitle')}
                  description={t('pods.emptyDescription')}
                />
              </CardContent>
            ) : (
              <div className="overflow-x-auto">
                <Table className="min-w-[1140px] table-fixed">
                  <TableHeader>
                    <TableRow className="bg-muted/25">
                      <TableHead className="w-[20%]">{t('pods.columns.name')}</TableHead>
                      <TableHead className="w-[12%]">{t('pods.columns.namespace')}</TableHead>
                      <TableHead className="w-[12%]">{t('pods.columns.status')}</TableHead>
                      <TableHead className="w-[8%]">{t('pods.columns.ready')}</TableHead>
                      <TableHead className="w-[6%]">{t('pods.columns.restarts')}</TableHead>
                      {showPodMetrics && (
                        <TableHead className="w-[12%]">{t('metrics.cpuMemColumn')}</TableHead>
                      )}
                      <TableHead className="w-[11%]">{t('pods.columns.podIP')}</TableHead>
                      <TableHead className="w-[11%]">{t('pods.columns.node')}</TableHead>
                      <TableHead className="w-[12%]">{t('pods.columns.createdAt')}</TableHead>
                      <TableHead className="w-[6%] pr-4 text-right">{t('pods.columns.actions')}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody className={loading ? 'opacity-60 transition-opacity' : 'transition-opacity'}>
                    {loading && pods.length === 0 ? (
                      <TableRow>
                        <TableCell colSpan={showPodMetrics ? 10 : 9} className="h-24 text-center text-muted-foreground">
                          {t('rbac.loading')}
                        </TableCell>
                      </TableRow>
                    ) : (
                      pods.map((pod) => {
                        const statusKey = pod.status.toLowerCase();
                        const liveMetric = showPodMetrics
                          ? podMetrics?.items[`${pod.namespace}/${pod.name}`]
                          : undefined;
                        return (
                          <TableRow key={`${pod.namespace}/${pod.name}`}>
                            <TableCell>
                              <TruncatedText
                                text={pod.name}
                                mono
                                onClick={() =>
                                  setInspectPod({
                                    name: pod.name,
                                    namespace: pod.namespace,
                                    tab: 'info',
                                  })
                                }
                                className="font-medium hover:text-primary hover:underline"
                              />
                              {pod.owner_kind && pod.owner_name && (
                                <TruncatedText
                                  text={`${pod.owner_kind}/${pod.owner_name}`}
                                  mono
                                  className="mt-0.5 text-[11px] text-muted-foreground"
                                />
                              )}
                            </TableCell>
                            <TableCell>
                              <TruncatedBadge
                                variant="secondary"
                                text={pod.namespace}
                                className="font-mono text-[11px] font-normal"
                              />
                            </TableCell>
                            <TableCell>
                              <StatusBadge
                                status={statusKey}
                                dot
                                label={t(`pods.status.${statusKey}`, { defaultValue: pod.status })}
                              />
                            </TableCell>
                            <TableCell className="font-mono text-xs">
                              {pod.ready_containers} / {pod.total_containers}
                            </TableCell>
                            <TableCell className="font-mono text-xs">
                              <span className={pod.restarts > 0 ? 'font-semibold text-amber-600 dark:text-amber-400' : ''}>
                                {pod.restarts}
                              </span>
                            </TableCell>
                            {showPodMetrics && (
                              <TableCell className="font-mono text-[11px]">
                                <TooltipProvider delayDuration={150}>
                                  <Tooltip>
                                    <TooltipTrigger asChild>
                                      {liveMetric ? (
                                        <div className="inline-block cursor-help space-y-0.5">
                                          <div className="text-emerald-600 dark:text-emerald-400">
                                            {formatCPUMilli(liveMetric.cpu_milli)}
                                          </div>
                                          <div className="text-muted-foreground">
                                            {formatBytes(liveMetric.memory_bytes)}
                                          </div>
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
                                            {liveMetric && (
                                              <span className="font-semibold">
                                                {t('metrics.liveLabel')} {formatCPUMilli(liveMetric.cpu_milli)}
                                              </span>
                                            )}
                                          </div>
                                          <div className="flex items-center justify-between gap-3 opacity-85">
                                            <span>Request / Limit</span>
                                            <span>
                                              {pod.cpu_request_milli ? formatCPUMilli(pod.cpu_request_milli) : t('metrics.tooltip.unset')}
                                              {' / '}
                                              {pod.cpu_limit_milli ? formatCPUMilli(pod.cpu_limit_milli) : t('metrics.tooltip.unlimited')}
                                            </span>
                                          </div>
                                        </div>

                                        <div className="space-y-0.5 border-t border-background/20 pt-1.5">
                                          <div className="flex items-center justify-between gap-3">
                                            <span className="font-semibold">Memory</span>
                                            {liveMetric && (
                                              <span className="font-semibold">
                                                {t('metrics.liveLabel')} {formatBytes(liveMetric.memory_bytes)}
                                              </span>
                                            )}
                                          </div>
                                          <div className="flex items-center justify-between gap-3 opacity-85">
                                            <span>Request / Limit</span>
                                            <span>
                                              {pod.memory_request_bytes ? formatBytes(pod.memory_request_bytes) : t('metrics.tooltip.unset')}
                                              {' / '}
                                              {pod.memory_limit_bytes ? formatBytes(pod.memory_limit_bytes) : t('metrics.tooltip.unlimited')}
                                            </span>
                                          </div>
                                        </div>
                                      </div>

                                      {liveMetric?.containers && liveMetric.containers.length > 0 && (
                                        <div className="space-y-1 border-t border-background/20 pt-1.5">
                                          <div className="text-[11px] font-medium opacity-80">
                                            {t('metrics.tooltip.podContainers')}
                                          </div>
                                          <div className="space-y-1 font-mono text-[11px]">
                                            {liveMetric.containers.map((c) => {
                                              const spec = pod.containers.find((pc) => !pc.init && pc.name === c.name);
                                              return (
                                                <div key={c.name} className="space-y-0.5">
                                                  <div className="flex items-center justify-between gap-2">
                                                    <span className="truncate font-medium opacity-90">{c.name}</span>
                                                    <span className="shrink-0">
                                                      {formatCPUMilli(c.cpu_milli)} · {formatBytes(c.memory_bytes)}
                                                    </span>
                                                  </div>
                                                  {spec && (spec.cpu_request_milli || spec.cpu_limit_milli || spec.memory_request_bytes || spec.memory_limit_bytes) ? (
                                                    <div className="flex items-center justify-between gap-2 text-[10px] opacity-70">
                                                      <span>Req / Lim</span>
                                                      <span>
                                                        {spec.cpu_request_milli ? formatCPUMilli(spec.cpu_request_milli) : '—'}/
                                                        {spec.cpu_limit_milli ? formatCPUMilli(spec.cpu_limit_milli) : '∞'}
                                                        {' · '}
                                                        {spec.memory_request_bytes ? formatBytes(spec.memory_request_bytes) : '—'}/
                                                        {spec.memory_limit_bytes ? formatBytes(spec.memory_limit_bytes) : '∞'}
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
                                          {t('metrics.tooltip.sampledAt', {
                                            time: formatDateTime(liveMetric.timestamp),
                                          })}
                                        </div>
                                      )}
                                    </TooltipContent>
                                  </Tooltip>
                                </TooltipProvider>
                              </TableCell>
                            )}
                            <TableCell className="truncate font-mono text-xs text-muted-foreground">
                              {pod.pod_ip || '—'}
                            </TableCell>
                            <TableCell className="text-xs text-muted-foreground">
                              <TruncatedText text={pod.node_name || '—'} mono />
                            </TableCell>
                            <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                              {formatDateTime(pod.created_at)}
                            </TableCell>
                            <TableCell className="pr-4 text-right">
                              <ActionMenu ariaLabel={t('rbac.moreActions', { name: pod.name })}>
                                <ActionMenuItem
                                  icon={<Terminal className="h-4 w-4" />}
                                  onClick={() =>
                                    setInspectPod({
                                      name: pod.name,
                                      namespace: pod.namespace,
                                      tab: 'logs',
                                    })
                                  }
                                >
                                  {t('pods.actions.logs')}
                                </ActionMenuItem>
                                {canExec && (
                                  <ActionMenuItem
                                    icon={<SquareTerminal className="h-4 w-4" />}
                                    onClick={() => setTerminalPod(pod)}
                                  >
                                    {t('pods.actions.terminal')}
                                  </ActionMenuItem>
                                )}
                                <ActionMenuItem
                                  icon={<Activity className="h-4 w-4" />}
                                  onClick={() =>
                                    setInspectPod({
                                      name: pod.name,
                                      namespace: pod.namespace,
                                      tab: 'events',
                                    })
                                  }
                                >
                                  {t('pods.actions.events')}
                                </ActionMenuItem>
                                <ActionMenuItem
                                  icon={<Eye className="h-4 w-4" />}
                                  onClick={() =>
                                    setInspectPod({
                                      name: pod.name,
                                      namespace: pod.namespace,
                                      tab: 'info',
                                    })
                                  }
                                >
                                  {t('pods.actions.detail')}
                                </ActionMenuItem>
                                <ActionMenuItem
                                  icon={<Network className="h-4 w-4" />}
                                  onClick={() =>
                                    setTopologyTarget({
                                      name: pod.name,
                                      namespace: pod.namespace,
                                    })
                                  }
                                >
                                  {t('workloads.detail.tabTopology')}
                                </ActionMenuItem>
                                {canWrite && (
                                  <>
                                    <ActionMenuSeparator />
                                    <ActionMenuItem
                                      variant="destructive"
                                      icon={<Trash2 className="h-4 w-4" />}
                                      onClick={() =>
                                        setDeleteTarget({
                                          name: pod.name,
                                          namespace: pod.namespace,
                                        })
                                      }
                                    >
                                      {t('pods.actions.delete')}
                                    </ActionMenuItem>
                                  </>
                                )}
                              </ActionMenu>
                            </TableCell>
                          </TableRow>
                        );
                      })
                    )}
                  </TableBody>
                </Table>
              </div>
            )
          ) : !loading && events.length === 0 ? (
            <CardContent className="py-12">
              <EmptyState
                icon={<Activity className="h-6 w-6 text-muted-foreground" />}
                title={t('pods.emptyEventsTitle')}
                description={t('pods.emptyEventsDescription')}
              />
            </CardContent>
          ) : (
            <div className="overflow-x-auto">
              <Table className="min-w-[1080px] table-fixed">
                <TableHeader>
                  <TableRow className="bg-muted/25">
                    <TableHead className="w-[9%]">{t('pods.eventColumns.type')}</TableHead>
                    <TableHead className="w-[11%]">{t('pods.eventColumns.namespace')}</TableHead>
                    <TableHead className="w-[20%]">{t('pods.eventColumns.reason')}</TableHead>
                    <TableHead className="w-[30%]">{t('pods.eventColumns.message')}</TableHead>
                    <TableHead className="w-[6%]">{t('pods.eventColumns.count')}</TableHead>
                    <TableHead className="w-[11%]">{t('pods.eventColumns.source')}</TableHead>
                    <TableHead className="w-[13%]">{t('pods.eventColumns.lastSeen')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {loading ? (
                    <TableRow>
                      <TableCell colSpan={7} className="h-24 text-center text-muted-foreground">
                        {t('rbac.loading')}
                      </TableCell>
                    </TableRow>
                  ) : (
                    events.map((ev) => (
                      <TableRow key={`${ev.namespace}/${ev.name}`}>
                        <TableCell>
                          <StatusBadge status={ev.type.toLowerCase()} dot label={ev.type} />
                        </TableCell>
                        <TableCell>
                          <TruncatedBadge
                            variant="secondary"
                            text={ev.namespace}
                            className="font-mono text-[11px] font-normal"
                          />
                        </TableCell>
                        <TableCell>
                          <div className="truncate font-mono text-xs font-semibold">{ev.reason}</div>
                          <div className="mt-0.5 truncate font-mono text-[11px] text-muted-foreground">
                            {ev.involved_kind}/{ev.involved_name}
                          </div>
                        </TableCell>
                        <TableCell className="text-xs leading-relaxed whitespace-normal">
                          {ev.message}
                        </TableCell>
                        <TableCell className="font-mono text-xs">×{ev.count}</TableCell>
                        <TableCell className="truncate font-mono text-xs text-muted-foreground">
                          {ev.source || '—'}
                        </TableCell>
                        <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                          {formatDateTime(ev.last_seen)}
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </div>
          )}

          {total > 0 && (
            <ServerPaginationBar
              page={page}
              pageSize={pageSize}
              total={total}
              onPageChange={setPage}
              onPageSizeChange={(nextSize) => {
                setPageSize(nextSize);
                setPage(1);
              }}
              className="bg-background px-5"
            />
          )}
        </Card>
      )}

      <PodDetailSheet
        open={Boolean(inspectPod)}
        clusterId={selectedClusterId}
        namespace={inspectPod?.namespace ?? ''}
        podName={inspectPod?.name ?? ''}
        initialTab={inspectPod?.tab ?? 'info'}
        onOpenChange={(open) => {
          if (!open) setInspectPod(null);
        }}
      />

      <PodWebTerminalModal
        open={Boolean(terminalPod)}
        clusterId={selectedClusterId}
        namespace={terminalPod?.namespace ?? ''}
        podName={terminalPod?.name ?? ''}
        initialContainers={terminalPod?.containers}
        onOpenChange={(open) => {
          if (!open) setTerminalPod(null);
        }}
      />

      <Dialog
        open={Boolean(topologyTarget)}
        onOpenChange={(open) => {
          if (!open) setTopologyTarget(null);
        }}
      >
        <DialogContent className="w-[95vw] max-w-7xl overflow-hidden sm:max-w-7xl">
          <DialogHeader>
            <DialogTitle className="flex flex-wrap items-center gap-2 font-mono">
              <Network className="h-4 w-4 text-primary" />
              <span>
                {t('workloads.detail.tabTopology')} · {topologyTarget?.name ?? ''}
              </span>
              {topologyTarget?.namespace && (
                <Badge variant="secondary" className="font-mono text-xs font-normal">
                  {topologyTarget.namespace}
                </Badge>
              )}
            </DialogTitle>
            <DialogDescription className="sr-only">
              {t('workloads.detail.tabTopology')}
            </DialogDescription>
          </DialogHeader>
          {topologyTarget && selectedClusterId && (
            <WorkloadTopologyGraph
              clusterId={selectedClusterId}
              namespace={topologyTarget.namespace}
              podName={topologyTarget.name}
              onInspectPod={(podName, podNs) =>
                setInspectPod({
                  name: podName,
                  namespace: podNs || topologyTarget.namespace,
                  tab: 'logs',
                })
              }
            />
          )}
        </DialogContent>
      </Dialog>

      <Dialog
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => {
          if (!open && !deleting) setDeleteTarget(null);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('pods.deleteDialog.title')}</DialogTitle>
            <DialogDescription>
              {t('pods.deleteDialog.description', {
                name: deleteTarget?.name ?? '',
                namespace: deleteTarget?.namespace ?? '',
              })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              variant="outline"
              disabled={deleting}
              onClick={() => setDeleteTarget(null)}
            >
              {t('common.actions.cancel')}
            </Button>
            <Button
              variant="destructive"
              disabled={deleting}
              onClick={async () => {
                if (!deleteTarget || !selectedClusterId) return;
                setDeleting(true);
                try {
                  await k8sResourcesApi.deletePod(
                    selectedClusterId,
                    deleteTarget.namespace,
                    deleteTarget.name,
                  );
                  mutatePageData((prev) => {
                    if (!prev) return prev;
                    const nextPods = prev.pods.filter(
                      (p) => !(p.namespace === deleteTarget.namespace && p.name === deleteTarget.name),
                    );
                    return {
                      ...prev,
                      pods: nextPods,
                      total: Math.max(0, prev.total - (prev.pods.length - nextPods.length)),
                    };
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
            >
              {t('pods.actions.delete')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
