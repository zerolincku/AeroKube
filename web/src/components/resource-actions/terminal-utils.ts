import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { issueWsTicket } from '@/api/modules/auth';

export type TerminalConnectionStatus = 'disconnected' | 'connecting' | 'connected';
export const POD_SHELL_OPTIONS = ['auto', '/bin/bash', '/bin/sh', '/bin/ash', '/bin/zsh'] as const;
export type PodShellOption = (typeof POD_SHELL_OPTIONS)[number];
export const WS_KEEPALIVE_MS = 25_000;

export async function buildTicketedWsURL(path: string, extraParams?: Record<string, string | undefined>): Promise<string> {
  const ticket = await issueWsTicket();
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const apiBase = (import.meta.env.VITE_API_BASE_URL || '/api/v1').replace(/\/$/, '');
  const prefix = apiBase.startsWith('http') ? apiBase.replace(/^http/, 'ws') : `${protocol}//${window.location.host}${apiBase}`;
  const params = new URLSearchParams();
  Object.entries(extraParams ?? {}).forEach(([k, v]) => { if (v) params.set(k, v); });
  params.set('ticket', ticket);
  return `${prefix}${path.startsWith('/') ? path : `/${path}`}?${params.toString()}`;
}

export function createDarkXterm(): { term: Terminal; fit: FitAddon } {
  const term = new Terminal({
    cursorBlink: true, convertEol: true, fontSize: 13.5, lineHeight: 1.3,
    fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
    theme: {
      background: '#0b0d12',
      foreground: '#e4e4e7',
      cursor: '#34d399',
      selectionBackground: '#3f3f46',
      scrollbarSliderBackground: 'rgba(161, 161, 170, 0.28)',
      scrollbarSliderHoverBackground: 'rgba(161, 161, 170, 0.48)',
      scrollbarSliderActiveBackground: 'rgba(161, 161, 170, 0.68)',
    },
  });
  const fit = new FitAddon();
  term.loadAddon(fit);
  return { term, fit };
}

export const getTerminalStatusDotClass = (status: TerminalConnectionStatus) =>
  status === 'connected' ? 'bg-emerald-400 shadow-[0_0_8px_rgba(52,211,153,0.65)]'
    : status === 'connecting' ? 'bg-amber-400 animate-pulse'
    : 'bg-zinc-500';

export function isMissingShellError(raw: string): boolean {
  const lower = raw.toLowerCase();
  return lower.includes('no such file or directory') || lower.includes('executable file not found') || lower.includes('stat /bin/');
}

interface UseXtermSessionOptions {
  mounted?: boolean;
  reattachKey?: unknown;
  initialBanner?: string;
  onWsErrorText?: (msg: string) => void;
  disconnectOnWsError?: boolean;
  showDistrolessHint?: boolean;
}

export function useXtermSession({ mounted = true, reattachKey, initialBanner, onWsErrorText, disconnectOnWsError, showDistrolessHint = true }: UseXtermSessionOptions = {}) {
  const { t } = useTranslation();
  const [containerEl, setContainerEl] = useState<HTMLDivElement | null>(null);
  const containerRef = useCallback((el: HTMLDivElement | null) => {
    setContainerEl(el);
  }, []);
  const termRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const onDataRef = useRef<{ dispose: () => void } | null>(null);
  const onWsErrorTextRef = useRef(onWsErrorText);
  const wsRef = useRef<WebSocket | null>(null);
  const pingTimerRef = useRef<number | null>(null);
  const resizeTimerRef = useRef<number | null>(null);
  const readyForResizeRef = useRef(true);
  const seqRef = useRef(0);
  const [status, setStatus] = useState<TerminalConnectionStatus>('disconnected');

  useEffect(() => { onWsErrorTextRef.current = onWsErrorText; }, [onWsErrorText]);

  const clearTimers = useCallback(() => {
    if (pingTimerRef.current !== null) { window.clearInterval(pingTimerRef.current); pingTimerRef.current = null; }
    if (resizeTimerRef.current !== null) { window.clearTimeout(resizeTimerRef.current); resizeTimerRef.current = null; }
  }, []);

  const sendResize = useCallback(() => {
    const fit = fitRef.current, term = termRef.current;
    if (!fit || !term) return;
    try {
      fit.fit();
      if (readyForResizeRef.current && wsRef.current?.readyState === WebSocket.OPEN) {
        wsRef.current.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
      }
    } catch { /* ignore layout race */ }
  }, []);

  const disconnect = useCallback(() => {
    seqRef.current += 1;
    clearTimers();
    if (wsRef.current) { wsRef.current.close(); wsRef.current = null; }
    setStatus('disconnected');
  }, [clearTimers]);

  useEffect(() => {
    if (!mounted) {
      onDataRef.current?.dispose(); onDataRef.current = null;
      termRef.current?.dispose(); termRef.current = null; fitRef.current = null;
      return;
    }
    const el = containerEl;
    if (!el) return;
    let term = termRef.current;
    let reattached = false;
    if (!term || !fitRef.current) {
      const created = createDarkXterm();
      term = created.term;
      term.open(el);
      termRef.current = term; fitRef.current = created.fit;
      if (initialBanner) term.writeln(`\x1b[90m${initialBanner}\x1b[0m`);
      onDataRef.current?.dispose();
      onDataRef.current = term.onData((data) => {
        if (wsRef.current?.readyState === WebSocket.OPEN) wsRef.current.send(JSON.stringify({ type: 'input', data }));
      });
    } else if (term.element && term.element.parentElement !== el) {
      el.appendChild(term.element);
      reattached = true;
    }
    const rafId = window.requestAnimationFrame(() => sendResize());
    const id = window.setTimeout(() => {
      sendResize();
      if (reattached) term?.focus();
    }, 50);
    const observer = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(() => sendResize()) : null;
    observer?.observe(el);
    return () => { window.cancelAnimationFrame(rafId); window.clearTimeout(id); observer?.disconnect(); };
  }, [mounted, containerEl, reattachKey, initialBanner, sendResize]);

  useEffect(() => () => {
    disconnect();
    onDataRef.current?.dispose(); onDataRef.current = null;
    termRef.current?.dispose(); termRef.current = null; fitRef.current = null;
  }, [disconnect]);

  const connect = useCallback(async (opts: {
    path: string;
    params?: Record<string, string | undefined>;
    onOpen?: (ws: WebSocket, term: Terminal | null) => void;
    resizeDelayMs?: number;
    deferResizeGate?: boolean;
  }) => {
    disconnect();
    const seq = ++seqRef.current;
    readyForResizeRef.current = !opts.deferResizeGate;
    setStatus('connecting');

    let url: string;
    try {
      url = await buildTicketedWsURL(opts.path, opts.params);
    } catch (err) {
      if (seqRef.current !== seq) return;
      const msg = err instanceof Error ? err.message : t('pods.terminal.errorMsg');
      termRef.current?.writeln(`\r\n\x1b[31m[error] ${msg}\x1b[0m`);
      onWsErrorTextRef.current?.(msg);
      setStatus('disconnected');
      return;
    }

    if (seqRef.current !== seq) return;
    const ws = new WebSocket(url);
    wsRef.current = ws;

    ws.onopen = () => {
      if (seqRef.current !== seq) { ws.close(); return; }
      try { fitRef.current?.fit(); } catch { /* ignore layout race */ }
      opts.onOpen?.(ws, termRef.current);
      readyForResizeRef.current = true;
      setStatus('connected');
      clearTimers();
      resizeTimerRef.current = window.setTimeout(() => {
        resizeTimerRef.current = null;
        if (seqRef.current !== seq) return;
        sendResize();
        termRef.current?.focus();
      }, opts.resizeDelayMs ?? 40);
      pingTimerRef.current = window.setInterval(() => {
        if (ws.readyState === WebSocket.OPEN && readyForResizeRef.current) ws.send(JSON.stringify({ type: 'ping' }));
      }, WS_KEEPALIVE_MS);
    };

    ws.onmessage = (event) => {
      if (seqRef.current !== seq) return;
      try {
        const msg = JSON.parse(String(event.data)) as { type?: string; data?: string };
        if (msg.type === 'output' && msg.data) termRef.current?.write(msg.data);
        else if (msg.type === 'error' && msg.data) {
          termRef.current?.writeln(`\r\n\x1b[31m[error] ${msg.data}\x1b[0m`);
          if (showDistrolessHint && isMissingShellError(msg.data)) termRef.current?.writeln(`\x1b[33m${t('pods.terminal.distrolessHint')}\x1b[0m`);
          onWsErrorTextRef.current?.(msg.data);
          if (disconnectOnWsError) setStatus('disconnected');
        } else if (msg.type === 'exit') {
          termRef.current?.writeln(`\r\n\x1b[33m${t('pods.terminal.closedMsg')}\x1b[0m`);
          setStatus('disconnected');
        }
      } catch { termRef.current?.write(String(event.data)); }
    };

    ws.onerror = () => {
      if (seqRef.current !== seq) return;
      termRef.current?.writeln(`\r\n\x1b[31m${t('pods.terminal.errorMsg')}\x1b[0m`);
      onWsErrorTextRef.current?.(t('pods.terminal.errorMsg'));
      setStatus('disconnected');
    };

    ws.onclose = () => {
      if (wsRef.current === ws) { wsRef.current = null; clearTimers(); }
      if (seqRef.current === seq) setStatus('disconnected');
    };
  }, [clearTimers, disconnect, disconnectOnWsError, sendResize, showDistrolessHint, t]);

  return { containerRef, termRef, status, connect, disconnect, sendResize };
}
