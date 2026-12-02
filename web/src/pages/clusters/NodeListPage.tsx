import { useCallback, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import {
  Ban,
  Box,
  CheckCircle2,
  LogOut,
  MoreHorizontal,
  Plus,
  RefreshCw,
  Search,
  Server,
  SquareTerminal,
  Tags,
  Trash2,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  clustersApi,
  type ClusterNode,
  type NodeDrainResult,
  type NodeTaint,
} from '@/api/modules/clusters';
import {
  k8sResourcesApi,
  type NodeMetricsSnapshot,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { ROUTE_PATHS } from '@/config/paths';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { NodeResourceUsageBar } from '@/components/clusters/cluster-ui';
import { NodeWebSshSheet } from '@/components/resource-actions/NodeWebSshSheet';
import { ALL_NAMESPACES, useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useFetchData } from '@/hooks/use-fetch-data';
import { Badge } from '@/components/ui/badge';
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { StatusBadge } from '@/components/ui/status-badge';
import { EmptyState } from '@/components/ui/empty-state';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';

export default function NodeListPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const identity = useStore((s) => s.identity);
  const canWrite = can(identity, 'clusters.write');
  const canReadWorkloads = can(identity, 'workloads.read');

  const { clusters, clustersLoaded, selectedClusterId, setClusterId } =
    useClusterNamespaceContext();

  const [search, setSearch] = useState('');
  const [drainTarget, setDrainTarget] = useState<ClusterNode | null>(null);
  const [drainIgnoreDS, setDrainIgnoreDS] = useState(true);
  const [drainEmptyDir, setDrainEmptyDir] = useState(false);
  const [drainForce, setDrainForce] = useState(false);
  const [drainGrace, setDrainGrace] = useState('30');
  const [draining, setDraining] = useState(false);
  const [drainResult, setDrainResult] = useState<NodeDrainResult | null>(null);

  const [metaTarget, setMetaTarget] = useState<ClusterNode | null>(null);
  const [sshTarget, setSshTarget] = useState<ClusterNode | null>(null);
  const [labelRows, setLabelRows] = useState<Array<{ key: string; value: string }>>([]);
  const [taintRows, setTaintRows] = useState<NodeTaint[]>([]);
  const [savingMeta, setSavingMeta] = useState(false);

  const openMetaEditor = (node: ClusterNode) => {
    setMetaTarget(node);
    setLabelRows(
      Object.entries(node.labels ?? {})
        .sort(([a], [b]) => a.localeCompare(b))
        .map(([key, value]) => ({ key, value })),
    );
    setTaintRows((node.taints ?? []).map((item) => ({ ...item })));
  };

  const fetchNodes = useCallback(async () => {
    if (!selectedClusterId) {
      return {
        nodes: [] as ClusterNode[],
        metrics: { available: false, items: {} } as NodeMetricsSnapshot,
      };
    }
    const [nodeList, metricsSnap] = await Promise.all([
      clustersApi.listNodes(selectedClusterId),
      k8sResourcesApi
        .getNodeMetrics(selectedClusterId)
        .catch(() => ({ available: false, items: {} }) as NodeMetricsSnapshot),
    ]);
    return { nodes: nodeList, metrics: metricsSnap };
  }, [selectedClusterId]);

  const {
    data: nodesData,
    loading,
    error,
    refetch: loadNodes,
  } = useFetchData(fetchNodes, {
    requestKey: `nodes:${selectedClusterId}`,
  });

  const nodeMetrics = nodesData?.metrics;

  const filtered = useMemo(() => {
    const list = nodesData?.nodes ?? [];
    const q = search.trim().toLowerCase();
    if (!q) return list;
    return list.filter(
      (n) =>
        n.name.toLowerCase().includes(q) ||
        n.internal_ip.toLowerCase().includes(q) ||
        n.roles.some((r) => r.toLowerCase().includes(q)),
    );
  }, [nodesData, search]);

  const handleToggleCordon = async (node: ClusterNode) => {
    if (!selectedClusterId) return;
    const nextUnschedulable = !node.unschedulable;
    try {
      await clustersApi.cordonNode(selectedClusterId, node.name, nextUnschedulable);
      toast.success(
        nextUnschedulable ? t('nodes.toast.cordoned') : t('nodes.toast.uncordoned'),
      );
      await loadNodes();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    }
  };

  return (
    <div className="ui-page-stack">
      <PageHeader title={t('nodes.title')} description={t('nodes.subtitle')}>
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <div className="w-52">
              <Select value={selectedClusterId} onValueChange={setClusterId}>
                <SelectTrigger aria-label={t('namespaces.selectCluster')}>
                  <SelectValue placeholder={t('namespaces.selectCluster')} />
                </SelectTrigger>
                <SelectContent>
                  {clusters.map((c) => (
                    <SelectItem key={c.id} value={c.id}>
                      {c.name} ({c.code})
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <Button
              variant="outline"
              size="sm"
              onClick={() => void loadNodes()}
              disabled={loading}
            >
              <RefreshCw className={`mr-1.5 h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
              {t('common.refresh')}
            </Button>
          </div>
        )}
      </PageHeader>

      <ErrorNotice error={error} retry={() => void loadNodes()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <Card className="overflow-hidden">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b bg-muted/20 p-4">
            <div className="relative w-full sm:w-80">
              <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={t('nodes.searchPlaceholder')}
                className="pl-9"
              />
            </div>
          </div>

          {!loading && filtered.length === 0 ? (
            <CardContent className="py-12">
              <EmptyState
                icon={<Server className="h-6 w-6 text-muted-foreground" />}
                title={t('nodes.emptyTitle')}
                description={t('nodes.emptyDescription')}
              />
            </CardContent>
          ) : (
            <div className="overflow-x-auto">
              <Table className="min-w-[1160px] table-fixed">
                <TableHeader>
                  <TableRow className="bg-muted/25">
                    <TableHead className="w-[17%]">{t('clusters.detail.nodeColumns.name')}</TableHead>
                    <TableHead className="w-[10%]">{t('clusters.detail.nodeColumns.roles')}</TableHead>
                    <TableHead className="w-[11%]">{t('clusters.detail.nodeColumns.status')}</TableHead>
                    <TableHead className="w-[16%]">{t('nodes.columns.taints')}</TableHead>
                    <TableHead className="w-[9%]">{t('clusters.detail.nodeColumns.pods')}</TableHead>
                    <TableHead className="w-[15%]">{t('clusters.detail.nodeColumns.cpu')}</TableHead>
                    <TableHead className="w-[16%]">{t('clusters.detail.nodeColumns.memory')}</TableHead>
                    <TableHead className="w-[6%] pr-4 text-right">{t('workloads.columns.actions')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {loading ? (
                    <TableRow>
                      <TableCell colSpan={8} className="h-24 text-center text-muted-foreground">
                        {t('rbac.loading')}
                      </TableCell>
                    </TableRow>
                  ) : (
                    filtered.map((node) => {
                      const liveMetric = nodeMetrics?.available ? nodeMetrics.items[node.name] : undefined;
                      const taints = node.taints ?? [];
                      return (
                        <TableRow key={node.name}>
                          <TableCell>
                            <TruncatedText text={node.name} mono className="font-medium" />
                            <div className="mt-0.5 truncate font-mono text-[11px] text-muted-foreground">
                              {node.internal_ip || '—'} · {node.kubelet_version || '—'}
                            </div>
                          </TableCell>
                          <TableCell>
                            <div className="flex flex-wrap gap-1">
                              {node.roles.map((r) => (
                                <Badge key={r} variant="secondary" className="text-[10px]">
                                  {r}
                                </Badge>
                              ))}
                            </div>
                          </TableCell>
                          <TableCell>
                            <div className="flex flex-col items-start gap-1">
                              <StatusBadge
                                status={node.status === 'Ready' ? 'ready' : 'notready'}
                                dot
                                label={
                                  node.status === 'Ready'
                                    ? t('clusters.detail.nodeReady')
                                    : t('clusters.detail.nodeNotReady')
                                }
                              />
                              {node.unschedulable && (
                                <Badge
                                  variant="outline"
                                  className="border-amber-500/50 text-[10px] text-amber-600 dark:text-amber-400"
                                >
                                  {t('clusters.detail.unschedulable')}
                                </Badge>
                              )}
                            </div>
                          </TableCell>
                          <TableCell>
                            {taints.length === 0 ? (
                              <span className="text-xs text-muted-foreground">—</span>
                            ) : (
                              <div className="flex min-w-0 flex-wrap gap-1">
                                {taints.slice(0, 2).map((taint, idx) => (
                                  <TruncatedBadge
                                    key={`${taint.key}-${idx}`}
                                    variant="outline"
                                    text={`${taint.key}${taint.value ? `=${taint.value}` : ''}:${taint.effect}`}
                                    className="font-mono text-[10px] font-normal"
                                  />
                                ))}
                                {taints.length > 2 && (
                                  <Badge variant="secondary" className="text-[10px]">
                                    +{taints.length - 2}
                                  </Badge>
                                )}
                              </div>
                            )}
                          </TableCell>
                          <TableCell className="font-mono text-xs">
                            <TooltipProvider delayDuration={150}>
                              <Tooltip>
                                <TooltipTrigger asChild>
                                  {canReadWorkloads ? (
                                    <button
                                      type="button"
                                      className="font-medium text-primary hover:underline"
                                      onClick={() =>
                                        navigate(
                                          `${ROUTE_PATHS.PODS}?cluster=${selectedClusterId}&namespace=${ALL_NAMESPACES}&node=${encodeURIComponent(node.name)}`,
                                        )
                                      }
                                    >
                                      {node.pod_count} / {node.pod_capacity}
                                    </button>
                                  ) : (
                                    <span className="cursor-help">
                                      {node.pod_count} / {node.pod_capacity}
                                    </span>
                                  )}
                                </TooltipTrigger>
                                <TooltipContent side="top" align="start" className="w-60 space-y-1.5 p-3 text-xs">
                                  <div className="font-semibold">{t('nodes.podDensity.title')}</div>
                                  <div className="space-y-1 font-mono text-[11px]">
                                    <div className="flex items-center justify-between gap-3">
                                      <span className="opacity-80">{t('nodes.podDensity.scheduled')}</span>
                                      <span className="font-semibold">{node.pod_count}</span>
                                    </div>
                                    <div className="flex items-center justify-between gap-3">
                                      <span className="opacity-80">{t('nodes.podDensity.capacity')}</span>
                                      <span>{node.pod_capacity}</span>
                                    </div>
                                    <div className="flex items-center justify-between gap-3">
                                      <span className="opacity-80">{t('nodes.podDensity.available')}</span>
                                      <span>
                                        {Math.max(0, node.pod_capacity - node.pod_count)}
                                        {node.pod_capacity > 0
                                          ? ` (${Math.round((node.pod_count / node.pod_capacity) * 100)}%)`
                                          : ''}
                                      </span>
                                    </div>
                                  </div>
                                  {canReadWorkloads && (
                                    <div className="border-t border-background/20 pt-1.5 text-[11px] opacity-75">
                                      {t('nodes.podDensity.clickHint')}
                                    </div>
                                  )}
                                </TooltipContent>
                              </Tooltip>
                            </TooltipProvider>
                          </TableCell>
                          <TableCell>
                            <NodeResourceUsageBar
                              kind="cpu"
                              liveValue={liveMetric?.cpu_milli}
                              requestedValue={node.cpu_requested_milli}
                              allocatableValue={node.cpu_allocatable_milli}
                              capacityValue={node.cpu_capacity_milli}
                            />
                          </TableCell>
                          <TableCell>
                            <NodeResourceUsageBar
                              kind="memory"
                              liveValue={liveMetric?.memory_bytes}
                              requestedValue={node.memory_requested_bytes}
                              allocatableValue={node.memory_allocatable_bytes}
                              capacityValue={node.memory_capacity_bytes}
                            />
                          </TableCell>
                          <TableCell className="pr-4 text-right">
                            <DropdownMenu>
                              <DropdownMenuTrigger asChild>
                                <Button
                                  variant="ghost"
                                  size="icon"
                                  className="h-8 w-8"
                                  aria-label={t('rbac.moreActions', { name: node.name })}
                                >
                                  <MoreHorizontal className="h-4 w-4" />
                                </Button>
                              </DropdownMenuTrigger>
                              <DropdownMenuContent align="end" className="w-48">
                                {canReadWorkloads && (
                                  <DropdownMenuItem
                                    onClick={() =>
                                      navigate(
                                        `${ROUTE_PATHS.PODS}?cluster=${selectedClusterId}&namespace=${ALL_NAMESPACES}&node=${encodeURIComponent(node.name)}`,
                                      )
                                    }
                                  >
                                    <Box className="mr-2 h-4 w-4" />
                                    {t('nodes.actions.viewPods')}
                                  </DropdownMenuItem>
                                )}
                                {canWrite && (
                                  <>
                                    {canReadWorkloads && <DropdownMenuSeparator />}
                                    <DropdownMenuItem onClick={() => void handleToggleCordon(node)}>
                                      {node.unschedulable ? (
                                        <CheckCircle2 className="mr-2 h-4 w-4" />
                                      ) : (
                                        <Ban className="mr-2 h-4 w-4" />
                                      )}
                                      {node.unschedulable
                                        ? t('nodes.actions.uncordon')
                                        : t('nodes.actions.cordon')}
                                    </DropdownMenuItem>
                                    <DropdownMenuItem onClick={() => setSshTarget(node)}>
                                      <SquareTerminal className="mr-2 h-4 w-4" />
                                      {t('nodes.actions.ssh')}
                                    </DropdownMenuItem>
                                    <DropdownMenuItem onClick={() => openMetaEditor(node)}>
                                      <Tags className="mr-2 h-4 w-4" />
                                      {t('nodes.actions.editMeta')}
                                    </DropdownMenuItem>
                                    <DropdownMenuItem
                                      className="text-amber-600 focus:text-amber-600 dark:text-amber-400"
                                      onClick={() => {
                                        setDrainTarget(node);
                                        setDrainResult(null);
                                        setDrainIgnoreDS(true);
                                        setDrainEmptyDir(false);
                                        setDrainForce(false);
                                        setDrainGrace('30');
                                      }}
                                    >
                                      <LogOut className="mr-2 h-4 w-4" />
                                      {t('nodes.actions.drain')}
                                    </DropdownMenuItem>
                                  </>
                                )}
                              </DropdownMenuContent>
                            </DropdownMenu>
                          </TableCell>
                        </TableRow>
                      );
                    })
                  )}
                </TableBody>
              </Table>
            </div>
          )}
        </Card>
      )}

      {/* Node Drain 安全驱逐弹窗 */}
      <Dialog
        open={Boolean(drainTarget)}
        onOpenChange={(open) => {
          if (!open && !draining) {
            setDrainTarget(null);
            setDrainResult(null);
          }
        }}
      >
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>
              {t('nodes.drainDialog.title', { name: drainTarget?.name ?? '' })}
            </DialogTitle>
            <DialogDescription>{t('nodes.drainDialog.description')}</DialogDescription>
          </DialogHeader>

          <div className="space-y-4 py-2">
            <div className="space-y-3 rounded-lg border p-3.5">
              <Label className="flex cursor-pointer items-center justify-between gap-3 text-sm font-normal">
                <span>{t('nodes.drainDialog.ignoreDaemonSets')}</span>
                <Switch checked={drainIgnoreDS} onCheckedChange={setDrainIgnoreDS} />
              </Label>
              <Label className="flex cursor-pointer items-center justify-between gap-3 text-sm font-normal">
                <span>{t('nodes.drainDialog.deleteEmptyDir')}</span>
                <Switch checked={drainEmptyDir} onCheckedChange={setDrainEmptyDir} />
              </Label>
              <Label className="flex cursor-pointer items-center justify-between gap-3 text-sm font-normal">
                <span>{t('nodes.drainDialog.force')}</span>
                <Switch checked={drainForce} onCheckedChange={setDrainForce} />
              </Label>
              <div className="flex items-center justify-between gap-3 pt-1">
                <Label htmlFor="drain-grace" className="text-sm font-normal">
                  {t('nodes.drainDialog.gracePeriod')}
                </Label>
                <Input
                  id="drain-grace"
                  type="number"
                  min={0}
                  max={600}
                  value={drainGrace}
                  onChange={(e) => setDrainGrace(e.target.value)}
                  className="w-24 font-mono text-xs"
                />
              </div>
            </div>

            {drainResult && (
              <div className="space-y-2 rounded-lg border bg-muted/30 p-3 text-xs">
                <div className="font-medium">
                  {t('nodes.drainDialog.summary', {
                    evicted: drainResult.evicted_pods.length,
                    skipped: drainResult.skipped_pods.length,
                    failed: drainResult.failed_pods.length,
                  })}
                </div>
                {drainResult.failed_pods.length > 0 && (
                  <div className="space-y-1 text-destructive">
                    {drainResult.failed_pods.map((f) => (
                      <div key={`${f.namespace}/${f.name}`} className="font-mono">
                        {f.namespace}/{f.name}: {f.reason}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>

          <DialogFooter>
            <Button
              variant="outline"
              disabled={draining}
              onClick={() => {
                setDrainTarget(null);
                setDrainResult(null);
              }}
            >
              {t('common.actions.cancel')}
            </Button>
            <Button
              variant="destructive"
              disabled={draining}
              onClick={async () => {
                if (!drainTarget || !selectedClusterId) return;
                setDraining(true);
                try {
                  const gp = Number.parseInt(drainGrace, 10);
                  const res = await clustersApi.drainNode(selectedClusterId, drainTarget.name, {
                    ignore_daemonsets: drainIgnoreDS,
                    delete_emptydir_data: drainEmptyDir,
                    force: drainForce,
                    grace_period_seconds: Number.isNaN(gp) ? undefined : gp,
                  });
                  setDrainResult(res);
                  toast.success(
                    t('nodes.toast.drained', {
                      name: drainTarget.name,
                      evicted: res.evicted_pods.length,
                    }),
                  );
                  void loadNodes();
                } catch (err) {
                  toast.error(err instanceof Error ? err.message : t('common.error'));
                } finally {
                  setDraining(false);
                }
              }}
            >
              {t('nodes.actions.drain')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Node Labels & Taints 在线编辑弹窗 */}
      <Dialog
        open={Boolean(metaTarget)}
        onOpenChange={(open) => {
          if (!open && !savingMeta) setMetaTarget(null);
        }}
      >
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>
              {t('nodes.metaDialog.title', { name: metaTarget?.name ?? '' })}
            </DialogTitle>
            <DialogDescription>{t('nodes.metaDialog.description')}</DialogDescription>
          </DialogHeader>

          <Tabs defaultValue="taints" className="space-y-3">
            <TabsList>
              <TabsTrigger value="taints">
                {t('nodes.columns.taints')} ({taintRows.length})
              </TabsTrigger>
              <TabsTrigger value="labels">
                {t('nodes.metaDialog.labelsTab')} ({labelRows.length})
              </TabsTrigger>
            </TabsList>

            <TabsContent value="taints" className="space-y-2.5">
              <div className="max-h-[300px] space-y-2 overflow-y-auto pr-1">
                {taintRows.map((row, idx) => (
                  <div key={idx} className="grid grid-cols-12 items-center gap-2">
                    <Input
                      value={row.key}
                      onChange={(e) =>
                        setTaintRows((prev) =>
                          prev.map((item, i) => (i === idx ? { ...item, key: e.target.value } : item)),
                        )
                      }
                      placeholder="Key"
                      className="col-span-4 font-mono text-xs"
                    />
                    <Input
                      value={row.value}
                      onChange={(e) =>
                        setTaintRows((prev) =>
                          prev.map((item, i) => (i === idx ? { ...item, value: e.target.value } : item)),
                        )
                      }
                      placeholder="Value"
                      className="col-span-3 font-mono text-xs"
                    />
                    <div className="col-span-4">
                      <Select
                        value={row.effect}
                        onValueChange={(val) =>
                          setTaintRows((prev) =>
                            prev.map((item, i) => (i === idx ? { ...item, effect: val } : item)),
                          )
                        }
                      >
                        <SelectTrigger className="h-9 text-xs font-mono">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="NoSchedule">NoSchedule</SelectItem>
                          <SelectItem value="PreferNoSchedule">PreferNoSchedule</SelectItem>
                          <SelectItem value="NoExecute">NoExecute</SelectItem>
                        </SelectContent>
                      </Select>
                    </div>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      className="col-span-1 h-8 w-8 text-destructive"
                      onClick={() => setTaintRows((prev) => prev.filter((_, i) => i !== idx))}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </Button>
                  </div>
                ))}
              </div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() =>
                  setTaintRows((prev) => [...prev, { key: '', value: '', effect: 'NoSchedule' }])
                }
              >
                <Plus className="mr-1.5 h-3.5 w-3.5" />
                {t('nodes.metaDialog.addTaint')}
              </Button>
            </TabsContent>

            <TabsContent value="labels" className="space-y-2.5">
              <div className="max-h-[300px] space-y-2 overflow-y-auto pr-1">
                {labelRows.map((row, idx) => (
                  <div key={idx} className="grid grid-cols-12 items-center gap-2">
                    <Input
                      value={row.key}
                      onChange={(e) =>
                        setLabelRows((prev) =>
                          prev.map((item, i) => (i === idx ? { ...item, key: e.target.value } : item)),
                        )
                      }
                      placeholder="Key"
                      className="col-span-5 font-mono text-xs"
                    />
                    <Input
                      value={row.value}
                      onChange={(e) =>
                        setLabelRows((prev) =>
                          prev.map((item, i) => (i === idx ? { ...item, value: e.target.value } : item)),
                        )
                      }
                      placeholder="Value"
                      className="col-span-6 font-mono text-xs"
                    />
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      className="col-span-1 h-8 w-8 text-destructive"
                      onClick={() => setLabelRows((prev) => prev.filter((_, i) => i !== idx))}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </Button>
                  </div>
                ))}
              </div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => setLabelRows((prev) => [...prev, { key: '', value: '' }])}
              >
                <Plus className="mr-1.5 h-3.5 w-3.5" />
                {t('nodes.metaDialog.addLabel')}
              </Button>
            </TabsContent>
          </Tabs>

          <DialogFooter>
            <Button variant="outline" disabled={savingMeta} onClick={() => setMetaTarget(null)}>
              {t('common.actions.cancel')}
            </Button>
            <Button
              disabled={savingMeta}
              onClick={async () => {
                if (!metaTarget || !selectedClusterId) return;
                setSavingMeta(true);
                try {
                  const labelsPayload: Record<string, string> = {};
                  for (const r of labelRows) {
                    const k = r.key.trim();
                    if (k) labelsPayload[k] = r.value.trim();
                  }
                  const taintsPayload = taintRows
                    .filter((item) => item.key.trim() !== '')
                    .map((item) => ({
                      key: item.key.trim(),
                      value: (item.value ?? '').trim(),
                      effect: item.effect,
                    }));
                  await clustersApi.updateNodeMetadata(selectedClusterId, metaTarget.name, {
                    labels: labelsPayload,
                    taints: taintsPayload,
                  });
                  toast.success(t('nodes.toast.metaUpdated', { name: metaTarget.name }));
                  setMetaTarget(null);
                  void loadNodes();
                } catch (err) {
                  toast.error(err instanceof Error ? err.message : t('common.error'));
                } finally {
                  setSavingMeta(false);
                }
              }}
            >
              {t('common.actions.saveChanges')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <NodeWebSshSheet
        open={Boolean(sshTarget)}
        clusterId={selectedClusterId}
        node={sshTarget}
        onOpenChange={(open) => {
          if (!open) setSshTarget(null);
        }}
      />
    </div>
  );
}
