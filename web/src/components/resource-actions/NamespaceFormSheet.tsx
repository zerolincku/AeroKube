import React, { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Lock, Plus, Trash2 } from 'lucide-react';
import type { ClusterNamespace, NamespaceCreateInput, NamespacePatchInput, NamespaceQuotaConfig } from '@/api/modules/namespaces';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { FormField } from '@/components/ui/form-field';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
import { Switch } from '@/components/ui/switch';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet';

interface NamespaceFormSheetProps {
  open: boolean;
  mode: 'create' | 'edit';
  target?: ClusterNamespace | null;
  onOpenChange: (open: boolean) => void;
  onCreate: (data: NamespaceCreateInput) => Promise<void>;
  onPatch: (name: string, data: NamespacePatchInput) => Promise<void>;
}

const PROTECTED_NS_LABEL_PREFIXES = ['kubernetes.io/', 'pod-security.kubernetes.io/'] as const;

function isProtectedNamespaceLabelKey(key: string): boolean {
  const trimmed = key.trim();
  return PROTECTED_NS_LABEL_PREFIXES.some((prefix) => trimmed.startsWith(prefix));
}

const QUOTA_FIELDS = [
  ['cpuRequest', 'namespaces.form.cpuRequest', '2', ''],
  ['cpuLimit', 'namespaces.form.cpuLimit', '4', ''],
  ['memRequest', 'namespaces.form.memRequest', '4Gi', ''],
  ['memLimit', 'namespaces.form.memLimit', '8Gi', ''],
  ['podLimit', 'namespaces.form.podLimit', '50', 'sm:col-span-2'],
] as const;

const DEFAULT_LIMIT_FIELDS = [
  ['defaultCpuRequest', 'namespaces.form.defaultCpuReq', '100m'],
  ['defaultCpuLimit', 'namespaces.form.defaultCpuLim', '500m'],
  ['defaultMemRequest', 'namespaces.form.defaultMemReq', '128Mi'],
  ['defaultMemLimit', 'namespaces.form.defaultMemLim', '512Mi'],
] as const;

function NamespaceFormInner({ mode, target, onClose, onCreate, onPatch }: {
  mode: 'create' | 'edit'; target?: ClusterNamespace | null; onClose: () => void;
  onCreate: (data: NamespaceCreateInput) => Promise<void>; onPatch: (name: string, data: NamespacePatchInput) => Promise<void>;
}) {
  const { t } = useTranslation();
  const isEdit = mode === 'edit' && !!target;
  const [name, setName] = useState(isEdit ? target.name : '');
  const [displayName, setDisplayName] = useState(isEdit ? target.display_name || '' : '');
  const [description, setDescription] = useState(isEdit ? target.description || '' : '');
  const [labelPairs, setLabelPairs] = useState<Array<{ key: string; value: string; locked: boolean }>>(() =>
    isEdit
      ? Object.entries(target.labels || {}).map(([key, value]) => ({
        key,
        value,
        locked: isProtectedNamespaceLabelKey(key),
      }))
      : [],
  );
  const [enableQuota, setEnableQuota] = useState(false);
  const [q, setQ] = useState({
    cpuRequest: '2',
    cpuLimit: '4',
    memRequest: '4Gi',
    memLimit: '8Gi',
    podLimit: '50',
    defaultCpuRequest: '',
    defaultCpuLimit: '',
    defaultMemRequest: '',
    defaultMemLimit: '',
  });
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true); setErrorMsg(null);
    try {
      const labels = Object.fromEntries(labelPairs.filter((p) => p.key.trim()).map((p) => [p.key.trim(), p.value.trim()]));
      if (mode === 'create') {
        const parsedPods = Number.parseInt(q.podLimit, 10);
        const quota: NamespaceQuotaConfig | undefined = enableQuota ? {
          enabled: true,
          cpu_request: q.cpuRequest.trim() || undefined, cpu_limit: q.cpuLimit.trim() || undefined,
          memory_request: q.memRequest.trim() || undefined, memory_limit: q.memLimit.trim() || undefined,
          pod_limit: Number.isFinite(parsedPods) && parsedPods > 0 ? parsedPods : undefined,
          default_cpu_request: q.defaultCpuRequest.trim() || undefined,
          default_cpu_limit: q.defaultCpuLimit.trim() || undefined,
          default_memory_request: q.defaultMemRequest.trim() || undefined,
          default_memory_limit: q.defaultMemLimit.trim() || undefined,
        } : undefined;
        await onCreate({ name: name.trim(), display_name: displayName.trim() || undefined, description: description.trim() || undefined, labels, quota });
      } else if (target) {
        await onPatch(target.name, { display_name: displayName.trim(), description: description.trim(), labels });
      }
      onClose();
    } catch (err) { setErrorMsg(err instanceof Error ? err.message : String(err)); } finally { setSubmitting(false); }
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-4">
      <FormField htmlFor="ns-name" label={t('namespaces.form.name')} tooltip={t('namespaces.form.nameHelp')}>
        <Input id="ns-name" value={name} disabled={mode === 'edit'} onChange={(e) => setName(e.target.value.toLowerCase())} placeholder={t('namespaces.form.namePlaceholder')} className="font-mono" required />
      </FormField>
      <FormField htmlFor="ns-alias" label={t('namespaces.form.displayName')}>
        <Input id="ns-alias" value={displayName} onChange={(e) => setDisplayName(e.target.value)} placeholder={t('namespaces.form.displayNamePlaceholder')} />
      </FormField>
      <FormField htmlFor="ns-desc" label={t('namespaces.form.description')}>
        <Textarea id="ns-desc" value={description} onChange={(e) => setDescription(e.target.value)} placeholder={t('namespaces.form.descriptionPlaceholder')} rows={2} />
      </FormField>

      <div className="space-y-2">
        <div className="flex items-center justify-between">
          <Label>{t('namespaces.form.labels')}</Label>
          <Button type="button" variant="outline" size="sm" className="h-7 text-xs" onClick={() => setLabelPairs((p) => [...p, { key: '', value: '', locked: false }])}>
            <Plus className="mr-1 h-3.5 w-3.5" />{t('namespaces.form.addLabel')}
          </Button>
        </div>
        {labelPairs.map((pair, idx) => (
          <div key={idx} className="flex items-center gap-2">
            <Input
              value={pair.key}
              disabled={pair.locked}
              onChange={(e) => setLabelPairs((p) => p.map((it, i) => (i === idx ? { ...it, key: e.target.value } : it)))}
              placeholder={t('namespaces.form.labelKeyPlaceholder')}
              className="font-mono text-xs"
            />
            <Input
              value={pair.value}
              disabled={pair.locked}
              onChange={(e) => setLabelPairs((p) => p.map((it, i) => (i === idx ? { ...it, value: e.target.value } : it)))}
              placeholder={t('namespaces.form.labelValPlaceholder')}
              className="font-mono text-xs"
            />
            {pair.locked && (
              <Badge variant="outline" title={t('namespaces.form.systemLabelReadOnly', { defaultValue: 'System protected (read-only)' })} className="shrink-0 gap-1 text-[10px] text-muted-foreground">
                <Lock className="h-3 w-3" />
                <span className="hidden sm:inline">{t('namespaces.systemBadge')}</span>
              </Badge>
            )}
            <Button
              type="button"
              variant="ghost"
              size="icon"
              disabled={pair.locked}
              title={pair.locked ? t('namespaces.form.systemLabelReadOnly', { defaultValue: 'System protected (read-only)' }) : undefined}
              className="h-8 w-8 shrink-0 text-muted-foreground hover:text-destructive disabled:opacity-40"
              onClick={() => !pair.locked && setLabelPairs((p) => p.filter((_, i) => i !== idx))}
            >
              <Trash2 className="h-4 w-4" />
            </Button>
          </div>
        ))}
      </div>

      {mode === 'create' && (
        <div className="space-y-3 rounded-lg border p-3.5">
          <div className="flex items-center justify-between gap-2">
            <div>
              <Label htmlFor="ns-enable-quota" className="cursor-pointer">{t('namespaces.form.enableQuota')}</Label>
              <p className="mt-0.5 text-xs text-muted-foreground">{t('namespaces.form.quotaHint')}</p>
            </div>
            <Switch id="ns-enable-quota" checked={enableQuota} onCheckedChange={setEnableQuota} />
          </div>
          {enableQuota && (
            <div className="space-y-3 pt-2">
              <div className="grid gap-3 sm:grid-cols-2">
                {QUOTA_FIELDS.map(([key, labelKey, placeholder, cls]) => (
                  <FormField key={key} htmlFor={`ns-quota-${key}`} label={t(labelKey)} labelClassName="text-xs" className={cls || undefined}>
                    <Input
                      id={`ns-quota-${key}`}
                      type={key === 'podLimit' ? 'number' : undefined}
                      min={key === 'podLimit' ? 1 : undefined}
                      value={q[key]}
                      onChange={(e) => setQ((prev) => ({ ...prev, [key]: e.target.value }))}
                      placeholder={placeholder}
                      className="h-8 font-mono text-xs"
                    />
                  </FormField>
                ))}
              </div>
              <div className="grid gap-3 border-t pt-3 sm:grid-cols-2">
                {DEFAULT_LIMIT_FIELDS.map(([key, labelKey, placeholder]) => (
                  <FormField key={key} htmlFor={`ns-quota-${key}`} label={t(labelKey)} labelClassName="text-xs">
                    <Input
                      id={`ns-quota-${key}`}
                      value={q[key]}
                      onChange={(e) => setQ((prev) => ({ ...prev, [key]: e.target.value }))}
                      placeholder={placeholder}
                      className="h-8 font-mono text-xs"
                    />
                  </FormField>
                ))}
              </div>
            </div>
          )}
        </div>
      )}

      {errorMsg && <Alert variant="destructive"><AlertDescription className="text-xs">{errorMsg}</AlertDescription></Alert>}

      <SheetFooter className="pt-2">
        <Button type="button" variant="outline" onClick={onClose}>{t('clusters.form.cancel')}</Button>
        <Button type="submit" disabled={submitting || !name.trim()}>{t(mode === 'create' ? 'namespaces.createBtn' : 'clusters.form.submitSave')}</Button>
      </SheetFooter>
    </form>
  );
}

export function NamespaceFormSheet({ open, mode, target, onOpenChange, onCreate, onPatch }: NamespaceFormSheetProps) {
  const { t } = useTranslation();
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="sm:max-w-lg overflow-y-auto">
        <SheetHeader>
          <SheetTitle>{t(mode === 'create' ? 'namespaces.form.createTitle' : 'namespaces.form.editTitle')}</SheetTitle>
          <SheetDescription>{t(mode === 'create' ? 'namespaces.form.createSubtitle' : 'namespaces.form.editSubtitle')}</SheetDescription>
        </SheetHeader>
        {open && <NamespaceFormInner key={`${mode}-${target?.name ?? 'create'}`} mode={mode} target={target} onClose={() => onOpenChange(false)} onCreate={onCreate} onPatch={onPatch} />}
      </SheetContent>
    </Sheet>
  );
}
