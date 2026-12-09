import { Boxes, KeyRound, Network, Server, Shield, Sparkles, type LucideIcon } from 'lucide-react';
import type { Entry } from '@/api/modules/rbac';

export type PermDomain = {
  id: string;
  zh: string;
  en: string;
  icon: LucideIcon;
  match: (code: string) => boolean;
};

export const PERM_DOMAINS: PermDomain[] = [
  { id: 'infra', zh: '容器基础设施', en: 'Container Infrastructure', icon: Server, match: (c) => /^(clusters|namespaces|nodes)\./.test(c) },
  { id: 'workloads', zh: '工作负载与容器', en: 'Workloads & Pods', icon: Boxes, match: (c) => /^(workloads|pods)\./.test(c) },
  { id: 'resources', zh: '网络、配置与存储', en: 'Network, Config & Storage', icon: Network, match: (c) => c.startsWith('resources.') },
  { id: 'ai', zh: 'AI 运维助手', en: 'AI Operations Assistant', icon: Sparkles, match: (c) => c.startsWith('ai.') },
  { id: 'rbac', zh: '访问控制（RBAC）', en: 'Access Control (RBAC)', icon: Shield, match: (c) => c.startsWith('rbac.') },
];

export const FALLBACK_DOMAIN: PermDomain = {
  id: 'other', zh: '其他自定义权限', en: 'Custom Permissions', icon: KeyRound, match: () => true,
};

export const HIGH_RISK_CODES = new Set(['nodes.ssh', 'pods.exec', 'resources.secrets.read', 'resources.secrets.write']);

export function resolvePermissionDomain(code: string): PermDomain {
  return PERM_DOMAINS.find((d) => d.match(code)) ?? FALLBACK_DOMAIN;
}

export function isHighRiskPermission(code: string): boolean {
  return HIGH_RISK_CODES.has(code);
}

export function isStandardReadPermission(entry: Entry): boolean {
  return entry.enabled && entry.code.endsWith('.read') && !HIGH_RISK_CODES.has(entry.code);
}

export function getPermissionTag(code: string, isZh: boolean): { label: string; className: string } | null {
  if (HIGH_RISK_CODES.has(code)) {
    return {
      label: isZh ? '高危' : 'High Risk',
      className: 'border-rose-500/30 bg-rose-500/10 text-rose-700 dark:text-rose-300',
    };
  }
  if (code.endsWith('.write')) {
    return {
      label: isZh ? '管理' : 'Write',
      className: 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300',
    };
  }
  if (code.endsWith('.read')) {
    return {
      label: isZh ? '只读' : 'Read',
      className: 'border-sky-500/30 bg-sky-500/10 text-sky-700 dark:text-sky-300',
    };
  }
  if (code.endsWith('.use')) {
    return {
      label: isZh ? '使用' : 'Use',
      className: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
    };
  }
  return null;
}

export function groupPermissionsByDomain(entries: Entry[]): { domain: PermDomain; items: Entry[] }[] {
  const buckets = new Map<string, { domain: PermDomain; items: Entry[] }>();
  for (const entry of entries) {
    const domain = resolvePermissionDomain(entry.code);
    const bucket = buckets.get(domain.id) ?? { domain, items: [] };
    bucket.items.push(entry);
    buckets.set(domain.id, bucket);
  }
  const order = [...PERM_DOMAINS.map((d) => d.id), FALLBACK_DOMAIN.id];
  const rank = (code: string) => (code.endsWith('.read') ? 0 : code.endsWith('.use') ? 1 : code.endsWith('.write') ? 2 : 3);
  return order
    .map((id) => buckets.get(id))
    .filter((b): b is { domain: PermDomain; items: Entry[] } => Boolean(b))
    .map((b) => ({
      ...b,
      items: [...b.items].sort((a, c) => {
        const pa = a.code.split('.').slice(0, -1).join('.');
        const pc = c.code.split('.').slice(0, -1).join('.');
        return pa.localeCompare(pc) || rank(a.code) - rank(c.code) || a.code.localeCompare(c.code);
      }),
    }));
}
