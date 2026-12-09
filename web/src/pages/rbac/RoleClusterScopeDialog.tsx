import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Loader2, Plus, ShieldCheck, Trash2 } from 'lucide-react';
import { can, rbac, type Entry, type RoleClusterScopeAccessLevel, type RoleClusterScopeRuleInput } from '@/api/modules/rbac';
import { clustersApi, type Cluster } from '@/api/modules/clusters';
import { namespacesApi } from '@/api/modules/namespaces';
import { useStore } from '@/store/useStore';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { ErrorNotice, Modal } from '@/components/rbac/shared';

interface DraftScopeRule extends RoleClusterScopeRuleInput {
  cluster_code?: string;
  cluster_name?: string;
}

const ALL_NS = '*';
const CUSTOM_NS = '__custom__';

export function RoleClusterScopeDialog({ role, close, saved }: { role: Entry; close: () => void; saved?: () => void }) {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const isSuperAdmin = role.code === 'superadmin';
  const writable = can(identity, 'rbac.roles.write') && !isSuperAdmin;

  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<unknown>();
  const [clusters, setClusters] = useState<Cluster[]>([]);
  const [rules, setRules] = useState<DraftScopeRule[]>([]);
  const [selectedClusterId, setSelectedClusterId] = useState('');
  const [selectedNamespace, setSelectedNamespace] = useState(ALL_NS);
  const [customNamespace, setCustomNamespace] = useState('');
  const [selectedLevel, setSelectedLevel] = useState<RoleClusterScopeAccessLevel>('read');
  const [nsByCluster, setNsByCluster] = useState<Record<string, string[]>>({});
  const nsLoading = Boolean(selectedClusterId && !(selectedClusterId in nsByCluster));
  const clusterMap = useMemo(() => new Map(clusters.map((c) => [c.id, c])), [clusters]);

  useEffect(() => {
    let cancelled = false;
    Promise.all([
      rbac.roleClusterScopes(role.id),
      clustersApi.list({ page: 1, page_size: 100 }).catch(() => ({ items: [] as Cluster[] })),
    ])
      .then(([scopeRes, clusterRes]) => {
        if (cancelled) return;
        const items = clusterRes.items ?? [];
        setClusters(items);
        setRules((scopeRes.items ?? []).map((item) => ({
          cluster_id: item.cluster_id, cluster_code: item.cluster_code, cluster_name: item.cluster_name,
          namespace: item.namespace || ALL_NS, access_level: item.access_level,
        })));
        if (items.length > 0) setSelectedClusterId(items[0].id);
      })
      .catch((err) => { if (!cancelled) setError(err); })
      .finally(() => { if (!cancelled) setLoading(false); });
    return () => { cancelled = true; };
  }, [role.id]);

  useEffect(() => {
    if (!selectedClusterId || selectedClusterId in nsByCluster) return;
    let cancelled = false;
    namespacesApi.list(selectedClusterId, { page: 1, page_size: 200 })
      .then((res) => { if (!cancelled) setNsByCluster((p) => ({ ...p, [selectedClusterId]: (res.items ?? []).map((n) => n.name).sort((a, b) => a.localeCompare(b)) })); })
      .catch(() => { if (!cancelled) setNsByCluster((p) => ({ ...p, [selectedClusterId]: [] })); });
    return () => { cancelled = true; };
  }, [selectedClusterId, nsByCluster]);

  const currentNamespaces = selectedClusterId ? (nsByCluster[selectedClusterId] ?? []) : [];

  const handleAddRule = () => {
    if (!selectedClusterId) return;
    const ns = selectedNamespace === CUSTOM_NS ? customNamespace.trim() : selectedNamespace.trim() || ALL_NS;
    if (!ns) return;
    const cluster = clusterMap.get(selectedClusterId);
    const nextRule: DraftScopeRule = { cluster_id: selectedClusterId, cluster_code: cluster?.code, cluster_name: cluster?.name, namespace: ns, access_level: selectedLevel };
    setRules((prev) => {
      const idx = prev.findIndex((item) => item.cluster_id === selectedClusterId && item.namespace === ns);
      return idx >= 0 ? prev.map((it, i) => (i === idx ? nextRule : it)) : [...prev, nextRule];
    });
    if (selectedNamespace === CUSTOM_NS) setCustomNamespace('');
  };

  const handleSave = async () => {
    setSaving(true);
    setError(undefined);
    try {
      await rbac.replaceRoleClusterScopes(role.id, rules.map(({ cluster_id, namespace, access_level }) => ({ cluster_id, namespace, access_level })));
      useStore.getState().addToast({ description: t('rbac.saved'), variant: 'success' });
      saved?.();
      close();
    } catch (err) { setError(err); } finally { setSaving(false); }
  };

  const resolveClusterLabel = (rule: DraftScopeRule) => {
    const c = clusterMap.get(rule.cluster_id);
    const name = c?.name || rule.cluster_name, code = c?.code || rule.cluster_code;
    return name && code ? `${name} (${code})` : name || code || rule.cluster_id;
  };

  return (
    <Modal wide title={t('rbac.dataScopesTitle', { name: role.name })} description={t('rbac.dataScopesDesc')} close={close} busy={saving}>
      <ErrorNotice error={error} />
      {isSuperAdmin ? (
        <div className="flex items-start gap-2.5 rounded-lg border bg-muted/50 p-3.5 text-sm text-muted-foreground">
          <ShieldCheck className="mt-0.5 size-4 shrink-0 text-primary" /><p>{t('rbac.dataScopesSuperadminHint')}</p>
        </div>
      ) : (
        <div className="rounded-lg border bg-muted/40 px-3.5 py-2.5 text-xs text-muted-foreground">
          {rules.length === 0 ? t('rbac.dataScopesUnrestrictedHint') : t('rbac.dataScopesWhitelistHint', { count: rules.length })}
        </div>
      )}

      {loading ? (
        <div className="flex items-center justify-center py-8 text-sm text-muted-foreground">
          <Loader2 className="mr-2 size-4 animate-spin" />{t('common.loading')}
        </div>
      ) : (
        <div className="space-y-4">
          {writable && (
            <div className="rounded-lg border bg-card p-3">
              <p className="mb-2.5 text-xs font-medium text-muted-foreground">{t('rbac.dataScopesAddRule')}</p>
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-12">
                <div className="sm:col-span-4">
                  <Select value={selectedClusterId} onValueChange={(v) => { setSelectedClusterId(v); setSelectedNamespace(ALL_NS); setCustomNamespace(''); }} disabled={clusters.length === 0}>
                    <SelectTrigger className="h-9"><SelectValue placeholder={t('rbac.dataScopesSelectCluster')} /></SelectTrigger>
                    <SelectContent>{clusters.map((c) => <SelectItem key={c.id} value={c.id}>{c.name} ({c.code})</SelectItem>)}</SelectContent>
                  </Select>
                </div>
                <div className="sm:col-span-4">
                  <Select value={selectedNamespace} onValueChange={setSelectedNamespace} disabled={!selectedClusterId}>
                    <SelectTrigger className="h-9"><SelectValue placeholder={t('rbac.dataScopesSelectNamespace')} /></SelectTrigger>
                    <SelectContent>
                      <SelectItem value={ALL_NS}>* ({t('rbac.dataScopesAllNamespaces')})</SelectItem>
                      {currentNamespaces.map((ns) => <SelectItem key={ns} value={ns}>{ns}</SelectItem>)}
                      <SelectItem value={CUSTOM_NS}>{t('rbac.dataScopesCustomNamespace')}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div className="sm:col-span-2">
                  <Select value={selectedLevel} onValueChange={(v) => setSelectedLevel(v as RoleClusterScopeAccessLevel)}>
                    <SelectTrigger className="h-9"><SelectValue /></SelectTrigger>
                    <SelectContent>
                      <SelectItem value="read">{t('rbac.dataScopesRead')}</SelectItem>
                      <SelectItem value="write">{t('rbac.dataScopesWrite')}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div className="sm:col-span-2">
                  <Button type="button" size="sm" className="h-9 w-full" disabled={!selectedClusterId || (selectedNamespace === CUSTOM_NS && !customNamespace.trim())} onClick={handleAddRule}>
                    <Plus className="mr-1 size-4" />{t('rbac.dataScopesAdd')}
                  </Button>
                </div>
              </div>
              {selectedNamespace === CUSTOM_NS && (
                <Input value={customNamespace} onChange={(e) => setCustomNamespace(e.target.value)} placeholder={t('rbac.dataScopesCustomNamespacePlaceholder')} className="mt-2 h-8 text-xs" />
              )}
              {nsLoading && <p className="mt-1.5 text-[11px] text-muted-foreground">{t('rbac.dataScopesLoadingNamespaces')}</p>}
            </div>
          )}

          {rules.length === 0 ? (
            <div className="rounded-lg border border-dashed py-8 text-center text-sm text-muted-foreground">{t('rbac.dataScopesEmpty')}</div>
          ) : (
            <div className="aero-scroll max-h-72 overflow-y-auto rounded-lg border">
              <Table>
                <TableHeader className="sticky top-0 bg-muted/60 text-xs text-muted-foreground backdrop-blur">
                  <TableRow>
                    <TableHead className="h-9 px-3 py-2">{t('rbac.dataScopesCluster')}</TableHead>
                    <TableHead className="h-9 px-3 py-2">{t('rbac.dataScopesNamespace')}</TableHead>
                    <TableHead className="h-9 px-3 py-2">{t('rbac.dataScopesAccessLevel')}</TableHead>
                    {writable && <TableHead className="h-9 w-16 px-3 py-2 text-right" />}
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {rules.map((rule, idx) => (
                    <TableRow key={`${rule.cluster_id}:${rule.namespace}`}>
                      <TableCell className="h-auto px-3 py-2 font-medium">{resolveClusterLabel(rule)}</TableCell>
                      <TableCell className="h-auto px-3 py-2 font-mono text-xs">
                        {rule.namespace === ALL_NS ? <Badge variant="secondary">* ({t('rbac.dataScopesAllNamespaces')})</Badge> : rule.namespace}
                      </TableCell>
                      <TableCell className="h-auto px-3 py-2">
                        {writable ? (
                          <Select value={rule.access_level} onValueChange={(v) => setRules((p) => p.map((it, i) => (i === idx ? { ...it, access_level: v as RoleClusterScopeAccessLevel } : it)))}>
                            <SelectTrigger className="h-7 w-28 text-xs"><SelectValue /></SelectTrigger>
                            <SelectContent>
                              <SelectItem value="read">{t('rbac.dataScopesRead')}</SelectItem>
                              <SelectItem value="write">{t('rbac.dataScopesWrite')}</SelectItem>
                            </SelectContent>
                          </Select>
                        ) : (
                          <Badge variant={rule.access_level === 'write' ? 'default' : 'outline'}>
                            {t(rule.access_level === 'write' ? 'rbac.dataScopesWrite' : 'rbac.dataScopesRead')}
                          </Badge>
                        )}
                      </TableCell>
                      {writable && (
                        <TableCell className="h-auto px-3 py-2 text-right">
                          <Button type="button" size="icon" variant="ghost" className="size-7 text-muted-foreground hover:text-destructive" aria-label={t('rbac.delete')} onClick={() => setRules((p) => p.filter((_, i) => i !== idx))}>
                            <Trash2 className="size-3.5" />
                          </Button>
                        </TableCell>
                      )}
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </div>
      )}

      <div className="flex items-center justify-end gap-2 pt-2">
        <Button type="button" variant="outline" disabled={saving} onClick={close}>{writable ? t('rbac.cancel') : t('common.close')}</Button>
        {writable && (
          <Button type="button" disabled={loading || saving} onClick={handleSave}>
            {saving && <Loader2 className="mr-1.5 size-4 animate-spin" />}{t('rbac.save')}
          </Button>
        )}
      </div>
    </Modal>
  );
}
