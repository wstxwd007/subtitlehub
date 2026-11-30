package app

import (
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

func TestUpdateConfigurationDoesNotPublishWhenPersistenceFails(t *testing.T) {
	application, err := Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()

	original := application.Configuration()
	originalSaveCount := application.stateSaveCount.Load()
	application.mu.RLock()
	originalManager := application.providers
	application.mu.RUnlock()

	application.persistStateFn = func(model.State) error {
		return errors.New("simulated disk full")
	}

	candidate := original
	candidate.Settings.SubtitleLanguageTag = "en_US"
	if err := application.UpdateConfiguration(candidate); err == nil {
		t.Fatal("expected persistence failure")
	}

	actual := application.Configuration()
	if actual.Settings.SubtitleLanguageTag != original.Settings.SubtitleLanguageTag {
		t.Fatalf("in-memory config changed after failed persistence: got %q, want %q",
			actual.Settings.SubtitleLanguageTag, original.Settings.SubtitleLanguageTag)
	}
	application.mu.RLock()
	managerUnchanged := application.providers == originalManager
	application.mu.RUnlock()
	if !managerUnchanged {
		t.Fatal("active provider manager changed after failed persistence")
	}
	if got := application.stateSaveCount.Load(); got != originalSaveCount {
		t.Fatalf("successful state-save count changed after failed persistence: got %d, want %d",
			got, originalSaveCount)
	}
}
