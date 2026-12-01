import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { issueWsTicket } from '@/api/modules/auth';

export type TerminalConnectionStatus = 'disconnected' | 'connecting' | 'connected';

export const POD_SHELL_OPTIONS = ['auto', '/bin/bash', '/bin/sh', '/bin/ash'] as const;
export type PodShellOption = (typeof POD_SHELL_OPTIONS)[number];

/**
 * 通过 POST /api/v1/auth/ws-ticket 换取一次性短效票据（30s TTL、用后即焚），
 * 构造安全的 WebSocket 连接地址，避免长期 Bearer Token 暴露在 URL 与代理日志中。
 */
export async function buildTicketedWsURL(
  path: string,
  extraParams?: Record<string, string | undefined>,
): Promise<string> {
  const ticket = await issueWsTicket();
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const apiBase = (import.meta.env.VITE_API_BASE_URL || '/api/v1').replace(/\/$/, '');
  const prefix = apiBase.startsWith('http')
    ? apiBase.replace(/^http/, 'ws')
    : `${protocol}//${window.location.host}${apiBase}`;

  const params = new URLSearchParams();
  if (extraParams) {
    for (const [key, value] of Object.entries(extraParams)) {
      if (value) params.set(key, value);
    }
  }
  params.set('ticket', ticket);

  const normalizedPath = path.startsWith('/') ? path : `/${path}`;
  return `${prefix}${normalizedPath}?${params.toString()}`;
}

/** 创建统一深色主题的 xterm.js 实例与 FitAddon。 */
export function createDarkXterm(): { term: Terminal; fit: FitAddon } {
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
  return { term, fit };
}

/** 根据连接状态返回顶栏圆点指示灯样式。 */
export function getTerminalStatusDotClass(status: TerminalConnectionStatus): string {
  if (status === 'connected') {
    return 'bg-emerald-400 shadow-[0_0_8px_rgba(52,211,153,0.65)]';
  }
  if (status === 'connecting') {
    return 'bg-amber-400 animate-pulse';
  }
  return 'bg-zinc-500';
}

/** 检测常见容器无 Shell（distroless / scratch）错误并附带友好排查提示。 */
export function isMissingShellError(raw: string): boolean {
  const lower = raw.toLowerCase();
  return (
    lower.includes('no such file or directory') ||
    lower.includes('executable file not found') ||
    lower.includes('stat /bin/')
  );
}
