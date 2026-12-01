package app

import (
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

func TestRegisterSearchResultsRollsBackWhenPersistenceFails(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	application, err := Open(dataDir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	baseline := CloneJSON(application.state)
	application.persistStateFn = func(model.State) error {
		return errors.New("simulated disk full")
	}
	results := []model.SearchResult{{
		Provider: "custom-provider", ProviderName: "Custom Provider", ProviderType: "assrt",
		ProviderFileID: "subtitle-123", FileName: "Movie.zh.srt", Title: "Movie",
		Format: "srt", Language: "zh", Score: 88,
		ScoreReasons: []string{"title evidence"}, MatchGrade: model.MatchGradeA,
		MatchGradeReasons: []string{"exact title"},
	}}
	if err := application.registerSearchResults(results); err == nil {
		t.Fatal("expected search result persistence failure")
	}
	if results[0].FileID == 0 {
		t.Fatal("search result did not receive a stable FileID before persistence")
	}
	if !reflect.DeepEqual(application.state.FileRefs, baseline.FileRefs) {
		t.Fatalf("failed FileRef persistence changed in-memory state: got %#v, want %#v", application.state.FileRefs, baseline.FileRefs)
	}
	application.persistStateFn = nil
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(dataDir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if !reflect.DeepEqual(restarted.state.FileRefs, baseline.FileRefs) {
		t.Fatalf("failed FileRef persistence changed persisted state: got %#v, want %#v", restarted.state.FileRefs, baseline.FileRefs)
	}
}
