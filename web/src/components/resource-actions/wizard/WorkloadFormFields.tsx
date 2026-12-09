import { useTranslation } from 'react-i18next';
import { Plus, Trash2 } from 'lucide-react';
import type { VolumeSourceType, WorkloadWizardFormState } from '@/lib/k8s-resource-wizard';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { KVListEditor, ProbeEditor, SectionCard, WizardInputField, WizardSelectField } from './WizardSharedControls';

export function WorkloadFormFields({ state, onChange }: { state: WorkloadWizardFormState; onChange: (next: WorkloadWizardFormState) => void }) {
  const { t } = useTranslation();
  const isBatch = state.kind === 'Job' || state.kind === 'CronJob';
  const patchPort = (idx: number, delta: Partial<WorkloadWizardFormState['ports'][number]>) =>
    onChange({ ...state, ports: state.ports.map((x, i) => (i === idx ? { ...x, ...delta } : x)) });
  const patchMount = (idx: number, delta: Partial<WorkloadWizardFormState['mounts'][number]>) =>
    onChange({ ...state, mounts: state.mounts.map((x, i) => (i === idx ? { ...x, ...delta } : x)) });

  return (
    <>
      {state.kind === 'CronJob' && (
        <SectionCard title={t('k8sResources.wizard.sections.cronConfig')}>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <WizardInputField id="wizard-cron-schedule" label={t('k8sResources.wizard.schedule')} value={state.schedule} onChange={(schedule) => onChange({ ...state, schedule })} placeholder="*/5 * * * *" />
            <WizardSelectField label={t('k8sResources.wizard.concurrencyPolicy')} value={state.concurrencyPolicy} onChange={(v) => onChange({ ...state, concurrencyPolicy: v as 'Allow' | 'Forbid' | 'Replace' })} options={['Forbid', 'Allow', 'Replace']} />
            <div className="flex items-end pb-1">
              <label className="flex cursor-pointer items-center gap-2 text-xs">
                <input type="checkbox" checked={state.suspend} onChange={(e) => onChange({ ...state, suspend: e.target.checked })} className="h-4 w-4 accent-primary" />
                <span>{t('k8sResources.wizard.suspend')}</span>
              </label>
            </div>
          </div>
        </SectionCard>
      )}

      {isBatch && (
        <SectionCard title={t('k8sResources.wizard.sections.jobConfig')}>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <WizardSelectField label={t('k8sResources.wizard.restartPolicy')} value={state.restartPolicy} onChange={(v) => onChange({ ...state, restartPolicy: v as 'Never' | 'OnFailure' })} options={['Never', 'OnFailure']} />
            <WizardInputField type="number" min={0} label={t('k8sResources.wizard.backoffLimit')} value={state.backoffLimit} onChange={(backoffLimit) => onChange({ ...state, backoffLimit })} />
            {state.kind === 'Job' && <WizardInputField type="number" min={1} label={t('k8sResources.wizard.completions')} value={state.completions} onChange={(completions) => onChange({ ...state, completions })} />}
          </div>
        </SectionCard>
      )}

      <SectionCard title={t('k8sResources.wizard.sections.container')}>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
          {(state.kind === 'Deployment' || state.kind === 'StatefulSet') && (
            <WizardInputField id="wizard-deploy-replicas" type="number" min={0} label={t('k8sResources.wizard.replicas')} value={state.replicas} onChange={(replicas) => onChange({ ...state, replicas })} />
          )}
          {state.kind === 'StatefulSet' && (
            <WizardInputField id="wizard-sts-service" label={t('k8sResources.wizard.serviceName')} value={state.serviceName} onChange={(serviceName) => onChange({ ...state, serviceName })} placeholder="demo-stateful" />
          )}
          <WizardInputField id="wizard-deploy-container" label={t('k8sResources.wizard.containerName')} value={state.containerName} onChange={(containerName) => onChange({ ...state, containerName })} placeholder="app" />
          <WizardSelectField label={t('k8sResources.wizard.pullPolicy')} value={state.imagePullPolicy} onChange={(v) => onChange({ ...state, imagePullPolicy: v as WorkloadWizardFormState['imagePullPolicy'] })} options={['IfNotPresent', 'Always', 'Never']} />
        </div>
        <WizardInputField id="wizard-deploy-image" label={t('k8sResources.wizard.image')} value={state.image} onChange={(image) => onChange({ ...state, image })} placeholder="nginx:1.27-alpine" />
        <WizardInputField id="wizard-deploy-command" label={t('k8sResources.wizard.command')} value={state.command} onChange={(command) => onChange({ ...state, command })} placeholder='sh -c "echo hello"' />
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.ports')}>
        <div className="space-y-2">
          {state.ports.map((p, idx) => (
            <div key={idx} className="grid grid-cols-12 items-center gap-2">
              <Input value={p.name} onChange={(e) => patchPort(idx, { name: e.target.value })} placeholder="http" className="col-span-4 h-8 font-mono text-xs" />
              <Input value={p.containerPort} onChange={(e) => patchPort(idx, { containerPort: e.target.value })} placeholder="80" className="col-span-4 h-8 font-mono text-xs" />
              <div className="col-span-3"><WizardSelectField value={p.protocol} onChange={(v) => patchPort(idx, { protocol: v as 'TCP' | 'UDP' })} options={['TCP', 'UDP']} /></div>
              <Button type="button" variant="ghost" size="icon" className="col-span-1 h-8 w-8 text-muted-foreground hover:text-destructive" onClick={() => onChange({ ...state, ports: state.ports.filter((_, i) => i !== idx) })}><Trash2 className="h-3.5 w-3.5" /></Button>
            </div>
          ))}
          <Button type="button" variant="outline" size="sm" className="h-7 text-xs" onClick={() => onChange({ ...state, ports: [...state.ports, { name: '', containerPort: '8080', protocol: 'TCP' }] })}>
            <Plus className="mr-1 h-3.5 w-3.5" />{t('k8sResources.wizard.addPort')}
          </Button>
        </div>
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.env')}>
        <KVListEditor items={state.env} keyPlaceholder="ENV_NAME" valuePlaceholder="value" addLabel={t('k8sResources.wizard.addEnv')} onChange={(env) => onChange({ ...state, env })} />
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.resources')}>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
          {([
            ['cpuRequest', 'k8sResources.wizard.cpuRequest', '100m'],
            ['memoryRequest', 'k8sResources.wizard.memoryRequest', '128Mi'],
            ['cpuLimit', 'k8sResources.wizard.cpuLimit', '500m'],
            ['memoryLimit', 'k8sResources.wizard.memoryLimit', '512Mi'],
          ] as const).map(([key, labelKey, ph]) => (
            <WizardInputField key={key} compactLabel label={t(labelKey)} value={state[key]} onChange={(v) => onChange({ ...state, [key]: v })} placeholder={ph} />
          ))}
        </div>
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.mounts')}>
        <div className="space-y-2.5">
          {state.mounts.map((m, idx) => (
            <div key={idx} className="space-y-2 rounded-md border bg-muted/20 p-2.5">
              <div className="grid grid-cols-12 items-center gap-2">
                <Input value={m.name} onChange={(e) => patchMount(idx, { name: e.target.value })} placeholder={t('k8sResources.wizard.volumeName')} className="col-span-4 h-8 font-mono text-xs" />
                <Input value={m.mountPath} onChange={(e) => patchMount(idx, { mountPath: e.target.value })} placeholder="/etc/config" className="col-span-7 h-8 font-mono text-xs" />
                <Button type="button" variant="ghost" size="icon" className="col-span-1 h-8 w-8 text-muted-foreground hover:text-destructive" onClick={() => onChange({ ...state, mounts: state.mounts.filter((_, i) => i !== idx) })}><Trash2 className="h-3.5 w-3.5" /></Button>
              </div>
              <div className="grid grid-cols-12 items-center gap-2">
                <div className="col-span-4">
                  <WizardSelectField value={m.sourceType} onChange={(v) => patchMount(idx, { sourceType: v as VolumeSourceType })} options={[{ value: 'configMap', label: 'ConfigMap' }, { value: 'secret', label: 'Secret' }, { value: 'pvc', label: 'PVC' }, { value: 'emptyDir', label: 'emptyDir' }]} />
                </div>
                {m.sourceType !== 'emptyDir'
                  ? <Input value={m.sourceName} onChange={(e) => patchMount(idx, { sourceName: e.target.value })} placeholder={t('k8sResources.wizard.volumeSourceName')} className="col-span-5 h-8 font-mono text-xs" />
                  : <div className="col-span-5 text-xs text-muted-foreground">{t('k8sResources.wizard.emptyDirHint')}</div>}
                <label className="col-span-3 flex cursor-pointer items-center justify-end gap-1.5 text-xs">
                  <input type="checkbox" checked={m.readOnly} onChange={(e) => patchMount(idx, { readOnly: e.target.checked })} className="h-3.5 w-3.5 accent-primary" />
                  <span>{t('k8sResources.wizard.readOnly')}</span>
                </label>
              </div>
            </div>
          ))}
          <Button type="button" variant="outline" size="sm" className="h-7 text-xs" onClick={() => onChange({ ...state, mounts: [...state.mounts, { name: `vol-${state.mounts.length + 1}`, mountPath: '/data', sourceType: 'configMap', sourceName: '', readOnly: false }] })}>
            <Plus className="mr-1 h-3.5 w-3.5" />{t('k8sResources.wizard.addMount')}
          </Button>
        </div>
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.probes')}>
        <div className="space-y-2.5">
          <ProbeEditor title={t('k8sResources.wizard.livenessProbe')} probe={state.livenessProbe} onChange={(livenessProbe) => onChange({ ...state, livenessProbe })} />
          <ProbeEditor title={t('k8sResources.wizard.readinessProbe')} probe={state.readinessProbe} onChange={(readinessProbe) => onChange({ ...state, readinessProbe })} />
        </div>
      </SectionCard>

      <SectionCard title={t('k8sResources.wizard.sections.labels')}>
        <KVListEditor items={state.labels} keyPlaceholder="app" valuePlaceholder="demo-app" addLabel={t('k8sResources.wizard.addLabel')} onChange={(labels) => onChange({ ...state, labels })} />
      </SectionCard>
    </>
  );
}
