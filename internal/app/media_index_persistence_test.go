package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRefreshSnapshotIsNotPublishedWhenPersistenceFails(t *testing.T) {
	dataDir := t.TempDir()
	cacheDir := filepath.Join(dataDir, "cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A directory at the target path makes the atomic rename fail reliably.
	if err := os.Mkdir(filepath.Join(cacheDir, "media-index.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	app := &App{dataDir: dataDir, mediaIndex: mediaIndexSnapshot{
		Version: mediaIndexVersion,
		SettingsFingerprint: "previous",
		Signatures: map[string]string{},
		Library: MediaLibrary{Items: []MediaItem{}, Roots: []MediaRootStatus{}, IndexReady: true},
	}}
	next := mediaIndexSnapshot{
		Version: mediaIndexVersion,
		SettingsFingerprint: "next",
		Signatures: map[string]string{},
		Library: MediaLibrary{Items: []MediaItem{}, Roots: []MediaRootStatus{}, IndexReady: true},
	}
	if err := app.publishMediaIndexSnapshot(next); err == nil {
		t.Fatal("expected persistence failure")
	}
	if got := app.mediaIndex.SettingsFingerprint; got != "previous" {
		t.Fatalf("failed snapshot was published: fingerprint = %q", got)
	}
}

func TestPublishMediaIndexSnapshotPersistsAndPublishes(t *testing.T) {
	dataDir := t.TempDir()
	app := &App{dataDir: dataDir, mediaIndex: mediaIndexSnapshot{
		Version: mediaIndexVersion,
		SettingsFingerprint: "previous",
		Signatures: map[string]string{},
		Library: MediaLibrary{Items: []MediaItem{}, Roots: []MediaRootStatus{}, IndexReady: true},
	}}
	next := mediaIndexSnapshot{
		Version: mediaIndexVersion,
		SettingsFingerprint: "next",
		Signatures: map[string]string{},
		Library: MediaLibrary{Items: []MediaItem{}, Roots: []MediaRootStatus{}, IndexReady: true},
	}
	if err := app.publishMediaIndexSnapshot(next); err != nil {
		t.Fatal(err)
	}
	if got := app.mediaIndex.SettingsFingerprint; got != "next" {
		t.Fatalf("published fingerprint = %q, want next", got)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "cache", "media-index.json")); err != nil {
		t.Fatalf("persisted index missing: %v", err)
	}
}
