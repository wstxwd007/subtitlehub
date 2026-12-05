import type { CandidateGrade, ReleaseLevel } from './search-results';
import type { TaskSummary } from './task-records';

export type Counter = {
	scan_id?: string;
  scanned_videos: number;
  matched_subtitles: number;
  downloaded: number;
  failed: number;
  skipped_existing: number;
  last_scan_at?: string;
};

export type ProviderStatus = {
  id: string;
  name: string;
	kind: 'assrt' | 'opensubtitles' | 'subhd' | string;
  enabled: boolean;
  configured: boolean;
	download_configured: boolean;
  healthy: boolean;
	state: 'healthy' | 'degraded' | 'unavailable' | 'unchecked' | 'unconfigured' | 'disabled';
  message: string;
	search_healthy: boolean;
	search_message: string;
	search_checked_at?: string;
	download_healthy: boolean;
	download_verified: boolean;
	download_message: string;
	download_checked_at?: string;
	auth_healthy: boolean;
	auth_verified: boolean;
	auth_message: string;
	auth_checked_at?: string;
	link_healthy: boolean;
	link_verified: boolean;
	link_message: string;
	link_checked_at?: string;
	file_healthy: boolean;
	file_verified: boolean;
	file_message: string;
	file_checked_at?: string;
  checked_at?: string;
	last_success_at?: string;
	last_failure_at?: string;
	failure_since?: string;
	retry_at?: string;
	consecutive_failures?: number;
};

export type Task = {
  identity_fit?: SearchResult['identity_fit'];
  release_fit?: SearchResult['release_fit'];
  match_grade_reasons?: string[];
  id: string;
  type: string;
  status: string;
  target: string;
  message: string;
  provider?: string;
	provider_name_snapshot?: string;
	provider_type?: string;
  score?: number;
  match_grade?: CandidateGrade;
  release_fit_level?: ReleaseLevel;
	occurrences?: number;
	targets?: string[];
	scan_id?: string;
	category?: string;
  summary?: TaskSummary;
  started_at: string;
  finished_at?: string;
};

export type DownloadRecord = {
  id: string;
  file_id: number;
  provider: string;
	provider_name_snapshot?: string;
	provider_type?: string;
  name: string;
  saved_path?: string;
	video_path?: string;
	score?: number;
  match_grade?: CandidateGrade;
  release_fit_level?: ReleaseLevel;
	deleted_at?: string;
  client: string;
  created_at: string;
};

export type Overview = {
  version: string;
	web_bundle?: string;
  uptime_seconds: number;
  scanning: boolean;
  counters: Counter;
  provider_status: ProviderStatus[];
  recent_tasks: Task[];
};

export type SearchResult = {
  file_id: number;
  provider: string;
	provider_name?: string;
	provider_type?: string;
  title: string;
  release: string;
  file_name: string;
  format: string;
  language: string;
  score: number;
  score_reasons: string[];
  match_grade?: CandidateGrade;
  match_grade_reasons: string[];
  release_fit_level?: ReleaseLevel;
  trusted?: boolean;
  machine_translated?: boolean;
  ai_translated?: boolean;
  hearing_impaired?: boolean;
  rating: number;
  download_count: number;
  match_method?: string;
  identity_fit?: {
    title?: string;
    title_strength?: string;
    title_similarity?: number;
    imdb?: string;
    tmdb?: string;
    year?: string;
    season?: string;
    episode?: string;
    strong_conflict?: boolean;
  };
  release_fit?: {
    source?: string;
    resolution?: string;
    release_group?: string;
    edition?: string;
  };
};

export type TaskStatusFilter = 'all' | 'failed' | 'partial' | 'success' | 'running';
export type RecordFocus = 'tasks' | 'downloads';
