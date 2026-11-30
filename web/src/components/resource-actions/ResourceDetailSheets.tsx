import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Check, Copy, Eye, EyeOff, LockKeyhole } from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type ConfigMapDetail,
  type SecretDetail,
  type SecretRevealEntry,
  type ServiceDetail,
} from '@/api/modules/k8sResources';
import { formatDateTime } from '@/lib/format';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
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
}: {
  open: boolean;
  clusterId: string;
  target: InspectResourceTarget | null;
  canRevealSecret: boolean;
  onOpenChange: (open: boolean) => void;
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
}: {
  clusterId: string;
  namespace: string;
  target: InspectResourceTarget;
  canRevealSecret: boolean;
}) {
  const { t } = useTranslation();
  const [service, setService] = useState<ServiceDetail | null>(null);
  const [configMap, setConfigMap] = useState<ConfigMapDetail | null>(null);
  const [secret, setSecret] = useState<SecretDetail | null>(null);
  const [revealedEntries, setRevealedEntries] = useState<Record<string, SecretRevealEntry>>({});
  const [revealedAll, setRevealedAll] = useState(false);
  const [revealing, setRevealing] = useState(false);
  const [loading, setLoading] = useState(true);
  const [copiedYaml, setCopiedYaml] = useState(false);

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
                <h3 className="text-sm font-semibold">
                  {t('k8sResources.detail.kvTitle', { count: configMap.data_count })}
                </h3>
                {Object.keys(configMap.data).length === 0 ? (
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
                  {canRevealSecret && secret.keys.length > 0 && (
                    <Button
                      size="sm"
                      variant={revealedAll ? 'outline' : 'default'}
                      className="shrink-0"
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
                </div>

                {secret.keys.length === 0 ? (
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
            <div className="flex justify-end">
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
            </div>
            <pre className="max-h-[480px] overflow-auto overscroll-contain rounded-lg border bg-muted/40 p-3.5 font-mono text-xs leading-relaxed">
              {yamlContent || ''}
            </pre>
          </TabsContent>
        </Tabs>
      )}
    </>
  );
}
