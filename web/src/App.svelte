<script lang="ts">
  import { buildConfigUpdate, credentialEndpoints } from './config-update';
  import { onMount, tick } from 'svelte';
  import { mediaRefreshRetryDelay, normalizeArray, normalizeMediaItems, normalizeOverviewResponse } from './admin-state';
  import { buildMediaPageModel, mediaUnitItems, mediaUnitPoster } from './media-browser';
  import { embeddedChineseCoverageKnown, hasChineseSubtitleCoverage, type MediaStatusFilter } from './media-filter';
  import { cleanMediaPath, mediaBaseName, mediaOperationAnchor } from './media-folder';
  import { type MediaDisplayUnit as GenericMediaDisplayUnit } from './media-units';
  import { DEFAULT_MINIMUM_SCORE, normalizeSearchResponse, settledSearchState, type SearchState } from './search-state';
  import { discActionsBlocked, discStatus, discDuration, embeddedSubtitleLabel } from './bluray.ts';
  import { matchEvidenceChips } from './match-evidence';
	import { providerRuntimeSummary, providerTestNotice } from './provider-status';
  import {
    readSidebarPreference,
    readStorageValue,
    safeLocalStorage,
    writeSidebarPreference,
    writeStorageValue
  } from './sidebar-state';
  import {
    confirmManualSave,
    groupSearchResults,
    hasStrongIdentityConflict,
	lowConfidenceConflictSummary,
    minimumGrade,
    searchResultConfidence,
    releaseFitStatusLabel,
    type MatchGrade,
    type CandidateGrade,
    type ReleaseLevel,
    searchResultStatusLabel
  } from './search-results';
  import {
    normalizeDownloadRecords,
    normalizeTaskRecords,
    shortTaskTarget,
    taskStatusLabel,
    taskSummaryMetrics,
    taskTargetPaths,
    taskTypeLabel,
    type TaskSummary
  } from './task-records';
  import SubtitleManager from './SubtitleManager.svelte';
  import RenderBoundary from './RenderBoundary.svelte';
  import AuthGate from './AuthGate.svelte';
  import PasswordChange from './PasswordChange.svelte';

  type Section = 'overview' | 'search' | 'tasks' | 'settings';
  type Theme = 'system' | 'light' | 'dark';

  type Counter = {
	scan_id?: string;
    scanned_videos: number;
    matched_subtitles: number;
    downloaded: number;
    failed: number;
    skipped_existing: number;
    last_scan_at?: string;
  };

  type ProviderStatus = {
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

  type Task = {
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

  type DownloadRecord = {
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

  type Overview = {
    version: string;
	web_bundle?: string;
    uptime_seconds: number;
    scanning: boolean;
    counters: Counter;
    provider_status: ProviderStatus[];
    recent_tasks: Task[];
  };

  type Settings = {
    media_roots: string[];
    manual_only_directories: string[];
    scan_interval_minutes: number;
    auto_download: boolean;
    overwrite: boolean;
    auto_download_chinese_movies: boolean;
    auto_download_series: boolean;
	detect_embedded_subtitles: boolean;
	skip_embedded_chinese: boolean;
    preferred_languages: string[];
    preferred_formats: string[];
    minimum_score: number;
    minimum_match_grade: MatchGrade;
    max_search_results: number;
    proxy_url: string;
    subtitle_language_tag: string;
    request_timeout_seconds: number;
  };

  type Config = {
    revision: number;
    settings: Settings;
    proxy_credentials_configured: boolean;
    providers: {
	  subhd: {
		enabled: boolean;
		base_url: string;
		mirror_urls: string[];
		cookie: string;
		cookie_configured: boolean;
		request_interval_seconds: number;
		timeout_seconds: number;
		cooldown_seconds: number;
	  };
      assrt: { enabled: boolean; base_url: string; token: string; token_configured: boolean };
      opensubtitles: { enabled: boolean; base_url: string; api_key: string; api_key_configured: boolean; username: string; username_configured: boolean; password: string; password_configured: boolean };
	  custom: CustomProvider[];
	  removed_providers: string[];
	  search_order: string[];
	  download_order: string[];
    };
  };

  type ProviderCredentialStatus = { id: string; type: string; configured: Record<string, boolean> };

  type CustomProvider = {
	id: string;
	name: string;
	type: 'assrt' | 'opensubtitles' | 'subhd';
	enabled: boolean;
	base_url: string;
	mirror_urls?: string[];
	cookie?: string;
	cookie_configured?: boolean;
	request_interval_seconds?: number;
	timeout_seconds?: number;
	cooldown_seconds?: number;
	token?: string;
	token_configured?: boolean;
	api_key?: string;
	api_key_configured?: boolean;
	username?: string;
	username_configured?: boolean;
	password?: string;
	password_configured?: boolean;
  };

  type SearchResult = {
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

  type MediaRootStatus = {
    path: string;
    available: boolean;
    video_count: number;
    error?: string;
  };

  type MediaSubtitle = {
    name: string;
    path: string;
    format: string;
    language: string;
    chinese: boolean;
	detection: string;
    size_bytes: number;
    modified_at: string;
  };

	type EmbeddedSubtitle = {
	  index: number;
	  codec: string;
	  language: string;
	  title: string;
	  chinese: boolean;
	};

  type MediaItem = {
    container_kind?: string;
    disc_path?: string;
    playlist_path?: string;
    selected_playlist_id?: string;
    playlist_selection_status?: string;
    playlist_candidates?: {id:string;duration_seconds:number;clip_count:number;multi_angle:boolean}[];
    clip_paths?: string[];
    disc_diagnostic?: string;
    id: string;
    media_id: string;
    path: string;
    root: string;
    relative_path: string;
    directory: string;
    directory_path: string;
    kind: 'movie' | 'episode';
    series_key?: string;
    series_title?: string;
    name: string;
    title: string;
    original_title?: string;
    year?: number;
    season?: number;
    episode?: number;
    resolution?: string;
    source?: string;
    size_bytes: number;
	duration_seconds?: number;
    modified_at: string;
    subtitles: MediaSubtitle[];
    has_subtitle: boolean;
    has_chinese_subtitle: boolean;
	embedded_subtitles?: EmbeddedSubtitle[];
	has_embedded_subtitle: boolean;
	has_embedded_chinese_subtitle: boolean;
	embedded_detection: string;
	ignored: boolean;
	ignore_scope?: 'video' | 'series';
    category: 'movie' | 'chinese_movie' | 'tv' | 'anime';
    manual_only: boolean;
    imdb_id?: string;
    tmdb_id?: string;
    metadata_source?: string;
	overview?: string;
	tagline?: string;
	genres?: string[];
	rating?: number;
	runtime?: number;
	premiered?: string;
	episode_title?: string;
	episode_overview?: string;
	poster_path?: string;
	backdrop_path?: string;
  };

  type MediaLibrary = {
    roots: MediaRootStatus[];
    items: MediaItem[];
    total_videos: number;
    with_subtitle: number;
    with_chinese_subtitle: number;
    missing_chinese: number;
    manual_only_videos: number;
    auto_eligible_videos: number;
	with_embedded_chinese: number;
	ignored_videos: number;
	embedded_detection_enabled: boolean;
	embedded_detection_error?: string;
    truncated: boolean;
    scanned_at: string;
	index_ready: boolean;
	index_stale: boolean;
	refreshing: boolean;
	refresh: MediaRefreshStatus;
  };

	type MediaRefreshStatus = {
		running: boolean;
		full: boolean;
		phase: 'inventory' | 'metadata' | 'saving' | 'complete' | 'error' | string;
		discovered: number;
		processed: number;
		added: number;
		updated: number;
		reused: number;
		removed: number;
		error?: string;
		started_at?: string;
		finished_at?: string;
	};

	type MediaUploadOutcome = {
		source_name: string;
		video_path?: string;
		saved_path?: string;
		status: 'uploaded' | 'failed' | 'unmatched';
		message: string;
	};

	type MediaUploadResult = {
		scope: 'video' | 'series';
		uploaded: number;
		failed: number;
		unmatched: number;
		outcomes: MediaUploadOutcome[];
	};

  type MediaDownloadResult = {
    video_path: string;
    saved_path: string;
    provider: string;
    score: number;
    subtitle_name: string;
  };

  type SearchMode = 'library' | 'manual';
	type TaskStatusFilter = 'all' | 'failed' | 'partial' | 'success' | 'running';
	type RecordFocus = 'tasks' | 'downloads';
	type MediaView = 'folders' | 'all';
	type FolderPickerTarget = 'media' | 'manual';
	type ProviderOrderPurpose = 'search' | 'download';

	type DirectoryRoot = { name: string; path: string };
	type DirectoryEntry = { name: string; path: string; has_children: boolean };
	type DirectoryListing = {
		roots: DirectoryRoot[];
		current: string;
		parent?: string;
		entries: DirectoryEntry[];
	};

  type MediaDisplayUnit = GenericMediaDisplayUnit<MediaItem>;

	type MediaNavigationState = {
		view: MediaView;
		folderPath: string;
		status: MediaStatusFilter;
		filter: string;
		page: number;
	};

  const navigation: Array<{ id: Section; label: string }> = [
    { id: 'overview', label: '运行概览' },
    { id: 'search', label: '字幕搜索' },
    { id: 'tasks', label: '任务记录' },
    { id: 'settings', label: '服务设置' }
  ];
	const frontendVersion = import.meta.env.VITE_APP_VERSION || '0.2.24';
	const frontendBundle = (() => {
		try {
			const filename = new URL(import.meta.url).pathname.split('/').pop() || '';
			return /^index-[\w-]+\.js$/.test(filename) ? filename : '';
		} catch {
			return '';
		}
	})();

  let section: Section = 'overview';
  let theme: Theme = 'system';
  const browserStorage = () => safeLocalStorage(typeof window !== 'undefined' ? window : null);
  let sidebarCollapsed = readSidebarPreference(browserStorage());
  let compactSidebarViewport = typeof window !== 'undefined'
	? window.matchMedia('(min-width: 761px) and (max-width: 1280px)').matches
	: false;
  let sidebarMediaQuery: MediaQueryList | undefined;
  let overview: Overview | null = null;
  let config: Config | null = null;
  let savedCredentialEndpoints: Record<string, string> = Object.create(null);
  let tasks: Task[] = [];
  let downloads: DownloadRecord[] = [];
  let authReady = false;
  let authInitialized = false;
  let authSetupAvailable = false;
  let authenticated = false;
  let authError = '';
  let csrfToken = '';
  let passwordChangeOpen = false;
  $: if (section !== 'settings' || !authenticated) passwordChangeOpen = false;
  let overviewLoading = true;
  let overviewError = '';
  let configLoading = false;
  let configError = '';
  let providerCredentialStatuses: ProviderCredentialStatus[] = [];
  let credentialDrafts: Record<string, string> = {};
  let credentialSaving = '';
  let tasksLoading = false;
  let tasksLoaded = false;
  let tasksError = '';
	let taskStatusFilter: TaskStatusFilter = 'all';
	let recordFocus: RecordFocus = 'tasks';
	let taskCurrentScan = false;
  let downloadsLoading = false;
  let downloadsLoaded = false;
  let downloadsError = '';
  let saving = false;
  let testingProviders = false;
	let testingProviderID = '';
	let draggedProvider: { id: string; purpose: ProviderOrderPurpose } | null = null;
	let expandedProviders: Record<string, boolean> = {};
  let scanning = false;
  let toast = '';
  let toastKind: 'success' | 'error' = 'success';
  let mediaRootsText = '';
  let manualOnlyDirectoriesText = '';
  let preferredLanguagesText = '';
  let preferredFormatsText = '';
  let searchMode: SearchMode = 'library';
  let mediaLibrary: MediaLibrary | null = null;
  let mediaLoading = false;
  let mediaLoaded = false;
  let mediaError = '';
	let mediaRefreshStarting = false;
	let mediaRefreshPollTimer: number | undefined;
	let mediaRefreshPollFailures = 0;
	let mediaRefreshPolling = false;
	let mediaRefreshPollingStopped = false;
	let embeddedCoverageKnown = false;
	let missingChineseLabel = '缺外挂中文';
	let missingChineseHint = '仅统计外挂字幕';
  let mediaFilter = '';
  let mediaStatus: MediaStatusFilter = 'missing';
	let mediaView: MediaView = 'folders';
	let mediaFolderPath = '';
	let mediaNavID = '';
	let mediaNavSequence = 0;
  let mediaPage = 1;
  const mediaPageSize = 30;
  let mediaBusy: Record<string, boolean> = {};
  let mediaActionErrors: Record<string, string> = {};
  let manualTarget: MediaItem | null = null;
	let manualReturnState: MediaNavigationState | null = null;
	let recentlyUpdatedMediaPath = '';
	let recentlyUpdatedTimer: number | undefined;
	let uploadOpen = false;
	let uploadTarget: MediaItem | null = null;
	let uploadScope: 'video' | 'series' = 'video';
	let uploadFiles: File[] = [];
	let uploadLanguage = 'zh-CN';
	let uploadForce = false;
	let uploadBusy = false;
	let uploadDragging = false;
	let uploadError = '';
	let uploadResult: MediaUploadResult | null = null;
	let uploadReturnState: MediaNavigationState | null = null;
	let subtitleManagerOpen = false;
	let subtitleManagerPaths: string[] = [];
	let subtitleManagerHeading = '外挂字幕管理';
  let searchQuery = '';
  let searchSeason: number | undefined;
  let searchEpisode: number | undefined;
	let searchState: SearchState = 'idle';
	let searching = false;
	let searchError = '';
	let searchRequestSequence = 0;
	let searchCompleted = false;
  let savingFileID = 0;
  let searchResults: SearchResult[] = [];
  let providerErrors: Record<string, string> = {};
	let providerNames: Record<string, string> = {};
	let minimumScore = DEFAULT_MINIMUM_SCORE;
    let minimumMatchGrade: MatchGrade = "a";
	let lowConfidenceExpanded = false;
	let folderPickerOpen = false;
	let folderPickerTarget: FolderPickerTarget = 'media';
	let folderPickerListing: DirectoryListing | null = null;
	let folderPickerLoading = false;
	let folderPickerError = '';
	let folderPickerSelected: string[] = [];
	let overviewPollTimer: number | undefined;
	let overviewPollingStopped = false;

  $: pageTitle = navigation.find((item) => item.id === section)?.label ?? 'SubtitleHub';
  $: shortVersion = `v${(overview?.version || frontendVersion).replace(/\.[0-9a-f]{40}$/i, '')}`;
	$: effectiveSidebarCollapsed = sidebarCollapsed || compactSidebarViewport;
	$: versionMismatch = Boolean(overview && (
		overview.version !== frontendVersion ||
		Boolean(frontendBundle && overview.web_bundle && frontendBundle !== overview.web_bundle)
	));
	$: versionLabel = overview?.version && versionMismatch
		? `服务 v${overview.version} · 页面 v${frontendVersion}`
		: `v${overview?.version || frontendVersion}`;
  $: metrics = overview
    ? [
				{ label: '本次实际处理', value: overview.counters.scanned_videos, tone: 'blue', action: 'tasks', hint: scanning ? '仅新增/变更/到期项' : '不累计全库数量' },
				{ label: '本次成功匹配', value: overview.counters.matched_subtitles, tone: 'violet', action: 'search', hint: scanning ? '扫描中 · 实时更新' : '查看媒体字幕库' },
				{ label: '本次字幕下载', value: overview.counters.downloaded, tone: 'green', action: 'downloads', hint: scanning ? '扫描中 · 实时更新' : '查看下载记录' },
				{ label: '本次处理失败', value: overview.counters.failed, tone: 'red', action: 'failed', hint: scanning ? '扫描中 · 实时更新' : '查看失败任务' }
      ]
    : [];
	$: scopedTasks = taskCurrentScan && overview?.counters.scan_id
		? tasks.filter((task) => task.scan_id === overview?.counters.scan_id)
		: tasks;
	$: filteredTasks = scopedTasks.filter((task) => taskStatusFilter === 'all' || task.status === taskStatusFilter);
	$: failedTaskOccurrences = scopedTasks
		.filter((task) => task.status === 'failed')
		.reduce((count, task) => count + Math.max(1, task.occurrences || 0), 0);
	$: taskStatusCounts = {
		all: scopedTasks.length,
		failed: scopedTasks.filter((task) => task.status === 'failed').length,
		partial: scopedTasks.filter((task) => task.status === 'partial').length,
		success: scopedTasks.filter((task) => task.status === 'success').length,
		running: scopedTasks.filter((task) => task.status === 'running').length
	};
	$: providerSearchOrderRows = config ? orderedProviderRows(config, 'search') : [];
	$: providerDownloadOrderRows = config ? orderedProviderRows(config, 'download') : [];
	$: embeddedCoverageKnown = embeddedChineseCoverageKnown(Boolean(mediaLibrary?.embedded_detection_enabled), mediaLibrary?.embedded_detection_error);
	$: missingChineseLabel = embeddedCoverageKnown ? '缺中文字幕' : '缺外挂中文';
	$: missingChineseHint = embeddedCoverageKnown ? '外挂、内嵌均无' : '内嵌字幕未检测，仅按外挂统计';
	$: searching = searchState === 'searching';
	$: searchCompleted = searchState !== 'idle' && searchState !== 'searching';
	$: searchFailed = searchState === 'error';
	$: searchButtonLabel = searching ? '搜索中…' : searchFailed ? '搜索失败' : searchCompleted ? '重新搜索' : '搜索字幕';
	$: groupedSearchResults = groupSearchResults(searchResults, minimumMatchGrade, minimumScore);
	$: lowConfidenceConflictCount = groupedSearchResults.lowConfidence.filter(({ result }) => hasStrongIdentityConflict(result)).length;
	$: mediaPageModel = buildMediaPageModel(
		mediaLibrary?.items || [],
		mediaLibrary?.roots || [],
		mediaFolderPath,
		mediaView,
		mediaFilter,
		mediaStatus,
		mediaPage,
		mediaPageSize,
		mediaLibrary?.scanned_at || ''
	);

  onMount(() => {
    theme = (readStorageValue(browserStorage(), 'subtitlehub-theme') as Theme) || 'system';
    applyTheme();
	sidebarMediaQuery = window.matchMedia('(min-width: 761px) and (max-width: 1280px)');
	const updateCompactSidebar = () => compactSidebarViewport = Boolean(sidebarMediaQuery?.matches);
	updateCompactSidebar();
	sidebarMediaQuery.addEventListener('change', updateCompactSidebar);
	overviewPollingStopped = false;
	mediaRefreshPollingStopped = false;
	void initializeAuthentication();
	return () => {
		sidebarMediaQuery?.removeEventListener('change', updateCompactSidebar);
		overviewPollingStopped = true;
		mediaRefreshPollingStopped = true;
		if (overviewPollTimer) window.clearTimeout(overviewPollTimer);
		if (mediaRefreshPollTimer) window.clearTimeout(mediaRefreshPollTimer);
		if (recentlyUpdatedTimer) window.clearTimeout(recentlyUpdatedTimer);
	};
  });


  async function initializeAuthentication() {
    try {
      const response = await fetch('/api/auth/status', { credentials: 'same-origin', cache: 'no-store' });
      const payload = await response.json();
      if (!response.ok || payload.ok === false) throw new Error(payload.error || '无法读取认证状态');
      authInitialized = Boolean(payload.data?.initialized);
      authSetupAvailable = payload.data?.setup_available === true;
      authenticated = Boolean(payload.data?.authenticated);
      csrfToken = typeof payload.data?.csrf_token === 'string' ? payload.data.csrf_token : '';
      authError = '';
    } catch (error) {
      authError = error instanceof Error ? error.message : '认证服务不可用';
    } finally {
      authReady = true;
    }
    if (authenticated) void refreshOverview().finally(() => scheduleOverviewPoll());
  }

  function handleAuthenticated(token: string) {
    overviewPollingStopped = false;
    csrfToken = token;
    authenticated = true;
    authInitialized = true;
    authError = '';
    void refreshOverview().finally(() => scheduleOverviewPoll());
  }

  async function logoutAdmin() {
    try {
      await fetch('/api/auth/logout', { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': csrfToken } });
    } finally {
      overviewPollingStopped = true;
      authenticated = false;
      csrfToken = '';
      overview = null;
      overviewError = '';
      if (overviewPollTimer) window.clearTimeout(overviewPollTimer);
    }
  }

  function changeAdminPassword() {
    passwordChangeOpen = true;
  }

  function passwordChanged() {
    passwordChangeOpen = false;
    overviewPollingStopped = true;
    if (overviewPollTimer) window.clearTimeout(overviewPollTimer);
    authenticated = false;
    csrfToken = '';
    overview = null;
    overviewError = '';
  }

	function scheduleOverviewPoll(delay = scanning ? 2000 : 15000) {
		if (overviewPollingStopped) return;
		if (overviewPollTimer) window.clearTimeout(overviewPollTimer);
		overviewPollTimer = window.setTimeout(async () => {
			await refreshOverview();
			if (section === 'tasks') {
				void loadTasks();
				void loadDownloads();
			}
			scheduleOverviewPoll();
		}, delay);
	}

  async function api<T>(url: string, options: RequestInit = {}, timeoutMs = 8000): Promise<T> {
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), timeoutMs);
    try {
	  const headers = new Headers(options.headers || {});
      const method = (options.method || 'GET').toUpperCase();
      if (!(['GET', 'HEAD', 'OPTIONS'].includes(method)) && csrfToken) headers.set('X-CSRF-Token', csrfToken);
	  if (!(options.body instanceof FormData) && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json');
      const response = await fetch(url, {
        ...options,
        signal: controller.signal,
		headers
      });
      const payload = await response.json().catch(() => ({ ok: false, error: '服务返回了无效响应' }));
      if (!response.ok || payload.ok === false) {
        throw new Error(payload.error || '请求失败（HTTP ' + response.status + '）');
      }
      return payload.data as T;
    } catch (error) {
      if (error instanceof DOMException && error.name === 'AbortError') {
        throw new Error('接口请求超时：' + url);
      }
      throw error;
    } finally {
      window.clearTimeout(timeout);
    }
  }

  function reportRenderError(section: string, entityId: string, error: unknown) {
    const message = error instanceof Error ? error.message : String(error || '未知渲染错误');
    void api('/api/admin/ui/render-error', {
      method: 'POST',
      body: JSON.stringify({ section, entity_id: entityId, message: message.slice(0, 500) })
    }).catch(() => undefined);
  }

  async function refreshOverview() {
    overviewLoading = !overview;
    try {
      const payload = await api<unknown>('/api/admin/overview');
      overview = normalizeOverviewResponse<ProviderStatus, Task>(payload);
      overview.recent_tasks = normalizeTaskRecords<Task>(overview.recent_tasks);
      overviewError = '';
      scanning = overview.scanning;
    } catch (error) {
      overviewError = messageOf(error);
    } finally {
      overviewLoading = false;
    }
  }

  function normalizeConfigCollections(value: Config): Config {
    if (!value?.settings || !value?.providers || !value.providers.subhd || !Number.isSafeInteger(value.revision) || value.revision < 1) {
      throw new Error('服务设置响应格式无效');
    }
    return {
      ...value,
      proxy_credentials_configured: Boolean(value.proxy_credentials_configured),
      settings: {
        ...value.settings,
        media_roots: normalizeArray<string>(value.settings.media_roots),
        manual_only_directories: normalizeArray<string>(value.settings.manual_only_directories),
        preferred_languages: normalizeArray<string>(value.settings.preferred_languages),
        preferred_formats: normalizeArray<string>(value.settings.preferred_formats)
      },
      providers: {
        ...value.providers,
        subhd: { ...value.providers.subhd, cookie: '', mirror_urls: normalizeArray<string>(value.providers.subhd.mirror_urls) },
        assrt: { ...value.providers.assrt, token: '' },
        opensubtitles: { ...value.providers.opensubtitles, api_key: '', password: '' },
        custom: normalizeArray<CustomProvider>(value.providers.custom).map((provider) => ({
          ...provider, cookie: '', token: '', api_key: '', password: '', mirror_urls: normalizeArray<string>(provider.mirror_urls)
        })),
        removed_providers: normalizeArray<string>(value.providers.removed_providers),
        search_order: Array.isArray(value.providers.search_order)
          ? value.providers.search_order
          : ['subhd', 'assrt', 'opensubtitles'],
        download_order: Array.isArray(value.providers.download_order)
          ? value.providers.download_order
          : ['subhd', 'assrt', 'opensubtitles']
      }
    };
  }

  function credentialDraftKey(providerID: string, field: string) {
    return providerID + '.' + field;
  }

  function credentialDraftValue(providerID: string, field: string) {
    return credentialDrafts[credentialDraftKey(providerID, field)] || '';
  }

  function setCredentialDraft(providerID: string, field: string, value: string) {
    const key = credentialDraftKey(providerID, field);
    credentialDrafts = { ...credentialDrafts, [key]: value };
  }

  function credentialIsConfigured(providerID: string, field: string) {
    return Boolean(providerCredentialStatuses.find((item) => item.id === providerID)?.configured?.[field]);
  }

  function applyProviderCredentialStatuses(values: ProviderCredentialStatus[]) {
    providerCredentialStatuses = normalizeArray<ProviderCredentialStatus>(values);
    if (!config) return;
    const configured = (id: string, field: string) => Boolean(providerCredentialStatuses.find((item) => item.id === id)?.configured?.[field]);
    config = {
      ...config,
      proxy_credentials_configured: configured('@proxy', 'url'),
      providers: {
        ...config.providers,
        subhd: { ...config.providers.subhd, cookie_configured: configured('subhd', 'cookie') },
        assrt: { ...config.providers.assrt, token_configured: configured('assrt', 'token') },
        opensubtitles: {
          ...config.providers.opensubtitles,
          api_key_configured: configured('opensubtitles', 'api_key'),
          username_configured: configured('opensubtitles', 'username'),
          password_configured: configured('opensubtitles', 'password')
        },
        custom: (config.providers.custom || []).map((provider) => ({
          ...provider,
          cookie_configured: configured(provider.id, 'cookie'),
          token_configured: configured(provider.id, 'token'),
          api_key_configured: configured(provider.id, 'api_key'),
          username_configured: configured(provider.id, 'username'),
          password_configured: configured(provider.id, 'password')
        }))
      }
    };
  }

  async function refreshProviderCredentialStatuses() {
    const response = await api<{ revision: number; providers: ProviderCredentialStatus[] }>('/api/admin/providers/credentials');
    if (!config || response.revision !== config.revision) throw new Error('配置已变化，请重新加载后再试');
    applyProviderCredentialStatuses(response?.providers || []);
  }

  function credentialActionRevision(providerID: string): number | null {
    if (!config || saving || credentialSaving) return null;
    const endpoint = credentialEndpoints(config)[providerID];
    if (!endpoint || endpoint !== savedCredentialEndpoints[providerID]) {
      notify('请先保存字幕源或代理地址，再更新凭据', 'error');
      return null;
    }
    return config.revision;
  }

  function applyCredentialMutation(response: { revision: number; providers: ProviderCredentialStatus[] }, previous: number) {
    if (!config || config.revision !== previous || response.revision !== previous + 1) {
      throw new Error('凭据请求已返回，但配置可能再次发生变化，请重新加载确认');
    }
    config = { ...config, revision: response.revision };
    applyProviderCredentialStatuses(response.providers || []);
  }

  async function saveProviderCredential(providerID: string, field: string) {
    const revision = credentialActionRevision(providerID);
    if (revision === null) return;
    const key = credentialDraftKey(providerID, field);
    const value = credentialDraftValue(providerID, field);
    if (!value.trim()) {
      notify('请输入新的凭据内容；清除请使用单独的清除操作', 'error');
      return;
    }
    credentialSaving = key;
    try {
      const response = await api<{ revision: number; providers: ProviderCredentialStatus[] }>('/api/admin/providers/' + encodeURIComponent(providerID) + '/credentials', {
        method: 'PUT',
        body: JSON.stringify({ revision, field, action: 'replace', value })
      });
      applyCredentialMutation(response, revision);
      credentialDrafts = { ...credentialDrafts, [key]: '' };
      notify('凭据已安全更新；页面不会回显敏感内容', 'success');
    } catch (error) {
      notify(messageOf(error), 'error');
    } finally {
      credentialSaving = '';
    }
  }

  async function clearProviderCredential(providerID: string, field: string) {
    const revision = credentialActionRevision(providerID);
    if (revision === null) return;
    const key = credentialDraftKey(providerID, field);
    if (!credentialIsConfigured(providerID, field)) return;
    if (!window.confirm('确定清除该 Provider 凭据吗？')) return;
    credentialSaving = key;
    try {
      const response = await api<{ revision: number; providers: ProviderCredentialStatus[] }>('/api/admin/providers/' + encodeURIComponent(providerID) + '/credentials', {
        method: 'PUT',
        body: JSON.stringify({ revision, field, action: 'clear' })
      });
      applyCredentialMutation(response, revision);
      credentialDrafts = { ...credentialDrafts, [key]: '' };
      notify('凭据已清除', 'success');
    } catch (error) {
      notify(messageOf(error), 'error');
    } finally {
      credentialSaving = '';
    }
  }

  async function loadConfig(force = false) {
    if (configLoading || (config && !force)) return;
    configLoading = true;
    configError = '';
    try {
	  config = normalizeConfigCollections(await api<Config>('/api/admin/config'));
      savedCredentialEndpoints = credentialEndpoints(config);
      await refreshProviderCredentialStatuses();
      config.settings.minimum_match_grade = minimumGrade(config.settings.minimum_match_grade);
	  config.providers.subhd.timeout_seconds = config.providers.subhd.timeout_seconds || 30;
	  config.providers.custom = config.providers.custom.map((provider) => provider.type === 'subhd'
		? { ...provider, timeout_seconds: provider.timeout_seconds || 30 }
		: provider);
      mediaRootsText = config.settings.media_roots.join('\n');
      manualOnlyDirectoriesText = (config.settings.manual_only_directories || []).join('\n');
      preferredLanguagesText = config.settings.preferred_languages.join(', ');
      preferredFormatsText = config.settings.preferred_formats.join(', ');
    } catch (error) {
      configError = messageOf(error);
    } finally {
      configLoading = false;
    }
  }

  async function loadTasks() {
    if (tasksLoading) return;
    tasksLoading = true;
    tasksError = '';
    try {
      tasks = normalizeTaskRecords<Task>(await api<unknown>('/api/admin/tasks'));
      tasksLoaded = true;
    } catch (error) {
      tasksError = messageOf(error);
    } finally {
      tasksLoading = false;
    }
  }

  async function loadDownloads() {
    if (downloadsLoading) return;
    downloadsLoading = true;
    downloadsError = '';
    try {
      downloads = normalizeDownloadRecords<DownloadRecord>(await api<unknown>('/api/admin/downloads'));
      downloadsLoaded = true;
    } catch (error) {
      downloadsError = messageOf(error);
    } finally {
      downloadsLoading = false;
    }
  }

  async function loadMedia(force = false): Promise<boolean> {
    if (mediaLoading || (mediaLoaded && !force)) return false;
	const firstLoad = !mediaLoaded;
	mediaLoading = true;
    try {
		const response = await api<MediaLibrary>('/api/admin/media', {}, 15000);
		mediaLibrary = {
			...response,
			roots: normalizeArray<MediaRootStatus>(response?.roots),
			items: normalizeMediaItems<MediaItem>(response?.items)
		};
		mediaLoaded = true;
		mediaError = mediaLibrary.refresh?.phase === 'error' ? (mediaLibrary.refresh.error || '媒体目录刷新失败') : '';
		if (firstLoad) mediaPage = 1;
		if (mediaLibrary.refreshing || mediaLibrary.refresh?.running) scheduleMediaRefreshPoll();
		return true;
    } catch (error) {
      mediaError = messageOf(error);
	  return false;
    } finally {
      mediaLoading = false;
    }
  }

	async function startMediaRefresh(full = false) {
		if (mediaRefreshStarting || mediaLibrary?.refreshing) return;
		if (full && !window.confirm('完整重建会重新读取所有 NFO、海报和字幕信息，媒体较多时可能需要数分钟。继续吗？')) return;
		mediaRefreshStarting = true;
		mediaRefreshPollFailures = 0;
		mediaError = '';
		try {
			const status = await api<MediaRefreshStatus>('/api/admin/media/refresh?full=' + (full ? '1' : '0'), { method: 'POST', body: '{}' });
			if (mediaLibrary) mediaLibrary = { ...mediaLibrary, refreshing: true, refresh: status };
			notify(full ? '完整重建已在后台开始' : '正在后台检查目录变更', 'success');
			scheduleMediaRefreshPoll(300);
		} catch (error) {
			mediaError = messageOf(error);
		} finally {
			mediaRefreshStarting = false;
		}
	}

	function scheduleMediaRefreshPoll(delay = 1200) {
		if (mediaRefreshPollingStopped) return;
		if (mediaRefreshPollTimer) window.clearTimeout(mediaRefreshPollTimer);
		mediaRefreshPollTimer = window.setTimeout(() => void pollMediaRefresh(), delay);
	}

	async function pollMediaRefresh() {
		if (mediaRefreshPollingStopped || mediaRefreshPolling) return;
		mediaRefreshPolling = true;
		try {
			const status = await api<MediaRefreshStatus>('/api/admin/media/refresh', {}, 10000);
			if (mediaLibrary) mediaLibrary = { ...mediaLibrary, refreshing: status.running, refresh: status };
			if (status.running) {
				mediaRefreshPollFailures = 0;
				scheduleMediaRefreshPoll();
				return;
			}
			if (mediaLoading) {
				scheduleMediaRefreshPoll();
				return;
			}
			const loaded = await loadMedia(true);
			if (!loaded) throw new Error(mediaError || '媒体库刷新结果暂时不可用');
			mediaRefreshPollFailures = 0;
			if (status.phase === 'error') mediaError = status.error || '媒体目录刷新失败';
		} catch (error) {
			mediaError = messageOf(error);
			mediaRefreshPollFailures += 1;
			scheduleMediaRefreshPoll(mediaRefreshRetryDelay(mediaRefreshPollFailures));
		} finally {
			mediaRefreshPolling = false;
		}
	}

  function refreshRecords() {
    void loadTasks();
    void loadDownloads();
  }

	async function subtitleInventoryChanged() {
		await loadMedia(true);
		void loadDownloads();
		void refreshOverview();
	}

  async function search() {
    if (searchQuery.trim().length < 3) {
      notify('搜索词至少需要 3 个字符', 'error');
      return;
    }
	const requestID = ++searchRequestSequence;
	searchState = 'searching';
	searchError = '';
    searchResults = [];
    providerErrors = {};
	providerNames = {};
	lowConfidenceExpanded = false;
    try {
	  const payload = await api<unknown>('/api/admin/search', {
        method: 'POST',
        body: JSON.stringify({
          query: searchQuery.trim(),
          season_number: searchSeason || 0,
          episode_number: searchEpisode || 0,
          year: manualTarget?.year || 0,
          imdb_id: manualTarget?.imdb_id || '',
          tmdb_id: manualTarget?.tmdb_id || '',
          video_path: manualTarget?.path || ''
        })
      }, 45000);
	  if (requestID !== searchRequestSequence) return;
	  const response = normalizeSearchResponse<SearchResult>(payload);
	  searchResults = response.results;
      providerErrors = response.providerErrors;
	  providerNames = response.providerNames;
	  minimumScore = response.minimumScore;
      minimumMatchGrade = response.minimumMatchGrade;
	  searchState = settledSearchState(searchResults, providerErrors);
	  if (searchState === 'empty') notify('未找到中文字幕', 'success');
	  else if (searchState === 'partial') notify('搜索完成，部分字幕源不可用', 'error');
	  else if (searchState === 'error') notify('字幕搜索失败，请查看字幕源提示', 'error');
    } catch (error) {
	  if (requestID !== searchRequestSequence) return;
	  searchError = messageOf(error);
	  searchState = 'error';
	  notify(searchError, 'error');
    } finally {
	  if (requestID === searchRequestSequence && searchState === 'searching') {
		searchError = searchError || '搜索请求未正常结束';
		searchState = 'error';
	  }
    }
  }

  async function saveDownload(result: SearchResult) {
    if (!confirmManualSave(result, minimumMatchGrade, (message) => window.confirm(message), minimumScore)) return;
    if (manualTarget?.has_chinese_subtitle && !window.confirm('这部视频已经有中文字幕。确定用所选字幕替换同格式的 zh-CN 字幕吗？')) return;
    const fileID = result.file_id;
    savingFileID = fileID;
    try {
      const response = manualTarget
        ? await api<MediaDownloadResult>('/api/admin/media/save', {
            method: 'POST',
            body: JSON.stringify({
              video_path: manualTarget.path,
              file_id: fileID,
              force: manualTarget.has_chinese_subtitle
            })
          }, 120000)
        : await api<{ saved_path: string }>('/api/admin/download', {
            method: 'POST',
            body: JSON.stringify({ file_id: fileID })
          }, 90000);
      notify('已保存到 ' + response.saved_path, 'success');
	  const savedTarget = manualTarget;
	  const returnState = manualReturnState || captureMediaNavigation();
      if (savedTarget) {
        searchMode = 'library';
        manualTarget = null;
        await loadMedia(true);
		restoreMediaNavigation(returnState, savedTarget.path);
		manualReturnState = null;
		await revealUpdatedMedia(savedTarget.path);
        void loadTasks();
      } else {
        void loadDownloads();
      }
      void refreshOverview();
    } catch (error) {
      notify(messageOf(error), 'error');
    } finally {
      savingFileID = 0;
    }
  }

  async function selectDiscPlaylist(item: MediaItem, playlistID: string) {
    mediaBusy = { ...mediaBusy, [item.path]: true };
    try {
      await api('/api/admin/media/bluray/select-playlist', { method:'POST', body:JSON.stringify({media_id:item.media_id,playlist_id:playlistID}) });
      await loadMedia(true);
    } catch(error) {
      mediaActionErrors = { ...mediaActionErrors, [item.path]:error instanceof Error ? error.message : '选择主影片失败' };
    } finally { mediaBusy = { ...mediaBusy, [item.path]:false }; }
  }

  async function downloadForMedia(item: MediaItem) {
    const force = item.has_chinese_subtitle;
    if (force && !window.confirm('这部视频已经有中文字幕。继续会替换同格式的 zh-CN 字幕，确定重新匹配吗？')) return;
    mediaBusy = { ...mediaBusy, [item.path]: true };
    const errors = { ...mediaActionErrors };
    delete errors[item.path];
    mediaActionErrors = errors;
	const returnState = captureMediaNavigation();
    try {
      const response = await api<MediaDownloadResult>('/api/admin/media/download', {
        method: 'POST',
        body: JSON.stringify({ video_path: item.path, force })
      }, 120000);
      notify('已保存到 ' + response.saved_path, 'success');
      await loadMedia(true);
	  restoreMediaNavigation(returnState, item.path);
	  await revealUpdatedMedia(item.path);
      void refreshOverview();
      void loadTasks();
    } catch (error) {
      mediaActionErrors = { ...mediaActionErrors, [item.path]: messageOf(error) };
    } finally {
      const busy = { ...mediaBusy };
      delete busy[item.path];
      mediaBusy = busy;
    }
  }

	function openSubtitleUpload(item: MediaItem, scope: 'video' | 'series' = 'video') {
		uploadTarget = item;
		uploadScope = scope;
		uploadFiles = [];
		uploadLanguage = config?.settings.subtitle_language_tag || 'zh-CN';
		if (!['zh-CN', 'ze', 'zh-TW', 'zh'].includes(uploadLanguage)) uploadLanguage = 'zh-CN';
		uploadForce = item.has_chinese_subtitle;
		uploadBusy = false;
		uploadDragging = false;
		uploadError = '';
		uploadResult = null;
		uploadReturnState = captureMediaNavigation();
		uploadOpen = true;
	}

	function openSubtitleManager(items: MediaItem[], heading?: string) {
		const operable=items.filter(item => !discActionsBlocked(item));
        if (!operable.length) {notify("请先选择主播放列表","error");return;}
        subtitleManagerPaths = [...new Set(operable.map((item) => item.path))];
		subtitleManagerHeading = heading || (items.length === 1
			? `管理《${items[0].episode_title || items[0].title || items[0].name}》的字幕`
			: `管理 ${items.length} 个视频的字幕`);
		subtitleManagerOpen = true;
	}

	function closeSubtitleUpload() {
		if (uploadBusy) return;
		uploadOpen = false;
		uploadTarget = null;
		uploadFiles = [];
		uploadResult = null;
		uploadError = '';
	}

	function setUploadFiles(files: FileList | File[]) {
		const selected = Array.from(files);
		uploadFiles = uploadScope === 'video' ? selected.slice(0, 1) : selected.slice(0, 100);
		uploadError = '';
		uploadResult = null;
	}

	function dropUploadFiles(event: DragEvent) {
		event.preventDefault();
		uploadDragging = false;
		if (event.dataTransfer?.files?.length) setUploadFiles(event.dataTransfer.files);
	}

	function removeUploadFile(index: number) {
		uploadFiles = uploadFiles.filter((_, fileIndex) => fileIndex !== index);
	}

	async function submitSubtitleUpload() {
		if (!uploadTarget || uploadFiles.length === 0 || uploadBusy) return;
		uploadBusy = true;
		uploadError = '';
		uploadResult = null;
		try {
			const form = new FormData();
			form.set('video_path', uploadTarget.path);
			form.set('scope', uploadScope);
			form.set('language', uploadLanguage);
			form.set('force', String(uploadForce));
			for (const file of uploadFiles) form.append('files', file, file.name);
			const result = await api<MediaUploadResult>('/api/admin/media/upload', { method: 'POST', body: form }, 180000);
			uploadResult = { ...result, outcomes: normalizeArray<MediaUploadOutcome>(result.outcomes) };
			if (result.uploaded > 0) {
				notify('本地字幕已保存：' + result.uploaded + ' 个', 'success');
				const targetPath = uploadTarget.path;
				await loadMedia(true);
				if (uploadReturnState) restoreMediaNavigation(uploadReturnState, targetPath);
				await revealUpdatedMedia(targetPath);
				void loadTasks();
				void loadDownloads();
			}
			if (result.failed > 0 || result.unmatched > 0) {
				uploadError = '部分文件未保存，请查看下方明细。';
			}
		} catch (error) {
			uploadError = messageOf(error);
		} finally {
			uploadBusy = false;
		}
	}

	async function toggleMediaIgnored(item: MediaItem) {
		const ignore = !item.ignored;
		const seriesScope = item.kind === 'episode' || item.category === 'tv' || item.category === 'anime';
		const targetLabel = seriesScope ? '整部《' + (item.series_title || item.title) + '》' : '《' + (item.title || item.name) + '》';
		if (ignore && !window.confirm('确定忽略' + targetLabel + '吗？忽略后不计入统计，也不参与自动扫描。')) return;
		mediaBusy = { ...mediaBusy, [item.path]: true };
		const returnState = captureMediaNavigation();
		try {
			const result = await api<{ ignored: boolean; scope: string; label: string }>('/api/admin/media/ignore', {
				method: 'POST', body: JSON.stringify({ video_path: item.path, ignored: ignore })
			});
			notify(result.ignored ? (result.scope === 'series' ? '已忽略整部剧' : '已忽略影片') : '已恢复统计与扫描', 'success');
			await loadMedia(true);
			restoreMediaNavigation(returnState);
		} catch (error) {
			notify(messageOf(error), 'error');
		} finally {
			const busy = { ...mediaBusy };
			delete busy[item.path];
			mediaBusy = busy;
		}
	}

  function openManualSearch(item?: MediaItem) {
	manualReturnState = captureMediaNavigation();
    searchMode = 'manual';
    manualTarget = item || null;
    searchResults = [];
    providerErrors = {};
	providerNames = {};
	minimumScore = DEFAULT_MINIMUM_SCORE;
    minimumMatchGrade = "a";
	lowConfidenceExpanded = false;
	searchError = '';
	searchState = 'idle';
    if (item) {
      searchQuery = item.original_title || item.title || item.name;
      searchSeason = item.season || undefined;
      searchEpisode = item.episode || undefined;
    }
  }

  function openMediaLibrary() {
    searchMode = 'library';
    manualTarget = null;
	if (manualReturnState) {
		restoreMediaNavigation(manualReturnState);
		manualReturnState = null;
	}
    void loadMedia();
  }

	function captureMediaNavigation(): MediaNavigationState {
		return {
			view: mediaView,
			folderPath: mediaFolderPath,
			status: mediaStatus,
			filter: mediaFilter,
			page: mediaPage
		};
	}

	function restoreMediaNavigation(state: MediaNavigationState, downloadedPath = '') {
		mediaView = state.view;
		mediaFolderPath = state.folderPath;
		mediaStatus = downloadedPath && state.status === 'missing' ? 'all' : state.status;
		mediaFilter = state.filter;
		mediaPage = state.page;
	}

	async function revealUpdatedMedia(path: string) {
		await tick();
		const index = mediaPageModel.activeUnits.findIndex((unit) => mediaUnitItems(unit).some((item) => item.path === path));
		if (index >= 0) {
			mediaPage = Math.floor(index / mediaPageSize) + 1;
		}
		recentlyUpdatedMediaPath = path;
		if (recentlyUpdatedTimer) window.clearTimeout(recentlyUpdatedTimer);
		recentlyUpdatedTimer = window.setTimeout(() => {
			if (recentlyUpdatedMediaPath === path) recentlyUpdatedMediaPath = '';
		}, 6000);
	}

  async function startScan() {
    scanning = true;
    try {
      await api<{ task_id: string }>('/api/admin/scan', { method: 'POST', body: '{}' });
      notify('扫描任务已开始', 'success');
      setSection('tasks');
	  scheduleOverviewPoll(300);
    } catch (error) {
      scanning = overview?.scanning || false;
      notify(messageOf(error), 'error');
    }
  }

  async function saveConfig() {
    if (!config || saving || credentialSaving) return;
	const invalidProviderName = (config.providers.custom || []).find((provider) => {
		const length = Array.from((provider.name || '').trim()).length;
		return length < 1 || length > 40;
	});
	if (invalidProviderName) {
		notify('每个自定义字幕源都必须填写 1～40 个字符的显示名称', 'error');
		return;
	}
    saving = true;
    config.settings.media_roots = splitLines(mediaRootsText);
    config.settings.manual_only_directories = splitLines(manualOnlyDirectoriesText);
    config.settings.preferred_languages = splitValues(preferredLanguagesText);
    config.settings.preferred_formats = splitValues(preferredFormatsText);
    try {
      const configPayload = buildConfigUpdate(config);
      config = normalizeConfigCollections(await api<Config>('/api/admin/config', {
        method: 'PUT',
        body: JSON.stringify(configPayload)
      }));
      savedCredentialEndpoints = credentialEndpoints(config);
      await refreshProviderCredentialStatuses();
      mediaRootsText = config.settings.media_roots.join('\n');
      manualOnlyDirectoriesText = (config.settings.manual_only_directories || []).join('\n');
      preferredLanguagesText = config.settings.preferred_languages.join(', ');
      preferredFormatsText = config.settings.preferred_formats.join(', ');
      notify('配置已保存并立即生效', 'success');
      await refreshOverview();
    } catch (error) {
      notify(messageOf(error), 'error');
    } finally {
      saving = false;
    }
  }

  async function testProviders() {
    testingProviders = true;
    try {
	  const statuses = normalizeArray<ProviderStatus>(await api<unknown>('/api/admin/providers/test', { method: 'POST', body: '{}' }, 90000));
      if (overview) overview = { ...overview, provider_status: statuses };
	  const problems = statuses.filter((item) => item.enabled && (item.state === 'degraded' || item.state === 'unavailable'));
	  const pending = statuses.filter((item) => item.enabled && item.state === 'unchecked' && hasTimestamp(item.checked_at));
	  if (problems.length) notify('检测完成，' + problems.length + ' 个字幕源需要处理', 'error');
	  else if (pending.length) notify('连接与鉴权正常；' + pending.length + ' 个字幕源等待真实下载验证', 'success');
	  else notify('已启用字幕源的搜索与下载能力正常', 'success');
    } catch (error) {
      notify(messageOf(error), 'error');
    } finally {
      testingProviders = false;
    }
  }

	async function testProvider(id: string) {
		testingProviderID = id;
		try {
			const status = await api<ProviderStatus>('/api/admin/providers/' + encodeURIComponent(id) + '/test', { method: 'POST', body: '{}' }, 90000);
			if (overview) {
				const exists = overview.provider_status.some((provider) => provider.id === id);
				overview = {
					...overview,
					provider_status: exists
						? overview.provider_status.map((provider) => provider.id === id ? status : provider)
						: [...overview.provider_status, status]
				};
			}
			const notice = providerTestNotice(status);
			notify(notice.message, notice.kind);
		} catch (error) {
			notify(messageOf(error), 'error');
		} finally {
			testingProviderID = '';
		}
	}

  function setSection(next: Section) {
    section = next;
    if (next === 'overview') void refreshOverview();
    if (next === 'search') void loadMedia();
    if (next === 'tasks') refreshRecords();
    if (next === 'settings') void loadConfig(Boolean(configError));
  }

	function toggleSidebar() {
		sidebarCollapsed = !sidebarCollapsed;
		writeSidebarPreference(browserStorage(), sidebarCollapsed);
	}

	async function openMetric(action: string) {
		if (action === 'search') {
			setSection('search');
			return;
		}
		taskStatusFilter = action === 'failed' ? 'failed' : 'all';
		recordFocus = action === 'downloads' ? 'downloads' : 'tasks';
		taskCurrentScan = action !== 'downloads' && Boolean(overview?.counters.scan_id);
		setSection('tasks');
		await tick();
		document.getElementById(recordFocus === 'downloads' ? 'download-records' : 'task-records')?.scrollIntoView({ behavior: 'smooth', block: 'start' });
	}

  function toggleTheme() {
    theme = theme === 'system' ? 'light' : theme === 'light' ? 'dark' : 'system';
    writeStorageValue(browserStorage(), 'subtitlehub-theme', theme);
    applyTheme();
  }

	function reloadCurrentBundle() {
		const url = new URL(window.location.href);
		url.searchParams.set('_subtitlehub_reload', Date.now().toString());
		window.location.replace(url.toString());
	}

  function applyTheme() {
    if (theme === 'system') delete document.documentElement.dataset.theme;
    else document.documentElement.dataset.theme = theme;
  }

  function splitLines(value: string) {
    return value.split(/\r?\n/).map((item) => item.trim()).filter(Boolean);
  }

  function splitValues(value: string) {
    return value.split(/[\s,，]+/).map((item) => item.trim()).filter(Boolean);
  }

	function mediaStatusLabel(status: MediaStatusFilter) {
		return status === 'missing' ? missingChineseLabel : status === 'chinese' ? '已有外挂中文' :
			status === 'embedded' ? '有内嵌中文' : status === 'subtitle' ? '有外挂字幕' :
			status === 'manual' ? '仅手动处理' : status === 'ignored' ? '已忽略' : '全部视频';
	}

	function openMediaFolder(path: string) {
		const from = mediaFolderPath;
		const to = cleanMediaPath(path);
		mediaNavID = `MB-${Date.now()}-${++mediaNavSequence}`;
		void reportMediaBrowserEvent({
			event: 'nav', nav_id: mediaNavID, from, to,
			title: to ? mediaBaseName(to) : '媒体目录'
		});
		mediaFolderPath = to;
		mediaPage = 1;
		void reportMediaBrowserState(mediaNavID);
	}

	async function reportMediaBrowserEvent(payload: Record<string, unknown>) {
		try {
			await api('/api/admin/media/browser-event', { method: 'POST', body: JSON.stringify(payload) }, 5000);
		} catch {
			// Diagnostics must never block or alter normal media browsing.
		}
	}

	async function reportMediaBrowserState(navID: string) {
		await tick();
		if (navID !== mediaNavID) return;
		const model = mediaPageModel;
		const expectedCards = model.visibleUnits.flatMap(mediaUnitItems).length;
		const inconsistent = Boolean(model.operationCoverageError) ||
			(model.folders.length === 0 && model.filteredItems.length > 0 && expectedCards === 0);
		const candidates = inconsistent ? model.filteredItems.slice(0, 12).map((item) => ({
			path: item.path,
			directory_path: item.directory_path,
			anchor_path: mediaOperationAnchor(item.path, item.kind),
			kind: item.kind,
			media_id: item.media_id,
			series_key: item.series_key || ''
		})) : [];
		void reportMediaBrowserEvent({
			event: 'state', nav_id: navID, current_path: model.currentPath,
			catalog_items: mediaLibrary?.items.length || 0,
			scope_items: model.scopeItems.length,
			filtered_items: model.filteredItems.length,
			scope_units: model.scopeUnitCount,
			folders: model.folders.length,
			active_units: model.activeUnits.length,
			groups: model.groups.length,
			expected_cards: expectedCards,
			inconsistent,
			candidates
		});
		await new Promise<void>((resolve) => window.requestAnimationFrame(() => resolve()));
		if (navID !== mediaNavID) return;
		const operationCards = document.querySelectorAll(`[data-media-nav-id="${navID}"] .media-operation-card`).length;
		void reportMediaBrowserEvent({
			event: 'render', nav_id: navID, groups: model.groups.length,
			expected_cards: expectedCards, operation_cards: operationCards,
			inconsistent: operationCards !== expectedCards
		});
	}

	function setMediaView(view: MediaView) {
		mediaView = view;
		mediaPage = 1;
	}

	function clearMediaFilters() {
		mediaFilter = '';
		mediaStatus = 'all';
		mediaPage = 1;
	}

	function openParentMediaFolder() {
		const breadcrumbs = mediaPageModel.breadcrumbs;
		if (breadcrumbs.length > 1) openMediaFolder(breadcrumbs[breadcrumbs.length - 2].path);
	}

	function mediaImageURL(path?: string) {
		return path ? '/api/admin/media/image?path=' + encodeURIComponent(path) : '';
	}

	async function openFolderPicker(target: FolderPickerTarget) {
		folderPickerTarget = target;
		folderPickerSelected = splitLines(target === 'media' ? mediaRootsText : manualOnlyDirectoriesText).filter(canSelectScanDirectory);
		folderPickerOpen = true;
		const initialPath = folderPickerSelected[0] || '';
		if (!(await loadDirectory(initialPath)) && initialPath) await loadDirectory('');
	}

	async function loadDirectory(path = ''): Promise<boolean> {
		folderPickerLoading = true;
		folderPickerError = '';
		try {
			const listing = await api<DirectoryListing>('/api/admin/directories' + (path ? '?path=' + encodeURIComponent(path) : ''));
			folderPickerListing = { ...listing, roots: normalizeArray<DirectoryRoot>(listing?.roots), entries: normalizeArray<DirectoryEntry>(listing?.entries) };
			return true;
		} catch (error) {
			folderPickerError = messageOf(error);
			return false;
		} finally {
			folderPickerLoading = false;
		}
	}

	function canSelectScanDirectory(path: string) {
		path = cleanMediaPath(path);
		return Boolean(path && path !== '/' && path !== '/media');
	}

	function toggleFolderSelection(path: string) {
		path = cleanMediaPath(path);
		if (folderPickerSelected.includes(path)) {
			folderPickerSelected = folderPickerSelected.filter((item) => item !== path);
			return;
		}
		if (!canSelectScanDirectory(path)) {
			notify('不能选择 /media 根目录，请进入需要扫描的具体文件夹', 'error');
			return;
		}
		folderPickerSelected = [...folderPickerSelected, path].sort((a, b) => a.localeCompare(b, 'zh-CN', { numeric: true }));
	}

	function applyFolderPicker() {
		const value = folderPickerSelected.join('\n');
		if (folderPickerTarget === 'media') mediaRootsText = value;
		else manualOnlyDirectoriesText = value;
		folderPickerOpen = false;
	}

	function removeConfiguredPath(target: FolderPickerTarget, path: string) {
		const paths = splitLines(target === 'media' ? mediaRootsText : manualOnlyDirectoriesText).filter((item) => item !== path);
		if (target === 'media') mediaRootsText = paths.join('\n');
		else manualOnlyDirectoriesText = paths.join('\n');
	}

	function closeFolderPickerFromBackdrop(event: MouseEvent) {
		if (event.target === event.currentTarget) folderPickerOpen = false;
	}

	function configuredProviderRows(value: Config) {
		const removed = new Set(value.providers.removed_providers || []);
		return [
			{ id: 'subhd', name: 'SubHD Web', type: 'subhd', enabled: value.providers.subhd.enabled, builtin: true },
			{ id: 'assrt', name: 'ASSRT 射手网', type: 'assrt', enabled: value.providers.assrt.enabled, builtin: true },
			{ id: 'opensubtitles', name: 'OpenSubtitles', type: 'opensubtitles', enabled: value.providers.opensubtitles.enabled, builtin: true },
			...(value.providers.custom || []).map((provider) => ({
				id: provider.id, name: provider.name || provider.id, type: provider.type,
				enabled: provider.enabled, builtin: false
			}))
		].filter((provider) => !provider.builtin || !removed.has(provider.id));
	}

	function providerRemoved(id: string) {
		return Boolean(config?.providers.removed_providers?.includes(id));
	}

	function toggleProviderEditor(id: string) {
		expandedProviders = { ...expandedProviders, [id]: !expandedProviders[id] };
	}

	function orderedProviderRows(value: Config, purpose: 'search' | 'download') {
		const rows = configuredProviderRows(value);
		const byID = new Map(rows.map((row) => [row.id, row]));
		const configuredOrder = purpose === 'search' ? value.providers.search_order : value.providers.download_order;
		const order = [...(configuredOrder || []), ...rows.map((row) => row.id)];
		const seen = new Set<string>();
		return order.flatMap((id) => {
			if (seen.has(id) || !byID.has(id)) return [];
			seen.add(id);
			return [byID.get(id)!];
		});
	}

	function moveProvider(id: string, direction: -1 | 1, purpose: ProviderOrderPurpose) {
		if (!config) return;
		const orderRows = purpose === 'search' ? providerSearchOrderRows : providerDownloadOrderRows;
		const order = orderRows.map((provider) => provider.id);
		const index = order.indexOf(id);
		const target = index + direction;
		if (index < 0 || target < 0 || target >= order.length) return;
		[order[index], order[target]] = [order[target], order[index]];
		config = {
			...config,
			providers: {
				...config.providers,
				[purpose === 'search' ? 'search_order' : 'download_order']: order
			}
		};
	}

	function startProviderDrag(event: DragEvent, id: string, purpose: ProviderOrderPurpose) {
		draggedProvider = { id, purpose };
		if (event.dataTransfer) {
			event.dataTransfer.effectAllowed = 'move';
			event.dataTransfer.setData('text/plain', id);
		}
	}

	function dropProvider(targetID: string, purpose: ProviderOrderPurpose) {
		if (!config || !draggedProvider || draggedProvider.purpose !== purpose || draggedProvider.id === targetID) return;
		const rows = purpose === 'search' ? providerSearchOrderRows : providerDownloadOrderRows;
		const order = rows.map((provider) => provider.id).filter((id) => id !== draggedProvider?.id);
		const targetIndex = order.indexOf(targetID);
		if (targetIndex < 0) return;
		order.splice(targetIndex, 0, draggedProvider.id);
		config = {
			...config,
			providers: {
				...config.providers,
				[purpose === 'search' ? 'search_order' : 'download_order']: order
			}
		};
		draggedProvider = null;
	}

	function addCustomProvider() {
		if (!config) return;
		const uuid = typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
			? crypto.randomUUID().replace(/-/g, '')
			: Date.now().toString(36) + Math.random().toString(36).slice(2, 10);
		const id = 'custom-' + uuid.toLowerCase();
		const provider: CustomProvider = {
			id, name: '新字幕源', type: 'assrt', enabled: false,
			base_url: 'https://api.assrt.net', token: ''
		};
		config = {
			...config,
			providers: {
				...config.providers,
				custom: [...(config.providers.custom || []), provider],
				search_order: [...(config.providers.search_order || []), id],
				download_order: [...(config.providers.download_order || []), id]
			}
		};
		expandedProviders = { ...expandedProviders, [id]: true };
		notify('已添加字幕源，请选择协议并填写配置', 'success');
	}

	function updateCustomProviderName(index: number, event: Event) {
		if (!config) return;
		const custom = [...config.providers.custom];
		custom[index] = {
			...custom[index],
			name: (event.currentTarget as HTMLInputElement).value.slice(0, 40)
		};
		config = { ...config, providers: { ...config.providers, custom } };
	}

	function removeCustomProvider(id: string) {
		if (!config || !window.confirm('确定删除这个字幕源吗？保存配置后生效。')) return;
		config = {
			...config,
			providers: {
				...config.providers,
				custom: (config.providers.custom || []).filter((provider) => provider.id !== id),
				search_order: (config.providers.search_order || []).filter((providerID) => providerID !== id),
				download_order: (config.providers.download_order || []).filter((providerID) => providerID !== id)
			}
		};
		const nextExpanded = { ...expandedProviders };
		delete nextExpanded[id];
		expandedProviders = nextExpanded;
		notify('字幕源已从配置移除，请保存配置', 'success');
	}

	function removeBuiltInProvider(id: 'subhd' | 'assrt' | 'opensubtitles') {
		if (!config || !window.confirm('确定删除这个默认字幕源吗？保存后可通过“添加字幕源”重新添加同类协议。')) return;
		const providers = {
			...config.providers,
			removed_providers: [...new Set([...(config.providers.removed_providers || []), id])],
			search_order: (config.providers.search_order || []).filter((providerID) => providerID !== id),
			download_order: (config.providers.download_order || []).filter((providerID) => providerID !== id)
		};
		if (id === 'subhd') providers.subhd = {
			enabled: false, base_url: 'https://subhd.me', mirror_urls: ['https://subhd.one', 'https://subhd.top', 'https://subhd.cc'],
			cookie: '', cookie_configured: false, request_interval_seconds: 3, timeout_seconds: 30, cooldown_seconds: 120
		};
		if (id === 'assrt') providers.assrt = {
			enabled: false, base_url: 'https://api.assrt.net', token: '', token_configured: false
		};
		if (id === 'opensubtitles') providers.opensubtitles = {
			enabled: false, base_url: 'https://api.opensubtitles.com/api/v1',
			api_key: '', api_key_configured: false, username: '', username_configured: false, password: '', password_configured: false
		};
		config = { ...config, providers };
		const nextExpanded = { ...expandedProviders };
		delete nextExpanded[id];
		expandedProviders = nextExpanded;
		notify('默认字幕源已移除，请保存配置', 'success');
	}

	function updateCustomProviderType(index: number) {
		if (!config) return;
		const custom = [...config.providers.custom];
		const provider = { ...custom[index] };
		if (provider.type === 'assrt') provider.base_url = 'https://api.assrt.net';
		else if (provider.type === 'opensubtitles') provider.base_url = 'https://api.opensubtitles.com/api/v1';
		else {
			provider.base_url = 'https://subhd.me';
			provider.mirror_urls = ['https://subhd.one', 'https://subhd.top', 'https://subhd.cc'];
			provider.request_interval_seconds = 3;
			provider.timeout_seconds = 30;
			provider.cooldown_seconds = 120;
		}
		custom[index] = provider;
		config = { ...config, providers: { ...config.providers, custom } };
	}

	function updateSubHDMirrors(event: Event, customIndex?: number) {
		if (!config) return;
		const target = event.currentTarget as HTMLTextAreaElement;
		const mirror_urls = splitLines(target.value);
		if (customIndex === undefined) {
			config = {
				...config,
				providers: { ...config.providers, subhd: { ...config.providers.subhd, mirror_urls } }
			};
			return;
		}
		const custom = [...config.providers.custom];
		custom[customIndex] = { ...custom[customIndex], mirror_urls };
		config = { ...config, providers: { ...config.providers, custom } };
	}

  function setMediaStatus(status: MediaStatusFilter) {
    mediaStatus = status;
    mediaPage = 1;
  }

  function formatBytes(bytes: number) {
    if (bytes < 1024) return bytes + ' B';
    if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + ' KB';
    if (bytes < 1024 * 1024 * 1024) return (bytes / 1024 / 1024).toFixed(1) + ' MB';
    return (bytes / 1024 / 1024 / 1024).toFixed(1) + ' GB';
  }

	function mediaRefreshPhaseLabel(status?: MediaRefreshStatus) {
		if (!status) return '等待刷新';
		if (status.phase === 'inventory') return '正在核对文件变化';
		if (status.phase === 'metadata') return '正在更新媒体信息';
		if (status.phase === 'saving') return '正在保存索引';
		if (status.phase === 'complete') return '目录刷新完成';
		if (status.phase === 'error') return '目录刷新失败';
		return '正在刷新媒体目录';
	}

	function mediaRefreshPercent(status?: MediaRefreshStatus) {
		if (!status?.discovered) return 0;
		return Math.min(100, Math.round((status.processed / status.discovered) * 100));
	}

  function episodeLabel(item: MediaItem) {
    if (item.season && item.episode) return 'S' + String(item.season).padStart(2, '0') + 'E' + String(item.episode).padStart(2, '0');
    if (item.episode) return 'E' + String(item.episode).padStart(2, '0');
    return '';
  }

  function categoryLabel(category: MediaItem['category']) {
    if (category === 'chinese_movie') return '华语电影';
    if (category === 'tv') return '电视剧';
    if (category === 'anime') return '动漫';
    return '电影';
  }

  function notify(message: string, kind: 'success' | 'error') {
    toast = message;
    toastKind = kind;
    window.setTimeout(() => {
      if (toast === message) toast = '';
    }, 3600);
  }

  function messageOf(error: unknown) {
    return error instanceof Error ? error.message : String(error);
  }

	function closeUploadFromBackdrop(event: MouseEvent) {
		if (event.target === event.currentTarget) closeSubtitleUpload();
	}

	function providerErrorSummary(message: string) {
		const value = message.toLowerCase();
		if (value.includes('协议') || value.includes('malformed http')) return 'HTTP 协议异常';
		if (value.includes('鉴权') || value.includes('401') || value.includes('403')) return '鉴权失败';
		if (value.includes('频率') || value.includes('429') || value.includes('额度')) return '请求频率或额度受限';
		if (value.includes('解析') || value.includes('decode') || value.includes('unmarshal')) return '响应解析失败';
		if (value.includes('超时') || value.includes('timeout')) return '请求超时';
		if (value.includes('503') || value.includes('502') || value.includes('504') || value.includes('暂时不可用')) return '上游暂时不可用';
		return '字幕源请求失败';
	}

	function providerName(id: string) {
		return providerNames[id] || (config ? configuredProviderRows(config).find((provider) => provider.id === id)?.name : '') || id;
	}

	function notApplicable(message?: string) {
		return Boolean(message?.startsWith('不适用'));
	}

  function formatTime(value?: string) {
    if (!value || value.startsWith('0001-')) return '尚未运行';
    return new Intl.DateTimeFormat('zh-CN', {
      timeZone: 'Asia/Shanghai',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit'
    }).format(new Date(value));
  }

	function hasTimestamp(value?: string) {
		return Boolean(value && !value.startsWith('0001-'));
	}

  function uptime(seconds: number) {
    const days = Math.floor(seconds / 86400);
    const hours = Math.floor((seconds % 86400) / 3600);
    const minutes = Math.floor((seconds % 3600) / 60);
    return days ? days + ' 天 ' + hours + ' 小时' : hours ? hours + ' 小时 ' + minutes + ' 分' : minutes + ' 分钟';
  }

	function providerStateLabel(provider: ProviderStatus) {
		return ({
			healthy: '正常',
			degraded: '部分异常',
			unavailable: '暂时不可用',
			unchecked: hasTimestamp(provider.checked_at) ? '待验证' : '未检测',
			unconfigured: '未配置',
			disabled: '停用'
		} as Record<string, string>)[provider.state] || '未检测';
	}

  function themeLabel() {
    return theme === 'system' ? '跟随系统' : theme === 'light' ? '浅色' : '深色';
  }
</script>

<svelte:head>
  <title>{pageTitle} · SubtitleHub</title>
</svelte:head>

{#snippet taskMatchEvidence(task: Task)}
  {#if task.match_grade}<div><b>匹配等级</b><p>{task.match_grade.toUpperCase()}</p></div>{:else if task.score}<div><b>历史评分</b><p>{task.score}</p></div>{/if}
  {#if task.release_fit_level}<div><b>片源适配</b><p>{releaseFitStatusLabel(task.release_fit_level)}</p></div>{/if}
  <div class="chips">{#each matchEvidenceChips(task) as chip}<span class="evidence-chip" class:positive={chip.tone === 'positive'} class:negative={chip.tone === 'negative'} class:warning={chip.tone === 'warning'}>{chip.label}</span>{/each}</div>
  {#if task.match_grade_reasons?.length}<div><b>等级依据</b>{#each task.match_grade_reasons as reason}<p>{reason}</p>{/each}</div>{/if}
{/snippet}

{#snippet searchResultCard(result: SearchResult, rank: number)}
  <article class="result-card" class:low-confidence-card={searchResultConfidence(result, minimumMatchGrade, minimumScore) === "low"} class:identity-conflict-card={hasStrongIdentityConflict(result)}>
    <div
      class="score"
      class:excellent={result.match_grade === "s" && !hasStrongIdentityConflict(result)}
      class:low={searchResultConfidence(result, minimumMatchGrade, minimumScore) === "low" && !hasStrongIdentityConflict(result)}
      class:conflict={hasStrongIdentityConflict(result)}
    >
      <strong>{result.match_grade ? (result.match_grade === "reject" ? "!" : result.match_grade.toUpperCase()) : "—"}</strong><span>{searchResultStatusLabel(result)}</span>
    </div>
    <div class="result-content">
      <div class="result-title">
        <span class="rank">#{rank}</span>
        <h3>{result.title || result.file_name}</h3>
      </div>
      <p>{result.release || result.file_name}</p>
      <div class="chips">
        <span class="release-level" class:positive={result.release_fit_level === "exact" || result.release_fit_level === "good"} class:mixed={result.release_fit_level === "mixed"} class:conflict={result.release_fit_level === "conflict"}>{releaseFitStatusLabel(result.release_fit_level)}</span><span>{result.provider_name || providerName(result.provider)}</span><span>{result.language}</span><span>{result.format.toUpperCase()}</span>
        {#if result.trusted}<span>Trusted</span>{/if}{#if result.ai_translated || result.machine_translated}<span>机器/AI 翻译</span>{/if}{#if result.hearing_impaired}<span>听障标注</span>{/if}
        {#if result.rating}<span>★ {result.rating.toFixed(1)}</span>{/if}
        {#each matchEvidenceChips(result).slice(0, 4) as chip}
          <span
            class="evidence-chip"
            class:positive={chip.tone === 'positive'}
            class:negative={chip.tone === 'negative'}
            class:warning={chip.tone === 'warning'}
            class:identity-evidence={chip.category === 'identity'}
            class:release-evidence={chip.category === 'release'}
            class:method-evidence={chip.category === 'method'}
          >{chip.label}</span>
        {/each}
      </div>
      <details>
        <summary>匹配依据</summary>
        <div class="match-reason-groups">
          <p><b>身份：</b>{result.match_grade_reasons.join(' · ') || '未提供结构化身份说明'}</p>
          <p><b>片源：</b>{releaseFitStatusLabel(result.release_fit_level)}</p>
          <p>Source {result.release_fit?.source || 'unknown'} · Resolution {result.release_fit?.resolution || 'unknown'} · Release Group {result.release_fit?.release_group || 'unknown'} · Edition {result.release_fit?.edition || 'unknown'}</p>
          <p><b>字幕偏好：</b>{result.language} · {result.format.toUpperCase()}{result.trusted ? ' · Trusted' : ''}{result.machine_translated || result.ai_translated ? ' · 机器/AI 翻译' : ''}{result.hearing_impaired ? ' · 听障标注' : ''}</p>
          {#each matchEvidenceChips(result) as chip}<span class="detail-evidence">{chip.label}</span>{/each}
        </div>
      </details>
    </div>
    <button class="button secondary compact" disabled={savingFileID > 0} on:click={() => saveDownload(result)}>
      {savingFileID === result.file_id ? '保存中…' : manualTarget ? '保存到视频旁' : '保存到下载目录'}
    </button>
  </article>
{/snippet}

{#snippet navIcon(id: Section)}
  <svg class="navigation-icon" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
    {#if id === 'overview'}<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>
    {:else if id === 'search'}<circle cx="10.5" cy="10.5" r="6.5"/><path d="m16 16 4.5 4.5"/>
    {:else if id === 'tasks'}<rect x="5" y="4" width="14" height="17" rx="2"/><path d="M9 4V2h6v2M9 10h6M9 15h6"/>
    {:else}<circle cx="12" cy="12" r="3"/><path d="m9 3-.6 3-2 .9-2.6-1.6-2 3.4L4 11v2l-2.2 2.3 2 3.4 2.6-1.6 2 .9.6 3h4l.6-3 2-.9 2.6 1.6 2-3.4L18 13v-2l2.2-2.3-2-3.4-2.6 1.6-2-.9-.6-3z" transform="translate(1 0)"/>{/if}
  </svg>
{/snippet}

{#snippet scanButton(prominent: boolean)}
  <button class="button {prominent ? 'primary' : 'secondary'} scan-action" type="button" aria-label={scanning ? '扫描中' : '立即扫描'} title={scanning ? '扫描中' : '执行自动范围的字幕扫描（不是刷新媒体索引）'} disabled={scanning} on:click={startScan}>
          <svg class="scan-action-icon" class:spin={scanning} aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M20 7v5h-5"/><path d="M20 12a8 8 0 1 0-2.3 5.7"/></svg>
          <span>{scanning ? '扫描中' : '立即扫描'}</span>
        </button>
{/snippet}

{#snippet metricIcon(tone: string)}
  <svg class="metric-icon" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
    {#if tone === 'blue'}<rect x="4" y="3" width="16" height="18" rx="2"/><path d="M8 3v18M16 3v18M4 9h4M4 15h4M16 9h4M16 15h4"/>
    {:else if tone === 'violet'}<circle cx="12" cy="12" r="9"/><path d="m8 12 3 3 5-6"/>
    {:else if tone === 'green'}<path d="M12 3v12m-5-5 5 5 5-5M4 16v4h16v-4"/>
    {:else}<circle cx="12" cy="12" r="9"/><path d="M12 7v6m0 4h.01"/>{/if}
  </svg>
{/snippet}

<div class="app-shell" class:sidebar-collapsed={effectiveSidebarCollapsed}>
  <aside id="app-sidebar" class="sidebar" class:collapsed={effectiveSidebarCollapsed}>
    <div class="brand">
      <div class="brand-mark">S</div>
      <div class="brand-copy">
        <strong>SubtitleHub</strong>
        <small>个人字幕服务</small>
      </div>
    </div>
	<button
		class="sidebar-toggle"
		type="button"
		aria-label={effectiveSidebarCollapsed ? '展开侧栏' : '折叠侧栏'}
		aria-controls="app-sidebar"
		aria-expanded={!effectiveSidebarCollapsed}
		title={compactSidebarViewport ? '当前窗口宽度下自动使用紧凑侧栏' : effectiveSidebarCollapsed ? '展开侧栏' : '折叠侧栏'}
		disabled={compactSidebarViewport}
		on:click={toggleSidebar}
	>
		<span aria-hidden="true">{effectiveSidebarCollapsed ? '›' : '‹'}</span>
	</button>

    <nav aria-label="主要导航">
      {#each navigation as item}
        <button
			class:active={section === item.id}
			aria-current={section === item.id ? 'page' : undefined}
			aria-label={item.label}
			data-label={item.label}
			on:click={() => setSection(item.id)}
		>
          <span class="nav-icon">{@render navIcon(item.id)}</span>
		  <span class="nav-label">{item.label}</span>
        </button>
      {/each}
    </nav>

    <div class="sidebar-status" title={overview ? '服务运行中 · ' + versionLabel : '正在连接'}>
      <div class="status-line">
        <span class:online={overview} class="status-dot"></span>
		<span class="sidebar-status-label">{overview ? '服务运行中' : '正在连接'}</span>
      </div>
		<div class="version sidebar-version" title={versionLabel}>{shortVersion} · 北京时间</div>
    </div>
  </aside>

  <main>
    <header class="topbar">
      <div class="topbar-title" aria-label="SubtitleHub 版本信息">
        <div class="topbar-brand-mark" aria-hidden="true">S</div>
        <div class="topbar-brand-name">SubtitleHub</div>
        <span class:warning={versionMismatch} class="topbar-version" title={versionLabel}>{shortVersion}</span>
      </div>
      <div class="top-actions">
        <button class="icon-button" type="button" aria-label={'切换主题，当前：' + themeLabel()} title={'主题：' + themeLabel()} on:click={toggleTheme}>
          <svg class="navigation-icon" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
            {#if theme === 'dark'}<path d="M20.5 14.5A8.7 8.7 0 0 1 9.5 3.5a9 9 0 1 0 11 11z"/>
            {:else if theme === 'light'}<circle cx="12" cy="12" r="4"/><path d="M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M19 5l-1.5 1.5m-11 11L5 19"/>
            {:else}<circle cx="12" cy="12" r="8"/><path d="M12 4a8 8 0 0 1 0 16z" fill="currentColor" stroke="none"/>{/if}
          </svg>
        </button>
      </div>
    </header>

	{#if versionMismatch && overview}
	  <section class="version-mismatch" role="alert">
		<div>
		  <strong>检测到页面版本与服务版本不一致</strong>
		  <span>服务 v{overview.version} · 页面 v{frontendVersion}</span>
		  {#if frontendBundle && overview.web_bundle && frontendBundle !== overview.web_bundle}
			<code>服务资源 {overview.web_bundle} · 当前资源 {frontendBundle}</code>
		  {/if}
		</div>
		<button class="button secondary" on:click={reloadCurrentBundle}>重新载入</button>
	  </section>
	{/if}

    <div class="content">
      {#if section === 'overview'}
        <section class="page-intro workspace-intro">
          <div><h1>{pageTitle}</h1><p>查看服务状态、字幕扫描、下载与字幕源运行情况。</p></div>
        </section>
        {#if overviewLoading && !overview}
          <div class="loading-grid" aria-label="正在加载运行概览">
            <div></div><div></div><div></div><div></div>
          </div>
        {:else if overview}
          {#if overviewError}
            <div class="inline-error page-error">
              <span>概览刷新失败，当前显示上次成功数据：{overviewError}</span>
              <button on:click={refreshOverview}>重试</button>
            </div>
          {/if}
        <section class="hero" aria-label="服务运行状态">
          <div class="hero-status">
            <span class="hero-kicker">NAS 字幕管理</span>
			<div class="hero-status-title">
			  <span class:active={overview.scanning} class="hero-status-dot"></span>
			  <h2>{overview.scanning ? '正在扫描媒体库' : '服务运行中'}</h2>
			</div>
          </div>
          <div class="hero-meta">
			<span><small>运行时长</small><strong>{uptime(overview.uptime_seconds)}</strong></span>
			<span><small>{overview.scanning ? '本次扫描开始' : '上次扫描'}</small><strong>{formatTime(overview.counters.last_scan_at)}</strong></span>
          </div>
          <div class="hero-actions">{@render scanButton(false)}</div>
        </section>

        <section class="metric-grid">
          {#each metrics as metric}
            <button class="metric-card {metric.tone}" on:click={() => openMetric(metric.action)}>
              <span class="metric-symbol">{@render metricIcon(metric.tone)}</span>
              <span class="metric-label">{metric.label}</span>
              <strong>{metric.value}</strong>
              <small>{metric.hint} <b>→</b></small>
            </button>
          {/each}
        </section>

        <section class="panel">
            <div class="panel-heading">
              <div>
                <span class="section-tag">PROVIDERS</span>
                <h3>字幕源状态</h3>
              </div>
				<div class="panel-heading-actions">
					<button class="text-button" disabled={testingProviders} on:click={testProviders}>{testingProviders ? '检测中…' : '检测全部'}</button>
					<button class="text-button" on:click={() => setSection('settings')}>管理字幕源 →</button>
				</div>
            </div>
            <div class="provider-list">
              {#each overview.provider_status as provider}
				{@const runtimeSummary = providerRuntimeSummary(provider)}
                <div class="provider-row">
                  <div class="provider-icon">{provider.kind === 'subhd' ? 'S' : provider.kind === 'assrt' ? '射' : 'O'}</div>
                  <div class="provider-name">
                    <strong>{provider.name}</strong>
					<small class="provider-summary">{provider.message}{hasTimestamp(provider.checked_at) ? ' · ' + formatTime(provider.checked_at) : ''}</small>
					{#if runtimeSummary}<small class="provider-runtime-summary">{runtimeSummary}</small>{/if}
					<div class="provider-capabilities">
						<span class:ok={hasTimestamp(provider.search_checked_at) && provider.search_healthy} class:bad={hasTimestamp(provider.search_checked_at) && !provider.search_healthy}>
							搜索：{provider.search_message || '待检测'}
						</span>
						<span class:ok={provider.auth_verified && provider.auth_healthy} class:bad={provider.auth_verified && !provider.auth_healthy} class:missing={!provider.auth_verified && !notApplicable(provider.auth_message)} class:not-applicable={notApplicable(provider.auth_message)}>
							鉴权：{provider.auth_message || '待检测'}
						</span>
						<span class:ok={provider.link_verified && provider.link_healthy} class:bad={provider.link_verified && !provider.link_healthy} class:missing={!provider.link_verified && !notApplicable(provider.link_message)} class:not-applicable={notApplicable(provider.link_message)}>
							下载链接：{provider.link_message || '待验证'}
						</span>
						<span class:ok={provider.file_verified && provider.file_healthy} class:bad={provider.file_verified && !provider.file_healthy} class:missing={!provider.file_verified && !notApplicable(provider.file_message)} class:not-applicable={notApplicable(provider.file_message)}>
							文件获取：{provider.file_message || '待验证'}
						</span>
					</div>
				  </div>
				  <span class="health-pill {provider.state || 'unchecked'}">
					{providerStateLabel(provider)}
				  </span>
                </div>
              {/each}
            </div>
        </section>

        <section class="panel">
          <div class="panel-heading">
            <div>
              <span class="section-tag">ACTIVITY</span>
              <h3>最近任务</h3>
            </div>
            <button class="text-button" on:click={() => setSection('tasks')}>查看全部 →</button>
          </div>
          {#if overview.recent_tasks.length}
            <div class="activity-list">
              {#each overview.recent_tasks as task}
                <div class="activity-row">
                  <span class="task-state {task.status}"></span>
                  <div>
                    <strong>{taskTypeLabel(task.type)}</strong>
					<small>{task.message}{(task.occurrences || 1) > 1 ? ' · 影响 ' + task.occurrences + ' 个视频' : ''}</small>
                  </div>
                  <span class="activity-target" title={task.target}>{task.target || '—'}</span>
                  <time>{formatTime(task.started_at)}</time>
                </div>
              {/each}
            </div>
          {:else}
            <div class="empty-state"><b>暂无任务</b><span>在运行概览点击“立即扫描”后，字幕扫描与处理记录会显示在这里；刷新媒体目录只更新索引。</span></div>
          {/if}
        </section>
        {:else}
          <section class="load-error panel">
            <div class="error-symbol">!</div>
            <h2>运行概览加载失败</h2>
            <p>{overviewError || '暂时无法连接 SubtitleHub 管理接口。'}</p>
            <button class="button primary" on:click={refreshOverview}>重新加载概览</button>
          </section>
        {/if}
      {:else if section === 'search'}
        {#if searchMode === 'library'}
          <section class="page-intro workspace-intro">
            <div><h1>{pageTitle}</h1><p>媒体字幕库 · 浏览媒体文件、搜索字幕与管理已有字幕。</p></div>
          </section>
          <section class="panel media-command-panel" aria-label="媒体字幕库操作">
            <div class="panel-heading media-command-heading"><div><h3>媒体字幕库</h3><small>电影单片显示，电视剧与动漫按整部剧折叠汇总。</small></div></div>
			<div class="page-actions media-command-actions">
              <div class="command-group" role="group" aria-label="视图与字幕管理">
			  <div class="media-view-switch" aria-label="媒体显示方式">
				<button class:active={mediaView === 'folders'} on:click={() => setMediaView('folders')}>按文件夹</button>
				<button class:active={mediaView === 'all'} on:click={() => setMediaView('all')}>全部媒体</button>
			  </div>
			  <button class="button secondary" on:click={() => openManualSearch()}>手动搜索</button>
			  <button class="button secondary" disabled={!mediaPageModel.scopeItems.some(item => !discActionsBlocked(item))} on:click={() => openSubtitleManager(mediaPageModel.scopeItems, `管理“${mediaPageModel.scopeLabel}”的字幕`)}>批量字幕管理</button>
			  </div>
              <div class="command-group index-command-group" role="group" aria-label="媒体索引与字幕扫描">
              <button class="button secondary" disabled={mediaRefreshStarting || mediaLibrary?.refreshing} on:click={() => startMediaRefresh(false)}>
				{mediaLibrary?.refreshing ? '后台刷新中…' : mediaRefreshStarting ? '启动中…' : '刷新变更'}
			  </button>
			  <button class="text-button" disabled={mediaRefreshStarting || mediaLibrary?.refreshing} on:click={() => startMediaRefresh(true)}>完整重建</button>
              {@render scanButton(true)}
              </div>
            </div>
          </section>

		  {#if mediaLibrary?.refreshing || mediaLibrary?.refresh?.running}
			<section class="media-refresh-banner" aria-live="polite">
			  <div><strong>{mediaRefreshPhaseLabel(mediaLibrary.refresh)}</strong><span>{mediaLibrary.refresh.processed || 0} / {mediaLibrary.refresh.discovered || 0} 个视频 · 新增 {mediaLibrary.refresh.added || 0} · 变更 {mediaLibrary.refresh.updated || 0} · 复用 {mediaLibrary.refresh.reused || 0}</span></div>
			  <b>{mediaRefreshPercent(mediaLibrary.refresh)}%</b>
			  <i style={'--progress:' + mediaRefreshPercent(mediaLibrary.refresh) + '%'}></i>
			</section>
		  {:else if mediaLibrary?.index_stale}
			<div class="inline-warning"><span>当前显示上次索引；后台将自动核对最近的文件变化。</span></div>
		  {/if}

          {#if mediaLibrary}
            <section class="media-summary">
              <div><span>视频总数</span><strong>{mediaPageModel.stats.total}</strong><small>{mediaPageModel.scopeLabel}</small></div>
			  <div class="green"><span>{embeddedCoverageKnown ? '有中文字幕' : '已有外挂中文'}</span><strong>{embeddedCoverageKnown ? mediaPageModel.stats.withChineseCoverage : mediaPageModel.stats.withChinese}</strong><small>{embeddedCoverageKnown ? `外挂 ${mediaPageModel.stats.withChinese} · 内嵌 ${mediaPageModel.stats.embeddedChinese}（可能重叠）` : `仅统计外挂 · ${mediaPageModel.scopeLabel}`}</small></div>
			  <div class="amber"><span>{missingChineseLabel}</span><strong>{mediaPageModel.stats.missingChinese}</strong><small>{missingChineseHint} · {mediaPageModel.scopeLabel}</small></div>
			  <div title="定时扫描只会自动处理这个范围"><span>自动搜索范围</span><strong>{mediaPageModel.stats.autoEligible}</strong><small>{mediaPageModel.stats.manualOnly} 个仅手动 · {mediaPageModel.stats.ignored} 个已忽略</small></div>
            </section>
			{#if mediaLibrary.embedded_detection_error}
			  <div class="inline-warning"><span>当前只按外挂中文字幕统计；内嵌检测不可用：{mediaLibrary.embedded_detection_error}</span><button on:click={() => setSection('settings')}>检查设置</button></div>
			{:else if !mediaLibrary.embedded_detection_enabled}
			  <div class="inline-warning"><span>内嵌中文字幕识别未开启，因此“缺外挂中文”不代表视频一定没有中文字幕。</span><button on:click={() => setSection('settings')}>开启检测</button></div>
			{/if}
            {#each mediaLibrary.roots.filter((root) => !root.available || root.error) as root}
              <div class="inline-error page-error">
                <span>媒体目录 <code>{root.path}</code> 读取异常：{root.error || '目录不可用'}</span>
                <button on:click={() => setSection('settings')}>检查设置</button>
              </div>
            {/each}
            {#if mediaLibrary.truncated}
              <div class="inline-warning"><span>媒体文件超过 20,000 个，当前列表只显示前 20,000 个。</span></div>
            {/if}
          {/if}

          <section class="panel media-library-panel">
            <div class="media-toolbar">
              <label class="media-filter-input">
                <span>筛选视频或字幕文件</span>
                <input bind:value={mediaFilter} on:input={() => mediaPage = 1} placeholder="输入片名、目录或字幕名" />
              </label>
			  <div class="media-filter-stack">
				<small class="media-filter-result">{mediaStatusLabel(mediaStatus)} · 当前条件命中 {mediaPageModel.filteredVideoCount} 个视频</small>
				{#key mediaPageModel.counterKey}
				  <div class="media-status-filter" aria-label="字幕状态筛选">
                    <button class:active={mediaStatus === 'missing'} on:click={() => setMediaStatus('missing')}>{missingChineseLabel} {mediaPageModel.stats.missingChinese}</button>
                    <button class:active={mediaStatus === 'chinese'} on:click={() => setMediaStatus('chinese')}>已有外挂中文 {mediaPageModel.stats.withChinese}</button>
				    <button class:active={mediaStatus === 'embedded'} disabled={!embeddedCoverageKnown} title={embeddedCoverageKnown ? '筛选有可选择内嵌中文字幕的视频' : '内嵌字幕尚未检测'} on:click={() => setMediaStatus('embedded')}>内嵌中文 {embeddedCoverageKnown ? mediaPageModel.stats.embeddedChinese : '未检测'}</button>
                    <button class:active={mediaStatus === 'subtitle'} on:click={() => setMediaStatus('subtitle')}>有字幕 {mediaPageModel.stats.withSubtitle}</button>
                    <button class:active={mediaStatus === 'manual'} on:click={() => setMediaStatus('manual')}>仅手动 {mediaPageModel.stats.manualOnly}</button>
				    <button class:active={mediaStatus === 'ignored'} on:click={() => setMediaStatus('ignored')}>已忽略 {mediaPageModel.stats.ignored}</button>
				    <button class:active={mediaStatus === 'all'} on:click={() => setMediaStatus('all')}>全部 {mediaPageModel.stats.total}</button>
				  </div>
				{/key}
			  </div>
            </div>
            {#if mediaError && mediaLibrary}
			  <div class="inline-error"><span>目录刷新失败，当前显示上次结果：{mediaError}</span><button on:click={() => startMediaRefresh(false)}>重试</button></div>
            {/if}
			{#if mediaPageModel.operationCoverageError}
			  <div class="inline-error"><span>{mediaPageModel.operationCoverageError}。请执行“完整重建”并查看容器日志。</span><button on:click={() => startMediaRefresh(true)}>完整重建</button></div>
			{/if}
			{#if (mediaLoading && !mediaLibrary) || (mediaLibrary && !mediaLibrary.index_ready && mediaLibrary.refreshing)}
              <div class="panel-loader media-list-loader" aria-label="正在读取媒体目录">
                <span></span><span></span><span></span><span></span><span></span>
				<small>{mediaLibrary ? mediaRefreshPhaseLabel(mediaLibrary.refresh) + '，首次建立索引完成后会自动显示。' : '正在读取上次媒体索引…'}</small>
              </div>
            {:else if mediaError && !mediaLibrary}
              <div class="load-error compact-error">
                <div class="error-symbol">!</div>
                <h2>媒体目录读取失败</h2>
                <p>{mediaError}</p>
				<button class="button primary" on:click={() => startMediaRefresh(false)}>重新读取</button>
              </div>
			{:else if mediaLibrary}
			  {#key mediaPageModel.resultKey}
			  {#if mediaView === 'folders'}
				<div class="media-folder-browser">
				  <nav class="media-breadcrumbs" aria-label="媒体目录路径">
					{#each mediaPageModel.breadcrumbs as crumb, index (crumb.path)}
					  {#if index}<span>›</span>{/if}
					  <button class:current={index === mediaPageModel.breadcrumbs.length - 1} on:click={() => openMediaFolder(crumb.path)}>{crumb.label}</button>
					{/each}
				  </nav>
				  {#if mediaPageModel.folders.length}
					<div class="media-folder-grid">
					  {#each mediaPageModel.folders as folder (folder.path)}
						<button class="media-folder-card" on:click={() => openMediaFolder(folder.path)}>
						  <span class="media-folder-cover">
							<span class="folder-cover-fallback">▰</span>
							{#if folder.posterPath}<img src={mediaImageURL(folder.posterPath)} alt="" loading="lazy" on:error={(event) => (event.currentTarget as HTMLImageElement).classList.add('failed')} />{/if}
						  </span>
						  <span class="media-folder-copy">
							<strong>{folder.name}</strong>
							<small title={folder.path}>{folder.path}</small>
							<span class="folder-stat-line">
							  <b>{folder.matchedVideos} 个匹配 · 共 {folder.totalVideos}</b>
								  <em>{folder.chinese} {embeddedCoverageKnown ? '有中文字幕' : '已有外挂中文'}</em>
								  <em class:attention={folder.missing > 0}>{folder.missing} {missingChineseLabel}</em>
							  {#if folder.manualOnly}<em>{folder.manualOnly} 仅手动处理</em>{/if}
							</span>
							{#if folder.matchedVideos !== folder.totalVideos}<small class="folder-match-count">当前筛选命中 {folder.matchedVideos} 个视频</small>{/if}
						  </span>
						  <span class="folder-enter">›</span>
						</button>
					  {/each}
					</div>
				  {/if}
				</div>
			  {/if}
			  {#if mediaPageModel.groups.length}
			  <div class="media-directory-list" class:folder-leaf-list={mediaView === 'folders'} data-media-nav-id={mediaNavID}>
				{#each mediaPageModel.groups as group (group.key)}
                  <section class="media-directory-group">
                    <header class="media-directory-heading">
                      <span class="folder-icon">▰</span>
                      <div><h3>{group.label}</h3><code title={group.path}>{group.path}</code></div>
                      <b>{group.units.reduce((count, unit) => count + mediaUnitItems(unit).length, 0)} 个匹配视频</b>
                    </header>
                    <div class="media-list">
                      {#each group.units as unit (unit.key)}
                        <RenderBoundary section="media" entityId={unit.key} onError={reportRenderError}>
                        {#if unit.type === 'series'}
						  <article class="media-series-card">
							<details class="series-details">
							<summary class="series-summary">
							  <span class="series-art">
								<span>{unit.items[0]?.category === 'anime' ? '漫' : '剧'}</span>
								{#if mediaUnitPoster(unit)}<img src={mediaImageURL(mediaUnitPoster(unit))} alt="" loading="lazy" on:error={(event) => (event.currentTarget as HTMLImageElement).classList.add('failed')} />{/if}
							  </span>
							  <div class="series-heading">
								<span>{categoryLabel(unit.items[0]?.category || 'tv')} · {unit.manualOnly ? '仅手动策略' : '允许自动下载'}</span>
								<h3>{unit.title}</h3>
								<small>{unit.items.length} 集 · 当前筛选命中 {unit.visibleItems.length} 集</small>
								{#if unit.items[0]?.overview}<p>{unit.items[0].overview}</p>{/if}
							  </div>
                              <div class="series-stats">
                                <span><b>{unit.chinese}</b> {embeddedCoverageKnown ? '有中文字幕' : '已有外挂中文'}</span>
                                <span class:attention={unit.missing > 0}><b>{unit.missing}</b> {missingChineseLabel}</span>
                                {#if unit.manualOnly}<span class="manual-policy"><b>{unit.manualOnly}</b> 仅手动</span>{/if}
                              </div>
							  <span class="series-chevron">⌄</span>
							</summary>
							<div class="series-policy-actions">
							  <span>{unit.items[0].ignored ? '整部剧已忽略，不计入统计和自动扫描' : '忽略设置按整部剧生效，不会逐集重复配置'}</span>
							  <button class="text-button" on:click={() => openSubtitleManager(unit.items, `管理《${unit.title}》的字幕`)}>管理已有字幕</button>
							  <button class="text-button" on:click={() => openSubtitleUpload(unit.items[0], 'series')}>批量上传字幕</button>
							  <button class="text-button" disabled={mediaBusy[unit.items[0].path]} on:click={() => toggleMediaIgnored(unit.items[0])}>{unit.items[0].ignored ? '恢复整部剧' : '忽略整部剧'}</button>
							</div>
                            <div class="episode-list">
                                {#each unit.visibleItems as item (item.path)}
                                  <div class:missing={!hasChineseSubtitleCoverage(item)} class:manual-only={item.manual_only} class:recently-updated={recentlyUpdatedMediaPath === item.path} class="media-episode-row media-operation-card">
                                    <div class="episode-identity">
                                      <span class:ready={hasChineseSubtitleCoverage(item)} class:other={item.has_subtitle && !hasChineseSubtitleCoverage(item)} class:manual-only={item.manual_only} class="subtitle-status-dot"></span>
                                      <strong>{episodeLabel(item) || '单集'}</strong>
									  <div><span title={item.path}>{item.episode_title || item.name}</span><small>{item.name} · {item.resolution?.toUpperCase() || '未知清晰度'} · {formatBytes(item.size_bytes)}</small></div>
                                    </div>
                                    <div class="episode-subtitle-state">
									  <strong>{item.ignored ? '整部剧已忽略' : item.has_chinese_subtitle ? '已有外挂中文字幕' : item.has_embedded_chinese_subtitle ? '有可选择的内嵌中文' : item.has_subtitle ? '只有其他外挂字幕' : '没有外挂字幕'}{item.manual_only && !item.ignored ? ' · 仅手动' : ''}</strong>
                                      <small title={item.subtitles.map((subtitle) => subtitle.path + '\n判断：' + (subtitle.detection || '未记录')).join('\n\n')}>{item.subtitles.length ? item.subtitles.map((subtitle) => subtitle.name).join(' · ') : '尚无字幕文件'}</small>
                                    </div>
                                    <div class="episode-actions">
                                      <button class="button primary compact" disabled={mediaBusy[item.path]} on:click={() => downloadForMedia(item)}>{mediaBusy[item.path] ? '下载中…' : item.has_chinese_subtitle ? '重新匹配' : '下载字幕'}</button>
									  <button class="text-button" disabled={mediaBusy[item.path]} on:click={() => openManualSearch(item)}>手动选择</button>
									  <button class="text-button" disabled={mediaBusy[item.path]} on:click={() => openSubtitleUpload(item)}>上传字幕</button>
									  <button class="text-button" on:click={() => openSubtitleManager([item])}>管理已有字幕</button>
                                    </div>
                                    {#if mediaActionErrors[item.path]}
                                      <div class="media-action-error"><span>{mediaActionErrors[item.path]}</span><button on:click={() => openManualSearch(item)}>改为手动选择</button></div>
                                    {/if}
                                  </div>
                                {/each}
							</div>
							</details>
                          </article>
						{:else}
						  <article class:missing={!hasChineseSubtitleCoverage(unit.item) && !unit.item.ignored} class:manual-only={unit.item.manual_only} class:ignored={unit.item.ignored} class:recently-updated={recentlyUpdatedMediaPath === unit.item.path} class="media-item media-operation-card">
							<div class="media-poster">
							  <span>{unit.item.category === 'chinese_movie' ? '华' : '影'}</span>
							  {#if unit.item.poster_path}<img src={mediaImageURL(unit.item.poster_path)} alt="" loading="lazy" on:error={(event) => (event.currentTarget as HTMLImageElement).classList.add('failed')} />{/if}
							</div>
							<div class="media-video">
                              <div class="media-title-line">
                                <span class:ready={hasChineseSubtitleCoverage(unit.item)} class:other={unit.item.has_subtitle && !hasChineseSubtitleCoverage(unit.item)} class:manual-only={unit.item.manual_only} class="subtitle-status-dot"></span>
                                <h3>{unit.item.title || unit.item.name}</h3>
                              </div>
							  <p title={unit.item.path}>{unit.item.container_kind === 'bluray_bdmv' ? unit.item.directory : unit.item.relative_path}</p>
                              {#if unit.item.container_kind === 'bluray_bdmv'}
                                <div class="bluray-info">
                                  <strong>Blu-ray 原盘 · {discStatus(unit.item)}</strong>
                                  <span>{discDuration(unit.item.duration_seconds)} · {unit.item.clip_paths?.length || 0} 个片段{unit.item.selected_playlist_id ? ' · 主播放列表 ' + unit.item.selected_playlist_id : ''}</span>
                                  {#if unit.item.disc_diagnostic}<small>{unit.item.disc_diagnostic}</small>{/if}
                                  {#if unit.item.playlist_candidates?.length}
                                    <details class="bluray-playlists">
                                      <summary>{discActionsBlocked(unit.item) ? '选择主影片版本' : '更改主影片版本'}</summary>
                                      <div class="bluray-playlist-options">
                                        {#each unit.item.playlist_candidates as playlist (playlist.id)}
                                          <button class:selected={playlist.id === unit.item.selected_playlist_id} disabled={mediaBusy[unit.item.path]} on:click={() => selectDiscPlaylist(unit.item,playlist.id)}>
                                            <b>MPLS {playlist.id}</b><span>{discDuration(playlist.duration_seconds)} · {playlist.clip_count} 个片段{playlist.multi_angle ? ' · 主角度' : ''}</span>
                                          </button>
                                        {/each}
                                      </div>
                                    </details>
                                  {/if}
                                </div>
                              {/if}
							  {#if unit.item.overview}<p class="media-overview">{unit.item.overview}</p>{/if}
                              <div class="media-meta">
                                <span>{categoryLabel(unit.item.category)}</span>
                                {#if unit.item.year}<span>{unit.item.year}</span>{/if}
                                {#if unit.item.resolution}<span>{unit.item.resolution.toUpperCase()}</span>{/if}
                                {#if unit.item.source}<span>{unit.item.source.toUpperCase()}</span>{/if}
                                <span>{formatBytes(unit.item.size_bytes)}</span>
                                {#if unit.item.metadata_source}<span title={unit.item.metadata_source}>NFO</span>{/if}
                              </div>
                            </div>
                            <div class="media-subtitle-state">
							  <strong>{unit.item.ignored ? '已手动忽略' : unit.item.has_chinese_subtitle ? '已有外挂中文字幕' : unit.item.has_embedded_chinese_subtitle ? '有可选择的内嵌中文' : unit.item.has_subtitle ? '只有其他外挂字幕' : '没有外挂字幕'}{unit.item.manual_only && !unit.item.ignored ? ' · 仅手动' : ''}</strong>
							  {#if unit.item.has_embedded_subtitle}<small>{(unit.item.embedded_subtitles || []).map(embeddedSubtitleLabel).join(' · ')}</small>{/if}
                              {#if unit.item.subtitles.length}
                                <div class="subtitle-files">
                                  {#each unit.item.subtitles as subtitle}
                                    <span class:chinese={subtitle.chinese} title={subtitle.path + '\n判断：' + (subtitle.detection || '未记录')}>
                                      <b>{subtitle.format.toUpperCase()}</b>
                                      {subtitle.language === 'und' ? '未识别' : subtitle.language}
                                      <em>{subtitle.name}</em>
									  <i>{subtitle.detection || '未记录判断依据'}</i>
                                    </span>
                                  {/each}
                                </div>
                              {:else}
                                <small>{unit.item.manual_only ? '不会参与定时自动下载，可随时手动下载' : unit.item.container_kind === 'bluray_bdmv' ? '字幕将保存到电影目录，不写入 STREAM' : '将下载为与视频同名的 .zh-CN 字幕'}</small>
                              {/if}
                            </div>
                            <div class="media-item-actions">
                              <button class="button primary compact" disabled={mediaBusy[unit.item.path] || discActionsBlocked(unit.item)} on:click={() => downloadForMedia(unit.item)}>{mediaBusy[unit.item.path] ? '匹配下载中…' : unit.item.has_chinese_subtitle ? '重新匹配' : '下载中文字幕'}</button>
							  <button class="text-button" disabled={mediaBusy[unit.item.path] || discActionsBlocked(unit.item)} on:click={() => openManualSearch(unit.item)}>手动选择字幕</button>
							  <button class="text-button" disabled={mediaBusy[unit.item.path] || discActionsBlocked(unit.item)} on:click={() => openSubtitleUpload(unit.item)}>上传本地字幕</button>
							  <button class="text-button" disabled={discActionsBlocked(unit.item)} on:click={() => openSubtitleManager([unit.item])}>管理已有字幕</button>
							  <button class="text-button ignore-action" disabled={mediaBusy[unit.item.path]} on:click={() => toggleMediaIgnored(unit.item)}>{unit.item.ignored ? '恢复统计与扫描' : '忽略此影片'}</button>
                            </div>
                            {#if mediaActionErrors[unit.item.path]}
                              <div class="media-action-error"><span>{mediaActionErrors[unit.item.path]}</span><button disabled={discActionsBlocked(unit.item)} on:click={() => openManualSearch(unit.item)}>改为手动选择</button></div>
                            {/if}
                          </article>
                        {/if}
                        </RenderBoundary>
                      {/each}
                    </div>
                  </section>
                {/each}
				  </div>
				  {/if}
				  {#if !mediaPageModel.groups.length && (mediaView === 'all' || !mediaPageModel.folders.length)}
					<div class="empty-state large filtered-empty">
					  {#if mediaLibrary.total_videos}
						<b>当前文件夹没有符合筛选条件的视频</b>
						<span>媒体目录仍然有效；刚下载字幕的项目会从“{missingChineseLabel}”中移出。</span>
						<div class="empty-state-actions">
						  <button class="button primary compact" on:click={clearMediaFilters}>清除筛选并显示全部</button>
						  {#if mediaView === 'folders' && mediaPageModel.breadcrumbs.length > 1}
							<button class="button secondary compact" on:click={openParentMediaFolder}>返回上一级文件夹</button>
						  {/if}
						</div>
					  {:else}
						<b>配置的媒体目录中没有发现视频</b>
						<span>请检查容器的 <code>/media</code> 挂载和“服务设置”中的具体扫描目录。</span>
					  {/if}
					</div>
				  {/if}
				  {#if mediaPageModel.pageCount > 1}
                <div class="pagination">
                  <button disabled={mediaPageModel.page <= 1} on:click={() => mediaPage = mediaPageModel.page - 1}>上一页</button>
				  <span>第 {mediaPageModel.page} / {mediaPageModel.pageCount} 页 · 共 {mediaPageModel.activeUnits.length} 个电影/剧集</span>
                  <button disabled={mediaPageModel.page >= mediaPageModel.pageCount} on:click={() => mediaPage = mediaPageModel.page + 1}>下一页</button>
                </div>
              {/if}
			  {/key}
			  {:else}
			    <div class="empty-state large">
			      <b>等待读取媒体目录</b>
				  <span>点击“刷新变更”在后台核对已配置的媒体文件夹。</span>
			    </div>
            {/if}
          </section>
        {:else}
          <section class="page-intro workspace-intro">
            <div>
              <h1>{manualTarget ? '为指定视频选择字幕' : '手动字幕搜索'}</h1>
              <p>{manualTarget ? '搜索结果可直接保存到视频旁边。' : '用于临时搜索或排查字幕源，结果按匹配度自动排序。'}</p>
            </div>
            <button class="button secondary" on:click={openMediaLibrary}>返回媒体库</button>
          </section>
          {#if manualTarget}
            <div class="manual-target">
              <span>目标视频</span>
              <strong>{manualTarget.name}</strong>
              <code>{manualTarget.path}</code>
            </div>
          {/if}
          <section class="panel search-panel" aria-busy={searching}>
            <form class="search-form" on:submit|preventDefault={search}>
              <label class="search-main">
                <span>片名或文件名</span>
                <input bind:value={searchQuery} placeholder="例如：The.Last.of.Us.S01E03.1080p.WEB-DL.mkv" />
              </label>
              <label>
                <span>季</span>
                <input type="number" min="0" max="99" bind:value={searchSeason} placeholder="自动" />
              </label>
              <label>
                <span>集</span>
                <input type="number" min="0" max="999" bind:value={searchEpisode} placeholder="自动" />
              </label>
			  <button class="button primary" class:search-failed={searchFailed} disabled={searching}>{searchButtonLabel}</button>
            </form>
            <p class="quota-hint">只有点击搜索或媒体条目的下载按钮才会访问上游字幕源，目录刷新不会消耗 ASSRT 配额。</p>
			{#if searchError}
			  <div class="inline-error"><span>{searchError}</span><button type="button" on:click={search}>重试</button></div>
			{/if}
            {#if Object.keys(providerErrors).length}
              <div class="inline-warning">
                {#each Object.entries(providerErrors) as [provider, message]}
				  <details>
					<summary><b>{providerName(provider)}</b>：{providerErrorSummary(message)}</summary>
					<code>{message}</code>
				  </details>
                {/each}
              </div>
            {/if}
          </section>

          {#if searchResults.length}
			<div class="search-results-summary" role="status">
			  共 {searchResults.length} 个候选 · 身份等级达标 {groupedSearchResults.qualified.length} · 可自动下载 {groupedSearchResults.autoEligibleCount} · 达标但版本冲突 {groupedSearchResults.releaseConflictCount} · 人工确认/冲突 {groupedSearchResults.lowConfidence.length} · 最低自动下载等级 {minimumMatchGrade.toUpperCase()}
			  {#if Object.keys(providerErrors).length} · {Object.keys(providerErrors).length} 个字幕源异常{/if}
			</div>
			{#if groupedSearchResults.qualified.length}
			  <section class="result-grid" aria-label="达到最低自动下载等级的结果">
				{#each groupedSearchResults.qualified as entry (entry.result.file_id)}
				  {@render searchResultCard(entry.result, entry.rank)}
				{/each}
			  </section>
			{:else}
			  <div class="no-qualified-results"><b>没有结果达到自动下载等级 {minimumMatchGrade.toUpperCase()}</b><span>{groupedSearchResults.lowConfidence.length} 个低置信结果已折叠</span></div>
			{/if}
			{#if groupedSearchResults.lowConfidence.length}
			  <section class="low-confidence-results">
				<button
				  type="button"
				  class="low-confidence-toggle"
				  aria-expanded={lowConfidenceExpanded}
				  aria-controls="low-confidence-result-list"
				  on:click={() => lowConfidenceExpanded = !lowConfidenceExpanded}
				>
				  <span><b>低置信结果 · {groupedSearchResults.lowConfidence.length}</b><small>低于自动下载等级 {minimumMatchGrade.toUpperCase()} 或存在身份冲突，默认收起{#if lowConfidenceConflictSummary(groupedSearchResults.lowConfidence.length, lowConfidenceConflictCount)}<em class="low-confidence-conflict-summary"> · {lowConfidenceConflictSummary(groupedSearchResults.lowConfidence.length, lowConfidenceConflictCount)}</em>{/if}</small></span>
				  <strong>{lowConfidenceExpanded ? '收起低置信结果' : '展开查看'}</strong>
				</button>
				{#if lowConfidenceExpanded}
				  <div id="low-confidence-result-list" class="result-grid" aria-label="低置信结果">
					{#each groupedSearchResults.lowConfidence as entry (entry.result.file_id)}
					  {@render searchResultCard(entry.result, entry.rank)}
					{/each}
				  </div>
				{/if}
			  </section>
			{/if}
		  {:else if searching}
			<div class="panel-loader" aria-label="正在搜索字幕"><span></span><span></span><span></span></div>
		  {:else if searchState === 'error'}
			<div class="empty-state large"><b>字幕搜索失败</b><span>{searchError || '所有可用字幕源均请求失败；请查看上方提示后重试。'}</span></div>
          {:else if searchCompleted}
			<div class="empty-state large"><b>未找到中文字幕</b><span>搜索已经正常结束；可调整片名、年份或季集后重试。</span></div>
		  {:else}
            <div class="empty-state large"><b>等待搜索</b><span>输入片名后再访问字幕源，避免无意义地消耗上游请求配额。</span></div>
          {/if}
        {/if}
      {:else if section === 'tasks'}
        <section class="page-intro workspace-intro">
          <div>
            <h1>{pageTitle}</h1>
            <p>所有时间均按北京时间显示；失败记录保留具体错误，方便定位字幕源或目录权限问题。</p>
          </div>
          <button class="button secondary" disabled={tasksLoading || downloadsLoading} on:click={refreshRecords}>
            {tasksLoading || downloadsLoading ? '刷新中…' : '刷新记录'}
          </button>
        </section>
		<section class="panel" id="task-records" class:record-focus={recordFocus === 'tasks'}>
          <div class="panel-heading">
			<div><h3>任务记录</h3><small>每个处理失败的视频保留一条记录，可与概览卡逐条核对。</small></div>
			<span class="count-badge">{filteredTasks.length} 条{taskStatusFilter === 'failed' ? ' · ' + failedTaskOccurrences + ' 个视频' : ''}</span>
		  </div>
		  <div class="task-filter-bar" aria-label="任务记录筛选">
			<div class="task-filter-group"><span>时间范围：</span><button class:active={taskCurrentScan} disabled={!overview?.counters.scan_id} on:click={() => taskCurrentScan = !taskCurrentScan}>{taskCurrentScan ? '最近一次扫描' : '全部历史'}</button></div>
			<div class="task-status-filter" aria-label="任务状态筛选">
			  <button class:active={taskStatusFilter === 'all'} on:click={() => taskStatusFilter = 'all'}>全部 {taskStatusCounts.all}</button>
			  <button class:active={taskStatusFilter === 'failed'} on:click={() => taskStatusFilter = 'failed'}>失败 {failedTaskOccurrences}</button>
			  <button class:active={taskStatusFilter === 'partial'} on:click={() => taskStatusFilter = 'partial'}>部分完成 {taskStatusCounts.partial}</button>
			  <button class:active={taskStatusFilter === 'success'} on:click={() => taskStatusFilter = 'success'}>成功 {taskStatusCounts.success}</button>
			  <button class:active={taskStatusFilter === 'running'} on:click={() => taskStatusFilter = 'running'}>进行中 {taskStatusCounts.running}</button>
			</div>
		  </div>
		  {#if taskStatusFilter === 'failed' && failedTaskOccurrences > 0}
			<p class="record-scope-note">{taskCurrentScan ? '本次扫描' : '当前范围'}共 {failedTaskOccurrences} 个视频处理失败，当前列出 {filteredTasks.length} 条记录；合并记录会用 ×N 标明影响数量。</p>
		  {/if}
          {#if tasksError}
            <div class="inline-error"><span>{tasksError}</span><button on:click={loadTasks}>重试</button></div>
          {/if}
          {#if tasksLoading && !tasksLoaded}
            <div class="panel-loader" aria-label="正在加载任务记录"><span></span><span></span><span></span></div>
          {:else if tasksError && !tasksLoaded}
            <div class="empty-state"><b>任务记录暂时不可用</b><span>这不会影响字幕搜索和服务设置。</span></div>
          {:else if filteredTasks.length}
            <div class="table-wrap record-table">
              <table>
				<thead><tr><th>状态</th><th>类型</th><th>来源</th><th>目标</th><th>结果</th><th>时间</th></tr></thead>
                <tbody>
				  {#each filteredTasks as task}
                    <tr>
					  <td><span class="status-label {task.status}">{taskStatusLabel(task.status)}{(task.occurrences || 1) > 1 ? ' ×' + task.occurrences : ''}</span></td>
                      <td>{taskTypeLabel(task.type)}</td>
					  <td>{task.provider_name_snapshot || task.provider || '—'}</td>
					  <td class="path-cell" title={task.target}>
						<span>{shortTaskTarget(task)}</span>
						{#if (task.occurrences || 1) > 1}
						  <details class="task-targets"><summary>查看 {task.occurrences} 个受影响视频</summary>
							{#each task.targets || [] as target}<code>{target}</code>{/each}
							{#if (task.occurrences || 0) > (task.targets || []).length}<small>其余文件未展开保存，数量已计入统计。</small>{/if}
						  </details>
						{/if}
					  </td>
                      <td class="task-result-cell">{task.message}{#if task.match_grade || task.score}<details class="record-details"><summary>匹配证据</summary>{@render taskMatchEvidence(task)}</details>{/if}</td>
                      <td>{formatTime(task.started_at)}</td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
			<div class="record-card-list task-card-list">
			  {#each filteredTasks as task (task.id)}
				<RenderBoundary section="task" entityId={task.id} onError={reportRenderError}>
				<article class="record-card">
				  <header class="record-card-heading">
					<div><h4>{taskTypeLabel(task.type)}</h4>{#if task.provider_name_snapshot || task.provider}<small>来源：{task.provider_name_snapshot || task.provider}</small>{/if}</div>
					<time>{formatTime(task.started_at)}</time>
				  </header>
				  <div class="record-card-status"><span class="status-label {task.status}">{taskStatusLabel(task.status)}{(task.occurrences || 1) > 1 ? ' ×' + task.occurrences : ''}</span></div>
				  <strong class="record-primary-target">{shortTaskTarget(task)}</strong>
				  {#if taskSummaryMetrics(task.type, task.summary).length}
					<div class="task-summary-grid">
					  {#each taskSummaryMetrics(task.type, task.summary) as metric}
						<span><b>{metric.value}</b>{metric.label}</span>
					  {/each}
					</div>
				  {:else}
					<p class="record-card-message">{task.message}</p>
				  {/if}
				  <details class="record-details">
					<summary>查看详情</summary>
					<div><b>结果</b><p>{task.message}</p></div>
					{@render taskMatchEvidence(task)}
                    {#if taskTargetPaths(task).length}<div><b>{task.type === 'scan' ? '媒体目录' : '目标路径'}</b>{#each taskTargetPaths(task) as target}<code>{target}</code>{/each}</div>{/if}
				  </details>
				</article>
				</RenderBoundary>
			  {/each}
			</div>
		  {:else if scopedTasks.length}
			<div class="empty-state"><b>当前筛选没有任务记录</b><span>切换状态筛选可查看其他记录。</span></div>
		  {:else}
			<div class="empty-state"><b>暂无任务记录</b><span>尚未执行字幕扫描。刷新媒体目录只更新索引；在运行概览点击“立即扫描”后会生成任务记录。</span></div>
          {/if}
        </section>
		<section class="panel" id="download-records" class:record-focus={recordFocus === 'downloads'}>
          <div class="panel-heading"><h3>下载记录</h3><span class="count-badge">{downloads.length}</span></div>
          {#if downloadsError}
            <div class="inline-error"><span>{downloadsError}</span><button on:click={loadDownloads}>重试</button></div>
          {/if}
          {#if downloadsLoading && !downloadsLoaded}
            <div class="panel-loader" aria-label="正在加载下载记录"><span></span><span></span><span></span></div>
          {:else if downloadsError && !downloadsLoaded}
            <div class="empty-state"><b>下载记录暂时不可用</b><span>其他页面仍可正常使用。</span></div>
          {:else if downloads.length}
            <div class="table-wrap record-table">
              <table>
                <thead><tr><th>字幕</th><th>来源</th><th>匹配</th><th>调用方</th><th>保存位置</th><th>状态</th><th>时间</th></tr></thead>
                <tbody>
                  {#each downloads as record}
                    <tr>
					  <td>{record.name}</td><td>{record.provider_name_snapshot || record.provider}</td><td>{record.match_grade ? record.match_grade.toUpperCase() : record.score ? `历史评分 ${record.score}` : "未知"}</td><td>{record.client}</td>
                      <td class="path-cell" title={record.saved_path}>{record.saved_path || '直接返回客户端'}</td>
					  <td>{record.deleted_at ? '字幕已删除' : record.saved_path ? '已保存' : '已返回客户端'}</td>
                      <td>{formatTime(record.created_at)}</td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
			<div class="record-card-list download-card-list">
			  {#each downloads as record (record.id)}
				<RenderBoundary section="download" entityId={record.id} onError={reportRenderError}>
				<article class="record-card">
				  <header class="record-card-heading">
					<div><h4>{record.name || '字幕文件'}</h4><small>来源：{record.provider_name_snapshot || record.provider || '未知'}</small></div>
					<time>{formatTime(record.created_at)}</time>
				  </header>
				  <div class="record-card-status"><span class="status-label {record.deleted_at ? 'failed' : 'success'}">{record.deleted_at ? '字幕已删除' : record.saved_path ? '已保存' : '已返回客户端'}</span></div>
				  <div class="download-card-facts"><span>匹配 <b>{record.match_grade ? record.match_grade.toUpperCase() : record.score ? `历史评分 ${record.score}` : "未知"}</b></span><span>调用方 <b>{record.client || '未知'}</b></span></div>
				  <details class="record-details">
					<summary>查看详情</summary>
					{#if record.video_path}<div><b>目标视频</b><code>{record.video_path}</code></div>{/if}
					<div><b>保存位置</b><code>{record.saved_path || '直接返回客户端'}</code></div>
				  </details>
				</article>
				</RenderBoundary>
			  {/each}
			</div>
          {:else}
            <div class="empty-state"><b>暂无下载记录</b><span>字幕成功下载后会记录来源和保存位置；仅刷新目录不会生成下载记录。</span></div>
          {/if}
        </section>
      {:else if section === 'settings'}
        <section class="page-intro workspace-intro">
          <div><h1>{pageTitle}</h1><p>管理字幕源、服务配置与管理员账户。</p></div>
          {#if config}
            <div class="settings-actions">
              <button class="button secondary" disabled={testingProviders} on:click={testProviders}>{testingProviders ? '检测中…' : '检测连接'}</button>
              <button class="button primary" disabled={saving} on:click={saveConfig}>{saving ? '保存中…' : '保存配置'}</button>
            </div>
          {/if}
        </section>
        <section class="panel settings-panel account-security-panel" aria-labelledby="account-security-title">
          <div class="settings-title">
            <div class="settings-icon violet" aria-hidden="true"><svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/></svg></div>
            <div><h3 id="account-security-title">账户与安全</h3><p>管理管理员密码与当前登录会话。</p></div>
            <div class="account-security-actions">
              <button class="button secondary" type="button" disabled={passwordChangeOpen} on:click={changeAdminPassword}>修改密码</button>
              <button class="button secondary account-logout" type="button" on:click={logoutAdmin}>退出登录</button>
            </div>
          </div>
          {#if passwordChangeOpen}
            <PasswordChange {csrfToken} onSuccess={passwordChanged} onCancel={() => passwordChangeOpen = false} />
          {/if}
        </section>
        {#if configLoading && !config}
          <div class="settings-skeleton" aria-label="正在加载服务设置">
            <div class="settings-skeleton-title"></div>
            <div class="settings-skeleton-panel"></div>
            <div class="settings-skeleton-panel"></div>
            <div class="settings-skeleton-panel"></div>
          </div>
        {:else if config}
          {#if configError}
            <div class="inline-error page-error">
              <span>设置刷新失败，当前显示上次成功数据：{configError}</span>
              <button on:click={() => loadConfig(true)}>重试</button>
            </div>
          {/if}
        <div class="settings-section-intro"><h2>服务与字幕源设置</h2><p>修改后无需重启容器；字幕源凭据加密存储在本地数据目录。</p></div>

		<section class="panel settings-panel provider-order-panel">
		  <div class="settings-title">
			<div class="settings-icon blue">⇅</div>
			<div><h3>字幕源管理与顺序</h3><p>搜索展示和自动下载使用两套独立顺序；下载失败或熔断后严格尝试下一个来源。</p></div>
			<button class="button secondary compact" type="button" on:click={addCustomProvider}>添加字幕源</button>
		  </div>
		  <div class="provider-order-columns">
			<div><h4>搜索结果顺序</h4><p>各源仍并发搜索；先按身份等级、MovieHash、片源适配和字幕质量排序，质量完全相同时才按此顺序。</p>
			  <div class="provider-order-list">
				{#if !providerSearchOrderRows.length}<div class="provider-order-empty">尚未添加字幕源</div>{/if}
				{#each providerSearchOrderRows as provider, index (provider.id)}
				  <div class:disabled={!provider.enabled} class:dragging={draggedProvider?.id === provider.id && draggedProvider?.purpose === 'search'}>
					<button class="provider-drag-handle" type="button" draggable={true} aria-label={'拖动 ' + provider.name + ' 调整搜索顺序'} on:dragstart={(event) => startProviderDrag(event, provider.id, 'search')} on:dragover|preventDefault on:drop={() => dropProvider(provider.id, 'search')} on:dragend={() => draggedProvider = null}>⠿</button>
					<span class="provider-order-index">{index + 1}</span><div><strong>{provider.name}</strong><small>{provider.enabled ? '已启用' : '已停用'}</small></div>
					<button type="button" title="上移" disabled={index === 0} on:click={() => moveProvider(provider.id, -1, 'search')}>↑</button><button type="button" title="下移" disabled={index === providerSearchOrderRows.length - 1} on:click={() => moveProvider(provider.id, 1, 'search')}>↓</button>
				  </div>
				{/each}
			  </div>
			</div>
			<div><h4>自动下载顺序</h4><p>仅尝试达到最低等级且无明确版本冲突的候选并优先高质量结果；质量完全相同时按此顺序，失败后继续安全降级。</p>
			  <div class="provider-order-list">
				{#if !providerDownloadOrderRows.length}<div class="provider-order-empty">尚未添加字幕源</div>{/if}
				{#each providerDownloadOrderRows as provider, index (provider.id)}
				  <div class:disabled={!provider.enabled} class:dragging={draggedProvider?.id === provider.id && draggedProvider?.purpose === 'download'}>
					<button class="provider-drag-handle" type="button" draggable={true} aria-label={'拖动 ' + provider.name + ' 调整下载顺序'} on:dragstart={(event) => startProviderDrag(event, provider.id, 'download')} on:dragover|preventDefault on:drop={() => dropProvider(provider.id, 'download')} on:dragend={() => draggedProvider = null}>⠿</button>
					<span class="provider-order-index">{index + 1}</span><div><strong>{provider.name}</strong><small>{provider.type} · {provider.builtin ? '内置' : '自定义'}</small></div>
					<button type="button" title="上移" disabled={index === 0} on:click={() => moveProvider(provider.id, -1, 'download')}>↑</button><button type="button" title="下移" disabled={index === providerDownloadOrderRows.length - 1} on:click={() => moveProvider(provider.id, 1, 'download')}>↓</button>
				  </div>
				{/each}
			  </div>
			</div>
		  </div>
		  <small class="settings-help">所有来源都可删除。删除默认来源后，可用“添加字幕源”重新添加同类协议；搜索与下载顺序仍分别管理。</small>
		</section>

		{#if !providerRemoved('subhd')}
		<section class="panel settings-panel provider-config-panel" class:collapsed={!expandedProviders.subhd}>
		  <div class="settings-title">
			<div class="settings-icon blue">S</div>
			<div><h3>SubHD Web</h3><p>按当前公开网页流程搜索和下载；单并发、主动限速，主站失败时自动切换备用地址。</p></div>
			<button class="text-button" type="button" disabled={testingProviderID === 'subhd'} on:click={() => testProvider('subhd')}>{testingProviderID === 'subhd' ? '检测中…' : '单独检测'}</button>
			<button class="text-button" type="button" on:click={() => toggleProviderEditor('subhd')}>{expandedProviders.subhd ? '收起' : '编辑'}</button>
			<button class="text-button danger" type="button" on:click={() => removeBuiltInProvider('subhd')}>删除</button>
			<label class="switch"><input type="checkbox" bind:checked={config.providers.subhd.enabled} /><span></span></label>
		  </div>
		  {#if expandedProviders.subhd}
		  <div class="form-grid">
			<label><span>主地址</span><input bind:value={config.providers.subhd.base_url} placeholder="https://subhd.me" /></label>
            <label class="wide"><span>地址内凭据（可选）</span><input type="password" autocomplete="new-password" value={credentialDraftValue('subhd', 'base_url')} on:input={(event) => setCredentialDraft('subhd', 'base_url', (event.currentTarget as HTMLInputElement).value)} placeholder={credentialIsConfigured('subhd', 'base_url') ? '已配置；输入完整新 URL' : '可选：带凭据的完整 URL'} /><button class="text-button" type="button" disabled={saving || Boolean(credentialSaving)} on:click={() => saveProviderCredential('subhd', 'base_url')}>保存 URL 凭据</button><button class="text-button danger" type="button" disabled={!credentialIsConfigured('subhd', 'base_url') || saving || Boolean(credentialSaving)} on:click={() => clearProviderCredential('subhd', 'base_url')}>清除 URL 凭据</button><small>先保存不含凭据的地址；凭据仅用于该已保存地址。</small></label>
			<label><span>请求间隔（秒）</span><input type="number" min="2" max="60" bind:value={config.providers.subhd.request_interval_seconds} /><small>建议保持 3 秒或更慢；最大并发固定为 1。</small></label>
			<label><span>请求超时（秒）</span><input type="number" min="5" max="300" bind:value={config.providers.subhd.timeout_seconds} /></label>
			<label class="wide"><span>备用地址（每行一个）</span><textarea rows="3" value={config.providers.subhd.mirror_urls.join('\n')} on:input={updateSubHDMirrors} placeholder="https://subhd.one&#10;https://subhd.top&#10;https://subhd.cc"></textarea></label>
			<label class="wide"><span>Cookie（可选）</span><input type="password" value={credentialDraftValue('subhd', 'cookie')} on:input={(event) => setCredentialDraft('subhd', 'cookie', (event.currentTarget as HTMLInputElement).value)} autocomplete="new-password" placeholder={credentialIsConfigured('subhd', 'cookie') ? '已配置；输入新值以替换' : '浏览器访问站点后复制 Cookie；通常可留空'} /><button class="text-button" type="button" disabled={credentialSaving === credentialDraftKey('subhd', 'cookie')} on:click={() => saveProviderCredential('subhd', 'cookie')}>保存 Cookie</button><button class="text-button danger" type="button" disabled={!credentialIsConfigured('subhd', 'cookie') || credentialSaving === credentialDraftKey('subhd', 'cookie')} on:click={() => clearProviderCredential('subhd', 'cookie')}>清除</button><small>遇到验证码时 SubtitleHub 会停止并提示，不会自动绕过。仅在你已通过浏览器验证且站点允许时填写。</small></label>
			<label><span>失败冷却（秒）</span><input type="number" min="30" max="3600" bind:value={config.providers.subhd.cooldown_seconds} /></label>
			<div class="credential-note wide">网页结构变化可能使此来源暂时失效；健康检测会验证搜索页解析，真实下载会在首次任务后更新状态。</div>
		  </div>
		  {/if}
		</section>
		{/if}

		{#if !providerRemoved('assrt')}
        <section class="panel settings-panel provider-config-panel" class:collapsed={!expandedProviders.assrt}>
          <div class="settings-title">
            <div class="settings-icon violet">射</div>
            <div><h3>ASSRT 射手网</h3><p>需要你自己的 Token；搜索、详情和额度请求统一限速为约 19 次/分钟。</p></div>
			<button class="text-button" type="button" disabled={testingProviderID === 'assrt'} on:click={() => testProvider('assrt')}>{testingProviderID === 'assrt' ? '检测中…' : '单独检测'}</button>
			<button class="text-button" type="button" on:click={() => toggleProviderEditor('assrt')}>{expandedProviders.assrt ? '收起' : '编辑'}</button>
			<button class="text-button danger" type="button" on:click={() => removeBuiltInProvider('assrt')}>删除</button>
            <label class="switch"><input type="checkbox" bind:checked={config.providers.assrt.enabled} /><span></span></label>
          </div>
		  {#if expandedProviders.assrt}
          <div class="form-grid">
            <label><span>上游地址</span><input bind:value={config.providers.assrt.base_url} placeholder="https://api.assrt.net" /><small>默认保持官方根地址。</small></label>
            <label class="wide"><span>地址内凭据（可选）</span><input type="password" autocomplete="new-password" value={credentialDraftValue('assrt', 'base_url')} on:input={(event) => setCredentialDraft('assrt', 'base_url', (event.currentTarget as HTMLInputElement).value)} placeholder={credentialIsConfigured('assrt', 'base_url') ? '已配置；输入完整新 URL' : '可选：带凭据的完整 URL'} /><button class="text-button" type="button" disabled={saving || Boolean(credentialSaving)} on:click={() => saveProviderCredential('assrt', 'base_url')}>保存 URL 凭据</button><button class="text-button danger" type="button" disabled={!credentialIsConfigured('assrt', 'base_url') || saving || Boolean(credentialSaving)} on:click={() => clearProviderCredential('assrt', 'base_url')}>清除 URL 凭据</button><small>先保存不含凭据的地址；凭据仅用于该已保存地址。</small></label>
            <label><span>ASSRT Token</span><input type="password" value={credentialDraftValue('assrt', 'token')} on:input={(event) => setCredentialDraft('assrt', 'token', (event.currentTarget as HTMLInputElement).value)} autocomplete="new-password" placeholder={credentialIsConfigured('assrt', 'token') ? '已配置；输入新值以替换' : '输入上游 Token'} /><button class="text-button" type="button" disabled={credentialSaving === credentialDraftKey('assrt', 'token')} on:click={() => saveProviderCredential('assrt', 'token')}>保存 Token</button><button class="text-button danger" type="button" disabled={!credentialIsConfigured('assrt', 'token') || credentialSaving === credentialDraftKey('assrt', 'token')} on:click={() => clearProviderCredential('assrt', 'token')}>清除</button><small>触发上游限频时会暂停该来源，并自动改用其他字幕源。</small></label>
          </div>
		  {/if}
        </section>
		{/if}

		{#if !providerRemoved('opensubtitles')}
        <section class="panel settings-panel provider-config-panel" class:collapsed={!expandedProviders.opensubtitles}>
          <div class="settings-title">
            <div class="settings-icon green">O</div>
			<div><h3>OpenSubtitles</h3><p>API Key 可用于搜索；自动下载必须同时配置用户名和密码。</p></div>
			<button class="text-button" type="button" disabled={testingProviderID === 'opensubtitles'} on:click={() => testProvider('opensubtitles')}>{testingProviderID === 'opensubtitles' ? '检测中…' : '单独检测'}</button>
			<button class="text-button" type="button" on:click={() => toggleProviderEditor('opensubtitles')}>{expandedProviders.opensubtitles ? '收起' : '编辑'}</button>
			<button class="text-button danger" type="button" on:click={() => removeBuiltInProvider('opensubtitles')}>删除</button>
            <label class="switch"><input type="checkbox" bind:checked={config.providers.opensubtitles.enabled} /><span></span></label>
          </div>
		  {#if expandedProviders.opensubtitles}
          <div class="form-grid">
            <label><span>API 地址</span><input bind:value={config.providers.opensubtitles.base_url} placeholder="https://api.opensubtitles.com/api/v1" /></label>
            <label class="wide"><span>地址内凭据（可选）</span><input type="password" autocomplete="new-password" value={credentialDraftValue('opensubtitles', 'base_url')} on:input={(event) => setCredentialDraft('opensubtitles', 'base_url', (event.currentTarget as HTMLInputElement).value)} placeholder={credentialIsConfigured('opensubtitles', 'base_url') ? '已配置；输入完整新 URL' : '可选：带凭据的完整 URL'} /><button class="text-button" type="button" disabled={saving || Boolean(credentialSaving)} on:click={() => saveProviderCredential('opensubtitles', 'base_url')}>保存 URL 凭据</button><button class="text-button danger" type="button" disabled={!credentialIsConfigured('opensubtitles', 'base_url') || saving || Boolean(credentialSaving)} on:click={() => clearProviderCredential('opensubtitles', 'base_url')}>清除 URL 凭据</button><small>先保存不含凭据的地址；凭据仅用于该已保存地址。</small></label>
			<label><span>API Key（搜索必填）</span><input type="password" value={credentialDraftValue('opensubtitles', 'api_key')} on:input={(event) => setCredentialDraft('opensubtitles', 'api_key', (event.currentTarget as HTMLInputElement).value)} autocomplete="new-password" placeholder={credentialIsConfigured('opensubtitles', 'api_key') ? '已配置；输入新值以替换' : 'OpenSubtitles API Key'} /><button class="text-button" type="button" disabled={credentialSaving === credentialDraftKey('opensubtitles', 'api_key')} on:click={() => saveProviderCredential('opensubtitles', 'api_key')}>保存 API Key</button><button class="text-button danger" type="button" disabled={!credentialIsConfigured('opensubtitles', 'api_key') || credentialSaving === credentialDraftKey('opensubtitles', 'api_key')} on:click={() => clearProviderCredential('opensubtitles', 'api_key')}>清除</button><small>只填写 API Key 时可以搜索，但不会用于自动下载。</small></label>
			<label><span>用户名（下载必填）</span><input value={credentialDraftValue('opensubtitles', 'username')} on:input={(event) => setCredentialDraft('opensubtitles', 'username', (event.currentTarget as HTMLInputElement).value)} autocomplete="username" placeholder={credentialIsConfigured('opensubtitles', 'username') ? '已配置；输入新值以替换' : 'OpenSubtitles 用户名'} /><button class="text-button" type="button" disabled={credentialSaving === credentialDraftKey('opensubtitles', 'username')} on:click={() => saveProviderCredential('opensubtitles', 'username')}>保存用户名</button><button class="text-button danger" type="button" disabled={!credentialIsConfigured('opensubtitles', 'username') || credentialSaving === credentialDraftKey('opensubtitles', 'username')} on:click={() => clearProviderCredential('opensubtitles', 'username')}>清除</button></label>
			<label><span>密码（下载必填）</span><input type="password" value={credentialDraftValue('opensubtitles', 'password')} on:input={(event) => setCredentialDraft('opensubtitles', 'password', (event.currentTarget as HTMLInputElement).value)} autocomplete="new-password" placeholder={credentialIsConfigured('opensubtitles', 'password') ? '已配置；输入新值以替换' : ''} /><button class="text-button" type="button" disabled={credentialSaving === credentialDraftKey('opensubtitles', 'password')} on:click={() => saveProviderCredential('opensubtitles', 'password')}>保存密码</button><button class="text-button danger" type="button" disabled={!credentialIsConfigured('opensubtitles', 'password') || credentialSaving === credentialDraftKey('opensubtitles', 'password')} on:click={() => clearProviderCredential('opensubtitles', 'password')}>清除</button></label>
			{#if config.providers.opensubtitles.enabled && (config.providers.opensubtitles.api_key || config.providers.opensubtitles.api_key_configured) && (!config.providers.opensubtitles.username_configured || (!config.providers.opensubtitles.password && !config.providers.opensubtitles.password_configured))}
				<div class="credential-note wide">当前为“仅搜索”模式。扫描下载时会跳过 OpenSubtitles，并自动尝试下一个已启用字幕源。</div>
			{/if}
          </div>
		  {/if}
        </section>
		{/if}

		{#each config.providers.custom || [] as provider, index (provider.id)}
		  <section class="panel settings-panel custom-provider-panel provider-config-panel" class:collapsed={!expandedProviders[provider.id]}>
			<div class="settings-title">
			  <div class="settings-icon {provider.type === 'assrt' ? 'violet' : provider.type === 'subhd' ? 'blue' : 'green'}">{provider.type === 'assrt' ? '射' : provider.type === 'subhd' ? 'S' : 'O'}</div>
			  <div><h3>{provider.name || '自定义字幕源'}</h3><p>自定义兼容端点 · <code>{provider.id}</code></p></div>
			  <button class="text-button" type="button" disabled={testingProviderID === provider.id} on:click={() => testProvider(provider.id)}>{testingProviderID === provider.id ? '检测中…' : '单独检测'}</button>
			  <button class="text-button" type="button" on:click={() => toggleProviderEditor(provider.id)}>{expandedProviders[provider.id] ? '收起' : '编辑'}</button>
			  <button class="text-button danger" type="button" on:click={() => removeCustomProvider(provider.id)}>删除</button>
			  <label class="switch"><input type="checkbox" bind:checked={provider.enabled} /><span></span></label>
			</div>
			{#if expandedProviders[provider.id]}
			<div class="form-grid">
			  <label><span>显示名称</span><input value={provider.name} maxlength="40" required on:input={(event) => updateCustomProviderName(index, event)} placeholder="例如：SubHD 国内入口" /><small>只影响界面显示；稳定 ID 和 Provider 类型不会随改名变化。</small></label>
			  <label><span>兼容协议</span><select bind:value={provider.type} on:change={() => updateCustomProviderType(index)}><option value="subhd">SubHD Web</option><option value="assrt">ASSRT 兼容</option><option value="opensubtitles">OpenSubtitles 兼容</option></select></label>
			  <label class="wide"><span>{provider.type === 'subhd' ? '主地址' : 'API 地址'}</span><input bind:value={provider.base_url} /></label>
            <label class="wide"><span>地址内凭据（可选）</span><input type="password" autocomplete="new-password" value={credentialDraftValue(provider.id, 'base_url')} on:input={(event) => setCredentialDraft(provider.id, 'base_url', (event.currentTarget as HTMLInputElement).value)} placeholder={credentialIsConfigured(provider.id, 'base_url') ? '已配置；输入完整新 URL' : '可选：带凭据的完整 URL'} /><button class="text-button" type="button" disabled={saving || Boolean(credentialSaving)} on:click={() => saveProviderCredential(provider.id, 'base_url')}>保存 URL 凭据</button><button class="text-button danger" type="button" disabled={!credentialIsConfigured(provider.id, 'base_url') || saving || Boolean(credentialSaving)} on:click={() => clearProviderCredential(provider.id, 'base_url')}>清除 URL 凭据</button><small>先保存不含凭据的地址；凭据仅用于该已保存地址。</small></label>
			  {#if provider.type === 'assrt'}
				<label class="wide"><span>Token</span><input type="password" value={credentialDraftValue(provider.id, 'token')} on:input={(event) => setCredentialDraft(provider.id, 'token', (event.currentTarget as HTMLInputElement).value)} autocomplete="new-password" placeholder={credentialIsConfigured(provider.id, 'token') ? '已配置；输入新值以替换' : ''} /><button class="text-button" type="button" disabled={credentialSaving === credentialDraftKey(provider.id, 'token')} on:click={() => saveProviderCredential(provider.id, 'token')}>保存 Token</button><button class="text-button danger" type="button" disabled={!credentialIsConfigured(provider.id, 'token') || credentialSaving === credentialDraftKey(provider.id, 'token')} on:click={() => clearProviderCredential(provider.id, 'token')}>清除</button></label>
			  {:else if provider.type === 'opensubtitles'}
				<label><span>API Key</span><input type="password" value={credentialDraftValue(provider.id, 'api_key')} on:input={(event) => setCredentialDraft(provider.id, 'api_key', (event.currentTarget as HTMLInputElement).value)} autocomplete="new-password" placeholder={credentialIsConfigured(provider.id, 'api_key') ? '已配置；输入新值以替换' : ''} /><button class="text-button" type="button" disabled={credentialSaving === credentialDraftKey(provider.id, 'api_key')} on:click={() => saveProviderCredential(provider.id, 'api_key')}>保存 API Key</button><button class="text-button danger" type="button" disabled={!credentialIsConfigured(provider.id, 'api_key') || credentialSaving === credentialDraftKey(provider.id, 'api_key')} on:click={() => clearProviderCredential(provider.id, 'api_key')}>清除</button></label>
				<label><span>用户名</span><input value={credentialDraftValue(provider.id, 'username')} on:input={(event) => setCredentialDraft(provider.id, 'username', (event.currentTarget as HTMLInputElement).value)} autocomplete="username" placeholder={credentialIsConfigured(provider.id, 'username') ? '已配置；输入新值以替换' : 'OpenSubtitles 用户名'} /><button class="text-button" type="button" disabled={credentialSaving === credentialDraftKey(provider.id, 'username')} on:click={() => saveProviderCredential(provider.id, 'username')}>保存用户名</button><button class="text-button danger" type="button" disabled={!credentialIsConfigured(provider.id, 'username') || credentialSaving === credentialDraftKey(provider.id, 'username')} on:click={() => clearProviderCredential(provider.id, 'username')}>清除</button></label>
				<label><span>密码</span><input type="password" value={credentialDraftValue(provider.id, 'password')} on:input={(event) => setCredentialDraft(provider.id, 'password', (event.currentTarget as HTMLInputElement).value)} autocomplete="new-password" placeholder={credentialIsConfigured(provider.id, 'password') ? '已配置；输入新值以替换' : ''} /><button class="text-button" type="button" disabled={credentialSaving === credentialDraftKey(provider.id, 'password')} on:click={() => saveProviderCredential(provider.id, 'password')}>保存密码</button><button class="text-button danger" type="button" disabled={!credentialIsConfigured(provider.id, 'password') || credentialSaving === credentialDraftKey(provider.id, 'password')} on:click={() => clearProviderCredential(provider.id, 'password')}>清除</button></label>
			  {:else}
				<label class="wide"><span>备用地址（每行一个）</span><textarea rows="3" value={(provider.mirror_urls || []).join('\n')} on:input={(event) => updateSubHDMirrors(event, index)}></textarea></label>
				<label class="wide"><span>Cookie（可选）</span><input type="password" value={credentialDraftValue(provider.id, 'cookie')} on:input={(event) => setCredentialDraft(provider.id, 'cookie', (event.currentTarget as HTMLInputElement).value)} autocomplete="new-password" placeholder={credentialIsConfigured(provider.id, 'cookie') ? '已配置；输入新值以替换' : ''} /><button class="text-button" type="button" disabled={credentialSaving === credentialDraftKey(provider.id, 'cookie')} on:click={() => saveProviderCredential(provider.id, 'cookie')}>保存 Cookie</button><button class="text-button danger" type="button" disabled={!credentialIsConfigured(provider.id, 'cookie') || credentialSaving === credentialDraftKey(provider.id, 'cookie')} on:click={() => clearProviderCredential(provider.id, 'cookie')}>清除</button></label>
				<label><span>请求间隔（秒）</span><input type="number" min="2" max="60" bind:value={provider.request_interval_seconds} /></label>
				<label><span>请求超时（秒）</span><input type="number" min="5" max="300" bind:value={provider.timeout_seconds} /></label>
				<label><span>失败冷却（秒）</span><input type="number" min="30" max="3600" bind:value={provider.cooldown_seconds} /></label>
			  {/if}
			</div>
			{/if}
		  </section>
		{/each}

        <section class="panel settings-panel">
          <div class="settings-title">
            <div class="settings-icon blue">↻</div>
			<div><h3>增量扫描与匹配</h3><p>每次轻量核对文件变化，只为新增、变更或到期重试的视频访问字幕源。</p></div>
          </div>
          <div class="form-grid">
			<div class="wide directory-setting">
			  <div class="directory-setting-heading"><span>媒体目录（只扫描明确选择的目录）</span><button type="button" on:click={() => openFolderPicker('media')}>选择文件夹</button></div>
			  <textarea rows="4" bind:value={mediaRootsText} placeholder="/media/links/电影&#10;/media/links/电视剧&#10;/media/links/动漫"></textarea>
			  <small><b>/media 仅用于浏览，不能作为扫描目录。</b>按 NASTools 已整理的具体目录扫描；华语电影、电视剧和动漫默认仅手动下载。</small>
			  {#if splitLines(mediaRootsText).length}
				<div class="configured-paths">{#each splitLines(mediaRootsText) as path (path)}<span><code>{path}</code><button type="button" title="移除" on:click={() => removeConfiguredPath('media', path)}>×</button></span>{/each}</div>
			  {/if}
			</div>
			<div class="wide directory-setting">
			  <div class="directory-setting-heading"><span>额外仅手动目录（可选）</span><button type="button" on:click={() => openFolderPicker('manual')}>选择文件夹</button></div>
			  <textarea rows="3" bind:value={manualOnlyDirectoriesText} placeholder="/media/纪录片&#10;/media/儿童"></textarea>
			  <small>这里的目录始终不参与定时下载，但媒体列表中的手动下载按钮仍可使用。</small>
			  {#if splitLines(manualOnlyDirectoriesText).length}
				<div class="configured-paths">{#each splitLines(manualOnlyDirectoriesText) as path (path)}<span><code>{path}</code><button type="button" title="移除" on:click={() => removeConfiguredPath('manual', path)}>×</button></span>{/each}</div>
			  {/if}
			</div>
            <label><span>扫描间隔（分钟）</span><input type="number" min="5" max="10080" bind:value={config.settings.scan_interval_minutes} /></label>
			<label><span>最低自动下载等级</span><select bind:value={config.settings.minimum_match_grade}><option value="s">S · 最严格</option><option value="a">A · 推荐</option><option value="b">B · 较宽松</option><option value="c">C · 不推荐</option></select><small>仅自动选择达到身份证据等级且无明确片源版本冲突的候选。</small></label>
			<label><span>首选语言</span><input bind:value={preferredLanguagesText} placeholder="zh-cn, ze, zh-tw" /><small>简体、双语、繁体依次优先；OpenSubtitles 中文搜索会自动覆盖这三类。</small></label>
            <label><span>首选格式</span><input bind:value={preferredFormatsText} placeholder="ass, srt, ssa" /></label>
            <label><span>字幕语言标记</span><input bind:value={config.settings.subtitle_language_tag} placeholder="zh-CN" /></label>
            <label><span>请求超时（秒）</span><input type="number" min="5" max="300" bind:value={config.settings.request_timeout_seconds} /></label>
            <label><span>网络代理（可选）</span><input bind:value={config.settings.proxy_url} placeholder={config.proxy_credentials_configured ? '已配置凭据；留空停用代理' : 'http://192.168.1.1:7890'} /></label>
            <label class="wide"><span>代理 URL 凭据（可选）</span><input type="password" autocomplete="new-password" value={credentialDraftValue('@proxy', 'url')} on:input={(event) => setCredentialDraft('@proxy', 'url', (event.currentTarget as HTMLInputElement).value)} placeholder={credentialIsConfigured('@proxy', 'url') ? '已配置；输入完整新 URL' : '可选：带凭据的完整 URL'} /><button class="text-button" type="button" disabled={saving || Boolean(credentialSaving)} on:click={() => saveProviderCredential('@proxy', 'url')}>保存 URL 凭据</button><button class="text-button danger" type="button" disabled={!credentialIsConfigured('@proxy', 'url') || saving || Boolean(credentialSaving)} on:click={() => clearProviderCredential('@proxy', 'url')}>清除 URL 凭据</button><small>先保存不含凭据的地址；凭据仅用于该已保存地址。</small></label>
            <label><span>最多搜索结果</span><input type="number" min="1" max="100" bind:value={config.settings.max_search_results} /></label>
          </div>
		  <div class="credential-note">定时任务按失败次数采用 6 / 12 / 24 小时退避，不会每小时重复请求同一部无结果影片；运行概览或媒体字幕库中的“立即扫描”会忽略等待时间，手动重新检查当前自动范围。</div>
          <div class="toggle-row">
            <label><input type="checkbox" bind:checked={config.settings.auto_download} /><span>定时扫描时自动下载</span></label>
            <label><input type="checkbox" bind:checked={config.settings.overwrite} /><span>覆盖已有同名字幕</span></label>
			<label class="wide-toggle"><input type="checkbox" bind:checked={config.settings.detect_embedded_subtitles} /><span><b>检测可选择的内嵌字幕轨</b><small>使用 ffprobe 并按文件大小、修改时间缓存；不检测已经烧录进画面的字幕。</small></span></label>
			<label class="wide-toggle"><input type="checkbox" disabled={!config.settings.detect_embedded_subtitles} bind:checked={config.settings.skip_embedded_chinese} /><span><b>内嵌中文存在时跳过自动下载</b><small>只影响自动扫描；媒体库仍可手动下载外挂字幕。</small></span></label>
            <label class="wide-toggle"><input type="checkbox" bind:checked={config.settings.auto_download_chinese_movies} /><span><b>华语电影允许自动下载</b><small>默认关闭；关闭时华语电影仍显示缺少字幕，并允许手动下载。</small></span></label>
            <label class="wide-toggle"><input type="checkbox" bind:checked={config.settings.auto_download_series} /><span><b>电视剧和动漫允许自动下载</b><small>默认关闭；关闭时按剧集汇总展示，并保留每集手动下载。</small></span></label>
          </div>
        </section>
        {:else}
          <section class="load-error panel">
            <div class="error-symbol">!</div>
            <h2>服务设置加载失败</h2>
            <p>{configError || '配置接口暂时没有返回数据。'}</p>
            <p class="error-hint">其他页面不受影响，你可以重试或检查容器日志。</p>
            <button class="button primary" on:click={() => loadConfig(true)}>重新加载设置</button>
          </section>
        {/if}
      {/if}
    </div>
  </main>

  <nav class="mobile-nav" aria-label="移动端导航">
    {#each navigation as item}
      <button class:active={section === item.id} aria-current={section === item.id ? 'page' : undefined} on:click={() => setSection(item.id)}>
        <span>{@render navIcon(item.id)}</span><small>{item.label}</small>
      </button>
    {/each}
  </nav>

  {#if toast}
	<div class="toast {toastKind}" role="status"><span>{toastKind === 'success' ? '✓' : '!'}</span>{toast}</div>
  {/if}

	{#if subtitleManagerOpen}
	  <div class="upload-backdrop subtitle-management-backdrop" role="presentation" on:click={() => subtitleManagerOpen = false}>
		<div class="subtitle-management-dialog" role="dialog" aria-modal="true" aria-label={subtitleManagerHeading} tabindex="-1" on:click|stopPropagation on:keydown|stopPropagation>
		  <button class="folder-picker-close subtitle-management-close" type="button" aria-label="关闭字幕管理" on:click={() => subtitleManagerOpen = false}>×</button>
		  <SubtitleManager request={api} notify={notify} onChanged={subtitleInventoryChanged} videoPaths={subtitleManagerPaths} heading={subtitleManagerHeading} compact={true} />
		</div>
	  </div>
	{/if}

	{#if uploadOpen && uploadTarget}
	  <div class="upload-backdrop" role="presentation" on:click={closeUploadFromBackdrop}>
		<div class="upload-dialog" role="dialog" aria-modal="true" aria-labelledby="upload-title">
		  <header>
			<div><span class="section-tag">LOCAL SUBTITLE UPLOAD</span><h2 id="upload-title">{uploadScope === 'series' ? '为整部剧批量上传字幕' : '上传本地字幕'}</h2></div>
			<button class="folder-picker-close" type="button" aria-label="关闭" disabled={uploadBusy} on:click={closeSubtitleUpload}>×</button>
		  </header>
		  <div class="upload-target">
			<strong>{uploadScope === 'series' ? (uploadTarget.series_title || uploadTarget.title) : (uploadTarget.episode_title || uploadTarget.title || uploadTarget.name)}</strong>
			<code>{uploadScope === 'series' ? uploadTarget.directory_path : uploadTarget.path}</code>
			<small>{uploadScope === 'series' ? '可多选字幕或上传 ZIP；按 SxxExx、Exx、“第 N 集”等集数标记匹配。' : '字幕会校验并转换为 UTF-8，然后直接保存到视频旁。'}</small>
		  </div>
		  <label class:dragging={uploadDragging} class="upload-dropzone" on:dragenter|preventDefault={() => uploadDragging = true} on:dragover|preventDefault={() => uploadDragging = true} on:dragleave|preventDefault={() => uploadDragging = false} on:drop={dropUploadFiles}>
			<input type="file" accept=".srt,.ass,.ssa,.vtt,.sub,.zip,.rar,.7z" multiple={uploadScope === 'series'} on:change={(event) => setUploadFiles(event.currentTarget.files || [])} />
			<span>⇧</span><strong>{uploadFiles.length ? '已选择 ' + uploadFiles.length + ' 个文件' : '点击选择或拖入字幕文件'}</strong>
			<small>{uploadScope === 'series' ? '支持多文件及 ZIP 批量上传，最多 100 个字幕' : '支持 SRT / ASS / SSA / VTT / SUB / ZIP / RAR / 7z'}</small>
		  </label>
		  {#if uploadFiles.length}
			<div class="upload-file-list">
			  {#each uploadFiles as file, index (file.name + '-' + file.lastModified + '-' + index)}
				<div><span><strong>{file.name}</strong><small>{formatBytes(file.size)}</small></span><button type="button" disabled={uploadBusy} on:click={() => removeUploadFile(index)}>移除</button></div>
			  {/each}
			</div>
		  {/if}
		  <div class="upload-options">
			<label><span>字幕语言</span><select bind:value={uploadLanguage}><option value="zh-CN">简体中文（zh-CN）</option><option value="ze">中英双语（ze）</option><option value="zh-TW">繁体中文（zh-TW）</option><option value="zh">中文（zh）</option></select></label>
			<label class="upload-overwrite"><input type="checkbox" bind:checked={uploadForce} /><span>覆盖视频旁已有的同语言、同格式字幕</span></label>
		  </div>
		  {#if uploadError}<div class="inline-error"><span>{uploadError}</span></div>{/if}
		  {#if uploadResult}
			<div class="upload-result">
			  <strong>成功 {uploadResult.uploaded} · 失败 {uploadResult.failed} · 未匹配 {uploadResult.unmatched}</strong>
			  {#each uploadResult.outcomes as outcome, index (outcome.source_name + '-' + (outcome.video_path || '') + '-' + index)}
				<div class={outcome.status}><b>{outcome.status === 'uploaded' ? '✓' : '!'}</b><span><strong>{outcome.source_name}</strong><small>{outcome.message}{outcome.saved_path ? ' · ' + outcome.saved_path : ''}</small></span></div>
			  {/each}
			</div>
		  {/if}
		  <footer><button class="button secondary" type="button" disabled={uploadBusy} on:click={closeSubtitleUpload}>{uploadResult?.uploaded ? '完成' : '取消'}</button><button class="button primary" type="button" disabled={uploadBusy || !uploadFiles.length} on:click={submitSubtitleUpload}>{uploadBusy ? '上传并处理…' : uploadScope === 'series' ? '上传并自动匹配剧集' : '上传到视频旁'}</button></footer>
		</div>
	  </div>
	{/if}

	{#if folderPickerOpen}
	  <div class="folder-picker-backdrop" role="presentation" on:click={closeFolderPickerFromBackdrop}>
		<div class="folder-picker" role="dialog" aria-modal="true" aria-labelledby="folder-picker-title">
		  <header>
			<div><span class="section-tag">CONTAINER DIRECTORY</span><h2 id="folder-picker-title">{folderPickerTarget === 'media' ? '选择扫描目录' : '选择仅手动目录'}</h2></div>
			<button class="folder-picker-close" type="button" aria-label="关闭" on:click={() => folderPickerOpen = false}>×</button>
		  </header>
		  {#if folderPickerListing?.roots.length}
			<div class="folder-picker-roots">
			  {#each folderPickerListing.roots as root (root.path)}
				<button type="button" class:active={folderPickerListing.current === root.path} on:click={() => loadDirectory(root.path)}>{root.name}</button>
			  {/each}
			</div>
		  {/if}
		  <div class="folder-picker-location">
			<button type="button" disabled={!folderPickerListing?.parent || folderPickerLoading} on:click={() => loadDirectory(folderPickerListing?.parent || '')}>← 上一级</button>
			<code>{folderPickerListing?.current || '正在读取 /media…'}</code>
			<button type="button" class="select-current" disabled={!folderPickerListing || !canSelectScanDirectory(folderPickerListing.current)} on:click={() => folderPickerListing && toggleFolderSelection(folderPickerListing.current)}>
			  {folderPickerListing && folderPickerSelected.includes(folderPickerListing.current) ? '取消当前目录' : '选择当前目录'}
			</button>
		  </div>
		  {#if folderPickerError}
			<div class="inline-error"><span>{folderPickerError}</span><button on:click={() => loadDirectory(folderPickerListing?.current || '')}>重试</button></div>
		  {/if}
		  <div class="folder-picker-list" aria-busy={folderPickerLoading}>
			{#if folderPickerLoading}
			  <div class="panel-loader"><span></span><span></span><span></span></div>
			{:else if folderPickerListing?.entries.length}
			  {#each folderPickerListing.entries as entry (entry.path)}
				<div class="folder-picker-entry">
				  <button class="folder-entry-open" type="button" on:click={() => loadDirectory(entry.path)}><span>▰</span><div><strong>{entry.name}</strong><small>{entry.has_children ? '包含子文件夹' : '当前层级无子文件夹'}</small></div><b>进入 ›</b></button>
				  <button class:active={folderPickerSelected.includes(entry.path)} class="folder-entry-select" type="button" on:click={() => toggleFolderSelection(entry.path)}>{folderPickerSelected.includes(entry.path) ? '已选择' : '选择'}</button>
				</div>
			  {/each}
			{:else if folderPickerListing}
			  <div class="empty-state"><b>这个目录没有子文件夹</b><span>可以直接选择当前目录。</span></div>
			{/if}
		  </div>
		  <div class="folder-picker-selected">
			<strong>已选择 {folderPickerSelected.length} 个目录</strong>
			{#if folderPickerSelected.length}
			  <div>{#each folderPickerSelected as path (path)}<span><code>{path}</code><button type="button" on:click={() => toggleFolderSelection(path)}>×</button></span>{/each}</div>
			{:else}
			  <small>尚未选择目录；不会自动扫描 /media 根目录。</small>
			{/if}
		  </div>
		  <footer><button class="button secondary" type="button" on:click={() => folderPickerOpen = false}>取消</button><button class="button primary" type="button" on:click={applyFolderPicker}>使用所选目录</button></footer>
		</div>
	  </div>
	{/if}
{#if !authReady || !authenticated}
  <AuthGate ready={authReady} initialized={authInitialized} setupAvailable={authSetupAvailable} error={authError} onAuthenticated={handleAuthenticated} onInitialized={() => { void initializeAuthentication(); }} />
{/if}
</div>
