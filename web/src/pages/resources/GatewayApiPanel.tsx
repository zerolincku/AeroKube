import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { Eye, Globe, Layers3, Network, Search, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type GatewayAPICapabilities,
  type GatewayClassDetail,
  type GatewayClassItem,
  type GatewayDetail,
  type GatewayItem,
  type HTTPRouteDetail,
  type HTTPRouteItem,
} from '@/api/modules/k8sResources';
import { ROUTE_PATHS } from '@/config/paths';
import { formatDateTime } from '@/lib/format';
import { useFetchData } from '@/hooks/use-fetch-data';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { ErrorNotice } from '@/components/rbac/shared';
import { YamlEditorWithDiff } from '@/components/resource-actions/YamlEditorWithDiff';
import { Badge } from '@/components/ui/badge';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { StatusBadge } from '@/components/ui/status-badge';
import { EmptyState } from '@/components/ui/empty-state';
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

export type GatewayApiTab = 'httproutes' | 'gateways' | 'gatewayclasses';

interface InspectTarget {
  kind: GatewayApiTab;
  name: string;
  namespace?: string;
}

function GatewayResourceDetailSheet({
  open,
  clusterId,
  target,
  canWrite,
  onOpenChange,
  onUpdated,
}: {
  open: boolean;
  clusterId: string;
  target: InspectTarget | null;
  canWrite: boolean;
  onOpenChange: (open: boolean) => void;
  onUpdated?: () => void;
}) {
  const { t } = useTranslation();
  const [yamlText, setYamlText] = useState('');
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (!open || !clusterId || !target) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setLoading(true);
      const req: Promise<HTTPRouteDetail | GatewayDetail | GatewayClassDetail> =
        target.kind === 'httproutes'
          ? k8sResourcesApi.getHTTPRoute(clusterId, target.namespace ?? '', target.name)
          : target.kind === 'gateways'
          ? k8sResourcesApi.getGateway(clusterId, target.namespace ?? '', target.name)
          : k8sResourcesApi.getGatewayClass(clusterId, target.name);
      req
        .then((res) => {
          if (active) setYamlText(res.yaml || '');
        })
        .catch(() => {
          if (active) setYamlText('');
        })
        .finally(() => {
          if (active) setLoading(false);
        });
    });
    return () => {
      active = false;
    };
  }, [open, clusterId, target]);

  const handleSave = async (nextYAML: string) => {
    if (!target) return;
    const res: HTTPRouteDetail | GatewayDetail | GatewayClassDetail =
      target.kind === 'httproutes'
        ? await k8sResourcesApi.applyHTTPRouteYAML(clusterId, target.namespace ?? '', target.name, nextYAML)
        : target.kind === 'gateways'
        ? await k8sResourcesApi.applyGatewayYAML(clusterId, target.namespace ?? '', target.name, nextYAML)
        : await k8sResourcesApi.applyGatewayClassYAML(clusterId, target.name, nextYAML);
    setYamlText(res.yaml || nextYAML);
    onUpdated?.();
  };

  const titleKind =
    target?.kind === 'httproutes'
      ? 'HTTPRoute'
      : target?.kind === 'gateways'
      ? 'Gateway'
      : 'GatewayClass';

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="flex h-full w-full flex-col gap-0 p-0 sm:max-w-3xl">
        <SheetHeader className="shrink-0 border-b px-6 py-4 pr-12">
          <SheetTitle className="font-mono text-base">
            {titleKind} / {target?.name}
          </SheetTitle>
          <SheetDescription>
            {target?.namespace ? `${t('workloads.columns.namespace')}: ${target.namespace}` : t('k8sResources.gatewayApi.clusterScoped')}
          </SheetDescription>
        </SheetHeader>
        <div className="flex min-h-0 flex-1 flex-col p-6">
          {loading ? (
            <div className="flex h-48 items-center justify-center text-sm text-muted-foreground">
              {t('rbac.loading')}
            </div>
          ) : (
            <YamlEditorWithDiff
              yaml={yamlText}
              canEdit={canWrite}
              resourceLabel={target?.name}
              onSave={handleSave}
            />
          )}
        </div>
      </SheetContent>
    </Sheet>
  );
}

export function GatewayApiPanel({
  tab,
  clusterId,
  namespace,
  canWrite,
  capabilities,
  capabilitiesLoading,
  refreshNonce,
  onLoadingChange,
}: {
  tab: GatewayApiTab;
  clusterId: string;
  namespace: string;
  canWrite: boolean;
  capabilities: GatewayAPICapabilities | null;
  capabilitiesLoading: boolean;
  refreshNonce: number;
  onLoadingChange?: (loading: boolean) => void;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();

  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search, 250);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [inspectTarget, setInspectTarget] = useState<InspectTarget | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<InspectTarget | null>(null);
  const [deleting, setDeleting] = useState(false);

  const isClusterScoped = tab === 'gatewayclasses';
  const versionAvailable =
    tab === 'httproutes'
      ? Boolean(capabilities?.http_route_version)
      : tab === 'gateways'
      ? Boolean(capabilities?.gateway_version)
      : Boolean(capabilities?.gateway_class_version);

  const fetcher = useCallback(async () => {
    if (!clusterId || !versionAvailable) {
      return {
        httpRoutes: [] as HTTPRouteItem[],
        gateways: [] as GatewayItem[],
        gatewayClasses: [] as GatewayClassItem[],
        total: 0,
      };
    }
    const q = { page, page_size: pageSize, search: debouncedSearch || undefined };
    if (tab === 'httproutes') {
      const res = await k8sResourcesApi.listHTTPRoutes(clusterId, namespace, q);
      return {
        httpRoutes: res.items,
        gateways: [] as GatewayItem[],
        gatewayClasses: [] as GatewayClassItem[],
        total: res.total,
      };
    }
    if (tab === 'gateways') {
      const res = await k8sResourcesApi.listGateways(clusterId, namespace, q);
      return {
        httpRoutes: [] as HTTPRouteItem[],
        gateways: res.items,
        gatewayClasses: [] as GatewayClassItem[],
        total: res.total,
      };
    }
    const res = await k8sResourcesApi.listGatewayClasses(clusterId, q);
    return {
      httpRoutes: [] as HTTPRouteItem[],
      gateways: [] as GatewayItem[],
      gatewayClasses: res.items,
      total: res.total,
    };
  }, [clusterId, namespace, tab, versionAvailable, page, pageSize, debouncedSearch]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `${clusterId}:${isClusterScoped ? 'cluster' : namespace}:${tab}:${versionAvailable}:${page}:${pageSize}:${debouncedSearch}:${refreshNonce}`,
  });

  useEffect(() => {
    onLoadingChange?.(loading || capabilitiesLoading);
  }, [loading, capabilitiesLoading, onLoadingChange]);

  const httpRoutes = data?.httpRoutes ?? [];
  const gateways = data?.gateways ?? [];
  const gatewayClasses = data?.gatewayClasses ?? [];
  const total = data?.total ?? 0;
  const activeCount =
    tab === 'httproutes'
      ? httpRoutes.length
      : tab === 'gateways'
      ? gateways.length
      : gatewayClasses.length;

  const handleConfirmDelete = async () => {
    if (!deleteTarget) return;
    setDeleting(true);
    try {
      if (deleteTarget.kind === 'httproutes') {
        await k8sResourcesApi.deleteHTTPRoute(clusterId, deleteTarget.namespace ?? '', deleteTarget.name);
      } else if (deleteTarget.kind === 'gateways') {
        await k8sResourcesApi.deleteGateway(clusterId, deleteTarget.namespace ?? '', deleteTarget.name);
      } else {
        await k8sResourcesApi.deleteGatewayClass(clusterId, deleteTarget.name);
      }
      toast.success(t('k8sResources.toast.deleted', { name: deleteTarget.name }));
      setDeleteTarget(null);
      void refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setDeleting(false);
    }
  };

  if (!capabilitiesLoading && !versionAvailable) {
    return (
      <Card className="overflow-hidden">
        <CardContent className="py-12">
          <EmptyState
            icon={<Network className="h-6 w-6 text-muted-foreground" />}
            title={t('k8sResources.gatewayApi.notInstalledTitle')}
            description={t('k8sResources.gatewayApi.notInstalledDesc')}
          />
        </CardContent>
      </Card>
    );
  }

  return (
    <>
      <ErrorNotice error={error} retry={() => void refetch()} />

      <Card className="overflow-hidden">
        <div className="flex flex-wrap items-center justify-between gap-2.5 border-b bg-muted/20 p-4">
          <div className="relative w-full sm:w-80">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setPage(1);
              }}
              placeholder={t(`k8sResources.gatewayApi.searchPlaceholder.${tab}`)}
              className="pl-9"
            />
          </div>
          {capabilities && (
            <Badge variant="outline" className="font-mono text-[11px] font-normal text-muted-foreground">
              gateway.networking.k8s.io/
              {tab === 'httproutes'
                ? capabilities.http_route_version
                : tab === 'gateways'
                ? capabilities.gateway_version
                : capabilities.gateway_class_version}
            </Badge>
          )}
        </div>

        {!loading && activeCount === 0 ? (
          <CardContent className="py-12">
            <EmptyState
              icon={
                tab === 'httproutes' ? (
                  <Globe className="h-6 w-6 text-muted-foreground" />
                ) : tab === 'gateways' ? (
                  <Network className="h-6 w-6 text-muted-foreground" />
                ) : (
                  <Layers3 className="h-6 w-6 text-muted-foreground" />
                )
              }
              title={t('k8sResources.emptyTitle')}
              description={t('k8sResources.emptyDescription')}
            />
          </CardContent>
        ) : tab === 'httproutes' ? (
          <div className="overflow-x-auto">
            <Table className="min-w-[1120px] table-fixed">
              <TableHeader>
                <TableRow className="bg-muted/25">
                  <TableHead className="w-[16%]">{t('k8sResources.gatewayApi.columns.name')}</TableHead>
                  <TableHead className="w-[11%]">{t('workloads.columns.namespace')}</TableHead>
                  <TableHead className="w-[16%]">{t('k8sResources.gatewayApi.columns.parentGateways')}</TableHead>
                  <TableHead className="w-[16%]">{t('k8sResources.ingressColumns.hosts')}</TableHead>
                  <TableHead className="w-[21%]">{t('k8sResources.ingressColumns.rules')}</TableHead>
                  <TableHead className="w-[8%]">{t('workloads.columns.status')}</TableHead>
                  <TableHead className="w-[11%]">{t('workloads.columns.createdAt')}</TableHead>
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
                  httpRoutes.map((hr) => (
                    <TableRow key={`${hr.namespace}/${hr.name}`}>
                      <TableCell>
                        <TruncatedText
                          text={hr.name}
                          mono
                          onClick={() => setInspectTarget({ kind: 'httproutes', name: hr.name, namespace: hr.namespace })}
                          className="font-medium hover:text-primary hover:underline"
                        />
                      </TableCell>
                      <TableCell>
                        <TruncatedBadge variant="secondary" text={hr.namespace} className="font-mono text-[11px] font-normal" />
                      </TableCell>
                      <TableCell>
                        <div className="flex min-w-0 flex-wrap gap-1">
                          {hr.parent_refs.length > 0 ? (
                            hr.parent_refs.slice(0, 2).map((p, idx) => (
                              <TruncatedBadge
                                key={`${p.namespace}/${p.name}-${idx}`}
                                variant="outline"
                                text={p.section_name ? `${p.name}:${p.section_name}` : p.name}
                                className="font-mono text-[10px] font-normal"
                              />
                            ))
                          ) : (
                            <span className="text-xs text-muted-foreground">—</span>
                          )}
                        </div>
                      </TableCell>
                      <TableCell>
                        <div className="flex min-w-0 flex-wrap gap-1">
                          {hr.hostnames.length > 0 ? (
                            hr.hostnames.slice(0, 2).map((h) => (
                              <TruncatedBadge key={h} text={h} className="font-mono text-[10px] font-normal" />
                            ))
                          ) : (
                            <span className="text-xs text-muted-foreground">*</span>
                          )}
                        </div>
                      </TableCell>
                      <TableCell>
                        <div className="flex min-w-0 flex-wrap gap-1">
                          {hr.rules.slice(0, 2).map((rule, rIdx) => {
                            const matchText = rule.matches[0] || '/';
                            const backend = rule.backends[0];
                            const targetLabel = backend
                              ? `${backend.name}${backend.port ? `:${backend.port}` : ''}`
                              : '—';
                            return backend && backend.kind === 'Service' ? (
                              <button
                                key={`${rIdx}-${targetLabel}`}
                                type="button"
                                onClick={() =>
                                  navigate(
                                    `${ROUTE_PATHS.SERVICES}?cluster=${encodeURIComponent(clusterId)}&ns=${encodeURIComponent(backend.namespace || hr.namespace)}&search=${encodeURIComponent(backend.name)}`,
                                  )
                                }
                                className="max-w-full truncate rounded border bg-muted/40 px-1.5 py-0.5 font-mono text-[10px] text-primary hover:bg-muted"
                                title={`${matchText} → ${targetLabel}`}
                              >
                                {matchText} → {targetLabel}
                              </button>
                            ) : (
                              <TruncatedBadge
                                key={`${rIdx}-${targetLabel}`}
                                variant="outline"
                                text={`${matchText} → ${targetLabel}`}
                                className="font-mono text-[10px] font-normal"
                              />
                            );
                          })}
                          {hr.rules.length > 2 && (
                            <HoverCard openDelay={80} closeDelay={120}>
                              <HoverCardTrigger asChild>
                                <button
                                  type="button"
                                  className="inline-flex h-5 cursor-pointer items-center rounded-full border border-border/80 bg-secondary px-2 text-[10px] font-medium text-secondary-foreground transition-colors hover:border-primary/40 hover:bg-primary/10 hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                                >
                                  +{hr.rules.length - 2}
                                </button>
                              </HoverCardTrigger>
                              <HoverCardContent
                                align="start"
                                className="w-96 space-y-2 p-3 shadow-[var(--ui-shadow-overlay)]"
                              >
                                <div className="flex items-center justify-between border-b pb-1.5">
                                  <span className="text-xs font-semibold text-foreground">
                                    {t('k8sResources.ingressColumns.rules')} ({hr.rules.length})
                                  </span>
                                </div>
                                <div className="flex max-h-64 flex-col gap-1.5 overflow-y-auto pr-0.5">
                                  {hr.rules.map((rule, rIdx) => {
                                    const matchText = rule.matches.join(', ') || '/';
                                    const backend = rule.backends[0];
                                    const targetLabel =
                                      rule.backends.length > 0
                                        ? rule.backends
                                            .map((b) => `${b.name}${b.port ? `:${b.port}` : ''}`)
                                            .join(', ')
                                        : '—';
                                    return backend && backend.kind === 'Service' ? (
                                      <button
                                        key={`${rIdx}-${targetLabel}`}
                                        type="button"
                                        onClick={() =>
                                          navigate(
                                            `${ROUTE_PATHS.SERVICES}?cluster=${encodeURIComponent(clusterId)}&ns=${encodeURIComponent(backend.namespace || hr.namespace)}&search=${encodeURIComponent(backend.name)}`,
                                          )
                                        }
                                        className="w-full cursor-pointer break-all rounded border bg-muted/40 px-2 py-1 text-left font-mono text-[11px] text-primary hover:bg-muted"
                                      >
                                        {matchText} → {targetLabel}
                                      </button>
                                    ) : (
                                      <div
                                        key={`${rIdx}-${targetLabel}`}
                                        className="w-full break-all rounded border bg-muted/30 px-2 py-1 font-mono text-[11px] text-foreground"
                                      >
                                        {matchText} → {targetLabel}
                                      </div>
                                    );
                                  })}
                                </div>
                              </HoverCardContent>
                            </HoverCard>
                          )}
                        </div>
                      </TableCell>
                      <TableCell>
                        <StatusBadge
                          status={hr.accepted && hr.resolved_refs ? 'ready' : 'pending'}
                          dot
                          label={
                            hr.accepted && hr.resolved_refs
                              ? t('k8sResources.gatewayApi.status.accepted')
                              : t('k8sResources.gatewayApi.status.pending')
                          }
                        />
                      </TableCell>
                      <TableCell className="text-xs text-muted-foreground">
                        {formatDateTime(hr.created_at)}
                      </TableCell>
                      <TableCell className="pr-4 text-right">
                        <div className="flex items-center justify-end gap-1">
                          <Button
                            size="icon"
                            variant="ghost"
                            className="h-7 w-7"
                            title="YAML"
                            onClick={() => setInspectTarget({ kind: 'httproutes', name: hr.name, namespace: hr.namespace })}
                          >
                            <Eye className="h-3.5 w-3.5" />
                          </Button>
                          {canWrite && (
                            <Button
                              size="icon"
                              variant="ghost"
                              className="h-7 w-7 text-destructive hover:text-destructive"
                              title={t('k8sResources.actions.delete', { name: hr.name })}
                              onClick={() => setDeleteTarget({ kind: 'httproutes', name: hr.name, namespace: hr.namespace })}
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </Button>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        ) : tab === 'gateways' ? (
          <div className="overflow-x-auto">
            <Table className="min-w-[1120px] table-fixed">
              <TableHeader>
                <TableRow className="bg-muted/25">
                  <TableHead className="w-[15%]">{t('k8sResources.gatewayApi.columns.name')}</TableHead>
                  <TableHead className="w-[11%]">{t('workloads.columns.namespace')}</TableHead>
                  <TableHead className="w-[12%]">{t('k8sResources.gatewayApi.columns.gatewayClass')}</TableHead>
                  <TableHead className="w-[20%]">{t('k8sResources.gatewayApi.columns.listeners')}</TableHead>
                  <TableHead className="w-[14%]">{t('k8sResources.gatewayApi.columns.addresses')}</TableHead>
                  <TableHead className="w-[7%]">{t('k8sResources.gatewayApi.columns.routes')}</TableHead>
                  <TableHead className="w-[9%]">{t('workloads.columns.status')}</TableHead>
                  <TableHead className="w-[11%]">{t('workloads.columns.createdAt')}</TableHead>
                  <TableHead className="w-[6%] pr-4 text-right">{t('workloads.columns.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {loading ? (
                  <TableRow>
                    <TableCell colSpan={9} className="h-24 text-center text-muted-foreground">
                      {t('rbac.loading')}
                    </TableCell>
                  </TableRow>
                ) : (
                  gateways.map((gw) => (
                    <TableRow key={`${gw.namespace}/${gw.name}`}>
                      <TableCell>
                        <TruncatedText
                          text={gw.name}
                          mono
                          onClick={() => setInspectTarget({ kind: 'gateways', name: gw.name, namespace: gw.namespace })}
                          className="font-medium hover:text-primary hover:underline"
                        />
                      </TableCell>
                      <TableCell>
                        <TruncatedBadge variant="secondary" text={gw.namespace} className="font-mono text-[11px] font-normal" />
                      </TableCell>
                      <TableCell className="truncate font-mono text-xs text-muted-foreground">
                        {gw.gateway_class_name || '—'}
                      </TableCell>
                      <TableCell>
                        <div className="flex min-w-0 flex-wrap gap-1">
                          {gw.listeners.slice(0, 2).map((l, idx) => (
                            <TruncatedBadge
                              key={`${l.name}-${idx}`}
                              variant="outline"
                              text={`${l.protocol}:${l.port}${l.hostname ? ` (${l.hostname})` : ''}`}
                              className="font-mono text-[10px] font-normal"
                            />
                          ))}
                          {gw.listeners.length > 2 && (
                            <HoverCard openDelay={80} closeDelay={120}>
                              <HoverCardTrigger asChild>
                                <button
                                  type="button"
                                  className="inline-flex h-5 cursor-pointer items-center rounded-full border border-border/80 bg-secondary px-2 text-[10px] font-medium text-secondary-foreground transition-colors hover:border-primary/40 hover:bg-primary/10 hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                                >
                                  +{gw.listeners.length - 2}
                                </button>
                              </HoverCardTrigger>
                              <HoverCardContent
                                align="start"
                                className="w-80 space-y-2 p-3 shadow-[var(--ui-shadow-overlay)]"
                              >
                                <div className="flex items-center justify-between border-b pb-1.5">
                                  <span className="text-xs font-semibold text-foreground">
                                    {t('k8sResources.gatewayApi.columns.listeners')} ({gw.listeners.length})
                                  </span>
                                </div>
                                <div className="flex max-h-56 flex-wrap gap-1.5 overflow-y-auto pr-0.5">
                                  {gw.listeners.map((l, idx) => (
                                    <Badge
                                      key={`${l.name}-${idx}`}
                                      variant="secondary"
                                      className="max-w-full break-all font-mono text-[11px] font-normal whitespace-normal"
                                    >
                                      {l.protocol}:{l.port}
                                      {l.hostname ? ` (${l.hostname})` : ''}
                                    </Badge>
                                  ))}
                                </div>
                              </HoverCardContent>
                            </HoverCard>
                          )}
                        </div>
                      </TableCell>
                      <TableCell>
                        <div className="flex min-w-0 flex-wrap gap-1">
                          {gw.addresses.length > 0 ? (
                            gw.addresses.slice(0, 2).map((addr) => (
                              <TruncatedBadge key={addr} text={addr} className="font-mono text-[10px] font-normal" />
                            ))
                          ) : (
                            <span className="text-xs text-muted-foreground">—</span>
                          )}
                        </div>
                      </TableCell>
                      <TableCell className="font-mono text-xs">{gw.attached_routes}</TableCell>
                      <TableCell>
                        <StatusBadge
                          status={gw.programmed ? 'ready' : gw.accepted ? 'updating' : 'pending'}
                          dot
                          label={
                            gw.programmed
                              ? t('k8sResources.gatewayApi.status.programmed')
                              : gw.accepted
                              ? t('k8sResources.gatewayApi.status.accepted')
                              : t('k8sResources.gatewayApi.status.pending')
                          }
                        />
                      </TableCell>
                      <TableCell className="text-xs text-muted-foreground">
                        {formatDateTime(gw.created_at)}
                      </TableCell>
                      <TableCell className="pr-4 text-right">
                        <div className="flex items-center justify-end gap-1">
                          <Button
                            size="icon"
                            variant="ghost"
                            className="h-7 w-7"
                            title="YAML"
                            onClick={() => setInspectTarget({ kind: 'gateways', name: gw.name, namespace: gw.namespace })}
                          >
                            <Eye className="h-3.5 w-3.5" />
                          </Button>
                          {canWrite && (
                            <Button
                              size="icon"
                              variant="ghost"
                              className="h-7 w-7 text-destructive hover:text-destructive"
                              title={t('k8sResources.actions.delete', { name: gw.name })}
                              onClick={() => setDeleteTarget({ kind: 'gateways', name: gw.name, namespace: gw.namespace })}
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </Button>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <Table className="min-w-[960px] table-fixed">
              <TableHeader>
                <TableRow className="bg-muted/25">
                  <TableHead className="w-[18%]">{t('k8sResources.gatewayApi.columns.name')}</TableHead>
                  <TableHead className="w-[34%]">{t('k8sResources.gatewayApi.columns.controller')}</TableHead>
                  <TableHead className="w-[22%]">{t('k8sResources.gatewayApi.columns.description')}</TableHead>
                  <TableHead className="w-[10%]">{t('workloads.columns.status')}</TableHead>
                  <TableHead className="w-[11%]">{t('workloads.columns.createdAt')}</TableHead>
                  <TableHead className="w-[5%] pr-4 text-right">{t('workloads.columns.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {loading ? (
                  <TableRow>
                    <TableCell colSpan={6} className="h-24 text-center text-muted-foreground">
                      {t('rbac.loading')}
                    </TableCell>
                  </TableRow>
                ) : (
                  gatewayClasses.map((gc) => (
                    <TableRow key={gc.name}>
                      <TableCell>
                        <TruncatedText
                          text={gc.name}
                          mono
                          onClick={() => setInspectTarget({ kind: 'gatewayclasses', name: gc.name })}
                          className="font-medium hover:text-primary hover:underline"
                        />
                      </TableCell>
                      <TableCell className="truncate font-mono text-xs text-muted-foreground" title={gc.controller_name}>
                        {gc.controller_name || '—'}
                      </TableCell>
                      <TableCell className="truncate text-xs text-muted-foreground" title={gc.description}>
                        {gc.description || '—'}
                      </TableCell>
                      <TableCell>
                        <StatusBadge
                          status={gc.accepted ? 'ready' : 'pending'}
                          dot
                          label={
                            gc.accepted
                              ? t('k8sResources.gatewayApi.status.accepted')
                              : t('k8sResources.gatewayApi.status.pending')
                          }
                        />
                      </TableCell>
                      <TableCell className="text-xs text-muted-foreground">
                        {formatDateTime(gc.created_at)}
                      </TableCell>
                      <TableCell className="pr-4 text-right">
                        <div className="flex items-center justify-end gap-1">
                          <Button
                            size="icon"
                            variant="ghost"
                            className="h-7 w-7"
                            title="YAML"
                            onClick={() => setInspectTarget({ kind: 'gatewayclasses', name: gc.name })}
                          >
                            <Eye className="h-3.5 w-3.5" />
                          </Button>
                          {canWrite && (
                            <Button
                              size="icon"
                              variant="ghost"
                              className="h-7 w-7 text-destructive hover:text-destructive"
                              title={t('k8sResources.actions.delete', { name: gc.name })}
                              onClick={() => setDeleteTarget({ kind: 'gatewayclasses', name: gc.name })}
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </Button>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        )}

        <ServerPaginationBar
          page={page}
          pageSize={pageSize}
          total={total}
          onPageChange={setPage}
          onPageSizeChange={(next) => {
            setPageSize(next);
            setPage(1);
          }}
        />
      </Card>

      <GatewayResourceDetailSheet
        open={Boolean(inspectTarget)}
        clusterId={clusterId}
        target={inspectTarget}
        canWrite={canWrite}
        onOpenChange={(open) => {
          if (!open) setInspectTarget(null);
        }}
        onUpdated={() => void refetch()}
      />

      <Dialog open={Boolean(deleteTarget)} onOpenChange={(open) => { if (!open && !deleting) setDeleteTarget(null); }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('k8sResources.deleteDialog.title')}</DialogTitle>
            <DialogDescription>
              {t('k8sResources.deleteDialog.description', { name: deleteTarget?.name ?? '' })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDeleteTarget(null)} disabled={deleting}>
              {t('common.actions.cancel')}
            </Button>
            <Button variant="destructive" onClick={() => void handleConfirmDelete()} disabled={deleting}>
              {t('k8sResources.deleteDialog.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
