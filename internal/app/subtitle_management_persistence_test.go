package app

import (
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

func TestMarkSubtitleRecordsDeletedRollsBackWhenPersistenceFails(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	application, err := Open(dataDir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}

	savedPath := filepath.Join(t.TempDir(), "Movie.zh.srt")
	application.mu.Lock()
	application.state.Downloads = []model.DownloadRecord{{
		ID: "download-1", SavedPath: savedPath, CreatedAt: time.Now(),
	}}
	if err := application.persistLocked(); err != nil {
		application.mu.Unlock()
		t.Fatal(err)
	}
	application.mu.Unlock()
	baseline := application.Downloads()

	application.persistStateFn = func(model.State) error {
		return errors.New("simulated disk full")
	}
	if err := application.markSubtitleRecordsDeleted([]string{savedPath}); err == nil {
		t.Fatal("expected subtitle deletion history persistence failure")
	}
	if got := application.Downloads(); len(got) != 1 || !got[0].DeletedAt.IsZero() {
		t.Fatalf("failed persistence changed in-memory deletion history: %#v", got)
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
	if got := restarted.Downloads(); len(got) != 1 || !got[0].DeletedAt.IsZero() {
		t.Fatalf("failed persistence changed durable deletion history: %#v", got)
	}
	if len(baseline) != 1 || !baseline[0].DeletedAt.IsZero() {
		t.Fatalf("invalid test baseline: %#v", baseline)
	}
}

func TestMarkSubtitleRecordsDeletedPersistsSuccessfulMarkers(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	application, err := Open(dataDir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}

	savedPath := filepath.Join(t.TempDir(), "Movie.zh.srt")
	application.mu.Lock()
	application.state.Downloads = []model.DownloadRecord{{
		ID: "download-1", SavedPath: savedPath, CreatedAt: time.Now(),
	}}
	if err := application.persistLocked(); err != nil {
		application.mu.Unlock()
		t.Fatal(err)
	}
	application.mu.Unlock()

	if err := application.markSubtitleRecordsDeleted([]string{savedPath}); err != nil {
		t.Fatal(err)
	}
	if got := application.Downloads(); len(got) != 1 || got[0].DeletedAt.IsZero() {
		t.Fatalf("successful deletion marker was not published: %#v", got)
	}
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(dataDir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if got := restarted.Downloads(); len(got) != 1 || got[0].DeletedAt.IsZero() {
		t.Fatalf("successful deletion marker was not persisted: %#v", got)
	}
}
