import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import {
  Eye,
  FileCode2,
  Globe,
  HardDriveDownload,
  Layers3,
  Lock,
  RefreshCw,
  Search,
  Sparkles,
  Trash2,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type GatewayAPICapabilities,
  type IngressDetail,
  type IngressItem,
  type PVCDetail,
  type PVCItem,
  type StorageClassDetail,
  type StorageClassItem,
} from '@/api/modules/k8sResources';
import { GatewayApiPanel, type GatewayApiTab } from './GatewayApiPanel';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { ROUTE_PATHS } from '@/config/paths';
import { formatDateTime } from '@/lib/format';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { ResourceCreateWizardDialog } from '@/components/resource-actions/ResourceCreateWizardDialog';
import { YamlEditorWithDiff } from '@/components/resource-actions/YamlEditorWithDiff';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import {
  ClusterNamespaceSelector,
  NoActiveClusterCard,
} from '@/components/clusters/ClusterNamespaceSelector';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useFetchData } from '@/hooks/use-fetch-data';
import { Badge } from '@/components/ui/badge';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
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

type ExtendedKind = 'ingresses' | 'pvcs' | 'storageclasses';

interface InspectTarget {
  kind: ExtendedKind;
  name: string;
  namespace?: string;
}

function ExtendedResourceDetailSheet({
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
      const req: Promise<IngressDetail | PVCDetail | StorageClassDetail> =
        target.kind === 'ingresses'
          ? k8sResourcesApi.getIngress(clusterId, target.namespace ?? '', target.name)
          : target.kind === 'pvcs'
          ? k8sResourcesApi.getPVC(clusterId, target.namespace ?? '', target.name)
          : k8sResourcesApi.getStorageClass(clusterId, target.name);
      req
        .then((res) => {
          if (active) {
            setYamlText(res.yaml);
          }
        })
        .catch(() => {
          if (active) {
            setYamlText('');
          }
        })
        .finally(() => {
          if (active) setLoading(false);
        });
    });
    return () => {
      active = false;
    };
  }, [open, clusterId, target]);

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-3xl">
        <SheetHeader>
          <SheetTitle className="font-mono">
            {target ? `${target.name}` : ''}
          </SheetTitle>
          <SheetDescription className="sr-only">YAML</SheetDescription>
        </SheetHeader>
        {loading ? (
          <div className="py-12 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
        ) : (
          <div className="mt-4">
            <YamlEditorWithDiff
              key={`${target?.kind ?? ''}:${target?.namespace ?? ''}:${target?.name ?? ''}:${yamlText.length}`}
              yaml={yamlText}
              canEdit={canWrite}
              resourceLabel={target ? `${target.kind}/${target.name}` : undefined}
              minHeight={520}
              onSave={async (nextYaml) => {
                if (!target) return;
                try {
                  let updated: IngressDetail | PVCDetail | StorageClassDetail;
                  if (target.kind === 'ingresses') {
                    updated = await k8sResourcesApi.applyIngressYAML(
                      clusterId,
                      target.namespace ?? '',
                      target.name,
                      nextYaml,
                    );
                  } else if (target.kind === 'pvcs') {
                    updated = await k8sResourcesApi.applyPVCYAML(
                      clusterId,
                      target.namespace ?? '',
                      target.name,
                      nextYaml,
                    );
                  } else {
                    updated = await k8sResourcesApi.applyStorageClassYAML(
                      clusterId,
                      target.name,
                      nextYaml,
                    );
                  }
                  setYamlText(updated.yaml);
                  toast.success(t('workloads.detail.yamlApplied', { name: target.name }));
                  onUpdated?.();
                } catch (err) {
                  toast.error(err instanceof Error ? err.message : t('common.error'));
                  throw err;
                }
              }}
            />
          </div>
        )}
      </SheetContent>
    </Sheet>
  );
}

function StorageIngressView({ resourceType }: { resourceType: ExtendedKind }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const identity = useStore((s) => s.identity);
  const canWrite = can(identity, 'resources.write');
  const {
    clusters,
    clustersLoaded,
    namespaces,
    namespacesLoading,
    selectedClusterId,
    selectedNamespace,
    setClusterId,
    setNamespace,
  } = useClusterNamespaceContext();

  const [search, setSearch] = useState('');
  const [statusFilter, setStatusFilter] = useState('all');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [inspectTarget, setInspectTarget] = useState<InspectTarget | null>(null);
  const [applyOpen, setApplyOpen] = useState(false);
  const [wizardOpen, setWizardOpen] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<InspectTarget | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [routingTab, setRoutingTab] = useState<'ingresses' | GatewayApiTab>('ingresses');
  const [gatewayCaps, setGatewayCaps] = useState<GatewayAPICapabilities | null>(null);
  const [gatewayCapsLoading, setGatewayCapsLoading] = useState(false);
  const [gatewayRefreshNonce, setGatewayRefreshNonce] = useState(0);
  const [gatewayLoading, setGatewayLoading] = useState(false);

  const isGatewayTab = resourceType === 'ingresses' && routingTab !== 'ingresses';
  const isClusterScoped =
    resourceType === 'storageclasses' || (resourceType === 'ingresses' && routingTab === 'gatewayclasses');

  useEffect(() => {
    if (resourceType !== 'ingresses' || !selectedClusterId) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setGatewayCapsLoading(true);
      k8sResourcesApi
        .getGatewayAPIStatus(selectedClusterId)
        .then((res) => {
          if (active) setGatewayCaps(res);
        })
        .catch(() => {
          if (active) setGatewayCaps({ installed: false, gateway_class_version: '', gateway_version: '', http_route_version: '' });
        })
        .finally(() => {
          if (active) setGatewayCapsLoading(false);
        });
    });
    return () => {
      active = false;
    };
  }, [resourceType, selectedClusterId, gatewayRefreshNonce]);

  const fetcher = useCallback(async () => {
    if (isGatewayTab || !selectedClusterId || (!isClusterScoped && !selectedNamespace)) {
      return {
        ingresses: [] as IngressItem[],
        pvcs: [] as PVCItem[],
        storageClasses: [] as StorageClassItem[],
        total: 0,
      };
    }
    const q = { page, page_size: pageSize, search: search.trim() || undefined };
    if (resourceType === 'ingresses') {
      const res = await k8sResourcesApi.listIngresses(selectedClusterId, selectedNamespace, q);
      return { ingresses: res.items, pvcs: [] as PVCItem[], storageClasses: [] as StorageClassItem[], total: res.total };
    }
    if (resourceType === 'pvcs') {
      const res = await k8sResourcesApi.listPVCs(selectedClusterId, selectedNamespace, {
        ...q,
        status: statusFilter === 'all' ? undefined : statusFilter,
      });
      return { ingresses: [] as IngressItem[], pvcs: res.items, storageClasses: [] as StorageClassItem[], total: res.total };
    }
    const res = await k8sResourcesApi.listStorageClasses(selectedClusterId, q);
    return { ingresses: [] as IngressItem[], pvcs: [] as PVCItem[], storageClasses: res.items, total: res.total };
  }, [isGatewayTab, selectedClusterId, selectedNamespace, isClusterScoped, resourceType, page, pageSize, search, statusFilter]);

  const { data, loading, error, refetch, mutate } = useFetchData(fetcher, {
    requestKey: `${selectedClusterId}:${isClusterScoped ? 'cluster' : selectedNamespace}:${resourceType}:${isGatewayTab ? 'gw' : 'std'}:${page}:${pageSize}:${search}:${statusFilter}`,
  });

  const handleRefresh = useCallback(() => {
    if (isGatewayTab) {
      setGatewayRefreshNonce((n) => n + 1);
    } else {
      void refetch();
      if (resourceType === 'ingresses') {
        setGatewayRefreshNonce((n) => n + 1);
      }
    }
  }, [isGatewayTab, refetch, resourceType]);

  const ingresses = data?.ingresses ?? [];
  const pvcs = data?.pvcs ?? [];
  const storageClasses = data?.storageClasses ?? [];
  const total = data?.total ?? 0;
  const activeCount =
    resourceType === 'ingresses'
      ? ingresses.length
      : resourceType === 'pvcs'
      ? pvcs.length
      : storageClasses.length;

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t(`k8sResources.pages.${resourceType}.title`)}
        description={t(`k8sResources.pages.${resourceType}.subtitle`)}
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            {isClusterScoped ? (
              <>
                <div className="w-52">
                  <Select value={selectedClusterId} onValueChange={(id) => { setClusterId(id); setPage(1); }}>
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
                <Button variant="outline" size="sm" onClick={handleRefresh} disabled={isGatewayTab ? gatewayLoading : loading}>
                  <RefreshCw className={`mr-1.5 h-4 w-4 ${(isGatewayTab ? gatewayLoading : loading) ? 'animate-spin' : ''}`} />
                  {t('common.refresh')}
                </Button>
              </>
            ) : (
              <ClusterNamespaceSelector
                clusters={clusters}
                namespaces={namespaces}
                selectedClusterId={selectedClusterId}
                selectedNamespace={selectedNamespace}
                namespacesLoading={namespacesLoading}
                onClusterChange={(id) => {
                  setClusterId(id);
                  setPage(1);
                }}
                onNamespaceChange={(ns) => {
                  setNamespace(ns);
                  setPage(1);
                }}
                onRefresh={handleRefresh}
                refreshing={isGatewayTab ? gatewayLoading : loading}
              />
            )}
            {canWrite && selectedClusterId && (
              <>
                <Button
                  size="sm"
                  variant={resourceType === 'ingresses' ? 'outline' : 'default'}
                  onClick={() => setApplyOpen(true)}
                >
                  <FileCode2 className="mr-1.5 h-4 w-4" />
                  {t('k8sResources.applyYaml.button')}
                </Button>
                {resourceType === 'ingresses' && (
                  <Button size="sm" onClick={() => setWizardOpen(true)}>
                    <Sparkles className="mr-1.5 h-4 w-4" />
                    {t('k8sResources.wizard.button')}
                  </Button>
                )}
              </>
            )}
          </div>
        )}
      </PageHeader>

      {resourceType === 'ingresses' && clusters.length > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="inline-flex items-center rounded-lg border bg-muted/40 p-1">
            {(
              [
                { id: 'ingresses', label: 'Ingress' },
                { id: 'httproutes', label: 'HTTPRoute' },
                { id: 'gateways', label: 'Gateway' },
                { id: 'gatewayclasses', label: 'GatewayClass' },
              ] as const
            ).map((tabItem) => {
              const active = routingTab === tabItem.id;
              return (
                <button
                  key={tabItem.id}
                  type="button"
                  onClick={() => setRoutingTab(tabItem.id)}
                  className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium transition-colors ${
                    active
                      ? 'bg-background text-foreground shadow-xs'
                      : 'text-muted-foreground hover:text-foreground'
                  }`}
                >
                  <span>{tabItem.label}</span>
                  {tabItem.id === 'httproutes' && gatewayCaps?.http_route_version && (
                    <span className="rounded bg-primary/10 px-1 py-0.2 font-mono text-[10px] text-primary">
                      {gatewayCaps.http_route_version}
                    </span>
                  )}
                </button>
              );
            })}
          </div>
          {gatewayCaps?.installed && (
            <span className="text-xs text-muted-foreground">
              {t('k8sResources.gatewayApi.detectedBadge')}
            </span>
          )}
        </div>
      )}

      {!isGatewayTab && <ErrorNotice error={error} retry={() => void refetch()} />}

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : isGatewayTab ? (
        <GatewayApiPanel
          tab={routingTab as GatewayApiTab}
          clusterId={selectedClusterId}
          namespace={selectedNamespace}
          canWrite={canWrite}
          capabilities={gatewayCaps}
          capabilitiesLoading={gatewayCapsLoading}
          refreshNonce={gatewayRefreshNonce}
          onLoadingChange={setGatewayLoading}
        />
      ) : (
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
                placeholder={t(`k8sResources.pages.${resourceType}.searchPlaceholder`)}
                className="pl-9"
              />
            </div>
            {resourceType === 'pvcs' && (
              <div className="w-40">
                <Select value={statusFilter} onValueChange={(val) => { setStatusFilter(val); setPage(1); }}>
                  <SelectTrigger aria-label={t('workloads.columns.status')}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="all">{t('workloads.allStatuses')}</SelectItem>
                    <SelectItem value="Bound">{t('k8sResources.pvcStatus.bound')}</SelectItem>
                    <SelectItem value="Pending">{t('k8sResources.pvcStatus.pending')}</SelectItem>
                    <SelectItem value="Lost">{t('k8sResources.pvcStatus.lost')}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            )}
          </div>

          {!loading && activeCount === 0 ? (
            <CardContent className="py-12">
              <EmptyState
                icon={
                  resourceType === 'ingresses' ? (
                    <Globe className="h-6 w-6 text-muted-foreground" />
                  ) : resourceType === 'pvcs' ? (
                    <HardDriveDownload className="h-6 w-6 text-muted-foreground" />
                  ) : (
                    <Layers3 className="h-6 w-6 text-muted-foreground" />
                  )
                }
                title={t('k8sResources.emptyTitle')}
                description={t('k8sResources.emptyDescription')}
              />
            </CardContent>
          ) : resourceType === 'ingresses' ? (
            <div className="overflow-x-auto">
              <Table className="min-w-[1120px] table-fixed">
                <TableHeader>
                  <TableRow className="bg-muted/25">
                    <TableHead className="w-[17%]">{t('k8sResources.ingressColumns.name')}</TableHead>
                    <TableHead className="w-[12%]">{t('workloads.columns.namespace')}</TableHead>
                    <TableHead className="w-[11%]">{t('k8sResources.ingressColumns.class')}</TableHead>
                    <TableHead className="w-[19%]">{t('k8sResources.ingressColumns.hosts')}</TableHead>
                    <TableHead className="w-[22%]">{t('k8sResources.ingressColumns.rules')}</TableHead>
                    <TableHead className="w-[13%]">{t('workloads.columns.createdAt')}</TableHead>
                    <TableHead className="w-[6%] pr-4 text-right">{t('workloads.columns.actions')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {loading ? (
                    <TableRow>
                      <TableCell colSpan={7} className="h-24 text-center text-muted-foreground">
                        {t('rbac.loading')}
                      </TableCell>
                    </TableRow>
                  ) : (
                    ingresses.map((ing) => (
                      <TableRow key={`${ing.namespace}/${ing.name}`}>
                        <TableCell>
                          <div className="flex items-center gap-1.5">
                            <TruncatedText
                              text={ing.name}
                              mono
                              onClick={() => setInspectTarget({ kind: 'ingresses', name: ing.name, namespace: ing.namespace })}
                              className="font-medium hover:text-primary hover:underline"
                            />
                            {ing.tls && (
                              <Badge variant="secondary" className="shrink-0 gap-0.5 px-1.5 text-[10px]">
                                <Lock className="h-2.5 w-2.5" />
                                TLS
                              </Badge>
                            )}
                          </div>
                        </TableCell>
                        <TableCell>
                          <TruncatedBadge variant="secondary" text={ing.namespace} className="font-mono text-[11px] font-normal" />
                        </TableCell>
                        <TableCell className="truncate font-mono text-xs text-muted-foreground">
                          {ing.ingress_class || '—'}
                        </TableCell>
                        <TableCell>
                          <div className="flex min-w-0 flex-wrap gap-1">
                            {ing.hosts.length > 0 ? (
                              ing.hosts.slice(0, 2).map((h) => (
                                <TruncatedBadge key={h} text={h} className="font-mono text-[10px] font-normal" />
                              ))
                            ) : (
                              <span className="text-xs text-muted-foreground">*</span>
                            )}
                          </div>
                        </TableCell>
                        <TableCell>
                          <div className="flex min-w-0 flex-wrap gap-1">
                            {ing.rules.slice(0, 2).map((r, idx) => (
                              <button
                                key={`${r.service_name}-${idx}`}
                                type="button"
                                className="max-w-full truncate rounded border bg-muted/40 px-1.5 py-0.5 font-mono text-[10px] hover:border-primary hover:text-primary"
                                onClick={() =>
                                  navigate(
                                    `${ROUTE_PATHS.SERVICES}?cluster=${selectedClusterId}&namespace=${encodeURIComponent(ing.namespace)}`,
                                  )
                                }
                              >
                                {r.path || '/'} → {r.service_name}:{r.service_port}
                              </button>
                            ))}
                            {ing.rules.length > 2 && (
                              <HoverCard openDelay={80} closeDelay={120}>
                                <HoverCardTrigger asChild>
                                  <button
                                    type="button"
                                    className="inline-flex h-5 cursor-pointer items-center rounded-full border border-border/80 bg-secondary px-2 text-[10px] font-medium text-secondary-foreground transition-colors hover:border-primary/40 hover:bg-primary/10 hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                                  >
                                    +{ing.rules.length - 2}
                                  </button>
                                </HoverCardTrigger>
                                <HoverCardContent
                                  align="start"
                                  className="w-96 space-y-2 p-3 shadow-[var(--ui-shadow-overlay)]"
                                >
                                  <div className="flex items-center justify-between border-b pb-1.5">
                                    <span className="text-xs font-semibold text-foreground">
                                      {t('k8sResources.ingressColumns.rules')} ({ing.rules.length})
                                    </span>
                                  </div>
                                  <div className="flex max-h-60 flex-col gap-1.5 overflow-y-auto pr-0.5">
                                    {ing.rules.map((r, idx) => (
                                      <button
                                        key={`${r.service_name}-${idx}`}
                                        type="button"
                                        className="w-full cursor-pointer break-all rounded border bg-muted/40 px-2 py-1 text-left font-mono text-[11px] hover:border-primary hover:text-primary"
                                        onClick={() =>
                                          navigate(
                                            `${ROUTE_PATHS.SERVICES}?cluster=${selectedClusterId}&namespace=${encodeURIComponent(ing.namespace)}`,
                                          )
                                        }
                                      >
                                        {r.path || '/'} → {r.service_name}:{r.service_port}
                                      </button>
                                    ))}
                                  </div>
                                </HoverCardContent>
                              </HoverCard>
                            )}
                          </div>
                        </TableCell>
                        <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                          {formatDateTime(ing.created_at)}
                        </TableCell>
                        <TableCell className="pr-4 text-right">
                          <div className="inline-flex items-center justify-end gap-1">
                            <Button
                              variant="ghost"
                              size="icon"
                              className="h-8 w-8"
                              aria-label={ing.name}
                              onClick={() => setInspectTarget({ kind: 'ingresses', name: ing.name, namespace: ing.namespace })}
                            >
                              <Eye className="h-4 w-4" />
                            </Button>
                            {canWrite && (
                              <Button
                                variant="ghost"
                                size="icon"
                                className="h-8 w-8 text-destructive hover:text-destructive"
                                aria-label={t('k8sResources.actions.delete', { name: ing.name })}
                                onClick={() => setDeleteTarget({ kind: 'ingresses', name: ing.name, namespace: ing.namespace })}
                              >
                                <Trash2 className="h-4 w-4" />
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
          ) : resourceType === 'pvcs' ? (
            <div className="overflow-x-auto">
              <Table className="min-w-[1140px] table-fixed">
                <TableHeader>
                  <TableRow className="bg-muted/25">
                    <TableHead className="w-[17%]">{t('workloads.columns.name')}</TableHead>
                    <TableHead className="w-[12%]">{t('workloads.columns.namespace')}</TableHead>
                    <TableHead className="w-[10%]">{t('workloads.columns.status')}</TableHead>
                    <TableHead className="w-[9%]">{t('k8sResources.pvcColumns.capacity')}</TableHead>
                    <TableHead className="w-[10%]">{t('k8sResources.pvcColumns.accessModes')}</TableHead>
                    <TableHead className="w-[13%]">{t('k8sResources.pvcColumns.storageClass')}</TableHead>
                    <TableHead className="w-[12%]">{t('k8sResources.pvcColumns.mountedBy')}</TableHead>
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
                    pvcs.map((pvc) => (
                      <TableRow key={`${pvc.namespace}/${pvc.name}`}>
                        <TableCell>
                          <TruncatedText
                            text={pvc.name}
                            mono
                            onClick={() => setInspectTarget({ kind: 'pvcs', name: pvc.name, namespace: pvc.namespace })}
                            className="font-medium hover:text-primary hover:underline"
                          />
                        </TableCell>
                        <TableCell>
                          <TruncatedBadge variant="secondary" text={pvc.namespace} className="font-mono text-[11px] font-normal" />
                        </TableCell>
                        <TableCell>
                          <StatusBadge
                            status={pvc.status === 'Bound' ? 'ready' : pvc.status === 'Lost' ? 'failed' : 'pending'}
                            dot
                            label={t(`k8sResources.pvcStatus.${pvc.status.toLowerCase()}`, {
                              defaultValue: pvc.status,
                            })}
                          />
                        </TableCell>
                        <TableCell className="font-mono text-xs font-medium">{pvc.capacity || '—'}</TableCell>
                        <TableCell>
                          <div className="flex flex-wrap gap-1">
                            {pvc.access_modes.map((m) => (
                              <Badge key={m} variant="outline" className="font-mono text-[10px]">
                                {m}
                              </Badge>
                            ))}
                          </div>
                        </TableCell>
                        <TableCell className="text-xs text-muted-foreground">
                          <TruncatedText text={pvc.storage_class || '—'} mono />
                        </TableCell>
                        <TableCell>
                          {pvc.mounted_by.length === 0 ? (
                            <span className="text-xs text-muted-foreground">—</span>
                          ) : (
                            <div className="flex min-w-0 flex-wrap gap-1">
                              {pvc.mounted_by.slice(0, 1).map((podName) => (
                                <TruncatedBadge key={podName} text={podName} className="font-mono text-[10px] font-normal" />
                              ))}
                              {pvc.mounted_by.length > 1 && (
                                <HoverCard openDelay={80} closeDelay={120}>
                                  <HoverCardTrigger asChild>
                                    <button
                                      type="button"
                                      className="inline-flex h-5 cursor-pointer items-center rounded-full border border-border/80 bg-secondary px-2 text-[10px] font-medium text-secondary-foreground transition-colors hover:border-primary/40 hover:bg-primary/10 hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                                    >
                                      +{pvc.mounted_by.length - 1}
                                    </button>
                                  </HoverCardTrigger>
                                  <HoverCardContent
                                    align="start"
                                    className="w-80 space-y-2 p-3 shadow-[var(--ui-shadow-overlay)]"
                                  >
                                    <div className="flex items-center justify-between border-b pb-1.5">
                                      <span className="text-xs font-semibold text-foreground">
                                        {t('k8sResources.pvcColumns.mountedBy')} ({pvc.mounted_by.length})
                                      </span>
                                    </div>
                                    <div className="flex max-h-56 flex-wrap gap-1.5 overflow-y-auto pr-0.5">
                                      {pvc.mounted_by.map((podName) => (
                                        <Badge
                                          key={podName}
                                          variant="secondary"
                                          className="max-w-full break-all font-mono text-[11px] font-normal whitespace-normal"
                                        >
                                          {podName}
                                        </Badge>
                                      ))}
                                    </div>
                                  </HoverCardContent>
                                </HoverCard>
                              )}
                            </div>
                          )}
                        </TableCell>
                        <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                          {formatDateTime(pvc.created_at)}
                        </TableCell>
                        <TableCell className="pr-4 text-right">
                          <div className="inline-flex items-center justify-end gap-1">
                            <Button
                              variant="ghost"
                              size="icon"
                              className="h-8 w-8"
                              aria-label={pvc.name}
                              onClick={() => setInspectTarget({ kind: 'pvcs', name: pvc.name, namespace: pvc.namespace })}
                            >
                              <Eye className="h-4 w-4" />
                            </Button>
                            {canWrite && (
                              <Button
                                variant="ghost"
                                size="icon"
                                className="h-8 w-8 text-destructive hover:text-destructive"
                                aria-label={t('k8sResources.actions.delete', { name: pvc.name })}
                                onClick={() => setDeleteTarget({ kind: 'pvcs', name: pvc.name, namespace: pvc.namespace })}
                              >
                                <Trash2 className="h-4 w-4" />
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
              <Table className="min-w-[1000px] table-fixed">
                <TableHeader>
                  <TableRow className="bg-muted/25">
                    <TableHead className="w-[22%]">{t('workloads.columns.name')}</TableHead>
                    <TableHead className="w-[26%]">{t('k8sResources.scColumns.provisioner')}</TableHead>
                    <TableHead className="w-[12%]">{t('k8sResources.scColumns.reclaimPolicy')}</TableHead>
                    <TableHead className="w-[16%]">{t('k8sResources.scColumns.bindingMode')}</TableHead>
                    <TableHead className="w-[8%]">{t('k8sResources.scColumns.expansion')}</TableHead>
                    <TableHead className="w-[10%]">{t('workloads.columns.createdAt')}</TableHead>
                    <TableHead className="w-[6%] pr-4 text-right">{t('workloads.columns.actions')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {loading ? (
                    <TableRow>
                      <TableCell colSpan={7} className="h-24 text-center text-muted-foreground">
                        {t('rbac.loading')}
                      </TableCell>
                    </TableRow>
                  ) : (
                    storageClasses.map((sc) => (
                      <TableRow key={sc.name}>
                        <TableCell>
                          <div className="flex items-center gap-1.5">
                            <TruncatedText
                              text={sc.name}
                              mono
                              onClick={() => setInspectTarget({ kind: 'storageclasses', name: sc.name })}
                              className="font-medium hover:text-primary hover:underline"
                            />
                            {sc.is_default && (
                              <Badge variant="secondary" className="shrink-0 text-[10px]">
                                {t('k8sResources.scDefault')}
                              </Badge>
                            )}
                          </div>
                        </TableCell>
                        <TableCell className="text-xs text-muted-foreground">
                          <TruncatedText text={sc.provisioner} mono />
                        </TableCell>
                        <TableCell className="font-mono text-xs">{sc.reclaim_policy}</TableCell>
                        <TableCell className="truncate font-mono text-xs text-muted-foreground">
                          {sc.volume_binding_mode}
                        </TableCell>
                        <TableCell className="text-xs">
                          <Badge variant={sc.allow_volume_expansion ? 'secondary' : 'outline'} className="text-[10px]">
                            {sc.allow_volume_expansion ? t('rbac.audit.yes') : t('rbac.audit.no')}
                          </Badge>
                        </TableCell>
                        <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                          {formatDateTime(sc.created_at)}
                        </TableCell>
                        <TableCell className="pr-4 text-right">
                          <div className="inline-flex items-center justify-end gap-1">
                            <Button
                              variant="ghost"
                              size="icon"
                              className="h-8 w-8"
                              aria-label={sc.name}
                              onClick={() => setInspectTarget({ kind: 'storageclasses', name: sc.name })}
                            >
                              <Eye className="h-4 w-4" />
                            </Button>
                            {canWrite && (
                              <Button
                                variant="ghost"
                                size="icon"
                                className="h-8 w-8 text-destructive hover:text-destructive"
                                aria-label={t('k8sResources.actions.delete', { name: sc.name })}
                                onClick={() => setDeleteTarget({ kind: 'storageclasses', name: sc.name })}
                              >
                                <Trash2 className="h-4 w-4" />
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

          {total > 0 && (
            <ServerPaginationBar
              page={page}
              pageSize={pageSize}
              total={total}
              onPageChange={setPage}
              onPageSizeChange={(nextSize) => {
                setPageSize(nextSize);
                setPage(1);
              }}
              className="bg-background px-5"
            />
          )}
        </Card>
      )}

      <ExtendedResourceDetailSheet
        open={Boolean(inspectTarget)}
        clusterId={selectedClusterId}
        target={inspectTarget}
        canWrite={canWrite}
        onOpenChange={(open) => {
          if (!open) setInspectTarget(null);
        }}
        onUpdated={() => void refetch()}
      />

      <ApplyYamlDialog
        open={applyOpen}
        clusterId={selectedClusterId}
        defaultNamespace={selectedNamespace}
        onOpenChange={setApplyOpen}
        onApplied={handleRefresh}
      />

      <ResourceCreateWizardDialog
        open={wizardOpen}
        clusterId={selectedClusterId}
        defaultNamespace={selectedNamespace}
        namespaces={namespaces.map((ns) => ns.name)}
        initialKind="Ingress"
        onOpenChange={setWizardOpen}
        onCreated={() => void refetch()}
      />

      <Dialog
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => {
          if (!open && !deleting) setDeleteTarget(null);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('k8sResources.deleteDialog.title')}</DialogTitle>
            <DialogDescription>
              {t('k8sResources.deleteDialog.description', { name: deleteTarget?.name ?? '' })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" disabled={deleting} onClick={() => setDeleteTarget(null)}>
              {t('common.actions.cancel')}
            </Button>
            <Button
              variant="destructive"
              disabled={deleting}
              onClick={async () => {
                if (!deleteTarget || !selectedClusterId) return;
                setDeleting(true);
                try {
                  if (deleteTarget.kind === 'ingresses') {
                    await k8sResourcesApi.deleteIngress(
                      selectedClusterId,
                      deleteTarget.namespace ?? '',
                      deleteTarget.name,
                    );
                  } else if (deleteTarget.kind === 'pvcs') {
                    await k8sResourcesApi.deletePVC(
                      selectedClusterId,
                      deleteTarget.namespace ?? '',
                      deleteTarget.name,
                    );
                  } else {
                    await k8sResourcesApi.deleteStorageClass(selectedClusterId, deleteTarget.name);
                  }
                  mutate((prev) => {
                    if (!prev) return prev;
                    if (deleteTarget.kind === 'ingresses') {
                      const next = prev.ingresses.filter(
                        (item) => !(item.namespace === (deleteTarget.namespace ?? '') && item.name === deleteTarget.name),
                      );
                      return { ...prev, ingresses: next, total: Math.max(0, prev.total - (prev.ingresses.length - next.length)) };
                    }
                    if (deleteTarget.kind === 'pvcs') {
                      const next = prev.pvcs.filter(
                        (item) => !(item.namespace === (deleteTarget.namespace ?? '') && item.name === deleteTarget.name),
                      );
                      return { ...prev, pvcs: next, total: Math.max(0, prev.total - (prev.pvcs.length - next.length)) };
                    }
                    const next = prev.storageClasses.filter((item) => item.name !== deleteTarget.name);
                    return { ...prev, storageClasses: next, total: Math.max(0, prev.total - (prev.storageClasses.length - next.length)) };
                  });
                  toast.success(t('k8sResources.toast.deleted', { name: deleteTarget.name }));
                  setDeleteTarget(null);
                  void refetch();
                } catch (err) {
                  toast.error(err instanceof Error ? err.message : t('common.error'));
                } finally {
                  setDeleting(false);
                }
              }}
            >
              {t('k8sResources.deleteDialog.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}

export function IngressListPage() {
  return <StorageIngressView resourceType="ingresses" />;
}

export function PVCListPage() {
  return <StorageIngressView resourceType="pvcs" />;
}

export function StorageClassListPage() {
  return <StorageIngressView resourceType="storageclasses" />;
}
