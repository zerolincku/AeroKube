import { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import {
  Maximize2,
  Minimize2,
  Plug,
  Terminal as TerminalIcon,
  Trash2,
  Unplug,
} from 'lucide-react';
import type { Terminal } from '@xterm/xterm';
import type { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import type { PodContainerStatus } from '@/api/modules/k8sResources';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  buildTicketedWsURL,
  createDarkXterm,
  getTerminalStatusDotClass,
  isMissingShellError,
  POD_SHELL_OPTIONS,
  type PodShellOption,
  type TerminalConnectionStatus,
} from './terminal-utils';

const WS_KEEPALIVE_MS = 25_000;

export function PodXtermTerminal({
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
  const containerRef = useRef<HTMLDivElement | null>(null);
  const termRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const onDataDisposableRef = useRef<{ dispose: () => void } | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const pingTimerRef = useRef<number | null>(null);
  const connectSeqRef = useRef(0);
  const [selectedShell, setSelectedShell] = useState<PodShellOption>('auto');
  const [status, setStatus] = useState<TerminalConnectionStatus>('disconnected');
  const [fullscreen, setFullscreen] = useState(false);

  const clearPingTimer = useCallback(() => {
    if (pingTimerRef.current !== null) {
      window.clearInterval(pingTimerRef.current);
      pingTimerRef.current = null;
    }
  }, []);

  const sendResize = useCallback(() => {
    const fit = fitRef.current;
    const term = termRef.current;
    if (!fit || !term) return;
    try {
      fit.fit();
      if (wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
        wsRef.current.send(
          JSON.stringify({
            type: 'resize',
            cols: term.cols,
            rows: term.rows,
          }),
        );
      }
    } catch {
      // ignore layout race
    }
  }, []);

  const disconnect = useCallback(() => {
    connectSeqRef.current += 1;
    clearPingTimer();
    if (wsRef.current) {
      wsRef.current.close();
      wsRef.current = null;
    }
    setStatus('disconnected');
  }, [clearPingTimer]);

  // 初始化 xterm.js，切换全屏时把同一个终端 DOM 重新挂载到新容器中（不中断 WebSocket 会话！）
  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;

    let term = termRef.current;
    let fit = fitRef.current;
    if (!term || !fit) {
      const created = createDarkXterm();
      term = created.term;
      fit = created.fit;
      term.open(el);
      termRef.current = term;
      fitRef.current = fit;

      term.writeln(`\x1b[90m${t('pods.terminal.placeholder')}\x1b[0m`);
      onDataDisposableRef.current?.dispose();
      onDataDisposableRef.current = term.onData((data) => {
        if (wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
          wsRef.current.send(JSON.stringify({ type: 'input', data }));
        }
      });
    } else if (term.element && term.element.parentElement !== el) {
      el.appendChild(term.element);
    }

    const id = window.setTimeout(() => sendResize(), 40);
    const observer =
      typeof ResizeObserver !== 'undefined' ? new ResizeObserver(() => sendResize()) : null;
    observer?.observe(el);

    return () => {
      window.clearTimeout(id);
      observer?.disconnect();
    };
  }, [fullscreen, sendResize, t]);

  // 目标 Pod 变更或卸载时断开当前 WebSocket
  useEffect(() => {
    return () => {
      disconnect();
    };
  }, [clusterId, namespace, podName, disconnect]);

  useEffect(() => {
    return () => {
      disconnect();
      onDataDisposableRef.current?.dispose();
      onDataDisposableRef.current = null;
      termRef.current?.dispose();
      termRef.current = null;
      fitRef.current = null;
    };
  }, [disconnect]);

  const connect = useCallback(async () => {
    if (!clusterId || !namespace || !podName) return;
    disconnect();
    const seq = ++connectSeqRef.current;
    setStatus('connecting');

    let url: string;
    try {
      url = await buildTicketedWsURL(
        `/clusters/${encodeURIComponent(clusterId)}/namespaces/${encodeURIComponent(namespace)}/pods/${encodeURIComponent(podName)}/exec`,
        {
          container: selectedContainer || undefined,
          shell: selectedShell === 'auto' ? undefined : selectedShell,
        },
      );
    } catch (err) {
      if (connectSeqRef.current !== seq) return;
      const msg = err instanceof Error ? err.message : t('pods.terminal.errorMsg');
      termRef.current?.writeln(`\r\n\x1b[31m[error] ${msg}\x1b[0m`);
      setStatus('disconnected');
      return;
    }

    if (connectSeqRef.current !== seq) return;
    const ws = new WebSocket(url);
    wsRef.current = ws;

    ws.onopen = () => {
      if (connectSeqRef.current !== seq) {
        ws.close();
        return;
      }
      setStatus('connected');
      const target = `${podName}${selectedContainer ? ` (${selectedContainer})` : ''}`;
      termRef.current?.writeln(`\r\n\x1b[32m${t('pods.terminal.connectedMsg', { target })}\x1b[0m`);
      termRef.current?.focus();
      sendResize();
      clearPingTimer();
      pingTimerRef.current = window.setInterval(() => {
        if (ws.readyState === WebSocket.OPEN) {
          ws.send(JSON.stringify({ type: 'ping' }));
        }
      }, WS_KEEPALIVE_MS);
    };

    ws.onmessage = (event) => {
      if (connectSeqRef.current !== seq) return;
      try {
        const msg = JSON.parse(String(event.data)) as { type?: string; data?: string };
        if (msg.type === 'output' && msg.data) {
          termRef.current?.write(msg.data);
        } else if (msg.type === 'error' && msg.data) {
          termRef.current?.writeln(`\r\n\x1b[31m[error] ${msg.data}\x1b[0m`);
          if (isMissingShellError(msg.data)) {
            termRef.current?.writeln(`\x1b[33m${t('pods.terminal.distrolessHint')}\x1b[0m`);
          }
        } else if (msg.type === 'exit') {
          termRef.current?.writeln(`\r\n\x1b[33m${t('pods.terminal.closedMsg')}\x1b[0m`);
          setStatus('disconnected');
        }
      } catch {
        termRef.current?.write(String(event.data));
      }
    };

    ws.onerror = () => {
      if (connectSeqRef.current !== seq) return;
      termRef.current?.writeln(`\r\n\x1b[31m${t('pods.terminal.errorMsg')}\x1b[0m`);
      setStatus('disconnected');
    };

    ws.onclose = () => {
      if (wsRef.current === ws) {
        wsRef.current = null;
        clearPingTimer();
      }
      if (connectSeqRef.current !== seq) return;
      setStatus('disconnected');
    };
  }, [clusterId, namespace, podName, selectedContainer, selectedShell, clearPingTimer, disconnect, sendResize, t]);

  const statusDotClass = getTerminalStatusDotClass(status);

  const terminalWindow = (
    <div
      className={
        fullscreen
          ? 'fixed inset-0 z-[100] flex h-screen w-screen flex-col bg-[#0b0d12] text-zinc-100'
          : 'flex h-[520px] flex-col overflow-hidden rounded-lg border border-zinc-800 bg-[#0b0d12] text-zinc-100'
      }
    >
      {/* 极简 44px 深色一体化顶栏 */}
      <div className="flex h-11 shrink-0 items-center justify-between gap-2.5 border-b border-zinc-800 bg-[#141720] px-3">
        <div className="flex min-w-0 items-center gap-2">
          <span className={`h-2.5 w-2.5 shrink-0 rounded-full ${statusDotClass}`} />
          <TerminalIcon className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
          <span className="hidden max-w-[180px] truncate font-mono text-xs font-medium text-zinc-200 sm:inline">
            {podName}
          </span>
          <div className="w-36">
            <Select
              value={selectedContainer}
              onValueChange={(v) => {
                onSelectContainer(v);
                if (status !== 'disconnected') disconnect();
              }}
            >
              <SelectTrigger
                aria-label={t('pods.logs.container')}
                className="h-7 border-zinc-700 bg-zinc-900 text-xs text-zinc-100"
              >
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
          <div className="w-28 shrink-0">
            <Select
              value={selectedShell}
              onValueChange={(v) => {
                setSelectedShell(v as PodShellOption);
                if (status !== 'disconnected') disconnect();
              }}
            >
              <SelectTrigger
                aria-label={t('pods.terminal.shell')}
                className="h-7 border-zinc-700 bg-zinc-900 font-mono text-xs text-zinc-100"
              >
                <SelectValue placeholder={t('pods.terminal.shell')} />
              </SelectTrigger>
              <SelectContent>
                {POD_SHELL_OPTIONS.map((opt) => (
                  <SelectItem key={opt} value={opt}>
                    {opt === 'auto' ? t('pods.terminal.shellAuto') : opt}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <span className="shrink-0 whitespace-nowrap rounded-full bg-zinc-800 px-2 py-0.5 text-[11px] text-zinc-300">
            {t(`pods.terminal.status.${status}`)}
          </span>
        </div>

        <div className="flex shrink-0 items-center gap-1">
          {status === 'connected' ? (
            <button
              type="button"
              onClick={disconnect}
              className="inline-flex h-7 shrink-0 whitespace-nowrap items-center gap-1.5 rounded px-2 text-xs text-zinc-300 transition-colors hover:bg-zinc-800 hover:text-white"
            >
              <Unplug className="h-3.5 w-3.5 shrink-0" />
              <span>{t('pods.terminal.disconnect')}</span>
            </button>
          ) : (
            <button
              type="button"
              disabled={status === 'connecting'}
              onClick={connect}
              className="inline-flex h-7 shrink-0 whitespace-nowrap items-center gap-1.5 rounded bg-emerald-600/90 px-2.5 text-xs font-medium text-white transition-colors hover:bg-emerald-500 disabled:opacity-50"
            >
              <Plug className="h-3.5 w-3.5 shrink-0" />
              <span>{t('pods.terminal.connect')}</span>
            </button>
          )}
          <button
            type="button"
            title={t('pods.terminal.clear')}
            aria-label={t('pods.terminal.clear')}
            onClick={() => termRef.current?.clear()}
            className="inline-flex h-7 w-7 items-center justify-center rounded text-zinc-400 transition-colors hover:bg-zinc-800 hover:text-white"
          >
            <Trash2 className="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            title={fullscreen ? t('pods.terminal.exitFullscreen') : t('pods.terminal.fullscreen')}
            aria-label={
              fullscreen ? t('pods.terminal.exitFullscreen') : t('pods.terminal.fullscreen')
            }
            onClick={() => setFullscreen((v) => !v)}
            className="inline-flex h-7 w-7 items-center justify-center rounded text-zinc-400 transition-colors hover:bg-zinc-800 hover:text-white"
          >
            {fullscreen ? (
              <Minimize2 className="h-3.5 w-3.5" />
            ) : (
              <Maximize2 className="h-3.5 w-3.5" />
            )}
          </button>
        </div>
      </div>

      {/* 100% 占满剩余空间的纯终端画布 */}
      <div ref={containerRef} className="min-h-0 flex-1 w-full bg-[#0b0d12] p-2.5" />
    </div>
  );

  return fullscreen ? createPortal(terminalWindow, document.body) : terminalWindow;
}
