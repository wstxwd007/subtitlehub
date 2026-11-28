package model

import "time"

const StateVersion = 12

type MatchGrade string

const (
	MatchGradeS      MatchGrade = "s"
	MatchGradeA      MatchGrade = "a"
	MatchGradeB      MatchGrade = "b"
	MatchGradeC      MatchGrade = "c"
	MatchGradeReject MatchGrade = "reject"
)

const (
	IdentityLevelMovie   = "movie"
	IdentityLevelSeries  = "series"
	IdentityLevelEpisode = "episode"
)

const (
	TaskTypeScan          = "scan"
	TaskTypeDownload      = "download"
	TaskTypeMediaDownload = "media-download"
	TaskTypeUpload        = "upload"

	TaskStatusRunning = "running"
	TaskStatusSuccess = "success"
	TaskStatusPartial = "partial"
	TaskStatusFailed  = "failed"
)

type Settings struct {
	MediaRoots              []string   `json:"media_roots"`
	ManualOnlyDirectories   []string   `json:"manual_only_directories"`
	ScanIntervalMinutes     int        `json:"scan_interval_minutes"`
	AutoDownload            bool       `json:"auto_download"`
	Overwrite               bool       `json:"overwrite"`
	AutoDownloadChinese     bool       `json:"auto_download_chinese_movies"`
	AutoDownloadSeries      bool       `json:"auto_download_series"`
	DetectEmbeddedSubtitles bool       `json:"detect_embedded_subtitles"`
	SkipEmbeddedChinese     bool       `json:"skip_embedded_chinese"`
	PreferredLanguages      []string   `json:"preferred_languages"`
	PreferredFormats        []string   `json:"preferred_formats"`
	MinimumScore            int        `json:"minimum_score"`
	MinimumMatchGrade       MatchGrade `json:"minimum_match_grade"`
	MaxSearchResults        int        `json:"max_search_results"`
	ProxyURL                string     `json:"proxy_url"`
	SubtitleLanguageTag     string     `json:"subtitle_language_tag"`
	RequestTimeoutSeconds   int        `json:"request_timeout_seconds"`
}

type OpenSubtitlesSettings struct {
	Enabled  bool   `json:"enabled"`
	BaseURL  string `json:"base_url"`
	APIKey   string `json:"api_key"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type ASSRTSettings struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"base_url"`
	Token   string `json:"token"`
}

// SubHDSettings configures the conservative HTML provider. SubHD does not
// publish a stable public API, so mirrors and pacing remain user-configurable
// and the provider stops instead of attempting to bypass a CAPTCHA.
type SubHDSettings struct {
	Enabled                bool     `json:"enabled"`
	BaseURL                string   `json:"base_url"`
	MirrorURLs             []string `json:"mirror_urls"`
	Cookie                 string   `json:"cookie,omitempty"`
	RequestIntervalSeconds int      `json:"request_interval_seconds"`
	TimeoutSeconds         int      `json:"timeout_seconds"`
	CooldownSeconds        int      `json:"cooldown_seconds"`
}

// CustomProviderSettings describes an additional provider that speaks one of
// the protocols SubtitleHub already knows. Built-in providers can be removed
// from an installation and added back later as compatible custom endpoints.
type CustomProviderSettings struct {
	ID                     string   `json:"id"`
	Name                   string   `json:"name"`
	Type                   string   `json:"type"`
	Enabled                bool     `json:"enabled"`
	BaseURL                string   `json:"base_url"`
	MirrorURLs             []string `json:"mirror_urls"`
	Cookie                 string   `json:"cookie,omitempty"`
	RequestIntervalSeconds int      `json:"request_interval_seconds,omitempty"`
	TimeoutSeconds         int      `json:"timeout_seconds,omitempty"`
	CooldownSeconds        int      `json:"cooldown_seconds,omitempty"`
	Token                  string   `json:"token,omitempty"`
	APIKey                 string   `json:"api_key,omitempty"`
	Username               string   `json:"username,omitempty"`
	Password               string   `json:"password,omitempty"`
}

type ProviderSettings struct {
	OpenSubtitles OpenSubtitlesSettings    `json:"opensubtitles"`
	ASSRT         ASSRTSettings            `json:"assrt"`
	SubHD         SubHDSettings            `json:"subhd"`
	Custom        []CustomProviderSettings `json:"custom"`
	Removed       []string                 `json:"removed_providers"`
	SearchOrder   []string                 `json:"search_order"`
	DownloadOrder []string                 `json:"download_order"`
}

type FileRef struct {
	ID                   int64               `json:"id"`
	Provider             string              `json:"provider"`
	ProviderNameSnapshot string              `json:"provider_name_snapshot,omitempty"`
	ProviderType         string              `json:"provider_type,omitempty"`
	ProviderFileID       string              `json:"provider_file_id"`
	Name                 string              `json:"name"`
	Format               string              `json:"format"`
	Language             string              `json:"language"`
	DownloadURL          string              `json:"download_url,omitempty"`
	Title                string              `json:"title"`
	Release              string              `json:"release"`
	Score                int                 `json:"score,omitempty"`
	ScoreReasons         []string            `json:"score_reasons"`
	MatchGrade           MatchGrade          `json:"match_grade,omitempty"`
	MatchGradeReasons    []string            `json:"match_grade_reasons"`
	ReleaseFitLevel      string              `json:"release_fit_level,omitempty"`
	IdentityFit          IdentityFitEvidence `json:"identity_fit,omitempty"`
	ReleaseFit           ReleaseFitEvidence  `json:"release_fit,omitempty"`
	CreatedAt            time.Time           `json:"created_at"`
}

// TaskSummary keeps frequently displayed task results machine-readable while
// Message remains available for old records and detailed diagnostics.
type TaskSummary struct {
	Indexed         int `json:"indexed,omitempty"`
	Processed       int `json:"processed,omitempty"`
	ManualOnly      int `json:"manual_only,omitempty"`
	ExternalChinese int `json:"external_chinese,omitempty"`
	EmbeddedChinese int `json:"embedded_chinese,omitempty"`
	Missing         int `json:"missing,omitempty"`
	Deferred        int `json:"deferred,omitempty"`
	Ignored         int `json:"ignored,omitempty"`
	Matched         int `json:"matched,omitempty"`
	Downloaded      int `json:"downloaded,omitempty"`
	Failed          int `json:"failed,omitempty"`
	Uploaded        int `json:"uploaded,omitempty"`
	Unmatched       int `json:"unmatched,omitempty"`
}

type Task struct {
	IdentityFit          IdentityFitEvidence `json:"identity_fit,omitempty"`
	ReleaseFit           ReleaseFitEvidence  `json:"release_fit,omitempty"`
	MatchGradeReasons    []string            `json:"match_grade_reasons"`
	ID                   string              `json:"id"`
	Type                 string              `json:"type"`
	Status               string              `json:"status"`
	Target               string              `json:"target"`
	Message              string              `json:"message"`
	Provider             string              `json:"provider,omitempty"`
	ProviderNameSnapshot string              `json:"provider_name_snapshot,omitempty"`
	ProviderType         string              `json:"provider_type,omitempty"`
	Score                int                 `json:"score,omitempty"`
	MatchGrade           MatchGrade          `json:"match_grade,omitempty"`
	ReleaseFitLevel      string              `json:"release_fit_level,omitempty"`
	Occurrences          int                 `json:"occurrences,omitempty"`
	Targets              []string            `json:"targets,omitempty"`
	ScanID               string              `json:"scan_id,omitempty"`
	Category             string              `json:"category,omitempty"`
	Summary              *TaskSummary        `json:"summary,omitempty"`
	StartedAt            time.Time           `json:"started_at"`
	FinishedAt           time.Time           `json:"finished_at,omitempty"`
}

type DownloadRecord struct {
	ID                   string              `json:"id"`
	FileID               int64               `json:"file_id"`
	Provider             string              `json:"provider"`
	ProviderNameSnapshot string              `json:"provider_name_snapshot,omitempty"`
	ProviderType         string              `json:"provider_type,omitempty"`
	Name                 string              `json:"name"`
	SavedPath            string              `json:"saved_path,omitempty"`
	VideoPath            string              `json:"video_path,omitempty"`
	Score                int                 `json:"score,omitempty"`
	MatchGrade           MatchGrade          `json:"match_grade,omitempty"`
	ReleaseFitLevel      string              `json:"release_fit_level,omitempty"`
	IdentityFit          IdentityFitEvidence `json:"identity_fit,omitempty"`
	ReleaseFit           ReleaseFitEvidence  `json:"release_fit,omitempty"`
	Client               string              `json:"client"`
	CreatedAt            time.Time           `json:"created_at"`
	DeletedAt            time.Time           `json:"deleted_at,omitempty"`
}

type EmbeddedSubtitleStream struct {
	Index    int    `json:"index"`
	Codec    string `json:"codec"`
	Language string `json:"language"`
	Title    string `json:"title"`
	Chinese  bool   `json:"chinese"`
}

type EmbeddedSubtitleCacheEntry struct {
	VideoWidth             int                      `json:"video_width,omitempty"`
	VideoHeight            int                      `json:"video_height,omitempty"`
	VideoDimensionsChecked bool                     `json:"video_dimensions_checked,omitempty"`
	SizeBytes              int64                    `json:"size_bytes"`
	ModifiedUnix           int64                    `json:"modified_unix"`
	DurationSeconds        int64                    `json:"duration_seconds,omitempty"`
	ProbeVersion           int                      `json:"probe_version,omitempty"`
	EmbeddedChecked        bool                     `json:"embedded_checked,omitempty"`
	CheckedAt              time.Time                `json:"checked_at"`
	Streams                []EmbeddedSubtitleStream `json:"streams"`
}

type MovieHashCacheEntry struct {
	SizeBytes        int64     `json:"size_bytes"`
	ModifiedUnixNano int64     `json:"modified_unix_nano"`
	MovieHash        string    `json:"moviehash"`
	CalculatedAt     time.Time `json:"calculated_at"`
}

// ScanRecord remembers the last automatic subtitle attempt for one video.
// The media signature invalidates the record as soon as the video or one of
// its relevant sidecar files changes. NextRetryAt prevents unchanged misses
// from generating the same provider traffic and task row every scan interval.
type ScanRecord struct {
	Signature    string    `json:"signature"`
	LastOutcome  string    `json:"last_outcome"`
	LastError    string    `json:"last_error,omitempty"`
	FailureCount int       `json:"failure_count,omitempty"`
	LastAttempt  time.Time `json:"last_attempt,omitempty"`
	NextRetryAt  time.Time `json:"next_retry_at,omitempty"`
}

type IgnoredMediaRule struct {
	ID        string    `json:"id"`
	Scope     string    `json:"scope"`
	Path      string    `json:"path,omitempty"`
	SeriesKey string    `json:"series_key,omitempty"`
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"created_at"`
}

type Counters struct {
	ScanID           string    `json:"scan_id,omitempty"`
	ScannedVideos    int64     `json:"scanned_videos"`
	MatchedSubtitles int64     `json:"matched_subtitles"`
	Downloaded       int64     `json:"downloaded"`
	Failed           int64     `json:"failed"`
	SkippedExisting  int64     `json:"skipped_existing"`
	LastScanAt       time.Time `json:"last_scan_at,omitempty"`
}

type State struct {
	Version               int                                   `json:"version"`
	Settings              Settings                              `json:"settings"`
	Providers             ProviderSettings                      `json:"providers"`
	FileRefs              []FileRef                             `json:"file_refs"`
	Tasks                 []Task                                `json:"tasks"`
	Downloads             []DownloadRecord                      `json:"downloads"`
	EmbeddedSubtitleCache map[string]EmbeddedSubtitleCacheEntry `json:"embedded_subtitle_cache,omitempty"`
	MovieHashCache        map[string]MovieHashCacheEntry        `json:"moviehash_cache,omitempty"`
	ScanRecords           map[string]ScanRecord                 `json:"scan_records,omitempty"`
	IgnoredMedia          []IgnoredMediaRule                    `json:"ignored_media,omitempty"`
	Counters              Counters                              `json:"counters"`
	UpdatedAt             time.Time                             `json:"updated_at"`
}

type SearchRequest struct {
	VideoSource       string `json:"-"`
	VideoResolution   string `json:"-"`
	Query             string `json:"query"`
	VideoPath         string `json:"video_path,omitempty"`
	Languages         string `json:"languages"`
	SeasonNumber      int    `json:"season_number"`
	EpisodeNumber     int    `json:"episode_number"`
	Year              int    `json:"year"`
	IMDBID            string `json:"imdb_id"`
	TMDBID            string `json:"tmdb_id"`
	MediaKind         string `json:"media_kind,omitempty"`
	SeriesIMDBID      string `json:"series_imdb_id,omitempty"`
	SeriesTMDBID      string `json:"series_tmdb_id,omitempty"`
	EpisodeIMDBID     string `json:"episode_imdb_id,omitempty"`
	EpisodeTMDBID     string `json:"episode_tmdb_id,omitempty"`
	MovieHash         string `json:"moviehash"`
	Type              string `json:"type"`
	Page              int    `json:"page"`
	HearingImpaired   string `json:"hearing_impaired"`
	MachineTranslated string `json:"machine_translated"`
	AITranslated      string `json:"ai_translated"`
}

type SearchResult struct {
	FileID            int64               `json:"file_id"`
	Provider          string              `json:"provider"`
	ProviderName      string              `json:"provider_name,omitempty"`
	ProviderType      string              `json:"provider_type,omitempty"`
	ProviderFileID    string              `json:"provider_file_id"`
	Title             string              `json:"title"`
	Release           string              `json:"release"`
	FileName          string              `json:"file_name"`
	Format            string              `json:"format"`
	Language          string              `json:"language"`
	Score             int                 `json:"score"`
	ScoreReasons      []string            `json:"score_reasons"`
	MatchGrade        MatchGrade          `json:"match_grade"`
	MatchGradeReasons []string            `json:"match_grade_reasons"`
	ReleaseFitLevel   string              `json:"release_fit_level"`
	QualityRank       int                 `json:"-"`
	DownloadCount     int                 `json:"download_count"`
	Rating            float64             `json:"rating"`
	UploadDate        string              `json:"upload_date"`
	HearingImpaired   bool                `json:"hearing_impaired"`
	MachineTranslated bool                `json:"machine_translated"`
	AITranslated      bool                `json:"ai_translated"`
	Trusted           bool                `json:"trusted"`
	Year              int                 `json:"year"`
	SeasonNumber      int                 `json:"season_number"`
	EpisodeNumber     int                 `json:"episode_number"`
	IMDBID            int                 `json:"imdb_id"`
	TMDBID            int                 `json:"tmdb_id"`
	IMDBIDLevel       string              `json:"imdb_id_level,omitempty"`
	TMDBIDLevel       string              `json:"tmdb_id_level,omitempty"`
	MatchMethod       string              `json:"match_method,omitempty"`
	IdentityFit       IdentityFitEvidence `json:"identity_fit"`
	ReleaseFit        ReleaseFitEvidence  `json:"release_fit"`
	DownloadURL       string              `json:"-"`
}

type IdentityFitEvidence struct {
	Title           string `json:"title"`
	TitleStrength   string `json:"title_strength"`
	TitleSimilarity int    `json:"title_similarity"`
	IMDB            string `json:"imdb"`
	TMDB            string `json:"tmdb"`
	Year            string `json:"year"`
	Season          string `json:"season"`
	Episode         string `json:"episode"`
	StrongConflict  bool   `json:"strong_conflict"`
}

type ReleaseFitEvidence struct {
	Source       string `json:"source"`
	Resolution   string `json:"resolution"`
	ReleaseGroup string `json:"release_group"`
	Edition      string `json:"edition,omitempty"`
}

type DownloadedFile struct {
	Name        string
	Content     []byte
	ContentType string
}

type ProviderStatus struct {
	ID                  string     `json:"id"`
	Name                string     `json:"name"`
	Kind                string     `json:"kind"`
	Enabled             bool       `json:"enabled"`
	Configured          bool       `json:"configured"`
	DownloadConfigured  bool       `json:"download_configured"`
	Healthy             bool       `json:"healthy"`
	State               string     `json:"state"`
	Message             string     `json:"message"`
	SearchHealthy       bool       `json:"search_healthy"`
	SearchMessage       string     `json:"search_message"`
	SearchCheckedAt     time.Time  `json:"search_checked_at,omitempty"`
	DownloadHealthy     bool       `json:"download_healthy"`
	DownloadVerified    bool       `json:"download_verified"`
	DownloadMessage     string     `json:"download_message"`
	DownloadCheckedAt   time.Time  `json:"download_checked_at,omitempty"`
	AuthHealthy         bool       `json:"auth_healthy"`
	AuthVerified        bool       `json:"auth_verified"`
	AuthMessage         string     `json:"auth_message"`
	AuthCheckedAt       time.Time  `json:"auth_checked_at,omitempty"`
	LinkHealthy         bool       `json:"link_healthy"`
	LinkVerified        bool       `json:"link_verified"`
	LinkMessage         string     `json:"link_message"`
	LinkCheckedAt       time.Time  `json:"link_checked_at,omitempty"`
	FileHealthy         bool       `json:"file_healthy"`
	FileVerified        bool       `json:"file_verified"`
	FileMessage         string     `json:"file_message"`
	FileCheckedAt       time.Time  `json:"file_checked_at,omitempty"`
	CheckedAt           time.Time  `json:"checked_at,omitempty"`
	LastSuccessAt       *time.Time `json:"last_success_at,omitempty"`
	LastFailureAt       *time.Time `json:"last_failure_at,omitempty"`
	FailureSince        *time.Time `json:"failure_since,omitempty"`
	RetryAt             *time.Time `json:"retry_at,omitempty"`
	ConsecutiveFailures int        `json:"consecutive_failures,omitempty"`
}
