import { hasChineseSubtitleCoverage, type FilterableMediaItem } from './media-filter.ts';
import { cleanMediaPath, commonMediaPath, mediaOperationAnchor, mediaRelativePath } from './media-folder.ts';

export type MediaUnitItem = FilterableMediaItem & {
  id: string;
  media_id: string;
  path: string;
  root: string;
  directory: string;
  directory_path: string;
  kind: 'movie' | 'episode';
  series_key?: string;
  series_title?: string;
};

export type MediaSeriesUnit<T extends MediaUnitItem> = {
  type: 'series';
  key: string;
  title: string;
  root: string;
  directory: string;
  anchorPath: string;
  items: T[];
  visibleItems: T[];
  chinese: number;
  missing: number;
  manualOnly: number;
};

export type MediaMovieUnit<T extends MediaUnitItem> = {
  type: 'movie';
  key: string;
  root: string;
  directory: string;
  anchorPath: string;
  item: T;
};

export type MediaDisplayUnit<T extends MediaUnitItem> = MediaSeriesUnit<T> | MediaMovieUnit<T>;

// Build the stable movie/series structure without applying any UI filter.
// Filtering belongs to media-browser.ts and is projected onto this structure
// by selectMediaUnits(). This guarantees that the counter and rendered cards
// can never run through two different matching pipelines.
export function buildMediaUnits<T extends MediaUnitItem>(items: T[]): MediaDisplayUnit<T>[] {
  const series = new Map<string, T[]>();
  const units: MediaDisplayUnit<T>[] = [];
  for (const item of items) {
    if (item.kind === 'episode') {
      const identity = item.series_key || item.media_id ||
        mediaOperationAnchor(item.path, 'episode') + '|' + (item.series_title || item.title || item.name).toLowerCase();
      const key = cleanMediaPath(item.root) + '|' + identity;
      const episodes = series.get(key);
      if (episodes) episodes.push(item);
      else series.set(key, [item]);
    } else {
      const anchorPath = mediaOperationAnchor(item.path, 'movie');
      units.push({
        type: 'movie', key: 'video|' + (item.media_id || cleanMediaPath(item.path)), root: cleanMediaPath(item.root),
        directory: mediaRelativePath(item.root, anchorPath), anchorPath, item
      });
    }
  }

  for (const [key, episodes] of series) {
    const first = episodes[0];
    const root = cleanMediaPath(first.root);
    const anchorPath = commonMediaPath(
      episodes.map((item) => mediaOperationAnchor(item.path, 'episode')),
      root
    );
    units.push({
      type: 'series', key, title: first.series_title || first.title || first.name,
      root, directory: mediaRelativePath(root, anchorPath), anchorPath,
      items: episodes, visibleItems: episodes,
      chinese: episodes.filter(hasChineseSubtitleCoverage).length,
      missing: episodes.filter((item) => !hasChineseSubtitleCoverage(item)).length,
      manualOnly: episodes.filter((item) => item.manual_only).length
    });
  }

  return sortMediaUnits(units);
}

export function selectMediaUnits<T extends MediaUnitItem>(
  units: MediaDisplayUnit<T>[],
  selectedItems: T[]
): MediaDisplayUnit<T>[] {
  const selectedPaths = new Set(selectedItems.map((item) => item.path));
  const selected: MediaDisplayUnit<T>[] = [];
  for (const unit of units) {
    if (unit.type === 'movie') {
      if (selectedPaths.has(unit.item.path)) selected.push(unit);
      continue;
    }
    const visibleItems = unit.items.filter((item) => selectedPaths.has(item.path));
    if (!visibleItems.length) continue;
    selected.push({
      ...unit,
      visibleItems,
      chinese: visibleItems.filter(hasChineseSubtitleCoverage).length,
      missing: visibleItems.filter((item) => !hasChineseSubtitleCoverage(item)).length,
      manualOnly: visibleItems.filter((item) => item.manual_only).length
    });
  }
  return selected;
}

function sortMediaUnits<T extends MediaUnitItem>(units: MediaDisplayUnit<T>[]) {
  return units.sort((left, right) => {
    const directoryOrder = left.anchorPath.localeCompare(right.anchorPath, 'zh-CN', { numeric: true });
    if (directoryOrder) return directoryOrder;
    if (left.type !== right.type) return left.type === 'series' ? -1 : 1;
    const leftTitle = left.type === 'series' ? left.title : left.item.title || left.item.name;
    const rightTitle = right.type === 'series' ? right.title : right.item.title || right.item.name;
    return leftTitle.localeCompare(rightTitle, 'zh-CN', { numeric: true });
  });
}
