import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import {
  Box,
  CheckSquare,
  Clock,
  Cpu,
  Database,
  Eye,
  FileCode2,
  Layers,
  Network,
  Pause,
  Play,
  RotateCw,
  Scaling,
  Search,
  Sparkles,
  Trash2,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type WorkloadItem,
  type WorkloadKind,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { ROUTE_PATHS } from '@/config/paths';
import { formatDateTime } from '@/lib/format';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import {
  ClusterNamespaceSelector,
  NoActiveClusterCard,
} from '@/components/clusters/ClusterNamespaceSelector';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useFetchData } from '@/hooks/use-fetch-data';
import { WorkloadDetailSheet } from '@/components/resource-actions/WorkloadDetailSheet';
import { WorkloadTopologyGraph } from '@/components/resource-actions/WorkloadTopologyGraph';
import { PodDetailSheet } from '@/components/resource-actions/PodDetailSheet';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { ResourceCreateWizardDialog } from '@/components/resource-actions/ResourceCreateWizardDialog';
import type { WizardResourceKind } from '@/lib/k8s-resource-wizard';
import { Badge } from '@/components/ui/badge';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { StatusBadge } from '@/components/ui/status-badge';
import { EmptyState } from '@/components/ui/empty-state';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import { ActionMenu, ActionMenuItem, ActionMenuSeparator } from '@/components/ActionMenu';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

const WORKLOAD_KIND_TO_WIZARD: Record<WorkloadKind, WizardResourceKind> = {
  deployments: 'Deployment',
  statefulsets: 'StatefulSet',
  daemonsets: 'DaemonSet',
  jobs: 'Job',
  cronjobs: 'CronJob',
};

function WorkloadPageView({ kind }: { kind: WorkloadKind }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const identity = useStore((state) => state.identity);
  const canWrite = can(identity, 'workloads.write');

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

  const [search, setSearch] = useState('');
  const [statusFilter, setStatusFilter] = useState('all');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);

  const [detailTarget, setDetailTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [topologyTarget, setTopologyTarget] = useState<{ name: string; namespace: string } | null>(
    null,
  );
  const [logPodTarget, setLogPodTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [applyOpen, setApplyOpen] = useState(false);
  const [wizardOpen, setWizardOpen] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<WorkloadItem | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [scaleTarget, setScaleTarget] = useState<WorkloadItem | null>(null);
  const [scaleReplicas, setScaleReplicas] = useState('1');
  const [scaleBusy, setScaleBusy] = useState(false);

  const [restartTarget, setRestartTarget] = useState<WorkloadItem | null>(null);
  const [restartBusy, setRestartBusy] = useState(false);

  const isBatchJob = kind === 'jobs';
  const isCronJob = kind === 'cronjobs';
  const supportsScale = kind === 'deployments' || kind === 'statefulsets';
  const supportsRestart =
    kind === 'deployments' || kind === 'statefulsets' || kind === 'daemonsets';
  const supportsSuspend = kind === 'cronjobs' || kind === 'jobs' || kind === 'deployments';

  const fetchWorkloads = useCallback(async () => {
    if (!selectedClusterId || !selectedNamespace) {
      return { items: [] as WorkloadItem[], total: 0, page: 1, page_size: pageSize };
    }
    return k8sResourcesApi.listWorkloads(selectedClusterId, selectedNamespace, kind, {
      page,
      page_size: pageSize,
      search: search.trim() || undefined,
      status: statusFilter === 'all' ? undefined : statusFilter,
    });
  }, [selectedClusterId, selectedNamespace, kind, page, pageSize, search, statusFilter]);

  const {
    data: workloadPage,
    loading,
    error,
    refetch: loadWorkloads,
    mutate: mutateWorkloads,
  } = useFetchData(fetchWorkloads, {
    requestKey: `${selectedClusterId}:${selectedNamespace}:${kind}:${page}:${pageSize}:${search}:${statusFilter}`,
  });

  const items = workloadPage?.items ?? [];
  const total = workloadPage?.total ?? 0;

  const replaceWorkloadItem = useCallback(
    (updated?: WorkloadItem) => {
      if (!updated?.name) return;
      mutateWorkloads((prev) => {
        if (!prev) return prev;
        return {
          ...prev,
          items: prev.items.map((row) =>
            row.namespace === updated.namespace && row.name === updated.name ? updated : row,
          ),
        };
      });
    },
    [mutateWorkloads],
  );

  const removeWorkloadItem = useCallback(
    (namespace: string, name: string) => {
      mutateWorkloads((prev) => {
        if (!prev) return prev;
        const nextItems = prev.items.filter(
          (row) => !(row.namespace === namespace && row.name === name),
        );
        return {
          ...prev,
          items: nextItems,
          total: Math.max(0, prev.total - (prev.items.length - nextItems.length)),
        };
      });
    },
    [mutateWorkloads],
  );

  const handleScaleSubmit = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!scaleTarget || !selectedClusterId) return;
    const num = Number.parseInt(scaleReplicas, 10);
    if (!Number.isFinite(num) || num < 0 || num > 1000) return;

    setScaleBusy(true);
    try {
      const updated = await k8sResourcesApi.scaleWorkload(
        selectedClusterId,
        scaleTarget.namespace,
        kind,
        scaleTarget.name,
        num,
      );
      replaceWorkloadItem(updated);
      toast.success(t('workloads.toast.scaled'));
      setScaleTarget(null);
      await loadWorkloads();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setScaleBusy(false);
    }
  };

  const handleRestartConfirm = async () => {
    if (!restartTarget || !selectedClusterId) return;
    setRestartBusy(true);
    try {
      const updated = await k8sResourcesApi.restartWorkload(
        selectedClusterId,
        restartTarget.namespace,
        kind,
        restartTarget.name,
      );
      replaceWorkloadItem(updated);
      toast.success(t('workloads.toast.restarted'));
      setRestartTarget(null);
      await loadWorkloads();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setRestartBusy(false);
    }
  };

  const handleTriggerCronJob = async (item: WorkloadItem) => {
    if (!selectedClusterId) return;
    try {
      const created = await k8sResourcesApi.triggerCronJob(
        selectedClusterId,
        item.namespace,
        item.name,
      );
      toast.success(t('workloads.toast.triggered', { jobName: created.name }));
      await loadWorkloads();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    }
  };

  const handleToggleSuspend = async (item: WorkloadItem) => {
    if (!selectedClusterId) return;
    const nextSuspended = !item.paused;
    try {
      const updated = await k8sResourcesApi.setWorkloadSuspended(
        selectedClusterId,
        item.namespace,
        kind,
        item.name,
        nextSuspended,
      );
      replaceWorkloadItem(updated);
      toast.success(
        nextSuspended ? t('workloads.toast.suspended') : t('workloads.toast.resumed'),
      );
      await loadWorkloads();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    }
  };

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t(`workloads.pages.${kind}.title`)}
        description={t(`workloads.pages.${kind}.subtitle`)}
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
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
              onRefresh={() => void loadWorkloads()}
              refreshing={loading}
            />
            {canWrite && selectedClusterId && (
              <>
                <Button size="sm" variant="outline" onClick={() => setApplyOpen(true)}>
                  <FileCode2 className="mr-1.5 h-4 w-4" />
                  {t('k8sResources.applyYaml.button')}
                </Button>
                <Button size="sm" onClick={() => setWizardOpen(true)}>
                  <Sparkles className="mr-1.5 h-4 w-4" />
                  {t('k8sResources.wizard.button')}
                </Button>
              </>
            )}
          </div>
        )}
      </PageHeader>

      <ErrorNotice error={error} retry={() => void loadWorkloads()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <Card className="overflow-hidden">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b bg-muted/20 p-4">
            <div className="relative w-full sm:w-80">
              <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={search}
                onChange={(e) => {
                  setSearch(e.target.value);
                  setPage(1);
                }}
                placeholder={t(`workloads.pages.${kind}.searchPlaceholder`)}
                className="pl-9"
              />
            </div>
            <div className="w-40">
              <Select
                value={statusFilter}
                onValueChange={(val) => {
                  setStatusFilter(val);
                  setPage(1);
                }}
              >
                <SelectTrigger aria-label={t('workloads.columns.status')}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{t('workloads.allStatuses')}</SelectItem>
                  <SelectItem value="running">{t('workloads.status.running')}</SelectItem>
                  {isBatchJob ? (
                    <>
                      <SelectItem value="completed">{t('workloads.status.completed')}</SelectItem>
                      <SelectItem value="failed">{t('workloads.status.failed')}</SelectItem>
                      <SelectItem value="paused">{t('workloads.status.paused')}</SelectItem>
                      <SelectItem value="pending">{t('workloads.status.pending')}</SelectItem>
                    </>
                  ) : isCronJob ? (
                    <SelectItem value="paused">{t('workloads.status.paused')}</SelectItem>
                  ) : (
                    <>
                      <SelectItem value="updating">{t('workloads.status.updating')}</SelectItem>
                      <SelectItem value="paused">{t('workloads.status.paused')}</SelectItem>
                      <SelectItem value="stopped">{t('workloads.status.stopped')}</SelectItem>
                      <SelectItem value="failed">{t('workloads.status.failed')}</SelectItem>
                    </>
                  )}
                </SelectContent>
              </Select>
            </div>
          </div>

          {!loading && items.length === 0 ? (
            <CardContent className="py-12">
              <EmptyState
                icon={
                  kind === 'deployments' ? (
                    <Layers className="h-6 w-6 text-muted-foreground" />
                  ) : kind === 'statefulsets' ? (
                    <Database className="h-6 w-6 text-muted-foreground" />
                  ) : kind === 'daemonsets' ? (
                    <Cpu className="h-6 w-6 text-muted-foreground" />
                  ) : kind === 'jobs' ? (
                    <CheckSquare className="h-6 w-6 text-muted-foreground" />
                  ) : (
                    <Clock className="h-6 w-6 text-muted-foreground" />
                  )
                }
                title={t('workloads.emptyTitle')}
                description={t('workloads.emptyDescription')}
              />
            </CardContent>
          ) : (
            <div className="overflow-x-auto">
              <Table className="min-w-[1120px] table-fixed">
                <TableHeader>
                  <TableRow className="bg-muted/25">
                    <TableHead className="w-[19%]">{t('workloads.columns.name')}</TableHead>
                    <TableHead className="w-[12%]">{t('workloads.columns.namespace')}</TableHead>
                    <TableHead className="w-[10%]">{t('workloads.columns.status')}</TableHead>
                    <TableHead className="w-[13%]">
                      {isCronJob
                        ? t('workloads.columns.schedule')
                        : isBatchJob
                        ? t('workloads.columns.completions')
                        : kind === 'daemonsets'
                        ? t('workloads.columns.scheduled')
                        : t('workloads.columns.replicas')}
                    </TableHead>
                    <TableHead className="w-[18%]">
                      {isCronJob ? t('workloads.columns.activeAndLast') : t('workloads.columns.images')}
                    </TableHead>
                    <TableHead className="w-[9%]">
                      {isCronJob ? t('workloads.columns.policy') : t('workloads.columns.strategy')}
                    </TableHead>
                    <TableHead className="w-[13%]">{t('workloads.columns.createdAt')}</TableHead>
                    <TableHead className="w-[6%] pr-4 text-right">{t('workloads.columns.actions')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody className={loading ? 'opacity-60 transition-opacity' : 'transition-opacity'}>
                  {loading && items.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={8} className="h-24 text-center text-muted-foreground">
                        {t('rbac.loading')}
                      </TableCell>
                    </TableRow>
                  ) : (
                    items.map((item) => {
                      const statusKey = item.status.toLowerCase();
                      return (
                        <TableRow key={`${item.namespace}/${item.name}`}>
                          <TableCell>
                            <TruncatedText
                              text={item.name}
                              mono
                              onClick={() =>
                                setDetailTarget({ name: item.name, namespace: item.namespace })
                              }
                              className="font-medium hover:text-primary hover:underline"
                            />
                          </TableCell>
                          <TableCell>
                            <TruncatedBadge
                              variant="secondary"
                              text={item.namespace}
                              className="font-mono text-[11px] font-normal"
                            />
                          </TableCell>
                          <TableCell>
                            <StatusBadge
                              status={statusKey}
                              dot
                              label={t(`workloads.status.${statusKey}`, { defaultValue: item.status })}
                            />
                          </TableCell>
                          <TableCell className="font-mono text-xs">
                            {isCronJob ? (
                              <TruncatedText text={item.schedule || '—'} mono />
                            ) : isBatchJob ? (
                              <>
                                <span className="font-semibold text-foreground">{item.succeeded ?? item.ready_replicas}</span>
                                <span className="text-muted-foreground"> / {item.desired_replicas}</span>
                                {(item.active_jobs ?? 0) > 0 && (
                                  <span className="ml-1.5 text-[11px] text-amber-600 dark:text-amber-400">
                                    ({item.active_jobs} active)
                                  </span>
                                )}
                              </>
                            ) : (
                              <>
                                <span className="font-semibold text-foreground">{item.ready_replicas}</span>
                                <span className="text-muted-foreground"> / {item.desired_replicas}</span>
                              </>
                            )}
                          </TableCell>
                          <TableCell>
                            {isCronJob ? (
                              <div className="space-y-0.5 text-xs">
                                <div className="font-mono text-foreground">
                                  {t('workloads.cronActive', { count: item.active_jobs ?? 0 })}
                                </div>
                                <div className="truncate text-[11px] text-muted-foreground">
                                  {item.last_schedule_time ? formatDateTime(item.last_schedule_time) : '—'}
                                </div>
                              </div>
                            ) : (
                              <div className="flex min-w-0 flex-wrap gap-1">
                                {item.images.slice(0, 2).map((img) => (
                                  <TruncatedBadge
                                    key={img}
                                    text={img}
                                    className="font-mono text-[10px] font-normal"
                                  />
                                ))}
                                {item.images.length > 2 && (
                                  <Badge variant="secondary" className="text-[10px]">
                                    +{item.images.length - 2}
                                  </Badge>
                                )}
                              </div>
                            )}
                          </TableCell>
                          <TableCell className="truncate font-mono text-xs text-muted-foreground">
                            {item.strategy}
                          </TableCell>
                          <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                            {formatDateTime(item.created_at)}
                          </TableCell>
                          <TableCell className="pr-4 text-right">
                            <ActionMenu
                              ariaLabel={t('rbac.moreActions', { name: item.name })}
                              contentClassName="w-48"
                            >
                              <ActionMenuItem
                                icon={<Eye className="h-4 w-4" />}
                                onClick={() =>
                                  setDetailTarget({ name: item.name, namespace: item.namespace })
                                }
                              >
                                {t('workloads.actions.viewDetail')}
                              </ActionMenuItem>
                              <ActionMenuItem
                                icon={<Network className="h-4 w-4" />}
                                onClick={() =>
                                  setTopologyTarget({ name: item.name, namespace: item.namespace })
                                }
                              >
                                {t('workloads.detail.tabTopology')}
                              </ActionMenuItem>
                              {item.selector && (
                                <ActionMenuItem
                                  icon={<Box className="h-4 w-4" />}
                                  onClick={() =>
                                    navigate(
                                      `${ROUTE_PATHS.PODS}?cluster=${selectedClusterId}&namespace=${encodeURIComponent(item.namespace)}&label_selector=${encodeURIComponent(item.selector)}`,
                                    )
                                  }
                                >
                                  {t('workloads.actions.viewPods')}
                                </ActionMenuItem>
                              )}
                              {canWrite && (
                                <>
                                  <ActionMenuSeparator />
                                  {supportsScale && (
                                    <ActionMenuItem
                                      icon={<Scaling className="h-4 w-4" />}
                                      onClick={() => {
                                        setScaleTarget(item);
                                        setScaleReplicas(String(item.desired_replicas));
                                      }}
                                    >
                                      {t('workloads.actions.scale')}
                                    </ActionMenuItem>
                                  )}
                                  {supportsRestart && (
                                    <ActionMenuItem
                                      disabled={item.paused}
                                      icon={<RotateCw className="h-4 w-4" />}
                                      onClick={() => setRestartTarget(item)}
                                    >
                                      {t('workloads.actions.restart')}
                                    </ActionMenuItem>
                                  )}
                                  {isCronJob && (
                                    <ActionMenuItem
                                      icon={<Play className="h-4 w-4" />}
                                      onClick={() => void handleTriggerCronJob(item)}
                                    >
                                      {t('workloads.actions.trigger')}
                                    </ActionMenuItem>
                                  )}
                                  {supportsSuspend && (
                                    <ActionMenuItem
                                      icon={
                                        item.paused ? (
                                          <Play className="h-4 w-4" />
                                        ) : (
                                          <Pause className="h-4 w-4" />
                                        )
                                      }
                                      onClick={() => void handleToggleSuspend(item)}
                                    >
                                      {item.paused
                                        ? t('workloads.actions.resume')
                                        : t('workloads.actions.suspend')}
                                    </ActionMenuItem>
                                  )}
                                  <ActionMenuSeparator />
                                  <ActionMenuItem
                                    variant="destructive"
                                    icon={<Trash2 className="h-4 w-4" />}
                                    onClick={() => setDeleteTarget(item)}
                                  >
                                    {t('k8sResources.deleteDialog.confirm')}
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

      <WorkloadDetailSheet
        open={Boolean(detailTarget)}
        clusterId={selectedClusterId}
        namespace={detailTarget?.namespace ?? ''}
        kind={kind}
        workloadName={detailTarget?.name ?? ''}
        onOpenChange={(open) => {
          if (!open) setDetailTarget(null);
        }}
        onOpenPodLogs={(podName) =>
          setLogPodTarget(detailTarget ? { name: podName, namespace: detailTarget.namespace } : null)
        }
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
              kind={kind}
              workloadName={topologyTarget.name}
              onInspectPod={(podName, podNs) =>
                setLogPodTarget({ name: podName, namespace: podNs || topologyTarget.namespace })
              }
            />
          )}
        </DialogContent>
      </Dialog>

      <PodDetailSheet
        open={Boolean(logPodTarget)}
        clusterId={selectedClusterId}
        namespace={logPodTarget?.namespace ?? ''}
        podName={logPodTarget?.name ?? ''}
        initialTab="logs"
        onOpenChange={(open) => {
          if (!open) setLogPodTarget(null);
        }}
      />

      <ApplyYamlDialog
        open={applyOpen}
        clusterId={selectedClusterId}
        defaultNamespace={selectedNamespace}
        onOpenChange={setApplyOpen}
        onApplied={() => void loadWorkloads()}
      />

      <ResourceCreateWizardDialog
        open={wizardOpen}
        clusterId={selectedClusterId}
        defaultNamespace={selectedNamespace}
        namespaces={namespaces.map((ns) => ns.name)}
        initialKind={WORKLOAD_KIND_TO_WIZARD[kind]}
        onOpenChange={setWizardOpen}
        onCreated={() => void loadWorkloads()}
      />

      <Dialog
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => {
          if (!open && !deleting) setDeleteTarget(null);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('k8sResources.deleteDialog.title')}</DialogTitle>
            <DialogDescription>
              {t('k8sResources.deleteDialog.description', { name: deleteTarget?.name ?? '' })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" disabled={deleting} onClick={() => setDeleteTarget(null)}>
              {t('common.actions.cancel')}
            </Button>
            <Button
              variant="destructive"
              disabled={deleting}
              onClick={async () => {
                if (!deleteTarget || !selectedClusterId) return;
                setDeleting(true);
                try {
                  await k8sResourcesApi.deleteWorkload(
                    selectedClusterId,
                    deleteTarget.namespace,
                    kind,
                    deleteTarget.name,
                  );
                  removeWorkloadItem(deleteTarget.namespace, deleteTarget.name);
                  toast.success(t('k8sResources.toast.deleted', { name: deleteTarget.name }));
                  setDeleteTarget(null);
                  void loadWorkloads();
                } catch (err) {
                  toast.error(err instanceof Error ? err.message : t('common.error'));
                } finally {
                  setDeleting(false);
                }
              }}
            >
              {t('k8sResources.deleteDialog.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={Boolean(scaleTarget)} onOpenChange={(open) => !open && setScaleTarget(null)}>
        <DialogContent>
          <form onSubmit={handleScaleSubmit} className="space-y-4">
            <DialogHeader>
              <DialogTitle>
                {t('workloads.scaleDialog.title', { name: scaleTarget?.name ?? '' })}
              </DialogTitle>
              <DialogDescription>{t('workloads.scaleDialog.description')}</DialogDescription>
            </DialogHeader>
            <div className="ui-field">
              <Label htmlFor="scale-replicas" className="ui-form-label">
                {t('workloads.scaleDialog.replicasLabel')}
              </Label>
              <Input
                id="scale-replicas"
                type="number"
                min={0}
                max={1000}
                value={scaleReplicas}
                onChange={(e) => setScaleReplicas(e.target.value)}
                required
              />
              {scaleTarget && (
                <p className="text-xs text-muted-foreground">
                  {t('workloads.scaleDialog.currentHint', {
                    ready: scaleTarget.ready_replicas,
                    desired: scaleTarget.desired_replicas,
                  })}
                </p>
              )}
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setScaleTarget(null)}>
                {t('rbac.cancel')}
              </Button>
              <Button type="submit" disabled={scaleBusy}>
                {t('workloads.scaleDialog.confirm')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <AlertDialog
        open={Boolean(restartTarget)}
        onOpenChange={(open) => !open && setRestartTarget(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('workloads.restartDialog.title')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('workloads.restartDialog.description', { name: restartTarget?.name ?? '' })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('rbac.cancel')}</AlertDialogCancel>
            <AlertDialogAction disabled={restartBusy} onClick={() => void handleRestartConfirm()}>
              {t('workloads.restartDialog.confirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

export function DeploymentListPage() {
  return <WorkloadPageView kind="deployments" />;
}

export function StatefulSetListPage() {
  return <WorkloadPageView kind="statefulsets" />;
}

export function DaemonSetListPage() {
  return <WorkloadPageView kind="daemonsets" />;
}

export function JobListPage() {
  return <WorkloadPageView kind="jobs" />;
}

export function CronJobListPage() {
  return <WorkloadPageView kind="cronjobs" />;
}

export default DeploymentListPage;
