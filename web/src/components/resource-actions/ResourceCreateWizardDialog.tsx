import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  AlertTriangle,
  CheckCircle2,
  Copy,
  Play,
  Plus,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  Trash2,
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
  type ConfigMapFormState,
  type IngressFormState,
  type KVEntry,
  type ProbeSpec,
  type SecretFormState,
  type ServiceFormState,
  type VolumeSourceType,
  type WizardFormState,
  type WizardResourceKind,
  type WorkloadWizardFormState,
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

interface ResourceCreateWizardDialogProps {
  open: boolean;
  clusterId: string;
  defaultNamespace?: string;
  namespaces?: string[];
  initialKind?: WizardResourceKind;
  onOpenChange: (open: boolean) => void;
  onCreated?: () => void;
}

function SectionCard({
  title,
  action,
  children,
}: {
  title: string;
  action?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <div className="space-y-3 rounded-md border bg-card p-3.5">
      <div className="flex items-center justify-between gap-2">
        <h4 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
          {title}
        </h4>
        {action}
      </div>
      {children}
    </div>
  );
}

function KVListEditor({
  items,
  keyPlaceholder,
  valuePlaceholder,
  addLabel,
  multilineValue = false,
  onChange,
}: {
  items: KVEntry[];
  keyPlaceholder: string;
  valuePlaceholder: string;
  addLabel: string;
  multilineValue?: boolean;
  onChange: (next: KVEntry[]) => void;
}) {
  return (
    <div className="space-y-2">
      {items.map((entry, idx) => (
        <div key={idx} className="flex items-start gap-2">
          <Input
            value={entry.key}
            onChange={(e) => {
              const next = [...items];
              next[idx] = { ...entry, key: e.target.value };
              onChange(next);
            }}
            placeholder={keyPlaceholder}
            className="h-8 flex-1 font-mono text-xs"
          />
          {multilineValue ? (
            <textarea
              value={entry.value}
              onChange={(e) => {
                const next = [...items];
                next[idx] = { ...entry, value: e.target.value };
                onChange(next);
              }}
              placeholder={valuePlaceholder}
              rows={entry.value.includes('\n') ? Math.min(6, entry.value.split('\n').length) : 1}
              className={
                entry.value.includes('\n')
                  ? 'min-h-8 flex-[1.5] resize-y rounded-md border bg-background px-2.5 py-1.5 font-mono text-xs leading-5 focus:outline-none focus:ring-2 focus:ring-ring'
                  : 'h-8 min-h-8 flex-[1.5] resize-y overflow-hidden rounded-md border bg-background px-2.5 py-1.5 font-mono text-xs leading-5 focus:outline-none focus:ring-2 focus:ring-ring'
              }
            />
          ) : (
            <Input
              value={entry.value}
              onChange={(e) => {
                const next = [...items];
                next[idx] = { ...entry, value: e.target.value };
                onChange(next);
              }}
              placeholder={valuePlaceholder}
              className="h-8 flex-[1.3] font-mono text-xs"
            />
          )}
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="h-8 w-8 shrink-0 text-muted-foreground hover:text-destructive"
            onClick={() => onChange(items.filter((_, i) => i !== idx))}
            aria-label="Remove row"
          >
            <Trash2 className="h-3.5 w-3.5" />
          </Button>
        </div>
      ))}
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="h-7 text-xs"
        onClick={() => onChange([...items, { key: '', value: '' }])}
      >
        <Plus className="mr-1 h-3.5 w-3.5" />
        {addLabel}
      </Button>
    </div>
  );
}

function ProbeEditor({
  title,
  probe,
  onChange,
}: {
  title: string;
  probe: ProbeSpec;
  onChange: (next: ProbeSpec) => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="space-y-2.5 rounded-md border bg-muted/20 p-3">
      <label className="flex cursor-pointer items-center justify-between gap-2 text-xs font-medium">
        <span>{title}</span>
        <input
          type="checkbox"
          checked={probe.enabled}
          onChange={(e) => onChange({ ...probe, enabled: e.target.checked })}
          className="h-4 w-4 accent-primary"
        />
      </label>
      {probe.enabled && (
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          <div className="space-y-1">
            <Label className="text-[11px]">{t('k8sResources.wizard.probeType')}</Label>
            <Select
              value={probe.type}
              onValueChange={(v) =>
                onChange({ ...probe, type: v as 'httpGet' | 'tcpSocket' })
              }
            >
              <SelectTrigger className="h-8 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="httpGet">HTTP GET</SelectItem>
                <SelectItem value="tcpSocket">TCP Socket</SelectItem>
              </SelectContent>
            </Select>
          </div>
          {probe.type === 'httpGet' && (
            <div className="space-y-1">
              <Label className="text-[11px]">{t('k8sResources.wizard.probePath')}</Label>
              <Input
                value={probe.path}
                onChange={(e) => onChange({ ...probe, path: e.target.value })}
                placeholder="/healthz"
                className="h-8 font-mono text-xs"
              />
            </div>
          )}
          <div className="space-y-1">
            <Label className="text-[11px]">{t('k8sResources.wizard.port')}</Label>
            <Input
              value={probe.port}
              onChange={(e) => onChange({ ...probe, port: e.target.value })}
              placeholder="80"
              className="h-8 font-mono text-xs"
            />
          </div>
          <div className="space-y-1">
            <Label className="text-[11px]">{t('k8sResources.wizard.initialDelay')}</Label>
            <Input
              value={probe.initialDelaySeconds}
              onChange={(e) =>
                onChange({ ...probe, initialDelaySeconds: e.target.value })
              }
              placeholder="10"
              className="h-8 font-mono text-xs"
            />
          </div>
          <div className="space-y-1">
            <Label className="text-[11px]">{t('k8sResources.wizard.periodSeconds')}</Label>
            <Input
              value={probe.periodSeconds}
              onChange={(e) => onChange({ ...probe, periodSeconds: e.target.value })}
              placeholder="10"
              className="h-8 font-mono text-xs"
            />
          </div>
        </div>
      )}
    </div>
  );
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

        {/* Resource Kind Tabs */}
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

        {/* Split-pane body: Left Form, Right Live YAML */}
        <div className="grid min-h-0 flex-1 grid-cols-1 gap-4 overflow-hidden lg:grid-cols-12">
          {/* Left: Structured Form */}
          <div className="min-h-0 space-y-3.5 overflow-y-auto pr-1 lg:col-span-7">
            {/* Common Metadata */}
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
              <WorkloadFormFields
                state={formState}
                onChange={(next) => updateForm(next)}
              />
            )}

            {formState.kind === 'Service' && (
              <ServiceFormFields
                state={formState}
                onChange={(next) => updateForm(next)}
              />
            )}

            {formState.kind === 'Ingress' && (
              <IngressFormFields
                state={formState}
                onChange={(next) => updateForm(next)}
              />
            )}

            {formState.kind === 'ConfigMap' && (
              <ConfigMapFormFields
                state={formState}
                onChange={(next) => updateForm(next)}
              />
            )}

            {formState.kind === 'Secret' && (
              <SecretFormFields
                state={formState}
                onChange={(next) => updateForm(next)}
              />
            )}
          </div>

          {/* Right: Live Synchronized YAML */}
          <div className="flex min-h-[320px] flex-col overflow-hidden rounded-md border bg-muted/15 lg:col-span-5">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2">
              <div className="flex items-center gap-2">
                <span className="text-xs font-semibold">YAML</span>
                {yamlError ? (
                  <Badge variant="outline" className="gap-1 border-amber-500/40 bg-amber-500/10 text-[11px] text-amber-600 dark:text-amber-400">
                    <AlertTriangle className="h-3 w-3" />
                    {t('k8sResources.wizard.syncPaused')}
                  </Badge>
                ) : (
                  <Badge variant="outline" className="gap-1 border-emerald-500/40 bg-emerald-500/10 text-[11px] text-emerald-600 dark:text-emerald-400">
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

        {/* Execution feedback */}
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

// --- Resource-specific Form Sections ---

function WorkloadFormFields({
  state,
  onChange,
}: {
  state: WorkloadWizardFormState;
  onChange: (next: WorkloadWizardFormState) => void;
}) {
  const { t } = useTranslation();
  const isBatch = state.kind === 'Job' || state.kind === 'CronJob';

  return (
    <>
      {state.kind === 'CronJob' && (
        <SectionCard title={t('k8sResources.wizard.sections.cronConfig')}>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div className="space-y-1.5">
              <Label htmlFor="wizard-cron-schedule" className="text-xs">
                {t('k8sResources.wizard.schedule')}
              </Label>
              <Input
                id="wizard-cron-schedule"
                value={state.schedule}
                onChange={(e) => onChange({ ...state, schedule: e.target.value })}
                placeholder="*/5 * * * *"
                className="h-8 font-mono text-xs"
              />
            </div>
            <div className="space-y-1.5">
              <Label className="text-xs">{t('k8sResources.wizard.concurrencyPolicy')}</Label>
              <Select
                value={state.concurrencyPolicy}
                onValueChange={(v) =>
                  onChange({
                    ...state,
                    concurrencyPolicy: v as 'Allow' | 'Forbid' | 'Replace',
                  })
                }
              >
                <SelectTrigger className="h-8 text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="Forbid">Forbid</SelectItem>
                  <SelectItem value="Allow">Allow</SelectItem>
                  <SelectItem value="Replace">Replace</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="flex items-end pb-1">
              <label className="flex cursor-pointer items-center gap-2 text-xs">
                <input
                  type="checkbox"
                  checked={state.suspend}
                  onChange={(e) => onChange({ ...state, suspend: e.target.checked })}
                  className="h-4 w-4 accent-primary"
                />
                <span>{t('k8sResources.wizard.suspend')}</span>
              </label>
            </div>
          </div>
        </SectionCard>
      )}

      {isBatch && (
        <SectionCard title={t('k8sResources.wizard.sections.jobConfig')}>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div className="space-y-1.5">
              <Label className="text-xs">{t('k8sResources.wizard.restartPolicy')}</Label>
              <Select
                value={state.restartPolicy}
                onValueChange={(v) =>
                  onChange({ ...state, restartPolicy: v as 'Never' | 'OnFailure' })
                }
              >
                <SelectTrigger className="h-8 text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="Never">Never</SelectItem>
                  <SelectItem value="OnFailure">OnFailure</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-1.5">
              <Label className="text-xs">{t('k8sResources.wizard.backoffLimit')}</Label>
              <Input
                type="number"
                min={0}
                value={state.backoffLimit}
                onChange={(e) => onChange({ ...state, backoffLimit: e.target.value })}
                className="h-8 font-mono text-xs"
              />
            </div>
            {state.kind === 'Job' && (
              <div className="space-y-1.5">
                <Label className="text-xs">{t('k8sResources.wizard.completions')}</Label>
                <Input
                  type="number"
                  min={1}
                  value={state.completions}
                  onChange={(e) => onChange({ ...state, completions: e.target.value })}
                  className="h-8 font-mono text-xs"
                />
              </div>
            )}
          </div>
        </SectionCard>
      )}

      <SectionCard title={t('k8sResources.wizard.sections.container')}>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
          {(state.kind === 'Deployment' || state.kind === 'StatefulSet') && (
            <div className="space-y-1.5">
              <Label htmlFor="wizard-deploy-replicas" className="text-xs">
                {t('k8sResources.wizard.replicas')}
              </Label>
              <Input
                id="wizard-deploy-replicas"
                type="number"
                min={0}
                value={state.replicas}
                onChange={(e) => onChange({ ...state, replicas: e.target.value })}
                className="h-8 font-mono text-xs"
              />
            </div>
          )}
          {state.kind === 'StatefulSet' && (
            <div className="space-y-1.5">
              <Label htmlFor="wizard-sts-service" className="text-xs">
                {t('k8sResources.wizard.serviceName')}
              </Label>
              <Input
                id="wizard-sts-service"
                value={state.serviceName}
                onChange={(e) => onChange({ ...state, serviceName: e.target.value })}
                placeholder="demo-stateful"
                className="h-8 font-mono text-xs"
              />
            </div>
          )}
          <div className="space-y-1.5">
            <Label htmlFor="wizard-deploy-container" className="text-xs">
              {t('k8sResources.wizard.containerName')}
            </Label>
            <Input
              id="wizard-deploy-container"
              value={state.containerName}
              onChange={(e) => onChange({ ...state, containerName: e.target.value })}
              placeholder="app"
              className="h-8 font-mono text-xs"
            />
          </div>
          <div className="space-y-1.5">
            <Label className="text-xs">{t('k8sResources.wizard.pullPolicy')}</Label>
            <Select
              value={state.imagePullPolicy}
              onValueChange={(v) =>
                onChange({
                  ...state,
                  imagePullPolicy: v as WorkloadWizardFormState['imagePullPolicy'],
                })
              }
            >
              <SelectTrigger className="h-8 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="IfNotPresent">IfNotPresent</SelectItem>
                <SelectItem value="Always">Always</SelectItem>
                <SelectItem value="Never">Never</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="wizard-deploy-image" className="text-xs">
            {t('k8sResources.wizard.image')}
          </Label>
          <Input
            id="wizard-deploy-image"
            value={state.image}
            onChange={(e) => onChange({ ...state, image: e.target.value })}
            placeholder="nginx:1.27-alpine"
            className="h-8 font-mono text-xs"
          />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="wizard-deploy-command" className="text-xs">
            {t('k8sResources.wizard.command')}
          </Label>
          <Input
            id="wizard-deploy-command"
            value={state.command}
            onChange={(e) => onChange({ ...state, command: e.target.value })}
            placeholder='sh -c "echo hello"'
            className="h-8 font-mono text-xs"
          />
        </div>
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.ports')}>
        <div className="space-y-2">
          {state.ports.map((p, idx) => (
            <div key={idx} className="grid grid-cols-12 items-center gap-2">
              <Input
                value={p.name}
                onChange={(e) => {
                  const next = [...state.ports];
                  next[idx] = { ...p, name: e.target.value };
                  onChange({ ...state, ports: next });
                }}
                placeholder="http"
                className="col-span-4 h-8 font-mono text-xs"
              />
              <Input
                value={p.containerPort}
                onChange={(e) => {
                  const next = [...state.ports];
                  next[idx] = { ...p, containerPort: e.target.value };
                  onChange({ ...state, ports: next });
                }}
                placeholder="80"
                className="col-span-4 h-8 font-mono text-xs"
              />
              <div className="col-span-3">
                <Select
                  value={p.protocol}
                  onValueChange={(v) => {
                    const next = [...state.ports];
                    next[idx] = { ...p, protocol: v as 'TCP' | 'UDP' };
                    onChange({ ...state, ports: next });
                  }}
                >
                  <SelectTrigger className="h-8 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="TCP">TCP</SelectItem>
                    <SelectItem value="UDP">UDP</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="col-span-1 h-8 w-8 text-muted-foreground hover:text-destructive"
                onClick={() =>
                  onChange({ ...state, ports: state.ports.filter((_, i) => i !== idx) })
                }
              >
                <Trash2 className="h-3.5 w-3.5" />
              </Button>
            </div>
          ))}
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-7 text-xs"
            onClick={() =>
              onChange({
                ...state,
                ports: [...state.ports, { name: '', containerPort: '8080', protocol: 'TCP' }],
              })
            }
          >
            <Plus className="mr-1 h-3.5 w-3.5" />
            {t('k8sResources.wizard.addPort')}
          </Button>
        </div>
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.env')}>
        <KVListEditor
          items={state.env}
          keyPlaceholder="ENV_NAME"
          valuePlaceholder="value"
          addLabel={t('k8sResources.wizard.addEnv')}
          onChange={(env) => onChange({ ...state, env })}
        />
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.resources')}>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
          <div className="space-y-1">
            <Label className="text-[11px]">{t('k8sResources.wizard.cpuRequest')}</Label>
            <Input
              value={state.cpuRequest}
              onChange={(e) => onChange({ ...state, cpuRequest: e.target.value })}
              placeholder="100m"
              className="h-8 font-mono text-xs"
            />
          </div>
          <div className="space-y-1">
            <Label className="text-[11px]">{t('k8sResources.wizard.memoryRequest')}</Label>
            <Input
              value={state.memoryRequest}
              onChange={(e) => onChange({ ...state, memoryRequest: e.target.value })}
              placeholder="128Mi"
              className="h-8 font-mono text-xs"
            />
          </div>
          <div className="space-y-1">
            <Label className="text-[11px]">{t('k8sResources.wizard.cpuLimit')}</Label>
            <Input
              value={state.cpuLimit}
              onChange={(e) => onChange({ ...state, cpuLimit: e.target.value })}
              placeholder="500m"
              className="h-8 font-mono text-xs"
            />
          </div>
          <div className="space-y-1">
            <Label className="text-[11px]">{t('k8sResources.wizard.memoryLimit')}</Label>
            <Input
              value={state.memoryLimit}
              onChange={(e) => onChange({ ...state, memoryLimit: e.target.value })}
              placeholder="512Mi"
              className="h-8 font-mono text-xs"
            />
          </div>
        </div>
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.mounts')}>
        <div className="space-y-2.5">
          {state.mounts.map((m, idx) => (
            <div key={idx} className="space-y-2 rounded-md border bg-muted/20 p-2.5">
              <div className="grid grid-cols-12 items-center gap-2">
                <Input
                  value={m.name}
                  onChange={(e) => {
                    const next = [...state.mounts];
                    next[idx] = { ...m, name: e.target.value };
                    onChange({ ...state, mounts: next });
                  }}
                  placeholder={t('k8sResources.wizard.volumeName')}
                  className="col-span-4 h-8 font-mono text-xs"
                />
                <Input
                  value={m.mountPath}
                  onChange={(e) => {
                    const next = [...state.mounts];
                    next[idx] = { ...m, mountPath: e.target.value };
                    onChange({ ...state, mounts: next });
                  }}
                  placeholder="/etc/config"
                  className="col-span-7 h-8 font-mono text-xs"
                />
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="col-span-1 h-8 w-8 text-muted-foreground hover:text-destructive"
                  onClick={() =>
                    onChange({ ...state, mounts: state.mounts.filter((_, i) => i !== idx) })
                  }
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </Button>
              </div>
              <div className="grid grid-cols-12 items-center gap-2">
                <div className="col-span-4">
                  <Select
                    value={m.sourceType}
                    onValueChange={(v) => {
                      const next = [...state.mounts];
                      next[idx] = { ...m, sourceType: v as VolumeSourceType };
                      onChange({ ...state, mounts: next });
                    }}
                  >
                    <SelectTrigger className="h-8 text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="configMap">ConfigMap</SelectItem>
                      <SelectItem value="secret">Secret</SelectItem>
                      <SelectItem value="pvc">PVC</SelectItem>
                      <SelectItem value="emptyDir">emptyDir</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                {m.sourceType !== 'emptyDir' ? (
                  <Input
                    value={m.sourceName}
                    onChange={(e) => {
                      const next = [...state.mounts];
                      next[idx] = { ...m, sourceName: e.target.value };
                      onChange({ ...state, mounts: next });
                    }}
                    placeholder={t('k8sResources.wizard.volumeSourceName')}
                    className="col-span-5 h-8 font-mono text-xs"
                  />
                ) : (
                  <div className="col-span-5 text-xs text-muted-foreground">
                    {t('k8sResources.wizard.emptyDirHint')}
                  </div>
                )}
                <label className="col-span-3 flex cursor-pointer items-center justify-end gap-1.5 text-xs">
                  <input
                    type="checkbox"
                    checked={m.readOnly}
                    onChange={(e) => {
                      const next = [...state.mounts];
                      next[idx] = { ...m, readOnly: e.target.checked };
                      onChange({ ...state, mounts: next });
                    }}
                    className="h-3.5 w-3.5 accent-primary"
                  />
                  <span>{t('k8sResources.wizard.readOnly')}</span>
                </label>
              </div>
            </div>
          ))}
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-7 text-xs"
            onClick={() =>
              onChange({
                ...state,
                mounts: [
                  ...state.mounts,
                  {
                    name: `vol-${state.mounts.length + 1}`,
                    mountPath: '/data',
                    sourceType: 'configMap',
                    sourceName: '',
                    readOnly: false,
                  },
                ],
              })
            }
          >
            <Plus className="mr-1 h-3.5 w-3.5" />
            {t('k8sResources.wizard.addMount')}
          </Button>
        </div>
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.probes')}>
        <div className="space-y-2.5">
          <ProbeEditor
            title={t('k8sResources.wizard.livenessProbe')}
            probe={state.livenessProbe}
            onChange={(livenessProbe) => onChange({ ...state, livenessProbe })}
          />
          <ProbeEditor
            title={t('k8sResources.wizard.readinessProbe')}
            probe={state.readinessProbe}
            onChange={(readinessProbe) => onChange({ ...state, readinessProbe })}
          />
        </div>
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.labels')}>
        <KVListEditor
          items={state.labels}
          keyPlaceholder="app"
          valuePlaceholder="demo-app"
          addLabel={t('k8sResources.wizard.addLabel')}
          onChange={(labels) => onChange({ ...state, labels })}
        />
      </SectionCard>
    </>
  );
}

function ServiceFormFields({
  state,
  onChange,
}: {
  state: ServiceFormState;
  onChange: (next: ServiceFormState) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <SectionCard title={t('k8sResources.wizard.sections.serviceConfig')}>
        <div className="space-y-1.5">
          <Label className="text-xs">{t('k8sResources.wizard.serviceType')}</Label>
          <Select
            value={state.serviceType}
            onValueChange={(v) =>
              onChange({ ...state, serviceType: v as ServiceFormState['serviceType'] })
            }
          >
            <SelectTrigger className="h-8 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="ClusterIP">ClusterIP</SelectItem>
              <SelectItem value="NodePort">NodePort</SelectItem>
              <SelectItem value="LoadBalancer">LoadBalancer</SelectItem>
            </SelectContent>
          </Select>
        </div>
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.selector')}>
        <KVListEditor
          items={state.selector}
          keyPlaceholder="app"
          valuePlaceholder="demo-app"
          addLabel={t('k8sResources.wizard.addLabel')}
          onChange={(selector) => onChange({ ...state, selector })}
        />
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.ports')}>
        <div className="space-y-2">
          {state.ports.map((p, idx) => (
            <div key={idx} className="grid grid-cols-12 items-center gap-2">
              <Input
                value={p.name}
                onChange={(e) => {
                  const next = [...state.ports];
                  next[idx] = { ...p, name: e.target.value };
                  onChange({ ...state, ports: next });
                }}
                placeholder="http"
                className="col-span-3 h-8 font-mono text-xs"
              />
              <Input
                value={p.port}
                onChange={(e) => {
                  const next = [...state.ports];
                  next[idx] = { ...p, port: e.target.value };
                  onChange({ ...state, ports: next });
                }}
                placeholder={t('k8sResources.wizard.port')}
                className="col-span-3 h-8 font-mono text-xs"
              />
              <Input
                value={p.targetPort}
                onChange={(e) => {
                  const next = [...state.ports];
                  next[idx] = { ...p, targetPort: e.target.value };
                  onChange({ ...state, ports: next });
                }}
                placeholder={t('k8sResources.wizard.targetPort')}
                className={state.serviceType === 'NodePort' ? 'col-span-2 h-8 font-mono text-xs' : 'col-span-5 h-8 font-mono text-xs'}
              />
              {state.serviceType === 'NodePort' && (
                <Input
                  value={p.nodePort}
                  onChange={(e) => {
                    const next = [...state.ports];
                    next[idx] = { ...p, nodePort: e.target.value };
                    onChange({ ...state, ports: next });
                  }}
                  placeholder="30080"
                  className="col-span-3 h-8 font-mono text-xs"
                />
              )}
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="col-span-1 h-8 w-8 text-muted-foreground hover:text-destructive"
                onClick={() =>
                  onChange({ ...state, ports: state.ports.filter((_, i) => i !== idx) })
                }
              >
                <Trash2 className="h-3.5 w-3.5" />
              </Button>
            </div>
          ))}
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-7 text-xs"
            onClick={() =>
              onChange({
                ...state,
                ports: [
                  ...state.ports,
                  { name: '', protocol: 'TCP', port: '8080', targetPort: '8080', nodePort: '' },
                ],
              })
            }
          >
            <Plus className="mr-1 h-3.5 w-3.5" />
            {t('k8sResources.wizard.addPort')}
          </Button>
        </div>
      </SectionCard>
    </>
  );
}

function IngressFormFields({
  state,
  onChange,
}: {
  state: IngressFormState;
  onChange: (next: IngressFormState) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <SectionCard title={t('k8sResources.wizard.sections.ingressConfig')}>
        <div className="space-y-1.5">
          <Label className="text-xs">{t('k8sResources.wizard.ingressClass')}</Label>
          <Input
            value={state.ingressClassName}
            onChange={(e) => onChange({ ...state, ingressClassName: e.target.value })}
            placeholder="nginx / traefik"
            className="h-8 font-mono text-xs"
          />
        </div>
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.routingRules')}>
        <div className="space-y-2.5">
          {state.rules.map((r, idx) => (
            <div key={idx} className="space-y-2 rounded-md border bg-muted/20 p-2.5">
              <div className="grid grid-cols-12 items-center gap-2">
                <Input
                  value={r.host}
                  onChange={(e) => {
                    const next = [...state.rules];
                    next[idx] = { ...r, host: e.target.value };
                    onChange({ ...state, rules: next });
                  }}
                  placeholder="demo.local"
                  className="col-span-5 h-8 font-mono text-xs"
                />
                <Input
                  value={r.path}
                  onChange={(e) => {
                    const next = [...state.rules];
                    next[idx] = { ...r, path: e.target.value };
                    onChange({ ...state, rules: next });
                  }}
                  placeholder="/"
                  className="col-span-3 h-8 font-mono text-xs"
                />
                <div className="col-span-3">
                  <Select
                    value={r.pathType}
                    onValueChange={(v) => {
                      const next = [...state.rules];
                      next[idx] = {
                        ...r,
                        pathType: v as 'Prefix' | 'Exact' | 'ImplementationSpecific',
                      };
                      onChange({ ...state, rules: next });
                    }}
                  >
                    <SelectTrigger className="h-8 text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="Prefix">Prefix</SelectItem>
                      <SelectItem value="Exact">Exact</SelectItem>
                      <SelectItem value="ImplementationSpecific">ImplementationSpecific</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="col-span-1 h-8 w-8 text-muted-foreground hover:text-destructive"
                  onClick={() =>
                    onChange({ ...state, rules: state.rules.filter((_, i) => i !== idx) })
                  }
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </Button>
              </div>
              <div className="grid grid-cols-2 gap-2">
                <Input
                  value={r.serviceName}
                  onChange={(e) => {
                    const next = [...state.rules];
                    next[idx] = { ...r, serviceName: e.target.value };
                    onChange({ ...state, rules: next });
                  }}
                  placeholder={t('k8sResources.wizard.backendService')}
                  className="h-8 font-mono text-xs"
                />
                <Input
                  value={r.servicePort}
                  onChange={(e) => {
                    const next = [...state.rules];
                    next[idx] = { ...r, servicePort: e.target.value };
                    onChange({ ...state, rules: next });
                  }}
                  placeholder={t('k8sResources.wizard.backendPort')}
                  className="h-8 font-mono text-xs"
                />
              </div>
            </div>
          ))}
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-7 text-xs"
            onClick={() =>
              onChange({
                ...state,
                rules: [
                  ...state.rules,
                  {
                    host: '',
                    path: '/',
                    pathType: 'Prefix',
                    serviceName: 'demo-app',
                    servicePort: '80',
                  },
                ],
              })
            }
          >
            <Plus className="mr-1 h-3.5 w-3.5" />
            {t('k8sResources.wizard.addRule')}
          </Button>
        </div>
      </SectionCard>

      <SectionCard
        title="TLS"
        action={
          <label className="flex cursor-pointer items-center gap-1.5 text-xs">
            <input
              type="checkbox"
              checked={state.tlsEnabled}
              onChange={(e) => onChange({ ...state, tlsEnabled: e.target.checked })}
              className="h-3.5 w-3.5 accent-primary"
            />
            <span>{t('k8sResources.wizard.enableTls')}</span>
          </label>
        }
      >
        {state.tlsEnabled ? (
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1">
              <Label className="text-[11px]">{t('k8sResources.wizard.tlsSecretName')}</Label>
              <Input
                value={state.tlsSecretName}
                onChange={(e) => onChange({ ...state, tlsSecretName: e.target.value })}
                placeholder="demo-tls-secret"
                className="h-8 font-mono text-xs"
              />
            </div>
            <div className="space-y-1">
              <Label className="text-[11px]">{t('k8sResources.wizard.tlsHosts')}</Label>
              <Input
                value={state.tlsHosts}
                onChange={(e) => onChange({ ...state, tlsHosts: e.target.value })}
                placeholder="demo.local, api.demo.local"
                className="h-8 font-mono text-xs"
              />
            </div>
          </div>
        ) : (
          <p className="text-xs text-muted-foreground">{t('k8sResources.wizard.tlsDisabledHint')}</p>
        )}
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.annotations')}>
        <KVListEditor
          items={state.annotations}
          keyPlaceholder="nginx.ingress.kubernetes.io/rewrite-target"
          valuePlaceholder="/"
          addLabel={t('k8sResources.wizard.addAnnotation')}
          onChange={(annotations) => onChange({ ...state, annotations })}
        />
      </SectionCard>
    </>
  );
}

function ConfigMapFormFields({
  state,
  onChange,
}: {
  state: ConfigMapFormState;
  onChange: (next: ConfigMapFormState) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <SectionCard title={t('k8sResources.wizard.sections.dataEntries')}>
        <KVListEditor
          items={state.entries}
          keyPlaceholder="APP_ENV"
          valuePlaceholder="production"
          addLabel={t('k8sResources.wizard.addEntry')}
          multilineValue
          onChange={(entries) => onChange({ ...state, entries })}
        />
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.labels')}>
        <KVListEditor
          items={state.labels}
          keyPlaceholder="app"
          valuePlaceholder="demo-app"
          addLabel={t('k8sResources.wizard.addLabel')}
          onChange={(labels) => onChange({ ...state, labels })}
        />
      </SectionCard>
    </>
  );
}

function SecretFormFields({
  state,
  onChange,
}: {
  state: SecretFormState;
  onChange: (next: SecretFormState) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <SectionCard title={t('k8sResources.wizard.sections.secretConfig')}>
        <div className="space-y-1.5">
          <Label className="text-xs">{t('k8sResources.wizard.secretType')}</Label>
          <Select
            value={state.secretType}
            onValueChange={(v) =>
              onChange({ ...state, secretType: v as SecretFormState['secretType'] })
            }
          >
            <SelectTrigger className="h-8 font-mono text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="Opaque">Opaque</SelectItem>
              <SelectItem value="kubernetes.io/tls">kubernetes.io/tls</SelectItem>
              <SelectItem value="kubernetes.io/dockerconfigjson">
                kubernetes.io/dockerconfigjson
              </SelectItem>
            </SelectContent>
          </Select>
          <p className="text-[11px] text-muted-foreground">
            {t('k8sResources.wizard.secretStringDataHint')}
          </p>
        </div>
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.dataEntries')}>
        <KVListEditor
          items={state.entries}
          keyPlaceholder="DB_PASSWORD"
          valuePlaceholder="secret-value"
          addLabel={t('k8sResources.wizard.addEntry')}
          multilineValue
          onChange={(entries) => onChange({ ...state, entries })}
        />
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.labels')}>
        <KVListEditor
          items={state.labels}
          keyPlaceholder="app"
          valuePlaceholder="demo-app"
          addLabel={t('k8sResources.wizard.addLabel')}
          onChange={(labels) => onChange({ ...state, labels })}
        />
      </SectionCard>
    </>
  );
}
