import { useTranslation } from 'react-i18next';
import { Plus, Trash2 } from 'lucide-react';
import type { KVEntry, ProbeSpec } from '@/lib/k8s-resource-wizard';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';

export function SectionCard({ title, action, children }: { title: string; action?: React.ReactNode; children: React.ReactNode }) {
  return (
    <div className="space-y-3 rounded-md border bg-card p-3.5">
      <div className="flex items-center justify-between gap-2">
        <h4 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">{title}</h4>
        {action}
      </div>
      {children}
    </div>
  );
}

export function WizardInputField({
  id, label, value, onChange, placeholder, type, min, compactLabel,
}: {
  id?: string; label: string; value: string; onChange: (v: string) => void;
  placeholder?: string; type?: string; min?: number; compactLabel?: boolean;
}) {
  return (
    <div className={compactLabel ? 'space-y-1' : 'space-y-1.5'}>
      <Label htmlFor={id} className={compactLabel ? 'text-[11px]' : 'text-xs'}>{label}</Label>
      <Input id={id} type={type} min={min} value={value} onChange={(e) => onChange(e.target.value)} placeholder={placeholder} className="h-8 font-mono text-xs" />
    </div>
  );
}

export function WizardSelectField({
  label, value, onChange, options, mono, compactLabel,
}: {
  label?: string; value: string; onChange: (v: string) => void;
  options: Array<string | { value: string; label: string }>; mono?: boolean; compactLabel?: boolean;
}) {
  const select = (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger className={`h-8 text-xs ${mono ? 'font-mono' : ''}`}><SelectValue /></SelectTrigger>
      <SelectContent>
        {options.map((o) => {
          const v = typeof o === 'string' ? o : o.value, l = typeof o === 'string' ? o : o.label;
          return <SelectItem key={v} value={v}>{l}</SelectItem>;
        })}
      </SelectContent>
    </Select>
  );
  if (!label) return select;
  return (
    <div className={compactLabel ? 'space-y-1' : 'space-y-1.5'}>
      <Label className={compactLabel ? 'text-[11px]' : 'text-xs'}>{label}</Label>
      {select}
    </div>
  );
}

export function KVListEditor({
  items, keyPlaceholder, valuePlaceholder, addLabel, multilineValue = false, onChange,
}: {
  items: KVEntry[]; keyPlaceholder: string; valuePlaceholder: string; addLabel: string;
  multilineValue?: boolean; onChange: (next: KVEntry[]) => void;
}) {
  const patch = (idx: number, delta: Partial<KVEntry>) => onChange(items.map((it, i) => (i === idx ? { ...it, ...delta } : it)));
  return (
    <div className="space-y-2">
      {items.map((entry, idx) => (
        <div key={idx} className="flex items-start gap-2">
          <Input value={entry.key} onChange={(e) => patch(idx, { key: e.target.value })} placeholder={keyPlaceholder} className="h-8 flex-1 font-mono text-xs" />
          {multilineValue ? (
            <textarea
              value={entry.value} onChange={(e) => patch(idx, { value: e.target.value })} placeholder={valuePlaceholder}
              rows={entry.value.includes('\n') ? Math.min(6, entry.value.split('\n').length) : 1}
              className={`${entry.value.includes('\n') ? '' : 'h-8 overflow-hidden'} min-h-8 flex-[1.5] resize-y rounded-md border bg-background px-2.5 py-1.5 font-mono text-xs leading-5 focus:outline-none focus:ring-2 focus:ring-ring`}
            />
          ) : (
            <Input value={entry.value} onChange={(e) => patch(idx, { value: e.target.value })} placeholder={valuePlaceholder} className="h-8 flex-[1.3] font-mono text-xs" />
          )}
          <Button type="button" variant="ghost" size="icon" className="h-8 w-8 shrink-0 text-muted-foreground hover:text-destructive" onClick={() => onChange(items.filter((_, i) => i !== idx))} aria-label="Remove row">
            <Trash2 className="h-3.5 w-3.5" />
          </Button>
        </div>
      ))}
      <Button type="button" variant="outline" size="sm" className="h-7 text-xs" onClick={() => onChange([...items, { key: '', value: '' }])}>
        <Plus className="mr-1 h-3.5 w-3.5" />{addLabel}
      </Button>
    </div>
  );
}

export function ProbeEditor({ title, probe, onChange }: { title: string; probe: ProbeSpec; onChange: (next: ProbeSpec) => void }) {
  const { t } = useTranslation();
  return (
    <div className="space-y-2.5 rounded-md border bg-muted/20 p-3">
      <label className="flex cursor-pointer items-center justify-between gap-2 text-xs font-medium">
        <span>{title}</span>
        <input type="checkbox" checked={probe.enabled} onChange={(e) => onChange({ ...probe, enabled: e.target.checked })} className="h-4 w-4 accent-primary" />
      </label>
      {probe.enabled && (
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          <WizardSelectField
            compactLabel
            label={t('k8sResources.wizard.probeType')}
            value={probe.type}
            onChange={(v) => onChange({ ...probe, type: v as ProbeSpec['type'] })}
            options={[
              { value: 'httpGet', label: 'HTTP GET' },
              { value: 'tcpSocket', label: 'TCP Socket' },
              { value: 'exec', label: 'Exec' },
            ]}
          />
          {probe.type === 'httpGet' && (
            <WizardInputField compactLabel label={t('k8sResources.wizard.probePath')} value={probe.path} onChange={(path) => onChange({ ...probe, path })} placeholder="/healthz" />
          )}
          {probe.type === 'exec' ? (
            <div className="col-span-2 sm:col-span-3">
              <WizardInputField
                compactLabel
                label={t('k8sResources.wizard.probeExecCmd', { defaultValue: 'Exec Command' })}
                value={probe.execCommand ?? ''}
                onChange={(execCommand) => onChange({ ...probe, execCommand })}
                placeholder="cat /tmp/healthy"
              />
            </div>
          ) : (
            <WizardInputField compactLabel label={t('k8sResources.wizard.port')} value={probe.port} onChange={(port) => onChange({ ...probe, port })} placeholder="80" />
          )}
          <WizardInputField compactLabel label={t('k8sResources.wizard.initialDelay')} value={probe.initialDelaySeconds} onChange={(initialDelaySeconds) => onChange({ ...probe, initialDelaySeconds })} placeholder="10" />
          <WizardInputField compactLabel label={t('k8sResources.wizard.periodSeconds')} value={probe.periodSeconds} onChange={(periodSeconds) => onChange({ ...probe, periodSeconds })} placeholder="10" />
        </div>
      )}
    </div>
  );
}
