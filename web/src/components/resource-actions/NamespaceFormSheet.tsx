import React, { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Plus, Trash2 } from 'lucide-react';
import type {
  ClusterNamespace,
  NamespaceCreateInput,
  NamespacePatchInput,
  NamespaceQuotaConfig,
} from '@/api/modules/namespaces';
import { Button } from '@/components/ui/button';
import { FormField } from '@/components/ui/form-field';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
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

interface NamespaceFormSheetProps {
  open: boolean;
  mode: 'create' | 'edit';
  target?: ClusterNamespace | null;
  onOpenChange: (open: boolean) => void;
  onCreate: (data: NamespaceCreateInput) => Promise<void>;
  onPatch: (name: string, data: NamespacePatchInput) => Promise<void>;
}

interface LabelPair {
  key: string;
  value: string;
}

function NamespaceFormInner({
  mode,
  target,
  onClose,
  onCreate,
  onPatch,
}: {
  mode: 'create' | 'edit';
  target?: ClusterNamespace | null;
  onClose: () => void;
  onCreate: (data: NamespaceCreateInput) => Promise<void>;
  onPatch: (name: string, data: NamespacePatchInput) => Promise<void>;
}) {
  const { t } = useTranslation();

  const [name, setName] = useState(mode === 'edit' && target ? target.name : '');
  const [displayName, setDisplayName] = useState(
    mode === 'edit' && target ? target.display_name || '' : '',
  );
  const [description, setDescription] = useState(
    mode === 'edit' && target ? target.description || '' : '',
  );
  const [labelPairs, setLabelPairs] = useState<LabelPair[]>(() =>
    mode === 'edit' && target
      ? Object.entries(target.labels || {}).map(([key, value]) => ({ key, value }))
      : [],
  );

  const [enableQuota, setEnableQuota] = useState(false);
  const [cpuRequest, setCpuRequest] = useState('2');
  const [cpuLimit, setCpuLimit] = useState('4');
  const [memRequest, setMemRequest] = useState('4Gi');
  const [memLimit, setMemLimit] = useState('8Gi');
  const [podLimit, setPodLimit] = useState('50');

  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const buildLabelsMap = (): Record<string, string> => {
    const out: Record<string, string> = {};
    for (const pair of labelPairs) {
      const k = pair.key.trim();
      if (k) out[k] = pair.value.trim();
    }
    return out;
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    setErrorMsg(null);
    try {
      const labels = buildLabelsMap();
      if (mode === 'create') {
        let quota: NamespaceQuotaConfig | undefined;
        if (enableQuota) {
          const parsedPods = Number.parseInt(podLimit, 10);
          quota = {
            enabled: true,
            cpu_request: cpuRequest.trim() || undefined,
            cpu_limit: cpuLimit.trim() || undefined,
            memory_request: memRequest.trim() || undefined,
            memory_limit: memLimit.trim() || undefined,
            pod_limit: Number.isFinite(parsedPods) && parsedPods > 0 ? parsedPods : undefined,
          };
        }
        await onCreate({
          name: name.trim(),
          display_name: displayName.trim() || undefined,
          description: description.trim() || undefined,
          labels,
          quota,
        });
      } else if (target) {
        await onPatch(target.name, {
          display_name: displayName.trim(),
          description: description.trim(),
          labels,
        });
      }
      onClose();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-4">
      <FormField
        htmlFor="ns-name"
        label={t('namespaces.form.name')}
        tooltip={t('namespaces.form.nameHelp')}
      >
        <Input
          id="ns-name"
          value={name}
          disabled={mode === 'edit'}
          onChange={(e) => setName(e.target.value.toLowerCase())}
          placeholder={t('namespaces.form.namePlaceholder')}
          className="font-mono"
          required
        />
      </FormField>

      <FormField htmlFor="ns-alias" label={t('namespaces.form.displayName')}>
        <Input
          id="ns-alias"
          value={displayName}
          onChange={(e) => setDisplayName(e.target.value)}
          placeholder={t('namespaces.form.displayNamePlaceholder')}
        />
      </FormField>

      <FormField htmlFor="ns-desc" label={t('namespaces.form.description')}>
        <Textarea
          id="ns-desc"
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          placeholder={t('namespaces.form.descriptionPlaceholder')}
          rows={2}
        />
      </FormField>

      <div className="space-y-2">
        <div className="flex items-center justify-between">
          <Label>{t('namespaces.form.labels')}</Label>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-7 text-xs"
            onClick={() => setLabelPairs((prev) => [...prev, { key: '', value: '' }])}
          >
            <Plus className="mr-1 h-3.5 w-3.5" />
            {t('namespaces.form.addLabel')}
          </Button>
        </div>
        {labelPairs.map((pair, idx) => (
          <div key={idx} className="flex items-center gap-2">
            <Input
              value={pair.key}
              onChange={(e) =>
                setLabelPairs((prev) =>
                  prev.map((item, i) => (i === idx ? { ...item, key: e.target.value } : item)),
                )
              }
              placeholder={t('namespaces.form.labelKeyPlaceholder')}
              className="font-mono text-xs"
            />
            <Input
              value={pair.value}
              onChange={(e) =>
                setLabelPairs((prev) =>
                  prev.map((item, i) => (i === idx ? { ...item, value: e.target.value } : item)),
                )
              }
              placeholder={t('namespaces.form.labelValPlaceholder')}
              className="font-mono text-xs"
            />
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-8 w-8 shrink-0 text-muted-foreground hover:text-destructive"
              onClick={() => setLabelPairs((prev) => prev.filter((_, i) => i !== idx))}
            >
              <Trash2 className="h-4 w-4" />
            </Button>
          </div>
        ))}
      </div>

      {mode === 'create' && (
        <div className="rounded-lg border p-3.5 space-y-3">
          <div className="flex items-center justify-between gap-2">
            <div>
              <Label htmlFor="ns-enable-quota" className="cursor-pointer">
                {t('namespaces.form.enableQuota')}
              </Label>
              <p className="mt-0.5 text-xs text-muted-foreground">
                {t('namespaces.form.quotaHint')}
              </p>
            </div>
            <Switch
              id="ns-enable-quota"
              checked={enableQuota}
              onCheckedChange={setEnableQuota}
            />
          </div>

          {enableQuota && (
            <div className="grid gap-3 pt-2 sm:grid-cols-2">
              <FormField label={t('namespaces.form.cpuRequest')} labelClassName="text-xs">
                <Input value={cpuRequest} onChange={(e) => setCpuRequest(e.target.value)} placeholder="2" className="h-8 font-mono text-xs" />
              </FormField>
              <FormField label={t('namespaces.form.cpuLimit')} labelClassName="text-xs">
                <Input value={cpuLimit} onChange={(e) => setCpuLimit(e.target.value)} placeholder="4" className="h-8 font-mono text-xs" />
              </FormField>
              <FormField label={t('namespaces.form.memRequest')} labelClassName="text-xs">
                <Input value={memRequest} onChange={(e) => setMemRequest(e.target.value)} placeholder="4Gi" className="h-8 font-mono text-xs" />
              </FormField>
              <FormField label={t('namespaces.form.memLimit')} labelClassName="text-xs">
                <Input value={memLimit} onChange={(e) => setMemLimit(e.target.value)} placeholder="8Gi" className="h-8 font-mono text-xs" />
              </FormField>
              <FormField label={t('namespaces.form.podLimit')} labelClassName="text-xs" className="sm:col-span-2">
                <Input type="number" min={1} value={podLimit} onChange={(e) => setPodLimit(e.target.value)} placeholder="50" className="h-8 font-mono text-xs" />
              </FormField>
            </div>
          )}
        </div>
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
        <Button type="submit" disabled={submitting || !name.trim()}>
          {mode === 'create' ? t('namespaces.createBtn') : t('clusters.form.submitSave')}
        </Button>
      </SheetFooter>
    </form>
  );
}

export function NamespaceFormSheet({
  open,
  mode,
  target,
  onOpenChange,
  onCreate,
  onPatch,
}: NamespaceFormSheetProps) {
  const { t } = useTranslation();

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="sm:max-w-lg overflow-y-auto">
        <SheetHeader>
          <SheetTitle>
            {mode === 'create' ? t('namespaces.form.createTitle') : t('namespaces.form.editTitle')}
          </SheetTitle>
          <SheetDescription>
            {mode === 'create'
              ? t('namespaces.form.createSubtitle')
              : t('namespaces.form.editSubtitle')}
          </SheetDescription>
        </SheetHeader>
        {open && (
          <NamespaceFormInner
            key={`${mode}-${target?.name ?? 'create'}`}
            mode={mode}
            target={target}
            onClose={() => onOpenChange(false)}
            onCreate={onCreate}
            onPatch={onPatch}
          />
        )}
      </SheetContent>
    </Sheet>
  );
}
