import { useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useInRouterContext, useNavigate } from 'react-router-dom';
import {
  AlertTriangle, Copy, Download, Eye, EyeOff, FileUp, Link2, Lock,
  LockKeyhole, Pencil, Plus, RefreshCw, Save, ShieldCheck, Sparkles, Trash2,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type ConfigMapDetail,
  type K8sEventItem,
  type ResourceReferenceItem,
  type SecretDetail,
  type SecretRevealEntry,
  type ServiceDetail,
} from '@/api/modules/k8sResources';
import { can } from '@/api/modules/rbac';
import { ROUTE_PATHS } from '@/config/paths';
import { useStore } from '@/store/useStore';
import { buildResourceDiagnoseLaunch } from '@/lib/ai-diagnose';
import { formatBytes, formatDateTime } from '@/lib/format';
import { EventsListPanel, QuickActionButton } from '@/components/k8s/K8sPrimitives';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { StatusBadge } from '@/components/ui/status-badge';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { YamlEditorWithDiff } from './YamlEditorWithDiff';

export type InspectResourceTarget =
  | { kind: 'service'; name: string; namespace: string }
  | { kind: 'configmap'; name: string; namespace: string }
  | { kind: 'secret'; name: string; namespace: string };

const TITLE_KEYS = {
  service: 'k8sResources.detail.serviceTitle',
  configmap: 'k8sResources.detail.configMapTitle',
  secret: 'k8sResources.detail.secretTitle',
} as const;

interface KvEditorRow {
  key: string;
  value: string;
  readOnly?: boolean;
  binary?: boolean;
}

interface ParsedX509Certificate {
  subject: string;
  commonName: string;
  issuer: string;
  notBefore?: string;
  notAfter?: string;
  sans: string[];
  daysRemaining: number | null;
  expired: boolean;
  expiringSoon: boolean;
}

interface DockerRegistryEntry {
  registry: string;
  username: string;
  email: string;
  hasAuth: boolean;
}

// ---- Pure-JS ASN.1 / DER X.509 PEM Certificate Parser ----

interface Asn1Node {
  tag: number;
  start: number;
  valueStart: number;
  valueEnd: number;
}

function readAsn1Node(bytes: Uint8Array, offset: number): Asn1Node | null {
  if (offset >= bytes.length) return null;
  const tag = bytes[offset];
  let cursor = offset + 1;
  if (cursor >= bytes.length) return null;
  const lenByte = bytes[cursor++];
  let length = 0;
  if ((lenByte & 0x80) === 0) {
    length = lenByte;
  } else {
    const octets = lenByte & 0x7f;
    if (octets === 0 || octets > 4 || cursor + octets > bytes.length) return null;
    for (let i = 0; i < octets; i++) {
      length = length * 256 + bytes[cursor++];
    }
  }
  const valueStart = cursor;
  const valueEnd = Math.min(bytes.length, valueStart + length);
  return { tag, start: offset, valueStart, valueEnd };
}

function listAsn1Children(bytes: Uint8Array, node: Asn1Node): Asn1Node[] {
  const children: Asn1Node[] = [];
  let cursor = node.valueStart;
  while (cursor < node.valueEnd) {
    const child = readAsn1Node(bytes, cursor);
    if (!child || child.valueEnd <= cursor) break;
    children.push(child);
    cursor = child.valueEnd;
  }
  return children;
}

function decodeOid(bytes: Uint8Array, node: Asn1Node): string {
  if (node.valueEnd <= node.valueStart) return '';
  const first = bytes[node.valueStart];
  const parts = [Math.floor(first / 40), first % 40];
  let acc = 0;
  for (let i = node.valueStart + 1; i < node.valueEnd; i++) {
    const b = bytes[i];
    acc = (acc << 7) | (b & 0x7f);
    if ((b & 0x80) === 0) {
      parts.push(acc);
      acc = 0;
    }
  }
  return parts.join('.');
}

function decodeAsn1String(bytes: Uint8Array, node: Asn1Node): string {
  const slice = bytes.subarray(node.valueStart, node.valueEnd);
  if (node.tag === 0x1e) {
    // BMPString (UTF-16BE)
    let out = '';
    for (let i = 0; i + 1 < slice.length; i += 2) {
      out += String.fromCharCode((slice[i] << 8) | slice[i + 1]);
    }
    return out;
  }
  return new TextDecoder('utf-8', { fatal: false }).decode(slice);
}

const OID_SHORT_NAMES: Record<string, string> = {
  '2.5.4.3': 'CN',
  '2.5.4.6': 'C',
  '2.5.4.7': 'L',
  '2.5.4.8': 'ST',
  '2.5.4.10': 'O',
  '2.5.4.11': 'OU',
};

function parseX509Name(bytes: Uint8Array, seqNode: Asn1Node): { dn: string; cn: string } {
  const parts: string[] = [];
  let cn = '';
  for (const rdnSet of listAsn1Children(bytes, seqNode)) {
    for (const atv of listAsn1Children(bytes, rdnSet)) {
      const pair = listAsn1Children(bytes, atv);
      if (pair.length < 2) continue;
      const oid = decodeOid(bytes, pair[0]);
      const val = decodeAsn1String(bytes, pair[1]);
      const label = OID_SHORT_NAMES[oid] || oid;
      if (oid === '2.5.4.3' && !cn) cn = val;
      parts.push(`${label}=${val}`);
    }
  }
  return { dn: parts.join(', '), cn };
}

function parseAsn1Time(bytes: Uint8Array, node: Asn1Node): Date | null {
  const raw = decodeAsn1String(bytes, node).trim();
  const utc = /^(\d{2})(\d{2})(\d{2})(\d{2})(\d{2})(\d{2})?Z$/i.exec(raw);
  if (node.tag === 0x17 && utc) {
    const yy = Number(utc[1]);
    const year = yy >= 50 ? 1900 + yy : 2000 + yy;
    return new Date(Date.UTC(year, Number(utc[2]) - 1, Number(utc[3]), Number(utc[4]), Number(utc[5]), Number(utc[6] || '0')));
  }
  const gen = /^(\d{4})(\d{2})(\d{2})(\d{2})(\d{2})(\d{2})?Z$/i.exec(raw);
  if (gen) {
    return new Date(Date.UTC(Number(gen[1]), Number(gen[2]) - 1, Number(gen[3]), Number(gen[4]), Number(gen[5]), Number(gen[6] || '0')));
  }
  return null;
}

function formatIpBytes(slice: Uint8Array): string {
  if (slice.length === 4) {
    return Array.from(slice).join('.');
  }
  if (slice.length === 16) {
    const groups: string[] = [];
    for (let i = 0; i < 16; i += 2) {
      groups.push(((slice[i] << 8) | slice[i + 1]).toString(16));
    }
    return groups.join(':');
  }
  return '';
}

function parsePemCertificates(pem: string): ParsedX509Certificate[] {
  const matches = Array.from(
    pem.matchAll(/-----BEGIN CERTIFICATE-----([A-Za-z0-9+/=\r\n\s]+?)-----END CERTIFICATE-----/g),
  );
  const certs: ParsedX509Certificate[] = [];

  for (const m of matches) {
    try {
      const bin = atob(m[1].replace(/\s+/g, ''));
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);

      const root = readAsn1Node(bytes, 0);
      if (!root || root.tag !== 0x30) continue;
      const certChildren = listAsn1Children(bytes, root);
      if (certChildren.length === 0) continue;
      const tbs = certChildren[0];
      const tbsFields = listAsn1Children(bytes, tbs);
      if (tbsFields.length < 6) continue;

      let idx = 0;
      if (tbsFields[0].tag === 0xa0) idx = 1; // optional [0] EXPLICIT version
      // skip serialNumber (idx) and signature alg (idx + 1)
      const issuerNode = tbsFields[idx + 2];
      const validityNode = tbsFields[idx + 3];
      const subjectNode = tbsFields[idx + 4];
      if (!issuerNode || !validityNode || !subjectNode) continue;

      const issuer = parseX509Name(bytes, issuerNode);
      const subject = parseX509Name(bytes, subjectNode);
      const valChildren = listAsn1Children(bytes, validityNode);
      const notBeforeDate = valChildren[0] ? parseAsn1Time(bytes, valChildren[0]) : null;
      const notAfterDate = valChildren[1] ? parseAsn1Time(bytes, valChildren[1]) : null;

      const sans: string[] = [];
      const extWrapper = tbsFields.find((f) => f.tag === 0xa3);
      if (extWrapper) {
        const extSeq = listAsn1Children(bytes, extWrapper)[0];
        if (extSeq) {
          for (const ext of listAsn1Children(bytes, extSeq)) {
            const parts = listAsn1Children(bytes, ext);
            if (parts.length < 2) continue;
            if (decodeOid(bytes, parts[0]) !== '2.5.29.17') continue;
            const octet = parts[parts.length - 1];
            const sanSeq = readAsn1Node(bytes, octet.valueStart);
            if (!sanSeq) continue;
            for (const gn of listAsn1Children(bytes, sanSeq)) {
              if (gn.tag === 0x82) sans.push(`DNS:${decodeAsn1String(bytes, gn)}`);
              else if (gn.tag === 0x87) {
                const ip = formatIpBytes(bytes.subarray(gn.valueStart, gn.valueEnd));
                if (ip) sans.push(`IP:${ip}`);
              } else if (gn.tag === 0x86) sans.push(`URI:${decodeAsn1String(bytes, gn)}`);
              else if (gn.tag === 0x81) sans.push(`Email:${decodeAsn1String(bytes, gn)}`);
            }
          }
        }
      }

      const daysRemaining = notAfterDate ? Math.floor((notAfterDate.getTime() - Date.now()) / 86400000) : null;
      certs.push({
        subject: subject.dn || subject.cn || '—',
        commonName: subject.cn || subject.dn || '—',
        issuer: issuer.dn || issuer.cn || '—',
        notBefore: notBeforeDate?.toISOString(),
        notAfter: notAfterDate?.toISOString(),
        sans,
        daysRemaining,
        expired: daysRemaining !== null && daysRemaining < 0,
        expiringSoon: daysRemaining !== null && daysRemaining >= 0 && daysRemaining <= 30,
      });
    } catch {
      // Ignore malformed individual certificate blocks
    }
  }
  return certs;
}

function parseDockerConfigJson(raw: string): DockerRegistryEntry[] | null {
  try {
    const parsed = JSON.parse(raw) as { auths?: Record<string, { username?: string; email?: string; auth?: string }> };
    if (!parsed || typeof parsed !== 'object' || !parsed.auths || typeof parsed.auths !== 'object') return null;
    return Object.entries(parsed.auths).map(([registry, cfg]) => ({
      registry,
      username: cfg?.username || '—',
      email: cfg?.email || '—',
      hasAuth: Boolean(cfg?.auth),
    }));
  } catch {
    return null;
  }
}

function encodeBase64Utf8(raw: string): string {
  const bytes = new TextEncoder().encode(raw);
  let bin = '';
  for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]);
  return btoa(bin);
}

function byteLengthFromBase64(b64: string): number {
  const clean = b64.replace(/\s+/g, '');
  if (!clean) return 0;
  const padding = clean.endsWith('==') ? 2 : clean.endsWith('=') ? 1 : 0;
  return Math.max(0, Math.floor((clean.length * 3) / 4) - padding);
}

function downloadBase64File(filename: string, b64: string) {
  const bin = atob(b64.replace(/\s+/g, ''));
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  const blob = new Blob([bytes], { type: 'application/octet-stream' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
}

function fileToBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const buf = reader.result as ArrayBuffer;
      const bytes = new Uint8Array(buf);
      let bin = '';
      for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]);
      resolve(btoa(bin));
    };
    reader.onerror = () => reject(reader.error || new Error('Failed to read file'));
    reader.readAsArrayBuffer(file);
  });
}

function SafeLinkButton({
  to, children, className, title,
}: {
  to: string; children: React.ReactNode; className?: string; title?: string;
}) {
  const inRouter = useInRouterContext();
  if (!inRouter) {
    return (
      <a href={`#${to}`} title={title} className={className}>
        {children}
      </a>
    );
  }
  return <RouterJumpButton to={to} title={title} className={className}>{children}</RouterJumpButton>;
}

function RouterJumpButton({
  to, children, className, title,
}: {
  to: string; children: React.ReactNode; className?: string; title?: string;
}) {
  const navigate = useNavigate();
  return (
    <button type="button" title={title} onClick={() => navigate(to)} className={className}>
      {children}
    </button>
  );
}

function KVBadgeSection({ title, map, variant }: { title: string; map: Record<string, string>; variant: 'secondary' | 'outline' }) {
  const entries = Object.entries(map);
  return (
    <div className="space-y-2">
      <h3 className="text-xs font-semibold text-muted-foreground">{title}</h3>
      <div className="flex flex-wrap gap-1.5">
        {entries.length === 0 ? <span className="text-xs text-muted-foreground">—</span> : entries.map(([k, v]) => (
          <Badge key={k} variant={variant} className={`font-mono text-[11px] ${variant === 'outline' ? 'max-w-full truncate' : ''}`}>{k}={v}</Badge>
        ))}
      </div>
    </div>
  );
}

function KvEditor({
  rows, setRows, saving, textareaRows = 3, onCancel, onSave,
}: {
  rows: KvEditorRow[];
  setRows: React.Dispatch<React.SetStateAction<KvEditorRow[]>>;
  saving: boolean; textareaRows?: number; onCancel: () => void; onSave: () => Promise<void>;
}) {
  const { t } = useTranslation();
  return (
    <div className="space-y-3 rounded-lg border p-3">
      {rows.map((row, idx) => (
        <div key={idx} className="space-y-1.5 rounded border bg-muted/20 p-2.5">
          <div className="flex items-center gap-2">
            <Input
              value={row.key}
              disabled={row.readOnly}
              onChange={(e) => setRows((p) => p.map((it, i) => i === idx ? { ...it, key: e.target.value } : it))}
              placeholder="Key"
              className="h-8 font-mono text-xs"
            />
            {row.binary && (
              <Badge variant="outline" className="shrink-0 gap-1 text-[10px] text-amber-600 dark:text-amber-400">
                <Lock className="h-3 w-3" />Binary
              </Badge>
            )}
            <Button type="button" variant="ghost" size="icon" className="h-8 w-8 shrink-0 text-destructive" aria-label={t('rbac.delete')} onClick={() => setRows((p) => p.filter((_, i) => i !== idx))}>
              <Trash2 className="h-3.5 w-3.5" />
            </Button>
          </div>
          <textarea
            value={row.value}
            readOnly={row.readOnly}
            disabled={row.readOnly}
            onChange={(e) => setRows((p) => p.map((it, i) => i === idx ? { ...it, value: e.target.value } : it))}
            rows={textareaRows}
            placeholder="Value"
            className="w-full resize-y rounded border bg-background p-2 font-mono text-xs disabled:cursor-not-allowed disabled:bg-muted/50 disabled:text-muted-foreground"
          />
          {row.binary && (
            <p className="text-[11px] text-muted-foreground">
              {t('k8sResources.detail.binaryReadOnlyHint', { defaultValue: 'Binary value is read-only to prevent overwriting with empty text; keep untouched to preserve or delete row to remove.' })}
            </p>
          )}
        </div>
      ))}
      <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
        <Button type="button" size="sm" variant="outline" onClick={() => setRows((p) => [...p, { key: '', value: '' }])}><Plus className="mr-1.5 h-3.5 w-3.5" />{t('k8sResources.detail.addEntry')}</Button>
        <div className="flex items-center gap-2">
          <Button type="button" size="sm" variant="outline" disabled={saving} onClick={onCancel}>{t('common.actions.cancel')}</Button>
          <Button type="button" size="sm" disabled={saving} onClick={() => void onSave()}><Save className="mr-1.5 h-3.5 w-3.5" />{t('common.actions.saveChanges')}</Button>
        </div>
      </div>
    </div>
  );
}

function ReverseReferencesSection({
  items, loading, error, clusterId,
}: {
  items: ResourceReferenceItem[];
  loading: boolean;
  error: string | null;
  clusterId: string;
}) {
  const { t } = useTranslation();

  const refJumpPath = (ref: ResourceReferenceItem) => {
    const kindLower = ref.kind.toLowerCase();
    const q = `cluster=${encodeURIComponent(clusterId)}&namespace=${encodeURIComponent(ref.namespace)}&search=${encodeURIComponent(ref.name)}`;
    if (kindLower === 'pod') return `${ROUTE_PATHS.PODS}?${q}`;
    if (kindLower === 'ingress') return `${ROUTE_PATHS.INGRESSES}?${q}`;
    if (kindLower === 'deployment') return `${ROUTE_PATHS.DEPLOYMENTS}?${q}`;
    if (kindLower === 'statefulset') return `${ROUTE_PATHS.STATEFULSETS}?${q}`;
    if (kindLower === 'daemonset') return `${ROUTE_PATHS.DAEMONSETS}?${q}`;
    if (kindLower === 'job') return `${ROUTE_PATHS.JOBS}?${q}`;
    if (kindLower === 'cronjob') return `${ROUTE_PATHS.CRONJOBS}?${q}`;
    return '';
  };

  if (loading) return <div className="py-10 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>;
  if (error) return <div className="rounded-lg border border-destructive/30 bg-destructive/5 px-4 py-3 text-xs text-destructive">{error}</div>;
  if (items.length === 0) {
    return (
      <div className="rounded-lg border py-10 text-center text-xs text-muted-foreground">
        {t('k8sResources.detail.noReferences', { defaultValue: 'No workloads, Pods, or Ingresses reference this resource.' })}
      </div>
    );
  }
  return (
    <div className="divide-y rounded-lg border text-xs">
      {items.map((ref, idx) => {
        const jumpTo = refJumpPath(ref);
        return (
          <div key={`${ref.kind}:${ref.namespace}:${ref.name}:${idx}`} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5">
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <Badge variant="outline" className="font-mono text-[10px]">{ref.kind}</Badge>
              {jumpTo ? (
                <SafeLinkButton to={jumpTo} className="font-mono font-medium text-primary hover:underline">
                  {ref.name}
                </SafeLinkButton>
              ) : (
                <span className="font-mono font-medium">{ref.name}</span>
              )}
              <Badge variant="secondary" className="font-mono text-[10px]">{ref.namespace}</Badge>
            </div>
            <div className="flex flex-wrap items-center gap-2 text-muted-foreground">
              <Badge variant="outline" className="text-[10px] font-normal">{ref.reference_type}</Badge>
              {ref.detail && <span className="font-mono text-[11px]">{ref.detail}</span>}
            </div>
          </div>
        );
      })}
    </div>
  );
}

export function ResourceDetailSheet({
  open, clusterId, target, canRevealSecret, onOpenChange, onUpdated,
}: {
  open: boolean; clusterId: string; target: InspectResourceTarget | null; canRevealSecret: boolean;
  onOpenChange: (open: boolean) => void; onUpdated?: () => void;
}) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-x-hidden overflow-y-auto sm:max-w-3xl">
        {open && clusterId && target && (
          <ResourceDetailBody clusterId={clusterId} namespace={target.namespace} target={target} canRevealSecret={canRevealSecret} onUpdated={onUpdated} />
        )}
      </SheetContent>
    </Sheet>
  );
}

function ResourceDetailBody({
  clusterId, namespace, target, canRevealSecret, onUpdated,
}: { clusterId: string; namespace: string; target: InspectResourceTarget; canRevealSecret: boolean; onUpdated?: () => void }) {
  const { t, i18n } = useTranslation();
  const identity = useStore((s) => s.identity);
  const launchAiPrompt = useStore((s) => s.launchAiPrompt);
  const canWrite = can(identity, target.kind === 'secret' ? 'resources.secrets.write' : 'resources.write');
  const canUseAI = can(identity, 'ai.use');
  const [service, setService] = useState<ServiceDetail | null>(null);
  const [configMap, setConfigMap] = useState<ConfigMapDetail | null>(null);
  const [secret, setSecret] = useState<SecretDetail | null>(null);
  const [revealedEntries, setRevealedEntries] = useState<Record<string, SecretRevealEntry>>({});
  const [revealedKeys, setRevealedKeys] = useState<Record<string, boolean>>({});
  const [base64ViewKeys, setBase64ViewKeys] = useState<Record<string, boolean>>({});
  const [revealing, setRevealing] = useState(false);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [editingKV, setEditingKV] = useState(false);
  const [kvRows, setKvRows] = useState<KvEditorRow[]>([]);
  const [savingKV, setSavingKV] = useState(false);
  const [savingBinary, setSavingBinary] = useState(false);
  const [newBinaryKey, setNewBinaryKey] = useState('');
  const [reloadTick, setReloadTick] = useState(0);

  // Events & Reverse References
  const [activeTab, setActiveTab] = useState('info');
  const [events, setEvents] = useState<K8sEventItem[]>([]);
  const [eventsLoading, setEventsLoading] = useState(false);
  const [eventsLoaded, setEventsLoaded] = useState(false);
  const [references, setReferences] = useState<ResourceReferenceItem[]>([]);
  const [refsLoading, setRefsLoading] = useState(false);
  const [refsError, setRefsError] = useState<string | null>(null);
  const [refsLoaded, setRefsLoaded] = useState(false);

  const eventInvolvedKind = target.kind === 'service' ? 'Service' : target.kind === 'configmap' ? 'ConfigMap' : 'Secret';

  useEffect(() => {
    let active = true;
    queueMicrotask(async () => {
      if (!active) return;
      setLoading(true);
      setLoadError(null);
      setRevealedEntries({});
      setRevealedKeys({});
      setBase64ViewKeys({});
      setService(null);
      setConfigMap(null);
      setSecret(null);
      setEditingKV(false);
      setActiveTab('info');
      setEvents([]);
      setEventsLoaded(false);
      setReferences([]);
      setRefsLoaded(false);
      setRefsError(null);
      try {
        if (target.kind === 'service') { const r = await k8sResourcesApi.getService(clusterId, namespace, target.name); if (active) setService(r); }
        else if (target.kind === 'configmap') { const r = await k8sResourcesApi.getConfigMap(clusterId, namespace, target.name); if (active) setConfigMap(r); }
        else { const r = await k8sResourcesApi.getSecretMasked(clusterId, namespace, target.name); if (active) setSecret(r); }
      } catch (err) {
        if (active) setLoadError(err instanceof Error ? err.message : t('common.error'));
      } finally { if (active) setLoading(false); }
    });
    return () => { active = false; };
  }, [clusterId, namespace, target, reloadTick, t]);

  const loadEvents = useCallback(async () => {
    setEventsLoading(true);
    try {
      const res = await k8sResourcesApi.listEvents(clusterId, namespace, {
        involved_kind: eventInvolvedKind,
        involved_name: target.name,
        page_size: 50,
      });
      setEvents(res.items ?? []);
      setEventsLoaded(true);
    } catch {
      setEvents([]);
      setEventsLoaded(true);
    } finally {
      setEventsLoading(false);
    }
  }, [clusterId, namespace, eventInvolvedKind, target.name]);

  const loadReferences = useCallback(async () => {
    if (target.kind === 'service') return;
    setRefsLoading(true);
    setRefsError(null);
    try {
      const res = target.kind === 'configmap'
        ? await k8sResourcesApi.getConfigMapReferences(clusterId, namespace, target.name)
        : await k8sResourcesApi.getSecretReferences(clusterId, namespace, target.name);
      setReferences(res.items ?? []);
      setRefsLoaded(true);
    } catch (err) {
      setRefsError(err instanceof Error ? err.message : t('common.error'));
      setRefsLoaded(true);
    } finally {
      setRefsLoading(false);
    }
  }, [clusterId, namespace, target.kind, target.name, t]);

  useEffect(() => {
    if (activeTab === 'events' && !eventsLoaded && !eventsLoading) {
      queueMicrotask(() => { void loadEvents(); });
    }
    if (activeTab === 'references' && !refsLoaded && !refsLoading) {
      queueMicrotask(() => { void loadReferences(); });
    }
  }, [activeTab, eventsLoaded, eventsLoading, loadEvents, refsLoaded, refsLoading, loadReferences]);

  const fetchRevealed = async (): Promise<Record<string, SecretRevealEntry> | null> => {
    if (!secret) return null;
    if (Object.keys(revealedEntries).length > 0) return revealedEntries;
    setRevealing(true);
    try {
      const res = await k8sResourcesApi.revealSecret(clusterId, namespace, secret.name);
      const map = Object.fromEntries(res.entries.map((e) => [e.key, e]));
      setRevealedEntries(map);
      return map;
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
      return null;
    } finally { setRevealing(false); }
  };

  const revealAll = async () => {
    const map = await fetchRevealed();
    if (!map || !secret) return;
    const next: Record<string, boolean> = {};
    secret.keys.forEach((k) => { next[k] = true; });
    setRevealedKeys(next);
  };

  const hideAll = () => {
    setRevealedKeys({});
    setRevealedEntries({});
  };

  const toggleSingleKey = async (key: string) => {
    if (revealedKeys[key]) {
      setRevealedKeys((prev) => ({ ...prev, [key]: false }));
      return;
    }
    const map = await fetchRevealed();
    if (!map) return;
    setRevealedKeys((prev) => ({ ...prev, [key]: true }));
  };

  const revealedCount = secret ? secret.keys.filter((k) => Boolean(revealedKeys[k] && revealedEntries[k])).length : 0;
  const revealedAll = Boolean(secret && secret.keys.length > 0 && revealedCount === secret.keys.length);

  const tlsCerts = useMemo(() => {
    if (!secret || secret.type !== 'kubernetes.io/tls') return [];
    const crtEntry = revealedEntries['tls.crt'];
    if (!revealedKeys['tls.crt'] || !crtEntry || crtEntry.binary) return [];
    return parsePemCertificates(crtEntry.value);
  }, [secret, revealedEntries, revealedKeys]);

  const dockerRegistries = useMemo(() => {
    if (!secret || secret.type !== 'kubernetes.io/dockerconfigjson') return null;
    const rawEntry = revealedEntries['.dockerconfigjson'];
    if (!revealedKeys['.dockerconfigjson'] || !rawEntry || rawEntry.binary) return null;
    return parseDockerConfigJson(rawEntry.value);
  }, [secret, revealedEntries, revealedKeys]);

  const saveKv = async () => {
    setSavingKV(true);
    try {
      const payload: Record<string, string> = {};
      kvRows.forEach((r) => { if (r.key.trim()) payload[r.key.trim()] = r.value; });
      if (target.kind === 'configmap' && configMap) {
        setConfigMap(await k8sResourcesApi.updateConfigMapData(clusterId, namespace, configMap.name, payload));
      } else if (target.kind === 'secret' && secret) {
        setSecret(await k8sResourcesApi.updateSecretData(clusterId, namespace, secret.name, payload));
        setRevealedKeys({});
        setRevealedEntries({});
      }
      setEditingKV(false);
      toast.success(t('k8sResources.detail.dataSaved'));
      onUpdated?.();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally { setSavingKV(false); }
  };

  const handleUploadBinaryFile = async (file: File) => {
    if (!configMap) return;
    const keyName = (newBinaryKey.trim() || file.name).trim();
    if (!keyName) return;
    setSavingBinary(true);
    try {
      const b64 = await fileToBase64(file);
      const nextBinary = { ...(configMap.binary_data ?? {}), [keyName]: b64 };
      const updated = await k8sResourcesApi.updateConfigMapData(clusterId, namespace, configMap.name, configMap.data ?? {}, nextBinary);
      setConfigMap(updated);
      setNewBinaryKey('');
      toast.success(t('k8sResources.detail.dataSaved'));
      onUpdated?.();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setSavingBinary(false);
    }
  };

  const handleDeleteBinaryKey = async (key: string) => {
    if (!configMap) return;
    setSavingBinary(true);
    try {
      const nextBinary = { ...(configMap.binary_data ?? {}) };
      delete nextBinary[key];
      const updated = await k8sResourcesApi.updateConfigMapData(clusterId, namespace, configMap.name, configMap.data ?? {}, nextBinary);
      setConfigMap(updated);
      toast.success(t('k8sResources.detail.dataSaved'));
      onUpdated?.();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setSavingBinary(false);
    }
  };

  const copyValue = async (v: string) => { await navigator.clipboard.writeText(v); toast.success(t('k8sResources.detail.copied')); };
  const title = t(TITLE_KEYS[target.kind], { name: target.name });
  const yamlContent = target.kind === 'service' ? service?.yaml : target.kind === 'configmap' ? configMap?.yaml : secret?.yaml;

  return (
    <>
      <SheetHeader className="pr-8">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <SheetTitle className="flex flex-wrap items-center gap-2 font-mono">
            <span>{title}</span>
            {target.kind === 'configmap' && configMap?.immutable && (
              <Badge variant="secondary" className="gap-1 font-sans text-xs">
                <Lock className="size-3" />{t('k8sResources.detail.immutable', { defaultValue: 'Immutable' })}
              </Badge>
            )}
            {target.kind === 'secret' && (
              <>
                <Badge variant={revealedCount > 0 ? 'secondary' : 'outline'} className="gap-1 font-sans text-xs">
                  <LockKeyhole className="size-3" />
                  {revealedCount > 0 && !revealedAll
                    ? `${revealedCount}/${secret?.keys.length ?? 0} ${t('k8sResources.detail.revealedBadge')}`
                    : t(revealedAll ? 'k8sResources.detail.revealedBadge' : 'k8sResources.detail.maskedBadge')}
                </Badge>
                {secret?.immutable && (
                  <Badge variant="secondary" className="gap-1 font-sans text-xs">
                    <Lock className="size-3" />{t('k8sResources.detail.immutable', { defaultValue: 'Immutable' })}
                  </Badge>
                )}
              </>
            )}
          </SheetTitle>
          <Button type="button" size="sm" variant="outline" className="h-7 px-2.5 text-xs" disabled={loading} onClick={() => setReloadTick((v) => v + 1)}>
            <RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
            {t('common.refresh')}
          </Button>
        </div>
        {canUseAI && clusterId && (
          <div className="flex flex-wrap items-center gap-1.5 pt-1">
            <QuickActionButton
              tone="indigo"
              onClick={() => launchAiPrompt(buildResourceDiagnoseLaunch({
                clusterId,
                namespace,
                kind: target.kind === 'service' ? 'services' : target.kind === 'configmap' ? 'configmaps' : 'secrets',
                kindLabel: target.kind === 'service' ? 'Service' : target.kind === 'configmap' ? 'ConfigMap' : 'Secret',
                name: target.name,
                lang: i18n.language,
              }))}
            >
              <Sparkles className="mr-1.5 h-3.5 w-3.5" />
              {t('ai.aiDiagnose')}
            </QuickActionButton>
          </div>
        )}
        <SheetDescription className="sr-only">{title}</SheetDescription>
      </SheetHeader>

      {loading ? (
        <div className="py-16 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>
      ) : loadError ? (
        <div className="mt-4 rounded-lg border border-destructive/30 bg-destructive/5 px-4 py-3 text-sm text-destructive">{loadError}</div>
      ) : (
        <Tabs value={activeTab} onValueChange={setActiveTab} className="space-y-4">
          <TabsList>
            <TabsTrigger value="info">{t('k8sResources.detail.tabInfo')}</TabsTrigger>
            {(target.kind === 'configmap' || target.kind === 'secret') && (
              <TabsTrigger value="references">{t('k8sResources.detail.tabReferences', { defaultValue: 'References' })}</TabsTrigger>
            )}
            <TabsTrigger value="events">{t('workloads.detail.tabEvents', { defaultValue: 'Events' })}</TabsTrigger>
            <TabsTrigger value="yaml">{t('k8sResources.detail.tabYaml')}</TabsTrigger>
          </TabsList>

          <TabsContent value="info" className="space-y-5">
            {target.kind === 'service' && service && (
              <>
                <dl className="grid gap-3 rounded-lg border p-4 text-sm sm:grid-cols-2">
                  {[
                    [t('k8sResources.serviceColumns.type'), service.type || 'ClusterIP', 'font-medium'],
                    [t('k8sResources.serviceColumns.clusterIP'), service.cluster_ip || 'None', 'font-medium'],
                    [t('k8sResources.detail.externalIps', { defaultValue: 'External IPs' }), service.external_ips?.length ? service.external_ips.join(', ') : '—', 'text-xs'],
                    [t('k8sResources.detail.sessionAffinity'), service.session_affinity || 'None', 'text-xs'],
                    [t('k8sResources.detail.externalTrafficPolicy', { defaultValue: 'External Traffic Policy' }), service.external_traffic_policy || '—', 'text-xs'],
                    [t('k8sResources.detail.internalTrafficPolicy', { defaultValue: 'Internal Traffic Policy' }), service.internal_traffic_policy || '—', 'text-xs'],
                    [t('k8sResources.detail.ipFamilies', { defaultValue: 'IP Families' }), service.ip_families?.length ? service.ip_families.join(', ') : '—', 'text-xs'],
                    [t('k8sResources.serviceColumns.createdAt'), formatDateTime(service.created_at), 'text-xs'],
                  ].map(([k, v, cls]) => (
                    <div key={k}><dt className="text-xs text-muted-foreground">{k}</dt><dd className={`mt-1 font-mono ${cls}`}>{v}</dd></div>
                  ))}
                </dl>

                <div className="space-y-2.5">
                  <h3 className="text-sm font-semibold">{t('k8sResources.serviceColumns.ports')} ({service.ports?.length ?? 0})</h3>
                  {!service.ports?.length ? (
                    <p className="rounded-lg border py-4 text-center text-xs text-muted-foreground">—</p>
                  ) : (
                    <div className="flex flex-wrap gap-2">
                      {service.ports.map((p, idx) => (
                        <Badge key={`${p.name ?? ''}-${p.port}-${idx}`} variant="outline" className="font-mono text-xs">
                          {p.name ? `${p.name}: ` : ''}{p.port} → {p.target_port}/{p.protocol}
                          {p.node_port ? ` (NodePort ${p.node_port})` : ''}
                        </Badge>
                      ))}
                    </div>
                  )}
                </div>

                <KVBadgeSection title={t('k8sResources.serviceColumns.selector')} map={service.selector ?? {}} variant="secondary" />

                <div className="space-y-2.5">
                  <h3 className="text-sm font-semibold">{t('k8sResources.detail.endpoints', { count: service.endpoints.length })}</h3>
                  {service.endpoints.length === 0 ? (
                    <p className="rounded-lg border py-6 text-center text-xs text-muted-foreground">{t('k8sResources.detail.noEndpoints')}</p>
                  ) : (
                    <div className="divide-y rounded-lg border text-xs">
                      {service.endpoints.map((ep, idx) => (
                        <div key={`${ep.ip}-${idx}`} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                          <div className="flex flex-wrap items-center gap-2 font-mono">
                            <span className="font-semibold">{ep.ip}</span>
                            {ep.pod_name && (
                              <SafeLinkButton
                                to={`${ROUTE_PATHS.PODS}?cluster=${encodeURIComponent(clusterId)}&namespace=${encodeURIComponent(service.namespace)}&search=${encodeURIComponent(ep.pod_name)}`}
                                className="text-primary hover:underline"
                              >
                                ({ep.pod_name})
                              </SafeLinkButton>
                            )}
                          </div>
                          <div className="flex items-center gap-2">
                            {ep.node_name && (
                              <SafeLinkButton
                                to={`${ROUTE_PATHS.NODES}?cluster=${encodeURIComponent(clusterId)}&search=${encodeURIComponent(ep.node_name)}`}
                                className="font-mono text-primary hover:underline"
                              >
                                {ep.node_name}
                              </SafeLinkButton>
                            )}
                            <StatusBadge status={ep.ready ? 'ready' : 'notready'} dot label={t(ep.ready ? 'k8sResources.detail.endpointReady' : 'k8sResources.detail.endpointNotReady')} />
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>

                <div className="space-y-2.5">
                  <h3 className="text-sm font-semibold">
                    {t('k8sResources.detail.matchingPods', { defaultValue: 'Matching Pods ({{count}})', count: service.matching_pods?.length ?? 0 })}
                  </h3>
                  {!service.matching_pods?.length ? (
                    <p className="rounded-lg border py-4 text-center text-xs text-muted-foreground">
                      {t('k8sResources.detail.noMatchingPods', { defaultValue: 'No Pods match the Service selector' })}
                    </p>
                  ) : (
                    <div className="divide-y rounded-lg border text-xs">
                      {service.matching_pods.map((pod) => (
                        <div key={pod.name} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                          <div className="flex flex-wrap items-center gap-2 font-mono">
                            <SafeLinkButton
                              to={`${ROUTE_PATHS.PODS}?cluster=${encodeURIComponent(clusterId)}&namespace=${encodeURIComponent(service.namespace)}&search=${encodeURIComponent(pod.name)}`}
                              className="font-semibold text-primary hover:underline"
                            >
                              {pod.name}
                            </SafeLinkButton>
                            {pod.pod_ip && <span className="text-muted-foreground">{pod.pod_ip}</span>}
                          </div>
                          <div className="flex items-center gap-2">
                            {pod.node_name && (
                              <SafeLinkButton
                                to={`${ROUTE_PATHS.NODES}?cluster=${encodeURIComponent(clusterId)}&search=${encodeURIComponent(pod.node_name)}`}
                                className="font-mono text-muted-foreground hover:text-primary hover:underline"
                              >
                                {pod.node_name}
                              </SafeLinkButton>
                            )}
                            <StatusBadge status={pod.ready ? 'ready' : 'pending'} dot label={pod.status} />
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>

                <KVBadgeSection title={t('namespaces.columns.labels')} map={service.labels ?? {}} variant="secondary" />
                <KVBadgeSection title={t('namespaces.detail.annotations')} map={service.annotations ?? {}} variant="outline" />
              </>
            )}

            {target.kind === 'configmap' && configMap && (
              <div className="space-y-5">
                <dl className="grid gap-3 rounded-lg border p-4 text-sm sm:grid-cols-3">
                  <div><dt className="text-xs text-muted-foreground">{t('k8sResources.detail.immutable', { defaultValue: 'Immutable' })}</dt><dd className="mt-1 font-mono text-xs">{configMap.immutable ? t('rbac.audit.yes') : t('rbac.audit.no')}</dd></div>
                  <div><dt className="text-xs text-muted-foreground">{t('k8sResources.detail.binaryKeys', { count: configMap.binary_keys?.length ?? 0, defaultValue: 'Binary Keys ({{count}})' })}</dt><dd className="mt-1 font-mono text-xs">{configMap.binary_keys?.length ? configMap.binary_keys.join(', ') : '—'}</dd></div>
                  <div><dt className="text-xs text-muted-foreground">{t('k8sResources.serviceColumns.createdAt')}</dt><dd className="mt-1 font-mono text-xs">{formatDateTime(configMap.created_at)}</dd></div>
                </dl>

                <div className="space-y-3">
                  <div className="flex items-center justify-between gap-2">
                    <h3 className="text-sm font-semibold">{t('k8sResources.detail.kvTitle', { count: configMap.data_count })}</h3>
                    {canWrite && !editingKV && (
                      <Button size="sm" variant="outline" onClick={() => { setKvRows(Object.entries(configMap.data).map(([key, value]) => ({ key, value }))); setEditingKV(true); }}>
                        <Pencil className="mr-1.5 h-3.5 w-3.5" />{t('k8sResources.detail.editData')}
                      </Button>
                    )}
                  </div>
                  {editingKV ? (
                    <KvEditor rows={kvRows} setRows={setKvRows} saving={savingKV} onCancel={() => setEditingKV(false)} onSave={saveKv} />
                  ) : Object.keys(configMap.data).length === 0 ? (
                    <p className="rounded-lg border py-6 text-center text-xs text-muted-foreground">{t('k8sResources.detail.noData')}</p>
                  ) : (
                    <div className="space-y-2.5">
                      {Object.entries(configMap.data).map(([k, v]) => (
                        <div key={k} className="rounded-lg border p-3 text-xs">
                          <div className="mb-1.5 flex items-center justify-between gap-2">
                            <span className="font-mono font-semibold text-foreground">{k}</span>
                            <Button size="sm" variant="ghost" className="h-6 px-2 text-[11px]" onClick={() => void copyValue(v)}><Copy className="mr-1 h-3 w-3" />{t('k8sResources.detail.copyValue')}</Button>
                          </div>
                          <pre className="max-h-48 overflow-auto overscroll-contain rounded bg-muted/40 p-2 font-mono text-[11px] whitespace-pre-wrap break-all">{v}</pre>
                        </div>
                      ))}
                    </div>
                  )}
                </div>

                {/* ConfigMap BinaryData Management */}
                <div className="space-y-3 rounded-lg border p-3.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <h3 className="text-sm font-semibold">
                      {t('k8sResources.detail.binaryDataTitle', { defaultValue: 'Binary Data ({{count}})', count: Object.keys(configMap.binary_data ?? {}).length })}
                    </h3>
                    {canWrite && (
                      <div className="flex flex-wrap items-center gap-2">
                        <Input
                          value={newBinaryKey}
                          onChange={(e) => setNewBinaryKey(e.target.value)}
                          placeholder={t('k8sResources.detail.binaryKeyPlaceholder', { defaultValue: 'Key (defaults to filename)' })}
                          className="h-8 w-44 font-mono text-xs"
                        />
                        <label className="inline-flex cursor-pointer items-center gap-1.5 rounded-md border bg-background px-2.5 py-1.5 text-xs font-medium hover:bg-muted/50">
                          <FileUp className="h-3.5 w-3.5" />
                          <span>{savingBinary ? t('rbac.loading') : t('k8sResources.detail.uploadBinary', { defaultValue: 'Upload Binary' })}</span>
                          <input
                            type="file"
                            className="sr-only"
                            disabled={savingBinary}
                            onChange={(e) => {
                              const file = e.target.files?.[0];
                              e.currentTarget.value = '';
                              if (file) void handleUploadBinaryFile(file);
                            }}
                          />
                        </label>
                      </div>
                    )}
                  </div>
                  {!configMap.binary_data || Object.keys(configMap.binary_data).length === 0 ? (
                    <p className="py-2 text-xs text-muted-foreground">
                      {t('k8sResources.detail.noBinaryData', { defaultValue: 'No binaryData entries stored.' })}
                    </p>
                  ) : (
                    <div className="divide-y rounded-md border text-xs">
                      {Object.entries(configMap.binary_data).map(([k, b64]) => (
                        <div key={k} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                          <div className="flex items-center gap-2 font-mono">
                            <span className="font-semibold">{k}</span>
                            <Badge variant="secondary" className="text-[10px] font-normal">{formatBytes(byteLengthFromBase64(b64))}</Badge>
                          </div>
                          <div className="flex items-center gap-1.5">
                            <Button type="button" size="sm" variant="ghost" className="h-7 px-2 text-[11px]" onClick={() => downloadBase64File(k, b64)}>
                              <Download className="mr-1 h-3 w-3" />{t('fileTransfer.download')}
                            </Button>
                            <Button type="button" size="sm" variant="ghost" className="h-7 px-2 text-[11px]" onClick={() => void copyValue(b64)}>
                              <Copy className="mr-1 h-3 w-3" />Base64
                            </Button>
                            {canWrite && (
                              <Button
                                type="button" size="sm" variant="ghost" className="h-7 px-2 text-[11px] text-destructive hover:text-destructive"
                                disabled={savingBinary}
                                aria-label={t('k8sResources.actions.delete', { name: k })}
                                onClick={() => void handleDeleteBinaryKey(k)}
                              >
                                <Trash2 className="h-3.5 w-3.5" />
                              </Button>
                            )}
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>

                <KVBadgeSection title={t('namespaces.columns.labels')} map={configMap.labels ?? {}} variant="secondary" />
                <KVBadgeSection title={t('namespaces.detail.annotations')} map={configMap.annotations ?? {}} variant="outline" />
              </div>
            )}

            {target.kind === 'secret' && secret && (
              <div className="space-y-4">
                <dl className="grid gap-3 rounded-lg border p-4 text-sm sm:grid-cols-3">
                  <div><dt className="text-xs text-muted-foreground">{t('k8sResources.secretColumns.type')}</dt><dd className="mt-1 font-mono text-xs font-medium">{secret.type || 'Opaque'}</dd></div>
                  <div><dt className="text-xs text-muted-foreground">{t('k8sResources.detail.immutable', { defaultValue: 'Immutable' })}</dt><dd className="mt-1 font-mono text-xs">{secret.immutable ? t('rbac.audit.yes') : t('rbac.audit.no')}</dd></div>
                  <div><dt className="text-xs text-muted-foreground">{t('k8sResources.serviceColumns.createdAt')}</dt><dd className="mt-1 font-mono text-xs">{formatDateTime(secret.created_at)}</dd></div>
                </dl>

                <div className="flex flex-col gap-3 rounded-lg border border-amber-500/35 bg-amber-500/5 p-3.5 text-xs sm:flex-row sm:items-center sm:justify-between">
                  <p className="leading-relaxed text-foreground/85">{t(canRevealSecret ? 'k8sResources.detail.secretMaskedBanner' : 'k8sResources.detail.secretNoRevealPerm')}</p>
                  <div className="flex shrink-0 items-center gap-2">
                    {canRevealSecret && secret.keys.length > 0 && !editingKV && (
                      <Button size="sm" variant={revealedAll ? 'outline' : 'default'} disabled={revealing} onClick={() => { if (revealedAll) hideAll(); else void revealAll(); }}>
                        {revealedAll ? <><EyeOff className="mr-1.5 h-3.5 w-3.5" />{t('k8sResources.detail.hideBtn')}</> : <><Eye className="mr-1.5 h-3.5 w-3.5" />{t('k8sResources.detail.revealBtn')}</>}
                      </Button>
                    )}
                    {canWrite && canRevealSecret && !editingKV && (
                      <Button
                        size="sm" variant="outline" disabled={revealing}
                        onClick={async () => {
                          const entries = await fetchRevealed();
                          if (!entries) return;
                          setKvRows(secret.keys.map((k) => {
                            const entry = entries[k];
                            const isBinary = Boolean(entry?.binary);
                            return {
                              key: k,
                              value: entry?.value ?? '',
                              readOnly: isBinary,
                              binary: isBinary,
                            };
                          }));
                          setEditingKV(true);
                        }}
                      >
                        <Pencil className="mr-1.5 h-3.5 w-3.5" />{t('k8sResources.detail.editData')}
                      </Button>
                    )}
                  </div>
                </div>

                {/* TLS Certificate X.509 Inspector */}
                {tlsCerts.length > 0 && !editingKV && (
                  <div className="space-y-2.5 rounded-lg border border-sky-500/30 bg-sky-500/5 p-3.5 text-xs">
                    <div className="flex items-center gap-2 font-semibold text-foreground">
                      <ShieldCheck className="h-4 w-4 text-sky-600 dark:text-sky-400" />
                      <span>{t('k8sResources.detail.tlsCertificateTitle', { defaultValue: 'TLS Certificate (X.509)' })}</span>
                    </div>
                    {tlsCerts.map((cert, idx) => (
                      <div key={idx} className="space-y-2 rounded-md border bg-background/80 p-3">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <span className="font-mono font-semibold">{cert.commonName}</span>
                          {cert.expired ? (
                            <Badge variant="destructive" className="gap-1 text-[10px]">
                              <AlertTriangle className="h-3 w-3" />
                              {t('k8sResources.detail.certExpired', { defaultValue: 'Expired' })}
                            </Badge>
                          ) : cert.expiringSoon ? (
                            <Badge variant="outline" className="gap-1 border-amber-500/50 text-[10px] text-amber-600 dark:text-amber-400">
                              <AlertTriangle className="h-3 w-3" />
                              {t('k8sResources.detail.certExpiringSoon', { defaultValue: 'Expires in {{days}}d', days: cert.daysRemaining ?? 0 })}
                            </Badge>
                          ) : cert.daysRemaining !== null ? (
                            <Badge variant="secondary" className="text-[10px]">
                              {t('k8sResources.detail.certValidDays', { defaultValue: 'Valid ({{days}}d left)', days: cert.daysRemaining })}
                            </Badge>
                          ) : null}
                        </div>
                        <dl className="grid gap-2 sm:grid-cols-2">
                          <div><dt className="text-muted-foreground">{t('k8sResources.detail.certSubject', { defaultValue: 'Subject' })}</dt><dd className="font-mono break-all">{cert.subject}</dd></div>
                          <div><dt className="text-muted-foreground">{t('k8sResources.detail.certIssuer', { defaultValue: 'Issuer' })}</dt><dd className="font-mono break-all">{cert.issuer}</dd></div>
                          <div><dt className="text-muted-foreground">{t('k8sResources.detail.certNotBefore', { defaultValue: 'Not Before' })}</dt><dd className="font-mono">{formatDateTime(cert.notBefore)}</dd></div>
                          <div><dt className="text-muted-foreground">{t('k8sResources.detail.certNotAfter', { defaultValue: 'Not After' })}</dt><dd className="font-mono">{formatDateTime(cert.notAfter)}</dd></div>
                        </dl>
                        {cert.sans.length > 0 && (
                          <div>
                            <div className="mb-1 text-muted-foreground">SANs</div>
                            <div className="flex flex-wrap gap-1">
                              {cert.sans.map((san) => <Badge key={san} variant="outline" className="font-mono text-[10px]">{san}</Badge>)}
                            </div>
                          </div>
                        )}
                      </div>
                    ))}
                  </div>
                )}

                {/* Docker Registry Auth Viewer */}
                {dockerRegistries && dockerRegistries.length > 0 && !editingKV && (
                  <div className="space-y-2 rounded-lg border p-3.5 text-xs">
                    <h3 className="font-semibold">{t('k8sResources.detail.dockerRegistriesTitle', { defaultValue: 'Docker Registry Credentials' })}</h3>
                    <div className="divide-y rounded-md border">
                      {dockerRegistries.map((reg) => (
                        <div key={reg.registry} className="grid gap-2 px-3 py-2 sm:grid-cols-4">
                          <div className="font-mono font-semibold break-all">{reg.registry}</div>
                          <div className="font-mono text-muted-foreground">{reg.username}</div>
                          <div className="font-mono text-muted-foreground">{reg.email}</div>
                          <div className="text-right">
                            <Badge variant={reg.hasAuth ? 'secondary' : 'outline'} className="text-[10px]">
                              {reg.hasAuth ? t('k8sResources.detail.authConfigured', { defaultValue: 'Auth Token Present' }) : '—'}
                            </Badge>
                          </div>
                        </div>
                      ))}
                    </div>
                  </div>
                )}

                {editingKV ? (
                  <KvEditor rows={kvRows} setRows={setKvRows} saving={savingKV} textareaRows={2} onCancel={() => setEditingKV(false)} onSave={saveKv} />
                ) : secret.keys.length === 0 ? (
                  <p className="rounded-lg border py-6 text-center text-xs text-muted-foreground">{t('k8sResources.detail.noData')}</p>
                ) : (
                  <div className="space-y-2.5">
                    {secret.keys.map((key) => {
                      const entry = revealedEntries[key];
                      const isRev = Boolean(revealedKeys[key] && entry);
                      const showBase64 = Boolean(base64ViewKeys[key]);
                      const displayVal = !isRev
                        ? '••••••••••••••••••••••••'
                        : entry.binary
                          ? `${t('k8sResources.detail.binaryValue')} · ${entry.value}`
                          : showBase64
                            ? encodeBase64Utf8(entry.value)
                            : entry.value;
                      return (
                        <div key={key} className="rounded-lg border p-3 text-xs">
                          <div className="mb-1.5 flex flex-wrap items-center justify-between gap-2">
                            <span className="font-mono font-semibold">{key}</span>
                            <div className="flex flex-wrap items-center gap-1">
                              {canRevealSecret && (
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  className="h-6 px-2 text-[11px]"
                                  disabled={revealing}
                                  aria-label={isRev ? `${t('k8sResources.detail.hideKey', { defaultValue: 'Hide' })} ${key}` : `${t('k8sResources.detail.revealKey', { defaultValue: 'Reveal' })} ${key}`}
                                  onClick={() => void toggleSingleKey(key)}
                                >
                                  {isRev ? <EyeOff className="mr-1 h-3 w-3" /> : <Eye className="mr-1 h-3 w-3" />}
                                  {isRev ? t('k8sResources.detail.hideKey', { defaultValue: 'Hide' }) : t('k8sResources.detail.revealKey', { defaultValue: 'Reveal' })}
                                </Button>
                              )}
                              {isRev && !entry.binary && (
                                <>
                                  <Button
                                    size="sm"
                                    variant={showBase64 ? 'secondary' : 'ghost'}
                                    className="h-6 px-2 font-mono text-[11px]"
                                    onClick={() => setBase64ViewKeys((prev) => ({ ...prev, [key]: !prev[key] }))}
                                  >
                                    {showBase64 ? t('k8sResources.detail.rawView', { defaultValue: 'Raw' }) : 'Base64'}
                                  </Button>
                                  <Button size="sm" variant="ghost" className="h-6 px-2 text-[11px]" onClick={() => void copyValue(showBase64 ? encodeBase64Utf8(entry.value) : entry.value)}>
                                    <Copy className="mr-1 h-3 w-3" />{t('k8sResources.detail.copyValue')}
                                  </Button>
                                </>
                              )}
                            </div>
                          </div>
                          <pre className="max-h-40 overflow-auto overscroll-contain rounded bg-muted/40 p-2 font-mono text-[11px] whitespace-pre-wrap break-all">
                            {displayVal}
                          </pre>
                        </div>
                      );
                    })}
                  </div>
                )}

                <KVBadgeSection title={t('namespaces.columns.labels')} map={secret.labels ?? {}} variant="secondary" />
                <KVBadgeSection title={t('namespaces.detail.annotations')} map={secret.annotations ?? {}} variant="outline" />
              </div>
            )}
          </TabsContent>

          {(target.kind === 'configmap' || target.kind === 'secret') && (
            <TabsContent value="references" className="space-y-3">
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                  <Link2 className="h-3.5 w-3.5" />
                  <span>{t('k8sResources.detail.referencesHint', { defaultValue: 'Workloads, Pods, and Ingresses referencing this resource' })}</span>
                </div>
                <Button type="button" size="sm" variant="outline" onClick={() => void loadReferences()} disabled={refsLoading}>
                  {t('rbac.refresh')}
                </Button>
              </div>
              <ReverseReferencesSection items={references} loading={refsLoading} error={refsError} clusterId={clusterId} />
            </TabsContent>
          )}

          <TabsContent value="events" className="space-y-3">
            <EventsListPanel events={events} loading={eventsLoading} showInvolvedFilter={false} />
          </TabsContent>

          <TabsContent value="yaml" className="space-y-3">
            <YamlEditorWithDiff
              key={`${target.kind}:${namespace}:${target.name}:${(yamlContent || '').length}`}
              yaml={yamlContent || ''}
              canEdit={canWrite}
              resourceLabel={`${target.kind}/${target.name}`}
              onDryRun={canWrite ? async (nextYaml) => {
                if (target.kind === 'service') await k8sResourcesApi.applyServiceYAML(clusterId, namespace, target.name, nextYaml, true);
                else if (target.kind === 'configmap') await k8sResourcesApi.applyConfigMapYAML(clusterId, namespace, target.name, nextYaml, true);
                else await k8sResourcesApi.applySecretYAML(clusterId, namespace, target.name, nextYaml, true);
                return t('yamlEditor.dryRunSuccess', { defaultValue: 'Dry-run validation passed without errors.' });
              } : undefined}
              onSave={async (nextYaml) => {
                try {
                  if (target.kind === 'service') setService(await k8sResourcesApi.applyServiceYAML(clusterId, namespace, target.name, nextYaml));
                  else if (target.kind === 'configmap') setConfigMap(await k8sResourcesApi.applyConfigMapYAML(clusterId, namespace, target.name, nextYaml));
                  else { setSecret(await k8sResourcesApi.applySecretYAML(clusterId, namespace, target.name, nextYaml)); setRevealedKeys({}); setRevealedEntries({}); }
                  toast.success(t('workloads.detail.yamlApplied', { name: target.name }));
                  onUpdated?.();
                } catch (err) { toast.error(err instanceof Error ? err.message : t('common.error')); throw err; }
              }}
            />
          </TabsContent>
        </Tabs>
      )}
    </>
  );
}
