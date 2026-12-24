import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  ArrowDownToLine, Broom, CaseSensitive, Check, ChevronDown, ChevronUp, Copy, Download,
  Hash, Maximize2, Minimize2, Pause, Play, RefreshCw, Regex, RotateCw, Search, WrapText, X,
} from 'lucide-react';
import { toast } from 'sonner';
import { k8sResourcesApi, type PodContainerStatus } from '@/api/modules/k8sResources';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { buildTicketedWsURL, WS_KEEPALIVE_MS } from './terminal-utils';

const MAX_LOG_LINES = 5000;
const TAIL_LINE_OPTIONS = ['100', '200', '500', '1000', '2000'] as const;
const SINCE_OPTIONS = [
  { value: '0', labelKey: 'pods.logs.sinceAll', defaultLabel: 'All Time' },
  { value: '300', label: '5m' },
  { value: '900', label: '15m' },
  { value: '3600', label: '1h' },
  { value: '21600', label: '6h' },
] as const;
const MAX_WS_RECONNECT_ATTEMPTS = 5;

function splitLogLines(raw: string): string[] {
  if (!raw) return [];
  const parts = raw.replace(/\r\n/g, '\n').split('\n');
  if (parts.length > 0 && parts[parts.length - 1] === '') parts.pop();
  return parts;
}

interface AnsiStyle {
  fg?: string;
  bg?: string;
  bold?: boolean;
  dim?: boolean;
  italic?: boolean;
  underline?: boolean;
}

interface AnsiSegment {
  text: string;
  style: AnsiStyle;
}

const FG_CLASSES: Record<number, string> = {
  30: 'text-zinc-500',
  31: 'text-red-400',
  32: 'text-emerald-400',
  33: 'text-amber-300',
  34: 'text-sky-400',
  35: 'text-fuchsia-400',
  36: 'text-cyan-400',
  37: 'text-zinc-200',
  90: 'text-zinc-400',
  91: 'text-rose-400',
  92: 'text-green-300',
  93: 'text-yellow-200',
  94: 'text-blue-300',
  95: 'text-purple-300',
  96: 'text-teal-300',
  97: 'text-white',
};

const BG_CLASSES: Record<number, string> = {
  40: 'bg-zinc-900',
  41: 'bg-red-950/80',
  42: 'bg-emerald-950/80',
  43: 'bg-amber-950/80',
  44: 'bg-sky-950/80',
  45: 'bg-fuchsia-950/80',
  46: 'bg-cyan-950/80',
  47: 'bg-zinc-700',
  100: 'bg-zinc-800',
  101: 'bg-rose-900/70',
  102: 'bg-green-900/70',
  103: 'bg-yellow-900/70',
  104: 'bg-blue-900/70',
  105: 'bg-purple-900/70',
  106: 'bg-teal-900/70',
  107: 'bg-zinc-600',
};

// eslint-disable-next-line no-control-regex
const ANSI_TOKEN_RE = /\x1b(?:\[([0-9;?]*)([A-Za-z])|\][^\x07]*(?:\x07|\x1b\\))/g;

function applySgrCodes(current: AnsiStyle, params: string): AnsiStyle {
  if (!params) return {};
  let next: AnsiStyle = { ...current };
  const codes = params.split(';').map((s) => (s === '' ? 0 : Number.parseInt(s, 10)));
  for (let i = 0; i < codes.length; i += 1) {
    const code = codes[i];
    if (Number.isNaN(code) || code === 0) {
      next = {};
      continue;
    }
    if (code === 1) next.bold = true;
    else if (code === 2) next.dim = true;
    else if (code === 3) next.italic = true;
    else if (code === 4) next.underline = true;
    else if (code === 22) { delete next.bold; delete next.dim; }
    else if (code === 23) delete next.italic;
    else if (code === 24) delete next.underline;
    else if (code === 39) delete next.fg;
    else if (code === 49) delete next.bg;
    else if (FG_CLASSES[code]) next.fg = FG_CLASSES[code];
    else if (BG_CLASSES[code]) next.bg = BG_CLASSES[code];
    else if ((code === 38 || code === 48) && codes[i + 1] === 5) i += 2;
    else if ((code === 38 || code === 48) && codes[i + 1] === 2) i += 4;
  }
  return next;
}

function parseAnsiSegments(line: string): AnsiSegment[] {
  if (!line.includes('\x1b')) return [{ text: line, style: {} }];
  const segments: AnsiSegment[] = [];
  let style: AnsiStyle = {};
  let cursor = 0;
  ANSI_TOKEN_RE.lastIndex = 0;
  let match: RegExpExecArray | null;
  while ((match = ANSI_TOKEN_RE.exec(line)) !== null) {
    if (match.index > cursor) {
      segments.push({ text: line.slice(cursor, match.index), style });
    }
    if (match[2] === 'm') {
      style = applySgrCodes(style, match[1] ?? '');
    }
    cursor = match.index + match[0].length;
  }
  if (cursor < line.length) {
    segments.push({ text: line.slice(cursor), style });
  }
  return segments;
}

function ansiClassName(style: AnsiStyle): string {
  return [
    style.fg,
    style.bg,
    style.bold ? 'font-bold' : '',
    style.dim ? 'opacity-70' : '',
    style.italic ? 'italic' : '',
    style.underline ? 'underline' : '',
  ].filter(Boolean).join(' ');
}

function stripAnsi(line: string): string {
  if (!line.includes('\x1b')) return line;
  return line.replace(ANSI_TOKEN_RE, '');
}

type SearchMatcher =
  | { kind: 'none' }
  | { kind: 'invalid'; message: string }
  | { kind: 'regex'; testRegex: RegExp; splitRegex: RegExp }
  | { kind: 'text'; query: string; caseSensitive: boolean };

function buildSearchMatcher(query: string, useRegex: boolean, caseSensitive: boolean): SearchMatcher {
  const trimmed = query.trim();
  if (!trimmed) return { kind: 'none' };
  if (useRegex) {
    try {
      const flags = caseSensitive ? '' : 'i';
      const globalFlags = caseSensitive ? 'g' : 'gi';
      return {
        kind: 'regex',
        testRegex: new RegExp(trimmed, flags),
        splitRegex: new RegExp(trimmed, globalFlags),
      };
    } catch (err) {
      return { kind: 'invalid', message: err instanceof Error ? err.message : 'Invalid regex' };
    }
  }
  return { kind: 'text', query: trimmed, caseSensitive };
}

function matchesSearch(plainLine: string, matcher: SearchMatcher): boolean {
  if (matcher.kind === 'regex') return matcher.testRegex.test(plainLine);
  if (matcher.kind === 'text') {
    return matcher.caseSensitive
      ? plainLine.includes(matcher.query)
      : plainLine.toLowerCase().includes(matcher.query.toLowerCase());
  }
  return false;
}

function renderSegmentWithHighlight(
  text: string,
  matcher: SearchMatcher,
  isActiveRow: boolean,
  keyPrefix: string,
): React.ReactNode {
  if (matcher.kind === 'none' || matcher.kind === 'invalid' || !text) return text;

  const markClass = isActiveRow
    ? 'rounded-xs bg-orange-400 px-0.5 text-zinc-950 ring-1 ring-amber-200'
    : 'rounded-xs bg-amber-400/85 px-0.5 text-zinc-950';

  if (matcher.kind === 'regex') {
    const out: React.ReactNode[] = [];
    const re = new RegExp(matcher.splitRegex.source, matcher.splitRegex.flags);
    let cursor = 0;
    let k = 0;
    let m: RegExpExecArray | null;
    while ((m = re.exec(text)) !== null) {
      if (m[0].length === 0) {
        re.lastIndex += 1;
        continue;
      }
      if (m.index > cursor) out.push(text.slice(cursor, m.index));
      out.push(<mark key={`${keyPrefix}-m-${k++}`} className={markClass}>{m[0]}</mark>);
      cursor = m.index + m[0].length;
    }
    if (cursor < text.length) out.push(text.slice(cursor));
    return out.length ? out : text;
  }

  const haystack = matcher.caseSensitive ? text : text.toLowerCase();
  const needle = matcher.caseSensitive ? matcher.query : matcher.query.toLowerCase();
  const out: React.ReactNode[] = [];
  let cursor = 0;
  let idx = haystack.indexOf(needle, 0);
  let k = 0;
  while (idx !== -1) {
    if (idx > cursor) out.push(text.slice(cursor, idx));
    out.push(<mark key={`${keyPrefix}-m-${k++}`} className={markClass}>{text.slice(idx, idx + needle.length)}</mark>);
    cursor = idx + needle.length;
    idx = haystack.indexOf(needle, cursor);
  }
  if (cursor < text.length) out.push(text.slice(cursor));
  return out;
}

function renderLogLine(line: string, matcher: SearchMatcher, isActiveRow: boolean) {
  const segments = parseAnsiSegments(line);
  return segments.map((seg, idx) => {
    const cls = ansiClassName(seg.style);
    const content = renderSegmentWithHighlight(seg.text, matcher, isActiveRow, `seg-${idx}`);
    return cls ? <span key={idx} className={cls}>{content}</span> : <span key={idx}>{content}</span>;
  });
}

export function PodLogStreamViewer({
  clusterId, namespace, podName, containers, selectedContainer, onSelectContainer,
}: {
  clusterId: string; namespace: string; podName: string;
  containers: PodContainerStatus[]; selectedContainer: string; onSelectContainer: (name: string) => void;
}) {
  const { t } = useTranslation();
  const [localContainer, setLocalContainer] = useState('');
  const activeContainer = localContainer || selectedContainer;
  const isAllContainers = activeContainer === '__all__' && containers.length > 1;
  const [tailLines, setTailLines] = useState('200');
  const [sinceSeconds, setSinceSeconds] = useState('0');
  const [timestamps, setTimestamps] = useState(false);
  const [previous, setPrevious] = useState(false);
  const [followLogs, setFollowLogs] = useState(false);
  const [showLineNumbers, setShowLineNumbers] = useState(true);
  const [wordWrap, setWordWrap] = useState(true);
  const [autoScroll, setAutoScroll] = useState(true);
  const [fullscreen, setFullscreen] = useState(false);
  const [searchQuery, setSearchQuery] = useState('');
  const [useRegex, setUseRegex] = useState(false);
  const [caseSensitive, setCaseSensitive] = useState(false);
  const [onlyMatches, setOnlyMatches] = useState(false);
  const [activeMatchIdx, setActiveMatchIdx] = useState(0);
  const [lines, setLines] = useState<string[]>([]);
  const [truncated, setTruncated] = useState(false);
  const [loading, setLoading] = useState(false);
  const [streamState, setStreamState] = useState<'idle' | 'connecting' | 'live' | 'reconnecting' | 'error'>('idle');
  const [streamError, setStreamError] = useState('');
  const [reconnectNonce, setReconnectNonce] = useState(0);
  const [copied, setCopied] = useState(false);

  const scrollBoxRef = useRef<HTMLDivElement | null>(null);
  const rowRefs = useRef<Map<number, HTMLDivElement>>(new Map());
  const wsRef = useRef<WebSocket | null>(null);
  const pingTimerRef = useRef<number | null>(null);
  const reconnectTimerRef = useRef<number | null>(null);
  const reconnectAttemptRef = useRef(0);
  const pendingLinesRef = useRef<string[]>([]);
  const flushRafRef = useRef<number | null>(null);
  const copyTimerRef = useRef<number | null>(null);
  const streamSeqRef = useRef(0);
  const linesRef = useRef<string[]>([]);

  const clearPendingFlush = useCallback(() => {
    if (flushRafRef.current !== null) { window.cancelAnimationFrame(flushRafRef.current); flushRafRef.current = null; }
    pendingLinesRef.current = [];
  }, []);

  const flushPendingLines = useCallback(() => {
    if (flushRafRef.current !== null) { window.cancelAnimationFrame(flushRafRef.current); flushRafRef.current = null; }
    const batch = pendingLinesRef.current;
    if (!batch.length) return;
    pendingLinesRef.current = [];
    const combined = linesRef.current.concat(batch);
    const overflowed = combined.length > MAX_LOG_LINES;
    const nextLines = overflowed ? combined.slice(combined.length - MAX_LOG_LINES) : combined;
    linesRef.current = nextLines;
    setLines(nextLines);
    if (overflowed) setTruncated(true);
  }, []);

  const closeSocket = useCallback(() => {
    streamSeqRef.current += 1;
    if (pingTimerRef.current !== null) { window.clearInterval(pingTimerRef.current); pingTimerRef.current = null; }
    if (reconnectTimerRef.current !== null) { window.clearTimeout(reconnectTimerRef.current); reconnectTimerRef.current = null; }
    clearPendingFlush();
    if (wsRef.current) { wsRef.current.close(); wsRef.current = null; }
  }, [clearPendingFlush]);

  useEffect(() => () => {
    if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
    if (reconnectTimerRef.current !== null) window.clearTimeout(reconnectTimerRef.current);
  }, []);

  useEffect(() => {
    if (!fullscreen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setFullscreen(false);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [fullscreen]);

  const fetchSnapshot = useCallback(async () => {
    const seq = ++streamSeqRef.current;
    setLoading(true); setStreamError('');
    try {
      const sinceVal = Number.parseInt(sinceSeconds, 10);
      const containerParam = isAllContainers ? '__all__' : (activeContainer || undefined);
      const res = await k8sResourcesApi.getPodLogs(clusterId, namespace, podName, {
        container: containerParam,
        tail_lines: Number.parseInt(tailLines, 10) || 200,
        timestamps,
        previous,
        since_seconds: sinceVal > 0 ? sinceVal : undefined,
      });
      if (streamSeqRef.current !== seq) return;
      const next = splitLogLines(res.content);
      linesRef.current = next;
      setLines(next);
      setTruncated(Boolean(res.truncated));
      if (!activeContainer && res.container && res.container !== '__all__') {
        onSelectContainer(res.container);
      }
      if (followLogs && isAllContainers) {
        setStreamState('live');
      }
    } catch (err) {
      if (streamSeqRef.current !== seq) return;
      linesRef.current = [];
      setLines([]); setTruncated(false);
      setStreamError(err instanceof Error ? err.message : t('common.error'));
      if (followLogs && isAllContainers) {
        setStreamState('error');
      }
    } finally { if (streamSeqRef.current === seq) setLoading(false); }
  }, [clusterId, namespace, podName, activeContainer, isAllContainers, followLogs, tailLines, sinceSeconds, timestamps, previous, onSelectContainer, t]);

  useEffect(() => {
    closeSocket();
    if (!followLogs || previous) {
      reconnectAttemptRef.current = 0;
      let active = true;
      queueMicrotask(() => { if (active) { setStreamState('idle'); void fetchSnapshot(); } });
      return () => { active = false; };
    }
    if (isAllContainers) {
      reconnectAttemptRef.current = 0;
      let active = true;
      queueMicrotask(() => {
        if (!active) return;
        setStreamState('connecting');
        void fetchSnapshot();
      });
      const pollId = window.setInterval(() => {
        if (active) void fetchSnapshot();
      }, 2500);
      return () => {
        active = false;
        window.clearInterval(pollId);
      };
    }
    const seq = ++streamSeqRef.current;
    let cancelled = false;
    reconnectAttemptRef.current = 0;

    const openStream = async (isReconnect: boolean) => {
      await Promise.resolve();
      if (cancelled || streamSeqRef.current !== seq) return;
      if (!isReconnect) {
        linesRef.current = [];
        setLines([]);
        setTruncated(false);
      }
      setStreamError('');
      setStreamState(isReconnect ? 'reconnecting' : 'connecting');
      let endedCleanly = false;
      try {
        const sinceVal = Number.parseInt(sinceSeconds, 10);
        const url = await buildTicketedWsURL(
          `/clusters/${encodeURIComponent(clusterId)}/namespaces/${encodeURIComponent(namespace)}/pods/${encodeURIComponent(podName)}/logs/stream`,
          {
            container: activeContainer || undefined,
            tail_lines: tailLines,
            timestamps: timestamps ? 'true' : undefined,
            since_seconds: sinceVal > 0 ? String(sinceVal) : undefined,
          },
        );
        if (cancelled || streamSeqRef.current !== seq) return;
        const ws = new WebSocket(url);
        wsRef.current = ws;
        ws.onopen = () => {
          if (streamSeqRef.current !== seq) { ws.close(); return; }
          reconnectAttemptRef.current = 0;
          if (isReconnect) {
            linesRef.current = [];
            setLines([]);
            setTruncated(false);
          }
          setStreamState('live');
          pingTimerRef.current = window.setInterval(() => { if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: 'ping' })); }, WS_KEEPALIVE_MS);
        };
        ws.onmessage = (event) => {
          if (streamSeqRef.current !== seq) return;
          try {
            const msg = JSON.parse(String(event.data)) as { type?: string; data?: string };
            if (msg.type === 'log' && msg.data) {
              const incoming = splitLogLines(msg.data);
              if (incoming.length) {
                pendingLinesRef.current.push(...incoming);
                if (flushRafRef.current === null) {
                  flushRafRef.current = window.requestAnimationFrame(() => {
                    flushRafRef.current = null;
                    if (streamSeqRef.current === seq) flushPendingLines(); else pendingLinesRef.current = [];
                  });
                }
              }
            } else if (msg.type === 'error' && msg.data) {
              flushPendingLines();
              setStreamError(msg.data);
              setStreamState('error');
            } else if (msg.type === 'end') {
              endedCleanly = true;
              flushPendingLines();
              setStreamState('idle');
            }
          } catch { /* ignore */ }
        };
        ws.onerror = () => {
          if (streamSeqRef.current === seq) {
            setStreamError(t('pods.logs.streamError'));
          }
        };
        ws.onclose = () => {
          if (wsRef.current === ws) {
            wsRef.current = null;
            if (pingTimerRef.current !== null) { window.clearInterval(pingTimerRef.current); pingTimerRef.current = null; }
          }
          if (cancelled || streamSeqRef.current !== seq) return;
          flushPendingLines();
          if (endedCleanly) {
            setStreamState('idle');
            return;
          }
          if (reconnectAttemptRef.current < MAX_WS_RECONNECT_ATTEMPTS) {
            const delayMs = Math.min(1000 * 2 ** reconnectAttemptRef.current, 15000);
            reconnectAttemptRef.current += 1;
            setStreamState('reconnecting');
            reconnectTimerRef.current = window.setTimeout(() => {
              reconnectTimerRef.current = null;
              if (!cancelled && streamSeqRef.current === seq) void openStream(true);
            }, delayMs);
          } else {
            setStreamState('error');
            setStreamError((prev) => prev || t('pods.logs.streamError'));
          }
        };
      } catch (err) {
        if (!cancelled && streamSeqRef.current === seq) {
          setStreamState('error');
          setStreamError(err instanceof Error ? err.message : t('pods.logs.streamError'));
        }
      }
    };

    void openStream(false);
    return () => { cancelled = true; closeSocket(); };
  }, [followLogs, previous, isAllContainers, clusterId, namespace, podName, activeContainer, tailLines, sinceSeconds, timestamps, reconnectNonce, fetchSnapshot, closeSocket, flushPendingLines, t]);

  useEffect(() => {
    if (autoScroll && scrollBoxRef.current) scrollBoxRef.current.scrollTop = scrollBoxRef.current.scrollHeight;
  }, [lines, autoScroll]);

  const matcher = useMemo(
    () => buildSearchMatcher(searchQuery, useRegex, caseSensitive),
    [searchQuery, useRegex, caseSensitive],
  );

  const indexedLines = useMemo(() => {
    const matchedLineNos: number[] = [];
    const rows: Array<{ lineNo: number; text: string; matched: boolean }> = [];
    const activeSearch = matcher.kind === 'regex' || matcher.kind === 'text';
    lines.forEach((text, i) => {
      const plain = activeSearch ? stripAnsi(text) : text;
      const matched = activeSearch && matchesSearch(plain, matcher);
      const lineNo = i + 1;
      if (matched) matchedLineNos.push(lineNo);
      if (!onlyMatches || !activeSearch || matched) rows.push({ lineNo, text, matched });
    });
    return { rows, matchedLineNos, matchCount: matchedLineNos.length };
  }, [lines, matcher, onlyMatches]);

  const safeActiveMatchIdx = indexedLines.matchedLineNos.length > 0
    ? Math.min(activeMatchIdx, indexedLines.matchedLineNos.length - 1)
    : 0;
  const activeMatchLineNo = indexedLines.matchedLineNos[safeActiveMatchIdx] ?? null;

  const jumpToMatch = (nextIdx: number) => {
    const total = indexedLines.matchedLineNos.length;
    if (total === 0) return;
    const wrapped = ((nextIdx % total) + total) % total;
    setActiveMatchIdx(wrapped);
    setAutoScroll(false);
    const targetLineNo = indexedLines.matchedLineNos[wrapped];
    rowRefs.current.get(targetLineNo)?.scrollIntoView({ block: 'nearest' });
  };

  const scrollToBottom = () => { if (scrollBoxRef.current) scrollBoxRef.current.scrollTop = scrollBoxRef.current.scrollHeight; };

  const [downloadingFull, setDownloadingFull] = useState(false);

  const handleDownload = async () => {
    setDownloadingFull(true);
    try {
      const sinceVal = Number.parseInt(sinceSeconds, 10);
      const blob = await k8sResourcesApi.downloadPodLogs(clusterId, namespace, podName, {
        container: isAllContainers ? '__all__' : (activeContainer || undefined),
        timestamps,
        previous,
        since_seconds: sinceVal > 0 ? sinceVal : undefined,
      });
      const url = URL.createObjectURL(blob);
      const suffix = isAllContainers ? 'all' : (activeContainer || 'all');
      const a = Object.assign(document.createElement('a'), { href: url, download: `${podName}-${suffix}.log` });
      document.body.appendChild(a); a.click(); a.remove(); URL.revokeObjectURL(url);
    } catch {
      if (!lines.length) return;
      const suffix = isAllContainers ? 'all' : (activeContainer || 'container');
      const url = URL.createObjectURL(new Blob([lines.map(stripAnsi).join('\n')], { type: 'text/plain;charset=utf-8' }));
      const a = Object.assign(document.createElement('a'), { href: url, download: `${podName}-${suffix}.log` });
      document.body.appendChild(a); a.click(); a.remove(); URL.revokeObjectURL(url);
    } finally {
      setDownloadingFull(false);
    }
  };

  return (
    <div className={fullscreen ? 'fixed inset-0 z-50 flex flex-col gap-3 bg-background p-4' : 'space-y-3'}>
      <div className="flex flex-wrap items-center gap-3 rounded-lg border bg-muted/20 p-3">
        <div className="w-44">
          <Select
            value={activeContainer}
            onValueChange={(value) => {
              setLocalContainer(value);
              if (value !== '__all__') onSelectContainer(value);
            }}
          >
            <SelectTrigger aria-label={t('pods.logs.container')} className="h-8 text-xs"><SelectValue placeholder={t('pods.logs.container')} /></SelectTrigger>
            <SelectContent>
              {containers.length > 1 && (
                <SelectItem value="__all__">{t('pods.logs.allContainers', { defaultValue: 'All Containers' })}</SelectItem>
              )}
              {containers.map((c) => <SelectItem key={`${c.init ? 'init-' : ''}${c.name}`} value={c.name}>{c.name}{c.init ? ` (${t('pods.detail.initTag')})` : ''}</SelectItem>)}
            </SelectContent>
          </Select>
        </div>
        <div className="w-32">
          <Select value={tailLines} onValueChange={setTailLines}>
            <SelectTrigger aria-label={t('pods.logs.tailLines')} className="h-8 text-xs"><SelectValue /></SelectTrigger>
            <SelectContent>{TAIL_LINE_OPTIONS.map((n) => <SelectItem key={n} value={n}>{t('pods.logs.tailOption', { count: Number(n) })}</SelectItem>)}</SelectContent>
          </Select>
        </div>
        <div className="w-28">
          <Select value={sinceSeconds} onValueChange={setSinceSeconds}>
            <SelectTrigger aria-label={t('pods.logs.since', { defaultValue: 'Time range' })} className="h-8 text-xs"><SelectValue /></SelectTrigger>
            <SelectContent>
              {SINCE_OPTIONS.map((opt) => (
                <SelectItem key={opt.value} value={opt.value}>
                  {'label' in opt ? opt.label : t(opt.labelKey, { defaultValue: opt.defaultLabel })}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <label className="flex cursor-pointer items-center gap-1.5 text-xs"><Switch checked={timestamps} onCheckedChange={setTimestamps} /><span>{t('pods.logs.timestamps')}</span></label>
        <Label className="flex cursor-pointer items-center gap-1.5 text-xs font-normal">
          <Switch checked={previous} onCheckedChange={(v) => { setPrevious(v); if (v) setFollowLogs(false); }} /><span>{t('pods.logs.previous')}</span>
        </Label>
        <Label className="flex cursor-pointer items-center gap-1.5 text-xs font-normal">
          <Switch checked={followLogs} disabled={previous} onCheckedChange={(v) => { setFollowLogs(v); if (v) setAutoScroll(true); }} />
          <span className="inline-flex items-center gap-1.5">
            {t('pods.logs.follow')}
            {followLogs && streamState === 'live' && (
              <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-600 dark:text-emerald-400">
                <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-500" />{t('pods.logs.live')}
              </span>
            )}
            {followLogs && streamState === 'reconnecting' && (
              <span className="inline-flex items-center gap-1 rounded-full bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium text-amber-600 dark:text-amber-400">
                {t('pods.logs.reconnecting', { defaultValue: 'Reconnecting...' })}
              </span>
            )}
          </span>
        </Label>
        <div className="ml-auto flex items-center gap-1.5">
          {followLogs && streamState === 'error' && (
            <Button size="sm" variant="outline" onClick={() => setReconnectNonce((n) => n + 1)}>
              <RotateCw className="mr-1.5 h-3.5 w-3.5" />{t('pods.logs.reconnect', { defaultValue: 'Reconnect' })}
            </Button>
          )}
          {!followLogs && <Button size="sm" variant="outline" onClick={() => void fetchSnapshot()} disabled={loading}><RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />{t('rbac.refresh')}</Button>}
          <Button size="sm" variant="outline" disabled={downloadingFull || (!lines.length && !podName)} onClick={() => void handleDownload()}><Download className="mr-1.5 h-3.5 w-3.5" />{t('pods.logs.download')}</Button>
          <Button
            size="sm" variant="outline" disabled={!lines.length}
            onClick={async () => {
              if (!lines.length) return;
              await navigator.clipboard.writeText(lines.map(stripAnsi).join('\n'));
              setCopied(true); toast.success(t('pods.logs.copied'));
              if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
              copyTimerRef.current = window.setTimeout(() => { copyTimerRef.current = null; setCopied(false); }, 1500);
            }}
          >
            {copied ? <Check className="mr-1.5 h-3.5 w-3.5" /> : <Copy className="mr-1.5 h-3.5 w-3.5" />}{t('pods.logs.copy')}
          </Button>
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-[200px] flex-1">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={searchQuery}
            onChange={(e) => { setSearchQuery(e.target.value); setActiveMatchIdx(0); }}
            placeholder={t('pods.logs.searchPlaceholder')}
            className="h-8 pl-8 pr-8 text-xs"
          />
          {searchQuery && (
            <button type="button" aria-label={t('pods.terminal.clear')} onClick={() => { setSearchQuery(''); setActiveMatchIdx(0); }} className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground">
              <X className="h-3.5 w-3.5" />
            </button>
          )}
        </div>
        <Button
          size="sm"
          variant={caseSensitive ? 'secondary' : 'outline'}
          className="h-8 px-2 text-xs"
          aria-label={t('pods.logs.caseSensitive', { defaultValue: 'Case sensitive' })}
          title={t('pods.logs.caseSensitive', { defaultValue: 'Case sensitive' })}
          aria-pressed={caseSensitive}
          onClick={() => { setCaseSensitive((v) => !v); setActiveMatchIdx(0); }}
        >
          <CaseSensitive className="h-3.5 w-3.5" />
        </Button>
        <Button
          size="sm"
          variant={useRegex ? 'secondary' : 'outline'}
          className="h-8 px-2 text-xs"
          aria-label={t('pods.logs.regex', { defaultValue: 'Regular expression' })}
          title={t('pods.logs.regex', { defaultValue: 'Regular expression' })}
          aria-pressed={useRegex}
          onClick={() => { setUseRegex((v) => !v); setActiveMatchIdx(0); }}
        >
          <Regex className="h-3.5 w-3.5" />
        </Button>
        {searchQuery.trim() && matcher.kind !== 'invalid' && (
          <>
            <span className="text-xs text-muted-foreground">
              {indexedLines.matchCount > 0 ? `${safeActiveMatchIdx + 1}/${indexedLines.matchCount} · ` : ''}
              {t('pods.logs.matchCount', { count: indexedLines.matchCount })}
            </span>
            <div className="flex items-center gap-1">
              <Button
                size="sm"
                variant="outline"
                className="h-8 w-8 p-0"
                disabled={indexedLines.matchCount === 0}
                aria-label={t('pods.logs.prevMatch', { defaultValue: 'Previous match' })}
                title={t('pods.logs.prevMatch', { defaultValue: 'Previous match' })}
                onClick={() => jumpToMatch(safeActiveMatchIdx - 1)}
              >
                <ChevronUp className="h-3.5 w-3.5" />
              </Button>
              <Button
                size="sm"
                variant="outline"
                className="h-8 w-8 p-0"
                disabled={indexedLines.matchCount === 0}
                aria-label={t('pods.logs.nextMatch', { defaultValue: 'Next match' })}
                title={t('pods.logs.nextMatch', { defaultValue: 'Next match' })}
                onClick={() => jumpToMatch(safeActiveMatchIdx + 1)}
              >
                <ChevronDown className="h-3.5 w-3.5" />
              </Button>
            </div>
            <Button size="sm" variant={onlyMatches ? 'secondary' : 'outline'} className="h-8 text-xs" onClick={() => setOnlyMatches((v) => !v)}>{t('pods.logs.onlyMatches')}</Button>
          </>
        )}
        <Button size="sm" variant={showLineNumbers ? 'secondary' : 'outline'} className="h-8 text-xs" onClick={() => setShowLineNumbers((v) => !v)} title={t('pods.logs.lineNumbers')}><Hash className="mr-1 h-3.5 w-3.5" />{t('pods.logs.lineNumbers')}</Button>
        <Button
          size="sm"
          variant={wordWrap ? 'secondary' : 'outline'}
          className="h-8 text-xs"
          aria-pressed={wordWrap}
          onClick={() => setWordWrap((v) => !v)}
          title={t('pods.logs.wordWrap', { defaultValue: 'Word wrap' })}
        >
          <WrapText className="mr-1 h-3.5 w-3.5" />{t('pods.logs.wordWrap', { defaultValue: 'Wrap' })}
        </Button>
        <Button size="sm" variant={autoScroll ? 'secondary' : 'outline'} className="h-8 text-xs" onClick={() => setAutoScroll((p) => { if (!p) scrollToBottom(); return !p; })}>
          {autoScroll ? <><Pause className="mr-1 h-3.5 w-3.5" />{t('pods.logs.pauseScroll')}</> : <><Play className="mr-1 h-3.5 w-3.5" />{t('pods.logs.resumeScroll')}</>}
        </Button>
        <Button size="sm" variant="outline" className="h-8 text-xs" onClick={scrollToBottom} title={t('pods.logs.scrollBottom')}><ArrowDownToLine className="h-3.5 w-3.5" /></Button>
        <Button
          size="sm"
          variant="outline"
          className="h-8 text-xs"
          disabled={!lines.length}
          onClick={() => { clearPendingFlush(); linesRef.current = []; setLines([]); setTruncated(false); }}
          title={t('pods.terminal.clear')}
        >
          <Broom className="h-3.5 w-3.5" />
        </Button>
        <Button
          size="sm"
          variant={fullscreen ? 'secondary' : 'outline'}
          className="h-8 text-xs"
          aria-label={t(fullscreen ? 'pods.terminal.exitFullscreen' : 'pods.terminal.fullscreen')}
          title={t(fullscreen ? 'pods.terminal.exitFullscreen' : 'pods.terminal.fullscreen')}
          onClick={() => setFullscreen((v) => !v)}
        >
          {fullscreen ? <Minimize2 className="h-3.5 w-3.5" /> : <Maximize2 className="h-3.5 w-3.5" />}
        </Button>
      </div>

      {matcher.kind === 'invalid' && (
        <p className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-1.5 text-xs text-destructive">
          {t('pods.logs.invalidRegex', { defaultValue: 'Invalid regex pattern' })}: {matcher.message}
        </p>
      )}
      {streamError && <p className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">{streamError}</p>}
      {truncated && <p className="rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300">{t('pods.logs.truncated')}</p>}

      <div
        ref={scrollBoxRef}
        onScroll={() => {
          const el = scrollBoxRef.current;
          if (el && el.scrollHeight - el.scrollTop - el.clientHeight > 48 && autoScroll) setAutoScroll(false);
        }}
        className={`${fullscreen ? 'min-h-0 flex-1' : 'max-h-[480px] min-h-[280px]'} aero-scroll-dark overflow-auto overscroll-contain rounded-lg border bg-zinc-950 p-3 font-mono text-xs leading-relaxed text-zinc-100`}
      >
        {loading && !followLogs ? <div className="text-zinc-400">{t('rbac.loading')}</div>
          : indexedLines.rows.length === 0 ? <div className="text-zinc-400">{followLogs && (streamState === 'connecting' || streamState === 'reconnecting') ? t('pods.terminal.status.connecting') : t('pods.logs.empty')}</div>
          : (
            <div className="space-y-0.5">
              {indexedLines.rows.map((row) => {
                const isActive = activeMatchLineNo === row.lineNo;
                return (
                  <div
                    key={row.lineNo}
                    ref={(el) => {
                      if (el) rowRefs.current.set(row.lineNo, el);
                      else rowRefs.current.delete(row.lineNo);
                    }}
                    className={`flex gap-3 ${wordWrap ? 'whitespace-pre-wrap break-all' : 'whitespace-pre'} ${isActive ? 'rounded-xs bg-amber-500/20' : row.matched ? 'rounded-xs bg-amber-500/10' : ''}`}
                  >
                    {showLineNumbers && <span className="w-10 shrink-0 select-none text-right text-zinc-500">{row.lineNo}</span>}
                    <span className="min-w-0 flex-1">{renderLogLine(row.text, matcher, isActive)}</span>
                  </div>
                );
              })}
            </div>
          )}
      </div>
    </div>
  );
}
