import { formatBytes } from './format';
import type { ExtendedResourceValueFormat } from '@/api/modules/resourceCatalog';

const BINARY_SUFFIXES: Record<string, number> = {
  Ki: 1024,
  Mi: 1024 ** 2,
  Gi: 1024 ** 3,
  Ti: 1024 ** 4,
  Pi: 1024 ** 5,
  Ei: 1024 ** 6,
};

const DECIMAL_SUFFIXES: Record<string, number> = {
  n: 1e-9,
  u: 1e-6,
  m: 1e-3,
  k: 1e3,
  K: 1e3,
  M: 1e6,
  G: 1e9,
  T: 1e12,
  P: 1e15,
  E: 1e18,
};

const QUANTITY_RE = /^([+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?)(Ki|Mi|Gi|Ti|Pi|Ei|[numkKMGTPE])?$/;

/**
 * Parse a Kubernetes resource.Quantity string (e.g. "4", "2Gi", "500m", "16384") into a numeric value.
 * Returns null if the string cannot be parsed.
 */
export function parseK8sQuantity(raw: string | number | undefined | null): number | null {
  if (raw === undefined || raw === null) return null;
  if (typeof raw === 'number') return Number.isFinite(raw) ? raw : null;
  const s = raw.trim();
  if (!s) return null;
  const match = QUANTITY_RE.exec(s);
  if (!match) return null;
  const num = Number.parseFloat(match[1]);
  if (!Number.isFinite(num)) return null;
  const suffix = match[2];
  if (!suffix) return num;
  if (suffix in BINARY_SUFFIXES) return num * BINARY_SUFFIXES[suffix];
  if (suffix in DECIMAL_SUFFIXES) return num * DECIMAL_SUFFIXES[suffix];
  return num;
}

export function calcQuantityPercent(usedRaw: string | undefined, totalRaw: string | undefined): number {
  const used = parseK8sQuantity(usedRaw);
  const total = parseK8sQuantity(totalRaw);
  if (used === null || total === null || total <= 0) return 0;
  return Math.min(100, Math.max(0, Math.round((used / total) * 100)));
}

export function formatNumberCompact(value: number): string {
  if (!Number.isFinite(value)) return '0';
  if (Number.isInteger(value)) return String(value);
  return Number(value.toFixed(2)).toString();
}

/**
 * Format a Kubernetes Quantity string according to the configured semantic value_format & unit.
 */
export function formatExtendedQuantity(
  raw: string | undefined,
  format: ExtendedResourceValueFormat,
  unit?: string,
): string {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) return '0';
  const parsed = parseK8sQuantity(trimmed);
  if (parsed === null) return trimmed;
  switch (format) {
    case 'bytes':
      return formatBytes(parsed);
    case 'mib':
      if (parsed >= 1024) {
        const gib = parsed / 1024;
        return `${Number(gib.toFixed(gib >= 10 ? 1 : 2))} GiB`;
      }
      return `${formatNumberCompact(parsed)} MiB`;
    case 'percent':
      return `${formatNumberCompact(parsed)}%`;
    case 'bandwidth':
      return trimmed;
    case 'raw':
      return unit ? `${trimmed} ${unit}` : trimmed;
    case 'count':
    default: {
      const compact = formatNumberCompact(parsed);
      return unit && unit !== 'Card' && unit !== 'Port' && unit !== 'Dev' && unit !== 'Slice' && unit !== 'Chip' && unit !== 'Core' && unit !== 'VF' && unit !== 'Vol' && unit !== 'Chan' && unit !== 'vGPU' && unit !== 'IP' && unit !== 'ENI'
        ? `${compact} ${unit}`
        : compact;
    }
  }
}

export function isSmallDiscreteCount(totalRaw: string | undefined, maxSlots = 16): { discrete: boolean; total: number } {
  const total = parseK8sQuantity(totalRaw);
  if (total === null || total <= 0 || !Number.isInteger(total) || total > maxSlots) {
    return { discrete: false, total: total ?? 0 };
  }
  return { discrete: true, total };
}
