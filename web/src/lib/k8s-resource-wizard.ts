import { dumpYaml, parseYaml } from './k8s-yaml';

export type WizardResourceKind = 'Deployment' | 'StatefulSet' | 'DaemonSet' | 'Job' | 'CronJob' | 'Service' | 'Ingress' | 'ConfigMap' | 'Secret';
export const WIZARD_RESOURCE_KINDS: WizardResourceKind[] = ['Deployment', 'StatefulSet', 'DaemonSet', 'Job', 'CronJob', 'Service', 'Ingress', 'ConfigMap', 'Secret'];

export interface KVEntry { key: string; value: string; }
export interface ContainerPortSpec { name: string; containerPort: string; protocol: 'TCP' | 'UDP'; }
export type VolumeSourceType = 'configMap' | 'secret' | 'pvc' | 'emptyDir';
export interface VolumeMountSpec { name: string; mountPath: string; sourceType: VolumeSourceType; sourceName: string; readOnly: boolean; }
export interface ProbeSpec { enabled: boolean; type: 'httpGet' | 'tcpSocket'; path: string; port: string; initialDelaySeconds: string; periodSeconds: string; }

export interface WorkloadContainerFields {
  name: string; namespace: string; labels: KVEntry[]; containerName: string; image: string;
  imagePullPolicy: 'IfNotPresent' | 'Always' | 'Never'; command: string; ports: ContainerPortSpec[]; env: KVEntry[];
  cpuRequest: string; memoryRequest: string; cpuLimit: string; memoryLimit: string;
  mounts: VolumeMountSpec[]; livenessProbe: ProbeSpec; readinessProbe: ProbeSpec;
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
export type WizardFormState = WorkloadWizardFormState | ServiceFormState | IngressFormState | ConfigMapFormState | SecretFormState;

const WORKLOAD_KINDS = new Set<string>(['Deployment', 'StatefulSet', 'DaemonSet', 'Job', 'CronJob']);
export function isWorkloadWizardState(state: WizardFormState): state is WorkloadWizardFormState { return WORKLOAD_KINDS.has(state.kind); }

export const createDefaultProbe = (): ProbeSpec => ({ enabled: false, type: 'httpGet', path: '/healthz', port: '80', initialDelaySeconds: '10', periodSeconds: '10' });

const baseWorkload = (name: string, namespace: string, image: string, withHttpPort: boolean, command = ''): WorkloadContainerFields => ({
  name, namespace, labels: [{ key: 'app', value: name }], containerName: 'app', image, imagePullPolicy: 'IfNotPresent', command,
  ports: withHttpPort ? [{ name: 'http', containerPort: '80', protocol: 'TCP' }] : [], env: [],
  cpuRequest: '100m', memoryRequest: '128Mi', cpuLimit: '500m', memoryLimit: '512Mi',
  mounts: [], livenessProbe: createDefaultProbe(), readinessProbe: createDefaultProbe(),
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
  }
}

const asRec = (v: unknown): Record<string, unknown> | undefined => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : undefined);
const asArr = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);
const str = (v: unknown, fb = '') => (typeof v === 'string' ? v : fb);
const strVal = (v: unknown, fb = '') => (v !== undefined && v !== null ? String(v) : fb);
const posInt = (val: string, fb: number) => { const n = Number.parseInt(val.trim(), 10); return Number.isFinite(n) && n >= 0 ? n : fb; };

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

function buildProbe(p: ProbeSpec): Record<string, unknown> | undefined {
  if (!p.enabled) return undefined;
  const port = posInt(p.port, 80);
  const out: Record<string, unknown> = p.type === 'tcpSocket' ? { tcpSocket: { port } } : { httpGet: { path: p.path.trim() || '/', port } };
  if (p.initialDelaySeconds.trim()) out.initialDelaySeconds = posInt(p.initialDelaySeconds, 10);
  if (p.periodSeconds.trim()) out.periodSeconds = posInt(p.periodSeconds, 10);
  return out;
}

function parseProbe(raw: unknown): ProbeSpec {
  const base = createDefaultProbe();
  const rec = asRec(raw);
  if (!rec) return base;
  const http = asRec(rec.httpGet), tcp = asRec(rec.tcpSocket);
  if (!http && !tcp) return base;
  base.enabled = true;
  if (tcp) { base.type = 'tcpSocket'; base.port = strVal(tcp.port, '80'); }
  else if (http) { base.type = 'httpGet'; base.path = str(http.path, '/'); base.port = strVal(http.port, '80'); }
  if (rec.initialDelaySeconds !== undefined) base.initialDelaySeconds = String(rec.initialDelaySeconds);
  if (rec.periodSeconds !== undefined) base.periodSeconds = String(rec.periodSeconds);
  return base;
}

function buildPodSpec(s: WorkloadContainerFields, restartPolicy?: 'Never' | 'OnFailure'): Record<string, unknown> {
  const c: Record<string, unknown> = { name: s.containerName.trim() || 'app', image: s.image.trim() || 'nginx:1.27-alpine' };
  if (s.imagePullPolicy && s.imagePullPolicy !== 'IfNotPresent') c.imagePullPolicy = s.imagePullPolicy;
  const cmd = splitCommandArgs(s.command.trim());
  if (cmd.length) c.command = cmd;
  const ports = s.ports.filter((p) => p.containerPort.trim()).map((p) => ({
    ...(p.name.trim() ? { name: p.name.trim() } : {}),
    containerPort: posInt(p.containerPort, 80),
    ...(p.protocol && p.protocol !== 'TCP' ? { protocol: p.protocol } : {}),
  }));
  if (ports.length) c.ports = ports;
  const env = s.env.filter((e) => e.key.trim()).map((e) => ({ name: e.key.trim(), value: e.value }));
  if (env.length) c.env = env;
  const req: Record<string, string> = {}, lim: Record<string, string> = {};
  if (s.cpuRequest.trim()) req.cpu = s.cpuRequest.trim();
  if (s.memoryRequest.trim()) req.memory = s.memoryRequest.trim();
  if (s.cpuLimit.trim()) lim.cpu = s.cpuLimit.trim();
  if (s.memoryLimit.trim()) lim.memory = s.memoryLimit.trim();
  if (Object.keys(req).length || Object.keys(lim).length) {
    c.resources = { ...(Object.keys(req).length ? { requests: req } : {}), ...(Object.keys(lim).length ? { limits: lim } : {}) };
  }
  const mounts = s.mounts.filter((m) => m.name.trim() && m.mountPath.trim());
  const volumes: Record<string, unknown>[] = [];
  if (mounts.length) {
    c.volumeMounts = mounts.map((m) => ({ name: m.name.trim(), mountPath: m.mountPath.trim(), ...(m.readOnly ? { readOnly: true } : {}) }));
    mounts.forEach((m) => {
      const name = m.name.trim(), src = m.sourceName.trim() || name;
      volumes.push(
        m.sourceType === 'configMap' ? { name, configMap: { name: src } }
          : m.sourceType === 'secret' ? { name, secret: { secretName: src } }
          : m.sourceType === 'pvc' ? { name, persistentVolumeClaim: { claimName: src } }
          : { name, emptyDir: {} },
      );
    });
  }
  const live = buildProbe(s.livenessProbe), ready = buildProbe(s.readinessProbe);
  if (live) c.livenessProbe = live;
  if (ready) c.readinessProbe = ready;
  return { ...(restartPolicy ? { restartPolicy } : {}), containers: [c], ...(volumes.length ? { volumes } : {}) };
}

function parseWorkloadFields(name: string, namespace: string, labelsObj: unknown, podSpec: Record<string, unknown>): WorkloadContainerFields {
  const c = asRec(asArr(podSpec.containers)[0]) ?? {};
  const res = asRec(c.resources) ?? {}, req = asRec(res.requests) ?? {}, lim = asRec(res.limits) ?? {};
  const volMap = new Map<string, { sourceType: VolumeSourceType; sourceName: string }>();
  asArr(podSpec.volumes).forEach((item) => {
    const r = asRec(item);
    if (!r || typeof r.name !== 'string') return;
    const cm = asRec(r.configMap), sec = asRec(r.secret), pvc = asRec(r.persistentVolumeClaim);
    volMap.set(r.name, cm ? { sourceType: 'configMap', sourceName: str(cm.name) } : sec ? { sourceType: 'secret', sourceName: str(sec.secretName) } : pvc ? { sourceType: 'pvc', sourceName: str(pvc.claimName) } : { sourceType: 'emptyDir', sourceName: '' });
  });
  return {
    name, namespace, labels: recToKv(labelsObj),
    containerName: str(c.name, 'app'), image: str(c.image),
    imagePullPolicy: c.imagePullPolicy === 'Always' || c.imagePullPolicy === 'Never' ? c.imagePullPolicy : 'IfNotPresent',
    command: joinCommandArgs(c.command),
    ports: asArr(c.ports).map((p) => { const r = asRec(p) ?? {}; return { name: str(r.name), containerPort: strVal(r.containerPort), protocol: r.protocol === 'UDP' ? 'UDP' : 'TCP' }; }),
    env: asArr(c.env).map((e) => { const r = asRec(e) ?? {}; return { key: str(r.name), value: strVal(r.value) }; }),
    cpuRequest: strVal(req.cpu), memoryRequest: strVal(req.memory), cpuLimit: strVal(lim.cpu), memoryLimit: strVal(lim.memory),
    mounts: asArr(c.volumeMounts).map((m) => { const r = asRec(m) ?? {}; const v = volMap.get(str(r.name)); return { name: str(r.name), mountPath: str(r.mountPath), sourceType: v?.sourceType ?? 'emptyDir', sourceName: v?.sourceName ?? '', readOnly: Boolean(r.readOnly) }; }),
    livenessProbe: parseProbe(c.livenessProbe), readinessProbe: parseProbe(c.readinessProbe),
  };
}

export function formStateToManifest(state: WizardFormState): Record<string, unknown> {
  const name = state.name.trim() || 'unnamed';
  const namespace = state.namespace.trim() || 'default';
  if (isWorkloadWizardState(state)) {
    const labels = kvToRec(state.labels) ?? { app: name };
    const metadata = { name, namespace, labels };
    const tpl = (rp?: 'Never' | 'OnFailure') => ({ metadata: { labels }, spec: buildPodSpec(state, rp) });
    switch (state.kind) {
      case 'Deployment': return { apiVersion: 'apps/v1', kind: 'Deployment', metadata, spec: { replicas: posInt(state.replicas, 1), selector: { matchLabels: labels }, template: tpl() } };
      case 'StatefulSet': return { apiVersion: 'apps/v1', kind: 'StatefulSet', metadata, spec: { serviceName: state.serviceName.trim() || name, replicas: posInt(state.replicas, 1), selector: { matchLabels: labels }, template: tpl() } };
      case 'DaemonSet': return { apiVersion: 'apps/v1', kind: 'DaemonSet', metadata, spec: { selector: { matchLabels: labels }, template: tpl() } };
      case 'Job': return { apiVersion: 'batch/v1', kind: 'Job', metadata, spec: { backoffLimit: posInt(state.backoffLimit, 4), ...(state.completions.trim() ? { completions: posInt(state.completions, 1) } : {}), template: tpl(state.restartPolicy || 'Never') } };
      case 'CronJob': return { apiVersion: 'batch/v1', kind: 'CronJob', metadata, spec: { schedule: state.schedule.trim() || '*/5 * * * *', concurrencyPolicy: state.concurrencyPolicy || 'Forbid', suspend: Boolean(state.suspend), jobTemplate: { spec: { backoffLimit: posInt(state.backoffLimit, 3), template: tpl(state.restartPolicy || 'OnFailure') } } } };
    }
  }
  switch (state.kind) {
    case 'Service': {
      const ports = state.ports.filter((p) => p.port.trim()).map((p) => {
        const port = posInt(p.port, 80), tp = p.targetPort.trim();
        return {
          ...(p.name.trim() ? { name: p.name.trim() } : {}),
          protocol: p.protocol || 'TCP', port,
          targetPort: /^\d+$/.test(tp) ? Number.parseInt(tp, 10) : tp || port,
          ...(state.serviceType === 'NodePort' && p.nodePort.trim() ? { nodePort: posInt(p.nodePort, 30080) } : {}),
        };
      });
      return { apiVersion: 'v1', kind: 'Service', metadata: { name, namespace }, spec: { type: state.serviceType || 'ClusterIP', selector: kvToRec(state.selector) ?? { app: name }, ports: ports.length ? ports : [{ protocol: 'TCP', port: 80, targetPort: 80 }] } };
    }
    case 'Ingress': {
      const annotations = kvToRec(state.annotations);
      const spec: Record<string, unknown> = {};
      if (state.ingressClassName.trim()) spec.ingressClassName = state.ingressClassName.trim();
      if (state.tlsEnabled) {
        const hosts = state.tlsHosts.split(',').map((h) => h.trim()).filter(Boolean);
        const tls: Record<string, unknown> = { ...(hosts.length ? { hosts } : {}), ...(state.tlsSecretName.trim() ? { secretName: state.tlsSecretName.trim() } : {}) };
        if (Object.keys(tls).length) spec.tls = [tls];
      }
      spec.rules = state.rules.filter((r) => r.serviceName.trim()).map((r) => {
        const pr = r.servicePort.trim();
        return {
          ...(r.host.trim() ? { host: r.host.trim() } : {}),
          http: { paths: [{ path: r.path.trim() || '/', pathType: r.pathType || 'Prefix', backend: { service: { name: r.serviceName.trim(), port: /^\d+$/.test(pr) ? { number: Number.parseInt(pr, 10) } : { name: pr || 'http' } } } }] },
        };
      });
      return { apiVersion: 'networking.k8s.io/v1', kind: 'Ingress', metadata: { name, namespace, ...(annotations ? { annotations } : {}) }, spec };
    }
    case 'ConfigMap': {
      const labels = kvToRec(state.labels);
      return { apiVersion: 'v1', kind: 'ConfigMap', metadata: { name, namespace, ...(labels ? { labels } : {}) }, data: kvToRec(state.entries) ?? {} };
    }
    case 'Secret': {
      const labels = kvToRec(state.labels);
      return { apiVersion: 'v1', kind: 'Secret', type: state.secretType || 'Opaque', metadata: { name, namespace, ...(labels ? { labels } : {}) }, stringData: kvToRec(state.entries) ?? {} };
    }
  }
}

export const formStateToYaml = (state: WizardFormState) => dumpYaml(formStateToManifest(state));

function decodeBase64Safe(val: string): string {
  try { return new TextDecoder('utf-8', { fatal: true }).decode(Uint8Array.from(atob(val), (c) => c.charCodeAt(0))); }
  catch { return val; }
}

export function yamlToFormState(yamlText: string, fallbackNamespace = 'default'): { ok: true; state: WizardFormState } | { ok: false; error: string } {
  let doc: Record<string, unknown>;
  try { doc = parseYaml(yamlText); } catch (err) { return { ok: false, error: err instanceof Error ? err.message : 'Invalid YAML syntax' }; }
  const rawKind = str(doc.kind).trim();
  if (!WIZARD_RESOURCE_KINDS.includes(rawKind as WizardResourceKind)) {
    return { ok: false, error: `Unsupported kind "${rawKind || '(empty)'}". Expected one of: ${WIZARD_RESOURCE_KINDS.join(', ')}` };
  }
  const kind = rawKind as WizardResourceKind;
  const meta = asRec(doc.metadata) ?? {}, spec = asRec(doc.spec) ?? {};
  const name = str(meta.name), namespace = str(meta.namespace).trim() ? str(meta.namespace) : fallbackNamespace;

  if (WORKLOAD_KINDS.has(kind)) {
    const isCron = kind === 'CronJob';
    const jobSpec = isCron ? asRec(asRec(spec.jobTemplate)?.spec) ?? {} : spec;
    const tpl = asRec(jobSpec.template) ?? {}, podSpec = asRec(tpl.spec) ?? {};
    const labelsObj = (!isCron && kind !== 'Job' ? asRec(asRec(spec.selector)?.matchLabels) : undefined) ?? asRec(asRec(tpl.metadata)?.labels) ?? asRec(meta.labels);
    const base = parseWorkloadFields(name, namespace, labelsObj, podSpec);
    if (kind === 'Deployment') return { ok: true, state: { kind, ...base, replicas: strVal(spec.replicas, '1') } };
    if (kind === 'StatefulSet') return { ok: true, state: { kind, ...base, replicas: strVal(spec.replicas, '1'), serviceName: str(spec.serviceName, name) } };
    if (kind === 'DaemonSet') return { ok: true, state: { kind, ...base } };
    if (kind === 'Job') return { ok: true, state: { kind, ...base, restartPolicy: podSpec.restartPolicy === 'OnFailure' ? 'OnFailure' : 'Never', backoffLimit: strVal(spec.backoffLimit, '4'), completions: strVal(spec.completions, '1') } };
    return {
      ok: true,
      state: {
        kind: 'CronJob', ...base, schedule: str(spec.schedule, '*/5 * * * *'),
        concurrencyPolicy: spec.concurrencyPolicy === 'Allow' || spec.concurrencyPolicy === 'Replace' ? spec.concurrencyPolicy : 'Forbid',
        suspend: Boolean(spec.suspend), restartPolicy: podSpec.restartPolicy === 'Never' ? 'Never' : 'OnFailure', backoffLimit: strVal(jobSpec.backoffLimit, '3'),
      },
    };
  }
  if (kind === 'Service') {
    return {
      ok: true,
      state: {
        kind, name, namespace,
        serviceType: spec.type === 'NodePort' || spec.type === 'LoadBalancer' ? spec.type : 'ClusterIP',
        selector: recToKv(spec.selector),
        ports: asArr(spec.ports).map((p) => { const r = asRec(p) ?? {}; return { name: str(r.name), protocol: r.protocol === 'UDP' ? 'UDP' : 'TCP', port: strVal(r.port), targetPort: strVal(r.targetPort), nodePort: strVal(r.nodePort) }; }),
      },
    };
  }
  if (kind === 'Ingress') {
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
      state: {
        kind, name, namespace, ingressClassName: str(spec.ingressClassName), annotations: recToKv(meta.annotations), rules,
        tlsEnabled: Boolean(firstTls), tlsSecretName: str(firstTls?.secretName),
        tlsHosts: firstTls ? asArr(firstTls.hosts).map(String).join(', ') : '',
      },
    };
  }
  if (kind === 'ConfigMap') return { ok: true, state: { kind, name, namespace, labels: recToKv(meta.labels), entries: recToKv(doc.data) } };
  const sEntries = recToKv(doc.stringData);
  return {
    ok: true,
    state: {
      kind: 'Secret', name, namespace,
      secretType: doc.type === 'kubernetes.io/tls' || doc.type === 'kubernetes.io/dockerconfigjson' ? doc.type : 'Opaque',
      labels: recToKv(meta.labels),
      entries: sEntries.length ? sEntries : recToKv(doc.data).map((e) => ({ key: e.key, value: decodeBase64Safe(e.value) })),
    },
  };
}
