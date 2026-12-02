import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  AlertTriangle,
  CheckCircle2,
  Copy,
  Play,
  RefreshCw,
  ShieldCheck,
  Sparkles,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type ApplyYAMLResult,
} from '@/api/modules/k8sResources';
import { ALL_NAMESPACES } from '@/hooks/use-cluster-namespace-context';
import {
  WIZARD_RESOURCE_KINDS,
  createDefaultFormState,
  formStateToYaml,
  isWorkloadWizardState,
  yamlToFormState,
  type WizardFormState,
  type WizardResourceKind,
} from '@/lib/k8s-resource-wizard';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { SectionCard } from './wizard/WizardSharedControls';
import { WorkloadFormFields } from './wizard/WorkloadFormFields';
import {
  ConfigMapFormFields,
  IngressFormFields,
  SecretFormFields,
  ServiceFormFields,
} from './wizard/ResourceFormFields';

interface ResourceCreateWizardDialogProps {
  open: boolean;
  clusterId: string;
  defaultNamespace?: string;
  namespaces?: string[];
  initialKind?: WizardResourceKind;
  onOpenChange: (open: boolean) => void;
  onCreated?: () => void;
}

export function ResourceCreateWizardDialog({
  open,
  clusterId,
  defaultNamespace,
  namespaces = [],
  initialKind = 'Deployment',
  onOpenChange,
  onCreated,
}: ResourceCreateWizardDialogProps) {
  const effectiveNS =
    defaultNamespace && defaultNamespace !== ALL_NAMESPACES ? defaultNamespace : 'default';

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open && (
        <ResourceCreateWizardContent
          key={`${initialKind}:${effectiveNS}`}
          clusterId={clusterId}
          effectiveNS={effectiveNS}
          namespaces={namespaces}
          initialKind={initialKind}
          onOpenChange={onOpenChange}
          onCreated={onCreated}
        />
      )}
    </Dialog>
  );
}

function ResourceCreateWizardContent({
  clusterId,
  effectiveNS,
  namespaces,
  initialKind,
  onOpenChange,
  onCreated,
}: {
  clusterId: string;
  effectiveNS: string;
  namespaces: string[];
  initialKind: WizardResourceKind;
  onOpenChange: (open: boolean) => void;
  onCreated?: () => void;
}) {
  const { t } = useTranslation();

  const [formState, setFormState] = useState<WizardFormState>(() =>
    createDefaultFormState(initialKind, effectiveNS),
  );
  const [yamlText, setYamlText] = useState<string>(() =>
    formStateToYaml(createDefaultFormState(initialKind, effectiveNS)),
  );
  const [yamlError, setYamlError] = useState<string>('');
  const [submitting, setSubmitting] = useState(false);
  const [result, setResult] = useState<ApplyYAMLResult | null>(null);
  const [errorMsg, setErrorMsg] = useState('');

  const updateForm = (next: WizardFormState) => {
    setFormState(next);
    setYamlText(formStateToYaml(next));
    setYamlError('');
    setResult(null);
    setErrorMsg('');
  };

  const handleNameChange = (nextName: string) => {
    const prevName = formState.name;
    if (isWorkloadWizardState(formState)) {
      const nextLabels = formState.labels.map((item) =>
        item.key === 'app' && item.value === prevName ? { ...item, value: nextName } : item,
      );
      if (formState.kind === 'StatefulSet') {
        const nextSvc = formState.serviceName === prevName ? nextName : formState.serviceName;
        updateForm({ ...formState, name: nextName, labels: nextLabels, serviceName: nextSvc });
        return;
      }
      updateForm({ ...formState, name: nextName, labels: nextLabels });
      return;
    }
    if (formState.kind === 'Service') {
      const nextSelector = formState.selector.map((item) =>
        item.key === 'app' && item.value === prevName ? { ...item, value: nextName } : item,
      );
      updateForm({ ...formState, name: nextName, selector: nextSelector });
      return;
    }
    updateForm({ ...formState, name: nextName });
  };

  const handleKindChange = (kind: WizardResourceKind) => {
    const next = createDefaultFormState(kind, formState.namespace || effectiveNS);
    updateForm(next);
  };

  const handleYamlChange = (nextYaml: string) => {
    setYamlText(nextYaml);
    setResult(null);
    setErrorMsg('');
    if (!nextYaml.trim()) {
      setYamlError(t('k8sResources.wizard.yamlEmpty'));
      return;
    }
    const parsed = yamlToFormState(nextYaml, effectiveNS);
    if (parsed.ok) {
      setFormState(parsed.state);
      setYamlError('');
    } else {
      setYamlError(parsed.error);
    }
  };

  const handleFormatFromForm = () => {
    setYamlText(formStateToYaml(formState));
    setYamlError('');
  };

  const handleCopyYaml = async () => {
    try {
      await navigator.clipboard.writeText(yamlText);
      toast.success(t('k8sResources.wizard.copiedYaml'));
    } catch {
      toast.error(t('common.error'));
    }
  };

  const runApply = async (dryRun: boolean) => {
    if (!clusterId || !yamlText.trim()) return;
    setSubmitting(true);
    setErrorMsg('');
    try {
      const res = await k8sResourcesApi.applyClusterYAML(clusterId, {
        yaml: yamlText,
        default_namespace: formState.namespace.trim() || effectiveNS,
        dry_run: dryRun,
      });
      setResult(res);
      if (dryRun) {
        toast.success(t('k8sResources.wizard.dryRunPassed'));
      } else {
        toast.success(t('k8sResources.wizard.createdSuccess'));
        onCreated?.();
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : t('common.error');
      setErrorMsg(msg);
      toast.error(msg);
    } finally {
      setSubmitting(false);
    }
  };

  const namespaceOptions = Array.from(
    new Set([effectiveNS, formState.namespace, ...namespaces].filter((n) => n && n !== ALL_NAMESPACES)),
  );

  return (
    <DialogContent className="flex max-h-[92vh] w-[96vw] flex-col overflow-hidden sm:max-w-6xl">
      <DialogHeader className="shrink-0">
        <DialogTitle className="flex items-center gap-2">
          <Sparkles className="h-5 w-5 text-primary" />
          {t('k8sResources.wizard.title')}
        </DialogTitle>
        <DialogDescription>{t('k8sResources.wizard.description')}</DialogDescription>
      </DialogHeader>

      <div className="flex shrink-0 flex-wrap items-center gap-1.5 border-b pb-3">
        {WIZARD_RESOURCE_KINDS.map((kind) => {
          const active = formState.kind === kind;
          return (
            <Button
              key={kind}
              type="button"
              size="sm"
              variant={active ? 'default' : 'outline'}
              className="h-8 text-xs"
              onClick={() => handleKindChange(kind)}
            >
              {kind}
            </Button>
          );
        })}
      </div>

      <div className="grid min-h-0 flex-1 grid-cols-1 gap-4 overflow-hidden lg:grid-cols-12">
        <div className="min-h-0 space-y-3.5 overflow-y-auto pr-1 lg:col-span-7">
          <SectionCard title={t('k8sResources.wizard.sections.basic')}>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="wizard-resource-name" className="text-xs">
                  {t('k8sResources.wizard.name')}
                </Label>
                <Input
                  id="wizard-resource-name"
                  value={formState.name}
                  onChange={(e) => handleNameChange(e.target.value)}
                  placeholder="demo-app"
                  className="h-8 font-mono text-xs"
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="wizard-resource-namespace" className="text-xs">
                  {t('k8sResources.wizard.namespace')}
                </Label>
                {namespaceOptions.length > 0 ? (
                  <Select
                    value={formState.namespace || effectiveNS}
                    onValueChange={(ns) => updateForm({ ...formState, namespace: ns })}
                  >
                    <SelectTrigger id="wizard-resource-namespace" className="h-8 font-mono text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {namespaceOptions.map((ns) => (
                        <SelectItem key={ns} value={ns} className="font-mono text-xs">
                          {ns}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                ) : (
                  <Input
                    id="wizard-resource-namespace"
                    value={formState.namespace}
                    onChange={(e) => updateForm({ ...formState, namespace: e.target.value })}
                    placeholder="default"
                    className="h-8 font-mono text-xs"
                  />
                )}
              </div>
            </div>
          </SectionCard>

          {isWorkloadWizardState(formState) && (
            <WorkloadFormFields state={formState} onChange={(next) => updateForm(next)} />
          )}

          {formState.kind === 'Service' && (
            <ServiceFormFields state={formState} onChange={(next) => updateForm(next)} />
          )}

          {formState.kind === 'Ingress' && (
            <IngressFormFields state={formState} onChange={(next) => updateForm(next)} />
          )}

          {formState.kind === 'ConfigMap' && (
            <ConfigMapFormFields state={formState} onChange={(next) => updateForm(next)} />
          )}

          {formState.kind === 'Secret' && (
            <SecretFormFields state={formState} onChange={(next) => updateForm(next)} />
          )}
        </div>

        <div className="flex min-h-[320px] flex-col overflow-hidden rounded-md border bg-muted/15 lg:col-span-5">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2">
            <div className="flex items-center gap-2">
              <span className="text-xs font-semibold">YAML</span>
              {yamlError ? (
                <Badge
                  variant="outline"
                  className="gap-1 border-amber-500/40 bg-amber-500/10 text-[11px] text-amber-600 dark:text-amber-400"
                >
                  <AlertTriangle className="h-3 w-3" />
                  {t('k8sResources.wizard.syncPaused')}
                </Badge>
              ) : (
                <Badge
                  variant="outline"
                  className="gap-1 border-emerald-500/40 bg-emerald-500/10 text-[11px] text-emerald-600 dark:text-emerald-400"
                >
                  <CheckCircle2 className="h-3 w-3" />
                  {t('k8sResources.wizard.synced')}
                </Badge>
              )}
            </div>
            <div className="flex items-center gap-1">
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-7 px-2 text-xs"
                onClick={handleFormatFromForm}
                title={t('k8sResources.wizard.resetFromForm')}
              >
                <RefreshCw className="mr-1 h-3 w-3" />
                {t('k8sResources.wizard.format')}
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-7 px-2 text-xs"
                onClick={() => void handleCopyYaml()}
              >
                <Copy className="mr-1 h-3 w-3" />
                {t('k8sResources.wizard.copy')}
              </Button>
            </div>
          </div>

          {yamlError && (
            <div className="border-b border-amber-500/30 bg-amber-500/10 px-3 py-1.5 font-mono text-[11px] text-amber-700 dark:text-amber-300">
              {yamlError}
            </div>
          )}

          <textarea
            aria-label="YAML Editor"
            value={yamlText}
            onChange={(e) => handleYamlChange(e.target.value)}
            spellCheck={false}
            className="min-h-0 flex-1 resize-none bg-background p-3 font-mono text-xs leading-relaxed focus:outline-none"
          />
        </div>
      </div>

      {errorMsg && (
        <div className="shrink-0 rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">
          {errorMsg}
        </div>
      )}

      {result && result.items.length > 0 && (
        <div className="shrink-0 space-y-1.5 rounded-md border bg-muted/30 p-2.5">
          <div className="flex items-center gap-1.5 text-xs font-medium">
            <CheckCircle2 className="h-4 w-4 text-emerald-500" />
            {result.dry_run
              ? t('k8sResources.wizard.dryRunPassed')
              : t('k8sResources.wizard.createdSuccess')}
          </div>
          <div className="flex flex-wrap gap-1.5">
            {result.items.map((item, idx) => (
              <Badge key={idx} variant="secondary" className="font-mono text-[11px]">
                {item.kind}/{item.namespace ? `${item.namespace}/` : ''}
                {item.name} · {item.action}
              </Badge>
            ))}
          </div>
        </div>
      )}

      <DialogFooter className="shrink-0 gap-2 border-t pt-3">
        <Button
          type="button"
          variant="outline"
          onClick={() => onOpenChange(false)}
          disabled={submitting}
        >
          {t('k8sResources.wizard.cancel')}
        </Button>
        <Button
          type="button"
          variant="secondary"
          disabled={submitting || !yamlText.trim()}
          onClick={() => void runApply(true)}
        >
          <ShieldCheck className="mr-1.5 h-4 w-4" />
          {t('k8sResources.applyYaml.dryRunBtn')}
        </Button>
        <Button
          type="button"
          disabled={submitting || !yamlText.trim()}
          onClick={() => void runApply(false)}
        >
          <Play className="mr-1.5 h-4 w-4" />
          {t('k8sResources.wizard.submit')}
        </Button>
      </DialogFooter>
    </DialogContent>
  );
}
