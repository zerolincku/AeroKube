export interface DiffLine {
  type: 'equal' | 'add' | 'remove';
  oldLine?: number;
  newLine?: number;
  text: string;
}

export type DisplayDiffRow =
  | { kind: 'line'; line: DiffLine }
  | { kind: 'fold'; count: number };

/**
 * 计算两段 YAML 文本的精确行级最小 Diff：
 * 1. 先裁剪公共前后缀（绝大多数小改动裁剪后仅剩数行）；
 * 2. 对差异区间使用 Myers O((N+M)·D) 算法求最短编辑脚本，数千行 YAML 也能毫秒级精确对齐。
 */
export function computeLineDiff(before: string, after: string): {
  lines: DiffLine[];
  added: number;
  removed: number;
} {
  const a = before.replace(/\r\n/g, '\n').split('\n');
  const b = after.replace(/\r\n/g, '\n').split('\n');

  let prefix = 0;
  const minLen = Math.min(a.length, b.length);
  while (prefix < minLen && a[prefix] === b[prefix]) {
    prefix += 1;
  }

  let suffix = 0;
  while (
    suffix < a.length - prefix &&
    suffix < b.length - prefix &&
    a[a.length - 1 - suffix] === b[b.length - 1 - suffix]
  ) {
    suffix += 1;
  }

  const lines: DiffLine[] = [];
  for (let i = 0; i < prefix; i += 1) {
    lines.push({ type: 'equal', oldLine: i + 1, newLine: i + 1, text: a[i] });
  }

  const midA = a.slice(prefix, a.length - suffix);
  const midB = b.slice(prefix, b.length - suffix);
  const n = midA.length;
  const m = midB.length;
  let added = 0;
  let removed = 0;

  if (n === 0) {
    for (let j = 0; j < m; j += 1) {
      lines.push({ type: 'add', newLine: prefix + j + 1, text: midB[j] });
      added += 1;
    }
  } else if (m === 0) {
    for (let i = 0; i < n; i += 1) {
      lines.push({ type: 'remove', oldLine: prefix + i + 1, text: midA[i] });
      removed += 1;
    }
  } else {
    const MAX_DIFF_D = 1500;
    const maxD = Math.min(n + m, MAX_DIFF_D);
    const offset = maxD;
    const v = new Int32Array(2 * maxD + 1);
    const trace: Int32Array[] = [];

    let foundD = -1;
    for (let d = 0; d <= maxD; d += 1) {
      trace.push(v.slice());
      for (let k = -d; k <= d; k += 2) {
        let x: number;
        if (k === -d || (k !== d && v[k - 1 + offset] < v[k + 1 + offset])) {
          x = v[k + 1 + offset];
        } else {
          x = v[k - 1 + offset] + 1;
        }
        let y = x - k;
        while (x < n && y < m && midA[x] === midB[y]) {
          x += 1;
          y += 1;
        }
        v[k + offset] = x;
        if (x >= n && y >= m) {
          foundD = d;
          break;
        }
      }
      if (foundD !== -1) break;
    }

    if (foundD === -1) {
      for (let i = 0; i < n; i += 1) {
        lines.push({ type: 'remove', oldLine: prefix + i + 1, text: midA[i] });
        removed += 1;
      }
      for (let j = 0; j < m; j += 1) {
        lines.push({ type: 'add', newLine: prefix + j + 1, text: midB[j] });
        added += 1;
      }
    } else {
      const midLines: DiffLine[] = [];
      let x = n;
      let y = m;
      for (let d = foundD; d > 0; d -= 1) {
        const prevV = trace[d];
        const k = x - y;
        let prevK: number;
        if (k === -d || (k !== d && prevV[k - 1 + offset] < prevV[k + 1 + offset])) {
          prevK = k + 1;
        } else {
          prevK = k - 1;
        }
        const prevX = prevV[prevK + offset];
        const prevY = prevX - prevK;

        while (x > prevX && y > prevY) {
          midLines.push({
            type: 'equal',
            oldLine: prefix + x,
            newLine: prefix + y,
            text: midA[x - 1],
          });
          x -= 1;
          y -= 1;
        }

        if (x === prevX) {
          midLines.push({
            type: 'add',
            newLine: prefix + y,
            text: midB[y - 1],
          });
          added += 1;
          y -= 1;
        } else {
          midLines.push({
            type: 'remove',
            oldLine: prefix + x,
            text: midA[x - 1],
          });
          removed += 1;
          x -= 1;
        }
      }
      while (x > 0 && y > 0) {
        midLines.push({
          type: 'equal',
          oldLine: prefix + x,
          newLine: prefix + y,
          text: midA[x - 1],
        });
        x -= 1;
        y -= 1;
      }
      midLines.reverse();
      lines.push(...midLines);
    }
  }

  for (let i = 0; i < suffix; i += 1) {
    const oldIdx = a.length - suffix + i;
    const newIdx = b.length - suffix + i;
    lines.push({
      type: 'equal',
      oldLine: oldIdx + 1,
      newLine: newIdx + 1,
      text: a[oldIdx],
    });
  }

  return { lines, added, removed };
}

export function buildDisplayDiffRows(
  lines: DiffLine[],
  changesOnly: boolean,
  context = 3,
): DisplayDiffRow[] {
  if (!changesOnly) {
    return lines.map((line) => ({ kind: 'line', line }));
  }
  const keep = new Uint8Array(lines.length);
  for (let i = 0; i < lines.length; i += 1) {
    if (lines[i].type !== 'equal') {
      const start = Math.max(0, i - context);
      const end = Math.min(lines.length - 1, i + context);
      for (let j = start; j <= end; j += 1) {
        keep[j] = 1;
      }
    }
  }
  const rows: DisplayDiffRow[] = [];
  let hidden = 0;
  for (let i = 0; i < lines.length; i += 1) {
    if (keep[i]) {
      if (hidden > 0) {
        rows.push({ kind: 'fold', count: hidden });
        hidden = 0;
      }
      rows.push({ kind: 'line', line: lines[i] });
    } else {
      hidden += 1;
    }
  }
  if (hidden > 0) {
    rows.push({ kind: 'fold', count: hidden });
  }
  return rows;
}
