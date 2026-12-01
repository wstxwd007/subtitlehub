package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/matcher"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

const maxSubtitleDeleteTargets = 100

type SubtitleInventoryItem struct {
	ID               string           `json:"id"`
	VideoID          string           `json:"video_id"`
	MediaID          string           `json:"media_id"`
	VideoPath        string           `json:"video_path"`
	VideoTitle       string           `json:"video_title"`
	SeriesTitle      string           `json:"series_title,omitempty"`
	Season           int              `json:"season,omitempty"`
	Episode          int              `json:"episode,omitempty"`
	SubtitlePath     string           `json:"subtitle_path"`
	Name             string           `json:"name"`
	Format           string           `json:"format"`
	Language         string           `json:"language"`
	Chinese          bool             `json:"chinese"`
	Detection        string           `json:"detection"`
	SizeBytes        int64            `json:"size_bytes"`
	ModifiedAt       time.Time        `json:"modified_at"`
	Source           string           `json:"source"`
	Managed          bool             `json:"managed"`
	Provider         string           `json:"provider,omitempty"`
	ProviderName     string           `json:"provider_name,omitempty"`
	ProviderType     string           `json:"provider_type,omitempty"`
	Score            int              `json:"score,omitempty"`
	ScoreKnown       bool             `json:"score_known"`
	MatchGrade       model.MatchGrade `json:"match_grade,omitempty"`
	ReleaseFitLevel  string           `json:"release_fit_level,omitempty"`
	DownloadRecordID string           `json:"download_record_id,omitempty"`
	DownloadedAt     time.Time        `json:"downloaded_at,omitempty"`
	CanDelete        bool             `json:"can_delete"`
}

type SubtitleInventory struct {
	Items             []SubtitleInventoryItem `json:"items"`
	Total             int                     `json:"total"`
	Chinese           int                     `json:"chinese"`
	Managed           int                     `json:"managed"`
	Uploaded          int                     `json:"uploaded"`
	LowScore          int                     `json:"low_score"`
	UnknownScore      int                     `json:"unknown_score"`
	MinimumScore      int                     `json:"minimum_score"`
	MinimumMatchGrade model.MatchGrade        `json:"minimum_match_grade"`
	IndexReady        bool                    `json:"index_ready"`
	IndexRefreshing   bool                    `json:"index_refreshing"`
}

type SubtitleDeleteTarget struct {
	VideoPath    string `json:"video_path"`
	SubtitlePath string `json:"subtitle_path"`
}

type SubtitleDeleteOutcome struct {
	VideoPath    string   `json:"video_path"`
	SubtitlePath string   `json:"subtitle_path"`
	Status       string   `json:"status"`
	Message      string   `json:"message"`
	RemovedPaths []string `json:"removed_paths"`
}

type SubtitleDeleteResult struct {
	Deleted  int                     `json:"deleted"`
	Failed   int                     `json:"failed"`
	Outcomes []SubtitleDeleteOutcome `json:"outcomes"`
}

func (a *App) SubtitleInventory() SubtitleInventory {
	a.mediaMu.RLock()
	library := a.mediaIndex.Library
	library.Items = make([]MediaItem, len(a.mediaIndex.Library.Items))
	for index, item := range a.mediaIndex.Library.Items {
		library.Items[index] = cloneMediaItem(item)
	}
	ready := library.IndexReady
	refreshing := a.mediaRefresh.Running
	a.mediaMu.RUnlock()

	a.mu.RLock()
	downloads := append([]model.DownloadRecord(nil), a.state.Downloads...)
	tasks := cloneTasks(a.state.Tasks)
	minimumScore := a.state.Settings.MinimumScore
	minimumGrade := a.state.Settings.MinimumMatchGrade
	a.mu.RUnlock()

	recordsByPath := make(map[string]model.DownloadRecord)
	for _, record := range downloads {
		if record.SavedPath == "" || !record.DeletedAt.IsZero() {
			continue
		}
		path := filepath.Clean(record.SavedPath)
		if _, exists := recordsByPath[path]; !exists {
			recordsByPath[path] = record
		}
	}

	inventory := SubtitleInventory{
		Items: make([]SubtitleInventoryItem, 0), MinimumScore: minimumScore, MinimumMatchGrade: minimumGrade,
		IndexReady: ready, IndexRefreshing: refreshing,
	}
	for _, media := range library.Items {
		for _, subtitle := range media.Subtitles {
			entry := SubtitleInventoryItem{
				ID:      stableMediaEntityID("subtitle", subtitle.Path),
				VideoID: media.ID, MediaID: media.MediaID, VideoPath: media.Path,
				VideoTitle: media.Title, SeriesTitle: media.SeriesTitle,
				Season: media.Season, Episode: media.Episode,
				SubtitlePath: subtitle.Path, Name: subtitle.Name, Format: subtitle.Format,
				Language: subtitle.Language, Chinese: subtitle.Chinese,
				Detection: subtitle.Detection, SizeBytes: subtitle.SizeBytes,
				ModifiedAt: subtitle.ModifiedAt, Source: "external",
				CanDelete: a.subtitleDeleteEligible(media, subtitle.Path),
			}
			if record, exists := recordsByPath[filepath.Clean(subtitle.Path)]; exists {
				entry.Managed = true
				entry.Source = "download"
				entry.Provider = record.Provider
				entry.ProviderName = record.ProviderNameSnapshot
				entry.ProviderType = record.ProviderType
				entry.DownloadRecordID = record.ID
				entry.DownloadedAt = record.CreatedAt
				entry.MatchGrade = record.MatchGrade
				entry.ReleaseFitLevel = record.ReleaseFitLevel
				if record.ProviderType == "upload" || record.Provider == "local-upload" {
					entry.Source = "upload"
				}
				if record.Score > 0 {
					entry.Score, entry.ScoreKnown = record.Score, true
				} else if score, ok := historicalSubtitleScore(tasks, media.Path, subtitle.Path); ok {
					entry.Score, entry.ScoreKnown = score, true
				}
			}
			inventory.Items = append(inventory.Items, entry)
		}
	}

	sort.SliceStable(inventory.Items, func(i, j int) bool {
		left, right := inventory.Items[i], inventory.Items[j]
		if left.VideoTitle != right.VideoTitle {
			return left.VideoTitle < right.VideoTitle
		}
		return left.Name < right.Name
	})
	for _, item := range inventory.Items {
		inventory.Total++
		if item.Chinese {
			inventory.Chinese++
		}
		if item.Managed {
			inventory.Managed++
		}
		if item.Source == "upload" {
			inventory.Uploaded++
		}
		if item.MatchGrade != "" && matcher.GradeRank(item.MatchGrade) < matcher.GradeRank(minimumGrade) || item.MatchGrade == "" && item.ScoreKnown && item.Score < minimumScore {
			inventory.LowScore++
		}
		if item.MatchGrade == "" && !item.ScoreKnown {
			inventory.UnknownScore++
		}
	}
	return inventory
}

func (a *App) subtitleDeleteEligible(item MediaItem, path string) bool {
	if item.ContainerKind != blurayKind {
		return subtitleDeleteFileEligible(item.Path, path)
	}
	if item.PlaylistSelectionStatus != "selected" || !bluraySubtitleMatches(item, path) {
		return false
	}
	info, err := physicalWithin(item.Root, path)
	return err == nil && info.Mode().IsRegular()
}
func subtitleDeleteFileEligible(videoPath, subtitlePath string) bool {
	info, err := os.Lstat(subtitlePath)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return false
	}
	resolvedVideo, videoErr := filepath.EvalSymlinks(videoPath)
	resolvedSubtitle, subtitleErr := filepath.EvalSymlinks(subtitlePath)
	return videoErr == nil && subtitleErr == nil &&
		filepath.Dir(resolvedVideo) == filepath.Dir(resolvedSubtitle) &&
		subtitleMatchesVideo(filepath.Base(videoPath), filepath.Base(subtitlePath))
}

func historicalSubtitleScore(tasks []model.Task, videoPath, subtitlePath string) (int, bool) {
	videoPath = filepath.Clean(videoPath)
	for _, task := range tasks {
		if task.Status != "success" || task.Score <= 0 || filepath.Clean(task.Target) != videoPath {
			continue
		}
		if strings.Contains(task.Message, subtitlePath) || strings.Contains(task.Message, filepath.Base(subtitlePath)) {
			return task.Score, true
		}
	}
	return 0, false
}

func (a *App) DeleteMediaSubtitles(targets []SubtitleDeleteTarget) (SubtitleDeleteResult, error) {
	if len(targets) == 0 {
		return SubtitleDeleteResult{}, errors.New("至少选择一个外挂字幕")
	}
	if len(targets) > maxSubtitleDeleteTargets {
		return SubtitleDeleteResult{}, fmt.Errorf("单次最多删除 %d 个字幕", maxSubtitleDeleteTargets)
	}

	result := SubtitleDeleteResult{Outcomes: make([]SubtitleDeleteOutcome, 0, len(targets))}
	seen := make(map[string]struct{}, len(targets))
	changedVideos := make(map[string]struct{})
	removedPaths := make([]string, 0, len(targets))
	a.subtitleFileMu.Lock()
	for _, target := range targets {
		outcome := SubtitleDeleteOutcome{
			VideoPath:    filepath.Clean(strings.TrimSpace(target.VideoPath)),
			SubtitlePath: filepath.Clean(strings.TrimSpace(target.SubtitlePath)),
			Status:       "failed",
			RemovedPaths: make([]string, 0),
		}
		key := outcome.VideoPath + "\x00" + outcome.SubtitlePath
		if _, duplicate := seen[key]; duplicate {
			outcome.Message = "重复选择，已跳过"
			result.Failed++
			result.Outcomes = append(result.Outcomes, outcome)
			continue
		}
		seen[key] = struct{}{}

		paths, err := a.validSubtitleDeletePaths(outcome.VideoPath, outcome.SubtitlePath)
		if err != nil {
			outcome.Message = err.Error()
			result.Failed++
			result.Outcomes = append(result.Outcomes, outcome)
			continue
		}
		for _, path := range paths {
			if err := os.Remove(path); err != nil {
				if len(outcome.RemovedPaths) == 0 {
					outcome.Message = "删除失败：" + err.Error()
					break
				}
				outcome.Message = "主字幕已删除，但配对文件删除失败：" + err.Error()
				break
			}
			outcome.RemovedPaths = append(outcome.RemovedPaths, path)
			removedPaths = append(removedPaths, path)
		}
		if len(outcome.RemovedPaths) == 0 {
			result.Failed++
		} else {
			outcome.Status = "deleted"
			if outcome.Message == "" {
				outcome.Message = fmt.Sprintf("已删除 %d 个字幕文件", len(outcome.RemovedPaths))
			}
			result.Deleted++
			changedVideos[outcome.VideoPath] = struct{}{}
		}
		result.Outcomes = append(result.Outcomes, outcome)
	}
	a.subtitleFileMu.Unlock()

	if len(removedPaths) > 0 {
		if err := a.markSubtitleRecordsDeleted(removedPaths); err != nil {
			a.logger.Warn("保存字幕删除记录失败", "error", err)
			for index := range result.Outcomes {
				if result.Outcomes[index].Status == "deleted" {
					result.Outcomes[index].Message += "；文件已删除，但下载历史状态保存失败"
				}
			}
		}
		for videoPath := range changedVideos {
			a.patchMediaIndexSubtitlesRemoved(videoPath, removedPaths)
			a.clearScanRecord(videoPath)
		}
		a.InvalidateMediaIndex()
		a.StartMediaRefresh(false)
	}
	return result, nil
}

func (a *App) validSubtitleDeletePaths(videoPath, subtitlePath string) ([]string, error) {
	validatedVideo, err := a.validateMediaVideoPath(videoPath)
	if err != nil {
		return nil, err
	}
	if subtitlePath == "." || !filepath.IsAbs(subtitlePath) || !isSubtitleFile(subtitlePath) {
		return nil, errors.New("目标不是支持的外挂字幕文件")
	}

	a.mediaMu.RLock()
	associated := false
	for _, item := range a.mediaIndex.Library.Items {
		if filepath.Clean(item.Path) != filepath.Clean(validatedVideo) {
			continue
		}
		for _, subtitle := range item.Subtitles {
			if filepath.Clean(subtitle.Path) == filepath.Clean(subtitlePath) {
				associated = true
				break
			}
		}
		break
	}
	a.mediaMu.RUnlock()
	if !associated {
		return nil, errors.New("字幕不属于当前媒体索引中的这个视频")
	}

	info, err := os.Lstat(subtitlePath)
	if err != nil {
		return nil, fmt.Errorf("字幕文件不可用：%w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, errors.New("为安全起见不删除符号链接或非普通文件")
	}
	resolvedVideo, err := filepath.EvalSymlinks(validatedVideo)
	if err != nil {
		return nil, fmt.Errorf("无法解析视频路径：%w", err)
	}
	resolvedSubtitle, err := filepath.EvalSymlinks(subtitlePath)
	if err != nil {
		return nil, fmt.Errorf("无法解析字幕路径：%w", err)
	}
	discItem, isDisc, discErr := a.resolveBluray(validatedVideo, true)
	if discErr != nil {
		return nil, discErr
	}
	if isDisc {
		if _, e := physicalWithin(discItem.Root, subtitlePath); e != nil {
			return nil, e
		}
		if !bluraySubtitleMatches(discItem, subtitlePath) {
			return nil, errors.New("字幕与该原盘不关联")
		}
	} else if filepath.Dir(resolvedVideo) != filepath.Dir(resolvedSubtitle) ||
		!subtitleMatchesVideo(filepath.Base(validatedVideo), filepath.Base(subtitlePath)) {
		return nil, errors.New("字幕必须位于视频旁并与视频同名")
	}

	paths := []string{subtitlePath}
	ext := strings.ToLower(filepath.Ext(subtitlePath))
	if ext == ".idx" || ext == ".sub" {
		companionExt := ".idx"
		if ext == ".idx" {
			companionExt = ".sub"
		}
		companion := strings.TrimSuffix(subtitlePath, filepath.Ext(subtitlePath)) + companionExt
		if companionInfo, statErr := os.Lstat(companion); statErr == nil && companionInfo.Mode().IsRegular() {
			paths = append(paths, companion)
		}
	}
	return paths, nil
}

func (a *App) markSubtitleRecordsDeleted(paths []string) error {
	deleted := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		deleted[filepath.Clean(path)] = struct{}{}
	}
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()

	// Persist a candidate before publishing the deleted markers. If SQLite
	// rejects the write, the live state must remain aligned with the durable
	// download history rather than showing a deletion that will disappear on
	// restart.
	next := migrateState(CloneJSON(a.state))
	changed := false
	for index := range next.Downloads {
		if _, exists := deleted[filepath.Clean(next.Downloads[index].SavedPath)]; exists &&
			next.Downloads[index].DeletedAt.IsZero() {
			next.Downloads[index].DeletedAt = now
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return a.persistCandidateLocked(next)
}
