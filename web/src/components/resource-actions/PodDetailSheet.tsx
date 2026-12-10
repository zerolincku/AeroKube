import { useCallback, useEffect, useMemo, useState } from 'react';
import { Link, useInRouterContext } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  AlertTriangle, Bug, Check, Copy, FolderUp, Network, Plug, RefreshCw,
  ShieldAlert, Sparkles, SquareTerminal, Terminal,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi, type K8sEventItem, type PodContainerStatus, type PodDetail,
  type PodUsageMetric,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { ROUTE_PATHS } from '@/config/paths';
import { buildPodDiagnoseLaunch } from '@/lib/ai-diagnose';
import { useStore } from '@/store/useStore';
import { formatBytes, formatCPUMilli, formatDateTime } from '@/lib/format';
import { EventsListPanel, QuickActionButton, TopologyDialog } from '@/components/k8s/K8sPrimitives';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { StatusBadge } from '@/components/ui/status-badge';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { LineNumberedYamlEditor } from './YamlEditorWithDiff';
import { PodLogStreamViewer } from './PodLogStreamViewer';
import { PodXtermTerminal } from './PodXtermTerminal';
import { PodWebTerminalModal } from './PodWebTerminalModal';
import { PodDebugContainerDialog, PodPortForwardDialog } from './PodActionDialogs';
import { RemoteFileManagerDialog } from './RemoteFileManagerDialog';
import { NodeDetailSheet } from './NodeDetailSheet';
import { PodVolumesList } from './VolumeDisplay';

export { EventsListPanel };

export type PodDetailTab = 'info' | 'logs' | 'terminal' | 'events' | 'yaml';

const OWNER_ROUTE_PATHS: Record<string, string> = {
  Deployment: ROUTE_PATHS.DEPLOYMENTS,
  StatefulSet: ROUTE_PATHS.STATEFULSETS,
  DaemonSet: ROUTE_PATHS.DAEMONSETS,
  Job: ROUTE_PATHS.JOBS,
  CronJob: ROUTE_PATHS.CRONJOBS,
  ReplicaSet: ROUTE_PATHS.REPLICASETS,
};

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

export function PodDetailSheet({
  open, clusterId, namespace, podName, initialTab = 'info', onOpenChange, onUpdated,
}: {
  open: boolean; clusterId: string; namespace: string; podName: string;
  initialTab?: PodDetailTab; onOpenChange: (open: boolean) => void;
  onUpdated?: () => void;
}) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-x-hidden overflow-y-auto sm:max-w-[min(52rem,calc(100vw-2rem))]">
        {open && clusterId && namespace && podName && (
          <PodDetailBody
            key={`${clusterId}:${namespace}:${podName}:${initialTab}`}
            clusterId={clusterId}
            namespace={namespace}
            podName={podName}
            initialTab={initialTab}
            onUpdated={onUpdated}
            onCloseSheet={() => onOpenChange(false)}
          />
        )}
      </SheetContent>
    </Sheet>
  );
}

function PodDetailBody({
  clusterId, namespace, podName, initialTab, onUpdated, onCloseSheet,
}: {
  clusterId: string; namespace: string; podName: string; initialTab: PodDetailTab;
  onUpdated?: () => void; onCloseSheet: () => void;
}) {
  const { t, i18n } = useTranslation();
  const inRouter = useInRouterContext();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canExec = can(identity, 'pods.exec');
  const canWrite = can(identity, 'workloads.write');
  const canReadClusters = can(identity, 'clusters.read');
  const canUseAI = can(identity, 'ai.use');

  const [tab, setTab] = useState<PodDetailTab>(initialTab);
  const [detail, setDetail] = useState<PodDetail | null>(null);
  const [podMetric, setPodMetric] = useState<PodUsageMetric | null>(null);
  const [loadingDetail, setLoadingDetail] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [events, setEvents] = useState<K8sEventItem[]>([]);
  const [eventsLoading, setEventsLoading] = useState(false);
  const [selectedContainer, setSelectedContainer] = useState('');
  const [copiedYaml, setCopiedYaml] = useState(false);
  const [modalTerminalContainer, setModalTerminalContainer] = useState<string | null>(null);
  const [reloadTick, setReloadTick] = useState(0);

  // Day-2 dialogs & drilldowns
  const [fileManagerOpen, setFileManagerOpen] = useState(false);
  const [topologyOpen, setTopologyOpen] = useState(false);
  const [inspectNodeName, setInspectNodeName] = useState<string | null>(null);
  const [actionBusy, setActionBusy] = useState(false);

  const [debugOpen, setDebugOpen] = useState(false);
  const [pfOpen, setPfOpen] = useState(false);

  useEffect(() => {
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setLoadingDetail(true); setLoadError(null); setEventsLoading(true);
      k8sResourcesApi.getPod(clusterId, namespace, podName)
        .then((res) => {
          if (!active) return;
          setDetail(res);
          const firstApp = res.containers.find((c) => !c.init)?.name || res.containers[0]?.name || '';
          setSelectedContainer((prev) => prev || firstApp);
        })
        .catch((err) => {
          if (!active) return;
          setDetail(null);
          setLoadError(err instanceof Error ? err.message : t('common.error'));
        })
        .finally(() => { if (active) setLoadingDetail(false); });

      k8sResourcesApi.listEvents(clusterId, namespace, { involved_kind: 'Pod', involved_name: podName, page: 1, page_size: 100 })
        .then((res) => { if (active) setEvents(res.items); })
        .catch(() => { if (active) setEvents([]); })
        .finally(() => { if (active) setEventsLoading(false); });

      k8sResourcesApi.getPodMetrics(clusterId, namespace)
        .then((snap) => {
          if (active && snap?.available) {
            setPodMetric(snap.items[`${namespace}/${podName}`] ?? null);
          }
        })
        .catch(() => {});
    });
    return () => { active = false; };
  }, [clusterId, namespace, podName, reloadTick, t]);

  const allContainers: PodContainerStatus[] = useMemo(() => {
    if (!detail) return [];
    return [...detail.containers, ...(detail.ephemeral_containers ?? [])];
  }, [detail]);

  const listPodFiles = useCallback((p: string) => k8sResourcesApi.listPodFiles(clusterId, namespace, podName, selectedContainer, p), [clusterId, namespace, podName, selectedContainer]);
  const uploadPodFile = useCallback((d: string, f: File, onP?: (n: number) => void) => k8sResourcesApi.uploadPodFile(clusterId, namespace, podName, selectedContainer, d, f, onP), [clusterId, namespace, podName, selectedContainer]);
  const downloadPodFile = useCallback((p: string) => k8sResourcesApi.downloadPodFile(clusterId, namespace, podName, selectedContainer, p), [clusterId, namespace, podName, selectedContainer]);
  const mkdirPodFile = useCallback(async (p: string) => { await k8sResourcesApi.mkdirPodFile(clusterId, namespace, podName, selectedContainer, p); }, [clusterId, namespace, podName, selectedContainer]);
  const deletePodFile = useCallback(async (p: string) => { await k8sResourcesApi.deletePodFile(clusterId, namespace, podName, selectedContainer, p); }, [clusterId, namespace, podName, selectedContainer]);
  const renamePodFile = useCallback(async (o: string, n: string) => { await k8sResourcesApi.renamePodFile(clusterId, namespace, podName, selectedContainer, o, n); }, [clusterId, namespace, podName, selectedContainer]);
  const readPodFile = useCallback((p: string) => k8sResourcesApi.readPodFile(clusterId, namespace, podName, selectedContainer, p), [clusterId, namespace, podName, selectedContainer]);
  const writePodFile = useCallback(async (p: string, c: string) => { await k8sResourcesApi.writePodFile(clusterId, namespace, podName, selectedContainer, p, c); }, [clusterId, namespace, podName, selectedContainer]);
  const downloadPodArchive = useCallback((p: string) => k8sResourcesApi.downloadPodArchive(clusterId, namespace, podName, selectedContainer, p), [clusterId, namespace, podName, selectedContainer]);

  const handleEvict = async () => {
    setActionBusy(true);
    try {
      await k8sResourcesApi.evictPod(clusterId, namespace, podName);
      toast.success(t('pods.toast.evicted', { defaultValue: 'Evicted Pod "{{name}}"', name: podName }));
      onUpdated?.();
      onCloseSheet();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setActionBusy(false);
    }
  };

  const statusKey = (detail?.status || 'unknown').toLowerCase();

  return (
    <>
      <SheetHeader className="space-y-2.5 pr-8">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
            <span>{t('pods.detail.title', { name: podName })}</span>
            <Badge variant="secondary" className="font-mono text-xs font-normal">{namespace}</Badge>
            {detail && <StatusBadge status={statusKey} dot label={t(`pods.status.${statusKey}`, { defaultValue: detail.status })} />}
            {detail?.phase && detail.phase !== detail.status && (
              <Badge variant="outline" className="font-mono text-[10px]">Phase: {detail.phase}</Badge>
            )}
          </SheetTitle>
          <Button type="button" size="sm" variant="outline" className="h-7 px-2.5 text-xs" disabled={loadingDetail} onClick={() => setReloadTick((v) => v + 1)}>
            <RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${loadingDetail ? 'animate-spin' : ''}`} />
            {t('common.refresh')}
          </Button>
        </div>
        <SheetDescription className="sr-only">{t('pods.detail.title', { name: podName })}</SheetDescription>

        {detail && (
          <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
            <QuickActionButton tone="cyan" onClick={() => setTopologyOpen(true)}>
              <Network className="mr-1.5 h-3.5 w-3.5" />{t('workloads.detail.tabTopology')}
            </QuickActionButton>
            {canUseAI && (
              <QuickActionButton tone="indigo" onClick={() => launchAiPrompt(buildPodDiagnoseLaunch({ clusterId, namespace, podName, lang: i18n.language }))}>
                <Sparkles className="mr-1.5 h-3.5 w-3.5" />{t('ai.aiDiagnose')}
              </QuickActionButton>
            )}
            {canExec && (
              <>
                <QuickActionButton tone="sky" onClick={() => setFileManagerOpen(true)}>
                  <FolderUp className="mr-1.5 h-3.5 w-3.5" />{t('fileTransfer.openButton')}
                </QuickActionButton>
                <QuickActionButton tone="violet" onClick={() => setDebugOpen(true)}>
                  <Bug className="mr-1.5 h-3.5 w-3.5" />{t('pods.actions.debugContainer', { defaultValue: 'Debug Container' })}
                </QuickActionButton>
                <QuickActionButton tone="emerald" onClick={() => setPfOpen(true)}>
                  <Plug className="mr-1.5 h-3.5 w-3.5" />{t('pods.actions.portForward', { defaultValue: 'Port-Forward' })}
                </QuickActionButton>
              </>
            )}
            {canWrite && (
              <QuickActionButton tone="amber" disabled={actionBusy} onClick={() => void handleEvict()}>
                <ShieldAlert className="mr-1.5 h-3.5 w-3.5" />{t('pods.actions.evict', { defaultValue: 'Evict' })}
              </QuickActionButton>
            )}
          </div>
        )}
      </SheetHeader>

      {loadingDetail && !detail ? (
        <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
      ) : loadError || !detail ? (
        <div className="mt-4 rounded-lg border border-destructive/30 bg-destructive/5 px-4 py-3 text-sm text-destructive">{loadError || t('common.error')}</div>
      ) : (
        <Tabs value={tab} onValueChange={(v) => setTab(v as PodDetailTab)} className="mt-4 space-y-4">
          <TabsList>
            <TabsTrigger value="info">{t('pods.detail.tabInfo')}</TabsTrigger>
            <TabsTrigger value="logs">{t('pods.detail.tabLogs')}</TabsTrigger>
            {canExec && <TabsTrigger value="terminal">{t('pods.detail.tabTerminal')}</TabsTrigger>}
            <TabsTrigger value="events">{t('pods.detail.tabEvents')} ({events.length})</TabsTrigger>
            <TabsTrigger value="yaml">{t('pods.detail.tabYaml')}</TabsTrigger>
          </TabsList>

          <TabsContent value="info" className="space-y-5">
            {(detail.reason || detail.message || detail.deletion_timestamp) && (
              <Alert variant={detail.reason || detail.deletion_timestamp ? 'destructive' : 'default'}>
                <AlertDescription className="space-y-1 text-xs">
                  <div className="flex items-center gap-1.5 font-semibold">
                    <AlertTriangle className="h-4 w-4 shrink-0" />
                    <span>{detail.reason || (detail.deletion_timestamp ? 'Terminating' : 'Status Notice')}</span>
                  </div>
                  {detail.message && <p className="font-mono text-[11px]">{detail.message}</p>}
                  {detail.deletion_timestamp && (
                    <p className="font-mono text-[11px]">
                      deletionTimestamp: {formatDateTime(detail.deletion_timestamp)}
                      {detail.finalizers?.length ? ` · finalizers: ${detail.finalizers.join(', ')}` : ''}
                    </p>
                  )}
                </AlertDescription>
              </Alert>
            )}

            <dl className="grid gap-3 rounded-lg border p-4 text-sm sm:grid-cols-2">
              <div>
                <dt className="text-xs text-muted-foreground">{t('pods.detail.nodeName')}</dt>
                <dd className="mt-1 font-mono font-medium">
                  {detail.node_name && canReadClusters ? (
                    <button type="button" className="text-primary hover:underline" onClick={() => setInspectNodeName(detail.node_name)}>
                      {detail.node_name}
                    </button>
                  ) : (
                    detail.node_name || '—'
                  )}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-muted-foreground">{t('pods.detail.podIP')}</dt>
                <dd className="mt-1 font-mono text-xs font-medium">
                  {detail.pod_ips?.length ? detail.pod_ips.join(', ') : (detail.pod_ip || '—')}
                  {(detail.host_ips?.length || detail.host_ip) && (
                    <span className="text-muted-foreground"> / {detail.host_ips?.length ? detail.host_ips.join(', ') : detail.host_ip}</span>
                  )}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-muted-foreground">{t('pods.detail.owner')}</dt>
                <dd className="mt-1 font-mono text-xs">
                  {detail.owner_kind && detail.owner_name ? (
                    OWNER_ROUTE_PATHS[detail.owner_kind] && inRouter ? (
                      <Link
                        to={`${OWNER_ROUTE_PATHS[detail.owner_kind]}?cluster=${encodeURIComponent(clusterId)}&namespace=${encodeURIComponent(detail.namespace)}`}
                        className="text-primary hover:underline"
                      >
                        {detail.owner_kind} / {detail.owner_name}
                      </Link>
                    ) : (
                      <span>{detail.owner_kind} / {detail.owner_name}</span>
                    )
                  ) : '—'}
                </dd>
              </div>
              <div><dt className="text-xs text-muted-foreground">{t('pods.detail.qos')}</dt><dd className="mt-1 font-mono text-xs">{detail.qos_class || '—'}</dd></div>
              <div><dt className="text-xs text-muted-foreground">{t('pods.columns.restarts')}</dt><dd className="mt-1 font-mono font-medium">{detail.restarts}</dd></div>
              <div>
                <dt className="text-xs text-muted-foreground">{t('pods.columns.createdAt')}</dt>
                <dd className="mt-1 font-mono text-xs">
                  {formatDateTime(detail.created_at)}
                  {detail.start_time && <span className="ml-1.5 text-muted-foreground">(start {formatDateTime(detail.start_time)})</span>}
                </dd>
              </div>
              {detail.service_account_name && (
                <div><dt className="text-xs text-muted-foreground">ServiceAccount</dt><dd className="mt-1 font-mono text-xs">{detail.service_account_name}</dd></div>
              )}
              {detail.node_selector && Object.keys(detail.node_selector).length > 0 && (
                <div>
                  <dt className="text-xs text-muted-foreground">nodeSelector</dt>
                  <dd className="mt-1 font-mono text-xs">{Object.entries(detail.node_selector).map(([k, v]) => `${k}=${v}`).join(', ')}</dd>
                </div>
              )}
            </dl>

            <div className="space-y-2.5">
              <h3 className="text-sm font-semibold">{t('pods.detail.containers')}</h3>
              <div className="space-y-2">
                {allContainers.map((c) => {
                  const liveC = podMetric?.containers?.find((mc) => mc.name === c.name);
                  return (
                    <div key={`${c.init ? 'init-' : ''}${c.ephemeral ? 'eph-' : ''}${c.name}`} className="flex flex-col gap-2 rounded-lg border p-3 text-xs sm:flex-row sm:items-center sm:justify-between">
                      <div className="min-w-0 space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="font-mono font-semibold text-foreground">{c.name}</span>
                          {c.init && <Badge variant="secondary" className="text-[10px]">{t('pods.detail.initTag')}</Badge>}
                          {c.ephemeral && <Badge variant="outline" className="text-[10px]">ephemeral</Badge>}
                          <StatusBadge status={c.ready ? 'running' : c.state.toLowerCase()} dot label={c.reason || c.state} />
                          <span className="text-muted-foreground">{t('pods.columns.restarts')}: {c.restart_count}</span>
                          {c.exit_code !== undefined && c.state === 'Terminated' && (
                            <span className="font-mono text-[11px] text-muted-foreground">exitCode={c.exit_code}</span>
                          )}
                        </div>
                        <p className="truncate font-mono text-[11px] text-muted-foreground" title={c.image}>{c.image}</p>
                        {(c.cpu_request_milli || c.cpu_limit_milli || c.memory_request_bytes || c.memory_limit_bytes || liveC) && (
                          <div className="flex flex-wrap gap-3 font-mono text-[11px] text-muted-foreground">
                            {liveC && (
                              <span className="text-emerald-600 dark:text-emerald-400">
                                Live: {formatCPUMilli(liveC.cpu_milli)} · {formatBytes(liveC.memory_bytes)}
                              </span>
                            )}
                            <span>
                              CPU Req/Lim: {c.cpu_request_milli ? formatCPUMilli(c.cpu_request_milli) : '—'} / {c.cpu_limit_milli ? formatCPUMilli(c.cpu_limit_milli) : '∞'}
                            </span>
                            <span>
                              Mem Req/Lim: {c.memory_request_bytes ? formatBytes(c.memory_request_bytes) : '—'} / {c.memory_limit_bytes ? formatBytes(c.memory_limit_bytes) : '∞'}
                            </span>
                          </div>
                        )}
                        {(c.started_at || c.container_id) && (
                          <div className="flex flex-wrap gap-3 font-mono text-[10px] text-muted-foreground">
                            {c.started_at && <span>started: {formatDateTime(c.started_at)}</span>}
                            {c.container_id && <span className="truncate max-w-[280px]" title={c.container_id}>{c.container_id}</span>}
                          </div>
                        )}
                        {c.message && <p className="text-[11px] text-destructive">{c.message}</p>}
                        {c.last_termination_state && (
                          <div className="rounded border border-amber-500/30 bg-amber-500/10 px-2 py-1 font-mono text-[11px] text-amber-800 dark:text-amber-200">
                            Last Terminated: {c.last_termination_state.reason || 'Terminated'} (exit {c.last_termination_state.exit_code})
                            {c.last_termination_state.finished_at ? ` at ${formatDateTime(c.last_termination_state.finished_at)}` : ''}
                            {c.last_termination_state.message ? ` — ${c.last_termination_state.message}` : ''}
                          </div>
                        )}
                      </div>
                      <div className="flex shrink-0 items-center gap-1.5">
                        <Button size="sm" variant="outline" onClick={() => { setSelectedContainer(c.name); setTab('logs'); }}><Terminal className="mr-1.5 h-3.5 w-3.5" />{t('pods.actions.logs')}</Button>
                        {canExec && <Button size="sm" variant="outline" onClick={() => setModalTerminalContainer(c.name)}><SquareTerminal className="mr-1.5 h-3.5 w-3.5" />{t('pods.detail.tabTerminal')}</Button>}
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>

            {detail.conditions.length > 0 && (
              <div className="space-y-2">
                <h3 className="text-sm font-semibold">{t('pods.detail.conditions')}</h3>
                <div className="divide-y rounded-lg border text-xs">
                  {detail.conditions.map((cond) => (
                    <div key={cond.type} className="space-y-1 px-3 py-2">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="font-mono font-medium">{cond.type}</span>
                        <div className="flex items-center gap-2 text-muted-foreground">
                          <Badge variant={cond.status === 'True' ? 'secondary' : 'outline'} className="text-[10px]">{cond.status}</Badge>
                          {cond.reason && <span>{cond.reason}</span>}
                        </div>
                      </div>
                      {cond.message && <p className="text-[11px] text-muted-foreground">{cond.message}</p>}
                    </div>
                  ))}
                </div>
              </div>
            )}

            {(detail.tolerations?.length ?? 0) > 0 && (
              <div className="space-y-2">
                <h3 className="text-xs font-semibold text-muted-foreground">{t('nodes.detail.taintsTitle')} / Tolerations</h3>
                <div className="flex flex-wrap gap-1.5">
                  {detail.tolerations!.map((tol, idx) => (
                    <Badge key={idx} variant="outline" className="h-auto max-w-full py-0.5 break-all whitespace-normal font-mono text-[10px]">
                      {tol.key || '*'}{tol.operator ? ` ${tol.operator}` : ''}{tol.value ? `=${tol.value}` : ''}{tol.effect ? `:${tol.effect}` : ''}
                    </Badge>
                  ))}
                </div>
              </div>
            )}

            {(detail.volumes?.length ?? 0) > 0 && (
              <PodVolumesList
                volumes={detail.volumes!}
                title={t('workloads.detail.volumesTitle', { defaultValue: 'Pod Volumes' })}
                headingClassName="text-sm font-semibold"
              />
            )}

            <KVSection title={t('namespaces.columns.labels')} map={detail.labels} />
            <KVSection title={t('namespaces.detail.annotations')} map={detail.annotations} />
          </TabsContent>

          <TabsContent value="logs">
            <PodLogStreamViewer clusterId={clusterId} namespace={namespace} podName={podName} containers={allContainers} selectedContainer={selectedContainer} onSelectContainer={setSelectedContainer} />
          </TabsContent>

          {canExec && (
            <TabsContent value="terminal">
              <PodXtermTerminal clusterId={clusterId} namespace={namespace} podName={podName} containers={allContainers} selectedContainer={selectedContainer} onSelectContainer={setSelectedContainer} />
            </TabsContent>
          )}

          <TabsContent value="events" className="space-y-3"><EventsListPanel events={events} loading={eventsLoading} /></TabsContent>

          <TabsContent value="yaml" className="space-y-3">
            <div className="flex justify-end">
              <Button
                size="sm" variant="outline"
                onClick={async () => {
                  await navigator.clipboard.writeText(detail.yaml);
                  setCopiedYaml(true); toast.success(t('namespaces.detail.copied'));
                  window.setTimeout(() => setCopiedYaml(false), 1500);
                }}
              >
                {copiedYaml ? <Check className="mr-1.5 h-3.5 w-3.5" /> : <Copy className="mr-1.5 h-3.5 w-3.5" />}{t('namespaces.detail.copyYaml')}
              </Button>
            </div>
            <LineNumberedYamlEditor value={detail.yaml} readOnly fillViewport />
          </TabsContent>
        </Tabs>
      )}

      <PodWebTerminalModal
        open={modalTerminalContainer !== null}
        clusterId={clusterId}
        namespace={namespace}
        podName={podName}
        initialContainer={modalTerminalContainer ?? undefined}
        initialContainers={allContainers}
        onOpenChange={(o) => { if (!o) setModalTerminalContainer(null); }}
      />

      <RemoteFileManagerDialog
        open={fileManagerOpen}
        onOpenChange={setFileManagerOpen}
        title={t('fileTransfer.podTitle', { name: podName })}
        subtitle={selectedContainer ? `${namespace} · ${selectedContainer}` : namespace}
        initialPath="/"
        listFiles={listPodFiles}
        uploadFile={uploadPodFile}
        downloadFile={downloadPodFile}
        onMkdir={mkdirPodFile}
        onDeleteFile={deletePodFile}
        onRenameFile={renamePodFile}
        onReadFile={readPodFile}
        onWriteFile={writePodFile}
        onDownloadArchive={downloadPodArchive}
      />

      <TopologyDialog
        open={topologyOpen}
        clusterId={clusterId}
        namespace={namespace}
        titleSuffix={podName}
        podName={podName}
        onClose={() => setTopologyOpen(false)}
        onInspectPod={() => setTab('info')}
      />

      <NodeDetailSheet
        open={Boolean(inspectNodeName)}
        clusterId={clusterId}
        nodeName={inspectNodeName}
        onOpenChange={(o) => { if (!o) setInspectNodeName(null); }}
      />

      <PodDebugContainerDialog
        open={debugOpen}
        clusterId={clusterId}
        namespace={namespace}
        podName={podName}
        containers={detail?.containers ?? []}
        onOpenChange={setDebugOpen}
        onCreated={(updated) => {
          setDetail(updated);
          setReloadTick((v) => v + 1);
        }}
      />

      <PodPortForwardDialog
        open={pfOpen}
        clusterId={clusterId}
        namespace={namespace}
        podName={podName}
        onOpenChange={setPfOpen}
      />
    </>
  );
}
