import { useCallback, useEffect, useRef, useState, type WheelEvent } from 'react';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import {
  ArrowDown,
  ArrowUp,
  Bot,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Copy,
  Loader2,
  Maximize2,
  MessageSquarePlus,
  Minimize2,
  PanelRightClose,
  Pencil,
  Server,
  Settings,
  Sparkles,
  Square,
  Trash2,
  Wrench,
  XCircle,
} from 'lucide-react';
import {
  aiApi,
  streamAIRunEvents,
  type AIApproval,
  type AIExecutionMode,
  type AIMessage,
  type AIRun,
  type AIRunSSEEvent,
  type AIRuntimeInfo,
  type AISession,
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
  id: string;
  tool: string;
  title?: string;
  risk?: string;
  status: 'running' | 'done' | 'error';
  summary?: string;
};

const MODE_ORDER: Record<AIExecutionMode, number> = {
  read_only: 0,
  approval: 1,
  full: 2,
};

const MAX_SSE_RETRIES = 3;
const SSE_RETRY_BASE_MS = 1000;
const SCROLL_BOTTOM_THRESHOLD_PX = 24;

let nextOptimisticMsgSeq = -1;
function allocateOptimisticMessageId(): number {
  return nextOptimisticMsgSeq--;
}

function formatApprovalToastDesc(appr: AIApproval): string {
  const raw = (appr.summary || appr.tool_name || '').trim();
  // 去掉冗长的原始 shell 命令，保留操作标题与目标节点/资源
  const cleaned = raw
    .replace(/\s*·\s*(?:cmd|command)=.*$/i, '')
    .replace(/\bnode=/i, '')
    .trim();
  const base = cleaned || raw;
  return base.length > 48 ? `${base.slice(0, 48)}…` : base;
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
  const [selectedClusterId, setSelectedClusterId] = useState<string>(activeClusterId || '');
  const [selectedNamespace, setSelectedNamespace] = useState<string>(() =>
    !activeNamespace || activeNamespace === '_all' || activeNamespace === '__all__'
      ? ''
      : activeNamespace,
  );
  const [contextOpen, setContextOpen] = useState(false);

  const [activeRunId, setActiveRunId] = useState<string | null>(null);
  const [isStreaming, setIsStreaming] = useState(false);
  const [streamingText, setStreamingText] = useState('');
  const [toolTraces, setToolTraces] = useState<ToolTraceItem[]>([]);
  const [toolsExpanded, setToolsExpanded] = useState(true);
  const [copiedMsgId, setCopiedMsgId] = useState<number | null>(null);
  const [showScrollToBottom, setShowScrollToBottom] = useState(false);

  const viewModeRef = useRef(viewMode);
  useEffect(() => {
    viewModeRef.current = viewMode;
  }, [viewMode]);

  // 防止新建会话并刚发送首条消息时，useEffect 重复拉取覆盖乐观消息造成重复气泡
  const skipNextFetchSessionRef = useRef<string | null>(null);
  const abortRef = useRef<AbortController | null>(null);
  const sendingRef = useRef(false);
  const [sending, setSending] = useState(false);
  const subscribedSessionIdRef = useRef<string | null>(null);
  const lastSeqRef = useRef<number>(0);
  const reconnectTimerRef = useRef<number | null>(null);
  const scrollContainerRef = useRef<HTMLDivElement | null>(null);
  const isAutoScrollEnabledRef = useRef(true);
  const lastScrollTopRef = useRef(0);
  const inputRef = useRef<HTMLTextAreaElement | null>(null);

  const handleCopyMessage = useCallback(async (msg: AIMessage) => {
    try {
      await navigator.clipboard.writeText(msg.content);
      setCopiedMsgId(msg.id);
      window.setTimeout(() => {
        setCopiedMsgId((curr) => (curr === msg.id ? null : curr));
      }, 1500);
    } catch {
      // clipboard unavailable
    }
  }, []);

  const handleEditMessage = useCallback((msg: AIMessage) => {
    setInput(msg.content);
    requestAnimationFrame(() => {
      const el = inputRef.current;
      if (el) {
        el.focus();
        el.setSelectionRange(el.value.length, el.value.length);
      }
    });
  }, []);

  const scrollToBottom = useCallback((behavior: ScrollBehavior = 'auto') => {
    const el = scrollContainerRef.current;
    if (!el) return;
    if (behavior === 'smooth') {
      el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
    } else {
      el.scrollTop = el.scrollHeight;
      lastScrollTopRef.current = el.scrollTop;
    }
  }, []);

  const resetAutoScroll = useCallback(() => {
    isAutoScrollEnabledRef.current = true;
    setShowScrollToBottom(false);
  }, []);

  const handleMessagesWheel = useCallback((e: WheelEvent<HTMLDivElement>) => {
    if (e.deltaY < 0) {
      isAutoScrollEnabledRef.current = false;
    }
  }, []);

  const handleMessagesScroll = useCallback(() => {
    const el = scrollContainerRef.current;
    if (!el) return;
    const currentTop = el.scrollTop;
    const distanceFromBottom = el.scrollHeight - currentTop - el.clientHeight;
    const scrolledUp = currentTop < lastScrollTopRef.current - 2;
    lastScrollTopRef.current = currentTop;

    if (scrolledUp) {
      isAutoScrollEnabledRef.current = false;
      const shouldShow = distanceFromBottom > SCROLL_BOTTOM_THRESHOLD_PX;
      setShowScrollToBottom((prev) => (prev === shouldShow ? prev : shouldShow));
      return;
    }

    const atBottom = distanceFromBottom <= SCROLL_BOTTOM_THRESHOLD_PX;
    if (atBottom) {
      isAutoScrollEnabledRef.current = true;
    }
    setShowScrollToBottom((prev) => (prev === !atBottom ? prev : !atBottom));
  }, []);

  const handleJumpToBottom = useCallback(() => {
    resetAutoScroll();
    scrollToBottom(isStreaming ? 'auto' : 'smooth');
  }, [isStreaming, resetAutoScroll, scrollToBottom]);

  useEffect(() => {
    if (viewMode !== 'minimized' && isAutoScrollEnabledRef.current) {
      scrollToBottom('auto');
    }
  }, [messages, streamingText, approvals, toolTraces, viewMode, scrollToBottom]);

  const loadSessionDetail = useCallback(async (sessionId: string) => {
    try {
      const detail = await aiApi.getSession(sessionId);
      setMessages(detail.messages ?? []);
      setApprovals(detail.approvals ?? []);
      if (detail.session?.execution_mode) {
        setSelectedMode(detail.session.execution_mode);
      }
    } catch {
      // ignore if session deleted
    }
  }, [setSelectedMode]);

  const refreshRuntime = useCallback(async () => {
    if (!canUseAI) return null;
    try {
      const [rt, sessRes] = await Promise.all([aiApi.runtime(), aiApi.listSessions()]);
      setRuntime(rt);
      setSessions(sessRes.items ?? []);
      if (rt.policy?.default_mode && !activeSessionId) {
        setSelectedMode(rt.policy.default_mode);
      }
      return rt;
    } catch {
      return null;
    }
  }, [canUseAI, activeSessionId, setSelectedMode]);

  const clearReconnectTimer = useCallback(() => {
    if (reconnectTimerRef.current !== null) {
      window.clearTimeout(reconnectTimerRef.current);
      reconnectTimerRef.current = null;
    }
  }, []);

  const resetActiveStream = useCallback(() => {
    clearReconnectTimer();
    abortRef.current?.abort();
    abortRef.current = null;
    subscribedSessionIdRef.current = null;
    lastSeqRef.current = 0;
    setActiveRunId(null);
    setIsStreaming(false);
    setStreamingText('');
    setToolTraces([]);
  }, [clearReconnectTimer]);

  const subscribeToRun = useCallback(
    (runId: string, sessionId: string) => {
      clearReconnectTimer();
      abortRef.current?.abort();
      const ctrl = new AbortController();
      abortRef.current = ctrl;
      subscribedSessionIdRef.current = sessionId;
      lastSeqRef.current = 0;
      setActiveRunId(runId);
      setIsStreaming(true);
      setStreamingText('');
      setToolTraces([]);
      setToolsExpanded(true);

      void (async () => {
        let attempt = 0;
        let terminal = false;

        const handleEvent = (ev: AIRunSSEEvent) => {
          if (ctrl.signal.aborted) return;
          if (typeof ev.seq === 'number' && ev.seq > lastSeqRef.current) {
            lastSeqRef.current = ev.seq;
          }
          switch (ev.event) {
            case 'text_delta': {
              const delta = typeof ev.data.delta === 'string' ? ev.data.delta : '';
              if (delta) setStreamingText((prev) => prev + delta);
              break;
            }
            case 'tool_call': {
              const id = String(ev.data.tool_call_id || `${ev.seq}`);
              const toolName = String(ev.data.tool || '');
              setToolTraces((prev) => [
                ...prev,
                {
                  id,
                  tool: toolName,
                  title: typeof ev.data.title === 'string' ? ev.data.title : undefined,
                  risk: typeof ev.data.risk === 'string' ? ev.data.risk : undefined,
                  status: 'running',
                },
              ]);
              break;
            }
            case 'tool_result': {
              const toolName = String(ev.data.tool || '');
              const ok = Boolean(ev.data.ok);
              const summary = typeof ev.data.summary === 'string' ? ev.data.summary : '';
              setToolTraces((prev) => {
                const idx = [...prev].reverse().findIndex((item) => item.tool === toolName && item.status === 'running');
                if (idx === -1) return prev;
                const realIdx = prev.length - 1 - idx;
                const next = [...prev];
                next[realIdx] = { ...next[realIdx], status: ok ? 'done' : 'error', summary };
                return next;
              });
              break;
            }
            case 'approval_required': {
              terminal = true;
              const appr = ev.data as unknown as AIApproval;
              setApprovals((prev) => (prev.some((a) => a.id === appr.id) ? prev : [...prev, appr]));
              setIsStreaming(false);
              void refreshRuntime();
              if (viewModeRef.current === 'minimized') {
                toast.warning(t('ai.approval.toastTitle'), {
                  description: formatApprovalToastDesc(appr),
                  duration: 8000,
                  action: {
                    label: t('ai.approval.toastView'),
                    onClick: () => {
                      resetAutoScroll();
                      setActiveSessionId(sessionId);
                      setViewMode('drawer');
                    },
                  },
                });
              }
              break;
            }
            case 'run_completed': {
              terminal = true;
              setIsStreaming(false);
              setActiveRunId(null);
              setStreamingText('');
              setToolsExpanded(false);
              void loadSessionDetail(sessionId);
              void refreshRuntime();
              if (viewModeRef.current === 'minimized') {
                toast.success(t('ai.runCompletedToast'), {
                  action: {
                    label: t('ai.approval.toastView'),
                    onClick: () => {
                      resetAutoScroll();
                      setActiveSessionId(sessionId);
                      setViewMode('drawer');
                    },
                  },
                });
              }
              break;
            }
            case 'run_failed': {
              terminal = true;
              setIsStreaming(false);
              setActiveRunId(null);
              const errMsg = typeof ev.data.error === 'string' ? ev.data.error : t('ai.runFailed');
              toast.error(errMsg);
              void loadSessionDetail(sessionId);
              void refreshRuntime();
              break;
            }
            case 'run_cancelled': {
              terminal = true;
              setIsStreaming(false);
              setActiveRunId(null);
              void loadSessionDetail(sessionId);
              void refreshRuntime();
              break;
            }
          }
        };

        while (!ctrl.signal.aborted && !terminal) {
          try {
            await streamAIRunEvents(runId, lastSeqRef.current, handleEvent, ctrl.signal);
            if (!ctrl.signal.aborted && !terminal) {
              setIsStreaming(false);
            }
            break;
          } catch (err) {
            if (ctrl.signal.aborted || terminal) break;
            const isNonRetryable =
              err instanceof Error && /\((401|403|404)\)/.test(err.message);
            if (isNonRetryable || attempt >= MAX_SSE_RETRIES) {
              setIsStreaming(false);
              break;
            }
            attempt += 1;
            const delayMs = SSE_RETRY_BASE_MS * Math.pow(2, attempt - 1);
            await new Promise<void>((resolve) => {
              const onAbort = () => {
                clearReconnectTimer();
                resolve();
              };
              ctrl.signal.addEventListener('abort', onAbort, { once: true });
              reconnectTimerRef.current = window.setTimeout(() => {
                reconnectTimerRef.current = null;
                ctrl.signal.removeEventListener('abort', onAbort);
                resolve();
              }, delayMs);
            });
          }
        }
      })();
    },
    [clearReconnectTimer, loadSessionDetail, refreshRuntime, resetAutoScroll, setActiveSessionId, setViewMode, t],
  );

  // 初始化恢复后台运行中任务与待审批状态
  useEffect(() => {
    if (!canUseAI) return;
    let mounted = true;
    const init = async () => {
      try {
        const [rt, sessRes] = await Promise.all([aiApi.runtime(), aiApi.listSessions()]);
        if (!mounted) return;
        setRuntime(rt);
        setSessions(sessRes.items ?? []);
        const running = rt.active_runs?.find((r: AIRun) => r.status === 'running');
        if (running) {
          setActiveSessionId(running.session_id);
          const detail = await aiApi.getSession(running.session_id);
          if (!mounted) return;
          setMessages(detail.messages ?? []);
          setApprovals(detail.approvals ?? []);
          if (detail.session?.execution_mode) {
            setSelectedMode(detail.session.execution_mode);
          }
          subscribeToRun(running.id, running.session_id);
        } else if (rt.policy?.default_mode && !activeSessionId) {
          setSelectedMode(rt.policy.default_mode);
        }
      } catch {
        // AI runtime endpoint may be temporarily unavailable
      }
    };
    void init();
    return () => {
      mounted = false;
      clearReconnectTimer();
      abortRef.current?.abort();
    };
  }, [canUseAI]); // eslint-disable-line react-hooks/exhaustive-deps

  // 切换会话时立即中止旧会话 SSE 订阅并清空流式状态，防止 Session A 事件串到 Session B
  useEffect(() => {
    if (subscribedSessionIdRef.current !== null && subscribedSessionIdRef.current !== activeSessionId) {
      clearReconnectTimer();
      abortRef.current?.abort();
      abortRef.current = null;
      subscribedSessionIdRef.current = null;
      lastSeqRef.current = 0;
      queueMicrotask(() => {
        setActiveRunId(null);
        setIsStreaming(false);
        setStreamingText('');
        setToolTraces([]);
      });
    }
  }, [activeSessionId, clearReconnectTimer]);

  useEffect(() => {
    if (!canUseAI || !activeSessionId) return;
    if (skipNextFetchSessionRef.current === activeSessionId) {
      skipNextFetchSessionRef.current = null;
      return;
    }
    let cancelled = false;
    const fetchDetail = async () => {
      try {
        const detail = await aiApi.getSession(activeSessionId);
        if (cancelled) return;
        setMessages(detail.messages ?? []);
        setApprovals(detail.approvals ?? []);
        if (detail.session?.execution_mode) {
          setSelectedMode(detail.session.execution_mode);
        }
      } catch {
        // ignore
      }
    };
    void fetchDetail();
    return () => {
      cancelled = true;
    };
  }, [canUseAI, activeSessionId, setSelectedMode]);

  useEffect(() => {
    if (!canUseAI) return;
    let cancelled = false;
    const loadClusters = async () => {
      try {
        const res = await clustersApi.list({ page: 1, page_size: 100 });
        if (!cancelled) {
          setClusters(res.items ?? []);
        }
      } catch {
        // ignore if user has no clusters.read permission
      }
    };
    void loadClusters();
    return () => {
      cancelled = true;
    };
  }, [canUseAI]);

  useEffect(() => {
    if (!canUseAI || !selectedClusterId) return;
    let cancelled = false;
    const loadNamespaces = async () => {
      try {
        const res = await namespacesApi.list(selectedClusterId, { page: 1, page_size: 100 });
        if (!cancelled) {
          setNamespaces(res.items ?? []);
        }
      } catch {
        if (!cancelled) setNamespaces([]);
      }
    };
    void loadNamespaces();
    return () => {
      cancelled = true;
    };
  }, [canUseAI, selectedClusterId]);

  if (!canUseAI) return null;

  const maxAllowedRank = MODE_ORDER[runtime?.policy?.max_allowed_mode ?? 'full'];
  const pendingApprovalCount = runtime?.pending_approvals?.length ?? 0;
  const hasBackgroundRunning = isStreaming || (runtime?.active_runs?.some((r) => r.status === 'running') ?? false);
  const isActiveSessionRunning =
    isStreaming ||
    (!!activeSessionId &&
      (runtime?.active_runs?.some((r) => r.session_id === activeSessionId && r.status === 'running') ?? false));
  const pendingApprovals = approvals.filter((appr) => appr.status === 'pending');

  const handleNewSession = () => {
    resetActiveStream();
    resetAutoScroll();
    setMessages([]);
    setApprovals([]);
    setActiveSessionId(null);
  };

  const handleDeleteSession = async (sessionId: string) => {
    try {
      await aiApi.deleteSession(sessionId);
      if (activeSessionId === sessionId) {
        handleNewSession();
      }
      await refreshRuntime();
    } catch (err) {
      toast.error(normalizeApiError(err).message);
    }
  };

  const handleModeChange = async (mode: AIExecutionMode) => {
    setSelectedMode(mode);
    if (activeSessionId) {
      try {
        await aiApi.updateSession(activeSessionId, { execution_mode: mode });
      } catch (err) {
        toast.error(normalizeApiError(err).message);
      }
    }
  };

  const handleSend = async (presetText?: string) => {
    const content = (presetText ?? input).trim();
    if (!content || sendingRef.current || isStreaming || isActiveSessionRunning) return;
    if (runtime && !runtime.model_ready) {
      toast.error(t('ai.modelNotConfigured'));
      return;
    }

    sendingRef.current = true;
    setSending(true);
    const optimisticMsgId = allocateOptimisticMessageId();
    if (!presetText) setInput('');
    try {
      let sid = activeSessionId;
      if (!sid) {
        const created = await aiApi.createSession({
          title: content.slice(0, 48),
          execution_mode: selectedMode,
          context_cluster_id: selectedClusterId,
          context_namespace: selectedClusterId ? selectedNamespace : '',
        });
        sid = created.id;
        skipNextFetchSessionRef.current = sid;
        setActiveSessionId(sid);
        setSessions((prev) => [created, ...prev]);
      }

      resetAutoScroll();
      setMessages((prev) => [
        ...prev,
        {
          id: optimisticMsgId,
          session_id: sid!,
          role: 'user',
          content,
          created_at: new Date().toISOString(),
        },
      ]);

      const run = await aiApi.startRun(sid, {
        message: content,
        execution_mode: selectedMode,
        context_cluster_id: selectedClusterId,
        context_namespace: selectedClusterId ? selectedNamespace : '',
      });
      subscribeToRun(run.id, sid);
    } catch (err) {
      setMessages((prev) => prev.filter((m) => m.id !== optimisticMsgId));
      if (!presetText) setInput((prev) => prev || content);
      toast.error(normalizeApiError(err).message);
    } finally {
      sendingRef.current = false;
      setSending(false);
    }
  };

  const handleStop = async () => {
    if (!activeRunId) return;
    try {
      await aiApi.cancelRun(activeRunId);
      clearReconnectTimer();
      abortRef.current?.abort();
      subscribedSessionIdRef.current = null;
      lastSeqRef.current = 0;
      setIsStreaming(false);
      setActiveRunId(null);
    } catch (err) {
      toast.error(normalizeApiError(err).message);
    }
  };

  const handleDecideApproval = async (approvalId: string, decision: 'approve' | 'reject', reason = '') => {
    try {
      const res = await aiApi.decideApproval(approvalId, decision, reason);
      setApprovals((prev) => prev.map((a) => (a.id === approvalId ? res.approval : a)));
      void refreshRuntime();
      if (res.resume_run && activeSessionId) {
        subscribeToRun(res.resume_run.id, activeSessionId);
      } else if (activeSessionId) {
        void loadSessionDetail(activeSessionId);
      }
    } catch (err) {
      toast.error(normalizeApiError(err).message);
      if (activeSessionId) {
        void loadSessionDetail(activeSessionId);
      }
      void refreshRuntime();
    }
  };

  // ======================== 1. 收起态：右下角悬浮气泡 ========================
  if (viewMode === 'minimized') {
    return (
      <div className="fixed bottom-6 right-6 z-50">
        <button
          type="button"
          onClick={() => {
            resetAutoScroll();
            setViewMode('drawer');
            void refreshRuntime().then((rt) => {
              if (activeSessionId) {
                void loadSessionDetail(activeSessionId);
                const running = rt?.active_runs?.find(
                  (r) => r.session_id === activeSessionId && r.status === 'running',
                );
                if (running && !isStreaming) {
                  subscribeToRun(running.id, activeSessionId);
                }
              }
            });
          }}
          aria-label={t('ai.title')}
          className="group relative flex h-12 w-12 items-center justify-center rounded-full bg-primary text-primary-foreground shadow-lg transition-transform hover:scale-105 focus:outline-none focus:ring-2 focus:ring-primary focus:ring-offset-2"
        >
          {hasBackgroundRunning ? (
            <Loader2 className="h-5 w-5 animate-spin" />
          ) : (
            <Sparkles className="h-5 w-5" />
          )}

          {hasBackgroundRunning && (
            <span className="pointer-events-none absolute -inset-1 animate-ping rounded-full border-2 border-primary/50" />
          )}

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
  const runningTool = [...toolTraces].reverse().find((tr) => tr.status === 'running');
  const quickPrompts = [
    t('ai.quickPrompts.clusterHealth'),
    t('ai.quickPrompts.abnormalPods'),
    t('ai.quickPrompts.warningEvents'),
  ];

  // ======================== 2. 展开态：AGY / Codex 风格侧边栏 / 全屏 ========================
  return (
    <div
      className={cn(
        'fixed z-50 flex flex-col bg-background shadow-2xl transition-all duration-200',
        isFullscreen
          ? 'inset-0'
          : 'bottom-0 right-0 top-14 w-full max-w-[520px] border-l',
      )}
    >
      {/* 极简顶部栏 */}
      <div className="flex h-12 shrink-0 items-center justify-between gap-2 border-b px-4">
        <div className="flex min-w-0 items-center gap-2">
          <Sparkles className="h-4 w-4 shrink-0 text-primary" />
          <span className="truncate text-sm font-semibold">{t('ai.title')}</span>
          {hasBackgroundRunning && (
            <span className="inline-flex items-center gap-1 rounded-full bg-primary/10 px-2 py-0.5 text-[11px] font-medium text-primary">
              <Loader2 className="h-3 w-3 animate-spin" />
              {t('ai.running')}
            </span>
          )}
        </div>

        <div className="flex items-center gap-1">
          <Button
            size="icon"
            variant="ghost"
            className="h-7 w-7 text-muted-foreground hover:text-foreground"
            title={t('ai.newSession')}
            onClick={handleNewSession}
          >
            <MessageSquarePlus className="h-4 w-4" />
          </Button>

          {canConfigAI && (
            <Button
              size="icon"
              variant="ghost"
              className="h-7 w-7 text-muted-foreground hover:text-foreground"
              title={t('systemSettings.nav')}
              asChild
              onClick={() => setViewMode('minimized')}
            >
              <Link to={ROUTE_PATHS.SETTINGS}>
                <Settings className="h-4 w-4" />
              </Link>
            </Button>
          )}

          <Button
            size="icon"
            variant="ghost"
            className="h-7 w-7 text-muted-foreground hover:text-foreground"
            title={isFullscreen ? t('ai.exitFullscreen') : t('ai.fullscreen')}
            onClick={() => setViewMode(isFullscreen ? 'drawer' : 'fullscreen')}
          >
            {isFullscreen ? <Minimize2 className="h-4 w-4" /> : <Maximize2 className="h-4 w-4" />}
          </Button>

          <Button
            size="icon"
            variant="ghost"
            className="h-7 w-7 text-muted-foreground hover:text-foreground"
            title={t('ai.minimize')}
            onClick={() => setViewMode('minimized')}
          >
            <PanelRightClose className="h-4 w-4" />
          </Button>
        </div>
      </div>

      {/* 主体 */}
      <div className="flex min-h-0 flex-1">
        {isFullscreen && (
          <aside className="hidden w-64 shrink-0 flex-col border-r bg-muted/20 md:flex">
            <div className="flex items-center justify-between px-3 py-2.5">
              <span className="text-xs font-medium text-muted-foreground">{t('ai.historySessions')}</span>
              <Button size="sm" variant="ghost" className="h-6 px-2 text-xs" onClick={handleNewSession}>
                + {t('ai.newSession')}
              </Button>
            </div>
            <div className="flex-1 space-y-0.5 overflow-y-auto px-2 pb-3">
              {sessions.map((s) => (
                <div
                  key={s.id}
                  className={cn(
                    'group flex cursor-pointer items-center justify-between rounded-md px-2.5 py-2 text-xs transition-colors',
                    activeSessionId === s.id
                      ? 'bg-accent font-medium text-accent-foreground'
                      : 'text-muted-foreground hover:bg-muted/60 hover:text-foreground',
                  )}
                  onClick={() => {
                    resetAutoScroll();
                    setActiveSessionId(s.id);
                  }}
                >
                  <span className="truncate">{s.title || t('ai.untitledSession')}</span>
                  <button
                    type="button"
                    className="opacity-0 transition-opacity hover:text-destructive group-hover:opacity-100"
                    onClick={(e) => {
                      e.stopPropagation();
                      void handleDeleteSession(s.id);
                    }}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              ))}
            </div>
          </aside>
        )}

        {/* 对话主区 */}
        <div className="flex min-w-0 flex-1 flex-col">
          {!isFullscreen && sessions.length > 0 && (
            <div className="flex items-center gap-2 border-b bg-muted/15 px-3 py-1.5">
              <Select
                value={activeSessionId ?? 'new'}
                onValueChange={(val) => {
                  if (val === 'new') handleNewSession();
                  else {
                    resetAutoScroll();
                    setActiveSessionId(val);
                  }
                }}
              >
                <SelectTrigger className="h-7 flex-1 border-0 bg-transparent text-xs shadow-none focus:ring-0">
                  <SelectValue placeholder={t('ai.newSession')} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="new">{t('ai.newSession')}</SelectItem>
                  {sessions.map((s) => (
                    <SelectItem key={s.id} value={s.id}>
                      {s.title || t('ai.untitledSession')}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}

          {/* 消息流（居中限宽，AGY / Codex 风格） */}
          <div className="relative min-h-0 flex-1">
            <div
              ref={scrollContainerRef}
              data-testid="ai-messages-scroll"
              onScroll={handleMessagesScroll}
              onWheel={handleMessagesWheel}
              className="h-full overflow-y-auto px-4 py-5"
            >
              <div className={cn('mx-auto w-full space-y-5', isFullscreen ? 'max-w-3xl' : 'max-w-full')}>
              {runtime && !runtime.model_ready && (
                <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-800 dark:text-amber-200">
                  <p>{t('ai.modelNotConfigured')}</p>
                  {canConfigAI && (
                    <Link
                      to={ROUTE_PATHS.SETTINGS}
                      onClick={() => setViewMode('minimized')}
                      className="mt-1 inline-flex items-center font-medium underline"
                    >
                      {t('ai.goToModelSettings')}
                    </Link>
                  )}
                </div>
              )}

              {messages.length === 0 && !streamingText && toolTraces.length === 0 && approvals.length === 0 && (
                <div className="flex flex-col items-center justify-center py-12 text-center">
                  <div className="mb-3 flex h-11 w-11 items-center justify-center rounded-xl border bg-muted/40 text-primary">
                    <Bot className="h-5 w-5" />
                  </div>
                  <h3 className="text-base font-semibold tracking-tight">{t('ai.welcomeTitle')}</h3>
                  <p className="mt-1.5 max-w-md text-xs leading-relaxed text-muted-foreground">
                    {t('ai.welcomeDesc')}
                  </p>
                  <div className="mt-5 flex flex-wrap justify-center gap-2">
                    {quickPrompts.map((promptText) => (
                      <button
                        key={promptText}
                        type="button"
                        onClick={() => void handleSend(promptText)}
                        className="rounded-full border bg-muted/30 px-3 py-1.5 text-xs text-muted-foreground transition-colors hover:border-primary/40 hover:bg-accent hover:text-foreground"
                      >
                        {promptText}
                      </button>
                    ))}
                  </div>
                </div>
              )}

              {(() => {
                // 将历史消息与已处理的审批按时间线顺序混排，不再把已同意的审批堆在最底部遮挡新输出
                const resolvedApprovals = approvals.filter((a) => a.status !== 'pending');
                type TimelineEntry =
                  | { kind: 'message'; ts: number; key: string; msg: AIMessage }
                  | { kind: 'approval'; ts: number; key: string; appr: AIApproval };

                const timeline: TimelineEntry[] = [
                  ...messages
                    // 后端在批准后写入的 role=tool 记录已经由紧凑审批条体现，过滤冗余原始长输出避免刷屏
                    .filter((m) => m.role !== 'tool')
                    .map((msg) => ({
                      kind: 'message' as const,
                      ts: Date.parse(msg.created_at) || 0,
                      key: `m-${msg.id}`,
                      msg,
                    })),
                  ...resolvedApprovals.map((appr) => ({
                    kind: 'approval' as const,
                    ts: Date.parse(appr.created_at) || 0,
                    key: `a-${appr.id}`,
                    appr,
                  })),
                ].sort((a, b) => a.ts - b.ts);

                return timeline.map((entry) => {
                  if (entry.kind === 'approval') {
                    return (
                      <AiApprovalCard
                        key={entry.key}
                        approval={entry.appr}
                        onDecide={handleDecideApproval}
                      />
                    );
                  }
                  const { msg } = entry;
                  const isCopied = copiedMsgId === msg.id;
                  if (msg.role === 'user') {
                    return (
                      <div key={entry.key} className="group flex flex-col items-end gap-1">
                        <div className="max-w-[85%] rounded-2xl rounded-tr-sm bg-muted px-3.5 py-2 text-[13.5px] leading-relaxed text-foreground whitespace-pre-wrap break-words">
                          {msg.content}
                        </div>
                        <div className="flex items-center gap-0.5 pr-1 text-muted-foreground/70 transition-opacity group-hover:text-muted-foreground">
                          <button
                            type="button"
                            onClick={() => void handleCopyMessage(msg)}
                            title={isCopied ? t('ai.copied') : t('ai.copyMessage')}
                            aria-label={isCopied ? t('ai.copied') : t('ai.copyMessage')}
                            className="inline-flex h-6 w-6 items-center justify-center rounded-md transition-colors hover:bg-muted hover:text-foreground"
                          >
                            {isCopied ? (
                              <Check className="h-3.5 w-3.5 text-emerald-600" />
                            ) : (
                              <Copy className="h-3.5 w-3.5" />
                            )}
                          </button>
                          <button
                            type="button"
                            onClick={() => handleEditMessage(msg)}
                            title={t('ai.editMessage')}
                            aria-label={t('ai.editMessage')}
                            className="inline-flex h-6 w-6 items-center justify-center rounded-md transition-colors hover:bg-muted hover:text-foreground"
                          >
                            <Pencil className="h-3.5 w-3.5" />
                          </button>
                        </div>
                      </div>
                    );
                  }
                  return (
                    <div key={entry.key} className="group min-w-0 space-y-1">
                      <AiMarkdown content={msg.content} />
                      <div className="flex items-center gap-0.5 text-muted-foreground/70 transition-opacity group-hover:text-muted-foreground">
                        <button
                          type="button"
                          onClick={() => void handleCopyMessage(msg)}
                          title={isCopied ? t('ai.copied') : t('ai.copyMessage')}
                          aria-label={isCopied ? t('ai.copied') : t('ai.copyMessage')}
                          className="inline-flex h-6 w-6 items-center justify-center rounded-md transition-colors hover:bg-muted hover:text-foreground"
                        >
                          {isCopied ? (
                            <Check className="h-3.5 w-3.5 text-emerald-600" />
                          ) : (
                            <Copy className="h-3.5 w-3.5" />
                          )}
                        </button>
                      </div>
                    </div>
                  );
                });
              })()}

              {/* Codex / AGY 风格折叠式工具调用步骤条（置于流式正文上方） */}
              {toolTraces.length > 0 && (
                <div className="rounded-lg border bg-muted/20 text-xs">
                  <button
                    type="button"
                    onClick={() => setToolsExpanded((prev) => !prev)}
                    className="flex w-full items-center justify-between px-3 py-2 text-left text-muted-foreground hover:text-foreground"
                  >
                    <div className="flex min-w-0 items-center gap-2">
                      {runningTool ? (
                        <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-primary" />
                      ) : (
                        <Wrench className="h-3.5 w-3.5 shrink-0" />
                      )}
                      <span className="truncate font-medium">
                        {runningTool
                          ? t('ai.toolRunning', { name: runningTool.title || runningTool.tool })
                          : t('ai.toolSummary', { count: toolTraces.length })}
                      </span>
                    </div>
                    {toolsExpanded ? (
                      <ChevronDown className="h-3.5 w-3.5 shrink-0" />
                    ) : (
                      <ChevronRight className="h-3.5 w-3.5 shrink-0" />
                    )}
                  </button>
                  {toolsExpanded && (
                    <div className="space-y-1.5 border-t px-3 py-2">
                      {toolTraces.map((tr) => (
                        <div key={tr.id} className="flex items-start justify-between gap-3 text-[11.5px]">
                          <div className="flex min-w-0 items-center gap-1.5">
                            {tr.status === 'running' ? (
                              <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-primary" />
                            ) : tr.status === 'done' ? (
                              <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-600" />
                            ) : (
                              <XCircle className="h-3.5 w-3.5 shrink-0 text-destructive" />
                            )}
                            <span className="truncate font-mono text-foreground/90">
                              {tr.title || tr.tool}
                            </span>
                          </div>
                          {tr.summary && (
                            <span className="max-w-56 truncate text-muted-foreground" title={tr.summary}>
                              {tr.summary}
                            </span>
                          )}
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              )}

              {/* 实时 Markdown 流式输出 */}
              {streamingText && (
                <div className="min-w-0">
                  <AiMarkdown content={streamingText} />
                </div>
              )}

              {/* AGY 风格对话流内执行中状态提示，放在内容最底部避免用户误以为卡死 */}
              {isActiveSessionRunning && pendingApprovals.length === 0 && (
                <div className="flex items-center gap-2 py-1 text-[13px] text-muted-foreground">
                  <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-primary/80" />
                  <span className="animate-pulse font-medium">
                    {runningTool
                      ? t('ai.toolRunning', { name: runningTool.title || runningTool.tool })
                      : t('ai.working')}
                  </span>
                </div>
              )}

              {/* 仅待处理的审批卡片显示在最底部 */}
              {pendingApprovals.map((appr) => (
                <AiApprovalCard key={appr.id} approval={appr} onDecide={handleDecideApproval} />
              ))}
            </div>
            </div>

            {showScrollToBottom && (
              <button
                type="button"
                onClick={handleJumpToBottom}
                title={t('ai.scrollToBottom')}
                aria-label={t('ai.scrollToBottom')}
                className="absolute bottom-3 left-1/2 z-10 inline-flex h-8 w-8 -translate-x-1/2 items-center justify-center rounded-full border bg-background/95 text-muted-foreground shadow-md backdrop-blur-xs transition-colors hover:bg-accent hover:text-foreground"
              >
                <ArrowDown className="h-4 w-4" />
              </button>
            )}
          </div>

          {/* AGY / Codex 风格底部融合输入盒（Composer） */}
          <div className="shrink-0 px-4 pb-4 pt-2">
            <div className={cn('mx-auto w-full', isFullscreen ? 'max-w-3xl' : 'max-w-full')}>
              <div className="rounded-xl border bg-background shadow-xs transition-shadow focus-within:border-primary/50 focus-within:ring-2 focus-within:ring-primary/15">
                <Textarea
                  ref={inputRef}
                  value={input}
                  onChange={(e) => setInput(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.shiftKey) {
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
                      <SelectTrigger
                        className="h-7 !w-auto shrink-0 gap-1 rounded-md border border-border/60 bg-muted/40 px-2 text-[11.5px] font-medium text-foreground/90 shadow-none hover:bg-muted focus:ring-0"
                        aria-label={t('ai.modeLabel')}
                      >
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="read_only">{t('ai.modes.read_only')}</SelectItem>
                        <SelectItem value="approval" disabled={maxAllowedRank < MODE_ORDER.approval}>
                          {t('ai.modes.approval')}
                        </SelectItem>
                        <SelectItem value="full" disabled={maxAllowedRank < MODE_ORDER.full}>
                          {t('ai.modes.full')}
                        </SelectItem>
                      </SelectContent>
                    </Select>

                    {clusters.length > 0 && (
                      <Popover open={contextOpen} onOpenChange={setContextOpen}>
                        <PopoverTrigger asChild>
                          <button
                            type="button"
                            className="inline-flex h-7 max-w-[220px] shrink-0 items-center gap-1.5 rounded-md border border-border/60 bg-muted/40 px-2 text-[11.5px] font-medium text-foreground/90 transition-colors hover:bg-muted"
                            aria-label={t('ai.contextLabel')}
                          >
                            <Server className="h-3 w-3 shrink-0 text-primary/75" />
                            <span className="truncate">
                              {selectedClusterId
                                ? [
                                    clusters.find((c) => c.id === selectedClusterId)?.name ||
                                      clusters.find((c) => c.id === selectedClusterId)?.code ||
                                      selectedClusterId.slice(0, 8),
                                    selectedNamespace || t('ai.allNamespacesShort'),
                                  ].join(' / ')
                                : t('ai.allClusters')}
                            </span>
                            <ChevronDown className="h-3 w-3 shrink-0 text-muted-foreground" />
                          </button>
                        </PopoverTrigger>
                        <PopoverContent side="top" align="start" className="w-64 space-y-3 p-3">
                          <div className="space-y-1.5">
                            <div className="text-[11px] font-medium text-muted-foreground">
                              {t('clusters.nav')}
                            </div>
                            <Select
                              value={selectedClusterId || '__all__'}
                              onValueChange={(val) => {
                                const nextId = val === '__all__' ? '' : val;
                                setSelectedClusterId(nextId);
                                setSelectedNamespace('');
                                if (!nextId) setNamespaces([]);
                              }}
                            >
                              <SelectTrigger className="h-8 w-full text-xs">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                <SelectItem value="__all__">{t('ai.allClusters')}</SelectItem>
                                {clusters.map((c) => (
                                  <SelectItem key={c.id} value={c.id}>
                                    {c.name || c.code}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                          </div>

                          {selectedClusterId && (
                            <div className="space-y-1.5">
                              <div className="text-[11px] font-medium text-muted-foreground">
                                {t('namespaces.nav')}
                              </div>
                              <Select
                                value={selectedNamespace || '__all__'}
                                onValueChange={(val) => {
                                  setSelectedNamespace(val === '__all__' ? '' : val);
                                  setContextOpen(false);
                                }}
                              >
                                <SelectTrigger className="h-8 w-full text-xs">
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  <SelectItem value="__all__">{t('ai.allNamespaces')}</SelectItem>
                                  {namespaces.map((ns) => (
                                    <SelectItem key={ns.name} value={ns.name}>
                                      {ns.name}
                                    </SelectItem>
                                  ))}
                                </SelectContent>
                              </Select>
                            </div>
                          )}
                        </PopoverContent>
                      </Popover>
                    )}
                  </div>

                  {isStreaming ? (
                    <Button
                      size="icon"
                      variant="destructive"
                      className="h-7 w-7 shrink-0 rounded-lg"
                      title={t('ai.stop')}
                      onClick={() => void handleStop()}
                    >
                      <Square className="h-3.5 w-3.5 fill-current" />
                    </Button>
                  ) : (
                    <Button
                      size="icon"
                      className="h-7 w-7 shrink-0 rounded-lg"
                      disabled={!input.trim() || sending || isActiveSessionRunning}
                      title={t('ai.send')}
                      onClick={() => void handleSend()}
                    >
                      <ArrowUp className="h-4 w-4" />
                    </Button>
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
