import React, { useCallback, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Plus, Trash2 } from 'lucide-react';
import { namespacesApi, type NamespaceQuotaConfig } from '@/api/modules/namespaces';
import { useFetchData } from '@/hooks/use-fetch-data';
import { useResourceCatalog } from '@/store/useResourceCatalogStore';
import { Button } from '@/components/ui/button';
import { FormField } from '@/components/ui/form-field';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet';

const HARD_FIELDS = [
  ['cpu_request', 'namespaces.form.cpuRequest', '2', ''],
  ['cpu_limit', 'namespaces.form.cpuLimit', '4', ''],
  ['memory_request', 'namespaces.form.memRequest', '4Gi', ''],
  ['memory_limit', 'namespaces.form.memLimit', '8Gi', ''],
  ['pod_limit', 'namespaces.form.podLimit', '50', 'sm:col-span-2'],
] as const;

const DEFAULT_FIELDS = [
  ['default_cpu_request', 'namespaces.form.defaultCpuReq', '100m'],
  ['default_cpu_limit', 'namespaces.form.defaultCpuLim', '500m'],
  ['default_memory_request', 'namespaces.form.defaultMemReq', '128Mi'],
  ['default_memory_limit', 'namespaces.form.defaultMemLim', '512Mi'],
] as const;

interface ExtendedQuotaRow {
  key: string;
  value: string;
}

function QuotaEditorForm({ namespaceName, initial, onClose, onSave }: {
  namespaceName: string; initial: NamespaceQuotaConfig; onClose: () => void;
  onSave: (name: string, config: NamespaceQuotaConfig) => Promise<void>;
}) {
  const { t, i18n } = useTranslation();
  const catalog = useResourceCatalog();
  const [enabled, setEnabled] = useState(initial.enabled);
  const [vals, setVals] = useState<Record<string, string>>({
    cpu_request: initial.cpu_request ?? '', cpu_limit: initial.cpu_limit ?? '',
    memory_request: initial.memory_request ?? '', memory_limit: initial.memory_limit ?? '',
    pod_limit: initial.pod_limit && initial.pod_limit > 0 ? String(initial.pod_limit) : '',
    default_cpu_request: initial.default_cpu_request ?? '', default_cpu_limit: initial.default_cpu_limit ?? '',
    default_memory_request: initial.default_memory_request ?? '', default_memory_limit: initial.default_memory_limit ?? '',
  });
  const [extRows, setExtRows] = useState<ExtendedQuotaRow[]>(() =>
    Object.entries(initial.extended_hard ?? {})
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([key, value]) => ({ key, value })),
  );
  const [presetKey, setPresetKey] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const opt = (k: string) => vals[k]?.trim() || undefined;

  const quotaPresets = useMemo(() => {
    const isZh = i18n.language.toLowerCase().startsWith('zh');
    return catalog
      .filter((d) => d.enabled && d.quota_key)
      .map((d) => ({
        quotaKey: d.quota_key,
        label: `${isZh && d.display_name_zh ? d.display_name_zh : d.display_name} (${d.quota_key})`,
        defaultVal: d.value_format === 'bytes' ? '4Gi' : d.value_format === 'mib' ? '8192' : d.value_format === 'percent' ? '100' : '4',
      }));
  }, [catalog, i18n.language]);

  const handleAddPreset = (qk: string) => {
    setPresetKey('');
    const preset = quotaPresets.find((p) => p.quotaKey === qk);
    if (!preset) return;
    setExtRows((prev) => {
      if (prev.some((r) => r.key === preset.quotaKey)) return prev;
      return [...prev, { key: preset.quotaKey, value: preset.defaultVal }];
    });
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true); setErrorMsg(null);
    try {
      const parsedPods = Number.parseInt(vals.pod_limit, 10);
      const extendedHard: Record<string, string> = {};
      for (const row of extRows) {
        const k = row.key.trim();
        const v = row.value.trim();
        if (k && v) extendedHard[k] = v;
      }
      await onSave(namespaceName, {
        enabled,
        cpu_request: opt('cpu_request'), cpu_limit: opt('cpu_limit'),
        memory_request: opt('memory_request'), memory_limit: opt('memory_limit'),
        pod_limit: Number.isFinite(parsedPods) && parsedPods > 0 ? parsedPods : undefined,
        default_cpu_request: opt('default_cpu_request'), default_cpu_limit: opt('default_cpu_limit'),
        default_memory_request: opt('default_memory_request'), default_memory_limit: opt('default_memory_limit'),
        extended_hard: Object.keys(extendedHard).length > 0 ? extendedHard : undefined,
      });
      onClose();
    } catch (err) { setErrorMsg(err instanceof Error ? err.message : String(err)); } finally { setSubmitting(false); }
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-4">
      <div className="flex items-center justify-between rounded-lg border p-3.5">
        <div>
          <Label htmlFor="quota-enabled-switch" className="cursor-pointer">{t('namespaces.form.enableQuota')}</Label>
          <p className="mt-0.5 text-xs text-muted-foreground">{t('namespaces.form.quotaHint')}</p>
        </div>
        <Switch id="quota-enabled-switch" checked={enabled} onCheckedChange={setEnabled} />
      </div>

      {enabled && (
        <>
          <div className="grid gap-3 sm:grid-cols-2">
            {HARD_FIELDS.map(([key, labelKey, placeholder, cls]) => (
              <FormField key={key} htmlFor={`quota-${key}`} label={t(labelKey)} labelClassName="text-xs" className={cls || undefined}>
                <Input id={`quota-${key}`} type={key === 'pod_limit' ? 'number' : undefined} min={key === 'pod_limit' ? 1 : undefined} value={vals[key]} onChange={(e) => setVals((p) => ({ ...p, [key]: e.target.value }))} placeholder={placeholder} className="font-mono text-xs" />
              </FormField>
            ))}
          </div>

          <div className="space-y-2.5 border-t pt-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <div className="text-xs font-medium">{t('namespaces.form.extendedQuotaTitle', { defaultValue: 'Extended Resource Quotas' })}</div>
                <p className="text-[11px] text-muted-foreground">{t('namespaces.form.extendedQuotaHint', { defaultValue: 'GPU, NPU, RDMA, Hugepages, Ephemeral Storage, or custom device plugin keys.' })}</p>
              </div>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 text-xs"
                onClick={() => setExtRows((prev) => [...prev, { key: '', value: '' }])}
              >
                <Plus className="mr-1 h-3 w-3" />{t('namespaces.form.addExtendedQuota', { defaultValue: 'Add Resource' })}
              </Button>
            </div>

            {quotaPresets.length > 0 && (
              <Select value={presetKey} onValueChange={handleAddPreset}>
                <SelectTrigger className="h-8 text-xs">
                  <SelectValue placeholder={t('namespaces.form.quickAddFromCatalog', { defaultValue: 'Quick-add from Resource Catalog...' })} />
                </SelectTrigger>
                <SelectContent>
                  {quotaPresets.map((p) => (
                    <SelectItem key={p.quotaKey} value={p.quotaKey} className="font-mono text-xs">
                      {p.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}

            {extRows.length > 0 && (
              <div className="space-y-2">
                {extRows.map((row, idx) => (
                  <div key={idx} className="grid grid-cols-12 items-center gap-2">
                    <Input
                      value={row.key}
                      onChange={(e) => setExtRows((prev) => prev.map((x, i) => (i === idx ? { ...x, key: e.target.value } : x)))}
                      placeholder="requests.nvidia.com/gpu"
                      className="col-span-7 h-8 font-mono text-xs"
                    />
                    <Input
                      value={row.value}
                      onChange={(e) => setExtRows((prev) => prev.map((x, i) => (i === idx ? { ...x, value: e.target.value } : x)))}
                      placeholder="4 / 16Gi"
                      className="col-span-4 h-8 font-mono text-xs"
                    />
                    <Button
                      type="button"
                      size="icon"
                      variant="ghost"
                      className="col-span-1 h-8 w-8 text-destructive"
                      onClick={() => setExtRows((prev) => prev.filter((_, i) => i !== idx))}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </Button>
                  </div>
                ))}
              </div>
            )}
          </div>

          <div className="grid gap-3 border-t pt-3 sm:grid-cols-2">
            {DEFAULT_FIELDS.map(([key, labelKey, placeholder]) => (
              <FormField key={key} htmlFor={`quota-${key}`} label={t(labelKey)} labelClassName="text-xs">
                <Input id={`quota-${key}`} value={vals[key]} onChange={(e) => setVals((p) => ({ ...p, [key]: e.target.value }))} placeholder={placeholder} className="font-mono text-xs" />
              </FormField>
            ))}
          </div>
        </>
      )}

      {errorMsg && <Alert variant="destructive"><AlertDescription className="text-xs">{errorMsg}</AlertDescription></Alert>}

      <SheetFooter className="pt-2">
        <Button type="button" variant="outline" onClick={onClose}>{t('clusters.form.cancel')}</Button>
        <Button type="submit" disabled={submitting}>{t('namespaces.form.saveQuota')}</Button>
      </SheetFooter>
    </form>
  );
}

function NamespaceQuotaLoader({ clusterId, namespaceName, onClose, onSave }: {
  clusterId: string; namespaceName: string; onClose: () => void;
  onSave: (name: string, config: NamespaceQuotaConfig) => Promise<void>;
}) {
  const { t } = useTranslation();
  const fetcher = useCallback(() => namespacesApi.get(clusterId, namespaceName), [clusterId, namespaceName]);
  const { data, loading, error } = useFetchData(fetcher, { requestKey: `${clusterId}:${namespaceName}` });
  if (loading) return <div className="py-12 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>;
  if (error || !data) return <Alert variant="destructive" className="mt-4"><AlertDescription className="text-xs">{error?.message}</AlertDescription></Alert>;
  return <QuotaEditorForm namespaceName={namespaceName} initial={data.managed_quota} onClose={onClose} onSave={onSave} />;
}

export function NamespaceQuotaSheet({ clusterId, namespaceName, open, onOpenChange, onSave }: {
  clusterId: string; namespaceName: string | null; open: boolean;
  onOpenChange: (open: boolean) => void; onSave: (name: string, config: NamespaceQuotaConfig) => Promise<void>;
}) {
  const { t } = useTranslation();
  if (!namespaceName) return null;
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="sm:max-w-lg overflow-y-auto">
        <SheetHeader>
          <SheetTitle>{t('namespaces.form.quotaTitle')}</SheetTitle>
          <SheetDescription>{t('namespaces.form.quotaSubtitle', { name: namespaceName })}</SheetDescription>
        </SheetHeader>
        {open && <NamespaceQuotaLoader key={`${clusterId}:${namespaceName}`} clusterId={clusterId} namespaceName={namespaceName} onClose={() => onOpenChange(false)} onSave={onSave} />}
      </SheetContent>
    </Sheet>
  );
}
