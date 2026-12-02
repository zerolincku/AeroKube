import { describe, expect, it, vi, beforeEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { dumpYaml, parseYaml } from '@/lib/k8s-yaml';
import {
  createDefaultFormState,
  formStateToYaml,
  yamlToFormState,
  type DeploymentFormState,
  type StatefulSetFormState,
  type DaemonSetFormState,
  type JobFormState,
  type CronJobFormState,
  type IngressFormState,
  type ServiceFormState,
  type ConfigMapFormState,
  type SecretFormState,
} from '@/lib/k8s-resource-wizard';
import { ResourceCreateWizardDialog } from '@/components/resource-actions/ResourceCreateWizardDialog';
import { WorkloadTopologyGraph } from '@/components/resource-actions/WorkloadTopologyGraph';
import { computeLineDiff } from '@/lib/line-diff';
import { k8sResourcesApi } from '@/api/modules/k8sResources';

describe('k8s-yaml serializer and parser', () => {
  it('round-trips nested objects, sequences, booleans, numbers, and multiline strings', () => {
    const input = {
      apiVersion: 'v1',
      kind: 'ConfigMap',
      metadata: {
        name: 'my-config',
        labels: { app: 'demo', enabled: 'true' },
      },
      data: {
        'app.conf': 'server {\n  listen 80;\n}\n',
        PORT: '8080',
      },
    };
    const yaml = dumpYaml(input);
    const parsed = parseYaml(yaml);
    expect(parsed).toEqual(input);
  });

  it('throws on invalid YAML syntax', () => {
    expect(() => parseYaml('just a bare scalar without colon')).toThrow();
  });
});

describe('k8s-resource-wizard bidirectional conversion', () => {
  it('round-trips Deployment with ports, env, resources, mounts, and probes', () => {
    const state: DeploymentFormState = {
      ...(createDefaultFormState('Deployment', 'prod') as DeploymentFormState),
      name: 'web-api',
      replicas: '3',
      image: 'ghcr.io/example/web-api:1.2.0',
      imagePullPolicy: 'Always',
      env: [{ key: 'NODE_ENV', value: 'production' }],
      mounts: [
        {
          name: 'cfg',
          mountPath: '/etc/app',
          sourceType: 'configMap',
          sourceName: 'web-config',
          readOnly: true,
        },
        {
          name: 'cache',
          mountPath: '/tmp/cache',
          sourceType: 'emptyDir',
          sourceName: '',
          readOnly: false,
        },
      ],
      livenessProbe: {
        enabled: true,
        type: 'httpGet',
        path: '/healthz',
        port: '8080',
        initialDelaySeconds: '15',
        periodSeconds: '20',
      },
      readinessProbe: {
        enabled: true,
        type: 'tcpSocket',
        path: '',
        port: '8080',
        initialDelaySeconds: '5',
        periodSeconds: '10',
      },
    };

    const yaml = formStateToYaml(state);
    expect(yaml).toContain('kind: Deployment');
    expect(yaml).toContain('replicas: 3');
    expect(yaml).toContain('mountPath: /etc/app');
    expect(yaml).toContain('livenessProbe:');
    expect(yaml).toContain('readinessProbe:');

    const parsed = yamlToFormState(yaml, 'default');
    expect(parsed.ok).toBe(true);
    if (parsed.ok && parsed.state.kind === 'Deployment') {
      expect(parsed.state.name).toBe('web-api');
      expect(parsed.state.namespace).toBe('prod');
      expect(parsed.state.replicas).toBe('3');
      expect(parsed.state.image).toBe('ghcr.io/example/web-api:1.2.0');
      expect(parsed.state.env).toEqual([{ key: 'NODE_ENV', value: 'production' }]);
      expect(parsed.state.mounts).toHaveLength(2);
      expect(parsed.state.mounts[0]).toMatchObject({
        name: 'cfg',
        sourceType: 'configMap',
        sourceName: 'web-config',
        readOnly: true,
      });
      expect(parsed.state.livenessProbe.enabled).toBe(true);
      expect(parsed.state.livenessProbe.path).toBe('/healthz');
      expect(parsed.state.readinessProbe.type).toBe('tcpSocket');
    }
  });

  it('round-trips StatefulSet, DaemonSet, Job, and CronJob', () => {
    const sts = createDefaultFormState('StatefulSet', 'db-ns') as StatefulSetFormState;
    sts.replicas = '3';
    sts.serviceName = 'redis-headless';
    const stsRes = yamlToFormState(formStateToYaml(sts));
    expect(stsRes.ok && stsRes.state.kind === 'StatefulSet' && stsRes.state.serviceName).toBe(
      'redis-headless',
    );

    const ds = createDefaultFormState('DaemonSet', 'kube-system') as DaemonSetFormState;
    const dsRes = yamlToFormState(formStateToYaml(ds));
    expect(dsRes.ok && dsRes.state.kind === 'DaemonSet' && dsRes.state.namespace).toBe(
      'kube-system',
    );

    const job = createDefaultFormState('Job', 'batch') as JobFormState;
    job.backoffLimit = '2';
    job.completions = '3';
    const jobRes = yamlToFormState(formStateToYaml(job));
    expect(jobRes.ok && jobRes.state.kind === 'Job' && jobRes.state.completions).toBe('3');

    const cj = createDefaultFormState('CronJob', 'batch') as CronJobFormState;
    cj.schedule = '0 2 * * *';
    cj.suspend = true;
    const cjRes = yamlToFormState(formStateToYaml(cj));
    expect(cjRes.ok && cjRes.state.kind === 'CronJob' && cjRes.state.schedule).toBe('0 2 * * *');
    if (cjRes.ok && cjRes.state.kind === 'CronJob') {
      expect(cjRes.state.suspend).toBe(true);
    }
  });

  it('round-trips Service, Ingress, ConfigMap, and Secret', () => {
    const svc = createDefaultFormState('Service', 'app-ns') as ServiceFormState;
    svc.serviceType = 'NodePort';
    svc.ports[0].nodePort = '30080';
    const svcRes = yamlToFormState(formStateToYaml(svc));
    expect(svcRes.ok && svcRes.state.kind === 'Service' && svcRes.state.serviceType).toBe('NodePort');

    const ing = createDefaultFormState('Ingress', 'app-ns') as IngressFormState;
    ing.ingressClassName = 'nginx';
    ing.tlsEnabled = true;
    ing.tlsSecretName = 'tls-cert';
    ing.tlsHosts = 'demo.local, api.demo.local';
    const ingRes = yamlToFormState(formStateToYaml(ing));
    expect(ingRes.ok && ingRes.state.kind === 'Ingress' && ingRes.state.tlsEnabled).toBe(true);
    if (ingRes.ok && ingRes.state.kind === 'Ingress') {
      expect(ingRes.state.tlsSecretName).toBe('tls-cert');
      expect(ingRes.state.tlsHosts).toBe('demo.local, api.demo.local');
    }

    const cm = createDefaultFormState('ConfigMap', 'app-ns') as ConfigMapFormState;
    const cmRes = yamlToFormState(formStateToYaml(cm));
    expect(cmRes.ok && cmRes.state.kind === 'ConfigMap' && cmRes.state.entries.length).toBe(2);

    const sec = createDefaultFormState('Secret', 'app-ns') as SecretFormState;
    const secYaml = formStateToYaml(sec);
    expect(secYaml).toContain('stringData:');
    const secRes = yamlToFormState(secYaml);
    expect(secRes.ok && secRes.state.kind === 'Secret' && secRes.state.entries[0].key).toBe('DB_USER');
  });
});

describe('ResourceCreateWizardDialog component', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it('syncs form edits to YAML, YAML edits back to form, and submits applyClusterYAML', async () => {
    const user = userEvent.setup();
    const applySpy = vi.spyOn(k8sResourcesApi, 'applyClusterYAML').mockResolvedValue({
      dry_run: false,
      items: [
        {
          api_version: 'apps/v1',
          kind: 'Deployment',
          namespace: 'default',
          name: 'orders-api',
          action: 'created',
        },
      ],
    });
    const onCreated = vi.fn();

    render(
      <ResourceCreateWizardDialog
        open
        clusterId="cluster-1"
        defaultNamespace="default"
        namespaces={['default', 'prod']}
        initialKind="Deployment"
        onOpenChange={() => {}}
        onCreated={onCreated}
      />,
    );

    const nameInput = screen.getByLabelText(/Resource Name|资源名称/);
    const yamlEditor = screen.getByLabelText('YAML Editor') as HTMLTextAreaElement;

    // Form -> YAML sync
    await user.clear(nameInput);
    await user.type(nameInput, 'orders-api');
    expect(yamlEditor.value).toContain('name: orders-api');

    // YAML -> Form sync
    const updatedYaml = yamlEditor.value.replace('replicas: 1', 'replicas: 4');
    await user.clear(yamlEditor);
    await user.paste(updatedYaml);
    const replicasInput = screen.getByLabelText(/Replicas|副本数/) as HTMLInputElement;
    expect(replicasInput.value).toBe('4');

    // Submit
    await user.click(screen.getByRole('button', { name: /Create & Apply|创建并应用/ }));
    await waitFor(() => {
      expect(applySpy).toHaveBeenCalledWith(
        'cluster-1',
        expect.objectContaining({
          default_namespace: 'default',
          dry_run: false,
        }),
      );
    });
    expect(onCreated).toHaveBeenCalledTimes(1);
  });
});

describe('YamlEditorWithDiff computeLineDiff', () => {
  it('produces minimal diff on large 1000-line YAML when 1 line is edited and 1 line is inserted', () => {
    const baseLines = Array.from({ length: 1000 }, (_, i) => `  key_${i}: value_${i}`);
    const nextLines = [...baseLines];
    nextLines[32] = '  key_32: value_32_updated';
    nextLines.splice(36, 0, '  extra_line: inserted');

    const diff = computeLineDiff(baseLines.join('\n'), nextLines.join('\n'));
    expect(diff.added).toBe(2);
    expect(diff.removed).toBe(1);
    expect(diff.lines.filter((l) => l.type === 'equal')).toHaveLength(999);
  });
});

describe('WorkloadTopologyGraph component', () => {
  it('renders layered nodes and triggers onInspectPod when clicking a Pod node', async () => {
    const user = userEvent.setup();
    vi.spyOn(k8sResourcesApi, 'getWorkloadTopology').mockResolvedValue({
      root_id: 'Deployment/prod/demo-web',
      nodes: [
        { id: 'Service/prod/demo-svc', kind: 'Service', name: 'demo-svc', namespace: 'prod', status: 'healthy', layer: 1 },
        { id: 'Deployment/prod/demo-web', kind: 'Deployment', name: 'demo-web', namespace: 'prod', status: 'healthy', layer: 2 },
        { id: 'Pod/prod/demo-web-1', kind: 'Pod', name: 'demo-web-1', namespace: 'prod', status: 'healthy', subtitle: 'Running', layer: 4 },
      ],
      edges: [
        { source: 'Service/prod/demo-svc', target: 'Deployment/prod/demo-web', label: 'selects' },
        { source: 'Deployment/prod/demo-web', target: 'Pod/prod/demo-web-1', label: 'manages' },
      ],
    });
    const onInspectPod = vi.fn();

    render(
      <WorkloadTopologyGraph
        clusterId="c1"
        namespace="prod"
        kind="deployments"
        workloadName="demo-web"
        onInspectPod={onInspectPod}
      />,
    );

    const podCard = await screen.findByText('demo-web-1');
    expect(screen.getByText('demo-svc')).toBeInTheDocument();
    await user.click(podCard);
    expect(onInspectPod).toHaveBeenCalledWith('demo-web-1', 'prod');
  });
});
