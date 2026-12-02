import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { CalendarIcon } from 'lucide-react';
import type { DateRange } from 'react-day-picker';
import { Button } from '@/components/ui/button';
import { Calendar } from '@/components/ui/calendar';
import { Label } from '@/components/ui/label';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';

export type DateTimeRange = { from: Date; to: Date };

export function DateTimeRangePicker({ label, value, onChange, hideLabel = false }: {
  label: string;
  value?: DateTimeRange;
  onChange: (value: DateTimeRange | undefined) => void;
  hideLabel?: boolean;
}) {
  const { t, i18n } = useTranslation();
  const id = useId();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState<DateRange>();
  const [calendarRange, setCalendarRange] = useState<DateRange>();
  const complete = Boolean(draft?.from && draft.to);
  const valid = Boolean(draft?.from && draft.to && draft.from.getTime() < draft.to.getTime());
  const format = (date: Date) => date.toLocaleString(i18n.language, {
    year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', hourCycle: 'h23',
  });
  const updateTime = (edge: 'from' | 'to', part: 'hour' | 'minute', selected: string) => {
    const current = draft?.[edge];
    if (!current) return;
    const next = new Date(current);
    if (part === 'hour') next.setHours(Number(selected));
    else next.setMinutes(Number(selected));
    next.setSeconds(0, 0);
    const range = { ...draft, from: draft?.from, [edge]: next };
    setDraft(range);
    setCalendarRange({ from: range.from, to: range.to ? new Date(range.to.getTime() - 1) : undefined });
  };
  return (
    <div className="ui-field">
      <Label htmlFor={id} className={hideLabel ? 'sr-only' : undefined}>{label}</Label>
      <Popover open={open} onOpenChange={(next) => {
        if (next) {
          setDraft(value ? { from: new Date(value.from), to: new Date(value.to) } : undefined);
          setCalendarRange(value ? { from: value.from, to: new Date(value.to.getTime() - 1) } : undefined);
        }
        setOpen(next);
      }}>
        <PopoverTrigger asChild>
          <Button id={id} type="button" variant="outline" className="w-full justify-start font-normal" title={value ? `${format(value.from)} – ${format(value.to)}` : undefined}>
            <CalendarIcon className="size-4 shrink-0" />
            <span className="min-w-0 truncate text-left">
              {value ? `${format(value.from)} – ${format(value.to)}` : t('dateTime.chooseRange')}
            </span>
          </Button>
        </PopoverTrigger>
        <PopoverContent align="start" aria-label={label} className="w-[34rem] max-w-[calc(100vw-2rem)] max-h-[var(--radix-popover-content-available-height)] overflow-y-auto p-0">
          <div className="flex flex-wrap gap-2 border-b p-3">
            {[1, 7, 30].map((days) => (
              <Button key={days} type="button" size="sm" variant="outline" onClick={() => {
                const to = new Date();
                to.setSeconds(0, 0);
                setDraft({ from: new Date(to.getTime() - days * 86400000), to });
                setCalendarRange({ from: new Date(to.getTime() - days * 86400000), to });
              }}>{t(`dateTime.last${days}`)}</Button>
            ))}
          </div>
          <div className="grid sm:grid-cols-[auto_minmax(0,1fr)]">
          <Calendar
            className="mx-auto"
            mode="range"
            selected={calendarRange}
            defaultMonth={draft?.from}
            onSelect={(range, day) => {
              const withTime = (day: Date | undefined, previous: Date | undefined) => {
                if (!day) return undefined;
                const next = new Date(day);
                next.setHours(previous?.getHours() ?? 0, previous?.getMinutes() ?? 0, 0, 0);
                return next;
              };
              if (!draft?.from || draft.to) {
                setDraft({ from: withTime(day, undefined) });
                setCalendarRange({ from: day });
              } else {
                const endDay = range?.to || day;
                const to = new Date(endDay);
                to.setDate(to.getDate() + 1);
                to.setHours(0, 0, 0, 0);
                setCalendarRange({ from: range?.from || draft.from, to: endDay });
                setDraft({ from: withTime(range?.from || draft.from, draft.from), to });
              }
            }}
          />
          <div className="flex min-w-0 flex-col gap-4 border-t p-4 sm:border-t-0 sm:border-l">
            <p className="text-xs text-muted-foreground">{t('dateTime.wholeDays')}</p>
            {(['from', 'to'] as const).map((edge) => (
              <fieldset key={edge} className="space-y-2">
                <legend className="text-sm font-medium">{t(`rbac.${edge}`)}</legend>
                <p className="text-xs text-muted-foreground">{draft?.[edge]?.toLocaleDateString(i18n.language) || t('dateTime.chooseDay')}</p>
                <div className="grid grid-cols-2 gap-3">
                  {(['hour', 'minute'] as const).map((part) => (
                    <Select key={part} disabled={!draft?.[edge]}
                      value={String(part === 'hour' ? draft?.[edge]?.getHours() ?? 0 : draft?.[edge]?.getMinutes() ?? 0)}
                      onValueChange={(selected) => updateTime(edge, part, selected)}>
                      <SelectTrigger aria-label={`${t(`rbac.${edge}`)} ${t(`dateTime.${part}`)}`}><SelectValue /></SelectTrigger>
                      <SelectContent>
                        {Array.from({ length: part === 'hour' ? 24 : 60 }, (_, index) => (
                          <SelectItem key={index} value={String(index)}>{String(index).padStart(2, '0')}</SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  ))}
                </div>
              </fieldset>
            ))}
            <p className="text-xs text-muted-foreground">{t('dateTime.timeZone', { zone: Intl.DateTimeFormat().resolvedOptions().timeZone })}</p>
            {complete && !valid && <p role="alert" className="text-sm text-destructive">{t('rbac.dateRangeError')}</p>}
          </div>
          </div>
            <div className="flex justify-end gap-2 border-t p-3">
              <Button type="button" size="sm" variant="ghost" onClick={() => { onChange(undefined); setOpen(false); }}>{t('dateTime.clear')}</Button>
              <Button type="button" size="sm" variant="outline" onClick={() => setOpen(false)}>{t('rbac.cancel')}</Button>
              <Button type="button" size="sm" disabled={!valid} onClick={() => {
                if (!draft?.from || !draft.to || !valid) return;
                onChange({ from: draft.from, to: draft.to });
                setOpen(false);
              }}>{t('dateTime.apply')}</Button>
            </div>
        </PopoverContent>
      </Popover>
    </div>
  );
}
