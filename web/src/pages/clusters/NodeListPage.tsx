import { useCallback, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { Ban, Box, CheckCircle2, Eye, LogOut, Plus, Server, SquareTerminal, Tags, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import { clustersApi, type ClusterNode, type NodeDrainResult, type NodeTaint } from '@/api/modules/clusters';
import { k8sResourcesApi, type NodeMetricsSnapshot } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { ROUTE_PATHS } from '@/config/paths';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { NodeResourceUsageBar } from '@/components/clusters/cluster-ui';
import { NodeDetailSheet } from '@/components/resource-actions/NodeDetailSheet';
import { NodeWebSshSheet } from '@/components/resource-actions/NodeWebSshSheet';
import { ALL_NAMESPACES, useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useFetchData } from '@/hooks/use-fetch-data';
import { ClusterOnlySelector, K8sDataTable, SearchInput, type K8sColumn } from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { StatusBadge } from '@/components/ui/status-badge';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { ActionMenu, ActionMenuItem, ActionMenuSeparator } from '@/components/ActionMenu';

export default function NodeListPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const identity = useStore((s) => s.identity);
  const canWrite = can(identity, 'clusters.write');
  const canSSH = can(identity, 'nodes.ssh');
  const canReadWorkloads = can(identity, 'workloads.read');
  const { clusters, clustersLoaded, selectedClusterId, setClusterId } = useClusterNamespaceContext();

  const [search, setSearch] = useState('');
  const [drainTarget, setDrainTarget] = useState<ClusterNode | null>(null);
  const [drainCfg, setDrainCfg] = useState({ ignoreDS: true, emptyDir: false, force: false, grace: '30' });
  const [draining, setDraining] = useState(false);
  const [drainResult, setDrainResult] = useState<NodeDrainResult | null>(null);
  const [metaTarget, setMetaTarget] = useState<ClusterNode | null>(null);
  const [sshTarget, setSshTarget] = useState<ClusterNode | null>(null);
  const [detailTargetName, setDetailTargetName] = useState<string | null>(null);
  const [detailRefreshTick, setDetailRefreshTick] = useState(0);
  const [labelRows, setLabelRows] = useState<Array<{ key: string; value: string }>>([]);
  const [taintRows, setTaintRows] = useState<NodeTaint[]>([]);
  const [savingMeta, setSavingMeta] = useState(false);

  const openMetaEditor = (node: ClusterNode) => {
    setMetaTarget(node);
    setLabelRows(Object.entries(node.labels ?? {}).sort(([a], [b]) => a.localeCompare(b)).map(([key, value]) => ({ key, value })));
    setTaintRows((node.taints ?? []).map((item) => ({ ...item })));
  };

  const fetchNodes = useCallback(async () => {
    const empty: NodeMetricsSnapshot = { available: false, items: {} };
    if (!selectedClusterId) return { nodes: [] as ClusterNode[], metrics: empty };
    const [nodes, metrics] = await Promise.all([
      clustersApi.listNodes(selectedClusterId),
      k8sResourcesApi.getNodeMetrics(selectedClusterId).catch(() => empty),
    ]);
    return { nodes, metrics };
  }, [selectedClusterId]);

  const { data: nodesData, loading, error, refetch: loadNodes } = useFetchData(fetchNodes, { requestKey: `nodes:${selectedClusterId}` });
  const nodeMetrics = nodesData?.metrics;

  const filtered = useMemo(() => {
    const list = nodesData?.nodes ?? [];
    const q = search.trim().toLowerCase();
    return q ? list.filter((n) => n.name.toLowerCase().includes(q) || n.internal_ip.toLowerCase().includes(q) || n.roles.some((r) => r.toLowerCase().includes(q))) : list;
  }, [nodesData, search]);

  const goNodePods = (nodeName: string) =>
    navigate(`${ROUTE_PATHS.PODS}?cluster=${selectedClusterId}&namespace=${ALL_NAMESPACES}&node=${encodeURIComponent(nodeName)}`);

  const handleToggleCordon = async (node: ClusterNode) => {
    if (!selectedClusterId) return;
    try {
      await clustersApi.cordonNode(selectedClusterId, node.name, !node.unschedulable);
      toast.success(
        !node.unschedulable
          ? t('nodes.toast.cordoned', { name: node.name })
          : t('nodes.toast.uncordoned', { name: node.name }),
      );
      setDetailRefreshTick((v) => v + 1);
      await loadNodes();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    }
  };

  const columns: K8sColumn<ClusterNode>[] = [
    {
      header: t('clusters.detail.nodeColumns.name'), headClassName: 'w-[17%]',
      render: (node) => (
        <>
          <button
            type="button"
            className="block max-w-full text-left font-mono font-medium hover:text-primary hover:underline"
            onClick={() => setDetailTargetName(node.name)}
          >
            <TruncatedText text={node.name} mono className="font-medium" />
          </button>
          <div className="mt-0.5 truncate font-mono text-[11px] text-muted-foreground">{node.internal_ip || '—'} · {node.kubelet_version || '—'}</div>
        </>
      ),
    },
    { header: t('clusters.detail.nodeColumns.roles'), headClassName: 'w-[10%]', render: (n) => <div className="flex flex-wrap gap-1">{n.roles.map((r) => <Badge key={r} variant="secondary" className="text-[10px]">{r}</Badge>)}</div> },
    {
      header: t('clusters.detail.nodeColumns.status'), headClassName: 'w-[11%]',
      render: (n) => (
        <div className="flex flex-col items-start gap-1">
          <StatusBadge status={n.status === 'Ready' ? 'ready' : 'notready'} dot label={n.status === 'Ready' ? t('clusters.detail.nodeReady') : t('clusters.detail.nodeNotReady')} />
          {n.unschedulable && <Badge variant="outline" className="border-amber-500/50 text-[10px] text-amber-600 dark:text-amber-400">{t('clusters.detail.unschedulable')}</Badge>}
        </div>
      ),
    },
    {
      header: t('nodes.columns.taints'), headClassName: 'w-[16%]',
      render: (n) => {
        const taints = n.taints ?? [];
        return taints.length === 0 ? <span className="text-xs text-muted-foreground">—</span> : (
          <div className="flex min-w-0 flex-wrap gap-1">
            {taints.slice(0, 2).map((ta, i) => <TruncatedBadge key={`${ta.key}-${i}`} variant="outline" text={`${ta.key}${ta.value ? `=${ta.value}` : ''}:${ta.effect}`} className="font-mono text-[10px] font-normal" />)}
            {taints.length > 2 && <Badge variant="secondary" className="text-[10px]">+{taints.length - 2}</Badge>}
          </div>
        );
      },
    },
    {
      header: t('clusters.detail.nodeColumns.pods'), headClassName: 'w-[9%]', cellClassName: 'font-mono text-xs',
      render: (n) => (
        <TooltipProvider delayDuration={150}>
          <Tooltip>
            <TooltipTrigger asChild>
              {canReadWorkloads
                ? <button type="button" className="font-medium text-primary hover:underline" onClick={() => goNodePods(n.name)}>{n.pod_count} / {n.pod_capacity}</button>
                : <span className="cursor-help">{n.pod_count} / {n.pod_capacity}</span>}
            </TooltipTrigger>
            <TooltipContent side="top" align="start" className="w-60 space-y-1.5 p-3 text-xs">
              <div className="font-semibold">{t('nodes.podDensity.title')}</div>
              <div className="space-y-1 font-mono text-[11px]">
                <div className="flex justify-between gap-3"><span className="opacity-80">{t('nodes.podDensity.scheduled')}</span><span className="font-semibold">{n.pod_count}{n.pod_capacity > 0 ? ` (${Math.round((n.pod_count / n.pod_capacity) * 100)}%)` : ''}</span></div>
                <div className="flex justify-between gap-3"><span className="opacity-80">{t('nodes.podDensity.capacity')}</span><span>{n.pod_capacity}</span></div>
                <div className="flex justify-between gap-3"><span className="opacity-80">{t('nodes.podDensity.available')}</span><span>{Math.max(0, n.pod_capacity - n.pod_count)}{n.pod_capacity > 0 ? ` (${Math.round((Math.max(0, n.pod_capacity - n.pod_count) / n.pod_capacity) * 100)}%)` : ''}</span></div>
              </div>
              {canReadWorkloads && <div className="border-t border-background/20 pt-1.5 text-[11px] opacity-75">{t('nodes.podDensity.clickHint')}</div>}
            </TooltipContent>
          </Tooltip>
        </TooltipProvider>
      ),
    },
    {
      header: t('clusters.detail.nodeColumns.cpu'), headClassName: 'w-[15%]',
      render: (n) => <NodeResourceUsageBar kind="cpu" liveValue={nodeMetrics?.available ? nodeMetrics.items[n.name]?.cpu_milli : undefined} requestedValue={n.cpu_requested_milli} allocatableValue={n.cpu_allocatable_milli} capacityValue={n.cpu_capacity_milli} />,
    },
    {
      header: t('clusters.detail.nodeColumns.memory'), headClassName: 'w-[16%]',
      render: (n) => <NodeResourceUsageBar kind="memory" liveValue={nodeMetrics?.available ? nodeMetrics.items[n.name]?.memory_bytes : undefined} requestedValue={n.memory_requested_bytes} allocatableValue={n.memory_allocatable_bytes} capacityValue={n.memory_capacity_bytes} />,
    },
    {
      header: t('workloads.columns.actions'), headClassName: 'w-[6%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (n) => (
        <ActionMenu ariaLabel={t('rbac.moreActions', { name: n.name })} contentClassName="w-48">
          <ActionMenuItem icon={<Eye className="h-4 w-4" />} onClick={() => setDetailTargetName(n.name)}>{t('nodes.actions.viewDetail')}</ActionMenuItem>
          {canReadWorkloads && <ActionMenuItem icon={<Box className="h-4 w-4" />} onClick={() => goNodePods(n.name)}>{t('nodes.actions.viewPods')}</ActionMenuItem>}
          {canWrite && (
            <>
              <ActionMenuSeparator />
              <ActionMenuItem icon={n.unschedulable ? <CheckCircle2 className="h-4 w-4" /> : <Ban className="h-4 w-4" />} onClick={() => void handleToggleCordon(n)}>
                {n.unschedulable ? t('nodes.actions.uncordon') : t('nodes.actions.cordon')}
              </ActionMenuItem>
              {canSSH && <ActionMenuItem icon={<SquareTerminal className="h-4 w-4" />} onClick={() => setSshTarget(n)}>{t('nodes.actions.ssh')}</ActionMenuItem>}
              <ActionMenuItem icon={<Tags className="h-4 w-4" />} onClick={() => openMetaEditor(n)}>{t('nodes.actions.editMeta')}</ActionMenuItem>
              <ActionMenuItem className="text-amber-600 focus:text-amber-600 dark:text-amber-400" icon={<LogOut className="h-4 w-4" />} onClick={() => { setDrainTarget(n); setDrainResult(null); setDrainCfg({ ignoreDS: true, emptyDir: false, force: false, grace: '30' }); }}>
                {t('nodes.actions.drain')}
              </ActionMenuItem>
            </>
          )}
        </ActionMenu>
      ),
    },
  ];

  const drainSwitches = [
    ['ignoreDS', 'nodes.drainDialog.ignoreDaemonSets'],
    ['emptyDir', 'nodes.drainDialog.deleteEmptyDir'],
    ['force', 'nodes.drainDialog.force'],
  ] as const;

  return (
    <div className="ui-page-stack">
      <PageHeader title={t('nodes.title')} description={t('nodes.subtitle')}>
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <ClusterOnlySelector clusters={clusters} selectedClusterId={selectedClusterId} onClusterChange={setClusterId} onRefresh={() => void loadNodes()} refreshing={loading} ariaLabel={t('namespaces.selectCluster')} refreshLabel={t('common.refresh')} />
          </div>
        )}
      </PageHeader>
      <ErrorNotice error={error} retry={() => void loadNodes()} />

      {clustersLoaded && clusters.length === 0 ? <NoActiveClusterCard /> : (
        <Card className="overflow-hidden">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b bg-muted/20 p-4">
            <SearchInput value={search} onChange={setSearch} placeholder={t('nodes.searchPlaceholder')} />
          </div>
          <K8sDataTable columns={columns} items={filtered} rowKey={(n) => n.name} loading={loading} minWidth="min-w-[1160px] table-fixed" emptyIcon={<Server className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('nodes.emptyTitle')} emptyDescription={t('nodes.emptyDescription')} />
        </Card>
      )}

      <Dialog open={Boolean(drainTarget)} onOpenChange={(o) => { if (!o && !draining) { setDrainTarget(null); setDrainResult(null); } }}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{t('nodes.drainDialog.title', { name: drainTarget?.name ?? '' })}</DialogTitle>
            <DialogDescription>{t('nodes.drainDialog.description')}</DialogDescription>
          </DialogHeader>
          <div className="space-y-4 py-2">
            <div className="space-y-3 rounded-lg border p-3.5">
              {drainSwitches.map(([key, labelKey]) => (
                <Label key={key} className="flex cursor-pointer items-center justify-between gap-3 text-sm font-normal">
                  <span>{t(labelKey)}</span>
                  <Switch checked={drainCfg[key]} onCheckedChange={(v) => setDrainCfg((p) => ({ ...p, [key]: v }))} />
                </Label>
              ))}
              <div className="flex items-center justify-between gap-3 pt-1">
                <Label htmlFor="drain-grace" className="text-sm font-normal">{t('nodes.drainDialog.gracePeriod')}</Label>
                <Input id="drain-grace" type="number" min={0} max={600} value={drainCfg.grace} onChange={(e) => setDrainCfg((p) => ({ ...p, grace: e.target.value }))} className="w-24 font-mono text-xs" />
              </div>
            </div>
            {drainResult && (
              <div className="space-y-2 rounded-lg border bg-muted/30 p-3 text-xs">
                <div className="font-medium">{t('nodes.drainDialog.summary', { evicted: drainResult.evicted_pods.length, skipped: drainResult.skipped_pods.length, failed: drainResult.failed_pods.length })}</div>
                {drainResult.failed_pods.length > 0 && (
                  <div className="space-y-1 text-destructive">
                    {drainResult.failed_pods.map((f) => <div key={`${f.namespace}/${f.name}`} className="font-mono">{f.namespace}/{f.name}: {f.reason}</div>)}
                  </div>
                )}
              </div>
            )}
          </div>
          <DialogFooter>
            <Button variant="outline" disabled={draining} onClick={() => { setDrainTarget(null); setDrainResult(null); }}>{t('common.actions.cancel')}</Button>
            <Button
              variant="destructive" disabled={draining}
              onClick={async () => {
                if (!drainTarget || !selectedClusterId) return;
                setDraining(true);
                try {
                  const gp = Number.parseInt(drainCfg.grace, 10);
                  const res = await clustersApi.drainNode(selectedClusterId, drainTarget.name, {
                    ignore_daemonsets: drainCfg.ignoreDS, delete_emptydir_data: drainCfg.emptyDir, force: drainCfg.force,
                    grace_period_seconds: Number.isNaN(gp) ? undefined : gp,
                  });
                  setDrainResult(res);
                  toast.success(t('nodes.toast.drained', { name: drainTarget.name, evicted: res.evicted_pods.length }));
                  setDetailRefreshTick((v) => v + 1);
                  void loadNodes();
                } catch (err) {
                  toast.error(err instanceof Error ? err.message : t('common.error'));
                } finally { setDraining(false); }
              }}
            >
              {t('nodes.actions.drain')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={Boolean(metaTarget)} onOpenChange={(o) => { if (!o && !savingMeta) setMetaTarget(null); }}>
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{t('nodes.metaDialog.title', { name: metaTarget?.name ?? '' })}</DialogTitle>
            <DialogDescription>{t('nodes.metaDialog.description')}</DialogDescription>
          </DialogHeader>
          <Tabs defaultValue="taints" className="space-y-3">
            <TabsList>
              <TabsTrigger value="taints">{t('nodes.columns.taints')} ({taintRows.length})</TabsTrigger>
              <TabsTrigger value="labels">{t('nodes.metaDialog.labelsTab')} ({labelRows.length})</TabsTrigger>
            </TabsList>
            <TabsContent value="taints" className="space-y-2.5">
              <div className="max-h-[300px] space-y-2 overflow-y-auto pr-1">
                {taintRows.map((row, idx) => (
                  <div key={idx} className="grid grid-cols-12 items-center gap-2">
                    <Input value={row.key} onChange={(e) => setTaintRows((p) => p.map((x, i) => i === idx ? { ...x, key: e.target.value } : x))} placeholder="Key" className="col-span-4 font-mono text-xs" />
                    <Input value={row.value} onChange={(e) => setTaintRows((p) => p.map((x, i) => i === idx ? { ...x, value: e.target.value } : x))} placeholder="Value" className="col-span-3 font-mono text-xs" />
                    <div className="col-span-4">
                      <Select value={row.effect} onValueChange={(val) => setTaintRows((p) => p.map((x, i) => i === idx ? { ...x, effect: val } : x))}>
                        <SelectTrigger className="h-9 text-xs font-mono"><SelectValue /></SelectTrigger>
                        <SelectContent>
                          {['NoSchedule', 'PreferNoSchedule', 'NoExecute'].map((eff) => <SelectItem key={eff} value={eff}>{eff}</SelectItem>)}
                        </SelectContent>
                      </Select>
                    </div>
                    <Button type="button" variant="ghost" size="icon" className="col-span-1 h-8 w-8 text-destructive" onClick={() => setTaintRows((p) => p.filter((_, i) => i !== idx))}><Trash2 className="h-3.5 w-3.5" /></Button>
                  </div>
                ))}
              </div>
              <Button type="button" variant="outline" size="sm" onClick={() => setTaintRows((p) => [...p, { key: '', value: '', effect: 'NoSchedule' }])}><Plus className="mr-1.5 h-3.5 w-3.5" />{t('nodes.metaDialog.addTaint')}</Button>
            </TabsContent>
            <TabsContent value="labels" className="space-y-2.5">
              <div className="max-h-[300px] space-y-2 overflow-y-auto pr-1">
                {labelRows.map((row, idx) => (
                  <div key={idx} className="grid grid-cols-12 items-center gap-2">
                    <Input value={row.key} onChange={(e) => setLabelRows((p) => p.map((x, i) => i === idx ? { ...x, key: e.target.value } : x))} placeholder="Key" className="col-span-5 font-mono text-xs" />
                    <Input value={row.value} onChange={(e) => setLabelRows((p) => p.map((x, i) => i === idx ? { ...x, value: e.target.value } : x))} placeholder="Value" className="col-span-6 font-mono text-xs" />
                    <Button type="button" variant="ghost" size="icon" className="col-span-1 h-8 w-8 text-destructive" onClick={() => setLabelRows((p) => p.filter((_, i) => i !== idx))}><Trash2 className="h-3.5 w-3.5" /></Button>
                  </div>
                ))}
              </div>
              <Button type="button" variant="outline" size="sm" onClick={() => setLabelRows((p) => [...p, { key: '', value: '' }])}><Plus className="mr-1.5 h-3.5 w-3.5" />{t('nodes.metaDialog.addLabel')}</Button>
            </TabsContent>
          </Tabs>
          <DialogFooter>
            <Button variant="outline" disabled={savingMeta} onClick={() => setMetaTarget(null)}>{t('common.actions.cancel')}</Button>
            <Button
              disabled={savingMeta}
              onClick={async () => {
                if (!metaTarget || !selectedClusterId) return;
                setSavingMeta(true);
                try {
                  const labels: Record<string, string> = {};
                  labelRows.forEach((r) => { if (r.key.trim()) labels[r.key.trim()] = r.value.trim(); });
                  const taints = taintRows.filter((x) => x.key.trim()).map((x) => ({ key: x.key.trim(), value: (x.value ?? '').trim(), effect: x.effect }));
                  await clustersApi.updateNodeMetadata(selectedClusterId, metaTarget.name, { labels, taints });
                  toast.success(t('nodes.toast.metaUpdated', { name: metaTarget.name }));
                  setMetaTarget(null);
                  setDetailRefreshTick((v) => v + 1);
                  void loadNodes();
                } catch (err) {
                  toast.error(err instanceof Error ? err.message : t('common.error'));
                } finally { setSavingMeta(false); }
              }}
            >
              {t('common.actions.saveChanges')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <NodeDetailSheet
        open={Boolean(detailTargetName)}
        clusterId={selectedClusterId}
        nodeName={detailTargetName}
        liveMetric={detailTargetName && nodeMetrics?.available ? nodeMetrics.items[detailTargetName] : undefined}
        refreshTick={detailRefreshTick}
        onOpenChange={(o) => { if (!o) setDetailTargetName(null); }}
        onOpenPodsPage={canReadWorkloads ? goNodePods : undefined}
        onToggleCordon={canWrite ? handleToggleCordon : undefined}
        onEditMeta={canWrite ? openMetaEditor : undefined}
        onOpenSsh={canWrite && canSSH ? (n) => setSshTarget(n) : undefined}
        onDrain={canWrite ? (n) => { setDrainTarget(n); setDrainResult(null); setDrainCfg({ ignoreDS: true, emptyDir: false, force: false, grace: '30' }); } : undefined}
      />

      <NodeWebSshSheet open={Boolean(sshTarget)} clusterId={selectedClusterId} node={sshTarget} onOpenChange={(o) => { if (!o) setSshTarget(null); }} />
    </div>
  );
}
