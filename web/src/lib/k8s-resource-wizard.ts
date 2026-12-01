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
  | 'Secret';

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
];

export interface KVEntry {
  key: string;
  value: string;
}

export interface ContainerPortSpec {
  name: string;
  containerPort: string;
  protocol: 'TCP' | 'UDP';
}

export type VolumeSourceType = 'configMap' | 'secret' | 'pvc' | 'emptyDir';

export interface VolumeMountSpec {
  name: string;
  mountPath: string;
  sourceType: VolumeSourceType;
  sourceName: string;
  readOnly: boolean;
}

export interface ProbeSpec {
  enabled: boolean;
  type: 'httpGet' | 'tcpSocket';
  path: string;
  port: string;
  initialDelaySeconds: string;
  periodSeconds: string;
}

export interface WorkloadContainerFields {
  name: string;
  namespace: string;
  labels: KVEntry[];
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
}

export interface DeploymentFormState extends WorkloadContainerFields {
  kind: 'Deployment';
  replicas: string;
}

export interface StatefulSetFormState extends WorkloadContainerFields {
  kind: 'StatefulSet';
  replicas: string;
  serviceName: string;
}

export interface DaemonSetFormState extends WorkloadContainerFields {
  kind: 'DaemonSet';
}

export interface JobFormState extends WorkloadContainerFields {
  kind: 'Job';
  restartPolicy: 'Never' | 'OnFailure';
  backoffLimit: string;
  completions: string;
}

export interface CronJobFormState extends WorkloadContainerFields {
  kind: 'CronJob';
  schedule: string;
  concurrencyPolicy: 'Allow' | 'Forbid' | 'Replace';
  suspend: boolean;
  restartPolicy: 'Never' | 'OnFailure';
  backoffLimit: string;
}

export type WorkloadWizardFormState =
  | DeploymentFormState
  | StatefulSetFormState
  | DaemonSetFormState
  | JobFormState
  | CronJobFormState;

export interface ServicePortSpec {
  name: string;
  protocol: 'TCP' | 'UDP';
  port: string;
  targetPort: string;
  nodePort: string;
}

export interface ServiceFormState {
  kind: 'Service';
  name: string;
  namespace: string;
  serviceType: 'ClusterIP' | 'NodePort' | 'LoadBalancer';
  selector: KVEntry[];
  ports: ServicePortSpec[];
}

export interface IngressRuleSpec {
  host: string;
  path: string;
  pathType: 'Prefix' | 'Exact' | 'ImplementationSpecific';
  serviceName: string;
  servicePort: string;
}

export interface IngressFormState {
  kind: 'Ingress';
  name: string;
  namespace: string;
  ingressClassName: string;
  annotations: KVEntry[];
  rules: IngressRuleSpec[];
  tlsEnabled: boolean;
  tlsSecretName: string;
  tlsHosts: string;
}

export interface ConfigMapFormState {
  kind: 'ConfigMap';
  name: string;
  namespace: string;
  labels: KVEntry[];
  entries: KVEntry[];
}

export interface SecretFormState {
  kind: 'Secret';
  name: string;
  namespace: string;
  secretType: 'Opaque' | 'kubernetes.io/tls' | 'kubernetes.io/dockerconfigjson';
  labels: KVEntry[];
  entries: KVEntry[];
}

export type WizardFormState =
  | WorkloadWizardFormState
  | ServiceFormState
  | IngressFormState
  | ConfigMapFormState
  | SecretFormState;

export function isWorkloadWizardState(state: WizardFormState): state is WorkloadWizardFormState {
  return (
    state.kind === 'Deployment' ||
    state.kind === 'StatefulSet' ||
    state.kind === 'DaemonSet' ||
    state.kind === 'Job' ||
    state.kind === 'CronJob'
  );
}

export function createDefaultProbe(): ProbeSpec {
  return {
    enabled: false,
    type: 'httpGet',
    path: '/healthz',
    port: '80',
    initialDelaySeconds: '10',
    periodSeconds: '10',
  };
}

function createBaseWorkloadFields(
  name: string,
  namespace: string,
  image: string,
  withHttpPort: boolean,
): WorkloadContainerFields {
  return {
    name,
    namespace,
    labels: [{ key: 'app', value: name }],
    containerName: 'app',
    image,
    imagePullPolicy: 'IfNotPresent',
    command: '',
    ports: withHttpPort ? [{ name: 'http', containerPort: '80', protocol: 'TCP' }] : [],
    env: [],
    cpuRequest: '100m',
    memoryRequest: '128Mi',
    cpuLimit: '500m',
    memoryLimit: '512Mi',
    mounts: [],
    livenessProbe: createDefaultProbe(),
    readinessProbe: createDefaultProbe(),
  };
}

export function createDefaultFormState(
  kind: WizardResourceKind,
  namespace = 'default',
): WizardFormState {
  const ns = namespace.trim() || 'default';
  switch (kind) {
    case 'Deployment':
      return {
        kind: 'Deployment',
        ...createBaseWorkloadFields('demo-app', ns, 'nginx:1.27-alpine', true),
        replicas: '1',
      };
    case 'StatefulSet':
      return {
        kind: 'StatefulSet',
        ...createBaseWorkloadFields('demo-stateful', ns, 'nginx:1.27-alpine', true),
        replicas: '1',
        serviceName: 'demo-stateful',
      };
    case 'DaemonSet':
      return {
        kind: 'DaemonSet',
        ...createBaseWorkloadFields('demo-agent', ns, 'busybox:1.36', false),
        command: 'sh -c "while true; do sleep 3600; done"',
      };
    case 'Job':
      return {
        kind: 'Job',
        ...createBaseWorkloadFields('demo-job', ns, 'busybox:1.36', false),
        command: 'sh -c "echo hello from job"',
        restartPolicy: 'Never',
        backoffLimit: '4',
        completions: '1',
      };
    case 'CronJob':
      return {
        kind: 'CronJob',
        ...createBaseWorkloadFields('demo-cronjob', ns, 'busybox:1.36', false),
        command: 'sh -c "date; echo hello from cronjob"',
        schedule: '*/5 * * * *',
        concurrencyPolicy: 'Forbid',
        suspend: false,
        restartPolicy: 'OnFailure',
        backoffLimit: '3',
      };
    case 'Service':
      return {
        kind: 'Service',
        name: 'demo-app',
        namespace: ns,
        serviceType: 'ClusterIP',
        selector: [{ key: 'app', value: 'demo-app' }],
        ports: [{ name: 'http', protocol: 'TCP', port: '80', targetPort: '80', nodePort: '' }],
      };
    case 'Ingress':
      return {
        kind: 'Ingress',
        name: 'demo-ingress',
        namespace: ns,
        ingressClassName: '',
        annotations: [],
        rules: [
          {
            host: 'demo.local',
            path: '/',
            pathType: 'Prefix',
            serviceName: 'demo-app',
            servicePort: '80',
          },
        ],
        tlsEnabled: false,
        tlsSecretName: '',
        tlsHosts: '',
      };
    case 'ConfigMap':
      return {
        kind: 'ConfigMap',
        name: 'demo-config',
        namespace: ns,
        labels: [],
        entries: [
          { key: 'APP_ENV', value: 'production' },
          { key: 'LOG_LEVEL', value: 'info' },
        ],
      };
    case 'Secret':
      return {
        kind: 'Secret',
        name: 'demo-secret',
        namespace: ns,
        secretType: 'Opaque',
        labels: [],
        entries: [
          { key: 'DB_USER', value: 'app' },
          { key: 'DB_PASSWORD', value: 'change-me' },
        ],
      };
  }
}

function kvListToRecord(entries: KVEntry[]): Record<string, string> | undefined {
  const out: Record<string, string> = {};
  for (const item of entries) {
    const k = item.key.trim();
    if (!k) continue;
    out[k] = item.value;
  }
  return Object.keys(out).length > 0 ? out : undefined;
}

function recordToKvList(obj: unknown): KVEntry[] {
  if (!obj || typeof obj !== 'object' || Array.isArray(obj)) return [];
  return Object.entries(obj as Record<string, unknown>).map(([key, value]) => ({
    key,
    value: value === null || value === undefined ? '' : String(value),
  }));
}

function parsePositiveInt(val: string, fallback: number): number {
  const parsed = Number.parseInt(val.trim(), 10);
  return Number.isFinite(parsed) && parsed >= 0 ? parsed : fallback;
}

function splitCommandArgs(cmd: string): string[] {
  const result: string[] = [];
  let cur = '';
  let quote: '"' | "'" | null = null;
  for (let i = 0; i < cmd.length; i += 1) {
    const ch = cmd[i];
    if (quote) {
      if (quote === '"' && ch === '\\' && i + 1 < cmd.length) {
        cur += cmd[i + 1];
        i += 1;
      } else if (ch === quote) {
        quote = null;
      } else {
        cur += ch;
      }
    } else if (ch === '"' || ch === "'") {
      quote = ch;
    } else if (/\s/.test(ch)) {
      if (cur) {
        result.push(cur);
        cur = '';
      }
    } else {
      cur += ch;
    }
  }
  if (cur) result.push(cur);
  return result;
}

function joinCommandArgs(args: unknown): string {
  if (!Array.isArray(args) || args.length === 0) return '';
  return args
    .map((item) => {
      const s = String(item);
      return /\s/.test(s) ? `"${s.replace(/"/g, '\\"')}"` : s;
    })
    .join(' ');
}

function buildProbeObject(probe: ProbeSpec): Record<string, unknown> | undefined {
  if (!probe.enabled) return undefined;
  const portNum = parsePositiveInt(probe.port, 80);
  const out: Record<string, unknown> =
    probe.type === 'tcpSocket'
      ? { tcpSocket: { port: portNum } }
      : { httpGet: { path: probe.path.trim() || '/', port: portNum } };

  if (probe.initialDelaySeconds.trim()) {
    out.initialDelaySeconds = parsePositiveInt(probe.initialDelaySeconds, 10);
  }
  if (probe.periodSeconds.trim()) {
    out.periodSeconds = parsePositiveInt(probe.periodSeconds, 10);
  }
  return out;
}

function parseProbeObject(raw: unknown): ProbeSpec {
  const base = createDefaultProbe();
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return base;
  const rec = raw as Record<string, unknown>;
  const httpGet = asRecord(rec.httpGet);
  const tcpSocket = asRecord(rec.tcpSocket);
  if (!httpGet && !tcpSocket) return base;

  base.enabled = true;
  if (tcpSocket) {
    base.type = 'tcpSocket';
    base.port = tcpSocket.port !== undefined ? String(tcpSocket.port) : '80';
  } else if (httpGet) {
    base.type = 'httpGet';
    base.path = typeof httpGet.path === 'string' ? httpGet.path : '/';
    base.port = httpGet.port !== undefined ? String(httpGet.port) : '80';
  }
  if (rec.initialDelaySeconds !== undefined) {
    base.initialDelaySeconds = String(rec.initialDelaySeconds);
  }
  if (rec.periodSeconds !== undefined) {
    base.periodSeconds = String(rec.periodSeconds);
  }
  return base;
}

function buildPodSpec(
  state: WorkloadContainerFields,
  restartPolicy?: 'Never' | 'OnFailure',
): Record<string, unknown> {
  const container: Record<string, unknown> = {
    name: state.containerName.trim() || 'app',
    image: state.image.trim() || 'nginx:1.27-alpine',
  };
  if (state.imagePullPolicy && state.imagePullPolicy !== 'IfNotPresent') {
    container.imagePullPolicy = state.imagePullPolicy;
  }

  const cmdArgs = splitCommandArgs(state.command.trim());
  if (cmdArgs.length > 0) {
    container.command = cmdArgs;
  }

  const ports = state.ports
    .filter((p) => p.containerPort.trim() !== '')
    .map((p) => {
      const item: Record<string, unknown> = {
        containerPort: parsePositiveInt(p.containerPort, 80),
      };
      if (p.name.trim()) item.name = p.name.trim();
      if (p.protocol && p.protocol !== 'TCP') item.protocol = p.protocol;
      return item;
    });
  if (ports.length > 0) container.ports = ports;

  const env = state.env
    .filter((e) => e.key.trim() !== '')
    .map((e) => ({ name: e.key.trim(), value: e.value }));
  if (env.length > 0) container.env = env;

  const requests: Record<string, string> = {};
  if (state.cpuRequest.trim()) requests.cpu = state.cpuRequest.trim();
  if (state.memoryRequest.trim()) requests.memory = state.memoryRequest.trim();
  const limits: Record<string, string> = {};
  if (state.cpuLimit.trim()) limits.cpu = state.cpuLimit.trim();
  if (state.memoryLimit.trim()) limits.memory = state.memoryLimit.trim();
  if (Object.keys(requests).length > 0 || Object.keys(limits).length > 0) {
    const resources: Record<string, unknown> = {};
    if (Object.keys(requests).length > 0) resources.requests = requests;
    if (Object.keys(limits).length > 0) resources.limits = limits;
    container.resources = resources;
  }

  const validMounts = state.mounts.filter(
    (m) => m.name.trim() !== '' && m.mountPath.trim() !== '',
  );
  const volumes: Record<string, unknown>[] = [];
  if (validMounts.length > 0) {
    container.volumeMounts = validMounts.map((m) => {
      const item: Record<string, unknown> = {
        name: m.name.trim(),
        mountPath: m.mountPath.trim(),
      };
      if (m.readOnly) item.readOnly = true;
      return item;
    });
    for (const m of validMounts) {
      const volName = m.name.trim();
      const src = m.sourceName.trim() || volName;
      if (m.sourceType === 'configMap') {
        volumes.push({ name: volName, configMap: { name: src } });
      } else if (m.sourceType === 'secret') {
        volumes.push({ name: volName, secret: { secretName: src } });
      } else if (m.sourceType === 'pvc') {
        volumes.push({ name: volName, persistentVolumeClaim: { claimName: src } });
      } else {
        volumes.push({ name: volName, emptyDir: {} });
      }
    }
  }

  const liveness = buildProbeObject(state.livenessProbe);
  if (liveness) container.livenessProbe = liveness;
  const readiness = buildProbeObject(state.readinessProbe);
  if (readiness) container.readinessProbe = readiness;

  const podSpec: Record<string, unknown> = {};
  if (restartPolicy) podSpec.restartPolicy = restartPolicy;
  podSpec.containers = [container];
  if (volumes.length > 0) podSpec.volumes = volumes;
  return podSpec;
}

function parseWorkloadContainerFields(
  name: string,
  namespace: string,
  labelsObj: unknown,
  podSpec: Record<string, unknown>,
): WorkloadContainerFields {
  const containers = asArray(podSpec.containers);
  const firstContainer = asRecord(containers[0]) ?? {};

  const ports: ContainerPortSpec[] = asArray(firstContainer.ports).map((item) => {
    const rec = asRecord(item) ?? {};
    const proto = rec.protocol === 'UDP' ? 'UDP' : 'TCP';
    return {
      name: typeof rec.name === 'string' ? rec.name : '',
      containerPort: rec.containerPort !== undefined ? String(rec.containerPort) : '',
      protocol: proto,
    };
  });

  const env: KVEntry[] = asArray(firstContainer.env).map((item) => {
    const rec = asRecord(item) ?? {};
    return {
      key: typeof rec.name === 'string' ? rec.name : '',
      value: rec.value !== undefined && rec.value !== null ? String(rec.value) : '',
    };
  });

  const resources = asRecord(firstContainer.resources) ?? {};
  const req = asRecord(resources.requests) ?? {};
  const lim = asRecord(resources.limits) ?? {};

  const volumeMap = new Map<string, { sourceType: VolumeSourceType; sourceName: string }>();
  for (const item of asArray(podSpec.volumes)) {
    const rec = asRecord(item);
    if (!rec || typeof rec.name !== 'string') continue;
    const cm = asRecord(rec.configMap);
    const sec = asRecord(rec.secret);
    const pvc = asRecord(rec.persistentVolumeClaim);
    if (cm) {
      volumeMap.set(rec.name, {
        sourceType: 'configMap',
        sourceName: typeof cm.name === 'string' ? cm.name : '',
      });
    } else if (sec) {
      volumeMap.set(rec.name, {
        sourceType: 'secret',
        sourceName: typeof sec.secretName === 'string' ? sec.secretName : '',
      });
    } else if (pvc) {
      volumeMap.set(rec.name, {
        sourceType: 'pvc',
        sourceName: typeof pvc.claimName === 'string' ? pvc.claimName : '',
      });
    } else {
      volumeMap.set(rec.name, { sourceType: 'emptyDir', sourceName: '' });
    }
  }

  const mounts: VolumeMountSpec[] = asArray(firstContainer.volumeMounts).map((item) => {
    const rec = asRecord(item) ?? {};
    const volName = typeof rec.name === 'string' ? rec.name : '';
    const volMeta = volumeMap.get(volName);
    return {
      name: volName,
      mountPath: typeof rec.mountPath === 'string' ? rec.mountPath : '',
      sourceType: volMeta?.sourceType ?? 'emptyDir',
      sourceName: volMeta?.sourceName ?? '',
      readOnly: Boolean(rec.readOnly),
    };
  });

  const pullPolicy =
    firstContainer.imagePullPolicy === 'Always' || firstContainer.imagePullPolicy === 'Never'
      ? firstContainer.imagePullPolicy
      : 'IfNotPresent';

  return {
    name,
    namespace,
    labels: recordToKvList(labelsObj),
    containerName: typeof firstContainer.name === 'string' ? firstContainer.name : 'app',
    image: typeof firstContainer.image === 'string' ? firstContainer.image : '',
    imagePullPolicy: pullPolicy,
    command: joinCommandArgs(firstContainer.command),
    ports,
    env,
    cpuRequest: req.cpu !== undefined ? String(req.cpu) : '',
    memoryRequest: req.memory !== undefined ? String(req.memory) : '',
    cpuLimit: lim.cpu !== undefined ? String(lim.cpu) : '',
    memoryLimit: lim.memory !== undefined ? String(lim.memory) : '',
    mounts,
    livenessProbe: parseProbeObject(firstContainer.livenessProbe),
    readinessProbe: parseProbeObject(firstContainer.readinessProbe),
  };
}

export function formStateToManifest(state: WizardFormState): Record<string, unknown> {
  const name = state.name.trim() || 'unnamed';
  const namespace = state.namespace.trim() || 'default';

  switch (state.kind) {
    case 'Deployment': {
      const labelsRecord = kvListToRecord(state.labels) ?? { app: name };
      return {
        apiVersion: 'apps/v1',
        kind: 'Deployment',
        metadata: { name, namespace, labels: labelsRecord },
        spec: {
          replicas: parsePositiveInt(state.replicas, 1),
          selector: { matchLabels: labelsRecord },
          template: {
            metadata: { labels: labelsRecord },
            spec: buildPodSpec(state),
          },
        },
      };
    }

    case 'StatefulSet': {
      const labelsRecord = kvListToRecord(state.labels) ?? { app: name };
      return {
        apiVersion: 'apps/v1',
        kind: 'StatefulSet',
        metadata: { name, namespace, labels: labelsRecord },
        spec: {
          serviceName: state.serviceName.trim() || name,
          replicas: parsePositiveInt(state.replicas, 1),
          selector: { matchLabels: labelsRecord },
          template: {
            metadata: { labels: labelsRecord },
            spec: buildPodSpec(state),
          },
        },
      };
    }

    case 'DaemonSet': {
      const labelsRecord = kvListToRecord(state.labels) ?? { app: name };
      return {
        apiVersion: 'apps/v1',
        kind: 'DaemonSet',
        metadata: { name, namespace, labels: labelsRecord },
        spec: {
          selector: { matchLabels: labelsRecord },
          template: {
            metadata: { labels: labelsRecord },
            spec: buildPodSpec(state),
          },
        },
      };
    }

    case 'Job': {
      const labelsRecord = kvListToRecord(state.labels) ?? { app: name };
      const spec: Record<string, unknown> = {
        backoffLimit: parsePositiveInt(state.backoffLimit, 4),
        template: {
          metadata: { labels: labelsRecord },
          spec: buildPodSpec(state, state.restartPolicy || 'Never'),
        },
      };
      if (state.completions.trim()) {
        spec.completions = parsePositiveInt(state.completions, 1);
      }
      return {
        apiVersion: 'batch/v1',
        kind: 'Job',
        metadata: { name, namespace, labels: labelsRecord },
        spec,
      };
    }

    case 'CronJob': {
      const labelsRecord = kvListToRecord(state.labels) ?? { app: name };
      return {
        apiVersion: 'batch/v1',
        kind: 'CronJob',
        metadata: { name, namespace, labels: labelsRecord },
        spec: {
          schedule: state.schedule.trim() || '*/5 * * * *',
          concurrencyPolicy: state.concurrencyPolicy || 'Forbid',
          suspend: Boolean(state.suspend),
          jobTemplate: {
            spec: {
              backoffLimit: parsePositiveInt(state.backoffLimit, 3),
              template: {
                metadata: { labels: labelsRecord },
                spec: buildPodSpec(state, state.restartPolicy || 'OnFailure'),
              },
            },
          },
        },
      };
    }

    case 'Service': {
      const selector = kvListToRecord(state.selector) ?? { app: name };
      const ports = state.ports
        .filter((p) => p.port.trim() !== '')
        .map((p) => {
          const item: Record<string, unknown> = {};
          if (p.name.trim()) item.name = p.name.trim();
          item.protocol = p.protocol || 'TCP';
          item.port = parsePositiveInt(p.port, 80);
          const tp = p.targetPort.trim();
          item.targetPort = /^\d+$/.test(tp) ? Number.parseInt(tp, 10) : tp || item.port;
          if (state.serviceType === 'NodePort' && p.nodePort.trim()) {
            item.nodePort = parsePositiveInt(p.nodePort, 30080);
          }
          return item;
        });

      return {
        apiVersion: 'v1',
        kind: 'Service',
        metadata: { name, namespace },
        spec: {
          type: state.serviceType || 'ClusterIP',
          selector,
          ports: ports.length > 0 ? ports : [{ protocol: 'TCP', port: 80, targetPort: 80 }],
        },
      };
    }

    case 'Ingress': {
      const metadata: Record<string, unknown> = { name, namespace };
      const annotations = kvListToRecord(state.annotations);
      if (annotations) metadata.annotations = annotations;

      const spec: Record<string, unknown> = {};
      if (state.ingressClassName.trim()) {
        spec.ingressClassName = state.ingressClassName.trim();
      }

      if (state.tlsEnabled) {
        const hosts = state.tlsHosts
          .split(',')
          .map((h) => h.trim())
          .filter(Boolean);
        const tlsEntry: Record<string, unknown> = {};
        if (hosts.length > 0) tlsEntry.hosts = hosts;
        if (state.tlsSecretName.trim()) tlsEntry.secretName = state.tlsSecretName.trim();
        if (Object.keys(tlsEntry).length > 0) {
          spec.tls = [tlsEntry];
        }
      }

      const rules = state.rules
        .filter((r) => r.serviceName.trim() !== '')
        .map((r) => {
          const portRaw = r.servicePort.trim();
          const portObj = /^\d+$/.test(portRaw)
            ? { number: Number.parseInt(portRaw, 10) }
            : { name: portRaw || 'http' };
          const rule: Record<string, unknown> = {};
          if (r.host.trim()) rule.host = r.host.trim();
          rule.http = {
            paths: [
              {
                path: r.path.trim() || '/',
                pathType: r.pathType || 'Prefix',
                backend: {
                  service: {
                    name: r.serviceName.trim(),
                    port: portObj,
                  },
                },
              },
            ],
          };
          return rule;
        });
      spec.rules = rules;

      return {
        apiVersion: 'networking.k8s.io/v1',
        kind: 'Ingress',
        metadata,
        spec,
      };
    }

    case 'ConfigMap': {
      const metadata: Record<string, unknown> = { name, namespace };
      const labels = kvListToRecord(state.labels);
      if (labels) metadata.labels = labels;
      const data = kvListToRecord(state.entries) ?? {};
      return {
        apiVersion: 'v1',
        kind: 'ConfigMap',
        metadata,
        data,
      };
    }

    case 'Secret': {
      const metadata: Record<string, unknown> = { name, namespace };
      const labels = kvListToRecord(state.labels);
      if (labels) metadata.labels = labels;
      const stringData = kvListToRecord(state.entries) ?? {};
      return {
        apiVersion: 'v1',
        kind: 'Secret',
        type: state.secretType || 'Opaque',
        metadata,
        stringData,
      };
    }
  }
}

export function formStateToYaml(state: WizardFormState): string {
  return dumpYaml(formStateToManifest(state));
}

function asRecord(val: unknown): Record<string, unknown> | undefined {
  if (val && typeof val === 'object' && !Array.isArray(val)) {
    return val as Record<string, unknown>;
  }
  return undefined;
}

function asArray(val: unknown): unknown[] {
  return Array.isArray(val) ? val : [];
}

function decodeBase64Safe(val: string): string {
  try {
    const binary = atob(val);
    const bytes = Uint8Array.from(binary, (c) => c.charCodeAt(0));
    return new TextDecoder('utf-8', { fatal: true }).decode(bytes);
  } catch {
    return val;
  }
}

export function yamlToFormState(
  yamlText: string,
  fallbackNamespace = 'default',
): { ok: true; state: WizardFormState } | { ok: false; error: string } {
  let doc: Record<string, unknown>;
  try {
    doc = parseYaml(yamlText);
  } catch (err) {
    return {
      ok: false,
      error: err instanceof Error ? err.message : 'Invalid YAML syntax',
    };
  }

  const rawKind = typeof doc.kind === 'string' ? doc.kind.trim() : '';
  if (!WIZARD_RESOURCE_KINDS.includes(rawKind as WizardResourceKind)) {
    return {
      ok: false,
      error: `Unsupported kind "${rawKind || '(empty)'}". Expected one of: ${WIZARD_RESOURCE_KINDS.join(', ')}`,
    };
  }

  const kind = rawKind as WizardResourceKind;
  const meta = asRecord(doc.metadata) ?? {};
  const spec = asRecord(doc.spec) ?? {};
  const name = typeof meta.name === 'string' ? meta.name : '';
  const namespace =
    typeof meta.namespace === 'string' && meta.namespace.trim()
      ? meta.namespace
      : fallbackNamespace;

  switch (kind) {
    case 'Deployment': {
      const template = asRecord(spec.template) ?? {};
      const templateMeta = asRecord(template.metadata) ?? {};
      const podSpec = asRecord(template.spec) ?? {};
      const selector = asRecord(spec.selector) ?? {};
      const labelsObj =
        asRecord(selector.matchLabels) ?? asRecord(templateMeta.labels) ?? asRecord(meta.labels);
      return {
        ok: true,
        state: {
          kind: 'Deployment',
          ...parseWorkloadContainerFields(name, namespace, labelsObj, podSpec),
          replicas: spec.replicas !== undefined ? String(spec.replicas) : '1',
        },
      };
    }

    case 'StatefulSet': {
      const template = asRecord(spec.template) ?? {};
      const templateMeta = asRecord(template.metadata) ?? {};
      const podSpec = asRecord(template.spec) ?? {};
      const selector = asRecord(spec.selector) ?? {};
      const labelsObj =
        asRecord(selector.matchLabels) ?? asRecord(templateMeta.labels) ?? asRecord(meta.labels);
      return {
        ok: true,
        state: {
          kind: 'StatefulSet',
          ...parseWorkloadContainerFields(name, namespace, labelsObj, podSpec),
          replicas: spec.replicas !== undefined ? String(spec.replicas) : '1',
          serviceName: typeof spec.serviceName === 'string' ? spec.serviceName : name,
        },
      };
    }

    case 'DaemonSet': {
      const template = asRecord(spec.template) ?? {};
      const templateMeta = asRecord(template.metadata) ?? {};
      const podSpec = asRecord(template.spec) ?? {};
      const selector = asRecord(spec.selector) ?? {};
      const labelsObj =
        asRecord(selector.matchLabels) ?? asRecord(templateMeta.labels) ?? asRecord(meta.labels);
      return {
        ok: true,
        state: {
          kind: 'DaemonSet',
          ...parseWorkloadContainerFields(name, namespace, labelsObj, podSpec),
        },
      };
    }

    case 'Job': {
      const template = asRecord(spec.template) ?? {};
      const templateMeta = asRecord(template.metadata) ?? {};
      const podSpec = asRecord(template.spec) ?? {};
      const labelsObj = asRecord(templateMeta.labels) ?? asRecord(meta.labels);
      const rp = podSpec.restartPolicy === 'OnFailure' ? 'OnFailure' : 'Never';
      return {
        ok: true,
        state: {
          kind: 'Job',
          ...parseWorkloadContainerFields(name, namespace, labelsObj, podSpec),
          restartPolicy: rp,
          backoffLimit: spec.backoffLimit !== undefined ? String(spec.backoffLimit) : '4',
          completions: spec.completions !== undefined ? String(spec.completions) : '1',
        },
      };
    }

    case 'CronJob': {
      const jobTemplate = asRecord(spec.jobTemplate) ?? {};
      const jobSpec = asRecord(jobTemplate.spec) ?? {};
      const template = asRecord(jobSpec.template) ?? {};
      const templateMeta = asRecord(template.metadata) ?? {};
      const podSpec = asRecord(template.spec) ?? {};
      const labelsObj = asRecord(templateMeta.labels) ?? asRecord(meta.labels);
      const rp = podSpec.restartPolicy === 'Never' ? 'Never' : 'OnFailure';
      const cp =
        spec.concurrencyPolicy === 'Allow' || spec.concurrencyPolicy === 'Replace'
          ? spec.concurrencyPolicy
          : 'Forbid';
      return {
        ok: true,
        state: {
          kind: 'CronJob',
          ...parseWorkloadContainerFields(name, namespace, labelsObj, podSpec),
          schedule: typeof spec.schedule === 'string' ? spec.schedule : '*/5 * * * *',
          concurrencyPolicy: cp,
          suspend: Boolean(spec.suspend),
          restartPolicy: rp,
          backoffLimit: jobSpec.backoffLimit !== undefined ? String(jobSpec.backoffLimit) : '3',
        },
      };
    }

    case 'Service': {
      const svcType =
        spec.type === 'NodePort' || spec.type === 'LoadBalancer' ? spec.type : 'ClusterIP';
      const ports: ServicePortSpec[] = asArray(spec.ports).map((item) => {
        const rec = asRecord(item) ?? {};
        return {
          name: typeof rec.name === 'string' ? rec.name : '',
          protocol: rec.protocol === 'UDP' ? 'UDP' : 'TCP',
          port: rec.port !== undefined ? String(rec.port) : '',
          targetPort: rec.targetPort !== undefined ? String(rec.targetPort) : '',
          nodePort: rec.nodePort !== undefined ? String(rec.nodePort) : '',
        };
      });
      return {
        ok: true,
        state: {
          kind: 'Service',
          name,
          namespace,
          serviceType: svcType,
          selector: recordToKvList(spec.selector),
          ports,
        },
      };
    }

    case 'Ingress': {
      const rules: IngressRuleSpec[] = [];
      for (const item of asArray(spec.rules)) {
        const rec = asRecord(item) ?? {};
        const host = typeof rec.host === 'string' ? rec.host : '';
        const httpObj = asRecord(rec.http);
        const paths = asArray(httpObj?.paths);
        if (paths.length === 0) {
          rules.push({
            host,
            path: '/',
            pathType: 'Prefix',
            serviceName: '',
            servicePort: '80',
          });
          continue;
        }
        for (const p of paths) {
          const pRec = asRecord(p) ?? {};
          const backend = asRecord(pRec.backend) ?? {};
          const svc = asRecord(backend.service) ?? {};
          const svcPort = asRecord(svc.port) ?? {};
          const pathType =
            pRec.pathType === 'Exact' || pRec.pathType === 'ImplementationSpecific'
              ? pRec.pathType
              : 'Prefix';
          rules.push({
            host,
            path: typeof pRec.path === 'string' ? pRec.path : '/',
            pathType,
            serviceName: typeof svc.name === 'string' ? svc.name : '',
            servicePort:
              svcPort.number !== undefined
                ? String(svcPort.number)
                : typeof svcPort.name === 'string'
                ? svcPort.name
                : '80',
          });
        }
      }

      const tlsList = asArray(spec.tls);
      const firstTls = asRecord(tlsList[0]);
      const tlsHosts = firstTls
        ? asArray(firstTls.hosts)
            .map((h) => String(h))
            .join(', ')
        : '';

      return {
        ok: true,
        state: {
          kind: 'Ingress',
          name,
          namespace,
          ingressClassName: typeof spec.ingressClassName === 'string' ? spec.ingressClassName : '',
          annotations: recordToKvList(meta.annotations),
          rules,
          tlsEnabled: Boolean(firstTls),
          tlsSecretName: typeof firstTls?.secretName === 'string' ? firstTls.secretName : '',
          tlsHosts,
        },
      };
    }

    case 'ConfigMap': {
      return {
        ok: true,
        state: {
          kind: 'ConfigMap',
          name,
          namespace,
          labels: recordToKvList(meta.labels),
          entries: recordToKvList(doc.data),
        },
      };
    }

    case 'Secret': {
      const secretType =
        doc.type === 'kubernetes.io/tls' || doc.type === 'kubernetes.io/dockerconfigjson'
          ? doc.type
          : 'Opaque';
      const stringEntries = recordToKvList(doc.stringData);
      const encodedEntries = recordToKvList(doc.data).map((e) => ({
        key: e.key,
        value: decodeBase64Safe(e.value),
      }));
      return {
        ok: true,
        state: {
          kind: 'Secret',
          name,
          namespace,
          secretType,
          labels: recordToKvList(meta.labels),
          entries: stringEntries.length > 0 ? stringEntries : encodedEntries,
        },
      };
    }
  }
}
