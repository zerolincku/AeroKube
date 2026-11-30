import { useCallback, useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  Box,
  FolderGit2,
  Layers,
  MoreHorizontal,
  Network,
  Plus,
  RefreshCw,
  Search,
  Eye,
  Pencil,
  SlidersHorizontal,
  Trash2,
} from 'lucide-react';
import { toast } from 'sonner';
import { clustersApi } from '@/api/modules/clusters';
import { namespacesApi, type ClusterNamespace } from '@/api/modules/namespaces';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { useFetchData } from '@/hooks/use-fetch-data';
import { ROUTE_PATHS } from '@/config/paths';
import { calcUsagePercent, formatBytes, formatCPUMilli, formatDateTime, progressVariantForPercent } from '@/lib/format';
import { PageHeader } from '@/components/rbac/shared';
import { ClusterOnboardingCard } from '@/components/clusters/cluster-ui';
import { K8sLabelsCell } from '@/components/clusters/K8sLabelsCell';
import { LabelWithTooltip } from '@/components/ui/info-tooltip';
import { TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent } from '@/components/ui/card';
import { Progress } from '@/components/ui/progress';
import { Switch } from '@/components/ui/switch';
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
import {
  NamespaceDeleteDialog,
  NamespaceDetailSheet,
  NamespaceFormSheet,
  NamespaceQuotaSheet,
} from '@/components/resource-actions';

const LAST_CLUSTER_STORAGE_KEY = 'aero-kube.selected-cluster-id';

export default function NamespaceListPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const identity = useStore((state) => state.identity);
  const canWrite = can(identity, 'namespaces.write');
  const canReadWorkloads = can(identity, 'workloads.read');
  const canReadResources = can(identity, 'resources.read');

  const [manualClusterId, setManualClusterId] = useState<string>('');
  const [page, setPage] = useState(1);
  const [pageSize] = useState(20);
  const [search, setSearch] = useState('');
  const [hideSystem, setHideSystem] = useState(false);

  const [formOpen, setFormOpen] = useState(false);
  const [formMode, setFormMode] = useState<'create' | 'edit'>('create');
  const [editTarget, setEditTarget] = useState<ClusterNamespace | null>(null);
  const [quotaTargetName, setQuotaTargetName] = useState<string | null>(null);
  const [detailTargetName, setDetailTargetName] = useState<string | null>(null);
  const [deleteTargetName, setDeleteTargetName] = useState<string | null>(null);

  const clusterFetcher = useCallback(
    () => clustersApi.list({ page: 1, page_size: 100 }),
    [],
  );
  const {
    data: clusterRes,
    loading: clustersLoading,
    error: clusterErr,
  } = useFetchData(clusterFetcher);

  const clusters = useMemo(
    () => (clusterRes?.items ?? []).filter((c) => c.enabled),
    [clusterRes],
  );

  const selectedClusterId = useMemo(() => {
    if (clusters.length === 0) return '';
    const paramCluster = searchParams.get('cluster') ?? '';
    const savedCluster =
      typeof window !== 'undefined'
        ? window.localStorage.getItem(LAST_CLUSTER_STORAGE_KEY) ?? ''
        : '';
    return (
      clusters.find((c) => c.id === manualClusterId)?.id ??
      clusters.find((c) => c.id === paramCluster)?.id ??
      clusters.find((c) => c.id === savedCluster)?.id ??
      clusters[0].id
    );
  }, [clusters, manualClusterId, searchParams]);

  const handleClusterSwitch = (nextId: string) => {
    setManualClusterId(nextId);
    setPage(1);
    window.localStorage.setItem(LAST_CLUSTER_STORAGE_KEY, nextId);
    setSearchParams({ cluster: nextId }, { replace: true });
  };

  const nsFetcher = useCallback(async () => {
    if (!selectedClusterId) {
      return { items: [] as ClusterNamespace[], total: 0, page: 1, page_size: pageSize };
    }
    return namespacesApi.list(selectedClusterId, {
      page,
      page_size: pageSize,
      search: search.trim() || undefined,
      hide_system: hideSystem || undefined,
    });
  }, [selectedClusterId, page, pageSize, search, hideSystem]);

  const {
    data: nsData,
    loading: nsLoading,
    error: nsError,
    refetch: refetchNamespaces,
  } = useFetchData(nsFetcher, {
    requestKey: `${selectedClusterId}:${page}:${pageSize}:${search}:${hideSystem}`,
  });

  if (!clustersLoading && clusters.length === 0) {
    return (
      <div className="ui-page-stack">
        <PageHeader title={t('namespaces.title')} description={t('namespaces.subtitle')} />
        <Card>
          <CardContent className="p-0">
            <ClusterOnboardingCard
              title={t('namespaces.noClustersTitle')}
              description={t('namespaces.noClustersDesc')}
              actionLabel={t('namespaces.goClusters')}
              onAction={() => navigate(ROUTE_PATHS.CLUSTERS)}
            />
          </CardContent>
        </Card>
      </div>
    );
  }

  const items = nsData?.items ?? [];
  const total = nsData?.total ?? 0;
  const totalPages = Math.max(1, Math.ceil(total / pageSize));
  const activeError = clusterErr ?? nsError;
  const loading = clustersLoading || nsLoading;

  return (
    <div className="ui-page-stack">
      <PageHeader title={t('namespaces.title')} description={t('namespaces.subtitle')}>
        <div className="w-60">
          <Select value={selectedClusterId} onValueChange={handleClusterSwitch}>
            <SelectTrigger aria-label={t('namespaces.selectCluster')} className="bg-background">
              <SelectValue placeholder={t('namespaces.selectCluster')} />
            </SelectTrigger>
            <SelectContent>
              {clusters.map((c) => (
                <SelectItem key={c.id} value={c.id}>
                  {c.name} ({c.code} · {t(`clusters.status.${c.status}`)})
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <Button variant="outline" onClick={() => void refetchNamespaces()} disabled={loading}>
          <RefreshCw className={`mr-1.5 h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
          {t('common.actions.refresh')}
        </Button>

        {canWrite && (
          <Button
            disabled={!selectedClusterId}
            onClick={() => {
              setFormMode('create');
              setEditTarget(null);
              setFormOpen(true);
            }}
          >
            <Plus className="mr-1.5 h-4 w-4" />
            {t('namespaces.createBtn')}
          </Button>
        )}
      </PageHeader>

      {activeError && (
        <div className="rounded-md border border-destructive/40 bg-destructive/10 px-4 py-3 text-sm text-destructive">
          {activeError.message}
        </div>
      )}

      <Card className="overflow-hidden">
        <div className="flex flex-col gap-4 border-b bg-muted/15 p-4 sm:flex-row sm:items-center sm:justify-between">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute top-2.5 left-3 h-4 w-4 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setPage(1);
              }}
              placeholder={t('namespaces.searchPlaceholder')}
              className="bg-background pl-9"
            />
          </div>

          <div className="flex items-center gap-2">
            <Switch
              id="hide-system-ns"
              checked={hideSystem}
              onCheckedChange={(checked) => {
                setHideSystem(checked);
                setPage(1);
              }}
            />
            <Label htmlFor="hide-system-ns" className="cursor-pointer text-xs font-normal">
              {t('namespaces.hideSystem')}
            </Label>
          </div>
        </div>

        <CardContent className="p-0">
          {!loading && items.length === 0 ? (
            <EmptyState
              icon={<FolderGit2 className="h-6 w-6 text-muted-foreground" />}
              title={t('namespaces.emptyTitle')}
              description={t('namespaces.emptyDescription')}
            />
          ) : (
            <div className="overflow-x-auto">
              <Table className="min-w-[940px]">
                <TableHeader>
                  <TableRow className="bg-muted/30">
                    <TableHead className="min-w-[210px]">
                      <LabelWithTooltip
                        label={t('namespaces.columns.name')}
                        tooltip={t('namespaces.columns.nameHelp')}
                      />
                    </TableHead>
                    <TableHead className="min-w-[116px]">{t('namespaces.columns.status')}</TableHead>
                    <TableHead className="w-44">
                      <LabelWithTooltip
                        label={t('namespaces.columns.cpuQuota')}
                        tooltip={t('namespaces.columns.cpuQuotaHelp')}
                      />
                    </TableHead>
                    <TableHead className="w-44">
                      <LabelWithTooltip
                        label={t('namespaces.columns.memQuota')}
                        tooltip={t('namespaces.columns.memQuotaHelp')}
                      />
                    </TableHead>
                    <TableHead className="w-28">
                      <LabelWithTooltip
                        label={t('namespaces.columns.podsQuota')}
                        tooltip={t('namespaces.columns.podsQuotaHelp')}
                      />
                    </TableHead>
                    <TableHead className="w-[320px] max-w-[340px]">
                      <LabelWithTooltip
                        label={t('namespaces.columns.labels')}
                        tooltip={t('namespaces.columns.labelsHelp')}
                      />
                    </TableHead>
                    <TableHead className="w-44">{t('namespaces.columns.createdAt')}</TableHead>
                    <TableHead className="w-16 pr-4 text-right">{t('namespaces.columns.actions')}</TableHead>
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
                    items.map((ns) => {
                      const q = ns.quota_usage;
                      const statusKey = ns.status.toLowerCase();
                      return (
                        <TableRow key={ns.name}>
                          <TableCell>
                            <button
                              type="button"
                              onClick={() => setDetailTargetName(ns.name)}
                              className="text-left font-mono font-medium hover:text-primary hover:underline"
                            >
                              {ns.name}
                            </button>
                            {(ns.display_name || ns.description) && (
                              <TruncatedText
                                text={[ns.display_name, ns.description].filter(Boolean).join(' · ')}
                                className="mt-0.5 max-w-[280px] text-xs text-muted-foreground"
                              />
                            )}
                          </TableCell>
                          <TableCell>
                            <div className="flex flex-wrap items-center gap-1.5">
                              <StatusBadge
                                status={statusKey}
                                dot
                                label={t(`namespaces.status.${statusKey}`, { defaultValue: ns.status })}
                              />
                              {ns.is_system && (
                                <Badge variant="secondary" className="text-[10px]">
                                  {t('namespaces.systemBadge')}
                                </Badge>
                              )}
                            </div>
                          </TableCell>
                          <TableCell className="w-44">
                            {!q.configured || q.cpu_request_hard_milli <= 0 ? (
                              <span className="text-xs text-muted-foreground">{t('namespaces.unlimited')}</span>
                            ) : (
                              <div className="space-y-1 text-xs">
                                <div className="flex justify-between">
                                  <span>{formatCPUMilli(q.cpu_request_used_milli)}</span>
                                  <span className="text-muted-foreground">
                                    / {formatCPUMilli(q.cpu_request_hard_milli)}
                                  </span>
                                </div>
                                <Progress
                                  value={calcUsagePercent(q.cpu_request_used_milli, q.cpu_request_hard_milli)}
                                  variant={progressVariantForPercent(calcUsagePercent(q.cpu_request_used_milli, q.cpu_request_hard_milli))}
                                  className="h-1.5"
                                />
                              </div>
                            )}
                          </TableCell>
                          <TableCell className="w-44">
                            {!q.configured || q.memory_request_hard_bytes <= 0 ? (
                              <span className="text-xs text-muted-foreground">{t('namespaces.unlimited')}</span>
                            ) : (
                              <div className="space-y-1 text-xs">
                                <div className="flex justify-between">
                                  <span>{formatBytes(q.memory_request_used_bytes)}</span>
                                  <span className="text-muted-foreground">
                                    / {formatBytes(q.memory_request_hard_bytes)}
                                  </span>
                                </div>
                                <Progress
                                  value={calcUsagePercent(q.memory_request_used_bytes, q.memory_request_hard_bytes)}
                                  variant={progressVariantForPercent(calcUsagePercent(q.memory_request_used_bytes, q.memory_request_hard_bytes))}
                                  className="h-1.5"
                                />
                              </div>
                            )}
                          </TableCell>
                          <TableCell className="w-28 text-xs">
                            {q.configured && q.pods_hard > 0 ? (
                              <span>
                                {q.pods_used} / {q.pods_hard}
                              </span>
                            ) : (
                              <span className="text-muted-foreground">—</span>
                            )}
                          </TableCell>
                          <TableCell className="w-[320px] max-w-[340px]">
                            <K8sLabelsCell labels={ns.labels} maxVisible={2} />
                          </TableCell>
                          <TableCell className="w-44 whitespace-nowrap text-xs text-muted-foreground">
                            {formatDateTime(ns.created_at)}
                          </TableCell>
                          <TableCell className="w-16 pr-4 text-right">
                            <DropdownMenu>
                              <DropdownMenuTrigger asChild>
                                <Button
                                  variant="ghost"
                                  size="icon"
                                  className="h-8 w-8"
                                  aria-label={t('rbac.moreActions', { name: ns.name })}
                                >
                                  <MoreHorizontal className="h-4 w-4" />
                                </Button>
                              </DropdownMenuTrigger>
                              <DropdownMenuContent align="end" className="w-48">
                                <DropdownMenuItem onClick={() => setDetailTargetName(ns.name)}>
                                  <Eye className="mr-2 h-4 w-4" />
                                  {t('namespaces.actions.viewDetail')}
                                </DropdownMenuItem>
                                {canReadWorkloads && (
                                  <>
                                    <DropdownMenuItem
                                      onClick={() =>
                                        navigate(
                                          `${ROUTE_PATHS.WORKLOADS}?cluster=${selectedClusterId}&namespace=${encodeURIComponent(ns.name)}`,
                                        )
                                      }
                                    >
                                      <Layers className="mr-2 h-4 w-4" />
                                      {t('namespaces.actions.viewWorkloads')}
                                    </DropdownMenuItem>
                                    <DropdownMenuItem
                                      onClick={() =>
                                        navigate(
                                          `${ROUTE_PATHS.PODS}?cluster=${selectedClusterId}&namespace=${encodeURIComponent(ns.name)}`,
                                        )
                                      }
                                    >
                                      <Box className="mr-2 h-4 w-4" />
                                      {t('namespaces.actions.viewPods')}
                                    </DropdownMenuItem>
                                  </>
                                )}
                                {canReadResources && (
                                  <DropdownMenuItem
                                    onClick={() =>
                                      navigate(
                                        `${ROUTE_PATHS.RESOURCES}?cluster=${selectedClusterId}&namespace=${encodeURIComponent(ns.name)}`,
                                      )
                                    }
                                  >
                                    <Network className="mr-2 h-4 w-4" />
                                    {t('namespaces.actions.viewResources')}
                                  </DropdownMenuItem>
                                )}
                                {canWrite && (
                                  <>
                                    <DropdownMenuItem
                                      onClick={() => {
                                        setFormMode('edit');
                                        setEditTarget(ns);
                                        setFormOpen(true);
                                      }}
                                    >
                                      <Pencil className="mr-2 h-4 w-4" />
                                      {t('namespaces.actions.editMeta')}
                                    </DropdownMenuItem>
                                    <DropdownMenuItem onClick={() => setQuotaTargetName(ns.name)}>
                                      <SlidersHorizontal className="mr-2 h-4 w-4" />
                                      {t('namespaces.actions.configureQuota')}
                                    </DropdownMenuItem>
                                    <DropdownMenuSeparator />
                                    <DropdownMenuItem
                                      disabled={ns.is_system}
                                      title={ns.is_system ? t('namespaces.actions.protectedTooltip') : undefined}
                                      className="text-destructive focus:text-destructive"
                                      onClick={() => !ns.is_system && setDeleteTargetName(ns.name)}
                                    >
                                      <Trash2 className="mr-2 h-4 w-4" />
                                      {t('namespaces.actions.delete')}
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

      <NamespaceFormSheet
        open={formOpen}
        mode={formMode}
        target={editTarget}
        onOpenChange={setFormOpen}
        onCreate={async (createData) => {
          await namespacesApi.create(selectedClusterId, createData);
          toast.success(t('namespaces.toast.created'));
          await refetchNamespaces();
        }}
        onPatch={async (name, patchData) => {
          await namespacesApi.patch(selectedClusterId, name, patchData);
          toast.success(t('namespaces.toast.updated'));
          await refetchNamespaces();
        }}
      />

      <NamespaceQuotaSheet
        clusterId={selectedClusterId}
        namespaceName={quotaTargetName}
        open={Boolean(quotaTargetName)}
        onOpenChange={(open) => !open && setQuotaTargetName(null)}
        onSave={async (name, config) => {
          await namespacesApi.updateQuota(selectedClusterId, name, config);
          toast.success(t('namespaces.toast.quotaSaved'));
          await refetchNamespaces();
        }}
      />

      <NamespaceDetailSheet
        clusterId={selectedClusterId}
        namespaceName={detailTargetName}
        open={Boolean(detailTargetName)}
        onOpenChange={(open) => !open && setDetailTargetName(null)}
      />

      <NamespaceDeleteDialog
        namespaceName={deleteTargetName}
        open={Boolean(deleteTargetName)}
        onOpenChange={(open) => !open && setDeleteTargetName(null)}
        onConfirm={async (name) => {
          await namespacesApi.remove(selectedClusterId, name);
          toast.success(t('namespaces.toast.deleted'));
          await refetchNamespaces();
        }}
      />
    </div>
  );
}
