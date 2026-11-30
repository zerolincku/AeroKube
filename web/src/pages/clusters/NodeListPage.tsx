import { useCallback, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import {
  Ban,
  Box,
  CheckCircle2,
  MoreHorizontal,
  RefreshCw,
  Search,
  Server,
} from 'lucide-react';
import { toast } from 'sonner';
import { clustersApi, type ClusterNode } from '@/api/modules/clusters';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { ROUTE_PATHS } from '@/config/paths';
import {
  calcUsagePercent,
  formatBytes,
  formatCPUMilli,
  progressVariantForPercent,
} from '@/lib/format';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { ALL_NAMESPACES, useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useFetchData } from '@/hooks/use-fetch-data';
import { Badge } from '@/components/ui/badge';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Progress } from '@/components/ui/progress';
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

  const fetchNodes = useCallback(async () => {
    if (!selectedClusterId) return [] as ClusterNode[];
    return clustersApi.listNodes(selectedClusterId);
  }, [selectedClusterId]);

  const {
    data: nodesData,
    loading,
    error,
    refetch: loadNodes,
  } = useFetchData(fetchNodes, {
    requestKey: `nodes:${selectedClusterId}`,
  });

  const filtered = useMemo(() => {
    const list = nodesData ?? [];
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
                      const cpuPct = calcUsagePercent(
                        node.cpu_requested_milli,
                        node.cpu_allocatable_milli,
                      );
                      const memPct = calcUsagePercent(
                        node.memory_requested_bytes,
                        node.memory_allocatable_bytes,
                      );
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
                              <span>
                                {node.pod_count} / {node.pod_capacity}
                              </span>
                            )}
                          </TableCell>
                          <TableCell>
                            <div className="space-y-1">
                              <div className="flex justify-between font-mono text-[11px]">
                                <span>{formatCPUMilli(node.cpu_requested_milli)}</span>
                                <span className="text-muted-foreground">{cpuPct}%</span>
                              </div>
                              <Progress
                                value={cpuPct}
                                variant={progressVariantForPercent(cpuPct)}
                                className="h-1.5"
                              />
                            </div>
                          </TableCell>
                          <TableCell>
                            <div className="space-y-1">
                              <div className="flex justify-between font-mono text-[11px]">
                                <span>{formatBytes(node.memory_requested_bytes)}</span>
                                <span className="text-muted-foreground">{memPct}%</span>
                              </div>
                              <Progress
                                value={memPct}
                                variant={progressVariantForPercent(memPct)}
                                className="h-1.5"
                              />
                            </div>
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
    </div>
  );
}
