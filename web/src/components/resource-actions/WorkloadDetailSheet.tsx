import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { RotateCcw, Terminal } from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type DeploymentRevisionItem,
  type K8sEventItem,
  type PodItem,
  type WorkloadDetail,
  type WorkloadKind,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { formatDateTime } from '@/lib/format';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { StatusBadge } from '@/components/ui/status-badge';
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { EventsListPanel } from './PodDetailSheet';
import { YamlEditorWithDiff } from './YamlEditorWithDiff';

const KIND_INVOLVED_MAP: Record<WorkloadKind, string> = {
  deployments: 'Deployment',
  statefulsets: 'StatefulSet',
  daemonsets: 'DaemonSet',
  jobs: 'Job',
  cronjobs: 'CronJob',
};

export function WorkloadDetailSheet({
  open,
  clusterId,
  namespace,
  kind,
  workloadName,
  onOpenChange,
  onOpenPodLogs,
}: {
  open: boolean;
  clusterId: string;
  namespace: string;
  kind: WorkloadKind;
  workloadName: string;
  onOpenChange: (open: boolean) => void;
  onOpenPodLogs: (podName: string) => void;
}) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-3xl">
        {open && clusterId && namespace && workloadName && (
          <WorkloadDetailBody
            clusterId={clusterId}
            namespace={namespace}
            kind={kind}
            workloadName={workloadName}
            onOpenPodLogs={onOpenPodLogs}
          />
        )}
      </SheetContent>
    </Sheet>
  );
}

function WorkloadDetailBody({
  clusterId,
  namespace,
  kind,
  workloadName,
  onOpenPodLogs,
}: {
  clusterId: string;
  namespace: string;
  kind: WorkloadKind;
  workloadName: string;
  onOpenPodLogs: (podName: string) => void;
}) {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const canWrite = can(identity, 'workloads.write');
  const [detail, setDetail] = useState<WorkloadDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [pods, setPods] = useState<PodItem[]>([]);
  const [podsLoading, setPodsLoading] = useState(false);
  const [events, setEvents] = useState<K8sEventItem[]>([]);
  const [eventsLoading, setEventsLoading] = useState(false);
  const [revisions, setRevisions] = useState<DeploymentRevisionItem[]>([]);
  const [revisionsLoading, setRevisionsLoading] = useState(false);
  const [rollbackTarget, setRollbackTarget] = useState<DeploymentRevisionItem | null>(null);
  const [rollingBack, setRollingBack] = useState(false);
  const [reloadTick, setReloadTick] = useState(0);

  const loadRevisions = useCallback(async () => {
    if (kind !== 'deployments') return;
    setRevisionsLoading(true);
    try {
      const res = await k8sResourcesApi.listDeploymentRevisions(clusterId, namespace, workloadName);
      setRevisions(res.items ?? []);
    } catch {
      setRevisions([]);
    } finally {
      setRevisionsLoading(false);
    }
  }, [clusterId, namespace, kind, workloadName]);

  useEffect(() => {
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setLoading(true);
      setEventsLoading(true);

      const eventsPromise = k8sResourcesApi
        .listEvents(clusterId, namespace, { page: 1, page_size: 200 })
        .catch(() => ({ items: [] as K8sEventItem[], total: 0, page: 1, page_size: 200 }));

      if (kind === 'deployments') {
        void loadRevisions();
      } else {
        setRevisions([]);
      }

      k8sResourcesApi
        .getWorkload(clusterId, namespace, kind, workloadName)
        .then(async (res) => {
          if (!active) return;
          setDetail(res);

          let matchedPods: PodItem[] = [];
          setPodsLoading(true);
          try {
            if (res.selector) {
              const podPage = await k8sResourcesApi.listPods(clusterId, namespace, {
                label_selector: res.selector,
                page: 1,
                page_size: 100,
              });
              if (active) {
                matchedPods = podPage.items;
                setPods(matchedPods);
              }
            } else if (kind === 'cronjobs') {
              const podPage = await k8sResourcesApi.listPods(clusterId, namespace, {
                page: 1,
                page_size: 100,
              });
              matchedPods = podPage.items.filter(
                (p) => p.owner_kind === 'Job' && p.owner_name?.startsWith(`${workloadName}-`),
              );
              if (active) {
                setPods(matchedPods);
              }
            }
          } finally {
            if (active) setPodsLoading(false);
          }

          const evPage = await eventsPromise;
          if (!active) return;
          const podNames = new Set(matchedPods.map((p) => p.name));
          const expectedKind = KIND_INVOLVED_MAP[kind];
          const aggregated = evPage.items.filter((ev) => {
            if (ev.involved_kind === expectedKind && ev.involved_name === workloadName) {
              return true;
            }
            if (ev.involved_kind === 'Pod' && podNames.has(ev.involved_name)) {
              return true;
            }
            if (
              kind === 'deployments' &&
              ev.involved_kind === 'ReplicaSet' &&
              ev.involved_name.startsWith(`${workloadName}-`)
            ) {
              return true;
            }
            if (
              kind === 'cronjobs' &&
              ev.involved_kind === 'Job' &&
              ev.involved_name.startsWith(`${workloadName}-`)
            ) {
              return true;
            }
            return false;
          });
          setEvents(aggregated);
        })
        .catch(() => {
          if (!active) return;
          setEvents([]);
        })
        .finally(() => {
          if (active) {
            setLoading(false);
            setEventsLoading(false);
          }
        });
    });

    return () => {
      active = false;
    };
  }, [clusterId, namespace, kind, workloadName, reloadTick, loadRevisions]);

  const statusKey = (detail?.status || 'running').toLowerCase();

  return (
    <>
      <SheetHeader>
        <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
          <span>{t('workloads.detail.title', { name: workloadName })}</span>
          {detail && (
            <StatusBadge
              status={statusKey}
              dot
              label={t(`workloads.status.${statusKey}`, { defaultValue: detail.status })}
            />
          )}
        </SheetTitle>
        <SheetDescription className="sr-only">
          {t('workloads.detail.title', { name: workloadName })}
        </SheetDescription>
      </SheetHeader>

      {loading || !detail ? (
        <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
      ) : (
        <Tabs defaultValue="info" className="space-y-4">
          <TabsList>
            <TabsTrigger value="info">{t('workloads.detail.tabInfo')}</TabsTrigger>
            <TabsTrigger value="pods">
              {t('workloads.detail.tabPods')} ({pods.length})
            </TabsTrigger>
            {kind === 'deployments' && (
              <TabsTrigger value="revisions">
                {t('workloads.detail.tabRevisions')} ({revisions.length})
              </TabsTrigger>
            )}
            <TabsTrigger value="events">
              {t('workloads.detail.tabEvents')} ({events.length})
            </TabsTrigger>
            <TabsTrigger value="yaml">{t('workloads.detail.tabYaml')}</TabsTrigger>
          </TabsList>

          <TabsContent value="info" className="space-y-5">
            <dl className="grid gap-3 rounded-lg border p-4 text-sm sm:grid-cols-2">
              <div>
                <dt className="text-xs text-muted-foreground">
                  {kind === 'cronjobs' ? t('workloads.columns.policy') : t('workloads.detail.strategy')}
                </dt>
                <dd className="mt-1 font-mono font-medium">{detail.strategy}</dd>
              </div>
              {kind === 'cronjobs' ? (
                <div>
                  <dt className="text-xs text-muted-foreground">{t('workloads.columns.schedule')}</dt>
                  <dd className="mt-1 font-mono font-medium">{detail.schedule || '—'}</dd>
                </div>
              ) : (
                <div>
                  <dt className="text-xs text-muted-foreground">
                    {kind === 'jobs' ? t('workloads.columns.completions') : t('workloads.columns.replicas')}
                  </dt>
                  <dd className="mt-1 font-mono font-medium">
                    {detail.ready_replicas} / {detail.desired_replicas}
                  </dd>
                </div>
              )}
              {detail.last_schedule_time && (
                <div>
                  <dt className="text-xs text-muted-foreground">{t('workloads.detail.lastScheduleTime')}</dt>
                  <dd className="mt-1 font-mono text-xs">{formatDateTime(detail.last_schedule_time)}</dd>
                </div>
              )}
              <div>
                <dt className="text-xs text-muted-foreground">{t('workloads.detail.selector')}</dt>
                <dd className="mt-1 font-mono text-xs break-all">{detail.selector || '—'}</dd>
              </div>
              <div>
                <dt className="text-xs text-muted-foreground">{t('workloads.columns.createdAt')}</dt>
                <dd className="mt-1 font-mono text-xs">{formatDateTime(detail.created_at)}</dd>
              </div>
              {detail.service_name && (
                <div>
                  <dt className="text-xs text-muted-foreground">{t('workloads.detail.serviceName')}</dt>
                  <dd className="mt-1 font-mono text-xs">{detail.service_name}</dd>
                </div>
              )}
              {detail.restarted_at && (
                <div>
                  <dt className="text-xs text-muted-foreground">{t('workloads.detail.restartedAt')}</dt>
                  <dd className="mt-1 font-mono text-xs">{formatDateTime(detail.restarted_at)}</dd>
                </div>
              )}
            </dl>

            <div className="space-y-2.5">
              <h3 className="text-sm font-semibold">{t('workloads.detail.containers')}</h3>
              <div className="space-y-2">
                {detail.containers.map((c) => (
                  <div key={c.name} className="space-y-1.5 rounded-lg border p-3 text-xs">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex items-center gap-2">
                        <span className="font-mono font-semibold">{c.name}</span>
                        {c.init && (
                          <Badge variant="outline" className="text-[10px]">
                            init
                          </Badge>
                        )}
                      </div>
                      {c.ports.length > 0 && (
                        <div className="flex flex-wrap gap-1">
                          {c.ports.map((p) => (
                            <Badge key={p} variant="secondary" className="font-mono text-[10px]">
                              {p}
                            </Badge>
                          ))}
                        </div>
                      )}
                    </div>
                    <p className="font-mono text-[11px] text-muted-foreground break-all">{c.image}</p>
                    {(c.cpu_request || c.cpu_limit || c.memory_request || c.memory_limit) && (
                      <div className="flex flex-wrap gap-3 pt-1 font-mono text-[11px] text-muted-foreground">
                        <span>CPU: {c.cpu_request || '—'} / {c.cpu_limit || '—'}</span>
                        <span>Memory: {c.memory_request || '—'} / {c.memory_limit || '—'}</span>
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
                        <Badge variant={c.status === 'True' ? 'secondary' : 'outline'} className="text-[10px]">
                          {c.status}
                        </Badge>
                      </div>
                      {(c.reason || c.message) && (
                        <p className="text-muted-foreground">
                          {[c.reason, c.message].filter(Boolean).join(': ')}
                        </p>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>
          </TabsContent>

          <TabsContent value="pods" className="space-y-3">
            {podsLoading ? (
              <div className="py-10 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
            ) : pods.length === 0 ? (
              <div className="rounded-lg border py-10 text-center text-sm text-muted-foreground">
                {t('pods.emptyTitle')}
              </div>
            ) : (
              <div className="divide-y rounded-lg border">
                {pods.map((pod) => {
                  const pKey = pod.status.toLowerCase();
                  return (
                    <div
                      key={pod.name}
                      className="flex flex-col gap-2 p-3 text-xs sm:flex-row sm:items-center sm:justify-between"
                    >
                      <div className="min-w-0 space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="font-mono font-semibold">{pod.name}</span>
                          <StatusBadge
                            status={pKey}
                            dot
                            label={t(`pods.status.${pKey}`, { defaultValue: pod.status })}
                          />
                        </div>
                        <div className="flex flex-wrap gap-3 font-mono text-[11px] text-muted-foreground">
                          <span>Ready {pod.ready_containers}/{pod.total_containers}</span>
                          <span>Restarts {pod.restarts}</span>
                          <span>IP {pod.pod_ip || '—'}</span>
                          <span>Node {pod.node_name || '—'}</span>
                        </div>
                      </div>
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => onOpenPodLogs(pod.name)}
                      >
                        <Terminal className="mr-1.5 h-3.5 w-3.5" />
                        {t('workloads.detail.openLogs')}
                      </Button>
                    </div>
                  );
                })}
              </div>
            )}
          </TabsContent>

          {kind === 'deployments' && (
            <TabsContent value="revisions" className="space-y-3">
              {revisionsLoading ? (
                <div className="py-10 text-center text-sm text-muted-foreground">
                  {t('rbac.loading')}
                </div>
              ) : revisions.length === 0 ? (
                <div className="rounded-lg border py-10 text-center text-sm text-muted-foreground">
                  {t('workloads.detail.noRevisions')}
                </div>
              ) : (
                <div className="divide-y rounded-lg border">
                  {revisions.map((rev) => (
                    <div
                      key={`${rev.revision}-${rev.replica_set}`}
                      className="flex flex-col gap-2 p-3 text-xs sm:flex-row sm:items-center sm:justify-between"
                    >
                      <div className="min-w-0 space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <Badge variant="outline" className="font-mono text-[11px]">
                            #{rev.revision}
                          </Badge>
                          <span className="font-mono font-semibold">{rev.replica_set}</span>
                          {rev.current && (
                            <Badge variant="secondary" className="text-[10px]">
                              {t('workloads.detail.currentRevision')}
                            </Badge>
                          )}
                        </div>
                        <div className="flex flex-wrap gap-3 font-mono text-[11px] text-muted-foreground">
                          <span>
                            Ready {rev.ready}/{rev.replicas}
                          </span>
                          <span>{formatDateTime(rev.created_at)}</span>
                        </div>
                        {rev.images.length > 0 && (
                          <div className="truncate font-mono text-[11px] text-muted-foreground">
                            {rev.images.join(', ')}
                          </div>
                        )}
                        {rev.change_cause && (
                          <div className="text-[11px] text-muted-foreground">
                            {rev.change_cause}
                          </div>
                        )}
                      </div>
                      {canWrite && !rev.current && (
                        <Button
                          size="sm"
                          variant="outline"
                          onClick={() => setRollbackTarget(rev)}
                        >
                          <RotateCcw className="mr-1.5 h-3.5 w-3.5" />
                          {t('workloads.detail.rollback')}
                        </Button>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </TabsContent>
          )}

          <TabsContent value="events">
            <EventsListPanel events={events} loading={eventsLoading} />
          </TabsContent>

          <TabsContent value="yaml" className="space-y-3">
            <YamlEditorWithDiff
              key={`${kind}:${namespace}:${workloadName}:${detail.yaml.length}`}
              yaml={detail.yaml}
              canEdit={canWrite}
              resourceLabel={`${kind}/${workloadName}`}
              onSave={async (nextYaml) => {
                try {
                  const updated = await k8sResourcesApi.applyWorkloadYAML(
                    clusterId,
                    namespace,
                    kind,
                    workloadName,
                    nextYaml,
                  );
                  setDetail(updated);
                  toast.success(t('workloads.detail.yamlApplied', { name: workloadName }));
                  setReloadTick((v) => v + 1);
                } catch (err) {
                  toast.error(err instanceof Error ? err.message : t('common.error'));
                  throw err;
                }
              }}
            />
          </TabsContent>
        </Tabs>
      )}

      <Dialog
        open={Boolean(rollbackTarget)}
        onOpenChange={(open) => {
          if (!open && !rollingBack) setRollbackTarget(null);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('workloads.detail.rollbackTitle')}</DialogTitle>
            <DialogDescription>
              {t('workloads.detail.rollbackConfirm', {
                name: workloadName,
                revision: rollbackTarget?.revision ?? 0,
              })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              variant="outline"
              disabled={rollingBack}
              onClick={() => setRollbackTarget(null)}
            >
              {t('common.actions.cancel')}
            </Button>
            <Button
              disabled={rollingBack}
              onClick={async () => {
                if (!rollbackTarget) return;
                setRollingBack(true);
                try {
                  await k8sResourcesApi.rollbackDeployment(
                    clusterId,
                    namespace,
                    workloadName,
                    rollbackTarget.revision,
                  );
                  toast.success(
                    t('workloads.detail.rollbackSuccess', {
                      name: workloadName,
                      revision: rollbackTarget.revision,
                    }),
                  );
                  setRollbackTarget(null);
                  setReloadTick((v) => v + 1);
                } catch (err) {
                  toast.error(err instanceof Error ? err.message : t('common.error'));
                } finally {
                  setRollingBack(false);
                }
              }}
            >
              {t('workloads.detail.rollback')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
