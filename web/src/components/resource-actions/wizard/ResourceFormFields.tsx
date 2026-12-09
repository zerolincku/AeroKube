import { useTranslation } from 'react-i18next';
import { Plus, Trash2 } from 'lucide-react';
import type { ConfigMapFormState, IngressFormState, SecretFormState, ServiceFormState } from '@/lib/k8s-resource-wizard';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { KVListEditor, SectionCard, WizardInputField, WizardSelectField } from './WizardSharedControls';

export function ServiceFormFields({ state, onChange }: { state: ServiceFormState; onChange: (next: ServiceFormState) => void }) {
  const { t } = useTranslation();
  const patchPort = (idx: number, delta: Partial<ServiceFormState['ports'][number]>) =>
    onChange({ ...state, ports: state.ports.map((x, i) => (i === idx ? { ...x, ...delta } : x)) });
  return (
    <>
      <SectionCard title={t('k8sResources.wizard.sections.serviceConfig')}>
        <WizardSelectField label={t('k8sResources.wizard.serviceType')} value={state.serviceType} onChange={(v) => onChange({ ...state, serviceType: v as ServiceFormState['serviceType'] })} options={['ClusterIP', 'NodePort', 'LoadBalancer']} />
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.selector')}>
        <KVListEditor items={state.selector} keyPlaceholder="app" valuePlaceholder="demo-app" addLabel={t('k8sResources.wizard.addLabel')} onChange={(selector) => onChange({ ...state, selector })} />
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.ports')}>
        <div className="space-y-2">
          {state.ports.map((p, idx) => (
            <div key={idx} className="grid grid-cols-12 items-center gap-2">
              <Input value={p.name} onChange={(e) => patchPort(idx, { name: e.target.value })} placeholder="http" className="col-span-3 h-8 font-mono text-xs" />
              <Input value={p.port} onChange={(e) => patchPort(idx, { port: e.target.value })} placeholder={t('k8sResources.wizard.port')} className="col-span-3 h-8 font-mono text-xs" />
              <Input value={p.targetPort} onChange={(e) => patchPort(idx, { targetPort: e.target.value })} placeholder={t('k8sResources.wizard.targetPort')} className={`${state.serviceType === 'NodePort' ? 'col-span-2' : 'col-span-5'} h-8 font-mono text-xs`} />
              {state.serviceType === 'NodePort' && <Input value={p.nodePort} onChange={(e) => patchPort(idx, { nodePort: e.target.value })} placeholder="30080" className="col-span-3 h-8 font-mono text-xs" />}
              <Button type="button" variant="ghost" size="icon" className="col-span-1 h-8 w-8 text-muted-foreground hover:text-destructive" onClick={() => onChange({ ...state, ports: state.ports.filter((_, i) => i !== idx) })}><Trash2 className="h-3.5 w-3.5" /></Button>
            </div>
          ))}
          <Button type="button" variant="outline" size="sm" className="h-7 text-xs" onClick={() => onChange({ ...state, ports: [...state.ports, { name: '', protocol: 'TCP', port: '8080', targetPort: '8080', nodePort: '' }] })}>
            <Plus className="mr-1 h-3.5 w-3.5" />{t('k8sResources.wizard.addPort')}
          </Button>
        </div>
      </SectionCard>
    </>
  );
}

export function IngressFormFields({ state, onChange }: { state: IngressFormState; onChange: (next: IngressFormState) => void }) {
  const { t } = useTranslation();
  const patchRule = (idx: number, delta: Partial<IngressFormState['rules'][number]>) =>
    onChange({ ...state, rules: state.rules.map((x, i) => (i === idx ? { ...x, ...delta } : x)) });
  return (
    <>
      <SectionCard title={t('k8sResources.wizard.sections.ingressConfig')}>
        <WizardInputField label={t('k8sResources.wizard.ingressClass')} value={state.ingressClassName} onChange={(ingressClassName) => onChange({ ...state, ingressClassName })} placeholder="nginx / traefik" />
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.routingRules')}>
        <div className="space-y-2.5">
          {state.rules.map((r, idx) => (
            <div key={idx} className="space-y-2 rounded-md border bg-muted/20 p-2.5">
              <div className="grid grid-cols-12 items-center gap-2">
                <Input value={r.host} onChange={(e) => patchRule(idx, { host: e.target.value })} placeholder="demo.local" className="col-span-5 h-8 font-mono text-xs" />
                <Input value={r.path} onChange={(e) => patchRule(idx, { path: e.target.value })} placeholder="/" className="col-span-3 h-8 font-mono text-xs" />
                <div className="col-span-3"><WizardSelectField value={r.pathType} onChange={(v) => patchRule(idx, { pathType: v as 'Prefix' | 'Exact' | 'ImplementationSpecific' })} options={['Prefix', 'Exact', 'ImplementationSpecific']} /></div>
                <Button type="button" variant="ghost" size="icon" className="col-span-1 h-8 w-8 text-muted-foreground hover:text-destructive" onClick={() => onChange({ ...state, rules: state.rules.filter((_, i) => i !== idx) })}><Trash2 className="h-3.5 w-3.5" /></Button>
              </div>
              <div className="grid grid-cols-2 gap-2">
                <Input value={r.serviceName} onChange={(e) => patchRule(idx, { serviceName: e.target.value })} placeholder={t('k8sResources.wizard.backendService')} className="h-8 font-mono text-xs" />
                <Input value={r.servicePort} onChange={(e) => patchRule(idx, { servicePort: e.target.value })} placeholder={t('k8sResources.wizard.backendPort')} className="h-8 font-mono text-xs" />
              </div>
            </div>
          ))}
          <Button type="button" variant="outline" size="sm" className="h-7 text-xs" onClick={() => onChange({ ...state, rules: [...state.rules, { host: '', path: '/', pathType: 'Prefix', serviceName: 'demo-app', servicePort: '80' }] })}>
            <Plus className="mr-1 h-3.5 w-3.5" />{t('k8sResources.wizard.addRule')}
          </Button>
        </div>
      </SectionCard>
      <SectionCard
        title="TLS"
        action={
          <label className="flex cursor-pointer items-center gap-1.5 text-xs">
            <input type="checkbox" checked={state.tlsEnabled} onChange={(e) => onChange({ ...state, tlsEnabled: e.target.checked })} className="h-3.5 w-3.5 accent-primary" />
            <span>{t('k8sResources.wizard.enableTls')}</span>
          </label>
        }
      >
        {state.tlsEnabled ? (
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <WizardInputField compactLabel label={t('k8sResources.wizard.tlsSecretName')} value={state.tlsSecretName} onChange={(tlsSecretName) => onChange({ ...state, tlsSecretName })} placeholder="demo-tls-secret" />
            <WizardInputField compactLabel label={t('k8sResources.wizard.tlsHosts')} value={state.tlsHosts} onChange={(tlsHosts) => onChange({ ...state, tlsHosts })} placeholder="demo.local, api.demo.local" />
          </div>
        ) : <p className="text-xs text-muted-foreground">{t('k8sResources.wizard.tlsDisabledHint')}</p>}
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.annotations')}>
        <KVListEditor items={state.annotations} keyPlaceholder="nginx.ingress.kubernetes.io/rewrite-target" valuePlaceholder="/" addLabel={t('k8sResources.wizard.addAnnotation')} onChange={(annotations) => onChange({ ...state, annotations })} />
      </SectionCard>
    </>
  );
}

export function ConfigMapFormFields({ state, onChange }: { state: ConfigMapFormState; onChange: (next: ConfigMapFormState) => void }) {
  const { t } = useTranslation();
  return (
    <>
      <SectionCard title={t('k8sResources.wizard.sections.dataEntries')}>
        <KVListEditor items={state.entries} keyPlaceholder="APP_ENV" valuePlaceholder="production" addLabel={t('k8sResources.wizard.addEntry')} multilineValue onChange={(entries) => onChange({ ...state, entries })} />
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.labels')}>
        <KVListEditor items={state.labels} keyPlaceholder="app" valuePlaceholder="demo-app" addLabel={t('k8sResources.wizard.addLabel')} onChange={(labels) => onChange({ ...state, labels })} />
      </SectionCard>
    </>
  );
}

export function SecretFormFields({ state, onChange }: { state: SecretFormState; onChange: (next: SecretFormState) => void }) {
  const { t } = useTranslation();
  return (
    <>
      <SectionCard title={t('k8sResources.wizard.sections.secretConfig')}>
        <WizardSelectField mono label={t('k8sResources.wizard.secretType')} value={state.secretType} onChange={(v) => onChange({ ...state, secretType: v as SecretFormState['secretType'] })} options={['Opaque', 'kubernetes.io/tls', 'kubernetes.io/dockerconfigjson']} />
        <p className="text-[11px] text-muted-foreground">{t('k8sResources.wizard.secretStringDataHint')}</p>
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.dataEntries')}>
        <KVListEditor items={state.entries} keyPlaceholder="DB_PASSWORD" valuePlaceholder="secret-value" addLabel={t('k8sResources.wizard.addEntry')} multilineValue onChange={(entries) => onChange({ ...state, entries })} />
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.labels')}>
        <KVListEditor items={state.labels} keyPlaceholder="app" valuePlaceholder="demo-app" addLabel={t('k8sResources.wizard.addLabel')} onChange={(labels) => onChange({ ...state, labels })} />
      </SectionCard>
    </>
  );
}
