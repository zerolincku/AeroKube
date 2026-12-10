import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import {
  AlertTriangle, Ban, Check, CheckCircle2, Copy, ExternalLink, Info, ListChecks,
  Lock, LogOut, Pencil, Plus, RefreshCw, Search, ShieldAlert, Sparkles, SquareTerminal, Tags, Trash2,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  clustersApi, type ClusterNode, type ClusterNodeDetail, type NodeCondition,
  type NodeDrainPreview, type NodeDrainResult, type NodeImage, type NodeTaint,
} from '@/api/modules/clusters';
import { tasksApi } from '@/api/modules/tasks';
import {
  k8sResourcesApi, type K8sEventItem, type NodeUsageMetric, type PodItem, type PodMetricsSnapshot,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { ALL_NAMESPACES } from '@/hooks/use-cluster-namespace-context';
import { useFetchData } from '@/hooks/use-fetch-data';
import {
  calcOversubscriptionPercent, calcUsagePercent, formatBytes, formatCPUMilli,
  formatDateTime, progressVariantForPercent,
} from '@/lib/format';
import { cn } from '@/lib/utils';
import { ROUTE_PATHS } from '@/config/paths';
import { buildNodeDiagnoseLaunch } from '@/lib/ai-diagnose';
import { NodeResourceUsageBar } from '@/components/clusters/cluster-ui';
import { QuickActionButton } from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { LabelWithTooltip } from '@/components/ui/info-tooltip';
import { Progress } from '@/components/ui/progress';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { StatusBadge } from '@/components/ui/status-badge';
import { Switch } from '@/components/ui/switch';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { EventsListPanel, PodDetailSheet } from './PodDetailSheet';
import { YamlEditorWithDiff } from './YamlEditorWithDiff';

const PROTECTED_NODE_LABEL_PREFIXES = [
  'kubernetes.io/',
  'beta.kubernetes.io/',
  'topology.kubernetes.io/',
  'node-role.kubernetes.io/',
  'node.kubernetes.io/',
];

const PROTECTED_NODE_TAINT_PREFIXES = [
  'node.kubernetes.io/',
  'node-role.kubernetes.io/',
];

function isProtectedNodeLabel(key: string): boolean {
  return PROTECTED_NODE_LABEL_PREFIXES.some((prefix) => key.startsWith(prefix));
}

function isProtectedNodeTaint(key: string): boolean {
  return PROTECTED_NODE_TAINT_PREFIXES.some((prefix) => key.startsWith(prefix));
}

export interface NodeDrainDialogProps {
  open: boolean;
  clusterId: string;
  node: ClusterNode | null;
  onOpenChange: (open: boolean) => void;
  onCompleted?: () => void;
  onNavigateToTasks?: () => void;
}

export function NodeDrainDialog(props: NodeDrainDialogProps) {
  const { open, clusterId, node, onOpenChange } = props;
  if (!open || !clusterId || !node) return null;
  return (
    <NodeDrainDialogBody
      key={`${clusterId}:${node.name}`}
      {...props}
      node={node}
      onOpenChange={onOpenChange}
    />
  );
}

function NodeDrainDialogBody({
  clusterId,
  node,
  onOpenChange,
  onCompleted,
  onNavigateToTasks,
}: Omit<NodeDrainDialogProps, 'open' | 'node'> & { node: ClusterNode }) {
  const { t } = useTranslation();
  const [ignoreDS, setIgnoreDS] = useState(true);
  const [emptyDir, setEmptyDir] = useState(false);
  const [force, setForce] = useState(false);
  const [grace, setGrace] = useState('30');
  const [timeoutSec, setTimeoutSec] = useState('300');
  const [runAsync, setRunAsync] = useState(false);
  const [draining, setDraining] = useState(false);
  const [drainResult, setDrainResult] = useState<NodeDrainResult | null>(null);
  const [preview, setPreview] = useState<NodeDrainPreview | null>(null);
  const [previewLoading, setPreviewLoading] = useState(true);
  const [previewError, setPreviewError] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    clustersApi.previewNodeDrain(clusterId, node.name)
      .then((res) => { if (active) setPreview(res); })
      .catch((err) => { if (active) setPreviewError(err instanceof Error ? err.message : String(err)); })
      .finally(() => { if (active) setPreviewLoading(false); });
    return () => { active = false; };
  }, [clusterId, node.name]);

  const drainSwitches: Array<[string, boolean, (v: boolean) => void, string]> = [
    ['ignoreDS', ignoreDS, setIgnoreDS, 'nodes.drainDialog.ignoreDaemonSets'],
    ['emptyDir', emptyDir, setEmptyDir, 'nodes.drainDialog.deleteEmptyDir'],
    ['force', force, setForce, 'nodes.drainDialog.force'],
  ];

  const handleSubmit = async () => {
    if (!node || !clusterId) return;
    setDraining(true);
    const gp = Number.parseInt(grace, 10);
    const ts = Number.parseInt(timeoutSec, 10);
    const gracePeriodSeconds = Number.isNaN(gp) ? undefined : gp;
    const timeoutSeconds = Number.isNaN(ts) || ts <= 0 ? undefined : ts;
    try {
      if (runAsync) {
        const task = await tasksApi.submitNodeDrain({
          cluster_id: clusterId,
          node_name: node.name,
          ignore_daemonsets: ignoreDS,
          delete_emptydir_data: emptyDir,
          force,
          grace_period_seconds: gracePeriodSeconds,
          timeout_seconds: timeoutSeconds,
        });
        toast.success(
          t('nodes.drainDialog.asyncSubmitted', {
            defaultValue: 'Async node drain submitted ({{taskId}})',
            taskId: task.task_id,
          }),
          {
            action: {
              label: t('k8sResources.applyYaml.viewTask', { defaultValue: 'View in Task Center' }),
              onClick: () => {
                if (onNavigateToTasks) onNavigateToTasks();
                else window.location.hash = `#${ROUTE_PATHS.TASKS}`;
              },
            },
          },
        );
        onCompleted?.();
        onOpenChange(false);
        return;
      }

      const res = await clustersApi.drainNode(clusterId, node.name, {
        ignore_daemonsets: ignoreDS,
        delete_emptydir_data: emptyDir,
        force,
        grace_period_seconds: gracePeriodSeconds,
        timeout_seconds: timeoutSeconds,
      });
      setDrainResult(res);
      toast.success(t('nodes.toast.drained', { name: node.name, evicted: res.evicted_pods.length }));
      onCompleted?.();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setDraining(false);
    }
  };

  return (
    <Dialog open onOpenChange={(o) => { if (!o && !draining) onOpenChange(false); }}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{t('nodes.drainDialog.title', { name: node?.name ?? '' })}</DialogTitle>
          <DialogDescription>{t('nodes.drainDialog.description')}</DialogDescription>
        </DialogHeader>

        <div className="space-y-4 py-1">
          {previewLoading && (
            <div className="rounded-lg border bg-muted/20 px-3 py-2 text-xs text-muted-foreground">
              {t('nodes.drainDialog.previewLoading', { defaultValue: 'Analyzing pods and PodDisruptionBudgets on node...' })}
            </div>
          )}

          {preview && (
            <div className="space-y-2.5 rounded-lg border bg-muted/20 p-3 text-xs">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-semibold">
                  {t('nodes.drainDialog.previewTitle', { defaultValue: 'Preflight Drain Impact' })}
                </span>
                <div className="flex flex-wrap gap-1.5 font-mono text-[11px]">
                  <Badge variant="secondary">{t('nodes.drainDialog.totalPods', { defaultValue: 'Total: {{count}}', count: preview.total_pods })}</Badge>
                  <Badge variant="default">{t('nodes.drainDialog.evictablePods', { defaultValue: 'Evictable: {{count}}', count: preview.evictable_pods })}</Badge>
                  {preview.daemonset_pods > 0 && <Badge variant="outline">DaemonSet: {preview.daemonset_pods}</Badge>}
                  {preview.emptydir_pods > 0 && <Badge variant="outline">emptyDir: {preview.emptydir_pods}</Badge>}
                  {preview.pdb_blocked_pods > 0 && (
                    <Badge variant="destructive">PDB Blocked: {preview.pdb_blocked_pods}</Badge>
                  )}
                </div>
              </div>

              {preview.warnings?.length > 0 && (
                <div className="space-y-1 rounded border border-amber-500/40 bg-amber-500/10 p-2 text-amber-800 dark:text-amber-200">
                  {preview.warnings.map((w, i) => (
                    <div key={i} className="flex items-start gap-1.5">
                      <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                      <span>{w}</span>
                    </div>
                  ))}
                </div>
              )}

              {preview.matching_pdbs?.length > 0 && (
                <div className="space-y-1">
                  <div className="text-[11px] font-medium text-muted-foreground">
                    {t('nodes.drainDialog.matchingPdbs', { defaultValue: 'Matching PodDisruptionBudgets' })}
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {preview.matching_pdbs.map((pdb) => (
                      <Badge
                        key={`${pdb.namespace}/${pdb.name}`}
                        variant={pdb.blocked ? 'destructive' : 'outline'}
                        className="font-mono text-[10px]"
                      >
                        {pdb.namespace}/{pdb.name} (allowed: {pdb.disruptions_allowed})
                      </Badge>
                    ))}
                  </div>
                </div>
              )}

              {preview.pods?.length > 0 && (
                <div className="max-h-36 divide-y overflow-y-auto rounded border bg-background">
                  {preview.pods.map((p) => (
                    <div key={`${p.namespace}/${p.name}`} className="flex items-center justify-between gap-2 px-2.5 py-1.5 font-mono text-[11px]">
                      <div className="min-w-0 truncate">
                        <span className="font-medium text-foreground">{p.namespace}/{p.name}</span>
                        {p.note && <span className="ml-2 text-muted-foreground">({p.note})</span>}
                      </div>
                      <Badge variant={p.pdb_blocked ? 'destructive' : p.will_evict ? 'default' : 'secondary'} className="shrink-0 text-[10px]">
                        {p.category || (p.will_evict ? 'evict' : 'skip')}
                      </Badge>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {!previewLoading && previewError && (
            <div className="rounded-lg border border-muted px-3 py-2 text-[11px] text-muted-foreground">
              {previewError}
            </div>
          )}

          <div className="space-y-3 rounded-lg border p-3.5">
            {drainSwitches.map(([key, checked, setter, labelKey]) => (
              <Label key={key} className="flex cursor-pointer items-center justify-between gap-3 text-sm font-normal">
                <span>{t(labelKey)}</span>
                <Switch checked={checked} onCheckedChange={setter} />
              </Label>
            ))}
            <div className="grid gap-3 pt-1 sm:grid-cols-2">
              <div className="flex items-center justify-between gap-2">
                <Label htmlFor="drain-grace" className="text-xs font-normal">{t('nodes.drainDialog.gracePeriod')}</Label>
                <Input id="drain-grace" type="number" min={0} max={600} value={grace} onChange={(e) => setGrace(e.target.value)} className="w-24 font-mono text-xs" />
              </div>
              <div className="flex items-center justify-between gap-2">
                <Label htmlFor="drain-timeout" className="text-xs font-normal">
                  {t('nodes.drainDialog.timeoutSeconds', { defaultValue: 'Timeout (seconds)' })}
                </Label>
                <Input id="drain-timeout" type="number" min={10} max={3600} value={timeoutSec} onChange={(e) => setTimeoutSec(e.target.value)} className="w-24 font-mono text-xs" />
              </div>
            </div>
          </div>

          <label className="flex cursor-pointer items-center gap-2 rounded-lg border bg-muted/20 px-3 py-2 text-xs">
            <Checkbox checked={runAsync} onCheckedChange={(c) => setRunAsync(c === true)} />
            <ListChecks className="h-3.5 w-3.5 text-primary" />
            <span>{t('nodes.drainDialog.runAsyncLabel', { defaultValue: 'Run asynchronously in Task Center' })}</span>
          </label>

          {drainResult && (
            <div className="space-y-2 rounded-lg border bg-muted/30 p-3 text-xs">
              <div className="font-medium">
                {t('nodes.drainDialog.summary', {
                  evicted: drainResult.evicted_pods.length,
                  skipped: drainResult.skipped_pods.length,
                  failed: drainResult.failed_pods.length,
                })}
              </div>
              {drainResult.evicted_pods.length > 0 && (
                <div className="space-y-1">
                  <div className="text-[11px] font-medium text-emerald-600 dark:text-emerald-400">
                    {t('nodes.drainDialog.evictedList', { defaultValue: 'Evicted Pods' })}
                  </div>
                  <div className="max-h-24 overflow-y-auto rounded bg-background/80 p-1.5 font-mono text-[11px]">
                    {drainResult.evicted_pods.map((p) => <div key={p}>{p}</div>)}
                  </div>
                </div>
              )}
              {drainResult.skipped_pods.length > 0 && (
                <div className="space-y-1">
                  <div className="text-[11px] font-medium text-amber-600 dark:text-amber-400">
                    {t('nodes.drainDialog.skippedList', { defaultValue: 'Skipped Pods' })}
                  </div>
                  <div className="max-h-24 overflow-y-auto rounded bg-background/80 p-1.5 font-mono text-[11px]">
                    {drainResult.skipped_pods.map((p) => <div key={p}>{p}</div>)}
                  </div>
                </div>
              )}
              {drainResult.failed_pods.length > 0 && (
                <div className="space-y-1 text-destructive">
                  <div className="text-[11px] font-medium">
                    {t('nodes.drainDialog.failedList', { defaultValue: 'Failed Pods' })}
                  </div>
                  {drainResult.failed_pods.map((f) => (
                    <div key={`${f.namespace}/${f.name}`} className="font-mono">{f.namespace}/{f.name}: {f.reason}</div>
                  ))}
                </div>
              )}
            </div>
          )}
        </div>

        <DialogFooter>
          <Button variant="outline" disabled={draining} onClick={() => onOpenChange(false)}>{t('common.actions.cancel')}</Button>
          <Button variant="destructive" disabled={draining} onClick={() => void handleSubmit()}>
            {runAsync
              ? t('nodes.drainDialog.submitAsync', { defaultValue: 'Submit Async Drain' })
              : t('nodes.actions.drain')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export interface NodeMetaDialogProps {
  open: boolean;
  clusterId: string;
  node: ClusterNode | null;
  onOpenChange: (open: boolean) => void;
  onSaved?: () => void;
}

export function NodeMetaDialog(props: NodeMetaDialogProps) {
  const { open, clusterId, node } = props;
  if (!open || !clusterId || !node) return null;
  return <NodeMetaDialogBody key={`${clusterId}:${node.name}`} {...props} node={node} />;
}

function NodeMetaDialogBody({
  clusterId,
  node,
  onOpenChange,
  onSaved,
}: Omit<NodeMetaDialogProps, 'open' | 'node'> & { node: ClusterNode }) {
  const { t } = useTranslation();
  const [labelRows, setLabelRows] = useState<Array<{ key: string; value: string; locked?: boolean }>>(() =>
    Object.entries(node.labels ?? {})
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([key, value]) => ({ key, value, locked: isProtectedNodeLabel(key) })),
  );
  const [taintRows, setTaintRows] = useState<Array<NodeTaint & { locked?: boolean }>>(() =>
    (node.taints ?? []).map((item) => ({ ...item, locked: isProtectedNodeTaint(item.key) })),
  );
  const [annotationRows, setAnnotationRows] = useState<Array<{ key: string; value: string }>>(() =>
    Object.entries(node.annotations ?? {})
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([key, value]) => ({ key, value })),
  );
  const [saving, setSaving] = useState(false);

  const handleSave = async () => {
    if (!node || !clusterId) return;
    setSaving(true);
    try {
      const labels: Record<string, string> = {};
      labelRows.forEach((r) => {
        if (r.key.trim()) labels[r.key.trim()] = r.value.trim();
      });
      const taints = taintRows
        .filter((x) => x.key.trim())
        .map((x) => ({ key: x.key.trim(), value: (x.value ?? '').trim(), effect: x.effect }));
      const annotations: Record<string, string> = {};
      annotationRows.forEach((r) => {
        if (r.key.trim()) annotations[r.key.trim()] = r.value;
      });
      await clustersApi.updateNodeMetadata(clusterId, node.name, { labels, annotations, taints });
      toast.success(t('nodes.toast.metaUpdated', { name: node.name }));
      onOpenChange(false);
      onSaved?.();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog open onOpenChange={(o) => { if (!o && !saving) onOpenChange(false); }}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('nodes.metaDialog.title', { name: node?.name ?? '' })}</DialogTitle>
          <DialogDescription>{t('nodes.metaDialog.description')}</DialogDescription>
        </DialogHeader>
        <Tabs defaultValue="taints" className="space-y-3">
          <TabsList>
            <TabsTrigger value="taints">{t('nodes.columns.taints')} ({taintRows.length})</TabsTrigger>
            <TabsTrigger value="labels">{t('nodes.metaDialog.labelsTab')} ({labelRows.length})</TabsTrigger>
            <TabsTrigger value="annotations">{t('nodes.detail.annotationsTitle')} ({annotationRows.length})</TabsTrigger>
          </TabsList>
          <TabsContent value="taints" className="space-y-2.5">
            <div className="max-h-[300px] space-y-2 overflow-y-auto pr-1">
              {taintRows.map((row, idx) => (
                <div key={idx} className="grid grid-cols-12 items-center gap-2">
                  <div className="col-span-4 flex items-center gap-1">
                    {row.locked && <Lock className="h-3.5 w-3.5 shrink-0 text-amber-500" aria-label={t('nodes.metaDialog.systemReadOnly', { defaultValue: 'System protected' })} />}
                    <Input
                      value={row.key}
                      disabled={Boolean(row.locked)}
                      onChange={(e) => setTaintRows((p) => p.map((x, i) => (i === idx ? { ...x, key: e.target.value } : x)))}
                      placeholder="Key"
                      className="font-mono text-xs"
                    />
                  </div>
                  <Input
                    value={row.value}
                    disabled={Boolean(row.locked)}
                    onChange={(e) => setTaintRows((p) => p.map((x, i) => (i === idx ? { ...x, value: e.target.value } : x)))}
                    placeholder="Value"
                    className="col-span-3 font-mono text-xs"
                  />
                  <div className="col-span-4">
                    <Select
                      value={row.effect}
                      disabled={Boolean(row.locked)}
                      onValueChange={(val) => setTaintRows((p) => p.map((x, i) => (i === idx ? { ...x, effect: val } : x)))}
                    >
                      <SelectTrigger className="h-9 font-mono text-xs"><SelectValue /></SelectTrigger>
                      <SelectContent>
                        {['NoSchedule', 'PreferNoSchedule', 'NoExecute'].map((eff) => <SelectItem key={eff} value={eff}>{eff}</SelectItem>)}
                      </SelectContent>
                    </Select>
                  </div>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    disabled={Boolean(row.locked)}
                    title={row.locked ? t('nodes.metaDialog.systemReadOnly', { defaultValue: 'System protected' }) : undefined}
                    className="col-span-1 h-8 w-8 text-destructive disabled:opacity-40"
                    onClick={() => setTaintRows((p) => p.filter((_, i) => i !== idx))}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </Button>
                </div>
              ))}
            </div>
            <Button type="button" variant="outline" size="sm" onClick={() => setTaintRows((p) => [...p, { key: '', value: '', effect: 'NoSchedule' }])}>
              <Plus className="mr-1.5 h-3.5 w-3.5" />{t('nodes.metaDialog.addTaint')}
            </Button>
          </TabsContent>
          <TabsContent value="labels" className="space-y-2.5">
            <div className="max-h-[300px] space-y-2 overflow-y-auto pr-1">
              {labelRows.map((row, idx) => (
                <div key={idx} className="grid grid-cols-12 items-center gap-2">
                  <div className="col-span-5 flex items-center gap-1">
                    {row.locked && <Lock className="h-3.5 w-3.5 shrink-0 text-amber-500" aria-label={t('nodes.metaDialog.systemReadOnly', { defaultValue: 'System protected' })} />}
                    <Input
                      value={row.key}
                      disabled={Boolean(row.locked)}
                      onChange={(e) => setLabelRows((p) => p.map((x, i) => (i === idx ? { ...x, key: e.target.value } : x)))}
                      placeholder="Key"
                      className="font-mono text-xs"
                    />
                  </div>
                  <Input
                    value={row.value}
                    disabled={Boolean(row.locked)}
                    onChange={(e) => setLabelRows((p) => p.map((x, i) => (i === idx ? { ...x, value: e.target.value } : x)))}
                    placeholder="Value"
                    className="col-span-6 font-mono text-xs"
                  />
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    disabled={Boolean(row.locked)}
                    title={row.locked ? t('nodes.metaDialog.systemReadOnly', { defaultValue: 'System protected' }) : undefined}
                    className="col-span-1 h-8 w-8 text-destructive disabled:opacity-40"
                    onClick={() => setLabelRows((p) => p.filter((_, i) => i !== idx))}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </Button>
                </div>
              ))}
            </div>
            <Button type="button" variant="outline" size="sm" onClick={() => setLabelRows((p) => [...p, { key: '', value: '' }])}>
              <Plus className="mr-1.5 h-3.5 w-3.5" />{t('nodes.metaDialog.addLabel')}
            </Button>
          </TabsContent>
          <TabsContent value="annotations" className="space-y-2.5">
            <div className="max-h-[300px] space-y-2 overflow-y-auto pr-1">
              {annotationRows.map((row, idx) => (
                <div key={idx} className="grid grid-cols-12 items-center gap-2">
                  <Input
                    value={row.key}
                    onChange={(e) => setAnnotationRows((p) => p.map((x, i) => (i === idx ? { ...x, key: e.target.value } : x)))}
                    placeholder="Key"
                    className="col-span-5 font-mono text-xs"
                  />
                  <Input
                    value={row.value}
                    onChange={(e) => setAnnotationRows((p) => p.map((x, i) => (i === idx ? { ...x, value: e.target.value } : x)))}
                    placeholder="Value"
                    className="col-span-6 font-mono text-xs"
                  />
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    className="col-span-1 h-8 w-8 text-destructive"
                    onClick={() => setAnnotationRows((p) => p.filter((_, i) => i !== idx))}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </Button>
                </div>
              ))}
            </div>
            <Button type="button" variant="outline" size="sm" onClick={() => setAnnotationRows((p) => [...p, { key: '', value: '' }])}>
              <Plus className="mr-1.5 h-3.5 w-3.5" />{t('nodes.metaDialog.addAnnotation', { defaultValue: 'Add Annotation' })}
            </Button>
          </TabsContent>
        </Tabs>
        <DialogFooter>
          <Button variant="outline" disabled={saving} onClick={() => onOpenChange(false)}>{t('common.actions.cancel')}</Button>
          <Button disabled={saving} onClick={() => void handleSave()}>{t('common.actions.saveChanges')}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export interface NodeDetailSheetProps {
  open: boolean;
  clusterId: string;
  nodeName: string | null;
  liveMetric?: NodeUsageMetric;
  refreshTick?: number;
  onOpenChange: (open: boolean) => void;
  onOpenPodsPage?: (nodeName: string) => void;
  onToggleCordon?: (node: ClusterNode) => Promise<void> | void;
  onEditMeta?: (node: ClusterNode) => void;
  onOpenSsh?: (node: ClusterNode) => void;
  onDrain?: (node: ClusterNode) => void;
  onUpdated?: () => void;
}

function NodeStatusBadges({ detail }: { detail: ClusterNodeDetail }) {
  const { t } = useTranslation();
  const isReady = detail.status === 'Ready';
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {detail.unschedulable && (
        <StatusBadge status="warning" dot label={t('nodes.detail.statusUnschedulable')} />
      )}
      <StatusBadge
        status={isReady ? 'running' : 'notready'}
        dot
        label={isReady ? t('nodes.detail.statusRunning') : t('nodes.detail.statusNotReady')}
      />
      {detail.memory_pressure && <Badge variant="destructive" className="text-[10px]">MemoryPressure</Badge>}
      {detail.disk_pressure && <Badge variant="destructive" className="text-[10px]">DiskPressure</Badge>}
      {detail.pid_pressure && <Badge variant="destructive" className="text-[10px]">PIDPressure</Badge>}
      {detail.network_unavailable && <Badge variant="destructive" className="text-[10px]">NetworkUnavailable</Badge>}
    </div>
  );
}

function LabelsSection({ title, map }: { title: string; map: Record<string, string> }) {
  const entries = Object.entries(map).sort(([a], [b]) => a.localeCompare(b));
  return (
    <div className="space-y-2">
      <h3 className="text-xs font-semibold text-muted-foreground">{title}</h3>
      <div className="flex flex-wrap gap-1.5">
        {entries.length === 0 ? (
          <span className="text-xs text-muted-foreground">—</span>
        ) : (
          entries.map(([k, v]) => (
            <span
              key={k}
              className="inline-flex max-w-full items-center gap-1 break-all rounded-md bg-secondary px-2 py-0.5 font-mono text-[11px] leading-snug text-secondary-foreground"
            >
              {isProtectedNodeLabel(k) && <Lock className="h-2.5 w-2.5 shrink-0 text-amber-500" />}
              <span>{k}={v}</span>
            </span>
          ))
        )}
      </div>
    </div>
  );
}

function tryFormatJson(raw: string): string {
  const trimmed = raw.trim();
  if ((!trimmed.startsWith('{') && !trimmed.startsWith('[')) || trimmed.length < 2) {
    return raw;
  }
  try {
    return JSON.stringify(JSON.parse(trimmed), null, 2);
  } catch {
    return raw;
  }
}

function AnnotationsSection({
  title,
  map,
  canEdit,
  onSaveAnnotations,
}: {
  title: string;
  map: Record<string, string>;
  canEdit?: boolean;
  onSaveAnnotations?: (next: Record<string, string>) => Promise<void>;
}) {
  const { t } = useTranslation();
  const [expandedKeys, setExpandedKeys] = useState<Record<string, boolean>>({});
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const [editing, setEditing] = useState(false);
  const [rows, setRows] = useState<Array<{ key: string; value: string }>>([]);
  const [saving, setSaving] = useState(false);
  const entries = Object.entries(map).sort(([a], [b]) => a.localeCompare(b));

  const toggleExpand = (key: string) => {
    setExpandedKeys((prev) => ({ ...prev, [key]: !prev[key] }));
  };

  const handleCopy = async (key: string, value: string) => {
    await navigator.clipboard.writeText(value);
    setCopiedKey(key);
    toast.success(t('nodes.detail.valueCopied'));
    window.setTimeout(() => setCopiedKey((cur) => (cur === key ? null : cur)), 1500);
  };

  const startEdit = () => {
    setRows(entries.map(([key, value]) => ({ key, value })));
    setEditing(true);
  };

  const handleSave = async () => {
    if (!onSaveAnnotations) return;
    setSaving(true);
    try {
      const next: Record<string, string> = {};
      rows.forEach((r) => {
        if (r.key.trim()) next[r.key.trim()] = r.value;
      });
      await onSaveAnnotations(next);
      setEditing(false);
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-xs font-semibold text-muted-foreground">{title}</h3>
        {canEdit && onSaveAnnotations && !editing && (
          <Button type="button" variant="outline" size="sm" className="h-6 px-2 text-[11px]" onClick={startEdit}>
            <Pencil className="mr-1 h-3 w-3" />
            {t('nodes.detail.editAnnotations', { defaultValue: 'Edit Annotations' })}
          </Button>
        )}
      </div>
      {editing ? (
        <div className="space-y-2 rounded-lg border p-3">
          <div className="max-h-56 space-y-2 overflow-y-auto pr-1">
            {rows.map((row, idx) => (
              <div key={idx} className="grid grid-cols-12 items-center gap-2">
                <Input
                  value={row.key}
                  onChange={(e) => setRows((p) => p.map((x, i) => (i === idx ? { ...x, key: e.target.value } : x)))}
                  placeholder="Key"
                  className="col-span-5 font-mono text-xs"
                />
                <Input
                  value={row.value}
                  onChange={(e) => setRows((p) => p.map((x, i) => (i === idx ? { ...x, value: e.target.value } : x)))}
                  placeholder="Value"
                  className="col-span-6 font-mono text-xs"
                />
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="col-span-1 h-8 w-8 text-destructive"
                  onClick={() => setRows((p) => p.filter((_, i) => i !== idx))}
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </Button>
              </div>
            ))}
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
            <Button type="button" variant="outline" size="sm" className="h-7 text-xs" onClick={() => setRows((p) => [...p, { key: '', value: '' }])}>
              <Plus className="mr-1 h-3.5 w-3.5" />{t('nodes.metaDialog.addAnnotation', { defaultValue: 'Add Annotation' })}
            </Button>
            <div className="flex items-center gap-2">
              <Button type="button" variant="outline" size="sm" className="h-7 text-xs" disabled={saving} onClick={() => setEditing(false)}>
                {t('common.actions.cancel')}
              </Button>
              <Button type="button" size="sm" className="h-7 text-xs" disabled={saving} onClick={() => void handleSave()}>
                {t('common.actions.saveChanges')}
              </Button>
            </div>
          </div>
        </div>
      ) : entries.length === 0 ? (
        <span className="text-xs text-muted-foreground">—</span>
      ) : (
        <div className="divide-y rounded-lg border">
          {entries.map(([k, v]) => {
            const isLong = v.length > 140 || v.includes('\n');
            const expanded = Boolean(expandedKeys[k]);
            const displayValue = expanded ? tryFormatJson(v) : v;
            return (
              <div key={k} className="space-y-1.5 px-3 py-2 text-xs">
                <div className="flex items-start justify-between gap-2">
                  <span className="break-all font-mono text-[11px] font-medium text-foreground">{k}</span>
                  <div className="flex shrink-0 items-center gap-1.5">
                    {isLong && (
                      <button
                        type="button"
                        className="text-[11px] font-medium text-primary hover:underline"
                        onClick={() => toggleExpand(k)}
                      >
                        {expanded ? t('nodes.detail.collapse') : t('nodes.detail.expand')}
                      </button>
                    )}
                    <button
                      type="button"
                      title={t('nodes.detail.copyValue')}
                      aria-label={t('nodes.detail.copyValue')}
                      className="rounded p-0.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                      onClick={() => void handleCopy(k, v)}
                    >
                      {copiedKey === k ? <Check className="h-3.5 w-3.5 text-emerald-500" /> : <Copy className="h-3.5 w-3.5" />}
                    </button>
                  </div>
                </div>
                <div
                  className={cn(
                    'break-all whitespace-pre-wrap rounded bg-muted/40 px-2 py-1 font-mono text-[11px] leading-relaxed text-muted-foreground',
                    isLong && !expanded && 'line-clamp-2',
                  )}
                >
                  {displayValue || '—'}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

function isConditionHealthy(cond: NodeCondition): boolean {
  if (cond.type === 'Ready') return cond.status === 'True';
  return cond.status === 'False';
}

function formatRoleLabel(role: string, t: (key: string) => string): string {
  const lower = role.toLowerCase();
  if (lower === 'control-plane' || lower === 'master') {
    return `${t('nodes.detail.roleControlPlane')} (${role})`;
  }
  if (lower === 'worker') {
    return `${t('nodes.detail.roleWorker')} (${role})`;
  }
  return role;
}

const PODS_PAGE_SIZE = 10;

function NodeDetailBody({
  clusterId,
  nodeName,
  liveMetric,
  refreshTick = 0,
  onOpenPodsPage,
  onToggleCordon,
  onEditMeta,
  onOpenSsh,
  onDrain,
  onUpdated,
}: Omit<NodeDetailSheetProps, 'open' | 'onOpenChange'> & { nodeName: string }) {
  const { t, i18n } = useTranslation();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canReadClusters = can(identity, 'clusters.read');
  const canWrite = can(identity, 'clusters.write');
  const canSSH = can(identity, 'nodes.ssh');
  const canReadWorkloads = can(identity, 'workloads.read');
  const canUseAI = can(identity, 'ai.use');

  const [togglingCordon, setTogglingCordon] = useState(false);
  const [inspectPod, setInspectPod] = useState<{ name: string; namespace: string } | null>(null);
  const [imageSearch, setImageSearch] = useState('');
  const [podSearch, setPodSearch] = useState('');
  const [podStatusFilter, setPodStatusFilter] = useState('all');
  const [podPage, setPodPage] = useState(1);
  const [localDrainOpen, setLocalDrainOpen] = useState(false);
  const [localMetaOpen, setLocalMetaOpen] = useState(false);

  const fetcher = useCallback(async () => {
    const emptyPodMetrics: PodMetricsSnapshot = { available: false, items: {} };
    const [detail, podsRes, eventsRes, metricsRes, podMetricsRes] = await Promise.all([
      clustersApi.getNode(clusterId, nodeName),
      canReadWorkloads
        ? k8sResourcesApi.listPods(clusterId, ALL_NAMESPACES, { node: nodeName, page: 1, page_size: 500 }).catch(() => ({ items: [] as PodItem[] }))
        : Promise.resolve({ items: [] as PodItem[] }),
      canReadClusters
        ? clustersApi.listNodeEvents(clusterId, nodeName, { page: 1, page_size: 100 }).catch(() => ({ items: [] as K8sEventItem[] }))
        : Promise.resolve({ items: [] as K8sEventItem[] }),
      liveMetric !== undefined
        ? Promise.resolve(null)
        : k8sResourcesApi.getNodeMetrics(clusterId).catch(() => null),
      canReadWorkloads
        ? k8sResourcesApi.getPodMetrics(clusterId, ALL_NAMESPACES).catch(() => emptyPodMetrics)
        : Promise.resolve(emptyPodMetrics),
    ]);
    const resolvedMetric = liveMetric ?? (metricsRes?.available ? metricsRes.items[nodeName] : undefined);
    return {
      detail,
      pods: podsRes.items,
      events: eventsRes.items,
      metric: resolvedMetric,
      podMetrics: podMetricsRes,
    };
  }, [clusterId, nodeName, canReadClusters, canReadWorkloads, liveMetric]);

  const { data, loading, error, refetch } = useFetchData(fetcher, {
    requestKey: `node-detail:${clusterId}:${nodeName}:${refreshTick}`,
  });

  const detail = data?.detail ?? null;
  const pods = useMemo(() => data?.pods ?? [], [data?.pods]);
  const events = data?.events ?? [];
  const podMetrics = data?.podMetrics;
  const images: NodeImage[] = useMemo(() => detail?.images ?? [], [detail?.images]);

  const filteredImages = useMemo(() => {
    const q = imageSearch.trim().toLowerCase();
    if (!q) return images;
    return images.filter((img) => img.names.some((n) => n.toLowerCase().includes(q)));
  }, [images, imageSearch]);

  const filteredImagesSize = useMemo(
    () => filteredImages.reduce((sum, img) => sum + Math.max(0, img.size_bytes), 0),
    [filteredImages],
  );

  const podStatuses = useMemo(() => {
    const set = new Set<string>();
    pods.forEach((p) => { if (p.status) set.add(p.status); });
    return Array.from(set).sort();
  }, [pods]);

  const filteredPods = useMemo(() => {
    const q = podSearch.trim().toLowerCase();
    return pods.filter((p) => {
      if (podStatusFilter !== 'all' && p.status !== podStatusFilter) return false;
      if (!q) return true;
      return (
        p.name.toLowerCase().includes(q)
        || p.namespace.toLowerCase().includes(q)
        || (p.pod_ip || '').toLowerCase().includes(q)
      );
    });
  }, [pods, podSearch, podStatusFilter]);

  const totalPodPages = Math.max(1, Math.ceil(filteredPods.length / PODS_PAGE_SIZE));
  const effectivePodPage = Math.min(podPage, totalPodPages);
  const pagedPods = useMemo(
    () => filteredPods.slice((effectivePodPage - 1) * PODS_PAGE_SIZE, effectivePodPage * PODS_PAGE_SIZE),
    [filteredPods, effectivePodPage],
  );

  const metric = liveMetric ?? data?.metric;

  const hasActions = Boolean(
    detail && (
      canUseAI
      || (canSSH && onOpenSsh)
      || (canWrite && (onToggleCordon || true))
    ),
  );

  const extendedResources = useMemo(() => {
    if (!detail) return [];
    const keys = new Set<string>([
      ...Object.keys(detail.extended_capacity ?? {}),
      ...Object.keys(detail.extended_allocatable ?? {}),
      ...Object.keys(detail.extended_requested ?? {}),
    ]);
    return Array.from(keys).sort().map((key) => ({
      key,
      capacity: detail.extended_capacity?.[key] ?? '0',
      allocatable: detail.extended_allocatable?.[key] ?? '0',
      requested: detail.extended_requested?.[key] ?? '0',
    }));
  }, [detail]);

  const basicItems: Array<{ key: string; label: ReactNode; value: ReactNode; mono?: boolean; span?: string }> = detail
    ? [
        {
          key: 'status',
          label: <LabelWithTooltip label={t('nodes.detail.status')} tooltip={t('nodes.detail.statusHelp')} />,
          value: <NodeStatusBadges detail={detail} />,
        },
        {
          key: 'ip',
          label: t('nodes.detail.ipAddress'),
          value: detail.internal_ip || '—',
          mono: true,
        },
        ...(detail.external_ip
          ? [{ key: 'external_ip', label: t('nodes.detail.externalIp'), value: detail.external_ip, mono: true }]
          : []),
        ...(detail.addresses?.length
          ? [{
              key: 'addresses',
              label: t('nodes.detail.allAddresses', { defaultValue: 'Node Addresses' }),
              value: (
                <div className="flex flex-wrap gap-1.5">
                  {detail.addresses.map((addr, idx) => (
                    <Badge key={`${addr.type}-${addr.address}-${idx}`} variant="outline" className="font-mono text-[10px] font-normal">
                      {addr.type}: {addr.address}
                    </Badge>
                  ))}
                </div>
              ),
              span: 'sm:col-span-2',
            }]
          : []),
        {
          key: 'role',
          label: t('nodes.detail.role'),
          value: (
            <div className="flex flex-wrap gap-1">
              {(detail.roles.length > 0 ? detail.roles : ['worker']).map((role) => (
                <Badge key={role} variant="secondary" className="text-[11px] font-normal">
                  {formatRoleLabel(role, t)}
                </Badge>
              ))}
            </div>
          ),
        },
        {
          key: 'os_image',
          label: t('nodes.detail.osImage'),
          value: detail.os_image || '—',
        },
        {
          key: 'operating_system',
          label: t('nodes.detail.operatingSystem'),
          value: detail.operating_system || '—',
          mono: true,
        },
        {
          key: 'kernel_version',
          label: t('nodes.detail.kernelVersion'),
          value: detail.kernel_version || '—',
          mono: true,
        },
        {
          key: 'container_runtime',
          label: t('nodes.detail.containerRuntime'),
          value: detail.container_runtime || '—',
          mono: true,
        },
        {
          key: 'kubelet_version',
          label: t('nodes.detail.kubeletVersion'),
          value: detail.kubelet_version || '—',
          mono: true,
        },
        {
          key: 'kube_proxy_version',
          label: t('nodes.detail.kubeProxyVersion'),
          value: detail.kube_proxy_version || '—',
          mono: true,
        },
        {
          key: 'architecture',
          label: t('nodes.detail.architecture'),
          value: detail.architecture || '—',
          mono: true,
        },
        {
          key: 'created_at',
          label: t('nodes.detail.createdAt'),
          value: formatDateTime(detail.created_at),
          mono: true,
        },
        ...(detail.pod_cidrs?.length || detail.pod_cidr
          ? [{
              key: 'pod_cidr',
              label: t('nodes.detail.podCidr'),
              value: detail.pod_cidrs?.length ? detail.pod_cidrs.join(', ') : detail.pod_cidr,
              mono: true,
            }]
          : []),
        ...(detail.hostname && detail.hostname !== detail.name
          ? [{ key: 'hostname', label: t('nodes.detail.hostname'), value: detail.hostname, mono: true }]
          : []),
        ...(detail.machine_id
          ? [{ key: 'machine_id', label: t('nodes.detail.machineId', { defaultValue: 'Machine ID' }), value: detail.machine_id, mono: true }]
          : []),
        ...(detail.system_uuid
          ? [{ key: 'system_uuid', label: t('nodes.detail.systemUuid', { defaultValue: 'System UUID' }), value: detail.system_uuid, mono: true }]
          : []),
        ...(detail.boot_id
          ? [{ key: 'boot_id', label: t('nodes.detail.bootId', { defaultValue: 'Boot ID' }), value: detail.boot_id, mono: true }]
          : []),
        ...(detail.provider_id
          ? [{ key: 'provider_id', label: t('nodes.detail.providerId'), value: detail.provider_id, mono: true, span: 'sm:col-span-2' }]
          : []),
      ]
    : [];

  const podPct = detail ? calcUsagePercent(detail.pod_count, detail.pod_capacity) : 0;
  const cpuOverPct = detail ? calcOversubscriptionPercent(detail.cpu_limit_milli, detail.cpu_allocatable_milli) : 0;
  const memOverPct = detail ? calcOversubscriptionPercent(detail.memory_limit_bytes, detail.memory_allocatable_bytes) : 0;

  return (
    <>
      <SheetHeader className="space-y-2.5 pr-8">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
            <span>{t('nodes.detail.title', { name: nodeName })}</span>
            {detail && <NodeStatusBadges detail={detail} />}
          </SheetTitle>
          <Button type="button" size="sm" variant="outline" className="h-7 px-2.5 text-xs" disabled={loading} onClick={() => void refetch()}>
            <RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
            {t('common.refresh')}
          </Button>
        </div>
        <SheetDescription className="sr-only">{t('nodes.detail.title', { name: nodeName })}</SheetDescription>
        {hasActions && detail && (
          <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
            {canUseAI && (
              <QuickActionButton tone="indigo" onClick={() => launchAiPrompt(buildNodeDiagnoseLaunch({ clusterId, nodeName: detail.name, lang: i18n.language }))}>
                <Sparkles className="mr-1.5 h-3.5 w-3.5" />
                {t('ai.aiDiagnose')}
              </QuickActionButton>
            )}
            {canWrite && (
              <QuickActionButton
                tone={detail.unschedulable ? 'emerald' : 'amber'}
                disabled={togglingCordon}
                onClick={async () => {
                  setTogglingCordon(true);
                  try {
                    if (onToggleCordon) {
                      await onToggleCordon(detail);
                    } else {
                      await clustersApi.cordonNode(clusterId, detail.name, !detail.unschedulable);
                      toast.success(
                        !detail.unschedulable
                          ? t('nodes.toast.cordoned', { name: detail.name })
                          : t('nodes.toast.uncordoned', { name: detail.name }),
                      );
                      onUpdated?.();
                    }
                    await refetch();
                  } catch (err) {
                    toast.error(err instanceof Error ? err.message : t('common.error'));
                  } finally {
                    setTogglingCordon(false);
                  }
                }}
              >
                {detail.unschedulable ? <CheckCircle2 className="mr-1.5 h-3.5 w-3.5" /> : <Ban className="mr-1.5 h-3.5 w-3.5" />}
                {detail.unschedulable ? t('nodes.actions.uncordon') : t('nodes.actions.cordon')}
              </QuickActionButton>
            )}
            {canWrite && (
              <QuickActionButton
                tone="violet"
                onClick={() => {
                  if (onEditMeta) onEditMeta(detail);
                  else setLocalMetaOpen(true);
                }}
              >
                <Tags className="mr-1.5 h-3.5 w-3.5" />
                {t('nodes.actions.editMeta')}
              </QuickActionButton>
            )}
            {canSSH && onOpenSsh && (
              <QuickActionButton tone="cyan" onClick={() => onOpenSsh(detail)}>
                <SquareTerminal className="mr-1.5 h-3.5 w-3.5" />
                {t('nodes.actions.ssh')}
              </QuickActionButton>
            )}
            {canWrite && (
              <QuickActionButton
                tone="orange"
                onClick={() => {
                  if (onDrain) onDrain(detail);
                  else setLocalDrainOpen(true);
                }}
              >
                <LogOut className="mr-1.5 h-3.5 w-3.5" />
                {t('nodes.actions.drain')}
              </QuickActionButton>
            )}
          </div>
        )}
      </SheetHeader>

      {loading && !detail ? (
        <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
      ) : error || !detail ? (
        <div className="mt-4 rounded-lg border border-destructive/30 bg-destructive/5 px-4 py-3 text-sm text-destructive">
          {error?.message || t('common.error')}
        </div>
      ) : (
        <Tabs defaultValue="info" className="mt-4 space-y-4">
          <TabsList>
            <TabsTrigger value="info">{t('nodes.detail.tabInfo')}</TabsTrigger>
            {canReadWorkloads && (
              <TabsTrigger value="pods">
                {t('nodes.detail.tabPods')} ({pods.length})
              </TabsTrigger>
            )}
            {canReadClusters && (
              <TabsTrigger value="events">
                {t('nodes.detail.tabEvents')} ({events.length})
              </TabsTrigger>
            )}
            <TabsTrigger value="images">
              {t('nodes.detail.tabImages')} ({images.length})
            </TabsTrigger>
            <TabsTrigger value="yaml">{t('nodes.detail.tabYaml')}</TabsTrigger>
          </TabsList>

          <TabsContent value="info" className="space-y-5">
            <div className="space-y-2.5">
              <h3 className="text-sm font-semibold">{t('nodes.detail.basicInfoTitle')}</h3>
              <dl className="grid gap-3.5 rounded-lg border p-4 text-sm sm:grid-cols-2">
                {basicItems.map((item) => (
                  <div key={item.key} className={item.span}>
                    <dt className="text-xs text-muted-foreground">{item.label}</dt>
                    <dd className={`mt-1 break-all ${item.mono ? 'font-mono text-xs font-medium' : 'text-xs font-medium'}`}>
                      {item.value}
                    </dd>
                  </div>
                ))}
              </dl>
            </div>

            <div className="space-y-2.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="text-sm font-semibold">{t('nodes.detail.resourcesTitle')}</h3>
                {metric && (
                  <span className="font-mono text-[11px] text-muted-foreground">
                    {t('metrics.tooltip.sampledAt', { time: formatDateTime(metric.timestamp) })}
                    {metric.window ? ` · ${metric.window}` : ''}
                  </span>
                )}
              </div>
              <div className="grid gap-4 rounded-lg border p-4 sm:grid-cols-2">
                <div className="space-y-2">
                  <div className="text-xs font-medium text-muted-foreground">{t('nodes.detail.cpu')}</div>
                  <NodeResourceUsageBar
                    kind="cpu"
                    liveValue={metric?.cpu_milli}
                    requestedValue={detail.cpu_requested_milli}
                    allocatableValue={detail.cpu_allocatable_milli}
                    capacityValue={detail.cpu_capacity_milli}
                  />
                  <div className="space-y-0.5 font-mono text-[11px] text-muted-foreground">
                    <div className="flex justify-between gap-2">
                      <span>{t('nodes.detail.requestsLimits')}</span>
                      <span>
                        {formatCPUMilli(detail.cpu_requested_milli)} / {formatCPUMilli(detail.cpu_limit_milli)}
                        {cpuOverPct > 0 && (
                          <span className={cn('ml-1', cpuOverPct > 100 && 'font-semibold text-amber-600 dark:text-amber-400')}>
                            ({cpuOverPct}%)
                          </span>
                        )}
                      </span>
                    </div>
                    <div className="flex justify-between gap-2">
                      <span>{t('nodes.detail.allocatableCapacity')}</span>
                      <span>{formatCPUMilli(detail.cpu_allocatable_milli)} / {formatCPUMilli(detail.cpu_capacity_milli)}</span>
                    </div>
                  </div>
                </div>

                <div className="space-y-2">
                  <div className="text-xs font-medium text-muted-foreground">{t('nodes.detail.memory')}</div>
                  <NodeResourceUsageBar
                    kind="memory"
                    liveValue={metric?.memory_bytes}
                    requestedValue={detail.memory_requested_bytes}
                    allocatableValue={detail.memory_allocatable_bytes}
                    capacityValue={detail.memory_capacity_bytes}
                  />
                  <div className="space-y-0.5 font-mono text-[11px] text-muted-foreground">
                    <div className="flex justify-between gap-2">
                      <span>{t('nodes.detail.requestsLimits')}</span>
                      <span>
                        {formatBytes(detail.memory_requested_bytes)} / {formatBytes(detail.memory_limit_bytes)}
                        {memOverPct > 0 && (
                          <span className={cn('ml-1', memOverPct > 100 && 'font-semibold text-amber-600 dark:text-amber-400')}>
                            ({memOverPct}%)
                          </span>
                        )}
                      </span>
                    </div>
                    <div className="flex justify-between gap-2">
                      <span>{t('nodes.detail.allocatableCapacity')}</span>
                      <span>{formatBytes(detail.memory_allocatable_bytes)} / {formatBytes(detail.memory_capacity_bytes)}</span>
                    </div>
                  </div>
                </div>

                <div className="space-y-1.5">
                  <div className="flex items-baseline justify-between gap-2 text-xs">
                    <span className="font-medium text-muted-foreground">{t('nodes.detail.pods')}</span>
                    <span className="font-mono">{detail.pod_count} / {detail.pod_capacity} ({podPct}%)</span>
                  </div>
                  <Progress value={podPct} variant={progressVariantForPercent(podPct)} className="h-1.5" />
                </div>

                {detail.ephemeral_storage_capacity_bytes > 0 && (
                  <div className="space-y-1">
                    <div className="text-xs font-medium text-muted-foreground">{t('nodes.detail.ephemeralStorage')}</div>
                    <div className="font-mono text-xs">
                      {formatBytes(detail.ephemeral_storage_allocatable_bytes)}
                      <span className="text-muted-foreground"> / {formatBytes(detail.ephemeral_storage_capacity_bytes)}</span>
                    </div>
                  </div>
                )}

                {extendedResources.length > 0 && (
                  <div className="space-y-1.5 sm:col-span-2">
                    <div className="text-xs font-medium text-muted-foreground">
                      {t('nodes.detail.extendedResources', { defaultValue: 'Extended Resources (GPU / Hugepages)' })}
                    </div>
                    <div className="flex flex-wrap gap-2">
                      {extendedResources.map((ext) => (
                        <Badge key={ext.key} variant="outline" className="font-mono text-[11px]">
                          {ext.key}: req {ext.requested} / alloc {ext.allocatable} (cap {ext.capacity})
                        </Badge>
                      ))}
                    </div>
                  </div>
                )}

                {((detail.volumes_attached?.length ?? 0) > 0 || (detail.volumes_in_use?.length ?? 0) > 0) && (
                  <div className="space-y-1.5 sm:col-span-2">
                    <div className="text-xs font-medium text-muted-foreground">
                      {t('nodes.detail.volumesTitle', { defaultValue: 'Attached / In-Use Volumes' })}
                    </div>
                    <div className="flex flex-wrap gap-1.5 font-mono text-[11px]">
                      {(detail.volumes_attached ?? []).map((v) => (
                        <Badge key={`${v.name}:${v.device_path}`} variant="secondary" className="font-mono text-[10px]">
                          {v.name} ({v.device_path})
                        </Badge>
                      ))}
                      {(detail.volumes_in_use ?? []).map((v) => (
                        <Badge key={v} variant="outline" className="font-mono text-[10px]">
                          in-use: {v}
                        </Badge>
                      ))}
                    </div>
                  </div>
                )}
              </div>
            </div>

            {detail.conditions.length > 0 && (
              <div className="space-y-2">
                <h3 className="text-sm font-semibold">{t('nodes.detail.conditionsTitle')}</h3>
                <div className="divide-y rounded-lg border text-xs">
                  {detail.conditions.map((cond) => {
                    const healthy = isConditionHealthy(cond);
                    return (
                      <div key={cond.type} className="space-y-1 px-3.5 py-2.5">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="font-mono font-medium text-foreground">{cond.type}</span>
                            <StatusBadge status={healthy ? 'ready' : 'error'} dot label={cond.status} />
                            {cond.reason && <span className="font-mono text-[11px] text-muted-foreground">{cond.reason}</span>}
                          </div>
                          <div className="flex flex-wrap items-center gap-2 font-mono text-[11px] text-muted-foreground">
                            {cond.last_heartbeat_time && (
                              <span>{t('nodes.detail.lastHeartbeat', { defaultValue: 'Heartbeat' })}: {formatDateTime(cond.last_heartbeat_time)}</span>
                            )}
                            {cond.last_transition_time && (
                              <span>{t('nodes.detail.lastTransition', { defaultValue: 'Transition' })}: {formatDateTime(cond.last_transition_time)}</span>
                            )}
                          </div>
                        </div>
                        {cond.message && <p className="text-[11px] leading-relaxed text-muted-foreground">{cond.message}</p>}
                      </div>
                    );
                  })}
                </div>
              </div>
            )}

            <div className="space-y-2">
              <h3 className="text-xs font-semibold text-muted-foreground">{t('nodes.detail.taintsTitle')}</h3>
              {(detail.taints ?? []).length === 0 ? (
                <span className="text-xs text-muted-foreground">{t('nodes.detail.noTaints')}</span>
              ) : (
                <div className="flex flex-wrap gap-1.5">
                  {(detail.taints ?? []).map((ta, idx) => (
                    <span
                      key={`${ta.key}-${ta.effect}-${idx}`}
                      className="inline-flex max-w-full items-center gap-1 break-all rounded-md border px-2 py-0.5 font-mono text-[11px] leading-snug text-foreground"
                    >
                      {isProtectedNodeTaint(ta.key) && <ShieldAlert className="h-2.5 w-2.5 shrink-0 text-amber-500" />}
                      <span>{ta.key}{ta.value ? `=${ta.value}` : ''}:{ta.effect}</span>
                    </span>
                  ))}
                </div>
              )}
            </div>

            <LabelsSection title={t('nodes.detail.labelsTitle')} map={detail.labels ?? {}} />
            <AnnotationsSection
              title={t('nodes.detail.annotationsTitle')}
              map={detail.annotations ?? {}}
              canEdit={canWrite}
              onSaveAnnotations={async (nextAnnotations) => {
                await clustersApi.updateNodeMetadata(clusterId, detail.name, { annotations: nextAnnotations });
                toast.success(t('nodes.toast.metaUpdated', { name: detail.name }));
                onUpdated?.();
                await refetch();
              }}
            />
          </TabsContent>

          {canReadWorkloads && (
            <TabsContent value="pods" className="space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-1 flex-wrap items-center gap-2">
                  <div className="relative min-w-[180px] flex-1 sm:max-w-xs">
                    <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
                    <Input
                      value={podSearch}
                      onChange={(e) => { setPodSearch(e.target.value); setPodPage(1); }}
                      placeholder={t('pods.searchPlaceholder')}
                      className="h-8 pl-8 text-xs"
                    />
                  </div>
                  <div className="w-36">
                    <Select value={podStatusFilter} onValueChange={(v) => { setPodStatusFilter(v); setPodPage(1); }}>
                      <SelectTrigger className="h-8 text-xs"><SelectValue /></SelectTrigger>
                      <SelectContent>
                        <SelectItem value="all">{t('pods.allStatuses')}</SelectItem>
                        {podStatuses.map((s) => (
                          <SelectItem key={s} value={s}>{t(`pods.status.${s.toLowerCase()}`, { defaultValue: s })}</SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                </div>
                {onOpenPodsPage && (
                  <Button type="button" size="sm" variant="outline" className="h-8 text-xs" onClick={() => onOpenPodsPage(nodeName)}>
                    <ExternalLink className="mr-1.5 h-3.5 w-3.5" />
                    {t('nodes.detail.openPodList')}
                  </Button>
                )}
              </div>

              {filteredPods.length === 0 ? (
                <div className="rounded-lg border py-10 text-center text-sm text-muted-foreground">{t('nodes.detail.emptyPods')}</div>
              ) : (
                <>
                  <div className="divide-y rounded-lg border text-xs">
                    {pagedPods.map((pod) => {
                      const statusKey = (pod.status || 'unknown').toLowerCase();
                      const live = podMetrics?.available ? podMetrics.items[`${pod.namespace}/${pod.name}`] : undefined;
                      return (
                        <div key={`${pod.namespace}/${pod.name}`} className="flex flex-wrap items-center justify-between gap-2 px-3.5 py-2.5">
                          <div className="min-w-0 space-y-1">
                            <div className="flex flex-wrap items-center gap-2">
                              <button
                                type="button"
                                className="truncate text-left font-mono font-medium text-foreground hover:text-primary hover:underline"
                                onClick={() => setInspectPod({ name: pod.name, namespace: pod.namespace })}
                              >
                                {pod.name}
                              </button>
                              <Badge variant="secondary" className="font-mono text-[10px] font-normal">{pod.namespace}</Badge>
                              <StatusBadge status={statusKey} dot label={t(`pods.status.${statusKey}`, { defaultValue: pod.status })} />
                            </div>
                            <div className="flex flex-wrap items-center gap-3 font-mono text-[11px] text-muted-foreground">
                              <span>IP: {pod.pod_ip || '—'}</span>
                              <span>{t('pods.columns.ready')}: {pod.ready_containers}/{pod.total_containers}</span>
                              <span>{t('pods.columns.restarts')}: {pod.restarts}</span>
                              {(pod.cpu_request_milli || pod.memory_request_bytes || live) && (
                                <span>
                                  CPU: {live ? formatCPUMilli(live.cpu_milli) : '—'} (req {formatCPUMilli(pod.cpu_request_milli ?? 0)}) · Mem: {live ? formatBytes(live.memory_bytes) : '—'} (req {formatBytes(pod.memory_request_bytes ?? 0)})
                                </span>
                              )}
                            </div>
                          </div>
                          <span className="font-mono text-[11px] text-muted-foreground">{formatDateTime(pod.created_at)}</span>
                        </div>
                      );
                    })}
                  </div>
                  {totalPodPages > 1 && (
                    <div className="flex items-center justify-between text-xs text-muted-foreground">
                      <span>{filteredPods.length} Pods · {effectivePodPage} / {totalPodPages}</span>
                      <div className="flex items-center gap-1.5">
                        <Button type="button" size="sm" variant="outline" className="h-7 text-xs" disabled={effectivePodPage <= 1} onClick={() => setPodPage((p) => Math.max(1, p - 1))}>
                          {t('rbac.previous')}
                        </Button>
                        <Button type="button" size="sm" variant="outline" className="h-7 text-xs" disabled={effectivePodPage >= totalPodPages} onClick={() => setPodPage((p) => Math.min(totalPodPages, p + 1))}>
                          {t('rbac.next')}
                        </Button>
                      </div>
                    </div>
                  )}
                </>
              )}
            </TabsContent>
          )}

          {canReadClusters && (
            <TabsContent value="events" className="space-y-3">
              <EventsListPanel events={events} loading={loading && !data} />
            </TabsContent>
          )}

          <TabsContent value="images" className="space-y-3">
            <div className="flex items-start gap-2 rounded-lg border bg-muted/40 px-3 py-2.5 text-xs leading-relaxed text-muted-foreground">
              <Info className="mt-0.5 h-3.5 w-3.5 shrink-0 text-primary/80" />
              <div className="flex-1 space-y-1.5">
                <p>{t('nodes.detail.imagesSourceNotice')}</p>
                {canSSH && onOpenSsh && (
                  <Button type="button" size="sm" variant="outline" className="h-6 px-2 text-[11px]" onClick={() => onOpenSsh(detail)}>
                    <SquareTerminal className="mr-1 h-3 w-3" />
                    {t('nodes.actions.ssh')}
                  </Button>
                )}
              </div>
            </div>

            {images.length > 0 && (
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="relative w-full sm:max-w-xs">
                  <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    value={imageSearch}
                    onChange={(e) => setImageSearch(e.target.value)}
                    placeholder={t('nodes.detail.imagesSearchPlaceholder')}
                    aria-label={t('nodes.detail.imagesSearchPlaceholder')}
                    className="h-8 pl-8 text-xs"
                  />
                </div>
                <span className="font-mono text-[11px] text-muted-foreground">
                  {imageSearch.trim()
                    ? t('nodes.detail.imagesFilteredSummary', { matched: filteredImages.length, total: images.length, size: formatBytes(filteredImagesSize) })
                    : t('nodes.detail.imagesSummary', { count: images.length, size: formatBytes(filteredImagesSize) })}
                </span>
              </div>
            )}

            {images.length === 0 ? (
              <div className="rounded-lg border py-10 text-center text-sm text-muted-foreground">{t('nodes.detail.emptyImages')}</div>
            ) : filteredImages.length === 0 ? (
              <div className="rounded-lg border py-10 text-center text-sm text-muted-foreground">{t('nodes.detail.emptyImagesFiltered')}</div>
            ) : (
              <div className="divide-y rounded-lg border text-xs">
                {filteredImages.map((img, idx) => {
                  const primary = img.names[0] || '—';
                  const aliases = img.names.slice(1);
                  return (
                    <div key={`${primary}-${idx}`} className="flex items-start justify-between gap-3 px-3.5 py-2.5">
                      <div className="min-w-0 flex-1 space-y-1">
                        <div className="flex items-start gap-1.5">
                          <span className="break-all font-mono text-xs font-medium text-foreground">{primary}</span>
                          {primary !== '—' && (
                            <button
                              type="button"
                              aria-label={t('nodes.detail.copyImageName')}
                              title={t('nodes.detail.copyImageName')}
                              className="mt-0.5 shrink-0 text-muted-foreground/70 transition-colors hover:text-foreground"
                              onClick={() => {
                                void navigator.clipboard.writeText(primary);
                                toast.success(t('nodes.detail.imageNameCopied'));
                              }}
                            >
                              <Copy className="h-3 w-3" />
                            </button>
                          )}
                        </div>
                        {aliases.length > 0 && (
                          <div className="space-y-0.5">
                            {aliases.map((alias) => (
                              <div key={alias} className="break-all font-mono text-[11px] text-muted-foreground">{alias}</div>
                            ))}
                          </div>
                        )}
                      </div>
                      <Badge variant="secondary" className="shrink-0 font-mono text-[11px] font-normal tabular-nums">
                        {formatBytes(img.size_bytes)}
                      </Badge>
                    </div>
                  );
                })}
              </div>
            )}
          </TabsContent>

          <TabsContent value="yaml" className="space-y-3">
            <YamlEditorWithDiff
              key={`node-yaml:${detail.name}:${detail.yaml.length}`}
              yaml={detail.yaml}
              canEdit={canWrite}
              resourceLabel={`Node/${detail.name}`}
              onDryRun={async (nextYaml) => {
                await clustersApi.applyNodeYAML(clusterId, detail.name, nextYaml, true);
              }}
              onSave={async (nextYaml) => {
                try {
                  await clustersApi.applyNodeYAML(clusterId, detail.name, nextYaml);
                  toast.success(t('nodes.toast.yamlApplied', { defaultValue: 'Applied YAML changes to node "{{name}}"', name: detail.name }));
                  onUpdated?.();
                  await refetch();
                } catch (err) {
                  toast.error(err instanceof Error ? err.message : t('common.error'));
                  throw err;
                }
              }}
            />
          </TabsContent>
        </Tabs>
      )}

      <PodDetailSheet
        open={Boolean(inspectPod)}
        clusterId={clusterId}
        namespace={inspectPod?.namespace ?? ''}
        podName={inspectPod?.name ?? ''}
        onOpenChange={(o) => { if (!o) setInspectPod(null); }}
      />

      <NodeDrainDialog
        open={localDrainOpen}
        clusterId={clusterId}
        node={detail}
        onOpenChange={setLocalDrainOpen}
        onCompleted={() => { onUpdated?.(); void refetch(); }}
      />

      <NodeMetaDialog
        open={localMetaOpen}
        clusterId={clusterId}
        node={detail}
        onOpenChange={setLocalMetaOpen}
        onSaved={() => { onUpdated?.(); void refetch(); }}
      />
    </>
  );
}

export function NodeDetailSheet(props: NodeDetailSheetProps) {
  const { open, clusterId, nodeName, onOpenChange } = props;
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-x-hidden overflow-y-auto sm:max-w-[min(48rem,calc(100vw-2rem))]">
        {open && clusterId && nodeName && (
          <NodeDetailBody key={`${clusterId}:${nodeName}`} {...props} nodeName={nodeName} />
        )}
      </SheetContent>
    </Sheet>
  );
}
