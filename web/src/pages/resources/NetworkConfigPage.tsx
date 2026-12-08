import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Eye, FileCode2, LockKeyhole, Network, Search, Sparkles, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type ConfigMapItem,
  type SecretItem,
  type ServiceItem,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { formatDateTime } from '@/lib/format';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { ResourceCreateWizardDialog } from '@/components/resource-actions/ResourceCreateWizardDialog';
import {
  ClusterNamespaceSelector,
  NoActiveClusterCard,
} from '@/components/clusters/ClusterNamespaceSelector';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useFetchData } from '@/hooks/use-fetch-data';
import {
  ResourceDetailSheet,
  type InspectResourceTarget,
} from '@/components/resource-actions/ResourceDetailSheets';
import { Badge } from '@/components/ui/badge';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { EmptyState } from '@/components/ui/empty-state';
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

type ResourceKindTab = 'services' | 'configmaps' | 'secrets';

function ResourcePageView({ resourceType }: { resourceType: ResourceKindTab }) {
  const { t } = useTranslation();
  const identity = useStore((state) => state.identity);
  const canRevealSecret = can(identity, 'resources.secrets.read');
  const canWrite =
    resourceType === 'secrets'
      ? can(identity, 'resources.secrets.write')
      : can(identity, 'resources.write');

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
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [inspectTarget, setInspectTarget] = useState<InspectResourceTarget | null>(null);
  const [applyOpen, setApplyOpen] = useState(false);
  const [wizardOpen, setWizardOpen] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<InspectResourceTarget | null>(null);
  const [deleting, setDeleting] = useState(false);

  const fetchResources = useCallback(async () => {
    if (!selectedClusterId || !selectedNamespace) {
      return {
        services: [] as ServiceItem[],
        configMaps: [] as ConfigMapItem[],
        secrets: [] as SecretItem[],
        total: 0,
      };
    }
    const q = { page, page_size: pageSize, search: search.trim() || undefined };
    if (resourceType === 'services') {
      const res = await k8sResourcesApi.listServices(selectedClusterId, selectedNamespace, q);
      return { services: res.items, configMaps: [] as ConfigMapItem[], secrets: [] as SecretItem[], total: res.total };
    }
    if (resourceType === 'configmaps') {
      const res = await k8sResourcesApi.listConfigMaps(selectedClusterId, selectedNamespace, q);
      return { services: [] as ServiceItem[], configMaps: res.items, secrets: [] as SecretItem[], total: res.total };
    }
    const res = await k8sResourcesApi.listSecrets(selectedClusterId, selectedNamespace, q);
    return { services: [] as ServiceItem[], configMaps: [] as ConfigMapItem[], secrets: res.items, total: res.total };
  }, [selectedClusterId, selectedNamespace, resourceType, page, pageSize, search]);

  const {
    data: resourceData,
    loading,
    error,
    refetch: loadData,
    mutate: mutateResourceData,
  } = useFetchData(fetchResources, {
    requestKey: `${selectedClusterId}:${selectedNamespace}:${resourceType}:${page}:${pageSize}:${search}`,
  });

  const services = resourceData?.services ?? [];
  const configMaps = resourceData?.configMaps ?? [];
  const secrets = resourceData?.secrets ?? [];
  const total = resourceData?.total ?? 0;
  const activeCount =
    resourceType === 'services'
      ? services.length
      : resourceType === 'configmaps'
      ? configMaps.length
      : secrets.length;

  return (
    <div className="ui-page-stack">
      <PageHeader
        title={t(`k8sResources.pages.${resourceType}.title`)}
        description={t(`k8sResources.pages.${resourceType}.subtitle`)}
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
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
              onRefresh={() => void loadData()}
              refreshing={loading}
            />
            {canWrite && selectedClusterId && (
              <>
                <Button size="sm" variant="outline" onClick={() => setApplyOpen(true)}>
                  <FileCode2 className="mr-1.5 h-4 w-4" />
                  {t('k8sResources.applyYaml.button')}
                </Button>
                <Button size="sm" onClick={() => setWizardOpen(true)}>
                  <Sparkles className="mr-1.5 h-4 w-4" />
                  {t('k8sResources.wizard.button')}
                </Button>
              </>
            )}
          </div>
        )}
      </PageHeader>

      <ErrorNotice error={error} retry={() => void loadData()} />

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : (
        <Card className="overflow-hidden">
          <div className="flex flex-col gap-3 border-b bg-muted/20 p-4 sm:flex-row sm:items-center sm:justify-between">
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
          </div>

          {!loading && activeCount === 0 ? (
            <CardContent className="py-12">
              <EmptyState
                icon={
                  resourceType === 'services' ? (
                    <Network className="h-6 w-6 text-muted-foreground" />
                  ) : resourceType === 'configmaps' ? (
                    <FileCode2 className="h-6 w-6 text-muted-foreground" />
                  ) : (
                    <LockKeyhole className="h-6 w-6 text-muted-foreground" />
                  )
                }
                title={t('k8sResources.emptyTitle')}
                description={t('k8sResources.emptyDescription')}
              />
            </CardContent>
          ) : resourceType === 'services' ? (
            <div className="overflow-x-auto">
              <Table className="min-w-[1100px] table-fixed">
                <TableHeader>
                  <TableRow className="bg-muted/25">
                    <TableHead className="w-[17%]">{t('k8sResources.serviceColumns.name')}</TableHead>
                    <TableHead className="w-[12%]">{t('k8sResources.serviceColumns.namespace')}</TableHead>
                    <TableHead className="w-[10%]">{t('k8sResources.serviceColumns.type')}</TableHead>
                    <TableHead className="w-[12%]">{t('k8sResources.serviceColumns.clusterIP')}</TableHead>
                    <TableHead className="w-[18%]">{t('k8sResources.serviceColumns.ports')}</TableHead>
                    <TableHead className="w-[12%]">{t('k8sResources.serviceColumns.selector')}</TableHead>
                    <TableHead className="w-[13%]">{t('k8sResources.serviceColumns.createdAt')}</TableHead>
                    <TableHead className="w-[6%] pr-4 text-right">{t('k8sResources.serviceColumns.actions')}</TableHead>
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
                    services.map((svc) => (
                      <TableRow key={`${svc.namespace}/${svc.name}`}>
                        <TableCell>
                          <TruncatedText
                            text={svc.name}
                            mono
                            onClick={() =>
                              setInspectTarget({
                                kind: 'service',
                                name: svc.name,
                                namespace: svc.namespace,
                              })
                            }
                            className="font-medium hover:text-primary hover:underline"
                          />
                        </TableCell>
                        <TableCell>
                          <TruncatedBadge
                            variant="secondary"
                            text={svc.namespace}
                            className="font-mono text-[11px] font-normal"
                          />
                        </TableCell>
                        <TableCell>
                          <Badge variant="outline" className="font-mono text-[11px]">
                            {svc.type || 'ClusterIP'}
                          </Badge>
                        </TableCell>
                        <TableCell className="truncate font-mono text-xs text-muted-foreground">
                          {svc.cluster_ip || 'None'}
                        </TableCell>
                        <TableCell>
                          <div className="flex min-w-0 flex-wrap gap-1">
                            {svc.ports.map((p, idx) => (
                              <TruncatedBadge
                                key={`${p.port}-${idx}`}
                                variant="secondary"
                                text={`${p.port}:${p.target_port}/${p.protocol}${p.node_port ? ` (${p.node_port})` : ''}`}
                                className="font-mono text-[10px]"
                              />
                            ))}
                            {svc.ports.length === 0 && (
                              <span className="text-xs text-muted-foreground">—</span>
                            )}
                          </div>
                        </TableCell>
                        <TableCell className="text-xs text-muted-foreground">
                          <TruncatedText
                            mono
                            text={
                              Object.entries(svc.selector || {})
                                .map(([k, v]) => `${k}=${v}`)
                                .join(', ') || '—'
                            }
                          />
                        </TableCell>
                        <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                          {formatDateTime(svc.created_at)}
                        </TableCell>
                        <TableCell className="pr-4 text-right">
                          <div className="inline-flex items-center justify-end gap-1">
                            <Button
                              variant="ghost"
                              size="icon"
                              className="h-8 w-8"
                              aria-label={t('k8sResources.detail.serviceTitle', { name: svc.name })}
                              onClick={() =>
                                setInspectTarget({
                                  kind: 'service',
                                  name: svc.name,
                                  namespace: svc.namespace,
                                })
                              }
                            >
                              <Eye className="h-4 w-4" />
                            </Button>
                            {canWrite && (
                              <Button
                                variant="ghost"
                                size="icon"
                                className="h-8 w-8 text-destructive hover:text-destructive"
                                aria-label={t('k8sResources.actions.delete', { name: svc.name })}
                                onClick={() =>
                                  setDeleteTarget({
                                    kind: 'service',
                                    name: svc.name,
                                    namespace: svc.namespace,
                                  })
                                }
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
          ) : resourceType === 'configmaps' ? (
            <div className="overflow-x-auto">
              <Table className="min-w-[1000px] table-fixed">
                <TableHeader>
                  <TableRow className="bg-muted/25">
                    <TableHead className="w-[22%]">{t('k8sResources.configColumns.name')}</TableHead>
                    <TableHead className="w-[14%]">{t('k8sResources.configColumns.namespace')}</TableHead>
                    <TableHead className="w-[37%]">{t('k8sResources.configColumns.keys')}</TableHead>
                    <TableHead className="w-[8%]">{t('k8sResources.configColumns.count')}</TableHead>
                    <TableHead className="w-[13%]">{t('k8sResources.configColumns.createdAt')}</TableHead>
                    <TableHead className="w-[6%] pr-4 text-right">{t('k8sResources.configColumns.actions')}</TableHead>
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
                    configMaps.map((cm) => (
                      <TableRow key={`${cm.namespace}/${cm.name}`}>
                        <TableCell>
                          <TruncatedText
                            text={cm.name}
                            mono
                            onClick={() =>
                              setInspectTarget({
                                kind: 'configmap',
                                name: cm.name,
                                namespace: cm.namespace,
                              })
                            }
                            className="font-medium hover:text-primary hover:underline"
                          />
                        </TableCell>
                        <TableCell>
                          <TruncatedBadge
                            variant="secondary"
                            text={cm.namespace}
                            className="font-mono text-[11px] font-normal"
                          />
                        </TableCell>
                        <TableCell>
                          <div className="flex min-w-0 flex-wrap gap-1">
                            {cm.keys.slice(0, 4).map((k) => (
                              <TruncatedBadge key={k} text={k} className="font-mono text-[10px] font-normal" />
                            ))}
                            {cm.keys.length > 4 && (
                              <HoverCard openDelay={80} closeDelay={120}>
                                <HoverCardTrigger asChild>
                                  <button
                                    type="button"
                                    className="inline-flex h-5 cursor-pointer items-center rounded-full border border-border/80 bg-secondary px-2 text-[10px] font-medium text-secondary-foreground transition-colors hover:border-primary/40 hover:bg-primary/10 hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                                  >
                                    +{cm.keys.length - 4}
                                  </button>
                                </HoverCardTrigger>
                                <HoverCardContent
                                  align="start"
                                  className="w-80 space-y-2 p-3 shadow-[var(--ui-shadow-overlay)]"
                                >
                                  <div className="flex items-center justify-between border-b pb-1.5">
                                    <span className="text-xs font-semibold text-foreground">
                                      Keys ({cm.keys.length})
                                    </span>
                                  </div>
                                  <div className="flex max-h-56 flex-wrap gap-1.5 overflow-y-auto pr-0.5">
                                    {cm.keys.map((k) => (
                                      <Badge
                                        key={k}
                                        variant="secondary"
                                        className="max-w-full break-all font-mono text-[11px] font-normal whitespace-normal"
                                      >
                                        {k}
                                      </Badge>
                                    ))}
                                  </div>
                                </HoverCardContent>
                              </HoverCard>
                            )}
                            {cm.keys.length === 0 && (
                              <span className="text-xs text-muted-foreground">—</span>
                            )}
                          </div>
                        </TableCell>
                        <TableCell className="font-mono text-xs">{cm.data_count}</TableCell>
                        <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                          {formatDateTime(cm.created_at)}
                        </TableCell>
                        <TableCell className="pr-4 text-right">
                          <div className="inline-flex items-center justify-end gap-1">
                            <Button
                              variant="ghost"
                              size="icon"
                              className="h-8 w-8"
                              aria-label={t('k8sResources.detail.configMapTitle', { name: cm.name })}
                              onClick={() =>
                                setInspectTarget({
                                  kind: 'configmap',
                                  name: cm.name,
                                  namespace: cm.namespace,
                                })
                              }
                            >
                              <Eye className="h-4 w-4" />
                            </Button>
                            {canWrite && (
                              <Button
                                variant="ghost"
                                size="icon"
                                className="h-8 w-8 text-destructive hover:text-destructive"
                                aria-label={t('k8sResources.actions.delete', { name: cm.name })}
                                onClick={() =>
                                  setDeleteTarget({
                                    kind: 'configmap',
                                    name: cm.name,
                                    namespace: cm.namespace,
                                  })
                                }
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
              <Table className="min-w-[1040px] table-fixed">
                <TableHeader>
                  <TableRow className="bg-muted/25">
                    <TableHead className="w-[19%]">{t('k8sResources.secretColumns.name')}</TableHead>
                    <TableHead className="w-[13%]">{t('k8sResources.secretColumns.namespace')}</TableHead>
                    <TableHead className="w-[18%]">{t('k8sResources.secretColumns.type')}</TableHead>
                    <TableHead className="w-[24%]">{t('k8sResources.secretColumns.keys')}</TableHead>
                    <TableHead className="w-[7%]">{t('k8sResources.secretColumns.count')}</TableHead>
                    <TableHead className="w-[13%]">{t('k8sResources.secretColumns.createdAt')}</TableHead>
                    <TableHead className="w-[6%] pr-4 text-right">{t('k8sResources.secretColumns.actions')}</TableHead>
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
                    secrets.map((sec) => (
                      <TableRow key={`${sec.namespace}/${sec.name}`}>
                        <TableCell>
                          <TruncatedText
                            text={sec.name}
                            mono
                            onClick={() =>
                              setInspectTarget({
                                kind: 'secret',
                                name: sec.name,
                                namespace: sec.namespace,
                              })
                            }
                            className="font-medium hover:text-primary hover:underline"
                          />
                        </TableCell>
                        <TableCell>
                          <TruncatedBadge
                            variant="secondary"
                            text={sec.namespace}
                            className="font-mono text-[11px] font-normal"
                          />
                        </TableCell>
                        <TableCell className="text-xs text-muted-foreground">
                          <TruncatedText text={sec.type} mono />
                        </TableCell>
                        <TableCell>
                          <div className="flex min-w-0 flex-wrap gap-1">
                            {sec.keys.slice(0, 3).map((k) => (
                              <TruncatedBadge key={k} text={k} className="font-mono text-[10px] font-normal" />
                            ))}
                            {sec.keys.length > 3 && (
                              <HoverCard openDelay={80} closeDelay={120}>
                                <HoverCardTrigger asChild>
                                  <button
                                    type="button"
                                    className="inline-flex h-5 cursor-pointer items-center rounded-full border border-border/80 bg-secondary px-2 text-[10px] font-medium text-secondary-foreground transition-colors hover:border-primary/40 hover:bg-primary/10 hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                                  >
                                    +{sec.keys.length - 3}
                                  </button>
                                </HoverCardTrigger>
                                <HoverCardContent
                                  align="start"
                                  className="w-80 space-y-2 p-3 shadow-[var(--ui-shadow-overlay)]"
                                >
                                  <div className="flex items-center justify-between border-b pb-1.5">
                                    <span className="text-xs font-semibold text-foreground">
                                      Keys ({sec.keys.length})
                                    </span>
                                  </div>
                                  <div className="flex max-h-56 flex-wrap gap-1.5 overflow-y-auto pr-0.5">
                                    {sec.keys.map((k) => (
                                      <Badge
                                        key={k}
                                        variant="secondary"
                                        className="max-w-full break-all font-mono text-[11px] font-normal whitespace-normal"
                                      >
                                        {k}
                                      </Badge>
                                    ))}
                                  </div>
                                </HoverCardContent>
                              </HoverCard>
                            )}
                            {sec.keys.length === 0 && (
                              <span className="text-xs text-muted-foreground">—</span>
                            )}
                          </div>
                        </TableCell>
                        <TableCell className="font-mono text-xs">{sec.data_count}</TableCell>
                        <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                          {formatDateTime(sec.created_at)}
                        </TableCell>
                        <TableCell className="pr-4 text-right">
                          <div className="inline-flex items-center justify-end gap-1">
                            <Button
                              variant="ghost"
                              size="icon"
                              className="h-8 w-8"
                              aria-label={t('k8sResources.detail.secretTitle', { name: sec.name })}
                              onClick={() =>
                                setInspectTarget({
                                  kind: 'secret',
                                  name: sec.name,
                                  namespace: sec.namespace,
                                })
                              }
                            >
                              <Eye className="h-4 w-4" />
                            </Button>
                            {canWrite && (
                              <Button
                                variant="ghost"
                                size="icon"
                                className="h-8 w-8 text-destructive hover:text-destructive"
                                aria-label={t('k8sResources.actions.delete', { name: sec.name })}
                                onClick={() =>
                                  setDeleteTarget({
                                    kind: 'secret',
                                    name: sec.name,
                                    namespace: sec.namespace,
                                  })
                                }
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

      <ResourceDetailSheet
        open={Boolean(inspectTarget)}
        clusterId={selectedClusterId}
        target={inspectTarget}
        canRevealSecret={canRevealSecret}
        onOpenChange={(open) => {
          if (!open) setInspectTarget(null);
        }}
        onUpdated={() => void loadData()}
      />

      <ApplyYamlDialog
        open={applyOpen}
        clusterId={selectedClusterId}
        defaultNamespace={selectedNamespace}
        onOpenChange={setApplyOpen}
        onApplied={() => void loadData()}
      />

      <ResourceCreateWizardDialog
        open={wizardOpen}
        clusterId={selectedClusterId}
        defaultNamespace={selectedNamespace}
        namespaces={namespaces.map((ns) => ns.name)}
        initialKind={
          resourceType === 'services'
            ? 'Service'
            : resourceType === 'configmaps'
            ? 'ConfigMap'
            : 'Secret'
        }
        onOpenChange={setWizardOpen}
        onCreated={() => void loadData()}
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
                  if (deleteTarget.kind === 'service') {
                    await k8sResourcesApi.deleteService(
                      selectedClusterId,
                      deleteTarget.namespace,
                      deleteTarget.name,
                    );
                  } else if (deleteTarget.kind === 'configmap') {
                    await k8sResourcesApi.deleteConfigMap(
                      selectedClusterId,
                      deleteTarget.namespace,
                      deleteTarget.name,
                    );
                  } else {
                    await k8sResourcesApi.deleteSecret(
                      selectedClusterId,
                      deleteTarget.namespace,
                      deleteTarget.name,
                    );
                  }
                  mutateResourceData((prev) => {
                    if (!prev) return prev;
                    const matchTarget = (item: { namespace: string; name: string }) =>
                      !(item.namespace === deleteTarget.namespace && item.name === deleteTarget.name);
                    if (deleteTarget.kind === 'service') {
                      const next = prev.services.filter(matchTarget);
                      return { ...prev, services: next, total: Math.max(0, prev.total - (prev.services.length - next.length)) };
                    }
                    if (deleteTarget.kind === 'configmap') {
                      const next = prev.configMaps.filter(matchTarget);
                      return { ...prev, configMaps: next, total: Math.max(0, prev.total - (prev.configMaps.length - next.length)) };
                    }
                    const next = prev.secrets.filter(matchTarget);
                    return { ...prev, secrets: next, total: Math.max(0, prev.total - (prev.secrets.length - next.length)) };
                  });
                  toast.success(t('k8sResources.toast.deleted', { name: deleteTarget.name }));
                  setDeleteTarget(null);
                  void loadData();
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

export function ServiceListPage() {
  return <ResourcePageView resourceType="services" />;
}

export function ConfigMapListPage() {
  return <ResourcePageView resourceType="configmaps" />;
}

export function SecretListPage() {
  return <ResourcePageView resourceType="secrets" />;
}
