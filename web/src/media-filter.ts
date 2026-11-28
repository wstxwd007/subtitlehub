import { discActionsBlocked } from './bluray.ts';
import { cleanMediaPath } from './media-folder.ts';

export type MediaStatusFilter = 'missing' | 'all' | 'chinese' | 'embedded' | 'subtitle' | 'manual' | 'ignored';

type FilterableSubtitle = { name: string };

export type FilterableMediaItem = {
  container_kind?: string;
  playlist_selection_status?: string;
  path: string;
  title: string;
  original_title?: string;
  name: string;
  relative_path: string;
  directory_path?: string;
  imdb_id?: string;
  tmdb_id?: string;
  subtitles: FilterableSubtitle[];
  has_subtitle: boolean;
  has_chinese_subtitle: boolean;
  manual_only: boolean;
  ignored?: boolean;
  has_embedded_chinese_subtitle?: boolean;
};

export type MediaScopeSummary = {
  total: number;
  withSubtitle: number;
  withChinese: number;
  withChineseCoverage: number;
  missingChinese: number;
  manualOnly: number;
  autoEligible: number;
  embeddedChinese: number;
  ignored: number;
};

export function hasChineseSubtitleCoverage(item: FilterableMediaItem) {
  return item.has_chinese_subtitle || Boolean(item.has_embedded_chinese_subtitle);
}

export function embeddedChineseCoverageKnown(enabled: boolean, error?: string) {
  return enabled && !Boolean(error?.trim());
}

export function mediaMatches(item: FilterableMediaItem, query: string, status: MediaStatusFilter) {
  if (status === 'ignored') {
    if (!item.ignored) return false;
  } else if (item.ignored) {
    return false;
  }
  if (status === 'missing' && hasChineseSubtitleCoverage(item)) return false;
  if (status === 'chinese' && !item.has_chinese_subtitle) return false;
  if (status === 'embedded' && !item.has_embedded_chinese_subtitle) return false;
  if (status === 'subtitle' && !item.has_subtitle) return false;
  if (status === 'manual' && !item.manual_only) return false;

  const keyword = query.trim().toLowerCase();
  if (!keyword) return true;
  return [
    item.title,
    item.original_title || '',
    item.name,
    item.relative_path,
    item.imdb_id || '',
    item.tmdb_id || '',
    ...item.subtitles.map((subtitle) => subtitle.name)
  ].some((value) => value.toLowerCase().includes(keyword));
}

export function filterMediaItems<T extends FilterableMediaItem>(items: T[], query: string, status: MediaStatusFilter): T[] {
  return items.filter((item) => mediaMatches(item, query, status));
}

export function scopeMediaItems<T extends FilterableMediaItem>(items: T[], folderPath: string, allDirectories: boolean): T[] {
  if (allDirectories || !folderPath.trim()) return items;
  const parent = cleanMediaPath(folderPath);
  return items.filter((item) => {
    const videoPath = cleanMediaPath(item.path);
    return videoPath === parent || videoPath.startsWith(parent + '/');
  });
}

export function summarizeMediaItems(items: FilterableMediaItem[]): MediaScopeSummary {
	const activeItems = items.filter((item) => !item.ignored);
  const withSubtitle = activeItems.filter((item) => item.has_subtitle).length;
  const withChinese = activeItems.filter((item) => item.has_chinese_subtitle).length;
	const withChineseCoverage = activeItems.filter(hasChineseSubtitleCoverage).length;
	const missingChinese = activeItems.filter((item) => !hasChineseSubtitleCoverage(item)).length;
  const manualOnly = activeItems.filter((item) => item.manual_only).length;
  return {
	total: activeItems.length,
    withSubtitle,
    withChinese,
	withChineseCoverage,
	missingChinese,
    manualOnly,
	autoEligible: activeItems.filter(item => !item.manual_only && !discActionsBlocked(item)).length,
	embeddedChinese: activeItems.filter((item) => item.has_embedded_chinese_subtitle).length,
	ignored: items.length - activeItems.length
  };
}
