import { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import {
  Maximize2,
  Minimize2,
  Plug,
  RotateCw,
  Terminal as TerminalIcon,
  Trash2,
  Unplug,
  X,
} from 'lucide-react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { getAccessToken } from '@/auth/session';
import {
  k8sResourcesApi,
  type PodContainerStatus,
} from '@/api/modules/k8sResources';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';

function buildExecWebSocketURL(
  clusterId: string,
  namespace: string,
  podName: string,
  container: string,
): string {
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const apiBase = (import.meta.env.VITE_API_BASE_URL || '/api/v1').replace(/\/$/, '');
  const prefix = apiBase.startsWith('http')
    ? apiBase.replace(/^http/, 'ws')
    : `${protocol}//${window.location.host}${apiBase}`;
  const params = new URLSearchParams();
  if (container) params.set('container', container);
  const token = getAccessToken();
  if (token) params.set('token', token);
  return `${prefix}/clusters/${clusterId}/namespaces/${encodeURIComponent(namespace)}/pods/${encodeURIComponent(podName)}/exec?${params.toString()}`;
}

export function PodWebTerminalModal({
  open,
  clusterId,
  namespace,
  podName,
  initialContainer,
  initialContainers,
  onOpenChange,
}: {
  open: boolean;
  clusterId: string;
  namespace: string;
  podName: string;
  initialContainer?: string;
  initialContainers?: PodContainerStatus[];
  onOpenChange: (open: boolean) => void;
}) {
  if (!open || !clusterId || !namespace || !podName) return null;

  return createPortal(
    <PodWebTerminalBody
      key={`${clusterId}:${namespace}:${podName}:${initialContainer ?? ''}`}
      clusterId={clusterId}
      namespace={namespace}
      podName={podName}
      initialContainer={initialContainer}
      initialContainers={initialContainers}
      onClose={() => onOpenChange(false)}
    />,
    document.body,
  );
}

function PodWebTerminalBody({
  clusterId,
  namespace,
  podName,
  initialContainer,
  initialContainers,
  onClose,
}: {
  clusterId: string;
  namespace: string;
  podName: string;
  initialContainer?: string;
  initialContainers?: PodContainerStatus[];
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const containerRef = useRef<HTMLDivElement | null>(null);
  const termRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const wsRef = useRef<WebSocket | null>(null);

  const [containers, setContainers] = useState<PodContainerStatus[]>(initialContainers ?? []);
  const [selectedContainer, setSelectedContainer] = useState<string>(() => {
    if (initialContainer) return initialContainer;
    const list = initialContainers ?? [];
    return list.find((c) => !c.init)?.name || list[0]?.name || '';
  });
  const [readyToConnect, setReadyToConnect] = useState(
    Boolean(initialContainer || (initialContainers && initialContainers.length > 0)),
  );
  const [status, setStatus] = useState<'disconnected' | 'connecting' | 'connected'>('disconnected');
  const [fullscreen, setFullscreen] = useState(false);

  // 若未传入容器列表，先拉取 Pod 详情以解析默认业务容器
  useEffect(() => {
    if (initialContainers && initialContainers.length > 0) return;
    let active = true;
    k8sResourcesApi
      .getPod(clusterId, namespace, podName)
      .then((res) => {
        if (!active) return;
        setContainers(res.containers);
        setSelectedContainer((prev) => {
          if (prev) return prev;
          return res.containers.find((c) => !c.init)?.name || res.containers[0]?.name || '';
        });
        setReadyToConnect(true);
      })
      .catch(() => {
        if (active) setReadyToConnect(true);
      });
    return () => {
      active = false;
    };
  }, [clusterId, namespace, podName, initialContainers]);

  // 锁定页面背景滚动
  useEffect(() => {
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      document.body.style.overflow = prevOverflow;
    };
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
    if (wsRef.current) {
      wsRef.current.close();
      wsRef.current = null;
    }
    setStatus('disconnected');
  }, []);

  // 初始化 xterm.js 画布
  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;

    const term = new Terminal({
      cursorBlink: true,
      convertEol: true,
      fontSize: 13.5,
      lineHeight: 1.3,
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
      theme: {
        background: '#0b0d12',
        foreground: '#e4e4e7',
        cursor: '#34d399',
        selectionBackground: '#3f3f46',
      },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(el);
    termRef.current = term;
    fitRef.current = fit;

    const rafId = window.requestAnimationFrame(() => sendResize());

    const disposable = term.onData((data) => {
      if (wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
        wsRef.current.send(JSON.stringify({ type: 'input', data }));
      }
    });

    const observer =
      typeof ResizeObserver !== 'undefined' ? new ResizeObserver(() => sendResize()) : null;
    observer?.observe(el);

    return () => {
      window.cancelAnimationFrame(rafId);
      observer?.disconnect();
      disposable.dispose();
      disconnect();
      term.dispose();
      termRef.current = null;
      fitRef.current = null;
    };
  }, [disconnect, sendResize]);

  useEffect(() => {
    const id = window.setTimeout(() => sendResize(), 60);
    return () => window.clearTimeout(id);
  }, [fullscreen, sendResize]);

  const connect = useCallback(
    (targetContainer: string) => {
      disconnect();
      setStatus('connecting');
      const url = buildExecWebSocketURL(clusterId, namespace, podName, targetContainer);
      const ws = new WebSocket(url);
      wsRef.current = ws;

      ws.onopen = () => {
        setStatus('connected');
        const target = `${podName}${targetContainer ? ` (${targetContainer})` : ''}`;
        termRef.current?.writeln(`\x1b[32m${t('pods.terminal.connectedMsg', { target })}\x1b[0m`);
        termRef.current?.focus();
        window.setTimeout(() => sendResize(), 40);
      };

      ws.onmessage = (event) => {
        try {
          const msg = JSON.parse(String(event.data)) as { type?: string; data?: string };
          if (msg.type === 'output' && msg.data) {
            termRef.current?.write(msg.data);
          } else if (msg.type === 'error' && msg.data) {
            termRef.current?.writeln(`\r\n\x1b[31m[error] ${msg.data}\x1b[0m`);
          } else if (msg.type === 'exit') {
            termRef.current?.writeln(`\r\n\x1b[33m${t('pods.terminal.closedMsg')}\x1b[0m`);
            setStatus('disconnected');
          }
        } catch {
          termRef.current?.write(String(event.data));
        }
      };

      ws.onerror = () => {
        termRef.current?.writeln(`\r\n\x1b[31m${t('pods.terminal.errorMsg')}\x1b[0m`);
        setStatus('disconnected');
      };

      ws.onclose = () => {
        if (wsRef.current === ws) {
          wsRef.current = null;
        }
        setStatus('disconnected');
      };
    },
    [clusterId, namespace, podName, disconnect, sendResize, t],
  );

  // 打开弹窗且默认容器就绪后自动建立终端连接
  useEffect(() => {
    if (!readyToConnect) return;
    const id = window.setTimeout(() => {
      connect(selectedContainer);
    }, 30);
    return () => window.clearTimeout(id);
  }, [readyToConnect, selectedContainer, connect]);

  const statusDotClass =
    status === 'connected'
      ? 'bg-emerald-400 shadow-[0_0_8px_rgba(52,211,153,0.65)]'
      : status === 'connecting'
      ? 'bg-amber-400 animate-pulse'
      : 'bg-zinc-500';

  return (
    <div
      className={`fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-[2px] ${
        fullscreen ? 'p-0' : 'p-3 sm:p-6'
      }`}
    >
      <div
        className={`flex flex-col overflow-hidden bg-[#0b0d12] text-zinc-100 shadow-2xl ${
          fullscreen
            ? 'h-screen w-screen rounded-none border-0'
            : 'h-[86vh] w-[94vw] max-w-6xl rounded-xl border border-zinc-800'
        }`}
      >
        {/* 极简 44px 深色终端顶栏（与节点 WebSSH 保持完全一致的视觉规范） */}
        <div className="flex h-11 shrink-0 items-center justify-between gap-3 border-b border-zinc-800 bg-[#141720] px-3.5">
          <div className="flex min-w-0 items-center gap-2.5">
            <span className={`h-2.5 w-2.5 shrink-0 rounded-full ${statusDotClass}`} />
            <TerminalIcon className="h-4 w-4 shrink-0 text-emerald-400" />
            <span className="truncate font-mono text-xs font-semibold text-zinc-100">
              {namespace}/{podName}
            </span>
            {containers.length > 0 && (
              <div className="w-36 shrink-0">
                <Select
                  value={selectedContainer}
                  onValueChange={(next) => {
                    termRef.current?.clear();
                    setSelectedContainer(next);
                  }}
                >
                  <SelectTrigger
                    aria-label={t('pods.logs.container')}
                    className="h-7 border-zinc-700 bg-zinc-900 font-mono text-xs text-zinc-100"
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
            )}
            <span className="hidden rounded-full bg-zinc-800 px-2 py-0.5 text-[11px] text-zinc-300 sm:inline">
              {t(`pods.terminal.status.${status}`)}
            </span>
          </div>

          <div className="flex items-center gap-1">
            {status === 'connected' ? (
              <button
                type="button"
                onClick={disconnect}
                className="inline-flex h-7 items-center gap-1.5 rounded px-2 text-xs text-zinc-300 transition-colors hover:bg-zinc-800 hover:text-white"
              >
                <Unplug className="h-3.5 w-3.5" />
                <span className="hidden sm:inline">{t('pods.terminal.disconnect')}</span>
              </button>
            ) : (
              <button
                type="button"
                disabled={status === 'connecting'}
                onClick={() => connect(selectedContainer)}
                className="inline-flex h-7 items-center gap-1.5 rounded bg-emerald-600/90 px-2.5 text-xs font-medium text-white transition-colors hover:bg-emerald-500 disabled:opacity-50"
              >
                {status === 'disconnected' ? (
                  <RotateCw className="h-3.5 w-3.5" />
                ) : (
                  <Plug className="h-3.5 w-3.5" />
                )}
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
            <button
              type="button"
              aria-label={t('common.actions.cancel')}
              onClick={() => {
                disconnect();
                onClose();
              }}
              className="inline-flex h-7 w-7 items-center justify-center rounded text-zinc-400 transition-colors hover:bg-rose-500/20 hover:text-rose-400"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        </div>

        {/* 100% 占满剩余空间的纯 xterm.js 终端画布 */}
        <div ref={containerRef} className="min-h-0 flex-1 w-full bg-[#0b0d12] p-2.5" />
      </div>
    </div>
  );
}
