import { useCallback, useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { Plug, Unplug } from 'lucide-react';
import type { PodContainerStatus } from '@/api/modules/k8sResources';
import { useXtermSession, type PodShellOption } from './terminal-utils';
import { PodTerminalSelectors, TerminalHeaderBar } from './TerminalChrome';

export function PodXtermTerminal({
  clusterId, namespace, podName, containers, selectedContainer, onSelectContainer,
}: {
  clusterId: string; namespace: string; podName: string;
  containers: PodContainerStatus[]; selectedContainer: string; onSelectContainer: (name: string) => void;
}) {
  const { t } = useTranslation();
  const [selectedShell, setSelectedShell] = useState<PodShellOption>('auto');
  const [fullscreen, setFullscreen] = useState(false);

  const { containerRef, termRef, status, connect, disconnect } = useXtermSession({
    reattachKey: fullscreen,
    initialBanner: t('pods.terminal.placeholder'),
  });

  useEffect(() => () => disconnect(), [clusterId, namespace, podName, disconnect]);

  const handleConnect = useCallback(() => {
    if (!clusterId || !namespace || !podName) return;
    void connect({
      path: `/clusters/${encodeURIComponent(clusterId)}/namespaces/${encodeURIComponent(namespace)}/pods/${encodeURIComponent(podName)}/exec`,
      params: { container: selectedContainer || undefined, shell: selectedShell === 'auto' ? undefined : selectedShell },
      onOpen: (_ws, term) => {
        const target = `${podName}${selectedContainer ? ` (${selectedContainer})` : ''}`;
        term?.writeln(`\r\n\x1b[32m${t('pods.terminal.connectedMsg', { target })}\x1b[0m`);
      },
    });
  }, [clusterId, namespace, podName, selectedContainer, selectedShell, connect, t]);

  const terminalWindow = (
    <div className={fullscreen ? 'fixed inset-0 z-[100] flex h-screen w-screen flex-col bg-[#0b0d12] text-zinc-100' : 'flex h-[520px] flex-col overflow-hidden rounded-lg border border-zinc-800 bg-[#0b0d12] text-zinc-100'}>
      <TerminalHeaderBar
        status={status}
        fullscreen={fullscreen}
        onToggleFullscreen={() => setFullscreen((v) => !v)}
        onClear={() => termRef.current?.clear()}
        left={
          <>
            <span className="hidden max-w-[180px] truncate font-mono text-xs font-medium text-zinc-200 sm:inline">{podName}</span>
            <PodTerminalSelectors
              containers={containers} selectedContainer={selectedContainer}
              onContainerChange={(v) => { onSelectContainer(v); if (status !== 'disconnected') disconnect(); }}
              selectedShell={selectedShell}
              onShellChange={(v) => { setSelectedShell(v); if (status !== 'disconnected') disconnect(); }}
            />
          </>
        }
        right={
          status === 'connected' ? (
            <button type="button" onClick={disconnect} className="inline-flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded px-2 text-xs text-zinc-300 transition-colors hover:bg-zinc-800 hover:text-white">
              <Unplug className="h-3.5 w-3.5 shrink-0" /><span>{t('pods.terminal.disconnect')}</span>
            </button>
          ) : (
            <button type="button" disabled={status === 'connecting'} onClick={handleConnect} className="inline-flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded bg-emerald-600/90 px-2.5 text-xs font-medium text-white transition-colors hover:bg-emerald-500 disabled:opacity-50">
              <Plug className="h-3.5 w-3.5 shrink-0" /><span>{t('pods.terminal.connect')}</span>
            </button>
          )
        }
      />
      <div ref={containerRef} className="min-h-0 w-full flex-1 bg-[#0b0d12] p-2.5" />
    </div>
  );

  return fullscreen ? createPortal(terminalWindow, document.body) : terminalWindow;
}
