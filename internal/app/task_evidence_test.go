package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/bluray"
	"github.com/wstxwd007/subtitlehub/internal/model"
	"github.com/wstxwd007/subtitlehub/internal/providers"
)

func TestTaskEvidenceAcrossRealSearchDownloadAndWriteFailures(t *testing.T) {
	for _, mode := range []string{"below_grade", "release_conflict", "download_failed", "timeline_reject", "exists", "write_failed", "manual_failed", "manual_success", "partial_provider", "no_candidates", "media_below_grade", "media_release_conflict", "media_download_failed", "media_timeline_reject", "media_exists", "media_write_failed", "media_no_candidates"} {
		t.Run(mode, func(t *testing.T) {
			scenario := mode
			mode = strings.TrimPrefix(mode, "media_")
			deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			ctx := providers.WithoutProviderWaitForTest(deadline)
			installFakeFFprobe(t)
			root := t.TempDir()
			path := filepath.Join(root, "Movie.2026.1080p.BluRay.mkv")
			if mode == "release_conflict" {
				path = filepath.Join(root, "Movie.2026.1080p.WEB-DL.mkv")
			}
			putDiscFile(t, path, []byte("video"))
			destination := subtitlePathForVideo(path, "zh-CN", "Movie.srt")
			var detailCalls, failingProviderCalls atomic.Int32
			var upstream *httptest.Server
			upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/v1/sub/search":
					if mode == "no_candidates" {
						fmt.Fprint(w, `{"status":0,"sub":{"subs":[]}}`)
					} else {
						fmt.Fprint(w, `{"status":0,"sub":{"subs":[{"id":123,"native_name":"Movie","videoname":"Movie.2026.1080p.BluRay","subtype":"srt","lang":{"desc":"简体"}}]}}`)
					}
				case "/v1/sub/detail":
					detailCalls.Add(1)
					if mode == "download_failed" || mode == "manual_failed" {
						w.WriteHeader(500)
						fmt.Fprint(w, `{"error":"temporary failure"}`)
					} else {
						fmt.Fprintf(w, `{"status":0,"sub":{"subs":[{"id":123,"filename":"Movie.srt","url":%q}]}}`, upstream.URL+"/file")
					}
				case "/file":
					if mode == "exists" {
						os.WriteFile(destination, []byte("existing"), 0644)
					}
					if mode == "write_failed" {
						os.Mkdir(destination, 0755)
					}
					w.Header().Set("Content-Type", "application/x-subrip")
					w.Header().Set("Content-Disposition", `attachment; filename="Movie.srt"`)
					if mode == "timeline_reject" {
						fmt.Fprint(w, "1\n01:30:00,000 --> 01:30:02,000\n字幕\n")
					} else {
						fmt.Fprint(w, "1\n00:00:01,000 --> 00:00:02,000\n字幕\n")
					}
				default:
					failingProviderCalls.Add(1)
					w.WriteHeader(503)
					fmt.Fprint(w, `{"error":"partial failure"}`)
				}
			}))
			defer upstream.Close()
			a := openDiscApp(t, root, t.TempDir())
			c := a.Configuration()
			c.Providers.SubHD.Enabled = false
			c.Providers.OpenSubtitles.Enabled = false
			c.Providers.ASSRT = model.ASSRTSettings{Enabled: true, BaseURL: upstream.URL, Token: "test"}
			c.Settings.MinimumMatchGrade = model.MatchGradeA
			c.Settings.AutoDownload = true
			if mode == "below_grade" {
				c.Settings.MinimumMatchGrade = model.MatchGradeS
			}
			if mode == "write_failed" {
				c.Settings.Overwrite = true
			}
			if mode == "partial_provider" {
				c.Providers.OpenSubtitles = model.OpenSubtitlesSettings{Enabled: true, BaseURL: upstream.URL, APIKey: "test", Username: "test", Password: "test"}
			}
			if e := a.UpdateConfiguration(c); e != nil {
				t.Fatal(e)
			}
			discLibrary(t, a)
			if mode == "manual_failed" || mode == "manual_success" {
				results, _, e := a.Search(ctx, model.SearchRequest{Query: "Movie 2026", VideoPath: path})
				if e != nil || len(results) != 1 {
					t.Fatalf("search: %v %+v", e, results)
				}
				_, e = a.SaveSearchResultForMedia(ctx, path, results[0].FileID, false)
				if (mode == "manual_success") != (e == nil) {
					t.Fatalf("manual outcome: %v", e)
				}
			} else if strings.HasPrefix(scenario, "media_") {
				if _, e := a.DownloadBestForMedia(ctx, path, mode == "write_failed"); e == nil {
					t.Fatal("one-click failure case succeeded")
				}
			} else {
				if _, e := a.scanWithSummary(ctx, false, "evidence-scan"); e != nil {
					t.Fatal(e)
				}
			}
			tasks := a.Tasks()
			var got model.Task
			for _, task := range tasks {
				if task.Type == model.TaskTypeDownload || task.Type == model.TaskTypeMediaDownload {
					got = task
					break
				}
			}
			if got.ID == "" {
				t.Fatalf("missing task: %+v", tasks)
			}
			if deadline.Err() != nil {
				t.Fatalf("test deadline reached instead of a provider outcome: %v", deadline.Err())
			}
			if mode == "download_failed" || mode == "manual_failed" {
				if detailCalls.Load() != 4 || !strings.Contains(got.Message, "请求失败") {
					t.Fatalf("expected exhausted upstream retries, calls=%d task=%+v", detailCalls.Load(), got)
				}
			}
			if mode == "partial_provider" && (failingProviderCalls.Load() == 0 || detailCalls.Load() != 1) {
				t.Fatalf("expected failed provider isolated from successful ASSRT download, failing=%d details=%d", failingProviderCalls.Load(), detailCalls.Load())
			}
			if mode == "no_candidates" {
				if got.MatchGrade != "" {
					t.Fatal("fabricated grade")
				}
				return
			}
			if got.MatchGrade != model.MatchGradeA || got.IdentityFit.TitleStrength != "exact" || len(got.MatchGradeReasons) == 0 {
				t.Fatalf("lost failure evidence: mode=%s %+v", mode, got)
			}
			if mode == "release_conflict" && got.ReleaseFitLevel != "conflict" {
				t.Fatalf("lost release conflict: %+v", got)
			}
			if mode == "partial_provider" || mode == "manual_success" {
				if got.Status != model.TaskStatusSuccess {
					t.Fatal(got)
				}
			} else if got.Status != model.TaskStatusFailed {
				t.Fatalf("unexpected success: %+v", got)
			}
			data, e := json.Marshal(got)
			if e != nil {
				t.Fatal(e)
			}
			var restored model.Task
			if e = json.Unmarshal(data, &restored); e != nil || restored.MatchGrade != got.MatchGrade || restored.IdentityFit != got.IdentityFit || restored.ReleaseFit != got.ReleaseFit {
				t.Fatalf("round trip: %s %v", data, e)
			}
			dataDir := a.dataDir
			a.Close()
			reopened := openDiscApp(t, root, dataDir)
			found := false
			for _, v := range reopened.Tasks() {
				if v.ID == got.ID {
					found = true
					if v.MatchGrade != got.MatchGrade || v.IdentityFit != got.IdentityFit {
						t.Fatal("SQLite snapshot lost")
					}
				}
			}
			if !found {
				t.Fatal("task not persisted")
			}
		})
	}
}

func TestBlurayTenClipsDownloadUsesFilmIdentityAndNeverClipHash(t *testing.T) {
	installFakeFFprobe(t)
	root := t.TempDir()
	items := make([]bluray.PlayItem, 0, 10)
	for i := 1; i <= 10; i++ {
		items = append(items, bluray.PlayItem{ClipID: fmt.Sprintf("%05d", i), Out: 720 * 45000})
	}
	disc := makeTestDisc(t, root, map[string][]bluray.PlayItem{"00100": items, "00000": testProgram("00099", 30)})
	putDiscFile(t, filepath.Join(filepath.Dir(disc), "movie.nfo"), []byte("<movie><title>真实电影</title><originaltitle>Real Movie</originaltitle><year>2026</year></movie>"))
	var queries atomic.Int32
	var upstream *httptest.Server
	upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/sub/search":
			queries.Add(1)
			if r.URL.Query().Get("q") != "Real Movie 2026" {
				t.Errorf("clip identity used: %s", r.URL.RawQuery)
			}
			fmt.Fprint(w, `{"status":0,"sub":{"subs":[{"id":1,"native_name":"Real Movie","videoname":"Real.Movie.2026.BluRay","subtype":"srt","lang":{"desc":"简体"}}]}}`)
		case "/v1/sub/detail":
			fmt.Fprintf(w, `{"status":0,"sub":{"subs":[{"id":1,"filename":"film.srt","url":%q}]}}`, upstream.URL+"/file")
		case "/file":
			w.Header().Set("Content-Type", "application/x-subrip")
			w.Header().Set("Content-Disposition", `attachment; filename="film.srt"`)
			fmt.Fprint(w, "1\n00:00:01,000 --> 00:00:02,000\n中文字幕\n")
		default:
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	a := openDiscApp(t, root, t.TempDir())
	logs := &bytes.Buffer{}
	a.logger = slog.New(slog.NewTextHandler(logs, nil))
	c := a.Configuration()
	c.Providers.SubHD.Enabled = false
	c.Providers.OpenSubtitles.Enabled = false
	c.Providers.ASSRT = model.ASSRTSettings{Enabled: true, BaseURL: upstream.URL, Token: "test"}
	if err := a.UpdateConfiguration(c); err != nil {
		t.Fatal(err)
	}
	item := oneDisc(t, a)
	if item.SelectedPlaylistID != "00100" || len(item.ClipPaths) != 10 || item.SizeBytes != 40 || item.DurationSeconds != 7200 {
		t.Fatal(item)
	}
	result, err := a.DownloadBestForMedia(context.Background(), item.Path, false)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(result.SavedPath) != filepath.Dir(disc) || queries.Load() != 1 {
		t.Fatalf("%+v queries=%d", result, queries.Load())
	}
	task := a.Tasks()[0]
	if task.MatchGrade != model.MatchGradeA || task.ReleaseFit.Source != "exact" {
		t.Fatalf("lost BDMV context: %+v", task)
	}
	a.Close()
	if !strings.Contains(logs.String(), "reason=multi_clip_bluray") || strings.Contains(logs.String(), "MOVIEHASH_CALCULATE_FAILED") {
		t.Fatal("clip hash path invoked", logs.String())
	}
	if _, err := os.Stat(filepath.Join(disc, "STREAM", "00001.zh-CN.srt")); !os.IsNotExist(err) {
		t.Fatal("subtitle saved in STREAM")
	}
}

func TestFailedFallbackKeepsHighestPriorityActuallyAttemptedEvidence(t *testing.T) {
	candidates := []model.SearchResult{{FileID: 1, Provider: "first", MatchGrade: model.MatchGradeA, IdentityFit: model.IdentityFitEvidence{IMDB: "exact"}, MatchGradeReasons: []string{"first"}}, {FileID: 2, Provider: "second", MatchGrade: model.MatchGradeA, IdentityFit: model.IdentityFitEvidence{TMDB: "exact"}}}
	_, _, attempts, err := downloadEligibleCandidates(context.Background(), candidates, "test", 5, func(context.Context, int64, string) (model.DownloadedFile, error) {
		return model.DownloadedFile{}, fmt.Errorf("failed")
	}, nil)
	if err == nil || len(attempts) != 2 {
		t.Fatal(err, attempts)
	}
	evidence := relevantCandidate(candidates, attempts)
	if evidence.FileID != 1 || evidence.IdentityFit.IMDB != "exact" || len(evidence.MatchGradeReasons) != 1 {
		t.Fatal(evidence)
	}
}

func TestCanceledDownloadStillRetainsActuallyAttemptedEvidence(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	candidate := model.SearchResult{FileID: 7, MatchGrade: model.MatchGradeA, IdentityFit: model.IdentityFitEvidence{IMDB: "exact"}}
	_, _, attempts, err := downloadEligibleCandidates(ctx, []model.SearchResult{candidate}, "test", 5, func(context.Context, int64, string) (model.DownloadedFile, error) {
		cancel()
		return model.DownloadedFile{}, ctx.Err()
	}, nil)
	if err == nil || len(attempts) != 1 || attempts[0].Candidate.FileID != 7 {
		t.Fatal("cancellation dropped attempted evidence", attempts, err)
	}
}
