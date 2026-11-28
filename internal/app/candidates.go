package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/matcher"
	"github.com/wstxwd007/subtitlehub/internal/model"
	"github.com/wstxwd007/subtitlehub/internal/providers"
	"github.com/wstxwd007/subtitlehub/internal/subtitle"
)

type candidateAttempt struct {
	Candidate       model.SearchResult
	Provider        string
	ProviderName    string
	ProviderType    string
	Score           int
	MatchGrade      model.MatchGrade
	ReleaseFitLevel string
	Message         string
	Reason          string
	ProviderWide    bool
}

type timelineCandidateError struct {
	reason string
}

func (e *timelineCandidateError) Error() string {
	return "字幕时间轴粗校验拒绝当前候选：" + e.reason
}

func (a *App) downloadBestCandidate(
	ctx context.Context,
	results []model.SearchResult,
	minimumGrade model.MatchGrade,
	videoPath string,
	videoDurationSeconds int64,
	clientName string,
	timeoutSeconds int,
) (model.DownloadedFile, model.SearchResult, []candidateAttempt, error) {
	if timeoutSeconds < 5 {
		timeoutSeconds = 30
	}
	eligible := eligibleDownloadCandidates(results, minimumGrade)
	file, selected, attempts, err := downloadEligibleCandidates(
		ctx, eligible, clientName, timeoutSeconds, a.downloadProcessed,
		func(candidate model.SearchResult, file model.DownloadedFile) error {
			if err := a.validateAutomaticSubtitleCandidate(videoPath, videoDurationSeconds, candidate, file); err != nil {
				return err
			}
			return a.recordProcessedDownload(ctx, candidate.FileID, clientName, file)
		},
	)
	a.logDownloadCandidateDecision(eligible, selected, attempts, minimumGrade)
	return file, selected, attempts, err
}

func eligibleDownloadCandidates(results []model.SearchResult, minimumGrade model.MatchGrade) []model.SearchResult {
	eligible := make([]model.SearchResult, 0, len(results))
	for _, candidate := range results {
		if matcher.IsAutoDownloadEligible(candidate, minimumGrade) {
			eligible = append(eligible, candidate)
		}
	}
	return eligible
}

func downloadEligibleCandidates(
	ctx context.Context,
	candidates []model.SearchResult,
	clientName string,
	timeoutSeconds int,
	download func(context.Context, int64, string) (model.DownloadedFile, error),
	validate func(model.SearchResult, model.DownloadedFile) error,
) (model.DownloadedFile, model.SearchResult, []candidateAttempt, error) {
	skippedProviders := make(map[string]bool)
	attemptsPerProvider := make(map[string]int)
	attempts := make([]candidateAttempt, 0)
	for _, candidate := range candidates {
		if skippedProviders[candidate.Provider] || attemptsPerProvider[candidate.Provider] >= 3 {
			continue
		}
		attemptsPerProvider[candidate.Provider]++
		downloadCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSeconds)*time.Second)
		file, err := download(downloadCtx, candidate.FileID, clientName)
		cancel()
		// The parent task may be canceled at the same time as a provider returns
		// its own transport error. Never continue to another candidate once the
		// caller has canceled, even if the provider error masks ctx cancellation.
		if ctx.Err() != nil {
			return model.DownloadedFile{}, model.SearchResult{}, attempts, ctx.Err()
		}
		if err == nil && validate != nil {
			err = validate(candidate, file)
		}
		if ctx.Err() != nil {
			return model.DownloadedFile{}, model.SearchResult{}, attempts, ctx.Err()
		}
		if err == nil {
			return file, candidate, attempts, nil
		}
		providerWide := providers.ShouldSkipProvider(err)
		reason := "download_failed"
		var timelineErr *timelineCandidateError
		if errors.As(err, &timelineErr) {
			reason = "timeline_reject"
		}
		attempts = append(attempts, candidateAttempt{
			Candidate: candidate, Provider: candidate.Provider, ProviderName: candidate.ProviderName,
			ProviderType: candidate.ProviderType, Score: candidate.Score,
			MatchGrade: candidate.MatchGrade, ReleaseFitLevel: candidate.ReleaseFitLevel,
			Message: err.Error(), Reason: reason, ProviderWide: providerWide,
		})
		if ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return model.DownloadedFile{}, model.SearchResult{}, attempts, ctx.Err()
		}
		if providerWide {
			skippedProviders[candidate.Provider] = true
		}
	}
	if len(candidates) == 0 {
		return model.DownloadedFile{}, model.SearchResult{}, attempts,
			errors.New("没有达到自动下载等级且片源兼容的字幕候选")
	}
	if len(attempts) == 0 {
		return model.DownloadedFile{}, model.SearchResult{}, attempts, errors.New("没有可下载的字幕候选")
	}
	return model.DownloadedFile{}, model.SearchResult{}, attempts,
		fmt.Errorf("所有候选字幕源均下载失败：%s", candidateFailureSummary(attempts))
}

func (a *App) validateAutomaticSubtitleCandidate(
	videoPath string,
	videoDurationSeconds int64,
	candidate model.SearchResult,
	file model.DownloadedFile,
) error {
	result := subtitle.CheckTimeline(file.Name, file.Content, videoDurationSeconds)
	if a.logger != nil {
		a.logger.Info("SUBTITLE_TIMELINE_CHECK",
			"media", videoPath,
			"provider", candidate.Provider,
			"score", candidate.Score,
			"format", strings.TrimPrefix(strings.ToLower(filepath.Ext(file.Name)), "."),
			"video_duration", videoDurationSeconds,
			"subtitle_first", result.Info.FirstStartSeconds,
			"subtitle_last", result.Info.LastEndSeconds,
			"cue_count", result.Info.CueCount,
			"invalid_cue_count", result.Info.InvalidCueCount,
			"status", result.Status,
			"reason", result.Reason,
		)
	}
	if result.Status == subtitle.TimelineStatusReject {
		return &timelineCandidateError{reason: result.Reason}
	}
	return nil
}

func (a *App) cachedVideoDuration(videoPath string) int64 {
	videoPath = filepath.Clean(videoPath)
	for _, item := range a.CachedMediaLibrary().Items {
		if filepath.Clean(item.Path) == videoPath {
			return item.DurationSeconds
		}
	}
	return 0
}

func (a *App) logDownloadCandidateDecision(
	candidates []model.SearchResult,
	selected model.SearchResult,
	attempts []candidateAttempt,
	minimumGrade model.MatchGrade,
) {
	selectedRank := 0
	for index, candidate := range candidates {
		if candidate.FileID == selected.FileID && candidate.Provider == selected.Provider {
			selectedRank = index + 1
			break
		}
	}
	if selected.Provider != "" {
		a.logger.Info("AUTO_DOWNLOAD_CANDIDATE_SELECTED",
			"provider", selected.Provider, "score", selected.Score,
			"match_grade", selected.MatchGrade, "release_fit_level", selected.ReleaseFitLevel,
			"match_method", selected.MatchMethod,
			"season_fit", selected.IdentityFit.Season, "episode_fit", selected.IdentityFit.Episode,
			"title_fit", selected.IdentityFit.Title,
			"imdb_fit", selected.IdentityFit.IMDB,
			"tmdb_fit", selected.IdentityFit.TMDB,
			"source_fit", selected.ReleaseFit.Source,
			"resolution_fit", selected.ReleaseFit.Resolution,
			"release_group_fit", selected.ReleaseFit.ReleaseGroup,
			"edition_fit", selected.ReleaseFit.Edition,
			"minimum_match_grade", minimumGrade, "rank", selectedRank,
		)
	}
	for index, attempt := range attempts {
		nextProvider := ""
		nextScore := 0
		nextGrade := model.MatchGrade("")
		if index+1 < len(attempts) {
			nextProvider = attempts[index+1].Provider
			nextScore = attempts[index+1].Score
			nextGrade = attempts[index+1].MatchGrade
		} else if selected.Provider != "" {
			nextProvider = selected.Provider
			nextScore = selected.Score
			nextGrade = selected.MatchGrade
		}
		a.logger.Info("AUTO_DOWNLOAD_CANDIDATE_FALLBACK",
			"provider", attempt.Provider, "score", attempt.Score,
			"match_grade", attempt.MatchGrade, "release_fit_level", attempt.ReleaseFitLevel,
			"reason", attempt.Reason, "error", attempt.Message,
			"next_provider", nextProvider, "next_score", nextScore, "next_match_grade", nextGrade,
		)
	}
}

func shouldRecordCandidateFailure(attempts []candidateAttempt, reported map[string]bool) bool {
	record := len(attempts) == 0
	for _, attempt := range attempts {
		if !attempt.ProviderWide {
			record = true
			continue
		}
		if !reported[attempt.Provider] {
			record = true
			reported[attempt.Provider] = true
		}
	}
	return record
}

func candidateFailureSummary(attempts []candidateAttempt) string {
	parts := make([]string, 0, len(attempts))
	seen := make(map[string]bool)
	for _, attempt := range attempts {
		key := attempt.Provider + "\x00" + attempt.Message
		if seen[key] {
			continue
		}
		seen[key] = true
		parts = append(parts, providerDisplayName(attempt.Provider, attempt.ProviderName)+"："+attempt.Message)
	}
	return strings.Join(parts, "；")
}

func fallbackTaskMessage(attempts []candidateAttempt, selected model.SearchResult, destination string) string {
	if len(attempts) == 0 {
		return "已保存到 " + destination
	}
	failedProviders := make([]string, 0)
	seen := make(map[string]bool)
	for _, attempt := range attempts {
		if attempt.Provider == selected.Provider || seen[attempt.Provider] {
			continue
		}
		seen[attempt.Provider] = true
		failedProviders = append(failedProviders, providerDisplayName(attempt.Provider, attempt.ProviderName))
	}
	if len(failedProviders) == 0 {
		return "首选字幕不可用，已尝试同源备用结果并保存到 " + destination
	}
	return strings.Join(failedProviders, "、") + " 不可用，已自动降级到 " +
		providerDisplayName(selected.Provider, selected.ProviderName) + "；已保存到 " + destination
}

func providerDisplayName(provider, snapshot string) string {
	if strings.TrimSpace(snapshot) != "" {
		return snapshot
	}
	switch provider {
	case "subhd":
		return "SubHD"
	case "opensubtitles":
		return "OpenSubtitles"
	case "assrt":
		return "ASSRT"
	case "local":
		return "目录导入（旧版已移除）"
	default:
		return provider
	}
}
