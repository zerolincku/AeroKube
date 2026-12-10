import { useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  FileDiff, Network, Pause, Play, RefreshCw, RotateCcw, RotateCw, Scaling,
  Sliders, Sparkles, Terminal,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi, type DeploymentRevisionItem, type HPAItem, type K8sEventItem, type PDBItem,
  type PodItem, type WorkloadDetail, type WorkloadItem,
  type WorkloadKind, type WorkloadLogsResult,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { buildWorkloadDiagnoseLaunch } from '@/lib/ai-diagnose';
import { formatDateTime } from '@/lib/format';
import { buildDisplayDiffRows, computeLineDiff } from '@/lib/line-diff';
import { EventsListPanel, QuickActionButton, TopologyDialog } from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { StatusBadge } from '@/components/ui/status-badge';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { PodDetailSheet } from './PodDetailSheet';
import { ContainerVolumeMountsList, PodVolumesList } from './VolumeDisplay';
import { WorkloadQuickUpdateDialog } from './WorkloadQuickUpdateDialog';
import { YamlEditorWithDiff } from './YamlEditorWithDiff';

export function formatDurationBetween(start?: string, end?: string): string {
  if (!start) return '—';
  const s = new Date(start).getTime();
  if (Number.isNaN(s)) return '—';
  const e = end ? new Date(end).getTime() : Date.now();
  if (Number.isNaN(e) || e < s) return '—';
  const sec = Math.floor((e - s) / 1000);
  if (sec < 60) return `${sec}s`;
  const min = Math.floor(sec / 60);
  if (min < 60) return `${min}m ${sec % 60}s`;
  const hr = Math.floor(min / 60);
  return `${hr}h ${min % 60}m`;
}

function KVSection({ title, map }: { title: string; map?: Record<string, string> }) {
  const entries = Object.entries(map ?? {}).sort(([a], [b]) => a.localeCompare(b));
  return (
    <div className="space-y-2">
      <h3 className="text-xs font-semibold text-muted-foreground">{title}</h3>
      {entries.length === 0 ? (
        <span className="text-xs text-muted-foreground">—</span>
      ) : (
        <div className="flex flex-wrap gap-1.5">
          {entries.map(([k, v]) => (
            <Badge key={k} variant="secondary" className="h-auto max-w-full py-0.5 break-all font-mono text-[11px] font-normal whitespace-normal">
              {k}={v}
            </Badge>
          ))}
        </div>
      )}
    </div>
  );
}

export function WorkloadDetailSheet({
  open, clusterId, namespace, kind, workloadName, onOpenChange, onOpenPodLogs, onUpdated,
}: {
  open: boolean; clusterId: string; namespace: string; kind: WorkloadKind; workloadName: string;
  onOpenChange: (open: boolean) => void;
  onOpenPodLogs: (podName: string) => void;
  onUpdated?: () => void;
}) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-x-hidden overflow-y-auto sm:max-w-4xl">
        {open && clusterId && namespace && workloadName && (
          <WorkloadDetailBody
            key={`${clusterId}:${namespace}:${kind}:${workloadName}`}
            clusterId={clusterId}
            namespace={namespace}
            kind={kind}
            workloadName={workloadName}
            onOpenPodLogs={onOpenPodLogs}
            onUpdated={onUpdated}
          />
        )}
      </SheetContent>
    </Sheet>
  );
}

function WorkloadDetailBody({
  clusterId, namespace, kind, workloadName, onOpenPodLogs, onUpdated,
}: {
  clusterId: string; namespace: string; kind: WorkloadKind; workloadName: string;
  onOpenPodLogs: (podName: string) => void;
  onUpdated?: () => void;
}) {
  const { t, i18n } = useTranslation();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'workloads.write');
  const canUseAI = can(identity, 'ai.use');
  const [detail, setDetail] = useState<WorkloadDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [pods, setPods] = useState<PodItem[]>([]);
  const [podsLoading, setPodsLoading] = useState(false);
  const [events, setEvents] = useState<K8sEventItem[]>([]);
  const [eventsLoading, setEventsLoading] = useState(false);
  const [revisions, setRevisions] = useState<DeploymentRevisionItem[]>([]);
  const [revisionsLoading, setRevisionsLoading] = useState(false);
  const [cronJobs, setCronJobs] = useState<WorkloadItem[]>([]);
  const [cronJobsLoading, setCronJobsLoading] = useState(false);
  const [linkedHPAs, setLinkedHPAs] = useState<HPAItem[]>([]);
  const [linkedPDBs, setLinkedPDBs] = useState<PDBItem[]>([]);
  const [reloadTick, setReloadTick] = useState(0);

  // Action states
  const [topologyOpen, setTopologyOpen] = useState(false);
  const [inspectPod, setInspectPod] = useState<{ name: string; namespace: string; tab: 'info' | 'logs' } | null>(null);
  const [scaleOpen, setScaleOpen] = useState(false);
  const [scaleReplicas, setScaleReplicas] = useState('1');
  const [actionBusy, setActionBusy] = useState(false);

  // Quick update modal state
  const [quickOpen, setQuickOpen] = useState(false);

  // Revision rollback & diff state
  const [rollbackTarget, setRollbackTarget] = useState<DeploymentRevisionItem | null>(null);
  const [rollingBack, setRollingBack] = useState(false);
  const [diffTarget, setDiffTarget] = useState<DeploymentRevisionItem | null>(null);

  // Aggregated workload logs state
  const [aggLogs, setAggLogs] = useState<WorkloadLogsResult | null>(null);
  const [aggLogsLoading, setAggLogsLoading] = useState(false);
  const [aggContainer, setAggContainer] = useState('');
  const [aggTail, setAggTail] = useState('200');
  const [aggSince, setAggSince] = useState('0');
  const [aggTimestamps, setAggTimestamps] = useState(true);
  const [aggPrevious, setAggPrevious] = useState(false);
  const [aggSearch, setAggSearch] = useState('');

  const supportsScale = kind === 'deployments' || kind === 'statefulsets';
  const supportsRestart = supportsScale || kind === 'daemonsets';
  const supportsRevisions = kind === 'deployments' || kind === 'statefulsets' || kind === 'daemonsets';
  const supportsSuspend = kind === 'deployments' || kind === 'jobs' || kind === 'cronjobs';

  const loadRevisions = useCallback(async () => {
    if (!supportsRevisions) { setRevisions([]); return; }
    setRevisionsLoading(true);
    try {
      const res = await k8sResourcesApi.listWorkloadRevisions(clusterId, namespace, kind, workloadName);
      setRevisions(res.items ?? []);
    } catch {
      setRevisions([]);
    } finally {
      setRevisionsLoading(false);
    }
  }, [clusterId, namespace, kind, workloadName, supportsRevisions]);

  const loadAggregatedLogs = useCallback(async () => {
    setAggLogsLoading(true);
    try {
      const res = await k8sResourcesApi.getWorkloadLogs(clusterId, namespace, kind, workloadName, {
        container: aggContainer || undefined,
        tail_lines: Number.parseInt(aggTail, 10) || 200,
        since_seconds: Number.parseInt(aggSince, 10) > 0 ? Number.parseInt(aggSince, 10) : undefined,
        timestamps: aggTimestamps,
        previous: aggPrevious,
      });
      setAggLogs(res);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setAggLogsLoading(false);
    }
  }, [clusterId, namespace, kind, workloadName, aggContainer, aggTail, aggSince, aggTimestamps, aggPrevious, t]);

  useEffect(() => {
    let active = true;
    queueMicrotask(async () => {
      if (!active) return;
      setLoading(true);
      setPodsLoading(true);
      setEventsLoading(true);
      if (kind === 'cronjobs') setCronJobsLoading(true);

      const detailReq = k8sResourcesApi.getWorkload(clusterId, namespace, kind, workloadName);
      const podsReq = k8sResourcesApi
        .listWorkloadPods(clusterId, namespace, kind, workloadName, { page: 1, page_size: 200 })
        .catch(async () => {
          const res = await detailReq.catch(() => null);
          return k8sResourcesApi
            .listPods(clusterId, namespace, {
              page: 1,
              page_size: 200,
              label_selector: res?.selector || undefined,
            })
            .catch(() => ({ items: [] as PodItem[] }));
        });
      const eventsReq = k8sResourcesApi
        .listWorkloadEvents(clusterId, namespace, kind, workloadName, { page: 1, page_size: 200 })
        .catch(async () => {
          const [podsFallback, evRes] = await Promise.all([
            podsReq,
            k8sResourcesApi.listEvents(clusterId, namespace, { page: 1, page_size: 200 }).catch(() => ({ items: [] as K8sEventItem[] })),
          ]);
          const podNames = new Set((podsFallback.items ?? []).map((p) => p.name));
          const filtered = (evRes.items ?? []).filter((ev) => {
            if (ev.involved_name === workloadName) return true;
            if (ev.involved_kind === 'Pod' && podNames.has(ev.involved_name)) return true;
            if (ev.involved_kind === 'ReplicaSet' && ev.involved_name.startsWith(`${workloadName}-`)) return true;
            return false;
          });
          return { items: filtered };
        });
      const cronReq = kind === 'cronjobs'
        ? k8sResourcesApi.listCronJobJobs(clusterId, namespace, workloadName, { page: 1, page_size: 50 }).catch(() => ({ items: [] as WorkloadItem[] }))
        : Promise.resolve({ items: [] as WorkloadItem[] });
      const hpaReq = k8sResourcesApi.listHPAs(clusterId, namespace, { page: 1, page_size: 100 }).catch(() => ({ items: [] as HPAItem[] }));
      const pdbReq = k8sResourcesApi.listPDBs(clusterId, namespace, { page: 1, page_size: 100 }).catch(() => ({ items: [] as PDBItem[] }));

      if (supportsRevisions) void loadRevisions();

      try {
        const [res, podsRes, eventsRes, cronRes, hpaRes, pdbRes] = await Promise.all([
          detailReq, podsReq, eventsReq, cronReq, hpaReq, pdbReq,
        ]);
        if (!active) return;
        setDetail(res);
        setPods(podsRes.items ?? []);
        setEvents(eventsRes.items ?? []);
        setCronJobs(cronRes.items ?? []);

        const expectedTargetKind = kind === 'deployments' ? 'Deployment' : kind === 'statefulsets' ? 'StatefulSet' : '';
        setLinkedHPAs((hpaRes.items ?? []).filter((h) => h.target_name === workloadName && (!expectedTargetKind || h.target_kind === expectedTargetKind)));
        setLinkedPDBs((pdbRes.items ?? []).filter((p) => !res.selector || !p.selector || p.selector === res.selector || res.selector.includes(p.selector)));
      } catch (err) {
        if (active) toast.error(err instanceof Error ? err.message : t('common.error'));
      } finally {
        if (active) {
          setLoading(false);
          setPodsLoading(false);
          setEventsLoading(false);
          setCronJobsLoading(false);
        }
      }
    });
    return () => { active = false; };
  }, [clusterId, namespace, kind, workloadName, reloadTick, supportsRevisions, loadRevisions, t]);

  const currentRev = useMemo(() => revisions.find((r) => r.current) ?? revisions[0] ?? null, [revisions]);
  const revDiff = useMemo(() => {
    if (!diffTarget?.pod_template_yaml || !currentRev?.pod_template_yaml) return { lines: [], added: 0, removed: 0 };
    return computeLineDiff(currentRev.pod_template_yaml, diffTarget.pod_template_yaml);
  }, [diffTarget, currentRev]);
  const revDiffRows = useMemo(() => buildDisplayDiffRows(revDiff.lines, false, 3), [revDiff.lines]);

  const filteredAggLogLines = useMemo(() => {
    if (!aggLogs?.content) return [];
    const lines = aggLogs.content.split('\n');
    const q = aggSearch.trim().toLowerCase();
    return q ? lines.filter((l) => l.toLowerCase().includes(q)) : lines;
  }, [aggLogs, aggSearch]);

  const statusKey = (detail?.status || 'running').toLowerCase();

  return (
    <>
      <SheetHeader className="space-y-2.5 pr-8">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
            <span>{t('workloads.detail.title', { name: workloadName })}</span>
            <Badge variant="secondary" className="font-mono text-xs font-normal">{namespace}</Badge>
            {detail && <StatusBadge status={statusKey} dot label={t(`workloads.status.${statusKey}`, { defaultValue: detail.status })} />}
          </SheetTitle>
          <Button type="button" size="sm" variant="outline" className="h-7 px-2.5 text-xs" disabled={loading} onClick={() => setReloadTick((v) => v + 1)}>
            <RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
            {t('common.refresh')}
          </Button>
        </div>
        <SheetDescription className="sr-only">{t('workloads.detail.title', { name: workloadName })}</SheetDescription>

        {detail && (
          <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
            <QuickActionButton tone="cyan" onClick={() => setTopologyOpen(true)}>
              <Network className="mr-1.5 h-3.5 w-3.5" />{t('workloads.detail.tabTopology')}
            </QuickActionButton>
            {canUseAI && (
              <QuickActionButton tone="indigo" onClick={() => launchAiPrompt(buildWorkloadDiagnoseLaunch({ clusterId, namespace, kind, name: workloadName, lang: i18n.language }))}>
                <Sparkles className="mr-1.5 h-3.5 w-3.5" />{t('ai.aiDiagnose')}
              </QuickActionButton>
            )}
            {canWrite && (
              <>
                {supportsScale && (
                  <QuickActionButton tone="sky" onClick={() => { setScaleReplicas(String(detail.desired_replicas)); setScaleOpen(true); }}>
                    <Scaling className="mr-1.5 h-3.5 w-3.5" />{t('workloads.actions.scale')}
                  </QuickActionButton>
                )}
                {supportsRestart && (
                  <QuickActionButton tone="violet" onClick={() => setQuickOpen(true)}>
                    <Sliders className="mr-1.5 h-3.5 w-3.5" />{t('workloads.actions.quickUpdate', { defaultValue: 'Quick Update' })}
                  </QuickActionButton>
                )}
                {kind === 'cronjobs' && (
                  <QuickActionButton
                    tone="emerald"
                    disabled={actionBusy}
                    onClick={async () => {
                      setActionBusy(true);
                      try {
                        const created = await k8sResourcesApi.triggerCronJob(clusterId, namespace, workloadName);
                        toast.success(t('workloads.toast.triggered', { jobName: created.name }));
                        onUpdated?.();
                        setReloadTick((v) => v + 1);
                      } catch (err) { toast.error(err instanceof Error ? err.message : t('common.error')); }
                      finally { setActionBusy(false); }
                    }}
                  >
                    <Play className="mr-1.5 h-3.5 w-3.5" />{t('workloads.actions.trigger')}
                  </QuickActionButton>
                )}
                {kind === 'jobs' && (
                  <QuickActionButton
                    tone="cyan"
                    disabled={actionBusy}
                    onClick={async () => {
                      setActionBusy(true);
                      try {
                        const rerun = await k8sResourcesApi.rerunJob(clusterId, namespace, workloadName);
                        toast.success(t('workloads.toast.rerun', { defaultValue: 'Reran Job as "{{jobName}}"', jobName: rerun.name }));
                        onUpdated?.();
                        setReloadTick((v) => v + 1);
                      } catch (err) { toast.error(err instanceof Error ? err.message : t('common.error')); }
                      finally { setActionBusy(false); }
                    }}
                  >
                    <RotateCw className="mr-1.5 h-3.5 w-3.5" />{t('workloads.actions.rerun', { defaultValue: 'Rerun' })}
                  </QuickActionButton>
                )}
                {supportsRestart && (
                  <QuickActionButton
                    tone="cyan"
                    disabled={actionBusy || detail.paused}
                    onClick={async () => {
                      setActionBusy(true);
                      try {
                        await k8sResourcesApi.restartWorkload(clusterId, namespace, kind, workloadName);
                        toast.success(t('workloads.toast.restarted'));
                        onUpdated?.();
                        setReloadTick((v) => v + 1);
                      } catch (err) { toast.error(err instanceof Error ? err.message : t('common.error')); }
                      finally { setActionBusy(false); }
                    }}
                  >
                    <RotateCw className="mr-1.5 h-3.5 w-3.5" />{t('workloads.actions.restart')}
                  </QuickActionButton>
                )}
                {supportsSuspend && (
                  <QuickActionButton
                    tone={detail.paused ? 'emerald' : 'amber'}
                    disabled={actionBusy}
                    onClick={async () => {
                      setActionBusy(true);
                      try {
                        await k8sResourcesApi.setWorkloadSuspended(clusterId, namespace, kind, workloadName, !detail.paused);
                        toast.success(!detail.paused ? t('workloads.toast.suspended') : t('workloads.toast.resumed'));
                        onUpdated?.();
                        setReloadTick((v) => v + 1);
                      } catch (err) { toast.error(err instanceof Error ? err.message : t('common.error')); }
                      finally { setActionBusy(false); }
                    }}
                  >
                    {detail.paused ? <Play className="mr-1.5 h-3.5 w-3.5" /> : <Pause className="mr-1.5 h-3.5 w-3.5" />}
                    {detail.paused ? t('workloads.actions.resume') : t('workloads.actions.suspend')}
                  </QuickActionButton>
                )}
              </>
            )}
          </div>
        )}
      </SheetHeader>

      {loading && !detail ? (
        <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
      ) : !detail ? (
        <div className="py-16 text-center text-sm text-muted-foreground">{t('common.error')}</div>
      ) : (
        <Tabs defaultValue="info" className="mt-4 space-y-4">
          <TabsList className="flex-wrap">
            <TabsTrigger value="info">{t('workloads.detail.tabInfo')}</TabsTrigger>
            <TabsTrigger value="pods">{t('workloads.detail.tabPods')} ({pods.length})</TabsTrigger>
            <TabsTrigger value="logs" onClick={() => { if (!aggLogs) void loadAggregatedLogs(); }}>
              {t('workloads.detail.tabAggLogs', { defaultValue: 'Logs' })}
            </TabsTrigger>
            {supportsRevisions && <TabsTrigger value="revisions">{t('workloads.detail.tabRevisions')} ({revisions.length})</TabsTrigger>}
            {kind === 'cronjobs' && (
              <TabsTrigger value="cronjobs">{t('workloads.detail.tabExecutedJobs', { defaultValue: 'Executed Jobs' })} ({cronJobs.length})</TabsTrigger>
            )}
            <TabsTrigger value="events">{t('workloads.detail.tabEvents')} ({events.length})</TabsTrigger>
            <TabsTrigger value="yaml">{t('workloads.detail.tabYaml')}</TabsTrigger>
          </TabsList>

          <TabsContent value="info" className="space-y-5">
            <dl className="grid gap-3 rounded-lg border p-4 text-sm sm:grid-cols-2 lg:grid-cols-3">
              <div><dt className="text-xs text-muted-foreground">{t('workloads.columns.namespace')}</dt><dd className="mt-1 font-mono font-medium">{detail.namespace}</dd></div>
              <div>
                <dt className="text-xs text-muted-foreground">{kind === 'cronjobs' ? t('workloads.columns.policy') : t('workloads.detail.strategy')}</dt>
                <dd className="mt-1 font-mono font-medium">
                  {detail.strategy}
                  {(detail.max_surge || detail.max_unavailable) && (
                    <span className="ml-1.5 text-xs font-normal text-muted-foreground">
                      (surge {detail.max_surge || '—'}, unavail {detail.max_unavailable || '—'})
                    </span>
                  )}
                </dd>
              </div>
              {kind === 'cronjobs' ? (
                <>
                  <div><dt className="text-xs text-muted-foreground">{t('workloads.columns.schedule')}</dt><dd className="mt-1 font-mono font-medium">{detail.schedule || '—'}{detail.timezone ? ` (${detail.timezone})` : ''}</dd></div>
                  <div><dt className="text-xs text-muted-foreground">{t('workloads.detail.activeJobs', { defaultValue: 'Active Jobs' })}</dt><dd className="mt-1 font-mono">{detail.active_jobs ?? 0}</dd></div>
                  <div><dt className="text-xs text-muted-foreground">{t('workloads.detail.lastScheduleTime')}</dt><dd className="mt-1 font-mono text-xs">{formatDateTime(detail.last_schedule_time)}</dd></div>
                  <div><dt className="text-xs text-muted-foreground">{t('workloads.detail.lastSuccessTime', { defaultValue: 'Last Successful Time' })}</dt><dd className="mt-1 font-mono text-xs">{formatDateTime(detail.last_successful_time)}</dd></div>
                  {detail.next_schedule_time && (
                    <div><dt className="text-xs text-muted-foreground">{t('workloads.detail.nextScheduleTime', { defaultValue: 'Next Schedule' })}</dt><dd className="mt-1 font-mono text-xs">{formatDateTime(detail.next_schedule_time)}</dd></div>
                  )}
                  {(detail.successful_jobs_history_limit !== undefined || detail.failed_jobs_history_limit !== undefined) && (
                    <div><dt className="text-xs text-muted-foreground">{t('workloads.detail.historyLimits', { defaultValue: 'History Limits (Succ/Fail)' })}</dt><dd className="mt-1 font-mono text-xs">{detail.successful_jobs_history_limit ?? '—'} / {detail.failed_jobs_history_limit ?? '—'}</dd></div>
                  )}
                </>
              ) : kind === 'jobs' ? (
                <>
                  <div><dt className="text-xs text-muted-foreground">{t('workloads.columns.completions')}</dt><dd className="mt-1 font-mono font-medium">{detail.succeeded ?? detail.ready_replicas} / {detail.desired_replicas} (failed: {detail.failed ?? 0})</dd></div>
                  <div><dt className="text-xs text-muted-foreground">{t('workloads.detail.jobDuration', { defaultValue: 'Duration' })}</dt><dd className="mt-1 font-mono text-xs">{formatDurationBetween(detail.start_time, detail.completion_time)}</dd></div>
                  <div><dt className="text-xs text-muted-foreground">{t('workloads.detail.startTime', { defaultValue: 'Start Time' })}</dt><dd className="mt-1 font-mono text-xs">{formatDateTime(detail.start_time)}</dd></div>
                  <div><dt className="text-xs text-muted-foreground">{t('workloads.detail.completionTime', { defaultValue: 'Completion Time' })}</dt><dd className="mt-1 font-mono text-xs">{formatDateTime(detail.completion_time)}</dd></div>
                  <div><dt className="text-xs text-muted-foreground">{t('workloads.detail.jobPolicies', { defaultValue: 'Parallelism / Backoff' })}</dt><dd className="mt-1 font-mono text-xs">{detail.parallelism ?? '—'} / {detail.backoff_limit ?? '—'}</dd></div>
                  {(detail.active_deadline_seconds !== undefined || detail.ttl_seconds_after_finished !== undefined) && (
                    <div><dt className="text-xs text-muted-foreground">Deadline / TTL</dt><dd className="mt-1 font-mono text-xs">{detail.active_deadline_seconds ?? '—'}s / {detail.ttl_seconds_after_finished ?? '—'}s</dd></div>
                  )}
                  {detail.owner_cronjob && (
                    <div><dt className="text-xs text-muted-foreground">{t('workloads.detail.ownerCronJob', { defaultValue: 'Parent CronJob' })}</dt><dd className="mt-1 font-mono text-xs">{detail.owner_cronjob}</dd></div>
                  )}
                </>
              ) : (
                <>
                  <div><dt className="text-xs text-muted-foreground">{t('workloads.columns.replicas')}</dt><dd className="mt-1 font-mono font-medium">{detail.ready_replicas} / {detail.desired_replicas}</dd></div>
                  <div><dt className="text-xs text-muted-foreground">{t('workloads.detail.updatedAvailable', { defaultValue: 'Updated / Available' })}</dt><dd className="mt-1 font-mono text-xs">{detail.updated_replicas} / {detail.available_replicas}</dd></div>
                </>
              )}

              {kind === 'statefulsets' && (
                <>
                  {detail.pod_management_policy && <div><dt className="text-xs text-muted-foreground">Pod Management</dt><dd className="mt-1 font-mono text-xs">{detail.pod_management_policy}</dd></div>}
                  {detail.partition !== undefined && <div><dt className="text-xs text-muted-foreground">Update Partition</dt><dd className="mt-1 font-mono text-xs">{detail.partition}</dd></div>}
                </>
              )}
              {kind === 'daemonsets' && (detail.number_misscheduled !== undefined || detail.number_unavailable !== undefined) && (
                <div><dt className="text-xs text-muted-foreground">Misscheduled / Unavailable</dt><dd className="mt-1 font-mono text-xs">{detail.number_misscheduled ?? 0} / {detail.number_unavailable ?? 0}</dd></div>
              )}

              <div><dt className="text-xs text-muted-foreground">{t('workloads.detail.selector')}</dt><dd className="mt-1 break-all font-mono text-xs">{detail.selector || '—'}</dd></div>
              <div><dt className="text-xs text-muted-foreground">{t('workloads.columns.createdAt')}</dt><dd className="mt-1 font-mono text-xs">{formatDateTime(detail.created_at)}</dd></div>
              {detail.service_name && <div><dt className="text-xs text-muted-foreground">{t('workloads.detail.serviceName')}</dt><dd className="mt-1 font-mono text-xs">{detail.service_name}</dd></div>}
              {detail.restarted_at && <div><dt className="text-xs text-muted-foreground">{t('workloads.detail.restartedAt')}</dt><dd className="mt-1 font-mono text-xs">{formatDateTime(detail.restarted_at)}</dd></div>}
            </dl>

            {(detail.service_account_name || detail.node_selector || (detail.affinity_summary?.length ?? 0) > 0 || (detail.tolerations?.length ?? 0) > 0) && (
              <div className="space-y-2 rounded-lg border p-4 text-xs">
                <h3 className="text-sm font-semibold">{t('workloads.detail.schedulingTitle', { defaultValue: 'Scheduling & Identity' })}</h3>
                <div className="grid gap-2 sm:grid-cols-2">
                  {detail.service_account_name && (
                    <div><span className="text-muted-foreground">ServiceAccount: </span><span className="font-mono font-medium">{detail.service_account_name}</span></div>
                  )}
                  {detail.node_selector && Object.keys(detail.node_selector).length > 0 && (
                    <div>
                      <span className="text-muted-foreground">nodeSelector: </span>
                      <span className="font-mono">{Object.entries(detail.node_selector).map(([k, v]) => `${k}=${v}`).join(', ')}</span>
                    </div>
                  )}
                </div>
                {(detail.affinity_summary?.length ?? 0) > 0 && (
                  <div className="flex flex-wrap gap-1.5">
                    {detail.affinity_summary!.map((af, idx) => (
                      <Badge key={idx} variant="outline" className="h-auto max-w-full py-0.5 break-all whitespace-normal font-mono text-[10px]">{af}</Badge>
                    ))}
                  </div>
                )}
                {(detail.tolerations?.length ?? 0) > 0 && (
                  <div className="flex flex-wrap gap-1.5">
                    {detail.tolerations!.map((tol, idx) => (
                      <Badge key={idx} variant="secondary" className="h-auto max-w-full py-0.5 break-all whitespace-normal font-mono text-[10px]">
                        {tol.key || '*'}{tol.operator ? ` ${tol.operator}` : ''}{tol.value ? `=${tol.value}` : ''}{tol.effect ? `:${tol.effect}` : ''}
                      </Badge>
                    ))}
                  </div>
                )}
              </div>
            )}

            {(linkedHPAs.length > 0 || linkedPDBs.length > 0) && (
              <div className="grid gap-3 sm:grid-cols-2">
                {linkedHPAs.map((hpa) => (
                  <div key={hpa.name} className="space-y-1 rounded-lg border bg-muted/20 p-3 text-xs">
                    <div className="flex items-center justify-between">
                      <span className="font-mono font-semibold">HPA: {hpa.name}</span>
                      <Badge variant="outline" className="font-mono text-[10px]">{hpa.current_replicas}/{hpa.desired_replicas} (min {hpa.min_replicas}, max {hpa.max_replicas})</Badge>
                    </div>
                    <div className="font-mono text-[11px] text-muted-foreground">{hpa.metrics_summary.join(' · ') || '—'}</div>
                  </div>
                ))}
                {linkedPDBs.map((pdb) => (
                  <div key={pdb.name} className="space-y-1 rounded-lg border bg-muted/20 p-3 text-xs">
                    <div className="flex items-center justify-between">
                      <span className="font-mono font-semibold">PDB: {pdb.name}</span>
                      <Badge variant={pdb.disruptions_allowed === 0 ? 'destructive' : 'outline'} className="font-mono text-[10px]">
                        allowed {pdb.disruptions_allowed} · healthy {pdb.current_healthy}/{pdb.desired_healthy}
                      </Badge>
                    </div>
                    <div className="font-mono text-[11px] text-muted-foreground">
                      {pdb.min_available ? `minAvailable=${pdb.min_available}` : ''}{pdb.max_unavailable ? ` maxUnavailable=${pdb.max_unavailable}` : ''}
                    </div>
                  </div>
                ))}
              </div>
            )}

            {(detail.volume_claim_templates?.length ?? 0) > 0 && (
              <div className="space-y-2 rounded-lg border p-4 text-xs">
                <h3 className="text-sm font-semibold">{t('workloads.detail.vctTitle', { defaultValue: 'VolumeClaimTemplates & Bound PVCs' })}</h3>
                <div className="space-y-2">
                  {detail.volume_claim_templates!.map((vct) => (
                    <div key={vct.name} className="flex flex-wrap items-center justify-between gap-2 rounded border bg-muted/20 p-2.5">
                      <div className="space-y-0.5 font-mono">
                        <div className="font-semibold">{vct.name} ({vct.storage || '—'})</div>
                        <div className="text-[11px] text-muted-foreground">
                          SC: {vct.storage_class || 'default'} · Modes: {(vct.access_modes ?? []).join(', ') || '—'}
                        </div>
                      </div>
                      <div className="flex max-w-full flex-wrap gap-1">
                        {(vct.bound_pvcs ?? []).map((pvc) => (
                          <Badge key={pvc} variant="secondary" className="h-auto max-w-full py-0.5 break-all whitespace-normal font-mono text-[10px]">{pvc}</Badge>
                        ))}
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {(detail.volumes?.length ?? 0) > 0 && (
              <PodVolumesList
                volumes={detail.volumes!}
                containers={detail.containers}
                title={t('workloads.detail.volumesTitle', { defaultValue: 'Pod Volumes' })}
              />
            )}

            <div className="space-y-2.5">
              <h3 className="text-sm font-semibold">{t('workloads.detail.containers')}</h3>
              <div className="space-y-2.5">
                {detail.containers.map((c) => (
                  <div key={c.name} className="min-w-0 space-y-2 overflow-hidden rounded-lg border p-3 text-xs">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-mono font-semibold">{c.name}</span>
                        {c.init && <Badge variant="outline" className="text-[10px]">init</Badge>}
                        {c.sidecar && <Badge variant="secondary" className="text-[10px]">sidecar</Badge>}
                        {c.image_pull_policy && <Badge variant="outline" className="font-mono text-[10px]">{c.image_pull_policy}</Badge>}
                      </div>
                      {c.ports.length > 0 && <div className="flex flex-wrap gap-1">{c.ports.map((p) => <Badge key={p} variant="secondary" className="font-mono text-[10px]">{p}</Badge>)}</div>}
                    </div>
                    <p className="break-all font-mono text-[11px] text-muted-foreground">{c.image}</p>

                    {(c.command?.length || c.args?.length) && (
                      <div className="space-y-0.5 break-all rounded bg-muted/30 p-2 font-mono text-[11px]">
                        {c.command?.length ? <div><span className="text-muted-foreground">command: </span>{c.command.join(' ')}</div> : null}
                        {c.args?.length ? <div><span className="text-muted-foreground">args: </span>{c.args.join(' ')}</div> : null}
                      </div>
                    )}

                    {(c.cpu_request || c.cpu_limit || c.memory_request || c.memory_limit || c.gpu_limit || c.ephemeral_storage_limit) && (
                      <div className="flex flex-wrap gap-3 font-mono text-[11px] text-muted-foreground">
                        <span>CPU: {c.cpu_request || '—'} / {c.cpu_limit || '—'}</span>
                        <span>Memory: {c.memory_request || '—'} / {c.memory_limit || '—'}</span>
                        {c.gpu_limit && <span>GPU: {c.gpu_limit}</span>}
                        {(c.ephemeral_storage_request || c.ephemeral_storage_limit) && (
                          <span>Ephemeral: {c.ephemeral_storage_request || '—'} / {c.ephemeral_storage_limit || '—'}</span>
                        )}
                      </div>
                    )}

                    {(c.liveness_probe || c.readiness_probe || c.startup_probe) && (
                      <div className="flex flex-wrap gap-1.5 font-mono text-[10px]">
                        {c.liveness_probe && <Badge variant="outline" className="h-auto max-w-full py-0.5 break-all whitespace-normal">Liveness: {c.liveness_probe.type} {c.liveness_probe.summary}</Badge>}
                        {c.readiness_probe && <Badge variant="outline" className="h-auto max-w-full py-0.5 break-all whitespace-normal">Readiness: {c.readiness_probe.type} {c.readiness_probe.summary}</Badge>}
                        {c.startup_probe && <Badge variant="outline" className="h-auto max-w-full py-0.5 break-all whitespace-normal">Startup: {c.startup_probe.type} {c.startup_probe.summary}</Badge>}
                      </div>
                    )}

                    {(c.env_from?.length || c.env?.length) ? (
                      <div className="space-y-1">
                        {c.env_from?.length ? (
                          <div className="flex flex-wrap gap-1">
                            {c.env_from.map((ef, i) => (
                              <Badge key={i} variant="secondary" className="h-auto max-w-full py-0.5 break-all whitespace-normal font-mono text-[10px]">
                                envFrom {ef.kind}:{ef.name}
                              </Badge>
                            ))}
                          </div>
                        ) : null}
                        {c.env?.length ? (
                          <div className="flex flex-wrap items-center gap-1">
                            {c.env.slice(0, 8).map((ev) => (
                              <Badge key={ev.name} variant="outline" className="h-auto max-w-full py-0.5 break-all whitespace-normal font-mono text-[10px]">
                                {ev.name}={ev.value_from || ev.value || ''}
                              </Badge>
                            ))}
                            {c.env.length > 8 && (
                              <HoverCard openDelay={80} closeDelay={120}>
                                <HoverCardTrigger asChild>
                                  <button
                                    type="button"
                                    className="inline-flex h-5 cursor-pointer items-center rounded-full border border-border/80 bg-secondary px-2 font-mono text-[10px] font-medium text-secondary-foreground transition-colors hover:border-primary/40 hover:bg-primary/10 hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                                  >
                                    +{c.env.length - 8} env
                                  </button>
                                </HoverCardTrigger>
                                <HoverCardContent align="start" className="w-[420px] max-w-[90vw] space-y-2 p-3 shadow-[var(--ui-shadow-overlay)]">
                                  <div className="flex items-center justify-between border-b pb-1.5">
                                    <span className="text-xs font-semibold text-foreground">
                                      {t('workloads.detail.allEnvTitle', { defaultValue: 'Environment Variables' })} ({c.env.length})
                                    </span>
                                  </div>
                                  <div className="max-h-64 space-y-1.5 overflow-y-auto pr-0.5">
                                    {c.env.map((ev) => (
                                      <div key={ev.name} className="rounded border bg-muted/25 px-2 py-1 font-mono text-[11px] break-all">
                                        <span className="font-semibold text-foreground">{ev.name}</span>
                                        <span className="text-muted-foreground">=</span>
                                        <span className="text-muted-foreground">{ev.value_from || ev.value || ''}</span>
                                      </div>
                                    ))}
                                  </div>
                                </HoverCardContent>
                              </HoverCard>
                            )}
                          </div>
                        ) : null}
                      </div>
                    ) : null}

                    {c.volume_mounts?.length ? <ContainerVolumeMountsList mounts={c.volume_mounts} /> : null}

                    {c.security_context && (
                      <div className="flex flex-wrap gap-1.5 font-mono text-[10px] text-muted-foreground">
                        {c.security_context.privileged && <Badge variant="destructive" className="text-[10px]">privileged</Badge>}
                        {c.security_context.run_as_non_root && <Badge variant="secondary" className="text-[10px]">runAsNonRoot</Badge>}
                        {c.security_context.read_only_root_filesystem && <Badge variant="secondary" className="text-[10px]">readOnlyRootFS</Badge>}
                        {c.security_context.run_as_user !== undefined && <Badge variant="outline" className="text-[10px]">uid={c.security_context.run_as_user}</Badge>}
                      </div>
                    )}
                  </div>
                ))}
              </div>
            </div>

            <div className="space-y-2">
              <h3 className="text-sm font-semibold">{t('workloads.detail.conditions')}</h3>
              {detail.conditions.length === 0 ? (
                <p className="text-xs text-muted-foreground">{t('workloads.detail.noConditions')}</p>
              ) : (
                <div className="divide-y rounded-lg border text-xs">
                  {detail.conditions.map((c) => (
                    <div key={c.type} className="space-y-1 p-3">
                      <div className="flex items-center justify-between">
                        <span className="font-mono font-medium">{c.type}</span>
                        <Badge variant={c.status === 'True' ? 'secondary' : 'outline'} className="text-[10px]">{c.status}</Badge>
                      </div>
                      {(c.reason || c.message) && <p className="text-muted-foreground">{[c.reason, c.message].filter(Boolean).join(': ')}</p>}
                    </div>
                  ))}
                </div>
              )}
            </div>

            <KVSection title={t('namespaces.columns.labels')} map={detail.labels} />
            <KVSection title={t('namespaces.detail.annotations')} map={detail.annotations} />
          </TabsContent>

          <TabsContent value="pods" className="space-y-3">
            {podsLoading ? <div className="py-10 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
              : pods.length === 0 ? <div className="rounded-lg border py-10 text-center text-sm text-muted-foreground">{t('pods.emptyTitle')}</div>
              : (
                <div className="divide-y rounded-lg border">
                  {pods.map((pod) => {
                    const pKey = pod.status.toLowerCase();
                    return (
                      <div key={pod.name} className="flex flex-col gap-2 p-3 text-xs sm:flex-row sm:items-center sm:justify-between">
                        <div className="min-w-0 space-y-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <button
                              type="button"
                              className="font-mono font-semibold hover:text-primary hover:underline"
                              onClick={() => setInspectPod({ name: pod.name, namespace: pod.namespace, tab: 'info' })}
                            >
                              {pod.name}
                            </button>
                            <StatusBadge status={pKey} dot label={t(`pods.status.${pKey}`, { defaultValue: pod.status })} />
                          </div>
                          <div className="flex flex-wrap gap-3 font-mono text-[11px] text-muted-foreground">
                            <span>Ready {pod.ready_containers}/{pod.total_containers}</span>
                            <span>Restarts {pod.restarts}</span>
                            <span>IP {pod.pod_ip || '—'}</span>
                            <span>Node {pod.node_name || '—'}</span>
                          </div>
                        </div>
                        <Button size="sm" variant="outline" onClick={() => onOpenPodLogs(pod.name)}><Terminal className="mr-1.5 h-3.5 w-3.5" />{t('workloads.detail.openLogs')}</Button>
                      </div>
                    );
                  })}
                </div>
              )}
          </TabsContent>

          <TabsContent value="logs" className="space-y-3">
            <div className="flex flex-wrap items-center gap-2 rounded-lg border bg-muted/20 p-3 text-xs">
              <Select value={aggContainer || '__all__'} onValueChange={(v) => setAggContainer(v === '__all__' ? '' : v)}>
                <SelectTrigger className="h-8 w-44 text-xs"><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value="__all__">{t('pods.logs.allContainers', { defaultValue: 'All Containers' })}</SelectItem>
                  {detail.containers.map((c) => <SelectItem key={c.name} value={c.name}>{c.name}</SelectItem>)}
                </SelectContent>
              </Select>
              <Select value={aggTail} onValueChange={setAggTail}>
                <SelectTrigger className="h-8 w-32 text-xs"><SelectValue /></SelectTrigger>
                <SelectContent>
                  {['100', '200', '500', '1000', '2000'].map((n) => (
                    <SelectItem key={n} value={n}>{t('pods.logs.tailOption', { count: Number(n) })}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Select value={aggSince} onValueChange={setAggSince}>
                <SelectTrigger className="h-8 w-28 text-xs"><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value="0">{t('pods.logs.sinceAll', { defaultValue: 'All Time' })}</SelectItem>
                  <SelectItem value="300">5m</SelectItem>
                  <SelectItem value="900">15m</SelectItem>
                  <SelectItem value="3600">1h</SelectItem>
                  <SelectItem value="21600">6h</SelectItem>
                </SelectContent>
              </Select>
              <label className="flex cursor-pointer items-center gap-1.5">
                <Checkbox checked={aggTimestamps} onCheckedChange={(c) => setAggTimestamps(c === true)} />
                <span>{t('pods.logs.timestamps')}</span>
              </label>
              <label className="flex cursor-pointer items-center gap-1.5">
                <Checkbox checked={aggPrevious} onCheckedChange={(c) => setAggPrevious(c === true)} />
                <span>{t('pods.logs.previous')}</span>
              </label>
              <Input
                value={aggSearch}
                onChange={(e) => setAggSearch(e.target.value)}
                placeholder={t('pods.logs.searchPlaceholder')}
                className="h-8 min-w-[160px] flex-1 text-xs"
              />
              <Button type="button" size="sm" variant="outline" className="h-8 text-xs" disabled={aggLogsLoading} onClick={() => void loadAggregatedLogs()}>
                <RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${aggLogsLoading ? 'animate-spin' : ''}`} />
                {t('common.refresh')}
              </Button>
            </div>
            {aggLogsLoading ? (
              <div className="py-10 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
            ) : !aggLogs || filteredAggLogLines.length === 0 ? (
              <div className="rounded-lg border py-10 text-center text-sm text-muted-foreground">{t('pods.logs.empty')}</div>
            ) : (
              <div className="max-h-[420px] overflow-auto rounded-lg border bg-[#0b0d12] p-3 font-mono text-xs leading-relaxed text-zinc-100">
                {filteredAggLogLines.map((line, i) => (
                  <div key={i} className="whitespace-pre-wrap break-all">{line}</div>
                ))}
              </div>
            )}
          </TabsContent>

          {supportsRevisions && (
            <TabsContent value="revisions" className="space-y-3">
              {revisionsLoading ? <div className="py-10 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
                : revisions.length === 0 ? <div className="rounded-lg border py-10 text-center text-sm text-muted-foreground">{t('workloads.detail.noRevisions')}</div>
                : (
                  <div className="divide-y rounded-lg border">
                    {revisions.map((rev) => (
                      <div key={`${rev.revision}-${rev.controller_revision ?? rev.replica_set}`} className="flex flex-col gap-2 p-3 text-xs sm:flex-row sm:items-center sm:justify-between">
                        <div className="min-w-0 space-y-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <Badge variant="outline" className="font-mono text-[11px]">#{rev.revision}</Badge>
                            <span className="font-mono font-semibold">{rev.controller_revision || rev.replica_set}</span>
                            {rev.current && <Badge variant="secondary" className="text-[10px]">{t('workloads.detail.currentRevision')}</Badge>}
                          </div>
                          <div className="flex flex-wrap gap-3 font-mono text-[11px] text-muted-foreground">
                            {rev.replicas > 0 && <span>Ready {rev.ready}/{rev.replicas}</span>}
                            <span>{formatDateTime(rev.created_at)}</span>
                          </div>
                          {rev.images.length > 0 && <div className="truncate font-mono text-[11px] text-muted-foreground">{rev.images.join(', ')}</div>}
                          {rev.change_cause && <div className="text-[11px] text-muted-foreground">{rev.change_cause}</div>}
                        </div>
                        <div className="flex shrink-0 items-center gap-1.5">
                          {rev.pod_template_yaml && currentRev?.pod_template_yaml && !rev.current && (
                            <Button size="sm" variant="outline" onClick={() => setDiffTarget(rev)}>
                              <FileDiff className="mr-1.5 h-3.5 w-3.5" />{t('workloads.detail.diffRevision', { defaultValue: 'Diff' })}
                            </Button>
                          )}
                          {canWrite && !rev.current && (
                            <Button size="sm" variant="outline" onClick={() => setRollbackTarget(rev)}>
                              <RotateCcw className="mr-1.5 h-3.5 w-3.5" />{t('workloads.detail.rollback')}
                            </Button>
                          )}
                        </div>
                      </div>
                    ))}
                  </div>
                )}
            </TabsContent>
          )}

          {kind === 'cronjobs' && (
            <TabsContent value="cronjobs" className="space-y-3">
              {cronJobsLoading ? (
                <div className="py-10 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
              ) : cronJobs.length === 0 ? (
                <div className="rounded-lg border py-10 text-center text-sm text-muted-foreground">{t('workloads.emptyTitle')}</div>
              ) : (
                <div className="divide-y rounded-lg border text-xs">
                  {cronJobs.map((job) => (
                    <div key={job.name} className="flex flex-wrap items-center justify-between gap-2 p-3">
                      <div className="space-y-1">
                        <div className="flex items-center gap-2">
                          <span className="font-mono font-semibold">{job.name}</span>
                          <StatusBadge status={job.status.toLowerCase()} dot label={t(`workloads.status.${job.status.toLowerCase()}`, { defaultValue: job.status })} />
                        </div>
                        <div className="flex flex-wrap gap-3 font-mono text-[11px] text-muted-foreground">
                          <span>Succeeded: {job.succeeded ?? 0}/{job.desired_replicas}</span>
                          <span>Failed: {job.failed ?? 0}</span>
                          <span>Duration: {formatDurationBetween(job.start_time, job.completion_time)}</span>
                        </div>
                      </div>
                      <span className="font-mono text-[11px] text-muted-foreground">{formatDateTime(job.start_time || job.created_at)}</span>
                    </div>
                  ))}
                </div>
              )}
            </TabsContent>
          )}

          <TabsContent value="events"><EventsListPanel events={events} loading={eventsLoading} showInvolvedFilter /></TabsContent>

          <TabsContent value="yaml" className="space-y-3">
            <YamlEditorWithDiff
              key={`${kind}:${namespace}:${workloadName}:${detail.yaml.length}`}
              yaml={detail.yaml}
              canEdit={canWrite}
              resourceLabel={`${kind}/${workloadName}`}
              onDryRun={async (nextYaml) => {
                await k8sResourcesApi.applyWorkloadYAML(clusterId, namespace, kind, workloadName, nextYaml, true);
              }}
              onSave={async (nextYaml) => {
                try {
                  setDetail(await k8sResourcesApi.applyWorkloadYAML(clusterId, namespace, kind, workloadName, nextYaml));
                  toast.success(t('workloads.detail.yamlApplied', { name: workloadName }));
                  onUpdated?.();
                  setReloadTick((v) => v + 1);
                } catch (err) { toast.error(err instanceof Error ? err.message : t('common.error')); throw err; }
              }}
            />
          </TabsContent>
        </Tabs>
      )}

      {/* Rollback Confirmation */}
      <Dialog open={Boolean(rollbackTarget)} onOpenChange={(o) => { if (!o && !rollingBack) setRollbackTarget(null); }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('workloads.detail.rollbackTitle')}</DialogTitle>
            <DialogDescription>{t('workloads.detail.rollbackConfirm', { name: workloadName, revision: rollbackTarget?.revision ?? 0 })}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" disabled={rollingBack} onClick={() => setRollbackTarget(null)}>{t('common.actions.cancel')}</Button>
            <Button
              disabled={rollingBack}
              onClick={async () => {
                if (!rollbackTarget) return;
                setRollingBack(true);
                try {
                  await k8sResourcesApi.rollbackWorkload(clusterId, namespace, kind, workloadName, rollbackTarget.revision);
                  toast.success(t('workloads.detail.rollbackSuccess', { name: workloadName, revision: rollbackTarget.revision }));
                  setRollbackTarget(null);
                  onUpdated?.();
                  setReloadTick((v) => v + 1);
                } catch (err) { toast.error(err instanceof Error ? err.message : t('common.error')); }
                finally { setRollingBack(false); }
              }}
            >
              {t('workloads.detail.rollback')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Revision PodTemplate Diff Dialog */}
      <Dialog open={Boolean(diffTarget)} onOpenChange={(o) => !o && setDiffTarget(null)}>
        <DialogContent className="flex max-h-[85vh] w-[94vw] flex-col overflow-hidden sm:max-w-4xl">
          <DialogHeader>
            <DialogTitle>
              {t('workloads.detail.revisionDiffTitle', {
                defaultValue: 'PodTemplate Diff: Current (#{{current}}) vs #{{target}}',
                current: currentRev?.revision ?? 0,
                target: diffTarget?.revision ?? 0,
              })}
            </DialogTitle>
            <DialogDescription className="sr-only">PodTemplate diff</DialogDescription>
          </DialogHeader>
          <div className="min-h-0 flex-1 overflow-auto rounded-lg border border-zinc-800 bg-[#0b0d12] font-mono text-xs leading-6 text-zinc-100">
            <div className="min-w-max py-2">
              {revDiffRows.map((row, i) => row.kind === 'fold' ? null : (
                <div key={i} className={`flex px-3 ${row.line.type === 'add' ? 'bg-emerald-500/15 text-emerald-200' : row.line.type === 'remove' ? 'bg-rose-500/15 text-rose-200' : 'text-zinc-400'}`}>
                  <span className="w-10 shrink-0 select-none text-right text-zinc-500">{row.line.oldLine ?? ''}</span>
                  <span className="ml-2 w-10 shrink-0 select-none text-right text-zinc-500">{row.line.newLine ?? ''}</span>
                  <span className="mx-2.5 w-3 shrink-0 select-none font-bold">{row.line.type === 'add' ? '+' : row.line.type === 'remove' ? '-' : ' '}</span>
                  <span className="whitespace-pre">{row.line.text || ' '}</span>
                </div>
              ))}
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDiffTarget(null)}>{t('common.close')}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Scale Dialog */}
      <Dialog open={scaleOpen} onOpenChange={(o) => !actionBusy && setScaleOpen(o)}>
        <DialogContent>
          <form
            className="space-y-4"
            onSubmit={async (e) => {
              e.preventDefault();
              const num = Number.parseInt(scaleReplicas, 10);
              if (!Number.isFinite(num) || num < 0 || num > 1000) return;
              setActionBusy(true);
              try {
                await k8sResourcesApi.scaleWorkload(clusterId, namespace, kind, workloadName, num);
                toast.success(t('workloads.toast.scaled'));
                setScaleOpen(false);
                onUpdated?.();
                setReloadTick((v) => v + 1);
              } catch (err) { toast.error(err instanceof Error ? err.message : t('common.error')); }
              finally { setActionBusy(false); }
            }}
          >
            <DialogHeader>
              <DialogTitle>{t('workloads.scaleDialog.title', { name: workloadName })}</DialogTitle>
              <DialogDescription>{t('workloads.scaleDialog.description')}</DialogDescription>
            </DialogHeader>
            <div className="space-y-1.5">
              <Label htmlFor="detail-scale-replicas">{t('workloads.scaleDialog.replicasLabel')}</Label>
              <Input id="detail-scale-replicas" type="number" min={0} max={1000} value={scaleReplicas} onChange={(e) => setScaleReplicas(e.target.value)} required />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" disabled={actionBusy} onClick={() => setScaleOpen(false)}>{t('common.actions.cancel')}</Button>
              <Button type="submit" disabled={actionBusy}>{t('workloads.scaleDialog.confirm')}</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <WorkloadQuickUpdateDialog
        open={quickOpen}
        clusterId={clusterId}
        namespace={namespace}
        kind={kind}
        workloadName={workloadName}
        initialDetail={detail}
        onOpenChange={setQuickOpen}
        onUpdated={(updated) => {
          setDetail(updated);
          onUpdated?.();
          setReloadTick((v) => v + 1);
        }}
      />

      <TopologyDialog
        open={topologyOpen}
        clusterId={clusterId}
        namespace={namespace}
        titleSuffix={workloadName}
        kind={kind}
        workloadName={workloadName}
        onClose={() => setTopologyOpen(false)}
        onInspectPod={(podName, podNs) => setInspectPod({ name: podName, namespace: podNs || namespace, tab: 'info' })}
      />

      <PodDetailSheet
        open={Boolean(inspectPod)}
        clusterId={clusterId}
        namespace={inspectPod?.namespace ?? namespace}
        podName={inspectPod?.name ?? ''}
        initialTab={inspectPod?.tab ?? 'info'}
        onOpenChange={(o) => { if (!o) setInspectPod(null); }}
      />
    </>
  );
}
