package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/matcher"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

func TestEligibleDownloadCandidatesSkipLowPriorityProviderBelowMinimumScore(t *testing.T) {
	results := []model.SearchResult{
		{Provider: "subhd", Score: 60, MatchGrade: model.MatchGradeB, ReleaseFitLevel: "unknown", FileID: 1},
		{Provider: "assrt", Score: 92, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", FileID: 2},
	}
	var attempted []string
	file, selected, _, err := downloadEligibleCandidates(context.Background(), eligibleDownloadCandidates(results, model.MatchGradeA), "scanner", 5,
		func(_ context.Context, fileID int64, _ string) (model.DownloadedFile, error) {
			attempted = append(attempted, results[fileID-1].Provider)
			return model.DownloadedFile{Name: "Movie.zh-CN.srt", Content: []byte("subtitle")}, nil
		}, nil)
	if err != nil || selected.Provider != "assrt" || file.Name == "" || len(attempted) != 1 || attempted[0] != "assrt" {
		t.Fatalf("low-score preferred provider blocked eligible fallback: selected=%+v attempts=%v err=%v", selected, attempted, err)
	}
}

func TestEligibleDownloadCandidatesPreserveQualityOrderAmongQualifiedCandidates(t *testing.T) {
	results := []model.SearchResult{
		{Provider: "assrt", Score: 95, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", FileID: 1},
		{Provider: "subhd", Score: 82, MatchGrade: model.MatchGradeA, ReleaseFitLevel: "unknown", FileID: 2},
	}
	var attempted []string
	_, selected, _, err := downloadEligibleCandidates(context.Background(), eligibleDownloadCandidates(results, model.MatchGradeA), "scanner", 5,
		func(_ context.Context, fileID int64, _ string) (model.DownloadedFile, error) {
			attempted = append(attempted, results[fileID-1].Provider)
			return model.DownloadedFile{Name: "Movie.zh-CN.srt", Content: []byte("subtitle")}, nil
		}, nil)
	if err != nil || selected.Provider != "assrt" || len(attempted) != 1 || attempted[0] != "assrt" {
		t.Fatalf("qualified candidates did not preserve quality order: selected=%+v attempts=%v err=%v", selected, attempted, err)
	}
}

func TestEditionConflictIsExcludedWithoutProviderBlocking(t *testing.T) {
	request := model.SearchRequest{Query: "Movie 2024", VideoPath: "/media/Movie.2024.Extended.1080p.BluRay-FLUX.mkv"}
	conflict := model.SearchResult{Provider: "preferred", Release: "Movie.2024.Theatrical.1080p.BluRay-FLUX", FileID: 1}
	exact := model.SearchResult{Provider: "fallback", Release: "Movie.2024.Extended.1080p.BluRay-FLUX", FileID: 2}
	matcher.AssessResult(request, &conflict, nil, nil)
	matcher.AssessResult(request, &exact, nil, nil)
	minimumScore := exact.Score
	if conflict.Score >= minimumScore {
		t.Fatalf("test setup did not separate editions: conflict=%d exact=%d", conflict.Score, exact.Score)
	}
	results := []model.SearchResult{conflict, exact}
	eligible := eligibleDownloadCandidates(results, model.MatchGradeB)
	var attempted []int64
	_, selected, _, err := downloadEligibleCandidates(context.Background(), eligible, "scanner", 5,
		func(_ context.Context, fileID int64, _ string) (model.DownloadedFile, error) {
			attempted = append(attempted, fileID)
			return model.DownloadedFile{Name: "Movie.zh-CN.srt", Content: []byte("subtitle")}, nil
		}, nil)
	if err != nil || selected.FileID != 2 || len(attempted) != 1 || attempted[0] != 2 {
		t.Fatalf("edition minimum-score filtering mismatch: selected=%+v attempted=%v err=%v", selected, attempted, err)
	}
}

func TestAutomaticCandidateDecisionLogsStructuredSelectionAndFallback(t *testing.T) {
	buffer := &bytes.Buffer{}
	application := &App{logger: slog.New(slog.NewTextHandler(buffer, nil))}
	candidates := []model.SearchResult{
		{FileID: 1, Provider: "assrt", Score: 95, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", MatchMethod: "title", ReleaseFit: model.ReleaseFitEvidence{Source: "exact", Resolution: "exact", ReleaseGroup: "unknown"}},
		{FileID: 2, Provider: "subhd", Score: 90, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", MatchMethod: "", IdentityFit: model.IdentityFitEvidence{Title: "none", IMDB: "unknown", TMDB: "unknown"}, ReleaseFit: model.ReleaseFitEvidence{Source: "family", Resolution: "exact", ReleaseGroup: "different", Edition: "exact"}},
	}
	attempts := []candidateAttempt{{Provider: "assrt", Score: 95, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", Message: "temporary failure", Reason: "download_failed"}}
	application.logDownloadCandidateDecision(candidates, candidates[1], attempts, model.MatchGradeA)
	logs := buffer.String()
	for _, wanted := range []string{
		"AUTO_DOWNLOAD_CANDIDATE_SELECTED", "provider=subhd", "score=90", "minimum_match_grade=a", "rank=2",
		"edition_fit=exact",
		"title_fit=none", "imdb_fit=unknown", "tmdb_fit=unknown",
		"AUTO_DOWNLOAD_CANDIDATE_FALLBACK", "next_provider=subhd", "next_score=90",
	} {
		if !strings.Contains(logs, wanted) {
			t.Fatalf("candidate decision log missing %q: %s", wanted, logs)
		}
	}
}

func TestAutomaticTimelineRejectFallsBackBeforeFinalWrite(t *testing.T) {
	buffer := &bytes.Buffer{}
	application := &App{logger: slog.New(slog.NewTextHandler(buffer, nil))}
	candidates := []model.SearchResult{
		{Provider: "subhd", ProviderName: "SubHD", Score: 96, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", FileID: 1, ReleaseFit: model.ReleaseFitEvidence{Edition: "exact"}},
		{Provider: "subhd", ProviderName: "SubHD", Score: 92, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", FileID: 2},
	}
	files := map[int64]model.DownloadedFile{
		1: timelineSRT("01:30:00,000", "rejected"),
		2: timelineSRT("00:44:00,000", "selected"),
	}
	file, selected, attempts, err := downloadEligibleCandidates(
		context.Background(), eligibleDownloadCandidates(candidates, model.MatchGradeA), "scanner", 5,
		func(_ context.Context, fileID int64, _ string) (model.DownloadedFile, error) {
			return files[fileID], nil
		},
		func(candidate model.SearchResult, file model.DownloadedFile) error {
			return application.validateAutomaticSubtitleCandidate("/media/Episode.mkv", 45*60, candidate, file)
		},
	)
	if err != nil || selected.FileID != 2 || len(attempts) != 1 || attempts[0].Reason != "timeline_reject" {
		t.Fatalf("timeline fallback mismatch: selected=%+v attempts=%+v err=%v", selected, attempts, err)
	}
	destination := filepath.Join(t.TempDir(), "Episode.zh-CN.srt")
	if err := atomicWrite(destination, file.Content, 0o644); err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(stored, []byte("selected")) || bytes.Contains(stored, []byte("rejected")) {
		t.Fatalf("rejected candidate reached final file: %s", stored)
	}
	application.logDownloadCandidateDecision(candidates, selected, attempts, model.MatchGradeA)
	logs := buffer.String()
	for _, wanted := range []string{
		"SUBTITLE_TIMELINE_CHECK", "status=reject", "status=pass",
		"AUTO_DOWNLOAD_CANDIDATE_FALLBACK", "reason=timeline_reject",
	} {
		if !strings.Contains(logs, wanted) {
			t.Fatalf("timeline fallback log missing %q: %s", wanted, logs)
		}
	}
}

func TestAutomaticTimelineMultipleRejectsReachThirdSameProviderCandidate(t *testing.T) {
	application := &App{logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))}
	candidates := []model.SearchResult{
		{Provider: "subhd", Score: 96, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", FileID: 1},
		{Provider: "subhd", Score: 94, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", FileID: 2},
		{Provider: "subhd", Score: 91, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", FileID: 3},
	}
	file, selected, attempts, err := downloadEligibleCandidates(
		context.Background(), eligibleDownloadCandidates(candidates, model.MatchGradeA), "scanner", 5,
		func(_ context.Context, fileID int64, _ string) (model.DownloadedFile, error) {
			if fileID < 3 {
				return timelineSRT("01:30:00,000", "rejected"), nil
			}
			return timelineSRT("00:44:00,000", "selected"), nil
		},
		func(candidate model.SearchResult, file model.DownloadedFile) error {
			return application.validateAutomaticSubtitleCandidate("/media/Episode.mkv", 45*60, candidate, file)
		},
	)
	if err != nil || selected.FileID != 3 || len(attempts) != 2 || !bytes.Contains(file.Content, []byte("selected")) {
		t.Fatalf("third same-provider candidate was not reached: selected=%+v attempts=%+v err=%v", selected, attempts, err)
	}
}

func TestAutomaticTimelineKeepsMinimumScoreAndProviderIsolation(t *testing.T) {
	application := &App{logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))}
	validate := func(candidate model.SearchResult, file model.DownloadedFile) error {
		return application.validateAutomaticSubtitleCandidate("/media/Episode.mkv", 45*60, candidate, file)
	}
	candidates := []model.SearchResult{
		{Provider: "subhd", Score: 97, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", FileID: 1},
		{Provider: "assrt", Score: 92, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", FileID: 2},
		{Provider: "opensubtitles", Score: 89, MatchGrade: model.MatchGradeA, ReleaseFitLevel: "unknown", FileID: 3},
	}
	var attempted []int64
	_, selected, attempts, err := downloadEligibleCandidates(
		context.Background(), eligibleDownloadCandidates(candidates, model.MatchGradeS), "scanner", 5,
		func(_ context.Context, fileID int64, _ string) (model.DownloadedFile, error) {
			attempted = append(attempted, fileID)
			if fileID == 1 {
				return timelineSRT("01:30:00,000", "rejected"), nil
			}
			return timelineSRT("00:44:00,000", "selected"), nil
		}, validate,
	)
	if err != nil || selected.FileID != 2 || len(attempts) != 1 || len(attempted) != 2 {
		t.Fatalf("provider fallback or minimum score changed: selected=%+v attempts=%+v downloaded=%v err=%v", selected, attempts, attempted, err)
	}

	attempted = nil
	belowMinimum := []model.SearchResult{
		{Provider: "subhd", Score: 97, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", FileID: 1},
		{Provider: "assrt", Score: 89, MatchGrade: model.MatchGradeA, ReleaseFitLevel: "unknown", FileID: 2},
	}
	_, _, attempts, err = downloadEligibleCandidates(
		context.Background(), eligibleDownloadCandidates(belowMinimum, model.MatchGradeS), "scanner", 5,
		func(_ context.Context, fileID int64, _ string) (model.DownloadedFile, error) {
			attempted = append(attempted, fileID)
			return timelineSRT("01:30:00,000", "rejected"), nil
		}, validate,
	)
	if err == nil || len(attempts) != 1 || len(attempted) != 1 || attempted[0] != 1 {
		t.Fatalf("timeline fallback bypassed minimum score: attempts=%+v downloaded=%v err=%v", attempts, attempted, err)
	}
}

func TestAutomaticTimelineUnknownDoesNotBlockCandidateOrRunFFprobe(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	application := &App{logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))}
	candidate := model.SearchResult{Provider: "assrt", Score: 95, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", FileID: 1}
	file := timelineSRT("01:30:00,000", "duration unavailable")
	if err := application.validateAutomaticSubtitleCandidate("/media/Movie.mkv", 0, candidate, file); err != nil {
		t.Fatalf("missing cached duration must remain neutral: %v", err)
	}
	unsupported := model.DownloadedFile{Name: "Movie.sub", Content: []byte("unsupported")}
	if err := application.validateAutomaticSubtitleCandidate("/media/Movie.mkv", 120, candidate, unsupported); err != nil {
		t.Fatalf("unsupported format must remain neutral: %v", err)
	}
}

func timelineSRT(end, marker string) model.DownloadedFile {
	return model.DownloadedFile{
		Name:    "Episode.zh-CN.srt",
		Content: []byte("1\n00:00:01,000 --> " + end + "\n" + marker + "\n"),
	}
}

func TestEligibleDownloadCandidatesFallBackOnlyToQualifiedCandidate(t *testing.T) {
	results := []model.SearchResult{
		{Provider: "assrt", Score: 92, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", FileID: 1},
		{Provider: "subhd", Score: 82, MatchGrade: model.MatchGradeA, ReleaseFitLevel: "unknown", FileID: 2},
		{Provider: "opensubtitles", Score: 65, MatchGrade: model.MatchGradeB, ReleaseFitLevel: "unknown", FileID: 3},
	}
	var attempted []string
	_, selected, attempts, err := downloadEligibleCandidates(context.Background(), eligibleDownloadCandidates(results, model.MatchGradeA), "scanner", 5,
		func(_ context.Context, fileID int64, _ string) (model.DownloadedFile, error) {
			provider := results[fileID-1].Provider
			attempted = append(attempted, provider)
			if provider == "assrt" {
				return model.DownloadedFile{}, errors.New("temporary download failure")
			}
			return model.DownloadedFile{Name: "Movie.zh-CN.srt", Content: []byte("subtitle")}, nil
		}, nil)
	if err != nil || selected.Provider != "subhd" || len(attempts) != 1 || len(attempted) != 2 || attempted[0] != "assrt" || attempted[1] != "subhd" {
		t.Fatalf("qualified fallback mismatch: selected=%+v attempts=%+v downloaded=%v err=%v", selected, attempts, attempted, err)
	}
}

func TestEligibleDownloadCandidatesRejectAllScoresBelowMinimum(t *testing.T) {
	results := []model.SearchResult{{Provider: "subhd", Score: 60, MatchGrade: model.MatchGradeB, ReleaseFitLevel: "unknown", FileID: 1}, {Provider: "assrt", Score: 69, MatchGrade: model.MatchGradeB, ReleaseFitLevel: "unknown", FileID: 2}}
	downloaded := false
	_, _, _, err := downloadEligibleCandidates(context.Background(), eligibleDownloadCandidates(results, model.MatchGradeA), "scanner", 5,
		func(context.Context, int64, string) (model.DownloadedFile, error) {
			downloaded = true
			return model.DownloadedFile{}, nil
		}, nil)
	if err == nil || downloaded {
		t.Fatalf("all low-score candidates must not download: downloaded=%t err=%v", downloaded, err)
	}
}

func TestAutomaticDownloadThresholdUsesAnyQualifiedCandidate(t *testing.T) {
	results := []model.SearchResult{
		{Provider: "subhd", Score: 60, MatchGrade: model.MatchGradeB, ReleaseFitLevel: "unknown", FileID: 1},
		{Provider: "assrt", Score: 92, MatchGrade: model.MatchGradeS, ReleaseFitLevel: "unknown", FileID: 2},
	}
	if !hasEligibleDownloadCandidate(results, model.MatchGradeA) {
		t.Fatal("download-order first candidate below threshold must not hide a later qualified candidate")
	}
	if score := highestCandidateScore(results); score != 92 {
		t.Fatalf("highest score must be independent of download order: got %d want 92", score)
	}
	if provider := highestCandidateProvider(results); provider != "assrt" {
		t.Fatalf("highest-score provider must be independent of download order: got %q want assrt", provider)
	}
}


func TestDownloadEligibleCandidatesStopWhenParentCanceledEvenIfProviderMasksCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	attempted := 0
	_, _, attempts, err := downloadEligibleCandidates(
		ctx,
		[]model.SearchResult{
			{Provider: "subhd", FileID: 1},
			{Provider: "assrt", FileID: 2},
		},
		"scanner",
		5,
		func(_ context.Context, fileID int64, _ string) (model.DownloadedFile, error) {
			attempted++
			if fileID == 1 {
				cancel()
				// Simulate an adapter that returns its own error while the
				// caller cancellation races with the in-flight request.
				return model.DownloadedFile{}, errors.New("connection reset by peer")
			}
			return model.DownloadedFile{Name: "unexpected.srt", Content: []byte("unexpected")}, nil
		},
		nil,
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected parent cancellation, got %v", err)
	}
	if attempted != 1 {
		t.Fatalf("download continued after parent cancellation: attempted=%d", attempted)
	}
	if len(attempts) != 1 || attempts[0].Candidate.FileID != 1 {
		t.Fatalf("canceled task must retain evidence for the attempted candidate: %+v", attempts)
	}
}
