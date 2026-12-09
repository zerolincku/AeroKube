import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Box, FileText, Globe, HardDrive, KeyRound, Layers, Network, Puzzle, RefreshCw, Server, ZoomIn, ZoomOut } from 'lucide-react';
import { k8sResourcesApi, type TopologyNode, type WorkloadKind, type WorkloadTopology } from '@/api/modules/k8sResources';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { TopologyNodeInspectorSheet } from './TopologyNodeInspectorSheet';

interface WorkloadTopologyGraphProps {
  clusterId: string; namespace: string; kind?: WorkloadKind; workloadName?: string; podName?: string;
  customObject?: { crdName: string; version?: string; objectName: string };
  onInspectPod?: (podName: string, namespace: string) => void;
}

const NODE_W = 184, NODE_H = 66, COL_GAP = 64, ROW_GAP = 18, PAD_X = 20, PAD_Y = 36;
const STATUS_DOT: Record<string, string> = { healthy: 'bg-emerald-500', warning: 'bg-amber-500', error: 'bg-rose-500' };
const LAYER_KEYS = ['ingress', 'service', 'workload', 'controller', 'pod'] as const;

function kindIcon(kind: string) {
  switch (kind) {
    case 'Ingress': return <Globe className="h-3.5 w-3.5 text-sky-500" />;
    case 'Service': return <Network className="h-3.5 w-3.5 text-indigo-500" />;
    case 'Deployment': case 'StatefulSet': case 'DaemonSet': case 'Job': case 'CronJob': case 'ReplicaSet':
      return <Layers className="h-3.5 w-3.5 text-primary" />;
    case 'Pod': return <Box className="h-3.5 w-3.5 text-emerald-500" />;
    case 'ConfigMap': return <FileText className="h-3.5 w-3.5 text-amber-500" />;
    case 'Secret': return <KeyRound className="h-3.5 w-3.5 text-rose-500" />;
    case 'PVC': return <HardDrive className="h-3.5 w-3.5 text-violet-500" />;
    case 'Node': return <Server className="h-3.5 w-3.5 text-slate-500" />;
    default: return <Puzzle className="h-3.5 w-3.5 text-primary" />;
  }
}

export function WorkloadTopologyGraph({ clusterId, namespace, kind, workloadName, podName, customObject, onInspectPod }: WorkloadTopologyGraphProps) {
  const { t } = useTranslation();
  const [topology, setTopology] = useState<WorkloadTopology | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [zoom, setZoom] = useState(1);
  const [hoveredId, setHoveredId] = useState<string | null>(null);
  const [inspectedNode, setInspectedNode] = useState<TopologyNode | null>(null);
  const [reloadSeq, setReloadSeq] = useState(0);

  const crdName = customObject?.crdName ?? '', crdVersion = customObject?.version ?? '', crdObjectName = customObject?.objectName ?? '';

  useEffect(() => {
    if (!clusterId || (crdName ? !crdObjectName : podName ? !namespace : !namespace || !kind || !workloadName)) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setLoading(true); setError('');
      const req = crdName
        ? k8sResourcesApi.getCustomObjectTopology(clusterId, crdName, crdObjectName, { namespace: namespace || undefined, version: crdVersion || undefined })
        : podName ? k8sResourcesApi.getPodTopology(clusterId, namespace, podName)
        : k8sResourcesApi.getWorkloadTopology(clusterId, namespace, kind!, workloadName!);
      req.then((res) => { if (active) setTopology(res); })
        .catch((err) => { if (active) setError(err instanceof Error ? err.message : t('common.error')); })
        .finally(() => { if (active) setLoading(false); });
    });
    return () => { active = false; };
  }, [clusterId, namespace, kind, workloadName, podName, crdName, crdVersion, crdObjectName, reloadSeq, t]);

  const layout = useMemo(() => {
    const positions = new Map<string, { x: number; y: number; node: TopologyNode }>();
    const layers: { layer: number; x: number; count: number }[] = [];
    if (!topology?.nodes.length) return { positions, layers, width: 640, height: 240 };

    const byLayer = new Map<number, TopologyNode[]>();
    topology.nodes.forEach((n) => { const list = byLayer.get(n.layer) ?? []; list.push(n); byLayer.set(n.layer, list); });
    const sorted = Array.from(byLayer.keys()).sort((a, b) => a - b);
    const maxCount = Math.max(...sorted.map((l) => (byLayer.get(l) ?? []).length), 1);
    const contentH = maxCount * NODE_H + Math.max(0, maxCount - 1) * ROW_GAP;
    const height = Math.max(240, contentH + PAD_Y * 2 + 12);
    const width = Math.max(640, sorted.length * NODE_W + Math.max(0, sorted.length - 1) * COL_GAP + PAD_X * 2);

    sorted.forEach((layer, colIdx) => {
      const nodes = byLayer.get(layer) ?? [];
      const x = PAD_X + colIdx * (NODE_W + COL_GAP);
      const startY = PAD_Y + (contentH - (nodes.length * NODE_H + Math.max(0, nodes.length - 1) * ROW_GAP)) / 2;
      layers.push({ layer, x, count: nodes.length });
      nodes.forEach((node, rowIdx) => positions.set(node.id, { x, y: startY + rowIdx * (NODE_H + ROW_GAP), node }));
    });
    return { positions, layers, width, height };
  }, [topology]);

  const highlightedNodes = useMemo(() => {
    if (!hoveredId || !topology) return null;
    const set = new Set<string>([hoveredId]);
    topology.edges.forEach((e) => { if (e.source === hoveredId) set.add(e.target); if (e.target === hoveredId) set.add(e.source); });
    return set;
  }, [hoveredId, topology]);

  const layerLabel = (layer: number) =>
    t(`workloads.topology.layers.${layer < 0 ? 'owner' : LAYER_KEYS[layer] ?? 'dependency'}`);

  if (loading && !topology) return <div className="rounded-lg border py-12 text-center text-sm text-muted-foreground">{t('rbac.loading')}</div>;
  if (error) return <div className="rounded-lg border border-destructive/30 bg-destructive/10 p-4 text-xs text-destructive">{error}</div>;
  if (!topology?.nodes.length) return <div className="rounded-lg border border-dashed py-10 text-center text-sm text-muted-foreground">{t('workloads.topology.empty')}</div>;

  return (
    <div className="w-full min-w-0 space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant="secondary" className="font-mono text-[11px]">{t('workloads.topology.summary', { nodes: topology.nodes.length, edges: topology.edges.length })}</Badge>
          <span>{t('workloads.topology.hint')}</span>
        </div>
        <div className="flex items-center gap-1">
          <Button type="button" variant="outline" size="sm" className="h-7 px-2" onClick={() => setZoom((z) => Math.max(0.6, Number((z - 0.1).toFixed(2))))} aria-label="Zoom out"><ZoomOut className="h-3.5 w-3.5" /></Button>
          <Button type="button" variant="outline" size="sm" className="h-7 px-2 font-mono text-[11px]" onClick={() => setZoom(1)}>{Math.round(zoom * 100)}%</Button>
          <Button type="button" variant="outline" size="sm" className="h-7 px-2" onClick={() => setZoom((z) => Math.min(1.4, Number((z + 0.1).toFixed(2))))} aria-label="Zoom in"><ZoomIn className="h-3.5 w-3.5" /></Button>
          <Button type="button" variant="outline" size="sm" className="h-7 px-2" onClick={() => setReloadSeq((n) => n + 1)} disabled={loading} aria-label="Refresh topology"><RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} /></Button>
        </div>
      </div>

      <div className="max-h-[70vh] w-full overflow-auto rounded-lg border bg-muted/15 p-2">
        <div className="relative origin-top-left transition-transform" style={{ width: `${layout.width * zoom}px`, height: `${layout.height * zoom}px` }}>
          <div className="relative origin-top-left" style={{ width: `${layout.width}px`, height: `${layout.height}px`, transform: `scale(${zoom})` }}>
            {layout.layers.map((col) => (
              <div key={col.layer} className="pointer-events-none absolute top-2 text-center text-[11px] font-medium uppercase tracking-wide text-muted-foreground" style={{ left: `${col.x}px`, width: `${NODE_W}px` }}>
                {layerLabel(col.layer)} ({col.count})
              </div>
            ))}
            <svg width={layout.width} height={layout.height} className="pointer-events-none absolute inset-0">
              <defs>
                {([['topo-arrow', 'fill-muted-foreground/60'], ['topo-arrow-active', 'fill-primary']] as const).map(([id, cls]) => (
                  <marker key={id} id={id} viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M 0 1 L 10 5 L 0 9 z" className={cls} /></marker>
                ))}
              </defs>
              {topology.edges.map((edge, idx) => {
                const src = layout.positions.get(edge.source), dst = layout.positions.get(edge.target);
                if (!src || !dst) return null;
                const x1 = src.x + NODE_W, y1 = src.y + NODE_H / 2, x2 = dst.x, y2 = dst.y + NODE_H / 2, dx = Math.max(36, (x2 - x1) * 0.45);
                const isActive = hoveredId !== null && (edge.source === hoveredId || edge.target === hoveredId);
                return (
                  <g key={`${edge.source}-${edge.target}-${idx}`}>
                    <path
                      d={`M ${x1} ${y1} C ${x1 + dx} ${y1}, ${x2 - dx} ${y2}, ${x2} ${y2}`} fill="none" strokeWidth={isActive ? 2 : 1.4}
                      markerEnd={isActive ? 'url(#topo-arrow-active)' : 'url(#topo-arrow)'}
                      className={`transition-colors ${isActive ? 'stroke-primary' : hoveredId !== null ? 'stroke-muted-foreground/20' : 'stroke-muted-foreground/50'}`}
                    />
                    {edge.label && isActive && <text x={(x1 + x2) / 2} y={(y1 + y2) / 2 - 5} textAnchor="middle" className="fill-primary font-mono text-[10px] font-medium">{edge.label}</text>}
                  </g>
                );
              })}
            </svg>
            {Array.from(layout.positions.values()).map(({ x, y, node }) => (
              <div
                key={node.id}
                onMouseEnter={() => setHoveredId(node.id)} onMouseLeave={() => setHoveredId(null)}
                onClick={() => { if (node.kind === 'Pod' && onInspectPod) onInspectPod(node.name, node.namespace || namespace); else setInspectedNode(node); }}
                style={{ left: `${x}px`, top: `${y}px`, width: `${NODE_W}px`, height: `${NODE_H}px` }}
                className={`absolute flex cursor-pointer flex-col justify-between rounded-md border bg-card px-2.5 py-2 shadow-xs transition-all hover:border-primary hover:shadow-sm ${node.id === topology.root_id ? 'border-primary ring-2 ring-primary/20' : 'border-border'} ${highlightedNodes && !highlightedNodes.has(node.id) ? 'opacity-30' : 'opacity-100'}`}
              >
                <div className="flex items-center justify-between gap-1.5">
                  <div className="flex min-w-0 items-center gap-1.5">{kindIcon(node.kind)}<span className="truncate text-[10px] font-semibold uppercase tracking-wide text-muted-foreground">{node.kind}</span></div>
                  <span className={`h-2 w-2 shrink-0 rounded-full ${STATUS_DOT[node.status] ?? 'bg-slate-400'}`} />
                </div>
                <div className="truncate font-mono text-xs font-medium text-foreground" title={node.name}>{node.name}</div>
                <div className="truncate font-mono text-[10px] text-muted-foreground" title={node.subtitle}>{node.subtitle || node.namespace || '—'}</div>
              </div>
            ))}
          </div>
        </div>
      </div>

      <TopologyNodeInspectorSheet node={inspectedNode} clusterId={clusterId} defaultNamespace={namespace} customObject={customObject} isRoot={inspectedNode?.id === topology.root_id} onClose={() => setInspectedNode(null)} />
    </div>
  );
}
