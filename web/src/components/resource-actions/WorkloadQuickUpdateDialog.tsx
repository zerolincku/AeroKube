import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Plus, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type QuickUpdateWorkloadInput,
  type WorkloadDetail,
  type WorkloadKind,
  type WorkloadQuickContainerUpdate,
} from '@/api/modules/k8sResources';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';

function toQuickContainers(detail: WorkloadDetail): WorkloadQuickContainerUpdate[] {
  return detail.containers.map((c) => ({
    name: c.name,
    image: c.image,
    image_pull_policy: c.image_pull_policy || '',
    cpu_request: c.cpu_request || '',
    cpu_limit: c.cpu_limit || '',
    memory_request: c.memory_request || '',
    memory_limit: c.memory_limit || '',
    env: (c.env ?? []).filter((e) => !e.value_from).map((e) => ({ name: e.name, value: e.value ?? '' })),
  }));
}

export function WorkloadQuickUpdateDialog({
  open,
  clusterId,
  namespace,
  kind,
  workloadName,
  initialDetail,
  onOpenChange,
  onUpdated,
}: {
  open: boolean;
  clusterId: string;
  namespace: string;
  kind: WorkloadKind;
  workloadName: string;
  initialDetail?: WorkloadDetail | null;
  onOpenChange: (open: boolean) => void;
  onUpdated?: (updated: WorkloadDetail) => void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open && clusterId && namespace && workloadName && (
        <WorkloadQuickUpdateDialogBody
          key={`${clusterId}:${namespace}:${kind}:${workloadName}:${initialDetail?.yaml.length ?? 0}`}
          clusterId={clusterId}
          namespace={namespace}
          kind={kind}
          workloadName={workloadName}
          initialDetail={initialDetail}
          onClose={() => onOpenChange(false)}
          onUpdated={onUpdated}
        />
      )}
    </Dialog>
  );
}

function WorkloadQuickUpdateDialogBody({
  clusterId,
  namespace,
  kind,
  workloadName,
  initialDetail,
  onClose,
  onUpdated,
}: {
  clusterId: string;
  namespace: string;
  kind: WorkloadKind;
  workloadName: string;
  initialDetail?: WorkloadDetail | null;
  onClose: () => void;
  onUpdated?: (updated: WorkloadDetail) => void;
}) {
  const { t } = useTranslation();
  const supportsScale = kind === 'deployments' || kind === 'statefulsets';

  const [loading, setLoading] = useState(!initialDetail);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [quickReplicas, setQuickReplicas] = useState(initialDetail ? String(initialDetail.desired_replicas) : '');
  const [quickPaused, setQuickPaused] = useState(Boolean(initialDetail?.paused));
  const [quickContainers, setQuickContainers] = useState<WorkloadQuickContainerUpdate[]>(
    initialDetail ? toQuickContainers(initialDetail) : [],
  );

  useEffect(() => {
    if (initialDetail) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setLoading(true);
      setLoadError(null);
      k8sResourcesApi
        .getWorkload(clusterId, namespace, kind, workloadName)
        .then((res) => {
          if (!active) return;
          setQuickReplicas(String(res.desired_replicas));
          setQuickPaused(Boolean(res.paused));
          setQuickContainers(toQuickContainers(res));
        })
        .catch((err) => {
          if (!active) return;
          const msg = err instanceof Error ? err.message : t('common.error');
          setLoadError(msg);
          toast.error(msg);
        })
        .finally(() => {
          if (active) setLoading(false);
        });
    });
    return () => { active = false; };
  }, [initialDetail, clusterId, namespace, kind, workloadName, t]);

  const handleSubmit = async () => {
    setBusy(true);
    try {
      const payload: QuickUpdateWorkloadInput = {
        containers: quickContainers.map((c) => ({
          name: c.name,
          image: c.image?.trim() || undefined,
          image_pull_policy: c.image_pull_policy?.trim() || undefined,
          cpu_request: c.cpu_request?.trim() || undefined,
          cpu_limit: c.cpu_limit?.trim() || undefined,
          memory_request: c.memory_request?.trim() || undefined,
          memory_limit: c.memory_limit?.trim() || undefined,
          env: (c.env ?? []).filter((e) => e.name.trim()),
        })),
      };
      if (supportsScale) {
        const rep = Number.parseInt(quickReplicas, 10);
        if (!Number.isNaN(rep) && rep >= 0) payload.replicas = rep;
      }
      if (kind === 'deployments') payload.paused = quickPaused;
      const updated = await k8sResourcesApi.quickUpdateWorkload(clusterId, namespace, kind, workloadName, payload);
      toast.success(t('workloads.toast.quickUpdated', { defaultValue: 'Workload updated' }));
      onUpdated?.(updated);
      onClose();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
      <DialogHeader>
        <DialogTitle>{t('workloads.quickUpdate.title', { defaultValue: 'Quick Update · {{name}}', name: workloadName })}</DialogTitle>
        <DialogDescription>
          {t('workloads.quickUpdate.description', {
            defaultValue: 'Update container images, resource requests/limits, or environment variables without editing full YAML.',
          })}
        </DialogDescription>
      </DialogHeader>

      {loading ? (
        <div className="py-10 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
      ) : loadError ? (
        <div className="rounded-lg border border-destructive/30 bg-destructive/5 px-4 py-3 text-sm text-destructive">{loadError}</div>
      ) : (
        <div className="space-y-4">
          <div className="flex flex-wrap items-center gap-4">
            {supportsScale && (
              <div className="w-40 space-y-1">
                <Label className="text-xs">{t('workloads.scaleDialog.replicasLabel')}</Label>
                <Input type="number" min={0} max={1000} value={quickReplicas} onChange={(e) => setQuickReplicas(e.target.value)} className="h-8 font-mono text-xs" />
              </div>
            )}
            {kind === 'deployments' && (
              <label className="flex cursor-pointer items-center gap-2 pt-4 text-xs">
                <Checkbox checked={quickPaused} onCheckedChange={(c) => setQuickPaused(c === true)} />
                <span>{t('workloads.status.paused')}</span>
              </label>
            )}
          </div>
          {quickContainers.map((c, idx) => (
            <div key={c.name} className="space-y-3 rounded-lg border p-3 text-xs">
              <div className="font-mono font-semibold">{c.name}</div>
              <div className="grid gap-2.5 sm:grid-cols-3">
                <div className="space-y-1 sm:col-span-2">
                  <Label className="text-[11px]">{t('k8sResources.wizard.image')}</Label>
                  <Input value={c.image ?? ''} onChange={(e) => setQuickContainers((prev) => prev.map((x, i) => (i === idx ? { ...x, image: e.target.value } : x)))} className="h-8 font-mono text-xs" />
                </div>
                <div className="space-y-1">
                  <Label className="text-[11px]">{t('k8sResources.wizard.pullPolicy')}</Label>
                  <Select value={c.image_pull_policy || '_keep'} onValueChange={(v) => setQuickContainers((prev) => prev.map((x, i) => (i === idx ? { ...x, image_pull_policy: v === '_keep' ? '' : v } : x)))}>
                    <SelectTrigger className="h-8 text-xs"><SelectValue /></SelectTrigger>
                    <SelectContent>
                      <SelectItem value="_keep">Keep</SelectItem>
                      <SelectItem value="IfNotPresent">IfNotPresent</SelectItem>
                      <SelectItem value="Always">Always</SelectItem>
                      <SelectItem value="Never">Never</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>
              <div className="grid gap-2 sm:grid-cols-4">
                <div className="space-y-1">
                  <Label className="text-[11px]">CPU Req</Label>
                  <Input value={c.cpu_request ?? ''} onChange={(e) => setQuickContainers((prev) => prev.map((x, i) => (i === idx ? { ...x, cpu_request: e.target.value } : x)))} placeholder="100m" className="h-8 font-mono text-xs" />
                </div>
                <div className="space-y-1">
                  <Label className="text-[11px]">CPU Lim</Label>
                  <Input value={c.cpu_limit ?? ''} onChange={(e) => setQuickContainers((prev) => prev.map((x, i) => (i === idx ? { ...x, cpu_limit: e.target.value } : x)))} placeholder="500m" className="h-8 font-mono text-xs" />
                </div>
                <div className="space-y-1">
                  <Label className="text-[11px]">Mem Req</Label>
                  <Input value={c.memory_request ?? ''} onChange={(e) => setQuickContainers((prev) => prev.map((x, i) => (i === idx ? { ...x, memory_request: e.target.value } : x)))} placeholder="128Mi" className="h-8 font-mono text-xs" />
                </div>
                <div className="space-y-1">
                  <Label className="text-[11px]">Mem Lim</Label>
                  <Input value={c.memory_limit ?? ''} onChange={(e) => setQuickContainers((prev) => prev.map((x, i) => (i === idx ? { ...x, memory_limit: e.target.value } : x)))} placeholder="512Mi" className="h-8 font-mono text-xs" />
                </div>
              </div>
              <div className="space-y-1.5">
                <div className="flex items-center justify-between">
                  <Label className="text-[11px]">{t('k8sResources.wizard.sections.env')}</Label>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="h-6 px-2 text-[11px]"
                    onClick={() => setQuickContainers((prev) => prev.map((x, i) => (i === idx ? { ...x, env: [...(x.env ?? []), { name: '', value: '' }] } : x)))}
                  >
                    <Plus className="mr-1 h-3 w-3" />{t('k8sResources.wizard.addEnv')}
                  </Button>
                </div>
                {(c.env ?? []).map((ev, eIdx) => (
                  <div key={eIdx} className="grid grid-cols-12 items-center gap-1.5">
                    <Input
                      value={ev.name}
                      onChange={(e) => setQuickContainers((prev) => prev.map((x, i) => (i === idx ? { ...x, env: (x.env ?? []).map((item, j) => (j === eIdx ? { ...item, name: e.target.value } : item)) } : x)))}
                      placeholder="KEY"
                      className="col-span-5 h-7 font-mono text-xs"
                    />
                    <Input
                      value={ev.value}
                      onChange={(e) => setQuickContainers((prev) => prev.map((x, i) => (i === idx ? { ...x, env: (x.env ?? []).map((item, j) => (j === eIdx ? { ...item, value: e.target.value } : item)) } : x)))}
                      placeholder="VALUE"
                      className="col-span-6 h-7 font-mono text-xs"
                    />
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      className="col-span-1 h-7 w-7 text-destructive"
                      onClick={() => setQuickContainers((prev) => prev.map((x, i) => (i === idx ? { ...x, env: (x.env ?? []).filter((_, j) => j !== eIdx) } : x)))}
                    >
                      <Trash2 className="h-3 w-3" />
                    </Button>
                  </div>
                ))}
              </div>
            </div>
          ))}
        </div>
      )}

      <DialogFooter>
        <Button variant="outline" disabled={busy} onClick={onClose}>{t('common.actions.cancel')}</Button>
        <Button disabled={busy || loading || Boolean(loadError)} onClick={() => void handleSubmit()}>
          {t('common.actions.saveChanges')}
        </Button>
      </DialogFooter>
    </DialogContent>
  );
}
