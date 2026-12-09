import React, { useState } from 'react';
import { Check, Copy } from 'lucide-react';
import { cn } from '@/lib/utils';

type Block =
  | { type: 'heading'; level: number; text: string }
  | { type: 'code'; lang: string; code: string }
  | { type: 'table'; headers: string[]; rows: string[][] }
  | { type: 'blockquote'; lines: string[] }
  | { type: 'list'; ordered: boolean; items: string[] }
  | { type: 'hr' }
  | { type: 'paragraph'; text: string };

const HR_RE = /^(-{3,}|\*{3,}|_{3,})$/;
const splitRow = (line: string) => line.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map((c) => c.trim());
const isTableSep = (line: string) => line.includes('|') && splitRow(line).every((c) => /^:?-{2,}:?$/.test(c));

function parseBlocks(markdown: string): Block[] {
  const lines = markdown.replace(/\r\n/g, '\n').split('\n');
  const blocks: Block[] = [];
  let i = 0;

  const isBlockStart = (idx: number) => {
    const s = lines[idx].trim();
    return s === '' || /^```/.test(s) || /^#{1,6}\s+/.test(s) || HR_RE.test(s) || s.startsWith('>')
      || /^[-*+]\s+/.test(s) || /^\d+\.\s+/.test(s)
      || (s.includes('|') && idx + 1 < lines.length && isTableSep(lines[idx + 1]));
  };

  while (i < lines.length) {
    const line = lines[i], trimmed = line.trim();
    if (!trimmed) { i++; continue; }

    const fence = /^```([\w-]*)\s*$/.exec(trimmed);
    if (fence) {
      const codeLines: string[] = [];
      for (i++; i < lines.length && !/^```\s*$/.test(lines[i].trim()); i++) codeLines.push(lines[i]);
      if (i < lines.length) i++;
      blocks.push({ type: 'code', lang: fence[1] || '', code: codeLines.join('\n') });
      continue;
    }
    if (HR_RE.test(trimmed)) { blocks.push({ type: 'hr' }); i++; continue; }

    const heading = /^(#{1,6})\s+(.+)$/.exec(trimmed);
    if (heading) { blocks.push({ type: 'heading', level: heading[1].length, text: heading[2] }); i++; continue; }

    if (trimmed.includes('|') && i + 1 < lines.length && isTableSep(lines[i + 1])) {
      const headers = splitRow(trimmed), rows: string[][] = [];
      for (i += 2; i < lines.length && lines[i].trim() !== '' && lines[i].includes('|'); i++) rows.push(splitRow(lines[i]));
      blocks.push({ type: 'table', headers, rows });
      continue;
    }
    if (trimmed.startsWith('>')) {
      const ql: string[] = [];
      for (; i < lines.length && lines[i].trim().startsWith('>'); i++) ql.push(lines[i].trim().replace(/^>\s?/, ''));
      blocks.push({ type: 'blockquote', lines: ql });
      continue;
    }
    const ulMatch = /^[-*+]\s+/.test(trimmed), olMatch = !ulMatch && /^\d+\.\s+/.test(trimmed);
    if (ulMatch || olMatch) {
      const re = ulMatch ? /^\s*[-*+]\s+/ : /^\s*\d+\.\s+/;
      const items: string[] = [];
      for (; i < lines.length && re.test(lines[i]); i++) items.push(lines[i].replace(re, ''));
      blocks.push({ type: 'list', ordered: olMatch, items });
      continue;
    }

    const para: string[] = [line];
    for (i++; i < lines.length && !isBlockStart(i); i++) para.push(lines[i]);
    blocks.push({ type: 'paragraph', text: para.join('\n') });
  }
  return blocks;
}

function renderInline(text: string): React.ReactNode[] {
  const nodes: React.ReactNode[] = [];
  const tokenRe = /(`[^`\n]+`|\*\*[^*\n]+?\*\*|~~[^~\n]+?~~|\*[^*\n]+?\*|\[[^\]]+\]\([^)]+\))/g;
  let last = 0, keyIdx = 0, m: RegExpExecArray | null;

  while ((m = tokenRe.exec(text)) !== null) {
    if (m.index > last) nodes.push(text.slice(last, m.index));
    const tok = m[0], key = `inl-${keyIdx++}`;
    if (tok.startsWith('`') && tok.endsWith('`')) {
      nodes.push(<code key={key} className="rounded bg-muted px-1.5 py-0.5 font-mono text-[12px] text-foreground">{tok.slice(1, -1)}</code>);
    } else if (tok.startsWith('**') && tok.endsWith('**')) {
      nodes.push(<strong key={key} className="font-semibold text-foreground">{renderInline(tok.slice(2, -2))}</strong>);
    } else if (tok.startsWith('~~') && tok.endsWith('~~')) {
      nodes.push(<del key={key} className="text-muted-foreground">{tok.slice(2, -2)}</del>);
    } else if (tok.startsWith('*') && tok.endsWith('*')) {
      nodes.push(<em key={key}>{tok.slice(1, -1)}</em>);
    } else {
      const link = /^\[([^\]]+)\]\(([^)]+)\)$/.exec(tok);
      if (link) {
        const href = link[2].trim();
        const safeHref = /^(https?:\/\/|\/(?!\/)|#)/i.test(href) ? href : '#';
        const isExt = /^https?:\/\//i.test(safeHref);
        nodes.push(
          <a key={key} href={safeHref} target={isExt ? '_blank' : undefined} rel={isExt ? 'noopener noreferrer' : undefined} className="text-primary underline underline-offset-2 hover:opacity-80">
            {link[1]}
          </a>,
        );
      } else {
        nodes.push(tok);
      }
    }
    last = m.index + tok.length;
  }
  if (last < text.length) nodes.push(text.slice(last));
  return nodes;
}

function CodeBlock({ lang, code }: { lang: string; code: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <div className="my-2.5 overflow-hidden rounded-lg border bg-muted/40">
      <div className="flex items-center justify-between border-b bg-muted/60 px-3 py-1 text-[11px] text-muted-foreground">
        <span className="font-mono">{lang || 'code'}</span>
        <button
          type="button"
          onClick={() => void navigator.clipboard?.writeText(code).then(() => { setCopied(true); setTimeout(() => setCopied(false), 1500); })}
          className="inline-flex items-center gap-1 hover:text-foreground"
        >
          {copied ? <Check className="h-3 w-3 text-emerald-600" /> : <Copy className="h-3 w-3" />}
          <span>{copied ? 'Copied' : 'Copy'}</span>
        </button>
      </div>
      <pre className="overflow-x-auto p-3 font-mono text-[12px] leading-relaxed text-foreground"><code>{code}</code></pre>
    </div>
  );
}

export function AiMarkdown({ content, className }: { content: string; className?: string }) {
  return (
    <div className={cn('space-y-2.5 text-[13.5px] leading-6 text-foreground/95', className)}>
      {parseBlocks(content).map((b, idx) => {
        switch (b.type) {
          case 'heading':
            return (
              <div key={idx} className={b.level === 1 ? 'pt-1 text-base font-semibold tracking-tight' : b.level === 2 ? 'pt-1 text-[15px] font-semibold tracking-tight' : 'pt-0.5 text-[14px] font-semibold'}>
                {renderInline(b.text)}
              </div>
            );
          case 'code': return <CodeBlock key={idx} lang={b.lang} code={b.code} />;
          case 'hr': return <hr key={idx} className="my-3 border-border/70" />;
          case 'blockquote':
            return (
              <blockquote key={idx} className="space-y-1 rounded-r-md border-l-2 border-primary/50 bg-muted/30 px-3 py-2 text-[13px] text-muted-foreground">
                {b.lines.map((l, li) => <p key={li}>{renderInline(l)}</p>)}
              </blockquote>
            );
          case 'list': {
            const Tag = b.ordered ? 'ol' : 'ul';
            return (
              <Tag key={idx} className={cn('space-y-1 pl-5', b.ordered ? 'list-decimal' : 'list-disc')}>
                {b.items.map((item, ii) => <li key={ii} className="leading-6">{renderInline(item)}</li>)}
              </Tag>
            );
          }
          case 'table':
            return (
              <div key={idx} className="my-2.5 overflow-x-auto rounded-lg border">
                <table className="w-full border-collapse text-left text-[12.5px]">
                  <thead className="bg-muted/50 text-muted-foreground">
                    <tr>{b.headers.map((h, hi) => <th key={hi} className="whitespace-nowrap border-b px-3 py-2 font-medium">{renderInline(h)}</th>)}</tr>
                  </thead>
                  <tbody className="divide-y">
                    {b.rows.map((row, ri) => (
                      <tr key={ri} className="hover:bg-muted/20">
                        {b.headers.map((_, ci) => <td key={ci} className="px-3 py-2 align-top">{renderInline(row[ci] ?? '')}</td>)}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            );
          case 'paragraph':
            return <p key={idx} className="whitespace-pre-wrap break-words">{renderInline(b.text)}</p>;
        }
      })}
    </div>
  );
}
