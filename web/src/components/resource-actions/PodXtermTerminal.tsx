import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ChevronDown, ChevronUp, FolderUp, Minus, Play, Plug, Plus, Search, Unplug, X } from 'lucide-react';
import { k8sResourcesApi, type PodContainerStatus } from '@/api/modules/k8sResources';
import { useXtermSession, type PodShellOption } from './terminal-utils';
import { PodTerminalSelectors, TerminalHeaderBar, TerminalModalDialog } from './TerminalChrome';
import { RemoteFileManagerDialog } from './RemoteFileManagerDialog';

export function PodXtermTerminal({
  clusterId, namespace, podName, containers, selectedContainer, onSelectContainer,
}: {
  clusterId: string; namespace: string; podName: string;
  containers: PodContainerStatus[]; selectedContainer: string; onSelectContainer: (name: string) => void;
}) {
  const { t } = useTranslation();
  const [selectedShell, setSelectedShell] = useState<PodShellOption>('auto');
  const [customCmd, setCustomCmd] = useState('');
  const [fullscreen, setFullscreen] = useState(false);
  const [fileManagerOpen, setFileManagerOpen] = useState(false);
  const [fontSize, setFontSize] = useState(13.5);
  const [searchOpen, setSearchOpen] = useState(false);
  const [searchTerm, setSearchTerm] = useState('');
  const [searchMatchIdx, setSearchMatchIdx] = useState(0);

  const { containerRef, termRef, status, connect, disconnect, sendResize } = useXtermSession({
    reattachKey: fullscreen,
    initialBanner: t('pods.terminal.placeholder'),
  });

  useEffect(() => () => disconnect(), [clusterId, namespace, podName, disconnect]);

  const connectTarget = useCallback((targetContainer: string, targetShell: PodShellOption, shellOverride?: string) => {
    if (!clusterId || !namespace || !podName) return;
    const effShell = shellOverride?.trim() || (targetShell === 'auto' ? undefined : targetShell);
    void connect({
      path: `/clusters/${encodeURIComponent(clusterId)}/namespaces/${encodeURIComponent(namespace)}/pods/${encodeURIComponent(podName)}/exec`,
      params: { container: targetContainer || undefined, shell: effShell },
      onOpen: (_ws, term) => {
        const target = `${podName}${targetContainer ? ` (${targetContainer})` : ''}`;
        term?.writeln(`\r\n\x1b[32m${t('pods.terminal.connectedMsg', { target })}\x1b[0m`);
      },
    });
  }, [clusterId, namespace, podName, connect, t]);

  const handleConnect = useCallback(() => {
    connectTarget(selectedContainer, selectedShell, customCmd);
  }, [connectTarget, selectedContainer, selectedShell, customCmd]);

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

  const findInBuffer = (direction: 1 | -1) => {
    const term = termRef.current;
    const q = searchTerm.trim().toLowerCase();
    if (!term || !q) return;
    const buf = term.buffer.active;
    const matches: Array<{ row: number; col: number }> = [];
    for (let r = 0; r < buf.length; r += 1) {
      const text = buf.getLine(r)?.translateToString(true) ?? '';
      const col = text.toLowerCase().indexOf(q);
      if (col >= 0) matches.push({ row: r, col });
    }
    if (matches.length === 0) return;
    const nextIdx = (searchMatchIdx + direction + matches.length) % matches.length;
    setSearchMatchIdx(nextIdx);
    const hit = matches[nextIdx];
    term.scrollToLine(Math.max(0, hit.row - 2));
    term.select(hit.col, hit.row, q.length);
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

  const terminalContent = (
    <>
      <TerminalHeaderBar
        status={status}
        fullscreen={fullscreen}
        onToggleFullscreen={() => setFullscreen((v) => !v)}
        onClear={() => termRef.current?.clear()}
        left={
          <>
            <span className="hidden max-w-[160px] truncate font-mono text-xs font-medium text-zinc-200 sm:inline">{podName}</span>
            <PodTerminalSelectors
              containers={containers}
              selectedContainer={selectedContainer}
              onContainerChange={(v) => {
                onSelectContainer(v);
                if (status !== 'disconnected') {
                  termRef.current?.clear();
                  connectTarget(v, selectedShell, customCmd);
                }
              }}
              selectedShell={selectedShell}
              onShellChange={(v) => {
                setSelectedShell(v);
                if (status !== 'disconnected') {
                  termRef.current?.clear();
                  connectTarget(selectedContainer, v, customCmd);
                }
              }}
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
            <button
              type="button"
              title={t('pods.terminal.search', { defaultValue: 'Search output' })}
              aria-label={t('pods.terminal.search', { defaultValue: 'Search output' })}
              onClick={() => setSearchOpen((v) => !v)}
              className="inline-flex h-7 w-7 items-center justify-center rounded text-zinc-300 transition-colors hover:bg-zinc-800 hover:text-white"
            >
              <Search className="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              title={t('fileTransfer.openButton')}
              onClick={() => setFileManagerOpen(true)}
              className="inline-flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded px-2 text-xs text-zinc-300 transition-colors hover:bg-zinc-800 hover:text-white"
            >
              <FolderUp className="h-3.5 w-3.5 shrink-0 text-sky-400" /><span className="hidden sm:inline">{t('fileTransfer.openButton')}</span>
            </button>
            {status === 'connected' ? (
              <button type="button" onClick={disconnect} className="inline-flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded px-2 text-xs text-zinc-300 transition-colors hover:bg-zinc-800 hover:text-white">
                <Unplug className="h-3.5 w-3.5 shrink-0" /><span>{t('pods.terminal.disconnect')}</span>
              </button>
            ) : (
              <button type="button" disabled={status === 'connecting'} onClick={handleConnect} className="inline-flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded bg-emerald-600/90 px-2.5 text-xs font-medium text-white transition-colors hover:bg-emerald-500 disabled:opacity-50">
                <Plug className="h-3.5 w-3.5 shrink-0" /><span>{t('pods.terminal.connect')}</span>
              </button>
            )}
          </>
        }
      />

      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800 bg-[#10131b] px-3 py-1.5 text-xs">
        <form
          className="flex min-w-[220px] flex-1 items-center gap-1.5"
          onSubmit={(e) => {
            e.preventDefault();
            connectTarget(selectedContainer, selectedShell, customCmd);
          }}
        >
          <input
            value={customCmd}
            onChange={(e) => setCustomCmd(e.target.value)}
            placeholder={t('pods.terminal.customCommandPlaceholder', { defaultValue: 'Custom command / shell (e.g. /bin/sh -c "env")' })}
            className="h-6 flex-1 rounded border border-zinc-700 bg-zinc-900 px-2 font-mono text-[11px] text-zinc-100 placeholder:text-zinc-500 focus:outline-none focus:ring-1 focus:ring-primary"
          />
          <button type="submit" className="inline-flex h-6 items-center gap-1 rounded border border-zinc-700 bg-zinc-800 px-2 text-[11px] text-zinc-200 hover:bg-zinc-700">
            <Play className="h-3 w-3" />{t('pods.terminal.runCommand', { defaultValue: 'Run' })}
          </button>
        </form>
        {searchOpen && (
          <div className="flex items-center gap-1">
            <input
              value={searchTerm}
              onChange={(e) => { setSearchTerm(e.target.value); setSearchMatchIdx(0); }}
              placeholder={t('pods.logs.searchPlaceholder')}
              className="h-6 w-40 rounded border border-zinc-700 bg-zinc-900 px-2 font-mono text-[11px] text-zinc-100 focus:outline-none"
            />
            <button type="button" onClick={() => findInBuffer(-1)} className="inline-flex h-6 w-6 items-center justify-center rounded border border-zinc-700 text-zinc-300 hover:bg-zinc-800"><ChevronUp className="h-3.5 w-3.5" /></button>
            <button type="button" onClick={() => findInBuffer(1)} className="inline-flex h-6 w-6 items-center justify-center rounded border border-zinc-700 text-zinc-300 hover:bg-zinc-800"><ChevronDown className="h-3.5 w-3.5" /></button>
            <button type="button" onClick={() => { setSearchOpen(false); setSearchTerm(''); }} className="inline-flex h-6 w-6 items-center justify-center rounded text-zinc-400 hover:text-white"><X className="h-3.5 w-3.5" /></button>
          </div>
        )}
      </div>

      <div ref={containerRef} className="min-h-0 w-full flex-1 bg-[#0b0d12] p-2.5" />

      <RemoteFileManagerDialog
        open={fileManagerOpen}
        onOpenChange={setFileManagerOpen}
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
    </>
  );

  if (fullscreen) {
    return (
      <>
        <div className="h-[520px] rounded-lg border border-zinc-800 bg-[#0b0d12]" />
        <TerminalModalDialog
          open
          onOpenChange={(next) => { if (!next) setFullscreen(false); }}
          title={podName}
          fullscreen
          onOpenAutoFocus={(e) => {
            e.preventDefault();
            if (termRef.current) termRef.current.focus();
            else (e.currentTarget as HTMLElement | null)?.focus({ preventScroll: true });
          }}
        >
          {terminalContent}
        </TerminalModalDialog>
      </>
    );
  }

  return (
    <div className="flex h-[520px] flex-col overflow-hidden rounded-lg border border-zinc-800 bg-[#0b0d12] text-zinc-100">
      {terminalContent}
    </div>
  );
}
