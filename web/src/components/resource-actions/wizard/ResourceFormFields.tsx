import { useTranslation } from 'react-i18next';
import { Plus, Trash2 } from 'lucide-react';
import type {
  ConfigMapFormState,
  IngressFormState,
  SecretFormState,
  ServiceFormState,
} from '@/lib/k8s-resource-wizard';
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
import { KVListEditor, SectionCard } from './WizardSharedControls';

export function ServiceFormFields({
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
                className={
                  state.serviceType === 'NodePort'
                    ? 'col-span-2 h-8 font-mono text-xs'
                    : 'col-span-5 h-8 font-mono text-xs'
                }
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

export function IngressFormFields({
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

export function ConfigMapFormFields({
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

export function SecretFormFields({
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
