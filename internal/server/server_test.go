package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/app"
	"github.com/wstxwd007/subtitlehub/internal/model"
	"github.com/wstxwd007/subtitlehub/internal/store"
)

func TestPopcornCompatibilityAPIIsRemoved(t *testing.T) {
	application, err := app.Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	testServer := httptest.NewServer(New(application, "test", nil).Handler())
	defer testServer.Close()

	response, err := http.Get(testServer.URL + "/v1/user/quota")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("removed compatibility API returned %d, want 404", response.StatusCode)
	}

	response, err = http.Get(testServer.URL + "/api/admin/overview")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var payload struct {
		Data map[string]any `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if _, exists := payload.Data["api_key"]; exists {
		t.Fatal("admin overview still exposes removed access key")
	}

	configResponse, err := http.Get(testServer.URL + "/api/admin/config")
	if err != nil {
		t.Fatal(err)
	}
	defer configResponse.Body.Close()
	var configPayload struct {
		Data map[string]any `json:"data"`
	}
	if err := json.NewDecoder(configResponse.Body).Decode(&configPayload); err != nil {
		t.Fatal(err)
	}
	settings, _ := configPayload.Data["settings"].(map[string]any)
	for _, obsolete := range []string{"account_username", "account_password_hash", "account_salt", "account_password"} {
		_, topLevelExists := configPayload.Data[obsolete]
		_, settingsExists := settings[obsolete]
		if topLevelExists || settingsExists {
			t.Fatalf("admin config still exposes obsolete account field %q", obsolete)
		}
	}
}

func TestWebEntryPointIsNeverServedFromStaleCache(t *testing.T) {
	application, err := app.Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	testServer := httptest.NewServer(New(application, "0.2.24-test", nil).Handler())
	defer testServer.Close()

	response, err := http.Get(testServer.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("web entry point returned %d", response.StatusCode)
	}
	if cacheControl := response.Header.Get("Cache-Control"); !strings.Contains(cacheControl, "no-store") {
		t.Fatalf("web entry point cache policy = %q, want no-store", cacheControl)
	}
	if version := response.Header.Get("X-SubtitleHub-Version"); version != "0.2.24-test" {
		t.Fatalf("version header = %q", version)
	}
	bundle := response.Header.Get("X-SubtitleHub-Web-Bundle")
	if !strings.HasPrefix(bundle, "index-") || !strings.HasSuffix(bundle, ".js") {
		t.Fatalf("web bundle header = %q", bundle)
	}
	response.Body.Close()

	overviewResponse, err := http.Get(testServer.URL + "/api/admin/overview")
	if err != nil {
		t.Fatal(err)
	}
	defer overviewResponse.Body.Close()
	var payload struct {
		Data struct {
			Version   string `json:"version"`
			WebBundle string `json:"web_bundle"`
		} `json:"data"`
	}
	if err := json.NewDecoder(overviewResponse.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Data.Version != "0.2.24-test" || payload.Data.WebBundle != bundle {
		t.Fatalf("overview identity = %+v, header bundle = %q", payload.Data, bundle)
	}
}

func TestAdminEmptyCollectionsAreJSONArrays(t *testing.T) {
	application, err := app.Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	testServer := httptest.NewServer(New(application, "test", nil).Handler())
	defer testServer.Close()

	for _, path := range []string{"/api/admin/tasks", "/api/admin/downloads"} {
		response, requestErr := http.Get(testServer.URL + path)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		var payload struct {
			Data json.RawMessage `json:"data"`
		}
		decodeErr := json.NewDecoder(response.Body).Decode(&payload)
		response.Body.Close()
		if decodeErr != nil {
			t.Fatal(decodeErr)
		}
		if string(payload.Data) != "[]" {
			t.Fatalf("%s data = %s, want []", path, payload.Data)
		}
	}

	response, err := http.Get(testServer.URL + "/api/admin/overview")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var payload struct {
		Data struct {
			RecentTasks json.RawMessage `json:"recent_tasks"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if string(payload.Data.RecentTasks) != "[]" {
		t.Fatalf("overview recent_tasks = %s, want []", payload.Data.RecentTasks)
	}
}

func TestAdminMediaLibrary(t *testing.T) {
	root := t.TempDir()
	dataDirectory := filepath.Join(root, "data")
	mediaDirectory := filepath.Join(root, "media")
	if err := os.MkdirAll(mediaDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	videoPath := filepath.Join(mediaDirectory, "Breaking.Bad.S05E14.1080p.WEB-DL.mkv")
	if err := os.WriteFile(videoPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	application, err := app.Open(dataDirectory, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{mediaDirectory}
	config.Providers.ASSRT.Enabled = false
	config.Providers.OpenSubtitles.Enabled = false
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	if _, err := application.MediaLibrary(context.Background()); err != nil {
		t.Fatal(err)
	}

	testServer := httptest.NewServer(New(application, "test", nil).Handler())
	defer testServer.Close()
	response, err := http.Get(testServer.URL + "/api/admin/media")
	if err != nil {
		t.Fatal(err)
	}
	var libraryPayload struct {
		OK   bool `json:"ok"`
		Data struct {
			TotalVideos    int `json:"total_videos"`
			MissingChinese int `json:"missing_chinese"`
		} `json:"data"`
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(body, []byte(`"subtitles":null`)) || !bytes.Contains(body, []byte(`"subtitles":[]`)) {
		t.Fatalf("media API must return subtitles as an array: %s", body)
	}
	if bytes.Contains(body, []byte(`"embedded_subtitles":null`)) || !bytes.Contains(body, []byte(`"embedded_subtitles":[]`)) ||
		bytes.Contains(body, []byte(`"genres":null`)) || !bytes.Contains(body, []byte(`"genres":[]`)) {
		t.Fatalf("media API required collections must be arrays: %s", body)
	}
	if err := json.Unmarshal(body, &libraryPayload); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !libraryPayload.OK || libraryPayload.Data.TotalVideos != 1 || libraryPayload.Data.MissingChinese != 1 {
		t.Fatalf("unexpected media library response: status=%d payload=%+v", response.StatusCode, libraryPayload)
	}

}

func TestFreshAdminAPIsNeverExposeRequiredCollectionsAsNull(t *testing.T) {
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	application, err := app.Open(filepath.Join(root, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{mediaRoot}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	testServer := httptest.NewServer(New(application, "test", nil).Handler())
	defer testServer.Close()

	checks := map[string][]string{
		"/api/admin/overview":  {`"provider_status":null`, `"recent_tasks":null`},
		"/api/admin/config":    {`"media_roots":null`, `"manual_only_directories":null`, `"preferred_languages":null`, `"preferred_formats":null`, `"mirror_urls":null`, `"custom":null`, `"removed_providers":null`, `"search_order":null`, `"download_order":null`},
		"/api/admin/media":     {`"roots":null`, `"items":null`},
		"/api/admin/tasks":     {`"data":null`},
		"/api/admin/downloads": {`"data":null`},
		"/api/admin/subtitles": {`"items":null`},
		"/api/admin/directories?path=" + url.QueryEscape(mediaRoot): {`"roots":null`, `"entries":null`},
	}
	for endpoint, forbidden := range checks {
		response, requestErr := http.Get(testServer.URL + endpoint)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		body, readErr := io.ReadAll(response.Body)
		response.Body.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s returned %d: %s", endpoint, response.StatusCode, body)
		}
		for _, pattern := range forbidden {
			if bytes.Contains(body, []byte(pattern)) {
				t.Fatalf("%s exposed required collection as null (%s): %s", endpoint, pattern, body)
			}
		}
	}

	searchResponse, err := http.Post(
		testServer.URL+"/api/admin/search",
		"application/json",
		strings.NewReader(`{"query":"Avatar","languages":"zh-cn"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	searchBody, err := io.ReadAll(searchResponse.Body)
	searchResponse.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if searchResponse.StatusCode != http.StatusOK || bytes.Contains(searchBody, []byte(`"results":null`)) ||
		bytes.Contains(searchBody, []byte(`"provider_errors":null`)) || !bytes.Contains(searchBody, []byte(`"results":[]`)) {
		t.Fatalf("empty search collections violated the API contract: status=%d body=%s", searchResponse.StatusCode, searchBody)
	}
}

func TestUIRenderErrorDiagnosticEndpoint(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	application, err := app.Open(t.TempDir(), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	testServer := httptest.NewServer(New(application, "test", logger).Handler())
	defer testServer.Close()

	requestBody := strings.NewReader(`{"section":"task","entity_id":"task-17","message":"unexpected field; token=top-secret; Authorization: Bearer jwt-secret"}`)
	response, err := http.Post(testServer.URL+"/api/admin/ui/render-error", "application/json", requestBody)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("render error endpoint returned %d, want 202", response.StatusCode)
	}
	if output := logs.String(); !strings.Contains(output, "WEB_UI_RENDER_ERROR") || !strings.Contains(output, "task-17") {
		t.Fatalf("render error was not written to the diagnostic log: %s", output)
	}
	if output := logs.String(); strings.Contains(output, "top-secret") || strings.Contains(output, "jwt-secret") {
		t.Fatalf("render diagnostics exposed a secret: %s", output)
	}

	invalid, err := http.Post(testServer.URL+"/api/admin/ui/render-error", "application/json", strings.NewReader(`{"section":"task"}`))
	if err != nil {
		t.Fatal(err)
	}
	invalid.Body.Close()
	if invalid.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid render error returned %d, want 400", invalid.StatusCode)
	}
}

func TestAdminMediaReturnsImmediatelyWhileBackgroundIndexBuilds(t *testing.T) {
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media", "电影")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaRoot, "Arrival.2016.mkv"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	application, err := app.Open(filepath.Join(root, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{mediaRoot}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	testServer := httptest.NewServer(New(application, "test", nil).Handler())
	defer testServer.Close()

	started := time.Now()
	response, err := http.Get(testServer.URL + "/api/admin/media")
	if err != nil {
		t.Fatal(err)
	}
	var first struct {
		Data struct {
			IndexReady bool `json:"index_ready"`
			Refreshing bool `json:"refreshing"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&first); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("cached media request blocked for %v", elapsed)
	}
	if first.Data.IndexReady || !first.Data.Refreshing {
		t.Fatalf("first response did not expose background build state: %+v", first.Data)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		response, err = http.Get(testServer.URL + "/api/admin/media/refresh")
		if err != nil {
			t.Fatal(err)
		}
		var status struct {
			Data struct {
				Running bool   `json:"running"`
				Phase   string `json:"phase"`
			} `json:"data"`
		}
		if err := json.NewDecoder(response.Body).Decode(&status); err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if !status.Data.Running {
			if status.Data.Phase != "complete" {
				t.Fatalf("background media build ended in %q", status.Data.Phase)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("background media build did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}

	response, err = http.Get(testServer.URL + "/api/admin/media")
	if err != nil {
		t.Fatal(err)
	}
	var finished struct {
		Data struct {
			IndexReady  bool `json:"index_ready"`
			TotalVideos int  `json:"total_videos"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&finished); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if !finished.Data.IndexReady || finished.Data.TotalVideos != 1 {
		t.Fatalf("completed media index unavailable: %+v", finished.Data)
	}
}

func TestAdminDirectoryBrowserAndMediaImageAreRestricted(t *testing.T) {
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media")
	movieDirectory := filepath.Join(mediaRoot, "电影", "Arrival (2016)")
	if err := os.MkdirAll(movieDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	posterPath := filepath.Join(movieDirectory, "poster.jpg")
	if err := os.WriteFile(posterPath, []byte("poster-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	application, err := app.Open(filepath.Join(root, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Settings.MediaRoots = []string{mediaRoot}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	testServer := httptest.NewServer(New(application, "test", nil).Handler())
	defer testServer.Close()

	response, err := http.Get(testServer.URL + "/api/admin/directories?path=" + url.QueryEscape(mediaRoot))
	if err != nil {
		t.Fatal(err)
	}
	var listingPayload struct {
		OK   bool `json:"ok"`
		Data struct {
			Entries []struct {
				Name string `json:"name"`
			} `json:"entries"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&listingPayload); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !listingPayload.OK || len(listingPayload.Data.Entries) != 1 || listingPayload.Data.Entries[0].Name != "电影" {
		t.Fatalf("unexpected directory response: status=%d payload=%+v", response.StatusCode, listingPayload)
	}

	response, err = http.Get(testServer.URL + "/api/admin/media/image?path=" + url.QueryEscape(posterPath))
	if err != nil {
		t.Fatal(err)
	}
	imageBody, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK || string(imageBody) != "poster-bytes" {
		t.Fatalf("unexpected image response: status=%d body=%q err=%v", response.StatusCode, imageBody, err)
	}

	outsidePath := filepath.Join(root, "outside.jpg")
	if err := os.WriteFile(outsidePath, []byte("private"), 0o644); err != nil {
		t.Fatal(err)
	}
	response, err = http.Get(testServer.URL + "/api/admin/media/image?path=" + url.QueryEscape(outsidePath))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("image outside configured roots returned %d, want 404", response.StatusCode)
	}
}

func TestAdminSearchEmptyResultContractAndSingleProviderCheck(t *testing.T) {
	application, err := app.Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	config := application.Configuration()
	config.Providers.SubHD.Enabled = false
	config.Providers.ASSRT.Enabled = false
	config.Providers.OpenSubtitles.Enabled = false
	config.Providers.Removed = []string{"subhd", "assrt", "opensubtitles"}
	config.Settings.MinimumMatchGrade = model.MatchGradeB
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	testServer := httptest.NewServer(New(application, "test", nil).Handler())
	defer testServer.Close()

	requestBody, _ := json.Marshal(map[string]any{"query": "Mission Impossible", "languages": "zh-cn"})
	response, err := http.Post(testServer.URL+"/api/admin/search", "application/json", bytes.NewReader(requestBody))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		OK   bool `json:"ok"`
		Data struct {
			Results           json.RawMessage   `json:"results"`
			ProviderErrors    map[string]string `json:"provider_errors"`
			ProviderNames     map[string]string `json:"provider_names"`
			MinimumScore      int               `json:"minimum_score"`
			MinimumMatchGrade model.MatchGrade  `json:"minimum_match_grade"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !payload.OK || string(payload.Data.Results) != "[]" ||
		payload.Data.ProviderErrors == nil || payload.Data.ProviderNames == nil || len(payload.Data.ProviderNames) != 0 ||
		payload.Data.MinimumScore != 50 || payload.Data.MinimumMatchGrade != model.MatchGradeB {
		t.Fatalf("unexpected empty search contract: status=%d payload=%+v", response.StatusCode, payload)
	}

	response, err = http.Post(testServer.URL+"/api/admin/providers/assrt/test", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("removed provider check returned %d, want 404", response.StatusCode)
	}
}

func TestAdminMediaUploadAcceptsBrowserMultipart(t *testing.T) {
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media", "电影")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	videoPath := filepath.Join(mediaRoot, "Arrival.2016.mkv")
	if err := os.WriteFile(videoPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	application, err := app.Open(filepath.Join(root, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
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
	testServer := httptest.NewServer(New(application, "test", nil).Handler())
	defer testServer.Close()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("video_path", videoPath)
	_ = writer.WriteField("scope", "video")
	_ = writer.WriteField("language", "zh-CN")
	part, err := writer.CreateFormFile("files", "Arrival.zh.srt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕\n"))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPost, testServer.URL+"/api/admin/media/upload", &body)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var payload struct {
		OK   bool `json:"ok"`
		Data struct {
			Uploaded int `json:"uploaded"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || !payload.OK || payload.Data.Uploaded != 1 {
		t.Fatalf("unexpected upload response: status=%d payload=%+v", response.StatusCode, payload)
	}
	if _, err := os.Stat(filepath.Join(mediaRoot, "Arrival.2016.zh-CN.srt")); err != nil {
		t.Fatalf("uploaded subtitle not saved beside video: %v", err)
	}
}

func TestAdminSubtitleInventoryAndDelete(t *testing.T) {
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media", "电影")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	videoPath := filepath.Join(mediaRoot, "Arrival.2016.mkv")
	subtitlePath := filepath.Join(mediaRoot, "Arrival.2016.zh-CN.srt")
	if err := os.WriteFile(videoPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(subtitlePath, []byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	application, err := app.Open(filepath.Join(root, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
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
	testServer := httptest.NewServer(New(application, "test", nil).Handler())
	defer testServer.Close()

	response, err := http.Get(testServer.URL + "/api/admin/subtitles")
	if err != nil {
		t.Fatal(err)
	}
	var inventory struct {
		OK   bool `json:"ok"`
		Data struct {
			Total int `json:"total"`
			Items []struct {
				SubtitlePath string `json:"subtitle_path"`
				CanDelete    bool   `json:"can_delete"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&inventory); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !inventory.OK || inventory.Data.Total != 1 ||
		len(inventory.Data.Items) != 1 || !inventory.Data.Items[0].CanDelete {
		t.Fatalf("unexpected subtitle inventory: status=%d payload=%+v", response.StatusCode, inventory)
	}

	requestBody, _ := json.Marshal(map[string]any{"items": []map[string]string{{
		"video_path": videoPath, "subtitle_path": subtitlePath,
	}}})
	response, err = http.Post(testServer.URL+"/api/admin/subtitles/delete", "application/json", bytes.NewReader(requestBody))
	if err != nil {
		t.Fatal(err)
	}
	var deleted struct {
		OK   bool `json:"ok"`
		Data struct {
			Deleted int `json:"deleted"`
			Failed  int `json:"failed"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&deleted); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !deleted.OK || deleted.Data.Deleted != 1 || deleted.Data.Failed != 0 {
		t.Fatalf("unexpected subtitle delete response: status=%d payload=%+v", response.StatusCode, deleted)
	}
	if _, err := os.Stat(subtitlePath); !os.IsNotExist(err) {
		t.Fatalf("subtitle was not deleted: %v", err)
	}
}

func TestMediaBrowserDiagnosticsCorrelateNavigationStateAndRender(t *testing.T) {
	application, err := app.Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	testServer := httptest.NewServer(New(application, "test", logger).Handler())
	defer testServer.Close()

	events := []map[string]any{
		{"event": "nav", "nav_id": "MB-test-1", "title": "疯狂海盗团2", "from": "/media/电影", "to": "/media/电影/疯狂海盗团2"},
		{"event": "state", "nav_id": "MB-test-1", "current_path": "/media/电影/疯狂海盗团2",
			"catalog_items": 1, "scope_items": 1, "filtered_items": 1, "scope_units": 1,
			"folders": 0, "active_units": 0, "groups": 0, "expected_cards": 0, "inconsistent": true,
			"candidates": []map[string]string{{"path": "/media/电影/疯狂海盗团2/BDMV/STREAM/00000.m2ts", "kind": "movie"}}},
		{"event": "render", "nav_id": "MB-test-1", "groups": 0, "expected_cards": 1, "operation_cards": 0, "inconsistent": true},
	}
	for _, event := range events {
		body, _ := json.Marshal(event)
		response, requestErr := http.Post(testServer.URL+"/api/admin/media/browser-event", "application/json", bytes.NewReader(body))
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusAccepted {
			t.Fatalf("diagnostic event returned %d", response.StatusCode)
		}
	}

	output := logs.String()
	for _, marker := range []string{
		"MEDIA_BROWSER_NAV", "MEDIA_BROWSER_API", "MEDIA_BROWSER_STATE",
		"MEDIA_BROWSER_INCONSISTENCY", "MEDIA_BROWSER_UNIT_DROPPED", "MEDIA_BROWSER_RENDER",
	} {
		if !strings.Contains(output, marker) {
			t.Fatalf("diagnostic log missing %s:\n%s", marker, output)
		}
	}
	if count := strings.Count(output, "nav_id=MB-test-1"); count < 6 {
		t.Fatalf("navigation id was not carried through the diagnostic chain (%d):\n%s", count, output)
	}
}

func TestStaticFallbackOnlyAllowsGetAndHead(t *testing.T) {
	application, err := app.Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()

	handler := New(application, "test", nil).Handler()
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions} {
		request := httptest.NewRequest(method, "/", nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s / returned %d, want 405", method, response.Code)
		}
		if allow := response.Header().Get("Allow"); allow != "GET, HEAD" {
			t.Errorf("%s / Allow = %q, want GET, HEAD", method, allow)
		}
	}

	request := httptest.NewRequest(http.MethodHead, "/", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("HEAD / returned %d, want 200", response.Code)
	}
	if response.Body.Len() != 0 {
		t.Fatalf("HEAD / returned %d bytes, want an empty body", response.Body.Len())
	}
}

func TestAdminDownloadsReturnsMultiPageHistory(t *testing.T) {
	dataDir := t.TempDir()
	seedStore, err := store.Open(filepath.Join(dataDir, "subtitlehub.db"))
	if err != nil {
		t.Fatal(err)
	}
	baseTime := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	downloads := make([]model.DownloadRecord, 0, 25)
	for i := 0; i < 25; i++ {
		downloads = append(downloads, model.DownloadRecord{
			ID:        fmt.Sprintf("dl-%02d", i+1),
			Name:      fmt.Sprintf("movie-%02d.zh-CN.srt", i+1),
			Provider:  "assrt",
			Client:    "web",
			CreatedAt: baseTime.Add(time.Duration(i) * time.Minute),
		})
	}
	if err := seedStore.Save(model.State{Downloads: downloads}); err != nil {
		seedStore.Close()
		t.Fatal(err)
	}
	if err := seedStore.Close(); err != nil {
		t.Fatal(err)
	}

	application, err := app.Open(dataDir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()

	testServer := httptest.NewServer(New(application, "test", nil).Handler())
	defer testServer.Close()

	response, err := http.Get(testServer.URL + "/api/admin/downloads")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/admin/downloads returned %d, want 200", response.StatusCode)
	}

	var payload struct {
		OK   bool                   `json:"ok"`
		Data []model.DownloadRecord `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if !payload.OK || len(payload.Data) != 25 {
		t.Fatalf("downloads payload ok=%v len=%d, want ok=true len=25", payload.OK, len(payload.Data))
	}
	if payload.Data[0].ID != "dl-01" || payload.Data[24].ID != "dl-25" {
		t.Fatalf("unexpected download history boundaries: first=%s last=%s", payload.Data[0].ID, payload.Data[24].ID)
	}
}
