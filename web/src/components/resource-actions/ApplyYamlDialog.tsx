import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { CheckCircle2, FileCode2, Play, ShieldCheck } from 'lucide-react';
import { toast } from 'sonner';
import { k8sResourcesApi, type ApplyYAMLResult } from '@/api/modules/k8sResources';
import { ALL_NAMESPACES } from '@/hooks/use-cluster-namespace-context';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';

const YAML_TEMPLATES: Record<string, string> = {
  Deployment: 'apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: demo-nginx\nspec:\n  replicas: 1\n  selector:\n    matchLabels:\n      app: demo-nginx\n  template:\n    metadata:\n      labels:\n        app: demo-nginx\n    spec:\n      containers:\n        - name: nginx\n          image: nginx:1.27-alpine\n          ports:\n            - containerPort: 80\n',
  Service: 'apiVersion: v1\nkind: Service\nmetadata:\n  name: demo-nginx\nspec:\n  selector:\n    app: demo-nginx\n  ports:\n    - port: 80\n      targetPort: 80\n',
  ConfigMap: 'apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: demo-config\ndata:\n  APP_ENV: production\n  LOG_LEVEL: info\n',
  Ingress: 'apiVersion: networking.k8s.io/v1\nkind: Ingress\nmetadata:\n  name: demo-ingress\nspec:\n  rules:\n    - host: demo.local\n      http:\n        paths:\n          - path: /\n            pathType: Prefix\n            backend:\n              service:\n                name: demo-nginx\n                port:\n                  number: 80\n',
  PVC: 'apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata:\n  name: demo-data\nspec:\n  accessModes:\n    - ReadWriteOnce\n  resources:\n    requests:\n      storage: 1Gi\n',
};

export function ApplyYamlDialog({
  open, clusterId, defaultNamespace, onOpenChange, onApplied,
}: { open: boolean; clusterId: string; defaultNamespace?: string; onOpenChange: (open: boolean) => void; onApplied?: () => void }) {
  const { t } = useTranslation();
  const [yamlText, setYamlText] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [result, setResult] = useState<ApplyYAMLResult | null>(null);
  const [errorMsg, setErrorMsg] = useState('');
  const effectiveNS = defaultNamespace && defaultNamespace !== ALL_NAMESPACES ? defaultNamespace : 'default';

  const runApply = async (dryRun: boolean) => {
    if (!clusterId || !yamlText.trim()) return;
    setSubmitting(true); setErrorMsg('');
    try {
      const res = await k8sResourcesApi.applyClusterYAML(clusterId, { yaml: yamlText, default_namespace: effectiveNS, dry_run: dryRun });
      setResult(res);
      toast.success(t(dryRun ? 'k8sResources.applyYaml.dryRunSuccess' : 'k8sResources.applyYaml.applySuccess', { count: res.items.length }));
      if (!dryRun) { onApplied?.(); onOpenChange(false); setYamlText(''); setResult(null); }
    } catch (err) {
      const msg = err instanceof Error ? err.message : t('common.error');
      setErrorMsg(msg); toast.error(msg);
    } finally { setSubmitting(false); }
  };

  return (
    <Dialog open={open} onOpenChange={(next) => { if (!submitting) { onOpenChange(next); if (!next) { setErrorMsg(''); setResult(null); } } }}>
      <DialogContent className="sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2"><FileCode2 className="h-5 w-5 text-primary" /><span>{t('k8sResources.applyYaml.title')}</span></DialogTitle>
          <DialogDescription>{t('k8sResources.applyYaml.description', { namespace: effectiveNS })}</DialogDescription>
        </DialogHeader>

        <div className="space-y-3">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="text-xs text-muted-foreground">{t('k8sResources.applyYaml.templates')}:</span>
            {Object.entries(YAML_TEMPLATES).map(([label, tpl]) => (
              <Button key={label} type="button" variant="outline" size="sm" className="h-7 px-2.5 font-mono text-xs" onClick={() => { setYamlText((p) => (p.trim() ? `${p.trim()}\n---\n${tpl}` : tpl)); setResult(null); setErrorMsg(''); }}>
                +{label}
              </Button>
            ))}
          </div>

          <textarea
            aria-label={t('k8sResources.applyYaml.title')} value={yamlText} spellCheck={false}
            onChange={(e) => { setYamlText(e.target.value); setResult(null); setErrorMsg(''); }}
            placeholder={t('k8sResources.applyYaml.placeholder')}
            className="h-[340px] w-full resize-y rounded-lg border bg-background p-3.5 font-mono text-xs leading-relaxed focus:outline-none focus:ring-2 focus:ring-ring"
          />

          {errorMsg && <div className="rounded-lg border border-destructive/40 bg-destructive/10 p-3 font-mono text-xs text-destructive">{errorMsg}</div>}

          {result && result.items.length > 0 && (
            <div className="space-y-1.5 rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs">
              <div className="flex items-center gap-1.5 font-medium text-emerald-700 dark:text-emerald-300">
                <CheckCircle2 className="h-4 w-4" />
                <span>{t(result.dry_run ? 'k8sResources.applyYaml.dryRunSuccess' : 'k8sResources.applyYaml.applySuccess', { count: result.items.length })}</span>
              </div>
              <div className="flex flex-wrap gap-1.5 pt-1">
                {result.items.map((it) => (
                  <Badge key={`${it.kind}/${it.namespace ?? ''}/${it.name}`} variant="secondary" className="font-mono text-[11px]">
                    {it.kind}: {it.namespace ? `${it.namespace}/` : ''}{it.name}
                  </Badge>
                ))}
              </div>
            </div>
          )}
        </div>

        <DialogFooter className="gap-2 sm:gap-2">
          <Button variant="outline" disabled={submitting} onClick={() => onOpenChange(false)}>{t('common.actions.cancel')}</Button>
          <Button type="button" variant="secondary" disabled={submitting || !yamlText.trim()} onClick={() => void runApply(true)}><ShieldCheck className="mr-1.5 h-4 w-4" />{t('k8sResources.applyYaml.dryRunBtn')}</Button>
          <Button type="button" disabled={submitting || !yamlText.trim()} onClick={() => void runApply(false)}><Play className="mr-1.5 h-4 w-4" />{t('k8sResources.applyYaml.applyBtn')}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
