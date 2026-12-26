export const PAGE_SIZES = [20, 50, 100] as const;
export type PageSize = typeof PAGE_SIZES[number];

export function parsePageSize(value: string | null): PageSize {
  return PAGE_SIZES.find(size => String(size) === value) ?? 20;
}

export function pageCount(total: number, size: number): number {
  return Math.max(1, Math.ceil(total / size));
}

export function clampPage(page: number, total: number, size: number): number {
  return Math.max(1, Math.min(page, pageCount(total, size)));
}

export function slicePage<T>(items: readonly T[], page: number, size: number): T[] {
  const safePage = clampPage(page, items.length, size);
  const start = (safePage - 1) * size;
  return items.slice(start, start + size);
}

export function visiblePageNumbers(page: number, count: number, limit: number): number[] {
  const first = Math.max(1, Math.min(page - Math.floor(limit / 2), count - limit + 1));
  return Array.from({ length: Math.min(count, limit) }, (_, index) => first + index);
}
