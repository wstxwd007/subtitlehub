package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

func installFakeFFprobe(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	countPath := filepath.Join(directory, "calls")
	script := `#!/bin/sh
printf x >> "$SUBTITLEHUB_TEST_FFPROBE_COUNT"
printf '%s\n' '{"streams":[{"index":2,"codec_name":"ass","tags":{"language":"zho","title":"Chinese"}}],"format":{"duration":"123.6"}}'
`
	if err := os.WriteFile(filepath.Join(directory, "ffprobe"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SUBTITLEHUB_TEST_FFPROBE_COUNT", countPath)
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
	return countPath
}

func fakeFFprobeCalls(t *testing.T, path string) int {
	t.Helper()
	content, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return len(content)
}

func TestVideoProbeCachesDurationAndInvalidatesOnlyForVideoChanges(t *testing.T) {
	countPath := installFakeFFprobe(t)
	application := &App{state: model.State{EmbeddedSubtitleCache: make(map[string]model.EmbeddedSubtitleCacheEntry)}}
	modified := time.Unix(100, 200)
	streams, duration, changed, hit, ran, err := application.videoProbeMetadata(
		context.Background(), "/media/Movie.mkv", 100, modified, true,
	)
	if err != nil || !changed || hit || !ran || duration != 124 || len(streams) != 1 || !streams[0].Chinese {
		t.Fatalf("first probe = streams=%+v duration=%d changed=%t hit=%t ran=%t err=%v", streams, duration, changed, hit, ran, err)
	}
	_, duration, changed, hit, ran, err = application.videoProbeMetadata(
		context.Background(), "/media/Movie.mkv", 100, modified, true,
	)
	if err != nil || changed || !hit || ran || duration != 124 || fakeFFprobeCalls(t, countPath) != 1 {
		t.Fatalf("unchanged probe was not reused: duration=%d changed=%t hit=%t ran=%t calls=%d err=%v",
			duration, changed, hit, ran, fakeFFprobeCalls(t, countPath), err)
	}
	_, _, _, _, _, err = application.videoProbeMetadata(
		context.Background(), "/media/Movie.mkv", 101, modified, true,
	)
	if err != nil || fakeFFprobeCalls(t, countPath) != 2 {
		t.Fatalf("size change did not rerun ffprobe: calls=%d err=%v", fakeFFprobeCalls(t, countPath), err)
	}
	_, _, _, _, _, err = application.videoProbeMetadata(
		context.Background(), "/media/Movie.mkv", 101, modified.Add(time.Second), true,
	)
	if err != nil || fakeFFprobeCalls(t, countPath) != 3 {
		t.Fatalf("mtime change did not rerun ffprobe: calls=%d err=%v", fakeFFprobeCalls(t, countPath), err)
	}
	legacy := &App{state: model.State{EmbeddedSubtitleCache: map[string]model.EmbeddedSubtitleCacheEntry{
		"/media/Legacy.mkv": {SizeBytes: 50, ModifiedUnix: modified.UnixNano()},
	}}}
	_, legacyDuration, legacyChanged, legacyHit, legacyRan, err := legacy.videoProbeMetadata(
		context.Background(), "/media/Legacy.mkv", 50, modified, false,
	)
	if err != nil || legacyDuration != 124 || !legacyChanged || legacyHit || !legacyRan || fakeFFprobeCalls(t, countPath) != 4 {
		t.Fatalf("legacy cache was not upgraded once: duration=%d changed=%t hit=%t ran=%t calls=%d err=%v",
			legacyDuration, legacyChanged, legacyHit, legacyRan, fakeFFprobeCalls(t, countPath), err)
	}
}

func TestIncrementalScanSidecarsReuseProbeAndVideoChangeInvalidatesBinaryCaches(t *testing.T) {
	countPath := installFakeFFprobe(t)
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	videoPath := filepath.Join(mediaRoot, "Movie.2026.mkv")
	if err := os.WriteFile(videoPath, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	application, err := Open(filepath.Join(root, "data"), slog.New(slog.NewTextHandler(logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{mediaRoot}
	config.Settings.DetectEmbeddedSubtitles = true
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	first, err := application.MediaLibrary(context.Background())
	if err != nil || len(first.Items) != 1 || first.Items[0].DurationSeconds != 124 || fakeFFprobeCalls(t, countPath) != 1 {
		t.Fatalf("first scan failed: library=%+v calls=%d err=%v", first, fakeFFprobeCalls(t, countPath), err)
	}
	second, err := application.MediaLibrary(context.Background())
	if err != nil || len(second.Items) != 1 || fakeFFprobeCalls(t, countPath) != 1 {
		t.Fatalf("unchanged scan reran ffprobe: calls=%d err=%v", fakeFFprobeCalls(t, countPath), err)
	}
	full, err := application.refreshMediaIndexSync(context.Background(), true)
	if err != nil || len(full.Items) != 1 || fakeFFprobeCalls(t, countPath) != 1 {
		t.Fatalf("full metadata rebuild reran unchanged ffprobe: calls=%d err=%v", fakeFFprobeCalls(t, countPath), err)
	}
	for _, wanted := range []string{"MEDIA_SCAN_RESULT", "duration_ms=", "MEDIA_SCAN_PERF", "ffprobe_run=1", "ffprobe_reused=1"} {
		if !strings.Contains(logs.String(), wanted) {
			t.Fatalf("scan performance log missing %q: %s", wanted, logs.String())
		}
	}
	videoInfo, err := os.Stat(videoPath)
	if err != nil {
		t.Fatal(err)
	}
	application.mu.Lock()
	application.state.MovieHashCache[videoPath] = model.MovieHashCacheEntry{
		SizeBytes: videoInfo.Size(), ModifiedUnixNano: videoInfo.ModTime().UnixNano(), MovieHash: "cached",
	}
	application.mu.Unlock()
	subtitlePath := filepath.Join(mediaRoot, "Movie.2026.zh-CN.srt")
	if err := os.WriteFile(subtitlePath, []byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	withSubtitle, err := application.MediaLibrary(context.Background())
	if err != nil || len(withSubtitle.Items[0].Subtitles) != 1 || fakeFFprobeCalls(t, countPath) != 1 {
		t.Fatalf("subtitle change invalidation failed: item=%+v calls=%d err=%v", withSubtitle.Items[0], fakeFFprobeCalls(t, countPath), err)
	}
	nfoPath := strings.TrimSuffix(videoPath, filepath.Ext(videoPath)) + ".nfo"
	if err := os.WriteFile(nfoPath, []byte(`<movie><title>Updated Movie</title><year>2026</year></movie>`), 0o644); err != nil {
		t.Fatal(err)
	}
	withNFO, err := application.MediaLibrary(context.Background())
	if err != nil || withNFO.Items[0].Title != "Updated Movie" || fakeFFprobeCalls(t, countPath) != 1 {
		t.Fatalf("NFO change invalidation failed: item=%+v calls=%d err=%v", withNFO.Items[0], fakeFFprobeCalls(t, countPath), err)
	}
	if err := os.WriteFile(nfoPath, []byte(`<movie><title>Updated Movie Again</title><year>2026</year></movie>`), 0o644); err != nil {
		t.Fatal(err)
	}
	modifiedNFO, err := application.MediaLibrary(context.Background())
	if err != nil || modifiedNFO.Items[0].Title != "Updated Movie Again" || fakeFFprobeCalls(t, countPath) != 1 {
		t.Fatalf("NFO modification reran binary probe or stayed stale: item=%+v calls=%d err=%v", modifiedNFO.Items[0], fakeFFprobeCalls(t, countPath), err)
	}
	posterPath := filepath.Join(mediaRoot, "poster.jpg")
	if err := os.WriteFile(posterPath, []byte("poster"), 0o644); err != nil {
		t.Fatal(err)
	}
	withPoster, err := application.MediaLibrary(context.Background())
	if err != nil || withPoster.Items[0].PosterPath != posterPath || fakeFFprobeCalls(t, countPath) != 1 {
		t.Fatalf("poster change invalidation failed: item=%+v calls=%d err=%v", withPoster.Items[0], fakeFFprobeCalls(t, countPath), err)
	}
	application.mu.RLock()
	hashBeforeVideoChange := application.state.MovieHashCache[videoPath].MovieHash
	application.mu.RUnlock()
	if hashBeforeVideoChange != "cached" {
		t.Fatal("sidecar or NFO change invalidated MovieHash")
	}
	if err := os.Remove(subtitlePath); err != nil {
		t.Fatal(err)
	}
	withoutSubtitle, err := application.MediaLibrary(context.Background())
	if err != nil || len(withoutSubtitle.Items[0].Subtitles) != 0 || fakeFFprobeCalls(t, countPath) != 1 {
		t.Fatalf("subtitle removal failed: item=%+v calls=%d err=%v", withoutSubtitle.Items[0], fakeFFprobeCalls(t, countPath), err)
	}
	if err := os.WriteFile(videoPath, []byte("changed-video"), 0o644); err != nil {
		t.Fatal(err)
	}
	changedVideo, err := application.MediaLibrary(context.Background())
	if err != nil || changedVideo.Items[0].DurationSeconds != 124 || fakeFFprobeCalls(t, countPath) != 2 {
		t.Fatalf("video change did not refresh probe: item=%+v calls=%d err=%v", changedVideo.Items[0], fakeFFprobeCalls(t, countPath), err)
	}
	application.mu.RLock()
	_, hashStillCached := application.state.MovieHashCache[videoPath]
	application.mu.RUnlock()
	if hashStillCached {
		t.Fatal("video binary change retained stale MovieHash")
	}
}

func TestOverlappingMediaRootsScanOnceAndRemovingChildKeepsItem(t *testing.T) {
	countPath := installFakeFFprobe(t)
	root := t.TempDir()
	parent := filepath.Join(root, "media")
	child := filepath.Join(parent, "movies")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	videoPath := filepath.Join(child, "Only.Once.2026.MKV")
	if err := os.WriteFile(videoPath, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	application, err := Open(filepath.Join(root, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{parent, child, parent + string(filepath.Separator), filepath.Join(parent, ".")}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	first, err := application.MediaLibrary(context.Background())
	if err != nil || len(first.Items) != 1 || first.Items[0].Path != videoPath || fakeFFprobeCalls(t, countPath) != 1 {
		t.Fatalf("overlapping roots duplicated work: items=%+v calls=%d err=%v", first.Items, fakeFFprobeCalls(t, countPath), err)
	}
	firstSignature := application.mediaIndex.Signatures[videoPath]
	config = application.Configuration()
	config.Settings.MediaRoots = []string{parent}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	second, err := application.MediaLibrary(context.Background())
	if err != nil || len(second.Items) != 1 || application.mediaIndex.Signatures[videoPath] != firstSignature || fakeFFprobeCalls(t, countPath) != 1 {
		t.Fatalf("removing redundant child root lost or rebuilt item: items=%+v calls=%d err=%v", second.Items, fakeFFprobeCalls(t, countPath), err)
	}
	renamedPath := filepath.Join(child, "Renamed.Once.2026.MKV")
	if err := os.Rename(videoPath, renamedPath); err != nil {
		t.Fatal(err)
	}
	renamed, err := application.MediaLibrary(context.Background())
	if err != nil || len(renamed.Items) != 1 || renamed.Items[0].Path != renamedPath {
		t.Fatalf("video rename left a ghost item: items=%+v err=%v", renamed.Items, err)
	}
	if _, ghost := application.mediaIndex.Signatures[videoPath]; ghost {
		t.Fatal("renamed video retained its old signature")
	}
	if err := os.Remove(renamedPath); err != nil {
		t.Fatal(err)
	}
	deleted, err := application.MediaLibrary(context.Background())
	if err != nil || len(deleted.Items) != 0 || len(application.mediaIndex.Signatures) != 0 {
		t.Fatalf("deleted video remained in index: items=%+v signatures=%+v err=%v", deleted.Items, application.mediaIndex.Signatures, err)
	}
}

func TestSingleVideoChangeUpdatesOnlyThatItemAndRetainsOtherBinaryCaches(t *testing.T) {
	countPath := installFakeFFprobe(t)
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	changedPath := filepath.Join(mediaRoot, "Changed.2026.mkv")
	unchangedPath := filepath.Join(mediaRoot, "Unchanged.2026.mkv")
	for _, path := range []string{changedPath, unchangedPath} {
		if err := os.WriteFile(path, []byte("video"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	logs := &bytes.Buffer{}
	application, err := Open(filepath.Join(root, "data"), slog.New(slog.NewTextHandler(logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{mediaRoot}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	if _, err := application.MediaLibrary(context.Background()); err != nil || fakeFFprobeCalls(t, countPath) != 2 {
		t.Fatalf("initial two-video scan failed: calls=%d err=%v", fakeFFprobeCalls(t, countPath), err)
	}
	application.mu.Lock()
	for _, path := range []string{changedPath, unchangedPath} {
		info, statErr := os.Stat(path)
		if statErr != nil {
			application.mu.Unlock()
			t.Fatal(statErr)
		}
		application.state.MovieHashCache[path] = model.MovieHashCacheEntry{
			SizeBytes: info.Size(), ModifiedUnixNano: info.ModTime().UnixNano(), MovieHash: filepath.Base(path),
		}
	}
	application.mu.Unlock()
	logs.Reset()
	if err := os.WriteFile(changedPath, []byte("changed-video"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := application.MediaLibrary(context.Background()); err != nil || fakeFFprobeCalls(t, countPath) != 3 {
		t.Fatalf("single video change reran the wrong number of probes: calls=%d err=%v", fakeFFprobeCalls(t, countPath), err)
	}
	if !strings.Contains(logs.String(), "updated=1") || !strings.Contains(logs.String(), "reused=1") {
		t.Fatalf("incremental change summary is incorrect: %s", logs.String())
	}
	application.mu.RLock()
	_, changedHashRetained := application.state.MovieHashCache[changedPath]
	unchangedHash := application.state.MovieHashCache[unchangedPath].MovieHash
	application.mu.RUnlock()
	if changedHashRetained || unchangedHash != filepath.Base(unchangedPath) {
		t.Fatalf("MovieHash invalidation was not scoped: changed_retained=%t unchanged=%q", changedHashRetained, unchangedHash)
	}
}

func TestInvalidMediaIndexCoreStructuresTriggerSafeRebuild(t *testing.T) {
	tests := []struct {
		name    string
		content []byte
		reason  string
	}{
		{name: "truncated JSON", content: []byte(`{"version":5`), reason: "invalid_json"},
		{name: "unsupported version", content: []byte(`{"version":4}`), reason: "unsupported_version"},
		{name: "missing core fields", content: []byte(`{"version":6,"settings_fingerprint":"present","signatures":{},"library":{}}`), reason: "missing_items"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dataRoot := t.TempDir()
			cacheRoot := filepath.Join(dataRoot, "cache")
			if err := os.MkdirAll(cacheRoot, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(cacheRoot, "media-index.json"), test.content, 0o644); err != nil {
				t.Fatal(err)
			}
			buffer := &bytes.Buffer{}
			application := &App{dataDir: dataRoot, logger: slog.New(slog.NewTextHandler(buffer, nil))}
			application.loadMediaIndex()
			if application.mediaIndex.Version != 0 || application.mediaIndex.Library.IndexReady {
				t.Fatalf("invalid index was accepted: %+v", application.mediaIndex)
			}
			logs := buffer.String()
			if !strings.Contains(logs, "MEDIA_INDEX_INVALID") || !strings.Contains(logs, "reason="+test.reason) || !strings.Contains(logs, "action=rebuild") {
				t.Fatalf("invalid index log is incomplete: %s", logs)
			}
		})
	}
}

func TestCorruptMediaIndexStartsAndRebuildsWithStableCachedContract(t *testing.T) {
	countPath := installFakeFFprobe(t)
	root := t.TempDir()
	dataRoot := filepath.Join(root, "data")
	mediaRoot := filepath.Join(root, "media")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaRoot, "Movie.2026.mkv"), []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	seed, err := Open(dataRoot, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	config := seed.Configuration()
	config.Settings.MediaRoots = []string{mediaRoot}
	if err := seed.UpdateConfiguration(config); err != nil {
		seed.Close()
		t.Fatal(err)
	}
	seed.Close()
	cacheRoot := filepath.Join(dataRoot, "cache")
	if err := os.MkdirAll(cacheRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheRoot, "media-index.json"), []byte(`{"version":5`), 0o644); err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	rebuilt, err := Open(dataRoot, slog.New(slog.NewTextHandler(logs, nil)))
	if err != nil {
		t.Fatalf("corrupt media index prevented startup: %v", err)
	}
	library, err := rebuilt.MediaLibrary(context.Background())
	if err != nil || len(library.Items) != 1 || library.Items[0].DurationSeconds != 124 || fakeFFprobeCalls(t, countPath) != 1 {
		rebuilt.Close()
		t.Fatalf("corrupt index did not rebuild: library=%+v calls=%d err=%v", library, fakeFFprobeCalls(t, countPath), err)
	}
	if !strings.Contains(logs.String(), "MEDIA_INDEX_INVALID") || !strings.Contains(logs.String(), "action=rebuild") {
		rebuilt.Close()
		t.Fatalf("corrupt index rebuild was not observable: %s", logs.String())
	}
	rebuilt.Close()

	restarted, err := Open(dataRoot, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	cached := restarted.CachedMediaLibrary()
	if !cached.IndexReady || len(cached.Items) != 1 || cached.Items[0].DurationSeconds != 124 ||
		cached.Items[0].Subtitles == nil || cached.Items[0].EmbeddedSubtitles == nil || cached.Items[0].Genres == nil {
		t.Fatalf("cached MediaItem contract differs after restart: %+v", cached)
	}
}

func TestSaveMediaIndexPublishesCompleteAtomicSnapshot(t *testing.T) {
	dataRoot := t.TempDir()
	application := &App{dataDir: dataRoot}
	snapshot := mediaIndexSnapshot{
		SettingsFingerprint: "fingerprint", Signatures: map[string]string{"/media/Movie.mkv": "signature"},
		Library: MediaLibrary{Roots: []MediaRootStatus{}, Items: []MediaItem{{Path: "/media/Movie.mkv"}}},
	}
	if err := application.saveMediaIndex(snapshot); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(application.mediaIndexPath())
	if err != nil {
		t.Fatal(err)
	}
	var stored mediaIndexSnapshot
	if err := json.Unmarshal(content, &stored); err != nil || invalidMediaIndexReason(stored) != "" {
		t.Fatalf("published index is incomplete: reason=%q err=%v content=%s", invalidMediaIndexReason(stored), err, content)
	}
	entries, err := os.ReadDir(filepath.Dir(application.mediaIndexPath()))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".subtitlehub-") {
			t.Fatalf("atomic index temporary file leaked: %s", entry.Name())
		}
	}
}

func TestNonNilMediaRootsPreservesJSONArrayContract(t *testing.T) {
	tests := []struct {
		name  string
		roots []MediaRootStatus
		want  string
	}{
		{name: "nil", roots: nil, want: `[]`},
		{name: "empty", roots: []MediaRootStatus{}, want: `[]`},
		{name: "populated", roots: []MediaRootStatus{{Path: "/media", Available: true}}, want: `[{"path":"/media","available":true,"video_count":0}]`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			roots := nonNilMediaRoots(test.roots)
			if roots == nil {
				t.Fatal("nonNilMediaRoots returned nil")
			}
			payload, err := json.Marshal(roots)
			if err != nil {
				t.Fatal(err)
			}
			if string(payload) != test.want {
				t.Fatalf("roots JSON = %s, want %s", payload, test.want)
			}
		})
	}

	snapshot := mediaIndexSnapshot{
		Version: mediaIndexVersion, SettingsFingerprint: "fingerprint", Signatures: map[string]string{},
		Library: MediaLibrary{Roots: nonNilMediaRoots([]MediaRootStatus{}), Items: []MediaItem{}},
	}
	if reason := invalidMediaIndexReason(snapshot); reason != "" {
		t.Fatalf("valid empty roots were rejected: %s", reason)
	}
}

func TestNASDirectoriesAndCaseInsensitiveVideoExtensions(t *testing.T) {
	for _, name := range []string{"@Recycle", ".@__thumb", "@Recently-Snapshot", ".hidden"} {
		if !shouldSkipMediaDirectory(name) {
			t.Fatalf("NAS special directory %q was not skipped", name)
		}
	}
	for _, name := range []string{"movie.mkv", "movie.MKV", "movie.Mkv", "movie.rmvb", "movie.RMVB", "movie.mpeg", "movie.MPEG"} {
		if !isVideoFile(name) {
			t.Fatalf("supported video extension rejected: %s", name)
		}
	}
	installFakeFFprobe(t)
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaRoot, "Visible.MKV"), []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, directory := range []string{"@Recycle", ".@__thumb", "@Recently-Snapshot"} {
		path := filepath.Join(mediaRoot, directory)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "Ignored.MKV"), []byte("video"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	application, err := Open(filepath.Join(root, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{mediaRoot}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	library, err := application.MediaLibrary(context.Background())
	if err != nil || len(library.Items) != 1 || library.Items[0].Name != "Visible.MKV" {
		t.Fatalf("NAS special directories entered media index: items=%+v err=%v", library.Items, err)
	}
}

func TestMediaIndexOptionalDurationRoundTripsAndArraysRemainNonNil(t *testing.T) {
	snapshot := mediaIndexSnapshot{
		Version: mediaIndexVersion, SettingsFingerprint: "fingerprint", Signatures: map[string]string{"/media/Movie.mkv": "signature"},
		Library: MediaLibrary{Roots: []MediaRootStatus{}, Items: []MediaItem{{
			Path: "/media/Movie.mkv", DurationSeconds: 124,
		}}},
	}
	payload, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var restored mediaIndexSnapshot
	if err := json.Unmarshal(payload, &restored); err != nil {
		t.Fatal(err)
	}
	restored.Library.Items = nonNilMediaItems(restored.Library.Items)
	item := restored.Library.Items[0]
	if item.DurationSeconds != 124 || item.Subtitles == nil || item.EmbeddedSubtitles == nil || item.Genres == nil {
		t.Fatalf("restored item contract mismatch: %+v", item)
	}
	legacyPayload := []byte(`{"version":5,"settings_fingerprint":"fingerprint","signatures":{"/media/Legacy.mkv":"signature"},"library":{"roots":[],"items":[{"path":"/media/Legacy.mkv"}]}}`)
	var legacyRestored mediaIndexSnapshot
	if err := json.Unmarshal(legacyPayload, &legacyRestored); err != nil {
		t.Fatal(err)
	}
	legacyRestored.Library.Items = nonNilMediaItems(legacyRestored.Library.Items)
	legacyItem := legacyRestored.Library.Items[0]
	if legacyItem.DurationSeconds != 0 || legacyItem.Subtitles == nil || legacyItem.EmbeddedSubtitles == nil || legacyItem.Genres == nil {
		t.Fatalf("legacy index without duration is unsafe: %+v", legacyItem)
	}
}
