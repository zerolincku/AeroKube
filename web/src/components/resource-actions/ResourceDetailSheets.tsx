import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Copy, Eye, EyeOff, LockKeyhole, Pencil, Plus, Save, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import { k8sResourcesApi, type ConfigMapDetail, type SecretDetail, type SecretRevealEntry, type ServiceDetail } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { formatDateTime } from '@/lib/format';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { StatusBadge } from '@/components/ui/status-badge';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { YamlEditorWithDiff } from './YamlEditorWithDiff';

export type InspectResourceTarget =
  | { kind: 'service'; name: string; namespace: string }
  | { kind: 'configmap'; name: string; namespace: string }
  | { kind: 'secret'; name: string; namespace: string };

const TITLE_KEYS = {
  service: 'k8sResources.detail.serviceTitle',
  configmap: 'k8sResources.detail.configMapTitle',
  secret: 'k8sResources.detail.secretTitle',
} as const;

function KvEditor({
  rows, setRows, saving, textareaRows = 3, onCancel, onSave,
}: {
  rows: Array<{ key: string; value: string }>;
  setRows: React.Dispatch<React.SetStateAction<Array<{ key: string; value: string }>>>;
  saving: boolean; textareaRows?: number; onCancel: () => void; onSave: () => Promise<void>;
}) {
  const { t } = useTranslation();
  return (
    <div className="space-y-3 rounded-lg border p-3">
      {rows.map((row, idx) => (
        <div key={idx} className="space-y-1.5 rounded border bg-muted/20 p-2.5">
          <div className="flex items-center gap-2">
            <Input value={row.key} onChange={(e) => setRows((p) => p.map((it, i) => i === idx ? { ...it, key: e.target.value } : it))} placeholder="Key" className="h-8 font-mono text-xs" />
            <Button type="button" variant="ghost" size="icon" className="h-8 w-8 shrink-0 text-destructive" onClick={() => setRows((p) => p.filter((_, i) => i !== idx))}>
              <Trash2 className="h-3.5 w-3.5" />
            </Button>
          </div>
          <textarea value={row.value} onChange={(e) => setRows((p) => p.map((it, i) => i === idx ? { ...it, value: e.target.value } : it))} rows={textareaRows} placeholder="Value" className="w-full resize-y rounded border bg-background p-2 font-mono text-xs" />
        </div>
      ))}
      <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
        <Button type="button" size="sm" variant="outline" onClick={() => setRows((p) => [...p, { key: '', value: '' }])}><Plus className="mr-1.5 h-3.5 w-3.5" />{t('k8sResources.detail.addEntry')}</Button>
        <div className="flex items-center gap-2">
          <Button type="button" size="sm" variant="outline" disabled={saving} onClick={onCancel}>{t('common.actions.cancel')}</Button>
          <Button type="button" size="sm" disabled={saving} onClick={() => void onSave()}><Save className="mr-1.5 h-3.5 w-3.5" />{t('common.actions.saveChanges')}</Button>
        </div>
      </div>
    </div>
  );
}

export function ResourceDetailSheet({
  open, clusterId, target, canRevealSecret, onOpenChange, onUpdated,
}: {
  open: boolean; clusterId: string; target: InspectResourceTarget | null; canRevealSecret: boolean;
  onOpenChange: (open: boolean) => void; onUpdated?: () => void;
}) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-3xl">
        {open && clusterId && target && (
          <ResourceDetailBody clusterId={clusterId} namespace={target.namespace} target={target} canRevealSecret={canRevealSecret} onUpdated={onUpdated} />
        )}
      </SheetContent>
    </Sheet>
  );
}

function ResourceDetailBody({
  clusterId, namespace, target, canRevealSecret, onUpdated,
}: { clusterId: string; namespace: string; target: InspectResourceTarget; canRevealSecret: boolean; onUpdated?: () => void }) {
  const { t } = useTranslation();
  const canWrite = can(useStore((s) => s.identity), target.kind === 'secret' ? 'resources.secrets.write' : 'resources.write');
  const [service, setService] = useState<ServiceDetail | null>(null);
  const [configMap, setConfigMap] = useState<ConfigMapDetail | null>(null);
  const [secret, setSecret] = useState<SecretDetail | null>(null);
  const [revealedEntries, setRevealedEntries] = useState<Record<string, SecretRevealEntry>>({});
  const [revealedAll, setRevealedAll] = useState(false);
  const [revealing, setRevealing] = useState(false);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [editingKV, setEditingKV] = useState(false);
  const [kvRows, setKvRows] = useState<Array<{ key: string; value: string }>>([]);
  const [savingKV, setSavingKV] = useState(false);

  useEffect(() => {
    let active = true;
    queueMicrotask(async () => {
      if (!active) return;
      setLoading(true); setLoadError(null); setRevealedAll(false); setRevealedEntries({}); setService(null); setConfigMap(null); setSecret(null);
      try {
        if (target.kind === 'service') { const r = await k8sResourcesApi.getService(clusterId, namespace, target.name); if (active) setService(r); }
        else if (target.kind === 'configmap') { const r = await k8sResourcesApi.getConfigMap(clusterId, namespace, target.name); if (active) setConfigMap(r); }
        else { const r = await k8sResourcesApi.getSecretMasked(clusterId, namespace, target.name); if (active) setSecret(r); }
      } catch (err) {
        if (active) setLoadError(err instanceof Error ? err.message : t('common.error'));
      } finally { if (active) setLoading(false); }
    });
    return () => { active = false; };
  }, [clusterId, namespace, target, t]);

  const fetchRevealed = async () => {
    if (!secret) return null;
    setRevealing(true);
    try {
      const res = await k8sResourcesApi.revealSecret(clusterId, namespace, secret.name);
      const map = Object.fromEntries(res.entries.map((e) => [e.key, e]));
      setRevealedEntries(map); setRevealedAll(true);
      return map;
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
      return null;
    } finally { setRevealing(false); }
  };

  const saveKv = async () => {
    setSavingKV(true);
    try {
      const payload: Record<string, string> = {};
      kvRows.forEach((r) => { if (r.key.trim()) payload[r.key.trim()] = r.value; });
      if (target.kind === 'configmap' && configMap) {
        setConfigMap(await k8sResourcesApi.updateConfigMapData(clusterId, namespace, configMap.name, payload));
      } else if (target.kind === 'secret' && secret) {
        setSecret(await k8sResourcesApi.updateSecretData(clusterId, namespace, secret.name, payload));
        setRevealedAll(false); setRevealedEntries({});
      }
      setEditingKV(false);
      toast.success(t('k8sResources.detail.dataSaved'));
      onUpdated?.();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally { setSavingKV(false); }
  };

  const copyValue = async (v: string) => { await navigator.clipboard.writeText(v); toast.success(t('k8sResources.detail.copied')); };
  const title = t(TITLE_KEYS[target.kind], { name: target.name });
  const yamlContent = target.kind === 'service' ? service?.yaml : target.kind === 'configmap' ? configMap?.yaml : secret?.yaml;

  return (
    <>
      <SheetHeader>
        <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
          <span>{title}</span>
          {target.kind === 'secret' && (
            <Badge variant={revealedAll ? 'secondary' : 'outline'} className="gap-1 font-sans text-xs">
              <LockKeyhole className="size-3" />{t(revealedAll ? 'k8sResources.detail.revealedBadge' : 'k8sResources.detail.maskedBadge')}
            </Badge>
          )}
        </SheetTitle>
        <SheetDescription className="sr-only">{title}</SheetDescription>
      </SheetHeader>

      {loading ? (
        <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
      ) : loadError ? (
        <div className="mt-4 rounded-lg border border-destructive/30 bg-destructive/5 px-4 py-3 text-sm text-destructive">{loadError}</div>
      ) : (
        <Tabs defaultValue="info" className="space-y-4">
          <TabsList>
            <TabsTrigger value="info">{t('k8sResources.detail.tabInfo')}</TabsTrigger>
            <TabsTrigger value="yaml">{t('k8sResources.detail.tabYaml')}</TabsTrigger>
          </TabsList>

          <TabsContent value="info" className="space-y-5">
            {target.kind === 'service' && service && (
              <>
                <dl className="grid gap-3 rounded-lg border p-4 text-sm sm:grid-cols-2">
                  {[
                    [t('k8sResources.serviceColumns.type'), service.type || 'ClusterIP', 'font-medium'],
                    [t('k8sResources.serviceColumns.clusterIP'), service.cluster_ip || 'None', 'font-medium'],
                    [t('k8sResources.detail.sessionAffinity'), service.session_affinity || 'None', 'text-xs'],
                    [t('k8sResources.serviceColumns.createdAt'), formatDateTime(service.created_at), 'text-xs'],
                  ].map(([k, v, cls]) => (
                    <div key={k}><dt className="text-xs text-muted-foreground">{k}</dt><dd className={`mt-1 font-mono ${cls}`}>{v}</dd></div>
                  ))}
                </dl>
                <div className="space-y-2.5">
                  <h3 className="text-sm font-semibold">{t('k8sResources.detail.endpoints', { count: service.endpoints.length })}</h3>
                  {service.endpoints.length === 0 ? (
                    <p className="rounded-lg border py-6 text-center text-xs text-muted-foreground">{t('k8sResources.detail.noEndpoints')}</p>
                  ) : (
                    <div className="divide-y rounded-lg border text-xs">
                      {service.endpoints.map((ep, idx) => (
                        <div key={`${ep.ip}-${idx}`} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                          <div className="flex items-center gap-2 font-mono"><span className="font-semibold">{ep.ip}</span>{ep.pod_name && <span className="text-muted-foreground">({ep.pod_name})</span>}</div>
                          <div className="flex items-center gap-2">
                            {ep.node_name && <span className="font-mono text-muted-foreground">{ep.node_name}</span>}
                            <StatusBadge status={ep.ready ? 'ready' : 'notready'} dot label={t(ep.ready ? 'k8sResources.detail.endpointReady' : 'k8sResources.detail.endpointNotReady')} />
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              </>
            )}

            {target.kind === 'configmap' && configMap && (
              <div className="space-y-3">
                <div className="flex items-center justify-between gap-2">
                  <h3 className="text-sm font-semibold">{t('k8sResources.detail.kvTitle', { count: configMap.data_count })}</h3>
                  {canWrite && !editingKV && (
                    <Button size="sm" variant="outline" onClick={() => { setKvRows(Object.entries(configMap.data).map(([key, value]) => ({ key, value }))); setEditingKV(true); }}>
                      <Pencil className="mr-1.5 h-3.5 w-3.5" />{t('k8sResources.detail.editData')}
                    </Button>
                  )}
                </div>
                {editingKV ? (
                  <KvEditor rows={kvRows} setRows={setKvRows} saving={savingKV} onCancel={() => setEditingKV(false)} onSave={saveKv} />
                ) : Object.keys(configMap.data).length === 0 ? (
                  <p className="rounded-lg border py-6 text-center text-xs text-muted-foreground">{t('k8sResources.detail.noData')}</p>
                ) : (
                  <div className="space-y-2.5">
                    {Object.entries(configMap.data).map(([k, v]) => (
                      <div key={k} className="rounded-lg border p-3 text-xs">
                        <div className="mb-1.5 flex items-center justify-between gap-2">
                          <span className="font-mono font-semibold text-foreground">{k}</span>
                          <Button size="sm" variant="ghost" className="h-6 px-2 text-[11px]" onClick={() => void copyValue(v)}><Copy className="mr-1 h-3 w-3" />{t('k8sResources.detail.copyValue')}</Button>
                        </div>
                        <pre className="max-h-48 overflow-auto overscroll-contain rounded bg-muted/40 p-2 font-mono text-[11px] whitespace-pre-wrap break-all">{v}</pre>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}

            {target.kind === 'secret' && secret && (
              <div className="space-y-4">
                <div className="flex flex-col gap-3 rounded-lg border border-amber-500/35 bg-amber-500/5 p-3.5 text-xs sm:flex-row sm:items-center sm:justify-between">
                  <p className="leading-relaxed text-foreground/85">{t(canRevealSecret ? 'k8sResources.detail.secretMaskedBanner' : 'k8sResources.detail.secretNoRevealPerm')}</p>
                  <div className="flex shrink-0 items-center gap-2">
                    {canRevealSecret && secret.keys.length > 0 && !editingKV && (
                      <Button size="sm" variant={revealedAll ? 'outline' : 'default'} disabled={revealing} onClick={() => { if (revealedAll) { setRevealedAll(false); setRevealedEntries({}); } else void fetchRevealed(); }}>
                        {revealedAll ? <><EyeOff className="mr-1.5 h-3.5 w-3.5" />{t('k8sResources.detail.hideBtn')}</> : <><Eye className="mr-1.5 h-3.5 w-3.5" />{t('k8sResources.detail.revealBtn')}</>}
                      </Button>
                    )}
                    {canWrite && canRevealSecret && !editingKV && (
                      <Button
                        size="sm" variant="outline" disabled={revealing}
                        onClick={async () => {
                          const entries = !revealedAll && secret.keys.length > 0 ? await fetchRevealed() : revealedEntries;
                          if (!entries) return;
                          setKvRows(secret.keys.map((k) => ({ key: k, value: entries[k]?.binary ? '' : entries[k]?.value ?? '' })));
                          setEditingKV(true);
                        }}
                      >
                        <Pencil className="mr-1.5 h-3.5 w-3.5" />{t('k8sResources.detail.editData')}
                      </Button>
                    )}
                  </div>
                </div>
                {editingKV ? (
                  <KvEditor rows={kvRows} setRows={setKvRows} saving={savingKV} textareaRows={2} onCancel={() => setEditingKV(false)} onSave={saveKv} />
                ) : secret.keys.length === 0 ? (
                  <p className="rounded-lg border py-6 text-center text-xs text-muted-foreground">{t('k8sResources.detail.noData')}</p>
                ) : (
                  <div className="space-y-2.5">
                    {secret.keys.map((key) => {
                      const entry = revealedEntries[key];
                      const isRev = Boolean(revealedAll && entry);
                      return (
                        <div key={key} className="rounded-lg border p-3 text-xs">
                          <div className="mb-1.5 flex items-center justify-between gap-2">
                            <span className="font-mono font-semibold">{key}</span>
                            {isRev && !entry.binary && <Button size="sm" variant="ghost" className="h-6 px-2 text-[11px]" onClick={() => void copyValue(entry.value)}><Copy className="mr-1 h-3 w-3" />{t('k8sResources.detail.copyValue')}</Button>}
                          </div>
                          <pre className="max-h-40 overflow-auto overscroll-contain rounded bg-muted/40 p-2 font-mono text-[11px] whitespace-pre-wrap break-all">
                            {isRev ? (entry.binary ? `${t('k8sResources.detail.binaryValue')} · ${entry.value}` : entry.value) : '••••••••••••••••••••••••'}
                          </pre>
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            )}
          </TabsContent>

          <TabsContent value="yaml" className="space-y-3">
            <YamlEditorWithDiff
              key={`${target.kind}:${namespace}:${target.name}:${(yamlContent || '').length}`}
              yaml={yamlContent || ''} canEdit={canWrite} resourceLabel={`${target.kind}/${target.name}`}
              onSave={async (nextYaml) => {
                try {
                  if (target.kind === 'service') setService(await k8sResourcesApi.applyServiceYAML(clusterId, namespace, target.name, nextYaml));
                  else if (target.kind === 'configmap') setConfigMap(await k8sResourcesApi.applyConfigMapYAML(clusterId, namespace, target.name, nextYaml));
                  else { setSecret(await k8sResourcesApi.applySecretYAML(clusterId, namespace, target.name, nextYaml)); setRevealedAll(false); setRevealedEntries({}); }
                  toast.success(t('workloads.detail.yamlApplied', { name: target.name }));
                  onUpdated?.();
                } catch (err) { toast.error(err instanceof Error ? err.message : t('common.error')); throw err; }
              }}
            />
          </TabsContent>
        </Tabs>
      )}
    </>
  );
}
