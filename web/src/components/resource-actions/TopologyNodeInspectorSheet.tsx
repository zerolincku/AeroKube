import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { k8sResourcesApi, type TopologyNode, type WorkloadKind } from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { useCloseOnAiOpen } from '@/hooks/use-close-on-ai-open';
import { formatDateTime } from '@/lib/format';
import { Badge } from '@/components/ui/badge';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { WorkloadDetailSheet } from './WorkloadDetailSheet';
import { PodDetailSheet } from './PodDetailSheet';
import { NodeDetailSheet } from './NodeDetailSheet';
import { YamlEditorWithDiff } from './YamlEditorWithDiff';

const WORKLOAD_KIND_MAP: Record<string, WorkloadKind> = {
  Deployment: 'deployments', StatefulSet: 'statefulsets', DaemonSet: 'daemonsets', Job: 'jobs', CronJob: 'cronjobs',
};

interface GenericDetailData {
  yaml?: string;
  fields: Array<[string, string]>;
  labels?: Record<string, string>;
  canSaveYaml?: boolean;
  saveYaml?: (nextYaml: string) => Promise<string>;
}

async function loadTopologyNodeDetail(
  node: TopologyNode, clusterId: string, namespace: string, canWrite: boolean,
  createdLabel: string, statusLabel: string,
  customObject?: { crdName: string; version?: string; objectName: string },
): Promise<GenericDetailData> {
  const cr = customObject ?? (node.crd_name ? { crdName: node.crd_name, version: node.crd_version, objectName: node.name } : undefined);
  if (cr) {
    const p = { namespace: namespace || undefined, version: cr.version || undefined };
    const d = await k8sResourcesApi.getCustomObject(clusterId, cr.crdName, cr.objectName, p);
    return {
      yaml: d.yaml, labels: d.labels, canSaveYaml: canWrite,
      fields: [['Kind', d.kind], ['API Version', d.api_version], ['Namespace', d.namespace || 'Cluster'], [statusLabel, d.status || '—'], [createdLabel, formatDateTime(d.created_at)]],
      saveYaml: async (y) => (await k8sResourcesApi.applyCustomObjectYAML(clusterId, cr.crdName, cr.objectName, y, p)).yaml,
    };
  }
  switch (node.kind) {
    case 'Service': {
      const d = await k8sResourcesApi.getService(clusterId, namespace, node.name);
      return {
        yaml: d.yaml, labels: d.labels, canSaveYaml: canWrite,
        fields: [
          ['Type', d.type],
          ['ClusterIP', d.cluster_ip || '—'],
          ['Namespace', d.namespace],
          ['Ports', d.ports.map((p) => `${p.port}${p.target_port ? `→${p.target_port}` : ''}/${p.protocol}`).join(', ') || '—'],
          [createdLabel, formatDateTime(d.created_at)],
        ],
        saveYaml: async (y) => (await k8sResourcesApi.applyServiceYAML(clusterId, namespace, node.name, y)).yaml,
      };
    }
    case 'Ingress': {
      const d = await k8sResourcesApi.getIngress(clusterId, namespace, node.name);
      return {
        yaml: d.yaml, labels: d.labels, canSaveYaml: canWrite,
        fields: [['Class', d.ingress_class || '—'], ['Hosts', d.hosts.join(', ') || '—'], ['Namespace', d.namespace], [createdLabel, formatDateTime(d.created_at)]],
        saveYaml: async (y) => (await k8sResourcesApi.applyIngressYAML(clusterId, namespace, node.name, y)).yaml,
      };
    }
    case 'ConfigMap': {
      const d = await k8sResourcesApi.getConfigMap(clusterId, namespace, node.name);
      return {
        yaml: d.yaml, labels: d.labels, canSaveYaml: canWrite,
        fields: [['Namespace', d.namespace], ['Keys', String(d.data_count)], [createdLabel, formatDateTime(d.created_at)]],
        saveYaml: async (y) => (await k8sResourcesApi.applyConfigMapYAML(clusterId, namespace, node.name, y)).yaml,
      };
    }
    case 'Secret': {
      const d = await k8sResourcesApi.getSecretMasked(clusterId, namespace, node.name);
      return {
        yaml: d.yaml, labels: d.labels, canSaveYaml: canWrite,
        fields: [['Type', d.type], ['Namespace', d.namespace], ['Keys', String(d.data_count)], [createdLabel, formatDateTime(d.created_at)]],
        saveYaml: async (y) => (await k8sResourcesApi.applySecretYAML(clusterId, namespace, node.name, y)).yaml,
      };
    }
    case 'PVC':
    case 'PersistentVolumeClaim': {
      const d = await k8sResourcesApi.getPVC(clusterId, namespace, node.name);
      return {
        yaml: d.yaml, labels: d.labels, canSaveYaml: canWrite,
        fields: [['Status', d.status], ['StorageClass', d.storage_class || '—'], ['Capacity', d.capacity || '—'], ['Volume', d.volume_name || '—'], [createdLabel, formatDateTime(d.created_at)]],
        saveYaml: async (y) => (await k8sResourcesApi.applyPVCYAML(clusterId, namespace, node.name, y)).yaml,
      };
    }
    case 'HorizontalPodAutoscaler':
    case 'HPA': {
      const d = await k8sResourcesApi.getHPA(clusterId, namespace, node.name);
      return {
        yaml: d.yaml, labels: d.labels, canSaveYaml: canWrite,
        fields: [['Target', `${d.target_kind}/${d.target_name}`], ['Min / Max', `${d.min_replicas} / ${d.max_replicas}`], ['Current / Desired', `${d.current_replicas} / ${d.desired_replicas}`], ['Metrics', d.metrics_summary.join(', ') || '—'], [createdLabel, formatDateTime(d.created_at)]],
        saveYaml: async (y) => (await k8sResourcesApi.applyHPAYAML(clusterId, namespace, node.name, y)).yaml,
      };
    }
    case 'PodDisruptionBudget':
    case 'PDB': {
      const d = await k8sResourcesApi.getPDB(clusterId, namespace, node.name);
      return {
        yaml: d.yaml, labels: d.labels, canSaveYaml: canWrite,
        fields: [['Healthy / Desired', `${d.current_healthy} / ${d.desired_healthy}`], ['Disruptions Allowed', String(d.disruptions_allowed)], ['MinAvailable', d.min_available || '—'], ['MaxUnavailable', d.max_unavailable || '—'], [createdLabel, formatDateTime(d.created_at)]],
        saveYaml: async (y) => (await k8sResourcesApi.applyPDBYAML(clusterId, namespace, node.name, y)).yaml,
      };
    }
    case 'ReplicaSet': {
      const d = await k8sResourcesApi.getReplicaSet(clusterId, namespace, node.name);
      return {
        yaml: d.yaml, labels: d.labels, canSaveYaml: canWrite,
        fields: [['Replicas', `${d.ready_replicas} / ${d.desired_replicas}`], ['Owner', d.owner_kind ? `${d.owner_kind}/${d.owner_name}` : '—'], ['Revision', d.revision || '—'], [createdLabel, formatDateTime(d.created_at)]],
        saveYaml: async (y) => (await k8sResourcesApi.applyReplicaSetYAML(clusterId, namespace, node.name, y)).yaml,
      };
    }
    case 'GatewayClass': {
      const d = await k8sResourcesApi.getGatewayClass(clusterId, node.name);
      return {
        yaml: d.yaml, labels: d.labels, canSaveYaml: canWrite,
        fields: [['Controller', d.controller_name], ['Accepted', String(d.accepted)], ['Reason', d.status_reason || '—'], [createdLabel, formatDateTime(d.created_at)]],
        saveYaml: async (y) => (await k8sResourcesApi.applyGatewayClassYAML(clusterId, node.name, y)).yaml,
      };
    }
    case 'Gateway': {
      const d = await k8sResourcesApi.getGateway(clusterId, namespace, node.name);
      return {
        yaml: d.yaml, labels: d.labels, canSaveYaml: canWrite,
        fields: [['GatewayClass', d.gateway_class_name], ['Programmed', String(d.programmed)], ['Addresses', d.addresses.join(', ') || '—'], [createdLabel, formatDateTime(d.created_at)]],
        saveYaml: async (y) => (await k8sResourcesApi.applyGatewayYAML(clusterId, namespace, node.name, y)).yaml,
      };
    }
    case 'HTTPRoute': {
      const d = await k8sResourcesApi.getHTTPRoute(clusterId, namespace, node.name);
      return {
        yaml: d.yaml, labels: d.labels, canSaveYaml: canWrite,
        fields: [['Hostnames', d.hostnames.join(', ') || '—'], ['Accepted', String(d.accepted)], ['ResolvedRefs', String(d.resolved_refs)], [createdLabel, formatDateTime(d.created_at)]],
        saveYaml: async (y) => (await k8sResourcesApi.applyHTTPRouteYAML(clusterId, namespace, node.name, y)).yaml,
      };
    }
    default:
      return { fields: [['Kind', node.kind], ['Name', node.name], ['Namespace', node.namespace || 'Cluster'], ['Status', node.subtitle || node.status || '—']] };
  }
}

export function TopologyNodeInspectorSheet({
  node, clusterId, defaultNamespace, customObject, isRoot, onClose,
}: {
  node: TopologyNode | null; clusterId: string; defaultNamespace: string;
  customObject?: { crdName: string; version?: string; objectName: string }; isRoot?: boolean; onClose: () => void;
}) {
  const [nestedPod, setNestedPod] = useState<{ name: string; namespace: string } | null>(null);
  useCloseOnAiOpen(Boolean(node && clusterId), onClose);
  if (!node || !clusterId) return null;

  const ns = node.namespace || defaultNamespace;
  const workloadKind = WORKLOAD_KIND_MAP[node.kind];
  if (workloadKind) {
    return (
      <>
        <WorkloadDetailSheet open clusterId={clusterId} namespace={ns} kind={workloadKind} workloadName={node.name} onOpenChange={(o) => { if (!o) onClose(); }} onOpenPodLogs={(podName) => setNestedPod({ name: podName, namespace: ns })} />
        <PodDetailSheet open={Boolean(nestedPod)} clusterId={clusterId} namespace={nestedPod?.namespace ?? ''} podName={nestedPod?.name ?? ''} initialTab="logs" onOpenChange={(o) => { if (!o) setNestedPod(null); }} />
      </>
    );
  }
  if (node.kind === 'Pod') {
    return <PodDetailSheet open clusterId={clusterId} namespace={ns} podName={node.name} onOpenChange={(o) => { if (!o) onClose(); }} />;
  }
  if (node.kind === 'Node') {
    return <NodeDetailSheet open clusterId={clusterId} nodeName={node.name} onOpenChange={(o) => { if (!o) onClose(); }} />;
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-3xl">
        <GenericTopologyNodeBody node={node} clusterId={clusterId} namespace={ns} customObject={isRoot ? customObject : undefined} />
      </SheetContent>
    </Sheet>
  );
}

function GenericTopologyNodeBody({
  node, clusterId, namespace, customObject,
}: { node: TopologyNode; clusterId: string; namespace: string; customObject?: { crdName: string; version?: string; objectName: string } }) {
  const { t } = useTranslation();
  const canWrite = can(useStore((s) => s.identity), node.kind === 'Secret' ? 'resources.secrets.write' : 'resources.write');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [data, setData] = useState<GenericDetailData | null>(null);

  useEffect(() => {
    let active = true;
    queueMicrotask(async () => {
      if (!active) return;
      setLoading(true); setError('');
      try {
        const res = await loadTopologyNodeDetail(node, clusterId, namespace, canWrite, t('workloads.columns.createdAt'), t('workloads.columns.status'), customObject);
        if (active) setData(res);
      } catch (err) {
        if (active) setError(err instanceof Error ? err.message : t('common.error'));
      } finally { if (active) setLoading(false); }
    });
    return () => { active = false; };
  }, [clusterId, namespace, node, customObject, canWrite, t]);

  return (
    <>
      <SheetHeader>
        <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
          <span>{node.kind} · {node.name}</span>
          {node.namespace && <Badge variant="secondary" className="font-mono text-xs font-normal">{node.namespace}</Badge>}
        </SheetTitle>
        <SheetDescription className="sr-only">{node.kind} {node.name}</SheetDescription>
      </SheetHeader>

      {loading ? <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
        : error ? <div className="mt-4 rounded-lg border border-destructive/30 bg-destructive/10 p-4 text-xs text-destructive">{error}</div>
        : data ? (
          data.yaml ? (
            <Tabs defaultValue="info" className="mt-4 space-y-4">
              <TabsList>
                <TabsTrigger value="info">{t('workloads.detail.tabInfo')}</TabsTrigger>
                <TabsTrigger value="yaml">{t('workloads.detail.tabYaml')}</TabsTrigger>
              </TabsList>
              <TabsContent value="info" className="space-y-4"><DetailFieldsGrid fields={data.fields} labels={data.labels} /></TabsContent>
              <TabsContent value="yaml">
                <YamlEditorWithDiff
                  key={`${node.id}:${data.yaml.length}`} yaml={data.yaml} canEdit={Boolean(data.canSaveYaml && data.saveYaml)} resourceLabel={`${node.kind}/${node.name}`}
                  onSave={async (nextYaml) => {
                    if (!data.saveYaml) return;
                    try {
                      const updatedYaml = await data.saveYaml(nextYaml);
                      setData((p) => p ? { ...p, yaml: updatedYaml } : p);
                      toast.success(t('workloads.detail.yamlApplied', { name: node.name }));
                    } catch (err) { toast.error(err instanceof Error ? err.message : t('common.error')); throw err; }
                  }}
                />
              </TabsContent>
            </Tabs>
          ) : <div className="mt-4"><DetailFieldsGrid fields={data.fields} labels={data.labels} /></div>
        ) : null}
    </>
  );
}

function DetailFieldsGrid({ fields, labels }: { fields: Array<[string, string]>; labels?: Record<string, string> }) {
  return (
    <div className="space-y-4">
      <dl className="grid gap-3 rounded-lg border p-4 text-sm sm:grid-cols-2">
        {fields.map(([label, value]) => (
          <div key={label}><dt className="text-xs text-muted-foreground">{label}</dt><dd className="mt-1 break-all font-mono text-xs font-medium">{value}</dd></div>
        ))}
      </dl>
      {labels && Object.keys(labels).length > 0 && (
        <div className="space-y-2">
          <div className="text-xs font-medium text-muted-foreground">Labels</div>
          <div className="flex flex-wrap gap-1.5">
            {Object.entries(labels).map(([k, v]) => <Badge key={k} variant="secondary" className="font-mono text-[11px] font-normal">{k}={v}</Badge>)}
          </div>
        </div>
      )}
    </div>
  );
}
