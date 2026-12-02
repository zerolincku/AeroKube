import { useCallback, useEffect, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import {
  ArrowUp,
  Bot,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Loader2,
  Maximize2,
  MessageSquarePlus,
  Minimize2,
  PanelRightClose,
  Server,
  Settings,
  Sparkles,
  Square,
  Trash2,
  Wrench,
  X,
  XCircle,
} from 'lucide-react';
import {
  aiApi,
  streamAIRunEvents,
  type AIApproval,
  type AIExecutionMode,
  type AIMessage,
  type AIRun,
  type AIRuntimeInfo,
  type AISession,
} from '@/api/modules/ai';
import { can } from '@/api/modules/rbac';
import { clustersApi, type Cluster } from '@/api/modules/clusters';
import { normalizeApiError } from '@/api/error';
import { ROUTE_PATHS } from '@/config/paths';
import { useStore } from '@/store/useStore';
import { Button } from '@/components/ui/button';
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
  const [selectedClusterId, setSelectedClusterId] = useState<string>(activeClusterId || '');
  const [selectedNamespace, setSelectedNamespace] = useState<string>(activeNamespace || '');

  const [activeRunId, setActiveRunId] = useState<string | null>(null);
  const [isStreaming, setIsStreaming] = useState(false);
  const [streamingText, setStreamingText] = useState('');
  const [toolTraces, setToolTraces] = useState<ToolTraceItem[]>([]);
  const [toolsExpanded, setToolsExpanded] = useState(true);

  const viewModeRef = useRef(viewMode);
  useEffect(() => {
    viewModeRef.current = viewMode;
  }, [viewMode]);

  // 防止新建会话并刚发送首条消息时，useEffect 重复拉取覆盖乐观消息造成重复气泡
  const skipNextFetchSessionRef = useRef<string | null>(null);
  const abortRef = useRef<AbortController | null>(null);
  const scrollEndRef = useRef<HTMLDivElement | null>(null);

  const scrollToBottom = useCallback(() => {
    scrollEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, []);

  useEffect(() => {
    if (viewMode !== 'minimized') {
      scrollToBottom();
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

  const subscribeToRun = useCallback(
    (runId: string, sessionId: string) => {
      abortRef.current?.abort();
      const ctrl = new AbortController();
      abortRef.current = ctrl;
      setActiveRunId(runId);
      setIsStreaming(true);
      setStreamingText('');
      setToolTraces([]);
      setToolsExpanded(true);

      void streamAIRunEvents(
        runId,
        0,
        (ev) => {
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
              const appr = ev.data as unknown as AIApproval;
              setApprovals((prev) => (prev.some((a) => a.id === appr.id) ? prev : [...prev, appr]));
              setIsStreaming(false);
              void refreshRuntime();
              if (viewModeRef.current === 'minimized') {
                toast.info(t('ai.approval.toastRequired', { summary: appr.summary || appr.tool_name }), {
                  action: {
                    label: t('ai.approval.toastView'),
                    onClick: () => {
                      setActiveSessionId(sessionId);
                      setViewMode('drawer');
                    },
                  },
                });
              }
              break;
            }
            case 'run_completed': {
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
                      setActiveSessionId(sessionId);
                      setViewMode('drawer');
                    },
                  },
                });
              }
              break;
            }
            case 'run_failed': {
              setIsStreaming(false);
              setActiveRunId(null);
              const errMsg = typeof ev.data.error === 'string' ? ev.data.error : t('ai.runFailed');
              toast.error(errMsg);
              void loadSessionDetail(sessionId);
              void refreshRuntime();
              break;
            }
            case 'run_cancelled': {
              setIsStreaming(false);
              setActiveRunId(null);
              void loadSessionDetail(sessionId);
              void refreshRuntime();
              break;
            }
          }
        },
        ctrl.signal,
      ).catch(() => {
        if (!ctrl.signal.aborted) {
          setIsStreaming(false);
        }
      });
    },
    [loadSessionDetail, refreshRuntime, setActiveSessionId, setViewMode, t],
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
        // ai-agent service may be offline in local dev
      }
    };
    void init();
    return () => {
      mounted = false;
      abortRef.current?.abort();
    };
  }, [canUseAI]); // eslint-disable-line react-hooks/exhaustive-deps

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

  if (!canUseAI) return null;

  const maxAllowedRank = MODE_ORDER[runtime?.policy?.max_allowed_mode ?? 'full'];
  const pendingApprovalCount = runtime?.pending_approvals?.length ?? 0;
  const hasBackgroundRunning = isStreaming || (runtime?.active_runs?.some((r) => r.status === 'running') ?? false);

  const handleNewSession = () => {
    abortRef.current?.abort();
    setIsStreaming(false);
    setActiveRunId(null);
    setStreamingText('');
    setToolTraces([]);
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
    if (!content || isStreaming) return;
    if (runtime && !runtime.model_ready) {
      toast.error(t('ai.modelNotConfigured'));
      return;
    }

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

      setMessages((prev) => [
        ...prev,
        {
          id: Date.now(),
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
      toast.error(normalizeApiError(err).message);
    }
  };

  const handleStop = async () => {
    if (!activeRunId) return;
    try {
      await aiApi.cancelRun(activeRunId);
      abortRef.current?.abort();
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
    }
  };

  // ======================== 1. 收起态：右下角悬浮气泡 ========================
  if (viewMode === 'minimized') {
    return (
      <div className="fixed bottom-6 right-6 z-50">
        <button
          type="button"
          onClick={() => {
            setViewMode('drawer');
            void refreshRuntime();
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
                  onClick={() => setActiveSessionId(s.id)}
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
                  else setActiveSessionId(val);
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
          <div className="flex-1 overflow-y-auto px-4 py-5">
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

              {messages.map((msg) => {
                if (msg.role === 'user') {
                  return (
                    <div key={msg.id} className="flex justify-end">
                      <div className="max-w-[85%] rounded-2xl rounded-tr-sm bg-muted px-3.5 py-2 text-[13.5px] leading-relaxed text-foreground whitespace-pre-wrap break-words">
                        {msg.content}
                      </div>
                    </div>
                  );
                }
                if (msg.role === 'tool') {
                  return (
                    <div
                      key={msg.id}
                      className="rounded-lg border bg-muted/25 px-3 py-2 font-mono text-[11.5px] text-muted-foreground whitespace-pre-wrap break-words"
                    >
                      {msg.content}
                    </div>
                  );
                }
                return (
                  <div key={msg.id} className="min-w-0">
                    <AiMarkdown content={msg.content} />
                  </div>
                );
              })}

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

              {/* 对话窗口内联审批卡片 */}
              {approvals.map((appr) => (
                <AiApprovalCard key={appr.id} approval={appr} onDecide={handleDecideApproval} />
              ))}

              <div ref={scrollEndRef} />
            </div>
          </div>

          {/* AGY / Codex 风格底部融合输入盒（Composer） */}
          <div className="shrink-0 px-4 pb-4 pt-2">
            <div className={cn('mx-auto w-full', isFullscreen ? 'max-w-3xl' : 'max-w-full')}>
              <div className="rounded-xl border bg-background shadow-xs transition-shadow focus-within:border-primary/50 focus-within:ring-2 focus-within:ring-primary/15">
                <Textarea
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
                <div className="flex items-center justify-between gap-2 px-2.5 pb-2 pt-1">
                  <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                    <Select value={selectedMode} onValueChange={(v) => void handleModeChange(v as AIExecutionMode)}>
                      <SelectTrigger
                        className="h-7 w-auto gap-1 rounded-md border-0 bg-muted/60 px-2 text-[11.5px] font-medium shadow-none hover:bg-muted focus:ring-0"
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
                      <Select
                        value={selectedClusterId || '__all__'}
                        onValueChange={(val) => {
                          const nextId = val === '__all__' ? '' : val;
                          setSelectedClusterId(nextId);
                          if (nextId !== activeClusterId) {
                            setSelectedNamespace('');
                          } else {
                            setSelectedNamespace(activeNamespace || '');
                          }
                        }}
                      >
                        <SelectTrigger
                          className="h-7 max-w-[200px] gap-1.5 rounded-md border-0 bg-muted/60 px-2 text-[11.5px] font-medium shadow-none hover:bg-muted focus:ring-0"
                          aria-label={t('ai.contextLabel')}
                        >
                          <Server className="h-3 w-3 shrink-0 text-primary/70" />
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
                    )}

                    {selectedClusterId && selectedNamespace && (
                      <span className="inline-flex max-w-36 items-center gap-1 rounded-md bg-muted/60 px-2 py-1 text-[11px] text-muted-foreground">
                        <span className="truncate font-mono">{selectedNamespace}</span>
                        <button
                          type="button"
                          onClick={() => setSelectedNamespace('')}
                          className="hover:text-foreground"
                          aria-label={t('ai.clearContext')}
                        >
                          <X className="h-3 w-3" />
                        </button>
                      </span>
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
                      disabled={!input.trim()}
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
