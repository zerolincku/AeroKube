import { useCallback, useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { FolderUp, Plug, RotateCw, Unplug } from 'lucide-react';
import { k8sResourcesApi, type PodContainerStatus } from '@/api/modules/k8sResources';
import { useXtermSession, type PodShellOption } from './terminal-utils';
import { PodTerminalSelectors, TerminalHeaderBar } from './TerminalChrome';
import { RemoteFileManagerDialog } from './RemoteFileManagerDialog';

export function PodWebTerminalModal({
  open, clusterId, namespace, podName, initialContainer, initialContainers, onOpenChange,
}: {
  open: boolean; clusterId: string; namespace: string; podName: string;
  initialContainer?: string; initialContainers?: PodContainerStatus[]; onOpenChange: (open: boolean) => void;
}) {
  if (!open || !clusterId || !namespace || !podName) return null;
  return createPortal(
    <PodWebTerminalBody
      key={`${clusterId}:${namespace}:${podName}:${initialContainer ?? ''}`}
      clusterId={clusterId} namespace={namespace} podName={podName}
      initialContainer={initialContainer} initialContainers={initialContainers}
      onClose={() => onOpenChange(false)}
    />,
    document.body,
  );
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
    () => initialContainer || initialContainers?.find((c) => !c.init)?.name || initialContainers?.[0]?.name || '',
  );
  const [selectedShell, setSelectedShell] = useState<PodShellOption>('auto');
  const [readyToConnect, setReadyToConnect] = useState(Boolean(initialContainer || (initialContainers && initialContainers.length > 0)));
  const [fullscreen, setFullscreen] = useState(false);
  const [fileManagerOpen, setFileManagerOpen] = useState(false);

  const { containerRef, termRef, status, connect, disconnect } = useXtermSession({ reattachKey: fullscreen });

  useEffect(() => {
    if (initialContainers && initialContainers.length > 0) return;
    let active = true;
    k8sResourcesApi.getPod(clusterId, namespace, podName)
      .then((res) => {
        if (!active) return;
        setContainers(res.containers);
        setSelectedContainer((p) => p || res.containers.find((c) => !c.init)?.name || res.containers[0]?.name || '');
        setReadyToConnect(true);
      })
      .catch(() => { if (active) setReadyToConnect(true); });
    return () => { active = false; };
  }, [clusterId, namespace, podName, initialContainers]);

  useEffect(() => {
    const prev = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => { document.body.style.overflow = prev; };
  }, []);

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

  const listPodFiles = useCallback((p: string) => k8sResourcesApi.listPodFiles(clusterId, namespace, podName, selectedContainer, p), [clusterId, namespace, podName, selectedContainer]);
  const uploadPodFile = useCallback((d: string, f: File, onP?: (n: number) => void) => k8sResourcesApi.uploadPodFile(clusterId, namespace, podName, selectedContainer, d, f, onP), [clusterId, namespace, podName, selectedContainer]);
  const downloadPodFile = useCallback((p: string) => k8sResourcesApi.downloadPodFile(clusterId, namespace, podName, selectedContainer, p), [clusterId, namespace, podName, selectedContainer]);

  return (
    <div className={`fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-[2px] ${fullscreen ? 'p-0' : 'p-3 sm:p-6'}`}>
      <div className={`flex flex-col overflow-hidden bg-[#0b0d12] text-zinc-100 shadow-2xl ${fullscreen ? 'h-screen w-screen rounded-none border-0' : 'h-[86vh] w-[94vw] max-w-6xl rounded-xl border border-zinc-800'}`}>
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
      </div>

      <RemoteFileManagerDialog
        open={fileManagerOpen} onOpenChange={setFileManagerOpen}
        title={t('fileTransfer.podTitle', { name: podName })}
        subtitle={selectedContainer ? `${namespace} · ${selectedContainer}` : namespace}
        initialPath="/" listFiles={listPodFiles} uploadFile={uploadPodFile} downloadFile={downloadPodFile}
      />
    </div>
  );
}
