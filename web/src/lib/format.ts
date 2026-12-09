export function formatCPUMilli(milli: number): string {
  if (!Number.isFinite(milli) || milli <= 0) return '0 Core';
  const cores = milli / 1000;
  if (cores < 1) {
    return `${Math.round(milli)}m`;
  }
  return `${Number.isInteger(cores) ? cores.toString() : cores.toFixed(1)} Core`;
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  let value = bytes;
  let idx = 0;
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024;
    idx++;
  }
  if (idx === 0) return `${Math.round(value)} B`;
  return `${value >= 100 || Number.isInteger(value) ? Math.round(value) : value.toFixed(1)} ${units[idx]}`;
}

export function calcUsagePercent(used: number, total: number, options?: { clamp?: boolean }): number {
  if (!Number.isFinite(used) || !Number.isFinite(total) || total <= 0) return 0;
  const raw = Math.round((used / total) * 100);
  if (options?.clamp === false) {
    return Math.max(0, raw);
  }
  return Math.min(100, Math.max(0, raw));
}

export function calcOversubscriptionPercent(limit: number, allocatable: number): number {
  return calcUsagePercent(limit, allocatable, { clamp: false });
}

export function progressVariantForPercent(pct: number): 'default' | 'warning' | 'destructive' {
  if (pct >= 90) return 'destructive';
  if (pct >= 75) return 'warning';
  return 'default';
}

export function formatDateTime(iso?: string | null): string {
  if (!iso) return '—';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime()) || date.getFullYear() <= 1971) return '—';
  return date.toLocaleString();
}
