import { dumpYaml, parseYaml } from './k8s-yaml';

export type WizardResourceKind =
  | 'Deployment'
  | 'StatefulSet'
  | 'DaemonSet'
  | 'Job'
  | 'CronJob'
  | 'Service'
  | 'Ingress'
  | 'ConfigMap'
  | 'Secret'
  | 'PersistentVolumeClaim'
  | 'StorageClass'
  | 'Gateway'
  | 'HTTPRoute'
  | 'HorizontalPodAutoscaler'
  | 'PodDisruptionBudget'
  | 'NetworkPolicy'
  | 'ServiceAccount';

export const WIZARD_RESOURCE_KINDS: WizardResourceKind[] = [
  'Deployment',
  'StatefulSet',
  'DaemonSet',
  'Job',
  'CronJob',
  'Service',
  'Ingress',
  'ConfigMap',
  'Secret',
  'PersistentVolumeClaim',
  'StorageClass',
  'Gateway',
  'HTTPRoute',
  'HorizontalPodAutoscaler',
  'PodDisruptionBudget',
  'NetworkPolicy',
  'ServiceAccount',
];

export const isClusterScopedWizardKind = (kind: WizardResourceKind): boolean => kind === 'StorageClass';

export interface KVEntry { key: string; value: string; }
export interface ContainerPortSpec { name: string; containerPort: string; protocol: 'TCP' | 'UDP'; }
export type VolumeSourceType = 'configMap' | 'secret' | 'pvc' | 'emptyDir';
export interface VolumeMountSpec { name: string; mountPath: string; sourceType: VolumeSourceType; sourceName: string; readOnly: boolean; }
export interface ProbeSpec {
  enabled: boolean;
  type: 'httpGet' | 'tcpSocket' | 'exec';
  path: string;
  port: string;
  execCommand?: string;
  initialDelaySeconds: string;
  periodSeconds: string;
}

export interface TolerationSpec {
  key: string;
  operator: 'Equal' | 'Exists';
  value: string;
  effect: '' | 'NoSchedule' | 'PreferNoSchedule' | 'NoExecute';
}

export interface WizardContainerSpec {
  containerName: string;
  image: string;
  imagePullPolicy: 'IfNotPresent' | 'Always' | 'Never';
  command: string;
  ports: ContainerPortSpec[];
  env: KVEntry[];
  cpuRequest: string;
  memoryRequest: string;
  cpuLimit: string;
  memoryLimit: string;
  mounts: VolumeMountSpec[];
  livenessProbe: ProbeSpec;
  readinessProbe: ProbeSpec;
  startupProbe?: ProbeSpec;
}

export interface WorkloadContainerFields extends WizardContainerSpec {
  name: string;
  namespace: string;
  labels: KVEntry[];
  additionalContainers?: WizardContainerSpec[];
  initContainers?: WizardContainerSpec[];
  strategyType?: 'RollingUpdate' | 'Recreate';
  maxSurge?: string;
  maxUnavailable?: string;
  nodeSelector?: KVEntry[];
  tolerations?: TolerationSpec[];
  serviceAccountName?: string;
}

export interface DeploymentFormState extends WorkloadContainerFields { kind: 'Deployment'; replicas: string; }
export interface StatefulSetFormState extends WorkloadContainerFields { kind: 'StatefulSet'; replicas: string; serviceName: string; }
export interface DaemonSetFormState extends WorkloadContainerFields { kind: 'DaemonSet'; }
export interface JobFormState extends WorkloadContainerFields { kind: 'Job'; restartPolicy: 'Never' | 'OnFailure'; backoffLimit: string; completions: string; }
export interface CronJobFormState extends WorkloadContainerFields { kind: 'CronJob'; schedule: string; concurrencyPolicy: 'Allow' | 'Forbid' | 'Replace'; suspend: boolean; restartPolicy: 'Never' | 'OnFailure'; backoffLimit: string; }
export type WorkloadWizardFormState = DeploymentFormState | StatefulSetFormState | DaemonSetFormState | JobFormState | CronJobFormState;

export interface ServicePortSpec { name: string; protocol: 'TCP' | 'UDP'; port: string; targetPort: string; nodePort: string; }
export interface ServiceFormState { kind: 'Service'; name: string; namespace: string; serviceType: 'ClusterIP' | 'NodePort' | 'LoadBalancer'; selector: KVEntry[]; ports: ServicePortSpec[]; }
export interface IngressRuleSpec { host: string; path: string; pathType: 'Prefix' | 'Exact' | 'ImplementationSpecific'; serviceName: string; servicePort: string; }
export interface IngressFormState { kind: 'Ingress'; name: string; namespace: string; ingressClassName: string; annotations: KVEntry[]; rules: IngressRuleSpec[]; tlsEnabled: boolean; tlsSecretName: string; tlsHosts: string; }
export interface ConfigMapFormState { kind: 'ConfigMap'; name: string; namespace: string; labels: KVEntry[]; entries: KVEntry[]; }
export interface SecretFormState { kind: 'Secret'; name: string; namespace: string; secretType: 'Opaque' | 'kubernetes.io/tls' | 'kubernetes.io/dockerconfigjson'; labels: KVEntry[]; entries: KVEntry[]; }

export interface PVCFormState {
  kind: 'PersistentVolumeClaim';
  name: string;
  namespace: string;
  storageClassName: string;
  accessModes: string[];
  storage: string;
  volumeMode: 'Filesystem' | 'Block';
  labels: KVEntry[];
}

export interface StorageClassFormState {
  kind: 'StorageClass';
  name: string;
  namespace: string;
  provisioner: string;
  reclaimPolicy: 'Delete' | 'Retain';
  volumeBindingMode: 'WaitForFirstConsumer' | 'Immediate';
  allowVolumeExpansion: boolean;
  isDefault: boolean;
  parameters: KVEntry[];
}

export interface GatewayListenerSpec {
  name: string;
  protocol: 'HTTP' | 'HTTPS' | 'TCP' | 'TLS';
  port: string;
  hostname: string;
  tlsSecretName: string;
}

export interface GatewayFormState {
  kind: 'Gateway';
  name: string;
  namespace: string;
  gatewayClassName: string;
  listeners: GatewayListenerSpec[];
  labels: KVEntry[];
}

export interface HTTPRouteRuleWizardSpec {
  pathType: 'PathPrefix' | 'Exact';
  path: string;
  backendName: string;
  backendPort: string;
  weight: string;
}

export interface HTTPRouteFormState {
  kind: 'HTTPRoute';
  name: string;
  namespace: string;
  parentGatewayName: string;
  parentGatewayNamespace: string;
  parentSectionName: string;
  hostnames: string;
  rules: HTTPRouteRuleWizardSpec[];
}

export interface HPAFormState {
  kind: 'HorizontalPodAutoscaler';
  name: string;
  namespace: string;
  targetKind: 'Deployment' | 'StatefulSet';
  targetName: string;
  minReplicas: string;
  maxReplicas: string;
  cpuUtilization: string;
  memoryUtilization: string;
}

export interface PDBFormState {
  kind: 'PodDisruptionBudget';
  name: string;
  namespace: string;
  mode: 'minAvailable' | 'maxUnavailable';
  value: string;
  selector: KVEntry[];
}

export interface NetworkPolicyPortSpec {
  protocol: 'TCP' | 'UDP';
  port: string;
}

export interface NetworkPolicyFormState {
  kind: 'NetworkPolicy';
  name: string;
  namespace: string;
  podSelector: KVEntry[];
  ingressEnabled: boolean;
  egressEnabled: boolean;
  allowFromNamespace: string;
  ingressPorts: NetworkPolicyPortSpec[];
  egressPorts: NetworkPolicyPortSpec[];
}

export interface ServiceAccountFormState {
  kind: 'ServiceAccount';
  name: string;
  namespace: string;
  automountServiceAccountToken: boolean;
  imagePullSecrets: string;
  labels: KVEntry[];
  annotations: KVEntry[];
}

export type WizardFormState =
  | WorkloadWizardFormState
  | ServiceFormState
  | IngressFormState
  | ConfigMapFormState
  | SecretFormState
  | PVCFormState
  | StorageClassFormState
  | GatewayFormState
  | HTTPRouteFormState
  | HPAFormState
  | PDBFormState
  | NetworkPolicyFormState
  | ServiceAccountFormState;

export interface WizardValidationIssue {
  field: string;
  message: string;
}

const WORKLOAD_KINDS = new Set<string>(['Deployment', 'StatefulSet', 'DaemonSet', 'Job', 'CronJob']);
export function isWorkloadWizardState(state: WizardFormState): state is WorkloadWizardFormState { return WORKLOAD_KINDS.has(state.kind); }

export const createDefaultProbe = (): ProbeSpec => ({
  enabled: false,
  type: 'httpGet',
  path: '/healthz',
  port: '80',
  execCommand: 'true',
  initialDelaySeconds: '10',
  periodSeconds: '10',
});

export const createDefaultExtraContainer = (name = 'sidecar'): WizardContainerSpec => ({
  containerName: name,
  image: 'busybox:1.36',
  imagePullPolicy: 'IfNotPresent',
  command: '',
  ports: [],
  env: [],
  cpuRequest: '50m',
  memoryRequest: '64Mi',
  cpuLimit: '200m',
  memoryLimit: '256Mi',
  mounts: [],
  livenessProbe: createDefaultProbe(),
  readinessProbe: createDefaultProbe(),
  startupProbe: createDefaultProbe(),
});

const baseWorkload = (name: string, namespace: string, image: string, withHttpPort: boolean, command = ''): WorkloadContainerFields => ({
  name,
  namespace,
  labels: [{ key: 'app', value: name }],
  containerName: 'app',
  image,
  imagePullPolicy: 'IfNotPresent',
  command,
  ports: withHttpPort ? [{ name: 'http', containerPort: '80', protocol: 'TCP' }] : [],
  env: [],
  cpuRequest: '100m',
  memoryRequest: '128Mi',
  cpuLimit: '500m',
  memoryLimit: '512Mi',
  mounts: [],
  livenessProbe: createDefaultProbe(),
  readinessProbe: createDefaultProbe(),
  startupProbe: createDefaultProbe(),
  additionalContainers: [],
  initContainers: [],
  strategyType: 'RollingUpdate',
  maxSurge: '25%',
  maxUnavailable: '25%',
  nodeSelector: [],
  tolerations: [],
  serviceAccountName: '',
});

export function createDefaultFormState(kind: WizardResourceKind, namespace = 'default'): WizardFormState {
  const ns = namespace.trim() || 'default';
  switch (kind) {
    case 'Deployment': return { kind, ...baseWorkload('demo-app', ns, 'nginx:1.27-alpine', true), replicas: '1' };
    case 'StatefulSet': return { kind, ...baseWorkload('demo-stateful', ns, 'nginx:1.27-alpine', true), replicas: '1', serviceName: 'demo-stateful' };
    case 'DaemonSet': return { kind, ...baseWorkload('demo-agent', ns, 'busybox:1.36', false, 'sh -c "while true; do sleep 3600; done"') };
    case 'Job': return { kind, ...baseWorkload('demo-job', ns, 'busybox:1.36', false, 'sh -c "echo hello from job"'), restartPolicy: 'Never', backoffLimit: '4', completions: '1' };
    case 'CronJob': return { kind, ...baseWorkload('demo-cronjob', ns, 'busybox:1.36', false, 'sh -c "date; echo hello from cronjob"'), schedule: '*/5 * * * *', concurrencyPolicy: 'Forbid', suspend: false, restartPolicy: 'OnFailure', backoffLimit: '3' };
    case 'Service': return { kind, name: 'demo-app', namespace: ns, serviceType: 'ClusterIP', selector: [{ key: 'app', value: 'demo-app' }], ports: [{ name: 'http', protocol: 'TCP', port: '80', targetPort: '80', nodePort: '' }] };
    case 'Ingress': return { kind, name: 'demo-ingress', namespace: ns, ingressClassName: '', annotations: [], rules: [{ host: 'demo.local', path: '/', pathType: 'Prefix', serviceName: 'demo-app', servicePort: '80' }], tlsEnabled: false, tlsSecretName: '', tlsHosts: '' };
    case 'ConfigMap': return { kind, name: 'demo-config', namespace: ns, labels: [], entries: [{ key: 'APP_ENV', value: 'production' }, { key: 'LOG_LEVEL', value: 'info' }] };
    case 'Secret': return { kind, name: 'demo-secret', namespace: ns, secretType: 'Opaque', labels: [], entries: [{ key: 'DB_USER', value: 'app' }, { key: 'DB_PASSWORD', value: 'change-me' }] };
    case 'PersistentVolumeClaim': return { kind, name: 'demo-pvc', namespace: ns, storageClassName: '', accessModes: ['ReadWriteOnce'], storage: '10Gi', volumeMode: 'Filesystem', labels: [] };
    case 'StorageClass': return { kind, name: 'demo-sc', namespace: '', provisioner: 'rancher.io/local-path', reclaimPolicy: 'Delete', volumeBindingMode: 'WaitForFirstConsumer', allowVolumeExpansion: true, isDefault: false, parameters: [] };
    case 'Gateway': return { kind, name: 'demo-gateway', namespace: ns, gatewayClassName: 'envoy', listeners: [{ name: 'http', protocol: 'HTTP', port: '80', hostname: '', tlsSecretName: '' }], labels: [] };
    case 'HTTPRoute': return { kind, name: 'demo-httproute', namespace: ns, parentGatewayName: 'demo-gateway', parentGatewayNamespace: ns, parentSectionName: '', hostnames: 'demo.local', rules: [{ pathType: 'PathPrefix', path: '/', backendName: 'demo-app', backendPort: '80', weight: '100' }] };
    case 'HorizontalPodAutoscaler': return { kind, name: 'demo-hpa', namespace: ns, targetKind: 'Deployment', targetName: 'demo-app', minReplicas: '1', maxReplicas: '5', cpuUtilization: '75', memoryUtilization: '' };
    case 'PodDisruptionBudget': return { kind, name: 'demo-pdb', namespace: ns, mode: 'minAvailable', value: '1', selector: [{ key: 'app', value: 'demo-app' }] };
    case 'NetworkPolicy': return { kind, name: 'demo-netpol', namespace: ns, podSelector: [{ key: 'app', value: 'demo-app' }], ingressEnabled: true, egressEnabled: false, allowFromNamespace: '', ingressPorts: [{ protocol: 'TCP', port: '80' }], egressPorts: [] };
    case 'ServiceAccount': return { kind, name: 'demo-sa', namespace: ns, automountServiceAccountToken: true, imagePullSecrets: '', labels: [], annotations: [] };
  }
}

const asRec = (v: unknown): Record<string, unknown> | undefined => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : undefined);
const asArr = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);
const str = (v: unknown, fb = '') => (typeof v === 'string' ? v : fb);
const strVal = (v: unknown, fb = '') => (v !== undefined && v !== null ? String(v) : fb);
const posInt = (val: string, fb: number) => { const n = Number.parseInt(val.trim(), 10); return Number.isFinite(n) && n >= 0 ? n : fb; };

function cloneObj<T>(v: T): T {
  if (v === null || v === undefined || typeof v !== 'object') return v;
  if (Array.isArray(v)) return v.map((it) => cloneObj(it)) as unknown as T;
  const out: Record<string, unknown> = {};
  for (const [k, val] of Object.entries(v as Record<string, unknown>)) {
    out[k] = cloneObj(val);
  }
  return out as T;
}

function kvToRec(entries: KVEntry[]): Record<string, string> | undefined {
  const out: Record<string, string> = {};
  entries.forEach((e) => { const k = e.key.trim(); if (k) out[k] = e.value; });
  return Object.keys(out).length ? out : undefined;
}
const recToKv = (obj: unknown): KVEntry[] => {
  const rec = asRec(obj);
  return rec ? Object.entries(rec).map(([key, value]) => ({ key, value: strVal(value) })) : [];
};

function splitCommandArgs(cmd: string): string[] {
  const res: string[] = [];
  let cur = '', quote: '"' | "'" | null = null;
  for (let i = 0; i < cmd.length; i++) {
    const ch = cmd[i];
    if (quote) {
      if (quote === '"' && ch === '\\' && i + 1 < cmd.length) { cur += cmd[++i]; }
      else if (ch === quote) quote = null;
      else cur += ch;
    } else if (ch === '"' || ch === "'") quote = ch;
    else if (/\s/.test(ch)) { if (cur) { res.push(cur); cur = ''; } }
    else cur += ch;
  }
  if (cur) res.push(cur);
  return res;
}

const joinCommandArgs = (args: unknown) =>
  Array.isArray(args) && args.length ? args.map((x) => { const s = String(x); return /\s/.test(s) ? `"${s.replace(/"/g, '\\"')}"` : s; }).join(' ') : '';

function buildProbe(p?: ProbeSpec): Record<string, unknown> | undefined {
  if (!p || !p.enabled) return undefined;
  let out: Record<string, unknown>;
  if (p.type === 'exec') {
    const cmd = splitCommandArgs((p.execCommand ?? '').trim());
    out = { exec: { command: cmd.length ? cmd : ['true'] } };
  } else if (p.type === 'tcpSocket') {
    const port = posInt(p.port, 80);
    out = { tcpSocket: { port } };
  } else {
    const port = posInt(p.port, 80);
    out = { httpGet: { path: p.path.trim() || '/', port } };
  }
  if (p.initialDelaySeconds.trim()) out.initialDelaySeconds = posInt(p.initialDelaySeconds, 10);
  if (p.periodSeconds.trim()) out.periodSeconds = posInt(p.periodSeconds, 10);
  return out;
}

function parseProbe(raw: unknown): ProbeSpec {
  const base = createDefaultProbe();
  const rec = asRec(raw);
  if (!rec) return base;
  const http = asRec(rec.httpGet), tcp = asRec(rec.tcpSocket), execObj = asRec(rec.exec);
  if (!http && !tcp && !execObj) return base;
  base.enabled = true;
  if (execObj) {
    base.type = 'exec';
    base.execCommand = joinCommandArgs(execObj.command) || 'true';
  } else if (tcp) {
    base.type = 'tcpSocket';
    base.port = strVal(tcp.port, '80');
  } else if (http) {
    base.type = 'httpGet';
    base.path = str(http.path, '/');
    base.port = strVal(http.port, '80');
  }
  if (rec.initialDelaySeconds !== undefined) base.initialDelaySeconds = String(rec.initialDelaySeconds);
  if (rec.periodSeconds !== undefined) base.periodSeconds = String(rec.periodSeconds);
  return base;
}

function buildContainerObject(
  s: WizardContainerSpec,
  baseContainer?: Record<string, unknown>,
  volumesAcc?: Map<string, Record<string, unknown>>,
): Record<string, unknown> {
  const c: Record<string, unknown> = baseContainer ? cloneObj(baseContainer) : {};
  c.name = s.containerName.trim() || 'app';
  c.image = s.image.trim() || 'nginx:1.27-alpine';
  if (s.imagePullPolicy && s.imagePullPolicy !== 'IfNotPresent') c.imagePullPolicy = s.imagePullPolicy;
  else delete c.imagePullPolicy;

  const cmd = splitCommandArgs(s.command.trim());
  if (cmd.length) c.command = cmd;
  else delete c.command;

  const ports = s.ports.filter((p) => p.containerPort.trim()).map((p) => ({
    ...(p.name.trim() ? { name: p.name.trim() } : {}),
    containerPort: posInt(p.containerPort, 80),
    ...(p.protocol && p.protocol !== 'TCP' ? { protocol: p.protocol } : {}),
  }));
  if (ports.length) c.ports = ports;
  else delete c.ports;

  const env = s.env.filter((e) => e.key.trim()).map((e) => ({ name: e.key.trim(), value: e.value }));
  if (env.length) c.env = env;
  else delete c.env;

  const baseRes = asRec(c.resources) ? cloneObj(asRec(c.resources)!) : {};
  const req: Record<string, unknown> = asRec(baseRes.requests) ? cloneObj(asRec(baseRes.requests)!) : {};
  const lim: Record<string, unknown> = asRec(baseRes.limits) ? cloneObj(asRec(baseRes.limits)!) : {};
  if (s.cpuRequest.trim()) req.cpu = s.cpuRequest.trim(); else delete req.cpu;
  if (s.memoryRequest.trim()) req.memory = s.memoryRequest.trim(); else delete req.memory;
  if (s.cpuLimit.trim()) lim.cpu = s.cpuLimit.trim(); else delete lim.cpu;
  if (s.memoryLimit.trim()) lim.memory = s.memoryLimit.trim(); else delete lim.memory;
  if (Object.keys(req).length || Object.keys(lim).length) {
    c.resources = {
      ...baseRes,
      ...(Object.keys(req).length ? { requests: req } : {}),
      ...(Object.keys(lim).length ? { limits: lim } : {}),
    };
    if (!Object.keys(req).length) delete (c.resources as Record<string, unknown>).requests;
    if (!Object.keys(lim).length) delete (c.resources as Record<string, unknown>).limits;
  } else {
    delete c.resources;
  }

  const mounts = s.mounts.filter((m) => m.name.trim() && m.mountPath.trim());
  if (mounts.length) {
    c.volumeMounts = mounts.map((m) => ({
      name: m.name.trim(),
      mountPath: m.mountPath.trim(),
      ...(m.readOnly ? { readOnly: true } : {}),
    }));
    mounts.forEach((m) => {
      const vname = m.name.trim(), src = m.sourceName.trim() || vname;
      if (volumesAcc && !volumesAcc.has(vname)) {
        volumesAcc.set(
          vname,
          m.sourceType === 'configMap' ? { name: vname, configMap: { name: src } }
            : m.sourceType === 'secret' ? { name: vname, secret: { secretName: src } }
            : m.sourceType === 'pvc' ? { name: vname, persistentVolumeClaim: { claimName: src } }
            : { name: vname, emptyDir: {} },
        );
      }
    });
  } else {
    delete c.volumeMounts;
  }

  const live = buildProbe(s.livenessProbe), ready = buildProbe(s.readinessProbe), startup = buildProbe(s.startupProbe);
  if (live) c.livenessProbe = live; else delete c.livenessProbe;
  if (ready) c.readinessProbe = ready; else delete c.readinessProbe;
  if (startup) c.startupProbe = startup; else delete c.startupProbe;

  return c;
}

function buildPodSpec(
  s: WorkloadContainerFields,
  restartPolicy?: 'Never' | 'OnFailure',
  basePodSpec?: Record<string, unknown>,
): Record<string, unknown> {
  const out: Record<string, unknown> = basePodSpec ? cloneObj(basePodSpec) : {};
  const baseContainers = asArr(out.containers).map((it) => asRec(it));
  const baseInits = asArr(out.initContainers).map((it) => asRec(it));

  // Preserve any unmodeled volumes (e.g., hostPath/downwardAPI/projected) that aren't recreated from mounts
  const volumesMap = new Map<string, Record<string, unknown>>();
  asArr(out.volumes).forEach((v) => {
    const rec = asRec(v);
    if (rec && typeof rec.name === 'string' && !rec.configMap && !rec.secret && !rec.persistentVolumeClaim && !rec.emptyDir) {
      volumesMap.set(rec.name, cloneObj(rec));
    }
  });

  const allAppSpecs: WizardContainerSpec[] = [s, ...(s.additionalContainers ?? [])];
  out.containers = allAppSpecs.map((cs, idx) => buildContainerObject(cs, baseContainers[idx], volumesMap));

  const initSpecs = s.initContainers ?? [];
  if (initSpecs.length) {
    out.initContainers = initSpecs.map((cs, idx) => buildContainerObject(cs, baseInits[idx], volumesMap));
  } else {
    delete out.initContainers;
  }

  if (volumesMap.size > 0) out.volumes = Array.from(volumesMap.values());
  else delete out.volumes;

  if (restartPolicy) out.restartPolicy = restartPolicy;

  const nodeSel = kvToRec(s.nodeSelector ?? []);
  if (nodeSel) out.nodeSelector = nodeSel;
  else delete out.nodeSelector;

  const tols = (s.tolerations ?? [])
    .filter((t) => t.key.trim() || t.operator === 'Exists')
    .map((t) => ({
      ...(t.key.trim() ? { key: t.key.trim() } : {}),
      operator: t.operator || 'Equal',
      ...(t.operator !== 'Exists' && t.value.trim() ? { value: t.value.trim() } : {}),
      ...(t.effect ? { effect: t.effect } : {}),
    }));
  if (tols.length) out.tolerations = tols;
  else delete out.tolerations;

  if (s.serviceAccountName?.trim()) out.serviceAccountName = s.serviceAccountName.trim();
  else delete out.serviceAccountName;

  return out;
}

function parseSingleContainer(
  c: Record<string, unknown>,
  volMap: Map<string, { sourceType: VolumeSourceType; sourceName: string }>,
  fallbackName = 'app',
): WizardContainerSpec {
  const res = asRec(c.resources) ?? {}, req = asRec(res.requests) ?? {}, lim = asRec(res.limits) ?? {};
  return {
    containerName: str(c.name, fallbackName),
    image: str(c.image),
    imagePullPolicy: c.imagePullPolicy === 'Always' || c.imagePullPolicy === 'Never' ? c.imagePullPolicy : 'IfNotPresent',
    command: joinCommandArgs(c.command),
    ports: asArr(c.ports).map((p) => { const r = asRec(p) ?? {}; return { name: str(r.name), containerPort: strVal(r.containerPort), protocol: r.protocol === 'UDP' ? 'UDP' : 'TCP' }; }),
    env: asArr(c.env).map((e) => { const r = asRec(e) ?? {}; return { key: str(r.name), value: strVal(r.value) }; }),
    cpuRequest: strVal(req.cpu),
    memoryRequest: strVal(req.memory),
    cpuLimit: strVal(lim.cpu),
    memoryLimit: strVal(lim.memory),
    mounts: asArr(c.volumeMounts).map((m) => {
      const r = asRec(m) ?? {};
      const v = volMap.get(str(r.name));
      return { name: str(r.name), mountPath: str(r.mountPath), sourceType: v?.sourceType ?? 'emptyDir', sourceName: v?.sourceName ?? '', readOnly: Boolean(r.readOnly) };
    }),
    livenessProbe: parseProbe(c.livenessProbe),
    readinessProbe: parseProbe(c.readinessProbe),
    startupProbe: parseProbe(c.startupProbe),
  };
}

function parseWorkloadFields(
  name: string,
  namespace: string,
  labelsObj: unknown,
  spec: Record<string, unknown>,
  podSpec: Record<string, unknown>,
): WorkloadContainerFields {
  const volMap = new Map<string, { sourceType: VolumeSourceType; sourceName: string }>();
  asArr(podSpec.volumes).forEach((item) => {
    const r = asRec(item);
    if (!r || typeof r.name !== 'string') return;
    const cm = asRec(r.configMap), sec = asRec(r.secret), pvc = asRec(r.persistentVolumeClaim);
    volMap.set(r.name, cm ? { sourceType: 'configMap', sourceName: str(cm.name) } : sec ? { sourceType: 'secret', sourceName: str(sec.secretName) } : pvc ? { sourceType: 'pvc', sourceName: str(pvc.claimName) } : { sourceType: 'emptyDir', sourceName: '' });
  });

  const containers = asArr(podSpec.containers).map((it) => asRec(it) ?? {});
  const primary = parseSingleContainer(containers[0] ?? {}, volMap, 'app');
  const additionalContainers = containers.slice(1).map((c, idx) => parseSingleContainer(c, volMap, `sidecar-${idx + 1}`));
  const initContainers = asArr(podSpec.initContainers).map((it, idx) => parseSingleContainer(asRec(it) ?? {}, volMap, `init-${idx + 1}`));

  const strategy = asRec(spec.strategy);
  const ru = asRec(strategy?.rollingUpdate);
  const strategyType: 'RollingUpdate' | 'Recreate' = strategy?.type === 'Recreate' ? 'Recreate' : 'RollingUpdate';

  const tolerations: TolerationSpec[] = asArr(podSpec.tolerations).map((t) => {
    const r = asRec(t) ?? {};
    return {
      key: str(r.key),
      operator: r.operator === 'Exists' ? 'Exists' : 'Equal',
      value: str(r.value),
      effect: r.effect === 'NoSchedule' || r.effect === 'PreferNoSchedule' || r.effect === 'NoExecute' ? r.effect : '',
    };
  });

  return {
    name,
    namespace,
    labels: recToKv(labelsObj),
    ...primary,
    additionalContainers,
    initContainers,
    strategyType,
    maxSurge: strVal(ru?.maxSurge, strategyType === 'RollingUpdate' ? '25%' : ''),
    maxUnavailable: strVal(ru?.maxUnavailable, strategyType === 'RollingUpdate' ? '25%' : ''),
    nodeSelector: recToKv(podSpec.nodeSelector),
    tolerations,
    serviceAccountName: str(podSpec.serviceAccountName),
  };
}

export function formStateToManifest(state: WizardFormState, baseManifest?: Record<string, unknown>): Record<string, unknown> {
  const canMerge = Boolean(baseManifest && str(baseManifest.kind).trim() === state.kind);
  const doc: Record<string, unknown> = canMerge ? cloneObj(baseManifest!) : {};
  const meta: Record<string, unknown> = asRec(doc.metadata) ? cloneObj(asRec(doc.metadata)!) : {};
  const spec: Record<string, unknown> = asRec(doc.spec) ? cloneObj(asRec(doc.spec)!) : {};

  const name = state.name.trim() || 'unnamed';
  const namespace = state.namespace.trim() || 'default';
  meta.name = name;
  if (isClusterScopedWizardKind(state.kind)) {
    delete meta.namespace;
  } else {
    meta.namespace = namespace;
  }

  if (isWorkloadWizardState(state)) {
    const labels = kvToRec(state.labels) ?? { app: name };
    meta.labels = labels;
    const isCron = state.kind === 'CronJob';
    const jobSpecBase = isCron ? (asRec(asRec(spec.jobTemplate)?.spec) ?? {}) : spec;
    const tplBase = asRec(jobSpecBase.template) ?? {};
    const tplMetaBase = asRec(tplBase.metadata) ? cloneObj(asRec(tplBase.metadata)!) : {};
    tplMetaBase.labels = labels;
    const podSpecBase = asRec(tplBase.spec);

    const buildTpl = (rp?: 'Never' | 'OnFailure') => ({
      ...tplBase,
      metadata: tplMetaBase,
      spec: buildPodSpec(state, rp, podSpecBase),
    });

    switch (state.kind) {
      case 'Deployment': {
        const nextSpec: Record<string, unknown> = {
          ...spec,
          replicas: posInt(state.replicas, 1),
          selector: { ...(asRec(spec.selector) ?? {}), matchLabels: labels },
          template: buildTpl(),
        };
        if (state.strategyType === 'Recreate') {
          nextSpec.strategy = { type: 'Recreate' };
        } else if (state.strategyType === 'RollingUpdate' && (state.maxSurge?.trim() || state.maxUnavailable?.trim() || asRec(spec.strategy))) {
          const ru: Record<string, unknown> = {};
          if (state.maxSurge?.trim()) ru.maxSurge = /^\d+$/.test(state.maxSurge.trim()) ? Number.parseInt(state.maxSurge.trim(), 10) : state.maxSurge.trim();
          if (state.maxUnavailable?.trim()) ru.maxUnavailable = /^\d+$/.test(state.maxUnavailable.trim()) ? Number.parseInt(state.maxUnavailable.trim(), 10) : state.maxUnavailable.trim();
          nextSpec.strategy = { type: 'RollingUpdate', ...(Object.keys(ru).length ? { rollingUpdate: ru } : {}) };
        }
        return { ...doc, apiVersion: str(doc.apiVersion, 'apps/v1'), kind: 'Deployment', metadata: meta, spec: nextSpec };
      }
      case 'StatefulSet':
        return {
          ...doc,
          apiVersion: str(doc.apiVersion, 'apps/v1'),
          kind: 'StatefulSet',
          metadata: meta,
          spec: {
            ...spec,
            serviceName: state.serviceName.trim() || name,
            replicas: posInt(state.replicas, 1),
            selector: { ...(asRec(spec.selector) ?? {}), matchLabels: labels },
            template: buildTpl(),
          },
        };
      case 'DaemonSet':
        return {
          ...doc,
          apiVersion: str(doc.apiVersion, 'apps/v1'),
          kind: 'DaemonSet',
          metadata: meta,
          spec: { ...spec, selector: { ...(asRec(spec.selector) ?? {}), matchLabels: labels }, template: buildTpl() },
        };
      case 'Job': {
        const nextSpec: Record<string, unknown> = {
          ...spec,
          backoffLimit: posInt(state.backoffLimit, 4),
          template: buildTpl(state.restartPolicy || 'Never'),
        };
        if (state.completions.trim()) nextSpec.completions = posInt(state.completions, 1);
        else delete nextSpec.completions;
        return { ...doc, apiVersion: str(doc.apiVersion, 'batch/v1'), kind: 'Job', metadata: meta, spec: nextSpec };
      }
      case 'CronJob':
        return {
          ...doc,
          apiVersion: str(doc.apiVersion, 'batch/v1'),
          kind: 'CronJob',
          metadata: meta,
          spec: {
            ...spec,
            schedule: state.schedule.trim() || '*/5 * * * *',
            concurrencyPolicy: state.concurrencyPolicy || 'Forbid',
            suspend: Boolean(state.suspend),
            jobTemplate: {
              ...(asRec(spec.jobTemplate) ?? {}),
              spec: {
                ...jobSpecBase,
                backoffLimit: posInt(state.backoffLimit, 3),
                template: buildTpl(state.restartPolicy || 'OnFailure'),
              },
            },
          },
        };
    }
  }

  switch (state.kind) {
    case 'Service': {
      const ports = state.ports.filter((p) => p.port.trim()).map((p) => {
        const port = posInt(p.port, 80), tp = p.targetPort.trim();
        return {
          ...(p.name.trim() ? { name: p.name.trim() } : {}),
          protocol: p.protocol || 'TCP',
          port,
          targetPort: /^\d+$/.test(tp) ? Number.parseInt(tp, 10) : tp || port,
          ...(state.serviceType === 'NodePort' && p.nodePort.trim() ? { nodePort: posInt(p.nodePort, 30080) } : {}),
        };
      });
      return {
        ...doc,
        apiVersion: str(doc.apiVersion, 'v1'),
        kind: 'Service',
        metadata: meta,
        spec: {
          ...spec,
          type: state.serviceType || 'ClusterIP',
          selector: kvToRec(state.selector) ?? { app: name },
          ports: ports.length ? ports : [{ protocol: 'TCP', port: 80, targetPort: 80 }],
        },
      };
    }
    case 'Ingress': {
      const annotations = kvToRec(state.annotations);
      if (annotations) meta.annotations = annotations; else delete meta.annotations;
      if (state.ingressClassName.trim()) spec.ingressClassName = state.ingressClassName.trim();
      else delete spec.ingressClassName;
      if (state.tlsEnabled) {
        const hosts = state.tlsHosts.split(',').map((h) => h.trim()).filter(Boolean);
        const tls: Record<string, unknown> = { ...(hosts.length ? { hosts } : {}), ...(state.tlsSecretName.trim() ? { secretName: state.tlsSecretName.trim() } : {}) };
        if (Object.keys(tls).length) spec.tls = [tls]; else delete spec.tls;
      } else {
        delete spec.tls;
      }
      spec.rules = state.rules.filter((r) => r.serviceName.trim()).map((r) => {
        const pr = r.servicePort.trim();
        return {
          ...(r.host.trim() ? { host: r.host.trim() } : {}),
          http: { paths: [{ path: r.path.trim() || '/', pathType: r.pathType || 'Prefix', backend: { service: { name: r.serviceName.trim(), port: /^\d+$/.test(pr) ? { number: Number.parseInt(pr, 10) } : { name: pr || 'http' } } } }] },
        };
      });
      return { ...doc, apiVersion: str(doc.apiVersion, 'networking.k8s.io/v1'), kind: 'Ingress', metadata: meta, spec };
    }
    case 'ConfigMap': {
      const labels = kvToRec(state.labels);
      if (labels) meta.labels = labels; else delete meta.labels;
      return { ...doc, apiVersion: str(doc.apiVersion, 'v1'), kind: 'ConfigMap', metadata: meta, data: kvToRec(state.entries) ?? {} };
    }
    case 'Secret': {
      const labels = kvToRec(state.labels);
      if (labels) meta.labels = labels; else delete meta.labels;
      return { ...doc, apiVersion: str(doc.apiVersion, 'v1'), kind: 'Secret', type: state.secretType || 'Opaque', metadata: meta, stringData: kvToRec(state.entries) ?? {} };
    }
    case 'PersistentVolumeClaim': {
      const labels = kvToRec(state.labels);
      if (labels) meta.labels = labels; else delete meta.labels;
      const nextSpec: Record<string, unknown> = {
        ...spec,
        accessModes: state.accessModes.length ? state.accessModes : ['ReadWriteOnce'],
        resources: { requests: { storage: state.storage.trim() || '10Gi' } },
      };
      if (state.storageClassName.trim()) nextSpec.storageClassName = state.storageClassName.trim();
      else delete nextSpec.storageClassName;
      if (state.volumeMode && state.volumeMode !== 'Filesystem') nextSpec.volumeMode = state.volumeMode;
      else delete nextSpec.volumeMode;
      return { ...doc, apiVersion: str(doc.apiVersion, 'v1'), kind: 'PersistentVolumeClaim', metadata: meta, spec: nextSpec };
    }
    case 'StorageClass': {
      const annotations: Record<string, string> = asRec(meta.annotations) ? { ...(meta.annotations as Record<string, string>) } : {};
      if (state.isDefault) annotations['storageclass.kubernetes.io/is-default-class'] = 'true';
      else delete annotations['storageclass.kubernetes.io/is-default-class'];
      if (Object.keys(annotations).length) meta.annotations = annotations;
      else delete meta.annotations;
      const params = kvToRec(state.parameters);
      const out: Record<string, unknown> = {
        ...doc,
        apiVersion: str(doc.apiVersion, 'storage.k8s.io/v1'),
        kind: 'StorageClass',
        metadata: meta,
        provisioner: state.provisioner.trim() || 'rancher.io/local-path',
        reclaimPolicy: state.reclaimPolicy || 'Delete',
        volumeBindingMode: state.volumeBindingMode || 'WaitForFirstConsumer',
        allowVolumeExpansion: Boolean(state.allowVolumeExpansion),
      };
      if (params) out.parameters = params; else delete out.parameters;
      return out;
    }
    case 'Gateway': {
      const labels = kvToRec(state.labels);
      if (labels) meta.labels = labels; else delete meta.labels;
      const listeners = state.listeners.filter((l) => l.name.trim() && l.port.trim()).map((l) => {
        const entry: Record<string, unknown> = {
          name: l.name.trim(),
          protocol: l.protocol || 'HTTP',
          port: posInt(l.port, 80),
        };
        if (l.hostname.trim()) entry.hostname = l.hostname.trim();
        if ((l.protocol === 'HTTPS' || l.protocol === 'TLS') && l.tlsSecretName.trim()) {
          entry.tls = { mode: 'Terminate', certificateRefs: [{ name: l.tlsSecretName.trim() }] };
        }
        return entry;
      });
      return {
        ...doc,
        apiVersion: str(doc.apiVersion, 'gateway.networking.k8s.io/v1'),
        kind: 'Gateway',
        metadata: meta,
        spec: {
          ...spec,
          gatewayClassName: state.gatewayClassName.trim() || 'envoy',
          listeners: listeners.length ? listeners : [{ name: 'http', protocol: 'HTTP', port: 80 }],
        },
      };
    }
    case 'HTTPRoute': {
      const parentRef: Record<string, unknown> = { name: state.parentGatewayName.trim() || 'demo-gateway' };
      if (state.parentGatewayNamespace.trim()) parentRef.namespace = state.parentGatewayNamespace.trim();
      if (state.parentSectionName.trim()) parentRef.sectionName = state.parentSectionName.trim();
      const hostnames = state.hostnames.split(',').map((h) => h.trim()).filter(Boolean);
      const nextSpec: Record<string, unknown> = {
        ...spec,
        parentRefs: [parentRef],
        rules: state.rules.filter((r) => r.backendName.trim()).map((r) => ({
          matches: [{ path: { type: r.pathType || 'PathPrefix', value: r.path.trim() || '/' } }],
          backendRefs: [{
            name: r.backendName.trim(),
            port: posInt(r.backendPort, 80),
            ...(r.weight.trim() ? { weight: posInt(r.weight, 100) } : {}),
          }],
        })),
      };
      if (hostnames.length) nextSpec.hostnames = hostnames; else delete nextSpec.hostnames;
      return { ...doc, apiVersion: str(doc.apiVersion, 'gateway.networking.k8s.io/v1'), kind: 'HTTPRoute', metadata: meta, spec: nextSpec };
    }
    case 'HorizontalPodAutoscaler': {
      const metrics: Record<string, unknown>[] = [];
      if (state.cpuUtilization.trim()) {
        metrics.push({ type: 'Resource', resource: { name: 'cpu', target: { type: 'Utilization', averageUtilization: posInt(state.cpuUtilization, 75) } } });
      }
      if (state.memoryUtilization.trim()) {
        metrics.push({ type: 'Resource', resource: { name: 'memory', target: { type: 'Utilization', averageUtilization: posInt(state.memoryUtilization, 80) } } });
      }
      return {
        ...doc,
        apiVersion: str(doc.apiVersion, 'autoscaling/v2'),
        kind: 'HorizontalPodAutoscaler',
        metadata: meta,
        spec: {
          ...spec,
          scaleTargetRef: { apiVersion: 'apps/v1', kind: state.targetKind || 'Deployment', name: state.targetName.trim() || 'demo-app' },
          minReplicas: posInt(state.minReplicas, 1),
          maxReplicas: posInt(state.maxReplicas, 5),
          metrics: metrics.length ? metrics : [{ type: 'Resource', resource: { name: 'cpu', target: { type: 'Utilization', averageUtilization: 75 } } }],
        },
      };
    }
    case 'PodDisruptionBudget': {
      const valRaw = state.value.trim() || '1';
      const valParsed = /^\d+$/.test(valRaw) ? Number.parseInt(valRaw, 10) : valRaw;
      const nextSpec: Record<string, unknown> = {
        ...spec,
        selector: { matchLabels: kvToRec(state.selector) ?? { app: 'demo-app' } },
      };
      delete nextSpec.minAvailable;
      delete nextSpec.maxUnavailable;
      nextSpec[state.mode === 'maxUnavailable' ? 'maxUnavailable' : 'minAvailable'] = valParsed;
      return { ...doc, apiVersion: str(doc.apiVersion, 'policy/v1'), kind: 'PodDisruptionBudget', metadata: meta, spec: nextSpec };
    }
    case 'NetworkPolicy': {
      const policyTypes: string[] = [];
      if (state.ingressEnabled) policyTypes.push('Ingress');
      if (state.egressEnabled) policyTypes.push('Egress');
      const nextSpec: Record<string, unknown> = {
        ...spec,
        podSelector: { matchLabels: kvToRec(state.podSelector) ?? {} },
        policyTypes: policyTypes.length ? policyTypes : ['Ingress'],
      };
      if (state.ingressEnabled) {
        const ports = state.ingressPorts.filter((p) => p.port.trim()).map((p) => ({
          protocol: p.protocol || 'TCP',
          port: /^\d+$/.test(p.port.trim()) ? Number.parseInt(p.port.trim(), 10) : p.port.trim(),
        }));
        const rule: Record<string, unknown> = {};
        if (state.allowFromNamespace.trim()) {
          rule.from = [{ namespaceSelector: { matchLabels: { 'kubernetes.io/metadata.name': state.allowFromNamespace.trim() } } }];
        }
        if (ports.length) rule.ports = ports;
        nextSpec.ingress = [rule];
      } else {
        delete nextSpec.ingress;
      }
      if (state.egressEnabled) {
        const ports = state.egressPorts.filter((p) => p.port.trim()).map((p) => ({
          protocol: p.protocol || 'TCP',
          port: /^\d+$/.test(p.port.trim()) ? Number.parseInt(p.port.trim(), 10) : p.port.trim(),
        }));
        nextSpec.egress = ports.length ? [{ ports }] : [{}];
      } else {
        delete nextSpec.egress;
      }
      return { ...doc, apiVersion: str(doc.apiVersion, 'networking.k8s.io/v1'), kind: 'NetworkPolicy', metadata: meta, spec: nextSpec };
    }
    case 'ServiceAccount': {
      const labels = kvToRec(state.labels);
      const annotations = kvToRec(state.annotations);
      if (labels) meta.labels = labels; else delete meta.labels;
      if (annotations) meta.annotations = annotations; else delete meta.annotations;
      const pullSecrets = state.imagePullSecrets.split(',').map((s) => s.trim()).filter(Boolean).map((name) => ({ name }));
      const out: Record<string, unknown> = {
        ...doc,
        apiVersion: str(doc.apiVersion, 'v1'),
        kind: 'ServiceAccount',
        metadata: meta,
        automountServiceAccountToken: Boolean(state.automountServiceAccountToken),
      };
      if (pullSecrets.length) out.imagePullSecrets = pullSecrets; else delete out.imagePullSecrets;
      return out;
    }
  }
}

export const formStateToYaml = (state: WizardFormState, baseManifest?: Record<string, unknown>) =>
  dumpYaml(formStateToManifest(state, baseManifest));

function decodeBase64Safe(val: string): string {
  try { return new TextDecoder('utf-8', { fatal: true }).decode(Uint8Array.from(atob(val), (c) => c.charCodeAt(0))); }
  catch { return val; }
}

export function yamlToFormState(
  yamlText: string,
  fallbackNamespace = 'default',
): { ok: true; state: WizardFormState; rawManifest: Record<string, unknown> } | { ok: false; error: string } {
  let doc: Record<string, unknown>;
  try { doc = parseYaml(yamlText); } catch (err) { return { ok: false, error: err instanceof Error ? err.message : 'Invalid YAML syntax' }; }
  const rawKind = str(doc.kind).trim();
  if (!WIZARD_RESOURCE_KINDS.includes(rawKind as WizardResourceKind)) {
    return { ok: false, error: `Unsupported kind "${rawKind || '(empty)'}". Expected one of: ${WIZARD_RESOURCE_KINDS.join(', ')}` };
  }
  const kind = rawKind as WizardResourceKind;
  const meta = asRec(doc.metadata) ?? {}, spec = asRec(doc.spec) ?? {};
  const name = str(meta.name);
  const namespace = isClusterScopedWizardKind(kind) ? '' : (str(meta.namespace).trim() ? str(meta.namespace) : fallbackNamespace);

  if (WORKLOAD_KINDS.has(kind)) {
    const isCron = kind === 'CronJob';
    const jobSpec = isCron ? asRec(asRec(spec.jobTemplate)?.spec) ?? {} : spec;
    const tpl = asRec(jobSpec.template) ?? {}, podSpec = asRec(tpl.spec) ?? {};
    const labelsObj = (!isCron && kind !== 'Job' ? asRec(asRec(spec.selector)?.matchLabels) : undefined) ?? asRec(asRec(tpl.metadata)?.labels) ?? asRec(meta.labels);
    const base = parseWorkloadFields(name, namespace, labelsObj, spec, podSpec);
    if (kind === 'Deployment') return { ok: true, rawManifest: doc, state: { kind, ...base, replicas: strVal(spec.replicas, '1') } };
    if (kind === 'StatefulSet') return { ok: true, rawManifest: doc, state: { kind, ...base, replicas: strVal(spec.replicas, '1'), serviceName: str(spec.serviceName, name) } };
    if (kind === 'DaemonSet') return { ok: true, rawManifest: doc, state: { kind, ...base } };
    if (kind === 'Job') return { ok: true, rawManifest: doc, state: { kind, ...base, restartPolicy: podSpec.restartPolicy === 'OnFailure' ? 'OnFailure' : 'Never', backoffLimit: strVal(spec.backoffLimit, '4'), completions: strVal(spec.completions, '1') } };
    return {
      ok: true,
      rawManifest: doc,
      state: {
        kind: 'CronJob', ...base, schedule: str(spec.schedule, '*/5 * * * *'),
        concurrencyPolicy: spec.concurrencyPolicy === 'Allow' || spec.concurrencyPolicy === 'Replace' ? spec.concurrencyPolicy : 'Forbid',
        suspend: Boolean(spec.suspend), restartPolicy: podSpec.restartPolicy === 'Never' ? 'Never' : 'OnFailure', backoffLimit: strVal(jobSpec.backoffLimit, '3'),
      },
    };
  }

  switch (kind) {
    case 'Service':
      return {
        ok: true,
        rawManifest: doc,
        state: {
          kind, name, namespace,
          serviceType: spec.type === 'NodePort' || spec.type === 'LoadBalancer' ? spec.type : 'ClusterIP',
          selector: recToKv(spec.selector),
          ports: asArr(spec.ports).map((p) => { const r = asRec(p) ?? {}; return { name: str(r.name), protocol: r.protocol === 'UDP' ? 'UDP' : 'TCP', port: strVal(r.port), targetPort: strVal(r.targetPort), nodePort: strVal(r.nodePort) }; }),
        },
      };
    case 'Ingress': {
      const rules: IngressRuleSpec[] = [];
      asArr(spec.rules).forEach((item) => {
        const r = asRec(item) ?? {}, host = str(r.host), paths = asArr(asRec(r.http)?.paths);
        if (!paths.length) { rules.push({ host, path: '/', pathType: 'Prefix', serviceName: '', servicePort: '80' }); return; }
        paths.forEach((p) => {
          const pr = asRec(p) ?? {}, svc = asRec(asRec(pr.backend)?.service) ?? {}, sp = asRec(svc.port) ?? {};
          rules.push({
            host, path: str(pr.path, '/'),
            pathType: pr.pathType === 'Exact' || pr.pathType === 'ImplementationSpecific' ? pr.pathType : 'Prefix',
            serviceName: str(svc.name), servicePort: sp.number !== undefined ? String(sp.number) : str(sp.name, '80'),
          });
        });
      });
      const firstTls = asRec(asArr(spec.tls)[0]);
      return {
        ok: true,
        rawManifest: doc,
        state: {
          kind, name, namespace, ingressClassName: str(spec.ingressClassName), annotations: recToKv(meta.annotations), rules,
          tlsEnabled: Boolean(firstTls), tlsSecretName: str(firstTls?.secretName),
          tlsHosts: firstTls ? asArr(firstTls.hosts).map(String).join(', ') : '',
        },
      };
    }
    case 'ConfigMap':
      return { ok: true, rawManifest: doc, state: { kind, name, namespace, labels: recToKv(meta.labels), entries: recToKv(doc.data) } };
    case 'Secret': {
      const sEntries = recToKv(doc.stringData);
      return {
        ok: true,
        rawManifest: doc,
        state: {
          kind: 'Secret', name, namespace,
          secretType: doc.type === 'kubernetes.io/tls' || doc.type === 'kubernetes.io/dockerconfigjson' ? doc.type : 'Opaque',
          labels: recToKv(meta.labels),
          entries: sEntries.length ? sEntries : recToKv(doc.data).map((e) => ({ key: e.key, value: decodeBase64Safe(e.value) })),
        },
      };
    }
    case 'PersistentVolumeClaim': {
      const req = asRec(asRec(spec.resources)?.requests) ?? {};
      return {
        ok: true,
        rawManifest: doc,
        state: {
          kind, name, namespace,
          storageClassName: str(spec.storageClassName),
          accessModes: asArr(spec.accessModes).map(String),
          storage: strVal(req.storage, '10Gi'),
          volumeMode: spec.volumeMode === 'Block' ? 'Block' : 'Filesystem',
          labels: recToKv(meta.labels),
        },
      };
    }
    case 'StorageClass': {
      const annotations = asRec(meta.annotations) ?? {};
      return {
        ok: true,
        rawManifest: doc,
        state: {
          kind, name, namespace: '',
          provisioner: str(doc.provisioner),
          reclaimPolicy: doc.reclaimPolicy === 'Retain' ? 'Retain' : 'Delete',
          volumeBindingMode: doc.volumeBindingMode === 'Immediate' ? 'Immediate' : 'WaitForFirstConsumer',
          allowVolumeExpansion: Boolean(doc.allowVolumeExpansion),
          isDefault: annotations['storageclass.kubernetes.io/is-default-class'] === 'true',
          parameters: recToKv(doc.parameters),
        },
      };
    }
    case 'Gateway': {
      const listeners: GatewayListenerSpec[] = asArr(spec.listeners).map((l) => {
        const r = asRec(l) ?? {};
        const cert = asRec(asArr(asRec(r.tls)?.certificateRefs)[0]);
        return {
          name: str(r.name, 'http'),
          protocol: r.protocol === 'HTTPS' || r.protocol === 'TCP' || r.protocol === 'TLS' ? r.protocol : 'HTTP',
          port: strVal(r.port, '80'),
          hostname: str(r.hostname),
          tlsSecretName: str(cert?.name),
        };
      });
      return {
        ok: true,
        rawManifest: doc,
        state: { kind, name, namespace, gatewayClassName: str(spec.gatewayClassName, 'envoy'), listeners, labels: recToKv(meta.labels) },
      };
    }
    case 'HTTPRoute': {
      const pRef = asRec(asArr(spec.parentRefs)[0]) ?? {};
      const rules: HTTPRouteRuleWizardSpec[] = asArr(spec.rules).map((r) => {
        const rr = asRec(r) ?? {};
        const pathObj = asRec(asRec(asArr(rr.matches)[0])?.path) ?? {};
        const bk = asRec(asArr(rr.backendRefs)[0]) ?? {};
        return {
          pathType: pathObj.type === 'Exact' ? 'Exact' : 'PathPrefix',
          path: str(pathObj.value, '/'),
          backendName: str(bk.name),
          backendPort: strVal(bk.port, '80'),
          weight: strVal(bk.weight),
        };
      });
      return {
        ok: true,
        rawManifest: doc,
        state: {
          kind, name, namespace,
          parentGatewayName: str(pRef.name),
          parentGatewayNamespace: str(pRef.namespace),
          parentSectionName: str(pRef.sectionName),
          hostnames: asArr(spec.hostnames).map(String).join(', '),
          rules,
        },
      };
    }
    case 'HorizontalPodAutoscaler': {
      const ref = asRec(spec.scaleTargetRef) ?? {};
      let cpuUtil = '', memUtil = '';
      asArr(spec.metrics).forEach((m) => {
        const mr = asRec(m) ?? {};
        const res = asRec(mr.resource) ?? {};
        const target = asRec(res.target) ?? {};
        if (res.name === 'cpu' && target.averageUtilization !== undefined) cpuUtil = strVal(target.averageUtilization);
        if (res.name === 'memory' && target.averageUtilization !== undefined) memUtil = strVal(target.averageUtilization);
      });
      return {
        ok: true,
        rawManifest: doc,
        state: {
          kind, name, namespace,
          targetKind: ref.kind === 'StatefulSet' ? 'StatefulSet' : 'Deployment',
          targetName: str(ref.name),
          minReplicas: strVal(spec.minReplicas, '1'),
          maxReplicas: strVal(spec.maxReplicas, '5'),
          cpuUtilization: cpuUtil,
          memoryUtilization: memUtil,
        },
      };
    }
    case 'PodDisruptionBudget': {
      const hasMax = spec.maxUnavailable !== undefined;
      return {
        ok: true,
        rawManifest: doc,
        state: {
          kind, name, namespace,
          mode: hasMax ? 'maxUnavailable' : 'minAvailable',
          value: strVal(hasMax ? spec.maxUnavailable : spec.minAvailable, '1'),
          selector: recToKv(asRec(spec.selector)?.matchLabels),
        },
      };
    }
    case 'NetworkPolicy': {
      const pTypes = asArr(spec.policyTypes).map(String);
      const firstIng = asRec(asArr(spec.ingress)[0]) ?? {};
      const firstFromNs = asRec(asRec(asArr(firstIng.from)[0])?.namespaceSelector);
      const nsMatch = asRec(firstFromNs?.matchLabels) ?? {};
      const firstEg = asRec(asArr(spec.egress)[0]) ?? {};
      const parsePorts = (arr: unknown[]): NetworkPolicyPortSpec[] =>
        arr.map((p) => { const pr = asRec(p) ?? {}; return { protocol: pr.protocol === 'UDP' ? 'UDP' : 'TCP', port: strVal(pr.port) }; });
      return {
        ok: true,
        rawManifest: doc,
        state: {
          kind, name, namespace,
          podSelector: recToKv(asRec(spec.podSelector)?.matchLabels),
          ingressEnabled: pTypes.length ? pTypes.includes('Ingress') : true,
          egressEnabled: pTypes.includes('Egress'),
          allowFromNamespace: str(nsMatch['kubernetes.io/metadata.name']),
          ingressPorts: parsePorts(asArr(firstIng.ports)),
          egressPorts: parsePorts(asArr(firstEg.ports)),
        },
      };
    }
    case 'ServiceAccount':
      return {
        ok: true,
        rawManifest: doc,
        state: {
          kind, name, namespace,
          automountServiceAccountToken: doc.automountServiceAccountToken !== false,
          imagePullSecrets: asArr(doc.imagePullSecrets).map((s) => str(asRec(s)?.name)).filter(Boolean).join(', '),
          labels: recToKv(meta.labels),
          annotations: recToKv(meta.annotations),
        },
      };
    default:
      return { ok: false, error: `Unsupported kind "${kind}"` };
  }
}

const DNS_SUBDOMAIN_RE = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$/;
const CPU_QTY_RE = /^(\d+(\.\d+)?|\.\d+)m?$/;
const MEM_QTY_RE = /^(\d+(\.\d+)?)(Ki|Mi|Gi|Ti|Pi|Ei|K|M|G|T|P|E|k|m)?$/;

export function validateWizardFormState(state: WizardFormState): WizardValidationIssue[] {
  const issues: WizardValidationIssue[] = [];
  const name = state.name.trim();
  if (!name) {
    issues.push({ field: 'name', message: 'Resource name is required' });
  } else if (name.length > 253 || !DNS_SUBDOMAIN_RE.test(name)) {
    issues.push({ field: 'name', message: 'Resource name must be a valid DNS subdomain (lowercase alphanumeric, "-" or ".")' });
  }

  if (!isClusterScopedWizardKind(state.kind)) {
    const ns = state.namespace.trim();
    if (!ns) {
      issues.push({ field: 'namespace', message: 'Namespace is required' });
    } else if (ns.length > 63 || !DNS_SUBDOMAIN_RE.test(ns)) {
      issues.push({ field: 'namespace', message: 'Namespace must be a valid DNS label' });
    }
  }

  if (isWorkloadWizardState(state)) {
    const checkContainer = (c: WizardContainerSpec, label: string) => {
      if (!c.containerName.trim()) issues.push({ field: `${label}.name`, message: `${label}: container name is required` });
      if (!c.image.trim()) issues.push({ field: `${label}.image`, message: `${label}: image is required` });
      if (c.cpuRequest.trim() && !CPU_QTY_RE.test(c.cpuRequest.trim())) issues.push({ field: `${label}.cpuRequest`, message: `${label}: invalid CPU request "${c.cpuRequest}"` });
      if (c.cpuLimit.trim() && !CPU_QTY_RE.test(c.cpuLimit.trim())) issues.push({ field: `${label}.cpuLimit`, message: `${label}: invalid CPU limit "${c.cpuLimit}"` });
      if (c.memoryRequest.trim() && !MEM_QTY_RE.test(c.memoryRequest.trim())) issues.push({ field: `${label}.memoryRequest`, message: `${label}: invalid Memory request "${c.memoryRequest}"` });
      if (c.memoryLimit.trim() && !MEM_QTY_RE.test(c.memoryLimit.trim())) issues.push({ field: `${label}.memoryLimit`, message: `${label}: invalid Memory limit "${c.memoryLimit}"` });
      c.ports.forEach((p, idx) => {
        if (p.containerPort.trim()) {
          const n = Number(p.containerPort.trim());
          if (!Number.isInteger(n) || n < 1 || n > 65535) {
            issues.push({ field: `${label}.ports[${idx}]`, message: `${label}: containerPort must be 1-65535` });
          }
        }
      });
    };

    checkContainer(state, state.containerName || 'container[0]');
    (state.additionalContainers ?? []).forEach((c, idx) => checkContainer(c, c.containerName || `container[${idx + 1}]`));
    (state.initContainers ?? []).forEach((c, idx) => checkContainer(c, c.containerName || `initContainer[${idx}]`));

    if (state.kind === 'Deployment' || state.kind === 'StatefulSet') {
      const r = Number(state.replicas.trim());
      if (!Number.isInteger(r) || r < 0) {
        issues.push({ field: 'replicas', message: 'Replicas must be a non-negative integer' });
      }
    }
    if (state.kind === 'CronJob') {
      const sched = state.schedule.trim();
      const parts = sched.split(/\s+/);
      if (!sched || (!sched.startsWith('@') && parts.length !== 5)) {
        issues.push({ field: 'schedule', message: 'CronJob schedule must be a 5-field cron expression or @macro' });
      }
    }
  } else if (state.kind === 'HorizontalPodAutoscaler') {
    if (!state.targetName.trim()) issues.push({ field: 'targetName', message: 'Scale target name is required' });
    const minR = Number.parseInt(state.minReplicas, 10), maxR = Number.parseInt(state.maxReplicas, 10);
    if (!Number.isFinite(minR) || minR < 1 || !Number.isFinite(maxR) || maxR < minR) {
      issues.push({ field: 'maxReplicas', message: 'maxReplicas must be >= minReplicas (>= 1)' });
    }
  } else if (state.kind === 'PersistentVolumeClaim') {
    if (!state.storage.trim()) issues.push({ field: 'storage', message: 'Storage request size is required' });
  } else if (state.kind === 'StorageClass') {
    if (!state.provisioner.trim()) issues.push({ field: 'provisioner', message: 'StorageClass provisioner is required' });
  }

  return issues;
}
