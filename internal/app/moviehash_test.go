package app

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

func movieHashFixture(t *testing.T, directory, name string) string {
	t.Helper()
	content := make([]byte, 2*openSubtitlesHashChunkSize)
	for index := range content {
		content[index] = byte(index)
	}
	path := filepath.Join(directory, name)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCalculateOpenSubtitlesMovieHash(t *testing.T) {
	path := movieHashFixture(t, t.TempDir(), "Movie.mkv")
	movieHash, err := calculateOpenSubtitlesMovieHash(path)
	if err != nil {
		t.Fatal(err)
	}
	if movieHash != "a0601fdf9f610000" {
		t.Fatalf("MovieHash = %s, want a0601fdf9f610000", movieHash)
	}
}

func TestCalculateOpenSubtitlesMovieHashRejectsSmallAndUnreadableFiles(t *testing.T) {
	directory := t.TempDir()
	small := filepath.Join(directory, "small.mkv")
	if err := os.WriteFile(small, make([]byte, 1024), 0o644); err != nil {
		t.Fatal(err)
	}
	if movieHash, err := calculateOpenSubtitlesMovieHash(small); err == nil || movieHash != "" {
		t.Fatalf("small file was accepted: hash=%q err=%v", movieHash, err)
	}
	if movieHash, err := calculateOpenSubtitlesMovieHash(filepath.Join(directory, "missing.mkv")); err == nil || movieHash != "" {
		t.Fatalf("unreadable file was accepted: hash=%q err=%v", movieHash, err)
	}
}

func TestMovieHashCacheReuseAndInvalidation(t *testing.T) {
	dataRoot := t.TempDir()
	mediaRoot := t.TempDir()
	path := movieHashFixture(t, mediaRoot, "Movie.mkv")
	application, err := Open(dataRoot, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()

	first, err := application.movieHashForVideo(path)
	if err != nil {
		t.Fatal(err)
	}
	originalInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content[0]++
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, originalInfo.ModTime(), originalInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	cached, err := application.movieHashForVideo(path)
	if err != nil || cached != first {
		t.Fatalf("unchanged identity did not reuse cache: first=%s cached=%s err=%v", first, cached, err)
	}

	content = append(content, 1)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	sizeChanged, err := application.movieHashForVideo(path)
	if err != nil || sizeChanged == first {
		t.Fatalf("size change did not invalidate cache: first=%s changed=%s err=%v", first, sizeChanged, err)
	}

	content[0]++
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	changedTime := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(path, changedTime, changedTime); err != nil {
		t.Fatal(err)
	}
	mtimeChanged, err := application.movieHashForVideo(path)
	if err != nil || mtimeChanged == sizeChanged {
		t.Fatalf("mtime change did not invalidate cache: before=%s changed=%s err=%v", sizeChanged, mtimeChanged, err)
	}
}

func TestMovieHashCacheSurvivesRestart(t *testing.T) {
	dataRoot := t.TempDir()
	mediaRoot := t.TempDir()
	path := movieHashFixture(t, mediaRoot, "Movie.mkv")
	application, err := Open(dataRoot, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	first, err := application.movieHashForVideo(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content[8]++
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	direct, err := calculateOpenSubtitlesMovieHash(path)
	if err != nil || direct == first {
		t.Fatalf("fixture mutation did not change direct hash: first=%s direct=%s err=%v", first, direct, err)
	}

	restarted, err := Open(dataRoot, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	cached, err := restarted.movieHashForVideo(path)
	if err != nil || cached != first {
		t.Fatalf("persistent cache was not reused: first=%s cached=%s err=%v", first, cached, err)
	}
}

func TestPruneMediaStateRemovesStaleMovieHashes(t *testing.T) {
	application, err := Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	application.mu.Lock()
	application.state.MovieHashCache = map[string]model.MovieHashCacheEntry{
		"/media/active.mkv": {MovieHash: "active"},
		"/media/stale.mkv":  {MovieHash: "stale"},
	}
	application.mu.Unlock()
	application.pruneMediaState(map[string]string{"/media/active.mkv": "signature"})
	application.mu.RLock()
	defer application.mu.RUnlock()
	if _, exists := application.state.MovieHashCache["/media/stale.mkv"]; exists {
		t.Fatal("stale MovieHash cache entry was retained")
	}
	if application.state.MovieHashCache["/media/active.mkv"].MovieHash != "active" {
		t.Fatal("active MovieHash cache entry was removed")
	}
}

func TestMovieHashFailureDoesNotStopSearch(t *testing.T) {
	dataRoot := t.TempDir()
	mediaRoot := t.TempDir()
	path := filepath.Join(mediaRoot, "Small.Movie.mkv")
	if err := os.WriteFile(path, []byte("too small"), 0o644); err != nil {
		t.Fatal(err)
	}
	application, err := Open(dataRoot, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{mediaRoot}
	config.Providers.Removed = []string{"subhd", "assrt", "opensubtitles"}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}

	results, providerErrors, err := application.Search(context.Background(), model.SearchRequest{
		Query: "Small Movie", VideoPath: path,
	})
	if err != nil || len(results) != 0 || len(providerErrors) != 0 {
		t.Fatalf("MovieHash failure stopped fallback search: results=%v errors=%v err=%v", results, providerErrors, err)
	}
}

func TestManualMediaSearchRequestCarriesMovieHashContext(t *testing.T) {
	directory := t.TempDir()
	path := movieHashFixture(t, directory, "Movie.mkv")
	request := mediaSearchRequest(model.Settings{PreferredLanguages: []string{"zh-cn"}}, mediaIdentityInfo{title: "Movie"}, path)
	if request.VideoPath != path || request.MovieHash != "" || !bytes.Contains([]byte(request.Query), []byte("Movie")) {
		t.Fatalf("unexpected media search request: %+v", request)
	}
}
