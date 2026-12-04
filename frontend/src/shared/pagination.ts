export const pageSizes = [10, 20, 50, 100] as const;

// Windowed page links avoid rendering one button per page for large lists.
export function pageWindow(total: number, requestedPage: number, requestedSize = 20) {
  const size = pageSizes.includes(requestedSize as typeof pageSizes[number]) ? requestedSize : 20;
  const pages = Math.max(1, Math.ceil(total / size));
  const page = Math.min(pages, Math.max(1, Number.isFinite(requestedPage) ? Math.floor(requestedPage) : 1));
  const start = (page - 1) * size;
  const numbers = pages <= 7 ? Array.from({length: pages}, (_, i) => i + 1) : [...new Set([1, pages, page - 1, page, page + 1, ...(page < 4 ? [2, 3, 4] : []), ...(page > pages - 3 ? [pages - 3, pages - 2, pages - 1] : [])])].filter(n => n >= 1 && n <= pages).sort((a, b) => a - b);
  const links: (number | '…')[] = [];
  numbers.forEach((n, i) => { if (i && n - numbers[i - 1] > 1) links.push('…'); links.push(n); });
  return { page, pages, from: total ? start + 1 : 0, to: Math.min(start + size, total), total, size, links };
}

export function paginateRows<T>(rows: T[], page: number, size = 20) {
  const window = pageWindow(rows.length, page, size);
  return { ...window, items: rows.slice((window.page - 1) * window.size, window.to) };
}
