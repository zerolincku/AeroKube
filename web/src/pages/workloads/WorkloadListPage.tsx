import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import {
  Box, CheckSquare, Clock, Cpu, Database, Eye, FileCode2, Layers,
  Network, Pause, Play, RotateCw, Scaling, Sparkles, Trash2,
} from 'lucide-react';
import { toast } from 'sonner';
import { k8sResourcesApi, type WorkloadItem, type WorkloadKind } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { ROUTE_PATHS } from '@/config/paths';
import { formatDateTime } from '@/lib/format';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ClusterNamespaceSelector, NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useFetchData } from '@/hooks/use-fetch-data';
import { WorkloadDetailSheet } from '@/components/resource-actions/WorkloadDetailSheet';
import { PodDetailSheet } from '@/components/resource-actions/PodDetailSheet';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { ResourceCreateWizardDialog } from '@/components/resource-actions/ResourceCreateWizardDialog';
import type { WizardResourceKind } from '@/lib/k8s-resource-wizard';
import {
  ConfirmDeleteDialog, K8sDataTable, SearchInput, SelectFilter,
  TopologyDialog, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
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
  const { t } = useTranslation();
  const navigate = useNavigate();
  const canWrite = can(useStore((s) => s.identity), 'workloads.write');
  const {
    clusters, clustersLoaded, namespaces, namespacesLoading,
    selectedClusterId, selectedNamespace, setClusterId, setNamespace,
  } = useClusterNamespaceContext();

  const [search, setSearch] = useState('');
  const [statusFilter, setStatusFilter] = useState('all');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [detailTarget, setDetailTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [topologyTarget, setTopologyTarget] = useState<{ name: string; namespace: string } | null>(null);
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

  const isBatchJob = kind === 'jobs', isCronJob = kind === 'cronjobs';
  const supportsScale = kind === 'deployments' || kind === 'statefulsets';
  const supportsRestart = supportsScale || kind === 'daemonsets';
  const supportsSuspend = isCronJob || isBatchJob || kind === 'deployments';

  const fetchWorkloads = useCallback(async () => {
    if (!selectedClusterId || !selectedNamespace) return { items: [] as WorkloadItem[], total: 0, page: 1, page_size: pageSize };
    return k8sResourcesApi.listWorkloads(selectedClusterId, selectedNamespace, kind, {
      page, page_size: pageSize, search: search.trim() || undefined, status: statusFilter === 'all' ? undefined : statusFilter,
    });
  }, [selectedClusterId, selectedNamespace, kind, page, pageSize, search, statusFilter]);

  const { data: workloadPage, loading, error, refetch: loadWorkloads, mutate } = useFetchData(fetchWorkloads, {
    requestKey: `${selectedClusterId}:${selectedNamespace}:${kind}:${page}:${pageSize}:${search}:${statusFilter}`,
  });

  const items = workloadPage?.items ?? [];
  const total = workloadPage?.total ?? 0;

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

  const statusOptions = [
    { value: 'all', label: t('workloads.allStatuses') },
    { value: 'running', label: t('workloads.status.running') },
    ...(isBatchJob
      ? ['completed', 'failed', 'paused', 'pending']
      : isCronJob
      ? ['paused']
      : ['updating', 'paused', 'stopped', 'failed']
    ).map((s) => ({ value: s, label: t(`workloads.status.${s}`) })),
  ];

  const columns: K8sColumn<WorkloadItem>[] = [
    { header: t('workloads.columns.name'), headClassName: 'w-[19%]', render: (item) => <TruncatedText text={item.name} mono onClick={() => setDetailTarget({ name: item.name, namespace: item.namespace })} className="font-medium hover:text-primary hover:underline" /> },
    { header: t('workloads.columns.namespace'), headClassName: 'w-[12%]', render: (item) => <TruncatedBadge variant="secondary" text={item.namespace} className="font-mono text-[11px] font-normal" /> },
    {
      header: t('workloads.columns.status'), headClassName: 'w-[10%]',
      render: (item) => {
        const s = item.status.toLowerCase();
        return <StatusBadge status={s} dot label={t(`workloads.status.${s}`, { defaultValue: item.status })} />;
      },
    },
    {
      header: isCronJob ? t('workloads.columns.schedule') : isBatchJob ? t('workloads.columns.completions') : kind === 'daemonsets' ? t('workloads.columns.scheduled') : t('workloads.columns.replicas'),
      headClassName: 'w-[13%]', cellClassName: 'font-mono text-xs',
      render: (item) => isCronJob ? (
        <TruncatedText text={item.schedule || '—'} mono />
      ) : isBatchJob ? (
        <>
          <span className="font-semibold text-foreground">{item.succeeded ?? item.ready_replicas}</span>
          <span className="text-muted-foreground"> / {item.desired_replicas}</span>
          {(item.active_jobs ?? 0) > 0 && <span className="ml-1.5 text-[11px] text-amber-600 dark:text-amber-400">({item.active_jobs} active)</span>}
        </>
      ) : (
        <>
          <span className="font-semibold text-foreground">{item.ready_replicas}</span>
          <span className="text-muted-foreground"> / {item.desired_replicas}</span>
        </>
      ),
    },
    {
      header: isCronJob ? t('workloads.columns.activeAndLast') : t('workloads.columns.images'), headClassName: 'w-[18%]',
      render: (item) => isCronJob ? (
        <div className="space-y-0.5 text-xs">
          <div className="font-mono text-foreground">{t('workloads.cronActive', { count: item.active_jobs ?? 0 })}</div>
          <div className="truncate text-[11px] text-muted-foreground">{item.last_schedule_time ? formatDateTime(item.last_schedule_time) : '—'}</div>
        </div>
      ) : (
        <div className="flex min-w-0 flex-wrap gap-1">
          {item.images.slice(0, 2).map((img) => <TruncatedBadge key={img} text={img} className="font-mono text-[10px] font-normal" />)}
          {item.images.length > 2 && <Badge variant="secondary" className="text-[10px]">+{item.images.length - 2}</Badge>}
        </div>
      ),
    },
    { header: isCronJob ? t('workloads.columns.policy') : t('workloads.columns.strategy'), headClassName: 'w-[9%]', cellClassName: 'truncate font-mono text-xs text-muted-foreground', render: (i) => i.strategy },
    { header: t('workloads.columns.createdAt'), headClassName: 'w-[13%]', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (i) => formatDateTime(i.created_at) },
    {
      header: t('workloads.columns.actions'), headClassName: 'w-[6%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (item) => (
        <ActionMenu ariaLabel={t('rbac.moreActions', { name: item.name })} contentClassName="w-48">
          <ActionMenuItem icon={<Eye className="h-4 w-4" />} onClick={() => setDetailTarget({ name: item.name, namespace: item.namespace })}>{t('workloads.actions.viewDetail')}</ActionMenuItem>
          <ActionMenuItem icon={<Network className="h-4 w-4" />} onClick={() => setTopologyTarget({ name: item.name, namespace: item.namespace })}>{t('workloads.detail.tabTopology')}</ActionMenuItem>
          {item.selector && (
            <ActionMenuItem icon={<Box className="h-4 w-4" />} onClick={() => navigate(`${ROUTE_PATHS.PODS}?cluster=${selectedClusterId}&namespace=${encodeURIComponent(item.namespace)}&label_selector=${encodeURIComponent(item.selector)}`)}>
              {t('workloads.actions.viewPods')}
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
                <ActionMenuItem disabled={item.paused} icon={<RotateCw className="h-4 w-4" />} onClick={() => setRestartTarget(item)}>
                  {t('workloads.actions.restart')}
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
            <ClusterNamespaceSelector
              clusters={clusters} namespaces={namespaces} selectedClusterId={selectedClusterId}
              selectedNamespace={selectedNamespace} namespacesLoading={namespacesLoading}
              onClusterChange={(id) => { setClusterId(id); setPage(1); }}
              onNamespaceChange={(ns) => { setNamespace(ns); setPage(1); }}
              onRefresh={() => void loadWorkloads()} refreshing={loading}
            />
            {canWrite && selectedClusterId && (
              <>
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
        <Card className="overflow-hidden">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b bg-muted/20 p-4">
            <SearchInput value={search} onChange={(v) => { setSearch(v); setPage(1); }} placeholder={t(`workloads.pages.${kind}.searchPlaceholder`)} />
            <SelectFilter value={statusFilter} onChange={(v) => { setStatusFilter(v); setPage(1); }} ariaLabel={t('workloads.columns.status')} options={statusOptions} />
          </div>
          <K8sDataTable columns={columns} items={items} rowKey={(i) => `${i.namespace}/${i.name}`} loading={loading} minWidth="min-w-[1120px] table-fixed" dimOnLoading emptyIcon={<Icon className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('workloads.emptyTitle')} emptyDescription={t('workloads.emptyDescription')} />
          {total > 0 && <ServerPaginationBar page={page} pageSize={pageSize} total={total} onPageChange={setPage} onPageSizeChange={(n) => { setPageSize(n); setPage(1); }} className="bg-background px-5" />}
        </Card>
      )}

      <WorkloadDetailSheet
        open={Boolean(detailTarget)} clusterId={selectedClusterId} namespace={detailTarget?.namespace ?? ''}
        kind={kind} workloadName={detailTarget?.name ?? ''}
        onOpenChange={(o) => { if (!o) setDetailTarget(null); }}
        onOpenPodLogs={(podName) => setLogPodTarget(detailTarget ? { name: podName, namespace: detailTarget.namespace } : null)}
      />

      <TopologyDialog
        open={Boolean(topologyTarget)} clusterId={selectedClusterId} namespace={topologyTarget?.namespace}
        titleSuffix={topologyTarget?.name ?? ''} kind={kind} workloadName={topologyTarget?.name}
        onClose={() => setTopologyTarget(null)}
        onInspectPod={(podName, podNs) => setLogPodTarget({ name: podName, namespace: podNs || topologyTarget?.namespace || '' })}
      />

      <PodDetailSheet open={Boolean(logPodTarget)} clusterId={selectedClusterId} namespace={logPodTarget?.namespace ?? ''} podName={logPodTarget?.name ?? ''} initialTab="logs" onOpenChange={(o) => { if (!o) setLogPodTarget(null); }} />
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

export function DeploymentListPage() { return <WorkloadPageView kind="deployments" />; }
export function StatefulSetListPage() { return <WorkloadPageView kind="statefulsets" />; }
export function DaemonSetListPage() { return <WorkloadPageView kind="daemonsets" />; }
export function JobListPage() { return <WorkloadPageView kind="jobs" />; }
export function CronJobListPage() { return <WorkloadPageView kind="cronjobs" />; }
export default DeploymentListPage;
