import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  ArrowDownToLine,
  Check,
  Copy,
  Download,
  Hash,
  Pause,
  Play,
  RefreshCw,
  Search,
  Trash2,
  X,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type PodContainerStatus,
} from '@/api/modules/k8sResources';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { buildTicketedWsURL } from './terminal-utils';

const MAX_LOG_LINES = 5000;
const WS_KEEPALIVE_MS = 25_000;

function splitLogLines(raw: string): string[] {
  if (!raw) return [];
  const normalized = raw.replace(/\r\n/g, '\n');
  const parts = normalized.split('\n');
  if (parts.length > 0 && parts[parts.length - 1] === '') {
    parts.pop();
  }
  return parts;
}

function renderHighlightedLine(line: string, keyword: string) {
  if (!keyword) return line;
  const lowerLine = line.toLowerCase();
  const lowerKey = keyword.toLowerCase();
  const segments: React.ReactNode[] = [];
  let cursor = 0;
  let idx = lowerLine.indexOf(lowerKey, cursor);
  let keyCounter = 0;
  while (idx !== -1) {
    if (idx > cursor) {
      segments.push(line.slice(cursor, idx));
    }
    segments.push(
      <mark
        key={keyCounter++}
        className="rounded-xs bg-amber-400/85 px-0.5 text-zinc-950"
      >
        {line.slice(idx, idx + keyword.length)}
      </mark>,
    );
    cursor = idx + keyword.length;
    idx = lowerLine.indexOf(lowerKey, cursor);
  }
  if (cursor < line.length) {
    segments.push(line.slice(cursor));
  }
  return segments;
}

export function PodLogStreamViewer({
  clusterId,
  namespace,
  podName,
  containers,
  selectedContainer,
  onSelectContainer,
}: {
  clusterId: string;
  namespace: string;
  podName: string;
  containers: PodContainerStatus[];
  selectedContainer: string;
  onSelectContainer: (name: string) => void;
}) {
  const { t } = useTranslation();
  const [tailLines, setTailLines] = useState('200');
  const [timestamps, setTimestamps] = useState(false);
  const [previous, setPrevious] = useState(false);
  const [followLogs, setFollowLogs] = useState(false);
  const [showLineNumbers, setShowLineNumbers] = useState(true);
  const [autoScroll, setAutoScroll] = useState(true);
  const [searchQuery, setSearchQuery] = useState('');
  const [onlyMatches, setOnlyMatches] = useState(false);

  const [lines, setLines] = useState<string[]>([]);
  const [truncated, setTruncated] = useState(false);
  const [loading, setLoading] = useState(false);
  const [streamState, setStreamState] = useState<'idle' | 'connecting' | 'live' | 'error'>('idle');
  const [streamError, setStreamError] = useState('');
  const [copied, setCopied] = useState(false);

  const scrollBoxRef = useRef<HTMLDivElement | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const pingTimerRef = useRef<number | null>(null);
  const pendingLinesRef = useRef<string[]>([]);
  const flushRafRef = useRef<number | null>(null);
  const copyTimerRef = useRef<number | null>(null);
  const streamSeqRef = useRef(0);

  const clearPingTimer = useCallback(() => {
    if (pingTimerRef.current !== null) {
      window.clearInterval(pingTimerRef.current);
      pingTimerRef.current = null;
    }
  }, []);

  const clearPendingFlush = useCallback(() => {
    if (flushRafRef.current !== null) {
      window.cancelAnimationFrame(flushRafRef.current);
      flushRafRef.current = null;
    }
    pendingLinesRef.current = [];
  }, []);

  const flushPendingLines = useCallback(() => {
    if (flushRafRef.current !== null) {
      window.cancelAnimationFrame(flushRafRef.current);
      flushRafRef.current = null;
    }
    const batch = pendingLinesRef.current;
    if (batch.length === 0) return;
    pendingLinesRef.current = [];
    setLines((prev) => {
      const next = prev.concat(batch);
      if (next.length > MAX_LOG_LINES) {
        setTruncated(true);
        return next.slice(next.length - MAX_LOG_LINES);
      }
      return next;
    });
  }, []);

  const closeSocket = useCallback(() => {
    streamSeqRef.current += 1;
    clearPingTimer();
    clearPendingFlush();
    if (wsRef.current) {
      wsRef.current.close();
      wsRef.current = null;
    }
  }, [clearPingTimer, clearPendingFlush]);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
        copyTimerRef.current = null;
      }
    };
  }, []);

  const fetchSnapshot = useCallback(async () => {
    const seq = ++streamSeqRef.current;
    setLoading(true);
    setStreamError('');
    try {
      const res = await k8sResourcesApi.getPodLogs(clusterId, namespace, podName, {
        container: selectedContainer || undefined,
        tail_lines: Number.parseInt(tailLines, 10) || 200,
        timestamps,
        previous,
      });
      if (streamSeqRef.current !== seq) return;
      setLines(splitLogLines(res.content));
      setTruncated(Boolean(res.truncated));
      if (!selectedContainer && res.container) {
        onSelectContainer(res.container);
      }
    } catch (err) {
      if (streamSeqRef.current !== seq) return;
      setLines([]);
      setTruncated(false);
      setStreamError(err instanceof Error ? err.message : t('common.error'));
    } finally {
      if (streamSeqRef.current === seq) {
        setLoading(false);
      }
    }
  }, [clusterId, namespace, podName, selectedContainer, tailLines, timestamps, previous, onSelectContainer, t]);

  // 根据 followLogs 开关自动切换：快照拉取 vs WebSocket 实时日志流
  useEffect(() => {
    const liveFollow = followLogs && !previous;
    closeSocket();
    if (!liveFollow) {
      let active = true;
      queueMicrotask(() => {
        if (!active) return;
        setStreamState('idle');
        void fetchSnapshot();
      });
      return () => {
        active = false;
      };
    }

    const seq = ++streamSeqRef.current;
    let cancelled = false;
    void (async () => {
      await Promise.resolve();
      if (cancelled || streamSeqRef.current !== seq) return;
      setLines([]);
      setTruncated(false);
      setStreamError('');
      setStreamState('connecting');

      try {
        const url = await buildTicketedWsURL(
          `/clusters/${encodeURIComponent(clusterId)}/namespaces/${encodeURIComponent(namespace)}/pods/${encodeURIComponent(podName)}/logs/stream`,
          {
            container: selectedContainer || undefined,
            tail_lines: tailLines,
            timestamps: timestamps ? 'true' : undefined,
          },
        );
        if (cancelled || streamSeqRef.current !== seq) return;

        const ws = new WebSocket(url);
        wsRef.current = ws;

        ws.onopen = () => {
          if (streamSeqRef.current !== seq) {
            ws.close();
            return;
          }
          setStreamState('live');
          clearPingTimer();
          pingTimerRef.current = window.setInterval(() => {
            if (ws.readyState === WebSocket.OPEN) {
              ws.send(JSON.stringify({ type: 'ping' }));
            }
          }, WS_KEEPALIVE_MS);
        };

        ws.onmessage = (event) => {
          if (streamSeqRef.current !== seq) return;
          try {
            const msg = JSON.parse(String(event.data)) as { type?: string; data?: string };
            if (msg.type === 'log' && msg.data) {
              const incoming = splitLogLines(msg.data);
              if (incoming.length > 0) {
                pendingLinesRef.current.push(...incoming);
                if (flushRafRef.current === null) {
                  flushRafRef.current = window.requestAnimationFrame(() => {
                    flushRafRef.current = null;
                    if (streamSeqRef.current !== seq) {
                      pendingLinesRef.current = [];
                      return;
                    }
                    flushPendingLines();
                  });
                }
              }
            } else if (msg.type === 'error' && msg.data) {
              flushPendingLines();
              setStreamError(msg.data);
              setStreamState('error');
            } else if (msg.type === 'end') {
              flushPendingLines();
              setStreamState('idle');
            }
          } catch {
            // ignore malformed frame
          }
        };

        ws.onerror = () => {
          if (streamSeqRef.current !== seq) return;
          setStreamState('error');
          setStreamError(t('pods.logs.streamError'));
        };

        ws.onclose = () => {
          if (wsRef.current === ws) {
            wsRef.current = null;
            clearPingTimer();
          }
          if (streamSeqRef.current === seq) {
            flushPendingLines();
            setStreamState((cur) => (cur === 'error' ? 'error' : 'idle'));
          }
        };
      } catch (err) {
        if (cancelled || streamSeqRef.current !== seq) return;
        setStreamState('error');
        setStreamError(err instanceof Error ? err.message : t('pods.logs.streamError'));
      }
    })();

    return () => {
      cancelled = true;
      closeSocket();
    };
  }, [
    followLogs,
    previous,
    clusterId,
    namespace,
    podName,
    selectedContainer,
    tailLines,
    timestamps,
    fetchSnapshot,
    closeSocket,
    clearPingTimer,
    flushPendingLines,
    t,
  ]);

  // 自动滚底
  useEffect(() => {
    if (!autoScroll || !scrollBoxRef.current) return;
    scrollBoxRef.current.scrollTop = scrollBoxRef.current.scrollHeight;
  }, [lines, autoScroll]);

  const trimmedQuery = searchQuery.trim();
  const indexedLines = useMemo(() => {
    const lowerKey = trimmedQuery.toLowerCase();
    let matchCount = 0;
    const rows: Array<{ lineNo: number; text: string; matched: boolean }> = [];
    for (let i = 0; i < lines.length; i += 1) {
      const text = lines[i];
      const matched = lowerKey !== '' && text.toLowerCase().includes(lowerKey);
      if (matched) matchCount += 1;
      if (!onlyMatches || !lowerKey || matched) {
        rows.push({ lineNo: i + 1, text, matched });
      }
    }
    return { rows, matchCount };
  }, [lines, trimmedQuery, onlyMatches]);

  const handleScroll = () => {
    const el = scrollBoxRef.current;
    if (!el) return;
    const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    if (distanceFromBottom > 48 && autoScroll) {
      setAutoScroll(false);
    }
  };

  const handleDownload = () => {
    if (lines.length === 0) return;
    const blob = new Blob([lines.join('\n')], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${podName}-${selectedContainer || 'container'}.log`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  };

  return (
    <div className="space-y-3">
      {/* 控制栏 1：容器 / 行数 / 开关 */}
      <div className="flex flex-wrap items-center gap-3 rounded-lg border bg-muted/20 p-3">
        <div className="w-44">
          <Select value={selectedContainer} onValueChange={onSelectContainer}>
            <SelectTrigger aria-label={t('pods.logs.container')} className="h-8 text-xs">
              <SelectValue placeholder={t('pods.logs.container')} />
            </SelectTrigger>
            <SelectContent>
              {containers.map((c) => (
                <SelectItem key={`${c.init ? 'init-' : ''}${c.name}`} value={c.name}>
                  {c.name}
                  {c.init ? ` (${t('pods.detail.initTag')})` : ''}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <div className="w-32">
          <Select value={tailLines} onValueChange={setTailLines}>
            <SelectTrigger aria-label={t('pods.logs.tailLines')} className="h-8 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {['100', '200', '500', '1000'].map((n) => (
                <SelectItem key={n} value={n}>
                  {t('pods.logs.tailOption', { count: Number(n) })}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <label className="flex cursor-pointer items-center gap-1.5 text-xs">
          <Switch checked={timestamps} onCheckedChange={setTimestamps} />
          <span>{t('pods.logs.timestamps')}</span>
        </label>

        <Label className="flex cursor-pointer items-center gap-1.5 text-xs font-normal">
          <Switch
            checked={previous}
            onCheckedChange={(v) => {
              setPrevious(v);
              if (v) setFollowLogs(false);
            }}
          />
          <span>{t('pods.logs.previous')}</span>
        </Label>

        <Label className="flex cursor-pointer items-center gap-1.5 text-xs font-normal">
          <Switch
            checked={followLogs}
            disabled={previous}
            onCheckedChange={(v) => {
              setFollowLogs(v);
              if (v) setAutoScroll(true);
            }}
          />
          <span className="inline-flex items-center gap-1.5">
            {t('pods.logs.follow')}
            {followLogs && streamState === 'live' && (
              <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-600 dark:text-emerald-400">
                <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-500" />
                {t('pods.logs.live')}
              </span>
            )}
          </span>
        </Label>

        <div className="ml-auto flex items-center gap-1.5">
          {!followLogs && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => void fetchSnapshot()}
              disabled={loading}
            >
              <RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
              {t('rbac.refresh')}
            </Button>
          )}
          <Button
            size="sm"
            variant="outline"
            disabled={lines.length === 0}
            onClick={handleDownload}
          >
            <Download className="mr-1.5 h-3.5 w-3.5" />
            {t('pods.logs.download')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={lines.length === 0}
            onClick={async () => {
              if (lines.length === 0) return;
              await navigator.clipboard.writeText(lines.join('\n'));
              setCopied(true);
              toast.success(t('pods.logs.copied'));
              if (copyTimerRef.current !== null) {
                window.clearTimeout(copyTimerRef.current);
              }
              copyTimerRef.current = window.setTimeout(() => {
                copyTimerRef.current = null;
                setCopied(false);
              }, 1500);
            }}
          >
            {copied ? <Check className="mr-1.5 h-3.5 w-3.5" /> : <Copy className="mr-1.5 h-3.5 w-3.5" />}
            {t('pods.logs.copy')}
          </Button>
        </div>
      </div>

      {/* 控制栏 2：关键词搜索高亮 + 仅看匹配 + 行号 + 暂停/自动滚底 + 清屏 */}
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-[200px] flex-1">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder={t('pods.logs.searchPlaceholder')}
            className="h-8 pl-8 pr-8 text-xs"
          />
          {searchQuery && (
            <button
              type="button"
              aria-label={t('pods.terminal.clear')}
              onClick={() => setSearchQuery('')}
              className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          )}
        </div>

        {trimmedQuery && (
          <>
            <span className="text-xs text-muted-foreground">
              {t('pods.logs.matchCount', { count: indexedLines.matchCount })}
            </span>
            <Button
              size="sm"
              variant={onlyMatches ? 'secondary' : 'outline'}
              className="h-8 text-xs"
              onClick={() => setOnlyMatches((v) => !v)}
            >
              {t('pods.logs.onlyMatches')}
            </Button>
          </>
        )}

        <Button
          size="sm"
          variant={showLineNumbers ? 'secondary' : 'outline'}
          className="h-8 text-xs"
          onClick={() => setShowLineNumbers((v) => !v)}
          title={t('pods.logs.lineNumbers')}
        >
          <Hash className="mr-1 h-3.5 w-3.5" />
          {t('pods.logs.lineNumbers')}
        </Button>

        <Button
          size="sm"
          variant={autoScroll ? 'secondary' : 'outline'}
          className="h-8 text-xs"
          onClick={() => {
            setAutoScroll((prev) => {
              const next = !prev;
              if (next && scrollBoxRef.current) {
                scrollBoxRef.current.scrollTop = scrollBoxRef.current.scrollHeight;
              }
              return next;
            });
          }}
        >
          {autoScroll ? (
            <>
              <Pause className="mr-1 h-3.5 w-3.5" />
              {t('pods.logs.pauseScroll')}
            </>
          ) : (
            <>
              <Play className="mr-1 h-3.5 w-3.5" />
              {t('pods.logs.resumeScroll')}
            </>
          )}
        </Button>

        <Button
          size="sm"
          variant="outline"
          className="h-8 text-xs"
          onClick={() => {
            if (scrollBoxRef.current) {
              scrollBoxRef.current.scrollTop = scrollBoxRef.current.scrollHeight;
            }
          }}
          title={t('pods.logs.scrollBottom')}
        >
          <ArrowDownToLine className="h-3.5 w-3.5" />
        </Button>

        <Button
          size="sm"
          variant="outline"
          className="h-8 text-xs"
          disabled={lines.length === 0}
          onClick={() => {
            clearPendingFlush();
            setLines([]);
          }}
          title={t('pods.terminal.clear')}
        >
          <Trash2 className="h-3.5 w-3.5" />
        </Button>
      </div>

      {streamError && (
        <p className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
          {streamError}
        </p>
      )}

      {truncated && (
        <p className="rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300">
          {t('pods.logs.truncated')}
        </p>
      )}

      <div
        ref={scrollBoxRef}
        onScroll={handleScroll}
        className="max-h-[480px] min-h-[280px] overflow-auto overscroll-contain rounded-lg border bg-zinc-950 p-3 font-mono text-xs leading-relaxed text-zinc-100"
      >
        {loading && !followLogs ? (
          <div className="text-zinc-400">{t('rbac.loading')}</div>
        ) : indexedLines.rows.length === 0 ? (
          <div className="text-zinc-400">
            {followLogs && streamState === 'connecting'
              ? t('pods.terminal.status.connecting')
              : t('pods.logs.empty')}
          </div>
        ) : (
          <div className="space-y-0.5">
            {indexedLines.rows.map((row) => (
              <div
                key={row.lineNo}
                className={`flex gap-3 whitespace-pre-wrap break-all ${
                  row.matched ? 'rounded-xs bg-amber-500/10' : ''
                }`}
              >
                {showLineNumbers && (
                  <span className="w-10 shrink-0 select-none text-right text-zinc-500">
                    {row.lineNo}
                  </span>
                )}
                <span className="min-w-0 flex-1">
                  {renderHighlightedLine(row.text, trimmedQuery)}
                </span>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
