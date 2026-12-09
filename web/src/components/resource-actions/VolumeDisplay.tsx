import { FolderOpen, HardDrive } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type {
  ContainerVolumeMount,
  PodVolumeMountRef,
  PodVolumeSpec,
  WorkloadContainerSpec,
} from '@/api/modules/k8sResources';
import { Badge } from '@/components/ui/badge';

function volumeTypeBadgeClass(type: string): string {
  const lower = type.toLowerCase();
  if (lower.includes('persistentvolumeclaim') || lower === 'pvc') {
    return 'border-blue-500/40 bg-blue-500/10 text-blue-700 dark:text-blue-300';
  }
  if (lower.includes('hostpath')) {
    return 'border-amber-500/45 bg-amber-500/10 text-amber-700 dark:text-amber-300';
  }
  if (lower.includes('secret')) {
    return 'border-rose-500/40 bg-rose-500/10 text-rose-700 dark:text-rose-300';
  }
  if (lower.includes('configmap')) {
    return 'border-indigo-500/40 bg-indigo-500/10 text-indigo-700 dark:text-indigo-300';
  }
  if (lower.includes('emptydir')) {
    return 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300';
  }
  if (lower.includes('ephemeral') || lower.includes('csi')) {
    return 'border-cyan-500/40 bg-cyan-500/10 text-cyan-700 dark:text-cyan-300';
  }
  if (lower.includes('image')) {
    return 'border-violet-500/40 bg-violet-500/10 text-violet-700 dark:text-violet-300';
  }
  return 'border-border bg-muted/60 text-muted-foreground';
}

function resolveVolumeMounts(
  vol: PodVolumeSpec,
  containers?: WorkloadContainerSpec[],
): PodVolumeMountRef[] {
  if (vol.mounts?.length) return vol.mounts;
  if (!containers?.length) return [];
  const refs: PodVolumeMountRef[] = [];
  for (const c of containers) {
    for (const vm of c.volume_mounts ?? []) {
      if (vm.name === vol.name) {
        refs.push({
          container: c.name,
          mount_path: vm.mount_path,
          sub_path: vm.sub_path,
          read_only: vm.read_only,
        });
      }
    }
  }
  return refs;
}

export function PodVolumesList({
  volumes,
  containers,
  title,
  headingClassName = 'text-sm font-semibold',
}: {
  volumes: PodVolumeSpec[];
  containers?: WorkloadContainerSpec[];
  title: string;
  headingClassName?: string;
}) {
  const { t } = useTranslation();
  if (!volumes.length) return null;
  return (
    <div className="space-y-2">
      <div className="flex items-center gap-2">
        <h3 className={headingClassName}>{title}</h3>
        <Badge variant="secondary" className="h-5 px-1.5 font-mono text-[10px] font-normal">
          {volumes.length}
        </Badge>
      </div>
      <div className="divide-y rounded-lg border bg-card">
        {volumes.map((vol) => {
          const mounts = resolveVolumeMounts(vol, containers);
          return (
            <div key={vol.name} className="space-y-2 px-3 py-2.5 text-xs">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  <HardDrive className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                  <span className="break-all font-mono font-semibold text-foreground">{vol.name}</span>
                </div>
                <Badge
                  variant="outline"
                  className={`shrink-0 font-mono text-[10px] font-medium ${volumeTypeBadgeClass(vol.type)}`}
                >
                  {vol.type}
                </Badge>
              </div>

              {vol.source && (
                <div className="flex flex-wrap items-baseline gap-1.5 pl-5.5">
                  <span className="shrink-0 text-[11px] text-muted-foreground">
                    {t('workloads.detail.volumeSource', { defaultValue: 'Source' })}:
                  </span>
                  <code className="inline-block max-w-full break-all rounded bg-muted/45 px-2 py-0.5 font-mono text-[11px] text-muted-foreground">
                    {vol.source}
                  </code>
                </div>
              )}

              <div className="pl-5.5">
                {mounts.length > 0 ? (
                  <div className="space-y-1">
                    {mounts.map((m, idx) => (
                      <div
                        key={`${m.container}:${m.mount_path}:${m.sub_path ?? ''}:${idx}`}
                        className="flex flex-wrap items-center justify-between gap-2 rounded bg-muted/30 px-2 py-1"
                      >
                        <div className="flex min-w-0 items-center gap-1.5">
                          <FolderOpen className="h-3 w-3 shrink-0 text-primary/80" />
                          <span className="break-all font-mono text-[11px] font-medium text-foreground">
                            {m.mount_path}
                          </span>
                          {m.sub_path && (
                            <span className="break-all font-mono text-[10px] text-muted-foreground">
                              (subPath: {m.sub_path})
                            </span>
                          )}
                        </div>
                        <div className="flex shrink-0 items-center gap-1.5">
                          <Badge variant="secondary" className="h-5 px-1.5 font-mono text-[10px] font-normal">
                            {m.container}
                          </Badge>
                          <Badge
                            variant="outline"
                            className={
                              m.read_only
                                ? 'h-5 shrink-0 border-amber-500/45 bg-amber-500/10 px-1.5 font-mono text-[10px] text-amber-700 dark:text-amber-300'
                                : 'h-5 shrink-0 border-emerald-500/40 bg-emerald-500/10 px-1.5 font-mono text-[10px] text-emerald-700 dark:text-emerald-300'
                            }
                          >
                            {m.read_only ? 'RO' : 'RW'}
                          </Badge>
                        </div>
                      </div>
                    ))}
                  </div>
                ) : (
                  <span className="text-[11px] text-muted-foreground/75">
                    {t('workloads.detail.volumeNotMounted', { defaultValue: 'Not mounted in any container' })}
                  </span>
                )}
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}

export function ContainerVolumeMountsList({ mounts }: { mounts: ContainerVolumeMount[] }) {
  const { t } = useTranslation();
  if (!mounts.length) return null;
  return (
    <div className="space-y-1.5 pt-0.5">
      <div className="flex items-center gap-1.5 text-[11px] font-medium text-muted-foreground">
        <FolderOpen className="h-3 w-3 shrink-0" />
        <span>{t('workloads.detail.volumeMountsTitle', { defaultValue: 'Volume Mounts' })} ({mounts.length})</span>
      </div>
      <div className="divide-y rounded-md border bg-muted/15">
        {mounts.map((vm) => (
          <div
            key={`${vm.name}:${vm.mount_path}:${vm.sub_path ?? ''}`}
            className="flex flex-col gap-1 px-2.5 py-1.5 sm:flex-row sm:items-center sm:justify-between sm:gap-3"
          >
            <div className="min-w-0 space-y-0.5">
              <div className="break-all font-mono text-[11px] font-medium text-foreground">
                {vm.mount_path}
              </div>
              {vm.sub_path && (
                <div className="break-all font-mono text-[10px] text-muted-foreground">
                  subPath: {vm.sub_path}
                </div>
              )}
            </div>
            <div className="flex shrink-0 flex-wrap items-center gap-1.5">
              <Badge variant="secondary" className="h-auto max-w-full py-0.5 break-all whitespace-normal font-mono text-[10px] font-normal">
                {vm.name}
              </Badge>
              <Badge
                variant="outline"
                className={
                  vm.read_only
                    ? 'shrink-0 border-amber-500/45 bg-amber-500/10 font-mono text-[10px] text-amber-700 dark:text-amber-300'
                    : 'shrink-0 border-emerald-500/40 bg-emerald-500/10 font-mono text-[10px] text-emerald-700 dark:text-emerald-300'
                }
              >
                {vm.read_only ? 'RO' : 'RW'}
              </Badge>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}
