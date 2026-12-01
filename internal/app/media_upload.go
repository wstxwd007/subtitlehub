package app

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/matcher"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

const (
	maxUploadedSubtitleFiles = 100
	maxUploadedSubtitleBytes = 32 << 20
	maxExpandedSubtitleBytes = 16 << 20
	maxUploadArchiveEntries  = 4096
)

type MediaUploadFile struct {
	Name    string
	Content []byte
}

type MediaUploadOutcome struct {
	SourceName string `json:"source_name"`
	VideoPath  string `json:"video_path,omitempty"`
	SavedPath  string `json:"saved_path,omitempty"`
	Status     string `json:"status"`
	Message    string `json:"message"`
}

type MediaUploadResult struct {
	Scope     string               `json:"scope"`
	Uploaded  int                  `json:"uploaded"`
	Failed    int                  `json:"failed"`
	Unmatched int                  `json:"unmatched"`
	Outcomes  []MediaUploadOutcome `json:"outcomes"`
}

// UploadSubtitles receives browser uploads directly. Nothing has to be copied
// into a staging directory first. A series upload maps files carrying SxxExx, Exx,
// “第 N 集”, or anime “ - N” markers to the indexed episodes.
func (a *App) UploadSubtitles(
	ctx context.Context,
	requestedPath, scope, languageTag string,
	force bool,
	files []MediaUploadFile,
) (MediaUploadResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return MediaUploadResult{}, err
	}
	videoPath, err := a.validateMediaVideoPath(requestedPath)
	if err != nil {
		return MediaUploadResult{}, err
	}
	if _, _, resolveErr := a.resolveBluray(videoPath, true); resolveErr != nil {
		return MediaUploadResult{}, resolveErr
	}
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		scope = "video"
	}
	if scope != "video" && scope != "series" {
		return MediaUploadResult{}, errors.New("上传范围只能是当前视频或整部剧")
	}
	languageTag, err = validUploadLanguageTag(languageTag)
	if err != nil {
		return MediaUploadResult{}, err
	}
	if len(files) == 0 {
		return MediaUploadResult{}, errors.New("请选择要上传的字幕文件")
	}

	expanded := make([]MediaUploadFile, 0, len(files))
	for _, file := range files {
		if len(file.Content) == 0 {
			continue
		}
		if len(file.Content) > maxUploadedSubtitleBytes {
			return MediaUploadResult{}, fmt.Errorf("字幕文件 %s 超过 32 MiB", filepath.Base(file.Name))
		}
		if scope == "video" {
			ext := strings.ToLower(filepath.Ext(file.Name))
			if !isUploadSubtitleName(file.Name) && ext != ".zip" && ext != ".rar" && ext != ".7z" {
				return MediaUploadResult{}, fmt.Errorf("不支持的字幕文件：%s", filepath.Base(file.Name))
			}
			expanded = append(expanded, MediaUploadFile{Name: filepath.Base(file.Name), Content: file.Content})
			continue
		}
		items, expandErr := expandBrowserUpload(file)
		if expandErr != nil {
			return MediaUploadResult{}, expandErr
		}
		expanded = append(expanded, items...)
		if len(expanded) > maxUploadedSubtitleFiles {
			return MediaUploadResult{}, fmt.Errorf("一次最多处理 %d 个字幕文件", maxUploadedSubtitleFiles)
		}
	}
	if len(expanded) == 0 {
		return MediaUploadResult{}, errors.New("上传内容中没有支持的字幕文件")
	}
	if scope == "video" && len(expanded) > 1 {
		return MediaUploadResult{}, errors.New("当前视频一次只能上传一个字幕；剧集批量上传请使用“整部剧”范围")
	}

	targets, err := a.mediaUploadTargets(videoPath, scope)
	if err != nil {
		return MediaUploadResult{}, err
	}
	a.mu.RLock()
	processor := a.processor
	processor.Formats = append([]string(nil), a.processor.Formats...)
	a.mu.RUnlock()

	result := MediaUploadResult{Scope: scope, Outcomes: make([]MediaUploadOutcome, 0, len(expanded))}
	finish := func(canceled bool) {
		if len(result.Outcomes) > 0 {
			a.recordUploadTask(videoPath, result, canceled)
		}
		if result.Uploaded > 0 {
			a.InvalidateMediaIndex()
			a.StartMediaRefresh(false)
		}
	}
	for _, upload := range expanded {
		if err := ctx.Err(); err != nil {
			finish(true)
			return result, err
		}
		outcome := MediaUploadOutcome{SourceName: filepath.Base(upload.Name)}
		target, matched := matchUploadedSubtitleTarget(upload.Name, videoPath, scope, targets, len(expanded))
		if !matched {
			outcome.Status = "unmatched"
			outcome.Message = "无法从文件名识别对应集数；请使用包含 SxxExx 或集数的文件名"
			result.Unmatched++
			result.Outcomes = append(result.Outcomes, outcome)
			continue
		}
		outcome.VideoPath = target.Path
		processed, processErr := processor.Process(ctx, model.DownloadedFile{Name: upload.Name, Content: upload.Content})
		if err := ctx.Err(); err != nil {
			finish(true)
			return result, err
		}
		if processErr != nil {
			outcome.Status = "failed"
			outcome.Message = "字幕内容校验失败：" + processErr.Error()
			result.Failed++
			result.Outcomes = append(result.Outcomes, outcome)
			continue
		}
		destination, pathErr := a.mediaSubtitlePath(target.Path, languageTag, processed.Name)
		if pathErr != nil {
			outcome.Status = "failed"
			outcome.Message = pathErr.Error()
			result.Failed++
			result.Outcomes = append(result.Outcomes, outcome)
			continue
		}
		if !force {
			if _, statErr := os.Stat(destination); statErr == nil {
				outcome.Status = "failed"
				outcome.Message = "目标字幕已存在；勾选覆盖后可替换"
				result.Failed++
				result.Outcomes = append(result.Outcomes, outcome)
				continue
			}
		}
		destination, writeErr := a.writeMediaSubtitle(target.Path, languageTag, processed.Name, processed.Content, force)
		if writeErr != nil {
			outcome.Status = "failed"
			outcome.Message = "写入媒体目录失败：" + writeErr.Error()
			result.Failed++
			result.Outcomes = append(result.Outcomes, outcome)
			continue
		}
		outcome.Status = "uploaded"
		outcome.SavedPath = destination
		outcome.Message = "已保存到视频旁"
		result.Uploaded++
		if historyErr := a.recordLocalUpload(processed.Name, destination, target.Path); historyErr != nil {
			outcome.Message = "已保存到视频旁，但下载历史记录保存失败：" + historyErr.Error()
		}
		result.Outcomes = append(result.Outcomes, outcome)
		a.patchMediaIndexSubtitle(target.Path, destination)
		a.clearScanRecord(target.Path)
	}

	finish(false)
	return result, nil
}

// safeSubtitleLanguageTag validates a configurable filename component without
// restricting users to the smaller language set offered by browser uploads.
func safeSubtitleLanguageTag(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "zh-CN", nil
	}
	if len(value) > 35 || strings.HasPrefix(value, "-") || strings.HasSuffix(value, "-") ||
		strings.HasPrefix(value, "_") || strings.HasSuffix(value, "_") ||
		strings.Contains(value, "--") || strings.Contains(value, "__") {
		return "", errors.New("字幕语言标记格式无效")
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '-' || char == '_' {
			continue
		}
		return "", errors.New("字幕语言标记只能包含字母、数字、连字符或下划线")
	}
	return value, nil
}

func validUploadLanguageTag(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		value = "zh-CN"
	}
	for _, allowed := range []string{"zh-CN", "ze", "zh-TW", "zh"} {
		if strings.EqualFold(value, allowed) {
			return allowed, nil
		}
	}
	return "", errors.New("字幕语言只支持简体中文、中英双语、繁体中文或中文")
}

func expandBrowserUpload(input MediaUploadFile) ([]MediaUploadFile, error) {
	name := filepath.Base(input.Name)
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".zip" && !bytes.HasPrefix(input.Content, []byte{'P', 'K', 3, 4}) {
		if !isUploadSubtitleName(name) && ext != ".rar" && ext != ".7z" {
			return nil, fmt.Errorf("不支持的字幕文件：%s", name)
		}
		return []MediaUploadFile{{Name: name, Content: input.Content}}, nil
	}
	reader, err := zip.NewReader(bytes.NewReader(input.Content), int64(len(input.Content)))
	if err != nil {
		return nil, fmt.Errorf("无法读取 ZIP 文件 %s：%w", name, err)
	}
	if len(reader.File) > maxUploadArchiveEntries {
		return nil, fmt.Errorf("ZIP 文件 %s 的条目数超过 %d", name, maxUploadArchiveEntries)
	}
	files := make([]MediaUploadFile, 0)
	var total int64
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() || !isUploadSubtitleName(entry.Name) || entry.UncompressedSize64 > maxExpandedSubtitleBytes {
			continue
		}
		total += int64(entry.UncompressedSize64)
		if total > maxUploadedSubtitleBytes {
			return nil, fmt.Errorf("ZIP 文件 %s 解压后的字幕总大小超过 32 MiB", name)
		}
		stream, openErr := entry.Open()
		if openErr != nil {
			continue
		}
		content, readErr := io.ReadAll(io.LimitReader(stream, maxExpandedSubtitleBytes+1))
		stream.Close()
		if readErr != nil || len(content) > maxExpandedSubtitleBytes {
			continue
		}
		files = append(files, MediaUploadFile{Name: filepath.Base(entry.Name), Content: content})
		if len(files) > maxUploadedSubtitleFiles {
			return nil, fmt.Errorf("ZIP 文件 %s 的字幕数量超过 %d", name, maxUploadedSubtitleFiles)
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("ZIP 文件 %s 中没有支持的字幕", name)
	}
	return files, nil
}

func isUploadSubtitleName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".ass", ".ssa", ".srt", ".vtt", ".sub":
		return true
	default:
		return false
	}
}

func (a *App) mediaUploadTargets(videoPath, scope string) ([]MediaItem, error) {
	library := a.CachedMediaLibrary()
	var selected *MediaItem
	for index := range library.Items {
		if filepath.Clean(library.Items[index].Path) == filepath.Clean(videoPath) {
			item := cloneMediaItem(library.Items[index])
			selected = &item
			break
		}
	}
	if selected == nil {
		if scope == "series" {
			return nil, errors.New("媒体索引尚未完成，暂时无法确定整部剧的集数；请等待目录刷新完成后重试")
		}
		return []MediaItem{{Path: videoPath, Name: filepath.Base(videoPath)}}, nil
	}
	if scope == "video" {
		return []MediaItem{*selected}, nil
	}
	if selected.SeriesKey == "" {
		return nil, errors.New("当前视频不属于已识别的电视剧或动漫，不能按整部剧批量上传")
	}
	targets := make([]MediaItem, 0)
	for _, item := range library.Items {
		if item.SeriesKey == selected.SeriesKey {
			targets = append(targets, cloneMediaItem(item))
		}
	}
	sort.SliceStable(targets, func(i, j int) bool {
		if targets[i].Season != targets[j].Season {
			return targets[i].Season < targets[j].Season
		}
		return targets[i].Episode < targets[j].Episode
	})
	return targets, nil
}

func matchUploadedSubtitleTarget(name, selectedPath, scope string, targets []MediaItem, fileCount int) (MediaItem, bool) {
	if scope == "video" {
		return targets[0], true
	}
	season, episode := uploadEpisodeNumbers(name)
	if episode == 0 {
		if fileCount == 1 {
			for _, target := range targets {
				if filepath.Clean(target.Path) == filepath.Clean(selectedPath) {
					return target, true
				}
			}
		}
		return MediaItem{}, false
	}
	matches := make([]MediaItem, 0, 1)
	for _, target := range targets {
		if target.Episode != episode {
			continue
		}
		if season > 0 && target.Season != season {
			continue
		}
		matches = append(matches, target)
	}
	if len(matches) != 1 {
		return MediaItem{}, false
	}
	return matches[0], true
}

func uploadEpisodeNumbers(name string) (int, int) {
	parsed := matcher.Parse(filepath.Base(name))
	season, episode := parsed.Season, parsed.Episode
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	if episode == 0 {
		if match := chineseEpisodePattern.FindStringSubmatch(base); len(match) == 2 {
			episode, _ = strconv.Atoi(match[1])
		} else if match := animeDashEpisodePattern.FindStringSubmatch(base); len(match) == 2 {
			episode, _ = strconv.Atoi(match[1])
		}
	}
	return season, episode
}

func (a *App) recordLocalUpload(name, destination, videoPath string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	next := cloneState(a.state)
	next.Downloads = append([]model.DownloadRecord{{
		ID: randomHex(8), Provider: "local-upload", ProviderNameSnapshot: "本地上传",
		ProviderType: "upload", Name: name, SavedPath: destination, VideoPath: videoPath,
		Client: "web-upload", CreatedAt: time.Now(),
	}}, next.Downloads...)
	trimState(&next)
	return a.persistCandidateLocked(next)
}

func (a *App) recordUploadTask(target string, result MediaUploadResult, canceled bool) {
	status := model.TaskStatusSuccess
	if result.Uploaded == 0 {
		status = model.TaskStatusFailed
	} else if canceled || result.Failed > 0 || result.Unmatched > 0 {
		status = model.TaskStatusPartial
	}
	message := fmt.Sprintf("本地上传完成：成功 %d，失败 %d，未匹配 %d", result.Uploaded, result.Failed, result.Unmatched)
	if canceled {
		message = fmt.Sprintf("本地上传已取消：成功 %d，失败 %d，未匹配 %d", result.Uploaded, result.Failed, result.Unmatched)
	}
	a.addTask(model.Task{
		ID: randomHex(8), Type: model.TaskTypeUpload, Status: status, Target: target, Message: message,
		Provider: "local-upload", ProviderNameSnapshot: "本地上传", ProviderType: "upload",
		Occurrences: len(result.Outcomes), StartedAt: time.Now(), FinishedAt: time.Now(),
		Summary: &model.TaskSummary{Uploaded: result.Uploaded, Failed: result.Failed, Unmatched: result.Unmatched},
	})
}
