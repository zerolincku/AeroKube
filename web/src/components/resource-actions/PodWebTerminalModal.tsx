import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FolderUp, Minus, Plug, Plus, RotateCw, Unplug } from 'lucide-react';
import { k8sResourcesApi, type PodContainerStatus } from '@/api/modules/k8sResources';
import { useXtermSession, type PodShellOption } from './terminal-utils';
import { filterExecutableContainers, PodTerminalSelectors, TerminalHeaderBar, TerminalModalDialog } from './TerminalChrome';
import { RemoteFileManagerDialog } from './RemoteFileManagerDialog';

export function PodWebTerminalModal({
  open, clusterId, namespace, podName, initialContainer, initialContainers, onOpenChange,
}: {
  open: boolean; clusterId: string; namespace: string; podName: string;
  initialContainer?: string; initialContainers?: PodContainerStatus[]; onOpenChange: (open: boolean) => void;
}) {
  if (!open || !clusterId || !namespace || !podName) return null;
  return (
    <PodWebTerminalBody
      key={`${clusterId}:${namespace}:${podName}:${initialContainer ?? ''}`}
      clusterId={clusterId} namespace={namespace} podName={podName}
      initialContainer={initialContainer} initialContainers={initialContainers}
      onClose={() => onOpenChange(false)}
    />
  );
}

function pickDefaultContainer(list: PodContainerStatus[]): string {
  const execs = filterExecutableContainers(list);
  return execs.find((c) => !c.init)?.name || execs[0]?.name || '';
}

function PodWebTerminalBody({
  clusterId, namespace, podName, initialContainer, initialContainers, onClose,
}: {
  clusterId: string; namespace: string; podName: string;
  initialContainer?: string; initialContainers?: PodContainerStatus[]; onClose: () => void;
}) {
  const { t } = useTranslation();
  const [containers, setContainers] = useState<PodContainerStatus[]>(initialContainers ?? []);
  const [selectedContainer, setSelectedContainer] = useState<string>(
    () => initialContainer || pickDefaultContainer(initialContainers ?? []),
  );
  const [selectedShell, setSelectedShell] = useState<PodShellOption>('auto');
  const [readyToConnect, setReadyToConnect] = useState(Boolean(initialContainer || (initialContainers && initialContainers.length > 0)));
  const [fullscreen, setFullscreen] = useState(false);
  const [fileManagerOpen, setFileManagerOpen] = useState(false);
  const [fontSize, setFontSize] = useState(13.5);

  const { containerRef, termRef, status, connect, disconnect, sendResize } = useXtermSession({ reattachKey: fullscreen });

  useEffect(() => {
    if (initialContainers && initialContainers.length > 0) return;
    let active = true;
    k8sResourcesApi.getPod(clusterId, namespace, podName)
      .then((res) => {
        if (!active) return;
        setContainers(res.containers);
        setSelectedContainer((p) => p || pickDefaultContainer(res.containers));
        setReadyToConnect(true);
      })
      .catch(() => { if (active) setReadyToConnect(true); });
    return () => { active = false; };
  }, [clusterId, namespace, podName, initialContainers]);

  const connectTarget = useCallback((targetContainer: string, targetShell: PodShellOption) => {
    void connect({
      path: `/clusters/${encodeURIComponent(clusterId)}/namespaces/${encodeURIComponent(namespace)}/pods/${encodeURIComponent(podName)}/exec`,
      params: { container: targetContainer || undefined, shell: targetShell === 'auto' ? undefined : targetShell },
      onOpen: (_ws, term) => {
        const target = `${podName}${targetContainer ? ` (${targetContainer})` : ''}`;
        term?.writeln(`\x1b[32m${t('pods.terminal.connectedMsg', { target })}\x1b[0m`);
      },
    });
  }, [clusterId, namespace, podName, connect, t]);

  useEffect(() => {
    if (!readyToConnect) return;
    const id = window.setTimeout(() => connectTarget(selectedContainer, selectedShell), 30);
    return () => window.clearTimeout(id);
  }, [readyToConnect, selectedContainer, selectedShell, connectTarget]);

  const applyFontSize = (delta: number) => {
    setFontSize((prev) => {
      const next = Math.min(22, Math.max(10, Number((prev + delta).toFixed(1))));
      if (termRef.current) {
        termRef.current.options.fontSize = next;
        window.requestAnimationFrame(() => sendResize());
      }
      return next;
    });
  };

  const listPodFiles = useCallback((p: string) => k8sResourcesApi.listPodFiles(clusterId, namespace, podName, selectedContainer, p), [clusterId, namespace, podName, selectedContainer]);
  const uploadPodFile = useCallback((d: string, f: File, onP?: (n: number) => void) => k8sResourcesApi.uploadPodFile(clusterId, namespace, podName, selectedContainer, d, f, onP), [clusterId, namespace, podName, selectedContainer]);
  const downloadPodFile = useCallback((p: string) => k8sResourcesApi.downloadPodFile(clusterId, namespace, podName, selectedContainer, p), [clusterId, namespace, podName, selectedContainer]);
  const mkdirPodFile = useCallback(async (p: string) => { await k8sResourcesApi.mkdirPodFile(clusterId, namespace, podName, selectedContainer, p); }, [clusterId, namespace, podName, selectedContainer]);
  const deletePodFile = useCallback(async (p: string) => { await k8sResourcesApi.deletePodFile(clusterId, namespace, podName, selectedContainer, p); }, [clusterId, namespace, podName, selectedContainer]);
  const renamePodFile = useCallback(async (o: string, n: string) => { await k8sResourcesApi.renamePodFile(clusterId, namespace, podName, selectedContainer, o, n); }, [clusterId, namespace, podName, selectedContainer]);
  const readPodFile = useCallback((p: string) => k8sResourcesApi.readPodFile(clusterId, namespace, podName, selectedContainer, p), [clusterId, namespace, podName, selectedContainer]);
  const writePodFile = useCallback(async (p: string, c: string) => { await k8sResourcesApi.writePodFile(clusterId, namespace, podName, selectedContainer, p, c); }, [clusterId, namespace, podName, selectedContainer]);
  const downloadPodArchive = useCallback((p: string) => k8sResourcesApi.downloadPodArchive(clusterId, namespace, podName, selectedContainer, p), [clusterId, namespace, podName, selectedContainer]);

  return (
    <TerminalModalDialog
      open
      onOpenChange={(next) => { if (!next) { disconnect(); onClose(); } }}
      title={`${namespace}/${podName}`}
      fullscreen={fullscreen}
      onOpenAutoFocus={(e) => {
        e.preventDefault();
        if (termRef.current) termRef.current.focus();
        else (e.currentTarget as HTMLElement | null)?.focus({ preventScroll: true });
      }}
    >
      <TerminalHeaderBar
        status={status}
        fullscreen={fullscreen}
        onToggleFullscreen={() => setFullscreen((v) => !v)}
        onClear={() => termRef.current?.clear()}
        onClose={() => { disconnect(); onClose(); }}
        left={
          <>
            <span className="truncate font-mono text-xs font-semibold text-zinc-100">{namespace}/{podName}</span>
            <PodTerminalSelectors
              containers={containers} selectedContainer={selectedContainer}
              onContainerChange={(next) => { termRef.current?.clear(); setSelectedContainer(next); }}
              selectedShell={selectedShell}
              onShellChange={(next) => { termRef.current?.clear(); setSelectedShell(next); }}
            />
          </>
        }
        right={
          <>
            <div className="hidden items-center gap-0.5 rounded border border-zinc-800 bg-zinc-900/70 px-1 sm:inline-flex">
              <button type="button" aria-label={t('pods.terminal.fontDecrease', { defaultValue: 'Decrease font size' })} onClick={() => applyFontSize(-1)} className="inline-flex h-6 w-5 items-center justify-center text-zinc-400 hover:text-white">
                <Minus className="h-3 w-3" />
              </button>
              <span className="px-1 font-mono text-[10px] text-zinc-300">{Math.round(fontSize)}px</span>
              <button type="button" aria-label={t('pods.terminal.fontIncrease', { defaultValue: 'Increase font size' })} onClick={() => applyFontSize(1)} className="inline-flex h-6 w-5 items-center justify-center text-zinc-400 hover:text-white">
                <Plus className="h-3 w-3" />
              </button>
            </div>
            <button type="button" title={t('fileTransfer.openButton')} onClick={() => setFileManagerOpen(true)} className="inline-flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded px-2 text-xs text-zinc-300 transition-colors hover:bg-zinc-800 hover:text-white">
              <FolderUp className="h-3.5 w-3.5 shrink-0 text-sky-400" /><span className="hidden sm:inline">{t('fileTransfer.openButton')}</span>
            </button>
            {status === 'connected' ? (
              <button type="button" onClick={disconnect} className="inline-flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded px-2 text-xs text-zinc-300 transition-colors hover:bg-zinc-800 hover:text-white">
                <Unplug className="h-3.5 w-3.5 shrink-0" /><span className="hidden sm:inline">{t('pods.terminal.disconnect')}</span>
              </button>
            ) : (
              <button type="button" disabled={status === 'connecting'} onClick={() => connectTarget(selectedContainer, selectedShell)} className="inline-flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded bg-emerald-600/90 px-2.5 text-xs font-medium text-white transition-colors hover:bg-emerald-500 disabled:opacity-50">
                {status === 'disconnected' ? <RotateCw className="h-3.5 w-3.5 shrink-0" /> : <Plug className="h-3.5 w-3.5 shrink-0" />}
                <span>{t('pods.terminal.connect')}</span>
              </button>
            )}
          </>
        }
      />
      <div ref={containerRef} className="min-h-0 w-full flex-1 bg-[#0b0d12] p-2.5" />

      <RemoteFileManagerDialog
        open={fileManagerOpen} onOpenChange={setFileManagerOpen}
        title={t('fileTransfer.podTitle', { name: podName })}
        subtitle={selectedContainer ? `${namespace} · ${selectedContainer}` : namespace}
        initialPath="/"
        listFiles={listPodFiles}
        uploadFile={uploadPodFile}
        downloadFile={downloadPodFile}
        onMkdir={mkdirPodFile}
        onDeleteFile={deletePodFile}
        onRenameFile={renamePodFile}
        onReadFile={readPodFile}
        onWriteFile={writePodFile}
        onDownloadArchive={downloadPodArchive}
      />
    </TerminalModalDialog>
  );
}
