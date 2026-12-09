import { useCallback, useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { FolderUp, KeyRound, Lock, Plug, RotateCw, ShieldCheck, Terminal as TerminalIcon, Unplug } from 'lucide-react';
import { toast } from 'sonner';
import { clustersApi, type ClusterNode, type NodeSSHProfile } from '@/api/modules/clusters';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { useXtermSession } from './terminal-utils';
import { TerminalHeaderBar } from './TerminalChrome';
import { RemoteFileManagerDialog } from './RemoteFileManagerDialog';

const SAVED_SECRET_MASK = '************';
const DARK_INPUT = 'h-9 border-zinc-700 bg-zinc-900 font-mono text-xs text-zinc-100';

export function NodeWebSshSheet({
  open, clusterId, node, onOpenChange,
}: { open: boolean; clusterId: string; node: ClusterNode | null; onOpenChange: (open: boolean) => void }) {
  if (!open || !clusterId || !node) return null;
  return createPortal(
    <NodeWebSshModal key={`${clusterId}:${node.name}`} clusterId={clusterId} node={node} onClose={() => onOpenChange(false)} />,
    document.body,
  );
}

function NodeWebSshModal({ clusterId, node, onClose }: { clusterId: string; node: ClusterNode; onClose: () => void }) {
  const { t } = useTranslation();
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
  const [showAuthPanel, setShowAuthPanel] = useState(true);
  const [authError, setAuthError] = useState('');
  const [fullscreen, setFullscreen] = useState(false);
  const [fileManagerOpen, setFileManagerOpen] = useState(false);

  const { containerRef, termRef, status, connect, disconnect } = useXtermSession({
    mounted: !showAuthPanel,
    reattachKey: fullscreen,
    onWsErrorText: setAuthError,
    disconnectOnWsError: true,
    showDistrolessHint: false,
  });

  useEffect(() => {
    let active = true;
    clustersApi.getNodeSSHProfile(clusterId, node.name)
      .then((p) => {
        if (!active) return;
        setSavedProfile(p);
        if (!p.saved) return;
        if (p.host) setHost(p.host);
        if (p.port > 0) setPort(String(p.port));
        if (p.username) setUsername(p.username);
        if (p.auth_type === 'key' || p.auth_type === 'password') setAuthType(p.auth_type);
        if (p.has_secret && p.auth_type === 'password') setPassword(SAVED_SECRET_MASK);
        if (p.has_passphrase && p.auth_type === 'key') setPassphrase(SAVED_SECRET_MASK);
        setRemember(true);
      })
      .catch(() => {});
    return () => { active = false; };
  }, [clusterId, node.name]);

  useEffect(() => {
    const prev = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    const onKeyDown = (e: KeyboardEvent) => { if (e.key === 'Escape' && showAuthPanel) onClose(); };
    window.addEventListener('keydown', onKeyDown);
    return () => { document.body.style.overflow = prev; window.removeEventListener('keydown', onKeyDown); };
  }, [showAuthPanel, onClose]);

  const hasSavedMatchingSecret = Boolean(savedProfile?.saved && savedProfile.has_secret && savedProfile.auth_type === authType);
  const canConnect = host.trim() !== '' && username.trim() !== '' && (hasSavedMatchingSecret || (authType === 'password' ? password !== '' : privateKey.trim() !== ''));
  const displayHost = host.trim() || node.internal_ip;

  const handleConnect = () => {
    if (!canConnect) return;
    setAuthError(''); setShowAuthPanel(false);
    void connect({
      path: `/clusters/${encodeURIComponent(clusterId)}/nodes/${encodeURIComponent(node.name)}/ssh`,
      deferResizeGate: true,
      resizeDelayMs: 60,
      onOpen: (ws, term) => {
        const parsedPort = Number.parseInt(port, 10);
        const effectivePort = Number.isNaN(parsedPort) ? 22 : parsedPort;
        const effPwd = authType === 'password' && password !== SAVED_SECRET_MASK ? password : '';
        const effKey = authType === 'key' ? privateKey : '';
        const effPass = authType === 'key' && passphrase !== SAVED_SECRET_MASK ? passphrase : '';
        const useSaved = (authType === 'password' ? effPwd : effKey.trim()) === '' && hasSavedMatchingSecret;
        ws.send(JSON.stringify({
          type: 'auth', host: host.trim(), port: effectivePort, username: username.trim(),
          auth_type: authType, password: effPwd, private_key: effKey, passphrase: effPass,
          remember, use_saved_secret: useSaved, cols: term?.cols || 120, rows: term?.rows || 36,
        }));
        if (remember) {
          setSavedProfile({
            saved: true, host: host.trim(), port: effectivePort, username: username.trim(),
            auth_type: authType, has_secret: true, has_passphrase: Boolean(passphrase || savedProfile?.has_passphrase),
          });
        }
      },
    });
  };

  const listNodeFiles = useCallback((p: string) => clustersApi.listNodeSSHFiles(clusterId, node.name, p), [clusterId, node.name]);
  const uploadNodeFile = useCallback((d: string, f: File, onP?: (n: number) => void) => clustersApi.uploadNodeSSHFile(clusterId, node.name, d, f, onP), [clusterId, node.name]);
  const downloadNodeFile = useCallback((p: string) => clustersApi.downloadNodeSSHFile(clusterId, node.name, p), [clusterId, node.name]);

  const savedBadge = hasSavedMatchingSecret && (
    <span className="inline-flex items-center gap-1 rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300">
      <ShieldCheck className="h-3 w-3" />{t('nodes.ssh.savedBadge')}
    </span>
  );

  return (
    <div className={`fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-[2px] ${fullscreen ? 'p-0' : 'p-3 sm:p-6'}`}>
      <div className={`flex flex-col overflow-hidden bg-[#0b0d12] text-zinc-100 shadow-2xl ${fullscreen ? 'h-screen w-screen rounded-none border-0' : 'h-[86vh] w-[94vw] max-w-6xl rounded-xl border border-zinc-800'}`}>
        <TerminalHeaderBar
          status={status}
          fullscreen={fullscreen}
          showClear={!showAuthPanel}
          onToggleFullscreen={() => setFullscreen((v) => !v)}
          onClear={() => termRef.current?.clear()}
          onClose={() => { disconnect(); onClose(); }}
          left={
            <>
              <span className="truncate font-mono text-xs font-semibold text-zinc-100">{username.trim() || 'root'}@{node.name}</span>
              {displayHost && <span className="hidden rounded bg-zinc-800/90 px-1.5 py-0.5 font-mono text-[11px] text-zinc-400 sm:inline">{displayHost}:{port || '22'}</span>}
            </>
          }
          right={
            <>
              {(savedProfile?.saved || status === 'connected') && (
                <button type="button" title={t('fileTransfer.openButton')} onClick={() => setFileManagerOpen(true)} className="inline-flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded px-2 text-xs text-zinc-300 transition-colors hover:bg-zinc-800 hover:text-white">
                  <FolderUp className="h-3.5 w-3.5 shrink-0 text-sky-400" /><span className="hidden sm:inline">{t('fileTransfer.openButton')}</span>
                </button>
              )}
              {!showAuthPanel && (status === 'connected' ? (
                <button type="button" onClick={disconnect} className="inline-flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded px-2 text-xs text-zinc-300 transition-colors hover:bg-zinc-800 hover:text-white">
                  <Unplug className="h-3.5 w-3.5 shrink-0" /><span className="hidden sm:inline">{t('pods.terminal.disconnect')}</span>
                </button>
              ) : (
                <button type="button" onClick={() => { disconnect(); setShowAuthPanel(true); }} className="inline-flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded bg-emerald-600/90 px-2.5 text-xs font-medium text-white transition-colors hover:bg-emerald-500">
                  <RotateCw className="h-3.5 w-3.5 shrink-0" /><span>{t('pods.terminal.connect')}</span>
                </button>
              ))}
            </>
          }
        />

        {showAuthPanel ? (
          <div className="flex flex-1 items-center justify-center overflow-y-auto p-6">
            <form className="w-full max-w-md space-y-4 rounded-xl border border-zinc-800 bg-[#141720] p-6 shadow-xl" onSubmit={(e) => { e.preventDefault(); handleConnect(); }}>
              <div className="space-y-1">
                <h3 className="flex items-center gap-2 font-mono text-sm font-semibold text-zinc-100">
                  <TerminalIcon className="h-4 w-4 text-emerald-400" /><span>{t('nodes.ssh.title', { name: node.name })}</span>
                </h3>
                <p className="text-xs leading-relaxed text-zinc-400">{t('nodes.ssh.description')}</p>
              </div>
              {authError && <div className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 font-mono text-xs text-rose-300">{authError}</div>}

              <div className="grid grid-cols-12 gap-3">
                <div className="col-span-8 space-y-1.5">
                  <Label htmlFor="ssh-host" className="text-xs text-zinc-300">{t('nodes.ssh.host')}</Label>
                  <Input id="ssh-host" value={host} onChange={(e) => setHost(e.target.value)} placeholder={t('nodes.ssh.hostPlaceholder')} className={DARK_INPUT} />
                </div>
                <div className="col-span-4 space-y-1.5">
                  <Label htmlFor="ssh-port" className="text-xs text-zinc-300">{t('nodes.ssh.port')}</Label>
                  <Input id="ssh-port" type="number" min={1} max={65535} value={port} onChange={(e) => setPort(e.target.value)} className={DARK_INPUT} />
                </div>
              </div>

              <div className="grid grid-cols-12 gap-3">
                <div className="col-span-5 space-y-1.5">
                  <Label htmlFor="ssh-user" className="text-xs text-zinc-300">{t('nodes.ssh.username')}</Label>
                  <Input id="ssh-user" value={username} onChange={(e) => setUsername(e.target.value)} className={DARK_INPUT} />
                </div>
                <div className="col-span-7 space-y-1.5">
                  <Label className="text-xs text-zinc-300">{t('nodes.ssh.authMode')}</Label>
                  <div className="grid grid-cols-2 gap-1.5">
                    {([['password', Lock, 'nodes.ssh.authPassword'], ['key', KeyRound, 'nodes.ssh.authKey']] as const).map(([mode, Icon, labelKey]) => (
                      <Button
                        key={mode} type="button" size="sm" variant={authType === mode ? 'default' : 'outline'}
                        className={authType === mode ? 'h-9 px-2 text-xs' : 'h-9 border-zinc-700 bg-zinc-900 px-2 text-xs text-zinc-300 hover:bg-zinc-800 hover:text-white'}
                        onClick={() => setAuthType(mode)}
                      >
                        <Icon className="mr-1 h-3.5 w-3.5" />{t(labelKey)}
                      </Button>
                    ))}
                  </div>
                </div>
              </div>

              {authType === 'password' ? (
                <div className="space-y-1.5">
                  <div className="flex items-center justify-between"><Label htmlFor="ssh-password" className="text-xs text-zinc-300">{t('nodes.ssh.password')}</Label>{savedBadge}</div>
                  <Input
                    id="ssh-password" type="password" autoFocus={!hasSavedMatchingSecret} value={password}
                    onFocus={() => { if (password === SAVED_SECRET_MASK) setPassword(''); }}
                    onBlur={() => { if (!password && hasSavedMatchingSecret) setPassword(SAVED_SECRET_MASK); }}
                    onChange={(e) => setPassword(e.target.value)}
                    placeholder={t(hasSavedMatchingSecret ? 'nodes.ssh.savedPasswordPlaceholder' : 'nodes.ssh.passwordPlaceholder')}
                    className={DARK_INPUT}
                  />
                </div>
              ) : (
                <div className="space-y-2.5">
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between"><Label htmlFor="ssh-key" className="text-xs text-zinc-300">{t('nodes.ssh.privateKey')}</Label>{savedBadge}</div>
                    <textarea id="ssh-key" value={privateKey} onChange={(e) => setPrivateKey(e.target.value)} rows={4} spellCheck={false} placeholder={hasSavedMatchingSecret ? t('nodes.ssh.savedKeyPlaceholder') : '-----BEGIN OPENSSH PRIVATE KEY-----'} className="w-full resize-y rounded-md border border-zinc-700 bg-zinc-900 p-2.5 font-mono text-xs text-zinc-100 focus:outline-none focus:ring-2 focus:ring-ring" />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="ssh-passphrase" className="text-xs text-zinc-300">{t('nodes.ssh.passphrase')}</Label>
                    <Input
                      id="ssh-passphrase" type="password" value={passphrase}
                      onFocus={() => { if (passphrase === SAVED_SECRET_MASK) setPassphrase(''); }}
                      onBlur={() => { if (!passphrase && savedProfile?.has_passphrase) setPassphrase(SAVED_SECRET_MASK); }}
                      onChange={(e) => setPassphrase(e.target.value)} className={DARK_INPUT}
                    />
                  </div>
                </div>
              )}

              <div className="flex items-center justify-between gap-2 pt-0.5">
                <label className="flex cursor-pointer items-center gap-2 text-xs text-zinc-300">
                  <Checkbox checked={remember} onCheckedChange={(c) => setRemember(c === true)} className="border-zinc-600 data-[state=checked]:border-primary" />
                  <span>{t('nodes.ssh.remember')}</span>
                </label>
                {savedProfile?.saved && (
                  <button
                    type="button" disabled={clearingSaved}
                    onClick={async () => {
                      setClearingSaved(true);
                      try {
                        await clustersApi.deleteNodeSSHProfile(clusterId, node.name);
                        setSavedProfile(null); setPassword(''); setPrivateKey(''); setPassphrase('');
                        toast.success(t('nodes.ssh.clearedSaved'));
                      } catch (err) { toast.error(err instanceof Error ? err.message : t('common.error')); }
                      finally { setClearingSaved(false); }
                    }}
                    className="text-xs text-zinc-400 underline-offset-2 transition-colors hover:text-rose-400 hover:underline disabled:opacity-50"
                  >
                    {t('nodes.ssh.clearSaved')}
                  </button>
                )}
              </div>
              <Button type="submit" className="w-full" disabled={!canConnect}><Plug className="mr-1.5 h-4 w-4" />{t('pods.terminal.connect')}</Button>
            </form>
          </div>
        ) : (
          <div ref={containerRef} className="min-h-0 w-full flex-1 bg-[#0b0d12] p-2.5" />
        )}
      </div>

      <RemoteFileManagerDialog
        open={fileManagerOpen} onOpenChange={setFileManagerOpen}
        title={t('fileTransfer.nodeTitle', { name: node.name })}
        subtitle={displayHost ? `${username.trim() || 'root'}@${displayHost}:${port || '22'}` : undefined}
        initialPath="/" listFiles={listNodeFiles} uploadFile={uploadNodeFile} downloadFile={downloadNodeFile}
      />
    </div>
  );
}
