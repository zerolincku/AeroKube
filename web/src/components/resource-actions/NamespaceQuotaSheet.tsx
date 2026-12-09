import React, { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { namespacesApi, type NamespaceQuotaConfig } from '@/api/modules/namespaces';
import { useFetchData } from '@/hooks/use-fetch-data';
import { Button } from '@/components/ui/button';
import { FormField } from '@/components/ui/form-field';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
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

function QuotaEditorForm({ namespaceName, initial, onClose, onSave }: {
  namespaceName: string; initial: NamespaceQuotaConfig; onClose: () => void;
  onSave: (name: string, config: NamespaceQuotaConfig) => Promise<void>;
}) {
  const { t } = useTranslation();
  const [enabled, setEnabled] = useState(initial.enabled);
  const [vals, setVals] = useState<Record<string, string>>({
    cpu_request: initial.cpu_request ?? '', cpu_limit: initial.cpu_limit ?? '',
    memory_request: initial.memory_request ?? '', memory_limit: initial.memory_limit ?? '',
    pod_limit: initial.pod_limit && initial.pod_limit > 0 ? String(initial.pod_limit) : '',
    default_cpu_request: initial.default_cpu_request ?? '', default_cpu_limit: initial.default_cpu_limit ?? '',
    default_memory_request: initial.default_memory_request ?? '', default_memory_limit: initial.default_memory_limit ?? '',
  });
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const opt = (k: string) => vals[k]?.trim() || undefined;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true); setErrorMsg(null);
    try {
      const parsedPods = Number.parseInt(vals.pod_limit, 10);
      await onSave(namespaceName, {
        enabled,
        cpu_request: opt('cpu_request'), cpu_limit: opt('cpu_limit'),
        memory_request: opt('memory_request'), memory_limit: opt('memory_limit'),
        pod_limit: Number.isFinite(parsedPods) && parsedPods > 0 ? parsedPods : undefined,
        default_cpu_request: opt('default_cpu_request'), default_cpu_limit: opt('default_cpu_limit'),
        default_memory_request: opt('default_memory_request'), default_memory_limit: opt('default_memory_limit'),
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
