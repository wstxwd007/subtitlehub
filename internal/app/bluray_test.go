package app

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/bluray"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

func testMPLS(items ...bluray.PlayItem) []byte {
	b := make([]byte, 50)
	copy(b, "MPLS0200")
	binary.BigEndian.PutUint32(b[8:12], 40)
	binary.BigEndian.PutUint16(b[46:48], uint16(len(items)))
	for _, v := range items {
		item := make([]byte, 36)
		binary.BigEndian.PutUint16(item[:2], 34)
		copy(item[2:7], v.ClipID)
		copy(item[7:11], "M2TS")
		binary.BigEndian.PutUint32(item[14:18], v.In)
		binary.BigEndian.PutUint32(item[18:22], v.Out)
		b = append(b, item...)
	}
	binary.BigEndian.PutUint32(b[40:44], uint32(len(b)-44))
	return b
}
func putDiscFile(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0644); err != nil {
		t.Fatal(err)
	}
}
func makeTestDisc(t *testing.T, root string, programs map[string][]bluray.PlayItem) string {
	t.Helper()
	disc := filepath.Join(root, "Movie (2026)", "BDMV")
	putDiscFile(t, filepath.Join(disc, "index.bdmv"), []byte("INDX0200"))
	for id, items := range programs {
		putDiscFile(t, filepath.Join(disc, "PLAYLIST", id+".mpls"), testMPLS(items...))
		for _, v := range items {
			putDiscFile(t, filepath.Join(disc, "STREAM", v.ClipID+".m2ts"), []byte("clip"))
		}
	}
	return disc
}
func testProgram(id string, seconds uint32) []bluray.PlayItem {
	return []bluray.PlayItem{{ClipID: id, Out: seconds * 45000}}
}
func openDiscApp(t *testing.T, root, data string) *App {
	t.Helper()
	a, e := Open(data, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { a.Close() })
	c := a.Configuration()
	c.Settings.MediaRoots = []string{root}
	c.Settings.DetectEmbeddedSubtitles = false
	if e = a.UpdateConfiguration(c); e != nil {
		t.Fatal(e)
	}
	return a
}
func discLibrary(t *testing.T, a *App) MediaLibrary {
	t.Helper()
	l, e := a.MediaLibrary(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	return l
}
func oneDisc(t *testing.T, a *App) MediaItem {
	t.Helper()
	l := discLibrary(t, a)
	if len(l.Items) != 1 || l.TotalVideos+l.IgnoredVideos != 1 {
		t.Fatalf("not one logical disc: %+v", l)
	}
	return l.Items[0]
}

func TestBlurayLogicalMovieMetadataSubtitlesAndRealAnchor(t *testing.T) {
	installFakeFFprobe(t)
	root := t.TempDir()
	disc := makeTestDisc(t, root, map[string][]bluray.PlayItem{"00100": {{ClipID: "00001", Out: 3600 * 45000}, {ClipID: "00002", In: 45000, Out: 3601 * 45000}}})
	movie := filepath.Dir(disc)
	putDiscFile(t, filepath.Join(movie, "movie.nfo"), []byte(`<movie><title>真实电影</title><originaltitle>Real Movie</originaltitle><year>2026</year><uniqueid type="imdb">tt1234567</uniqueid></movie>`))
	putDiscFile(t, filepath.Join(movie, "Movie (2026).zh-CN.srt"), []byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕\n"))
	putDiscFile(t, filepath.Join(movie, "Another Movie.zh-CN.srt"), []byte("other"))
	putDiscFile(t, filepath.Join(movie, "poster.jpg"), []byte("poster"))
	a := openDiscApp(t, root, t.TempDir())
	item := oneDisc(t, a)
	if item.Title != "真实电影" || item.IMDBID != "tt1234567" || item.Kind != "movie" || item.Source != "BluRay" || item.DurationSeconds != 7200 || len(item.ClipPaths) != 2 || item.SizeBytes != 8 || item.PlaylistSelectionStatus != "selected" {
		t.Fatalf("bad logical item: %+v", item)
	}
	if item.Path != filepath.Join(disc, "STREAM", "00001.m2ts") || !item.HasChineseSubtitle || len(item.Subtitles) != 1 || item.MovieHashEligible || item.PosterPath == "" {
		t.Fatalf("bad associations: %+v", item)
	}
	b, e := json.Marshal(item)
	if e != nil || strings.Contains(string(b), ":null") {
		t.Fatalf("nil array contract: %s %v", b, e)
	}
	request := mediaSearchRequest(a.Configuration().Settings, mediaIdentityFromItem(item), item.Path)
	if request.Query != "Real Movie 2026" {
		t.Fatalf("wrong request: %+v", request)
	}
}

func TestBlurayAmbiguityManualSelectionRestartAndInvalidation(t *testing.T) {
	installFakeFFprobe(t)
	root, data := t.TempDir(), t.TempDir()
	disc := makeTestDisc(t, root, map[string][]bluray.PlayItem{"00001": testProgram("00001", 7200), "00002": testProgram("00002", 7100)})
	a := openDiscApp(t, root, data)
	item := oneDisc(t, a)
	if item.PlaylistSelectionStatus != "ambiguous" {
		t.Fatal(item)
	}
	if _, e := a.DownloadBestForMedia(context.Background(), item.Path, false); e == nil || !strings.Contains(e.Error(), "选择主播放列表") {
		t.Fatalf("pending download accepted: %v", e)
	}
	if _, e := a.mediaSubtitlePath(item.Path, "zh-CN", "a.srt"); e == nil {
		t.Fatal("pending write accepted")
	}
	selected, e := a.SelectBlurayPlaylist(context.Background(), item.MediaID, "00002")
	if e != nil {
		t.Fatal(e)
	}
	if selected.Path == item.Path || selected.MediaID != item.MediaID || selected.ID != item.ID || selected.SelectedPlaylistID != "00002" || !selected.SelectionManual {
		t.Fatalf("unstable selection: %+v", selected)
	}
	if _, e := a.validateMediaVideoPath(item.Path); e == nil {
		t.Fatal("stale first anchor accepted")
	}
	if e = a.Close(); e != nil {
		t.Fatal(e)
	}
	b := openDiscApp(t, root, data)
	restored := oneDisc(t, b)
	if restored.SelectedPlaylistID != "00002" || !restored.SelectionManual {
		t.Fatalf("selection lost: %+v", restored)
	}
	putDiscFile(t, filepath.Join(disc, "STREAM", "00002.m2ts"), []byte("changed clip"))
	if _, e := b.mediaSubtitlePath(restored.Path, "zh-CN", "a.srt"); e == nil {
		t.Fatal("changed clip accepted before refresh")
	}
	invalid := oneDisc(t, b)
	if invalid.PlaylistSelectionStatus != "ambiguous" || !invalid.SelectionInvalidated || invalid.SelectedPlaylistID != "" {
		t.Fatalf("stale choice silently reused: %+v", invalid)
	}
	if _, e := b.SelectBlurayPlaylist(context.Background(), invalid.MediaID, "00001"); e != nil {
		t.Fatal(e)
	}
	if _, e := b.SelectBlurayPlaylist(context.Background(), invalid.MediaID, "../00"); e == nil {
		t.Fatal("traversal id accepted")
	}
	if _, e := b.SelectBlurayPlaylist(context.Background(), "other-disc", "00001"); e == nil {
		t.Fatal("other disc accepted")
	}
}

func TestBlurayMissingOrCorruptPlaylistsNeverBecomeClipMovies(t *testing.T) {
	for _, mode := range []string{"corrupt", "missing_playlist", "missing_reference", "invalid_index", "empty_stream", "missing_clpi", "corrupt_clpi"} {
		t.Run(mode, func(t *testing.T) {
			installFakeFFprobe(t)
			root := t.TempDir()
			disc := makeTestDisc(t, root, map[string][]bluray.PlayItem{"00001": testProgram("00001", 7200)})
			switch mode {
			case "corrupt":
				putDiscFile(t, filepath.Join(disc, "PLAYLIST", "00001.mpls"), []byte("bad"))
			case "missing_playlist":
				os.Remove(filepath.Join(disc, "PLAYLIST", "00001.mpls"))
			case "missing_reference":
				putDiscFile(t, filepath.Join(disc, "PLAYLIST", "00001.mpls"), testMPLS(testProgram("99999", 7200)...))
			case "invalid_index":
				putDiscFile(t, filepath.Join(disc, "index.bdmv"), []byte("bad"))
			case "empty_stream":
				os.Remove(filepath.Join(disc, "STREAM", "00001.m2ts"))
			case "corrupt_clpi":
				putDiscFile(t, filepath.Join(disc, "CLIPINF", "00001.clpi"), []byte("bad"))
			}
			a := openDiscApp(t, root, t.TempDir())
			l := discLibrary(t, a)
			if mode == "empty_stream" {
				if len(l.Items) != 0 {
					t.Fatal("invented anchor")
				}
				return
			}
			if len(l.Items) != 1 {
				t.Fatalf("clip fallback: %+v", l.Items)
			}
			want := "unavailable"
			if mode == "missing_clpi" {
				want = "selected"
			}
			if l.Items[0].PlaylistSelectionStatus != want {
				t.Fatalf("%+v", l.Items[0])
			}
		})
	}
}

func TestBluraySubtitleWriteUploadDeleteAndStableIgnore(t *testing.T) {
	installFakeFFprobe(t)
	root := t.TempDir()
	disc := makeTestDisc(t, root, map[string][]bluray.PlayItem{"00001": testProgram("00001", 7200)})
	a := openDiscApp(t, root, t.TempDir())
	item := oneDisc(t, a)
	result, e := a.saveDownloadedSubtitleForMedia(item.Path, 0, model.DownloadedFile{Name: "test.srt", Content: []byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕\n")}, false, "zh-CN")
	if e != nil {
		t.Fatal(e)
	}
	want := filepath.Join(filepath.Dir(disc), "Movie (2026).zh-CN.srt")
	if result.SavedPath != want {
		t.Fatalf("unsafe target: %s", result.SavedPath)
	}
	a.mediaMu.RLock()
	patched := cloneMediaItem(a.mediaIndex.Library.Items[0])
	a.mediaMu.RUnlock()
	if len(patched.Subtitles) != 1 || !patched.HasChineseSubtitle {
		t.Fatal("not patched immediately")
	}
	if _, e := a.saveDownloadedSubtitleForMedia(item.Path, 0, model.DownloadedFile{Name: "test.srt", Content: []byte("overwrite")}, false, "zh-CN"); e == nil {
		t.Fatal("overwrite guard bypassed")
	}
	paths, e := a.validSubtitleDeletePaths(item.Path, want)
	if e != nil || len(paths) != 1 {
		t.Fatalf("cannot delete indexed disc subtitle: %v %v", paths, e)
	}
	other := filepath.Join(filepath.Dir(disc), "Other.zh-CN.srt")
	putDiscFile(t, other, []byte("other"))
	if _, e := a.validSubtitleDeletePaths(item.Path, other); e == nil {
		t.Fatal("unassociated delete accepted")
	}
	deleted, e := a.DeleteMediaSubtitles([]SubtitleDeleteTarget{{VideoPath: item.Path, SubtitlePath: want}})
	if e != nil || deleted.Deleted != 1 {
		t.Fatalf("%+v %v", deleted, e)
	}
	upload, e := a.UploadSubtitles(context.Background(), item.Path, "video", "zh-CN", false, []MediaUploadFile{{Name: "upload.srt", Content: []byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕\n")}})
	if e != nil || upload.Uploaded != 1 || upload.Outcomes[0].SavedPath != want {
		t.Fatalf("%+v %v", upload, e)
	}
	if _, e := a.SetMediaIgnored(item.Path, true); e != nil {
		t.Fatal(e)
	}
	a.mu.RLock()
	rules := append([]model.IgnoredMediaRule{}, a.state.IgnoredMedia...)
	a.mu.RUnlock()
	if len(rules) != 1 || rules[0].Path != disc {
		t.Fatalf("ignore is not stable: %+v", rules)
	}
	if !oneDisc(t, a).Ignored {
		t.Fatal("disc not ignored")
	}
}

func TestBlurayRootBoundaryCaseAndSymlinks(t *testing.T) {
	installFakeFFprobe(t)
	root := t.TempDir()
	disc := makeTestDisc(t, root, map[string][]bluray.PlayItem{"00001": testProgram("00001", 7200)})
	// Direct BDMV roots must not consult the external NFO or write there.
	putDiscFile(t, filepath.Join(filepath.Dir(disc), "movie.nfo"), []byte("<movie><title>OUTSIDE</title></movie>"))
	a := openDiscApp(t, disc, t.TempDir())
	item := oneDisc(t, a)
	if item.Title == "OUTSIDE" || item.DirectoryPath != disc {
		t.Fatal(item)
	}
	target, e := a.mediaSubtitlePath(item.Path, "zh-CN", "a.srt")
	if e != nil || filepath.Dir(target) != disc {
		t.Fatalf("root escape: %s %v", target, e)
	}
	if e := os.Symlink(filepath.Join(filepath.Dir(disc), "movie.nfo"), filepath.Join(disc, "BDMV.zh-CN.srt")); e != nil {
		t.Fatal(e)
	}
	if _, e := a.mediaSubtitlePath(item.Path, "zh-CN", "a.srt"); e == nil {
		t.Fatal("symlink destination accepted")
	}
	root2 := t.TempDir()
	d2 := makeTestDisc(t, root2, map[string][]bluray.PlayItem{"00001": testProgram("00001", 7200)})
	if e := os.Rename(d2, filepath.Join(filepath.Dir(d2), "bdmv")); e != nil {
		t.Fatal(e)
	}
	d2 = filepath.Join(filepath.Dir(d2), "bdmv")
	if e := os.Rename(filepath.Join(d2, "PLAYLIST", "00001.mpls"), filepath.Join(d2, "PLAYLIST", "00001.MPLS")); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(filepath.Join(d2, "STREAM", "00001.m2ts"), filepath.Join(d2, "STREAM", "00001.M2TS")); e != nil {
		t.Fatal(e)
	}
	b := openDiscApp(t, root2, t.TempDir())
	if oneDisc(t, b).PlaylistSelectionStatus != "selected" {
		t.Fatal("case handling")
	}
	root3 := t.TempDir()
	d3 := makeTestDisc(t, root3, map[string][]bluray.PlayItem{"00001": testProgram("00001", 7200)})
	os.Remove(filepath.Join(d3, "STREAM", "00001.m2ts"))
	if e := os.Symlink(item.Path, filepath.Join(d3, "STREAM", "00001.m2ts")); e != nil {
		t.Fatal(e)
	}
	c := openDiscApp(t, root3, t.TempDir())
	if len(discLibrary(t, c).Items) != 0 {
		t.Fatal("followed outside symlink")
	}
}

func TestBlurayProbeCacheDimensionsPGSAndIncrementalSidecars(t *testing.T) {
	dir := t.TempDir()
	count := filepath.Join(dir, "calls")
	script := `#!/bin/sh
printf x >> "$SUBTITLEHUB_TEST_FFPROBE_COUNT"
for arg do path="$arg"; done
case "$path" in
*00002*) lang=und ;;
*) lang=zho ;;
esac
printf '{"streams":[{"index":0,"codec_type":"video","width":1920,"height":1080},{"index":2,"codec_type":"subtitle","codec_name":"hdmv_pgs_subtitle","tags":{"language":"%s"}}],"format":{"duration":"99999"}}' "$lang"
`
	putDiscFile(t, filepath.Join(dir, "ffprobe"), []byte(script))
	os.Chmod(filepath.Join(dir, "ffprobe"), 0755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SUBTITLEHUB_TEST_FFPROBE_COUNT", count)
	root := t.TempDir()
	disc := makeTestDisc(t, root, map[string][]bluray.PlayItem{"00001": {{ClipID: "00001", Out: 3600 * 45000}, {ClipID: "00002", Out: 3600 * 45000}}})
	a := openDiscApp(t, root, t.TempDir())
	c := a.Configuration()
	c.Settings.DetectEmbeddedSubtitles = true
	if e := a.UpdateConfiguration(c); e != nil {
		t.Fatal(e)
	}
	item := oneDisc(t, a)
	if item.Resolution != "1080p" || item.DurationSeconds != 7200 || item.HasEmbeddedChineseSubtitle || fakeFFprobeCalls(t, count) != 2 {
		t.Fatalf("unsafe probe semantics: %+v", item)
	}
	if embeddedStreamIsChinese("und", "") {
		t.Fatal("und fabricated Chinese")
	}
	for _, name := range []string{"movie.nfo", "Movie (2026).zh-CN.srt", "poster.jpg"} {
		putDiscFile(t, filepath.Join(filepath.Dir(disc), name), []byte("sidecar"))
		oneDisc(t, a)
	}
	if fakeFFprobeCalls(t, count) != 2 {
		t.Fatal("sidecar reprobed clips")
	}
	a.mu.RLock()
	cacheCount := len(a.state.EmbeddedSubtitleCache)
	a.mu.RUnlock()
	if cacheCount != 2 {
		t.Fatalf("clip cache pruned: %d", cacheCount)
	}
	// An unrelated extra has no bearing on selected probes.
	putDiscFile(t, filepath.Join(disc, "STREAM", "00099.m2ts"), []byte("extra"))
	oneDisc(t, a)
	if fakeFFprobeCalls(t, count) != 2 {
		t.Fatal("extra reprobed")
	}
	putDiscFile(t, filepath.Join(disc, "STREAM", "00002.m2ts"), []byte("changed"))
	oneDisc(t, a)
	if fakeFFprobeCalls(t, count) != 3 {
		t.Fatal("binary invalidation not precise")
	}
}

func TestBlurayUnavailableRootPreservesAndRemovedRootPrunes(t *testing.T) {
	installFakeFFprobe(t)
	parent := t.TempDir()
	root := filepath.Join(parent, "root")
	makeTestDisc(t, root, map[string][]bluray.PlayItem{"00001": testProgram("00001", 7200)})
	a := openDiscApp(t, root, t.TempDir())
	item := oneDisc(t, a)
	if e := os.Rename(root, root+"-offline"); e != nil {
		t.Fatal(e)
	}
	offline := oneDisc(t, a)
	if offline.MediaID != item.MediaID {
		t.Fatal("trusted disc lost while root offline")
	}
	c := a.Configuration()
	c.Settings.MediaRoots = []string{}
	if e := a.UpdateConfiguration(c); e != nil {
		t.Fatal(e)
	}
	l := discLibrary(t, a)
	if len(l.Items) != 0 {
		t.Fatal("removed root retained")
	}
	a.mu.RLock()
	n := len(a.state.EmbeddedSubtitleCache)
	a.mu.RUnlock()
	if n != 0 {
		t.Fatal("removed root clips retained")
	}
}

func TestBlurayStandaloneM2TSISOAndCancellation(t *testing.T) {
	installFakeFFprobe(t)
	root := t.TempDir()
	putDiscFile(t, filepath.Join(root, "Standalone.m2ts"), []byte("video"))
	putDiscFile(t, filepath.Join(root, "Image.iso"), []byte("iso"))
	a := openDiscApp(t, root, t.TempDir())
	l := discLibrary(t, a)
	if len(l.Items) != 2 {
		t.Fatalf("ordinary formats changed: %+v", l.Items)
	}
	for _, item := range l.Items {
		if item.ContainerKind == blurayKind {
			t.Fatal("guessed disc from extension")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := a.MediaLibrary(ctx); e == nil {
		t.Fatal("cancellation ignored")
	}
}

func TestBlurayV5RebuildKeepsOrdinaryPhysicalCaches(t *testing.T) {
	count := installFakeFFprobe(t)
	root, data := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "Movie.mkv")
	putDiscFile(t, path, []byte("video"))
	a := openDiscApp(t, root, data)
	oneDisc(t, a)
	a.mediaMu.RLock()
	old := a.mediaIndex
	a.mediaMu.RUnlock()
	old.Version = 5
	b, e := json.Marshal(old)
	if e != nil {
		t.Fatal(e)
	}
	a.Close()
	putDiscFile(t, filepath.Join(data, "cache", "media-index.json"), b)
	app := openDiscApp(t, root, data)
	oneDisc(t, app)
	if fakeFFprobeCalls(t, count) != 1 {
		t.Fatal("index upgrade reprobed ordinary video")
	}
	if mediaIndexVersion != 6 || mediaIdentityVersion != 3 || model.StateVersion != 12 {
		t.Fatal("version contract")
	}
}

func TestTaskEvidenceMergeSnapshotsAndLegacyUnknown(t *testing.T) {
	a := openDiscApp(t, t.TempDir(), t.TempDir())
	candidate := model.SearchResult{MatchGrade: model.MatchGradeA, ReleaseFitLevel: "conflict", Score: 80, MatchGradeReasons: []string{"exact ID"}, IdentityFit: model.IdentityFitEvidence{IMDB: "exact"}, ReleaseFit: model.ReleaseFitEvidence{Source: "conflict"}}
	task := model.Task{ID: "evidence", Status: model.TaskStatusFailed, Category: "download", Target: "a", FinishedAt: time.Now()}
	applyTaskEvidence(&task, candidate)
	groups := map[string]string{}
	a.addOrMergeScanFailure(context.Background(), groups, "same", task)
	a.addOrMergeScanFailure(context.Background(), groups, "same", model.Task{ID: "none", Target: "b", FinishedAt: time.Now()})
	tasks := a.Tasks()
	var got model.Task
	for _, v := range tasks {
		if v.ID == "evidence" {
			got = v
		}
	}
	if got.MatchGrade != model.MatchGradeA || got.IdentityFit.IMDB != "exact" || got.ReleaseFit.Source != "conflict" || len(got.MatchGradeReasons) != 1 || got.Occurrences != 2 || got.Category != "download" {
		t.Fatalf("evidence lost: %+v", got)
	}
	copy := cloneTasks([]model.Task{got})
	copy[0].MatchGradeReasons[0] = "changed"
	if got.MatchGradeReasons[0] == "changed" {
		t.Fatal("shared evidence array")
	}
	legacy := model.Task{Score: 99}
	applyTaskEvidence(&legacy, model.SearchResult{})
	if legacy.MatchGrade != "" {
		t.Fatal("fabricated legacy grade")
	}
	a.addTask(model.Task{ID: "manual"})
	a.finishTask("manual", model.TaskStatusFailed, "failed", "", 0, candidate)
	for _, v := range a.Tasks() {
		if v.ID == "manual" && v.IdentityFit.IMDB != "exact" {
			t.Fatal("failure lost evidence")
		}
	}
}

func TestBlurayActionsRespectChangedRootsWithoutWaitingForRefresh(t *testing.T) {
	installFakeFFprobe(t)
	root := t.TempDir()
	disc := makeTestDisc(t, root, map[string][]bluray.PlayItem{"00001": testProgram("00001", 7200)})
	a := openDiscApp(t, root, t.TempDir())
	item := oneDisc(t, a)
	c := a.Configuration()
	c.Settings.MediaRoots = []string{disc}
	if err := a.UpdateConfiguration(c); err != nil {
		t.Fatal(err)
	}
	if _, err := a.mediaSubtitlePath(item.Path, "zh-CN", "a.srt"); err == nil {
		t.Fatal("stale index allowed write outside changed roots")
	}
	refreshed := oneDisc(t, a)
	target, err := a.mediaSubtitlePath(refreshed.Path, "zh-CN", "a.srt")
	if err != nil || filepath.Dir(target) != disc {
		t.Fatalf("%s %v", target, err)
	}
}

func TestBlurayDuplicateProgramsOverlappingRootsAndSelectionRemoval(t *testing.T) {
	installFakeFFprobe(t)
	root := t.TempDir()
	disc := makeTestDisc(t, root, map[string][]bluray.PlayItem{"00001": testProgram("00001", 7200), "00002": testProgram("00001", 7200), "00003": testProgram("00003", 30)})
	a := openDiscApp(t, root, t.TempDir())
	c := a.Configuration()
	c.Settings.MediaRoots = []string{root, disc}
	if err := a.UpdateConfiguration(c); err != nil {
		t.Fatal(err)
	}
	item := oneDisc(t, a)
	if item.PlaylistSelectionStatus != "selected" || item.SelectedPlaylistID != "00001" {
		t.Fatal("equivalent playlists became ambiguous", item)
	}
	item, err := a.SelectBlurayPlaylist(context.Background(), item.MediaID, "00002")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(disc, "PLAYLIST", "00002.mpls")); err != nil {
		t.Fatal(err)
	}
	item = oneDisc(t, a)
	if item.PlaylistSelectionStatus != "ambiguous" || !item.SelectionInvalidated {
		t.Fatal("deleted manual choice silently replaced", item)
	}
	// A newly added list must be indexed before an API can select its ID.
	putDiscFile(t, filepath.Join(disc, "PLAYLIST", "00004.mpls"), testMPLS(testProgram("00001", 200)...))
	if _, err := a.SelectBlurayPlaylist(context.Background(), item.MediaID, "00004"); err == nil {
		t.Fatal("unindexed playlist accepted")
	}
}
