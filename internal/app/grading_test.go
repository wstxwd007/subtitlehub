package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/matcher"
	"github.com/wstxwd007/subtitlehub/internal/model"
	"github.com/wstxwd007/subtitlehub/internal/store"
)

func TestGradeConfigurationMigrationAndRestart(t *testing.T) {
	for _, tt := range []struct {
		score int
		grade model.MatchGrade
	}{{95, model.MatchGradeS}, {70, model.MatchGradeA}, {60, model.MatchGradeB}, {40, model.MatchGradeC}, {0, model.MatchGradeA}, {101, model.MatchGradeA}} {
		t.Run(string(tt.grade)+"/legacy", func(t *testing.T) {
			root := t.TempDir()
			db, err := store.Open(filepath.Join(root, "subtitlehub.db"))
			if err != nil {
				t.Fatal(err)
			}
			var old model.State
			// JSON intentionally has no minimum_match_grade or runtime grade fields.
			if err = json.Unmarshal([]byte(`{"version":12,"settings":{"media_roots":["/media/movies"]},"tasks":[{"id":"old-task","score":82}],"downloads":[{"id":"old-download","score":82}],"file_refs":[{"id":42,"score":82}],"moviehash_cache":{"/media/movie.mkv":{"moviehash":"kept"}}}`), &old); err != nil {
				t.Fatal(err)
			}
			old.Settings.MinimumScore = tt.score
			old.Providers.ASSRT.Token = "kept-token"
			if err = db.Save(old); err != nil {
				t.Fatal(err)
			}
			db.Close()
			a, err := Open(root, slog.New(slog.NewTextHandler(io.Discard, nil)))
			if err != nil {
				t.Fatal(err)
			}
			if a.state.Settings.MinimumMatchGrade != tt.grade || a.state.Version != 12 || len(a.state.Settings.MediaRoots) != 1 || a.state.Providers.ASSRT.Token != "kept-token" ||
				len(a.state.Tasks) != 1 || len(a.state.Downloads) != 1 || a.state.MovieHashCache["/media/movie.mkv"].MovieHash != "kept" {
				t.Fatalf("migration damaged state %+v", a.state)
			}
			if a.state.FileRefs[0].MatchGrade != "" || a.state.Downloads[0].MatchGrade != "" {
				t.Fatal("legacy score must never manufacture historical grade")
			}
			config := a.Configuration()
			config.Settings.MinimumMatchGrade = model.MatchGradeB
			if err = a.UpdateConfiguration(config); err != nil {
				t.Fatal(err)
			}
			a.Close()
			a, err = Open(root, slog.New(slog.NewTextHandler(io.Discard, nil)))
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			if a.Configuration().Settings.MinimumMatchGrade != model.MatchGradeB || a.Configuration().Settings.MinimumScore != 50 {
				t.Fatal("new grade did not survive restart")
			}
		})
	}
}

func TestAutomaticGradeEligibilityMatrix(t *testing.T) {
	for _, minimum := range []model.MatchGrade{model.MatchGradeS, model.MatchGradeA, model.MatchGradeB, model.MatchGradeC} {
		for _, grade := range []model.MatchGrade{model.MatchGradeS, model.MatchGradeA, model.MatchGradeB, model.MatchGradeC, model.MatchGradeReject} {
			for _, level := range []string{"exact", "unknown", "mixed", "conflict"} {
				r := model.SearchResult{MatchGrade: grade, ReleaseFitLevel: level, Score: 100}
				want := grade != model.MatchGradeReject && matcher.GradeRank(grade) >= matcher.GradeRank(minimum) && level != "conflict"
				if got := matcher.IsAutoDownloadEligible(r, minimum); got != want {
					t.Fatalf("%s %s minimum %s got %t want %t", grade, level, minimum, got, want)
				}
			}
		}
	}
	if matcher.IsAutoDownloadEligible(model.SearchResult{Score: 100}, model.MatchGradeC) {
		t.Fatal("ungraded candidate cannot derive eligibility from score")
	}
	if !matcher.IsAutoDownloadEligible(model.SearchResult{Score: 1, MatchGrade: model.MatchGradeA, ReleaseFitLevel: "unknown"}, model.MatchGradeA) {
		t.Fatal("legacy score blocked qualified grade")
	}
}

func TestGradeFallbackProviderIsolationAndAttemptLimit(t *testing.T) {
	candidates := []model.SearchResult{
		{FileID: 1, Provider: "broken", MatchGrade: model.MatchGradeS}, {FileID: 2, Provider: "broken", MatchGrade: model.MatchGradeS},
		{FileID: 3, Provider: "backup", MatchGrade: model.MatchGradeA, ReleaseFitLevel: "mixed"},
		{FileID: 4, Provider: "below", MatchGrade: model.MatchGradeB},
	}
	var ids []int64
	_, selected, _, err := downloadEligibleCandidates(context.Background(), eligibleDownloadCandidates(candidates, model.MatchGradeA), "test", 5,
		func(_ context.Context, id int64, _ string) (model.DownloadedFile, error) {
			ids = append(ids, id)
			if id == 1 {
				return model.DownloadedFile{}, context.DeadlineExceeded
			}
			return model.DownloadedFile{Name: "ok.srt"}, nil
		}, nil)
	if err != nil || selected.FileID != 3 || len(ids) != 2 || ids[0] != 1 || ids[1] != 3 {
		t.Fatalf("provider isolation failed: ids=%v selected=%+v err=%v", ids, selected, err)
	}
	ids = nil
	candidates = []model.SearchResult{}
	for id := int64(1); id <= 4; id++ {
		candidates = append(candidates, model.SearchResult{FileID: id, Provider: "one", MatchGrade: model.MatchGradeA})
	}
	candidates = append(candidates, model.SearchResult{FileID: 5, Provider: "two", MatchGrade: model.MatchGradeA})
	_, selected, _, err = downloadEligibleCandidates(context.Background(), eligibleDownloadCandidates(candidates, model.MatchGradeA), "test", 5,
		func(_ context.Context, id int64, _ string) (model.DownloadedFile, error) {
			ids = append(ids, id)
			if id < 5 {
				return model.DownloadedFile{}, errors.New("candidate failed")
			}
			return model.DownloadedFile{Name: "ok.srt"}, nil
		}, nil)
	if err != nil || selected.FileID != 5 || len(ids) != 4 || ids[3] != 5 {
		t.Fatalf("attempt limit changed: %v err=%v", ids, err)
	}
}

func TestGradeFailureMessagesAndHistorySnapshots(t *testing.T) {
	msg, category, _ := automaticCandidateFailure([]model.SearchResult{{MatchGrade: model.MatchGradeB}}, model.MatchGradeA)
	if category != "low-grade" || !strings.Contains(msg, "B") || !strings.Contains(msg, "A") {
		t.Fatal(msg, category)
	}
	msg, category, _ = automaticCandidateFailure([]model.SearchResult{{MatchGrade: model.MatchGradeS, ReleaseFitLevel: "conflict"}}, model.MatchGradeA)
	if category != "release-conflict" || !strings.Contains(msg, "片源版本冲突") {
		t.Fatal(msg, category)
	}
	a, err := Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	candidate := model.SearchResult{Provider: "assrt", ProviderFileID: "one", FileName: "one.srt", MatchGrade: model.MatchGradeS, MatchGradeReasons: []string{"ID exact"}, ReleaseFitLevel: "good", IdentityFit: model.IdentityFitEvidence{IMDB: "exact"}, ReleaseFit: model.ReleaseFitEvidence{Source: "exact"}}
	results := []model.SearchResult{candidate}
	if err = a.registerSearchResults(results); err != nil {
		t.Fatal(err)
	}
	id := results[0].FileID
	if err = a.recordProcessedDownload(context.Background(), id, "test", model.DownloadedFile{Name: "one.srt"}); err != nil {
		t.Fatal(err)
	}
	record := a.Downloads()[0]
	if record.MatchGrade != candidate.MatchGrade || record.ReleaseFitLevel != "good" || record.IdentityFit.IMDB != "exact" {
		t.Fatalf("lost snapshot %+v", record)
	}
}
