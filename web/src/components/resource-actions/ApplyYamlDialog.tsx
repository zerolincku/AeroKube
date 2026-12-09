import { useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useInRouterContext, useNavigate } from 'react-router-dom';
import { CheckCircle2, FileCode2, FileDiff, Play, ShieldCheck, Upload } from 'lucide-react';
import { toast } from 'sonner';
import { k8sResourcesApi, type ApplyYAMLResult } from '@/api/modules/k8sResources';
import { namespacesApi } from '@/api/modules/namespaces';
import { tasksApi } from '@/api/modules/tasks';
import { ALL_NAMESPACES } from '@/hooks/use-cluster-namespace-context';
import { ROUTE_PATHS } from '@/config/paths';
import { parseYaml } from '@/lib/k8s-yaml';
import { buildDisplayDiffRows, computeLineDiff } from '@/lib/line-diff';
import { cn } from '@/lib/utils';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { LineNumberedYamlEditor } from './YamlEditorWithDiff';

const YAML_TEMPLATES: Record<string, string> = {
  Deployment: 'apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: demo-nginx\nspec:\n  replicas: 1\n  selector:\n    matchLabels:\n      app: demo-nginx\n  template:\n    metadata:\n      labels:\n        app: demo-nginx\n    spec:\n      containers:\n        - name: nginx\n          image: nginx:1.27-alpine\n          ports:\n            - containerPort: 80\n',
  Service: 'apiVersion: v1\nkind: Service\nmetadata:\n  name: demo-nginx\nspec:\n  selector:\n    app: demo-nginx\n  ports:\n    - port: 80\n      targetPort: 80\n',
  ConfigMap: 'apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: demo-config\ndata:\n  APP_ENV: production\n  LOG_LEVEL: info\n',
  Ingress: 'apiVersion: networking.k8s.io/v1\nkind: Ingress\nmetadata:\n  name: demo-ingress\nspec:\n  rules:\n    - host: demo.local\n      http:\n        paths:\n          - path: /\n            pathType: Prefix\n            backend:\n              service:\n                name: demo-nginx\n                port:\n                  number: 80\n',
  PVC: 'apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata:\n  name: demo-data\nspec:\n  accessModes:\n    - ReadWriteOnce\n  resources:\n    requests:\n      storage: 1Gi\n',
  Job: 'apiVersion: batch/v1\nkind: Job\nmetadata:\n  name: demo-job\nspec:\n  backoffLimit: 3\n  template:\n    spec:\n      restartPolicy: Never\n      containers:\n        - name: job\n          image: busybox:1.36\n          command: ["sh", "-c", "echo hello from job"]\n',
  CronJob: 'apiVersion: batch/v1\nkind: CronJob\nmetadata:\n  name: demo-cronjob\nspec:\n  schedule: "*/5 * * * *"\n  concurrencyPolicy: Forbid\n  jobTemplate:\n    spec:\n      template:\n        spec:\n          restartPolicy: OnFailure\n          containers:\n            - name: cron\n              image: busybox:1.36\n              command: ["sh", "-c", "date"]\n',
  HPA: 'apiVersion: autoscaling/v2\nkind: HorizontalPodAutoscaler\nmetadata:\n  name: demo-hpa\nspec:\n  scaleTargetRef:\n    apiVersion: apps/v1\n    kind: Deployment\n    name: demo-nginx\n  minReplicas: 1\n  maxReplicas: 5\n  metrics:\n    - type: Resource\n      resource:\n        name: cpu\n        target:\n          type: Utilization\n          averageUtilization: 75\n',
  PDB: 'apiVersion: policy/v1\nkind: PodDisruptionBudget\nmetadata:\n  name: demo-pdb\nspec:\n  minAvailable: 1\n  selector:\n    matchLabels:\n      app: demo-nginx\n',
  NetworkPolicy: 'apiVersion: networking.k8s.io/v1\nkind: NetworkPolicy\nmetadata:\n  name: deny-all-ingress\nspec:\n  podSelector: {}\n  policyTypes:\n    - Ingress\n',
  Gateway: 'apiVersion: gateway.networking.k8s.io/v1\nkind: Gateway\nmetadata:\n  name: demo-gateway\nspec:\n  gatewayClassName: envoy\n  listeners:\n    - name: http\n      protocol: HTTP\n      port: 80\n',
  HTTPRoute: 'apiVersion: gateway.networking.k8s.io/v1\nkind: HTTPRoute\nmetadata:\n  name: demo-httproute\nspec:\n  parentRefs:\n    - name: demo-gateway\n  rules:\n    - matches:\n        - path:\n            type: PathPrefix\n            value: /\n      backendRefs:\n        - name: demo-nginx\n          port: 80\n',
  VolumeSnapshot: 'apiVersion: snapshot.storage.k8s.io/v1\nkind: VolumeSnapshot\nmetadata:\n  name: demo-snapshot\nspec:\n  volumeSnapshotClassName: csi-hostpath-snapclass\n  source:\n    persistentVolumeClaimName: demo-data\n',
};

async function fetchLiveResourceYaml(clusterId: string, rawDoc: string, fallbackNs: string): Promise<{ label: string; yaml: string; isNew: boolean }> {
  const parsed = parseYaml(rawDoc);
  const kind = typeof parsed.kind === 'string' ? parsed.kind.trim() : '';
  const meta = (parsed.metadata && typeof parsed.metadata === 'object' ? parsed.metadata : {}) as Record<string, unknown>;
  const name = typeof meta.name === 'string' ? meta.name.trim() : '';
  const ns = typeof meta.namespace === 'string' && meta.namespace.trim() ? meta.namespace.trim() : fallbackNs;
  if (!kind || !name) {
    return { label: kind || 'YAML', yaml: '', isNew: true };
  }
  const label = `${kind}: ${ns ? `${ns}/` : ''}${name}`;
  try {
    switch (kind) {
      case 'Deployment': return { label, yaml: (await k8sResourcesApi.getWorkload(clusterId, ns, 'deployments', name)).yaml, isNew: false };
      case 'StatefulSet': return { label, yaml: (await k8sResourcesApi.getWorkload(clusterId, ns, 'statefulsets', name)).yaml, isNew: false };
      case 'DaemonSet': return { label, yaml: (await k8sResourcesApi.getWorkload(clusterId, ns, 'daemonsets', name)).yaml, isNew: false };
      case 'Job': return { label, yaml: (await k8sResourcesApi.getWorkload(clusterId, ns, 'jobs', name)).yaml, isNew: false };
      case 'CronJob': return { label, yaml: (await k8sResourcesApi.getWorkload(clusterId, ns, 'cronjobs', name)).yaml, isNew: false };
      case 'Service': return { label, yaml: (await k8sResourcesApi.getService(clusterId, ns, name)).yaml, isNew: false };
      case 'ConfigMap': return { label, yaml: (await k8sResourcesApi.getConfigMap(clusterId, ns, name)).yaml, isNew: false };
      case 'Secret': return { label, yaml: (await k8sResourcesApi.getSecretMasked(clusterId, ns, name)).yaml, isNew: false };
      case 'Ingress': return { label, yaml: (await k8sResourcesApi.getIngress(clusterId, ns, name)).yaml, isNew: false };
      case 'PersistentVolumeClaim': return { label, yaml: (await k8sResourcesApi.getPVC(clusterId, ns, name)).yaml, isNew: false };
      case 'StorageClass': return { label: `${kind}: ${name}`, yaml: (await k8sResourcesApi.getStorageClass(clusterId, name)).yaml, isNew: false };
      case 'PersistentVolume': return { label: `${kind}: ${name}`, yaml: (await k8sResourcesApi.getPV(clusterId, name)).yaml, isNew: false };
      case 'HorizontalPodAutoscaler': return { label, yaml: (await k8sResourcesApi.getHPA(clusterId, ns, name)).yaml, isNew: false };
      case 'PodDisruptionBudget': return { label, yaml: (await k8sResourcesApi.getPDB(clusterId, ns, name)).yaml, isNew: false };
      case 'NetworkPolicy': return { label, yaml: (await k8sResourcesApi.getNetworkPolicy(clusterId, ns, name)).yaml, isNew: false };
      case 'IngressClass': return { label: `${kind}: ${name}`, yaml: (await k8sResourcesApi.getIngressClass(clusterId, name)).yaml, isNew: false };
      case 'GatewayClass': return { label: `${kind}: ${name}`, yaml: (await k8sResourcesApi.getGatewayClass(clusterId, name)).yaml, isNew: false };
      case 'Gateway': return { label, yaml: (await k8sResourcesApi.getGateway(clusterId, ns, name)).yaml, isNew: false };
      case 'HTTPRoute': return { label, yaml: (await k8sResourcesApi.getHTTPRoute(clusterId, ns, name)).yaml, isNew: false };
      case 'ServiceAccount': return { label, yaml: (await k8sResourcesApi.getServiceAccount(clusterId, ns, name)).yaml, isNew: false };
      case 'VolumeSnapshot': return { label, yaml: (await k8sResourcesApi.getVolumeSnapshot(clusterId, ns, name)).yaml, isNew: false };
      case 'Namespace': return { label: `${kind}: ${name}`, yaml: (await namespacesApi.get(clusterId, name)).yaml, isNew: false };
      default: return { label, yaml: '', isNew: true };
    }
  } catch {
    return { label, yaml: '', isNew: true };
  }
}

export function ApplyYamlDialog({
  open, clusterId, defaultNamespace, onOpenChange, onApplied,
}: { open: boolean; clusterId: string; defaultNamespace?: string; onOpenChange: (open: boolean) => void; onApplied?: () => void }) {
  const { t } = useTranslation();
  const inRouter = useInRouterContext();
  const navigate = useNavigate();
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const [yamlText, setYamlText] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [diffLoading, setDiffLoading] = useState(false);
  const [diffOpen, setDiffOpen] = useState(false);
  const [diffBefore, setDiffBefore] = useState('');
  const [diffLabel, setDiffLabel] = useState('');
  const [diffIsNew, setDiffIsNew] = useState(false);
  const [changesOnly, setChangesOnly] = useState(true);
  const [runAsync, setRunAsync] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [result, setResult] = useState<ApplyYAMLResult | null>(null);
  const [errorMsg, setErrorMsg] = useState('');
  const effectiveNS = defaultNamespace && defaultNamespace !== ALL_NAMESPACES ? defaultNamespace : 'default';

  const diffResult = useMemo(
    () => (diffOpen ? computeLineDiff(diffBefore, yamlText) : { lines: [], added: 0, removed: 0 }),
    [diffOpen, diffBefore, yamlText],
  );
  const displayRows = useMemo(
    () => buildDisplayDiffRows(diffResult.lines, changesOnly, 3),
    [diffResult.lines, changesOnly],
  );

  const loadFiles = async (files: FileList | File[]) => {
    const valid = Array.from(files).filter((f) => /\.(ya?ml|txt)$/i.test(f.name) || f.type.includes('yaml') || f.type === 'text/plain' || !f.type);
    if (valid.length === 0) {
      toast.error(t('k8sResources.applyYaml.invalidFileType', { defaultValue: 'Please choose a .yaml or .yml file.' }));
      return;
    }
    const contents = await Promise.all(valid.map((f) => f.text()));
    const combined = contents.map((c) => c.trim()).filter(Boolean).join('\n---\n');
    if (combined) {
      setYamlText((prev) => (prev.trim() ? `${prev.trim()}\n---\n${combined}` : combined));
      setResult(null);
      setErrorMsg('');
    }
  };

  const handleDiffPreview = async () => {
    if (!clusterId || !yamlText.trim()) return;
    setDiffLoading(true);
    setErrorMsg('');
    try {
      const firstDoc = yamlText.split(/^---\s*$/m).map((d) => d.trim()).find(Boolean) ?? yamlText;
      const [live, dryRes] = await Promise.all([
        fetchLiveResourceYaml(clusterId, firstDoc, effectiveNS).catch(() => ({ label: 'YAML', yaml: '', isNew: true })),
        k8sResourcesApi.applyClusterYAML(clusterId, { yaml: yamlText, default_namespace: effectiveNS, dry_run: true }),
      ]);
      setResult(dryRes);
      setDiffBefore(live.yaml);
      setDiffLabel(live.label);
      setDiffIsNew(live.isNew);
      setDiffOpen(true);
    } catch (err) {
      const msg = err instanceof Error ? err.message : t('common.error');
      setErrorMsg(msg);
      toast.error(msg);
    } finally {
      setDiffLoading(false);
    }
  };

  const runApply = async (dryRun: boolean) => {
    if (!clusterId || !yamlText.trim()) return;
    setSubmitting(true); setErrorMsg('');
    try {
      if (!dryRun && runAsync) {
        const task = await tasksApi.submitApplyYAML({
          cluster_id: clusterId,
          yaml: yamlText,
          default_namespace: effectiveNS,
          dry_run: false,
        });
        toast.success(
          t('k8sResources.applyYaml.asyncSubmitted', {
            defaultValue: 'Apply YAML task submitted ({{taskId}})',
            taskId: task.task_id,
          }),
          {
            action: {
              label: t('k8sResources.applyYaml.viewTask', { defaultValue: 'View in Task Center' }),
              onClick: () => {
                if (inRouter) navigate(ROUTE_PATHS.TASKS);
                else window.location.hash = `#${ROUTE_PATHS.TASKS}`;
              },
            },
          },
        );
        onApplied?.();
        onOpenChange(false);
        setYamlText('');
        setResult(null);
        setDiffOpen(false);
        return;
      }

      const res = await k8sResourcesApi.applyClusterYAML(clusterId, { yaml: yamlText, default_namespace: effectiveNS, dry_run: dryRun });
      setResult(res);
      toast.success(t(dryRun ? 'k8sResources.applyYaml.dryRunSuccess' : 'k8sResources.applyYaml.applySuccess', { count: res.items.length }));
      if (!dryRun) {
        onApplied?.();
        onOpenChange(false);
        setYamlText('');
        setResult(null);
        setDiffOpen(false);
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : t('common.error');
      setErrorMsg(msg); toast.error(msg);
    } finally { setSubmitting(false); }
  };

  return (
    <Dialog open={open} onOpenChange={(next) => { if (!submitting && !diffLoading) { onOpenChange(next); if (!next) { setErrorMsg(''); setResult(null); setDiffOpen(false); } } }}>
      <DialogContent className="flex max-h-[92vh] w-[96vw] flex-col overflow-hidden sm:max-w-4xl">
        <DialogHeader className="shrink-0">
          <DialogTitle className="flex items-center gap-2"><FileCode2 className="h-5 w-5 text-primary" /><span>{t('k8sResources.applyYaml.title')}</span></DialogTitle>
          <DialogDescription>{t('k8sResources.applyYaml.description', { namespace: effectiveNS })}</DialogDescription>
        </DialogHeader>

        <div className="min-h-0 flex-1 space-y-3 overflow-y-auto pr-1">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="text-xs text-muted-foreground">{t('k8sResources.applyYaml.templates')}:</span>
              {Object.entries(YAML_TEMPLATES).map(([label, tpl]) => (
                <Button key={label} type="button" variant="outline" size="sm" className="h-7 px-2 font-mono text-[11px]" onClick={() => { setYamlText((p) => (p.trim() ? `${p.trim()}\n---\n${tpl}` : tpl)); setResult(null); setErrorMsg(''); }}>
                  +{label}
                </Button>
              ))}
            </div>
            <div className="shrink-0">
              <input
                ref={fileInputRef}
                type="file"
                accept=".yaml,.yml,text/yaml,application/x-yaml"
                multiple
                className="hidden"
                aria-label={t('k8sResources.applyYaml.uploadFile', { defaultValue: 'Upload YAML File' })}
                onChange={(e) => {
                  if (e.target.files?.length) void loadFiles(e.target.files);
                  e.target.value = '';
                }}
              />
              <Button type="button" variant="outline" size="sm" className="h-7 text-xs" onClick={() => fileInputRef.current?.click()}>
                <Upload className="mr-1.5 h-3.5 w-3.5" />
                {t('k8sResources.applyYaml.uploadBtn', { defaultValue: 'Upload .yaml' })}
              </Button>
            </div>
          </div>

          <div
            onDragOver={(e) => { e.preventDefault(); setDragging(true); }}
            onDragLeave={() => setDragging(false)}
            onDrop={(e) => {
              e.preventDefault();
              setDragging(false);
              if (e.dataTransfer.files?.length) void loadFiles(e.dataTransfer.files);
            }}
            className={cn(
              'rounded-lg transition-colors',
              dragging && 'ring-2 ring-primary ring-offset-2',
            )}
          >
            <LineNumberedYamlEditor
              ariaLabel={t('k8sResources.applyYaml.title')}
              value={yamlText}
              onChange={(next) => { setYamlText(next); setResult(null); setErrorMsg(''); }}
              placeholder={t('k8sResources.applyYaml.placeholder')}
              minHeight={340}
            />
          </div>

          {diffOpen && (
            <div className="space-y-2 rounded-lg border bg-muted/20 p-3">
              <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                <div className="flex flex-wrap items-center gap-2">
                  <FileDiff className="h-4 w-4 text-primary" />
                  <span className="font-semibold">{t('k8sResources.applyYaml.diffPreviewTitle', { defaultValue: 'Cluster Diff Preview' })}</span>
                  {diffLabel && <Badge variant="outline" className="font-mono text-[11px]">{diffLabel}</Badge>}
                  {diffIsNew && (
                    <Badge variant="secondary" className="text-[11px]">
                      {t('k8sResources.applyYaml.newResourceBadge', { defaultValue: 'New Resource' })}
                    </Badge>
                  )}
                  <span className="inline-flex items-center gap-1.5 font-mono text-[11px]">
                    <span className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-emerald-600 dark:text-emerald-400">+{diffResult.added}</span>
                    <span className="rounded bg-rose-500/15 px-1.5 py-0.5 text-rose-600 dark:text-rose-400">-{diffResult.removed}</span>
                  </span>
                </div>
                <div className="flex items-center gap-2">
                  <div className="inline-flex items-center rounded-md border bg-muted/40 p-0.5 text-[11px]">
                    {([true, false] as const).map((flag) => (
                      <button key={String(flag)} type="button" onClick={() => setChangesOnly(flag)} className={`rounded px-2 py-0.5 transition-colors ${changesOnly === flag ? 'bg-background font-medium text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}`}>
                        {t(flag ? 'yamlEditor.changesOnly' : 'yamlEditor.showAll')}
                      </button>
                    ))}
                  </div>
                  <Button type="button" variant="ghost" size="sm" className="h-6 px-2 text-xs" onClick={() => setDiffOpen(false)}>
                    {t('common.actions.cancel')}
                  </Button>
                </div>
              </div>
              <div className="max-h-60 overflow-auto rounded-md border border-zinc-800 bg-[#0b0d12] font-mono text-xs leading-6 text-zinc-100">
                {diffResult.added === 0 && diffResult.removed === 0 ? (
                  <div className="p-4 text-center text-zinc-400">{t('yamlEditor.noChanges')}</div>
                ) : (
                  <div className="min-w-max py-1.5">
                    {displayRows.map((row, i) => row.kind === 'fold' ? (
                      <div key={`f-${i}`} className="my-1 select-none border-y border-zinc-800/80 bg-zinc-900/70 px-4 py-0.5 text-center text-[11px] text-zinc-500">
                        {t('yamlEditor.foldedLines', { count: row.count })}
                      </div>
                    ) : (
                      <div key={`l-${i}`} className={`flex px-3 ${row.line.type === 'add' ? 'bg-emerald-500/15 text-emerald-200' : row.line.type === 'remove' ? 'bg-rose-500/15 text-rose-200' : 'text-zinc-400'}`}>
                        <span className="w-8 shrink-0 select-none text-right text-zinc-500">{row.line.oldLine ?? ''}</span>
                        <span className="ml-2 w-8 shrink-0 select-none text-right text-zinc-500">{row.line.newLine ?? ''}</span>
                        <span className="mx-2 w-3 shrink-0 select-none font-bold">{row.line.type === 'add' ? '+' : row.line.type === 'remove' ? '-' : ' '}</span>
                        <span className="whitespace-pre">{row.line.text || ' '}</span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </div>
          )}

          {errorMsg && <div className="rounded-lg border border-destructive/40 bg-destructive/10 p-3 font-mono text-xs text-destructive">{errorMsg}</div>}

          {result && result.items.length > 0 && (
            <div className="space-y-1.5 rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs">
              <div className="flex items-center gap-1.5 font-medium text-emerald-700 dark:text-emerald-300">
                <CheckCircle2 className="h-4 w-4" />
                <span>{t(result.dry_run ? 'k8sResources.applyYaml.dryRunSuccess' : 'k8sResources.applyYaml.applySuccess', { count: result.items.length })}</span>
              </div>
              <div className="flex flex-wrap gap-1.5 pt-1">
                {result.items.map((it) => (
                  <Badge key={`${it.api_version}/${it.kind}/${it.namespace ?? ''}/${it.name}`} variant="secondary" className="font-mono text-[11px]">
                    {it.api_version} · {it.kind}: {it.namespace ? `${it.namespace}/` : ''}{it.name} · {it.action}
                  </Badge>
                ))}
              </div>
            </div>
          )}
        </div>

        <DialogFooter className="shrink-0 flex-wrap items-center justify-between gap-2 border-t pt-3 sm:justify-between">
          <label className="flex cursor-pointer items-center gap-2 text-xs text-muted-foreground">
            <input
              type="checkbox"
              checked={runAsync}
              onChange={(e) => setRunAsync(e.target.checked)}
              className="h-4 w-4 accent-primary"
            />
            <span>{t('k8sResources.applyYaml.runAsyncLabel', { defaultValue: 'Run asynchronously in Task Center' })}</span>
          </label>
          <div className="flex flex-wrap items-center gap-2">
            <Button variant="outline" disabled={submitting || diffLoading} onClick={() => onOpenChange(false)}>{t('common.actions.cancel')}</Button>
            <Button type="button" variant="outline" disabled={submitting || diffLoading || !yamlText.trim()} onClick={() => void handleDiffPreview()}>
              <FileDiff className="mr-1.5 h-4 w-4" />
              {diffLoading
                ? t('k8sResources.applyYaml.diffLoading', { defaultValue: 'Comparing...' })
                : t('k8sResources.applyYaml.diffBtn', { defaultValue: 'Diff Preview' })}
            </Button>
            <Button type="button" variant="secondary" disabled={submitting || diffLoading || !yamlText.trim()} onClick={() => void runApply(true)}>
              <ShieldCheck className="mr-1.5 h-4 w-4" />{t('k8sResources.applyYaml.dryRunBtn')}
            </Button>
            <Button type="button" disabled={submitting || diffLoading || !yamlText.trim()} onClick={() => void runApply(false)}>
              <Play className="mr-1.5 h-4 w-4" />{t('k8sResources.applyYaml.applyBtn')}
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
