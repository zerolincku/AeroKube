import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { ArrowLeft, ChevronDown, ChevronRight, Eye, FileCode2, Info, Network, Puzzle, Sparkles, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import { clustersApi } from '@/api/modules/clusters';
import {
  k8sResourcesApi,
  type CRDDetail, type CRDItem, type CustomObjectDetail, type CustomObjectItem,
  type K8sEventItem,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { buildCustomObjectDiagnoseLaunch } from '@/lib/ai-diagnose';
import { formatDateTime } from '@/lib/format';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { ApplyYamlDialog } from '@/components/resource-actions/ApplyYamlDialog';
import { PodDetailSheet } from '@/components/resource-actions/PodDetailSheet';
import { LineNumberedYamlEditor } from '@/components/resource-actions/YamlEditorWithDiff';
import { ClusterNamespaceSelector, NoActiveClusterCard } from '@/components/clusters/ClusterNamespaceSelector';
import { useClusterNamespaceContext } from '@/hooks/use-cluster-namespace-context';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useFetchData } from '@/hooks/use-fetch-data';
import {
  AutoRefreshControl, ClusterOnlySelector, ConfirmDeleteDialog, EventsListPanel,
  K8sDataTable, QuickActionButton, SearchInput, SelectFilter, TopologyDialog, YamlDetailSheet,
  type AutoRefreshInterval, type K8sColumn,
} from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { TruncatedBadge, TruncatedText } from '@/components/ui/truncated-tooltip';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { StatusBadge } from '@/components/ui/status-badge';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { ActionMenu, ActionMenuItem, ActionMenuSeparator } from '@/components/ActionMenu';
import { ServerPaginationBar } from '@/components/ui/data-table-pagination';

function OpenApiSchemaTree({
  name, schema, depth = 0,
}: {
  name: string; schema: Record<string, unknown>; depth?: number;
}) {
  const [expanded, setExpanded] = useState(depth < 2);
  const props = (schema.properties && typeof schema.properties === 'object' ? schema.properties : null) as Record<string, Record<string, unknown>> | null;
  const itemsSchema = (schema.items && typeof schema.items === 'object' ? schema.items : null) as Record<string, unknown> | null;
  const required = Array.isArray(schema.required) ? (schema.required as string[]) : [];
  const typeLabel = typeof schema.type === 'string' ? schema.type : (props ? 'object' : 'any');
  const desc = typeof schema.description === 'string' ? schema.description : '';
  const hasChildren = Boolean(props && Object.keys(props).length > 0) || Boolean(itemsSchema?.properties);

  return (
    <div className={depth > 0 ? 'border-l border-border/60 pl-3' : ''}>
      <div className="flex flex-wrap items-baseline gap-1.5 py-1 text-xs">
        {hasChildren ? (
          <button type="button" onClick={() => setExpanded((e) => !e)} className="inline-flex items-center gap-0.5 font-mono font-semibold text-foreground hover:text-primary">
            {expanded ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
            <span>{name}</span>
          </button>
        ) : (
          <span className="pl-4 font-mono font-semibold text-foreground">{name}</span>
        )}
        <Badge variant="outline" className="font-mono text-[10px] font-normal">{typeLabel}</Badge>
        {desc && <span className="text-[11px] text-muted-foreground">{desc}</span>}
      </div>
      {expanded && props && (
        <div className="space-y-0.5">
          {Object.entries(props).map(([childName, childSchema]) => (
            <div key={childName}>
              <OpenApiSchemaTree
                name={required.includes(childName) ? `${childName}*` : childName}
                schema={childSchema}
                depth={depth + 1}
              />
            </div>
          ))}
        </div>
      )}
      {expanded && !props && itemsSchema && (
        <OpenApiSchemaTree name="items[]" schema={itemsSchema} depth={depth + 1} />
      )}
    </div>
  );
}

function CustomObjectSummaryWithEvents({
  clusterId, namespace, kind, name, isNamespaced, yamlEditor, children,
}: {
  clusterId: string; namespace?: string; kind: string; name: string; isNamespaced: boolean;
  yamlEditor: ReactNode; children: ReactNode;
}) {
  const { t } = useTranslation();
  const targetKey = `${clusterId}:${namespace ?? ''}:${kind}:${name}:${isNamespaced}`;
  const [prevKey, setPrevKey] = useState(targetKey);
  const [tab, setTab] = useState('summary');
  const [events, setEvents] = useState<K8sEventItem[]>([]);
  const [loading, setLoading] = useState(false);
  const [loaded, setLoaded] = useState(false);

  if (targetKey !== prevKey) {
    setPrevKey(targetKey);
    setTab('summary');
    setEvents([]);
    setLoaded(false);
  }

  useEffect(() => {
    if (tab !== 'events' || loaded || loading) return;
    let active = true;
    queueMicrotask(async () => {
      if (!active) return;
      setLoading(true);
      try {
        const res = isNamespaced && namespace
          ? await k8sResourcesApi.listEvents(clusterId, namespace, { involved_kind: kind, involved_name: name, page_size: 50 })
          : await clustersApi.listClusterEvents(clusterId, { involved_kind: kind, involved_name: name, page_size: 50 });
        if (active) {
          setEvents(res.items ?? []);
          setLoaded(true);
        }
      } catch {
        if (active) {
          setEvents([]);
          setLoaded(true);
        }
      } finally {
        if (active) setLoading(false);
      }
    });
    return () => { active = false; };
  }, [tab, loaded, loading, clusterId, namespace, kind, name, isNamespaced]);

  return (
    <Tabs value={tab} onValueChange={setTab} className="space-y-3">
      <TabsList>
        <TabsTrigger value="summary">{t('k8sResources.detail.tabInfo')}</TabsTrigger>
        <TabsTrigger value="events">{t('workloads.detail.tabEvents', { defaultValue: 'Events' })}</TabsTrigger>
        <TabsTrigger value="yaml">{t('k8sResources.detail.tabYaml')}</TabsTrigger>
      </TabsList>
      <TabsContent value="summary" className="space-y-4">
        {children}
      </TabsContent>
      <TabsContent value="events">
        <EventsListPanel events={events} loading={loading} showInvolvedFilter={false} />
      </TabsContent>
      <TabsContent value="yaml">
        {yamlEditor}
      </TabsContent>
    </Tabs>
  );
}

export default function CRDListPage() {
  const { t, i18n } = useTranslation();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, 'resources.write');
  const canDeleteCRD = can(identity, 'clusters.write');
  const canUseAI = can(identity, 'ai.use');
  const {
    clusters, clustersLoaded, selectedClusterId, setClusterId,
    namespaces, namespacesLoading, selectedNamespace, setNamespace,
  } = useClusterNamespaceContext();

  const [selectedCRD, setSelectedCRD] = useState<CRDItem | null>(null);
  const [selectedVersion, setSelectedVersion] = useState('');
  const [crdSearch, setCrdSearch] = useState('');
  const debouncedCrdSearch = useDebouncedValue(crdSearch, 250);
  const [groupFilter, setGroupFilter] = useState('all');
  const [knownGroups, setKnownGroups] = useState<string[]>([]);
  const [scopeFilter, setScopeFilter] = useState('all');
  const [crdPage, setCrdPage] = useState(1);
  const [crdPageSize, setCrdPageSize] = useState(20);

  const [objSearch, setObjSearch] = useState('');
  const debouncedObjSearch = useDebouncedValue(objSearch, 250);
  const [objPage, setObjPage] = useState(1);
  const [objPageSize, setObjPageSize] = useState(20);
  const [autoRefresh, setAutoRefresh] = useState<AutoRefreshInterval>('off');

  const [inspectCRDTarget, setInspectCRDTarget] = useState<CRDItem | null>(null);
  const [crdDetail, setCrdDetail] = useState<CRDDetail | null>(null);
  const [crdDetailLoading, setCrdDetailLoading] = useState(false);
  const [crdDetailError, setCrdDetailError] = useState<string | null>(null);
  const [deleteCRDTarget, setDeleteCRDTarget] = useState<CRDItem | null>(null);
  const [deletingCRD, setDeletingCRD] = useState(false);

  const [inspectObj, setInspectObj] = useState<CustomObjectItem | null>(null);
  const [topologyTarget, setTopologyTarget] = useState<CustomObjectItem | null>(null);
  const [logPodTarget, setLogPodTarget] = useState<{ name: string; namespace: string } | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<CustomObjectItem | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [applyOpen, setApplyOpen] = useState(false);

  const handleClusterChange = (id: string) => {
    setClusterId(id);
    setSelectedCRD(null);
    setSelectedVersion('');
    setGroupFilter('all');
    setKnownGroups([]);
    setCrdPage(1);
    setObjPage(1);
  };

  const crdFetcher = useCallback(
    async () => {
      if (!selectedClusterId || selectedCRD) return null;
      const res = await k8sResourcesApi.listCRDs(selectedClusterId, {
        page: crdPage,
        page_size: crdPageSize,
        q: debouncedCrdSearch.trim() || undefined,
        group: groupFilter === 'all' ? undefined : groupFilter,
        scope: scopeFilter === 'all' ? undefined : scopeFilter,
      });
      const items = res.items ?? [];
      if (items.length > 0) {
        setKnownGroups((prev) => {
          const merged = new Set(prev);
          items.forEach((c) => { if (c.group) merged.add(c.group); });
          if (merged.size === prev.length) return prev;
          return Array.from(merged).sort();
        });
      }
      return res;
    },
    [selectedClusterId, selectedCRD, crdPage, crdPageSize, debouncedCrdSearch, groupFilter, scopeFilter],
  );
  const { data: crdData, loading: crdLoading, error: crdError, refetch: refreshCRDs } = useFetchData(crdFetcher, {
    requestKey: `crds:${selectedClusterId}:${selectedCRD ? '1' : '0'}:${crdPage}:${crdPageSize}:${debouncedCrdSearch}:${groupFilter}:${scopeFilter}`,
  });

  // Load full CRD detail when inspecting a CRD definition
  useEffect(() => {
    let active = true;
    queueMicrotask(async () => {
      if (!active) return;
      if (!inspectCRDTarget || !selectedClusterId) {
        setCrdDetail(null);
        setCrdDetailError(null);
        setCrdDetailLoading(false);
        return;
      }
      setCrdDetailLoading(true);
      setCrdDetailError(null);
      try {
        const res = await k8sResourcesApi.getCRD(selectedClusterId, inspectCRDTarget.name);
        if (active) setCrdDetail(res);
      } catch (err) {
        if (active) setCrdDetailError(err instanceof Error ? err.message : t('common.error'));
      } finally {
        if (active) setCrdDetailLoading(false);
      }
    });
    return () => { active = false; };
  }, [inspectCRDTarget, selectedClusterId, t]);

  const isNamespacedCRD = selectedCRD?.scope?.toLowerCase() === 'namespaced';
  const effectiveVersion = selectedVersion || selectedCRD?.preferred_version || '';

  const objFetcher = useCallback(
    () => selectedClusterId && selectedCRD
      ? k8sResourcesApi.listCustomObjects(selectedClusterId, selectedCRD.name, {
          page: objPage,
          page_size: objPageSize,
          namespace: isNamespacedCRD ? selectedNamespace : undefined,
          version: effectiveVersion,
          q: debouncedObjSearch.trim() || undefined,
        })
      : Promise.resolve(null),
    [selectedClusterId, selectedCRD, objPage, objPageSize, isNamespacedCRD, selectedNamespace, effectiveVersion, debouncedObjSearch],
  );
  const { data: objData, loading: objLoading, error: objError, refetch: refreshObjects } = useFetchData(objFetcher, {
    requestKey: `crd-objs:${selectedClusterId}:${selectedCRD?.name ?? ''}:${objPage}:${objPageSize}:${isNamespacedCRD ? selectedNamespace : ''}:${selectedVersion}:${debouncedObjSearch}`,
  });

  const handleOpenCRD = (crd: CRDItem) => {
    setSelectedCRD(crd);
    setSelectedVersion(crd.preferred_version || crd.versions[0] || '');
    setObjSearch('');
    setObjPage(1);
  };

  const crdCols: K8sColumn<CRDItem>[] = [
    {
      header: t('crds.columns.kind'), headClassName: 'w-[22%]', sortKey: 'kind',
      render: (crd) => (
        <div className="min-w-0">
          <button type="button" onClick={() => handleOpenCRD(crd)} className="block max-w-full truncate text-left font-medium text-primary hover:underline">{crd.kind}</button>
          <TruncatedText text={crd.name} mono className="text-xs text-muted-foreground" />
        </div>
      ),
    },
    { header: t('crds.columns.group'), headClassName: 'w-[17%]', sortKey: 'group', cellClassName: 'font-mono text-xs', render: (c) => <TruncatedText text={c.group} /> },
    {
      header: t('crds.columns.meta', { defaultValue: 'Plural / Short Names' }), headClassName: 'w-[17%]',
      render: (c) => (
        <div className="space-y-1 text-xs">
          <div className="font-mono text-foreground">{c.plural || '—'}</div>
          {(c.short_names?.length > 0 || c.categories?.length > 0) && (
            <div className="flex flex-wrap gap-1">
              {c.short_names?.map((s) => <Badge key={s} variant="secondary" className="font-mono text-[10px]">{s}</Badge>)}
              {c.categories?.map((cat) => <Badge key={cat} variant="outline" className="text-[10px]">{cat}</Badge>)}
            </div>
          )}
        </div>
      ),
    },
    { header: t('crds.columns.scope'), headClassName: 'w-[9%]', sortKey: 'scope', render: (c) => <Badge variant={c.scope === 'Namespaced' ? 'secondary' : 'outline'}>{c.scope}</Badge> },
    {
      header: t('crds.columns.versions'), headClassName: 'w-[11%]',
      render: (c) => (
        <div className="flex flex-wrap gap-1">
          {c.versions.map((v) => <Badge key={v} variant={v === c.preferred_version ? 'default' : 'outline'} className="font-mono text-[11px]">{v}</Badge>)}
        </div>
      ),
    },
    { header: t('crds.columns.status'), headClassName: 'w-[9%]', render: (c) => <StatusBadge status={c.established ? 'ready' : 'pending'} dot label={c.established ? 'Established' : 'Pending'} /> },
    { header: t('crds.columns.createdAt'), headClassName: 'w-[9%]', sortKey: 'created_at', cellClassName: 'whitespace-nowrap text-xs text-muted-foreground', render: (c) => formatDateTime(c.created_at) },
    {
      header: t('crds.columns.actions'), headClassName: 'w-[6%] pr-4 text-right', cellClassName: 'pr-4 text-right',
      render: (c) => (
        <ActionMenu ariaLabel={t('rbac.moreActions', { name: c.name })}>
          <ActionMenuItem icon={<Eye className="h-4 w-4" />} onClick={() => handleOpenCRD(c)}>{t('crds.actions.viewObjects')}</ActionMenuItem>
          <ActionMenuItem icon={<Info className="h-4 w-4" />} onClick={() => setInspectCRDTarget(c)}>{t('crds.actions.inspectSchema', { defaultValue: 'Schema & YAML' })}</ActionMenuItem>
          {canDeleteCRD && (
            <>
              <ActionMenuSeparator />
              <ActionMenuItem variant="destructive" icon={<Trash2 className="h-4 w-4" />} onClick={() => setDeleteCRDTarget(c)}>
                {t('crds.actions.deleteCrd', { defaultValue: 'Delete CRD' })}
              </ActionMenuItem>
            </>
          )}
        </ActionMenu>
      ),
    },
  ];

  // Dynamic additionalPrinterColumns from selectedCRD (excluding Name / Age duplicates)
  const printerCols = useMemo(
    () => (selectedCRD?.additional_printer_columns ?? []).filter(
      (col) => col.name.toLowerCase() !== 'name' && col.name.toLowerCase() !== 'age',
    ),
    [selectedCRD],
  );

  const diagnoseCustomObject = (o: CustomObjectItem) => {
    if (!selectedClusterId || !selectedCRD) return;
    launchAiPrompt(buildCustomObjectDiagnoseLaunch({
      clusterId: selectedClusterId,
      crdName: selectedCRD.name,
      kind: selectedCRD.kind,
      version: effectiveVersion,
      namespace: o.namespace || undefined,
      objectName: o.name,
      lang: i18n.language,
    }));
  };

  const objCols: K8sColumn<CustomObjectItem>[] = [
    {
      header: t('crds.objectColumns.name'), sortKey: 'name', cellClassName: 'font-mono text-xs font-medium',
      render: (o) => <button type="button" onClick={() => setInspectObj(o)} className="text-left text-primary hover:underline"><TruncatedText text={o.name} className="max-w-[240px]" /></button>,
    },
    ...(isNamespacedCRD ? [{ header: 'Namespace', sortKey: 'namespace', render: (o: CustomObjectItem) => <TruncatedBadge text={o.namespace || '—'} className="max-w-[min(100%,160px)]" /> }] : []),
    { header: t('crds.objectColumns.apiVersion'), cellClassName: 'font-mono text-xs text-muted-foreground', render: (o) => o.api_version },
    { header: t('crds.objectColumns.status'), sortKey: 'status', render: (o) => o.status ? <Badge variant="secondary" className="text-xs">{o.status}</Badge> : <span className="text-xs text-muted-foreground">—</span> },
    ...printerCols.map((pc): K8sColumn<CustomObjectItem> => ({
      header: pc.name,
      sortKey: `pc:${pc.name}`,
      sortValue: (o) => o.printer_columns?.[pc.name] ?? '',
      cellClassName: 'font-mono text-xs text-muted-foreground',
      render: (o) => <TruncatedText text={o.printer_columns?.[pc.name] ?? '—'} className="max-w-[180px]" />,
    })),
    { header: t('crds.objectColumns.createdAt'), sortKey: 'created_at', cellClassName: 'text-xs text-muted-foreground', render: (o) => formatDateTime(o.created_at) },
    {
      header: t('crds.columns.actions'), headClassName: 'text-right', cellClassName: 'pr-4 text-right',
      render: (o) => (
        <ActionMenu ariaLabel={t('rbac.moreActions', { name: o.name })}>
          <ActionMenuItem icon={<Eye className="h-4 w-4" />} onClick={() => setInspectObj(o)}>{t('crds.actions.inspectYaml')}</ActionMenuItem>
          <ActionMenuItem icon={<Network className="h-4 w-4" />} onClick={() => setTopologyTarget(o)}>{t('workloads.detail.tabTopology')}</ActionMenuItem>
          {canUseAI && selectedClusterId && (
            <ActionMenuItem icon={<Sparkles className="h-4 w-4 text-indigo-600 dark:text-indigo-400" />} onClick={() => diagnoseCustomObject(o)}>
              {t('ai.aiDiagnose')}
            </ActionMenuItem>
          )}
          {canWrite && (
            <>
              <ActionMenuSeparator />
              <ActionMenuItem variant="destructive" icon={<Trash2 className="h-4 w-4" />} onClick={() => setDeleteTarget(o)}>{t('crds.actions.delete')}</ActionMenuItem>
            </>
          )}
        </ActionMenu>
      ),
    },
  ];

  const crdItems = crdData?.items ?? [];
  const objItems = objData?.items ?? [];
  const activeRefresh = () => void (selectedCRD ? refreshObjects() : refreshCRDs());

  return (
    <div className="space-y-6">
      <PageHeader
        title={selectedCRD ? `${selectedCRD.kind} (${selectedCRD.name})` : t('crds.title')}
        description={selectedCRD ? t('crds.objectsSubtitle', { group: selectedCRD.group, scope: selectedCRD.scope }) : t('crds.subtitle')}
      >
        {clusters.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <AutoRefreshControl value={autoRefresh} onChange={setAutoRefresh} onRefresh={activeRefresh} disabled={!selectedClusterId} />
            {selectedCRD && isNamespacedCRD ? (
              <ClusterNamespaceSelector
                clusters={clusters} namespaces={namespaces} selectedClusterId={selectedClusterId}
                selectedNamespace={selectedNamespace} namespacesLoading={namespacesLoading}
                onClusterChange={handleClusterChange} onNamespaceChange={(ns) => { setNamespace(ns); setObjPage(1); }}
                onRefresh={() => void refreshObjects()} refreshing={objLoading}
              />
            ) : (
              <ClusterOnlySelector
                clusters={clusters} selectedClusterId={selectedClusterId} onClusterChange={handleClusterChange}
                onRefresh={activeRefresh}
                refreshing={selectedCRD ? objLoading : crdLoading}
                ariaLabel={t('clusters.nav')} showCode={false} width="w-48" triggerClassName="text-xs"
                refreshLabel={t('rbac.refresh')}
              />
            )}
            {selectedCRD && (
              <Button size="sm" variant="outline" onClick={() => setInspectCRDTarget(selectedCRD)}>
                <Info className="mr-1.5 h-4 w-4" />{t('crds.actions.inspectSchema', { defaultValue: 'Schema & YAML' })}
              </Button>
            )}
            {canWrite && selectedClusterId && (
              <Button size="sm" onClick={() => setApplyOpen(true)}><FileCode2 className="mr-1.5 h-4 w-4" />{t('crds.actions.applyYaml')}</Button>
            )}
          </div>
        )}
      </PageHeader>

      {clustersLoaded && clusters.length === 0 ? (
        <NoActiveClusterCard />
      ) : !selectedCRD ? (
        <>
          <ErrorNotice error={crdError} retry={() => void refreshCRDs()} />
          <Card className="shadow-none">
            <CardContent className="space-y-4 pt-6">
              <div className="flex flex-wrap items-center gap-3">
                <SearchInput value={crdSearch} onChange={(v) => { setCrdSearch(v); setCrdPage(1); }} placeholder={t('crds.searchPlaceholder')} className="min-w-[260px] flex-1" />
                <SelectFilter
                  value={groupFilter}
                  onChange={(v) => { setGroupFilter(v); setCrdPage(1); }}
                  ariaLabel={t('crds.columns.group')}
                  width="w-56"
                  options={[
                    { value: 'all', label: t('crds.groupAll', { defaultValue: 'All API Groups' }) },
                    ...knownGroups.map((g) => ({ value: g, label: g })),
                  ]}
                />
                <SelectFilter
                  value={scopeFilter} onChange={(v) => { setScopeFilter(v); setCrdPage(1); }} ariaLabel={t('crds.columns.scope')}
                  options={[{ value: 'all', label: t('crds.scopeAll') }, { value: 'Namespaced', label: 'Namespaced' }, { value: 'Cluster', label: 'Cluster' }]}
                />
              </div>
              <K8sDataTable columns={crdCols} items={crdItems} rowKey={(c) => c.name} loading={crdLoading} minWidth="min-w-[880px] table-fixed" dimOnLoading roundedBorder emptyIcon={<Puzzle className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('crds.emptyTitle')} emptyDescription={t('crds.emptyDescription')} />
              {crdItems.length > 0 && (
                <ServerPaginationBar page={crdPage} pageSize={crdPageSize} total={crdData?.total ?? 0} onPageChange={setCrdPage} onPageSizeChange={(n) => { setCrdPageSize(n); setCrdPage(1); }} className="border-t-0 px-0 pb-0" />
              )}
            </CardContent>
          </Card>
        </>
      ) : (
        <>
          <ErrorNotice error={objError} retry={() => void refreshObjects()} />
          <Card className="shadow-none">
            <CardContent className="space-y-4 pt-6">
              <div className="flex flex-wrap items-center gap-3">
                <Button size="sm" variant="outline" onClick={() => setSelectedCRD(null)}>
                  <ArrowLeft className="mr-1.5 h-4 w-4" />{t('crds.actions.backToCrds')}
                </Button>
                <SearchInput value={objSearch} onChange={(v) => { setObjSearch(v); setObjPage(1); }} placeholder={t('crds.searchObjectsPlaceholder')} className="min-w-[220px] flex-1" />
                {selectedCRD.versions.length > 1 && (
                  <SelectFilter value={selectedVersion} onChange={(v) => { setSelectedVersion(v); setObjPage(1); }} ariaLabel={t('crds.columns.versions')} width="w-36" options={selectedCRD.versions.map((v) => ({ value: v, label: v }))} />
                )}
              </div>
              <K8sDataTable columns={objCols} items={objItems} rowKey={(o) => `${o.namespace ?? ''}:${o.name}`} loading={objLoading} minWidth="" dimOnLoading roundedBorder emptyIcon={<Puzzle className="h-6 w-6 text-muted-foreground" />} emptyTitle={t('crds.emptyObjectsTitle')} emptyDescription={t('crds.emptyObjectsDescription')} />
              {objItems.length > 0 && (
                <ServerPaginationBar page={objPage} pageSize={objPageSize} total={objData?.total ?? 0} onPageChange={setObjPage} onPageSizeChange={(n) => { setObjPageSize(n); setObjPage(1); }} className="border-t-0 px-0 pb-0" />
              )}
            </CardContent>
          </Card>
        </>
      )}

      {/* CRD Definition Detail Drawer (Schema / PrinterColumns / YAML) */}
      <Sheet open={Boolean(inspectCRDTarget)} onOpenChange={(o) => { if (!o) setInspectCRDTarget(null); }}>
        <SheetContent className="w-full overflow-x-hidden overflow-y-auto sm:max-w-3xl">
          <SheetHeader className="pr-8">
            <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
              <span>CRD · {inspectCRDTarget?.name}</span>
            </SheetTitle>
            <SheetDescription className="font-mono text-xs">
              {inspectCRDTarget ? `${inspectCRDTarget.group} · ${inspectCRDTarget.scope} · ${inspectCRDTarget.plural}` : ''}
            </SheetDescription>
          </SheetHeader>
          {crdDetailLoading ? (
            <div className="py-14 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
          ) : crdDetailError ? (
            <div className="mt-4 rounded-lg border border-destructive/30 bg-destructive/5 px-4 py-3 text-sm text-destructive">{crdDetailError}</div>
          ) : crdDetail && (
            <Tabs defaultValue="schema" className="mt-4 space-y-4">
              <TabsList>
                <TabsTrigger value="schema">{t('crds.detail.tabSchema', { defaultValue: 'OpenAPI Schema' })}</TabsTrigger>
                <TabsTrigger value="columns">{t('crds.detail.tabColumns', { defaultValue: 'Printer Columns' })}</TabsTrigger>
                <TabsTrigger value="yaml">{t('k8sResources.detail.tabYaml')}</TabsTrigger>
              </TabsList>
              <TabsContent value="schema" className="space-y-4">
                <dl className="grid gap-3 rounded-lg border bg-muted/20 p-3.5 text-xs sm:grid-cols-3">
                  <div><dt className="text-muted-foreground">Plural</dt><dd className="mt-1 font-mono font-medium">{crdDetail.plural}</dd></div>
                  <div><dt className="text-muted-foreground">Short Names</dt><dd className="mt-1 font-mono">{crdDetail.short_names?.join(', ') || '—'}</dd></div>
                  <div><dt className="text-muted-foreground">Categories</dt><dd className="mt-1 font-mono">{crdDetail.categories?.join(', ') || '—'}</dd></div>
                </dl>
                {crdDetail.openapi_v3_schema ? (
                  <div className="max-h-[480px] overflow-auto rounded-lg border p-3">
                    <OpenApiSchemaTree name={crdDetail.kind} schema={crdDetail.openapi_v3_schema} />
                  </div>
                ) : (
                  <p className="rounded-lg border py-6 text-center text-xs text-muted-foreground">
                    {t('crds.detail.noSchema', { defaultValue: 'No OpenAPIV3Schema published for this CRD version.' })}
                  </p>
                )}
              </TabsContent>
              <TabsContent value="columns" className="space-y-2">
                {!crdDetail.additional_printer_columns?.length ? (
                  <p className="rounded-lg border py-6 text-center text-xs text-muted-foreground">
                    {t('crds.detail.noPrinterColumns', { defaultValue: 'No additionalPrinterColumns defined.' })}
                  </p>
                ) : (
                  <div className="divide-y rounded-lg border text-xs">
                    {crdDetail.additional_printer_columns.map((col, idx) => (
                      <div key={`${col.name}-${idx}`} className="grid gap-2 px-3 py-2.5 sm:grid-cols-4">
                        <div className="font-mono font-semibold">{col.name}</div>
                        <div className="font-mono text-muted-foreground">{col.type}</div>
                        <div className="font-mono sm:col-span-2 break-all">{col.json_path}</div>
                      </div>
                    ))}
                  </div>
                )}
              </TabsContent>
              <TabsContent value="yaml">
                <LineNumberedYamlEditor value={crdDetail.yaml} readOnly minHeight={480} ariaLabel={t('yamlEditor.editorAriaLabel', { defaultValue: 'YAML Editor' })} />
              </TabsContent>
            </Tabs>
          )}
        </SheetContent>
      </Sheet>

      <YamlDetailSheet<CustomObjectDetail>
        open={Boolean(inspectObj && selectedCRD)}
        loadKey={inspectObj && selectedCRD ? `${selectedClusterId}:${selectedCRD.name}:${selectedVersion}:${inspectObj.namespace ?? ''}:${inspectObj.name}` : ''}
        title={
          <>
            <span>{inspectObj?.name}</span>
            {inspectObj?.namespace && <Badge variant="outline" className="font-mono text-xs">{inspectObj.namespace}</Badge>}
            {selectedCRD && <Badge variant="secondary" className="font-mono text-xs">{selectedCRD.kind}</Badge>}
          </>
        }
        description={selectedCRD ? `${selectedCRD.group}/${effectiveVersion}` : ''}
        resourceLabel={inspectObj ? `${selectedCRD?.kind ?? 'CR'}/${inspectObj.name}` : undefined}
        canWrite={canWrite}
        renderInspectActions={inspectObj ? () => (
          <QuickActionButton tone="cyan" onClick={() => setTopologyTarget(inspectObj)}>
            <Network className="mr-1.5 h-3.5 w-3.5" />
            {t('workloads.detail.tabTopology')}
          </QuickActionButton>
        ) : undefined}
        onDiagnose={canUseAI && selectedClusterId && inspectObj && selectedCRD ? () => diagnoseCustomObject(inspectObj) : undefined}
        successMessage={inspectObj ? t('crds.toast.updated', { name: inspectObj.name }) : undefined}
        load={() => k8sResourcesApi.getCustomObject(selectedClusterId, selectedCRD?.name ?? '', inspectObj?.name ?? '', { namespace: inspectObj?.namespace || undefined, version: selectedVersion || undefined })}
        save={(nextYaml) => k8sResourcesApi.applyCustomObjectYAML(selectedClusterId, selectedCRD?.name ?? '', inspectObj?.name ?? '', nextYaml, { namespace: inspectObj?.namespace || undefined, version: selectedVersion || undefined })}
        onDryRun={canWrite && inspectObj && selectedCRD ? async (nextYaml) => {
          await k8sResourcesApi.applyCustomObjectYAML(selectedClusterId, selectedCRD.name, inspectObj.name, nextYaml, { namespace: inspectObj.namespace || undefined, version: selectedVersion || undefined }, true);
          return t('yamlEditor.dryRunSuccess', { defaultValue: 'Dry-run validation passed without errors.' });
        } : undefined}
        renderBody={(d, yamlEditor) => (
          <CustomObjectSummaryWithEvents
            clusterId={selectedClusterId}
            namespace={d.namespace}
            kind={selectedCRD?.kind ?? d.kind}
            name={d.name}
            isNamespaced={Boolean(isNamespacedCRD)}
            yamlEditor={yamlEditor}
          >
            <div className="grid grid-cols-2 gap-3 rounded-lg border bg-muted/20 p-3 text-xs sm:grid-cols-3">
              <div><div className="text-muted-foreground">{t('crds.objectColumns.apiVersion')}</div><div className="mt-1 font-mono font-medium">{d.api_version}</div></div>
              <div><div className="text-muted-foreground">{t('crds.objectColumns.status')}</div><div className="mt-1 font-medium">{d.status || '—'}</div></div>
              <div><div className="text-muted-foreground">{t('crds.objectColumns.createdAt')}</div><div className="mt-1">{formatDateTime(d.created_at)}</div></div>
            </div>

            {d.printer_columns && Object.keys(d.printer_columns).length > 0 && (
              <div className="grid grid-cols-2 gap-3 rounded-lg border p-3 text-xs sm:grid-cols-3">
                {Object.entries(d.printer_columns).map(([k, v]) => (
                  <div key={k} className="min-w-0">
                    <div className="text-muted-foreground">{k}</div>
                    <div className="mt-0.5 break-all whitespace-pre-wrap font-mono">{v || '—'}</div>
                  </div>
                ))}
              </div>
            )}

            {d.conditions && d.conditions.length > 0 && (
              <div className="space-y-1.5">
                <div className="text-xs font-semibold text-muted-foreground">{t('workloads.detail.conditions', { defaultValue: 'Conditions' })}</div>
                <div className="divide-y rounded-lg border text-xs">
                  {d.conditions.map((c, idx) => (
                    <div key={`${c.type}-${idx}`} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                      <span className="font-mono font-semibold">{c.type}</span>
                      <div className="flex items-center gap-2">
                        {c.message && <span className="text-muted-foreground">{c.message}</span>}
                        <Badge variant="outline" className="text-[10px]">{c.status}</Badge>
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}

            <div className="space-y-1.5">
              <div className="text-xs font-semibold text-muted-foreground">{t('namespaces.columns.labels')}</div>
              <div className="flex flex-wrap gap-1.5">
                {Object.keys(d.labels ?? {}).length === 0 ? <span className="text-xs text-muted-foreground">—</span> : Object.entries(d.labels).map(([k, v]) => (
                  <Badge key={k} variant="secondary" className="h-auto max-w-full py-0.5 break-all whitespace-normal font-mono text-[11px]">{k}={v}</Badge>
                ))}
              </div>
            </div>

            <div className="space-y-1.5">
              <div className="text-xs font-semibold text-muted-foreground">{t('namespaces.detail.annotations')}</div>
              <div className="flex flex-wrap gap-1.5">
                {Object.keys(d.annotations ?? {}).length === 0 ? <span className="text-xs text-muted-foreground">—</span> : Object.entries(d.annotations).map(([k, v]) => (
                  <Badge key={k} variant="outline" className="h-auto max-w-full py-0.5 break-all whitespace-normal font-mono text-[11px]">{k}={v}</Badge>
                ))}
              </div>
            </div>
          </CustomObjectSummaryWithEvents>
        )}
        onOpenChange={(o) => { if (!o) setInspectObj(null); }}
        onSaved={() => void refreshObjects()}
      />

      <TopologyDialog
        open={Boolean(topologyTarget && selectedCRD)}
        clusterId={selectedClusterId}
        namespace={topologyTarget?.namespace}
        titleSuffix={`${selectedCRD?.kind ?? ''} / ${topologyTarget?.name ?? ''}`}
        customObject={topologyTarget && selectedCRD ? { crdName: selectedCRD.name, version: effectiveVersion, objectName: topologyTarget.name } : undefined}
        onClose={() => setTopologyTarget(null)}
        onInspectPod={(podName, podNs) => setLogPodTarget({ name: podName, namespace: podNs || topologyTarget?.namespace || 'default' })}
      />

      <PodDetailSheet open={Boolean(logPodTarget)} clusterId={selectedClusterId} namespace={logPodTarget?.namespace ?? ''} podName={logPodTarget?.name ?? ''} initialTab="logs" onOpenChange={(o) => { if (!o) setLogPodTarget(null); }} />

      <ConfirmDeleteDialog
        open={Boolean(deleteTarget)}
        title={t('crds.deleteDialog.title')}
        description={t('crds.deleteDialog.description', { kind: selectedCRD?.kind ?? '', name: deleteTarget?.name ?? '' })}
        confirmLabel={deleting ? t('crds.actions.deleting') : t('crds.actions.delete')}
        busy={deleting}
        onClose={() => setDeleteTarget(null)}
        onConfirm={async () => {
          if (!selectedClusterId || !selectedCRD || !deleteTarget) return;
          setDeleting(true);
          try {
            await k8sResourcesApi.deleteCustomObject(selectedClusterId, selectedCRD.name, deleteTarget.name, { namespace: deleteTarget.namespace || undefined, version: effectiveVersion });
            toast.success(t('crds.toast.deleted', { name: deleteTarget.name }));
            if (inspectObj?.name === deleteTarget.name && inspectObj?.namespace === deleteTarget.namespace) {
              setInspectObj(null);
            }
            setDeleteTarget(null);
            void refreshObjects();
          } catch (err) {
            toast.error(err instanceof Error ? err.message : t('common.error'));
          } finally {
            setDeleting(false);
          }
        }}
      />

      <ConfirmDeleteDialog
        open={Boolean(deleteCRDTarget)}
        title={t('crds.deleteCrdDialog.title', { defaultValue: 'Delete CustomResourceDefinition' })}
        description={t('crds.deleteCrdDialog.description', { defaultValue: 'Deleting CRD "{{name}}" will remove all associated custom resource instances on the cluster!', name: deleteCRDTarget?.name ?? '' })}
        confirmLabel={deletingCRD ? t('crds.actions.deleting') : t('crds.actions.deleteCrd', { defaultValue: 'Delete CRD' })}
        busy={deletingCRD}
        onClose={() => setDeleteCRDTarget(null)}
        onConfirm={async () => {
          if (!selectedClusterId || !deleteCRDTarget) return;
          setDeletingCRD(true);
          try {
            await k8sResourcesApi.deleteCRD(selectedClusterId, deleteCRDTarget.name);
            toast.success(t('crds.toast.deleted', { name: deleteCRDTarget.name }));
            setDeleteCRDTarget(null);
            setInspectCRDTarget(null);
            if (selectedCRD?.name === deleteCRDTarget.name) setSelectedCRD(null);
            void refreshCRDs();
          } catch (err) {
            toast.error(err instanceof Error ? err.message : t('common.error'));
          } finally {
            setDeletingCRD(false);
          }
        }}
      />

      <ApplyYamlDialog open={applyOpen} clusterId={selectedClusterId} defaultNamespace={selectedNamespace} onOpenChange={setApplyOpen} onApplied={() => void (selectedCRD ? refreshObjects() : refreshCRDs())} />
    </div>
  );
}
