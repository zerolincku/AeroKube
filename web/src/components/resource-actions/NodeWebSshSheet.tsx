import { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import {
  FolderUp,
  KeyRound,
  Lock,
  Maximize2,
  Minimize2,
  Plug,
  RotateCw,
  ShieldCheck,
  Terminal as TerminalIcon,
  Trash2,
  Unplug,
  X,
} from 'lucide-react';
import { toast } from 'sonner';
import type { Terminal } from '@xterm/xterm';
import type { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import {
  clustersApi,
  type ClusterNode,
  type NodeSSHProfile,
} from '@/api/modules/clusters';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import {
  buildTicketedWsURL,
  createDarkXterm,
  getTerminalStatusDotClass,
  type TerminalConnectionStatus,
} from './terminal-utils';
import { RemoteFileManagerDialog } from './RemoteFileManagerDialog';

const SAVED_SECRET_MASK = '************';
const WS_KEEPALIVE_MS = 25_000;

export function NodeWebSshSheet({
  open,
  clusterId,
  node,
  onOpenChange,
}: {
  open: boolean;
  clusterId: string;
  node: ClusterNode | null;
  onOpenChange: (open: boolean) => void;
}) {
  if (!open || !clusterId || !node) return null;

  return createPortal(
    <NodeWebSshModal
      key={`${clusterId}:${node.name}`}
      clusterId={clusterId}
      node={node}
      onClose={() => onOpenChange(false)}
    />,
    document.body,
  );
}

function NodeWebSshModal({
  clusterId,
  node,
  onClose,
}: {
  clusterId: string;
  node: ClusterNode;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const containerRef = useRef<HTMLDivElement | null>(null);
  const termRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const pingTimerRef = useRef<number | null>(null);
  const resizeTimerRef = useRef<number | null>(null);
  const authSentRef = useRef(false);
  const connectSeqRef = useRef(0);

  const [host, setHost] = useState(node.internal_ip || '');
  const [port, setPort] = useState('22');
  const [username, setUsername] = useState('root');
  const [authType, setAuthType] = useState<'password' | 'key'>('password');
  const [password, setPassword] = useState('');
  const [privateKey, setPrivateKey] = useState('');
  const [passphrase, setPassphrase] = useState('');
  const [remember, setRemember] = useState(true);
  const [savedProfile, setSavedProfile] = useState<NodeSSHProfile | null>(null);
  const [clearingSaved, setClearingSaved] = useState(false);

  const [status, setStatus] = useState<TerminalConnectionStatus>('disconnected');
  const [showAuthPanel, setShowAuthPanel] = useState(true);
  const [authError, setAuthError] = useState('');
  const [fullscreen, setFullscreen] = useState(false);
  const [fileManagerOpen, setFileManagerOpen] = useState(false);

  const listNodeFiles = useCallback(
    (dirPath: string) => clustersApi.listNodeSSHFiles(clusterId, node.name, dirPath),
    [clusterId, node.name],
  );
  const uploadNodeFile = useCallback(
    (destDir: string, file: File, onProgress?: (percent: number) => void) =>
      clustersApi.uploadNodeSSHFile(clusterId, node.name, destDir, file, onProgress),
    [clusterId, node.name],
  );
  const downloadNodeFile = useCallback(
    (filePath: string) => clustersApi.downloadNodeSSHFile(clusterId, node.name, filePath),
    [clusterId, node.name],
  );

  // 打开时拉取已保存的连接配置（回显 IP/端口/用户名，绝不回显密码或私钥）
  useEffect(() => {
    let active = true;
    clustersApi
      .getNodeSSHProfile(clusterId, node.name)
      .then((profile) => {
        if (!active) return;
        setSavedProfile(profile);
        if (profile.saved) {
          if (profile.host) setHost(profile.host);
          if (profile.port > 0) setPort(String(profile.port));
          if (profile.username) setUsername(profile.username);
          if (profile.auth_type === 'key' || profile.auth_type === 'password') {
            setAuthType(profile.auth_type);
          }
          if (profile.has_secret && profile.auth_type === 'password') {
            setPassword(SAVED_SECRET_MASK);
          }
          if (profile.has_passphrase && profile.auth_type === 'key') {
            setPassphrase(SAVED_SECRET_MASK);
          }
          setRemember(true);
        }
      })
      .catch(() => {
        // 忽略读取失败，保持默认值
      });
    return () => {
      active = false;
    };
  }, [clusterId, node.name]);

  const sendResize = useCallback(() => {
    const fit = fitRef.current;
    const term = termRef.current;
    if (!fit || !term) return;
    try {
      fit.fit();
      if (authSentRef.current && wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
        wsRef.current.send(
          JSON.stringify({
            type: 'resize',
            cols: term.cols,
            rows: term.rows,
          }),
        );
      }
    } catch {
      // ignore layout timing error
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
    authSentRef.current = false;
    clearTimers();
    if (wsRef.current) {
      wsRef.current.close();
      wsRef.current = null;
    }
    setStatus('disconnected');
  }, [clearTimers]);

  useEffect(() => {
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && showAuthPanel) {
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => {
      document.body.style.overflow = prevOverflow;
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [showAuthPanel, onClose]);

  useEffect(() => {
    if (showAuthPanel) return;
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
      term.dispose();
      termRef.current = null;
      fitRef.current = null;
    };
  }, [showAuthPanel, sendResize]);

  useEffect(() => {
    return () => {
      disconnect();
    };
  }, [disconnect]);

  useEffect(() => {
    if (showAuthPanel) return;
    const id = window.setTimeout(() => sendResize(), 60);
    return () => window.clearTimeout(id);
  }, [fullscreen, showAuthPanel, sendResize]);

  const hasSavedMatchingSecret = Boolean(
    savedProfile?.saved && savedProfile.has_secret && savedProfile.auth_type === authType,
  );

  const canConnect =
    host.trim() !== '' &&
    username.trim() !== '' &&
    (hasSavedMatchingSecret ||
      (authType === 'password' ? password !== '' : privateKey.trim() !== ''));

  const handleConnect = async () => {
    if (!canConnect) return;
    disconnect();
    const seq = ++connectSeqRef.current;
    setAuthError('');
    setShowAuthPanel(false);
    setStatus('connecting');

    let url: string;
    try {
      url = await buildTicketedWsURL(
        `/clusters/${encodeURIComponent(clusterId)}/nodes/${encodeURIComponent(node.name)}/ssh`,
      );
    } catch (err) {
      if (connectSeqRef.current !== seq) return;
      const msg = err instanceof Error ? err.message : t('pods.terminal.errorMsg');
      termRef.current?.writeln(`\r\n\x1b[31m[error] ${msg}\x1b[0m`);
      setAuthError(msg);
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
      const parsedPort = Number.parseInt(port, 10);
      const effectivePort = Number.isNaN(parsedPort) ? 22 : parsedPort;
      const effectivePassword =
        authType === 'password' && password !== SAVED_SECRET_MASK ? password : '';
      const effectiveKey = authType === 'key' ? privateKey : '';
      const effectivePassphrase =
        authType === 'key' && passphrase !== SAVED_SECRET_MASK ? passphrase : '';
      const typedSecret = authType === 'password' ? effectivePassword : effectiveKey.trim();
      const useSavedSecret = typedSecret === '' && hasSavedMatchingSecret;

      const term = termRef.current;
      // 必须先发送首帧 auth 握手消息，之后才允许发送 resize / ping 帧
      ws.send(
        JSON.stringify({
          type: 'auth',
          host: host.trim(),
          port: effectivePort,
          username: username.trim(),
          auth_type: authType,
          password: effectivePassword,
          private_key: effectiveKey,
          passphrase: effectivePassphrase,
          remember,
          use_saved_secret: useSavedSecret,
          cols: term?.cols || 120,
          rows: term?.rows || 36,
        }),
      );
      authSentRef.current = true;

      if (remember) {
        setSavedProfile({
          saved: true,
          host: host.trim(),
          port: effectivePort,
          username: username.trim(),
          auth_type: authType,
          has_secret: true,
          has_passphrase: Boolean(passphrase || savedProfile?.has_passphrase),
        });
      }
      setStatus('connected');
      clearTimers();
      resizeTimerRef.current = window.setTimeout(() => {
        resizeTimerRef.current = null;
        if (connectSeqRef.current !== seq) return;
        sendResize();
        termRef.current?.focus();
      }, 60);
      pingTimerRef.current = window.setInterval(() => {
        if (ws.readyState === WebSocket.OPEN && authSentRef.current) {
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
          setAuthError(msg.data);
          setStatus('disconnected');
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
      setAuthError(t('pods.terminal.errorMsg'));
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
  };

  const handleClearSaved = async () => {
    setClearingSaved(true);
    try {
      await clustersApi.deleteNodeSSHProfile(clusterId, node.name);
      setSavedProfile(null);
      setPassword('');
      setPrivateKey('');
      setPassphrase('');
      toast.success(t('nodes.ssh.clearedSaved'));
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setClearingSaved(false);
    }
  };

  const statusDotClass = getTerminalStatusDotClass(status);

  const displayHost = host.trim() || node.internal_ip;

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
        {/* 极简 44px 深色终端顶栏 */}
        <div className="flex h-11 shrink-0 items-center justify-between gap-3 border-b border-zinc-800 bg-[#141720] px-3.5">
          <div className="flex min-w-0 items-center gap-2.5">
            <span className={`h-2.5 w-2.5 shrink-0 rounded-full ${statusDotClass}`} />
            <TerminalIcon className="h-4 w-4 shrink-0 text-emerald-400" />
            <span className="truncate font-mono text-xs font-semibold text-zinc-100">
              {username.trim() || 'root'}@{node.name}
            </span>
            {displayHost && (
              <span className="hidden rounded bg-zinc-800/90 px-1.5 py-0.5 font-mono text-[11px] text-zinc-400 sm:inline">
                {displayHost}:{port || '22'}
              </span>
            )}
            <span className="shrink-0 whitespace-nowrap rounded-full bg-zinc-800 px-2 py-0.5 text-[11px] text-zinc-300">
              {t(`pods.terminal.status.${status}`)}
            </span>
          </div>

          <div className="flex shrink-0 items-center gap-1">
            {(savedProfile?.saved || status === 'connected') && (
              <button
                type="button"
                title={t('fileTransfer.openButton')}
                onClick={() => setFileManagerOpen(true)}
                className="inline-flex h-7 shrink-0 whitespace-nowrap items-center gap-1.5 rounded px-2 text-xs text-zinc-300 transition-colors hover:bg-zinc-800 hover:text-white"
              >
                <FolderUp className="h-3.5 w-3.5 shrink-0 text-sky-400" />
                <span className="hidden sm:inline">{t('fileTransfer.openButton')}</span>
              </button>
            )}
            {!showAuthPanel && (
              <>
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
                    onClick={() => setShowAuthPanel(true)}
                    className="inline-flex h-7 shrink-0 whitespace-nowrap items-center gap-1.5 rounded bg-emerald-600/90 px-2.5 text-xs font-medium text-white transition-colors hover:bg-emerald-500"
                  >
                    <RotateCw className="h-3.5 w-3.5 shrink-0" />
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
              </>
            )}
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

        {/* 主体区域：未连接时居中精简登录卡片，连接后 100% 全画布渲染 xterm.js */}
        {showAuthPanel ? (
          <div className="flex flex-1 items-center justify-center overflow-y-auto p-6">
            <form
              className="w-full max-w-md space-y-4 rounded-xl border border-zinc-800 bg-[#141720] p-6 shadow-xl"
              onSubmit={(e) => {
                e.preventDefault();
                handleConnect();
              }}
            >
              <div className="space-y-1">
                <h3 className="flex items-center gap-2 font-mono text-sm font-semibold text-zinc-100">
                  <TerminalIcon className="h-4 w-4 text-emerald-400" />
                  <span>{t('nodes.ssh.title', { name: node.name })}</span>
                </h3>
                <p className="text-xs leading-relaxed text-zinc-400">
                  {t('nodes.ssh.description')}
                </p>
              </div>

              {authError && (
                <div className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 font-mono text-xs text-rose-300">
                  {authError}
                </div>
              )}

              {/* 主机 IP + 端口 */}
              <div className="grid grid-cols-12 gap-3">
                <div className="col-span-8 space-y-1.5">
                  <Label htmlFor="ssh-host" className="text-xs text-zinc-300">
                    {t('nodes.ssh.host')}
                  </Label>
                  <Input
                    id="ssh-host"
                    value={host}
                    onChange={(e) => setHost(e.target.value)}
                    placeholder={t('nodes.ssh.hostPlaceholder')}
                    className="h-9 border-zinc-700 bg-zinc-900 font-mono text-xs text-zinc-100"
                  />
                </div>
                <div className="col-span-4 space-y-1.5">
                  <Label htmlFor="ssh-port" className="text-xs text-zinc-300">
                    {t('nodes.ssh.port')}
                  </Label>
                  <Input
                    id="ssh-port"
                    type="number"
                    min={1}
                    max={65535}
                    value={port}
                    onChange={(e) => setPort(e.target.value)}
                    className="h-9 border-zinc-700 bg-zinc-900 font-mono text-xs text-zinc-100"
                  />
                </div>
              </div>

              {/* 用户名 + 认证方式 */}
              <div className="grid grid-cols-12 gap-3">
                <div className="col-span-5 space-y-1.5">
                  <Label htmlFor="ssh-user" className="text-xs text-zinc-300">
                    {t('nodes.ssh.username')}
                  </Label>
                  <Input
                    id="ssh-user"
                    value={username}
                    onChange={(e) => setUsername(e.target.value)}
                    className="h-9 border-zinc-700 bg-zinc-900 font-mono text-xs text-zinc-100"
                  />
                </div>
                <div className="col-span-7 space-y-1.5">
                  <Label className="text-xs text-zinc-300">{t('nodes.ssh.authMode')}</Label>
                  <div className="grid grid-cols-2 gap-1.5">
                    <Button
                      type="button"
                      size="sm"
                      variant={authType === 'password' ? 'default' : 'outline'}
                      className={
                        authType === 'password'
                          ? 'h-9 px-2 text-xs'
                          : 'h-9 border-zinc-700 bg-zinc-900 px-2 text-xs text-zinc-300 hover:bg-zinc-800 hover:text-white'
                      }
                      onClick={() => setAuthType('password')}
                    >
                      <Lock className="mr-1 h-3.5 w-3.5" />
                      {t('nodes.ssh.authPassword')}
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant={authType === 'key' ? 'default' : 'outline'}
                      className={
                        authType === 'key'
                          ? 'h-9 px-2 text-xs'
                          : 'h-9 border-zinc-700 bg-zinc-900 px-2 text-xs text-zinc-300 hover:bg-zinc-800 hover:text-white'
                      }
                      onClick={() => setAuthType('key')}
                    >
                      <KeyRound className="mr-1 h-3.5 w-3.5" />
                      {t('nodes.ssh.authKey')}
                    </Button>
                  </div>
                </div>
              </div>

              {/* 密码 / 私钥输入（已记住时不回显明文，留空直接连接或输入新值覆盖） */}
              {authType === 'password' ? (
                <div className="space-y-1.5">
                  <div className="flex items-center justify-between">
                    <Label htmlFor="ssh-password" className="text-xs text-zinc-300">
                      {t('nodes.ssh.password')}
                    </Label>
                    {hasSavedMatchingSecret && (
                      <span className="inline-flex items-center gap-1 rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300">
                        <ShieldCheck className="h-3 w-3" />
                        {t('nodes.ssh.savedBadge')}
                      </span>
                    )}
                  </div>
                  <Input
                    id="ssh-password"
                    type="password"
                    autoFocus={!hasSavedMatchingSecret}
                    value={password}
                    onFocus={() => {
                      if (password === SAVED_SECRET_MASK) {
                        setPassword('');
                      }
                    }}
                    onBlur={() => {
                      if (password === '' && hasSavedMatchingSecret) {
                        setPassword(SAVED_SECRET_MASK);
                      }
                    }}
                    onChange={(e) => setPassword(e.target.value)}
                    placeholder={
                      hasSavedMatchingSecret
                        ? t('nodes.ssh.savedPasswordPlaceholder')
                        : t('nodes.ssh.passwordPlaceholder')
                    }
                    className="h-9 border-zinc-700 bg-zinc-900 font-mono text-xs text-zinc-100"
                  />
                </div>
              ) : (
                <div className="space-y-2.5">
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between">
                      <Label htmlFor="ssh-key" className="text-xs text-zinc-300">
                        {t('nodes.ssh.privateKey')}
                      </Label>
                      {hasSavedMatchingSecret && (
                        <span className="inline-flex items-center gap-1 rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300">
                          <ShieldCheck className="h-3 w-3" />
                          {t('nodes.ssh.savedBadge')}
                        </span>
                      )}
                    </div>
                    <textarea
                      id="ssh-key"
                      value={privateKey}
                      onChange={(e) => setPrivateKey(e.target.value)}
                      rows={4}
                      spellCheck={false}
                      placeholder={
                        hasSavedMatchingSecret
                          ? t('nodes.ssh.savedKeyPlaceholder')
                          : '-----BEGIN OPENSSH PRIVATE KEY-----'
                      }
                      className="w-full resize-y rounded-md border border-zinc-700 bg-zinc-900 p-2.5 font-mono text-xs text-zinc-100 focus:outline-none focus:ring-2 focus:ring-ring"
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="ssh-passphrase" className="text-xs text-zinc-300">
                      {t('nodes.ssh.passphrase')}
                    </Label>
                    <Input
                      id="ssh-passphrase"
                      type="password"
                      value={passphrase}
                      onFocus={() => {
                        if (passphrase === SAVED_SECRET_MASK) {
                          setPassphrase('');
                        }
                      }}
                      onBlur={() => {
                        if (passphrase === '' && savedProfile?.has_passphrase) {
                          setPassphrase(SAVED_SECRET_MASK);
                        }
                      }}
                      onChange={(e) => setPassphrase(e.target.value)}
                      className="h-9 border-zinc-700 bg-zinc-900 font-mono text-xs text-zinc-100"
                    />
                  </div>
                </div>
              )}

              {/* 记住连接信息 & 清除已保存 */}
              <div className="flex items-center justify-between gap-2 pt-0.5">
                <label className="flex cursor-pointer items-center gap-2 text-xs text-zinc-300">
                  <Checkbox
                    checked={remember}
                    onCheckedChange={(checked) => setRemember(checked === true)}
                    className="border-zinc-600 data-[state=checked]:border-primary"
                  />
                  <span>{t('nodes.ssh.remember')}</span>
                </label>
                {savedProfile?.saved && (
                  <button
                    type="button"
                    disabled={clearingSaved}
                    onClick={() => void handleClearSaved()}
                    className="text-xs text-zinc-400 underline-offset-2 transition-colors hover:text-rose-400 hover:underline disabled:opacity-50"
                  >
                    {t('nodes.ssh.clearSaved')}
                  </button>
                )}
              </div>

              <Button type="submit" className="w-full" disabled={!canConnect}>
                <Plug className="mr-1.5 h-4 w-4" />
                {t('pods.terminal.connect')}
              </Button>
            </form>
          </div>
        ) : (
          <div ref={containerRef} className="min-h-0 flex-1 w-full bg-[#0b0d12] p-2.5" />
        )}
      </div>

      <RemoteFileManagerDialog
        open={fileManagerOpen}
        onOpenChange={setFileManagerOpen}
        title={t('fileTransfer.nodeTitle', { name: node.name })}
        subtitle={displayHost ? `${username.trim() || 'root'}@${displayHost}:${port || '22'}` : undefined}
        initialPath="/"
        listFiles={listNodeFiles}
        uploadFile={uploadNodeFile}
        downloadFile={downloadNodeFile}
      />
    </div>
  );
}
