import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Check, Copy, Send } from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type PodContainerStatus,
  type PodDetail,
  type PortForwardHTTPResponse,
} from '@/api/modules/k8sResources';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';

export function PodDebugContainerDialog({
  open,
  clusterId,
  namespace,
  podName,
  containers,
  onOpenChange,
  onCreated,
}: {
  open: boolean;
  clusterId: string;
  namespace: string;
  podName: string;
  containers: PodContainerStatus[];
  onOpenChange: (open: boolean) => void;
  onCreated?: (updated: PodDetail) => void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open && clusterId && namespace && podName && (
        <PodDebugContainerDialogBody
          key={`${clusterId}:${namespace}:${podName}`}
          clusterId={clusterId}
          namespace={namespace}
          podName={podName}
          containers={containers}
          onClose={() => onOpenChange(false)}
          onCreated={onCreated}
        />
      )}
    </Dialog>
  );
}

function PodDebugContainerDialogBody({
  clusterId,
  namespace,
  podName,
  containers,
  onClose,
  onCreated,
}: {
  clusterId: string;
  namespace: string;
  podName: string;
  containers: PodContainerStatus[];
  onClose: () => void;
  onCreated?: (updated: PodDetail) => void;
}) {
  const { t } = useTranslation();
  const defaultTarget = containers.find((c) => !c.init)?.name || containers[0]?.name || '';
  const [debugImage, setDebugImage] = useState('nicolaka/netshoot:latest');
  const [debugTarget, setDebugTarget] = useState(defaultTarget);
  const [debugCmd, setDebugCmd] = useState('sh');
  const [busy, setBusy] = useState(false);

  const handleCreate = async () => {
    if (!debugImage.trim()) return;
    setBusy(true);
    try {
      const cmdParts = debugCmd.trim() ? debugCmd.trim().split(/\s+/) : undefined;
      const updated = await k8sResourcesApi.createPodEphemeralContainer(clusterId, namespace, podName, {
        image: debugImage.trim(),
        target_container: debugTarget || undefined,
        command: cmdParts,
        stdin: true,
        tty: true,
      });
      toast.success(t('pods.toast.debugCreated', { defaultValue: 'Ephemeral debug container created' }));
      onCreated?.(updated);
      onClose();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <DialogContent className="sm:max-w-md">
      <DialogHeader>
        <DialogTitle>{t('pods.debugDialog.title', { defaultValue: 'Attach Ephemeral Debug Container' })}</DialogTitle>
        <DialogDescription>
          {t('pods.debugDialog.description', {
            defaultValue: 'Inject an ephemeral debug container into the running Pod namespace without restarting existing containers.',
          })}
        </DialogDescription>
      </DialogHeader>
      <div className="space-y-3 text-xs">
        <div className="space-y-1">
          <Label>{t('k8sResources.wizard.image')}</Label>
          <Input value={debugImage} onChange={(e) => setDebugImage(e.target.value)} className="font-mono text-xs" />
        </div>
        <div className="space-y-1">
          <Label>{t('pods.debugDialog.targetContainer', { defaultValue: 'Target Container (share process namespace)' })}</Label>
          <Select value={debugTarget || '_none'} onValueChange={(v) => setDebugTarget(v === '_none' ? '' : v)}>
            <SelectTrigger className="h-8 font-mono text-xs"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="_none">—</SelectItem>
              {containers.map((c) => <SelectItem key={c.name} value={c.name}>{c.name}</SelectItem>)}
            </SelectContent>
          </Select>
        </div>
        <div className="space-y-1">
          <Label>{t('k8sResources.wizard.command')}</Label>
          <Input value={debugCmd} onChange={(e) => setDebugCmd(e.target.value)} placeholder="sh" className="font-mono text-xs" />
        </div>
      </div>
      <DialogFooter>
        <Button variant="outline" disabled={busy} onClick={onClose}>{t('common.actions.cancel')}</Button>
        <Button disabled={busy || !debugImage.trim()} onClick={() => void handleCreate()}>
          {t('pods.debugDialog.createBtn', { defaultValue: 'Attach Container' })}
        </Button>
      </DialogFooter>
    </DialogContent>
  );
}

export function PodPortForwardDialog({
  open,
  clusterId,
  namespace,
  podName,
  onOpenChange,
}: {
  open: boolean;
  clusterId: string;
  namespace: string;
  podName: string;
  onOpenChange: (open: boolean) => void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open && clusterId && namespace && podName && (
        <PodPortForwardDialogBody
          key={`${clusterId}:${namespace}:${podName}`}
          clusterId={clusterId}
          namespace={namespace}
          podName={podName}
          onClose={() => onOpenChange(false)}
        />
      )}
    </Dialog>
  );
}

function PodPortForwardDialogBody({
  clusterId,
  namespace,
  podName,
  onClose,
}: {
  clusterId: string;
  namespace: string;
  podName: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [pfPort, setPfPort] = useState('80');
  const [pfMethod, setPfMethod] = useState('GET');
  const [pfPath, setPfPath] = useState('/');
  const [pfBody, setPfBody] = useState('');
  const [pfProbing, setPfProbing] = useState(false);
  const [pfResponse, setPfResponse] = useState<PortForwardHTTPResponse | null>(null);
  const [pfCopiedCmd, setPfCopiedCmd] = useState(false);

  const kubectlPortForwardCmd = `kubectl port-forward -n ${namespace} pod/${podName} ${pfPort || '8080'}:${pfPort || '80'}`;
  const pfWsPath = k8sResourcesApi.portForwardPodWsPath(clusterId, namespace, podName, Number.parseInt(pfPort, 10) || 80);

  const handlePortForwardProbe = async () => {
    const portNum = Number.parseInt(pfPort, 10);
    if (!Number.isFinite(portNum) || portNum < 1 || portNum > 65535) return;
    setPfProbing(true);
    setPfResponse(null);
    try {
      const res = await k8sResourcesApi.probePodPortForwardHTTP(clusterId, namespace, podName, {
        port: portNum,
        method: pfMethod,
        path: pfPath.trim() || '/',
        body: pfMethod !== 'GET' && pfMethod !== 'HEAD' && pfBody ? pfBody : undefined,
      });
      setPfResponse(res);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setPfProbing(false);
    }
  };

  return (
    <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
      <DialogHeader>
        <DialogTitle>{t('pods.portForward.title', { defaultValue: 'Pod Port-Forward & HTTP Probe' })}</DialogTitle>
        <DialogDescription>
          {t('pods.portForward.description', {
            defaultValue: 'Test an HTTP endpoint directly over an ephemeral SPDY port-forward stream or copy the CLI/WebSocket tunnel details.',
          })}
        </DialogDescription>
      </DialogHeader>
      <div className="space-y-4 text-xs">
        <div className="space-y-1.5 rounded-lg border bg-muted/20 p-3">
          <div className="flex items-center justify-between gap-2">
            <span className="font-semibold">kubectl port-forward</span>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-6 px-2 text-xs"
              onClick={async () => {
                await navigator.clipboard.writeText(kubectlPortForwardCmd);
                setPfCopiedCmd(true);
                window.setTimeout(() => setPfCopiedCmd(false), 1500);
              }}
            >
              {pfCopiedCmd ? <Check className="mr-1 h-3 w-3" /> : <Copy className="mr-1 h-3 w-3" />}{t('k8sResources.wizard.copy')}
            </Button>
          </div>
          <pre className="aero-scroll-dark overflow-x-auto rounded bg-zinc-950 p-2 font-mono text-[11px] text-zinc-100">{kubectlPortForwardCmd}</pre>
          <div className="break-all font-mono text-[10px] text-muted-foreground">WS Tunnel: {pfWsPath}</div>
        </div>

        <div className="space-y-3 rounded-lg border p-3">
          <div className="font-semibold">{t('pods.portForward.httpProbeTitle', { defaultValue: 'HTTP Probe via Port-Forward' })}</div>
          <div className="grid grid-cols-12 gap-2">
            <div className="col-span-3 space-y-1">
              <Label className="text-[11px]">Port</Label>
              <Input type="number" min={1} max={65535} value={pfPort} onChange={(e) => setPfPort(e.target.value)} className="h-8 font-mono text-xs" />
            </div>
            <div className="col-span-3 space-y-1">
              <Label className="text-[11px]">Method</Label>
              <Select value={pfMethod} onValueChange={setPfMethod}>
                <SelectTrigger className="h-8 font-mono text-xs"><SelectValue /></SelectTrigger>
                <SelectContent>
                  {['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD'].map((m) => <SelectItem key={m} value={m}>{m}</SelectItem>)}
                </SelectContent>
              </Select>
            </div>
            <div className="col-span-6 space-y-1">
              <Label className="text-[11px]">Path</Label>
              <Input value={pfPath} onChange={(e) => setPfPath(e.target.value)} placeholder="/healthz" className="h-8 font-mono text-xs" />
            </div>
          </div>
          {pfMethod !== 'GET' && pfMethod !== 'HEAD' && (
            <div className="space-y-1">
              <Label className="text-[11px]">Request Body</Label>
              <Textarea value={pfBody} onChange={(e) => setPfBody(e.target.value)} rows={2} className="font-mono text-xs" />
            </div>
          )}
          <Button type="button" size="sm" disabled={pfProbing} onClick={() => void handlePortForwardProbe()}>
            <Send className="mr-1.5 h-3.5 w-3.5" />{pfProbing ? t('common.loading') : t('pods.portForward.sendProbe', { defaultValue: 'Send HTTP Probe' })}
          </Button>
        </div>

        {pfResponse && (
          <div className="space-y-2 rounded-lg border bg-muted/20 p-3">
            <div className="flex items-center justify-between font-mono text-xs">
              <Badge variant={pfResponse.status_code >= 400 ? 'destructive' : 'secondary'}>
                HTTP {pfResponse.status_code}
              </Badge>
              <span className="text-muted-foreground">{pfResponse.latency_ms} ms</span>
            </div>
            <pre className="aero-scroll-dark max-h-48 overflow-auto rounded bg-zinc-950 p-2 font-mono text-[11px] text-zinc-100 whitespace-pre-wrap break-all">
              {pfResponse.body || '(empty body)'}
            </pre>
          </div>
        )}
      </div>
      <DialogFooter>
        <Button variant="outline" onClick={onClose}>{t('common.close')}</Button>
      </DialogFooter>
    </DialogContent>
  );
}
