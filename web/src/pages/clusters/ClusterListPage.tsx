import { useCallback, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Plus, RefreshCw, Search, Server } from 'lucide-react';
import { toast } from 'sonner';
import {
  clustersApi,
  type Cluster,
  type ClusterOverviewSummary,
} from '@/api/modules/clusters';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { useFetchData } from '@/hooks/use-fetch-data';
import { ROUTE_PATHS } from '@/config/paths';
import { calcUsagePercent, formatBytes, formatCPUMilli, formatDateTime, progressVariantForPercent } from '@/lib/format';
import { PageHeader } from '@/components/rbac/shared';
import {
  ClusterEnvBadge,
  ClusterKpiGrid,
  ClusterOnboardingCard,
} from '@/components/clusters/cluster-ui';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { LabelWithTooltip } from '@/components/ui/info-tooltip';
import { TruncatedText } from '@/components/ui/truncated-tooltip';
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import { Card, CardContent } from '@/components/ui/card';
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
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import {
  ClusterActionMenu,
  ClusterDeleteDialog,
  ClusterEditDialog,
  ClusterImportSheet,
} from '@/components/resource-actions';

const emptySummary: ClusterOverviewSummary = {
  total_clusters: 0,
  ready_clusters: 0,
  abnormal_clusters: 0,
  disabled_clusters: 0,
  total_nodes: 0,
  ready_nodes: 0,
  total_pods: 0,
  cpu_capacity_milli: 0,
  cpu_allocatable_milli: 0,
  cpu_requested_milli: 0,
  memory_capacity_bytes: 0,
  memory_allocatable_bytes: 0,
  memory_requested_bytes: 0,
};

export default function ClusterListPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const identity = useStore((state) => state.identity);
  const canWrite = can(identity, 'clusters.write');
  const canReadNamespaces = can(identity, 'namespaces.read');

  const [page, setPage] = useState(1);
  const [pageSize] = useState(20);
  const [search, setSearch] = useState('');
  const [envFilter, setEnvFilter] = useState('all');
  const [statusFilter, setStatusFilter] = useState('all');

  const [sheetOpen, setSheetOpen] = useState(false);
  const [sheetMode, setSheetMode] = useState<'create' | 'credential'>('create');
  const [credentialTarget, setCredentialTarget] = useState<Cluster | null>(null);
  const [editTarget, setEditTarget] = useState<Cluster | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<Cluster | null>(null);

  const fetcher = useCallback(
    () =>
      clustersApi.list({
        page,
        page_size: pageSize,
        search: search.trim() || undefined,
        environment: envFilter === 'all' ? undefined : envFilter,
        status: statusFilter === 'all' ? undefined : statusFilter,
      }),
    [page, pageSize, search, envFilter, statusFilter],
  );

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `${page}:${pageSize}:${search}:${envFilter}:${statusFilter}`,
  });

  const items = data?.items ?? [];
  const total = data?.total ?? 0;
  const summary = data?.summary ?? emptySummary;

  const handleSync = async (cluster: Cluster) => {
    try {
      await clustersApi.sync(cluster.id);
      toast.success(t('clusters.toast.synced'));
      void refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleToggleEnabled = async (cluster: Cluster) => {
    try {
      await clustersApi.patch(cluster.id, {
        enabled: !cluster.enabled,
        version: cluster.version,
      });
      toast.success(t('clusters.toast.updated'));
      void refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const totalPages = Math.max(1, Math.ceil(total / pageSize));
  const hasFilters = Boolean(search.trim()) || envFilter !== 'all' || statusFilter !== 'all';

  return (
    <div className="ui-page-stack">
      <PageHeader title={t('clusters.title')} description={t('clusters.subtitle')}>
        <Button variant="outline" onClick={() => void refetch()} disabled={loading}>
          <RefreshCw className={`mr-1.5 h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
          {t('common.actions.refresh')}
        </Button>
        {canWrite && (
          <Button
            onClick={() => {
              setSheetMode('create');
              setCredentialTarget(null);
              setSheetOpen(true);
            }}
          >
            <Plus className="mr-1.5 h-4 w-4" />
            {t('clusters.importBtn')}
          </Button>
        )}
      </PageHeader>

      <ClusterKpiGrid summary={summary} />

      {error && (
        <div className="rounded-md border border-destructive/40 bg-destructive/10 px-4 py-3 text-sm text-destructive">
          {error.message}
        </div>
      )}

      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b bg-muted/15 p-4 sm:flex-row sm:items-center">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute top-2.5 left-3 h-4 w-4 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setPage(1);
              }}
              placeholder={t('clusters.searchPlaceholder')}
              className="bg-background pl-9"
            />
          </div>
          <div className="w-full sm:w-44">
            <Select
              value={envFilter}
              onValueChange={(v) => {
                setEnvFilter(v);
                setPage(1);
              }}
            >
              <SelectTrigger className="bg-background">
                <SelectValue placeholder={t('clusters.allEnvironments')} />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">{t('clusters.allEnvironments')}</SelectItem>
                <SelectItem value="prod">{t('clusters.env.prod')}</SelectItem>
                <SelectItem value="staging">{t('clusters.env.staging')}</SelectItem>
                <SelectItem value="test">{t('clusters.env.test')}</SelectItem>
                <SelectItem value="dev">{t('clusters.env.dev')}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="w-full sm:w-44">
            <Select
              value={statusFilter}
              onValueChange={(v) => {
                setStatusFilter(v);
                setPage(1);
              }}
            >
              <SelectTrigger className="bg-background">
                <SelectValue placeholder={t('clusters.allStatuses')} />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">{t('clusters.allStatuses')}</SelectItem>
                <SelectItem value="ready">{t('clusters.status.ready')}</SelectItem>
                <SelectItem value="degraded">{t('clusters.status.degraded')}</SelectItem>
                <SelectItem value="unreachable">{t('clusters.status.unreachable')}</SelectItem>
                <SelectItem value="disabled">{t('clusters.status.disabled')}</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>

        <CardContent className="p-0">
          {!loading && items.length === 0 ? (
            hasFilters ? (
              <EmptyState
                icon={<Server className="h-6 w-6 text-muted-foreground" />}
                title={t('clusters.emptyTitle')}
                description={t('clusters.emptyDescription')}
              />
            ) : (
              <ClusterOnboardingCard
                title={t('clusters.emptyTitle')}
                description={t('clusters.emptyDescription')}
                actionLabel={canWrite ? t('clusters.importBtn') : undefined}
                onAction={
                  canWrite
                    ? () => {
                        setSheetMode('create');
                        setCredentialTarget(null);
                        setSheetOpen(true);
                      }
                    : undefined
                }
              />
            )
          ) : (
            <div className="overflow-x-auto">
              <Table className="min-w-[1100px] table-fixed">
                <TableHeader>
                  <TableRow className="bg-muted/25">
                    <TableHead className="w-[17%]">
                      <LabelWithTooltip
                        label={t('clusters.columns.cluster')}
                        tooltip={t('clusters.columns.clusterHelp')}
                      />
                    </TableHead>
                    <TableHead className="w-[10%]">{t('clusters.columns.status')}</TableHead>
                    <TableHead className="w-[11%]">{t('clusters.columns.version')}</TableHead>
                    <TableHead className="w-[8%]">
                      <LabelWithTooltip
                        label={t('clusters.columns.nodes')}
                        tooltip={t('clusters.columns.nodesHelp')}
                      />
                    </TableHead>
                    <TableHead className="w-[17%]">
                      <LabelWithTooltip
                        label={t('clusters.columns.cpu')}
                        tooltip={t('clusters.columns.cpuHelp')}
                      />
                    </TableHead>
                    <TableHead className="w-[17%]">
                      <LabelWithTooltip
                        label={t('clusters.columns.memory')}
                        tooltip={t('clusters.columns.memoryHelp')}
                      />
                    </TableHead>
                    <TableHead className="w-[14%]">{t('clusters.columns.lastSynced')}</TableHead>
                    <TableHead className="w-[6%] pr-4 text-right">{t('clusters.columns.actions')}</TableHead>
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
                    items.map((cluster) => {
                      const effectiveStatus = cluster.enabled ? cluster.status : 'disabled';
                      const cpuPct = calcUsagePercent(cluster.cpu_requested_milli, cluster.cpu_allocatable_milli);
                      const memPct = calcUsagePercent(cluster.memory_requested_bytes, cluster.memory_allocatable_bytes);
                      return (
                        <TableRow key={cluster.id}>
                          <TableCell>
                            <div className="flex min-w-0 flex-col gap-0.5">
                              <div className="flex min-w-0 items-center gap-2">
                                <Link
                                  to={`${ROUTE_PATHS.CLUSTERS}/${cluster.id}`}
                                  className="truncate font-semibold hover:text-primary hover:underline"
                                >
                                  {cluster.name}
                                </Link>
                                <ClusterEnvBadge environment={cluster.environment} />
                              </div>
                              <span className="truncate font-mono text-xs text-muted-foreground">
                                {cluster.code}
                                {cluster.region ? ` · ${cluster.region}` : ''}
                              </span>
                            </div>
                          </TableCell>
                          <TableCell>
                            <div className="flex flex-col items-start gap-1">
                              <StatusBadge
                                status={effectiveStatus}
                                dot
                                label={t(`clusters.status.${effectiveStatus}`)}
                              />
                              {cluster.enabled && cluster.api_latency_ms > 0 && effectiveStatus !== 'unreachable' && (
                                <TooltipProvider delayDuration={150}>
                                  <Tooltip>
                                    <TooltipTrigger asChild>
                                      <button
                                        type="button"
                                        aria-label={t('clusters.columns.apiLatencyTooltip', { ms: cluster.api_latency_ms })}
                                        className="cursor-help border-b border-dotted border-muted-foreground/50 text-[11px] text-muted-foreground tabular-nums transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring"
                                      >
                                        {cluster.api_latency_ms} ms
                                      </button>
                                    </TooltipTrigger>
                                    <TooltipContent side="bottom" sideOffset={4}>
                                      {t('clusters.columns.apiLatencyTooltip', { ms: cluster.api_latency_ms })}
                                    </TooltipContent>
                                  </Tooltip>
                                </TooltipProvider>
                              )}
                              {cluster.status_message && effectiveStatus !== 'ready' && (
                                <TruncatedText
                                  text={cluster.status_message}
                                  className="text-[11px] text-muted-foreground"
                                />
                              )}
                            </div>
                          </TableCell>
                          <TableCell className="truncate font-mono text-xs">
                            {cluster.kubernetes_version || '—'}
                          </TableCell>
                          <TableCell className="text-sm tabular-nums">
                            {cluster.node_ready_count} / {cluster.node_count}
                          </TableCell>
                          <TableCell>
                            <div className="space-y-1">
                              <div className="flex justify-between text-xs tabular-nums">
                                <span>{formatCPUMilli(cluster.cpu_requested_milli)}</span>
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
                              <div className="flex justify-between text-xs tabular-nums">
                                <span>{formatBytes(cluster.memory_requested_bytes)}</span>
                                <span className="text-muted-foreground">{memPct}%</span>
                              </div>
                              <Progress
                                value={memPct}
                                variant={progressVariantForPercent(memPct)}
                                className="h-1.5"
                              />
                            </div>
                          </TableCell>
                          <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                            {formatDateTime(cluster.last_synced_at)}
                          </TableCell>
                          <TableCell className="pr-4 text-right">
                            <ClusterActionMenu
                              cluster={cluster}
                              canWrite={canWrite}
                              canReadNamespaces={canReadNamespaces}
                              onViewDetail={(c) => navigate(`${ROUTE_PATHS.CLUSTERS}/${c.id}`)}
                              onOpenNamespaces={(c) => navigate(`${ROUTE_PATHS.NAMESPACES}?cluster=${c.id}`)}
                              onSync={(c) => void handleSync(c)}
                              onEdit={(c) => setEditTarget(c)}
                              onRotateCredential={(c) => {
                                setSheetMode('credential');
                                setCredentialTarget(c);
                                setSheetOpen(true);
                              }}
                              onToggleEnabled={(c) => void handleToggleEnabled(c)}
                              onRemove={(c) => setDeleteTarget(c)}
                            />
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
            <div className="flex flex-col gap-3 border-t bg-background px-5 py-3.5 sm:flex-row sm:items-center sm:justify-between">
              <span className="text-xs text-muted-foreground">
                {t('rbac.pagination', { total, page, pages: totalPages })}
              </span>
              <div className="flex items-center gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  disabled={page <= 1}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                >
                  {t('rbac.previous')}
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={page >= totalPages}
                  onClick={() => setPage((p) => p + 1)}
                >
                  {t('rbac.next')}
                </Button>
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      <ClusterImportSheet
        open={sheetOpen}
        mode={sheetMode}
        targetCluster={credentialTarget}
        onOpenChange={setSheetOpen}
        onTestConnection={(input) => clustersApi.testConnection(input)}
        onCreate={async (input) => {
          await clustersApi.create(input);
          toast.success(t('clusters.toast.imported'));
          await refetch();
        }}
        onRotateCredential={async (clusterId, input) => {
          await clustersApi.updateCredential(clusterId, input);
          toast.success(t('clusters.toast.credentialUpdated'));
          await refetch();
        }}
      />

      <ClusterEditDialog
        cluster={editTarget}
        open={Boolean(editTarget)}
        onOpenChange={(open) => !open && setEditTarget(null)}
        onSave={async (clusterId, patchData) => {
          await clustersApi.patch(clusterId, patchData);
          toast.success(t('clusters.toast.updated'));
          await refetch();
        }}
      />

      <ClusterDeleteDialog
        cluster={deleteTarget}
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => !open && setDeleteTarget(null)}
        onConfirm={async (cluster) => {
          await clustersApi.remove(cluster.id, cluster.version);
          toast.success(t('clusters.toast.removed'));
          await refetch();
        }}
      />
    </div>
  );
}
