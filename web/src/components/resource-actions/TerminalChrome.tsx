import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Broom, Maximize2, Minimize2, Terminal as TerminalIcon, X } from 'lucide-react';
import { Dialog as DialogPrimitive } from 'radix-ui';
import type { PodContainerStatus } from '@/api/modules/k8sResources';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import {
  POD_SHELL_OPTIONS, getTerminalStatusDotClass, type PodShellOption, type TerminalConnectionStatus,
} from './terminal-utils';

export function TerminalModalDialog({
  open,
  onOpenChange,
  title,
  fullscreen,
  allowEscapeClose = false,
  onOpenAutoFocus,
  children,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  fullscreen: boolean;
  allowEscapeClose?: boolean;
  onOpenAutoFocus?: (event: Event) => void;
  children: ReactNode;
}) {
  return (
    <DialogPrimitive.Root open={open} onOpenChange={onOpenChange}>
      <DialogPrimitive.Portal container={typeof document !== 'undefined' ? document.body : undefined}>
        <DialogPrimitive.Overlay className="fixed inset-0 z-50 bg-black/70 backdrop-blur-[2px]" />
        <DialogPrimitive.Content
          aria-describedby={undefined}
          onEscapeKeyDown={(e) => {
            if (!allowEscapeClose) e.preventDefault();
          }}
          onPointerDownOutside={(e) => e.preventDefault()}
          onInteractOutside={(e) => e.preventDefault()}
          onOpenAutoFocus={onOpenAutoFocus}
          className={`fixed inset-0 z-50 flex flex-col overflow-hidden bg-[#0b0d12] text-zinc-100 shadow-2xl outline-none ${
            fullscreen
              ? 'h-dvh w-screen rounded-none border-0'
              : 'm-auto h-[86vh] w-[94vw] max-w-6xl rounded-xl border border-zinc-800'
          }`}
        >
          <DialogPrimitive.Title className="sr-only">{title}</DialogPrimitive.Title>
          {children}
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}

export function TerminalHeaderBar({
  status, left, right, fullscreen, onToggleFullscreen, onClear, showClear = true, onClose,
}: {
  status: TerminalConnectionStatus; left: ReactNode; right: ReactNode; fullscreen: boolean;
  onToggleFullscreen: () => void; onClear?: () => void; showClear?: boolean; onClose?: () => void;
}) {
  const { t } = useTranslation();
  const fsLabel = fullscreen ? t('pods.terminal.exitFullscreen') : t('pods.terminal.fullscreen');
  return (
    <div className="flex h-11 shrink-0 items-center justify-between gap-2.5 border-b border-zinc-800 bg-[#141720] px-3.5">
      <div className="flex min-w-0 items-center gap-2.5">
        <span className={`h-2.5 w-2.5 shrink-0 rounded-full ${getTerminalStatusDotClass(status)}`} />
        <TerminalIcon className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
        {left}
        <span className="shrink-0 whitespace-nowrap rounded-full bg-zinc-800 px-2 py-0.5 text-[11px] text-zinc-300">
          {t(`pods.terminal.status.${status}`)}
        </span>
      </div>
      <div className="flex shrink-0 items-center gap-1">
        {right}
        {showClear && onClear && (
          <button type="button" title={t('pods.terminal.clear')} aria-label={t('pods.terminal.clear')} onClick={onClear} className="inline-flex h-7 w-7 items-center justify-center rounded text-zinc-400 transition-colors hover:bg-zinc-800 hover:text-white">
            <Broom className="h-3.5 w-3.5" />
          </button>
        )}
        <button type="button" title={fsLabel} aria-label={fsLabel} onClick={onToggleFullscreen} className="inline-flex h-7 w-7 items-center justify-center rounded text-zinc-400 transition-colors hover:bg-zinc-800 hover:text-white">
          {fullscreen ? <Minimize2 className="h-3.5 w-3.5" /> : <Maximize2 className="h-3.5 w-3.5" />}
        </button>
        {onClose && (
          <button type="button" aria-label={t('common.actions.cancel')} onClick={onClose} className="inline-flex h-7 w-7 items-center justify-center rounded text-zinc-400 transition-colors hover:bg-rose-500/20 hover:text-rose-400">
            <X className="h-4 w-4" />
          </button>
        )}
      </div>
    </div>
  );
}

/**
 * Keeps outer visual padding separate from the xterm mount element.
 * FitAddon reads parentElement's border-box height/width without subtracting its padding,
 * so mounting xterm directly on a padded container overflows and clips the bottom row.
 */
export function TerminalViewport({
  containerRef,
}: {
  containerRef: (el: HTMLDivElement | null) => void;
}) {
  return (
    <div className="flex min-h-0 w-full flex-1 flex-col overflow-hidden bg-[#0b0d12] p-2.5">
      <div
        ref={containerRef}
        data-slot="terminal-viewport"
        className="aero-xterm min-h-0 w-full flex-1 overflow-hidden"
      />
    </div>
  );
}

export function filterExecutableContainers(containers: PodContainerStatus[]): PodContainerStatus[] {
  const filtered = containers.filter(
    (c) => !(c.init && (c.state === 'Terminated' || c.reason === 'Completed') && (c.exit_code ?? 0) === 0),
  );
  return filtered.length > 0 ? filtered : containers;
}

export function PodTerminalSelectors({
  containers, selectedContainer, onContainerChange, selectedShell, onShellChange,
}: {
  containers: PodContainerStatus[]; selectedContainer: string; onContainerChange: (v: string) => void;
  selectedShell: PodShellOption; onShellChange: (v: PodShellOption) => void;
}) {
  const { t } = useTranslation();
  const selectable = filterExecutableContainers(containers);
  return (
    <>
      {selectable.length > 0 && (
        <div className="w-36 shrink-0">
          <Select value={selectedContainer} onValueChange={onContainerChange}>
            <SelectTrigger aria-label={t('pods.logs.container')} className="h-7 border-zinc-700 bg-zinc-900 font-mono text-xs text-zinc-100">
              <SelectValue placeholder={t('pods.logs.container')} />
            </SelectTrigger>
            <SelectContent>
              {selectable.map((c) => (
                <SelectItem key={`${c.init ? 'init-' : ''}${c.ephemeral ? 'eph-' : ''}${c.name}`} value={c.name}>
                  {c.name}{c.init ? ` (${t('pods.detail.initTag')})` : c.ephemeral ? ' (debug)' : ''}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}
      <div className="w-28 shrink-0">
        <Select value={selectedShell} onValueChange={(v) => onShellChange(v as PodShellOption)}>
          <SelectTrigger aria-label={t('pods.terminal.shell')} className="h-7 border-zinc-700 bg-zinc-900 font-mono text-xs text-zinc-100">
            <SelectValue placeholder={t('pods.terminal.shell')} />
          </SelectTrigger>
          <SelectContent>
            {POD_SHELL_OPTIONS.map((opt) => (
              <SelectItem key={opt} value={opt}>{opt === 'auto' ? t('pods.terminal.shellAuto') : opt}</SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
    </>
  );
}
