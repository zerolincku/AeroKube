import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Check,
  Copy,
  Eye,
  EyeOff,
  LockKeyhole,
  Pencil,
  Plus,
  Save,
  Trash2,
  X,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type ConfigMapDetail,
  type SecretDetail,
  type SecretRevealEntry,
  type ServiceDetail,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { formatDateTime } from '@/lib/format';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { StatusBadge } from '@/components/ui/status-badge';
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';

export type InspectResourceTarget =
  | { kind: 'service'; name: string; namespace: string }
  | { kind: 'configmap'; name: string; namespace: string }
  | { kind: 'secret'; name: string; namespace: string };

export function ResourceDetailSheet({
  open,
  clusterId,
  target,
  canRevealSecret,
  onOpenChange,
  onUpdated,
}: {
  open: boolean;
  clusterId: string;
  target: InspectResourceTarget | null;
  canRevealSecret: boolean;
  onOpenChange: (open: boolean) => void;
  onUpdated?: () => void;
}) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-3xl">
        {open && clusterId && target && (
          <ResourceDetailBody
            clusterId={clusterId}
            namespace={target.namespace}
            target={target}
            canRevealSecret={canRevealSecret}
            onUpdated={onUpdated}
          />
        )}
      </SheetContent>
    </Sheet>
  );
}

function ResourceDetailBody({
  clusterId,
  namespace,
  target,
  canRevealSecret,
  onUpdated,
}: {
  clusterId: string;
  namespace: string;
  target: InspectResourceTarget;
  canRevealSecret: boolean;
  onUpdated?: () => void;
}) {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const canWrite = can(identity, 'workloads.write');
  const [service, setService] = useState<ServiceDetail | null>(null);
  const [configMap, setConfigMap] = useState<ConfigMapDetail | null>(null);
  const [secret, setSecret] = useState<SecretDetail | null>(null);
  const [revealedEntries, setRevealedEntries] = useState<Record<string, SecretRevealEntry>>({});
  const [revealedAll, setRevealedAll] = useState(false);
  const [revealing, setRevealing] = useState(false);
  const [loading, setLoading] = useState(true);
  const [copiedYaml, setCopiedYaml] = useState(false);

  // 可视化 KV 编辑器状态（ConfigMap / Secret）
  const [editingKV, setEditingKV] = useState(false);
  const [kvRows, setKvRows] = useState<Array<{ key: string; value: string }>>([]);
  const [savingKV, setSavingKV] = useState(false);

  // YAML 在线编辑状态
  const [editingYaml, setEditingYaml] = useState(false);
  const [yamlDraft, setYamlDraft] = useState('');
  const [applyingYaml, setApplyingYaml] = useState(false);

  useEffect(() => {
    let active = true;
    const run = async () => {
      setLoading(true);
      setRevealedAll(false);
      setRevealedEntries({});
      setService(null);
      setConfigMap(null);
      setSecret(null);

      try {
        if (target.kind === 'service') {
          const res = await k8sResourcesApi.getService(clusterId, namespace, target.name);
          if (active) setService(res);
        } else if (target.kind === 'configmap') {
          const res = await k8sResourcesApi.getConfigMap(clusterId, namespace, target.name);
          if (active) setConfigMap(res);
        } else {
          const res = await k8sResourcesApi.getSecretMasked(clusterId, namespace, target.name);
          if (active) setSecret(res);
        }
      } finally {
        if (active) setLoading(false);
      }
    };
    queueMicrotask(() => {
      if (active) void run();
    });

    return () => {
      active = false;
    };
  }, [clusterId, namespace, target]);

  const handleToggleReveal = async () => {
    if (!secret) return;
    if (revealedAll) {
      setRevealedAll(false);
      setRevealedEntries({});
      return;
    }
    setRevealing(true);
    try {
      const res = await k8sResourcesApi.revealSecret(clusterId, namespace, secret.name);
      const map: Record<string, SecretRevealEntry> = {};
      res.entries.forEach((entry) => {
        map[entry.key] = entry;
      });
      setRevealedEntries(map);
      setRevealedAll(true);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setRevealing(false);
    }
  };

  const title =
    target.kind === 'service'
      ? t('k8sResources.detail.serviceTitle', { name: target.name })
      : target.kind === 'configmap'
      ? t('k8sResources.detail.configMapTitle', { name: target.name })
      : t('k8sResources.detail.secretTitle', { name: target.name });

  const yamlContent =
    target.kind === 'service'
      ? service?.yaml
      : target.kind === 'configmap'
      ? configMap?.yaml
      : secret?.yaml;

  return (
    <>
      <SheetHeader>
        <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
          <span>{title}</span>
          {target.kind === 'secret' && (
            <Badge variant={revealedAll ? 'secondary' : 'outline'} className="gap-1 text-xs font-sans">
              <LockKeyhole className="size-3" />
              {revealedAll
                ? t('k8sResources.detail.revealedBadge')
                : t('k8sResources.detail.maskedBadge')}
            </Badge>
          )}
        </SheetTitle>
        <SheetDescription className="sr-only">{title}</SheetDescription>
      </SheetHeader>

      {loading ? (
        <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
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
                  <div>
                    <dt className="text-xs text-muted-foreground">{t('k8sResources.serviceColumns.type')}</dt>
                    <dd className="mt-1 font-mono font-medium">{service.type || 'ClusterIP'}</dd>
                  </div>
                  <div>
                    <dt className="text-xs text-muted-foreground">{t('k8sResources.serviceColumns.clusterIP')}</dt>
                    <dd className="mt-1 font-mono font-medium">{service.cluster_ip || 'None'}</dd>
                  </div>
                  <div>
                    <dt className="text-xs text-muted-foreground">{t('k8sResources.detail.sessionAffinity')}</dt>
                    <dd className="mt-1 font-mono text-xs">{service.session_affinity || 'None'}</dd>
                  </div>
                  <div>
                    <dt className="text-xs text-muted-foreground">{t('k8sResources.serviceColumns.createdAt')}</dt>
                    <dd className="mt-1 font-mono text-xs">{formatDateTime(service.created_at)}</dd>
                  </div>
                </dl>

                <div className="space-y-2.5">
                  <h3 className="text-sm font-semibold">
                    {t('k8sResources.detail.endpoints', { count: service.endpoints.length })}
                  </h3>
                  {service.endpoints.length === 0 ? (
                    <p className="rounded-lg border py-6 text-center text-xs text-muted-foreground">
                      {t('k8sResources.detail.noEndpoints')}
                    </p>
                  ) : (
                    <div className="divide-y rounded-lg border text-xs">
                      {service.endpoints.map((ep, idx) => (
                        <div key={`${ep.ip}-${idx}`} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                          <div className="flex items-center gap-2 font-mono">
                            <span className="font-semibold">{ep.ip}</span>
                            {ep.pod_name && <span className="text-muted-foreground">({ep.pod_name})</span>}
                          </div>
                          <div className="flex items-center gap-2">
                            {ep.node_name && <span className="font-mono text-muted-foreground">{ep.node_name}</span>}
                            <StatusBadge
                              status={ep.ready ? 'ready' : 'notready'}
                              dot
                              label={
                                ep.ready
                                  ? t('k8sResources.detail.endpointReady')
                                  : t('k8sResources.detail.endpointNotReady')
                              }
                            />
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
                  <h3 className="text-sm font-semibold">
                    {t('k8sResources.detail.kvTitle', { count: configMap.data_count })}
                  </h3>
                  {canWrite && !editingKV && (
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => {
                        setKvRows(
                          Object.entries(configMap.data).map(([key, value]) => ({ key, value })),
                        );
                        setEditingKV(true);
                      }}
                    >
                      <Pencil className="mr-1.5 h-3.5 w-3.5" />
                      {t('k8sResources.detail.editData')}
                    </Button>
                  )}
                </div>

                {editingKV ? (
                  <div className="space-y-3 rounded-lg border p-3">
                    {kvRows.map((row, idx) => (
                      <div key={idx} className="space-y-1.5 rounded border bg-muted/20 p-2.5">
                        <div className="flex items-center gap-2">
                          <Input
                            value={row.key}
                            onChange={(e) =>
                              setKvRows((prev) =>
                                prev.map((it, i) => (i === idx ? { ...it, key: e.target.value } : it)),
                              )
                            }
                            placeholder="Key"
                            className="h-8 font-mono text-xs"
                          />
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon"
                            className="h-8 w-8 shrink-0 text-destructive"
                            onClick={() => setKvRows((prev) => prev.filter((_, i) => i !== idx))}
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </Button>
                        </div>
                        <textarea
                          value={row.value}
                          onChange={(e) =>
                            setKvRows((prev) =>
                              prev.map((it, i) => (i === idx ? { ...it, value: e.target.value } : it)),
                            )
                          }
                          rows={3}
                          placeholder="Value"
                          className="w-full resize-y rounded border bg-background p-2 font-mono text-xs"
                        />
                      </div>
                    ))}
                    <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => setKvRows((prev) => [...prev, { key: '', value: '' }])}
                      >
                        <Plus className="mr-1.5 h-3.5 w-3.5" />
                        {t('k8sResources.detail.addEntry')}
                      </Button>
                      <div className="flex items-center gap-2">
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          disabled={savingKV}
                          onClick={() => setEditingKV(false)}
                        >
                          {t('common.actions.cancel')}
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          disabled={savingKV}
                          onClick={async () => {
                            setSavingKV(true);
                            try {
                              const payload: Record<string, string> = {};
                              for (const r of kvRows) {
                                const k = r.key.trim();
                                if (k) payload[k] = r.value;
                              }
                              const updated = await k8sResourcesApi.updateConfigMapData(
                                clusterId,
                                namespace,
                                configMap.name,
                                payload,
                              );
                              setConfigMap(updated);
                              setEditingKV(false);
                              toast.success(t('k8sResources.detail.dataSaved'));
                              onUpdated?.();
                            } catch (err) {
                              toast.error(err instanceof Error ? err.message : t('common.error'));
                            } finally {
                              setSavingKV(false);
                            }
                          }}
                        >
                          <Save className="mr-1.5 h-3.5 w-3.5" />
                          {t('common.actions.saveChanges')}
                        </Button>
                      </div>
                    </div>
                  </div>
                ) : Object.keys(configMap.data).length === 0 ? (
                  <p className="rounded-lg border py-6 text-center text-xs text-muted-foreground">
                    {t('k8sResources.detail.noData')}
                  </p>
                ) : (
                  <div className="space-y-2.5">
                    {Object.entries(configMap.data).map(([k, v]) => (
                      <div key={k} className="rounded-lg border p-3 text-xs">
                        <div className="mb-1.5 flex items-center justify-between gap-2">
                          <span className="font-mono font-semibold text-foreground">{k}</span>
                          <Button
                            size="sm"
                            variant="ghost"
                            className="h-6 px-2 text-[11px]"
                            onClick={async () => {
                              await navigator.clipboard.writeText(v);
                              toast.success(t('k8sResources.detail.copied'));
                            }}
                          >
                            <Copy className="mr-1 h-3 w-3" />
                            {t('k8sResources.detail.copyValue')}
                          </Button>
                        </div>
                        <pre className="max-h-48 overflow-auto overscroll-contain rounded bg-muted/40 p-2 font-mono text-[11px] whitespace-pre-wrap break-all">
                          {v}
                        </pre>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}

            {target.kind === 'secret' && secret && (
              <div className="space-y-4">
                <div className="flex flex-col gap-3 rounded-lg border border-amber-500/35 bg-amber-500/5 p-3.5 text-xs sm:flex-row sm:items-center sm:justify-between">
                  <p className="text-foreground/85 leading-relaxed">
                    {canRevealSecret
                      ? t('k8sResources.detail.secretMaskedBanner')
                      : t('k8sResources.detail.secretNoRevealPerm')}
                  </p>
                  <div className="flex shrink-0 items-center gap-2">
                    {canRevealSecret && secret.keys.length > 0 && !editingKV && (
                      <Button
                        size="sm"
                        variant={revealedAll ? 'outline' : 'default'}
                        disabled={revealing}
                        onClick={() => void handleToggleReveal()}
                      >
                        {revealedAll ? (
                          <>
                            <EyeOff className="mr-1.5 h-3.5 w-3.5" />
                            {t('k8sResources.detail.hideBtn')}
                          </>
                        ) : (
                          <>
                            <Eye className="mr-1.5 h-3.5 w-3.5" />
                            {t('k8sResources.detail.revealBtn')}
                          </>
                        )}
                      </Button>
                    )}
                    {canWrite && canRevealSecret && !editingKV && (
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={revealing}
                        onClick={async () => {
                          let entries = revealedEntries;
                          if (!revealedAll && secret.keys.length > 0) {
                            setRevealing(true);
                            try {
                              const res = await k8sResourcesApi.revealSecret(
                                clusterId,
                                namespace,
                                secret.name,
                              );
                              const map: Record<string, SecretRevealEntry> = {};
                              res.entries.forEach((e) => {
                                map[e.key] = e;
                              });
                              entries = map;
                              setRevealedEntries(map);
                              setRevealedAll(true);
                            } catch (err) {
                              toast.error(err instanceof Error ? err.message : t('common.error'));
                              setRevealing(false);
                              return;
                            } finally {
                              setRevealing(false);
                            }
                          }
                          setKvRows(
                            secret.keys.map((k) => ({
                              key: k,
                              value: entries[k]?.binary ? '' : entries[k]?.value ?? '',
                            })),
                          );
                          setEditingKV(true);
                        }}
                      >
                        <Pencil className="mr-1.5 h-3.5 w-3.5" />
                        {t('k8sResources.detail.editData')}
                      </Button>
                    )}
                  </div>
                </div>

                {editingKV ? (
                  <div className="space-y-3 rounded-lg border p-3">
                    {kvRows.map((row, idx) => (
                      <div key={idx} className="space-y-1.5 rounded border bg-muted/20 p-2.5">
                        <div className="flex items-center gap-2">
                          <Input
                            value={row.key}
                            onChange={(e) =>
                              setKvRows((prev) =>
                                prev.map((it, i) => (i === idx ? { ...it, key: e.target.value } : it)),
                              )
                            }
                            placeholder="Key"
                            className="h-8 font-mono text-xs"
                          />
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon"
                            className="h-8 w-8 shrink-0 text-destructive"
                            onClick={() => setKvRows((prev) => prev.filter((_, i) => i !== idx))}
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </Button>
                        </div>
                        <textarea
                          value={row.value}
                          onChange={(e) =>
                            setKvRows((prev) =>
                              prev.map((it, i) => (i === idx ? { ...it, value: e.target.value } : it)),
                            )
                          }
                          rows={2}
                          placeholder="Value"
                          className="w-full resize-y rounded border bg-background p-2 font-mono text-xs"
                        />
                      </div>
                    ))}
                    <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => setKvRows((prev) => [...prev, { key: '', value: '' }])}
                      >
                        <Plus className="mr-1.5 h-3.5 w-3.5" />
                        {t('k8sResources.detail.addEntry')}
                      </Button>
                      <div className="flex items-center gap-2">
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          disabled={savingKV}
                          onClick={() => setEditingKV(false)}
                        >
                          {t('common.actions.cancel')}
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          disabled={savingKV}
                          onClick={async () => {
                            setSavingKV(true);
                            try {
                              const payload: Record<string, string> = {};
                              for (const r of kvRows) {
                                const k = r.key.trim();
                                if (k) payload[k] = r.value;
                              }
                              const updated = await k8sResourcesApi.updateSecretData(
                                clusterId,
                                namespace,
                                secret.name,
                                payload,
                              );
                              setSecret(updated);
                              setRevealedAll(false);
                              setRevealedEntries({});
                              setEditingKV(false);
                              toast.success(t('k8sResources.detail.dataSaved'));
                              onUpdated?.();
                            } catch (err) {
                              toast.error(err instanceof Error ? err.message : t('common.error'));
                            } finally {
                              setSavingKV(false);
                            }
                          }}
                        >
                          <Save className="mr-1.5 h-3.5 w-3.5" />
                          {t('common.actions.saveChanges')}
                        </Button>
                      </div>
                    </div>
                  </div>
                ) : secret.keys.length === 0 ? (
                  <p className="rounded-lg border py-6 text-center text-xs text-muted-foreground">
                    {t('k8sResources.detail.noData')}
                  </p>
                ) : (
                  <div className="space-y-2.5">
                    {secret.keys.map((key) => {
                      const entry = revealedEntries[key];
                      const isRevealed = Boolean(revealedAll && entry);
                      return (
                        <div key={key} className="rounded-lg border p-3 text-xs">
                          <div className="mb-1.5 flex items-center justify-between gap-2">
                            <span className="font-mono font-semibold">{key}</span>
                            {isRevealed && !entry.binary && (
                              <Button
                                size="sm"
                                variant="ghost"
                                className="h-6 px-2 text-[11px]"
                                onClick={async () => {
                                  await navigator.clipboard.writeText(entry.value);
                                  toast.success(t('k8sResources.detail.copied'));
                                }}
                              >
                                <Copy className="mr-1 h-3 w-3" />
                                {t('k8sResources.detail.copyValue')}
                              </Button>
                            )}
                          </div>
                          <pre className="max-h-40 overflow-auto overscroll-contain rounded bg-muted/40 p-2 font-mono text-[11px] whitespace-pre-wrap break-all">
                            {isRevealed
                              ? entry.binary
                                ? `${t('k8sResources.detail.binaryValue')} · ${entry.value}`
                                : entry.value
                              : '••••••••••••••••••••••••'}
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
            <div className="flex flex-wrap justify-end gap-2">
              {!editingYaml ? (
                <>
                  {canWrite && (
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={!yamlContent}
                      onClick={() => {
                        setYamlDraft(yamlContent || '');
                        setEditingYaml(true);
                      }}
                    >
                      <Pencil className="mr-1.5 h-3.5 w-3.5" />
                      {t('workloads.detail.editYaml')}
                    </Button>
                  )}
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={!yamlContent}
                    onClick={async () => {
                      if (!yamlContent) return;
                      await navigator.clipboard.writeText(yamlContent);
                      setCopiedYaml(true);
                      toast.success(t('namespaces.detail.copied'));
                      window.setTimeout(() => setCopiedYaml(false), 1500);
                    }}
                  >
                    {copiedYaml ? <Check className="mr-1.5 h-3.5 w-3.5" /> : <Copy className="mr-1.5 h-3.5 w-3.5" />}
                    {t('namespaces.detail.copyYaml')}
                  </Button>
                </>
              ) : (
                <>
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={applyingYaml}
                    onClick={() => {
                      setEditingYaml(false);
                      setYamlDraft(yamlContent || '');
                    }}
                  >
                    <X className="mr-1.5 h-3.5 w-3.5" />
                    {t('workloads.detail.cancelEdit')}
                  </Button>
                  <Button
                    size="sm"
                    disabled={applyingYaml || yamlDraft === (yamlContent || '')}
                    onClick={async () => {
                      setApplyingYaml(true);
                      try {
                        if (target.kind === 'service') {
                          const res = await k8sResourcesApi.applyServiceYAML(
                            clusterId,
                            namespace,
                            target.name,
                            yamlDraft,
                          );
                          setService(res);
                        } else if (target.kind === 'configmap') {
                          const res = await k8sResourcesApi.applyConfigMapYAML(
                            clusterId,
                            namespace,
                            target.name,
                            yamlDraft,
                          );
                          setConfigMap(res);
                        } else {
                          const res = await k8sResourcesApi.applySecretYAML(
                            clusterId,
                            namespace,
                            target.name,
                            yamlDraft,
                          );
                          setSecret(res);
                          setRevealedAll(false);
                          setRevealedEntries({});
                        }
                        setEditingYaml(false);
                        toast.success(t('workloads.detail.yamlApplied', { name: target.name }));
                        onUpdated?.();
                      } catch (err) {
                        toast.error(err instanceof Error ? err.message : t('common.error'));
                      } finally {
                        setApplyingYaml(false);
                      }
                    }}
                  >
                    <Save className="mr-1.5 h-3.5 w-3.5" />
                    {t('workloads.detail.applyYaml')}
                  </Button>
                </>
              )}
            </div>
            {editingYaml ? (
              <textarea
                aria-label={t('k8sResources.detail.tabYaml')}
                value={yamlDraft}
                onChange={(e) => setYamlDraft(e.target.value)}
                spellCheck={false}
                className="h-[480px] w-full resize-y rounded-lg border bg-background p-3.5 font-mono text-xs leading-relaxed focus:outline-none focus:ring-2 focus:ring-ring"
              />
            ) : (
              <pre className="max-h-[480px] overflow-auto overscroll-contain rounded-lg border bg-muted/40 p-3.5 font-mono text-xs leading-relaxed">
                {yamlContent || ''}
              </pre>
            )}
          </TabsContent>
        </Tabs>
      )}
    </>
  );
}
