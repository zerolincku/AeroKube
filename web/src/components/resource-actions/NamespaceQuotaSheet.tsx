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
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet';

interface NamespaceQuotaSheetProps {
  clusterId: string;
  namespaceName: string | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSave: (name: string, config: NamespaceQuotaConfig) => Promise<void>;
}

function QuotaEditorForm({
  namespaceName,
  initial,
  onClose,
  onSave,
}: {
  namespaceName: string;
  initial: NamespaceQuotaConfig;
  onClose: () => void;
  onSave: (name: string, config: NamespaceQuotaConfig) => Promise<void>;
}) {
  const { t } = useTranslation();
  const [enabled, setEnabled] = useState(initial.enabled);
  const [cpuRequest, setCpuRequest] = useState(initial.cpu_request ?? '2');
  const [cpuLimit, setCpuLimit] = useState(initial.cpu_limit ?? '4');
  const [memRequest, setMemRequest] = useState(initial.memory_request ?? '4Gi');
  const [memLimit, setMemLimit] = useState(initial.memory_limit ?? '8Gi');
  const [podLimit, setPodLimit] = useState(initial.pod_limit ? String(initial.pod_limit) : '50');
  const [defaultCpuReq, setDefaultCpuReq] = useState(initial.default_cpu_request ?? '');
  const [defaultCpuLim, setDefaultCpuLim] = useState(initial.default_cpu_limit ?? '');
  const [defaultMemReq, setDefaultMemReq] = useState(initial.default_memory_request ?? '');
  const [defaultMemLim, setDefaultMemLim] = useState(initial.default_memory_limit ?? '');

  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    setErrorMsg(null);
    try {
      const parsedPods = Number.parseInt(podLimit, 10);
      await onSave(namespaceName, {
        enabled,
        cpu_request: cpuRequest.trim() || undefined,
        cpu_limit: cpuLimit.trim() || undefined,
        memory_request: memRequest.trim() || undefined,
        memory_limit: memLimit.trim() || undefined,
        pod_limit: Number.isFinite(parsedPods) && parsedPods > 0 ? parsedPods : undefined,
        default_cpu_request: defaultCpuReq.trim() || undefined,
        default_cpu_limit: defaultCpuLim.trim() || undefined,
        default_memory_request: defaultMemReq.trim() || undefined,
        default_memory_limit: defaultMemLim.trim() || undefined,
      });
      onClose();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-4">
      <div className="flex items-center justify-between rounded-lg border p-3.5">
        <div>
          <Label htmlFor="quota-enabled-switch" className="cursor-pointer">
            {t('namespaces.form.enableQuota')}
          </Label>
          <p className="mt-0.5 text-xs text-muted-foreground">
            {t('namespaces.form.quotaHint')}
          </p>
        </div>
        <Switch id="quota-enabled-switch" checked={enabled} onCheckedChange={setEnabled} />
      </div>

      {enabled && (
        <>
          <div className="grid gap-3 sm:grid-cols-2">
            <FormField label={t('namespaces.form.cpuRequest')} labelClassName="text-xs">
              <Input value={cpuRequest} onChange={(e) => setCpuRequest(e.target.value)} placeholder="2" className="font-mono text-xs" />
            </FormField>
            <FormField label={t('namespaces.form.cpuLimit')} labelClassName="text-xs">
              <Input value={cpuLimit} onChange={(e) => setCpuLimit(e.target.value)} placeholder="4" className="font-mono text-xs" />
            </FormField>
            <FormField label={t('namespaces.form.memRequest')} labelClassName="text-xs">
              <Input value={memRequest} onChange={(e) => setMemRequest(e.target.value)} placeholder="4Gi" className="font-mono text-xs" />
            </FormField>
            <FormField label={t('namespaces.form.memLimit')} labelClassName="text-xs">
              <Input value={memLimit} onChange={(e) => setMemLimit(e.target.value)} placeholder="8Gi" className="font-mono text-xs" />
            </FormField>
            <FormField label={t('namespaces.form.podLimit')} labelClassName="text-xs" className="sm:col-span-2">
              <Input type="number" min={1} value={podLimit} onChange={(e) => setPodLimit(e.target.value)} placeholder="50" className="font-mono text-xs" />
            </FormField>
          </div>

          <div className="grid gap-3 border-t pt-3 sm:grid-cols-2">
            <FormField label={t('namespaces.form.defaultCpuReq')} labelClassName="text-xs">
              <Input value={defaultCpuReq} onChange={(e) => setDefaultCpuReq(e.target.value)} placeholder="100m" className="font-mono text-xs" />
            </FormField>
            <FormField label={t('namespaces.form.defaultCpuLim')} labelClassName="text-xs">
              <Input value={defaultCpuLim} onChange={(e) => setDefaultCpuLim(e.target.value)} placeholder="500m" className="font-mono text-xs" />
            </FormField>
            <FormField label={t('namespaces.form.defaultMemReq')} labelClassName="text-xs">
              <Input value={defaultMemReq} onChange={(e) => setDefaultMemReq(e.target.value)} placeholder="128Mi" className="font-mono text-xs" />
            </FormField>
            <FormField label={t('namespaces.form.defaultMemLim')} labelClassName="text-xs">
              <Input value={defaultMemLim} onChange={(e) => setDefaultMemLim(e.target.value)} placeholder="512Mi" className="font-mono text-xs" />
            </FormField>
          </div>
        </>
      )}

      {errorMsg && (
        <Alert variant="destructive">
          <AlertDescription className="text-xs">{errorMsg}</AlertDescription>
        </Alert>
      )}

      <SheetFooter className="pt-2">
        <Button type="button" variant="outline" onClick={onClose}>
          {t('clusters.form.cancel')}
        </Button>
        <Button type="submit" disabled={submitting}>
          {t('namespaces.form.saveQuota')}
        </Button>
      </SheetFooter>
    </form>
  );
}

function NamespaceQuotaLoader({
  clusterId,
  namespaceName,
  onClose,
  onSave,
}: {
  clusterId: string;
  namespaceName: string;
  onClose: () => void;
  onSave: (name: string, config: NamespaceQuotaConfig) => Promise<void>;
}) {
  const { t } = useTranslation();
  const fetcher = useCallback(
    () => namespacesApi.get(clusterId, namespaceName),
    [clusterId, namespaceName],
  );
  const { data, loading, error } = useFetchData(fetcher, {
    requestKey: `${clusterId}:${namespaceName}`,
  });

  if (loading) {
    return <div className="py-12 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>;
  }
  if (error || !data) {
    return (
      <Alert variant="destructive" className="mt-4">
        <AlertDescription className="text-xs">{error?.message}</AlertDescription>
      </Alert>
    );
  }
  return (
    <QuotaEditorForm
      namespaceName={namespaceName}
      initial={data.managed_quota}
      onClose={onClose}
      onSave={onSave}
    />
  );
}

export function NamespaceQuotaSheet({
  clusterId,
  namespaceName,
  open,
  onOpenChange,
  onSave,
}: NamespaceQuotaSheetProps) {
  const { t } = useTranslation();
  if (!namespaceName) return null;

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="sm:max-w-lg overflow-y-auto">
        <SheetHeader>
          <SheetTitle>{t('namespaces.form.quotaTitle')}</SheetTitle>
          <SheetDescription>
            {t('namespaces.form.quotaSubtitle', { name: namespaceName })}
          </SheetDescription>
        </SheetHeader>
        {open && (
          <NamespaceQuotaLoader
            key={`${clusterId}:${namespaceName}`}
            clusterId={clusterId}
            namespaceName={namespaceName}
            onClose={() => onOpenChange(false)}
            onSave={onSave}
          />
        )}
      </SheetContent>
    </Sheet>
  );
}
