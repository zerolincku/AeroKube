import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  ArrowLeft,
  Eye,
  FileCode2,
  MoreHorizontal,
  Network,
  Puzzle,
  RefreshCw,
  Search,
  Trash2,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type CRDItem,
  type CustomObjectDetail,
  type CustomObjectItem,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { formatDateTime } from '@/lib/format';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { YamlEditorWithDiff } from '@/components/resource-actions/YamlEditorWithDiff';
import { WorkloadTopologyGraph } from '@/components/resource-actions/WorkloadTopologyGraph';
import { PodDetailSheet } from '@/components/resource-actions/PodDetailSheet';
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
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

function CustomObjectDetailSheet({
  open,
  clusterId,
  crd,
  version,
  target,
  canWrite,
  onSaved,
  onOpenChange,
}: {
  open: boolean;
  clusterId: string;
  crd: CRDItem | null;
  version: string;
  target: CustomObjectItem | null;
  canWrite: boolean;
  onSaved: () => void;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation();
  const [detail, setDetail] = useState<CustomObjectDetail | null>(null);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (!open || !clusterId || !crd || !target) {
      queueMicrotask(() => setDetail(null));
      return;
    }
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setLoading(true);
      k8sResourcesApi
        .getCustomObject(clusterId, crd.name, target.name, {
          namespace: target.namespace || undefined,
          version: version || undefined,
        })
        .then((res) => {
          if (active) setDetail(res);
        })
        .catch((err) => {
          if (active) toast.error(err instanceof Error ? err.message : t('common.error'));
        })
        .finally(() => {
          if (active) setLoading(false);
        });
    });
    return () => {
      active = false;
    };
  }, [open, clusterId, crd, version, target, t]);

  const handleSave = async (nextYaml: string) => {
    if (!crd || !target) return;
    try {
      const updated = await k8sResourcesApi.applyCustomObjectYAML(
        clusterId,
        crd.name,
        target.name,
        nextYaml,
        {
          namespace: target.namespace || undefined,
          version: version || undefined,
        },
      );
      setDetail(updated);
      toast.success(t('crds.toast.updated', { name: target.name }));
      onSaved();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
      throw err;
    }
  };

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-3xl">
        <SheetHeader>
          <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
            <span>{target?.name}</span>
            {target?.namespace && (
              <Badge variant="outline" className="font-mono text-xs">
                {target.namespace}
              </Badge>
            )}
            {crd && (
              <Badge variant="secondary" className="font-mono text-xs">
                {crd.kind}
              </Badge>
            )}
          </SheetTitle>
          <SheetDescription className="font-mono text-xs">
            {detail?.api_version || (crd ? `${crd.group}/${version || crd.preferred_version}` : '')}
          </SheetDescription>
        </SheetHeader>

        {loading || !detail ? (
          <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
        ) : (
          <div className="mt-4 space-y-4">
            <div className="grid grid-cols-2 gap-3 rounded-lg border bg-muted/20 p-3 text-xs sm:grid-cols-3">
              <div>
                <div className="text-muted-foreground">{t('crds.objectColumns.apiVersion')}</div>
                <div className="mt-1 font-mono font-medium">{detail.api_version}</div>
              </div>
              <div>
                <div className="text-muted-foreground">{t('crds.objectColumns.status')}</div>
                <div className="mt-1 font-medium">{detail.status || '—'}</div>
              </div>
              <div>
                <div className="text-muted-foreground">{t('crds.objectColumns.createdAt')}</div>
                <div className="mt-1">{formatDateTime(detail.created_at)}</div>
              </div>
            </div>

            <YamlEditorWithDiff
              key={`${target?.namespace ?? ''}:${target?.name ?? ''}:${detail.yaml.length}`}
              yaml={detail.yaml}
              canEdit={canWrite}
              resourceLabel={target ? `${crd?.kind ?? 'CR'}/${target.name}` : undefined}
              onSave={handleSave}
            />
          </div>
        )}
      </SheetContent>
    </Sheet>
  );
}

export default function CRDListPage() {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const canWrite = can(identity, 'workloads.write');

  const {
    clusters,
    clustersLoaded,
    selectedClusterId,
    setClusterId,
    namespaces,
    namespacesLoading,
    selectedNamespace,
    setNamespace,
  } = useClusterNamespaceContext();

  const [selectedCRD, setSelectedCRD] = useState<CRDItem | null>(null);
  const [selectedVersion, setSelectedVersion] = useState('');
  const [crdSearch, setCrdSearch] = useState('');
  const [scopeFilter, setScopeFilter] = useState('all');
  const [crdPage, setCrdPage] = useState(1);
  const [crdPageSize, setCrdPageSize] = useState(20);

  const [objSearch, setObjSearch] = useState('');
  const [objPage, setObjPage] = useState(1);
  const [objPageSize, setObjPageSize] = useState(20);
  const [inspectObj, setInspectObj] = useState<CustomObjectItem | null>(null);
  const [topologyTarget, setTopologyTarget] = useState<CustomObjectItem | null>(null);
  const [logPodTarget, setLogPodTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<CustomObjectItem | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [applyOpen, setApplyOpen] = useState(false);

  const handleClusterChange = (nextClusterId: string) => {
    setClusterId(nextClusterId);
    setSelectedCRD(null);
    setSelectedVersion('');
    setCrdPage(1);
    setObjPage(1);
  };

  const crdFetcher = useCallback(
    () =>
      selectedClusterId && !selectedCRD
        ? k8sResourcesApi.listCRDs(selectedClusterId, {
            page: crdPage,
            page_size: crdPageSize,
            q: crdSearch.trim() || undefined,
            scope: scopeFilter === 'all' ? undefined : scopeFilter,
          })
        : Promise.resolve(null),
    [selectedClusterId, selectedCRD, crdPage, crdPageSize, crdSearch, scopeFilter],
  );

  const {
    data: crdData,
    loading: crdLoading,
    error: crdError,
    refetch: refreshCRDs,
  } = useFetchData(crdFetcher, {
    requestKey: `crds:${selectedClusterId}:${selectedCRD ? '1' : '0'}:${crdPage}:${crdPageSize}:${crdSearch}:${scopeFilter}`,
  });

  const isNamespacedCRD = selectedCRD?.scope?.toLowerCase() === 'namespaced';

  const objFetcher = useCallback(
    () =>
      selectedClusterId && selectedCRD
        ? k8sResourcesApi.listCustomObjects(selectedClusterId, selectedCRD.name, {
            page: objPage,
            page_size: objPageSize,
            namespace: isNamespacedCRD ? selectedNamespace : undefined,
            version: selectedVersion || selectedCRD.preferred_version,
            q: objSearch.trim() || undefined,
          })
        : Promise.resolve(null),
    [selectedClusterId, selectedCRD, objPage, objPageSize, isNamespacedCRD, selectedNamespace, selectedVersion, objSearch],
  );

  const {
    data: objData,
    loading: objLoading,
    error: objError,
    refetch: refreshObjects,
  } = useFetchData(objFetcher, {
    requestKey: `crd-objs:${selectedClusterId}:${selectedCRD?.name ?? ''}:${objPage}:${objPageSize}:${isNamespacedCRD ? selectedNamespace : ''}:${selectedVersion}:${objSearch}`,
  });

  const handleOpenCRD = (crd: CRDItem) => {
    setSelectedCRD(crd);
    setSelectedVersion(crd.preferred_version || crd.versions[0] || '');
    setObjSearch('');
    setObjPage(1);
  };

  const handleDeleteObject = async () => {
    if (!selectedClusterId || !selectedCRD || !deleteTarget) return;
    setDeleting(true);
    try {
      await k8sResourcesApi.deleteCustomObject(selectedClusterId, selectedCRD.name, deleteTarget.name, {
        namespace: deleteTarget.namespace || undefined,
        version: selectedVersion || selectedCRD.preferred_version,
      });
      toast.success(t('crds.toast.deleted', { name: deleteTarget.name }));
      setDeleteTarget(null);
      void refreshObjects();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setDeleting(false);
    }
  };

  const crdItems = crdData?.items ?? [];
  const objItems = objData?.items ?? [];

  return (
    <div className="space-y-6">
      <PageHeader
        title={selectedCRD ? `${selectedCRD.kind} (${selectedCRD.name})` : t('crds.title')}
        description={
          selectedCRD
            ? t('crds.objectsSubtitle', { group: selectedCRD.group, scope: selectedCRD.scope })
            : t('crds.subtitle')
        }
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            {selectedCRD && isNamespacedCRD ? (
              <ClusterNamespaceSelector
                clusters={clusters}
                namespaces={namespaces}
                selectedClusterId={selectedClusterId}
                selectedNamespace={selectedNamespace}
                namespacesLoading={namespacesLoading}
                onClusterChange={handleClusterChange}
                onNamespaceChange={(ns) => {
                  setNamespace(ns);
                  setObjPage(1);
                }}
                onRefresh={() => void refreshObjects()}
                refreshing={objLoading}
              />
            ) : (
              <>
                <div className="w-48">
                  <Select value={selectedClusterId} onValueChange={handleClusterChange}>
                    <SelectTrigger aria-label={t('clusters.nav')} className="h-8 text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {clusters.map((c) => (
                        <SelectItem key={c.id} value={c.id}>
                          {c.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => void (selectedCRD ? refreshObjects() : refreshCRDs())}
                  disabled={selectedCRD ? objLoading : crdLoading}
                >
                  <RefreshCw
                    className={`mr-1.5 h-4 w-4 ${(selectedCRD ? objLoading : crdLoading) ? 'animate-spin' : ''}`}
                  />
                  {t('rbac.refresh')}
                </Button>
              </>
            )}
            {canWrite && selectedClusterId && (
              <Button size="sm" onClick={() => setApplyOpen(true)}>
                <FileCode2 className="mr-1.5 h-4 w-4" />
                {t('crds.actions.applyYaml')}
              </Button>
            )}
          </div>
        )}
      </PageHeader>

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : !selectedCRD ? (
        /* Level 1: CRD 列表 */
        <>
          <ErrorNotice error={crdError} retry={() => void refreshCRDs()} />
          <Card>
            <CardContent className="space-y-4 pt-6">
              <div className="flex flex-wrap items-center gap-3">
                <div className="relative min-w-[260px] flex-1">
                  <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    value={crdSearch}
                    onChange={(e) => {
                      setCrdSearch(e.target.value);
                      setCrdPage(1);
                    }}
                    placeholder={t('crds.searchPlaceholder')}
                    className="pl-9"
                  />
                </div>
                <div className="w-40">
                  <Select
                    value={scopeFilter}
                    onValueChange={(v) => {
                      setScopeFilter(v);
                      setCrdPage(1);
                    }}
                  >
                    <SelectTrigger aria-label={t('crds.columns.scope')}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="all">{t('crds.scopeAll')}</SelectItem>
                      <SelectItem value="Namespaced">Namespaced</SelectItem>
                      <SelectItem value="Cluster">Cluster</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>

              {crdLoading && crdItems.length === 0 ? (
                <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
              ) : crdItems.length === 0 ? (
                <EmptyState
                  icon={<Puzzle className="h-6 w-6 text-muted-foreground" />}
                  title={t('crds.emptyTitle')}
                  description={t('crds.emptyDescription')}
                />
              ) : (
                <>
                  <div className="overflow-x-auto rounded-lg border">
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>{t('crds.columns.kind')}</TableHead>
                          <TableHead>{t('crds.columns.group')}</TableHead>
                          <TableHead>{t('crds.columns.scope')}</TableHead>
                          <TableHead>{t('crds.columns.versions')}</TableHead>
                          <TableHead>{t('crds.columns.status')}</TableHead>
                          <TableHead>{t('crds.columns.createdAt')}</TableHead>
                          <TableHead className="text-right">{t('crds.columns.actions')}</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody className={crdLoading ? 'opacity-60 transition-opacity' : 'transition-opacity'}>
                        {crdItems.map((crd) => (
                          <TableRow key={crd.name}>
                            <TableCell>
                              <button
                                type="button"
                                onClick={() => handleOpenCRD(crd)}
                                className="text-left font-medium text-primary hover:underline"
                              >
                                {crd.kind}
                              </button>
                              <div className="font-mono text-xs text-muted-foreground">
                                <TruncatedText text={crd.name} className="max-w-[240px]" />
                              </div>
                            </TableCell>
                            <TableCell className="font-mono text-xs">
                              <TruncatedText text={crd.group} className="max-w-[200px]" />
                            </TableCell>
                            <TableCell>
                              <Badge variant={crd.scope === 'Namespaced' ? 'secondary' : 'outline'}>
                                {crd.scope}
                              </Badge>
                            </TableCell>
                            <TableCell>
                              <div className="flex flex-wrap gap-1">
                                {crd.versions.map((v) => (
                                  <Badge
                                    key={v}
                                    variant={v === crd.preferred_version ? 'default' : 'outline'}
                                    className="font-mono text-[11px]"
                                  >
                                    {v}
                                  </Badge>
                                ))}
                              </div>
                            </TableCell>
                            <TableCell>
                              <StatusBadge
                                status={crd.established ? 'ready' : 'pending'}
                                dot
                                label={crd.established ? 'Established' : 'Pending'}
                              />
                            </TableCell>
                            <TableCell className="text-xs text-muted-foreground">
                              {formatDateTime(crd.created_at)}
                            </TableCell>
                            <TableCell className="text-right">
                              <Button
                                size="sm"
                                variant="outline"
                                onClick={() => handleOpenCRD(crd)}
                              >
                                <Eye className="mr-1.5 h-3.5 w-3.5" />
                                {t('crds.actions.viewObjects')}
                              </Button>
                            </TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>

                  <ServerPaginationBar
                    page={crdPage}
                    pageSize={crdPageSize}
                    total={crdData?.total ?? 0}
                    onPageChange={setCrdPage}
                    onPageSizeChange={(nextSize) => {
                      setCrdPageSize(nextSize);
                      setCrdPage(1);
                    }}
                    className="border-t-0 px-0 pb-0"
                  />
                </>
              )}
            </CardContent>
          </Card>
        </>
      ) : (
        /* Level 2: 指定 CRD 下的 CR 实例列表 */
        <>
          <ErrorNotice error={objError} retry={() => void refreshObjects()} />
          <Card>
            <CardContent className="space-y-4 pt-6">
              <div className="flex flex-wrap items-center gap-3">
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => setSelectedCRD(null)}
                >
                  <ArrowLeft className="mr-1.5 h-4 w-4" />
                  {t('crds.actions.backToCrds')}
                </Button>

                <div className="relative min-w-[220px] flex-1">
                  <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    value={objSearch}
                    onChange={(e) => {
                      setObjSearch(e.target.value);
                      setObjPage(1);
                    }}
                    placeholder={t('crds.searchObjectsPlaceholder')}
                    className="pl-9"
                  />
                </div>

                {selectedCRD.versions.length > 1 && (
                  <div className="w-36">
                    <Select
                      value={selectedVersion}
                      onValueChange={(v) => {
                        setSelectedVersion(v);
                        setObjPage(1);
                      }}
                    >
                      <SelectTrigger aria-label={t('crds.columns.versions')}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {selectedCRD.versions.map((v) => (
                          <SelectItem key={v} value={v}>
                            {v}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                )}
              </div>

              {objLoading && objItems.length === 0 ? (
                <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
              ) : objItems.length === 0 ? (
                <EmptyState
                  icon={<Puzzle className="h-6 w-6 text-muted-foreground" />}
                  title={t('crds.emptyObjectsTitle')}
                  description={t('crds.emptyObjectsDescription')}
                />
              ) : (
                <>
                  <div className="overflow-x-auto rounded-lg border">
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>{t('crds.objectColumns.name')}</TableHead>
                          {isNamespacedCRD && <TableHead>Namespace</TableHead>}
                          <TableHead>{t('crds.objectColumns.apiVersion')}</TableHead>
                          <TableHead>{t('crds.objectColumns.status')}</TableHead>
                          <TableHead>{t('crds.objectColumns.createdAt')}</TableHead>
                          <TableHead className="text-right">{t('crds.columns.actions')}</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody className={objLoading ? 'opacity-60 transition-opacity' : 'transition-opacity'}>
                        {objItems.map((obj) => (
                          <TableRow key={`${obj.namespace ?? ''}:${obj.name}`}>
                            <TableCell className="font-mono text-xs font-medium">
                              <button
                                type="button"
                                onClick={() => setInspectObj(obj)}
                                className="text-left text-primary hover:underline"
                              >
                                <TruncatedText text={obj.name} className="max-w-[240px]" />
                              </button>
                            </TableCell>
                            {isNamespacedCRD && (
                              <TableCell>
                                <TruncatedBadge text={obj.namespace || '—'} className="max-w-[160px]" />
                              </TableCell>
                            )}
                            <TableCell className="font-mono text-xs text-muted-foreground">
                              {obj.api_version}
                            </TableCell>
                            <TableCell>
                              {obj.status ? (
                                <Badge variant="secondary" className="text-xs">
                                  {obj.status}
                                </Badge>
                              ) : (
                                <span className="text-xs text-muted-foreground">—</span>
                              )}
                            </TableCell>
                            <TableCell className="text-xs text-muted-foreground">
                              {formatDateTime(obj.created_at)}
                            </TableCell>
                            <TableCell className="pr-4 text-right">
                              <DropdownMenu>
                                <DropdownMenuTrigger asChild>
                                  <Button
                                    variant="ghost"
                                    size="icon"
                                    className="h-8 w-8"
                                    aria-label={t('rbac.moreActions', { name: obj.name })}
                                  >
                                    <MoreHorizontal className="h-4 w-4" />
                                  </Button>
                                </DropdownMenuTrigger>
                                <DropdownMenuContent align="end" className="w-44">
                                  <DropdownMenuItem onClick={() => setInspectObj(obj)}>
                                    <Eye className="mr-2 h-4 w-4" />
                                    {t('crds.actions.inspectYaml')}
                                  </DropdownMenuItem>
                                  <DropdownMenuItem onClick={() => setTopologyTarget(obj)}>
                                    <Network className="mr-2 h-4 w-4" />
                                    {t('workloads.detail.tabTopology')}
                                  </DropdownMenuItem>
                                  {canWrite && (
                                    <>
                                      <DropdownMenuSeparator />
                                      <DropdownMenuItem
                                        className="text-destructive focus:text-destructive"
                                        onClick={() => setDeleteTarget(obj)}
                                      >
                                        <Trash2 className="mr-2 h-4 w-4" />
                                        {t('crds.actions.delete')}
                                      </DropdownMenuItem>
                                    </>
                                  )}
                                </DropdownMenuContent>
                              </DropdownMenu>
                            </TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>

                  <ServerPaginationBar
                    page={objPage}
                    pageSize={objPageSize}
                    total={objData?.total ?? 0}
                    onPageChange={setObjPage}
                    onPageSizeChange={(nextSize) => {
                      setObjPageSize(nextSize);
                      setObjPage(1);
                    }}
                    className="border-t-0 px-0 pb-0"
                  />
                </>
              )}
            </CardContent>
          </Card>
        </>
      )}

      <CustomObjectDetailSheet
        open={Boolean(inspectObj)}
        clusterId={selectedClusterId}
        crd={selectedCRD}
        version={selectedVersion}
        target={inspectObj}
        canWrite={canWrite}
        onSaved={() => void refreshObjects()}
        onOpenChange={(open) => {
          if (!open) setInspectObj(null);
        }}
      />

      <Dialog
        open={Boolean(topologyTarget)}
        onOpenChange={(open) => {
          if (!open) setTopologyTarget(null);
        }}
      >
        <DialogContent className="w-[95vw] max-w-7xl overflow-hidden sm:max-w-7xl">
          <DialogHeader>
            <DialogTitle className="flex flex-wrap items-center gap-2 font-mono">
              <Network className="h-4 w-4 text-primary" />
              <span>
                {t('workloads.detail.tabTopology')} · {selectedCRD?.kind} / {topologyTarget?.name ?? ''}
              </span>
              {topologyTarget?.namespace && (
                <Badge variant="secondary" className="font-mono text-xs font-normal">
                  {topologyTarget.namespace}
                </Badge>
              )}
            </DialogTitle>
            <DialogDescription className="sr-only">
              {t('workloads.detail.tabTopology')}
            </DialogDescription>
          </DialogHeader>
          {topologyTarget && selectedCRD && selectedClusterId && (
            <WorkloadTopologyGraph
              clusterId={selectedClusterId}
              namespace={topologyTarget.namespace || ''}
              customObject={{
                crdName: selectedCRD.name,
                version: selectedVersion || selectedCRD.preferred_version,
                objectName: topologyTarget.name,
              }}
              onInspectPod={(podName, podNs) =>
                setLogPodTarget({
                  name: podName,
                  namespace: podNs || topologyTarget.namespace || 'default',
                })
              }
            />
          )}
        </DialogContent>
      </Dialog>

      <PodDetailSheet
        open={Boolean(logPodTarget)}
        clusterId={selectedClusterId}
        namespace={logPodTarget?.namespace ?? ''}
        podName={logPodTarget?.name ?? ''}
        initialTab="logs"
        onOpenChange={(open) => {
          if (!open) setLogPodTarget(null);
        }}
      />

      <Dialog open={Boolean(deleteTarget)} onOpenChange={(open) => !open && setDeleteTarget(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('crds.deleteDialog.title')}</DialogTitle>
            <DialogDescription>
              {t('crds.deleteDialog.description', {
                kind: selectedCRD?.kind ?? '',
                name: deleteTarget?.name ?? '',
              })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDeleteTarget(null)} disabled={deleting}>
              {t('common.actions.cancel')}
            </Button>
            <Button variant="destructive" onClick={() => void handleDeleteObject()} disabled={deleting}>
              {deleting ? t('crds.actions.deleting') : t('crds.actions.delete')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ApplyYamlDialog
        open={applyOpen}
        clusterId={selectedClusterId}
        defaultNamespace={selectedNamespace}
        onOpenChange={setApplyOpen}
        onApplied={() => {
          if (selectedCRD) {
            void refreshObjects();
          } else {
            void refreshCRDs();
          }
        }}
      />
    </div>
  );
}
