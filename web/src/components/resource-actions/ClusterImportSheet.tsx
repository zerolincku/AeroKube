import React, { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Upload, CheckCircle2, AlertTriangle, XCircle, Wifi, Plus, Trash2 } from 'lucide-react';
import type {
  Cluster, ClusterCreateInput, ClusterCredentialInput, ClusterEnvironment,
  ClusterTestConnectionInput, ClusterTestConnectionResult,
} from '@/api/modules/clusters';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { FormField } from '@/components/ui/form-field';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Textarea } from '@/components/ui/textarea';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet';

interface ClusterImportSheetProps {
  open: boolean;
  mode: 'create' | 'credential';
  targetCluster?: Cluster | null;
  onOpenChange: (open: boolean) => void;
  onTestConnection: (input: ClusterTestConnectionInput) => Promise<ClusterTestConnectionResult>;
  onCreate: (input: ClusterCreateInput) => Promise<void>;
  onRotateCredential: (clusterId: string, input: ClusterCredentialInput) => Promise<void>;
}

const ENVS: ClusterEnvironment[] = ['dev', 'test', 'staging', 'prod'];
const slugifyCode = (raw: string) => raw.toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 64);

function ClusterImportFormBody({
  mode, targetCluster, onClose, onTestConnection, onCreate, onRotateCredential,
}: Omit<ClusterImportSheetProps, 'open' | 'onOpenChange'> & { onClose: () => void }) {
  const { t } = useTranslation();
  const fileInputRef = useRef<HTMLInputElement>(null);
  const [name, setName] = useState('');
  const [code, setCode] = useState('');
  const [codeTouched, setCodeTouched] = useState(false);
  const [environment, setEnvironment] = useState<ClusterEnvironment>('dev');
  const [region, setRegion] = useState('');
  const [description, setDescription] = useState('');
  const [labelRows, setLabelRows] = useState<Array<{ key: string; value: string }>>([]);
  const [proxyUrl, setProxyUrl] = useState(mode === 'credential' ? (targetCluster?.proxy_url ?? '') : '');
  const [insecureSkipTls, setInsecureSkipTls] = useState(mode === 'credential' ? Boolean(targetCluster?.insecure_skip_tls_verify) : false);
  const [kubeconfig, setKubeconfig] = useState('');
  const [testing, setTesting] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [precheck, setPrecheck] = useState<ClusterTestConnectionResult | null>(null);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const handleNameChange = (val: string) => {
    setName(val);
    if (!codeTouched) {
      const candidate = slugifyCode(val);
      if (/^[a-z]/.test(candidate)) setCode(candidate);
    }
  };

  const handleFileLoad = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    setKubeconfig(await file.text());
    setPrecheck(null); setErrorMsg(null);
    e.target.value = '';
  };

  const handleTest = async () => {
    if (!kubeconfig.trim()) return;
    setTesting(true); setErrorMsg(null);
    try {
      setPrecheck(await onTestConnection({
        kubeconfig, proxy_url: proxyUrl.trim() || undefined,
        insecure_skip_tls_verify: insecureSkipTls,
        exclude_cluster_id: mode === 'credential' ? targetCluster?.id : undefined,
      }));
    } catch (err) {
      setPrecheck(null);
      setErrorMsg(err instanceof Error ? err.message : String(err));
    } finally { setTesting(false); }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true); setErrorMsg(null);
    try {
      if (mode === 'create') {
        const labels: Record<string, string> = {};
        labelRows.forEach((row) => {
          const k = row.key.trim();
          if (k) labels[k] = row.value.trim();
        });
        await onCreate({
          name: name.trim(), code: code.trim(), environment,
          region: region.trim() || undefined, description: description.trim() || undefined,
          labels: Object.keys(labels).length > 0 ? labels : undefined,
          proxy_url: proxyUrl.trim() || undefined, insecure_skip_tls_verify: insecureSkipTls, kubeconfig,
        });
      } else if (targetCluster) {
        await onRotateCredential(targetCluster.id, {
          kubeconfig, proxy_url: proxyUrl.trim(), insecure_skip_tls_verify: insecureSkipTls, version: targetCluster.version,
        });
      }
      onClose();
    } catch (err) { setErrorMsg(err instanceof Error ? err.message : String(err)); } finally { setSubmitting(false); }
  };

  return (
    <>
      <SheetHeader>
        <SheetTitle>{t(mode === 'create' ? 'clusters.form.importTitle' : 'clusters.form.credentialTitle')}</SheetTitle>
        <SheetDescription>{t(mode === 'create' ? 'clusters.form.importSubtitle' : 'clusters.form.credentialSubtitle')}</SheetDescription>
      </SheetHeader>

      <form onSubmit={handleSubmit} className="space-y-5">
        {mode === 'create' && (
          <div className="space-y-3.5">
            <p className="text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">{t('clusters.form.stepBasic')}</p>
            <div className="grid gap-4 sm:grid-cols-2">
              <FormField htmlFor="cluster-name" label={t('clusters.form.name')}>
                <Input id="cluster-name" value={name} onChange={(e) => handleNameChange(e.target.value)} placeholder={t('clusters.form.namePlaceholder')} required />
              </FormField>
              <FormField htmlFor="cluster-code" label={t('clusters.form.code')}>
                <Input id="cluster-code" value={code} onChange={(e) => { setCodeTouched(true); setCode(e.target.value.toLowerCase()); }} placeholder={t('clusters.form.codePlaceholder')} required />
              </FormField>
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <FormField htmlFor="cluster-env" label={t('clusters.form.environment')}>
                <Select value={environment} onValueChange={(v) => setEnvironment(v as ClusterEnvironment)}>
                  <SelectTrigger id="cluster-env"><SelectValue /></SelectTrigger>
                  <SelectContent>{ENVS.map((env) => <SelectItem key={env} value={env}>{t(`clusters.env.${env}`)}</SelectItem>)}</SelectContent>
                </Select>
              </FormField>
              <FormField htmlFor="cluster-region" label={t('clusters.form.region')}>
                <Input id="cluster-region" value={region} onChange={(e) => setRegion(e.target.value)} placeholder={t('clusters.form.regionPlaceholder')} />
              </FormField>
            </div>
            <FormField htmlFor="cluster-desc" label={t('clusters.form.description')}>
              <Input id="cluster-desc" value={description} onChange={(e) => setDescription(e.target.value)} placeholder={t('clusters.form.descriptionPlaceholder')} />
            </FormField>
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
                <div className="space-y-2">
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
          </div>
        )}

        <div className="space-y-3.5 border-t pt-4">
          <p className="text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">{t('clusters.form.stepNetwork')}</p>
          <FormField htmlFor="cluster-proxy" label={t('clusters.form.proxyUrl')} tooltip={t('clusters.form.proxyHelp')}>
            <Input id="cluster-proxy" value={proxyUrl} onChange={(e) => { setProxyUrl(e.target.value); setPrecheck(null); }} placeholder={t('clusters.form.proxyPlaceholder')} />
          </FormField>
          <div className="flex items-start justify-between gap-3 rounded-lg border bg-muted/20 p-3">
            <div className="space-y-0.5">
              <Label htmlFor="cluster-insecure-tls" className="cursor-pointer text-sm font-medium">{t('clusters.form.insecureSkipTls')}</Label>
              <p className="text-xs text-muted-foreground">{t('clusters.form.insecureSkipTlsHint')}</p>
            </div>
            <Switch id="cluster-insecure-tls" checked={insecureSkipTls} onCheckedChange={(c) => { setInsecureSkipTls(c); setPrecheck(null); }} />
          </div>
        </div>

        <div className="space-y-3 border-t pt-4">
          <p className="text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">{t('clusters.form.stepCredential')}</p>
          <FormField
            htmlFor="cluster-kubeconfig"
            label={t('clusters.form.kubeconfig')}
            action={
              <>
                <input ref={fileInputRef} type="file" accept=".yaml,.yml,.conf,.config,text/plain" className="hidden" onChange={handleFileLoad} />
                <Button type="button" variant="outline" size="sm" className="h-7 text-xs" onClick={() => fileInputRef.current?.click()}>
                  <Upload className="mr-1.5 h-3.5 w-3.5" />{t('clusters.form.uploadFileHint')}
                </Button>
              </>
            }
          >
            <Textarea id="cluster-kubeconfig" value={kubeconfig} onChange={(e) => { setKubeconfig(e.target.value); setPrecheck(null); }} placeholder={t('clusters.form.kubeconfigPlaceholder')} className="min-h-[180px] font-mono text-xs" required />
          </FormField>
        </div>

        {precheck && (
          <Alert
            variant={precheck.reachable && !precheck.duplicate_cluster_code ? 'default' : 'destructive'}
            className={
              precheck.reachable && !precheck.duplicate_cluster_code && precheck.status === 'degraded'
                ? 'border-amber-500/50 bg-amber-500/10 text-amber-900 dark:text-amber-200'
                : undefined
            }
          >
            <AlertDescription className="flex items-start gap-2 text-xs">
              {precheck.reachable && !precheck.duplicate_cluster_code ? (
                <>
                  {precheck.status === 'degraded'
                    ? <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
                    : <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-600" />}
                  <div className="space-y-1">
                    <div className="flex flex-wrap items-center gap-1.5 font-medium">
                      <span>{t('clusters.form.precheckSuccess', { version: precheck.kubernetes_version, ready: precheck.node_ready_count, total: precheck.node_count, latency: precheck.api_latency_ms })}</span>
                      {precheck.status === 'degraded' && (
                        <Badge variant="outline" className="border-amber-500/50 bg-amber-500/15 text-[10px] text-amber-700 dark:text-amber-300">
                          {t('clusters.status.degraded')}
                        </Badge>
                      )}
                    </div>
                    {precheck.status === 'degraded' && precheck.message && (
                      <div className="text-amber-800 dark:text-amber-300">{precheck.message}</div>
                    )}
                    <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 font-mono text-[11px] text-muted-foreground">
                      <span>{t('clusters.form.precheckNamespaces', { defaultValue: 'Namespaces: {{count}}', count: precheck.namespace_count })}</span>
                      <span>{t('clusters.form.precheckPods', { defaultValue: 'Pods: {{count}}', count: precheck.pod_count })}</span>
                      {precheck.cluster_uid && (
                        <span>UID: {precheck.cluster_uid}</span>
                      )}
                    </div>
                    {precheck.api_server_url && <div className="font-mono text-[11px] text-muted-foreground">{precheck.api_server_url}</div>}
                  </div>
                </>
              ) : precheck.duplicate_cluster_code ? (
                <>
                  <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
                  <span>{t('clusters.form.precheckDuplicate', { name: precheck.duplicate_cluster_name, code: precheck.duplicate_cluster_code })}</span>
                </>
              ) : (
                <>
                  <XCircle className="mt-0.5 h-4 w-4 shrink-0" />
                  <span>{t('clusters.form.precheckFailed', { message: precheck.message })}</span>
                </>
              )}
            </AlertDescription>
          </Alert>
        )}

        {errorMsg && <Alert variant="destructive"><AlertDescription className="text-xs">{errorMsg}</AlertDescription></Alert>}

        <SheetFooter className="flex flex-col-reverse gap-2 pt-3 sm:flex-row sm:justify-between">
          <Button type="button" variant="secondary" disabled={!kubeconfig.trim() || testing || submitting} onClick={handleTest}>
            <Wifi className="mr-1.5 h-4 w-4" />{testing ? t('clusters.form.testing') : t('clusters.form.testBtn')}
          </Button>
          <div className="flex items-center gap-2">
            <Button type="button" variant="outline" disabled={submitting} onClick={onClose}>{t('clusters.form.cancel')}</Button>
            <Button type="submit" disabled={submitting || !kubeconfig.trim() || Boolean(precheck?.duplicate_cluster_code) || (mode === 'create' && (!name.trim() || !code.trim()))}>
              {t(mode === 'create' ? 'clusters.form.submitImport' : 'clusters.form.submitSave')}
            </Button>
          </div>
        </SheetFooter>
      </form>
    </>
  );
}

export function ClusterImportSheet({ open, mode, targetCluster, onOpenChange, onTestConnection, onCreate, onRotateCredential }: ClusterImportSheetProps) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="sm:max-w-xl overflow-y-auto">
        {open && (
          <ClusterImportFormBody
            key={`${mode}:${targetCluster?.id ?? 'new'}:${targetCluster?.version ?? 0}`}
            mode={mode} targetCluster={targetCluster} onClose={() => onOpenChange(false)}
            onTestConnection={onTestConnection} onCreate={onCreate} onRotateCredential={onRotateCredential}
          />
        )}
      </SheetContent>
    </Sheet>
  );
}
