package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

func TestSubtitlePathForVideo(t *testing.T) {
	path := subtitlePathForVideo("/media/Breaking.Bad.S05E14.mkv", "zh-CN", "download.ass")
	if path != "/media/Breaking.Bad.S05E14.zh-CN.ass" {
		t.Fatalf("unexpected path: %s", path)
	}
}

func TestHasChineseSubtitleByContent(t *testing.T) {
	directory := t.TempDir()
	video := filepath.Join(directory, "Movie.mkv")
	if err := os.WriteFile(video, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "Movie.srt"), []byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕测试\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasChineseSubtitle(video) {
		t.Fatal("expected Chinese subtitle to be detected")
	}
}

func TestHasChineseSubtitleByUTF16Content(t *testing.T) {
	directory := t.TempDir()
	video := filepath.Join(directory, "Movie.mkv")
	if err := os.WriteFile(video, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	var encoded bytes.Buffer
	encoded.Write([]byte{0xff, 0xfe})
	for _, value := range utf16.Encode([]rune("1\n00:00:01,000 --> 00:00:02,000\n这是中文字幕测试\n")) {
		if err := binary.Write(&encoded, binary.LittleEndian, value); err != nil {
			t.Fatal(err)
		}
	}
	subtitlePath := filepath.Join(directory, "Movie.srt")
	if err := os.WriteFile(subtitlePath, encoded.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasChineseSubtitle(video) {
		t.Fatal("expected UTF-16 Chinese subtitle to be detected")
	}
	info, err := os.Stat(subtitlePath)
	if err != nil {
		t.Fatal(err)
	}
	detected := inspectSubtitle(subtitlePath, info)
	if detected.Detection != "字幕内容（UTF-16）" || detected.Language != "zh" {
		t.Fatalf("unexpected detection detail: %+v", detected)
	}
}

func TestStateMigrationKeepsCurrentDataAndNormalizesTaskShape(t *testing.T) {
	message := `upstream returned HTTP 503: <!DOCTYPE html><title>Error 503 - OpenSubtitles.com</title>`
	migrated := migrateState(model.State{Version: model.StateVersion, Tasks: []model.Task{{
		Target: "/media/Movie.mkv", Message: message,
	}}, Counters: model.Counters{ScannedVideos: 26360, MatchedSubtitles: 348, Failed: 24229}})
	if migrated.Version != model.StateVersion {
		t.Fatalf("state version = %d, want %d", migrated.Version, model.StateVersion)
	}
	if len(migrated.Tasks) != 1 || migrated.Tasks[0].Message != message || migrated.Tasks[0].Occurrences != 1 ||
		len(migrated.Tasks[0].Targets) != 1 || migrated.Tasks[0].Targets[0] != "/media/Movie.mkv" {
		t.Fatalf("current task data was not preserved and normalized: %+v", migrated.Tasks)
	}
	if migrated.Settings.AutoDownloadChinese || migrated.Settings.AutoDownloadSeries {
		t.Fatal("new automatic-download categories must remain opt-in")
	}
	if migrated.Counters.ScannedVideos != 26360 || migrated.Counters.MatchedSubtitles != 348 || migrated.Counters.Failed != 24229 {
		t.Fatalf("supported state counters changed during migration: %+v", migrated.Counters)
	}
	if len(migrated.Settings.MediaRoots) != 0 {
		t.Fatalf("broad /media default must not be migrated as a scan root: %+v", migrated.Settings.MediaRoots)
	}
}

func TestStateMigrationSnapshotsProviderIdentity(t *testing.T) {
	state := model.State{
		Version: model.StateVersion,
		Providers: model.ProviderSettings{Custom: []model.CustomProviderSettings{{
			ID: "custom-subhd", Name: "SubHD 国内入口", Type: "subhd", Enabled: true,
		}}},
		FileRefs:  []model.FileRef{{Provider: "custom-subhd"}},
		Tasks:     []model.Task{{Provider: "custom-subhd"}},
		Downloads: []model.DownloadRecord{{Provider: "custom-subhd"}},
	}
	migrated := migrateState(state)
	if migrated.FileRefs[0].ProviderNameSnapshot != "SubHD 国内入口" || migrated.FileRefs[0].ProviderType != "subhd" ||
		migrated.Tasks[0].ProviderNameSnapshot != "SubHD 国内入口" ||
		migrated.Downloads[0].ProviderNameSnapshot != "SubHD 国内入口" {
		t.Fatalf("provider identity snapshots were not migrated: %+v %+v %+v", migrated.FileRefs, migrated.Tasks, migrated.Downloads)
	}
	// A later display-name change must not rewrite historical snapshots.
	migrated.Providers.Custom[0].Name = "新名称"
	again := migrateState(migrated)
	if again.Tasks[0].ProviderNameSnapshot != "SubHD 国内入口" {
		t.Fatalf("historical provider name changed after rename: %+v", again.Tasks[0])
	}
}

func TestLatestScanTaskFilterMatchesFailureOccurrences(t *testing.T) {
	application, err := Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	application.mu.Lock()
	application.state.Counters = model.Counters{ScanID: "scan-current", Failed: 3}
	application.state.Tasks = []model.Task{
		{ID: "a", Status: "failed", ScanID: "scan-current", Occurrences: 2},
		{ID: "b", Status: "failed", ScanID: "scan-current", Occurrences: 1},
		{ID: "old", Status: "failed", ScanID: "scan-old", Occurrences: 7},
		{ID: "ok", Status: "success", ScanID: "scan-current", Occurrences: 1},
	}
	application.mu.Unlock()
	tasks := application.TasksFiltered("failed", "latest-scan")
	occurrences := 0
	for _, task := range tasks {
		occurrences += max(1, task.Occurrences)
	}
	if len(tasks) != 2 || occurrences != int(application.VersionedOverview("test").Counters.Failed) {
		t.Fatalf("overview/task failure scope mismatch: tasks=%+v occurrences=%d", tasks, occurrences)
	}
}

func TestEmptyTaskAndDownloadCollectionsAreNonNil(t *testing.T) {
	application, err := Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	if tasks := application.Tasks(); tasks == nil || len(tasks) != 0 {
		t.Fatalf("empty tasks = %#v, want non-nil empty slice", tasks)
	}
	if downloads := application.Downloads(); downloads == nil || len(downloads) != 0 {
		t.Fatalf("empty downloads = %#v, want non-nil empty slice", downloads)
	}
	if recent := application.VersionedOverview("test").RecentTasks; recent == nil || len(recent) != 0 {
		t.Fatalf("empty recent tasks = %#v, want non-nil empty slice", recent)
	}
}

func TestAddTaskNormalizesCurrentWrites(t *testing.T) {
	application, err := Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	application.addTask(model.Task{ID: "task-current", Target: "/media/Movie.mkv"})
	tasks := application.Tasks()
	if len(tasks) != 1 || tasks[0].Occurrences != 1 || len(tasks[0].Targets) != 1 || tasks[0].Targets[0] != tasks[0].Target {
		t.Fatalf("task write was not normalized: %+v", tasks)
	}
}

func TestAppCloseCancelsRuntimeWaitsAndIsIdempotent(t *testing.T) {
	application, err := Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	application.Start(context.Background())
	application.mu.RLock()
	done := application.runCtx.Done()
	application.mu.RUnlock()
	closed := make(chan error, 1)
	go func() { closed <- application.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not cancel and wait for background work")
	}
	select {
	case <-done:
	default:
		t.Fatal("application runtime context was not canceled")
	}
	if err := application.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
}

func TestTaskAndDownloadHistorySurvivesRestart(t *testing.T) {
	dataRoot := t.TempDir()
	application, err := Open(dataRoot, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	application.addTask(model.Task{ID: "task-1", Type: "scan", Status: "success", Message: "完成", StartedAt: time.Now()})
	application.mu.Lock()
	application.state.Downloads = []model.DownloadRecord{{ID: "download-1", Name: "movie.zh-CN.srt", CreatedAt: time.Now()}}
	err = application.persistLocked()
	application.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}

	restarted, err := Open(dataRoot, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if tasks := restarted.Tasks(); len(tasks) != 1 || tasks[0].ID != "task-1" {
		t.Fatalf("task history was not restored: %+v", tasks)
	}
	if downloads := restarted.Downloads(); len(downloads) != 1 || downloads[0].ID != "download-1" {
		t.Fatalf("download history was not restored: %+v", downloads)
	}
}

func TestCustomProviderDisplayNameValidationIsIndependentFromID(t *testing.T) {
	valid := []model.CustomProviderSettings{{
		ID: "custom-123", Name: "我的 ASSRT 备用源", Type: "assrt", BaseURL: "https://api.assrt.net",
	}}
	if err := validateCustomProviders(valid); err != nil {
		t.Fatal(err)
	}
	valid[0].Name = ""
	if err := validateCustomProviders(valid); err == nil || !strings.Contains(err.Error(), "显示名称") {
		t.Fatalf("empty display name was accepted: %v", err)
	}
	valid[0].Name = strings.Repeat("名", 41)
	if err := validateCustomProviders(valid); err == nil {
		t.Fatal("display name longer than 40 characters was accepted")
	}
}

func TestMediaLibraryListsExistingSubtitles(t *testing.T) {
	dataDirectory := t.TempDir()
	mediaRoot := filepath.Join(dataDirectory, "media")
	if err := os.MkdirAll(filepath.Join(mediaRoot, "TV"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		filepath.Join(mediaRoot, "Avatar.2009.mkv"):                   nil,
		filepath.Join(mediaRoot, "Avatar.2009.en.srt"):                []byte("1\n00:00:01,000 --> 00:00:02,000\nEnglish subtitle\n"),
		filepath.Join(mediaRoot, "TV", "Show.S01E02.1080p.mkv"):       nil,
		filepath.Join(mediaRoot, "TV", "Show.S01E02.1080p.zh-CN.ass"): []byte("Dialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,中文字幕测试\n"),
		filepath.Join(mediaRoot, "Missing.mp4"):                       nil,
	}
	for path, content := range files {
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	application, err := Open(filepath.Join(dataDirectory, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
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
	if err != nil {
		t.Fatal(err)
	}
	if library.TotalVideos != 3 || len(library.Items) != 3 {
		t.Fatalf("unexpected media count: total=%d items=%d", library.TotalVideos, len(library.Items))
	}
	if library.WithSubtitle != 2 || library.WithChineseSubtitle != 1 || library.MissingChinese != 2 {
		t.Fatalf("unexpected subtitle counters: %+v", library)
	}
	var show MediaItem
	for _, item := range library.Items {
		if item.ID == "" || item.MediaID == "" {
			t.Fatalf("media item is missing stable identifiers: %+v", item)
		}
		if item.Name == "Show.S01E02.1080p.mkv" {
			show = item
		}
	}
	if !show.HasChineseSubtitle || len(show.Subtitles) != 1 || show.Subtitles[0].Language != "zh-CN" {
		t.Fatalf("unexpected show subtitles: %+v", show)
	}
	outside := filepath.Join(dataDirectory, "outside.mkv")
	if err := os.WriteFile(outside, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := application.validateMediaVideoPath(outside); err == nil {
		t.Fatal("expected path outside configured media root to be rejected")
	}
}

func TestMediaLibraryMissingChineseAcceptsExternalOrEmbeddedCoverage(t *testing.T) {
	library := MediaLibrary{Items: []MediaItem{
		{Path: "missing.mkv"},
		{Path: "external.mkv", HasSubtitle: true, HasChineseSubtitle: true},
		{Path: "embedded.mkv", HasEmbeddedSubtitle: true, HasEmbeddedChineseSubtitle: true},
		{Path: "both.mkv", HasSubtitle: true, HasChineseSubtitle: true, HasEmbeddedSubtitle: true, HasEmbeddedChineseSubtitle: true},
		{Path: "ignored.mkv", Ignored: true},
	}}
	recountMediaLibrary(&library)
	if library.TotalVideos != 4 || library.WithChineseSubtitle != 2 || library.WithEmbeddedChinese != 2 || library.MissingChinese != 1 || library.IgnoredVideos != 1 {
		t.Fatalf("unexpected unified Chinese subtitle counters: %+v", library)
	}
}

func TestIgnoringSeriesAppliesToEveryEpisodeAndExcludesScanStatistics(t *testing.T) {
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media")
	season := filepath.Join(mediaRoot, "电视剧", "Example Show", "Season 01")
	if err := os.MkdirAll(season, 0o755); err != nil {
		t.Fatal(err)
	}
	episodeOne := filepath.Join(season, "Example.Show.S01E01.mkv")
	episodeTwo := filepath.Join(season, "Example.Show.S01E02.mkv")
	for _, path := range []string{episodeOne, episodeTwo} {
		if err := os.WriteFile(path, nil, 0o644); err != nil {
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
	result, err := application.SetMediaIgnored(episodeOne, true)
	if err != nil || result.Scope != "series" || !result.Ignored {
		t.Fatalf("series ignore failed: result=%+v err=%v", result, err)
	}
	library, err := application.MediaLibrary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if library.TotalVideos != 0 || library.IgnoredVideos != 2 || library.Roots[0].VideoCount != 0 || len(library.Items) != 2 {
		t.Fatalf("ignored series counters mismatch: %+v", library)
	}
	seriesMediaID := ""
	seenVideoIDs := make(map[string]struct{}, len(library.Items))
	for _, item := range library.Items {
		if !item.Ignored || item.IgnoreScope != "series" {
			t.Fatalf("episode did not inherit series ignore: %+v", item)
		}
		if item.ID == "" || item.MediaID == "" {
			t.Fatalf("episode is missing stable identifiers: %+v", item)
		}
		if _, duplicate := seenVideoIDs[item.ID]; duplicate {
			t.Fatalf("episode video identifier is not unique: %s", item.ID)
		}
		seenVideoIDs[item.ID] = struct{}{}
		if seriesMediaID == "" {
			seriesMediaID = item.MediaID
		} else if item.MediaID != seriesMediaID {
			t.Fatalf("episodes in one series use different media identifiers: %q != %q", item.MediaID, seriesMediaID)
		}
	}
	if _, err := application.scan(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if counters := application.VersionedOverview("test").Counters; counters.ScannedVideos != 0 || counters.Failed != 0 {
		t.Fatalf("ignored series entered scan counters: %+v", counters)
	}
	if _, err := application.SetMediaIgnored(episodeTwo, false); err != nil {
		t.Fatal(err)
	}
	library, err = application.MediaLibrary(context.Background())
	if err != nil || library.TotalVideos != 2 || library.IgnoredVideos != 0 {
		t.Fatalf("series restore failed: library=%+v err=%v", library, err)
	}
}

func TestStableMediaEntityIDIsDeterministicAndKindScoped(t *testing.T) {
	path := filepath.Join("media", "Movie (2025)", "Movie.2025.mkv")
	first := stableMediaEntityID("movie", path)
	if first == "" || first != stableMediaEntityID("movie", path) {
		t.Fatalf("stable identifier changed for the same entity: %q", first)
	}
	if first == stableMediaEntityID("video", path) {
		t.Fatalf("entity kind was not included in the stable identifier: %q", first)
	}
}

func TestDiscMediaUsesLogicalMovieDirectory(t *testing.T) {
	dataRoot := t.TempDir()
	mediaRoot := filepath.Join(dataRoot, "media")
	movieDirectory := filepath.Join(mediaRoot, "外语电影", "疯狂海盗团2 (2025)")
	streamDirectory := filepath.Join(movieDirectory, "BDMV", "STREAM")
	if err := os.MkdirAll(streamDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	videoPath := filepath.Join(streamDirectory, "00000.m2ts")
	if err := os.WriteFile(videoPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	application, err := Open(filepath.Join(dataRoot, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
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
	if err != nil {
		t.Fatal(err)
	}
	if len(library.Items) != 1 {
		t.Fatalf("indexed items = %d, want 1", len(library.Items))
	}
	item := library.Items[0]
	if item.DirectoryPath != movieDirectory {
		t.Fatalf("disc directory = %q, want logical movie directory %q", item.DirectoryPath, movieDirectory)
	}
	if item.Directory != filepath.Join("外语电影", "疯狂海盗团2 (2025)") {
		t.Fatalf("disc relative directory = %q", item.Directory)
	}
	if item.Path != videoPath {
		t.Fatalf("video path changed while collapsing browser directory: %q", item.Path)
	}
	if got := logicalMediaDirectory(mediaRoot, filepath.Join(movieDirectory, "VIDEO_TS", "VTS_01_1.VOB")); got != movieDirectory {
		t.Fatalf("DVD directory = %q, want %q", got, movieDirectory)
	}
}

func TestMediaIndexV5RejectsV4SourceFamilies(t *testing.T) {
	dataRoot := t.TempDir()
	cacheDirectory := filepath.Join(dataRoot, "cache")
	if err := os.MkdirAll(cacheDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := mediaIndexSnapshot{
		Version: 4,
		Library: MediaLibrary{
			IndexReady: true,
			Items: []MediaItem{{
				Path:          "/media/电影/影片/BDMV/STREAM/00000.m2ts",
				DirectoryPath: "/media/电影/影片/BDMV/STREAM",
			}},
		},
	}
	payload, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDirectory, "media-index.json"), payload, 0o644); err != nil {
		t.Fatal(err)
	}

	application := &App{dataDir: dataRoot, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	application.loadMediaIndex()
	if application.mediaIndex.Version != 0 || application.mediaIndex.Library.IndexReady || len(application.mediaIndex.Library.Items) != 0 {
		t.Fatalf("legacy media entities were reused: %+v", application.mediaIndex)
	}
}

func TestMediaIndexChangeSummaryDoesNotDependOnBackgroundProgress(t *testing.T) {
	added, updated, reused, removed := mediaIndexChangeSummary(
		map[string]string{"same": "1", "changed": "1", "removed": "1"},
		map[string]string{"same": "1", "changed": "2", "added": "1"},
	)
	if added != 1 || updated != 1 || reused != 1 || removed != 1 {
		t.Fatalf("change summary = %d/%d/%d/%d, want 1/1/1/1", added, updated, reused, removed)
	}
}

func TestIncrementalMediaIndexKeepsEmptySubtitleCollectionAsArray(t *testing.T) {
	dataRoot := t.TempDir()
	mediaRoot := filepath.Join(dataRoot, "media")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	videoPath := filepath.Join(mediaRoot, "No.Subtitles.2025.2160p.WEB-DL.mkv")
	if err := os.WriteFile(videoPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	application, err := Open(filepath.Join(dataRoot, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{mediaRoot}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}

	first, err := application.MediaLibrary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second, err := application.MediaLibrary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for scan, library := range []MediaLibrary{first, second} {
		if len(library.Items) != 1 || library.Items[0].Subtitles == nil {
			t.Fatalf("scan %d subtitles = %#v, want non-nil empty slice", scan+1, library.Items)
		}
		if library.Items[0].Resolution != "2160p" || library.Items[0].Source != "webdl" {
			t.Fatalf("scan %d release metadata = resolution %q source %q, want 2160p/webdl", scan+1, library.Items[0].Resolution, library.Items[0].Source)
		}
		payload, marshalErr := json.Marshal(library.Items[0])
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		if bytes.Contains(payload, []byte(`"subtitles":null`)) || !bytes.Contains(payload, []byte(`"subtitles":[]`)) {
			t.Fatalf("scan %d media JSON = %s, want subtitles:[]", scan+1, payload)
		}
	}
}

func TestLegacyVideoFormatsEnterIndexAndRMVBSurvivesReuseRestart(t *testing.T) {
	root := t.TempDir()
	dataRoot := filepath.Join(root, "data")
	mediaRoot := filepath.Join(root, "media")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	rmvbPath := filepath.Join(mediaRoot, "Classic.Movie.2004.RMVB")
	files := map[string][]byte{
		rmvbPath: nil,
		filepath.Join(mediaRoot, "Classic.Movie.2004.zh-CN.srt"): []byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕测试\n"),
		filepath.Join(mediaRoot, "Legacy.Rm"):                    nil,
		filepath.Join(mediaRoot, "Archive.MPG"):                  nil,
		filepath.Join(mediaRoot, "Feature.mPeG"):                 nil,
		filepath.Join(mediaRoot, "VIDEO_TS.VOB"):                 nil,
	}
	for path, content := range files {
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	application, err := Open(dataRoot, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	config := application.Configuration()
	config.Settings.MediaRoots = []string{mediaRoot}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}

	first, err := application.MediaLibrary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	application.mediaMu.Lock()
	for index := range application.mediaIndex.Library.Items {
		if application.mediaIndex.Library.Items[index].Path == rmvbPath {
			application.mediaIndex.Library.Items[index].MetadataSource = "reuse-marker"
		}
	}
	application.mediaMu.Unlock()
	second, err := application.MediaLibrary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first.TotalVideos != 4 || second.TotalVideos != 4 {
		t.Fatalf("legacy format count = %d/%d, want 4 (.vob must remain excluded)", first.TotalVideos, second.TotalVideos)
	}
	var rmvb MediaItem
	for _, item := range second.Items {
		if item.Path == rmvbPath {
			rmvb = item
			break
		}
	}
	if rmvb.Path == "" || len(rmvb.Subtitles) != 1 || !rmvb.HasChineseSubtitle || !rmvb.Subtitles[0].Chinese {
		t.Fatalf("RMVB sidecar association failed: %+v", rmvb)
	}
	if rmvb.MetadataSource != "reuse-marker" {
		t.Fatalf("unchanged RMVB was rebuilt instead of incrementally reused: %+v", rmvb)
	}
	if _, err := application.validateMediaVideoPath(rmvbPath); err != nil {
		t.Fatalf("RMVB operation anchor was rejected: %v", err)
	}
	identity := mediaIdentityWithNFO(mediaRoot, rmvbPath, filepath.Base(rmvbPath))
	request := mediaSearchRequest(application.Configuration().Settings, identity, rmvbPath)
	if request.Query == "" || !strings.Contains(strings.ToLower(request.Query), "classic") {
		t.Fatalf("RMVB search request was not generated from the media entity: %+v", request)
	}
	if signature := application.mediaIndex.Signatures[rmvbPath]; signature == "" {
		t.Fatal("incremental index did not retain the RMVB signature")
	}
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}

	restarted, err := Open(dataRoot, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	cached := restarted.CachedMediaLibrary()
	if !cached.IndexReady || cached.TotalVideos != 4 {
		t.Fatalf("restarted v5 media index lost legacy formats: %+v", cached)
	}
	upload, err := restarted.UploadSubtitles(context.Background(), rmvbPath, "video", "zh-CN", false, []MediaUploadFile{{
		Name: "replacement.ass", Content: []byte("[Events]\nDialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,中文字幕测试\n"),
	}})
	if err != nil || upload.Uploaded != 1 {
		t.Fatalf("RMVB upload operation failed: result=%+v err=%v", upload, err)
	}
	ignored, err := restarted.SetMediaIgnored(rmvbPath, true)
	if err != nil || !ignored.Ignored {
		t.Fatalf("RMVB ignore operation failed: result=%+v err=%v", ignored, err)
	}
}

func TestLegacyVideoExtensionRecognitionIsCaseInsensitive(t *testing.T) {
	for _, name := range []string{"Movie.rmvb", "Movie.RMVB", "Movie.Rm", "Movie.MPG", "Movie.mPeG"} {
		if !isVideoFile(name) {
			t.Fatalf("legacy video format was not recognized: %s", name)
		}
	}
	if isVideoFile("VIDEO_TS.VOB") {
		t.Fatal("VOB must not be indexed as independent videos before DVD logical-title support exists")
	}
}

func TestBatchUploadRecordsPartialTaskWithStructuredSummary(t *testing.T) {
	root := t.TempDir()
	dataRoot := filepath.Join(root, "data")
	season := filepath.Join(root, "media", "电视剧", "Example Show", "Season 01")
	if err := os.MkdirAll(season, 0o755); err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(season, "Example.Show.S01E01.mkv")
	for _, path := range []string{selected, filepath.Join(season, "Example.Show.S01E02.mkv")} {
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	application, err := Open(dataRoot, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{filepath.Join(root, "media")}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	if _, err := application.MediaLibrary(context.Background()); err != nil {
		t.Fatal(err)
	}
	result, err := application.UploadSubtitles(context.Background(), selected, "series", "zh-CN", false, []MediaUploadFile{
		{Name: "Example.Show.S01E01.srt", Content: []byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕\n")},
		{Name: "No.Episode.Marker.srt", Content: []byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕\n")},
	})
	if err != nil || result.Uploaded != 1 || result.Unmatched != 1 {
		t.Fatalf("unexpected partial upload result: %+v err=%v", result, err)
	}
	tasks := application.Tasks()
	if len(tasks) == 0 || tasks[0].Type != model.TaskTypeUpload || tasks[0].Status != model.TaskStatusPartial || tasks[0].Summary == nil {
		t.Fatalf("partial upload task was not recorded correctly: %+v", tasks)
	}
	if tasks[0].Summary.Uploaded != 1 || tasks[0].Summary.Unmatched != 1 || tasks[0].Summary.Failed != 0 {
		t.Fatalf("partial upload summary is incorrect: %+v", tasks[0].Summary)
	}
}

func TestSubtitleInventoryDeletesOnlySelectedAssociatedSubtitle(t *testing.T) {
	dataRoot := t.TempDir()
	mediaRoot := filepath.Join(dataRoot, "media")
	movieDirectory := filepath.Join(mediaRoot, "Movie (2025)")
	if err := os.MkdirAll(movieDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	videoPath := filepath.Join(movieDirectory, "Movie.2025.mkv")
	lowScorePath := filepath.Join(movieDirectory, "Movie.2025.zh-CN.srt")
	unknownPath := filepath.Join(movieDirectory, "Movie.2025.en.srt")
	for path, content := range map[string][]byte{
		videoPath:    nil,
		lowScorePath: []byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕\n"),
		unknownPath:  []byte("1\n00:00:01,000 --> 00:00:02,000\nEnglish\n"),
	} {
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	application, err := Open(filepath.Join(dataRoot, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{mediaRoot}
	config.Settings.MinimumScore = 70
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	if _, err := application.MediaLibrary(context.Background()); err != nil {
		t.Fatal(err)
	}
	application.mu.Lock()
	application.state.Downloads = []model.DownloadRecord{{
		ID: "download-low", Provider: "assrt", ProviderNameSnapshot: "ASSRT 射手网",
		ProviderType: "assrt", Name: filepath.Base(lowScorePath), SavedPath: lowScorePath,
		VideoPath: videoPath, Score: 42, Client: "scan", CreatedAt: time.Now(),
	}}
	if err := application.persistLocked(); err != nil {
		application.mu.Unlock()
		t.Fatal(err)
	}
	application.mu.Unlock()

	inventory := application.SubtitleInventory()
	if inventory.Total != 2 || inventory.Managed != 1 || inventory.LowScore != 1 || inventory.UnknownScore != 1 {
		t.Fatalf("unexpected subtitle inventory counters: %+v", inventory)
	}
	var lowScore SubtitleInventoryItem
	for _, item := range inventory.Items {
		if item.SubtitlePath == lowScorePath {
			lowScore = item
		}
	}
	if !lowScore.ScoreKnown || lowScore.Score != 42 || !lowScore.CanDelete || lowScore.Source != "download" {
		t.Fatalf("downloaded subtitle metadata was not linked: %+v", lowScore)
	}

	result, err := application.DeleteMediaSubtitles([]SubtitleDeleteTarget{{
		VideoPath: videoPath, SubtitlePath: lowScorePath,
	}})
	if err != nil || result.Deleted != 1 || result.Failed != 0 {
		t.Fatalf("delete result=%+v err=%v", result, err)
	}
	if _, err := os.Stat(lowScorePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("selected subtitle still exists: %v", err)
	}
	if _, err := os.Stat(unknownPath); err != nil {
		t.Fatalf("unselected subtitle was removed: %v", err)
	}
	after := application.SubtitleInventory()
	if after.Total != 1 || after.Items[0].SubtitlePath != unknownPath || after.LowScore != 0 {
		t.Fatalf("inventory was not patched after deletion: %+v", after)
	}
	application.mu.RLock()
	deletedAt := application.state.Downloads[0].DeletedAt
	application.mu.RUnlock()
	if deletedAt.IsZero() {
		t.Fatal("download history was not marked as deleted")
	}
}

func TestSubtitleDeleteRejectsMismatchedVideoAssociation(t *testing.T) {
	dataRoot := t.TempDir()
	mediaRoot := filepath.Join(dataRoot, "media")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	firstVideo := filepath.Join(mediaRoot, "First.mkv")
	secondVideo := filepath.Join(mediaRoot, "Second.mkv")
	firstSubtitle := filepath.Join(mediaRoot, "First.zh-CN.srt")
	for _, path := range []string{firstVideo, secondVideo, firstSubtitle} {
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	application, err := Open(filepath.Join(dataRoot, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{mediaRoot}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	if _, err := application.MediaLibrary(context.Background()); err != nil {
		t.Fatal(err)
	}
	result, err := application.DeleteMediaSubtitles([]SubtitleDeleteTarget{{
		VideoPath: secondVideo, SubtitlePath: firstSubtitle,
	}})
	if err != nil || result.Deleted != 0 || result.Failed != 1 {
		t.Fatalf("mismatched delete result=%+v err=%v", result, err)
	}
	if _, err := os.Stat(firstSubtitle); err != nil {
		t.Fatalf("mismatched subtitle was removed: %v", err)
	}
}

func TestBuiltInProvidersCanBeRemovedAndStayRemoved(t *testing.T) {
	dataRoot := t.TempDir()
	application, err := Open(dataRoot, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	config := application.Configuration()
	config.Providers.SubHD.Enabled = true
	config.Providers.ASSRT.Enabled = true
	config.Providers.OpenSubtitles.Enabled = true
	config.Providers.ASSRT.Token = "secret-token"
	config.Providers.OpenSubtitles.APIKey = "secret-api-key"
	config.Providers.OpenSubtitles.Password = "secret-password"
	config.Providers.SubHD.Cookie = "secret-cookie"
	config.Providers.Removed = []string{"subhd", "assrt", "opensubtitles", "assrt", "unknown"}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	if names := application.ProviderNames(); len(names) != 0 {
		t.Fatalf("removed providers still active: %+v", names)
	}
	stored := application.Configuration().Providers
	if len(stored.Removed) != 3 || len(stored.SearchOrder) != 0 || len(stored.DownloadOrder) != 0 {
		t.Fatalf("removed provider settings were not normalized: %+v", stored)
	}
	if stored.ASSRT.Token != "" || stored.OpenSubtitles.APIKey != "" || stored.OpenSubtitles.Password != "" || stored.SubHD.Cookie != "" {
		t.Fatalf("deleted provider credentials were retained: %+v", stored)
	}
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}

	restarted, err := Open(dataRoot, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if names := restarted.ProviderNames(); len(names) != 0 {
		t.Fatalf("removed providers returned after restart: %+v", names)
	}
}

func TestScanCountersUpdateInMemoryAndResetAfterRestart(t *testing.T) {
	root := t.TempDir()
	dataRoot := filepath.Join(root, "data")
	application, err := Open(dataRoot, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	progress := scanProgress{startedAt: time.Now(), scanned: 17, matched: 8, downloaded: 6, failed: 2, skipped: 1}
	if err := application.publishScanProgress(progress, true, false); err != nil {
		t.Fatal(err)
	}
	counters := application.VersionedOverview("test").Counters
	if counters.ScannedVideos != 17 || counters.MatchedSubtitles != 8 || counters.Downloaded != 6 || counters.Failed != 2 {
		t.Fatalf("live counters were not published: %+v", counters)
	}
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(dataRoot, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if counters = restarted.VersionedOverview("test").Counters; counters.ScannedVideos != 0 || counters.MatchedSubtitles != 0 || counters.Downloaded != 0 || counters.Failed != 0 {
		t.Fatalf("scan counters survived process restart: %+v", counters)
	}
}

func TestProviderWideScanFailureIsReportedOnlyOnce(t *testing.T) {
	reported := make(map[string]bool)
	attempts := []candidateAttempt{{Provider: "opensubtitles", Message: "HTTP 503", ProviderWide: true}}
	if !shouldRecordCandidateFailure(attempts, reported) {
		t.Fatal("first provider-wide failure should be recorded")
	}
	if shouldRecordCandidateFailure(attempts, reported) {
		t.Fatal("repeated provider-wide failure should be suppressed")
	}
	if !shouldRecordCandidateFailure([]candidateAttempt{{Provider: "assrt", Message: "文件损坏"}}, reported) {
		t.Fatal("file-specific failure should remain visible")
	}
}

func TestDirectoryPolicyKeepsManualDownloadsAvailable(t *testing.T) {
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media")
	foreignDirectory := filepath.Join(mediaRoot, "外语电影")
	chineseDirectory := filepath.Join(mediaRoot, "华语电影")
	tvDirectory := filepath.Join(mediaRoot, "电视剧", "Example Show", "Season 01")
	animeDirectory := filepath.Join(mediaRoot, "动漫", "Example Anime")
	for _, directory := range []string{foreignDirectory, chineseDirectory, tvDirectory, animeDirectory} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	foreignChineseName := filepath.Join(foreignDirectory, "这个杀手不太冷.1994.mkv")
	chineseEnglishName := filepath.Join(chineseDirectory, "The.Wandering.Earth.2023.mkv")
	tvEpisode := filepath.Join(tvDirectory, "Example.Show.S01E01.mkv")
	animeEpisode := filepath.Join(animeDirectory, "Example.Anime.-.01.mkv")
	for _, path := range []string{foreignChineseName, chineseEnglishName, tvEpisode, animeEpisode} {
		if err := os.WriteFile(path, nil, 0o644); err != nil {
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
	config.Settings.MinimumMatchGrade = model.MatchGradeC
	config.Providers.ASSRT.Enabled = false
	config.Providers.OpenSubtitles.Enabled = false
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}

	library, err := application.MediaLibrary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if library.TotalVideos != 4 || library.MissingChinese != 4 || library.ManualOnlyVideos != 3 || library.AutoEligibleVideos != 1 ||
		library.AutoEligibleVideos+library.ManualOnlyVideos != library.TotalVideos {
		t.Fatalf("unexpected directory-policy counters: %+v", library)
	}
	items := make(map[string]MediaItem, len(library.Items))
	for _, item := range library.Items {
		items[item.Path] = item
	}
	if items[foreignChineseName].ManualOnly || items[foreignChineseName].Category != "movie" {
		t.Fatalf("Chinese filename in foreign movie directory was misclassified: %+v", items[foreignChineseName])
	}
	if !items[chineseEnglishName].ManualOnly || items[chineseEnglishName].Category != "chinese_movie" {
		t.Fatalf("Chinese movie directory policy was not applied: %+v", items[chineseEnglishName])
	}
	if !items[tvEpisode].ManualOnly || items[tvEpisode].Category != "tv" || !items[animeEpisode].ManualOnly || items[animeEpisode].Category != "anime" {
		t.Fatalf("series directory policy was not applied: tv=%+v anime=%+v", items[tvEpisode], items[animeEpisode])
	}
	upload, err := application.UploadSubtitles(context.Background(), chineseEnglishName, "video", "zh-CN", false, []MediaUploadFile{{
		Name:    "The.Wandering.Earth.2023.zh-CN.srt",
		Content: []byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕测试\n"),
	}})
	if err != nil || upload.Uploaded != 1 {
		t.Fatalf("manual upload in a manual-only directory failed: result=%+v err=%v", upload, err)
	}
	summary, err := application.scan(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary, "实际处理 1") || !strings.Contains(summary, "仅手动 3") {
		t.Fatalf("unexpected scan summary: %s", summary)
	}
}

func TestNFOEnrichesMovieAndEpisodeIdentity(t *testing.T) {
	root := t.TempDir()
	movieDirectory := filepath.Join(root, "外语电影", "Blade Runner 2049 (2017)")
	seasonDirectory := filepath.Join(root, "电视剧", "The Last of Us", "Season 01")
	for _, directory := range []string{movieDirectory, seasonDirectory} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	moviePath := filepath.Join(movieDirectory, "银翼杀手2049.mkv")
	episodePath := filepath.Join(seasonDirectory, "Long.Long.Time.mkv")
	for _, path := range []string{moviePath, episodePath} {
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	movieNFO := `<movie><title>银翼杀手 2049</title><originaltitle>Blade Runner 2049</originaltitle><year>2017</year><uniqueid type="imdb">tt1856101</uniqueid><uniqueid type="tmdb">335984</uniqueid></movie>`
	if err := os.WriteFile(strings.TrimSuffix(moviePath, filepath.Ext(moviePath))+".nfo", []byte(movieNFO), 0o644); err != nil {
		t.Fatal(err)
	}
	tvShowNFO := `<tvshow><title>最后生还者</title><originaltitle>The Last of Us</originaltitle><year>2023</year><uniqueid type="tmdb">100088</uniqueid></tvshow>`
	if err := os.WriteFile(filepath.Join(filepath.Dir(seasonDirectory), "tvshow.nfo"), []byte(tvShowNFO), 0o644); err != nil {
		t.Fatal(err)
	}
	episodeNFO := `<episodedetails><title>Long, Long Time</title><showtitle>最后生还者</showtitle><season>1</season><episode>3</episode><uniqueid type="imdb">tt14500888</uniqueid></episodedetails>`
	if err := os.WriteFile(strings.TrimSuffix(episodePath, filepath.Ext(episodePath))+".nfo", []byte(episodeNFO), 0o644); err != nil {
		t.Fatal(err)
	}

	movie := mediaIdentityWithNFO(root, moviePath, filepath.Base(moviePath))
	if movie.title != "银翼杀手 2049" || movie.originalTitle != "Blade Runner 2049" || movie.year != 2017 || movie.imdbID != "tt1856101" || movie.tmdbID != "335984" {
		t.Fatalf("unexpected movie NFO identity: %+v", movie)
	}
	movieRequest := mediaSearchRequest(model.Settings{PreferredLanguages: []string{"zh-cn"}}, movie, moviePath)
	if !strings.HasPrefix(movieRequest.Query, "Blade Runner 2049") || movieRequest.IMDBID != "tt1856101" || movieRequest.TMDBID != "335984" || movieRequest.VideoPath != moviePath {
		t.Fatalf("NFO IDs were not forwarded to search: %+v", movieRequest)
	}
	episode := mediaIdentityWithNFO(root, episodePath, filepath.Base(episodePath))
	if episode.kind != "episode" || episode.seriesTitle != "最后生还者" || episode.originalTitle != "The Last of Us" || episode.season != 1 || episode.episode != 3 || episode.imdbID != "tt14500888" || episode.tmdbID != "100088" || episode.seriesTMDBID != "100088" || episode.episodeIMDBID != "tt14500888" {
		t.Fatalf("unexpected episode NFO identity: %+v", episode)
	}
	episodeRequest := mediaSearchRequest(model.Settings{PreferredLanguages: []string{"zh-cn"}}, episode, episodePath)
	if episodeRequest.Query != "The Last of Us S01E03" || episodeRequest.VideoPath != episodePath ||
		episodeRequest.MediaKind != "episode" || episodeRequest.SeriesTMDBID != "100088" || episodeRequest.EpisodeIMDBID != "tt14500888" {
		t.Fatalf("episode NFO search query = %q", episodeRequest.Query)
	}
}

func TestEpisodeNFOIdentityLevels(t *testing.T) {
	tests := []struct {
		name                     string
		seriesIMDB, seriesTMDB   string
		episodeIMDB, episodeTMDB string
	}{
		{name: "series and episode", seriesIMDB: "tt1000001", seriesTMDB: "1001", episodeIMDB: "tt2000002", episodeTMDB: "2002"},
		{name: "series only", seriesIMDB: "tt1000001", seriesTMDB: "1001"},
		{name: "episode only", episodeIMDB: "tt2000002", episodeTMDB: "2002"},
		{name: "neither"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			seriesDirectory := filepath.Join(root, "Show")
			seasonDirectory := filepath.Join(seriesDirectory, "Season 01")
			if err := os.MkdirAll(seasonDirectory, 0o755); err != nil {
				t.Fatal(err)
			}
			videoPath := filepath.Join(seasonDirectory, "Show.S01E02.mkv")
			seriesNFO := fmt.Sprintf(`<tvshow><title>Show</title><uniqueid type="imdb">%s</uniqueid><uniqueid type="tmdb">%s</uniqueid></tvshow>`, test.seriesIMDB, test.seriesTMDB)
			episodeNFO := fmt.Sprintf(`<episodedetails><showtitle>Show</showtitle><season>1</season><episode>2</episode><uniqueid type="imdb">%s</uniqueid><uniqueid type="tmdb">%s</uniqueid></episodedetails>`, test.episodeIMDB, test.episodeTMDB)
			if err := os.WriteFile(filepath.Join(seriesDirectory, "tvshow.nfo"), []byte(seriesNFO), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(strings.TrimSuffix(videoPath, filepath.Ext(videoPath))+".nfo", []byte(episodeNFO), 0o644); err != nil {
				t.Fatal(err)
			}
			identity := mediaIdentityWithNFO(root, videoPath, filepath.Base(videoPath))
			if identity.seriesIMDBID != test.seriesIMDB || identity.seriesTMDBID != test.seriesTMDB ||
				identity.episodeIMDBID != test.episodeIMDB || identity.episodeTMDBID != test.episodeTMDB {
				t.Fatalf("identity levels collapsed: %+v", identity)
			}
			request := mediaSearchRequest(model.Settings{}, identity, videoPath)
			if request.SeriesIMDBID != test.seriesIMDB || request.SeriesTMDBID != test.seriesTMDB ||
				request.EpisodeIMDBID != test.episodeIMDB || request.EpisodeTMDBID != test.episodeTMDB {
				t.Fatalf("request lost identity levels: %+v", request)
			}
		})
	}
}

func TestMediaIdentityGroupsSeriesAcrossSeasonDirectories(t *testing.T) {
	root := t.TempDir()
	seriesRoot := filepath.Join(root, "Series")
	seasonOne := filepath.Join(seriesRoot, "Season 01")
	seasonTwo := filepath.Join(seriesRoot, "第2季")
	for _, directory := range []string{seasonOne, seasonTwo} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	first := mediaIdentity(root, filepath.Join(seasonOne, "Show.S01E02.1080p.mkv"), "Show.S01E02.1080p.mkv")
	second := mediaIdentity(root, filepath.Join(seasonTwo, "Show - 03 [1080p].mkv"), "Show - 03 [1080p].mkv")
	if first.kind != "episode" || second.kind != "episode" || first.seriesKey != second.seriesKey {
		t.Fatalf("episodes were not grouped: first=%+v second=%+v", first, second)
	}
	if first.season != 1 || first.episode != 2 || second.season != 2 || second.episode != 3 {
		t.Fatalf("unexpected season/episode parsing: first=%+v second=%+v", first, second)
	}
	if first.directory != "Series" || second.directory != "Series" {
		t.Fatalf("unexpected directory grouping: first=%q second=%q", first.directory, second.directory)
	}
}

func TestScanUsesOnlyExplicitRootsAndDoesNotAccumulateCounters(t *testing.T) {
	root := t.TempDir()
	configured := filepath.Join(root, "media", "configured")
	unconfigured := filepath.Join(root, "media", "unconfigured")
	for _, directory := range []string{configured, unconfigured} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(configured, "Wanted.Movie.2025.mkv"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unconfigured, "Must.Not.Be.Scanned.2025.mkv"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	application, err := Open(filepath.Join(root, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	if len(config.Settings.MediaRoots) != 0 {
		t.Fatalf("fresh installs must wait for explicit roots: %+v", config.Settings.MediaRoots)
	}
	if _, err := application.StartScan(context.Background(), false); err == nil {
		t.Fatal("scan without explicit media roots should fail")
	}
	config.Settings.MediaRoots = []string{configured}
	config.Providers.ASSRT.Enabled = false
	config.Providers.OpenSubtitles.Enabled = false
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	if _, err := application.scan(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	firstCounters := application.VersionedOverview("test").Counters
	if firstCounters.ScannedVideos != 1 || firstCounters.Failed != 1 {
		t.Fatalf("first run scanned outside the configured root: %+v", firstCounters)
	}
	if _, err := application.scan(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	secondCounters := application.VersionedOverview("test").Counters
	if secondCounters.ScannedVideos != 0 || secondCounters.Failed != 0 {
		t.Fatalf("unchanged automatic retry was not deferred: %+v", secondCounters)
	}
	if _, err := application.scan(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	manualCounters := application.VersionedOverview("test").Counters
	if manualCounters.ScannedVideos != 1 || manualCounters.Failed != 1 {
		t.Fatalf("manual scan must bypass automatic retry delay: %+v", manualCounters)
	}
	config = application.Configuration()
	config.Settings.MediaRoots = []string{"/media"}
	if err := application.UpdateConfiguration(config); err == nil {
		t.Fatal("/media root must be rejected as a scan target")
	}
}

func TestMediaLibraryReadsNASToolsNFOAndLocalArtwork(t *testing.T) {
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media")
	movieDirectory := filepath.Join(mediaRoot, "电影", "Arrival (2016)")
	if err := os.MkdirAll(movieDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	videoPath := filepath.Join(movieDirectory, "Arrival.2016.mkv")
	posterPath := filepath.Join(movieDirectory, "poster.jpg")
	if err := os.WriteFile(videoPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(posterPath, []byte("local-poster"), 0o644); err != nil {
		t.Fatal(err)
	}
	nfo := `<movie><title>降临</title><originaltitle>Arrival</originaltitle><year>2016</year><plot>语言学家尝试与外星访客沟通。</plot><tagline>为什么他们来到这里？</tagline><genre>科幻 / 剧情</genre><rating>7.9</rating><runtime>116</runtime><premiered>2016-11-11</premiered></movie>`
	if err := os.WriteFile(filepath.Join(movieDirectory, "movie.nfo"), []byte(nfo), 0o644); err != nil {
		t.Fatal(err)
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
	if err != nil {
		t.Fatal(err)
	}
	if len(library.Items) != 1 {
		t.Fatalf("unexpected media library: %+v", library)
	}
	item := library.Items[0]
	if item.Title != "降临" || item.OriginalTitle != "Arrival" || item.Overview == "" || item.Tagline == "" || item.Rating != 7.9 || item.Runtime != 116 || len(item.Genres) != 2 || item.PosterPath != posterPath {
		t.Fatalf("NASTools metadata/artwork was not loaded: %+v", item)
	}
	if resolved, err := application.ValidateMediaImagePath(posterPath); err != nil || resolved != posterPath {
		t.Fatalf("poster validation failed: path=%q err=%v", resolved, err)
	}
	listing, err := application.BrowseDirectories(mediaRoot)
	if err != nil || len(listing.Entries) != 1 || listing.Entries[0].Name != "电影" {
		t.Fatalf("directory browser did not list the configured mount: listing=%+v err=%v", listing, err)
	}
	if _, err := application.BrowseDirectories(root); err == nil {
		t.Fatal("directory browser escaped its allowed roots")
	}
}

func TestSeriesSubtitleUploadExpandsZIPAndUpdatesCachedLibrary(t *testing.T) {
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media", "电视剧", "Example Show", "Season 01")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	firstVideo := filepath.Join(mediaRoot, "Example.Show.S01E01.1080p.mkv")
	secondVideo := filepath.Join(mediaRoot, "Example.Show.S01E02.1080p.mkv")
	for _, path := range []string{firstVideo, secondVideo} {
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	application, err := Open(filepath.Join(root, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{filepath.Join(root, "media", "电视剧")}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	if _, err := application.MediaLibrary(context.Background()); err != nil {
		t.Fatal(err)
	}

	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, name := range []string{"Example.Show.S01E01.zh.srt", "Example.Show.S01E02.zh.srt"} {
		entry, createErr := writer.Create(name)
		if createErr != nil {
			t.Fatal(createErr)
		}
		if _, writeErr := entry.Write([]byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕测试\n")); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	result, err := application.UploadSubtitles(context.Background(), firstVideo, "series", "zh-CN", false, []MediaUploadFile{{
		Name: "Example.Show.S01.zip", Content: archive.Bytes(),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Uploaded != 2 || result.Failed != 0 || result.Unmatched != 0 {
		t.Fatalf("unexpected upload result: %+v", result)
	}
	for _, videoPath := range []string{firstVideo, secondVideo} {
		subtitlePath := strings.TrimSuffix(videoPath, filepath.Ext(videoPath)) + ".zh-CN.srt"
		if content, readErr := os.ReadFile(subtitlePath); readErr != nil || !bytes.Contains(content, []byte("中文字幕")) {
			t.Fatalf("uploaded subtitle unavailable: path=%s content=%q err=%v", subtitlePath, content, readErr)
		}
	}
	library := application.CachedMediaLibrary()
	withChinese := 0
	for _, item := range library.Items {
		if item.HasChineseSubtitle {
			withChinese++
		}
	}
	if withChinese != 2 || library.WithChineseSubtitle != 2 || library.MissingChinese != 0 {
		t.Fatalf("cached library was not patched after upload: %+v", library)
	}
}


type cancelAfterFileContext struct {
	context.Context
	path string
}

func (c *cancelAfterFileContext) Err() error {
	if _, err := os.Stat(c.path); err == nil {
		return context.Canceled
	}
	return nil
}

func TestSubtitleLanguageTagCannotEscapeMediaRootAndFailedWritesPreserveTargets(t *testing.T) {
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	videoPath := filepath.Join(mediaRoot, "Movie.mkv")
	if err := os.WriteFile(videoPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	application, err := Open(filepath.Join(root, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()

	config := application.Configuration()
	config.Settings.MediaRoots = []string{mediaRoot}
	config.Settings.SubtitleLanguageTag = "en_US"
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	if got := application.Configuration().Settings.SubtitleLanguageTag; got != "en_US" {
		t.Fatalf("safe custom language tag was not preserved: %q", got)
	}
	customPath, err := application.mediaSubtitlePath(videoPath, "en_US", "Movie.srt")
	if err != nil || !pathWithinRoot(mediaRoot, customPath) {
		t.Fatalf("safe custom language tag produced an invalid media path: path=%q err=%v", customPath, err)
	}

	config = application.Configuration()
	config.Settings.SubtitleLanguageTag = "../../outside"
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	if got := application.Configuration().Settings.SubtitleLanguageTag; got != "zh-CN" {
		t.Fatalf("unsafe configured language tag was not normalized: %q", got)
	}
	if _, err := application.mediaSubtitlePath(videoPath, "../../outside", "Movie.srt"); err == nil {
		t.Fatal("unsafe language tag was accepted by mediaSubtitlePath")
	}
	if _, err := application.writeMediaSubtitle(videoPath, "../../outside", "Movie.srt", []byte("subtitle"), true); err == nil {
		t.Fatal("unsafe language tag was accepted by subtitle writer")
	}
	outsidePath := filepath.Join(root, "outside.srt")
	if _, err := os.Stat(outsidePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unsafe language tag created a path outside media root: %v", err)
	}

	target := subtitlePathForVideo(videoPath, "zh-CN", "Movie.srt")
	oldContent := []byte("old subtitle")
	if err := os.WriteFile(target, oldContent, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := application.writeMediaSubtitle(videoPath, "zh-CN", "Movie.srt", []byte("replacement"), false); err == nil {
		t.Fatal("existing subtitle was overwritten without force")
	}
	if got, err := os.ReadFile(target); err != nil || !bytes.Equal(got, oldContent) {
		t.Fatalf("existing subtitle changed after rejected write: content=%q err=%v", got, err)
	}

	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := application.writeMediaSubtitle(videoPath, "zh-CN", "Movie.srt", []byte("replacement"), true); err == nil {
		t.Fatal("write over a directory unexpectedly succeeded")
	}
	if info, err := os.Lstat(target); err != nil || !info.IsDir() {
		t.Fatalf("failed atomic write damaged the existing target: info=%v err=%v", info, err)
	}
	entries, err := os.ReadDir(mediaRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".subtitlehub-") {
			t.Fatalf("failed atomic write left a temporary file behind: %s", entry.Name())
		}
	}
}

func TestSeriesUploadStopsAfterContextCancellationAndRecordsPartialResult(t *testing.T) {
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media", "电视剧", "Example Show", "Season 01")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	firstVideo := filepath.Join(mediaRoot, "Example.Show.S01E01.mkv")
	secondVideo := filepath.Join(mediaRoot, "Example.Show.S01E02.mkv")
	for _, path := range []string{firstVideo, secondVideo} {
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	application, err := Open(filepath.Join(root, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{filepath.Join(root, "media")}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	if _, err := application.MediaLibrary(context.Background()); err != nil {
		t.Fatal(err)
	}

	firstSubtitle := subtitlePathForVideo(firstVideo, "zh-CN", "Example.Show.S01E01.srt")
	secondSubtitle := subtitlePathForVideo(secondVideo, "zh-CN", "Example.Show.S01E02.srt")
	ctx := &cancelAfterFileContext{Context: context.Background(), path: firstSubtitle}
	result, err := application.UploadSubtitles(ctx, firstVideo, "series", "zh-CN", false, []MediaUploadFile{
		{Name: "Example.Show.S01E01.srt", Content: []byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕\n")},
		{Name: "Example.Show.S01E02.srt", Content: []byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕\n")},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation after first upload, got result=%+v err=%v", result, err)
	}
	if result.Uploaded != 1 || len(result.Outcomes) != 1 {
		t.Fatalf("canceled upload did not preserve its completed outcome: %+v", result)
	}
	if _, err := os.Stat(firstSubtitle); err != nil {
		t.Fatalf("first completed subtitle was not saved: %v", err)
	}
	if _, err := os.Stat(secondSubtitle); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("upload continued after cancellation: %v", err)
	}
	tasks := application.Tasks()
	if len(tasks) == 0 || tasks[0].Status != model.TaskStatusPartial || !strings.Contains(tasks[0].Message, "已取消") {
		t.Fatalf("partial canceled upload was not recorded accurately: %+v", tasks)
	}
}
