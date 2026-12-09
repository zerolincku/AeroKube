import React, { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Plus, Trash2 } from 'lucide-react';
import type { Cluster, ClusterEnvironment, ClusterPatchInput } from '@/api/modules/clusters';
import { Button } from '@/components/ui/button';
import { FormField } from '@/components/ui/form-field';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Textarea } from '@/components/ui/textarea';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';

const ENVS: ClusterEnvironment[] = ['dev', 'test', 'staging', 'prod'];

function ClusterEditForm({ cluster, onClose, onSave }: {
  cluster: Cluster; onClose: () => void; onSave: (clusterId: string, data: ClusterPatchInput) => Promise<void>;
}) {
  const { t } = useTranslation();
  const [name, setName] = useState(cluster.name);
  const [environment, setEnvironment] = useState<ClusterEnvironment>(cluster.environment);
  const [region, setRegion] = useState(cluster.region);
  const [description, setDescription] = useState(cluster.description);
  const [proxyUrl, setProxyUrl] = useState(cluster.proxy_url ?? '');
  const [insecureSkipTls, setInsecureSkipTls] = useState(Boolean(cluster.insecure_skip_tls_verify));
  const [labelRows, setLabelRows] = useState<Array<{ key: string; value: string }>>(() =>
    Object.entries(cluster.labels ?? {})
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([key, value]) => ({ key, value })),
  );
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true); setErrorMsg(null);
    try {
      const labels: Record<string, string> = {};
      labelRows.forEach((row) => {
        const k = row.key.trim();
        if (k) labels[k] = row.value.trim();
      });
      await onSave(cluster.id, {
        name: name.trim(),
        environment,
        region: region.trim(),
        description: description.trim(),
        proxy_url: proxyUrl.trim(),
        insecure_skip_tls_verify: insecureSkipTls,
        labels,
        version: cluster.version,
      });
      onClose();
    } catch (err) { setErrorMsg(err instanceof Error ? err.message : String(err)); } finally { setSubmitting(false); }
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-4">
      <FormField htmlFor="edit-cluster-name" label={t('clusters.form.name')}>
        <Input id="edit-cluster-name" value={name} onChange={(e) => setName(e.target.value)} required />
      </FormField>
      <div className="grid gap-4 sm:grid-cols-2">
        <FormField htmlFor="edit-cluster-env" label={t('clusters.form.environment')}>
          <Select value={environment} onValueChange={(v) => setEnvironment(v as ClusterEnvironment)}>
            <SelectTrigger id="edit-cluster-env"><SelectValue /></SelectTrigger>
            <SelectContent>{ENVS.map((env) => <SelectItem key={env} value={env}>{t(`clusters.env.${env}`)}</SelectItem>)}</SelectContent>
          </Select>
        </FormField>
        <FormField htmlFor="edit-cluster-region" label={t('clusters.form.region')}>
          <Input id="edit-cluster-region" value={region} onChange={(e) => setRegion(e.target.value)} />
        </FormField>
      </div>
      <FormField htmlFor="edit-cluster-proxy" label={t('clusters.form.proxyUrl')} tooltip={t('clusters.form.proxyHelp')}>
        <Input id="edit-cluster-proxy" value={proxyUrl} onChange={(e) => setProxyUrl(e.target.value)} placeholder={t('clusters.form.proxyPlaceholder')} />
      </FormField>
      <div className="flex items-start justify-between gap-3 rounded-lg border bg-muted/20 p-3">
        <div className="space-y-0.5">
          <Label htmlFor="edit-cluster-insecure-tls" className="cursor-pointer text-sm font-medium">{t('clusters.form.insecureSkipTls')}</Label>
          <p className="text-xs text-muted-foreground">{t('clusters.form.insecureSkipTlsHint')}</p>
        </div>
        <Switch id="edit-cluster-insecure-tls" checked={insecureSkipTls} onCheckedChange={setInsecureSkipTls} />
      </div>
      <div className="space-y-2">
        <div className="flex items-center justify-between">
          <Label className="text-xs font-medium">{t('clusters.detail.labels')}</Label>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-7 text-xs"
            onClick={() => setLabelRows((prev) => [...prev, { key: '', value: '' }])}
          >
            <Plus className="mr-1 h-3.5 w-3.5" />
            {t('clusters.form.addLabel', { defaultValue: 'Add Label' })}
          </Button>
        </div>
        {labelRows.length > 0 && (
          <div className="max-h-36 space-y-2 overflow-y-auto pr-1">
            {labelRows.map((row, idx) => (
              <div key={idx} className="grid grid-cols-12 items-center gap-2">
                <Input
                  value={row.key}
                  onChange={(e) => setLabelRows((prev) => prev.map((r, i) => (i === idx ? { ...r, key: e.target.value } : r)))}
                  placeholder={t('namespaces.form.labelKeyPlaceholder')}
                  className="col-span-5 font-mono text-xs"
                />
                <Input
                  value={row.value}
                  onChange={(e) => setLabelRows((prev) => prev.map((r, i) => (i === idx ? { ...r, value: e.target.value } : r)))}
                  placeholder={t('namespaces.form.labelValPlaceholder')}
                  className="col-span-6 font-mono text-xs"
                />
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="col-span-1 h-8 w-8 text-destructive"
                  aria-label={t('common.actions.remove')}
                  onClick={() => setLabelRows((prev) => prev.filter((_, i) => i !== idx))}
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </Button>
              </div>
            ))}
          </div>
        )}
      </div>
      <FormField htmlFor="edit-cluster-desc" label={t('clusters.form.description')}>
        <Textarea id="edit-cluster-desc" value={description} onChange={(e) => setDescription(e.target.value)} rows={3} />
      </FormField>
      {errorMsg && <Alert variant="destructive"><AlertDescription className="text-xs">{errorMsg}</AlertDescription></Alert>}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>{t('clusters.form.cancel')}</Button>
        <Button type="submit" disabled={submitting || !name.trim()}>{t('clusters.form.submitSave')}</Button>
      </DialogFooter>
    </form>
  );
}

export function ClusterEditDialog({ cluster, open, onOpenChange, onSave }: {
  cluster: Cluster | null; open: boolean; onOpenChange: (open: boolean) => void;
  onSave: (clusterId: string, data: ClusterPatchInput) => Promise<void>;
}) {
  const { t } = useTranslation();
  if (!cluster) return null;
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t('clusters.form.editTitle')}</DialogTitle>
          <DialogDescription>{t('clusters.form.editSubtitle')}</DialogDescription>
        </DialogHeader>
        {open && <ClusterEditForm key={`${cluster.id}-${cluster.version}`} cluster={cluster} onClose={() => onOpenChange(false)} onSave={onSave} />}
      </DialogContent>
    </Dialog>
  );
}
