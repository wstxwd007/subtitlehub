package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/wstxwd007/subtitlehub/internal/matcher"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

const maxMediaLibraryItems = 20000

var (
	animeDashEpisodePattern = regexp.MustCompile(`(?i)[ ._-]+-[ ._-]*(\d{1,3})(?:v\d+)?(?:[ ._\-\[(]|$)`)
	chineseEpisodePattern   = regexp.MustCompile(`第[[:space:]]*(\d{1,3})[[:space:]]*[集话話]`)
	seasonDirectoryPattern  = regexp.MustCompile(`(?i)^(?:season[ ._-]*|s)(\d{1,2})$`)
	chineseSeasonPattern    = regexp.MustCompile(`^第[[:space:]]*(\d{1,2})[[:space:]]*季$`)
)

type MediaRootStatus struct {
	Path       string `json:"path"`
	Available  bool   `json:"available"`
	VideoCount int    `json:"video_count"`
	Error      string `json:"error,omitempty"`
}

type MediaSubtitleInfo struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	Format     string    `json:"format"`
	Language   string    `json:"language"`
	Chinese    bool      `json:"chinese"`
	Detection  string    `json:"detection"`
	SizeBytes  int64     `json:"size_bytes"`
	ModifiedAt time.Time `json:"modified_at"`
}

type BlurayPlaylistCandidate struct {
	ID              string `json:"id"`
	DurationSeconds int64  `json:"duration_seconds"`
	ClipCount       int    `json:"clip_count"`
	MultiAngle      bool   `json:"multi_angle"`
}
type MediaItem struct {
	ContainerKind           string                    `json:"container_kind,omitempty"`
	DiscPath                string                    `json:"disc_path,omitempty"`
	PlaylistPath            string                    `json:"playlist_path,omitempty"`
	SelectedPlaylistID      string                    `json:"selected_playlist_id,omitempty"`
	PlaylistSelectionStatus string                    `json:"playlist_selection_status,omitempty"`
	PlaylistCandidates      []BlurayPlaylistCandidate `json:"playlist_candidates"`
	ClipPaths               []string                  `json:"clip_paths"`
	MovieHashEligible       bool                      `json:"movie_hash_eligible"`
	SelectionSignature      string                    `json:"selection_signature,omitempty"`
	SelectionManual         bool                      `json:"selection_manual,omitempty"`
	SelectionInvalidated    bool                      `json:"selection_invalidated,omitempty"`
	DiscDiagnostic          string                    `json:"disc_diagnostic,omitempty"`

	ID                         string                         `json:"id"`
	MediaID                    string                         `json:"media_id"`
	Path                       string                         `json:"path"`
	Root                       string                         `json:"root"`
	RelativePath               string                         `json:"relative_path"`
	Directory                  string                         `json:"directory"`
	DirectoryPath              string                         `json:"directory_path"`
	Kind                       string                         `json:"kind"`
	SeriesKey                  string                         `json:"series_key,omitempty"`
	SeriesTitle                string                         `json:"series_title,omitempty"`
	Name                       string                         `json:"name"`
	Title                      string                         `json:"title"`
	OriginalTitle              string                         `json:"original_title,omitempty"`
	Year                       int                            `json:"year,omitempty"`
	Season                     int                            `json:"season,omitempty"`
	Episode                    int                            `json:"episode,omitempty"`
	Resolution                 string                         `json:"resolution,omitempty"`
	Source                     string                         `json:"source,omitempty"`
	SizeBytes                  int64                          `json:"size_bytes"`
	DurationSeconds            int64                          `json:"duration_seconds,omitempty"`
	ModifiedAt                 time.Time                      `json:"modified_at"`
	Subtitles                  []MediaSubtitleInfo            `json:"subtitles"`
	EmbeddedSubtitles          []model.EmbeddedSubtitleStream `json:"embedded_subtitles"`
	HasSubtitle                bool                           `json:"has_subtitle"`
	HasChineseSubtitle         bool                           `json:"has_chinese_subtitle"`
	HasEmbeddedSubtitle        bool                           `json:"has_embedded_subtitle"`
	HasEmbeddedChineseSubtitle bool                           `json:"has_embedded_chinese_subtitle"`
	EmbeddedDetection          string                         `json:"embedded_detection"`
	Ignored                    bool                           `json:"ignored"`
	IgnoreScope                string                         `json:"ignore_scope,omitempty"`
	Category                   string                         `json:"category"`
	ManualOnly                 bool                           `json:"manual_only"`
	IMDBID                     string                         `json:"imdb_id,omitempty"`
	TMDBID                     string                         `json:"tmdb_id,omitempty"`
	MetadataSource             string                         `json:"metadata_source,omitempty"`
	Overview                   string                         `json:"overview,omitempty"`
	Tagline                    string                         `json:"tagline,omitempty"`
	Genres                     []string                       `json:"genres"`
	Rating                     float64                        `json:"rating,omitempty"`
	Runtime                    int                            `json:"runtime,omitempty"`
	Premiered                  string                         `json:"premiered,omitempty"`
	EpisodeTitle               string                         `json:"episode_title,omitempty"`
	EpisodeOverview            string                         `json:"episode_overview,omitempty"`
	PosterPath                 string                         `json:"poster_path,omitempty"`
	BackdropPath               string                         `json:"backdrop_path,omitempty"`
}

type MediaLibrary struct {
	Roots                    []MediaRootStatus  `json:"roots"`
	Items                    []MediaItem        `json:"items"`
	TotalVideos              int                `json:"total_videos"`
	WithSubtitle             int                `json:"with_subtitle"`
	WithChineseSubtitle      int                `json:"with_chinese_subtitle"`
	WithEmbeddedChinese      int                `json:"with_embedded_chinese"`
	MissingChinese           int                `json:"missing_chinese"`
	ManualOnlyVideos         int                `json:"manual_only_videos"`
	AutoEligibleVideos       int                `json:"auto_eligible_videos"`
	IgnoredVideos            int                `json:"ignored_videos"`
	Truncated                bool               `json:"truncated"`
	ScannedAt                time.Time          `json:"scanned_at"`
	EmbeddedDetectionEnabled bool               `json:"embedded_detection_enabled"`
	EmbeddedDetectionError   string             `json:"embedded_detection_error,omitempty"`
	IndexReady               bool               `json:"index_ready"`
	IndexStale               bool               `json:"index_stale"`
	Refreshing               bool               `json:"refreshing"`
	Refresh                  MediaRefreshStatus `json:"refresh"`
}

type MediaDownloadResult struct {
	VideoPath    string `json:"video_path"`
	SavedPath    string `json:"saved_path"`
	Provider     string `json:"provider"`
	Score        int    `json:"score"`
	SubtitleName string `json:"subtitle_name"`
}

type MediaIgnoreResult struct {
	Ignored bool   `json:"ignored"`
	Scope   string `json:"scope"`
	Label   string `json:"label"`
}

type mediaVideoCandidate struct {
	path         string
	root         string
	relativePath string
	info         fs.FileInfo
	signature    string
	disc         *blurayDisc
}

func (a *App) MediaLibrary(ctx context.Context) (MediaLibrary, error) {
	return a.refreshMediaIndexSync(ctx, false)
}

func (a *App) DownloadBestForMedia(ctx context.Context, requestedPath string, force bool) (MediaDownloadResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	videoPath, err := a.validateMediaVideoPath(requestedPath)
	if err != nil {
		return MediaDownloadResult{}, err
	}
	task := model.Task{
		ID: randomHex(8), Type: model.TaskTypeMediaDownload, Status: model.TaskStatusRunning, Target: videoPath,
		Message: "正在匹配并下载字幕", StartedAt: time.Now(),
	}
	a.addTask(task)

	a.mu.RLock()
	settings := cloneSettings(a.state.Settings)
	a.mu.RUnlock()
	media, err := a.identityForMedia(settings, videoPath)
	if err != nil {
		a.failMediaTask(task.ID, err)
		return MediaDownloadResult{}, err
	}
	request := mediaSearchRequest(settings, media, videoPath)
	searchCtx, cancel := context.WithTimeout(ctx, time.Duration(settings.RequestTimeoutSeconds)*time.Second)
	results, providerErrors, searchErr := a.searchForDownload(searchCtx, request)
	cancel()
	if searchErr != nil {
		a.failMediaTask(task.ID, searchErr)
		return MediaDownloadResult{}, searchErr
	}
	if len(results) == 0 {
		err = errors.New("没有找到可用字幕" + providerErrorSuffix(providerErrors))
		a.failMediaTask(task.ID, err)
		return MediaDownloadResult{}, err
	}
	bestScore := highestCandidateScore(results)
	if !hasEligibleDownloadCandidate(results, settings.MinimumMatchGrade) {
		message, _, _ := automaticCandidateFailure(results, settings.MinimumMatchGrade)
		err = errors.New(message + "；请改用手动选择" + providerErrorSuffix(providerErrors))
		a.finishTask(task.ID, model.TaskStatusFailed, err.Error(), highestCandidateProvider(results), bestScore, relevantCandidate(results, nil))
		return MediaDownloadResult{}, err
	}
	file, selected, attempts, err := a.downloadBestCandidate(
		ctx, results, settings.MinimumMatchGrade, videoPath, a.cachedVideoDuration(videoPath),
		"media-library", settings.RequestTimeoutSeconds,
	)
	if err != nil {
		provider := results[0].Provider
		if len(attempts) > 0 {
			provider = attempts[0].Provider
		}
		a.finishTask(task.ID, model.TaskStatusFailed, err.Error(), provider, bestScore, relevantCandidate(results, attempts))
		return MediaDownloadResult{}, err
	}
	if err := ctx.Err(); err != nil {
		a.finishTask(task.ID, model.TaskStatusFailed, err.Error(), selected.Provider, selected.Score, selected)
		return MediaDownloadResult{}, err
	}
	result, err := a.saveDownloadedSubtitleForMedia(videoPath, selected.FileID, file, force, settings.SubtitleLanguageTag)
	if err != nil {
		a.finishTask(task.ID, model.TaskStatusFailed, err.Error(), selected.Provider, selected.Score, selected)
		return MediaDownloadResult{}, err
	}
	result.Provider = selected.Provider
	result.Score = selected.Score
	a.finishTask(
		task.ID, model.TaskStatusSuccess, fallbackTaskMessage(attempts, selected, result.SavedPath),
		selected.Provider, selected.Score, selected,
	)
	return result, nil
}

func (a *App) SaveSearchResultForMedia(ctx context.Context, requestedPath string, fileID int64, force bool) (MediaDownloadResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	videoPath, err := a.validateMediaVideoPath(requestedPath)
	if err != nil {
		return MediaDownloadResult{}, err
	}
	if _, _, resolveErr := a.resolveBluray(videoPath, true); resolveErr != nil {
		return MediaDownloadResult{}, resolveErr
	}
	ref, ok := a.FileRef(fileID)
	if !ok {
		return MediaDownloadResult{}, errors.New("字幕记录已过期，请重新搜索")
	}
	task := model.Task{
		ID: randomHex(8), Type: model.TaskTypeMediaDownload, Status: model.TaskStatusRunning, Target: videoPath,
		Message: "正在下载选中的字幕", Provider: ref.Provider, StartedAt: time.Now(),
	}
	a.addTask(task)
	result, err := a.saveSubtitleForMedia(ctx, videoPath, fileID, force, "media-library-manual")
	if err != nil {
		a.finishTask(task.ID, model.TaskStatusFailed, err.Error(), ref.Provider, ref.Score, fileRefEvidence(ref))
		return MediaDownloadResult{}, err
	}
	result.Provider = ref.Provider
	a.finishTask(task.ID, model.TaskStatusSuccess, "已保存到 "+result.SavedPath, ref.Provider, ref.Score, fileRefEvidence(ref))
	return result, nil
}

func (a *App) SetMediaIgnored(requestedPath string, ignored bool) (MediaIgnoreResult, error) {
	videoPath, err := a.validateMediaVideoPath(requestedPath)
	if err != nil {
		return MediaIgnoreResult{}, err
	}
	a.mu.RLock()
	settings := cloneSettings(a.state.Settings)
	a.mu.RUnlock()
	rulePath := videoPath
	var identity mediaIdentityInfo
	discItem, isDisc, resolveErr := a.resolveBluray(videoPath, false)
	if resolveErr != nil {
		return MediaIgnoreResult{}, resolveErr
	}
	if isDisc {
		identity = mediaIdentityFromItem(discItem)
		rulePath = discItem.DiscPath
	} else {
		identity = mediaIdentityWithNFO(mediaRootForVideo(settings.MediaRoots, videoPath), videoPath, filepath.Base(videoPath))
	}
	policy := mediaPolicyFor(settings, videoPath, identity)
	scope := "video"
	label := identity.title
	if identity.kind == "episode" || policy.category == "tv" || policy.category == "anime" {
		scope = "series"
		label = identity.seriesTitle
		if label == "" {
			label = identity.title
		}
	}
	if label == "" {
		label = filepath.Base(videoPath)
	}
	if scope == "series" && identity.seriesKey == "" {
		identity.seriesKey = strings.ToLower(filepath.ToSlash(identity.directoryPath) + "|" + label)
	}
	a.mu.Lock()
	next := cloneState(a.state)
	filtered := make([]model.IgnoredMediaRule, 0, len(next.IgnoredMedia))
	for _, rule := range next.IgnoredMedia {
		matches := rule.Scope == scope
		if scope == "series" {
			matches = matches && rule.SeriesKey == identity.seriesKey
		} else {
			matches = matches && filepath.Clean(rule.Path) == filepath.Clean(rulePath)
		}
		if !matches {
			filtered = append(filtered, rule)
		}
	}
	if ignored {
		rule := model.IgnoredMediaRule{
			ID: randomHex(8), Scope: scope, Label: label, CreatedAt: time.Now(),
		}
		if scope == "series" {
			rule.SeriesKey = identity.seriesKey
			rule.Path = identity.directoryPath
		} else {
			rule.Path = rulePath
		}
		filtered = append(filtered, rule)
	}
	next.IgnoredMedia = filtered
	err = a.persistCandidateLocked(next)
	a.mu.Unlock()
	if err != nil {
		return MediaIgnoreResult{}, err
	}
	a.patchMediaIndexIgnored(videoPath, identity.seriesKey, ignored)
	a.StartMediaRefresh(false)
	return MediaIgnoreResult{Ignored: ignored, Scope: scope, Label: label}, nil
}

func (a *App) mediaIgnored(videoPath string, identity mediaIdentityInfo) (bool, string) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, rule := range a.state.IgnoredMedia {
		if rule.Scope == "series" && rule.SeriesKey != "" && rule.SeriesKey == identity.seriesKey {
			return true, "series"
		}
		if rule.Scope == "video" && filepath.Clean(rule.Path) == filepath.Clean(videoPath) {
			return true, "video"
		}
	}
	return false, ""
}

func (a *App) saveSubtitleForMedia(ctx context.Context, videoPath string, fileID int64, force bool, clientName string) (MediaDownloadResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ref, ok := a.FileRef(fileID)
	if !ok {
		return MediaDownloadResult{}, errors.New("字幕记录已过期，请重新搜索")
	}
	a.mu.RLock()
	settings := cloneSettings(a.state.Settings)
	a.mu.RUnlock()
	predictedPath, pathErr := a.mediaSubtitlePath(videoPath, settings.SubtitleLanguageTag, ref.Name)
	if pathErr != nil {
		return MediaDownloadResult{}, pathErr
	}
	if !force {
		if _, err := os.Stat(predictedPath); err == nil {
			return MediaDownloadResult{}, fmt.Errorf("目标字幕已存在：%s", predictedPath)
		}
	}
	downloadCtx, cancel := context.WithTimeout(ctx, time.Duration(settings.RequestTimeoutSeconds)*time.Second)
	file, err := a.download(downloadCtx, fileID, clientName)
	cancel()
	if err != nil {
		return MediaDownloadResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return MediaDownloadResult{}, err
	}
	return a.saveDownloadedSubtitleForMedia(videoPath, fileID, file, force, settings.SubtitleLanguageTag)
}

func (a *App) saveDownloadedSubtitleForMedia(
	videoPath string,
	fileID int64,
	file model.DownloadedFile,
	force bool,
	languageTag string,
) (MediaDownloadResult, error) {
	destination, err := a.writeMediaSubtitle(videoPath, languageTag, file.Name, file.Content, force)
	if err != nil {
		return MediaDownloadResult{}, fmt.Errorf("写入媒体目录失败：%w", err)
	}
	historyErr := a.setLastDownloadPath(fileID, destination, videoPath)
	a.patchMediaIndexSubtitle(videoPath, destination)
	a.clearScanRecord(videoPath)
	a.InvalidateMediaIndex()
	a.StartMediaRefresh(false)
	result := MediaDownloadResult{
		VideoPath: videoPath, SavedPath: destination, SubtitleName: filepath.Base(destination),
	}
	if ref, ok := a.FileRef(fileID); ok {
		result.Provider = ref.Provider
		result.Score = ref.Score
	}
	if historyErr != nil {
		return result, fmt.Errorf("字幕已保存到 %s，但下载记录持久化失败：%w", destination, historyErr)
	}
	return result, nil
}

func (a *App) validateMediaVideoPath(requestedPath string) (string, error) {
	videoPath := filepath.Clean(strings.TrimSpace(requestedPath))
	if videoPath == "." || !filepath.IsAbs(videoPath) {
		return "", errors.New("视频路径必须是已配置媒体目录中的绝对路径")
	}
	info, err := os.Stat(videoPath)
	if err != nil {
		return "", fmt.Errorf("视频文件不可用：%w", err)
	}
	if !info.Mode().IsRegular() || !isVideoFile(videoPath) {
		return "", errors.New("目标不是支持的视频文件")
	}
	resolvedVideo, err := filepath.EvalSymlinks(videoPath)
	if err != nil {
		return "", fmt.Errorf("无法解析视频路径：%w", err)
	}
	a.mu.RLock()
	roots := append([]string(nil), a.state.Settings.MediaRoots...)
	a.mu.RUnlock()
	for _, root := range roots {
		resolvedRoot, resolveErr := filepath.EvalSymlinks(root)
		if resolveErr != nil {
			continue
		}
		if pathWithinRoot(resolvedRoot, resolvedVideo) {
			if _, _, err := a.resolveBluray(videoPath, false); err != nil {
				return "", err
			}
			return videoPath, nil
		}
	}
	return "", errors.New("视频路径不在已配置的媒体目录中")
}

type mediaIdentityInfo struct {
	title, resolution, source, kind                  string
	originalTitle, imdbID, tmdbID, metadataSource    string
	seriesIMDBID, seriesTMDBID                       string
	episodeIMDBID, episodeTMDBID                     string
	directory, directoryPath, seriesKey, seriesTitle string
	overview, tagline, premiered                     string
	episodeTitle, episodeOverview                    string
	genres                                           []string
	rating                                           float64
	runtime                                          int
	year, season, episode                            int
}

func mediaRootForVideo(roots []string, videoPath string) string {
	best := ""
	for _, root := range roots {
		if pathWithinRoot(root, videoPath) && len(root) > len(best) {
			best = root
		}
	}
	return best
}

func mediaIdentity(root, videoPath, name string) mediaIdentityInfo {
	parsed := matcher.Parse(name)
	identity := mediaIdentityInfo{
		title: parsed.Title, year: parsed.Year, season: parsed.Season, episode: parsed.Episode,
		resolution: parsed.Resolution, source: parsed.Source, kind: "movie",
	}
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	if identity.episode == 0 {
		if match := chineseEpisodePattern.FindStringSubmatchIndex(base); match != nil {
			identity.episode, _ = strconv.Atoi(base[match[2]:match[3]])
			if title := matcher.Parse(strings.TrimSpace(base[:match[0]])).Title; title != "" {
				identity.title = title
			}
		} else if match := animeDashEpisodePattern.FindStringSubmatchIndex(base); match != nil {
			identity.episode, _ = strconv.Atoi(base[match[2]:match[3]])
			if title := matcher.Parse(strings.TrimSpace(base[:match[0]])).Title; title != "" {
				identity.title = title
			}
		}
	}

	actualDirectory := filepath.Dir(videoPath)
	// A disc image stores its playable stream below technical directories such
	// as BDMV/STREAM or VIDEO_TS. Those directories are an implementation
	// detail, not a level users should have to browse in the media catalogue.
	// Persist the logical movie directory in the index so every consumer uses
	// the same stable scope instead of repairing the path in the web UI.
	groupDirectory := logicalMediaDirectory(root, videoPath)
	if directorySeason := seasonFromDirectory(filepath.Base(actualDirectory)); directorySeason > 0 {
		if identity.season == 0 {
			identity.season = directorySeason
		}
		parent := filepath.Dir(actualDirectory)
		if root == "" || pathWithinRoot(root, parent) {
			groupDirectory = parent
		}
	}
	identity.directoryPath = groupDirectory
	identity.directory = "."
	if root != "" {
		if relative, err := filepath.Rel(root, groupDirectory); err == nil && relative != "" {
			identity.directory = relative
		}
	}

	if identity.episode > 0 {
		identity.kind = "episode"
		identity.seriesTitle = strings.TrimSpace(identity.title)
		if identity.seriesTitle == "" {
			identity.seriesTitle = strings.TrimSuffix(name, filepath.Ext(name))
		}
		identity.title = identity.seriesTitle
		identity.seriesKey = strings.ToLower(filepath.ToSlash(groupDirectory) + "|" + identity.seriesTitle)
	}
	return identity
}

func logicalMediaDirectory(root, videoPath string) string {
	directory := filepath.Clean(filepath.Dir(videoPath))
	base := strings.ToLower(filepath.Base(directory))
	if base == "stream" {
		bdmv := filepath.Dir(directory)
		if strings.EqualFold(filepath.Base(bdmv), "BDMV") {
			candidate := filepath.Dir(bdmv)
			if root == "" || pathWithinRoot(root, candidate) {
				return candidate
			}
		}
	}
	if base == "video_ts" {
		candidate := filepath.Dir(directory)
		if root == "" || pathWithinRoot(root, candidate) {
			return candidate
		}
	}
	return directory
}

func seasonFromDirectory(name string) int {
	for _, pattern := range []*regexp.Regexp{seasonDirectoryPattern, chineseSeasonPattern} {
		if match := pattern.FindStringSubmatch(name); len(match) == 2 {
			season, _ := strconv.Atoi(match[1])
			return season
		}
	}
	return 0
}

type mediaPolicyInfo struct {
	category   string
	manualOnly bool
}

func mediaPolicyFor(settings model.Settings, videoPath string, identity mediaIdentityInfo) mediaPolicyInfo {
	category := mediaCategory(videoPath, identity)
	manualOnly := false
	for _, directory := range settings.ManualOnlyDirectories {
		if pathWithinRoot(directory, videoPath) {
			manualOnly = true
			break
		}
	}
	if !manualOnly {
		switch category {
		case "chinese_movie":
			manualOnly = !settings.AutoDownloadChinese
		case "tv", "anime":
			manualOnly = !settings.AutoDownloadSeries
		}
	}
	return mediaPolicyInfo{category: category, manualOnly: manualOnly}
}

func mediaCategory(videoPath string, identity mediaIdentityInfo) string {
	category := "movie"
	for _, segment := range directorySegments(filepath.Dir(videoPath)) {
		switch segment {
		case "动漫", "动画", "动画片", "anime", "animation":
			return "anime"
		case "电视剧", "剧集", "电视", "tv", "tv shows", "tvshows", "series":
			category = "tv"
		case "华语电影", "国产电影", "大陆电影", "港台电影", "港澳台电影", "华语片":
			if category == "movie" {
				category = "chinese_movie"
			}
		}
	}
	if identity.kind == "episode" && category == "movie" {
		return "tv"
	}
	return category
}

func directorySegments(directory string) []string {
	parts := strings.FieldsFunc(filepath.ToSlash(filepath.Clean(directory)), func(character rune) bool {
		return character == '/'
	})
	segments := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.ToLower(strings.TrimSpace(strings.NewReplacer("_", " ", "-", " ").Replace(part)))
		part = strings.Join(strings.Fields(part), " ")
		if part != "" {
			segments = append(segments, part)
		}
	}
	return segments
}

func (a *App) failMediaTask(taskID string, err error) {
	a.finishTask(taskID, model.TaskStatusFailed, err.Error(), "", 0)
}

func providerErrorSuffix(providerErrors map[string]string) string {
	if len(providerErrors) == 0 {
		return ""
	}
	keys := make([]string, 0, len(providerErrors))
	for key := range providerErrors {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"："+providerErrors[key])
	}
	return "；" + strings.Join(parts, "；")
}

func shouldSkipMediaDirectory(name string) bool {
	return strings.HasPrefix(name, ".") || name == "@Recycle" || name == "@Recently-Snapshot"
}

func isSubtitleFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ass", ".ssa", ".srt", ".vtt", ".sub", ".sup", ".idx":
		return true
	default:
		return false
	}
}

func inspectSubtitle(path string, info fs.FileInfo) MediaSubtitleInfo {
	name := filepath.Base(path)
	language, chinese := subtitleLanguageFromName(name)
	detection := "未识别语言"
	if language != "und" {
		detection = "文件名语言标记"
	}
	if isTextSubtitle(path) {
		if content, err := readFileSample(path, 128<<10); err == nil {
			contentChinese, contentDetection := detectChineseSubtitleText(path, content)
			if contentChinese {
				chinese = true
				if language == "en" {
					language = "zh+en"
				} else if language == "und" {
					language = "zh"
				}
				if detection == "文件名语言标记" {
					detection += " + " + contentDetection
				} else {
					detection = contentDetection
				}
			}
		}
	}
	return MediaSubtitleInfo{
		Name: name, Path: path, Format: strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."),
		Language: language, Chinese: chinese, Detection: detection, SizeBytes: info.Size(), ModifiedAt: info.ModTime(),
	}
}

func detectChineseSubtitleText(path string, content []byte) (bool, string) {
	content = bytes.TrimPrefix(content, []byte{0xef, 0xbb, 0xbf})
	if matcher.IsChineseText(content) {
		return true, "字幕内容（UTF-8）"
	}
	if decoded, ok := decodeUTF16Sample(content); ok && matcher.IsChineseText(decoded) {
		return true, "字幕内容（UTF-16）"
	}
	if utf8.Valid(content) {
		return false, ""
	}
	iconvPath, err := exec.LookPath("iconv")
	if err != nil {
		return false, ""
	}
	encodings := detectSubtitleSampleEncodings(path)
	for _, encoding := range encodings {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		command := exec.CommandContext(ctx, iconvPath, "-f", encoding, "-t", "UTF-8")
		command.Stdin = bytes.NewReader(content)
		converted, convertErr := command.Output()
		cancel()
		if convertErr == nil && utf8.Valid(converted) && matcher.IsChineseText(converted) {
			return true, "字幕内容（" + strings.ToUpper(encoding) + "）"
		}
	}
	return false, ""
}

func decodeUTF16Sample(content []byte) ([]byte, bool) {
	if len(content) < 2 {
		return nil, false
	}
	littleEndian := content[0] == 0xff && content[1] == 0xfe
	bigEndian := content[0] == 0xfe && content[1] == 0xff
	if !littleEndian && !bigEndian {
		return nil, false
	}
	content = content[2:]
	if len(content)%2 != 0 {
		content = content[:len(content)-1]
	}
	values := make([]uint16, 0, len(content)/2)
	for index := 0; index+1 < len(content); index += 2 {
		if littleEndian {
			values = append(values, binary.LittleEndian.Uint16(content[index:index+2]))
		} else {
			values = append(values, binary.BigEndian.Uint16(content[index:index+2]))
		}
	}
	return []byte(string(utf16.Decode(values))), true
}

func detectSubtitleSampleEncodings(path string) []string {
	if detector, err := exec.LookPath("uchardet"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		output, detectErr := exec.CommandContext(ctx, detector, path).Output()
		cancel()
		if detectErr == nil {
			encoding := strings.TrimSpace(string(output))
			if encoding != "" && !strings.EqualFold(encoding, "unknown") && !strings.EqualFold(encoding, "ascii") {
				return []string{encoding}
			}
		}
	}
	return []string{"GB18030", "BIG5"}
}

func subtitleLanguageFromName(name string) (string, bool) {
	lower := strings.ToLower(name)
	if strings.Contains(lower, "简繁") || strings.Contains(lower, "繁简") || strings.Contains(lower, "双语") {
		return "zh", true
	}
	if strings.Contains(lower, "简体") || strings.Contains(lower, "简中") || hasNameToken(lower, "chs") ||
		hasNameToken(lower, "sc") || strings.Contains(lower, "zh-cn") || strings.Contains(lower, "zh_hans") ||
		strings.Contains(lower, "zh-hans") {
		return "zh-CN", true
	}
	if strings.Contains(lower, "繁体") || strings.Contains(lower, "繁中") || hasNameToken(lower, "cht") ||
		hasNameToken(lower, "tc") || strings.Contains(lower, "zh-tw") || strings.Contains(lower, "zh-hk") ||
		strings.Contains(lower, "zh_hant") || strings.Contains(lower, "zh-hant") {
		return "zh-TW", true
	}
	if strings.Contains(lower, "中文") || hasNameToken(lower, "zh") || hasNameToken(lower, "chi") || hasNameToken(lower, "zho") {
		return "zh", true
	}
	if hasNameToken(lower, "en") || hasNameToken(lower, "eng") || strings.Contains(lower, "english") {
		return "en", false
	}
	if hasNameToken(lower, "ja") || hasNameToken(lower, "jpn") {
		return "ja", false
	}
	if hasNameToken(lower, "ko") || hasNameToken(lower, "kor") {
		return "ko", false
	}
	return "und", false
}

func hasNameToken(value, target string) bool {
	fields := strings.FieldsFunc(value, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for _, field := range fields {
		if field == target {
			return true
		}
	}
	return false
}

func subtitleMatchesVideo(videoName, subtitleName string) bool {
	videoStem := strings.ToLower(strings.TrimSuffix(videoName, filepath.Ext(videoName)))
	subtitleStem := strings.ToLower(strings.TrimSuffix(subtitleName, filepath.Ext(subtitleName)))
	if subtitleStem == videoStem || !strings.HasPrefix(subtitleStem, videoStem) {
		return subtitleStem == videoStem
	}
	suffix := strings.TrimPrefix(subtitleStem, videoStem)
	return strings.HasPrefix(suffix, ".") || strings.HasPrefix(suffix, "-") ||
		strings.HasPrefix(suffix, "_") || strings.HasPrefix(suffix, " ") || strings.HasPrefix(suffix, "[")
}

func isTextSubtitle(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ass", ".ssa", ".srt", ".vtt":
		return true
	default:
		return false
	}
}

func readFileSample(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, limit))
}

func pathWithinRoot(root, target string) bool {
	relative, err := filepath.Rel(filepath.Clean(root), filepath.Clean(target))
	if err != nil {
		return false
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}
