import { useCallback, useEffect, useRef, useState, type ReactNode, type WheelEvent } from 'react';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import {
  ArrowDown, ArrowUp, Bot, Check, CheckCircle2, ChevronDown, ChevronRight, Copy,
  Loader2, Maximize2, MessageSquarePlus, Minimize2, PanelRightClose, Pencil,
  Server, Settings, Sparkles, Square, Trash2, Wrench, XCircle,
} from 'lucide-react';
import {
  aiApi, streamAIRunEvents, type AIApproval, type AIExecutionMode, type AIMessage,
  type AIRun, type AIRunSSEEvent, type AIRuntimeInfo, type AISession, type AISessionDetail,
} from '@/api/modules/ai';
import { can } from '@/api/modules/rbac';
import { clustersApi, type Cluster } from '@/api/modules/clusters';
import { namespacesApi, type ClusterNamespace } from '@/api/modules/namespaces';
import { normalizeApiError } from '@/api/error';
import { ROUTE_PATHS } from '@/config/paths';
import { useStore } from '@/store/useStore';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';
import { cn } from '@/lib/utils';
import { AiApprovalCard } from './AiApprovalCard';
import { AiMarkdown } from './AiMarkdown';

type ToolTraceItem = {
  id: string; tool: string; title?: string; risk?: string;
  status: 'running' | 'done' | 'error'; summary?: string; text_before?: string;
};

const MODE_ORDER: Record<AIExecutionMode, number> = { read_only: 0, approval: 1, full: 2 };
const MAX_SSE_RETRIES = 3;
const SSE_RETRY_BASE_MS = 1000;
const SCROLL_BOTTOM_THRESHOLD_PX = 24;
const HEADER_BTN_CLS = 'h-7 w-7 text-muted-foreground hover:text-foreground';
const MSG_BTN_CLS = 'inline-flex h-6 w-6 items-center justify-center rounded-md transition-colors hover:bg-muted hover:text-foreground';
let nextOptimisticMsgSeq = -1;

const findLastIdx = <T,>(arr: T[], pred: (x: T) => boolean): number => {
  for (let i = arr.length - 1; i >= 0; i--) if (pred(arr[i])) return i;
  return -1;
};

const formatApprovalToastDesc = (appr: AIApproval) => {
  const raw = (appr.summary || appr.tool_name || '').trim();
  const base = raw.replace(/\s*·\s*(?:cmd|command)=.*$/i, '').replace(/\bnode=/i, '').trim() || raw;
  return base.length > 48 ? `${base.slice(0, 48)}…` : base;
};

const abortableDelay = (ms: number, signal: AbortSignal, timerRef: { current: number | null }) =>
  new Promise<void>((resolve) => {
    const clear = () => { if (timerRef.current !== null) { window.clearTimeout(timerRef.current); timerRef.current = null; } };
    const onAbort = () => { clear(); resolve(); };
    signal.addEventListener('abort', onAbort, { once: true });
    timerRef.current = window.setTimeout(() => { timerRef.current = null; signal.removeEventListener('abort', onAbort); resolve(); }, ms);
  });

function CopyMsgButton({ copied, onClick }: { copied: boolean; onClick: () => void }) {
  const { t } = useTranslation();
  const label = copied ? t('ai.copied') : t('ai.copyMessage');
  return (
    <button type="button" onClick={onClick} title={label} aria-label={label} className={MSG_BTN_CLS}>
      {copied ? <Check className="h-3.5 w-3.5 text-emerald-600" /> : <Copy className="h-3.5 w-3.5" />}
    </button>
  );
}

function ContextSelectField({ label, value, allLabel, options, onChange }: {
  label: string; value: string; allLabel: string; options: { value: string; label: string }[]; onChange: (v: string) => void;
}) {
  return (
    <div className="space-y-1.5">
      <div className="text-[11px] font-medium text-muted-foreground">{label}</div>
      <Select value={value || '__all__'} onValueChange={(v) => onChange(v === '__all__' ? '' : v)}>
        <SelectTrigger className="h-8 w-full text-xs"><SelectValue /></SelectTrigger>
        <SelectContent>
          <SelectItem value="__all__">{allLabel}</SelectItem>
          {options.map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}
        </SelectContent>
      </Select>
    </div>
  );
}

function HeaderIconBtn({ title, onClick, children, asChild }: { title: string; onClick?: () => void; children: ReactNode; asChild?: boolean }) {
  return <Button size="icon" variant="ghost" className={HEADER_BTN_CLS} title={title} onClick={onClick} asChild={asChild}>{children}</Button>;
}

function parsePersistedToolTraces(raw: unknown): ToolTraceItem[] {
  if (!Array.isArray(raw)) return [];
  return raw.reduce<ToolTraceItem[]>((acc, item, idx) => {
    if (!item || typeof item !== 'object') return acc;
    const o = item as Record<string, unknown>;
    if (typeof o.tool !== 'string' || !o.tool) return acc;
    const textBefore = typeof o.text_before === 'string' && o.text_before.trim() ? o.text_before.trim() : undefined;
    acc.push({
      id: typeof o.id === 'string' && o.id ? o.id : `persisted-${idx}`,
      tool: o.tool,
      title: typeof o.title === 'string' ? o.title : undefined,
      risk: typeof o.risk === 'string' ? o.risk : undefined,
      status: o.status === 'error' ? 'error' : 'done',
      summary: typeof o.summary === 'string' ? o.summary : undefined,
      text_before: textBefore,
    });
    return acc;
  }, []);
}

function ToolTracesBox({ traces, expanded, onToggle }: { traces: ToolTraceItem[]; expanded?: boolean; onToggle?: () => void }) {
  const { t } = useTranslation();
  const [localExpanded, setLocalExpanded] = useState(false);
  const isExpanded = expanded ?? localExpanded;
  const toggle = onToggle ?? (() => setLocalExpanded((v) => !v));
  const runningIdx = findLastIdx(traces, (tr) => tr.status === 'running');
  const runningTool = runningIdx >= 0 ? traces[runningIdx] : undefined;

  return (
    <div className="rounded-lg border bg-muted/20 text-xs">
      <button type="button" onClick={toggle} className="flex w-full items-center justify-between px-3 py-2 text-left text-muted-foreground hover:text-foreground">
        <div className="flex min-w-0 items-center gap-2">
          {runningTool ? <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-primary" /> : <Wrench className="h-3.5 w-3.5 shrink-0" />}
          <span className="truncate font-medium">{runningTool ? t('ai.toolRunning', { name: runningTool.title || runningTool.tool }) : t('ai.toolSummary', { count: traces.length })}</span>
        </div>
        {isExpanded ? <ChevronDown className="h-3.5 w-3.5 shrink-0" /> : <ChevronRight className="h-3.5 w-3.5 shrink-0" />}
      </button>
      {isExpanded && (
        <div className="space-y-1.5 border-t px-3 py-2">
          {traces.map((tr) => (
            <div key={tr.id} className="space-y-1">
              {tr.text_before && (
                <div className="border-l-2 border-primary/30 pl-2 text-[11.5px] leading-relaxed text-muted-foreground whitespace-pre-wrap break-words">
                  {tr.text_before}
                </div>
              )}
              <div className="flex items-start justify-between gap-3 text-[11.5px]">
                <div className="flex min-w-0 items-center gap-1.5">
                  {tr.status === 'running' ? <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-primary" />
                    : tr.status === 'done' ? <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-600" />
                    : <XCircle className="h-3.5 w-3.5 shrink-0 text-destructive" />}
                  <span className="truncate font-mono text-foreground/90">{tr.title || tr.tool}</span>
                </div>
                {tr.summary && <span className="max-w-56 truncate text-muted-foreground" title={tr.summary}>{tr.summary}</span>}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

export function AiAssistantRoot() {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const viewMode = useStore((s) => s.aiViewMode);
  const setViewMode = useStore((s) => s.setAiViewMode);
  const activeSessionId = useStore((s) => s.aiActiveSessionId);
  const setActiveSessionId = useStore((s) => s.setAiActiveSessionId);
  const selectedMode = useStore((s) => s.aiSelectedMode);
  const setSelectedMode = useStore((s) => s.setAiSelectedMode);
  const pendingLaunch = useStore((s) => s.aiPendingLaunch);
  const clearPendingLaunch = useStore((s) => s.clearAiPendingLaunch);
  const activeClusterId = useStore((s) => s.activeClusterId);
  const activeNamespace = useStore((s) => s.activeNamespace);

  const canUseAI = can(identity, 'ai.use');
  const canConfigAI = can(identity, 'ai.config.write');

  const [runtime, setRuntime] = useState<AIRuntimeInfo | null>(null);
  const [sessions, setSessions] = useState<AISession[]>([]);
  const [messages, setMessages] = useState<AIMessage[]>([]);
  const [approvals, setApprovals] = useState<AIApproval[]>([]);
  const [input, setInput] = useState('');
  const [clusters, setClusters] = useState<Cluster[]>([]);
  const [namespaces, setNamespaces] = useState<ClusterNamespace[]>([]);
  const [selectedClusterId, setSelectedClusterId] = useState(activeClusterId || '');
  const [selectedNamespace, setSelectedNamespace] = useState(() => (!activeNamespace || activeNamespace === '_all' || activeNamespace === '__all__' ? '' : activeNamespace));
  const [contextOpen, setContextOpen] = useState(false);

  const [activeRunId, setActiveRunId] = useState<string | null>(null);
  const [isStreaming, setIsStreaming] = useState(false);
  const [streamingText, setStreamingText] = useState('');
  const [toolTraces, setToolTraces] = useState<ToolTraceItem[]>([]);
  const [toolsExpanded, setToolsExpanded] = useState(true);
  const [copiedMsgId, setCopiedMsgId] = useState<number | null>(null);
  const [showScrollToBottom, setShowScrollToBottom] = useState(false);
  const [sending, setSending] = useState(false);

  const viewModeRef = useRef(viewMode);
  useEffect(() => { viewModeRef.current = viewMode; }, [viewMode]);

  const skipNextFetchSessionRef = useRef<string | null>(null);
  const abortRef = useRef<AbortController | null>(null);
  const sendingRef = useRef(false);
  const isComposingRef = useRef(false);
  const compositionEndAtRef = useRef(0);
  const subscribedSessionIdRef = useRef<string | null>(null);
  const autoAttachedRunIdRef = useRef<string | null>(null);
  const pendingTurnTextRef = useRef('');
  const lastSeqRef = useRef(0);
  const reconnectTimerRef = useRef<number | null>(null);
  const scrollContainerRef = useRef<HTMLDivElement | null>(null);
  const isAutoScrollEnabledRef = useRef(true);
  const lastScrollTopRef = useRef(0);
  const inputRef = useRef<HTMLTextAreaElement | null>(null);

  const applySessionDetail = useCallback((d: AISessionDetail) => {
    setMessages(d.messages ?? []);
    setApprovals(d.approvals ?? []);
    if (d.session?.execution_mode) setSelectedMode(d.session.execution_mode);
  }, [setSelectedMode]);

  const handleCopyMessage = useCallback(async (msg: AIMessage) => {
    try {
      await navigator.clipboard.writeText(msg.content);
      setCopiedMsgId(msg.id);
      window.setTimeout(() => setCopiedMsgId((curr) => (curr === msg.id ? null : curr)), 1500);
    } catch { /* clipboard unavailable */ }
  }, []);

  const handleEditMessage = useCallback((msg: AIMessage) => {
    setInput(msg.content);
    requestAnimationFrame(() => {
      const el = inputRef.current;
      if (el) { el.focus(); el.setSelectionRange(el.value.length, el.value.length); }
    });
  }, []);

  const scrollToBottom = useCallback((behavior: ScrollBehavior = 'auto') => {
    const el = scrollContainerRef.current;
    if (!el) return;
    if (behavior === 'smooth') el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
    else { el.scrollTop = el.scrollHeight; lastScrollTopRef.current = el.scrollTop; }
  }, []);

  const resetAutoScroll = useCallback(() => { isAutoScrollEnabledRef.current = true; setShowScrollToBottom(false); }, []);
  const handleMessagesWheel = useCallback((e: WheelEvent<HTMLDivElement>) => { if (e.deltaY < 0) isAutoScrollEnabledRef.current = false; }, []);

  const handleMessagesScroll = useCallback(() => {
    const el = scrollContainerRef.current;
    if (!el) return;
    const distance = el.scrollHeight - el.scrollTop - el.clientHeight;
    const scrolledUp = el.scrollTop < lastScrollTopRef.current - 2;
    lastScrollTopRef.current = el.scrollTop;
    const atBottom = distance <= SCROLL_BOTTOM_THRESHOLD_PX;
    if (scrolledUp) isAutoScrollEnabledRef.current = false;
    else if (atBottom) isAutoScrollEnabledRef.current = true;
    setShowScrollToBottom((prev) => (prev === !atBottom ? prev : !atBottom));
  }, []);

  useEffect(() => {
    if (viewMode !== 'minimized' && isAutoScrollEnabledRef.current) scrollToBottom('auto');
  }, [messages, streamingText, approvals, toolTraces, viewMode, scrollToBottom]);

  const loadSessionDetail = useCallback(async (sid: string) => {
    try { applySessionDetail(await aiApi.getSession(sid)); } catch { /* ignore if deleted */ }
  }, [applySessionDetail]);

  const refreshRuntime = useCallback(async () => {
    if (!canUseAI) return null;
    try {
      const [rt, sessRes] = await Promise.all([aiApi.runtime(), aiApi.listSessions()]);
      setRuntime(rt);
      setSessions(sessRes.items ?? []);
      return rt;
    } catch { return null; }
  }, [canUseAI]);

  const clearReconnectTimer = useCallback(() => {
    if (reconnectTimerRef.current !== null) { window.clearTimeout(reconnectTimerRef.current); reconnectTimerRef.current = null; }
  }, []);

  const stopStreamRefs = useCallback(() => {
    clearReconnectTimer();
    abortRef.current?.abort();
    abortRef.current = null;
    subscribedSessionIdRef.current = null;
    lastSeqRef.current = 0;
  }, [clearReconnectTimer]);

  const resetStreamState = useCallback(() => {
    pendingTurnTextRef.current = '';
    setActiveRunId(null); setIsStreaming(false); setStreamingText(''); setToolTraces([]);
  }, []);

  const subscribeToRun = useCallback((runId: string, sessionId: string) => {
    clearReconnectTimer();
    abortRef.current?.abort();
    const ctrl = new AbortController();
    abortRef.current = ctrl;
    subscribedSessionIdRef.current = sessionId;
    autoAttachedRunIdRef.current = runId;
    pendingTurnTextRef.current = '';
    lastSeqRef.current = 0;
    setActiveRunId(runId); setIsStreaming(true); setStreamingText(''); setToolTraces([]); setToolsExpanded(true);

    const openFromToast = () => { resetAutoScroll(); setActiveSessionId(sessionId); setViewMode('drawer'); };

    void (async () => {
      let attempt = 0, terminal = false;
      const handleEvent = (ev: AIRunSSEEvent) => {
        if (ctrl.signal.aborted) return;
        if (typeof ev.seq === 'number' && ev.seq > 0) {
          if (ev.seq <= lastSeqRef.current) return;
          lastSeqRef.current = ev.seq;
          attempt = 0;
        }
        switch (ev.event) {
          case 'text_delta':
            if (typeof ev.data.delta === 'string' && ev.data.delta) {
              pendingTurnTextRef.current += ev.data.delta;
              setStreamingText((prev) => prev + ev.data.delta);
            }
            break;
          case 'tool_call': {
            // 将工具调用前的过渡旁白归入执行过程折叠卡片，避免与最终报告混排成零散段落。
            const note = pendingTurnTextRef.current.replace(/\r\n/g, '\n').replace(/\n{3,}/g, '\n\n').trim();
            if (note) {
              pendingTurnTextRef.current = '';
              setStreamingText('');
            }
            setToolTraces((prev) => [...prev, {
              id: String(ev.data.tool_call_id || `${ev.seq}`), tool: String(ev.data.tool || ''),
              title: typeof ev.data.title === 'string' ? ev.data.title : undefined,
              risk: typeof ev.data.risk === 'string' ? ev.data.risk : undefined, status: 'running',
              text_before: note || undefined,
            }]);
            break;
          }
          case 'tool_result': {
            const toolName = String(ev.data.tool || ''), summary = typeof ev.data.summary === 'string' ? ev.data.summary : '';
            setToolTraces((prev) => {
              const idx = findLastIdx(prev, (item) => item.tool === toolName && item.status === 'running');
              return idx === -1 ? prev : prev.map((it, i) => (i === idx ? { ...it, status: ev.data.ok ? 'done' : 'error', summary } : it));
            });
            break;
          }
          case 'approval_required': {
            terminal = true;
            const d = ev.data;
            const appr = typeof d.id === 'string' && typeof d.tool_name === 'string' && typeof d.status === 'string'
              ? (d as unknown as AIApproval)
              : null;
            if (appr) {
              setApprovals((prev) => (prev.some((a) => a.id === appr.id) ? prev : [...prev, appr]));
            }
            setToolTraces((prev) => prev.filter((tr) => tr.status !== 'running'));
            setIsStreaming(false);
            setActiveRunId(null);
            void refreshRuntime();
            if (appr && viewModeRef.current === 'minimized') {
              toast.warning(t('ai.approval.toastTitle'), { description: formatApprovalToastDesc(appr), duration: 8000, action: { label: t('ai.approval.toastView'), onClick: openFromToast } });
            }
            break;
          }
          case 'run_completed':
          case 'run_failed':
          case 'run_cancelled':
            terminal = true;
            pendingTurnTextRef.current = '';
            setIsStreaming(false);
            setActiveRunId(null);
            if (ev.event === 'run_completed') {
              setStreamingText(''); setToolTraces([]); setToolsExpanded(false);
              if (viewModeRef.current === 'minimized') toast.success(t('ai.runCompletedToast'), { action: { label: t('ai.approval.toastView'), onClick: openFromToast } });
            } else if (ev.event === 'run_failed') {
              toast.error(typeof ev.data.error === 'string' ? ev.data.error : t('ai.runFailed'));
            }
            void loadSessionDetail(sessionId);
            void refreshRuntime();
            break;
        }
      };

      const settleIfRunEnded = async () => {
        const rt = await refreshRuntime();
        if (ctrl.signal.aborted || terminal) return true;
        if (rt && !rt.active_runs?.some((r) => r.id === runId && r.status === 'running')) {
          terminal = true;
          pendingTurnTextRef.current = '';
          setIsStreaming(false);
          setActiveRunId(null);
          setStreamingText('');
          setToolTraces([]);
          setToolsExpanded(false);
          void loadSessionDetail(sessionId);
          return true;
        }
        return false;
      };

      while (!ctrl.signal.aborted && !terminal) {
        try {
          await streamAIRunEvents(runId, lastSeqRef.current, handleEvent, ctrl.signal);
          if (ctrl.signal.aborted || terminal) break;
          // 反向代理/服务端慢消费关闭导致的非终态 EOF：先核对任务状态，若仍在运行则按 lastSeq 自动重连。
          if (await settleIfRunEnded()) break;
          if (attempt >= MAX_SSE_RETRIES) {
            setIsStreaming(false);
            void loadSessionDetail(sessionId);
            break;
          }
          attempt += 1;
          await abortableDelay(SSE_RETRY_BASE_MS * Math.pow(2, attempt - 1), ctrl.signal, reconnectTimerRef);
        } catch (err) {
          if (ctrl.signal.aborted || terminal) break;
          if ((err instanceof Error && /\((401|403|404)\)/.test(err.message)) || attempt >= MAX_SSE_RETRIES) {
            setIsStreaming(false);
            void refreshRuntime();
            void loadSessionDetail(sessionId);
            break;
          }
          attempt += 1;
          await abortableDelay(SSE_RETRY_BASE_MS * Math.pow(2, attempt - 1), ctrl.signal, reconnectTimerRef);
        }
      }
    })();
  }, [clearReconnectTimer, loadSessionDetail, refreshRuntime, resetAutoScroll, setActiveSessionId, setViewMode, t]);

  useEffect(() => {
    if (!canUseAI) return;
    let mounted = true;
    void (async () => {
      try {
        const [rt, sessRes] = await Promise.all([aiApi.runtime(), aiApi.listSessions()]);
        if (!mounted) return;
        setRuntime(rt); setSessions(sessRes.items ?? []);
        const running = rt.active_runs?.find((r: AIRun) => r.status === 'running');
        if (running) {
          setActiveSessionId(running.session_id);
          const detail = await aiApi.getSession(running.session_id);
          if (!mounted) return;
          applySessionDetail(detail);
          subscribeToRun(running.id, running.session_id);
        } else if (rt.policy?.default_mode && !activeSessionId) {
          setSelectedMode(rt.policy.default_mode);
        }
      } catch { /* runtime unavailable */ }
    })();
    return () => { mounted = false; clearReconnectTimer(); abortRef.current?.abort(); };
  }, [canUseAI]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (subscribedSessionIdRef.current !== null && subscribedSessionIdRef.current !== activeSessionId) {
      stopStreamRefs();
      queueMicrotask(resetStreamState);
    }
  }, [activeSessionId, stopStreamRefs, resetStreamState]);

  useEffect(() => {
    if (!canUseAI || !activeSessionId) return;
    if (skipNextFetchSessionRef.current === activeSessionId) { skipNextFetchSessionRef.current = null; return; }
    let cancelled = false;
    void aiApi.getSession(activeSessionId).then((d) => { if (!cancelled) applySessionDetail(d); }).catch(() => {});
    return () => { cancelled = true; };
  }, [canUseAI, activeSessionId, applySessionDetail]);

  useEffect(() => {
    if (!canUseAI || !activeSessionId || isStreaming) return;
    const running = runtime?.active_runs?.find((r) => r.session_id === activeSessionId && r.status === 'running');
    if (!running || autoAttachedRunIdRef.current === running.id) return;
    let cancelled = false;
    queueMicrotask(() => {
      if (!cancelled) subscribeToRun(running.id, activeSessionId);
    });
    return () => { cancelled = true; };
  }, [canUseAI, activeSessionId, isStreaming, runtime, subscribeToRun]);

  useEffect(() => {
    if (!canUseAI) return;
    let cancelled = false;
    void clustersApi.list({ page: 1, page_size: 100 }).then((r) => { if (!cancelled) setClusters(r.items ?? []); }).catch(() => {});
    return () => { cancelled = true; };
  }, [canUseAI]);

  useEffect(() => {
    if (!canUseAI || !selectedClusterId) return;
    let cancelled = false;
    void namespacesApi.list(selectedClusterId, { page: 1, page_size: 100 })
      .then((r) => { if (!cancelled) setNamespaces(r.items ?? []); })
      .catch(() => { if (!cancelled) setNamespaces([]); });
    return () => { cancelled = true; };
  }, [canUseAI, selectedClusterId]);

  useEffect(() => {
    if (!canUseAI || !pendingLaunch) return;
    const req = pendingLaunch;
    clearPendingLaunch();
    const targetMode: AIExecutionMode = req.mode ?? 'read_only';
    const targetClusterId = req.clusterId ?? '';
    const targetNamespace = targetClusterId ? (req.namespace ?? '') : '';

    queueMicrotask(async () => {
      if (sendingRef.current) return;
      setSelectedMode(targetMode);
      setSelectedClusterId(targetClusterId);
      setSelectedNamespace(targetNamespace);
      setViewMode('drawer');

      let rt = runtime;
      if (!rt) rt = await refreshRuntime();
      if (rt && !rt.model_ready) {
        toast.error(t('ai.modelNotConfigured'));
        return;
      }

      sendingRef.current = true;
      setSending(true);
      const optimisticMsgId = nextOptimisticMsgSeq--;
      try {
        if (req.newSession !== false) {
          stopStreamRefs();
          resetStreamState();
          setMessages([]);
          setApprovals([]);
        }
        const ctx = {
          execution_mode: targetMode,
          context_cluster_id: targetClusterId,
          context_namespace: targetNamespace,
        };
        const created = await aiApi.createSession({
          title: (req.title || req.prompt).slice(0, 48),
          ...ctx,
        });
        const sid = created.id;
        skipNextFetchSessionRef.current = sid;
        setActiveSessionId(sid);
        setSessions((prev) => [created, ...prev]);
        resetAutoScroll();
        setMessages([{ id: optimisticMsgId, session_id: sid, role: 'user', content: req.prompt, created_at: new Date().toISOString() }]);
        const run = await aiApi.startRun(sid, { message: req.prompt, ...ctx });
        subscribeToRun(run.id, sid);
      } catch (err) {
        setMessages((prev) => prev.filter((m) => m.id !== optimisticMsgId));
        toast.error(normalizeApiError(err).message);
      } finally {
        sendingRef.current = false;
        setSending(false);
      }
    });
  }, [canUseAI, pendingLaunch]); // eslint-disable-line react-hooks/exhaustive-deps

  if (!canUseAI) return null;

  const maxAllowedRank = MODE_ORDER[runtime?.policy?.max_allowed_mode ?? 'full'];
  const pendingApprovalCount = runtime?.pending_approvals?.length ?? 0;
  const activeSessionRun = activeSessionId
    ? runtime?.active_runs?.find((r) => r.session_id === activeSessionId && r.status === 'running') ?? null
    : null;
  const effectiveActiveRunId = activeRunId ?? activeSessionRun?.id ?? null;
  const hasBackgroundRunning = isStreaming || (runtime?.active_runs?.some((r) => r.status === 'running') ?? false);
  const isActiveSessionRunning = isStreaming || activeSessionRun !== null;
  const pendingApprovals = approvals.filter((a) => a.status === 'pending');

  const handleNewSession = () => {
    autoAttachedRunIdRef.current = null;
    stopStreamRefs(); resetStreamState(); resetAutoScroll();
    setMessages([]); setApprovals([]); setActiveSessionId(null);
  };

  const handleDeleteSession = async (sessionId: string) => {
    try {
      await aiApi.deleteSession(sessionId);
      if (activeSessionId === sessionId) handleNewSession();
      await refreshRuntime();
    } catch (err) { toast.error(normalizeApiError(err).message); }
  };

  const handleModeChange = async (mode: AIExecutionMode) => {
    setSelectedMode(mode);
    if (activeSessionId) {
      try { await aiApi.updateSession(activeSessionId, { execution_mode: mode }); }
      catch (err) { toast.error(normalizeApiError(err).message); }
    }
  };

  const handleSend = async (presetText?: string) => {
    const content = (presetText ?? input).trim();
    if (!content || sendingRef.current || isStreaming || isActiveSessionRunning) return;
    if (runtime && !runtime.model_ready) return void toast.error(t('ai.modelNotConfigured'));

    sendingRef.current = true; setSending(true);
    const optimisticMsgId = nextOptimisticMsgSeq--;
    if (!presetText) setInput('');
    try {
      let sid = activeSessionId;
      const ctx = { execution_mode: selectedMode, context_cluster_id: selectedClusterId, context_namespace: selectedClusterId ? selectedNamespace : '' };
      if (!sid) {
        const created = await aiApi.createSession({ title: content.slice(0, 48), ...ctx });
        sid = created.id;
        skipNextFetchSessionRef.current = sid;
        setActiveSessionId(sid);
        setSessions((prev) => [created, ...prev]);
      }
      resetAutoScroll();
      setMessages((prev) => [...prev, { id: optimisticMsgId, session_id: sid!, role: 'user', content, created_at: new Date().toISOString() }]);
      const run = await aiApi.startRun(sid, { message: content, ...ctx });
      subscribeToRun(run.id, sid);
    } catch (err) {
      setMessages((prev) => prev.filter((m) => m.id !== optimisticMsgId));
      if (!presetText) setInput((prev) => prev || content);
      toast.error(normalizeApiError(err).message);
    } finally { sendingRef.current = false; setSending(false); }
  };

  const handleStop = async () => {
    if (!effectiveActiveRunId) return;
    try {
      await aiApi.cancelRun(effectiveActiveRunId);
      stopStreamRefs();
      setIsStreaming(false);
      setActiveRunId(null);
      void refreshRuntime();
      if (activeSessionId) void loadSessionDetail(activeSessionId);
    } catch (err) { toast.error(normalizeApiError(err).message); }
  };

  const handleDecideApproval = async (approvalId: string, decision: 'approve' | 'reject', reason = '') => {
    try {
      const res = await aiApi.decideApproval(approvalId, decision, reason);
      setApprovals((prev) => prev.map((a) => (a.id === approvalId ? res.approval : a)));
      void refreshRuntime();
      if (res.resume_run && activeSessionId) {
        subscribeToRun(res.resume_run.id, activeSessionId);
      } else {
        resetStreamState();
        if (activeSessionId) void loadSessionDetail(activeSessionId);
      }
    } catch (err) {
      toast.error(normalizeApiError(err).message);
      resetStreamState();
      if (activeSessionId) void loadSessionDetail(activeSessionId);
      void refreshRuntime();
    }
  };

  if (viewMode === 'minimized') {
    return (
      <div className="fixed bottom-6 right-6 z-50 md:hidden">
        <button
          type="button" aria-label={t('ai.title')}
          onClick={() => {
            resetAutoScroll(); setViewMode('drawer');
            void refreshRuntime().then((rt) => {
              if (!activeSessionId) return;
              void loadSessionDetail(activeSessionId);
              const running = rt?.active_runs?.find((r) => r.session_id === activeSessionId && r.status === 'running');
              if (running && !isStreaming) subscribeToRun(running.id, activeSessionId);
            });
          }}
          className="group relative flex h-12 w-12 items-center justify-center rounded-full bg-primary text-primary-foreground shadow-lg transition-transform hover:scale-105 focus:outline-none focus:ring-2 focus:ring-primary focus:ring-offset-2"
        >
          {hasBackgroundRunning ? <Loader2 className="h-5 w-5 animate-spin" /> : <Sparkles className="h-5 w-5" />}
          {hasBackgroundRunning && <span className="pointer-events-none absolute -inset-1 animate-ping rounded-full border-2 border-primary/50" />}
          {pendingApprovalCount > 0 && (
            <span className="absolute -right-1 -top-1 flex h-5 min-w-5 items-center justify-center rounded-full bg-destructive px-1 text-[10px] font-semibold text-destructive-foreground shadow">
              {pendingApprovalCount}
            </span>
          )}
        </button>
      </div>
    );
  }

  const isFullscreen = viewMode === 'fullscreen';
  const runningToolIdx = findLastIdx(toolTraces, (tr) => tr.status === 'running');
  const runningTool = runningToolIdx >= 0 ? toolTraces[runningToolIdx] : undefined;
  const selectedCluster = clusters.find((c) => c.id === selectedClusterId);
  const timeline = [
    ...messages.filter((m) => m.role !== 'tool').map((msg) => ({ kind: 'message' as const, ts: Date.parse(msg.created_at) || 0, key: `m-${msg.id}`, msg })),
    ...approvals.filter((a) => a.status !== 'pending').map((appr) => ({ kind: 'approval' as const, ts: Date.parse(appr.created_at) || 0, key: `a-${appr.id}`, appr })),
  ].sort((a, b) => a.ts - b.ts);

  return (
    <div className={cn('fixed z-50 flex flex-col bg-background shadow-2xl transition-all duration-200', isFullscreen ? 'inset-0' : 'bottom-0 right-0 top-14 w-full max-w-[520px] border-l')}>
      <div className="flex h-12 shrink-0 items-center justify-between gap-2 border-b px-4">
        <div className="flex min-w-0 items-center gap-2">
          <Sparkles className="h-4 w-4 shrink-0 text-primary" />
          <span className="truncate text-sm font-semibold">{t('ai.title')}</span>
          {hasBackgroundRunning && (
            <span className="inline-flex items-center gap-1 rounded-full bg-primary/10 px-2 py-0.5 text-[11px] font-medium text-primary">
              <Loader2 className="h-3 w-3 animate-spin" />{t('ai.running')}
            </span>
          )}
        </div>
        <div className="flex items-center gap-1">
          <HeaderIconBtn title={t('ai.newSession')} onClick={handleNewSession}><MessageSquarePlus className="h-4 w-4" /></HeaderIconBtn>
          {canConfigAI && (
            <HeaderIconBtn title={t('systemSettings.nav')} asChild onClick={() => setViewMode('minimized')}>
              <Link to={ROUTE_PATHS.SETTINGS}><Settings className="h-4 w-4" /></Link>
            </HeaderIconBtn>
          )}
          <HeaderIconBtn title={isFullscreen ? t('ai.exitFullscreen') : t('ai.fullscreen')} onClick={() => setViewMode(isFullscreen ? 'drawer' : 'fullscreen')}>
            {isFullscreen ? <Minimize2 className="h-4 w-4" /> : <Maximize2 className="h-4 w-4" />}
          </HeaderIconBtn>
          <HeaderIconBtn title={t('ai.minimize')} onClick={() => setViewMode('minimized')}><PanelRightClose className="h-4 w-4" /></HeaderIconBtn>
        </div>
      </div>

      <div className="flex min-h-0 flex-1">
        {isFullscreen && (
          <aside className="hidden w-64 shrink-0 flex-col border-r bg-muted/20 md:flex">
            <div className="flex items-center justify-between px-3 py-2.5">
              <span className="text-xs font-medium text-muted-foreground">{t('ai.historySessions')}</span>
              <Button size="sm" variant="ghost" className="h-6 px-2 text-xs" onClick={handleNewSession}>+ {t('ai.newSession')}</Button>
            </div>
            <div className="flex-1 space-y-0.5 overflow-y-auto px-2 pb-3">
              {sessions.map((s) => (
                <div
                  key={s.id}
                  onClick={() => { resetAutoScroll(); setActiveSessionId(s.id); }}
                  className={cn(
                    'group flex cursor-pointer items-center justify-between rounded-md px-2.5 py-2 text-xs transition-colors',
                    activeSessionId === s.id ? 'bg-accent font-medium text-accent-foreground' : 'text-muted-foreground hover:bg-muted/60 hover:text-foreground',
                  )}
                >
                  <span className="truncate">{s.title || t('ai.untitledSession')}</span>
                  <button type="button" className="opacity-0 transition-opacity hover:text-destructive group-hover:opacity-100" onClick={(e) => { e.stopPropagation(); void handleDeleteSession(s.id); }}>
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              ))}
            </div>
          </aside>
        )}

        <div className="flex min-w-0 flex-1 flex-col">
          {!isFullscreen && sessions.length > 0 && (
            <div className="flex items-center gap-2 border-b bg-muted/15 px-3 py-1.5">
              <Select value={activeSessionId ?? 'new'} onValueChange={(v) => { if (v === 'new') handleNewSession(); else { resetAutoScroll(); setActiveSessionId(v); } }}>
                <SelectTrigger className="h-7 flex-1 border-0 bg-transparent text-xs shadow-none focus:ring-0"><SelectValue placeholder={t('ai.newSession')} /></SelectTrigger>
                <SelectContent>
                  <SelectItem value="new">{t('ai.newSession')}</SelectItem>
                  {sessions.map((s) => <SelectItem key={s.id} value={s.id}>{s.title || t('ai.untitledSession')}</SelectItem>)}
                </SelectContent>
              </Select>
            </div>
          )}

          <div className="relative min-h-0 flex-1">
            <div ref={scrollContainerRef} data-testid="ai-messages-scroll" onScroll={handleMessagesScroll} onWheel={handleMessagesWheel} className="h-full overflow-y-auto px-4 py-5">
              <div className={cn('mx-auto w-full space-y-5', isFullscreen ? 'max-w-3xl' : 'max-w-full')}>
                {runtime && !runtime.model_ready && (
                  <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-800 dark:text-amber-200">
                    <p>{t('ai.modelNotConfigured')}</p>
                    {canConfigAI && <Link to={ROUTE_PATHS.SETTINGS} onClick={() => setViewMode('minimized')} className="mt-1 inline-flex items-center font-medium underline">{t('ai.goToModelSettings')}</Link>}
                  </div>
                )}

                {messages.length === 0 && !streamingText && toolTraces.length === 0 && approvals.length === 0 && (
                  <div className="flex flex-col items-center justify-center py-12 text-center">
                    <div className="mb-3 flex h-11 w-11 items-center justify-center rounded-xl border bg-muted/40 text-primary"><Bot className="h-5 w-5" /></div>
                    <h3 className="text-base font-semibold tracking-tight">{t('ai.welcomeTitle')}</h3>
                    <p className="mt-1.5 max-w-md text-xs leading-relaxed text-muted-foreground">{t('ai.welcomeDesc')}</p>
                    <div className="mt-5 flex flex-wrap justify-center gap-2">
                      {(['clusterHealth', 'abnormalPods', 'warningEvents'] as const).map((k) => {
                        const promptText = t(`ai.quickPrompts.${k}`);
                        return <button key={k} type="button" onClick={() => void handleSend(promptText)} className="rounded-full border bg-muted/30 px-3 py-1.5 text-xs text-muted-foreground transition-colors hover:border-primary/40 hover:bg-accent hover:text-foreground">{promptText}</button>;
                      })}
                    </div>
                  </div>
                )}

                {timeline.map((entry) => {
                  if (entry.kind === 'approval') return <AiApprovalCard key={entry.key} approval={entry.appr} onDecide={handleDecideApproval} />;
                  const { msg } = entry;
                  const copied = copiedMsgId === msg.id;
                  return msg.role === 'user' ? (
                    <div key={entry.key} className="group flex flex-col items-end gap-1">
                      <div className="max-w-[85%] rounded-2xl rounded-tr-sm bg-muted px-3.5 py-2 text-[13.5px] leading-relaxed text-foreground whitespace-pre-wrap break-words">{msg.content}</div>
                      <div className="flex items-center gap-0.5 pr-1 text-muted-foreground/70 transition-opacity group-hover:text-muted-foreground">
                        <CopyMsgButton copied={copied} onClick={() => void handleCopyMessage(msg)} />
                        <button type="button" onClick={() => handleEditMessage(msg)} title={t('ai.editMessage')} aria-label={t('ai.editMessage')} className={MSG_BTN_CLS}><Pencil className="h-3.5 w-3.5" /></button>
                      </div>
                    </div>
                  ) : (
                    <div key={entry.key} className="group min-w-0 space-y-2">
                      {(() => {
                        const persisted = parsePersistedToolTraces(msg.tool_calls);
                        return persisted.length > 0 ? <ToolTracesBox traces={persisted} /> : null;
                      })()}
                      {msg.content && <AiMarkdown content={msg.content} />}
                      {msg.content && (
                        <div className="flex items-center gap-0.5 text-muted-foreground/70 transition-opacity group-hover:text-muted-foreground">
                          <CopyMsgButton copied={copied} onClick={() => void handleCopyMessage(msg)} />
                        </div>
                      )}
                    </div>
                  );
                })}

                {toolTraces.length > 0 && <ToolTracesBox traces={toolTraces} expanded={toolsExpanded} onToggle={() => setToolsExpanded((v) => !v)} />}

                {streamingText && <div className="min-w-0"><AiMarkdown content={streamingText} /></div>}

                {isActiveSessionRunning && pendingApprovals.length === 0 && (
                  <div className="flex items-center gap-2 py-1 text-[13px] text-muted-foreground">
                    <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-primary/80" />
                    <span className="animate-pulse font-medium">{runningTool ? t('ai.toolRunning', { name: runningTool.title || runningTool.tool }) : t('ai.working')}</span>
                  </div>
                )}

                {pendingApprovals.map((appr) => <AiApprovalCard key={appr.id} approval={appr} onDecide={handleDecideApproval} />)}
              </div>
            </div>

            {showScrollToBottom && (
              <button
                type="button" title={t('ai.scrollToBottom')} aria-label={t('ai.scrollToBottom')}
                onClick={() => { resetAutoScroll(); scrollToBottom(isStreaming ? 'auto' : 'smooth'); }}
                className="absolute bottom-3 left-1/2 z-10 inline-flex h-8 w-8 -translate-x-1/2 items-center justify-center rounded-full border bg-background/95 text-muted-foreground shadow-md backdrop-blur-xs transition-colors hover:bg-accent hover:text-foreground"
              >
                <ArrowDown className="h-4 w-4" />
              </button>
            )}
          </div>

          <div className="shrink-0 px-4 pb-4 pt-2">
            <div className={cn('mx-auto w-full', isFullscreen ? 'max-w-3xl' : 'max-w-full')}>
              <div className="rounded-xl border bg-background shadow-xs transition-shadow focus-within:border-primary/50 focus-within:ring-2 focus-within:ring-primary/15">
                <Textarea
                  ref={inputRef} value={input} onChange={(e) => setInput(e.target.value)}
                  onCompositionStart={() => { isComposingRef.current = true; }}
                  onCompositionEnd={() => { isComposingRef.current = false; compositionEndAtRef.current = performance.now(); }}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.shiftKey) {
                      if (e.nativeEvent.isComposing || e.keyCode === 229 || isComposingRef.current || performance.now() - compositionEndAtRef.current < 50) return;
                      e.preventDefault();
                      void handleSend();
                    }
                  }}
                  placeholder={t('ai.inputPlaceholder')}
                  className="min-h-[48px] max-h-36 resize-none border-0 bg-transparent px-3.5 pt-3 pb-1 text-[13.5px] shadow-none focus-visible:ring-0"
                  rows={2}
                />
                <div className="flex items-center justify-between gap-2 border-t border-border/50 px-2.5 py-2">
                  <div className="flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto no-scrollbar">
                    <Select value={selectedMode} onValueChange={(v) => void handleModeChange(v as AIExecutionMode)}>
                      <SelectTrigger className="h-7 !w-auto shrink-0 gap-1 rounded-md border border-border/60 bg-muted/40 px-2 text-[11.5px] font-medium text-foreground/90 shadow-none hover:bg-muted focus:ring-0" aria-label={t('ai.modeLabel')}><SelectValue /></SelectTrigger>
                      <SelectContent>
                        {(['read_only', 'approval', 'full'] as const).map((m) => (
                          <SelectItem key={m} value={m} disabled={maxAllowedRank < MODE_ORDER[m]}>{t(`ai.modes.${m}`)}</SelectItem>
                        ))}
                      </SelectContent>
                    </Select>

                    {clusters.length > 0 && (
                      <Popover open={contextOpen} onOpenChange={setContextOpen}>
                        <PopoverTrigger asChild>
                          <button type="button" className="inline-flex h-7 max-w-[220px] shrink-0 items-center gap-1.5 rounded-md border border-border/60 bg-muted/40 px-2 text-[11.5px] font-medium text-foreground/90 transition-colors hover:bg-muted" aria-label={t('ai.contextLabel')}>
                            <Server className="h-3 w-3 shrink-0 text-primary/75" />
                            <span className="truncate">
                              {selectedClusterId ? `${selectedCluster?.name || selectedCluster?.code || selectedClusterId.slice(0, 8)} / ${selectedNamespace || t('ai.allNamespacesShort')}` : t('ai.allClusters')}
                            </span>
                            <ChevronDown className="h-3 w-3 shrink-0 text-muted-foreground" />
                          </button>
                        </PopoverTrigger>
                        <PopoverContent side="top" align="start" className="w-64 space-y-3 p-3">
                          <ContextSelectField
                            label={t('clusters.nav')} value={selectedClusterId} allLabel={t('ai.allClusters')}
                            options={clusters.map((c) => ({ value: c.id, label: c.name || c.code }))}
                            onChange={(id) => { setSelectedClusterId(id); setSelectedNamespace(''); if (!id) setNamespaces([]); }}
                          />
                          {selectedClusterId && (
                            <ContextSelectField
                              label={t('namespaces.nav')} value={selectedNamespace} allLabel={t('ai.allNamespaces')}
                              options={namespaces.map((ns) => ({ value: ns.name, label: ns.name }))}
                              onChange={(ns) => { setSelectedNamespace(ns); setContextOpen(false); }}
                            />
                          )}
                        </PopoverContent>
                      </Popover>
                    )}
                  </div>

                  {isActiveSessionRunning && effectiveActiveRunId ? (
                    <Button size="icon" variant="destructive" className="h-7 w-7 shrink-0 rounded-lg" title={t('ai.stop')} onClick={() => void handleStop()}><Square className="h-3.5 w-3.5 fill-current" /></Button>
                  ) : (
                    <Button size="icon" className="h-7 w-7 shrink-0 rounded-lg" disabled={!input.trim() || sending || isActiveSessionRunning} title={t('ai.send')} onClick={() => void handleSend()}><ArrowUp className="h-4 w-4" /></Button>
                  )}
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
