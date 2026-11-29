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

func TestCloneMediaIndexSnapshotIsIndependent(t *testing.T) {
	original := mediaIndexSnapshot{
		Version: mediaIndexVersion,
		Signatures: map[string]string{"/media/episode.mkv": "before"},
		Library: MediaLibrary{
			Items: []MediaItem{{
				Path: "/media/episode.mkv",
				Ignored: false,
				Subtitles: []MediaSubtitleInfo{{Name: "episode.zh.srt"}},
			}},
			Roots: []MediaRootStatus{{Path: "/media"}},
		},
	}
	cloned := cloneMediaIndexSnapshot(original)

	original.Signatures["/media/episode.mkv"] = "after"
	original.Library.Items[0].Ignored = true
	original.Library.Items[0].Subtitles[0].Name = "changed.srt"
	original.Library.Roots[0].Path = "/changed"

	if got := cloned.Signatures["/media/episode.mkv"]; got != "before" {
		t.Fatalf("cloned signature changed with source: %q", got)
	}
	if cloned.Library.Items[0].Ignored {
		t.Fatal("cloned media item changed with source")
	}
	if got := cloned.Library.Items[0].Subtitles[0].Name; got != "episode.zh.srt" {
		t.Fatalf("cloned subtitle changed with source: %q", got)
	}
	if got := cloned.Library.Roots[0].Path; got != "/media" {
		t.Fatalf("cloned root changed with source: %q", got)
	}
}
