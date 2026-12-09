export interface DiffLine { type: 'equal' | 'add' | 'remove'; oldLine?: number; newLine?: number; text: string; }
export type DisplayDiffRow = { kind: 'line'; line: DiffLine } | { kind: 'fold'; count: number };

export function computeLineDiff(before: string, after: string): { lines: DiffLine[]; added: number; removed: number } {
  const a = before.replace(/\r\n/g, '\n').split('\n');
  const b = after.replace(/\r\n/g, '\n').split('\n');

  let prefix = 0;
  const minLen = Math.min(a.length, b.length);
  while (prefix < minLen && a[prefix] === b[prefix]) prefix++;
  let suffix = 0;
  while (suffix < a.length - prefix && suffix < b.length - prefix && a[a.length - 1 - suffix] === b[b.length - 1 - suffix]) suffix++;

  const lines: DiffLine[] = [];
  for (let i = 0; i < prefix; i++) lines.push({ type: 'equal', oldLine: i + 1, newLine: i + 1, text: a[i] });

  const midA = a.slice(prefix, a.length - suffix), midB = b.slice(prefix, b.length - suffix);
  const n = midA.length, m = midB.length;
  let added = 0, removed = 0;

  if (n === 0) {
    midB.forEach((text, j) => { lines.push({ type: 'add', newLine: prefix + j + 1, text }); added++; });
  } else if (m === 0) {
    midA.forEach((text, i) => { lines.push({ type: 'remove', oldLine: prefix + i + 1, text }); removed++; });
  } else {
    const maxD = Math.min(n + m, 1500), offset = maxD;
    const v = new Int32Array(2 * maxD + 1), trace: Int32Array[] = [];
    let foundD = -1;
    for (let d = 0; d <= maxD; d++) {
      trace.push(v.slice());
      for (let k = -d; k <= d; k += 2) {
        let x = k === -d || (k !== d && v[k - 1 + offset] < v[k + 1 + offset]) ? v[k + 1 + offset] : v[k - 1 + offset] + 1;
        let y = x - k;
        while (x < n && y < m && midA[x] === midB[y]) { x++; y++; }
        v[k + offset] = x;
        if (x >= n && y >= m) { foundD = d; break; }
      }
      if (foundD !== -1) break;
    }

    if (foundD === -1) {
      midA.forEach((text, i) => { lines.push({ type: 'remove', oldLine: prefix + i + 1, text }); removed++; });
      midB.forEach((text, j) => { lines.push({ type: 'add', newLine: prefix + j + 1, text }); added++; });
    } else {
      const midLines: DiffLine[] = [];
      let x = n, y = m;
      for (let d = foundD; d > 0; d--) {
        const prevV = trace[d], k = x - y;
        const prevK = k === -d || (k !== d && prevV[k - 1 + offset] < prevV[k + 1 + offset]) ? k + 1 : k - 1;
        const prevX = prevV[prevK + offset], prevY = prevX - prevK;
        while (x > prevX && y > prevY) { midLines.push({ type: 'equal', oldLine: prefix + x, newLine: prefix + y, text: midA[x - 1] }); x--; y--; }
        if (x === prevX) { midLines.push({ type: 'add', newLine: prefix + y, text: midB[y - 1] }); added++; y--; }
        else { midLines.push({ type: 'remove', oldLine: prefix + x, text: midA[x - 1] }); removed++; x--; }
      }
      while (x > 0 && y > 0) { midLines.push({ type: 'equal', oldLine: prefix + x, newLine: prefix + y, text: midA[x - 1] }); x--; y--; }
      lines.push(...midLines.reverse());
    }
  }

  for (let i = 0; i < suffix; i++) {
    const oi = a.length - suffix + i, ni = b.length - suffix + i;
    lines.push({ type: 'equal', oldLine: oi + 1, newLine: ni + 1, text: a[oi] });
  }
  return { lines, added, removed };
}

export function buildDisplayDiffRows(lines: DiffLine[], changesOnly: boolean, context = 3): DisplayDiffRow[] {
  if (!changesOnly) return lines.map((line) => ({ kind: 'line', line }));
  const keep = new Uint8Array(lines.length);
  lines.forEach((l, i) => {
    if (l.type !== 'equal') for (let j = Math.max(0, i - context); j <= Math.min(lines.length - 1, i + context); j++) keep[j] = 1;
  });
  const rows: DisplayDiffRow[] = [];
  let hidden = 0;
  lines.forEach((line, i) => {
    if (keep[i]) {
      if (hidden > 0) { rows.push({ kind: 'fold', count: hidden }); hidden = 0; }
      rows.push({ kind: 'line', line });
    } else hidden++;
  });
  if (hidden > 0) rows.push({ kind: 'fold', count: hidden });
  return rows;
}
