import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Copy, Check } from 'lucide-react';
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
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet';

interface NamespaceDetailSheetProps {
  clusterId: string;
  namespaceName: string | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

function NamespaceDetailBody({
  clusterId,
  namespaceName,
}: {
  clusterId: string;
  namespaceName: string;
}) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);

  const fetcher = useCallback(
    () => namespacesApi.get(clusterId, namespaceName),
    [clusterId, namespaceName],
  );
  const { data: detail, loading } = useFetchData(fetcher, {
    requestKey: `${clusterId}:${namespaceName}`,
  });

  const handleCopy = async () => {
    if (!detail?.yaml) return;
    await navigator.clipboard.writeText(detail.yaml);
    setCopied(true);
    toast.success(t('namespaces.detail.copied'));
    window.setTimeout(() => setCopied(false), 1500);
  };

  return (
    <>
      <SheetHeader>
        <SheetTitle className="flex items-center gap-2 font-mono">
          <span>{t('namespaces.detail.title', { name: namespaceName })}</span>
          {detail && (
            <StatusBadge
              status={detail.status.toLowerCase()}
              dot
              label={t(`namespaces.status.${detail.status.toLowerCase()}`, {
                defaultValue: detail.status,
              })}
            />
          )}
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
              <div>
                <dt className="text-xs text-muted-foreground">{t('namespaces.form.displayName')}</dt>
                <dd className="mt-1 font-medium">{detail.display_name || '—'}</dd>
              </div>
              <div>
                <dt className="text-xs text-muted-foreground">{t('namespaces.detail.creator')}</dt>
                <dd className="mt-1">{detail.creator || '—'}</dd>
              </div>
              <div>
                <dt className="text-xs text-muted-foreground">{t('namespaces.columns.createdAt')}</dt>
                <dd className="mt-1">{formatDateTime(detail.created_at)}</dd>
              </div>
              {detail.description && (
                <div className="sm:col-span-2">
                  <dt className="text-xs text-muted-foreground">{t('namespaces.form.description')}</dt>
                  <dd className="mt-1">{detail.description}</dd>
                </div>
              )}
            </dl>

            <div className="rounded-lg border p-4 space-y-3">
              <h3 className="text-sm font-semibold">
                <LabelWithTooltip
                  label={t('namespaces.detail.quotaSection')}
                  tooltip={t('namespaces.detail.quotaSectionHelp')}
                />
              </h3>
              {!detail.quota_usage.configured ? (
                <p className="text-xs text-muted-foreground">{t('namespaces.unlimited')}</p>
              ) : (
                <div className="grid gap-4 sm:grid-cols-2">
                  {detail.quota_usage.cpu_request_hard_milli > 0 && (
                    <div className="space-y-1 text-xs">
                      <div className="flex justify-between">
                        <span className="text-muted-foreground">CPU Request</span>
                        <span>
                          {formatCPUMilli(detail.quota_usage.cpu_request_used_milli)} /{' '}
                          {formatCPUMilli(detail.quota_usage.cpu_request_hard_milli)}
                        </span>
                      </div>
                      <Progress
                        value={calcUsagePercent(
                          detail.quota_usage.cpu_request_used_milli,
                          detail.quota_usage.cpu_request_hard_milli,
                        )}
                        className="h-1.5"
                      />
                    </div>
                  )}
                  {detail.quota_usage.memory_request_hard_bytes > 0 && (
                    <div className="space-y-1 text-xs">
                      <div className="flex justify-between">
                        <span className="text-muted-foreground">Memory Request</span>
                        <span>
                          {formatBytes(detail.quota_usage.memory_request_used_bytes)} /{' '}
                          {formatBytes(detail.quota_usage.memory_request_hard_bytes)}
                        </span>
                      </div>
                      <Progress
                        value={calcUsagePercent(
                          detail.quota_usage.memory_request_used_bytes,
                          detail.quota_usage.memory_request_hard_bytes,
                        )}
                        className="h-1.5"
                      />
                    </div>
                  )}
                  {detail.quota_usage.pods_hard > 0 && (
                    <div className="space-y-1 text-xs sm:col-span-2">
                      <div className="flex justify-between">
                        <span className="text-muted-foreground">Pods</span>
                        <span>
                          {detail.quota_usage.pods_used} / {detail.quota_usage.pods_hard}
                        </span>
                      </div>
                      <Progress
                        value={calcUsagePercent(detail.quota_usage.pods_used, detail.quota_usage.pods_hard)}
                        className="h-1.5"
                      />
                    </div>
                  )}
                </div>
              )}
            </div>

            {(detail.managed_quota.default_cpu_request ||
              detail.managed_quota.default_cpu_limit ||
              detail.managed_quota.default_memory_request ||
              detail.managed_quota.default_memory_limit) && (
              <div className="rounded-lg border p-4 space-y-2.5">
                <h3 className="text-sm font-semibold">
                  <LabelWithTooltip
                    label={t('namespaces.detail.limitRangeSection')}
                    tooltip={t('namespaces.detail.limitRangeSectionHelp')}
                  />
                </h3>
                <dl className="grid gap-3 text-xs sm:grid-cols-2">
                  {detail.managed_quota.default_cpu_request && (
                    <div>
                      <dt className="text-muted-foreground">{t('namespaces.form.defaultCpuReq')}</dt>
                      <dd className="mt-0.5 font-mono font-medium">
                        {detail.managed_quota.default_cpu_request}
                      </dd>
                    </div>
                  )}
                  {detail.managed_quota.default_cpu_limit && (
                    <div>
                      <dt className="text-muted-foreground">{t('namespaces.form.defaultCpuLim')}</dt>
                      <dd className="mt-0.5 font-mono font-medium">
                        {detail.managed_quota.default_cpu_limit}
                      </dd>
                    </div>
                  )}
                  {detail.managed_quota.default_memory_request && (
                    <div>
                      <dt className="text-muted-foreground">{t('namespaces.form.defaultMemReq')}</dt>
                      <dd className="mt-0.5 font-mono font-medium">
                        {detail.managed_quota.default_memory_request}
                      </dd>
                    </div>
                  )}
                  {detail.managed_quota.default_memory_limit && (
                    <div>
                      <dt className="text-muted-foreground">{t('namespaces.form.defaultMemLim')}</dt>
                      <dd className="mt-0.5 font-mono font-medium">
                        {detail.managed_quota.default_memory_limit}
                      </dd>
                    </div>
                  )}
                </dl>
              </div>
            )}

            <div className="space-y-2">
              <h3 className="text-xs font-semibold text-muted-foreground">{t('namespaces.columns.labels')}</h3>
              <div className="flex flex-wrap gap-1.5">
                {Object.keys(detail.labels).length === 0 ? (
                  <span className="text-xs text-muted-foreground">—</span>
                ) : (
                  Object.entries(detail.labels).map(([k, v]) => (
                    <Badge key={k} variant="secondary" className="font-mono text-[11px]">
                      {k}={v}
                    </Badge>
                  ))
                )}
              </div>
            </div>

            <div className="space-y-2">
              <h3 className="text-xs font-semibold text-muted-foreground">{t('namespaces.detail.annotations')}</h3>
              <div className="flex flex-wrap gap-1.5">
                {Object.keys(detail.annotations).length === 0 ? (
                  <span className="text-xs text-muted-foreground">—</span>
                ) : (
                  Object.entries(detail.annotations).map(([k, v]) => (
                    <Badge key={k} variant="outline" className="font-mono text-[11px] max-w-full truncate">
                      {k}={v}
                    </Badge>
                  ))
                )}
              </div>
            </div>
          </TabsContent>

          <TabsContent value="yaml" className="space-y-2">
            <div className="flex justify-end">
              <Button variant="outline" size="sm" className="h-7 text-xs" onClick={() => void handleCopy()}>
                {copied ? <Check className="mr-1.5 h-3.5 w-3.5" /> : <Copy className="mr-1.5 h-3.5 w-3.5" />}
                {t('namespaces.detail.copyYaml')}
              </Button>
            </div>
            <pre className="max-h-[65vh] overflow-auto rounded-lg border bg-muted/40 p-4 font-mono text-xs leading-relaxed">
              {detail.yaml}
            </pre>
          </TabsContent>
        </Tabs>
      )}
    </>
  );
}

export function NamespaceDetailSheet({
  clusterId,
  namespaceName,
  open,
  onOpenChange,
}: NamespaceDetailSheetProps) {
  if (!namespaceName) return null;

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="sm:max-w-2xl overflow-y-auto">
        {open && (
          <NamespaceDetailBody
            key={`${clusterId}:${namespaceName}`}
            clusterId={clusterId}
            namespaceName={namespaceName}
          />
        )}
      </SheetContent>
    </Sheet>
  );
}
