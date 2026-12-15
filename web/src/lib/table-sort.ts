export interface TableSortState {
  key: string;
  dir: 'asc' | 'desc';
}

export interface ServerSortParams {
  sort_by?: string;
  sort_order?: 'asc' | 'desc';
}

export function toSortParams(sort: TableSortState | null): ServerSortParams {
  if (!sort) return {};
  return { sort_by: sort.key, sort_order: sort.dir };
}

export function sortRequestKey(sort: TableSortState | null): string {
  return sort ? `${sort.key}:${sort.dir}` : '';
}

export function compareTableSortValues(
  a: string | number | undefined | null,
  b: string | number | undefined | null,
): number {
  if (a === b) return 0;
  if (a === undefined || a === null) return -1;
  if (b === undefined || b === null) return 1;
  if (typeof a === 'number' && typeof b === 'number') {
    return a - b;
  }
  return String(a).localeCompare(String(b), undefined, { numeric: true, sensitivity: 'base' });
}
