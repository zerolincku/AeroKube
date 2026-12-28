import { useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import {
  Box, CheckSquare, Clock, Cpu, Database, Eye, FileCode2, Layers,
  Network, Pause, Play, RotateCw, Scaling, Sliders, Sparkles, Trash2,
} from 'lucide-react';
import { toast } from 'sonner';
import { clustersApi, type ClusterNode } from '@/api/modules/clusters';
import { k8sResourcesApi, type WorkloadItem, type WorkloadKind } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { useResourceCatalog } from '@/store/useResourceCatalogStore';
import { ROUTE_PATHS } from '@/config/paths';
import { buildWorkloadDiagnoseLaunch } from '@/lib/ai-diagnose';
import { aggregateNodeExtendedResources } from '@/lib/extended-resources';
import { calcOversubscriptionPercent, calcUsagePercent, formatDateTime } from '@/lib/format';
import { sortRequestKey, toSortParams, type TableSortState } from '@/lib/table-sort';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ClusterNamespaceSelector, NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';
import { formatDurationBetween, WorkloadDetailSheet } from '@/components/resource-actions/WorkloadDetailSheet';
import { WorkloadQuickUpdateDialog } from '@/components/resource-actions/WorkloadQuickUpdateDialog';
import { PodDetailSheet } from '@/components/resource-actions/PodDetailSheet';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { ResourceCreateWizardDialog } from '@/components/resource-actions/ResourceCreateWizardDialog';
import type { WizardResourceKind } from '@/lib/k8s-resource-wizard';
import {
  AutoRefreshControl, BatchActionBar, ConfirmDeleteDialog, K8sDataTable,
  OverflowPillList, SearchInput, SegmentedStatusFilter, TopologyDialog,
  type AutoRefreshInterval, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import {
  ComputeHealthBentoCard, NodeBladesBentoCard, PrecisionBentoGrid, ReplicaPip, RingMetricBentoCard,
} from '@/components/k8s/PrecisionBento';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { StatusBadge } from '@/components/ui/status-badge';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog';
import { ActionMenu, ActionMenuItem, ActionMenuSeparator } from '@/components/ActionMenu';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

const WORKLOAD_KIND_TO_WIZARD: Record<WorkloadKind, WizardResourceKind> = {
  deployments: 'Deployment', statefulsets: 'StatefulSet', daemonsets: 'DaemonSet', jobs: 'Job', cronjobs: 'CronJob',
};
const KIND_ICON = { deployments: Layers, statefulsets: Database, daemonsets: Cpu, jobs: CheckSquare, cronjobs: Clock } as const;

function WorkloadPageView({ kind }: { kind: WorkloadKind }) {
  const { t, i18n } = useTranslation();
  const navigate = useNavigate();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'workloads.write');
  const canReadClusters = can(identity, 'clusters.read');
  const canUseAI = can(identity, 'ai.use');
  const resourceCatalog = useResourceCatalog();
  const [clusterNodes, setClusterNodes] = useState<ClusterNode[]>([]);
  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [statusFilter, setStatusFilter] = useState('all');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [sort, setSort] = useState<TableSortState | null>(null);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');
  const [selectedKeys, setSelectedKeys] = useState<Set<string>>(() => new Set());
  const [batchBusy, setBatchBusy] = useState(false);

  const [detailTarget, setDetailTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [topologyTarget, setTopologyTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [podTarget, setPodTarget] = useState<{ name: string; namespace: string; tab: 'info' | 'logs' } | null>(null);
  const [applyOpen, setApplyOpen] = useState(false);
  const [wizardOpen, setWizardOpen] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<WorkloadItem | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [scaleTarget, setScaleTarget] = useState<WorkloadItem | null>(null);
  const [scaleReplicas, setScaleReplicas] = useState('1');
  const [scaleBusy, setScaleBusy] = useState(false);
  const [restartTarget, setRestartTarget] = useState<WorkloadItem | null>(null);
  const [restartBusy, setRestartBusy] = useState(false);
  const [quickUpdateTarget, setQuickUpdateTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [cleanupBusy, setCleanupBusy] = useState(false);

  const isBatchJob = kind === 'jobs', isCronJob = kind === 'cronjobs';
  const supportsScale = kind === 'deployments' || kind === 'statefulsets';
  const supportsRestart = supportsScale || kind === 'daemonsets';
  const supportsSuspend = isCronJob || isBatchJob || kind === 'deployments';
  const supportsBatch = canWrite && (supportsRestart || isBatchJob);

  const fetchWorkloads = useCallback(async () => {
    if (!selectedClusterId || !selectedNamespace) return { items: [] as WorkloadItem[], total: 0, page: 1, page_size: pageSize };
    return k8sResourcesApi.listWorkloads(selectedClusterId, selectedNamespace, kind, {
      page, page_size: pageSize, search: debouncedSearch.trim() || undefined, status: statusFilter === 'all' ? undefined : statusFilter,
      ...toSortParams(sort),
    });
  }, [selectedClusterId, selectedNamespace, kind, page, pageSize, debouncedSearch, statusFilter, sort]);

  const { data: workloadPage, loading, error, refetch: loadWorkloads, mutate } = useFetchData(fetchWorkloads, {
    requestKey: `${selectedClusterId}:${selectedNamespace}:${kind}:${page}:${pageSize}:${debouncedSearch}:${statusFilter}:${sortRequestKey(sort)}`,
  });

  useEffect(() => {
    if (!canReadClusters || !selectedClusterId) return;
    let active = true;
    clustersApi
      .listNodes(selectedClusterId)
      .then((list) => { if (active) setClusterNodes(list); })
      .catch(() => { if (active) setClusterNodes([]); });
    return () => { active = false; };
  }, [canReadClusters, selectedClusterId]);

  const items = useMemo(() => workloadPage?.items ?? [], [workloadPage]);
  const total = workloadPage?.total ?? 0;

  const bentoStats = useMemo(() => {
    const healthySet = new Set(['running', 'healthy', 'active', 'completed', 'succeeded']);
    const errorSet = new Set(['failed', 'error', 'degraded']);
    let healthyCount = 0;
    let errorCount = 0;
    let otherCount = 0;
    let readyReplicas = 0;
    let desiredReplicas = 0;

    for (const item of items) {
      const s = item.status.toLowerCase();
      if (healthySet.has(s)) healthyCount += 1;
      else if (errorSet.has(s)) errorCount += 1;
      else otherCount += 1;
      readyReplicas += item.ready_replicas ?? 0;
      desiredReplicas += item.desired_replicas ?? 0;
    }

    const healthyPct = items.length > 0 ? Math.round((healthyCount / items.length) * 100) : 0;
    const replicaPct = desiredReplicas > 0 ? Math.round((readyReplicas / desiredReplicas) * 100) : 0;

    const extSummary = aggregateNodeExtendedResources(clusterNodes, resourceCatalog, i18n.language);
    const primaryGpu = extSummary.find((x) => x.resolved.definition.category === 'accelerator') ?? null;
    const isCountFormat = primaryGpu?.resolved.definition.value_format === 'count';
    const gpuTotal = primaryGpu && isCountFormat ? Math.max(0, Math.round(Number(primaryGpu.allocatable || primaryGpu.capacity || 0))) : 0;
    const gpuUsed = primaryGpu && isCountFormat ? Math.max(0, Math.round(Number(primaryGpu.requested || 0))) : 0;
    const gpuValueText = primaryGpu
      ? isCountFormat
        ? `${gpuUsed}/${gpuTotal || primaryGpu.allocatable} ${primaryGpu.resolved.shortName}`
        : `${primaryGpu.requestedFormatted} / ${primaryGpu.allocatableFormatted} ${primaryGpu.resolved.shortName}`
      : '';
    const gpuPct = primaryGpu ? Math.min(100, Math.round(primaryGpu.percent)) : 0;
    const gpuChips = isCountFormat && gpuTotal > 0 && gpuTotal <= 6
      ? Array.from({ length: gpuTotal }, (_, idx) => ({
          key: `gpu-${idx}`,
          label: `#${idx}`,
          dotColorClass: idx < gpuUsed ? 'bg-status-success' : 'bg-muted-foreground/40',
        }))
      : [];

    const miniNodes = clusterNodes.slice(0, 2).map((n) => {
      const cpuPct = calcUsagePercent(n.cpu_requested_milli, n.cpu_allocatable_milli);
      const memPct = calcUsagePercent(n.memory_requested_bytes, n.memory_allocatable_bytes);
      const cpuOver = calcOversubscriptionPercent(n.cpu_limit_milli ?? 0, n.cpu_allocatable_milli) > 100;
      const memOver = calcOversubscriptionPercent(n.memory_limit_bytes ?? 0, n.memory_allocatable_bytes) > 100;
      return {
        name: n.name,
        ready: n.status.toLowerCase() === 'ready',
        cpuPct,
        memPct,
        overcommit: cpuOver || memOver,
        onClick: () => navigate(`${ROUTE_PATHS.NODES}?cluster=${encodeURIComponent(selectedClusterId)}`),
      };
    });

    return {
      healthyCount, errorCount, otherCount, healthyPct,
      readyReplicas, desiredReplicas, replicaPct,
      primaryGpu, gpuValueText, gpuUsed, gpuTotal, gpuPct, gpuChips,
      miniNodes,
    };
  }, [items, clusterNodes, resourceCatalog, i18n.language, navigate, selectedClusterId]);

  const replaceItem = useCallback((updated?: WorkloadItem) => {
    if (!updated?.name) return;
    mutate((prev) => prev ? { ...prev, items: prev.items.map((r) => (r.namespace === updated.namespace && r.name === updated.name ? updated : r)) } : prev);
  }, [mutate]);

  const runAction = async (fn: () => Promise<WorkloadItem | void>, successMsg: string, onDone?: () => void) => {
    try {
      const updated = await fn();
      if (updated) replaceItem(updated);
      toast.success(successMsg);
      onDone?.();
      await loadWorkloads();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    }
  };

  const handleCleanupJobs = async () => {
    if (!selectedClusterId || !selectedNamespace) return;
    setCleanupBusy(true);
    try {
      const res = await k8sResourcesApi.cleanupJobs(selectedClusterId, selectedNamespace, { statuses: ['completed', 'failed'] });
      toast.success(t('workloads.toast.jobsCleaned', { defaultValue: 'Cleaned up {{count}} finished Job(s)', count: res.deleted_count }));
      setSelectedKeys(new Set());
      await loadWorkloads();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setCleanupBusy(false);
    }
  };

  const handleBatchRestart = async () => {
    if (!selectedClusterId || selectedKeys.size === 0) return;
    setBatchBusy(true);
    try {
      const targets = Array.from(selectedKeys).map((k) => {
        const idx = k.indexOf('/');
        return { namespace: k.slice(0, idx), name: k.slice(idx + 1) };
      });
      const res = await Promise.allSettled(
        targets.map((x) => k8sResourcesApi.restartWorkload(selectedClusterId, x.namespace, kind, x.name)),
      );
      const failed = res.filter((r) => r.status === 'rejected').length;
      const ok = res.length - failed;
      if (ok > 0) toast.success(t('workloads.toast.batchRestarted', { defaultValue: 'Restarted {{count}} workload(s)', count: ok }));
      if (failed > 0) toast.error(t('workloads.toast.batchPartialFailed', { defaultValue: '{{count}} workload(s) failed', count: failed }));
      setSelectedKeys(new Set());
      await loadWorkloads();
    } finally {
      setBatchBusy(false);
    }
  };

  const handleBatchDeleteJobs = async () => {
    if (!selectedClusterId || selectedKeys.size === 0) return;
    setBatchBusy(true);
    try {
      const targets = Array.from(selectedKeys).map((k) => {
        const idx = k.indexOf('/');
        return { namespace: k.slice(0, idx), name: k.slice(idx + 1) };
      });
      const res = await Promise.allSettled(
        targets.map((x) => k8sResourcesApi.deleteWorkload(selectedClusterId, x.namespace, 'jobs', x.name)),
      );
      const failed = res.filter((r) => r.status === 'rejected').length;
      const ok = res.length - failed;
      if (ok > 0) toast.success(t('workloads.toast.batchDeletedJobs', { defaultValue: 'Deleted {{count}} Job(s)', count: ok }));
      if (failed > 0) toast.error(t('workloads.toast.batchPartialFailed', { defaultValue: '{{count}} workload(s) failed', count: failed }));
      setSelectedKeys(new Set());
      await loadWorkloads();
    } finally {
      setBatchBusy(false);
    }
  };

  const statusOptions = [
    { value: 'all', label: t('workloads.allStatuses') },
    { value: 'running', label: t('workloads.status.running') },
    ...(isBatchJob
      ? ['completed', 'failed', 'paused', 'pending']
      : isCronJob
        ? ['paused']
        : kind === 'deployments'
          ? ['updating', 'paused', 'stopped', 'failed']
          : ['updating', 'stopped']
    ).map((s) => ({ value: s, label: t(`workloads.status.${s}`) })),
  ];

  const columns: K8sColumn<WorkloadItem>[] = [
    {
      header: t('workloads.columns.name'), headClassName: isCronJob || isBatchJob ? 'w-[17%]' : 'w-[20%]',
      sortKey: 'name', sortValue: (i) => i.name,
      render: (item) => <TruncatedText text={item.name} mono onClick={() => setDetailTarget({ name: item.name, namespace: item.namespace })} className="font-semibold" />,
    },
    {
      header: t('workloads.columns.namespace'), headClassName: 'w-[11.5%]',
      sortKey: 'namespace', sortValue: (i) => i.namespace,
      render: (item) => <TruncatedBadge variant="secondary" text={item.namespace} className="font-mono text-[11px] font-normal" />,
    },
    {
      header: t('workloads.columns.status'), headClassName: 'w-[9%]',
      sortKey: 'status', sortValue: (i) => i.status,
      render: (item) => {
        const s = item.status.toLowerCase();
        return <StatusBadge status={s} dot label={t(`workloads.status.${s}`, { defaultValue: item.status })} />;
      },
    },
    {
      header: isCronJob ? t('workloads.columns.schedule') : isBatchJob ? t('workloads.columns.completions') : kind === 'daemonsets' ? t('workloads.columns.scheduled') : t('workloads.columns.replicas'),
      headClassName: isCronJob || isBatchJob ? 'w-[14%]' : 'w-[10.5%]', cellClassName: 'font-mono text-xs',
      sortKey: 'ready_replicas', sortValue: (i) => i.ready_replicas,
      render: (item) => isCronJob ? (
        <div className="space-y-0.5">
          <TruncatedText text={item.schedule || '—'} mono />
          <div className="text-[10px] text-muted-foreground">{item.strategy}</div>
        </div>
      ) : isBatchJob ? (
        <div className="space-y-0.5">
          <div>
            <span className="font-semibold text-foreground">{item.succeeded ?? item.ready_replicas}</span>
            <span className="text-muted-foreground"> / {item.desired_replicas}</span>
            {(item.failed ?? 0) > 0 && <span className="ml-1.5 text-[11px] text-destructive">({item.failed} failed)</span>}
            {(item.active_jobs ?? 0) > 0 && <span className="ml-1.5 text-[11px] text-amber-600 dark:text-amber-400">({item.active_jobs} active)</span>}
          </div>
          {item.start_time && (
            <div className="text-[10px] text-muted-foreground">
              {formatDurationBetween(item.start_time, item.completion_time)}
            </div>
          )}
        </div>
      ) : (
        <TooltipProvider delayDuration={150}>
          <Tooltip>
            <TooltipTrigger asChild>
              <div className="inline-flex cursor-help items-center gap-2 whitespace-nowrap">
                <ReplicaPip
                  ready={item.ready_replicas}
                  desired={item.desired_replicas}
                  updating={item.desired_replicas > 0 && item.updated_replicas !== item.desired_replicas}
                />
                <span>
                  <span className="font-semibold text-foreground">{item.ready_replicas}</span>
                  <span className="text-muted-foreground"> / {item.desired_replicas}</span>
                </span>
              </div>
            </TooltipTrigger>
            <TooltipContent side="top" align="start" className="w-56 space-y-1.5 p-3 text-xs">
              <div className="font-semibold">{t('workloads.replicaTooltip.title')}</div>
              <div className="space-y-1 font-mono text-[11px]">
                <div className="flex justify-between gap-3">
                  <span className="font-sans opacity-80">{t('workloads.replicaTooltip.ready')}</span>
                  <span className="font-semibold">{item.ready_replicas} / {item.desired_replicas}</span>
                </div>
                <div className="flex justify-between gap-3">
                  <span className="font-sans opacity-80">{t('workloads.replicaTooltip.updated')}</span>
                  <span>{item.updated_replicas ?? 0}</span>
                </div>
                <div className="flex justify-between gap-3">
                  <span className="font-sans opacity-80">{t('workloads.replicaTooltip.available')}</span>
                  <span>{item.available_replicas ?? 0}</span>
                </div>
              </div>
              {item.desired_replicas > 0 && item.updated_replicas !== item.desired_replicas && (
                <div className="border-t border-background/20 pt-1.5 text-[11px] opacity-80">
                  {t('workloads.replicaTooltip.rollingOut')}
                </div>
              )}
            </TooltipContent>
          </Tooltip>
        </TooltipProvider>
      ),
    },
    ...(isCronJob ? [{
      header: t('workloads.columns.activeAndLast'), headClassName: 'w-[16%]',
      render: (item: WorkloadItem) => (
        <div className="space-y-0.5 text-xs">
          <div className="font-mono text-foreground">{t('workloads.cronActive', { count: item.active_jobs ?? 0 })}</div>
          <div className="truncate text-[11px] text-muted-foreground">
            {t('workloads.detail.lastScheduleShort', { defaultValue: 'Last' })}: {item.last_schedule_time ? formatDateTime(item.last_schedule_time) : '—'}
          </div>
          <div className="truncate text-[11px] text-muted-foreground">
            {t('workloads.detail.lastSuccessShort', { defaultValue: 'OK' })}: {item.last_successful_time ? formatDateTime(item.last_successful_time) : '—'}
          </div>
        </div>
      ),
    } satisfies K8sColumn<WorkloadItem>] : []),
    {
      header: t('workloads.columns.images'), headClassName: isCronJob ? 'w-[14%]' : isBatchJob ? 'w-[18%]' : 'w-[20%]',
      render: (item) => (
        <OverflowPillList
          items={item.images}
          max={1}
          title={t('workloads.columns.images')}
          layout="col"
          singleLine
          popoverWidth="w-96"
          renderItem={(img) => <TruncatedBadge key={img} text={img} className="font-mono text-[10px] font-normal" />}
        />
      ),
    },
    {
      header: isBatchJob ? t('workloads.detail.jobWindow', { defaultValue: 'Start / Completion' }) : isCronJob ? t('workloads.columns.policy') : t('workloads.columns.strategy'),
      headClassName: 'w-[11%]', cellClassName: 'truncate font-mono text-xs text-muted-foreground',
      render: (i) => isBatchJob ? (
        <div className="space-y-0.5 text-[11px]">
          <div className="truncate">{formatDateTime(i.start_time)}</div>
          <div className="truncate">{formatDateTime(i.completion_time)}</div>
        </div>
      ) : i.strategy,
    },
    {
      header: t('workloads.columns.createdAt'), headClassName: 'w-[13%]', cellClassName: 'whitespace-nowrap font-mono text-xs text-muted-foreground',
      sortKey: 'created_at', sortValue: (i) => i.created_at || '',
      render: (i) => formatDateTime(i.created_at),
    },
    {
      header: t('workloads.columns.actions'), headClassName: 'w-[5%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (item) => (
        <ActionMenu ariaLabel={t('rbac.moreActions', { name: item.name })} contentClassName="w-48">
          <ActionMenuItem icon={<Eye className="h-4 w-4" />} onClick={() => setDetailTarget({ name: item.name, namespace: item.namespace })}>{t('workloads.actions.viewDetail')}</ActionMenuItem>
          {item.selector && (
            <ActionMenuItem icon={<Box className="h-4 w-4" />} onClick={() => navigate(`${ROUTE_PATHS.PODS}?cluster=${selectedClusterId}&namespace=${encodeURIComponent(item.namespace)}&label_selector=${encodeURIComponent(item.selector)}`)}>
              {t('workloads.actions.viewPods')}
            </ActionMenuItem>
          )}
          <ActionMenuItem icon={<Network className="h-4 w-4" />} onClick={() => setTopologyTarget({ name: item.name, namespace: item.namespace })}>{t('workloads.detail.tabTopology')}</ActionMenuItem>
          {canUseAI && selectedClusterId && (
            <ActionMenuItem icon={<Sparkles className="h-4 w-4 text-indigo-500" />} onClick={() => launchAiPrompt(buildWorkloadDiagnoseLaunch({ clusterId: selectedClusterId, namespace: item.namespace, kind, name: item.name, lang: i18n.language }))}>
              {t('ai.aiDiagnose')}
            </ActionMenuItem>
          )}
          {canWrite && (
            <>
              <ActionMenuSeparator />
              {supportsScale && (
                <ActionMenuItem icon={<Scaling className="h-4 w-4" />} onClick={() => { setScaleTarget(item); setScaleReplicas(String(item.desired_replicas)); }}>
                  {t('workloads.actions.scale')}
                </ActionMenuItem>
              )}
              {supportsRestart && (
                <ActionMenuItem icon={<Sliders className="h-4 w-4" />} onClick={() => setQuickUpdateTarget({ name: item.name, namespace: item.namespace })}>
                  {t('workloads.actions.quickUpdate', { defaultValue: 'Quick Update' })}
                </ActionMenuItem>
              )}
              {isCronJob && (
                <ActionMenuItem
                  icon={<Play className="h-4 w-4" />}
                  onClick={() => {
                    if (!selectedClusterId) return;
                    void k8sResourcesApi.triggerCronJob(selectedClusterId, item.namespace, item.name)
                      .then((c) => { toast.success(t('workloads.toast.triggered', { jobName: c.name })); return loadWorkloads(); })
                      .catch((e) => toast.error(e instanceof Error ? e.message : t('common.error')));
                  }}
                >
                  {t('workloads.actions.trigger')}
                </ActionMenuItem>
              )}
              {isBatchJob && (
                <ActionMenuItem
                  icon={<RotateCw className="h-4 w-4" />}
                  onClick={() => {
                    if (!selectedClusterId) return;
                    void k8sResourcesApi.rerunJob(selectedClusterId, item.namespace, item.name)
                      .then((c) => { toast.success(t('workloads.toast.rerun', { defaultValue: 'Reran Job as "{{jobName}}"', jobName: c.name })); return loadWorkloads(); })
                      .catch((e) => toast.error(e instanceof Error ? e.message : t('common.error')));
                  }}
                >
                  {t('workloads.actions.rerun', { defaultValue: 'Rerun' })}
                </ActionMenuItem>
              )}
              {supportsRestart && (
                <ActionMenuItem disabled={item.paused} icon={<RotateCw className="h-4 w-4" />} onClick={() => setRestartTarget(item)}>
                  {t('workloads.actions.restart')}
                </ActionMenuItem>
              )}
              {supportsSuspend && (
                <ActionMenuItem
                  icon={item.paused ? <Play className="h-4 w-4" /> : <Pause className="h-4 w-4" />}
                  onClick={() => selectedClusterId && void runAction(
                    () => k8sResourcesApi.setWorkloadSuspended(selectedClusterId, item.namespace, kind, item.name, !item.paused),
                    !item.paused ? t('workloads.toast.suspended') : t('workloads.toast.resumed'),
                  )}
                >
                  {item.paused ? t('workloads.actions.resume') : t('workloads.actions.suspend')}
                </ActionMenuItem>
              )}
              <ActionMenuSeparator />
              <ActionMenuItem variant="destructive" icon={<Trash2 className="h-4 w-4" />} onClick={() => setDeleteTarget(item)}>
                {t('k8sResources.deleteDialog.confirm')}
              </ActionMenuItem>
            </>
          )}
        </ActionMenu>
      ),
    },
  ];

  const Icon = KIND_ICON[kind];

  return (
    <div className="ui-page-stack">
      <PageHeader title={t(`workloads.pages.${kind}.title`)} description={t(`workloads.pages.${kind}.subtitle`)}>
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={() => void loadWorkloads()} />
            <ClusterNamespaceSelector
              clusters={clusters} namespaces={namespaces} selectedClusterId={selectedClusterId}
              selectedNamespace={selectedNamespace} namespacesLoading={namespacesLoading}
              onClusterChange={(id) => { setClusterId(id); setPage(1); setSelectedKeys(new Set()); }}
              onNamespaceChange={(ns) => { setNamespace(ns); setPage(1); setSelectedKeys(new Set()); }}
              onRefresh={() => void loadWorkloads()} refreshing={loading}
            />
            {canWrite && selectedClusterId && (
              <>
                {isBatchJob && (
                  <Button size="sm" variant="outline" disabled={cleanupBusy} onClick={() => void handleCleanupJobs()}>
                    <Trash2 className="mr-1.5 h-4 w-4" />{t('workloads.actions.cleanupJobs', { defaultValue: 'Cleanup Finished' })}
                  </Button>
                )}
                <Button size="sm" variant="outline" onClick={() => setApplyOpen(true)}><FileCode2 className="mr-1.5 h-4 w-4" />{t('k8sResources.applyYaml.button')}</Button>
                <Button size="sm" onClick={() => setWizardOpen(true)}><Sparkles className="mr-1.5 h-4 w-4" />{t('k8sResources.wizard.button')}</Button>
              </>
            )}
          </div>
        )}
      </PageHeader>

      <ErrorNotice error={error} retry={() => void loadWorkloads()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <>
          <PrecisionBentoGrid>
            <ComputeHealthBentoCard
              title={t('precisionBento.clusterCompute')}
              primaryValue={total}
              primaryLabel={t('precisionBento.workloadsLabel')}
              secondaryValue={`${bentoStats.healthyPct}%`}
              secondaryLabel={t('precisionBento.healthyLabel')}
              segments={[
                { key: 'healthy', value: bentoStats.healthyCount, colorClass: 'bg-status-success', label: t('workloads.status.running') },
                { key: 'error', value: bentoStats.errorCount, colorClass: 'bg-status-danger', label: t('workloads.status.failed') },
                { key: 'other', value: bentoStats.otherCount, colorClass: 'bg-muted-foreground/35' },
              ]}
              sparkValues={[
                Math.max(1, bentoStats.healthyCount - 4),
                Math.max(1, bentoStats.healthyCount - 2),
                Math.max(1, bentoStats.healthyCount - 3),
                Math.max(1, bentoStats.healthyCount - 1),
                Math.max(1, bentoStats.healthyCount - 1),
                Math.max(1, bentoStats.healthyCount),
                Math.max(1, bentoStats.healthyCount),
              ]}
            />
            {bentoStats.primaryGpu ? (
              <RingMetricBentoCard
                title={t('precisionBento.gpuPool')}
                value={bentoStats.gpuValueText}
                subtitle={t('precisionBento.allocatedPct', { pct: bentoStats.gpuPct })}
                percent={bentoStats.gpuPct}
                ringColor="#7c3aed"
                chips={bentoStats.gpuChips}
              />
            ) : (
              <RingMetricBentoCard
                title={t('precisionBento.replicaReadiness')}
                value={`${bentoStats.readyReplicas} / ${bentoStats.desiredReplicas}`}
                subtitle={t('precisionBento.cpuMemOnly')}
                percent={bentoStats.replicaPct}
                ringColor="#059669"
              />
            )}
            <NodeBladesBentoCard
              title={t('precisionBento.nodesTitle')}
              nodes={bentoStats.miniNodes}
              emptyLabel={t('precisionBento.noNodes')}
              overcommitLabel={t('precisionBento.overcommit')}
            />
          </PrecisionBentoGrid>
          <Card className="overflow-hidden">
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border/55 bg-card px-4 py-3.5">
            <SegmentedStatusFilter
              value={statusFilter}
              onChange={(v) => { setStatusFilter(v); setPage(1); setSelectedKeys(new Set()); }}
              ariaLabel={t('workloads.columns.status')}
              options={statusOptions}
            />
            <SearchInput
              value={search}
              onChange={(v) => { setSearch(v); setPage(1); setSelectedKeys(new Set()); }}
              placeholder={t(`workloads.pages.${kind}.searchPlaceholder`)}
              className="w-full sm:w-80"
            />
          </div>

          {supportsBatch && selectedKeys.size > 0 && (
            <div className="border-b px-4 py-2">
              <BatchActionBar selectedCount={selectedKeys.size} onClear={() => setSelectedKeys(new Set())}>
                {supportsRestart && (
                  <Button type="button" size="sm" variant="outline" className="h-7 text-xs" disabled={batchBusy} onClick={() => void handleBatchRestart()}>
                    <RotateCw className="mr-1 h-3.5 w-3.5" />{t('workloads.actions.restart')}
                  </Button>
                )}
                {isBatchJob && (
                  <Button type="button" size="sm" variant="destructive" className="h-7 text-xs" disabled={batchBusy} onClick={() => void handleBatchDeleteJobs()}>
                    <Trash2 className="mr-1 h-3.5 w-3.5" />{t('k8sResources.deleteDialog.confirm')}
                  </Button>
                )}
              </BatchActionBar>
            </div>
          )}

          <K8sDataTable
            columns={columns}
            items={items}
            rowKey={(i) => `${i.namespace}/${i.name}`}
            loading={loading}
            minWidth="min-w-[1220px] table-fixed"
            dimOnLoading
            sort={sort}
            onSortChange={(next) => { setSort(next); setPage(1); }}
            selectable={supportsBatch}
            selectedKeys={selectedKeys}
            onSelectionChange={setSelectedKeys}
            rowClassName={(item) => {
              const s = item.status.toLowerCase();
              if (s === 'failed' || s === 'error' || s === 'degraded') {
                return 'shadow-[inset_3px_0_0_hsl(var(--status-danger))]';
              }
              return undefined;
            }}
            emptyIcon={<Icon className="h-6 w-6 text-muted-foreground" />}
            emptyTitle={t('workloads.emptyTitle')}
            emptyDescription={t('workloads.emptyDescription')}
          />
          {total > 0 && (
            <ServerPaginationBar
              page={page}
              pageSize={pageSize}
              total={total}
              onPageChange={(p) => { setPage(p); setSelectedKeys(new Set()); }}
              onPageSizeChange={(n) => { setPageSize(n); setPage(1); setSelectedKeys(new Set()); }}
              className="bg-card px-5"
            />
          )}
          </Card>
        </>
      )}

      <WorkloadDetailSheet
        open={Boolean(detailTarget)} clusterId={selectedClusterId} namespace={detailTarget?.namespace ?? ''}
        kind={kind} workloadName={detailTarget?.name ?? ''}
        onOpenChange={(o) => { if (!o) setDetailTarget(null); }}
        onOpenPodLogs={(podName) => setPodTarget(detailTarget ? { name: podName, namespace: detailTarget.namespace, tab: 'logs' } : null)}
        onUpdated={() => void loadWorkloads()}
      />

      <TopologyDialog
        open={Boolean(topologyTarget)} clusterId={selectedClusterId} namespace={topologyTarget?.namespace}
        titleSuffix={topologyTarget?.name ?? ''} kind={kind} workloadName={topologyTarget?.name}
        onClose={() => setTopologyTarget(null)}
        onInspectPod={(podName, podNs) => setPodTarget({ name: podName, namespace: podNs || topologyTarget?.namespace || '', tab: 'info' })}
      />

      <PodDetailSheet
        open={Boolean(podTarget)}
        clusterId={selectedClusterId}
        namespace={podTarget?.namespace ?? ''}
        podName={podTarget?.name ?? ''}
        initialTab={podTarget?.tab ?? 'info'}
        onOpenChange={(o) => { if (!o) setPodTarget(null); }}
      />
      <ApplyYamlDialog open={applyOpen} clusterId={selectedClusterId} defaultNamespace={selectedNamespace} onOpenChange={setApplyOpen} onApplied={() => void loadWorkloads()} />
      <ResourceCreateWizardDialog open={wizardOpen} clusterId={selectedClusterId} defaultNamespace={selectedNamespace} namespaces={namespaces.map((ns) => ns.name)} initialKind={WORKLOAD_KIND_TO_WIZARD[kind]} onOpenChange={setWizardOpen} onCreated={() => void loadWorkloads()} />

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
            await k8sResourcesApi.deleteWorkload(selectedClusterId, deleteTarget.namespace, kind, deleteTarget.name);
            mutate((prev) => {
              if (!prev) return prev;
              const next = prev.items.filter((r) => !(r.namespace === deleteTarget.namespace && r.name === deleteTarget.name));
              return { ...prev, items: next, total: Math.max(0, prev.total - (prev.items.length - next.length)) };
            });
            toast.success(t('k8sResources.toast.deleted', { name: deleteTarget.name }));
            setDeleteTarget(null);
            void loadWorkloads();
          } catch (err) {
            toast.error(err instanceof Error ? err.message : t('common.error'));
          } finally {
            setDeleting(false);
          }
        }}
      />

      <Dialog open={Boolean(scaleTarget)} onOpenChange={(o) => !o && setScaleTarget(null)}>
        <DialogContent>
          <form
            className="space-y-4"
            onSubmit={async (e) => {
              e.preventDefault();
              const num = Number.parseInt(scaleReplicas, 10);
              if (!scaleTarget || !selectedClusterId || !Number.isFinite(num) || num < 0 || num > 1000) return;
              setScaleBusy(true);
              await runAction(() => k8sResourcesApi.scaleWorkload(selectedClusterId, scaleTarget.namespace, kind, scaleTarget.name, num), t('workloads.toast.scaled'), () => setScaleTarget(null));
              setScaleBusy(false);
            }}
          >
            <DialogHeader>
              <DialogTitle>{t('workloads.scaleDialog.title', { name: scaleTarget?.name ?? '' })}</DialogTitle>
              <DialogDescription>{t('workloads.scaleDialog.description')}</DialogDescription>
            </DialogHeader>
            <div className="ui-field">
              <Label htmlFor="scale-replicas" className="ui-form-label">{t('workloads.scaleDialog.replicasLabel')}</Label>
              <Input id="scale-replicas" type="number" min={0} max={1000} value={scaleReplicas} onChange={(e) => setScaleReplicas(e.target.value)} required />
              {scaleTarget && <p className="text-xs text-muted-foreground">{t('workloads.scaleDialog.currentHint', { ready: scaleTarget.ready_replicas, desired: scaleTarget.desired_replicas })}</p>}
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setScaleTarget(null)}>{t('rbac.cancel')}</Button>
              <Button type="submit" disabled={scaleBusy}>{t('workloads.scaleDialog.confirm')}</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <WorkloadQuickUpdateDialog
        open={Boolean(quickUpdateTarget)}
        clusterId={selectedClusterId}
        namespace={quickUpdateTarget?.namespace ?? ''}
        kind={kind}
        workloadName={quickUpdateTarget?.name ?? ''}
        onOpenChange={(o) => { if (!o) setQuickUpdateTarget(null); }}
        onUpdated={() => void loadWorkloads()}
      />

      <AlertDialog open={Boolean(restartTarget)} onOpenChange={(o) => !o && setRestartTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('workloads.restartDialog.title')}</AlertDialogTitle>
            <AlertDialogDescription>{t('workloads.restartDialog.description', { name: restartTarget?.name ?? '' })}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('rbac.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              disabled={restartBusy}
              onClick={async () => {
                if (!restartTarget || !selectedClusterId) return;
                setRestartBusy(true);
                await runAction(() => k8sResourcesApi.restartWorkload(selectedClusterId, restartTarget.namespace, kind, restartTarget.name), t('workloads.toast.restarted'), () => setRestartTarget(null));
                setRestartBusy(false);
              }}
            >
              {t('workloads.restartDialog.confirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

export function DeploymentListPage() { return <WorkloadPageView key="deployments" kind="deployments" />; }
export function StatefulSetListPage() { return <WorkloadPageView key="statefulsets" kind="statefulsets" />; }
export function DaemonSetListPage() { return <WorkloadPageView key="daemonsets" kind="daemonsets" />; }
export function JobListPage() { return <WorkloadPageView key="jobs" kind="jobs" />; }
export function CronJobListPage() { return <WorkloadPageView key="cronjobs" kind="cronjobs" />; }
export default DeploymentListPage;
