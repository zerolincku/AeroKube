import { useTranslation } from 'react-i18next';
import { Plus, Trash2 } from 'lucide-react';
import type { KVEntry, ProbeSpec } from '@/lib/k8s-resource-wizard';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';

export function SectionCard({
  title,
  action,
  children,
}: {
  title: string;
  action?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <div className="space-y-3 rounded-md border bg-card p-3.5">
      <div className="flex items-center justify-between gap-2">
        <h4 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
          {title}
        </h4>
        {action}
      </div>
      {children}
    </div>
  );
}

export function KVListEditor({
  items,
  keyPlaceholder,
  valuePlaceholder,
  addLabel,
  multilineValue = false,
  onChange,
}: {
  items: KVEntry[];
  keyPlaceholder: string;
  valuePlaceholder: string;
  addLabel: string;
  multilineValue?: boolean;
  onChange: (next: KVEntry[]) => void;
}) {
  return (
    <div className="space-y-2">
      {items.map((entry, idx) => (
        <div key={idx} className="flex items-start gap-2">
          <Input
            value={entry.key}
            onChange={(e) => {
              const next = [...items];
              next[idx] = { ...entry, key: e.target.value };
              onChange(next);
            }}
            placeholder={keyPlaceholder}
            className="h-8 flex-1 font-mono text-xs"
          />
          {multilineValue ? (
            <textarea
              value={entry.value}
              onChange={(e) => {
                const next = [...items];
                next[idx] = { ...entry, value: e.target.value };
                onChange(next);
              }}
              placeholder={valuePlaceholder}
              rows={entry.value.includes('\n') ? Math.min(6, entry.value.split('\n').length) : 1}
              className={
                entry.value.includes('\n')
                  ? 'min-h-8 flex-[1.5] resize-y rounded-md border bg-background px-2.5 py-1.5 font-mono text-xs leading-5 focus:outline-none focus:ring-2 focus:ring-ring'
                  : 'h-8 min-h-8 flex-[1.5] resize-y overflow-hidden rounded-md border bg-background px-2.5 py-1.5 font-mono text-xs leading-5 focus:outline-none focus:ring-2 focus:ring-ring'
              }
            />
          ) : (
            <Input
              value={entry.value}
              onChange={(e) => {
                const next = [...items];
                next[idx] = { ...entry, value: e.target.value };
                onChange(next);
              }}
              placeholder={valuePlaceholder}
              className="h-8 flex-[1.3] font-mono text-xs"
            />
          )}
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="h-8 w-8 shrink-0 text-muted-foreground hover:text-destructive"
            onClick={() => onChange(items.filter((_, i) => i !== idx))}
            aria-label="Remove row"
          >
            <Trash2 className="h-3.5 w-3.5" />
          </Button>
        </div>
      ))}
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="h-7 text-xs"
        onClick={() => onChange([...items, { key: '', value: '' }])}
      >
        <Plus className="mr-1 h-3.5 w-3.5" />
        {addLabel}
      </Button>
    </div>
  );
}

export function ProbeEditor({
  title,
  probe,
  onChange,
}: {
  title: string;
  probe: ProbeSpec;
  onChange: (next: ProbeSpec) => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="space-y-2.5 rounded-md border bg-muted/20 p-3">
      <label className="flex cursor-pointer items-center justify-between gap-2 text-xs font-medium">
        <span>{title}</span>
        <input
          type="checkbox"
          checked={probe.enabled}
          onChange={(e) => onChange({ ...probe, enabled: e.target.checked })}
          className="h-4 w-4 accent-primary"
        />
      </label>
      {probe.enabled && (
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          <div className="space-y-1">
            <Label className="text-[11px]">{t('k8sResources.wizard.probeType')}</Label>
            <Select
              value={probe.type}
              onValueChange={(v) =>
                onChange({ ...probe, type: v as 'httpGet' | 'tcpSocket' })
              }
            >
              <SelectTrigger className="h-8 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="httpGet">HTTP GET</SelectItem>
                <SelectItem value="tcpSocket">TCP Socket</SelectItem>
              </SelectContent>
            </Select>
          </div>
          {probe.type === 'httpGet' && (
            <div className="space-y-1">
              <Label className="text-[11px]">{t('k8sResources.wizard.probePath')}</Label>
              <Input
                value={probe.path}
                onChange={(e) => onChange({ ...probe, path: e.target.value })}
                placeholder="/healthz"
                className="h-8 font-mono text-xs"
              />
            </div>
          )}
          <div className="space-y-1">
            <Label className="text-[11px]">{t('k8sResources.wizard.port')}</Label>
            <Input
              value={probe.port}
              onChange={(e) => onChange({ ...probe, port: e.target.value })}
              placeholder="80"
              className="h-8 font-mono text-xs"
            />
          </div>
          <div className="space-y-1">
            <Label className="text-[11px]">{t('k8sResources.wizard.initialDelay')}</Label>
            <Input
              value={probe.initialDelaySeconds}
              onChange={(e) =>
                onChange({ ...probe, initialDelaySeconds: e.target.value })
              }
              placeholder="10"
              className="h-8 font-mono text-xs"
            />
          </div>
          <div className="space-y-1">
            <Label className="text-[11px]">{t('k8sResources.wizard.periodSeconds')}</Label>
            <Input
              value={probe.periodSeconds}
              onChange={(e) => onChange({ ...probe, periodSeconds: e.target.value })}
              placeholder="10"
              className="h-8 font-mono text-xs"
            />
          </div>
        </div>
      )}
    </div>
  );
}
