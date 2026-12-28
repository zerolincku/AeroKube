import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ArrowRight, ArrowRightLeft, ChevronDown, ChevronRight, Clock, HelpCircle, Layers, List } from 'lucide-react';
import {
  k8sResourcesApi,
  type HTTPRouteBackendInfo,
  type HTTPRouteDetail,
  type HTTPRouteFilterInfo,
  type HTTPRouteMatchInfo,
  type HTTPRouteRuleInfo,
  type TopologyNode,
} from '@/api/modules/k8sResources';
import { TopologyDialog } from '@/components/k8s/K8sPrimitives';
import { WorkloadTopologyGraph } from '@/components/resource-actions/WorkloadTopologyGraph';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';

interface GroupedRuleEntry {
  match: HTTPRouteMatchInfo;
  filters: HTTPRouteFilterInfo[];
  legacyFilters: string[];
}

export interface GroupedHTTPRouteRule {
  key: string;
  index: number;
  rules: HTTPRouteRuleInfo[];
  matches: HTTPRouteMatchInfo[];
  entries: GroupedRuleEntry[];
  hasDistinctFilters: boolean;
  filters: HTTPRouteFilterInfo[];
  filterTypes: string[];
  legacyFilters: string[];
  timeouts: string;
  backends: HTTPRouteBackendInfo[];
  prefixCount: number;
  exactCount: number;
  regexCount: number;
}

const WEIGHT_BAR_COLORS = [
  'bg-indigo-500',
  'bg-emerald-500',
  'bg-amber-500',
  'bg-sky-500',
  'bg-violet-500',
];

function backendSignature(backends: HTTPRouteBackendInfo[]): string {
  return backends
    .map((b) => `${b.kind || 'Service'}/${b.namespace}/${b.name}:${b.port}@${b.weight}`)
    .sort()
    .join('|');
}

function ruleFilterTypes(rule: HTTPRouteRuleInfo): string[] {
  const types = (rule.filter_items ?? []).map((f) => f.type).filter(Boolean);
  if (types.length === 0 && rule.filters?.length) {
    return rule.filters.map((raw) => raw.split('(')[0] || raw).sort();
  }
  return [...types].sort();
}

function filterTypeSignature(rule: HTTPRouteRuleInfo): string {
  const parts = ruleFilterTypes(rule);
  if (rule.timeouts) parts.push(`timeout:${rule.timeouts}`);
  return parts.join('|');
}

function filterDetailKey(filters: HTTPRouteFilterInfo[], legacyFilters: string[]): string {
  if (filters.length > 0) return filters.map((f) => `${f.type}:${f.detail ?? ''}`).join('|');
  return legacyFilters.join('|');
}

function parseLegacyMatch(raw: string): HTTPRouteMatchInfo {
  const trimmed = raw.trim();
  const methodMatch = /^(GET|POST|PUT|DELETE|PATCH|HEAD|OPTIONS)\s+(.+)$/.exec(trimmed);
  const method = methodMatch?.[1];
  const rest = methodMatch?.[2] ?? trimmed;
  const typeMatch = /^(.*)\((Exact|RegularExpression|PathPrefix)\)$/.exec(rest);
  if (typeMatch) {
    return { path: typeMatch[1] || '/', path_type: typeMatch[2], method };
  }
  return { path: rest || '/', path_type: 'PathPrefix', method };
}

function extractMatches(rule: HTTPRouteRuleInfo): HTTPRouteMatchInfo[] {
  if (rule.match_items && rule.match_items.length > 0) return rule.match_items;
  const legacy = (rule.matches.length > 0 ? rule.matches : ['/']).map(parseLegacyMatch);
  return legacy.map((m) => ({
    ...m,
    headers: rule.headers?.length ? rule.headers : undefined,
    query_params: rule.query_params?.length ? rule.query_params : undefined,
  }));
}

function groupHTTPRouteRules(rules: HTTPRouteRuleInfo[]): GroupedHTTPRouteRule[] {
  const order: string[] = [];
  const map = new Map<string, GroupedHTTPRouteRule>();

  for (const rule of rules) {
    const key = `${backendSignature(rule.backends)}#${filterTypeSignature(rule)}`;
    let grp = map.get(key);
    if (!grp) {
      grp = {
        key,
        index: order.length + 1,
        rules: [],
        matches: [],
        entries: [],
        hasDistinctFilters: false,
        filters: rule.filter_items ?? [],
        filterTypes: Array.from(new Set(ruleFilterTypes(rule))),
        legacyFilters: rule.filters ?? [],
        timeouts: rule.timeouts ?? '',
        backends: rule.backends,
        prefixCount: 0,
        exactCount: 0,
        regexCount: 0,
      };
      map.set(key, grp);
      order.push(key);
    }
    grp.rules.push(rule);
    const items = extractMatches(rule);
    const rFilters = rule.filter_items ?? [];
    const rLegacy = rule.filters ?? [];
    for (const m of items) {
      grp.matches.push(m);
      grp.entries.push({ match: m, filters: rFilters, legacyFilters: rLegacy });
      if (m.path_type === 'Exact') grp.exactCount++;
      else if (m.path_type === 'RegularExpression') grp.regexCount++;
      else grp.prefixCount++;
    }
  }

  return order.map((k) => {
    const grp = map.get(k)!;
    const distinct = new Set(grp.entries.map((e) => filterDetailKey(e.filters, e.legacyFilters)));
    grp.hasDistinctFilters = distinct.size > 1;
    return grp;
  });
}

function calcWeightPct(backends: HTTPRouteBackendInfo[], target: HTTPRouteBackendInfo): number {
  const total = backends.reduce((sum, b) => sum + (b.weight > 0 ? b.weight : 0), 0);
  if (total <= 0 || target.weight <= 0) return 0;
  return Math.round((target.weight / total) * 1000) / 10;
}

function countUniqueBackends(rules: HTTPRouteRuleInfo[]): HTTPRouteBackendInfo[] {
  const seen = new Set<string>();
  const out: HTTPRouteBackendInfo[] = [];
  for (const r of rules) {
    for (const b of r.backends) {
      const k = `${b.kind || 'Service'}/${b.namespace}/${b.name}:${b.port}`;
      if (!seen.has(k) && b.name) {
        seen.add(k);
        out.push(b);
      }
    }
  }
  return out;
}

function MatchTypeTag({ pathType }: { pathType?: string }) {
  if (pathType === 'Exact') {
    return (
      <span className="shrink-0 rounded bg-sky-500/12 px-1.5 py-0.5 font-mono text-[9.5px] font-semibold uppercase tracking-wide text-sky-700 dark:text-sky-300">
        Exact
      </span>
    );
  }
  if (pathType === 'RegularExpression') {
    return (
      <span className="shrink-0 rounded bg-violet-500/12 px-1.5 py-0.5 font-mono text-[9.5px] font-semibold uppercase tracking-wide text-violet-700 dark:text-violet-300">
        Regex
      </span>
    );
  }
  return (
    <span className="shrink-0 rounded bg-emerald-500/12 px-1.5 py-0.5 font-mono text-[9.5px] font-semibold uppercase tracking-wide text-emerald-700 dark:text-emerald-300">
      Prefix
    </span>
  );
}

function FilterBadges({
  filters,
  legacyFilters,
  timeouts,
}: {
  filters: HTTPRouteFilterInfo[];
  legacyFilters: string[];
  timeouts?: string;
}) {
  const { t } = useTranslation();
  const items = filters.length > 0
    ? filters
    : legacyFilters.map((raw) => ({ type: raw, detail: '' }));

  if (items.length === 0 && !timeouts) return null;
  const hasZeroTimeout = Boolean(timeouts && /(?:^|=|\s)0s(?:$|,|\s)/.test(timeouts));
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {items.map((f, idx) => {
        const tone = f.type === 'URLRewrite'
          ? 'border-amber-500/30 bg-amber-500/10 text-amber-800 dark:text-amber-200'
          : f.type === 'RequestRedirect'
            ? 'border-sky-500/30 bg-sky-500/10 text-sky-800 dark:text-sky-200'
            : f.type === 'RequestMirror'
              ? 'border-violet-500/30 bg-violet-500/10 text-violet-800 dark:text-violet-200'
              : 'border-border bg-muted/60 text-foreground';
        return (
          <span key={`${f.type}-${idx}`} className={`inline-flex max-w-full items-center gap-1 rounded border px-1.5 py-0.5 font-mono text-[10.5px] ${tone}`}>
            <ArrowRightLeft className="h-2.5 w-2.5 shrink-0 opacity-75" />
            <span className="font-semibold">{f.type}</span>
            {f.detail && <span className="truncate opacity-85">{f.detail}</span>}
          </span>
        );
      })}
      {timeouts && (
        <TooltipProvider delayDuration={150}>
          <Tooltip>
            <TooltipTrigger asChild>
              <span
                tabIndex={0}
                className="inline-flex cursor-help items-center gap-1 rounded border border-border bg-muted/40 px-1.5 py-0.5 font-mono text-[10.5px] text-muted-foreground outline-none focus-visible:ring-1 focus-visible:ring-ring"
              >
                <Clock className="h-2.5 w-2.5 shrink-0" />
                <span>{timeouts}</span>
                <HelpCircle className="h-3 w-3 shrink-0 opacity-70" />
              </span>
            </TooltipTrigger>
            <TooltipContent side="top" align="start" className="max-w-xs space-y-1 leading-relaxed">
              <p>
                {t('k8sResources.gatewayApi.timeoutTooltipBase', {
                  defaultValue: 'req: overall request timeout from client to gateway. backend: single backend request timeout.',
                })}
              </p>
              {hasZeroTimeout && (
                <p className="opacity-90">
                  {t('k8sResources.gatewayApi.timeoutTooltipZero', {
                    defaultValue: 'In Gateway API, 0s disables the timeout (no time limit), which is recommended for long LLM inference or streaming responses.',
                  })}
                </p>
              )}
            </TooltipContent>
          </Tooltip>
        </TooltipProvider>
      )}
    </div>
  );
}

function MatchChip({ m, inlineFilters }: { m: HTTPRouteMatchInfo; inlineFilters?: HTTPRouteFilterInfo[] }) {
  const details = (inlineFilters ?? []).map((f) => f.detail || f.type).filter(Boolean);
  return (
    <div className="flex flex-wrap items-center gap-1.5 rounded border border-border/70 bg-background px-2 py-1 text-[11px]">
      <MatchTypeTag pathType={m.path_type} />
      {m.method && (
        <span className="shrink-0 rounded bg-muted px-1.5 py-0.5 font-mono text-[9.5px] font-semibold text-foreground">
          {m.method}
        </span>
      )}
      <span className="break-all font-mono text-foreground">{m.path || '/'}</span>
      {details.length > 0 && (
        <span className="inline-flex items-center gap-1 rounded border border-amber-500/25 bg-amber-500/10 px-1.5 py-0.5 font-mono text-[9.5px] text-amber-800 dark:text-amber-200">
          <ArrowRight className="h-2.5 w-2.5 shrink-0 opacity-75" />
          <span className="truncate">{details.join(', ')}</span>
        </span>
      )}
      {m.headers?.map((h) => (
        <Badge key={`h-${h}`} variant="outline" className="font-mono text-[9.5px] font-normal text-muted-foreground">
          H: {h}
        </Badge>
      ))}
      {m.query_params?.map((q) => (
        <Badge key={`q-${q}`} variant="outline" className="font-mono text-[9.5px] font-normal text-muted-foreground">
          Q: {q}
        </Badge>
      ))}
    </div>
  );
}

function BackendTargets({
  backends,
  routeNamespace,
  onJumpService,
}: {
  backends: HTTPRouteBackendInfo[];
  routeNamespace: string;
  onJumpService: (ns: string, name: string) => void;
}) {
  if (backends.length === 0) return <span className="text-xs text-muted-foreground">—</span>;
  const showBar = backends.length > 1;
  return (
    <div className="space-y-1.5">
      {showBar && (
        <div className="flex h-1.5 w-full overflow-hidden rounded-full bg-muted">
          {backends.map((b, i) => {
            const pct = calcWeightPct(backends, b);
            return (
              <div
                key={`${b.name}-bar-${i}`}
                className={WEIGHT_BAR_COLORS[i % WEIGHT_BAR_COLORS.length]}
                style={{ width: `${pct}%` }}
                title={`${b.name}: ${pct}%`}
              />
            );
          })}
        </div>
      )}
      <div className="flex flex-wrap items-center gap-1.5">
        {backends.map((b, idx) => {
          const pct = calcWeightPct(backends, b);
          const ns = b.namespace || routeNamespace;
          const isSvc = b.kind === 'Service' || !b.kind;
          const dotCls = WEIGHT_BAR_COLORS[idx % WEIGHT_BAR_COLORS.length];
          const text = `${b.namespace && b.namespace !== routeNamespace ? `${b.namespace}/` : ''}${b.name}${b.port ? `:${b.port}` : ''}`;
          return isSvc ? (
            <button
              key={`${b.namespace}/${b.name}-${idx}`}
              type="button"
              onClick={() => onJumpService(ns, b.name)}
              className="inline-flex max-w-full cursor-pointer items-center gap-1.5 rounded border border-border bg-muted/40 px-2 py-0.5 font-mono text-[11px] text-primary transition-colors hover:border-primary hover:bg-muted"
            >
              {showBar && <span className={`h-2 w-2 shrink-0 rounded-full ${dotCls}`} />}
              <span className="truncate">{text}</span>
              <span className="shrink-0 text-[10px] text-muted-foreground">{pct}%</span>
            </button>
          ) : (
            <Badge key={`${b.name}-${idx}`} variant="outline" className="gap-1 font-mono text-[11px]">
              <span>{b.kind}:{text}</span>
              <span className="text-[10px] text-muted-foreground">{pct}%</span>
            </Badge>
          );
        })}
      </div>
    </div>
  );
}

function MatchTypeCounts({ prefixCount, exactCount, regexCount }: { prefixCount: number; exactCount: number; regexCount: number }) {
  return (
    <div className="flex flex-wrap items-center gap-1">
      {prefixCount > 0 && (
        <Badge variant="secondary" className="font-mono text-[10px] font-normal text-emerald-700 dark:text-emerald-300">
          {prefixCount} Prefix
        </Badge>
      )}
      {exactCount > 0 && (
        <Badge variant="secondary" className="font-mono text-[10px] font-normal text-sky-700 dark:text-sky-300">
          {exactCount} Exact
        </Badge>
      )}
      {regexCount > 0 && (
        <Badge variant="secondary" className="font-mono text-[10px] font-normal text-violet-700 dark:text-violet-300">
          {regexCount} Regex
        </Badge>
      )}
    </div>
  );
}

function GroupMatchesBody({
  group,
  namespace,
  onJumpService,
  maxVisible = 8,
}: {
  group: GroupedHTTPRouteRule;
  namespace: string;
  onJumpService: (ns: string, name: string) => void;
  maxVisible?: number;
}) {
  const { t } = useTranslation();
  const [expanded, setExpanded] = useState(false);
  const showAll = expanded || group.entries.length <= maxVisible;
  const visibleEntries = showAll ? group.entries : group.entries.slice(0, Math.max(4, maxVisible - 2));

  return (
    <div className="space-y-2.5">
      <div className="space-y-1.5">
        <div className="flex flex-wrap gap-1.5">
          {visibleEntries.map((entry, idx) => (
            <MatchChip
              key={`${entry.match.method ?? ''}-${entry.match.path}-${idx}`}
              m={entry.match}
              inlineFilters={group.hasDistinctFilters ? entry.filters : undefined}
            />
          ))}
        </div>
        {!showAll && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="h-6 px-2 text-[11px] text-primary"
            onClick={() => setExpanded(true)}
          >
            {t('k8sResources.gatewayApi.showAllMatches', {
              defaultValue: 'Show all {{count}} matches',
              count: group.entries.length,
            })}
          </Button>
        )}
      </div>
      {group.hasDistinctFilters ? (
        group.timeouts && <FilterBadges filters={[]} legacyFilters={[]} timeouts={group.timeouts} />
      ) : (
        <FilterBadges filters={group.filters} legacyFilters={group.legacyFilters} timeouts={group.timeouts} />
      )}
      <BackendTargets backends={group.backends} routeNamespace={namespace} onJumpService={onJumpService} />
    </div>
  );
}

export function HTTPRouteRulesView({
  rules,
  namespace,
  onJumpService,
}: {
  rules: HTTPRouteRuleInfo[];
  namespace: string;
  onJumpService: (ns: string, name: string) => void;
}) {
  const { t } = useTranslation();
  const [mode, setMode] = useState<'grouped' | 'flat'>('grouped');
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set());

  const groups = useMemo(() => groupHTTPRouteRules(rules), [rules]);
  const uniqueBackends = useMemo(() => countUniqueBackends(rules), [rules]);

  const toggleCollapsed = (key: string) => {
    setCollapsed((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  };

  if (rules.length === 0) {
    return <p className="rounded-lg border py-4 text-center text-xs text-muted-foreground">—</p>;
  }

  return (
    <div className="space-y-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <span className="font-semibold text-muted-foreground">
            {t('k8sResources.ingressColumns.rules')} ({rules.length})
          </span>
          <Badge variant="outline" className="font-mono text-[10px] font-normal">
            {t('k8sResources.gatewayApi.ruleSummary', {
              defaultValue: '{{groups}} group(s) · {{backends}} backend(s)',
              groups: groups.length,
              backends: uniqueBackends.length,
            })}
          </Badge>
        </div>
        <div className="inline-flex rounded-md border bg-muted/40 p-0.5 text-[11px]">
          <button
            type="button"
            onClick={() => setMode('grouped')}
            className={`inline-flex cursor-pointer items-center gap-1 rounded px-2 py-0.5 font-medium transition-colors ${mode === 'grouped' ? 'bg-background text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}`}
          >
            <Layers className="h-3 w-3" />
            {t('k8sResources.gatewayApi.viewGrouped', { defaultValue: 'Grouped' })}
          </button>
          <button
            type="button"
            onClick={() => setMode('flat')}
            className={`inline-flex cursor-pointer items-center gap-1 rounded px-2 py-0.5 font-medium transition-colors ${mode === 'flat' ? 'bg-background text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}`}
          >
            <List className="h-3 w-3" />
            {t('k8sResources.gatewayApi.viewFlat', { defaultValue: 'Flat' })}
          </button>
        </div>
      </div>

      {mode === 'grouped' ? (
        <div className="space-y-2">
          {groups.map((grp) => {
            const isCollapsed = collapsed.has(grp.key);
            return (
              <div key={grp.key} className="overflow-hidden rounded-lg border bg-card text-xs">
                <button
                  type="button"
                  onClick={() => toggleCollapsed(grp.key)}
                  className="flex w-full cursor-pointer flex-wrap items-center justify-between gap-2 bg-muted/25 px-3 py-2 text-left transition-colors hover:bg-muted/40"
                >
                  <div className="flex min-w-0 flex-wrap items-center gap-2">
                    {isCollapsed ? <ChevronRight className="h-3.5 w-3.5 shrink-0 text-muted-foreground" /> : <ChevronDown className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />}
                    <span className="font-mono text-[11px] font-semibold text-foreground">
                      #{grp.index}
                    </span>
                    <MatchTypeCounts prefixCount={grp.prefixCount} exactCount={grp.exactCount} regexCount={grp.regexCount} />
                    {grp.filterTypes.length > 0 && (
                      <Badge variant="outline" className="border-amber-500/30 font-mono text-[10px] font-normal text-amber-700 dark:text-amber-300">
                        {grp.filterTypes[0]}
                        {grp.filterTypes.length > 1 ? ` +${grp.filterTypes.length - 1}` : ''}
                      </Badge>
                    )}
                  </div>
                  <span className="font-mono text-[11px] text-muted-foreground">
                    {grp.backends.length > 0
                      ? grp.backends.map((b) => `${b.name}${b.port ? `:${b.port}` : ''}`).join(', ')
                      : t('k8sResources.gatewayApi.noBackend', { defaultValue: 'Redirect / None' })}
                  </span>
                </button>
                {!isCollapsed && (
                  <div className="border-t px-3 py-2.5">
                    <GroupMatchesBody group={grp} namespace={namespace} onJumpService={onJumpService} />
                  </div>
                )}
              </div>
            );
          })}
        </div>
      ) : (
        <div className="divide-y rounded-lg border bg-card text-xs">
          {rules.map((r, idx) => {
            const matches = extractMatches(r);
            return (
              <div key={idx} className="space-y-2 px-3 py-2.5">
                <div className="flex items-start gap-2">
                  <span className="mt-1 shrink-0 font-mono text-[10px] font-semibold text-muted-foreground">#{idx + 1}</span>
                  <div className="flex min-w-0 flex-1 flex-wrap gap-1.5">
                    {matches.map((m, mi) => <MatchChip key={`${m.path}-${mi}`} m={m} />)}
                  </div>
                </div>
                <div className="pl-5">
                  <FilterBadges filters={r.filter_items ?? []} legacyFilters={r.filters ?? []} timeouts={r.timeouts} />
                </div>
                <div className="pl-5">
                  <BackendTargets backends={r.backends} routeNamespace={namespace} onJumpService={onJumpService} />
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

export function HTTPRouteRulesCell({
  rules,
  namespace,
  onJumpService,
}: {
  rules: HTTPRouteRuleInfo[];
  namespace: string;
  onJumpService: (ns: string, name: string) => void;
}) {
  const { t } = useTranslation();
  const uniqueBackends = useMemo(() => countUniqueBackends(rules), [rules]);
  const groups = useMemo(() => groupHTTPRouteRules(rules), [rules]);
  const hasRewrite = rules.some((r) => (r.filter_items ?? []).some((f) => f.type === 'URLRewrite') || (r.filters ?? []).some((f) => f.startsWith('URLRewrite')));

  if (rules.length === 0) return <span className="text-xs text-muted-foreground">—</span>;
  const firstSvc = uniqueBackends[0];
  const moreBackends = uniqueBackends.length - 1;

  return (
    <div className="flex min-w-0 flex-col gap-1">
      <div className="flex flex-wrap items-center gap-1">
        <Popover>
          <PopoverTrigger asChild>
            <button
              type="button"
              className="cursor-pointer rounded bg-secondary px-1.5 py-0.5 font-mono text-[10px] font-medium text-secondary-foreground transition-colors hover:bg-secondary/80"
            >
              {t('k8sResources.gatewayApi.compactRuleBadge', {
                defaultValue: '{{rules}} rules · {{backends}} svc',
                rules: rules.length,
                backends: uniqueBackends.length,
              })}
            </button>
          </PopoverTrigger>
          <PopoverContent align="start" className="w-[440px] max-w-[90vw] space-y-2.5 p-3">
            <div className="text-xs font-semibold text-foreground">
              {t('k8sResources.ingressColumns.rules')} ({rules.length})
            </div>
            <div className="max-h-72 space-y-2 overflow-y-auto pr-1">
              {groups.map((grp) => (
                <div key={grp.key} className="space-y-1.5 rounded-md border bg-muted/20 p-2 text-[11px]">
                  <div className="flex flex-wrap items-center justify-between gap-1.5">
                    <MatchTypeCounts prefixCount={grp.prefixCount} exactCount={grp.exactCount} regexCount={grp.regexCount} />
                    <span className="font-mono text-[10px] text-muted-foreground">
                      {grp.backends.map((b) => `${b.name}${b.port ? `:${b.port}` : ''}`).join(', ') || '—'}
                    </span>
                  </div>
                  <div className="flex flex-wrap gap-1">
                    {grp.matches.slice(0, 6).map((m, i) => (
                      <span key={i} className="max-w-full truncate rounded border bg-background px-1.5 py-0.5 font-mono text-[10px]" title={m.path}>
                        {m.method ? `${m.method} ` : ''}{m.path}
                      </span>
                    ))}
                    {grp.matches.length > 6 && (
                      <span className="px-1 font-mono text-[10px] text-muted-foreground">+{grp.matches.length - 6}</span>
                    )}
                  </div>
                  {grp.filterTypes.length > 0 && (
                    <Badge variant="outline" className="border-amber-500/30 px-1.5 py-0 font-mono text-[10px] font-normal text-amber-700 dark:text-amber-300">
                      {grp.filterTypes.join(', ')}
                    </Badge>
                  )}
                </div>
              ))}
            </div>
          </PopoverContent>
        </Popover>
        {hasRewrite && (
          <Badge variant="outline" className="border-amber-500/30 px-1 py-0 font-mono text-[9.5px] font-normal text-amber-700 dark:text-amber-300">
            Rewrite
          </Badge>
        )}
      </div>
      {firstSvc && (
        <div className="flex min-w-0 items-center gap-1">
          {firstSvc.kind === 'Service' || !firstSvc.kind ? (
            <button
              type="button"
              onClick={() => onJumpService(firstSvc.namespace || namespace, firstSvc.name)}
              className="max-w-full cursor-pointer truncate rounded border bg-muted/40 px-1.5 py-0.5 font-mono text-[10px] text-primary hover:border-primary hover:bg-muted"
              title={`${firstSvc.namespace || namespace}/${firstSvc.name}${firstSvc.port ? `:${firstSvc.port}` : ''}`}
            >
              {firstSvc.name}{firstSvc.port ? `:${firstSvc.port}` : ''}
            </button>
          ) : (
            <span className="max-w-full truncate rounded border px-1.5 py-0.5 font-mono text-[10px]">{firstSvc.name}</span>
          )}
          {moreBackends > 0 && (
            <span className="shrink-0 font-mono text-[10px] text-muted-foreground">+{moreBackends}</span>
          )}
        </div>
      )}
    </div>
  );
}

export function HTTPRouteTopologyDialog({
  open,
  clusterId,
  namespace,
  name,
  initialDetail,
  onClose,
  onJumpService,
}: {
  open: boolean;
  clusterId: string;
  namespace: string;
  name: string;
  initialDetail?: HTTPRouteDetail | null;
  onClose: () => void;
  onJumpService: (ns: string, name: string) => void;
}) {
  const { t } = useTranslation();
  const [loadedDetail, setLoadedDetail] = useState<{ key: string; detail: HTTPRouteDetail } | null>(null);
  const [selectedRuleGroupIdx, setSelectedRuleGroupIdx] = useState<number | null>(null);
  const ruleSheetRef = useRef<HTMLDivElement | null>(null);
  const targetKey = `${clusterId}:${namespace}:${name}`;

  const matchedInitial = initialDetail && initialDetail.namespace === namespace && initialDetail.name === name
    ? initialDetail
    : null;
  const detail = matchedInitial ?? (loadedDetail?.key === targetKey ? loadedDetail.detail : null);

  useEffect(() => {
    if (!open || !clusterId || !namespace || !name || matchedInitial) return;
    let active = true;
    k8sResourcesApi.getHTTPRoute(clusterId, namespace, name)
      .then((res) => { if (active) setLoadedDetail({ key: targetKey, detail: res }); })
      .catch(() => { /* rule inspection falls back gracefully if detail fetch fails */ });
    return () => { active = false; };
  }, [open, clusterId, namespace, name, matchedInitial, targetKey]);

  const groups = useMemo(() => groupHTTPRouteRules(detail?.rules ?? []), [detail?.rules]);
  const selectedGroup = selectedRuleGroupIdx !== null ? groups[selectedRuleGroupIdx] ?? null : null;

  const layerLabels = useMemo<Record<number, string>>(() => ({
    0: t('k8sResources.gatewayApi.topologyLayers.gatewayClass', { defaultValue: 'GatewayClass' }),
    1: t('k8sResources.gatewayApi.topologyLayers.gateway', { defaultValue: 'Gateway' }),
    2: 'HTTPRoute',
    3: t('k8sResources.gatewayApi.topologyLayers.ruleGroup', { defaultValue: 'Rule / Grant' }),
    4: t('k8sResources.gatewayApi.topologyLayers.service', { defaultValue: 'Backend Service' }),
    5: t('k8sResources.gatewayApi.topologyLayers.workload', { defaultValue: 'Workload' }),
    6: 'Pod',
  }), [t]);

  return (
    <TopologyDialog
      open={open}
      clusterId={clusterId}
      namespace={namespace}
      titleSuffix={`HTTPRoute / ${name}`}
      customLoader={() => k8sResourcesApi.getHTTPRouteTopology(clusterId, namespace, name)}
      customLoaderKey={`httproute:${targetKey}`}
      layerLabels={layerLabels}
      showEdgeLabelsAlways
      onInspectCustomNode={(node: TopologyNode) => {
        if (node.kind !== 'RouteRule') return false;
        const m = /\/g(\d+)$/.exec(node.id);
        if (!m) return false;
        const idx = Number(m[1]) - 1;
        if (Number.isNaN(idx) || idx < 0) return false;
        setSelectedRuleGroupIdx(idx);
        return true;
      }}
      onClose={() => { setSelectedRuleGroupIdx(null); onClose(); }}
    >
      <Sheet
        open={selectedRuleGroupIdx !== null}
        onOpenChange={(o) => { if (!o) setSelectedRuleGroupIdx(null); }}
      >
        <SheetContent
          ref={ruleSheetRef}
          tabIndex={-1}
          className="w-full overflow-y-auto outline-none sm:max-w-xl"
          onOpenAutoFocus={(e) => {
            e.preventDefault();
            ruleSheetRef.current?.focus();
          }}
        >
          <SheetHeader className="space-y-2 pr-8">
            <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
              <span>
                {t('k8sResources.gatewayApi.ruleGroupDetail', {
                  defaultValue: 'Rule Group #{{index}}',
                  index: (selectedRuleGroupIdx ?? 0) + 1,
                })}
              </span>
              {selectedGroup && (
                <MatchTypeCounts
                  prefixCount={selectedGroup.prefixCount}
                  exactCount={selectedGroup.exactCount}
                  regexCount={selectedGroup.regexCount}
                />
              )}
            </SheetTitle>
            <SheetDescription className="font-mono text-xs">
              HTTPRoute / {namespace}/{name}
            </SheetDescription>
          </SheetHeader>
          <div className="mt-4">
            {selectedGroup ? (
              <GroupMatchesBody
                group={selectedGroup}
                namespace={namespace}
                onJumpService={(ns, svcName) => { setSelectedRuleGroupIdx(null); onClose(); onJumpService(ns, svcName); }}
                maxVisible={50}
              />
            ) : (
              <p className="py-8 text-center text-xs text-muted-foreground">{t('rbac.loading')}</p>
            )}
          </div>
        </SheetContent>
      </Sheet>
    </TopologyDialog>
  );
}

export function GatewayGlobalTopologyView({
  clusterId,
  namespace,
  refreshNonce,
}: {
  clusterId: string;
  namespace: string;
  refreshNonce: number;
}) {
  const { t } = useTranslation();
  const layerLabels = useMemo<Record<number, string>>(() => ({
    0: t('k8sResources.gatewayApi.topologyLayers.gatewayClass', { defaultValue: 'GatewayClass' }),
    1: t('k8sResources.gatewayApi.topologyLayers.gateway', { defaultValue: 'Gateway' }),
    2: t('k8sResources.gatewayApi.topologyLayers.route', { defaultValue: 'Route' }),
    3: t('k8sResources.gatewayApi.topologyLayers.service', { defaultValue: 'Backend Service' }),
  }), [t]);

  return (
    <div className="p-4">
      <WorkloadTopologyGraph
        clusterId={clusterId}
        namespace={namespace === '_all' ? '' : namespace}
        customLoader={() => k8sResourcesApi.getGatewayAPITopology(clusterId, namespace)}
        customLoaderKey={`gateway-global:${clusterId}:${namespace}:${refreshNonce}`}
        layerLabels={layerLabels}
        showEdgeLabelsAlways
      />
    </div>
  );
}
