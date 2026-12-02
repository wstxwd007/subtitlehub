package providers

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/matcher"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

func TestOpenSubtitlesStandardTransportHeadersAnd401Relogin(t *testing.T) {
	var server *httptest.Server
	loginRequests, linkRequests := 0, 0
	logBuffer := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(logBuffer, nil))
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 1 {
			http.Error(w, "HTTP/1.1 required", http.StatusServiceUnavailable)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/") &&
			(r.Header.Get("Api-Key") != "api-secret" || r.Header.Get("Accept") == "" || r.Header.Get("User-Agent") != openSubtitlesUserAgent) {
			http.Error(w, "curl-compatible headers required", http.StatusServiceUnavailable)
			return
		}
		switch r.URL.Path {
		case "/api/v1/login":
			loginRequests++
			token := "stale-token"
			if loginRequests > 1 {
				token = "fresh-token"
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"token":"`+token+`","base_url":"`+server.URL+`/api/v1"}`)
		case "/api/v1/download":
			linkRequests++
			if r.Header.Get("Content-Type") != "application/json" {
				http.Error(w, "content type required", http.StatusServiceUnavailable)
				return
			}
			if r.Header.Get("Authorization") == "Bearer stale-token" {
				http.Error(w, "expired", http.StatusUnauthorized)
				return
			}
			if r.Header.Get("Authorization") != "Bearer fresh-token" {
				http.Error(w, "missing fresh token", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Request-ID", "request-123")
			_, _ = io.WriteString(w, `{"link":"`+server.URL+`/temporary/private/abc?token=download-secret","file_name":"Movie.zh-CN.srt"}`)
		case "/temporary/private/abc":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "1\n00:00:00,000 --> 00:00:01,000\n字幕\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client, err := newOpenSubtitlesHTTPClient("", 10)
	if err != nil {
		t.Fatal(err)
	}
	provider := newOpenSubtitlesWithIdentity(client, model.OpenSubtitlesSettings{
		Enabled: true, BaseURL: server.URL + "/api/v1", APIKey: "api-secret",
		Username: "user", Password: "super-secret",
	}, "opensubtitles", "OpenSubtitles", logger)
	file, err := provider.Download(context.Background(), model.FileRef{Provider: "opensubtitles", ProviderFileID: "12466069"})
	if err != nil || file.Name != "Movie.zh-CN.srt" {
		t.Fatalf("download failed: file=%+v err=%v", file, err)
	}
	if loginRequests != 2 || linkRequests != 2 {
		t.Fatalf("401 relogin mismatch: login=%d link=%d", loginRequests, linkRequests)
	}
	logs := logBuffer.String()
	for _, secret := range []string{"api-secret", "super-secret", "stale-token", "fresh-token", "download-secret", "/temporary/private/abc"} {
		if strings.Contains(logs, secret) {
			t.Fatalf("diagnostic log leaked %q: %s", secret, logs)
		}
	}
	for _, wanted := range []string{`"operation":"download-link"`, `"file_id":12466069`, `"protocol":"HTTP/1.1"`, `"status":200`, `"path":"<temporary-url>"`} {
		if !strings.Contains(logs, wanted) {
			t.Fatalf("diagnostic log missing %s: %s", wanted, logs)
		}
	}
}

func TestProviderUserAgentsUseCurrentVersion(t *testing.T) {
	if providerUserAgent != "SubtitleHub/0.2.25" {
		t.Fatalf("standard Provider User-Agent = %q", providerUserAgent)
	}
	if openSubtitlesUserAgent != "SubtitleHub v0.2.25" {
		t.Fatalf("OpenSubtitles User-Agent = %q", openSubtitlesUserAgent)
	}
	if subHDUserAgent != "SubtitleHub/0.2.24 (+self-hosted personal subtitle manager)" {
		t.Fatalf("SubHD User-Agent = %q", subHDUserAgent)
	}
}

func TestOpenSubtitlesStandardTransportUsesAutomaticProtocolNegotiation(t *testing.T) {
	client, err := newOpenSubtitlesHTTPClient("", 12)
	if err != nil {
		t.Fatal(err)
	}
	transport, ok := client.Transport.(*http.Transport)
	if !ok || transport.Proxy != nil || !transport.ForceAttemptHTTP2 || transport.TLSNextProto != nil {
		t.Fatalf("unexpected standard transport: %#v", client.Transport)
	}
	if client.Timeout != 12*time.Second {
		t.Fatalf("timeout = %s", client.Timeout)
	}

	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Proto)
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()

	testTransport := transport.Clone()
	testTransport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // test server certificate
	client.Transport = testTransport
	response, err := client.Get(server.URL)
	if err != nil {
		t.Fatalf("HTTP/2 negotiation failed: %v", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.ProtoMajor != 2 || string(body) != "HTTP/2.0" {
		t.Fatalf("protocol = %s, body = %q", response.Proto, body)
	}
}

func TestOpenSubtitlesProtocolMismatchErrorIsSafeForUI(t *testing.T) {
	raw := errors.New(`net/http: HTTP/1.x transport connection broken: malformed HTTP response "\x00\x00\x12\x04"`)
	err := openSubtitlesOperationError("搜索", raw)
	if err == nil || err.Error() != "OpenSubtitles HTTP 协议协商异常" {
		t.Fatalf("unexpected public error: %v", err)
	}
	if !errors.Is(err, raw) {
		t.Fatal("raw transport error was not retained as the logged cause")
	}
}

func TestOpenSubtitlesSearchFallsBackWithoutOverconstrainingMetadata(t *testing.T) {
	queries := make([]url.Values, 0)
	logBuffer := &bytes.Buffer{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		queries = append(queries, query)
		if query.Get("languages") != "zh-cn,ze,zh-tw" {
			t.Errorf("languages = %q", query.Get("languages"))
		}
		identityFields := 0
		for _, key := range []string{"imdb_id", "tmdb_id", "moviehash", "query"} {
			if query.Get(key) != "" {
				identityFields++
			}
		}
		if identityFields != 1 {
			t.Errorf("strategy combined identity filters: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		if query.Get("query") == "Avatar Fire and Ash" && query.Get("year") == "2025" {
			_, _ = io.WriteString(w, `{"data":[{"attributes":{"language":"zh-cn","download_count":21,"ratings":9.1,"release":"Avatar.Fire.and.Ash.2025.WEB-DL","feature_details":{"title":"Avatar: Fire and Ash","year":2025,"imdb_id":1757678,"tmdb_id":83533},"files":[{"file_id":12466069,"file_name":"Avatar.Fire.and.Ash.2025.2160p.WEB-DL.zh-CN.srt"}]}}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[]}`)
	}))
	defer server.Close()

	provider := newOpenSubtitlesWithIdentity(server.Client(), model.OpenSubtitlesSettings{
		Enabled: true, BaseURL: server.URL, APIKey: "api-key",
	}, "avatar-source", "Avatar source", slog.New(slog.NewJSONHandler(logBuffer, nil)))
	results, err := provider.Search(context.Background(), model.SearchRequest{
		Query: "Avatar: Fire and Ash (2025)", Year: 2025,
		IMDBID: "tt1757678", TMDBID: "83533", MovieHash: "0123456789abcdef",
	})
	if err != nil || len(results) != 1 || results[0].ProviderFileID != "12466069" || results[0].Language != "zh-cn" || results[0].MatchMethod != "title" {
		t.Fatalf("fallback search failed: results=%+v err=%v", results, err)
	}
	if len(queries) != 5 || queries[0].Get("moviehash") == "" || queries[1].Get("imdb_id") == "" ||
		queries[2].Get("tmdb_id") == "" || queries[3].Get("query") != "Avatar: Fire and Ash" ||
		queries[4].Get("query") != "Avatar Fire and Ash" {
		t.Fatalf("unexpected strategy order: %+v", queries)
	}
	if parsed := matcher.ParseRelease(results[0].Release + " " + results[0].FileName); parsed.Source != "webdl" {
		t.Fatalf("OpenSubtitles release/file_name source = %q, want webdl: %+v", parsed.Source, results[0])
	}
	logs := logBuffer.String()
	for _, wanted := range []string{`"strategy":"moviehash"`, `"strategy":"title-year"`, `"raw_results":1`, `"returned_results":1`} {
		if !strings.Contains(logs, wanted) {
			t.Fatalf("search diagnostics missing %s: %s", wanted, logs)
		}
	}
}

func TestOpenSubtitlesMovieHashHitShortCircuitsOtherIdentities(t *testing.T) {
	queries := make([]url.Values, 0)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query())
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"attributes":{"language":"zh-cn","release":"Movie.2026.2160p.WEB-DL-FLUX","files":[{"file_id":42,"file_name":"Movie.2026.2160p.WEB-DL-FLUX.srt"}]}}]}`)
	}))
	defer server.Close()

	provider := newOpenSubtitles(server.Client(), model.OpenSubtitlesSettings{
		Enabled: true, BaseURL: server.URL, APIKey: "api-key",
	})
	results, err := provider.Search(context.Background(), model.SearchRequest{
		Query: "Movie 2026", MovieHash: "0123456789abcdef", IMDBID: "tt1234567", TMDBID: "7654321",
	})
	if err != nil || len(results) != 1 || results[0].MatchMethod != "moviehash" {
		t.Fatalf("moviehash search failed: results=%+v err=%v", results, err)
	}
	if len(queries) != 1 || queries[0].Get("moviehash") != "0123456789abcdef" {
		t.Fatalf("moviehash hit did not short-circuit identities: %+v", queries)
	}
	for _, key := range []string{"imdb_id", "tmdb_id", "query"} {
		if queries[0].Get(key) != "" {
			t.Fatalf("moviehash request included %s: %s", key, queries[0].Encode())
		}
	}
}

func TestOpenSubtitlesEmptyMovieHashFallsBackToIMDb(t *testing.T) {
	queries := make([]url.Values, 0)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		queries = append(queries, query)
		w.Header().Set("Content-Type", "application/json")
		if query.Get("imdb_id") == "1234567" {
			_, _ = io.WriteString(w, `{"data":[{"attributes":{"language":"zh-cn","release":"Movie.2026.1080p.WEB-DL-FLUX","files":[{"file_id":43,"file_name":"Movie.2026.zh-CN.srt"}]}}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[]}`)
	}))
	defer server.Close()

	provider := newOpenSubtitles(server.Client(), model.OpenSubtitlesSettings{
		Enabled: true, BaseURL: server.URL, APIKey: "api-key",
	})
	results, err := provider.Search(context.Background(), model.SearchRequest{
		Query: "Movie 2026", MovieHash: "0123456789abcdef", IMDBID: "tt1234567", TMDBID: "7654321",
	})
	if err != nil || len(results) != 1 || results[0].ProviderFileID != "43" || results[0].MatchMethod != "imdb" {
		t.Fatalf("IMDb fallback failed: results=%+v err=%v", results, err)
	}
	if len(queries) != 2 || queries[0].Get("moviehash") == "" || queries[1].Get("imdb_id") != "1234567" {
		t.Fatalf("unexpected MovieHash-to-IMDb fallback: %+v", queries)
	}
	for index, query := range queries {
		identityFields := 0
		for _, key := range []string{"moviehash", "imdb_id", "tmdb_id", "query"} {
			if query.Get(key) != "" {
				identityFields++
			}
		}
		if identityFields != 1 {
			t.Fatalf("request %d combined identity filters: %s", index, query.Encode())
		}
	}
}

func TestOpenSubtitlesEmptyMovieHashAndIMDbFallsBackToTMDB(t *testing.T) {
	queries := make([]url.Values, 0)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		queries = append(queries, query)
		w.Header().Set("Content-Type", "application/json")
		if query.Get("tmdb_id") == "7654321" {
			_, _ = io.WriteString(w, `{"data":[{"attributes":{"language":"zh-cn","feature_details":{"tmdb_id":7654321},"files":[{"file_id":44,"file_name":"Movie.zh-CN.srt"}]}}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[]}`)
	}))
	defer server.Close()

	provider := newOpenSubtitles(server.Client(), model.OpenSubtitlesSettings{
		Enabled: true, BaseURL: server.URL, APIKey: "api-key",
	})
	results, err := provider.Search(context.Background(), model.SearchRequest{
		Query: "Movie 2026", MovieHash: "0123456789abcdef", IMDBID: "tt1234567", TMDBID: "7654321",
	})
	if err != nil || len(results) != 1 || results[0].ProviderFileID != "44" || results[0].MatchMethod != "tmdb" {
		t.Fatalf("TMDB fallback failed: results=%+v err=%v", results, err)
	}
	if len(queries) != 3 || queries[0].Get("moviehash") == "" || queries[1].Get("imdb_id") != "1234567" || queries[2].Get("tmdb_id") != "7654321" {
		t.Fatalf("unexpected MovieHash-to-IMDb-to-TMDB fallback: %+v", queries)
	}
}

func TestOpenSubtitlesWithoutMovieHashKeepsIdentityFallbackOrder(t *testing.T) {
	strategies := openSubtitlesSearchStrategies(model.SearchRequest{
		Query: "Movie 2026", IMDBID: "tt1234567", TMDBID: "7654321", Year: 2026,
	})
	if len(strategies) < 3 || strategies[0].Name != "imdb-id" || strategies[1].Name != "tmdb-id" {
		t.Fatalf("identity fallback order changed without moviehash: %+v", strategies)
	}
	for _, strategy := range strategies[:2] {
		identityFields := 0
		for _, key := range []string{"moviehash", "imdb_id", "tmdb_id", "query"} {
			if strategy.Values.Get(key) != "" {
				identityFields++
			}
		}
		if identityFields != 1 {
			t.Fatalf("strategy combined identity filters: %s", strategy.Values.Encode())
		}
	}
}

func TestOpenSubtitlesEpisodeIdentityFallbackOrderPreservesLevels(t *testing.T) {
	strategies := openSubtitlesSearchStrategies(model.SearchRequest{
		Query: "Show S01E02", MediaKind: "episode", SeasonNumber: 1, EpisodeNumber: 2,
		EpisodeIMDBID: "tt2000002", EpisodeTMDBID: "2002",
		SeriesIMDBID: "tt1000001", SeriesTMDBID: "1001",
	})
	if len(strategies) < 5 {
		t.Fatalf("episode strategies missing: %+v", strategies)
	}
	wantNames := []string{"episode-imdb-id", "episode-tmdb-id", "series-imdb-id", "series-tmdb-id"}
	wantMethods := []string{"imdb", "tmdb", "imdb", "tmdb"}
	wantLevels := []string{model.IdentityLevelEpisode, model.IdentityLevelEpisode, model.IdentityLevelSeries, model.IdentityLevelSeries}
	for index := range wantNames {
		if strategies[index].Name != wantNames[index] || strategies[index].MatchMethod != wantMethods[index] || strategies[index].IdentityLevel != wantLevels[index] {
			t.Fatalf("strategy %d = %+v", index, strategies[index])
		}
	}
}

func TestOpenSubtitlesTMDBMatchMethodIsPreserved(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("tmdb_id") == "7654321" {
			_, _ = io.WriteString(w, `{"data":[{"attributes":{"language":"zh-cn","feature_details":{"tmdb_id":7654321},"files":[{"file_id":44,"file_name":"Movie.zh-CN.srt"}]}}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[]}`)
	}))
	defer server.Close()
	provider := newOpenSubtitles(server.Client(), model.OpenSubtitlesSettings{Enabled: true, BaseURL: server.URL, APIKey: "api-key"})
	results, err := provider.Search(context.Background(), model.SearchRequest{Query: "Movie", TMDBID: "7654321"})
	if err != nil || len(results) != 1 || results[0].MatchMethod != "tmdb" || results[0].TMDBIDLevel != model.IdentityLevelMovie {
		t.Fatalf("TMDB match evidence lost: results=%+v err=%v", results, err)
	}
}

func TestOpenSubtitlesEpisodeMetadataDefinesReturnedIdentityLevel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"attributes":{"language":"zh-cn","feature_details":{"season_number":1,"episode_number":2,"imdb_id":2000002},"files":[{"file_id":45,"file_name":"Show.S01E02.zh-CN.srt"}]}}]}`)
	}))
	defer server.Close()
	provider := newOpenSubtitles(server.Client(), model.OpenSubtitlesSettings{Enabled: true, BaseURL: server.URL, APIKey: "api-key"})
	results, err := provider.Search(context.Background(), model.SearchRequest{
		Query: "Show S01E02", MediaKind: "episode", SeasonNumber: 1, EpisodeNumber: 2,
		SeriesIMDBID: "tt1000001",
	})
	if err != nil || len(results) != 1 || results[0].IMDBIDLevel != model.IdentityLevelEpisode || results[0].MatchMethod != "imdb" {
		t.Fatalf("episode result identity was mislabeled: results=%+v err=%v", results, err)
	}
}

func TestNonOpenSubtitlesResultsDoNotClaimMatchMethod(t *testing.T) {
	for _, result := range []model.SearchResult{{Provider: "assrt"}, {Provider: "subhd"}} {
		if result.MatchMethod != "" {
			t.Fatalf("provider %s claimed OpenSubtitles match evidence", result.Provider)
		}
	}
}

func TestOpenSubtitlesEmptySearchAlwaysReturnsArray(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[]}`)
	}))
	defer server.Close()
	provider := newOpenSubtitles(server.Client(), model.OpenSubtitlesSettings{
		Enabled: true, BaseURL: server.URL, APIKey: "api-key",
	})
	results, err := provider.Search(context.Background(), model.SearchRequest{
		Query: "Mission: Impossible - The Final Reckoning", Year: 2025,
	})
	if err != nil {
		t.Fatal(err)
	}
	if results == nil || len(results) != 0 {
		t.Fatalf("empty search must be a non-nil empty slice: %#v", results)
	}
	encoded, err := json.Marshal(map[string]any{"results": results})
	if err != nil || string(encoded) != `{"results":[]}` {
		t.Fatalf("empty JSON contract mismatch: %s err=%v", encoded, err)
	}
}

func TestASSRTRateLimitErrorIsFriendly(t *testing.T) {
	err := assrtStatusError(30900, "", "you are exceeding request limits")
	if err == nil || !strings.Contains(err.Error(), "请求频率超限") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestASSRTSearchPreservesVideoNameForReleaseParsing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/sub/search" || r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "unexpected ASSRT request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"status":0,"sub":{"subs":[{"id":42,"native_name":"Avatar","videoname":"Avatar.2009.1080p.WEBRip","subtype":"srt","lang":{"desc":"简体"}}]}}`)
	}))
	defer server.Close()

	provider := newASSRTWithIdentity(server.Client(), model.ASSRTSettings{
		Enabled: true, BaseURL: server.URL, Token: "test-token",
	}, "assrt", "ASSRT 射手网").(*assrtProvider)
	provider.pacer = newRequestPacer(0)
	results, err := provider.Search(context.Background(), model.SearchRequest{Query: "Avatar 2009"})
	if err != nil || len(results) != 1 {
		t.Fatalf("ASSRT search failed: results=%+v err=%v", results, err)
	}
	if results[0].Release != "Avatar.2009.1080p.WEBRip" {
		t.Fatalf("ASSRT videoname was not preserved as release: %+v", results[0])
	}
	if parsed := matcher.ParseRelease(results[0].Release + " " + results[0].FileName); parsed.Source != "webrip" {
		t.Fatalf("ASSRT videoname source = %q, want webrip: %+v", parsed.Source, results[0])
	}
}

func TestASSRTAcceptsSingleObjectForSearchAndDetailLists(t *testing.T) {
	var search assrtSearchResponse
	if err := json.Unmarshal([]byte(`{"status":0,"sub":{"subs":{"id":42,"native_name":"Avatar","videoname":"Avatar.2009","subtype":"srt","lang":{"desc":"简体"}}}}`), &search); err != nil {
		t.Fatalf("single search object was rejected: %v", err)
	}
	if len(search.Sub.Subtitles) != 1 || search.Sub.Subtitles[0].ID != 42 {
		t.Fatalf("unexpected search list: %+v", search.Sub.Subtitles)
	}

	var detail assrtDetailResponse
	if err := json.Unmarshal([]byte(`{"status":0,"sub":{"subs":{"id":42,"filename":"Avatar.srt","url":"https://example.test/Avatar.srt"}}}`), &detail); err != nil {
		t.Fatalf("single detail object was rejected: %v", err)
	}
	if len(detail.Sub.Subtitles) != 1 || detail.Sub.Subtitles[0].FileName != "Avatar.srt" {
		t.Fatalf("unexpected detail list: %+v", detail.Sub.Subtitles)
	}
}

func TestSubHDParsesCurrentSearchCards(t *testing.T) {
	body := []byte(`<h4>Avatar 的搜索结果 <span>共 1 条 当前第 1 页</span></h4>
<div class="float-start f16 fw-bold"><a href='/a/AbC123'>阿凡达</a></div>
<div class="view-text text-secondary"><a href='/a/AbC123'>Avatar.2009.1080p.BluRay-NOGRP</a></div>
<div class="text-truncate py-2 f11"><span>官方字幕</span><span>双语</span><span>简体</span><span>英语</span><span>ASS</span></div>`)
	results, err := parseSubHDSearch(body, "subhd")
	if err != nil || len(results) != 1 {
		t.Fatalf("parse failed: results=%+v err=%v", results, err)
	}
	result := results[0]
	if result.ProviderFileID != "AbC123" || result.Language != "zh-en" || result.Format != "ass" || !result.Trusted || result.Year != 2009 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if parsed := matcher.ParseRelease(result.Release + " " + result.FileName); parsed.Source != "bluray" {
		t.Fatalf("SubHD release source = %q, want bluray: %+v", parsed.Source, result)
	}

	empty, err := parseSubHDSearch([]byte(`<h4>不存在 的搜索结果 <span>共 0 条 当前第 1 页</span></h4>`), "subhd")
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty result was not accepted: results=%+v err=%v", empty, err)
	}
}

func TestSubHDOptionalLiveHTMLFixture(t *testing.T) {
	path := os.Getenv("SUBTITLEHUB_SUBHD_HTML_FIXTURE")
	if path == "" {
		t.Skip("set SUBTITLEHUB_SUBHD_HTML_FIXTURE to validate a captured current search page")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	results, err := parseSubHDSearch(body, "subhd")
	if err != nil || len(results) == 0 {
		t.Fatalf("captured SubHD page no longer matches parser: results=%d err=%v", len(results), err)
	}
}

func TestSubHDDownloadFollowsCurrentPublicWebFlow(t *testing.T) {
	var server *httptest.Server
	steps := make([]string, 0, 6)
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		steps = append(steps, r.Method+" "+r.URL.Path)
		if r.Header.Get("User-Agent") != subHDUserAgent {
			http.Error(w, "missing identifiable user agent", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/search/Avatar":
			_, _ = io.WriteString(w, `<h4>Avatar 的搜索结果 <span>共 1 条</span></h4><div class="float-start f16 fw-bold"><a href='/a/AbC123'>阿凡达</a></div><div class="view-text text-secondary"><a href='/a/AbC123'>Avatar.2009.1080p.BluRay</a></div><div class="text-truncate py-2 f11"><span>官方字幕</span><span>简体</span><span>ASS</span></div>`)
		case "/a/AbC123":
			http.SetCookie(w, &http.Cookie{Name: "detail", Value: "1", Path: "/"})
			_, _ = io.WriteString(w, `<button class="subtitle-prepare-download" data-sid="AbC123">下载</button>`)
		case "/api/sub/prepare-download":
			if _, err := r.Cookie("detail"); err != nil || r.Header.Get("Origin") != server.URL || r.Header.Get("Content-Type") == "" {
				http.Error(w, "detail session required", http.StatusForbidden)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "prepared", Value: "1", Path: "/"})
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"success":true,"url":"/down/AbC123"}`)
		case "/down/AbC123":
			if _, err := r.Cookie("prepared"); err != nil {
				http.Error(w, "prepare cookie required", http.StatusForbidden)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "down", Value: "1", Path: "/"})
			_, _ = io.WriteString(w, `<script>fetch("/api/sub/down")</script>`)
		case "/api/sub/down":
			if _, err := r.Cookie("down"); err != nil {
				http.Error(w, "download cookie required", http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"success":true,"pass":true,"url":"`+server.URL+`/signed/Avatar.zip"}`)
		case "/signed/Avatar.zip":
			if _, err := r.Cookie("detail"); err == nil {
				http.Error(w, "signed file request must omit credentials", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", `attachment; filename="Avatar.zip"`)
			_, _ = w.Write([]byte{'P', 'K', 3, 4, 't', 'e', 's', 't'})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := newSubHDWithIdentity(server.Client(), model.SubHDSettings{
		Enabled: true, BaseURL: server.URL, MirrorURLs: []string{},
		RequestIntervalSeconds: 2, CooldownSeconds: 30,
	}, "subhd", "SubHD Web").(*subHDProvider)
	provider.pacer = newRequestPacer(0)
	results, err := provider.Search(context.Background(), model.SearchRequest{Query: "Avatar"})
	if err != nil || len(results) != 1 {
		t.Fatalf("search failed: results=%+v err=%v", results, err)
	}
	file, err := provider.Download(context.Background(), model.FileRef{
		Provider: "subhd", ProviderFileID: results[0].ProviderFileID,
		Release: results[0].Release, Format: results[0].Format,
	})
	if err != nil || file.Name != "Avatar.zip" || !bytes.HasPrefix(file.Content, []byte{'P', 'K', 3, 4}) {
		t.Fatalf("download failed: file=%+v err=%v steps=%v", file, err, steps)
	}
	wanted := []string{"GET /search/Avatar", "GET /a/AbC123", "POST /api/sub/prepare-download", "GET /down/AbC123", "POST /api/sub/down", "GET /signed/Avatar.zip"}
	if strings.Join(steps, "|") != strings.Join(wanted, "|") {
		t.Fatalf("unexpected web flow: %v", steps)
	}
}

func TestSubHDUsesProviderSpecificTimeout(t *testing.T) {
	provider := newSubHDWithIdentity(&http.Client{Timeout: time.Minute}, model.SubHDSettings{
		Enabled: true, BaseURL: "https://subhd.example", MirrorURLs: []string{},
		RequestIntervalSeconds: 3, TimeoutSeconds: 17, CooldownSeconds: 120,
	}, "custom-subhd", "SubHD 国内入口").(*subHDProvider)
	if provider.client.Timeout != 17*time.Second {
		t.Fatalf("SubHD timeout = %s", provider.client.Timeout)
	}
}

type namedResultProvider struct{}

func (*namedResultProvider) ID() string               { return "custom-provider" }
func (*namedResultProvider) Name() string             { return "我的字幕源" }
func (*namedResultProvider) Kind() string             { return "assrt" }
func (*namedResultProvider) Enabled() bool            { return true }
func (*namedResultProvider) Configured() bool         { return true }
func (*namedResultProvider) DownloadConfigured() bool { return true }
func (*namedResultProvider) Search(context.Context, model.SearchRequest) ([]model.SearchResult, error) {
	return []model.SearchResult{{ProviderFileID: "42", FileName: "Movie.zh-CN.srt", Language: "zh-cn"}}, nil
}
func (*namedResultProvider) Download(context.Context, model.FileRef) (model.DownloadedFile, error) {
	return model.DownloadedFile{}, nil
}
func (*namedResultProvider) Check(context.Context) ProviderCheck { return ProviderCheck{} }

func TestManagerAddsProviderIdentityToSearchResults(t *testing.T) {
	provider := &namedResultProvider{}
	manager := &Manager{
		providers: map[string]Provider{provider.ID(): provider}, settings: model.Settings{MaxSearchResults: 30},
		statuses: make(map[string]model.ProviderStatus), circuits: make(map[string]circuitState),
		searchPriority: map[string]int{provider.ID(): 0}, downloadPriority: map[string]int{provider.ID(): 0},
	}
	results, providerErrors := manager.Search(context.Background(), model.SearchRequest{Query: "Movie"})
	if len(providerErrors) != 0 || len(results) != 1 || results[0].Provider != provider.ID() ||
		results[0].ProviderName != "我的字幕源" || results[0].ProviderType != "assrt" {
		t.Fatalf("provider identity missing from search result: results=%+v errors=%+v", results, providerErrors)
	}
}

type staticResultProvider struct {
	id     string
	result model.SearchResult
}

func (p *staticResultProvider) ID() string               { return p.id }
func (p *staticResultProvider) Name() string             { return p.id }
func (p *staticResultProvider) Kind() string             { return "test" }
func (p *staticResultProvider) Enabled() bool            { return true }
func (p *staticResultProvider) Configured() bool         { return true }
func (p *staticResultProvider) DownloadConfigured() bool { return true }
func (p *staticResultProvider) Search(context.Context, model.SearchRequest) ([]model.SearchResult, error) {
	return []model.SearchResult{p.result}, nil
}
func (p *staticResultProvider) Download(context.Context, model.FileRef) (model.DownloadedFile, error) {
	return model.DownloadedFile{}, nil
}
func (p *staticResultProvider) Check(context.Context) ProviderCheck { return ProviderCheck{} }

func TestManagerProviderPriorityCannotOverrideStrongMovieHashEvidence(t *testing.T) {
	conflictingHash := &staticResultProvider{id: "preferred-conflict", result: model.SearchResult{
		Title: "Movie", MatchMethod: "moviehash", IMDBID: 9999999, IMDBIDLevel: model.IdentityLevelMovie,
	}}
	validTitle := &staticResultProvider{id: "valid-title", result: model.SearchResult{
		Title: "Movie", MatchMethod: "title", IMDBID: 1234567, IMDBIDLevel: model.IdentityLevelMovie,
	}}
	validHash := &staticResultProvider{id: "valid-hash", result: model.SearchResult{
		Title: "Movie", MatchMethod: "moviehash", IMDBID: 1234567, IMDBIDLevel: model.IdentityLevelMovie,
	}}
	manager := &Manager{
		providers: map[string]Provider{
			conflictingHash.ID(): conflictingHash,
			validTitle.ID():      validTitle,
			validHash.ID():       validHash,
		},
		settings: model.Settings{MaxSearchResults: 30},
		statuses: make(map[string]model.ProviderStatus), circuits: make(map[string]circuitState),
		searchPriority:   map[string]int{conflictingHash.ID(): 0, validTitle.ID(): 1, validHash.ID(): 2},
		downloadPriority: map[string]int{conflictingHash.ID(): 0, validTitle.ID(): 1, validHash.ID(): 2},
	}
	request := model.SearchRequest{Query: "Movie", IMDBID: "tt1234567"}
	results, providerErrors := manager.Search(context.Background(), request)
	if len(providerErrors) != 0 || len(results) != 3 {
		t.Fatalf("manager search failed: results=%+v errors=%+v", results, providerErrors)
	}
	if results[0].Provider != validHash.ID() || results[1].Provider != validTitle.ID() || results[2].Provider != conflictingHash.ID() {
		t.Fatalf("provider priority overrode strong evidence: %+v", results)
	}
}

func TestManagerProviderOrderCannotOverrideHigherScore(t *testing.T) {
	preferred := &staticResultProvider{id: "preferred", result: model.SearchResult{Title: "Movie"}}
	higherScore := &staticResultProvider{id: "higher-score", result: model.SearchResult{Title: "Movie", Trusted: true}}
	manager := &Manager{
		providers: map[string]Provider{preferred.ID(): preferred, higherScore.ID(): higherScore},
		settings:  model.Settings{MaxSearchResults: 30},
		statuses:  make(map[string]model.ProviderStatus), circuits: make(map[string]circuitState),
		searchPriority:   map[string]int{preferred.ID(): 0, higherScore.ID(): 1},
		downloadPriority: map[string]int{preferred.ID(): 0, higherScore.ID(): 1},
	}
	request := model.SearchRequest{Query: "Movie"}
	searchResults, _ := manager.Search(context.Background(), request)
	if len(searchResults) != 2 || searchResults[0].Provider != higherScore.ID() {
		t.Fatalf("search order overrode higher score: %+v", searchResults)
	}
	downloadResults, _ := manager.SearchForDownload(context.Background(), request)
	if len(downloadResults) != 2 || downloadResults[0].Provider != higherScore.ID() {
		t.Fatalf("download order overrode higher score: %+v", downloadResults)
	}
	if downloadResults[0].Score <= downloadResults[1].Score {
		t.Fatalf("test did not prove score precedes provider order: %+v", downloadResults)
	}
}

func TestManagerEditionEvidenceAndScoreOverrideProviderPreference(t *testing.T) {
	preferredConflict := &staticResultProvider{id: "preferred-conflict", result: model.SearchResult{Release: "Movie.Theatrical.1080p.BluRay-FLUX"}}
	exactEdition := &staticResultProvider{id: "exact-edition", result: model.SearchResult{Release: "Movie.Extended.1080p.BluRay-FLUX"}}
	manager := &Manager{
		providers: map[string]Provider{preferredConflict.ID(): preferredConflict, exactEdition.ID(): exactEdition},
		settings:  model.Settings{MaxSearchResults: 30},
		statuses:  make(map[string]model.ProviderStatus), circuits: make(map[string]circuitState),
		searchPriority:   map[string]int{preferredConflict.ID(): 0, exactEdition.ID(): 1},
		downloadPriority: map[string]int{preferredConflict.ID(): 0, exactEdition.ID(): 1},
	}
	request := model.SearchRequest{Query: "Movie", VideoPath: "/media/Movie.Extended.1080p.BluRay-FLUX.mkv"}
	results, providerErrors := manager.Search(context.Background(), request)
	if len(providerErrors) != 0 || len(results) != 2 {
		t.Fatalf("manager search failed: results=%+v errors=%+v", results, providerErrors)
	}
	if results[0].Provider != exactEdition.ID() || results[0].ReleaseFit.Edition != "exact" || results[1].ReleaseFit.Edition != "conflict" {
		t.Fatalf("edition evidence or ordering mismatch: %+v", results)
	}
}

func TestManagerDoesNotTurnRetrievalMethodIntoIdentityMatch(t *testing.T) {
	provider := &staticResultProvider{id: "identity-anomaly", result: model.SearchResult{
		Title: "Unrelated", MatchMethod: "imdb", IMDBID: 9999999, IMDBIDLevel: model.IdentityLevelMovie,
	}}
	manager := &Manager{
		providers: map[string]Provider{provider.ID(): provider}, settings: model.Settings{MaxSearchResults: 30},
		statuses: make(map[string]model.ProviderStatus), circuits: make(map[string]circuitState),
		searchPriority: map[string]int{provider.ID(): 0}, downloadPriority: map[string]int{provider.ID(): 0},
	}
	results, providerErrors := manager.Search(context.Background(), model.SearchRequest{Query: "Movie", IMDBID: "tt1234567"})
	if len(providerErrors) != 0 || len(results) != 1 {
		t.Fatalf("manager search failed: results=%+v errors=%+v", results, providerErrors)
	}
	if results[0].MatchMethod != "imdb" || results[0].IdentityFit.IMDB != "conflict" || results[0].IdentityFit.Title != "none" {
		t.Fatalf("retrieval method fabricated identity evidence: %+v", results[0])
	}
}

func TestManagerProviderOrderBreaksCompleteQualityTie(t *testing.T) {
	preferred := &staticResultProvider{id: "preferred", result: model.SearchResult{Title: "Movie"}}
	other := &staticResultProvider{id: "other", result: model.SearchResult{Title: "Movie"}}
	manager := &Manager{
		providers: map[string]Provider{preferred.ID(): preferred, other.ID(): other},
		settings:  model.Settings{MaxSearchResults: 30},
		statuses:  make(map[string]model.ProviderStatus), circuits: make(map[string]circuitState),
		searchPriority:   map[string]int{other.ID(): 0, preferred.ID(): 1},
		downloadPriority: map[string]int{preferred.ID(): 0, other.ID(): 1},
	}
	request := model.SearchRequest{Query: "Movie"}
	searchResults, _ := manager.Search(context.Background(), request)
	if len(searchResults) != 2 || searchResults[0].Provider != other.ID() {
		t.Fatalf("SearchOrder did not break a complete quality tie: %+v", searchResults)
	}
	downloadResults, _ := manager.SearchForDownload(context.Background(), request)
	if len(downloadResults) != 2 || downloadResults[0].Provider != preferred.ID() {
		t.Fatalf("DownloadOrder did not break a complete quality tie: %+v", downloadResults)
	}
}

type statusTestProvider struct{ tests int }

func (p *statusTestProvider) ID() string               { return "test" }
func (p *statusTestProvider) Name() string             { return "Test provider" }
func (p *statusTestProvider) Kind() string             { return "test" }
func (p *statusTestProvider) Enabled() bool            { return true }
func (p *statusTestProvider) Configured() bool         { return true }
func (p *statusTestProvider) DownloadConfigured() bool { return true }
func (p *statusTestProvider) Search(context.Context, model.SearchRequest) ([]model.SearchResult, error) {
	return nil, nil
}
func (p *statusTestProvider) Download(context.Context, model.FileRef) (model.DownloadedFile, error) {
	return model.DownloadedFile{}, nil
}
func (p *statusTestProvider) Check(context.Context) ProviderCheck {
	p.tests++
	return ProviderCheck{DownloadVerified: true}
}

func TestProviderStatusIsUncheckedUntilTestAndThenCached(t *testing.T) {
	provider := &statusTestProvider{}
	manager := &Manager{
		providers: map[string]Provider{"test": provider},
		statuses:  make(map[string]model.ProviderStatus),
		circuits:  make(map[string]circuitState),
	}
	initial := manager.Statuses(context.Background(), false)
	if len(initial) != 1 || initial[0].Healthy || initial[0].State != "unchecked" || !initial[0].CheckedAt.IsZero() || initial[0].Message != "待检测" {
		t.Fatalf("configured provider was incorrectly shown as checked: %+v", initial)
	}
	checked := manager.Statuses(context.Background(), true)
	if !checked[0].Healthy || checked[0].State != "healthy" || checked[0].CheckedAt.IsZero() || provider.tests != 1 {
		t.Fatalf("provider test did not update status: %+v tests=%d", checked, provider.tests)
	}
	cached := manager.Statuses(context.Background(), false)
	if !cached[0].Healthy || cached[0].CheckedAt.IsZero() || provider.tests != 1 {
		t.Fatalf("provider status was not cached: %+v tests=%d", cached, provider.tests)
	}
}

func TestOpenSubtitlesHTML503IsSanitized(t *testing.T) {
	response := &http.Response{
		StatusCode: http.StatusServiceUnavailable,
		Header:     http.Header{"Content-Type": []string{"text/html; charset=utf-8"}},
		Body:       io.NopCloser(strings.NewReader("<!DOCTYPE html><html><title>Error 503 - OpenSubtitles.com</title></html>")),
	}
	_, err := readResponse(response, maxResponseBytes)
	if err == nil || strings.Contains(strings.ToLower(err.Error()), "doctype") || strings.Contains(strings.ToLower(err.Error()), "<html") {
		t.Fatalf("HTML error was not sanitized: %v", err)
	}
	friendly := friendlyOpenSubtitlesError(err)
	if friendly == nil || friendly.Error() != "OpenSubtitles 请求接口暂时不可用（HTTP 503）" {
		t.Fatalf("unexpected friendly error: %v", friendly)
	}
}

func TestOpenSubtitlesCheckSeparatesSearchAndDownloadAuthentication(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Api-Key") != "api-key" {
			http.Error(w, "missing api key", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/subtitles":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":[]}`)
		case "/api/v1/login":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"token":"test-token","base_url":"`+server.URL+`/api/v1"}`)
		case "/api/v1/infos/user":
			if r.Header.Get("Authorization") != "Bearer test-token" {
				http.Error(w, "missing bearer token", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":{"allowed_downloads":20}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	provider := newOpenSubtitles(server.Client(), model.OpenSubtitlesSettings{
		Enabled: true, BaseURL: server.URL + "/api/v1", APIKey: "api-key", Username: "user", Password: "password",
	})
	result := provider.Check(context.Background())
	if result.SearchErr != nil || result.DownloadErr != nil {
		t.Fatalf("capability check failed: search=%v download=%v", result.SearchErr, result.DownloadErr)
	}
	manager := &Manager{
		providers: map[string]Provider{provider.ID(): provider},
		statuses:  make(map[string]model.ProviderStatus), circuits: make(map[string]circuitState),
	}
	status := manager.Statuses(context.Background(), true)[0]
	if status.State != "unchecked" || status.Healthy || !strings.Contains(status.DownloadMessage, "实际下载待验证") ||
		!status.AuthHealthy || !status.AuthVerified || status.LinkVerified || status.FileVerified {
		t.Fatalf("authentication probe was incorrectly treated as a real download: %+v", status)
	}

	searchOnly := newOpenSubtitles(server.Client(), model.OpenSubtitlesSettings{
		Enabled: true, BaseURL: server.URL + "/api/v1", APIKey: "api-key",
	})
	result = searchOnly.Check(context.Background())
	if result.SearchErr != nil || result.DownloadErr == nil || !strings.Contains(result.DownloadErr.Error(), "用户名和密码") {
		t.Fatalf("search-only capability was misreported: search=%v download=%v", result.SearchErr, result.DownloadErr)
	}
}

func TestOpenSubtitlesFile503RetriesTemporaryURLWithoutRequestingNewLink(t *testing.T) {
	originalDelays := downloadRetryDelays
	downloadRetryDelays = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	defer func() { downloadRetryDelays = originalDelays }()

	var server *httptest.Server
	linkRequests, fileRequests := 0, 0
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/login":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"token":"test-token","base_url":"`+server.URL+`/api/v1"}`)
		case "/api/v1/download":
			linkRequests++
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"link":"`+server.URL+`/file/123","file_name":"Movie.zh-CN.srt"}`)
		case "/file/123":
			fileRequests++
			w.Header().Set("Content-Type", "text/html")
			http.Error(w, "backend unavailable", http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := newOpenSubtitles(server.Client(), model.OpenSubtitlesSettings{
		Enabled: true, BaseURL: server.URL + "/api/v1", APIKey: "api-key", Username: "user", Password: "password",
	})
	manager := &Manager{
		providers: map[string]Provider{provider.ID(): provider},
		statuses:  make(map[string]model.ProviderStatus), circuits: make(map[string]circuitState),
	}
	_, err := manager.Download(context.Background(), model.FileRef{Provider: provider.ID(), ProviderFileID: "123"})
	if err == nil || !strings.Contains(err.Error(), "字幕文件获取") {
		t.Fatalf("unexpected file-stage error: %v", err)
	}
	if linkRequests != 1 || fileRequests != 4 {
		t.Fatalf("temporary URL retry mismatch: link=%d file=%d", linkRequests, fileRequests)
	}
	status := manager.Statuses(context.Background(), false)[0]
	if !status.AuthHealthy || !status.LinkHealthy || !status.LinkVerified || !status.FileVerified || status.FileHealthy ||
		!strings.Contains(status.FileMessage, "503") {
		t.Fatalf("file-stage status mismatch: %+v", status)
	}
}

func TestOpenSubtitlesDownloadLink503IsReportedSeparately(t *testing.T) {
	originalDelays := downloadRetryDelays
	downloadRetryDelays = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	defer func() { downloadRetryDelays = originalDelays }()

	var server *httptest.Server
	linkRequests := 0
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/login":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"token":"test-token","base_url":"`+server.URL+`/api/v1"}`)
		case "/api/v1/download":
			linkRequests++
			w.Header().Set("Content-Type", "text/html")
			http.Error(w, "backend unavailable", http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := newOpenSubtitles(server.Client(), model.OpenSubtitlesSettings{
		Enabled: true, BaseURL: server.URL + "/api/v1", APIKey: "api-key", Username: "user", Password: "password",
	})
	manager := &Manager{
		providers: map[string]Provider{provider.ID(): provider},
		statuses:  make(map[string]model.ProviderStatus), circuits: make(map[string]circuitState),
	}
	_, err := manager.Download(context.Background(), model.FileRef{Provider: provider.ID(), ProviderFileID: "123"})
	if err == nil || !strings.Contains(err.Error(), "下载链接生成") || linkRequests != 4 {
		t.Fatalf("unexpected link-stage retry: requests=%d err=%v", linkRequests, err)
	}
	status := manager.Statuses(context.Background(), false)[0]
	if !status.AuthHealthy || !status.LinkVerified || status.LinkHealthy || status.FileVerified ||
		!strings.Contains(status.LinkMessage, "503") {
		t.Fatalf("link-stage status mismatch: %+v", status)
	}
}

type failingDownloadProvider struct {
	id        string
	downloads int
	err       error
}

type failingSearchProvider struct {
	searches int
	err      error
}

func (p *failingSearchProvider) ID() string                          { return "limited-search" }
func (p *failingSearchProvider) Name() string                        { return "Limited search" }
func (p *failingSearchProvider) Kind() string                        { return "test" }
func (p *failingSearchProvider) Enabled() bool                       { return true }
func (p *failingSearchProvider) Configured() bool                    { return true }
func (p *failingSearchProvider) DownloadConfigured() bool            { return true }
func (p *failingSearchProvider) Check(context.Context) ProviderCheck { return ProviderCheck{} }
func (p *failingSearchProvider) Search(context.Context, model.SearchRequest) ([]model.SearchResult, error) {
	p.searches++
	return nil, p.err
}
func (p *failingSearchProvider) Download(context.Context, model.FileRef) (model.DownloadedFile, error) {
	return model.DownloadedFile{}, nil
}

func TestSearchRateLimitOpensSearchCircuit(t *testing.T) {
	provider := &failingSearchProvider{err: newRateLimitFailure("limited-search", "搜索", "搜索频率限制", time.Minute)}
	manager := &Manager{
		providers: map[string]Provider{provider.ID(): provider},
		statuses:  make(map[string]model.ProviderStatus), circuits: make(map[string]circuitState),
		settings: model.Settings{MaxSearchResults: 30},
	}
	_, firstErrors := manager.SearchForDownload(context.Background(), model.SearchRequest{Query: "Example Movie"})
	_, secondErrors := manager.SearchForDownload(context.Background(), model.SearchRequest{Query: "Example Movie"})
	if provider.searches != 1 || firstErrors[provider.ID()] == "" || !strings.Contains(secondErrors[provider.ID()], "暂停") {
		t.Fatalf("search circuit mismatch: searches=%d first=%v second=%v circuit=%+v", provider.searches, firstErrors, secondErrors, manager.circuits[provider.ID()])
	}
	if !manager.circuits[provider.ID()].BlockSearch {
		t.Fatalf("search circuit did not block further searches: %+v", manager.circuits[provider.ID()])
	}
	status := manager.Statuses(context.Background(), false)[0]
	if status.State != "unavailable" || status.SearchHealthy || !strings.Contains(status.SearchMessage, "频率") {
		t.Fatalf("search failure was not visible in provider status: %+v", status)
	}
}

func (p *failingDownloadProvider) ID() string {
	if p.id != "" {
		return p.id
	}
	return "unstable"
}
func (p *failingDownloadProvider) Name() string                        { return "Unstable" }
func (p *failingDownloadProvider) Kind() string                        { return p.ID() }
func (p *failingDownloadProvider) Enabled() bool                       { return true }
func (p *failingDownloadProvider) Configured() bool                    { return true }
func (p *failingDownloadProvider) DownloadConfigured() bool            { return true }
func (p *failingDownloadProvider) Check(context.Context) ProviderCheck { return ProviderCheck{} }
func (p *failingDownloadProvider) Search(context.Context, model.SearchRequest) ([]model.SearchResult, error) {
	return nil, nil
}
func (p *failingDownloadProvider) Download(context.Context, model.FileRef) (model.DownloadedFile, error) {
	p.downloads++
	return model.DownloadedFile{}, p.err
}

func TestDownloadRetriesThenOpensCircuit(t *testing.T) {
	originalDelays := downloadRetryDelays
	downloadRetryDelays = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	defer func() { downloadRetryDelays = originalDelays }()
	provider := &failingDownloadProvider{err: newProviderFailure(
		"unstable", "下载", "上游下载接口暂时不可用（HTTP 503）",
		&upstreamHTTPError{StatusCode: http.StatusServiceUnavailable},
	)}
	manager := &Manager{
		providers: map[string]Provider{provider.ID(): provider},
		statuses:  make(map[string]model.ProviderStatus), circuits: make(map[string]circuitState),
	}
	manager.noteSearchResult(provider.ID(), nil)
	_, err := manager.Download(context.Background(), model.FileRef{Provider: provider.ID()})
	if err == nil || provider.downloads != 4 || !ShouldSkipProvider(err) {
		t.Fatalf("retry/circuit behavior mismatch: downloads=%d err=%v", provider.downloads, err)
	}
	_, secondErr := manager.Download(context.Background(), model.FileRef{Provider: provider.ID()})
	if secondErr == nil || provider.downloads != 4 || !strings.Contains(secondErr.Error(), "熔断") {
		t.Fatalf("open circuit did not reject immediately: downloads=%d err=%v", provider.downloads, secondErr)
	}
	status := manager.Statuses(context.Background(), false)[0]
	if status.State != "unavailable" || status.SearchMessage != "搜索接口正常" || !strings.Contains(status.DownloadMessage, "503") {
		t.Fatalf("runtime failure was not reflected in status: %+v", status)
	}
	checked := manager.Statuses(context.Background(), true)[0]
	if checked.State != "unavailable" || checked.DownloadHealthy || !strings.Contains(checked.DownloadMessage, "503") {
		t.Fatalf("connectivity check erased an actual download failure: %+v", checked)
	}
}

func TestRateLimitUsesRetryAfterWithoutImmediateRetry(t *testing.T) {
	provider := &failingDownloadProvider{id: "assrt", err: newProviderFailure(
		"assrt", "下载", "频率限制",
		&upstreamHTTPError{StatusCode: http.StatusTooManyRequests, RetryAfter: 2 * time.Minute},
	)}
	manager := &Manager{
		providers: map[string]Provider{provider.ID(): provider},
		statuses:  make(map[string]model.ProviderStatus), circuits: make(map[string]circuitState),
	}
	_, err := manager.Download(context.Background(), model.FileRef{Provider: provider.ID()})
	if err == nil || provider.downloads != 1 {
		t.Fatalf("429 should not be retried immediately: downloads=%d err=%v", provider.downloads, err)
	}
	if until := manager.circuits[provider.ID()].OpenUntil; time.Until(until) < 119*time.Second {
		t.Fatalf("Retry-After was not applied: open until %v", until)
	}
	if !manager.circuits[provider.ID()].BlockSearch {
		t.Fatalf("ASSRT global quota did not pause search: %+v", manager.circuits[provider.ID()])
	}
}

func TestFairResultLimitKeepsFallbackProviders(t *testing.T) {
	results := []model.SearchResult{
		{Provider: "opensubtitles", Score: 99},
		{Provider: "opensubtitles", Score: 98},
		{Provider: "opensubtitles", Score: 97},
		{Provider: "assrt", Score: 96},
		{Provider: "subhd", Score: 95},
	}
	limited := fairResultLimit(results, 1)
	seen := map[string]bool{}
	for _, result := range limited {
		seen[result.Provider] = true
	}
	if len(limited) != 3 || !seen["opensubtitles"] || !seen["assrt"] || !seen["subhd"] {
		t.Fatalf("fallback providers were starved by result limit: %+v", limited)
	}
	if limited[0].Provider != "opensubtitles" || limited[0].Score != 99 {
		t.Fatalf("fair limit changed the highest-ranked candidate: %+v", limited)
	}
}

func TestRetryAfterParsing(t *testing.T) {
	now := time.Now().UTC()
	if got := parseRetryAfter("17", now); got != 17*time.Second {
		t.Fatalf("seconds Retry-After = %v", got)
	}
	if got := parseRetryAfter(now.Add(2*time.Minute).Format(http.TimeFormat), now); got < 119*time.Second || got > 2*time.Minute {
		t.Fatalf("date Retry-After = %v", got)
	}
	if got := parseRetryAfter("nonsense", now); got != 0 {
		t.Fatalf("invalid Retry-After = %v", got)
	}
}

func TestRequestPacerSpacesCallsAndHonorsCancellation(t *testing.T) {
	pacer := newRequestPacer(25 * time.Millisecond)
	if err := pacer.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err := pacer.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed < 15*time.Millisecond {
		t.Fatalf("requests were not paced: %v", elapsed)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if err := pacer.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("pacer ignored context cancellation: %v", err)
	}
}

func TestProviderTimeoutTriggersCrossSourceFallback(t *testing.T) {
	if !ShouldSkipProvider(context.DeadlineExceeded) {
		t.Fatal("provider timeout should move automatic download to another source")
	}
}

type releaseRankingProvider struct{}

func (*releaseRankingProvider) ID() string               { return "release-ranking" }
func (*releaseRankingProvider) Name() string             { return "Release ranking" }
func (*releaseRankingProvider) Kind() string             { return "test" }
func (*releaseRankingProvider) Enabled() bool            { return true }
func (*releaseRankingProvider) Configured() bool         { return true }
func (*releaseRankingProvider) DownloadConfigured() bool { return true }
func (*releaseRankingProvider) Search(context.Context, model.SearchRequest) ([]model.SearchResult, error) {
	return []model.SearchResult{
		{
			ProviderFileID: "neutral", Release: "Movie.2025", Language: "zh-cn", Format: "srt",
			IMDBID: 1234567, Year: 2025, Rating: 10, DownloadCount: 1000,
		},
		{
			ProviderFileID: "matched", Release: "Movie.2025.2160p.WEB-DL", Language: "zh-cn", Format: "srt",
			IMDBID: 1234567, Year: 2025, Rating: 1, DownloadCount: 1,
		},
	}, nil
}
func (*releaseRankingProvider) Download(context.Context, model.FileRef) (model.DownloadedFile, error) {
	return model.DownloadedFile{}, nil
}
func (*releaseRankingProvider) Check(context.Context) ProviderCheck { return ProviderCheck{} }

func TestManagerUsesVideoPathReleaseFitForSaturatedScoreTie(t *testing.T) {
	provider := &releaseRankingProvider{}
	manager := &Manager{
		providers: map[string]Provider{provider.ID(): provider},
		settings: model.Settings{
			MaxSearchResults:   30,
			PreferredLanguages: []string{"zh-cn"},
			PreferredFormats:   []string{"srt"},
		},
		statuses:         make(map[string]model.ProviderStatus),
		circuits:         make(map[string]circuitState),
		searchPriority:   map[string]int{provider.ID(): 0},
		downloadPriority: map[string]int{provider.ID(): 0},
	}
	results, providerErrors := manager.Search(context.Background(), model.SearchRequest{
		Query: "Movie 2025", VideoPath: "/media/Movie.2025.2160p.WEB-DL.mkv",
		Year: 2025, IMDBID: "tt1234567",
	})
	if len(providerErrors) != 0 || len(results) != 2 {
		t.Fatalf("unexpected manager search: results=%+v errors=%+v", results, providerErrors)
	}
	if results[0].ProviderFileID != "matched" || results[0].Score != 100 || results[1].Score != 100 {
		t.Fatalf("release fit did not break saturated manager score tie: %+v", results)
	}
}

type idleCloserSpy struct{ calls int }

func (s *idleCloserSpy) CloseIdleConnections() { s.calls++ }

func TestManagerCloseIsIdempotent(t *testing.T) {
	first, second := &idleCloserSpy{}, &idleCloserSpy{}
	manager := &Manager{idleClosers: []idleConnectionCloser{first, second}}
	manager.Close()
	manager.Close()
	if first.calls != 1 || second.calls != 1 {
		t.Fatalf("idle connections closed %d/%d times, want 1/1", first.calls, second.calls)
	}
	var nilManager *Manager
	nilManager.Close()
}

func TestProviderErrorRedactionRemovesConfiguredCredentialsAndBearerTokens(t *testing.T) {
	manager := &Manager{sensitiveValues: []string{"provider-secret-canary", "proxy-password-canary"}}
	raw := errors.New("upstream failed: token=provider-secret-canary; Authorization: Bearer abcdef123456; proxy-password-canary")
	got := manager.redactError(raw).Error()
	for _, secret := range []string{"provider-secret-canary", "proxy-password-canary", "abcdef123456"} {
		if strings.Contains(got, secret) { t.Fatalf("provider error leaked %q: %s", secret, got) }
	}
	if !strings.Contains(got, "[REDACTED]") { t.Fatalf("redacted marker missing: %s", got) }
}
