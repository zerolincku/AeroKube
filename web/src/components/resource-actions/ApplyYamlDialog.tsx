import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { CheckCircle2, FileCode2, Play, ShieldCheck } from 'lucide-react';
import { toast } from 'sonner';
import {
  k8sResourcesApi,
  type ApplyYAMLResult,
} from '@/api/modules/k8sResources';
import { ALL_NAMESPACES } from '@/hooks/use-cluster-namespace-context';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';

const YAML_TEMPLATES: Record<string, string> = {
  Deployment: `apiVersion: apps/v1
kind: Deployment
metadata:
  name: demo-nginx
spec:
  replicas: 1
  selector:
    matchLabels:
      app: demo-nginx
  template:
    metadata:
      labels:
        app: demo-nginx
    spec:
      containers:
        - name: nginx
          image: nginx:1.27-alpine
          ports:
            - containerPort: 80
`,
  Service: `apiVersion: v1
kind: Service
metadata:
  name: demo-nginx
spec:
  selector:
    app: demo-nginx
  ports:
    - port: 80
      targetPort: 80
`,
  ConfigMap: `apiVersion: v1
kind: ConfigMap
metadata:
  name: demo-config
data:
  APP_ENV: production
  LOG_LEVEL: info
`,
  Ingress: `apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: demo-ingress
spec:
  rules:
    - host: demo.local
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: demo-nginx
                port:
                  number: 80
`,
  PVC: `apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: demo-data
spec:
  accessModes:
    - ReadWriteOnce
  resources:
    requests:
      storage: 1Gi
`,
};

export function ApplyYamlDialog({
  open,
  clusterId,
  defaultNamespace,
  onOpenChange,
  onApplied,
}: {
  open: boolean;
  clusterId: string;
  defaultNamespace?: string;
  onOpenChange: (open: boolean) => void;
  onApplied?: () => void;
}) {
  const { t } = useTranslation();
  const [yamlText, setYamlText] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [result, setResult] = useState<ApplyYAMLResult | null>(null);
  const [errorMsg, setErrorMsg] = useState('');

  const effectiveNS =
    defaultNamespace && defaultNamespace !== ALL_NAMESPACES ? defaultNamespace : 'default';

  const runApply = async (dryRun: boolean) => {
    if (!clusterId || !yamlText.trim()) return;
    setSubmitting(true);
    setErrorMsg('');
    try {
      const res = await k8sResourcesApi.applyClusterYAML(clusterId, {
        yaml: yamlText,
        default_namespace: effectiveNS,
        dry_run: dryRun,
      });
      setResult(res);
      if (dryRun) {
        toast.success(t('k8sResources.applyYaml.dryRunSuccess', { count: res.items.length }));
      } else {
        toast.success(t('k8sResources.applyYaml.applySuccess', { count: res.items.length }));
        onApplied?.();
        onOpenChange(false);
        setYamlText('');
        setResult(null);
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : t('common.error');
      setErrorMsg(msg);
      toast.error(msg);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!submitting) {
          onOpenChange(next);
          if (!next) {
            setErrorMsg('');
            setResult(null);
          }
        }
      }}
    >
      <DialogContent className="sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <FileCode2 className="h-5 w-5 text-primary" />
            <span>{t('k8sResources.applyYaml.title')}</span>
          </DialogTitle>
          <DialogDescription>
            {t('k8sResources.applyYaml.description', { namespace: effectiveNS })}
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-3">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="text-xs text-muted-foreground">
              {t('k8sResources.applyYaml.templates')}:
            </span>
            {Object.entries(YAML_TEMPLATES).map(([label, tpl]) => (
              <Button
                key={label}
                type="button"
                variant="outline"
                size="sm"
                className="h-7 px-2.5 text-xs font-mono"
                onClick={() => {
                  setYamlText((prev) => (prev.trim() ? `${prev.trim()}\n---\n${tpl}` : tpl));
                  setResult(null);
                  setErrorMsg('');
                }}
              >
                +{label}
              </Button>
            ))}
          </div>

          <textarea
            aria-label={t('k8sResources.applyYaml.title')}
            value={yamlText}
            onChange={(e) => {
              setYamlText(e.target.value);
              setResult(null);
              setErrorMsg('');
            }}
            spellCheck={false}
            placeholder={t('k8sResources.applyYaml.placeholder')}
            className="h-[340px] w-full resize-y rounded-lg border bg-background p-3.5 font-mono text-xs leading-relaxed focus:outline-none focus:ring-2 focus:ring-ring"
          />

          {errorMsg && (
            <div className="rounded-lg border border-destructive/40 bg-destructive/10 p-3 font-mono text-xs text-destructive">
              {errorMsg}
            </div>
          )}

          {result && result.items.length > 0 && (
            <div className="space-y-1.5 rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs">
              <div className="flex items-center gap-1.5 font-medium text-emerald-700 dark:text-emerald-300">
                <CheckCircle2 className="h-4 w-4" />
                <span>
                  {result.dry_run
                    ? t('k8sResources.applyYaml.dryRunSuccess', { count: result.items.length })
                    : t('k8sResources.applyYaml.applySuccess', { count: result.items.length })}
                </span>
              </div>
              <div className="flex flex-wrap gap-1.5 pt-1">
                {result.items.map((item) => (
                  <Badge
                    key={`${item.kind}/${item.namespace ?? ''}/${item.name}`}
                    variant="secondary"
                    className="font-mono text-[11px]"
                  >
                    {item.kind}: {item.namespace ? `${item.namespace}/` : ''}
                    {item.name}
                  </Badge>
                ))}
              </div>
            </div>
          )}
        </div>

        <DialogFooter className="gap-2 sm:gap-2">
          <Button variant="outline" disabled={submitting} onClick={() => onOpenChange(false)}>
            {t('common.actions.cancel')}
          </Button>
          <Button
            type="button"
            variant="secondary"
            disabled={submitting || !yamlText.trim()}
            onClick={() => void runApply(true)}
          >
            <ShieldCheck className="mr-1.5 h-4 w-4" />
            {t('k8sResources.applyYaml.dryRunBtn')}
          </Button>
          <Button
            type="button"
            disabled={submitting || !yamlText.trim()}
            onClick={() => void runApply(false)}
          >
            <Play className="mr-1.5 h-4 w-4" />
            {t('k8sResources.applyYaml.applyBtn')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
