import { useTranslation } from 'react-i18next';
import { Plus, Trash2 } from 'lucide-react';
import type {
  ConfigMapFormState,
  GatewayFormState,
  HPAFormState,
  HTTPRouteFormState,
  IngressFormState,
  NetworkPolicyFormState,
  PDBFormState,
  PVCFormState,
  SecretFormState,
  ServiceAccountFormState,
  ServiceFormState,
  StorageClassFormState,
} from '@/lib/k8s-resource-wizard';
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

export function PVCFormFields({ state, onChange }: { state: PVCFormState; onChange: (next: PVCFormState) => void }) {
  const { t } = useTranslation();
  const toggleMode = (mode: string, checked: boolean) => {
    const next = checked ? Array.from(new Set([...state.accessModes, mode])) : state.accessModes.filter((m) => m !== mode);
    onChange({ ...state, accessModes: next.length ? next : ['ReadWriteOnce'] });
  };
  return (
    <>
      <SectionCard title={t('k8sResources.wizard.sections.pvcConfig', { defaultValue: 'PVC Storage Specification' })}>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
          <WizardInputField label={t('k8sResources.wizard.storageSize', { defaultValue: 'Storage Size' })} value={state.storage} onChange={(storage) => onChange({ ...state, storage })} placeholder="10Gi" />
          <WizardInputField label={t('k8sResources.wizard.storageClassName', { defaultValue: 'StorageClass' })} value={state.storageClassName} onChange={(storageClassName) => onChange({ ...state, storageClassName })} placeholder="default" />
          <WizardSelectField label={t('k8sResources.wizard.volumeMode', { defaultValue: 'Volume Mode' })} value={state.volumeMode} onChange={(v) => onChange({ ...state, volumeMode: v as 'Filesystem' | 'Block' })} options={['Filesystem', 'Block']} />
        </div>
        <div className="flex flex-wrap gap-4 pt-1 text-xs">
          {['ReadWriteOnce', 'ReadOnlyMany', 'ReadWriteMany'].map((mode) => (
            <label key={mode} className="flex cursor-pointer items-center gap-1.5 font-mono">
              <input type="checkbox" checked={state.accessModes.includes(mode)} onChange={(e) => toggleMode(mode, e.target.checked)} className="h-3.5 w-3.5 accent-primary" />
              <span>{mode}</span>
            </label>
          ))}
        </div>
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.labels')}>
        <KVListEditor items={state.labels} keyPlaceholder="app" valuePlaceholder="demo-app" addLabel={t('k8sResources.wizard.addLabel')} onChange={(labels) => onChange({ ...state, labels })} />
      </SectionCard>
    </>
  );
}

export function StorageClassFormFields({ state, onChange }: { state: StorageClassFormState; onChange: (next: StorageClassFormState) => void }) {
  const { t } = useTranslation();
  return (
    <>
      <SectionCard title={t('k8sResources.wizard.sections.storageClassConfig', { defaultValue: 'StorageClass Provisioner' })}>
        <WizardInputField label={t('k8sResources.wizard.provisioner', { defaultValue: 'Provisioner' })} value={state.provisioner} onChange={(provisioner) => onChange({ ...state, provisioner })} placeholder="rancher.io/local-path" />
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <WizardSelectField label={t('k8sResources.wizard.reclaimPolicy', { defaultValue: 'Reclaim Policy' })} value={state.reclaimPolicy} onChange={(v) => onChange({ ...state, reclaimPolicy: v as 'Delete' | 'Retain' })} options={['Delete', 'Retain']} />
          <WizardSelectField label={t('k8sResources.wizard.bindingMode', { defaultValue: 'Binding Mode' })} value={state.volumeBindingMode} onChange={(v) => onChange({ ...state, volumeBindingMode: v as 'WaitForFirstConsumer' | 'Immediate' })} options={['WaitForFirstConsumer', 'Immediate']} />
        </div>
        <div className="flex flex-wrap gap-6 pt-1 text-xs">
          <label className="flex cursor-pointer items-center gap-2">
            <input type="checkbox" checked={state.allowVolumeExpansion} onChange={(e) => onChange({ ...state, allowVolumeExpansion: e.target.checked })} className="h-4 w-4 accent-primary" />
            <span>{t('k8sResources.wizard.allowExpansion', { defaultValue: 'Allow Volume Expansion' })}</span>
          </label>
          <label className="flex cursor-pointer items-center gap-2">
            <input type="checkbox" checked={state.isDefault} onChange={(e) => onChange({ ...state, isDefault: e.target.checked })} className="h-4 w-4 accent-primary" />
            <span>{t('k8sResources.wizard.setAsDefaultSc', { defaultValue: 'Set as Default StorageClass' })}</span>
          </label>
        </div>
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.parameters', { defaultValue: 'Parameters' })}>
        <KVListEditor items={state.parameters} keyPlaceholder="type" valuePlaceholder="gp3" addLabel={t('k8sResources.wizard.addParameter', { defaultValue: 'Add Parameter' })} onChange={(parameters) => onChange({ ...state, parameters })} />
      </SectionCard>
    </>
  );
}

export function GatewayFormFields({ state, onChange }: { state: GatewayFormState; onChange: (next: GatewayFormState) => void }) {
  const { t } = useTranslation();
  const patchListener = (idx: number, delta: Partial<GatewayFormState['listeners'][number]>) =>
    onChange({ ...state, listeners: state.listeners.map((x, i) => (i === idx ? { ...x, ...delta } : x)) });
  return (
    <>
      <SectionCard title={t('k8sResources.wizard.sections.gatewayConfig', { defaultValue: 'Gateway Configuration' })}>
        <WizardInputField label={t('k8sResources.wizard.gatewayClassName', { defaultValue: 'GatewayClass Name' })} value={state.gatewayClassName} onChange={(gatewayClassName) => onChange({ ...state, gatewayClassName })} placeholder="envoy" />
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.listeners', { defaultValue: 'Listeners' })}>
        <div className="space-y-2.5">
          {state.listeners.map((l, idx) => (
            <div key={idx} className="space-y-2 rounded-md border bg-muted/20 p-2.5">
              <div className="grid grid-cols-12 items-center gap-2">
                <Input value={l.name} onChange={(e) => patchListener(idx, { name: e.target.value })} placeholder="http" className="col-span-4 h-8 font-mono text-xs" />
                <div className="col-span-4">
                  <WizardSelectField value={l.protocol} onChange={(v) => patchListener(idx, { protocol: v as GatewayFormState['listeners'][number]['protocol'] })} options={['HTTP', 'HTTPS', 'TCP', 'TLS']} />
                </div>
                <Input value={l.port} onChange={(e) => patchListener(idx, { port: e.target.value })} placeholder="80" className="col-span-3 h-8 font-mono text-xs" />
                <Button type="button" variant="ghost" size="icon" className="col-span-1 h-8 w-8 text-muted-foreground hover:text-destructive" onClick={() => onChange({ ...state, listeners: state.listeners.filter((_, i) => i !== idx) })}><Trash2 className="h-3.5 w-3.5" /></Button>
              </div>
              <div className="grid grid-cols-2 gap-2">
                <Input value={l.hostname} onChange={(e) => patchListener(idx, { hostname: e.target.value })} placeholder="*.example.com" className="h-8 font-mono text-xs" />
                {(l.protocol === 'HTTPS' || l.protocol === 'TLS') && (
                  <Input value={l.tlsSecretName} onChange={(e) => patchListener(idx, { tlsSecretName: e.target.value })} placeholder="tls-secret-name" className="h-8 font-mono text-xs" />
                )}
              </div>
            </div>
          ))}
          <Button type="button" variant="outline" size="sm" className="h-7 text-xs" onClick={() => onChange({ ...state, listeners: [...state.listeners, { name: `listener-${state.listeners.length + 1}`, protocol: 'HTTP', port: '8080', hostname: '', tlsSecretName: '' }] })}>
            <Plus className="mr-1 h-3.5 w-3.5" />{t('k8sResources.wizard.addListener', { defaultValue: 'Add Listener' })}
          </Button>
        </div>
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.labels')}>
        <KVListEditor items={state.labels} keyPlaceholder="app" valuePlaceholder="demo-gateway" addLabel={t('k8sResources.wizard.addLabel')} onChange={(labels) => onChange({ ...state, labels })} />
      </SectionCard>
    </>
  );
}

export function HTTPRouteFormFields({ state, onChange }: { state: HTTPRouteFormState; onChange: (next: HTTPRouteFormState) => void }) {
  const { t } = useTranslation();
  const patchRule = (idx: number, delta: Partial<HTTPRouteFormState['rules'][number]>) =>
    onChange({ ...state, rules: state.rules.map((x, i) => (i === idx ? { ...x, ...delta } : x)) });
  return (
    <>
      <SectionCard title={t('k8sResources.wizard.sections.httpRouteConfig', { defaultValue: 'Parent Gateway & Hostnames' })}>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
          <WizardInputField label={t('k8sResources.wizard.parentGatewayName', { defaultValue: 'Gateway Name' })} value={state.parentGatewayName} onChange={(parentGatewayName) => onChange({ ...state, parentGatewayName })} placeholder="demo-gateway" />
          <WizardInputField label={t('k8sResources.wizard.parentGatewayNs', { defaultValue: 'Gateway Namespace' })} value={state.parentGatewayNamespace} onChange={(parentGatewayNamespace) => onChange({ ...state, parentGatewayNamespace })} placeholder="default" />
          <WizardInputField label={t('k8sResources.wizard.parentSectionName', { defaultValue: 'Section Name' })} value={state.parentSectionName} onChange={(parentSectionName) => onChange({ ...state, parentSectionName })} placeholder="http" />
        </div>
        <WizardInputField label={t('k8sResources.wizard.hostnames', { defaultValue: 'Hostnames (comma-separated)' })} value={state.hostnames} onChange={(hostnames) => onChange({ ...state, hostnames })} placeholder="demo.local, api.demo.local" />
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.routingRules')}>
        <div className="space-y-2.5">
          {state.rules.map((r, idx) => (
            <div key={idx} className="grid grid-cols-12 items-center gap-2">
              <div className="col-span-3">
                <WizardSelectField value={r.pathType} onChange={(v) => patchRule(idx, { pathType: v as 'PathPrefix' | 'Exact' })} options={['PathPrefix', 'Exact']} />
              </div>
              <Input value={r.path} onChange={(e) => patchRule(idx, { path: e.target.value })} placeholder="/" className="col-span-3 h-8 font-mono text-xs" />
              <Input value={r.backendName} onChange={(e) => patchRule(idx, { backendName: e.target.value })} placeholder="service-name" className="col-span-3 h-8 font-mono text-xs" />
              <Input value={r.backendPort} onChange={(e) => patchRule(idx, { backendPort: e.target.value })} placeholder="80" className="col-span-2 h-8 font-mono text-xs" />
              <Button type="button" variant="ghost" size="icon" className="col-span-1 h-8 w-8 text-muted-foreground hover:text-destructive" onClick={() => onChange({ ...state, rules: state.rules.filter((_, i) => i !== idx) })}><Trash2 className="h-3.5 w-3.5" /></Button>
            </div>
          ))}
          <Button type="button" variant="outline" size="sm" className="h-7 text-xs" onClick={() => onChange({ ...state, rules: [...state.rules, { pathType: 'PathPrefix', path: '/', backendName: 'demo-app', backendPort: '80', weight: '100' }] })}>
            <Plus className="mr-1 h-3.5 w-3.5" />{t('k8sResources.wizard.addRule')}
          </Button>
        </div>
      </SectionCard>
    </>
  );
}

export function HPAFormFields({ state, onChange }: { state: HPAFormState; onChange: (next: HPAFormState) => void }) {
  const { t } = useTranslation();
  return (
    <SectionCard title={t('k8sResources.wizard.sections.hpaConfig', { defaultValue: 'Autoscaling Target & Thresholds' })}>
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <WizardSelectField label={t('k8sResources.wizard.targetKind', { defaultValue: 'Target Kind' })} value={state.targetKind} onChange={(v) => onChange({ ...state, targetKind: v as 'Deployment' | 'StatefulSet' })} options={['Deployment', 'StatefulSet']} />
        <WizardInputField label={t('k8sResources.wizard.targetName', { defaultValue: 'Target Workload Name' })} value={state.targetName} onChange={(targetName) => onChange({ ...state, targetName })} placeholder="demo-app" />
      </div>
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <WizardInputField type="number" min={1} label={t('k8sResources.wizard.minReplicas', { defaultValue: 'Min Replicas' })} value={state.minReplicas} onChange={(minReplicas) => onChange({ ...state, minReplicas })} placeholder="1" />
        <WizardInputField type="number" min={1} label={t('k8sResources.wizard.maxReplicas', { defaultValue: 'Max Replicas' })} value={state.maxReplicas} onChange={(maxReplicas) => onChange({ ...state, maxReplicas })} placeholder="5" />
        <WizardInputField type="number" min={1} label={t('k8sResources.wizard.cpuUtil', { defaultValue: 'CPU Target %' })} value={state.cpuUtilization} onChange={(cpuUtilization) => onChange({ ...state, cpuUtilization })} placeholder="75" />
        <WizardInputField type="number" min={1} label={t('k8sResources.wizard.memUtil', { defaultValue: 'Mem Target %' })} value={state.memoryUtilization} onChange={(memoryUtilization) => onChange({ ...state, memoryUtilization })} placeholder="" />
      </div>
    </SectionCard>
  );
}

export function PDBFormFields({ state, onChange }: { state: PDBFormState; onChange: (next: PDBFormState) => void }) {
  const { t } = useTranslation();
  return (
    <>
      <SectionCard title={t('k8sResources.wizard.sections.pdbConfig', { defaultValue: 'Disruption Budget Policy' })}>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <WizardSelectField label={t('k8sResources.wizard.pdbMode', { defaultValue: 'Budget Mode' })} value={state.mode} onChange={(v) => onChange({ ...state, mode: v as 'minAvailable' | 'maxUnavailable' })} options={['minAvailable', 'maxUnavailable']} />
          <WizardInputField label={t('k8sResources.wizard.pdbValue', { defaultValue: 'Count or Percentage' })} value={state.value} onChange={(value) => onChange({ ...state, value })} placeholder="1 or 25%" />
        </div>
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.selector')}>
        <KVListEditor items={state.selector} keyPlaceholder="app" valuePlaceholder="demo-app" addLabel={t('k8sResources.wizard.addLabel')} onChange={(selector) => onChange({ ...state, selector })} />
      </SectionCard>
    </>
  );
}

export function NetworkPolicyFormFields({ state, onChange }: { state: NetworkPolicyFormState; onChange: (next: NetworkPolicyFormState) => void }) {
  const { t } = useTranslation();
  return (
    <>
      <SectionCard title={t('k8sResources.wizard.sections.selector')}>
        <KVListEditor items={state.podSelector} keyPlaceholder="app" valuePlaceholder="demo-app" addLabel={t('k8sResources.wizard.addLabel')} onChange={(podSelector) => onChange({ ...state, podSelector })} />
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.netpolConfig', { defaultValue: 'Policy Directions & Rules' })}>
        <div className="flex flex-wrap gap-6 text-xs">
          <label className="flex cursor-pointer items-center gap-2">
            <input type="checkbox" checked={state.ingressEnabled} onChange={(e) => onChange({ ...state, ingressEnabled: e.target.checked })} className="h-4 w-4 accent-primary" />
            <span>Ingress</span>
          </label>
          <label className="flex cursor-pointer items-center gap-2">
            <input type="checkbox" checked={state.egressEnabled} onChange={(e) => onChange({ ...state, egressEnabled: e.target.checked })} className="h-4 w-4 accent-primary" />
            <span>Egress</span>
          </label>
        </div>
        {state.ingressEnabled && (
          <div className="space-y-2.5 pt-1">
            <WizardInputField label={t('k8sResources.wizard.allowFromNamespace', { defaultValue: 'Allow Ingress From Namespace (optional)' })} value={state.allowFromNamespace} onChange={(allowFromNamespace) => onChange({ ...state, allowFromNamespace })} placeholder="ingress-nginx" />
            <div className="space-y-1.5">
              <p className="text-[11px] font-medium text-muted-foreground">{t('k8sResources.wizard.ingressPorts', { defaultValue: 'Allowed Ingress Ports' })}</p>
              {state.ingressPorts.map((p, idx) => (
                <div key={idx} className="grid grid-cols-12 items-center gap-2">
                  <div className="col-span-4">
                    <WizardSelectField value={p.protocol} onChange={(v) => onChange({ ...state, ingressPorts: state.ingressPorts.map((x, i) => (i === idx ? { ...x, protocol: v as 'TCP' | 'UDP' } : x)) })} options={['TCP', 'UDP']} />
                  </div>
                  <Input value={p.port} onChange={(e) => onChange({ ...state, ingressPorts: state.ingressPorts.map((x, i) => (i === idx ? { ...x, port: e.target.value } : x)) })} placeholder="80" className="col-span-7 h-8 font-mono text-xs" />
                  <Button type="button" variant="ghost" size="icon" className="col-span-1 h-8 w-8 text-muted-foreground hover:text-destructive" onClick={() => onChange({ ...state, ingressPorts: state.ingressPorts.filter((_, i) => i !== idx) })}><Trash2 className="h-3.5 w-3.5" /></Button>
                </div>
              ))}
              <Button type="button" variant="outline" size="sm" className="h-7 text-xs" onClick={() => onChange({ ...state, ingressPorts: [...state.ingressPorts, { protocol: 'TCP', port: '8080' }] })}>
                <Plus className="mr-1 h-3.5 w-3.5" />{t('k8sResources.wizard.addPort')}
              </Button>
            </div>
          </div>
        )}
      </SectionCard>
    </>
  );
}

export function ServiceAccountFormFields({ state, onChange }: { state: ServiceAccountFormState; onChange: (next: ServiceAccountFormState) => void }) {
  const { t } = useTranslation();
  return (
    <>
      <SectionCard title={t('k8sResources.wizard.sections.saConfig', { defaultValue: 'ServiceAccount Options' })}>
        <label className="flex cursor-pointer items-center gap-2 text-xs">
          <input type="checkbox" checked={state.automountServiceAccountToken} onChange={(e) => onChange({ ...state, automountServiceAccountToken: e.target.checked })} className="h-4 w-4 accent-primary" />
          <span>{t('k8sResources.wizard.automountToken', { defaultValue: 'Automount API Credentials (automountServiceAccountToken)' })}</span>
        </label>
        <WizardInputField label={t('k8sResources.wizard.imagePullSecrets', { defaultValue: 'ImagePullSecrets (comma-separated)' })} value={state.imagePullSecrets} onChange={(imagePullSecrets) => onChange({ ...state, imagePullSecrets })} placeholder="regcred" />
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.labels')}>
        <KVListEditor items={state.labels} keyPlaceholder="app" valuePlaceholder="demo-app" addLabel={t('k8sResources.wizard.addLabel')} onChange={(labels) => onChange({ ...state, labels })} />
      </SectionCard>
      <SectionCard title={t('k8sResources.wizard.sections.annotations')}>
        <KVListEditor items={state.annotations} keyPlaceholder="eks.amazonaws.com/role-arn" valuePlaceholder="arn:..." addLabel={t('k8sResources.wizard.addAnnotation')} onChange={(annotations) => onChange({ ...state, annotations })} />
      </SectionCard>
    </>
  );
}
