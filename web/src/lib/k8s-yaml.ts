type YamlPrimitive = string | number | boolean | null;
export type YamlValue = YamlPrimitive | YamlValue[] | { [key: string]: YamlValue };

const SPECIAL_SCALAR_RE = /^(true|false|yes|no|on|off|null|~|[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?|0x[0-9a-fA-F]+)$/i;
const BLOCK_HEADER_RE = /^[|>][-+]?$/;

const needsQuotes = (s: string) =>
  s === '' || SPECIAL_SCALAR_RE.test(s) || /^\s|\s$/.test(s) || /^[-?:,[\]{}#&*!|>'"%@`]/.test(s) ||
  s.includes(': ') || s.endsWith(':') || s.includes(' #') || s.includes('\t');

const escDQ = (s: string) => s.replace(/\\/g, '\\\\').replace(/"/g, '\\"').replace(/\t/g, '\\t').replace(/\r/g, '\\r');
const fmtKey = (k: string) => (/^[A-Za-z0-9_.-]+$/.test(k) && !SPECIAL_SCALAR_RE.test(k) ? k : `"${escDQ(k)}"`);
const fmtScalar = (v: YamlPrimitive) => v === null || v === undefined ? 'null' : typeof v !== 'string' ? String(v) : needsQuotes(v) ? `"${escDQ(v)}"` : v;

function dumpNode(value: unknown, indent: number): string {
  const pad = ' '.repeat(indent);
  if (value === null || value === undefined) return 'null';
  if (typeof value === 'boolean' || typeof value === 'number') return String(value);
  if (typeof value === 'string') {
    if (!value.includes('\n')) return fmtScalar(value);
    const norm = value.replace(/\r\n/g, '\n'), trail = norm.endsWith('\n');
    const lines = (trail ? norm.slice(0, -1) : norm).split('\n'), bPad = ' '.repeat(indent + 2);
    return `${trail ? '|' : '|-'}\n${lines.map((l) => (l === '' ? '' : `${bPad}${l}`)).join('\n')}`;
  }
  if (Array.isArray(value)) {
    if (!value.length) return '[]';
    return value.map((item) => {
      if (item !== null && typeof item === 'object' && !Array.isArray(item)) {
        const entries = Object.entries(item as Record<string, unknown>).filter(([, v]) => v !== undefined);
        if (!entries.length) return `${pad}- {}`;
        const [[k0, v0], ...rest] = entries;
        return [`${pad}- ${fmtEntry(k0, v0, indent + 2)}`, ...rest.map(([k, v]) => `${' '.repeat(indent + 2)}${fmtEntry(k, v, indent + 2)}`)].join('\n');
      }
      return Array.isArray(item) ? `${pad}-\n${dumpNode(item, indent + 2)}` : `${pad}- ${dumpNode(item, indent + 2)}`;
    }).join('\n');
  }
  if (typeof value === 'object') {
    const entries = Object.entries(value as Record<string, unknown>).filter(([, v]) => v !== undefined);
    return entries.length ? entries.map(([k, v]) => `${pad}${fmtEntry(k, v, indent)}`).join('\n') : '{}';
  }
  return String(value);
}

function fmtEntry(key: string, val: unknown, indent: number): string {
  const k = fmtKey(key);
  if (val === null || val === undefined) return `${k}: null`;
  if (typeof val === 'string' && val.includes('\n')) return `${k}: ${dumpNode(val, indent)}`;
  if (Array.isArray(val)) return val.length ? `${k}:\n${dumpNode(val, indent + 2)}` : `${k}: []`;
  if (typeof val === 'object') {
    const entries = Object.entries(val as Record<string, unknown>).filter(([, v]) => v !== undefined);
    return entries.length ? `${k}:\n${dumpNode(val, indent + 2)}` : `${k}: {}`;
  }
  return `${k}: ${dumpNode(val, indent)}`;
}

export const dumpYaml = (value: Record<string, unknown>): string => `${dumpNode(value, 0)}\n`;

interface Line { num: number; indent: number; raw: string; content: string; }

function isEscaped(text: string, idx: number): boolean {
  let n = 0;
  for (let i = idx - 1; i >= 0 && text[i] === '\\'; i--) n++;
  return n % 2 === 1;
}

function stripInlineComment(text: string): string {
  let s = false, d = false;
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (ch === "'" && !d) s = !s;
    else if (ch === '"' && !s && !isEscaped(text, i)) d = !d;
    else if (ch === '#' && !s && !d && (i === 0 || /\s/.test(text[i - 1]))) return text.slice(0, i).trimEnd();
  }
  return text.trimEnd();
}

function splitFlowItems(text: string): string[] {
  const items: string[] = [];
  let cur = '', s = false, d = false, depth = 0;
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (ch === "'" && !d) s = !s;
    else if (ch === '"' && !s && !isEscaped(text, i)) d = !d;
    else if (!s && !d) {
      if (ch === '[' || ch === '{') depth++;
      else if (ch === ']' || ch === '}') depth--;
      else if (ch === ',' && depth === 0) { items.push(cur.trim()); cur = ''; continue; }
    }
    cur += ch;
  }
  if (cur.trim()) items.push(cur.trim());
  return items;
}

function findKeyColon(line: string): number {
  let s = false, d = false;
  for (let i = 0; i < line.length; i++) {
    const ch = line[i];
    if (ch === "'" && !d) s = !s;
    else if (ch === '"' && !s && !isEscaped(line, i)) d = !d;
    else if (!s && !d && ch === ':' && (i === line.length - 1 || /\s/.test(line[i + 1]))) return i;
  }
  return -1;
}

const ESC_MAP: Record<string, string> = { n: '\n', r: '\r', t: '\t', '"': '"', '\\': '\\' };

function parseScalar(raw: string): YamlValue {
  const s = raw.trim();
  if (!s || s === 'null' || s === '~') return null;
  if (s === 'true') return true;
  if (s === 'false') return false;
  if (s === '{}') return {};
  if (s === '[]') return [];
  if (s.startsWith('"') && s.endsWith('"') && s.length >= 2) return s.slice(1, -1).replace(/\\([nrt"\\])/g, (_, c: string) => ESC_MAP[c] ?? c);
  if (s.startsWith("'") && s.endsWith("'") && s.length >= 2) return s.slice(1, -1).replace(/''/g, "'");
  if (s.startsWith('[') && s.endsWith(']')) { const inner = s.slice(1, -1).trim(); return inner ? splitFlowItems(inner).map(parseScalar) : []; }
  if (s.startsWith('{') && s.endsWith('}')) {
    const inner = s.slice(1, -1).trim(), out: Record<string, YamlValue> = {};
    if (!inner) return out;
    for (const part of splitFlowItems(inner)) {
      const idx = findKeyColon(part);
      if (idx === -1) throw new Error(`Invalid inline mapping entry: ${part}`);
      out[String(parseScalar(part.slice(0, idx)) ?? '')] = parseScalar(part.slice(idx + 1));
    }
    return out;
  }
  if (/^[+-]?\d+$/.test(s)) { const n = Number(s); if (Number.isSafeInteger(n)) return n; }
  if (/^[+-]?\d+\.\d+$/.test(s)) return Number(s);
  return s;
}

class YamlParser {
  private lines: Line[] = [];
  private rawLines: string[];
  private pos = 0;

  constructor(text: string) {
    this.rawLines = text.replace(/\r\n/g, '\n').split('\n');
    this.rawLines.forEach((raw, i) => {
      const t = raw.trim();
      if (!t || t.startsWith('#') || t === '---' || t === '...') return;
      const indent = raw.length - raw.trimStart().length;
      if (raw.slice(0, indent).includes('\t')) throw new Error(`Line ${i + 1}: tabs are not allowed for indentation in YAML`);
      this.lines.push({ num: i + 1, indent, raw, content: raw.slice(indent) });
    });
  }

  parse(): YamlValue { return this.lines.length ? this.parseBlock(this.lines[0].indent) : {}; }

  private parseBlock(minIndent: number): YamlValue {
    const cur = this.lines[this.pos];
    if (!cur || cur.indent < minIndent) return null;
    return cur.content === '-' || cur.content.startsWith('- ') ? this.parseSequence(cur.indent) : this.parseMapping(cur.indent);
  }

  private parseValue(valRaw: string, parentIndent: number, lineNum: number): YamlValue {
    if (BLOCK_HEADER_RE.test(valRaw)) return this.parseBlockScalar(parentIndent, lineNum - 1, valRaw);
    if (!valRaw) return this.pos < this.lines.length && this.lines[this.pos].indent > parentIndent ? this.parseBlock(this.lines[this.pos].indent) : null;
    return parseScalar(valRaw);
  }

  private parseBlockScalar(parentIndent: number, startIdx: number, header: string): string {
    const folded = header.startsWith('>'), keep = header.includes('+'), strip = header.includes('-');
    let blockIndent = -1, rawIdx = startIdx + 1;
    const collected: string[] = [];
    while (rawIdx < this.rawLines.length) {
      const raw = this.rawLines[rawIdx];
      if (!raw.trim()) { collected.push(''); rawIdx++; continue; }
      const ind = raw.length - raw.trimStart().length;
      if (ind <= parentIndent) break;
      if (blockIndent === -1) blockIndent = ind;
      collected.push(raw.slice(Math.min(blockIndent, ind)));
      rawIdx++;
    }
    while (this.pos < this.lines.length && this.lines[this.pos].num <= rawIdx) this.pos++;
    while (!keep && collected.length && collected[collected.length - 1] === '') collected.pop();
    const joined = collected.join(folded ? ' ' : '\n');
    return strip || !joined ? joined : `${joined}\n`;
  }

  private parseSequence(seqIndent: number): YamlValue[] {
    const res: YamlValue[] = [];
    while (this.pos < this.lines.length) {
      const line = this.lines[this.pos];
      if (line.indent < seqIndent) break;
      if (line.indent > seqIndent) throw new Error(`Line ${line.num}: unexpected indentation in sequence`);
      if (!(line.content === '-' || line.content.startsWith('- '))) break;
      const after = stripInlineComment(line.content.length > 1 ? line.content.slice(2) : '').trim();
      this.pos++;
      if (!after || BLOCK_HEADER_RE.test(after)) { res.push(this.parseValue(after, seqIndent, line.num)); continue; }
      const colonIdx = findKeyColon(after);
      if (colonIdx !== -1) {
        const itemIndent = seqIndent + 2, key = String(parseScalar(after.slice(0, colonIdx)) ?? '');
        const obj: Record<string, YamlValue> = { [key]: this.parseValue(after.slice(colonIdx + 1).trim(), itemIndent, line.num) };
        if (this.pos < this.lines.length && this.lines[this.pos].indent >= itemIndent) Object.assign(obj, this.parseMapping(itemIndent));
        res.push(obj);
      } else res.push(parseScalar(after));
    }
    return res;
  }

  private parseMapping(mapIndent: number): Record<string, YamlValue> {
    const obj: Record<string, YamlValue> = {};
    while (this.pos < this.lines.length) {
      const line = this.lines[this.pos];
      if (line.indent < mapIndent) break;
      if (line.indent > mapIndent) throw new Error(`Line ${line.num}: unexpected indentation`);
      if (line.content === '-' || line.content.startsWith('- ')) break;
      const colonIdx = findKeyColon(line.content);
      if (colonIdx === -1) throw new Error(`Line ${line.num}: expected "key: value" mapping`);
      const key = String(parseScalar(line.content.slice(0, colonIdx)) ?? '');
      const valRaw = stripInlineComment(line.content.slice(colonIdx + 1)).trim();
      this.pos++;
      obj[key] = this.parseValue(valRaw, mapIndent, line.num);
    }
    return obj;
  }
}

export function parseYaml(text: string): Record<string, unknown> {
  const parsed = new YamlParser(text).parse();
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) throw new Error('YAML root must be a mapping object');
  return parsed as Record<string, unknown>;
}
