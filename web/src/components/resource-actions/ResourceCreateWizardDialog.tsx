import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AlertCircle, AlertTriangle, CheckCircle2, Copy, Play, RefreshCw, ShieldCheck, Sparkles } from 'lucide-react';
import { toast } from 'sonner';
import { k8sResourcesApi, type ApplyYAMLResult } from '@/api/modules/k8sResources';
import { ALL_NAMESPACES } from '@/hooks/use-cluster-namespace-context';
import {
  WIZARD_RESOURCE_KINDS, createDefaultFormState, formStateToYaml, isClusterScopedWizardKind,
  isWorkloadWizardState, validateWizardFormState, yamlToFormState,
  type WizardFormState, type WizardResourceKind,
} from '@/lib/k8s-resource-wizard';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { LineNumberedYamlEditor } from './YamlEditorWithDiff';
import { SectionCard } from './wizard/WizardSharedControls';
import { WorkloadFormFields } from './wizard/WorkloadFormFields';
import {
  ConfigMapFormFields, GatewayFormFields, HPAFormFields, HTTPRouteFormFields,
  IngressFormFields, NetworkPolicyFormFields, PDBFormFields, PVCFormFields,
  SecretFormFields, ServiceAccountFormFields, ServiceFormFields, StorageClassFormFields,
} from './wizard/ResourceFormFields';

interface ResourceCreateWizardDialogProps {
  open: boolean; clusterId: string; defaultNamespace?: string; namespaces?: string[];
  initialKind?: WizardResourceKind; onOpenChange: (open: boolean) => void; onCreated?: () => void;
}

export function ResourceCreateWizardDialog({ open, clusterId, defaultNamespace, namespaces = [], initialKind = 'Deployment', onOpenChange, onCreated }: ResourceCreateWizardDialogProps) {
  const effectiveNS = defaultNamespace && defaultNamespace !== ALL_NAMESPACES ? defaultNamespace : 'default';
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open && (
        <ResourceCreateWizardContent key={`${initialKind}:${effectiveNS}`} clusterId={clusterId} effectiveNS={effectiveNS} namespaces={namespaces} initialKind={initialKind} onOpenChange={onOpenChange} onCreated={onCreated} />
      )}
    </Dialog>
  );
}

function ResourceCreateWizardContent({
  clusterId, effectiveNS, namespaces, initialKind, onOpenChange, onCreated,
}: { clusterId: string; effectiveNS: string; namespaces: string[]; initialKind: WizardResourceKind; onOpenChange: (open: boolean) => void; onCreated?: () => void }) {
  const { t } = useTranslation();
  const [formState, setFormState] = useState<WizardFormState>(() => createDefaultFormState(initialKind, effectiveNS));
  const [baseManifest, setBaseManifest] = useState<Record<string, unknown> | undefined>(undefined);
  const [yamlText, setYamlText] = useState<string>(() => formStateToYaml(createDefaultFormState(initialKind, effectiveNS)));
  const [yamlError, setYamlError] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [result, setResult] = useState<ApplyYAMLResult | null>(null);
  const [errorMsg, setErrorMsg] = useState('');

  const validationIssues = useMemo(() => validateWizardFormState(formState), [formState]);

  const updateForm = (next: WizardFormState, nextBase?: Record<string, unknown> | null) => {
    const resolvedBase = nextBase === null ? undefined : (nextBase ?? baseManifest);
    if (nextBase === null) setBaseManifest(undefined);
    setFormState(next);
    setYamlText(formStateToYaml(next, resolvedBase));
    setYamlError('');
    setResult(null);
    setErrorMsg('');
  };

  const handleNameChange = (nextName: string) => {
    const prevName = formState.name;
    const syncApp = (list: { key: string; value: string }[]) => list.map((it) => (it.key === 'app' && it.value === prevName ? { ...it, value: nextName } : it));
    if (isWorkloadWizardState(formState)) {
      const nextLabels = syncApp(formState.labels);
      updateForm(formState.kind === 'StatefulSet'
        ? { ...formState, name: nextName, labels: nextLabels, serviceName: formState.serviceName === prevName ? nextName : formState.serviceName }
        : { ...formState, name: nextName, labels: nextLabels });
    } else if (formState.kind === 'Service') {
      updateForm({ ...formState, name: nextName, selector: syncApp(formState.selector) });
    } else {
      updateForm({ ...formState, name: nextName });
    }
  };

  const handleYamlChange = (nextYaml: string) => {
    setYamlText(nextYaml); setResult(null); setErrorMsg('');
    if (!nextYaml.trim()) { setYamlError(t('k8sResources.wizard.yamlEmpty')); return; }
    const parsed = yamlToFormState(nextYaml, effectiveNS);
    if (parsed.ok) {
      setFormState(parsed.state);
      setBaseManifest(parsed.rawManifest);
      setYamlError('');
    } else {
      setYamlError(parsed.error);
    }
  };

  const runApply = async (dryRun: boolean) => {
    if (!clusterId || !yamlText.trim()) return;
    if (!dryRun && validationIssues.length > 0 && !yamlError) {
      setErrorMsg(validationIssues[0].message);
      return;
    }
    setSubmitting(true); setErrorMsg('');
    try {
      const res = await k8sResourcesApi.applyClusterYAML(clusterId, { yaml: yamlText, default_namespace: formState.namespace.trim() || effectiveNS, dry_run: dryRun });
      setResult(res);
      toast.success(t(dryRun ? 'k8sResources.wizard.dryRunPassed' : 'k8sResources.wizard.createdSuccess'));
      if (!dryRun) onCreated?.();
    } catch (err) {
      const msg = err instanceof Error ? err.message : t('common.error');
      setErrorMsg(msg); toast.error(msg);
    } finally { setSubmitting(false); }
  };

  const namespaceOptions = Array.from(new Set([effectiveNS, formState.namespace, ...namespaces].filter((n) => n && n !== ALL_NAMESPACES)));
  const clusterScoped = isClusterScopedWizardKind(formState.kind);

  return (
    <DialogContent className="flex max-h-[92vh] w-[96vw] flex-col overflow-hidden sm:max-w-6xl">
      <DialogHeader className="shrink-0">
        <DialogTitle className="flex items-center gap-2"><Sparkles className="h-5 w-5 text-primary" />{t('k8sResources.wizard.title')}</DialogTitle>
        <DialogDescription>{t('k8sResources.wizard.description')}</DialogDescription>
      </DialogHeader>

      <div className="flex shrink-0 flex-wrap items-center gap-1.5 border-b pb-3">
        {WIZARD_RESOURCE_KINDS.map((kind) => (
          <Button
            key={kind}
            type="button"
            size="sm"
            variant={formState.kind === kind ? 'default' : 'outline'}
            className="h-7 px-2.5 text-xs"
            onClick={() => updateForm(createDefaultFormState(kind, formState.namespace || effectiveNS), null)}
          >
            {kind}
          </Button>
        ))}
      </div>

      <div className="grid min-h-0 flex-1 grid-cols-1 gap-4 overflow-hidden lg:grid-cols-12">
        <div className="min-h-0 space-y-3.5 overflow-y-auto pr-1 lg:col-span-7">
          <SectionCard title={t('k8sResources.wizard.sections.basic')}>
            <div className={`grid grid-cols-1 gap-3 ${clusterScoped ? '' : 'sm:grid-cols-2'}`}>
              <div className="space-y-1.5">
                <Label htmlFor="wizard-resource-name" className="text-xs">{t('k8sResources.wizard.name')}</Label>
                <Input id="wizard-resource-name" value={formState.name} onChange={(e) => handleNameChange(e.target.value)} placeholder="demo-app" className="h-8 font-mono text-xs" />
              </div>
              {!clusterScoped && (
                <div className="space-y-1.5">
                  <Label htmlFor="wizard-resource-namespace" className="text-xs">{t('k8sResources.wizard.namespace')}</Label>
                  {namespaceOptions.length > 0 ? (
                    <Select value={formState.namespace || effectiveNS} onValueChange={(ns) => updateForm({ ...formState, namespace: ns })}>
                      <SelectTrigger id="wizard-resource-namespace" className="h-8 font-mono text-xs"><SelectValue /></SelectTrigger>
                      <SelectContent>{namespaceOptions.map((ns) => <SelectItem key={ns} value={ns} className="font-mono text-xs">{ns}</SelectItem>)}</SelectContent>
                    </Select>
                  ) : (
                    <Input id="wizard-resource-namespace" value={formState.namespace} onChange={(e) => updateForm({ ...formState, namespace: e.target.value })} placeholder="default" className="h-8 font-mono text-xs" />
                  )}
                </div>
              )}
            </div>
            {validationIssues.length > 0 && (
              <div className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-2.5 py-2 text-xs text-amber-700 dark:text-amber-300">
                <AlertCircle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                <ul className="list-disc space-y-0.5 pl-4">
                  {validationIssues.slice(0, 3).map((issue) => (
                    <li key={issue.field}>{issue.message}</li>
                  ))}
                </ul>
              </div>
            )}
          </SectionCard>

          {isWorkloadWizardState(formState) && <WorkloadFormFields state={formState} onChange={updateForm} />}
          {formState.kind === 'Service' && <ServiceFormFields state={formState} onChange={updateForm} />}
          {formState.kind === 'Ingress' && <IngressFormFields state={formState} onChange={updateForm} />}
          {formState.kind === 'ConfigMap' && <ConfigMapFormFields state={formState} onChange={updateForm} />}
          {formState.kind === 'Secret' && <SecretFormFields state={formState} onChange={updateForm} />}
          {formState.kind === 'PersistentVolumeClaim' && <PVCFormFields state={formState} onChange={updateForm} />}
          {formState.kind === 'StorageClass' && <StorageClassFormFields state={formState} onChange={updateForm} />}
          {formState.kind === 'Gateway' && <GatewayFormFields state={formState} onChange={updateForm} />}
          {formState.kind === 'HTTPRoute' && <HTTPRouteFormFields state={formState} onChange={updateForm} />}
          {formState.kind === 'HorizontalPodAutoscaler' && <HPAFormFields state={formState} onChange={updateForm} />}
          {formState.kind === 'PodDisruptionBudget' && <PDBFormFields state={formState} onChange={updateForm} />}
          {formState.kind === 'NetworkPolicy' && <NetworkPolicyFormFields state={formState} onChange={updateForm} />}
          {formState.kind === 'ServiceAccount' && <ServiceAccountFormFields state={formState} onChange={updateForm} />}
        </div>

        <div className="flex min-h-[320px] flex-col overflow-hidden rounded-md border bg-muted/15 lg:col-span-5">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2">
            <div className="flex items-center gap-2">
              <span className="text-xs font-semibold">YAML</span>
              {yamlError ? (
                <Badge variant="outline" className="gap-1 border-amber-500/40 bg-amber-500/10 text-[11px] text-amber-600 dark:text-amber-400">
                  <AlertTriangle className="h-3 w-3" />{t('k8sResources.wizard.syncPaused')}
                </Badge>
              ) : (
                <Badge variant="outline" className="gap-1 border-emerald-500/40 bg-emerald-500/10 text-[11px] text-emerald-600 dark:text-emerald-400">
                  <CheckCircle2 className="h-3 w-3" />{t('k8sResources.wizard.synced')}
                </Badge>
              )}
            </div>
            <div className="flex items-center gap-1">
              <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => { setYamlText(formStateToYaml(formState, baseManifest)); setYamlError(''); }} title={t('k8sResources.wizard.resetFromForm')}>
                <RefreshCw className="mr-1 h-3 w-3" />{t('k8sResources.wizard.format')}
              </Button>
              <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={async () => { try { await navigator.clipboard.writeText(yamlText); toast.success(t('k8sResources.wizard.copiedYaml')); } catch { toast.error(t('common.error')); } }}>
                <Copy className="mr-1 h-3 w-3" />{t('k8sResources.wizard.copy')}
              </Button>
            </div>
          </div>
          {yamlError && <div className="border-b border-amber-500/30 bg-amber-500/10 px-3 py-1.5 font-mono text-[11px] text-amber-700 dark:text-amber-300">{yamlError}</div>}
          <LineNumberedYamlEditor
            ariaLabel="YAML Editor"
            value={yamlText}
            onChange={handleYamlChange}
            minHeight={280}
            fillHeight
            className="rounded-none border-0"
          />
        </div>
      </div>

      {errorMsg && <div className="shrink-0 rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">{errorMsg}</div>}
      {result && result.items.length > 0 && (
        <div className="shrink-0 space-y-1.5 rounded-md border bg-muted/30 p-2.5">
          <div className="flex items-center gap-1.5 text-xs font-medium">
            <CheckCircle2 className="h-4 w-4 text-emerald-500" />
            {t(result.dry_run ? 'k8sResources.wizard.dryRunPassed' : 'k8sResources.wizard.createdSuccess')}
          </div>
          <div className="flex flex-wrap gap-1.5">
            {result.items.map((it, i) => (
              <Badge key={i} variant="secondary" className="font-mono text-[11px]">
                {it.api_version} · {it.kind}/{it.namespace ? `${it.namespace}/` : ''}{it.name} · {it.action}
              </Badge>
            ))}
          </div>
        </div>
      )}

      <DialogFooter className="shrink-0 gap-2 border-t pt-3">
        <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={submitting}>{t('k8sResources.wizard.cancel')}</Button>
        <Button type="button" variant="secondary" disabled={submitting || !yamlText.trim()} onClick={() => void runApply(true)}><ShieldCheck className="mr-1.5 h-4 w-4" />{t('k8sResources.applyYaml.dryRunBtn')}</Button>
        <Button type="button" disabled={submitting || !yamlText.trim() || Boolean(yamlError) || validationIssues.length > 0} onClick={() => void runApply(false)}><Play className="mr-1.5 h-4 w-4" />{t('k8sResources.wizard.submit')}</Button>
      </DialogFooter>
    </DialogContent>
  );
}
