import { meetsGrade, minimumGrade, normalizedGrade, type MatchGrade, type CandidateGrade } from './search-results.ts';
export type SubtitleInventoryFilter = 'all' | 'low-score' | 'managed' | 'upload' | 'unknown' | 'chinese';

export type SubtitleInventoryItem = {
  id: string;
  video_id: string;
  media_id: string;
  video_path: string;
  video_title: string;
  series_title?: string;
  season?: number;
  episode?: number;
  subtitle_path: string;
  name: string;
  format: string;
  language: string;
  chinese: boolean;
  detection: string;
  size_bytes: number;
  modified_at: string;
  source: 'download' | 'upload' | 'external';
  managed: boolean;
  provider?: string;
  provider_name?: string;
  provider_type?: string;
  score?: number;
  score_known: boolean;
  match_grade?: CandidateGrade;
  release_fit_level?: string;
  download_record_id?: string;
  downloaded_at?: string;
  can_delete: boolean;
};

export type SubtitleInventory = {
  items: SubtitleInventoryItem[];
  total: number;
  chinese: number;
  managed: number;
  uploaded: number;
  low_score: number;
  unknown_score: number;
  minimum_score: number;
  minimum_match_grade: MatchGrade;
  index_ready: boolean;
  index_refreshing: boolean;
};

export function normalizeSubtitleInventory(value: unknown): SubtitleInventory {
  const input = value && typeof value === 'object' ? value as Partial<SubtitleInventory> : {};
  const items = Array.isArray(input.items) ? input.items.map(item => ({ ...item, match_grade: normalizedGrade(item.match_grade) })) : [];
  return {
    items,
    total: numberOr(input.total, items.length),
    chinese: numberOr(input.chinese, items.filter((item) => item.chinese).length),
    managed: numberOr(input.managed, items.filter((item) => item.managed).length),
    uploaded: numberOr(input.uploaded, items.filter((item) => item.source === 'upload').length),
    low_score: numberOr(input.low_score, 0),
    unknown_score: numberOr(input.unknown_score, items.filter((item) => !item.score_known).length),
    minimum_score: numberOr(input.minimum_score, 70),
    minimum_match_grade: minimumGrade(input.minimum_match_grade),
    index_ready: Boolean(input.index_ready),
    index_refreshing: Boolean(input.index_refreshing)
  };
}

export function filterSubtitleInventory(
  items: SubtitleInventoryItem[],
  query: string,
  filter: SubtitleInventoryFilter,
  threshold: number,
  grade: MatchGrade = "a"
) {
  const keyword = query.trim().toLowerCase();
  return items.filter((item) => {
    if (filter === 'low-score' && !isLowConfidenceSubtitle(item, grade, threshold)) return false;
    if (filter === 'managed' && !item.managed) return false;
    if (filter === 'upload' && item.source !== 'upload') return false;
    if (filter === 'unknown' && (item.match_grade || item.score_known)) return false;
    if (filter === 'chinese' && !item.chinese) return false;
    if (!keyword) return true;
    return [
      item.video_title, item.series_title || '', item.video_path, item.name,
      item.subtitle_path, item.language, item.provider_name || '', item.provider || ''
    ].some((value) => value.toLowerCase().includes(keyword));
  });
}

export function subtitleEpisodeLabel(item: SubtitleInventoryItem) {
  if (!item.episode) return '';
  return 'S' + String(item.season || 1).padStart(2, '0') + 'E' + String(item.episode).padStart(2, '0');
}

export function subtitleSourceLabel(item: SubtitleInventoryItem) {
  if (item.source === 'upload') return '本地上传';
  if (item.source === 'download') return item.provider_name || item.provider || 'SubtitleHub 下载';
  return '已有文件';
}

function numberOr(value: unknown, fallback: number) {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
}

export function isLowConfidenceSubtitle(item: SubtitleInventoryItem, grade: MatchGrade, legacyThreshold: number): boolean {
  return item.match_grade ? !meetsGrade(item.match_grade,grade) : item.score_known && (item.score || 0) < legacyThreshold;
}
