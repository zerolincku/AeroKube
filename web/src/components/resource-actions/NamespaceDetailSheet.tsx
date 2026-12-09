import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Check, Copy } from 'lucide-react';
import { toast } from 'sonner';
import { namespacesApi } from '@/api/modules/namespaces';
import { useFetchData } from '@/hooks/use-fetch-data';
import { calcUsagePercent, formatBytes, formatCPUMilli, formatDateTime } from '@/lib/format';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { LabelWithTooltip } from '@/components/ui/info-tooltip';
import { Progress } from '@/components/ui/progress';
import { StatusBadge } from '@/components/ui/status-badge';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { LineNumberedYamlEditor } from './YamlEditorWithDiff';
import { Sheet, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet';

function KVBadgeSection({ title, map, variant }: { title: string; map: Record<string, string>; variant: 'secondary' | 'outline' }) {
  const entries = Object.entries(map);
  return (
    <div className="space-y-2">
      <h3 className="text-xs font-semibold text-muted-foreground">{title}</h3>
      <div className="flex flex-wrap gap-1.5">
        {entries.length === 0 ? <span className="text-xs text-muted-foreground">—</span> : entries.map(([k, v]) => (
          <Badge key={k} variant={variant} className={`font-mono text-[11px] ${variant === 'outline' ? 'max-w-full truncate' : ''}`}>{k}={v}</Badge>
        ))}
      </div>
    </div>
  );
}

function NamespaceDetailBody({ clusterId, namespaceName }: { clusterId: string; namespaceName: string }) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);
  const fetcher = useCallback(() => namespacesApi.get(clusterId, namespaceName), [clusterId, namespaceName]);
  const { data: detail, loading } = useFetchData(fetcher, { requestKey: `${clusterId}:${namespaceName}` });

  const limitRangeEntries = detail ? ([
    ['namespaces.form.defaultCpuReq', detail.managed_quota.default_cpu_request],
    ['namespaces.form.defaultCpuLim', detail.managed_quota.default_cpu_limit],
    ['namespaces.form.defaultMemReq', detail.managed_quota.default_memory_request],
    ['namespaces.form.defaultMemLim', detail.managed_quota.default_memory_limit],
  ] as const).filter(([, v]) => Boolean(v)) : [];

  const quotaBars = detail ? [
    detail.quota_usage.cpu_request_hard_milli > 0 && { label: 'CPU Request', text: `${formatCPUMilli(detail.quota_usage.cpu_request_used_milli)} / ${formatCPUMilli(detail.quota_usage.cpu_request_hard_milli)}`, pct: calcUsagePercent(detail.quota_usage.cpu_request_used_milli, detail.quota_usage.cpu_request_hard_milli) },
    detail.quota_usage.memory_request_hard_bytes > 0 && { label: 'Memory Request', text: `${formatBytes(detail.quota_usage.memory_request_used_bytes)} / ${formatBytes(detail.quota_usage.memory_request_hard_bytes)}`, pct: calcUsagePercent(detail.quota_usage.memory_request_used_bytes, detail.quota_usage.memory_request_hard_bytes) },
    detail.quota_usage.pods_hard > 0 && { label: 'Pods', text: `${detail.quota_usage.pods_used} / ${detail.quota_usage.pods_hard}`, pct: calcUsagePercent(detail.quota_usage.pods_used, detail.quota_usage.pods_hard), span: 'sm:col-span-2' },
  ].filter(Boolean) as Array<{ label: string; text: string; pct: number; span?: string }> : [];

  return (
    <>
      <SheetHeader>
        <SheetTitle className="flex items-center gap-2 font-mono">
          <span>{t('namespaces.detail.title', { name: namespaceName })}</span>
          {detail && <StatusBadge status={detail.status.toLowerCase()} dot label={t(`namespaces.status.${detail.status.toLowerCase()}`, { defaultValue: detail.status })} />}
        </SheetTitle>
      </SheetHeader>

      {loading || !detail ? (
        <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
      ) : (
        <Tabs defaultValue="info" className="space-y-4">
          <TabsList>
            <TabsTrigger value="info">{t('namespaces.detail.tabInfo')}</TabsTrigger>
            <TabsTrigger value="yaml">{t('namespaces.detail.tabYaml')}</TabsTrigger>
          </TabsList>

          <TabsContent value="info" className="space-y-5">
            <dl className="grid gap-3 rounded-lg border p-4 text-sm sm:grid-cols-2">
              <div><dt className="text-xs text-muted-foreground">{t('namespaces.form.displayName')}</dt><dd className="mt-1 font-medium">{detail.display_name || '—'}</dd></div>
              <div><dt className="text-xs text-muted-foreground">{t('namespaces.detail.creator')}</dt><dd className="mt-1">{detail.creator || '—'}</dd></div>
              <div><dt className="text-xs text-muted-foreground">{t('namespaces.columns.createdAt')}</dt><dd className="mt-1">{formatDateTime(detail.created_at)}</dd></div>
              {detail.description && <div className="sm:col-span-2"><dt className="text-xs text-muted-foreground">{t('namespaces.form.description')}</dt><dd className="mt-1">{detail.description}</dd></div>}
            </dl>

            <div className="space-y-3 rounded-lg border p-4">
              <h3 className="text-sm font-semibold"><LabelWithTooltip label={t('namespaces.detail.quotaSection')} tooltip={t('namespaces.detail.quotaSectionHelp')} /></h3>
              {!detail.quota_usage.configured ? (
                <p className="text-xs text-muted-foreground">{t('namespaces.unlimited')}</p>
              ) : (
                <div className="grid gap-4 sm:grid-cols-2">
                  {quotaBars.map((b) => (
                    <div key={b.label} className={`space-y-1 text-xs ${b.span ?? ''}`}>
                      <div className="flex justify-between"><span className="text-muted-foreground">{b.label}</span><span>{b.text}</span></div>
                      <Progress value={b.pct} className="h-1.5" />
                    </div>
                  ))}
                </div>
              )}
            </div>

            {limitRangeEntries.length > 0 && (
              <div className="space-y-2.5 rounded-lg border p-4">
                <h3 className="text-sm font-semibold"><LabelWithTooltip label={t('namespaces.detail.limitRangeSection')} tooltip={t('namespaces.detail.limitRangeSectionHelp')} /></h3>
                <dl className="grid gap-3 text-xs sm:grid-cols-2">
                  {limitRangeEntries.map(([k, v]) => (
                    <div key={k}><dt className="text-muted-foreground">{t(k)}</dt><dd className="mt-0.5 font-mono font-medium">{v}</dd></div>
                  ))}
                </dl>
              </div>
            )}

            <KVBadgeSection title={t('namespaces.columns.labels')} map={detail.labels} variant="secondary" />
            <KVBadgeSection title={t('namespaces.detail.annotations')} map={detail.annotations} variant="outline" />
          </TabsContent>

          <TabsContent value="yaml" className="space-y-2">
            <div className="flex justify-end">
              <Button
                variant="outline" size="sm" className="h-7 text-xs"
                onClick={async () => {
                  await navigator.clipboard.writeText(detail.yaml);
                  setCopied(true); toast.success(t('namespaces.detail.copied'));
                  window.setTimeout(() => setCopied(false), 1500);
                }}
              >
                {copied ? <Check className="mr-1.5 h-3.5 w-3.5" /> : <Copy className="mr-1.5 h-3.5 w-3.5" />}{t('namespaces.detail.copyYaml')}
              </Button>
            </div>
            <LineNumberedYamlEditor value={detail.yaml} readOnly fillViewport />
          </TabsContent>
        </Tabs>
      )}
    </>
  );
}

export function NamespaceDetailSheet({ clusterId, namespaceName, open, onOpenChange }: { clusterId: string; namespaceName: string | null; open: boolean; onOpenChange: (open: boolean) => void }) {
  if (!namespaceName) return null;
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="overflow-y-auto sm:max-w-2xl">
        {open && <NamespaceDetailBody key={`${clusterId}:${namespaceName}`} clusterId={clusterId} namespaceName={namespaceName} />}
      </SheetContent>
    </Sheet>
  );
}
