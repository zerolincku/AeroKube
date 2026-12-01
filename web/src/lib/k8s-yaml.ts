// Lightweight, zero-dependency YAML serializer and parser tailored for Kubernetes manifests.

type YamlPrimitive = string | number | boolean | null;
export type YamlValue = YamlPrimitive | YamlValue[] | { [key: string]: YamlValue };

const SPECIAL_SCALAR_RE =
  /^(true|false|yes|no|on|off|null|~|[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?|0x[0-9a-fA-F]+)$/i;

function needsQuotes(str: string): boolean {
  if (str === '') return true;
  if (SPECIAL_SCALAR_RE.test(str)) return true;
  if (/^\s|\s$/.test(str)) return true;
  if (/^[-?:,[\]{}#&*!|>'"%@`]/.test(str)) return true;
  if (str.includes(': ') || str.endsWith(':') || str.includes(' #') || str.includes('\t')) {
    return true;
  }
  return false;
}

function escapeDoubleQuoted(str: string): string {
  return str
    .replace(/\\/g, '\\\\')
    .replace(/"/g, '\\"')
    .replace(/\t/g, '\\t')
    .replace(/\r/g, '\\r');
}

function formatKey(key: string): string {
  if (/^[A-Za-z0-9_.-]+$/.test(key) && !SPECIAL_SCALAR_RE.test(key)) {
    return key;
  }
  return `"${escapeDoubleQuoted(key)}"`;
}

function formatScalar(val: YamlPrimitive): string {
  if (val === null || val === undefined) return 'null';
  if (typeof val === 'boolean' || typeof val === 'number') return String(val);
  if (needsQuotes(val)) {
    return `"${escapeDoubleQuoted(val)}"`;
  }
  return val;
}

function dumpNode(value: unknown, indent: number): string {
  const pad = ' '.repeat(indent);

  if (value === null || value === undefined) {
    return 'null';
  }
  if (typeof value === 'boolean' || typeof value === 'number') {
    return String(value);
  }
  if (typeof value === 'string') {
    if (value.includes('\n')) {
      const normalized = value.replace(/\r\n/g, '\n');
      const chomp = normalized.endsWith('\n') ? '|' : '|-';
      const lines = (normalized.endsWith('\n') ? normalized.slice(0, -1) : normalized).split('\n');
      const blockPad = ' '.repeat(indent + 2);
      return `${chomp}\n${lines.map((line) => (line === '' ? '' : `${blockPad}${line}`)).join('\n')}`;
    }
    return formatScalar(value);
  }
  if (Array.isArray(value)) {
    if (value.length === 0) return '[]';
    return value
      .map((item) => {
        if (item !== null && typeof item === 'object' && !Array.isArray(item)) {
          const entries = Object.entries(item as Record<string, unknown>).filter(
            ([, v]) => v !== undefined,
          );
          if (entries.length === 0) return `${pad}- {}`;
          const [firstKey, firstVal] = entries[0];
          const firstLine = formatEntry(firstKey, firstVal, indent + 2);
          const rest = entries
            .slice(1)
            .map(([k, v]) => `${' '.repeat(indent + 2)}${formatEntry(k, v, indent + 2)}`);
          return [`${pad}- ${firstLine}`, ...rest].join('\n');
        }
        if (Array.isArray(item)) {
          const nested = dumpNode(item, indent + 2);
          return `${pad}-\n${nested}`;
        }
        return `${pad}- ${dumpNode(item, indent + 2)}`;
      })
      .join('\n');
  }
  if (typeof value === 'object') {
    const entries = Object.entries(value as Record<string, unknown>).filter(
      ([, v]) => v !== undefined,
    );
    if (entries.length === 0) return '{}';
    return entries.map(([k, v]) => `${pad}${formatEntry(k, v, indent)}`).join('\n');
  }
  return String(value);
}

function formatEntry(key: string, val: unknown, indent: number): string {
  const k = formatKey(key);
  if (val === null || val === undefined) {
    return `${k}: null`;
  }
  if (typeof val === 'string' && val.includes('\n')) {
    return `${k}: ${dumpNode(val, indent)}`;
  }
  if (Array.isArray(val)) {
    if (val.length === 0) return `${k}: []`;
    return `${k}:\n${dumpNode(val, indent + 2)}`;
  }
  if (typeof val === 'object') {
    const entries = Object.entries(val as Record<string, unknown>).filter(
      ([, v]) => v !== undefined,
    );
    if (entries.length === 0) return `${k}: {}`;
    return `${k}:\n${dumpNode(val, indent + 2)}`;
  }
  return `${k}: ${dumpNode(val, indent)}`;
}

export function dumpYaml(value: Record<string, unknown>): string {
  return `${dumpNode(value, 0)}\n`;
}

// --- Parser ---

interface Line {
  num: number;
  indent: number;
  raw: string;
  content: string;
}

function isEscaped(text: string, idx: number): boolean {
  let backslashes = 0;
  for (let i = idx - 1; i >= 0 && text[i] === '\\'; i--) {
    backslashes++;
  }
  return backslashes % 2 === 1;
}

function stripInlineComment(text: string): string {
  let inSingle = false;
  let inDouble = false;
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (ch === "'" && !inDouble) {
      inSingle = !inSingle;
    } else if (ch === '"' && !inSingle && !isEscaped(text, i)) {
      inDouble = !inDouble;
    } else if (ch === '#' && !inSingle && !inDouble && (i === 0 || /\s/.test(text[i - 1]))) {
      return text.slice(0, i).trimEnd();
    }
  }
  return text.trimEnd();
}

function parseQuotedOrScalar(raw: string): YamlValue {
  const s = raw.trim();
  if (s === '' || s === 'null' || s === '~') return null;
  if (s === 'true') return true;
  if (s === 'false') return false;
  if (s === '{}') return {};
  if (s === '[]') return [];

  if (s.startsWith('"') && s.endsWith('"') && s.length >= 2) {
    return s.slice(1, -1).replace(/\\([nrt"\\])/g, (_, ch: string) => {
      switch (ch) {
        case 'n':
          return '\n';
        case 'r':
          return '\r';
        case 't':
          return '\t';
        case '"':
          return '"';
        case '\\':
          return '\\';
        default:
          return ch;
      }
    });
  }
  if (s.startsWith("'") && s.endsWith("'") && s.length >= 2) {
    return s.slice(1, -1).replace(/''/g, "'");
  }
  if (s.startsWith('[') && s.endsWith(']')) {
    const inner = s.slice(1, -1).trim();
    if (!inner) return [];
    return splitFlowItems(inner).map((item) => parseQuotedOrScalar(item));
  }
  if (s.startsWith('{') && s.endsWith('}')) {
    const inner = s.slice(1, -1).trim();
    if (!inner) return {};
    const out: Record<string, YamlValue> = {};
    for (const part of splitFlowItems(inner)) {
      const idx = findKeyColon(part);
      if (idx === -1) throw new Error(`Invalid inline mapping entry: ${part}`);
      const k = String(parseQuotedOrScalar(part.slice(0, idx)) ?? '');
      out[k] = parseQuotedOrScalar(part.slice(idx + 1));
    }
    return out;
  }
  if (/^[+-]?\d+$/.test(s)) {
    const n = Number(s);
    if (Number.isSafeInteger(n)) return n;
  }
  if (/^[+-]?\d+\.\d+$/.test(s)) {
    return Number(s);
  }
  return s;
}

function splitFlowItems(text: string): string[] {
  const items: string[] = [];
  let current = '';
  let inSingle = false;
  let inDouble = false;
  let depth = 0;
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (ch === "'" && !inDouble) inSingle = !inSingle;
    else if (ch === '"' && !inSingle && !isEscaped(text, i)) inDouble = !inDouble;
    else if (!inSingle && !inDouble) {
      if (ch === '[' || ch === '{') depth++;
      else if (ch === ']' || ch === '}') depth--;
      else if (ch === ',' && depth === 0) {
        items.push(current.trim());
        current = '';
        continue;
      }
    }
    current += ch;
  }
  if (current.trim() !== '') items.push(current.trim());
  return items;
}

function findKeyColon(line: string): number {
  let inSingle = false;
  let inDouble = false;
  for (let i = 0; i < line.length; i++) {
    const ch = line[i];
    if (ch === "'" && !inDouble) inSingle = !inSingle;
    else if (ch === '"' && !inSingle && !isEscaped(line, i)) inDouble = !inDouble;
    else if (!inSingle && !inDouble && ch === ':') {
      if (i === line.length - 1 || /\s/.test(line[i + 1])) {
        return i;
      }
    }
  }
  return -1;
}

function preprocessLines(text: string): { lines: Line[]; rawLines: string[] } {
  const rawLines = text.replace(/\r\n/g, '\n').split('\n');
  const lines: Line[] = [];
  for (let i = 0; i < rawLines.length; i++) {
    const raw = rawLines[i];
    const trimmed = raw.trim();
    if (trimmed === '' || trimmed.startsWith('#') || trimmed === '---' || trimmed === '...') {
      continue;
    }
    const indent = raw.length - raw.trimStart().length;
    if (raw.slice(0, indent).includes('\t')) {
      throw new Error(`Line ${i + 1}: tabs are not allowed for indentation in YAML`);
    }
    lines.push({
      num: i + 1,
      indent,
      raw,
      content: raw.slice(indent),
    });
  }
  return { lines, rawLines };
}

class YamlParser {
  private lines: Line[];
  private rawLines: string[];
  private pos = 0;

  constructor(text: string) {
    const pre = preprocessLines(text);
    this.lines = pre.lines;
    this.rawLines = pre.rawLines;
  }

  parse(): YamlValue {
    if (this.lines.length === 0) return {};
    return this.parseBlock(this.lines[0].indent);
  }

  private parseBlock(minIndent: number): YamlValue {
    const cur = this.lines[this.pos];
    if (!cur || cur.indent < minIndent) return null;
    if (cur.content === '-' || cur.content.startsWith('- ')) {
      return this.parseSequence(cur.indent);
    }
    return this.parseMapping(cur.indent);
  }

  private parseBlockScalar(parentIndent: number, startRawLineIndex: number, header: string): string {
    const folded = header.startsWith('>');
    const keepNewline = header.includes('+');
    const stripNewline = header.includes('-');

    let blockIndent = -1;
    const collected: string[] = [];
    let rawIdx = startRawLineIndex + 1;

    while (rawIdx < this.rawLines.length) {
      const raw = this.rawLines[rawIdx];
      if (raw.trim() === '') {
        collected.push('');
        rawIdx++;
        continue;
      }
      const ind = raw.length - raw.trimStart().length;
      if (ind <= parentIndent) break;
      if (blockIndent === -1) blockIndent = ind;
      collected.push(raw.slice(Math.min(blockIndent, ind)));
      rawIdx++;
    }

    // Advance this.pos past all non-empty lines consumed by the block scalar
    while (this.pos < this.lines.length && this.lines[this.pos].num <= rawIdx) {
      this.pos++;
    }

    while (!keepNewline && collected.length > 0 && collected[collected.length - 1] === '') {
      collected.pop();
    }

    const joined = folded ? collected.join(' ') : collected.join('\n');
    if (stripNewline) return joined;
    return joined === '' ? '' : `${joined}\n`;
  }

  private parseSequence(seqIndent: number): YamlValue[] {
    const result: YamlValue[] = [];
    while (this.pos < this.lines.length) {
      const line = this.lines[this.pos];
      if (line.indent < seqIndent) break;
      if (line.indent > seqIndent) {
        throw new Error(`Line ${line.num}: unexpected indentation in sequence`);
      }
      if (!(line.content === '-' || line.content.startsWith('- '))) break;

      const afterDash = line.content.length > 1 ? line.content.slice(2) : '';
      const trimmedAfter = stripInlineComment(afterDash).trim();
      const dashLineNum = line.num;
      this.pos++;

      if (trimmedAfter === '') {
        if (this.pos < this.lines.length && this.lines[this.pos].indent > seqIndent) {
          result.push(this.parseBlock(this.lines[this.pos].indent));
        } else {
          result.push(null);
        }
        continue;
      }

      if (trimmedAfter === '|' || trimmedAfter === '|-' || trimmedAfter === '|+' || trimmedAfter === '>' || trimmedAfter === '>-') {
        result.push(this.parseBlockScalar(seqIndent, dashLineNum - 1, trimmedAfter));
        continue;
      }

      const colonIdx = findKeyColon(trimmedAfter);
      if (colonIdx !== -1) {
        // Inline mapping inside sequence item
        const itemIndent = seqIndent + 2;
        const obj: Record<string, YamlValue> = {};
        const keyRaw = trimmedAfter.slice(0, colonIdx).trim();
        const key = String(parseQuotedOrScalar(keyRaw) ?? '');
        const valRaw = trimmedAfter.slice(colonIdx + 1).trim();

        if (valRaw === '|' || valRaw === '|-' || valRaw === '|+' || valRaw === '>' || valRaw === '>-') {
          obj[key] = this.parseBlockScalar(itemIndent, dashLineNum - 1, valRaw);
        } else if (valRaw === '') {
          if (this.pos < this.lines.length && this.lines[this.pos].indent > itemIndent) {
            obj[key] = this.parseBlock(this.lines[this.pos].indent);
          } else {
            obj[key] = null;
          }
        } else {
          obj[key] = parseQuotedOrScalar(valRaw);
        }

        if (this.pos < this.lines.length && this.lines[this.pos].indent >= itemIndent) {
          const rest = this.parseMapping(itemIndent);
          Object.assign(obj, rest);
        }
        result.push(obj);
        continue;
      }

      result.push(parseQuotedOrScalar(trimmedAfter));
    }
    return result;
  }

  private parseMapping(mapIndent: number): Record<string, YamlValue> {
    const obj: Record<string, YamlValue> = {};
    while (this.pos < this.lines.length) {
      const line = this.lines[this.pos];
      if (line.indent < mapIndent) break;
      if (line.indent > mapIndent) {
        throw new Error(`Line ${line.num}: unexpected indentation`);
      }
      if (line.content === '-' || line.content.startsWith('- ')) break;

      const colonIdx = findKeyColon(line.content);
      if (colonIdx === -1) {
        throw new Error(`Line ${line.num}: expected "key: value" mapping`);
      }

      const keyRaw = line.content.slice(0, colonIdx).trim();
      const key = String(parseQuotedOrScalar(keyRaw) ?? '');
      const valRaw = stripInlineComment(line.content.slice(colonIdx + 1)).trim();
      const curLineNum = line.num;
      this.pos++;

      if (valRaw === '|' || valRaw === '|-' || valRaw === '|+' || valRaw === '>' || valRaw === '>-') {
        obj[key] = this.parseBlockScalar(mapIndent, curLineNum - 1, valRaw);
      } else if (valRaw === '') {
        if (this.pos < this.lines.length && this.lines[this.pos].indent > mapIndent) {
          obj[key] = this.parseBlock(this.lines[this.pos].indent);
        } else {
          obj[key] = null;
        }
      } else {
        obj[key] = parseQuotedOrScalar(valRaw);
      }
    }
    return obj;
  }
}

export function parseYaml(text: string): Record<string, unknown> {
  const parser = new YamlParser(text);
  const parsed = parser.parse();
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    throw new Error('YAML root must be a mapping object');
  }
  return parsed as Record<string, unknown>;
}
