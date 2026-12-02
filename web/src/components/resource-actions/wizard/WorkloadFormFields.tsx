import { useTranslation } from 'react-i18next';
import { Plus, Trash2 } from 'lucide-react';
import type { VolumeSourceType, WorkloadWizardFormState } from '@/lib/k8s-resource-wizard';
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
import { KVListEditor, ProbeEditor, SectionCard } from './WizardSharedControls';

export function WorkloadFormFields({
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
