import { Fragment, type ReactNode, useMemo, useRef, useState } from 'react';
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

/** 对 YAML 标量值做轻量语法着色（字符串、数字、布尔/空值、行尾注释）。 */
function highlightYamlValue(raw: string): ReactNode {
  if (!raw) return null;

  // 拆分非引号内的行尾注释
  let valuePart = raw;
  let commentPart = '';
  let inSingle = false;
  let inDouble = false;
  for (let i = 0; i < raw.length; i++) {
    const ch = raw[i];
    if (ch === "'" && !inDouble) inSingle = !inSingle;
    else if (ch === '"' && !inSingle && raw[i - 1] !== '\\') inDouble = !inDouble;
    else if (ch === '#' && !inSingle && !inDouble && (i === 0 || /\s/.test(raw[i - 1]))) {
      valuePart = raw.slice(0, i);
      commentPart = raw.slice(i);
      break;
    }
  }

  const trimmed = valuePart.trim();
  const leadingSpace = valuePart.slice(0, valuePart.length - valuePart.trimStart().length);
  const trailingSpace = valuePart.slice(valuePart.trimEnd().length);

  let valueClass = 'text-emerald-300/95';
  if (trimmed === '|' || trimmed === '>' || trimmed === '|-' || trimmed === '>-' || trimmed === '|+' || trimmed === '>+') {
    valueClass = 'text-fuchsia-400 font-semibold';
  } else if (/^(true|false|null|~)$/i.test(trimmed)) {
    valueClass = 'text-amber-400';
  } else if (/^-?(0|[1-9]\d*)(\.\d+)?([eE][+-]?\d+)?$/.test(trimmed)) {
    valueClass = 'text-violet-400';
  } else if (
    (trimmed.startsWith('"') && trimmed.endsWith('"')) ||
    (trimmed.startsWith("'") && trimmed.endsWith("'"))
  ) {
    valueClass = 'text-emerald-400';
  } else if (trimmed === '{}' || trimmed === '[]') {
    valueClass = 'text-zinc-400';
  }

  return (
    <>
      {leadingSpace}
      {trimmed && <span className={valueClass}>{trimmed}</span>}
      {trailingSpace}
      {commentPart && <span className="italic text-zinc-500">{commentPart}</span>}
    </>
  );
}

/** 单行 YAML 语法高亮（零依赖，兼容 Kubernetes 全量 Manifest）。 */
function highlightYamlLine(line: string): ReactNode {
  if (!line) return ' ';

  const trimmedStart = line.trimStart();
  const indent = line.slice(0, line.length - trimmedStart.length);

  // 整行注释
  if (trimmedStart.startsWith('#')) {
    return (
      <>
        {indent}
        <span className="italic text-zinc-500">{trimmedStart}</span>
      </>
    );
  }

  // 文档分隔符 --- / ...
  if (/^(---|\.\.\.)(\s.*)?$/.test(trimmedStart)) {
    return (
      <>
        {indent}
        <span className="font-semibold text-fuchsia-400">{trimmedStart}</span>
      </>
    );
  }

  // 列表项前缀 "- "
  let listDash = '';
  let rest = trimmedStart;
  if (rest.startsWith('- ') || rest === '-') {
    listDash = rest.slice(0, rest === '-' ? 1 : 2);
    rest = rest.slice(listDash.length);
  }

  // 匹配 key: value（允许带点/斜杠/横杠/引号的 K8s label/annotation key）
  const kvMatch = rest.match(/^("[^"]+"|'[^']+'|[^:#\s][^:#]*?)(:)(\s.*)?$/);
  if (kvMatch) {
    const [, keyPart, colon, valPart = ''] = kvMatch;
    return (
      <>
        {indent}
        {listDash && <span className="text-zinc-400">{listDash}</span>}
        <span className="text-sky-400">{keyPart}</span>
        <span className="text-zinc-500">{colon}</span>
        {highlightYamlValue(valPart)}
      </>
    );
  }

  return (
    <>
      {indent}
      {listDash && <span className="text-zinc-400">{listDash}</span>}
      {highlightYamlValue(rest)}
    </>
  );
}

/** 带行号同步滚动、YAML 语法高亮与 Tab 两空格缩进支持的深色 YAML 编辑器。 */
export function LineNumberedYamlEditor({
  value,
  onChange,
  readOnly = false,
  minHeight = 440,
  fillViewport = false,
}: {
  value: string;
  onChange?: (next: string) => void;
  readOnly?: boolean;
  minHeight?: number;
  fillViewport?: boolean;
}) {
  const gutterRef = useRef<HTMLDivElement | null>(null);
  const highlightRef = useRef<HTMLPreElement | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);

  const lines = useMemo(() => {
    if (!value) return [''];
    return value.replace(/\r\n/g, '\n').split('\n');
  }, [value]);

  const handleScroll = () => {
    const ta = textareaRef.current;
    if (!ta) return;
    if (gutterRef.current) {
      gutterRef.current.scrollTop = ta.scrollTop;
    }
    if (highlightRef.current) {
      highlightRef.current.scrollTop = ta.scrollTop;
      highlightRef.current.scrollLeft = ta.scrollLeft;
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

  const containerStyle = fillViewport
    ? { height: 'calc(100vh - 200px)', minHeight: `${Math.min(minHeight, 420)}px` }
    : { height: `${minHeight}px` };

  if (readOnly) {
    return (
      <div
        className="overflow-auto rounded-lg border border-zinc-800 bg-[#0b0d12] font-mono text-xs leading-6 text-zinc-100"
        style={containerStyle}
      >
        <div className="min-w-max py-3">
          {lines.map((line, idx) => (
            <div key={idx} className="flex px-3 hover:bg-zinc-900/60">
              <span className="mr-4 w-10 shrink-0 select-none text-right text-zinc-500">
                {idx + 1}
              </span>
              <span className="whitespace-pre">{highlightYamlLine(line)}</span>
            </div>
          ))}
        </div>
      </div>
    );
  }

  return (
    <div
      className="relative flex overflow-hidden rounded-lg border border-zinc-800 bg-[#0b0d12] font-mono text-xs leading-6 text-zinc-100 focus-within:ring-2 focus-within:ring-primary"
      style={containerStyle}
    >
      <div
        ref={gutterRef}
        aria-hidden="true"
        className="w-12 shrink-0 select-none overflow-hidden border-r border-zinc-800/80 bg-[#11141c] py-3 pr-2.5 text-right text-zinc-500"
      >
        {lines.map((_, idx) => (
          <div key={idx}>{idx + 1}</div>
        ))}
      </div>
      <div className="relative h-full min-w-0 flex-1 overflow-hidden">
        <pre
          ref={highlightRef}
          aria-hidden="true"
          className="pointer-events-none absolute inset-0 m-0 overflow-hidden whitespace-pre px-3 py-3 font-mono text-xs leading-6"
        >
          {lines.map((line, idx) => (
            <Fragment key={idx}>
              {highlightYamlLine(line)}
              {idx < lines.length - 1 ? '\n' : ''}
            </Fragment>
          ))}
        </pre>
        <textarea
          ref={textareaRef}
          value={value}
          onChange={(e) => onChange?.(e.target.value)}
          onScroll={handleScroll}
          onKeyDown={handleKeyDown}
          spellCheck={false}
          wrap="off"
          className="relative z-10 h-full w-full resize-none overflow-auto bg-transparent px-3 py-3 font-mono text-xs leading-6 text-transparent caret-zinc-100 selection:bg-sky-500/30 focus:outline-none"
        />
      </div>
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
        fillViewport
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
