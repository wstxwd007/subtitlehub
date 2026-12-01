package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

func stabilityTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestCachedMediaLibraryReturnsDeepSnapshotDuringConcurrentUpdates(t *testing.T) {
	application := &App{logger: stabilityTestLogger()}
	application.mediaIndex = mediaIndexSnapshot{
		Version: mediaIndexVersion,
		Library: MediaLibrary{IndexReady: true, Roots: []MediaRootStatus{{Path: "/media", Available: true}}, Items: []MediaItem{{
			Path: "/media/Movie.mkv", Root: "/media", Genres: []string{"Drama"},
			Subtitles: []MediaSubtitleInfo{{Name: "Movie.zh.srt", Path: "/media/Movie.zh.srt"}},
			EmbeddedSubtitles: []model.EmbeddedSubtitleStream{{Index: 1, Language: "zho"}},
		}}},
	}

	snapshot := application.CachedMediaLibrary()
	snapshot.Items[0].Genres[0] = "Changed"
	snapshot.Items[0].Subtitles[0].Name = "Changed.srt"
	snapshot.Items[0].EmbeddedSubtitles[0].Language = "eng"
	snapshot.Roots[0].Path = "/changed"
	if original := application.mediaIndex.Library.Items[0]; original.Genres[0] != "Drama" ||
		original.Subtitles[0].Name != "Movie.zh.srt" || original.EmbeddedSubtitles[0].Language != "zho" {
		t.Fatalf("returned snapshot aliases cached item: %+v", original)
	}
	if application.mediaIndex.Library.Roots[0].Path != "/media" {
		t.Fatal("returned snapshot aliases cached roots")
	}

	var group sync.WaitGroup
	group.Add(2)
	go func() {
		defer group.Done()
		for index := 0; index < 1000; index++ {
			application.mediaMu.Lock()
			application.mediaIndex.Library.Items[0].Genres[0] = "Drama"
			application.mediaIndex.Library.Items[0].Subtitles[0].Name = "Movie.zh.srt"
			application.mediaMu.Unlock()
		}
	}()
	go func() {
		defer group.Done()
		for index := 0; index < 1000; index++ {
			copy := application.CachedMediaLibrary()
			copy.Items[0].Genres[0] = "Reader"
			copy.Items[0].Subtitles[0].Name = "Reader.srt"
		}
	}()
	group.Wait()
}

func TestMediaIndexPreservesUnavailableConfiguredRootAndPrunesRemovedRoot(t *testing.T) {
	root := t.TempDir()
	dataRoot := filepath.Join(root, "data")
	firstRoot := filepath.Join(root, "media-a")
	secondRoot := filepath.Join(root, "media-b")
	for _, directory := range []string{firstRoot, secondRoot} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	firstVideo := filepath.Join(firstRoot, "First.Movie.2025.mkv")
	secondVideo := filepath.Join(secondRoot, "Second.Movie.2025.mkv")
	for _, path := range []string{firstVideo, secondVideo} {
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	application, err := Open(dataRoot, stabilityTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{firstRoot, secondRoot}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	initial, err := application.MediaLibrary(context.Background())
	if err != nil || len(initial.Items) != 2 {
		t.Fatalf("initial index failed: items=%d err=%v", len(initial.Items), err)
	}
	application.mu.Lock()
	application.state.ScanRecords[firstVideo] = model.ScanRecord{Signature: application.mediaIndex.Signatures[firstVideo]}
	application.state.MovieHashCache[firstVideo] = model.MovieHashCacheEntry{MovieHash: "cached"}
	application.state.EmbeddedSubtitleCache[firstVideo] = model.EmbeddedSubtitleCacheEntry{}
	if err := application.persistLocked(); err != nil {
		application.mu.Unlock()
		t.Fatal(err)
	}
	application.mu.Unlock()

	offlinePath := firstRoot + "-offline"
	if err := os.Rename(firstRoot, offlinePath); err != nil {
		t.Fatal(err)
	}
	offline, err := application.MediaLibrary(context.Background())
	if err != nil || len(offline.Items) != 2 {
		t.Fatalf("offline root discarded trusted items: items=%d err=%v", len(offline.Items), err)
	}
	if offline.Roots[0].Available || offline.Roots[0].Error == "" {
		t.Fatalf("offline root status is incorrect: %+v", offline.Roots[0])
	}
	application.mu.RLock()
	_, scanKept := application.state.ScanRecords[firstVideo]
	_, hashKept := application.state.MovieHashCache[firstVideo]
	_, embeddedKept := application.state.EmbeddedSubtitleCache[firstVideo]
	application.mu.RUnlock()
	if !scanKept || !hashKept || !embeddedKept {
		t.Fatalf("offline root caches were pruned: scan=%v hash=%v embedded=%v", scanKept, hashKept, embeddedKept)
	}

	if err := os.Rename(offlinePath, firstRoot); err != nil {
		t.Fatal(err)
	}
	recovered, err := application.MediaLibrary(context.Background())
	if err != nil || len(recovered.Items) != 2 || !recovered.Roots[0].Available {
		t.Fatalf("recovered root failed: library=%+v err=%v", recovered, err)
	}

	config = application.Configuration()
	config.Settings.MediaRoots = []string{secondRoot}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	removed, err := application.MediaLibrary(context.Background())
	if err != nil || len(removed.Items) != 1 || removed.Items[0].Path != secondVideo {
		t.Fatalf("removed root was retained: library=%+v err=%v", removed, err)
	}
	application.mu.RLock()
	_, scanKept = application.state.ScanRecords[firstVideo]
	_, hashKept = application.state.MovieHashCache[firstVideo]
	_, embeddedKept = application.state.EmbeddedSubtitleCache[firstVideo]
	application.mu.RUnlock()
	if scanKept || hashKept || embeddedKept {
		t.Fatalf("removed root caches were retained: scan=%v hash=%v embedded=%v", scanKept, hashKept, embeddedKept)
	}
}

func TestDownloadRetentionTracksBoundedHistoryAndStaysInsideManagedDirectory(t *testing.T) {
	root := t.TempDir()
	application, err := Open(filepath.Join(root, "data"), stabilityTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	downloadsRoot := filepath.Join(root, "data", "downloads")
	records := make([]model.DownloadRecord, 0, maxDownloads+1)
	paths := make([]string, 0, maxDownloads+1)
	for index := 0; index <= maxDownloads; index++ {
		path := filepath.Join(downloadsRoot, randomHex(8)+".srt")
		if err := os.WriteFile(path, []byte("subtitle"), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
		records = append(records, model.DownloadRecord{ID: randomHex(8), SavedPath: path, CreatedAt: time.Now()})
	}
	outside := filepath.Join(root, "media-sidecar.srt")
	if err := os.WriteFile(outside, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	application.mu.Lock()
	application.state.Downloads = records
	trimState(&application.state)
	application.mu.Unlock()
	if err := application.pruneManagedDownloads(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(paths[maxDownloads]); !os.IsNotExist(err) {
		t.Fatalf("trimmed history file was not removed: %v", err)
	}
	for _, path := range paths[:maxDownloads] {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("retained history file was removed: %s: %v", path, err)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("retention escaped managed directory: %v", err)
	}
}

func TestScanStateBatchPersistsManyMutationsOnceAndFlushesOnCancellation(t *testing.T) {
	root := t.TempDir()
	dataRoot := filepath.Join(root, "data")
	application, err := Open(dataRoot, stabilityTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	baseline := application.stateSaveCount.Load()
	batch := &statePersistBatch{}
	ctx := context.WithValue(context.Background(), statePersistBatchKey{}, batch)
	for index := 0; index < 100; index++ {
		application.recordScanFailureForContext(ctx, filepath.Join("/media", randomHex(8)+".mkv"), "signature", "search", "failed", time.Now())
	}
	if got := application.stateSaveCount.Load(); got != baseline {
		t.Fatalf("batched mutations wrote state %d times before flush", got-baseline)
	}
	if err := application.flushStatePersistBatch(batch); err != nil {
		t.Fatal(err)
	}
	if got := application.stateSaveCount.Load(); got != baseline+1 {
		t.Fatalf("batch flush wrote state %d times, want 1", got-baseline)
	}
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(dataRoot, stabilityTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	if len(restarted.state.ScanRecords) != 100 {
		t.Fatalf("restart lost batched state: records=%d", len(restarted.state.ScanRecords))
	}
	if err := restarted.Close(); err != nil {
		t.Fatal(err)
	}

	cancelRoot := filepath.Join(root, "cancel-media")
	if err := os.MkdirAll(cancelRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	canceledApp, err := Open(filepath.Join(root, "cancel-data"), stabilityTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer canceledApp.Close()
	config := canceledApp.Configuration()
	config.Settings.MediaRoots = []string{cancelRoot}
	if err := canceledApp.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	beforeCancel := canceledApp.stateSaveCount.Load()
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := canceledApp.scanWithSummary(canceled, true); err == nil {
		t.Fatal("expected canceled scan")
	}
	if got := canceledApp.stateSaveCount.Load(); got != beforeCancel+1 {
		t.Fatalf("canceled scan flush count = %d, want 1", got-beforeCancel)
	}
}

func TestScanStateBatchRollsBackMemoryWhenPersistenceFails(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	application, err := Open(dataDir, stabilityTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	baseline := cloneState(application.state)
	batch := &statePersistBatch{original: &baseline}
	ctx := context.WithValue(context.Background(), statePersistBatchKey{}, batch)
	application.recordScanFailureForContext(ctx, "/media/Example.mkv", "signature", "search", "failed", time.Now())
	if reflect.DeepEqual(application.state, baseline) {
		t.Fatal("test mutation did not change in-memory state")
	}

	application.persistStateFn = func(model.State) error { return errors.New("simulated disk full") }
	if err := application.flushStatePersistBatch(batch); err == nil {
		t.Fatal("expected persistence failure")
	}
	if !reflect.DeepEqual(application.state, baseline) {
		t.Fatalf("failed batch left mutated in-memory state: got %#v, want %#v", application.state.ScanRecords, baseline.ScanRecords)
	}
	application.persistStateFn = nil
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(dataDir, stabilityTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if len(restarted.state.ScanRecords) != len(baseline.ScanRecords) || !reflect.DeepEqual(restarted.state.ScanRecords, baseline.ScanRecords) && len(baseline.ScanRecords) > 0 {
		t.Fatalf("failed batch changed persisted scan records: got %#v, want %#v", restarted.state.ScanRecords, baseline.ScanRecords)
	}
}

func TestDownloadHistoryUpdatesAreAtomicOnPersistenceFailure(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	application, err := Open(dataDir, stabilityTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	application.mu.Lock()
	application.state.FileRefs = []model.FileRef{{ID: 1, Provider: "provider"}}
	application.state.Downloads = []model.DownloadRecord{{ID: "download", FileID: 1, Name: "movie.srt"}}
	if err := application.persistLocked(); err != nil {
		application.mu.Unlock()
		t.Fatal(err)
	}
	baseline := cloneState(application.state)
	application.persistStateFn = func(model.State) error { return errors.New("simulated disk full") }
	application.mu.Unlock()

	if err := application.recordProcessedDownload(context.Background(), 1, "web", model.DownloadedFile{Name: "new.srt", Content: []byte("subtitle")}); err == nil {
		t.Fatal("expected download-history persistence failure")
	}
	if !reflect.DeepEqual(application.state.Downloads, baseline.Downloads) || !reflect.DeepEqual(application.state.FileRefs, baseline.FileRefs) {
		t.Fatal("failed download record update changed in-memory history")
	}
	if err := application.setLastDownloadPath(1, "/downloads/movie.srt", "/media/movie.mkv"); err == nil {
		t.Fatal("expected saved-path persistence failure")
	}
	if !reflect.DeepEqual(application.state.Downloads, baseline.Downloads) || !reflect.DeepEqual(application.state.FileRefs, baseline.FileRefs) {
		t.Fatal("failed saved-path update changed in-memory history")
	}
	application.persistStateFn = nil
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(dataDir, stabilityTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if len(restarted.state.Downloads) != len(baseline.Downloads) || len(restarted.state.Downloads) != 1 {
		t.Fatalf("failed download-history updates changed record count: got %d, want 1", len(restarted.state.Downloads))
	}
	if restarted.state.Downloads[0].ID != baseline.Downloads[0].ID ||
		restarted.state.Downloads[0].SavedPath != "" ||
		restarted.state.Downloads[0].VideoPath != "" {
		t.Fatalf("failed history update was persisted: %#v", restarted.state.Downloads[0])
	}
}

func TestSetMediaIgnoredRollsBackWhenPersistenceFails(t *testing.T) {
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	videoPath := filepath.Join(mediaRoot, "Movie.2025.mkv")
	if err := os.WriteFile(videoPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(root, "data")
	application, err := Open(dataDir, stabilityTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	config := application.Configuration()
	config.Settings.MediaRoots = []string{mediaRoot}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	baseline := cloneState(application.state)
	application.persistStateFn = func(model.State) error { return errors.New("simulated disk full") }
	if _, err := application.SetMediaIgnored(videoPath, true); err == nil {
		t.Fatal("expected ignored-media persistence failure")
	}
	if !reflect.DeepEqual(application.state.IgnoredMedia, baseline.IgnoredMedia) {
		t.Fatalf("failed ignore update changed in-memory state: got %#v, want %#v", application.state.IgnoredMedia, baseline.IgnoredMedia)
	}
	application.persistStateFn = nil
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(dataDir, stabilityTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if !reflect.DeepEqual(restarted.state.IgnoredMedia, baseline.IgnoredMedia) {
		t.Fatalf("failed ignore update changed persisted state: got %#v, want %#v", restarted.state.IgnoredMedia, baseline.IgnoredMedia)
	}
}

func TestRecordLocalUploadRollsBackWhenPersistenceFails(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	application, err := Open(dataDir, stabilityTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	baseline := cloneState(application.state)
	application.persistStateFn = func(model.State) error { return errors.New("simulated disk full") }
	if err := application.recordLocalUpload("Movie.zh.srt", "/media/Movie.zh.srt", "/media/Movie.mkv"); err == nil {
		t.Fatal("expected local upload history persistence failure")
	}
	if !reflect.DeepEqual(application.state.Downloads, baseline.Downloads) {
		t.Fatalf("failed local upload history update changed in-memory state: got %#v, want %#v", application.state.Downloads, baseline.Downloads)
	}
	application.persistStateFn = nil
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(dataDir, stabilityTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if !reflect.DeepEqual(restarted.state.Downloads, baseline.Downloads) {
		t.Fatalf("failed local upload history update changed persisted state: got %#v, want %#v", restarted.state.Downloads, baseline.Downloads)
	}
}

func TestAtomicWriteExclusiveNeverReplacesExistingTargets(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "subtitle.srt")
	const original = "existing subtitle"
	if err := os.WriteFile(target, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := atomicWriteExclusive(target, []byte("replacement"), 0o600); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected existing-target error, got %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Fatalf("existing target was replaced: %q", got)
	}
}

func TestAtomicWriteExclusiveAllowsOnlyOneConcurrentWriter(t *testing.T) {
	target := filepath.Join(t.TempDir(), "subtitle.srt")
	const writers = 16
	start := make(chan struct{})
	var wait sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	var unexpected []error
	for index := 0; index < writers; index++ {
		index := index
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			err := atomicWriteExclusive(target, []byte{byte(index + 1)}, 0o600)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				successes++
			} else if !errors.Is(err, os.ErrExist) {
				unexpected = append(unexpected, err)
			}
		}()
	}
	close(start)
	wait.Wait()
	if len(unexpected) > 0 {
		t.Fatalf("unexpected exclusive write errors: %v", unexpected)
	}
	if successes != 1 {
		t.Fatalf("successful concurrent writers = %d, want exactly 1", successes)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] == 0 {
		t.Fatalf("unexpected winner content: %v", got)
	}
}

func TestAtomicWriteExclusiveDoesNotFollowExistingSymlink(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(root, "outside.srt")
	link := filepath.Join(root, "link.srt")
	const original = "outside content"
	if err := os.WriteFile(outside, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := atomicWriteExclusive(link, []byte("replacement"), 0o600); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected symlink destination to be treated as existing, got %v", err)
	}
	got, err := os.ReadFile(outside)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Fatalf("symlink target was modified: %q", got)
	}
}

