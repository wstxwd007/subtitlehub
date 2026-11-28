package app

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

const embeddedProbeTimeout = 20 * time.Second
const videoProbeCacheVersion = 1

func (a *App) invalidateVideoProbeCacheForFile(path string, size int64, modified time.Time) bool {
	a.mu.Lock()
	entry, cached := a.state.EmbeddedSubtitleCache[path]
	changed := cached && (entry.SizeBytes != size || entry.ModifiedUnix != modified.UnixNano())
	if changed {
		delete(a.state.EmbeddedSubtitleCache, path)
	}
	a.mu.Unlock()
	return changed
}

// videoProbeMetadata obtains duration and, when requested, selectable subtitle
// streams in one ffprobe call. Burned-in subtitles remain intentionally unknown.
func (a *App) videoProbeMetadata(
	ctx context.Context,
	path string,
	size int64,
	modified time.Time,
	includeEmbedded bool,
	videoDimensions ...bool,
) ([]model.EmbeddedSubtitleStream, int64, bool, bool, bool, error) {
	a.mu.RLock()
	cached, exists := a.state.EmbeddedSubtitleCache[path]
	a.mu.RUnlock()
	needDimensions := len(videoDimensions) > 0 && videoDimensions[0]
	cacheValid := (!needDimensions || cached.VideoDimensionsChecked) && exists && cached.SizeBytes == size && cached.ModifiedUnix == modified.UnixNano() &&
		cached.ProbeVersion == videoProbeCacheVersion && (!includeEmbedded || cached.EmbeddedChecked)
	if cacheValid {
		return cloneEmbeddedStreams(cached.Streams), cached.DurationSeconds, false, true, false, nil
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		return nil, 0, false, false, false, errors.New("ffprobe 未安装，无法读取视频元数据")
	}
	probeCtx, cancel := context.WithTimeout(ctx, embeddedProbeTimeout)
	defer cancel()
	arguments := []string{"-v", "error"}
	showEntries := "format=duration"
	if includeEmbedded {
		arguments = append(arguments, "-select_streams", "s")
		showEntries = "stream=index,codec_name:stream_tags=language,title:format=duration"
	}
	if needDimensions {
		arguments = []string{"-v", "error"}
		showEntries = "stream=index,codec_name,codec_type,width,height:stream_tags=language,title:format=duration"
	}
	arguments = append(arguments, "-show_entries", showEntries, "-of", "json", path)
	command := exec.CommandContext(probeCtx, "ffprobe", arguments...)
	output, err := command.Output()
	if err != nil {
		if errors.Is(probeCtx.Err(), context.DeadlineExceeded) {
			return nil, 0, false, false, true, errors.New("ffprobe 读取视频元数据超时")
		}
		return nil, 0, false, false, true, errors.New("ffprobe 无法读取视频元数据")
	}
	var payload struct {
		Streams []struct {
			Index  int    `json:"index"`
			Type   string `json:"codec_type"`
			Width  int    `json:"width"`
			Height int    `json:"height"`
			Codec  string `json:"codec_name"`
			Tags   struct {
				Language string `json:"language"`
				Title    string `json:"title"`
			} `json:"tags"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(output, &payload); err != nil {
		return nil, 0, false, false, true, errors.New("ffprobe 返回了无效的视频元数据")
	}
	streams := make([]model.EmbeddedSubtitleStream, 0, len(payload.Streams))
	width, height := cached.VideoWidth, cached.VideoHeight
	if !exists || cached.SizeBytes != size || cached.ModifiedUnix != modified.UnixNano() {
		width = 0
		height = 0
	}
	for _, stream := range payload.Streams {
		if needDimensions && stream.Type == "video" && stream.Width > width {
			width = stream.Width
			height = stream.Height
		}
		if needDimensions && stream.Type != "subtitle" {
			continue
		}
		if !includeEmbedded {
			continue
		}
		streams = append(streams, model.EmbeddedSubtitleStream{
			Index: stream.Index, Codec: stream.Codec, Language: stream.Tags.Language,
			Title: stream.Tags.Title, Chinese: embeddedStreamIsChinese(stream.Tags.Language, stream.Tags.Title),
		})
	}
	durationSeconds := int64(0)
	if duration, parseErr := strconv.ParseFloat(strings.TrimSpace(payload.Format.Duration), 64); parseErr == nil && duration > 0 {
		durationSeconds = int64(math.Round(duration))
	}
	a.mu.Lock()
	if a.state.EmbeddedSubtitleCache == nil {
		a.state.EmbeddedSubtitleCache = make(map[string]model.EmbeddedSubtitleCacheEntry)
	}
	a.state.EmbeddedSubtitleCache[path] = model.EmbeddedSubtitleCacheEntry{
		SizeBytes: size, ModifiedUnix: modified.UnixNano(), DurationSeconds: durationSeconds,
		ProbeVersion: videoProbeCacheVersion, EmbeddedChecked: includeEmbedded,
		VideoWidth: width, VideoHeight: height, VideoDimensionsChecked: needDimensions || (exists && cached.VideoDimensionsChecked && cached.SizeBytes == size && cached.ModifiedUnix == modified.UnixNano()),
		CheckedAt: time.Now(), Streams: cloneEmbeddedStreams(streams),
	}
	a.mu.Unlock()
	return streams, durationSeconds, true, false, true, nil
}

func embeddedStreamIsChinese(language, title string) bool {
	language = strings.ToLower(strings.TrimSpace(language))
	compactLanguage := strings.NewReplacer("-", "", "_", "", " ", "").Replace(language)
	if strings.HasPrefix(compactLanguage, "zh") {
		return true
	}
	switch compactLanguage {
	case "chi", "zho", "chs", "cht", "cmn", "yue":
		return true
	}
	title = strings.ToLower(strings.TrimSpace(title))
	for _, marker := range []string{
		"中文", "中文字幕", "简体", "繁体", "简中", "繁中", "国语", "粤语",
		"chinese", "mandarin", "cantonese", "chs", "cht",
	} {
		if strings.Contains(title, marker) {
			return true
		}
	}
	return false
}

func cloneEmbeddedStreams(streams []model.EmbeddedSubtitleStream) []model.EmbeddedSubtitleStream {
	return append([]model.EmbeddedSubtitleStream(nil), streams...)
}
