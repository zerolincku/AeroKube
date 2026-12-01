import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Check,
  Copy,
  Download,
  RefreshCw,
  SquareTerminal,
  Terminal,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type K8sEventItem,
  type PodDetail,
  type PodLogsResult,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { formatDateTime } from '@/lib/format';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { StatusBadge } from '@/components/ui/status-badge';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { PodXtermTerminal } from './PodXtermTerminal';
import { PodWebTerminalModal } from './PodWebTerminalModal';

export type PodDetailTab = 'info' | 'logs' | 'terminal' | 'events' | 'yaml';

export function PodDetailSheet({
  open,
  clusterId,
  namespace,
  podName,
  initialTab = 'info',
  onOpenChange,
}: {
  open: boolean;
  clusterId: string;
  namespace: string;
  podName: string;
  initialTab?: PodDetailTab;
  onOpenChange: (open: boolean) => void;
}) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-3xl">
        {open && clusterId && namespace && podName && (
          <PodDetailBody
            key={`${clusterId}:${namespace}:${podName}:${initialTab}`}
            clusterId={clusterId}
            namespace={namespace}
            podName={podName}
            initialTab={initialTab}
          />
        )}
      </SheetContent>
    </Sheet>
  );
}

function PodDetailBody({
  clusterId,
  namespace,
  podName,
  initialTab,
}: {
  clusterId: string;
  namespace: string;
  podName: string;
  initialTab: PodDetailTab;
}) {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const canWrite = can(identity, 'workloads.write');
  const [tab, setTab] = useState<PodDetailTab>(initialTab);
  const [detail, setDetail] = useState<PodDetail | null>(null);
  const [loadingDetail, setLoadingDetail] = useState(true);
  const [events, setEvents] = useState<K8sEventItem[]>([]);
  const [eventsLoading, setEventsLoading] = useState(false);

  const [selectedContainer, setSelectedContainer] = useState('');
  const [tailLines, setTailLines] = useState('200');
  const [timestamps, setTimestamps] = useState(false);
  const [previous, setPrevious] = useState(false);
  const [followLogs, setFollowLogs] = useState(false);
  const [logs, setLogs] = useState<PodLogsResult | null>(null);
  const [logsLoading, setLogsLoading] = useState(false);
  const [copiedLogs, setCopiedLogs] = useState(false);
  const [copiedYaml, setCopiedYaml] = useState(false);
  const [modalTerminalContainer, setModalTerminalContainer] = useState<string | null>(null);
  const logsPreRef = useRef<HTMLPreElement | null>(null);

  useEffect(() => {
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setLoadingDetail(true);
      setEventsLoading(true);
      k8sResourcesApi
        .getPod(clusterId, namespace, podName)
        .then((res) => {
          if (!active) return;
          setDetail(res);
          const firstApp =
            res.containers.find((c) => !c.init)?.name || res.containers[0]?.name || '';
          setSelectedContainer((prev) => prev || firstApp);
        })
        .finally(() => {
          if (active) setLoadingDetail(false);
        });

      k8sResourcesApi
        .listEvents(clusterId, namespace, {
          involved_kind: 'Pod',
          involved_name: podName,
          page: 1,
          page_size: 100,
        })
        .then((res) => {
          if (active) setEvents(res.items);
        })
        .finally(() => {
          if (active) setEventsLoading(false);
        });
    });

    return () => {
      active = false;
    };
  }, [clusterId, namespace, podName]);

  const fetchLogs = useCallback(async () => {
    setLogsLoading(true);
    try {
      const res = await k8sResourcesApi.getPodLogs(clusterId, namespace, podName, {
        container: selectedContainer || undefined,
        tail_lines: Number.parseInt(tailLines, 10) || 200,
        timestamps,
        previous,
      });
      setLogs(res);
      if (!selectedContainer && res.container) {
        setSelectedContainer(res.container);
      }
    } finally {
      setLogsLoading(false);
    }
  }, [clusterId, namespace, podName, selectedContainer, tailLines, timestamps, previous]);

  useEffect(() => {
    if (tab !== 'logs') return;
    let active = true;
    queueMicrotask(() => {
      if (active) void fetchLogs();
    });
    return () => {
      active = false;
    };
  }, [tab, fetchLogs]);

  // 实时 Follow 日志轮询与自动滚动到底部
  useEffect(() => {
    if (tab !== 'logs' || !followLogs) return;
    const timer = window.setInterval(() => {
      void fetchLogs();
    }, 2000);
    return () => {
      window.clearInterval(timer);
    };
  }, [tab, followLogs, fetchLogs]);

  useEffect(() => {
    if (followLogs && logsPreRef.current) {
      logsPreRef.current.scrollTop = logsPreRef.current.scrollHeight;
    }
  }, [logs?.content, followLogs]);

  const handleDownloadLogs = () => {
    if (!logs?.content) return;
    const blob = new Blob([logs.content], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${podName}-${selectedContainer || logs.container || 'container'}.log`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  };

  const statusKey = (detail?.status || 'unknown').toLowerCase();

  return (
    <>
      <SheetHeader>
        <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
          <span>{t('pods.detail.title', { name: podName })}</span>
          {detail && (
            <StatusBadge
              status={statusKey}
              dot
              label={t(`pods.status.${statusKey}`, { defaultValue: detail.status })}
            />
          )}
        </SheetTitle>
        <SheetDescription className="sr-only">
          {t('pods.detail.title', { name: podName })}
        </SheetDescription>
      </SheetHeader>

      {loadingDetail || !detail ? (
        <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
      ) : (
        <Tabs value={tab} onValueChange={(v) => setTab(v as PodDetailTab)} className="space-y-4">
          <TabsList>
            <TabsTrigger value="info">{t('pods.detail.tabInfo')}</TabsTrigger>
            <TabsTrigger value="logs">{t('pods.detail.tabLogs')}</TabsTrigger>
            {canWrite && (
              <TabsTrigger value="terminal">{t('pods.detail.tabTerminal')}</TabsTrigger>
            )}
            <TabsTrigger value="events">
              {t('pods.detail.tabEvents')} ({events.length})
            </TabsTrigger>
            <TabsTrigger value="yaml">{t('pods.detail.tabYaml')}</TabsTrigger>
          </TabsList>

          <TabsContent value="info" className="space-y-5">
            <dl className="grid gap-3 rounded-lg border p-4 text-sm sm:grid-cols-2">
              <div>
                <dt className="text-xs text-muted-foreground">{t('pods.detail.nodeName')}</dt>
                <dd className="mt-1 font-mono font-medium">{detail.node_name || '—'}</dd>
              </div>
              <div>
                <dt className="text-xs text-muted-foreground">{t('pods.detail.podIP')}</dt>
                <dd className="mt-1 font-mono font-medium">
                  {detail.pod_ip || '—'}
                  {detail.host_ip ? ` / ${detail.host_ip}` : ''}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-muted-foreground">{t('pods.detail.owner')}</dt>
                <dd className="mt-1 font-mono text-xs">
                  {detail.owner_kind && detail.owner_name
                    ? `${detail.owner_kind} / ${detail.owner_name}`
                    : '—'}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-muted-foreground">{t('pods.detail.qos')}</dt>
                <dd className="mt-1 font-mono text-xs">{detail.qos_class || '—'}</dd>
              </div>
              <div>
                <dt className="text-xs text-muted-foreground">{t('pods.columns.restarts')}</dt>
                <dd className="mt-1 font-mono font-medium">{detail.restarts}</dd>
              </div>
              <div>
                <dt className="text-xs text-muted-foreground">{t('pods.columns.createdAt')}</dt>
                <dd className="mt-1 font-mono text-xs">{formatDateTime(detail.created_at)}</dd>
              </div>
            </dl>

            <div className="space-y-2.5">
              <h3 className="text-sm font-semibold">{t('pods.detail.containers')}</h3>
              <div className="space-y-2">
                {detail.containers.map((c) => (
                  <div
                    key={`${c.init ? 'init-' : ''}${c.name}`}
                    className="flex flex-col gap-2 rounded-lg border p-3 text-xs sm:flex-row sm:items-center sm:justify-between"
                  >
                    <div className="min-w-0 space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-mono font-semibold text-foreground">{c.name}</span>
                        {c.init && (
                          <Badge variant="secondary" className="text-[10px]">
                            {t('pods.detail.initTag')}
                          </Badge>
                        )}
                        <StatusBadge
                          status={c.ready ? 'running' : c.state.toLowerCase()}
                          dot
                          label={c.reason || c.state}
                        />
                        <span className="text-muted-foreground">
                          {t('pods.columns.restarts')}: {c.restart_count}
                        </span>
                      </div>
                      <p className="truncate font-mono text-[11px] text-muted-foreground" title={c.image}>
                        {c.image}
                      </p>
                      {c.message && (
                        <p className="text-[11px] text-destructive">{c.message}</p>
                      )}
                    </div>
                    <div className="flex shrink-0 items-center gap-1.5">
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => {
                          setSelectedContainer(c.name);
                          setTab('logs');
                        }}
                      >
                        <Terminal className="mr-1.5 h-3.5 w-3.5" />
                        {t('pods.actions.logs')}
                      </Button>
                      {canWrite && (
                        <Button
                          size="sm"
                          variant="outline"
                          onClick={() => setModalTerminalContainer(c.name)}
                        >
                          <SquareTerminal className="mr-1.5 h-3.5 w-3.5" />
                          {t('pods.detail.tabTerminal')}
                        </Button>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            </div>

            {detail.conditions.length > 0 && (
              <div className="space-y-2">
                <h3 className="text-sm font-semibold">{t('pods.detail.conditions')}</h3>
                <div className="divide-y rounded-lg border text-xs">
                  {detail.conditions.map((cond) => (
                    <div key={cond.type} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                      <span className="font-mono font-medium">{cond.type}</span>
                      <div className="flex items-center gap-2 text-muted-foreground">
                        <Badge variant={cond.status === 'True' ? 'secondary' : 'outline'} className="text-[10px]">
                          {cond.status}
                        </Badge>
                        {cond.reason && <span>{cond.reason}</span>}
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </TabsContent>

          <TabsContent value="logs" className="space-y-3">
            <div className="flex flex-wrap items-center gap-3 rounded-lg border bg-muted/20 p-3">
              <div className="w-44">
                <Select value={selectedContainer} onValueChange={setSelectedContainer}>
                  <SelectTrigger aria-label={t('pods.logs.container')} className="h-8 text-xs">
                    <SelectValue placeholder={t('pods.logs.container')} />
                  </SelectTrigger>
                  <SelectContent>
                    {detail.containers.map((c) => (
                      <SelectItem key={`${c.init ? 'init-' : ''}${c.name}`} value={c.name}>
                        {c.name}
                        {c.init ? ` (${t('pods.detail.initTag')})` : ''}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              <div className="w-36">
                <Select value={tailLines} onValueChange={setTailLines}>
                  <SelectTrigger aria-label={t('pods.logs.tailLines')} className="h-8 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {['100', '200', '500', '1000'].map((n) => (
                      <SelectItem key={n} value={n}>
                        {t('pods.logs.tailOption', { count: Number(n) })}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              <label className="flex cursor-pointer items-center gap-1.5 text-xs">
                <Switch checked={timestamps} onCheckedChange={setTimestamps} />
                <span>{t('pods.logs.timestamps')}</span>
              </label>

              <Label className="flex cursor-pointer items-center gap-1.5 text-xs font-normal">
                <Switch checked={previous} onCheckedChange={setPrevious} />
                <span>{t('pods.logs.previous')}</span>
              </Label>

              <Label className="flex cursor-pointer items-center gap-1.5 text-xs font-normal">
                <Switch checked={followLogs} onCheckedChange={setFollowLogs} />
                <span>{t('pods.logs.follow')}</span>
              </Label>

              <div className="ml-auto flex items-center gap-2">
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => void fetchLogs()}
                  disabled={logsLoading}
                >
                  <RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${logsLoading ? 'animate-spin' : ''}`} />
                  {t('rbac.refresh')}
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  disabled={!logs?.content}
                  onClick={handleDownloadLogs}
                >
                  <Download className="mr-1.5 h-3.5 w-3.5" />
                  {t('pods.logs.download')}
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  disabled={!logs?.content}
                  onClick={async () => {
                    if (!logs?.content) return;
                    await navigator.clipboard.writeText(logs.content);
                    setCopiedLogs(true);
                    toast.success(t('pods.logs.copied'));
                    window.setTimeout(() => setCopiedLogs(false), 1500);
                  }}
                >
                  {copiedLogs ? <Check className="mr-1.5 h-3.5 w-3.5" /> : <Copy className="mr-1.5 h-3.5 w-3.5" />}
                  {t('pods.logs.copy')}
                </Button>
              </div>
            </div>

            {logs?.truncated && (
              <p className="rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300">
                {t('pods.logs.truncated')}
              </p>
            )}

            <pre
              ref={logsPreRef}
              className="max-h-[460px] min-h-[260px] overflow-auto overscroll-contain rounded-lg border bg-zinc-950 p-3.5 font-mono text-xs leading-relaxed text-zinc-100 whitespace-pre-wrap break-all"
            >
              {logsLoading && !followLogs
                ? t('rbac.loading')
                : logs?.content || t('pods.logs.empty')}
            </pre>
          </TabsContent>

          {canWrite && (
            <TabsContent value="terminal">
              <PodXtermTerminal
                clusterId={clusterId}
                namespace={namespace}
                podName={podName}
                containers={detail.containers}
                selectedContainer={selectedContainer}
                onSelectContainer={setSelectedContainer}
              />
            </TabsContent>
          )}

          <TabsContent value="events" className="space-y-3">
            <EventsListPanel events={events} loading={eventsLoading} />
          </TabsContent>

          <TabsContent value="yaml" className="space-y-3">
            <div className="flex justify-end">
              <Button
                size="sm"
                variant="outline"
                onClick={async () => {
                  await navigator.clipboard.writeText(detail.yaml);
                  setCopiedYaml(true);
                  toast.success(t('namespaces.detail.copied'));
                  window.setTimeout(() => setCopiedYaml(false), 1500);
                }}
              >
                {copiedYaml ? <Check className="mr-1.5 h-3.5 w-3.5" /> : <Copy className="mr-1.5 h-3.5 w-3.5" />}
                {t('namespaces.detail.copyYaml')}
              </Button>
            </div>
            <pre className="max-h-[480px] overflow-auto overscroll-contain rounded-lg border bg-muted/40 p-3.5 font-mono text-xs leading-relaxed">
              {detail.yaml}
            </pre>
          </TabsContent>
        </Tabs>
      )}

      <PodWebTerminalModal
        open={modalTerminalContainer !== null}
        clusterId={clusterId}
        namespace={namespace}
        podName={podName}
        initialContainer={modalTerminalContainer ?? undefined}
        initialContainers={detail?.containers}
        onOpenChange={(open) => {
          if (!open) setModalTerminalContainer(null);
        }}
      />
    </>
  );
}

export function EventsListPanel({
  events,
  loading,
}: {
  events: K8sEventItem[];
  loading: boolean;
}) {
  const { t } = useTranslation();

  if (loading) {
    return <div className="py-10 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>;
  }
  if (events.length === 0) {
    return (
      <div className="rounded-lg border py-10 text-center text-sm text-muted-foreground">
        {t('pods.emptyEventsTitle')}
      </div>
    );
  }
  return (
    <div className="divide-y rounded-lg border">
      {events.map((ev) => (
        <div key={ev.name} className="space-y-1.5 p-3 text-xs">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <StatusBadge status={ev.type.toLowerCase()} dot label={ev.type} />
              <span className="font-mono font-semibold">{ev.reason}</span>
              <span className="text-muted-foreground">×{ev.count}</span>
            </div>
            <span className="font-mono text-[11px] text-muted-foreground">
              {formatDateTime(ev.last_seen)}
            </span>
          </div>
          <p className="text-foreground/90 leading-relaxed">{ev.message}</p>
          {ev.source && (
            <p className="font-mono text-[11px] text-muted-foreground">{ev.source}</p>
          )}
        </div>
      ))}
    </div>
  );
}
