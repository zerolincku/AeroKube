import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FolderUp, KeyRound, Lock, Plug, RotateCw, ShieldAlert, ShieldCheck, Terminal as TerminalIcon, Unplug, Upload } from 'lucide-react';
import { toast } from 'sonner';
import { clustersApi, type ClusterNode, type NodeSSHProfile } from '@/api/modules/clusters';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { useXtermSession } from './terminal-utils';
import { TerminalHeaderBar, TerminalModalDialog, TerminalViewport } from './TerminalChrome';
import { RemoteFileManagerDialog } from './RemoteFileManagerDialog';

const SAVED_SECRET_MASK = '************';
const DARK_INPUT = 'h-9 border-zinc-700 bg-zinc-900 font-mono text-xs text-zinc-100';

export function NodeWebSshSheet({
  open, clusterId, node, onOpenChange,
}: { open: boolean; clusterId: string; node: ClusterNode | null; onOpenChange: (open: boolean) => void }) {
  if (!open || !clusterId || !node) return null;
  return (
    <NodeWebSshModal key={`${clusterId}:${node.name}`} clusterId={clusterId} node={node} onClose={() => onOpenChange(false)} />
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
  const [resettingHostKey, setResettingHostKey] = useState(false);
  const keyFileInputRef = useRef<HTMLInputElement | null>(null);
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

  const hasSavedMatchingSecret = Boolean(savedProfile?.saved && savedProfile.has_secret && savedProfile.auth_type === authType);
  const canOpenFileManager = Boolean(savedProfile?.saved && savedProfile?.has_secret);
  const canConnect = host.trim() !== '' && username.trim() !== '' && (hasSavedMatchingSecret || (authType === 'password' ? password !== '' : privateKey.trim() !== ''));
  const displayHost = host.trim() || node.internal_ip;

  useEffect(() => {
    if (status !== 'connected') return;
    let active = true;
    clustersApi.getNodeSSHProfile(clusterId, node.name)
      .then((p) => { if (active) setSavedProfile(p); })
      .catch(() => {});
    return () => { active = false; };
  }, [status, clusterId, node.name]);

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
      },
    });
  };

  const listNodeFiles = useCallback((p: string) => clustersApi.listNodeSSHFiles(clusterId, node.name, p), [clusterId, node.name]);
  const uploadNodeFile = useCallback((d: string, f: File, onP?: (n: number) => void) => clustersApi.uploadNodeSSHFile(clusterId, node.name, d, f, onP), [clusterId, node.name]);
  const downloadNodeFile = useCallback((p: string) => clustersApi.downloadNodeSSHFile(clusterId, node.name, p), [clusterId, node.name]);
  const mkdirNode = useCallback(async (p: string) => { await clustersApi.mkdirNodeSSH(clusterId, node.name, p); }, [clusterId, node.name]);
  const deleteNodeFile = useCallback(async (p: string) => { await clustersApi.deleteNodeSSHFile(clusterId, node.name, p); }, [clusterId, node.name]);
  const renameNodeFile = useCallback(async (o: string, n: string) => { await clustersApi.renameNodeSSHFile(clusterId, node.name, o, n); }, [clusterId, node.name]);
  const readNodeFile = useCallback((p: string) => clustersApi.readNodeSSHFile(clusterId, node.name, p), [clusterId, node.name]);
  const writeNodeFile = useCallback(async (p: string, c: string) => { await clustersApi.writeNodeSSHFile(clusterId, node.name, p, c); }, [clusterId, node.name]);
  const downloadNodeArchive = useCallback((p: string) => clustersApi.downloadNodeSSHArchive(clusterId, node.name, p), [clusterId, node.name]);

  const handleResetHostKey = async () => {
    setResettingHostKey(true);
    try {
      const updated = await clustersApi.resetNodeSSHHostKey(clusterId, node.name);
      setSavedProfile(updated);
      toast.success(t('nodes.ssh.hostKeyResetSuccess', { defaultValue: 'SSH host key fingerprint reset (TOFU will re-trust on next connect)' }));
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setResettingHostKey(false);
    }
  };

  const savedBadge = hasSavedMatchingSecret && (
    <span className="inline-flex items-center gap-1 rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300">
      <ShieldCheck className="h-3 w-3" />{t('nodes.ssh.savedBadge')}
    </span>
  );

  return (
    <TerminalModalDialog
      open
      onOpenChange={(next) => { if (!next) { disconnect(); onClose(); } }}
      title={t('nodes.ssh.title', { name: node.name })}
      fullscreen={fullscreen}
      allowEscapeClose={showAuthPanel}
      onOpenAutoFocus={showAuthPanel ? undefined : (e) => {
        e.preventDefault();
        if (termRef.current) termRef.current.focus();
        else (e.currentTarget as HTMLElement | null)?.focus({ preventScroll: true });
      }}
    >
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
            <button
              type="button"
              disabled={!canOpenFileManager}
              title={canOpenFileManager ? t('fileTransfer.openButton') : t('nodes.ssh.fileTransferRequiresSaved', { defaultValue: 'Save SSH credentials first (enable Remember and connect) to use file transfer' })}
              onClick={() => { if (canOpenFileManager) setFileManagerOpen(true); }}
              className="inline-flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded px-2 text-xs text-zinc-300 transition-colors hover:bg-zinc-800 hover:text-white disabled:cursor-not-allowed disabled:opacity-45 disabled:hover:bg-transparent disabled:hover:text-zinc-300"
            >
              <FolderUp className="h-3.5 w-3.5 shrink-0 text-sky-400" /><span className="hidden sm:inline">{t('fileTransfer.openButton')}</span>
            </button>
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
        <div className="aero-scroll-dark flex flex-1 items-center justify-center overflow-y-auto p-6">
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
                  <div className="flex items-center justify-between gap-2">
                    <Label htmlFor="ssh-key" className="text-xs text-zinc-300">{t('nodes.ssh.privateKey')}</Label>
                    <div className="flex items-center gap-2">
                      {savedBadge}
                      <input
                        ref={keyFileInputRef}
                        type="file"
                        accept=".pem,.key,text/plain"
                        className="hidden"
                        onChange={async (e) => {
                          const file = e.target.files?.[0];
                          if (!file) return;
                          setPrivateKey(await file.text());
                          e.target.value = '';
                        }}
                      />
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        className="h-6 border-zinc-700 bg-zinc-900 px-2 text-[11px] text-zinc-300 hover:bg-zinc-800 hover:text-white"
                        onClick={() => keyFileInputRef.current?.click()}
                      >
                        <Upload className="mr-1 h-3 w-3" />
                        {t('nodes.ssh.uploadKeyFile', { defaultValue: 'Upload .pem/.key' })}
                      </Button>
                    </div>
                  </div>
                  <textarea id="ssh-key" value={privateKey} onChange={(e) => setPrivateKey(e.target.value)} rows={4} spellCheck={false} placeholder={hasSavedMatchingSecret ? t('nodes.ssh.savedKeyPlaceholder') : '-----BEGIN OPENSSH PRIVATE KEY-----'} className="aero-scroll-dark w-full resize-y rounded-md border border-zinc-700 bg-zinc-900 p-2.5 font-mono text-xs text-zinc-100 focus:outline-none focus:ring-2 focus:ring-ring" />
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

            {savedProfile?.host_key_fingerprint && (
              <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-zinc-800 bg-zinc-900/70 px-3 py-2 text-[11px]">
                <div className="min-w-0 space-y-0.5">
                  <div className="flex items-center gap-1.5 font-medium text-zinc-300">
                    <ShieldAlert className="h-3.5 w-3.5 text-emerald-400" />
                    <span>{t('nodes.ssh.hostKeyFingerprint', { defaultValue: 'Trusted Host Key (TOFU)' })}</span>
                  </div>
                  <div className="truncate font-mono text-[10px] text-zinc-400" title={savedProfile.host_key_fingerprint}>
                    {savedProfile.host_key_fingerprint}
                  </div>
                </div>
                <button
                  type="button"
                  disabled={resettingHostKey}
                  onClick={() => void handleResetHostKey()}
                  className="shrink-0 text-xs text-amber-400 underline-offset-2 hover:underline disabled:opacity-50"
                >
                  {t('nodes.ssh.resetHostKey', { defaultValue: 'Reset HostKey' })}
                </button>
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
        <TerminalViewport containerRef={containerRef} />
      )}

      <RemoteFileManagerDialog
        open={fileManagerOpen} onOpenChange={setFileManagerOpen}
        title={t('fileTransfer.nodeTitle', { name: node.name })}
        subtitle={displayHost ? `${username.trim() || 'root'}@${displayHost}:${port || '22'}` : undefined}
        initialPath="/"
        listFiles={listNodeFiles}
        uploadFile={uploadNodeFile}
        downloadFile={downloadNodeFile}
        onMkdir={mkdirNode}
        onDeleteFile={deleteNodeFile}
        onRenameFile={renameNodeFile}
        onReadFile={readNodeFile}
        onWriteFile={writeNodeFile}
        onDownloadArchive={downloadNodeArchive}
      />
    </TerminalModalDialog>
  );
}
