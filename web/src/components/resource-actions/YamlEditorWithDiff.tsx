import { useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Check,
  Copy,
  FileDiff,
  Pencil,
  Save,
  X,
} from 'lucide-react';
import { toast } from 'sonner';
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
import { buildDisplayDiffRows, computeLineDiff } from '@/lib/line-diff';

/** 带行号同步滚动与 Tab 两空格缩进支持的深色 YAML 编辑器。 */
export function LineNumberedYamlEditor({
  value,
  onChange,
  readOnly = false,
  minHeight = 440,
}: {
  value: string;
  onChange?: (next: string) => void;
  readOnly?: boolean;
  minHeight?: number;
}) {
  const gutterRef = useRef<HTMLDivElement | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);

  const lineCount = useMemo(() => {
    if (!value) return 1;
    return value.replace(/\r\n/g, '\n').split('\n').length;
  }, [value]);

  const handleScroll = () => {
    if (gutterRef.current && textareaRef.current) {
      gutterRef.current.scrollTop = textareaRef.current.scrollTop;
    }
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (readOnly || !onChange) return;
    if (e.key === 'Tab') {
      e.preventDefault();
      const target = e.currentTarget;
      const start = target.selectionStart;
      const end = target.selectionEnd;
      const next = `${value.slice(0, start)}  ${value.slice(end)}`;
      onChange(next);
      window.requestAnimationFrame(() => {
        target.selectionStart = start + 2;
        target.selectionEnd = start + 2;
      });
    }
  };

  if (readOnly) {
    const lines = value.replace(/\r\n/g, '\n').split('\n');
    return (
      <div
        className="max-h-[500px] overflow-auto rounded-lg border border-zinc-800 bg-[#0b0d12] font-mono text-xs leading-6 text-zinc-100"
        style={{ minHeight: `${Math.min(minHeight, 320)}px` }}
      >
        <div className="min-w-max py-3">
          {lines.map((line, idx) => (
            <div key={idx} className="flex px-3 hover:bg-zinc-900/60">
              <span className="mr-4 w-10 shrink-0 select-none text-right text-zinc-500">
                {idx + 1}
              </span>
              <span className="whitespace-pre">{line || ' '}</span>
            </div>
          ))}
        </div>
      </div>
    );
  }

  return (
    <div
      className="relative flex overflow-hidden rounded-lg border border-zinc-800 bg-[#0b0d12] font-mono text-xs leading-6 text-zinc-100 focus-within:ring-2 focus-within:ring-primary"
      style={{ height: `${minHeight}px` }}
    >
      <div
        ref={gutterRef}
        aria-hidden="true"
        className="w-12 shrink-0 select-none overflow-hidden border-r border-zinc-800/80 bg-[#11141c] py-3 pr-2.5 text-right text-zinc-500"
      >
        {Array.from({ length: lineCount }, (_, idx) => (
          <div key={idx}>{idx + 1}</div>
        ))}
      </div>
      <textarea
        ref={textareaRef}
        value={value}
        onChange={(e) => onChange?.(e.target.value)}
        onScroll={handleScroll}
        onKeyDown={handleKeyDown}
        spellCheck={false}
        wrap="off"
        className="h-full min-w-0 flex-1 resize-none overflow-auto bg-transparent px-3 py-3 font-mono text-xs leading-6 text-zinc-100 focus:outline-none"
      />
    </div>
  );
}

/** 统一 YAML 查看 / 带行号编辑 / 保存前 Diff 对比预览组件。 */
export function YamlEditorWithDiff({
  yaml,
  canEdit,
  resourceLabel,
  onSave,
  minHeight = 460,
}: {
  yaml: string;
  canEdit: boolean;
  resourceLabel?: string;
  onSave: (nextYaml: string) => Promise<void>;
  minHeight?: number;
}) {
  const { t } = useTranslation();
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(yaml);
  const [diffOpen, setDiffOpen] = useState(false);
  const [changesOnly, setChangesOnly] = useState(true);
  const [saving, setSaving] = useState(false);
  const [copied, setCopied] = useState(false);

  const hasChanges = editing && draft !== yaml;
  const diffResult = useMemo(
    () => (diffOpen ? computeLineDiff(yaml, draft) : { lines: [], added: 0, removed: 0 }),
    [diffOpen, yaml, draft],
  );
  const displayRows = useMemo(
    () => buildDisplayDiffRows(diffResult.lines, changesOnly, 3),
    [diffResult.lines, changesOnly],
  );

  const startEdit = () => {
    setDraft(yaml);
    setEditing(true);
  };

  const handleConfirmSave = async () => {
    setSaving(true);
    try {
      await onSave(draft);
      setDiffOpen(false);
      setEditing(false);
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-xs text-muted-foreground">
          <span className="font-mono font-medium text-foreground">YAML</span>
          {editing && hasChanges && (
            <Badge variant="secondary" className="text-[11px]">
              {t('yamlEditor.modifiedBadge')}
            </Badge>
          )}
        </div>
        <div className="flex items-center gap-2">
          {!editing ? (
            <>
              <Button
                size="sm"
                variant="outline"
                onClick={async () => {
                  await navigator.clipboard.writeText(yaml);
                  setCopied(true);
                  toast.success(t('yamlEditor.copied'));
                  window.setTimeout(() => setCopied(false), 1500);
                }}
              >
                {copied ? (
                  <Check className="mr-1.5 h-3.5 w-3.5" />
                ) : (
                  <Copy className="mr-1.5 h-3.5 w-3.5" />
                )}
                {t('yamlEditor.copy')}
              </Button>
              {canEdit && (
                <Button size="sm" onClick={startEdit}>
                  <Pencil className="mr-1.5 h-3.5 w-3.5" />
                  {t('yamlEditor.edit')}
                </Button>
              )}
            </>
          ) : (
            <>
              <Button
                size="sm"
                variant="outline"
                disabled={saving}
                onClick={() => {
                  setDraft(yaml);
                  setEditing(false);
                }}
              >
                <X className="mr-1.5 h-3.5 w-3.5" />
                {t('common.actions.cancel')}
              </Button>
              <Button
                size="sm"
                disabled={saving || !hasChanges}
                onClick={() => setDiffOpen(true)}
              >
                <FileDiff className="mr-1.5 h-3.5 w-3.5" />
                {t('yamlEditor.reviewDiff')}
              </Button>
            </>
          )}
        </div>
      </div>

      <LineNumberedYamlEditor
        value={editing ? draft : yaml}
        onChange={setDraft}
        readOnly={!editing}
        minHeight={minHeight}
      />

      <Dialog open={diffOpen} onOpenChange={(open) => !saving && setDiffOpen(open)}>
        <DialogContent className="flex max-h-[88vh] w-[94vw] flex-col overflow-hidden sm:max-w-5xl">
          <DialogHeader className="shrink-0">
            <DialogTitle className="flex flex-wrap items-center gap-2">
              <FileDiff className="h-4 w-4 text-primary" />
              <span>{t('yamlEditor.diffTitle')}</span>
              {resourceLabel && (
                <Badge variant="outline" className="font-mono text-xs">
                  {resourceLabel}
                </Badge>
              )}
            </DialogTitle>
            <DialogDescription asChild>
              <div className="flex flex-wrap items-center justify-between gap-2 text-sm text-muted-foreground">
                <div className="flex flex-wrap items-center gap-2">
                  <span>{t('yamlEditor.diffDescription')}</span>
                  <span className="inline-flex items-center gap-2 font-mono text-xs">
                    <span className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-emerald-600 dark:text-emerald-400">
                      +{diffResult.added}
                    </span>
                    <span className="rounded bg-rose-500/15 px-1.5 py-0.5 text-rose-600 dark:text-rose-400">
                      -{diffResult.removed}
                    </span>
                  </span>
                </div>
                <div className="inline-flex items-center rounded-md border bg-muted/40 p-0.5 text-xs">
                  <button
                    type="button"
                    onClick={() => setChangesOnly(true)}
                    className={`rounded px-2.5 py-1 transition-colors ${
                      changesOnly
                        ? 'bg-background font-medium text-foreground shadow-xs'
                        : 'text-muted-foreground hover:text-foreground'
                    }`}
                  >
                    {t('yamlEditor.changesOnly')}
                  </button>
                  <button
                    type="button"
                    onClick={() => setChangesOnly(false)}
                    className={`rounded px-2.5 py-1 transition-colors ${
                      !changesOnly
                        ? 'bg-background font-medium text-foreground shadow-xs'
                        : 'text-muted-foreground hover:text-foreground'
                    }`}
                  >
                    {t('yamlEditor.showAll')}
                  </button>
                </div>
              </div>
            </DialogDescription>
          </DialogHeader>

          <div className="min-h-0 flex-1 overflow-auto rounded-lg border border-zinc-800 bg-[#0b0d12] font-mono text-xs leading-6 text-zinc-100">
            {diffResult.added === 0 && diffResult.removed === 0 ? (
              <div className="p-6 text-center text-zinc-400">{t('yamlEditor.noChanges')}</div>
            ) : (
              <div className="min-w-max py-2">
                {displayRows.map((row, idx) =>
                  row.kind === 'fold' ? (
                    <div
                      key={`fold-${idx}`}
                      className="my-1 border-y border-zinc-800/80 bg-zinc-900/70 px-4 py-1 text-center text-[11px] text-zinc-500 select-none"
                    >
                      {t('yamlEditor.foldedLines', { count: row.count })}
                    </div>
                  ) : (
                    <div
                      key={`line-${idx}`}
                      className={`flex px-3 ${
                        row.line.type === 'add'
                          ? 'bg-emerald-500/15 text-emerald-200'
                          : row.line.type === 'remove'
                          ? 'bg-rose-500/15 text-rose-200'
                          : 'text-zinc-400'
                      }`}
                    >
                      <span className="w-10 shrink-0 select-none text-right text-zinc-500">
                        {row.line.oldLine ?? ''}
                      </span>
                      <span className="ml-2 w-10 shrink-0 select-none text-right text-zinc-500">
                        {row.line.newLine ?? ''}
                      </span>
                      <span className="mx-2.5 w-3 shrink-0 select-none font-bold">
                        {row.line.type === 'add' ? '+' : row.line.type === 'remove' ? '-' : ' '}
                      </span>
                      <span className="whitespace-pre">{row.line.text || ' '}</span>
                    </div>
                  ),
                )}
              </div>
            )}
          </div>

          <DialogFooter className="shrink-0">
            <Button variant="outline" disabled={saving} onClick={() => setDiffOpen(false)}>
              {t('common.actions.cancel')}
            </Button>
            <Button
              disabled={saving || (diffResult.added === 0 && diffResult.removed === 0)}
              onClick={() => void handleConfirmSave()}
            >
              <Save className="mr-1.5 h-3.5 w-3.5" />
              {saving ? t('yamlEditor.applying') : t('yamlEditor.confirmApply')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
