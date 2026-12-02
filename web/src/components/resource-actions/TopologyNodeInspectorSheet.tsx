import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type TopologyNode,
  type WorkloadKind,
} from '@/api/modules/k8sResources';
import { clustersApi, type ClusterNode } from '@/api/modules/clusters';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { formatDateTime } from '@/lib/format';
import { Badge } from '@/components/ui/badge';
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { WorkloadDetailSheet } from './WorkloadDetailSheet';
import { PodDetailSheet } from './PodDetailSheet';
import { YamlEditorWithDiff } from './YamlEditorWithDiff';

const WORKLOAD_KIND_MAP: Record<string, WorkloadKind> = {
  Deployment: 'deployments',
  StatefulSet: 'statefulsets',
  DaemonSet: 'daemonsets',
  Job: 'jobs',
  CronJob: 'cronjobs',
};

interface GenericDetailData {
  yaml?: string;
  fields: Array<{ label: string; value: string }>;
  labels?: Record<string, string>;
  canSaveYaml?: boolean;
  saveYaml?: (nextYaml: string) => Promise<string>;
}

export function TopologyNodeInspectorSheet({
  node,
  clusterId,
  defaultNamespace,
  customObject,
  isRoot,
  onClose,
}: {
  node: TopologyNode | null;
  clusterId: string;
  defaultNamespace: string;
  customObject?: { crdName: string; version?: string; objectName: string };
  isRoot?: boolean;
  onClose: () => void;
}) {
  const [nestedPod, setNestedPod] = useState<{ name: string; namespace: string } | null>(null);

  if (!node || !clusterId) return null;

  const ns = node.namespace || defaultNamespace;
  const workloadKind = WORKLOAD_KIND_MAP[node.kind];

  if (workloadKind) {
    return (
      <>
        <WorkloadDetailSheet
          open
          clusterId={clusterId}
          namespace={ns}
          kind={workloadKind}
          workloadName={node.name}
          onOpenChange={(open) => {
            if (!open) onClose();
          }}
          onOpenPodLogs={(podName) => setNestedPod({ name: podName, namespace: ns })}
        />
        <PodDetailSheet
          open={Boolean(nestedPod)}
          clusterId={clusterId}
          namespace={nestedPod?.namespace ?? ''}
          podName={nestedPod?.name ?? ''}
          initialTab="logs"
          onOpenChange={(open) => {
            if (!open) setNestedPod(null);
          }}
        />
      </>
    );
  }

  if (node.kind === 'Pod') {
    return (
      <PodDetailSheet
        open
        clusterId={clusterId}
        namespace={ns}
        podName={node.name}
        onOpenChange={(open) => {
          if (!open) onClose();
        }}
      />
    );
  }

  return (
    <Sheet open onOpenChange={(open) => !open && onClose()}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-3xl">
        <GenericTopologyNodeBody
          node={node}
          clusterId={clusterId}
          namespace={ns}
          customObject={isRoot ? customObject : undefined}
        />
      </SheetContent>
    </Sheet>
  );
}

function GenericTopologyNodeBody({
  node,
  clusterId,
  namespace,
  customObject,
}: {
  node: TopologyNode;
  clusterId: string;
  namespace: string;
  customObject?: { crdName: string; version?: string; objectName: string };
}) {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const canWrite = can(identity, 'workloads.write');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [data, setData] = useState<GenericDetailData | null>(null);

  useEffect(() => {
    let active = true;
    queueMicrotask(async () => {
      if (!active) return;
      setLoading(true);
      setError('');
      try {
        const resolvedCustomObject =
          customObject ??
          (node.crd_name
            ? {
                crdName: node.crd_name,
                version: node.crd_version,
                objectName: node.name,
              }
            : undefined);

        if (resolvedCustomObject) {
          const detail = await k8sResourcesApi.getCustomObject(
            clusterId,
            resolvedCustomObject.crdName,
            resolvedCustomObject.objectName,
            { namespace: namespace || undefined, version: resolvedCustomObject.version || undefined },
          );
          if (!active) return;
          setData({
            yaml: detail.yaml,
            labels: detail.labels,
            fields: [
              { label: 'Kind', value: detail.kind },
              { label: 'API Version', value: detail.api_version },
              { label: 'Namespace', value: detail.namespace || 'Cluster' },
              { label: t('workloads.columns.status'), value: detail.status || '—' },
              { label: t('workloads.columns.createdAt'), value: formatDateTime(detail.created_at) },
            ],
            canSaveYaml: canWrite,
            saveYaml: async (nextYaml) => {
              const updated = await k8sResourcesApi.applyCustomObjectYAML(
                clusterId,
                resolvedCustomObject.crdName,
                resolvedCustomObject.objectName,
                nextYaml,
                {
                  namespace: namespace || undefined,
                  version: resolvedCustomObject.version || undefined,
                },
              );
              return updated.yaml;
            },
          });
          return;
        }

        switch (node.kind) {
          case 'Service': {
            const d = await k8sResourcesApi.getService(clusterId, namespace, node.name);
            if (!active) return;
            setData({
              yaml: d.yaml,
              labels: d.labels,
              fields: [
                { label: 'Type', value: d.type },
                { label: 'ClusterIP', value: d.cluster_ip || '—' },
                { label: 'Namespace', value: d.namespace },
                { label: 'Ports', value: d.ports.join(', ') || '—' },
                { label: t('workloads.columns.createdAt'), value: formatDateTime(d.created_at) },
              ],
              canSaveYaml: canWrite,
              saveYaml: async (nextYaml) => {
                const updated = await k8sResourcesApi.applyServiceYAML(
                  clusterId,
                  namespace,
                  node.name,
                  nextYaml,
                );
                return updated.yaml;
              },
            });
            return;
          }
          case 'Ingress': {
            const d = await k8sResourcesApi.getIngress(clusterId, namespace, node.name);
            if (!active) return;
            setData({
              yaml: d.yaml,
              labels: d.labels,
              fields: [
                { label: 'Class', value: d.ingress_class || '—' },
                { label: 'Hosts', value: d.hosts.join(', ') || '—' },
                { label: 'Namespace', value: d.namespace },
                { label: t('workloads.columns.createdAt'), value: formatDateTime(d.created_at) },
              ],
              canSaveYaml: canWrite,
              saveYaml: async (nextYaml) => {
                const updated = await k8sResourcesApi.applyIngressYAML(
                  clusterId,
                  namespace,
                  node.name,
                  nextYaml,
                );
                return updated.yaml;
              },
            });
            return;
          }
          case 'ConfigMap': {
            const d = await k8sResourcesApi.getConfigMap(clusterId, namespace, node.name);
            if (!active) return;
            setData({
              yaml: d.yaml,
              labels: d.labels,
              fields: [
                { label: 'Namespace', value: d.namespace },
                { label: 'Keys', value: String(d.data_count) },
                { label: t('workloads.columns.createdAt'), value: formatDateTime(d.created_at) },
              ],
              canSaveYaml: canWrite,
              saveYaml: async (nextYaml) => {
                const updated = await k8sResourcesApi.applyConfigMapYAML(
                  clusterId,
                  namespace,
                  node.name,
                  nextYaml,
                );
                return updated.yaml;
              },
            });
            return;
          }
          case 'Secret': {
            const d = await k8sResourcesApi.getSecretMasked(clusterId, namespace, node.name);
            if (!active) return;
            setData({
              yaml: d.yaml,
              labels: d.labels,
              fields: [
                { label: 'Type', value: d.type },
                { label: 'Namespace', value: d.namespace },
                { label: 'Keys', value: String(d.data_count) },
                { label: t('workloads.columns.createdAt'), value: formatDateTime(d.created_at) },
              ],
              canSaveYaml: canWrite,
              saveYaml: async (nextYaml) => {
                const updated = await k8sResourcesApi.applySecretYAML(
                  clusterId,
                  namespace,
                  node.name,
                  nextYaml,
                );
                return updated.yaml;
              },
            });
            return;
          }
          case 'PVC': {
            const d = await k8sResourcesApi.getPVC(clusterId, namespace, node.name);
            if (!active) return;
            setData({
              yaml: d.yaml,
              labels: d.labels,
              fields: [
                { label: 'Status', value: d.status },
                { label: 'StorageClass', value: d.storage_class || '—' },
                { label: 'Capacity', value: d.capacity || '—' },
                { label: 'Volume', value: d.volume_name || '—' },
                { label: t('workloads.columns.createdAt'), value: formatDateTime(d.created_at) },
              ],
              canSaveYaml: canWrite,
              saveYaml: async (nextYaml) => {
                const updated = await k8sResourcesApi.applyPVCYAML(
                  clusterId,
                  namespace,
                  node.name,
                  nextYaml,
                );
                return updated.yaml;
              },
            });
            return;
          }
          case 'Node': {
            const nodes = await clustersApi.listNodes(clusterId);
            if (!active) return;
            const found: ClusterNode | undefined = nodes.find((n) => n.name === node.name);
            if (!found) {
              setData({
                fields: [
                  { label: 'Kind', value: 'Node' },
                  { label: 'Name', value: node.name },
                  { label: 'Info', value: node.subtitle || '—' },
                ],
              });
              return;
            }
            setData({
              labels: found.labels,
              fields: [
                { label: 'Status', value: found.status },
                { label: 'Roles', value: found.roles.join(', ') || 'worker' },
                { label: 'Internal IP', value: found.internal_ip || '—' },
                { label: 'Kubelet', value: found.kubelet_version || '—' },
                { label: 'OS / Runtime', value: `${found.os_image || '—'} · ${found.container_runtime || '—'}` },
                { label: 'Pods', value: `${found.pod_count} / ${found.pod_capacity}` },
              ],
            });
            return;
          }
          default: {
            setData({
              fields: [
                { label: 'Kind', value: node.kind },
                { label: 'Name', value: node.name },
                { label: 'Namespace', value: node.namespace || 'Cluster' },
                { label: 'Status', value: node.subtitle || node.status || '—' },
              ],
            });
          }
        }
      } catch (err) {
        if (active) setError(err instanceof Error ? err.message : t('common.error'));
      } finally {
        if (active) setLoading(false);
      }
    });
    return () => {
      active = false;
    };
  }, [clusterId, namespace, node, customObject, canWrite, t]);

  return (
    <>
      <SheetHeader>
        <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
          <span>
            {node.kind} · {node.name}
          </span>
          {node.namespace && (
            <Badge variant="secondary" className="font-mono text-xs font-normal">
              {node.namespace}
            </Badge>
          )}
        </SheetTitle>
        <SheetDescription className="sr-only">
          {node.kind} {node.name}
        </SheetDescription>
      </SheetHeader>

      {loading ? (
        <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
      ) : error ? (
        <div className="mt-4 rounded-lg border border-destructive/30 bg-destructive/10 p-4 text-xs text-destructive">
          {error}
        </div>
      ) : data ? (
        data.yaml ? (
          <Tabs defaultValue="info" className="mt-4 space-y-4">
            <TabsList>
              <TabsTrigger value="info">{t('workloads.detail.tabInfo')}</TabsTrigger>
              <TabsTrigger value="yaml">{t('workloads.detail.tabYaml')}</TabsTrigger>
            </TabsList>
            <TabsContent value="info" className="space-y-4">
              <DetailFieldsGrid fields={data.fields} labels={data.labels} />
            </TabsContent>
            <TabsContent value="yaml">
              <YamlEditorWithDiff
                key={`${node.id}:${data.yaml.length}`}
                yaml={data.yaml}
                canEdit={Boolean(data.canSaveYaml && data.saveYaml)}
                resourceLabel={`${node.kind}/${node.name}`}
                onSave={async (nextYaml) => {
                  if (!data.saveYaml) return;
                  try {
                    const updatedYaml = await data.saveYaml(nextYaml);
                    setData((prev) => (prev ? { ...prev, yaml: updatedYaml } : prev));
                    toast.success(t('workloads.detail.yamlApplied', { name: node.name }));
                  } catch (err) {
                    toast.error(err instanceof Error ? err.message : t('common.error'));
                    throw err;
                  }
                }}
              />
            </TabsContent>
          </Tabs>
        ) : (
          <div className="mt-4">
            <DetailFieldsGrid fields={data.fields} labels={data.labels} />
          </div>
        )
      ) : null}
    </>
  );
}

function DetailFieldsGrid({
  fields,
  labels,
}: {
  fields: Array<{ label: string; value: string }>;
  labels?: Record<string, string>;
}) {
  return (
    <div className="space-y-4">
      <dl className="grid gap-3 rounded-lg border p-4 text-sm sm:grid-cols-2">
        {fields.map((f) => (
          <div key={f.label}>
            <dt className="text-xs text-muted-foreground">{f.label}</dt>
            <dd className="mt-1 break-all font-mono text-xs font-medium">{f.value}</dd>
          </div>
        ))}
      </dl>
      {labels && Object.keys(labels).length > 0 && (
        <div className="space-y-2">
          <div className="text-xs font-medium text-muted-foreground">Labels</div>
          <div className="flex flex-wrap gap-1.5">
            {Object.entries(labels).map(([k, v]) => (
              <Badge key={k} variant="secondary" className="font-mono text-[11px] font-normal">
                {k}={v}
              </Badge>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
