export type NormalizedOverview<TProvider, TTask> = {
  version: string;
  web_bundle?: string;
  uptime_seconds: number;
  scanning: boolean;
  counters: {
    scan_id?: string;
    scanned_videos: number;
    matched_subtitles: number;
    downloaded: number;
    failed: number;
    skipped_existing: number;
    last_scan_at?: string;
  };
  provider_status: TProvider[];
  recent_tasks: TTask[];
};

function record(value: unknown): Record<string, unknown> | null {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? value as Record<string, unknown>
    : null;
}

function numberValue(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : 0;
}

function optionalString(value: unknown): string | undefined {
  return typeof value === 'string' && value ? value : undefined;
}

// Go's encoding/json represents a nil slice as null. API collections are
// normalized at the browser boundary as a second line of defence so one old
// backend response cannot interrupt the whole Svelte render cycle.
export function normalizeArray<T>(value: unknown): T[] {
  return Array.isArray(value) ? value as T[] : [];
}

// Old indexes and third-party responses can still contain null for Go slices.
// Normalize every media item's collections at the API boundary so malformed
// historical data can never abort the Svelte render tree.
export function normalizeMediaItems<T extends {
  subtitles?: unknown;
  embedded_subtitles?: unknown;
  genres?: unknown;
}>(value: unknown): T[] {
  return normalizeArray<unknown>(value).flatMap((item) => {
    const source = record(item);
    if (!source || typeof source.path !== 'string' || !source.path) return [];
    return [{
      ...source,
      id: typeof source.id === 'string' && source.id ? source.id : source.path,
      media_id: typeof source.media_id === 'string' && source.media_id ? source.media_id : source.path,
      subtitles: normalizeArray(source.subtitles),
      embedded_subtitles: normalizeArray(source.embedded_subtitles),
      genres: normalizeArray(source.genres),
      clip_paths: normalizeArray(source.clip_paths),
      playlist_candidates: normalizeArray(source.playlist_candidates)
    } as unknown as T];
  });
}

export function normalizeOverviewResponse<TProvider, TTask>(value: unknown): NormalizedOverview<TProvider, TTask> {
  const response = record(value);
  if (!response) throw new Error('运行概览响应格式无效');
  const counters = record(response.counters) || {};
  return {
    version: typeof response.version === 'string' ? response.version : '',
    web_bundle: optionalString(response.web_bundle),
    uptime_seconds: numberValue(response.uptime_seconds),
    scanning: response.scanning === true,
    counters: {
      scan_id: optionalString(counters.scan_id),
      scanned_videos: numberValue(counters.scanned_videos),
      matched_subtitles: numberValue(counters.matched_subtitles),
      downloaded: numberValue(counters.downloaded),
      failed: numberValue(counters.failed),
      skipped_existing: numberValue(counters.skipped_existing),
      last_scan_at: optionalString(counters.last_scan_at)
    },
    provider_status: normalizeArray<TProvider>(response.provider_status),
    recent_tasks: normalizeArray<TTask>(response.recent_tasks)
  };
}

export function mediaRefreshRetryDelay(failures: number): number {
  const count = Number.isFinite(failures) ? Math.max(1, Math.trunc(failures)) : 1;
  const exponent = Math.min(count - 1, 4);
  return Math.min(1200 * 2 ** exponent, 15000);
}
