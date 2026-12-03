import { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import {
  FolderUp,
  Maximize2,
  Minimize2,
  Plug,
  RotateCw,
  Terminal as TerminalIcon,
  Trash2,
  Unplug,
  X,
} from 'lucide-react';
import type { Terminal } from '@xterm/xterm';
import type { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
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
import {
  buildTicketedWsURL,
  createDarkXterm,
  getTerminalStatusDotClass,
  isMissingShellError,
  POD_SHELL_OPTIONS,
  type PodShellOption,
  type TerminalConnectionStatus,
} from './terminal-utils';
import { RemoteFileManagerDialog } from './RemoteFileManagerDialog';

const WS_KEEPALIVE_MS = 25_000;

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
  const pingTimerRef = useRef<number | null>(null);
  const resizeTimerRef = useRef<number | null>(null);
  const connectSeqRef = useRef(0);

  const [containers, setContainers] = useState<PodContainerStatus[]>(initialContainers ?? []);
  const [selectedContainer, setSelectedContainer] = useState<string>(() => {
    if (initialContainer) return initialContainer;
    const list = initialContainers ?? [];
    return list.find((c) => !c.init)?.name || list[0]?.name || '';
  });
  const [selectedShell, setSelectedShell] = useState<PodShellOption>('auto');
  const [readyToConnect, setReadyToConnect] = useState(
    Boolean(initialContainer || (initialContainers && initialContainers.length > 0)),
  );
  const [status, setStatus] = useState<TerminalConnectionStatus>('disconnected');
  const [fullscreen, setFullscreen] = useState(false);
  const [fileManagerOpen, setFileManagerOpen] = useState(false);

  const listPodFiles = useCallback(
    (dirPath: string) =>
      k8sResourcesApi.listPodFiles(clusterId, namespace, podName, selectedContainer, dirPath),
    [clusterId, namespace, podName, selectedContainer],
  );
  const uploadPodFile = useCallback(
    (destDir: string, file: File, onProgress?: (percent: number) => void) =>
      k8sResourcesApi.uploadPodFile(
        clusterId,
        namespace,
        podName,
        selectedContainer,
        destDir,
        file,
        onProgress,
      ),
    [clusterId, namespace, podName, selectedContainer],
  );
  const downloadPodFile = useCallback(
    (filePath: string) =>
      k8sResourcesApi.downloadPodFile(clusterId, namespace, podName, selectedContainer, filePath),
    [clusterId, namespace, podName, selectedContainer],
  );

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

  const clearTimers = useCallback(() => {
    if (pingTimerRef.current !== null) {
      window.clearInterval(pingTimerRef.current);
      pingTimerRef.current = null;
    }
    if (resizeTimerRef.current !== null) {
      window.clearTimeout(resizeTimerRef.current);
      resizeTimerRef.current = null;
    }
  }, []);

  const disconnect = useCallback(() => {
    connectSeqRef.current += 1;
    clearTimers();
    if (wsRef.current) {
      wsRef.current.close();
      wsRef.current = null;
    }
    setStatus('disconnected');
  }, [clearTimers]);

  // 初始化 xterm.js 画布
  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;

    const { term, fit } = createDarkXterm();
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
    async (targetContainer: string, targetShell: PodShellOption) => {
      disconnect();
      const seq = ++connectSeqRef.current;
      setStatus('connecting');

      let url: string;
      try {
        url = await buildTicketedWsURL(
          `/clusters/${encodeURIComponent(clusterId)}/namespaces/${encodeURIComponent(namespace)}/pods/${encodeURIComponent(podName)}/exec`,
          {
            container: targetContainer || undefined,
            shell: targetShell === 'auto' ? undefined : targetShell,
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
        const target = `${podName}${targetContainer ? ` (${targetContainer})` : ''}`;
        termRef.current?.writeln(`\x1b[32m${t('pods.terminal.connectedMsg', { target })}\x1b[0m`);
        termRef.current?.focus();
        clearTimers();
        resizeTimerRef.current = window.setTimeout(() => {
          resizeTimerRef.current = null;
          if (connectSeqRef.current !== seq) return;
          sendResize();
        }, 40);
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
          clearTimers();
        }
        if (connectSeqRef.current !== seq) return;
        setStatus('disconnected');
      };
    },
    [clusterId, namespace, podName, clearTimers, disconnect, sendResize, t],
  );

  // 打开弹窗且默认容器就绪后自动建立终端连接
  useEffect(() => {
    if (!readyToConnect) return;
    const id = window.setTimeout(() => {
      void connect(selectedContainer, selectedShell);
    }, 30);
    return () => window.clearTimeout(id);
  }, [readyToConnect, selectedContainer, selectedShell, connect]);

  const statusDotClass = getTerminalStatusDotClass(status);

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
            <div className="w-28 shrink-0">
              <Select
                value={selectedShell}
                onValueChange={(next) => {
                  termRef.current?.clear();
                  setSelectedShell(next as PodShellOption);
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
            <span className="hidden shrink-0 whitespace-nowrap rounded-full bg-zinc-800 px-2 py-0.5 text-[11px] text-zinc-300 sm:inline">
              {t(`pods.terminal.status.${status}`)}
            </span>
          </div>

          <div className="flex shrink-0 items-center gap-1">
            <button
              type="button"
              title={t('fileTransfer.openButton')}
              onClick={() => setFileManagerOpen(true)}
              className="inline-flex h-7 shrink-0 whitespace-nowrap items-center gap-1.5 rounded px-2 text-xs text-zinc-300 transition-colors hover:bg-zinc-800 hover:text-white"
            >
              <FolderUp className="h-3.5 w-3.5 shrink-0 text-sky-400" />
              <span className="hidden sm:inline">{t('fileTransfer.openButton')}</span>
            </button>
            {status === 'connected' ? (
              <button
                type="button"
                onClick={disconnect}
                className="inline-flex h-7 shrink-0 whitespace-nowrap items-center gap-1.5 rounded px-2 text-xs text-zinc-300 transition-colors hover:bg-zinc-800 hover:text-white"
              >
                <Unplug className="h-3.5 w-3.5 shrink-0" />
                <span className="hidden sm:inline">{t('pods.terminal.disconnect')}</span>
              </button>
            ) : (
              <button
                type="button"
                disabled={status === 'connecting'}
                onClick={() => void connect(selectedContainer, selectedShell)}
                className="inline-flex h-7 shrink-0 whitespace-nowrap items-center gap-1.5 rounded bg-emerald-600/90 px-2.5 text-xs font-medium text-white transition-colors hover:bg-emerald-500 disabled:opacity-50"
              >
                {status === 'disconnected' ? (
                  <RotateCw className="h-3.5 w-3.5 shrink-0" />
                ) : (
                  <Plug className="h-3.5 w-3.5 shrink-0" />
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

      <RemoteFileManagerDialog
        open={fileManagerOpen}
        onOpenChange={setFileManagerOpen}
        title={t('fileTransfer.podTitle', { name: podName })}
        subtitle={selectedContainer ? `${namespace} · ${selectedContainer}` : namespace}
        initialPath="/"
        listFiles={listPodFiles}
        uploadFile={uploadPodFile}
        downloadFile={downloadPodFile}
      />
    </div>
  );
}
