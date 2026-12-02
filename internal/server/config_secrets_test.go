package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/app"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

func TestAdminConfigNeverReturnsProviderSecretValues(t *testing.T) {
	application, err := app.Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()

	config := application.Configuration()
	config.Settings.ProxyURL = "http://proxy-user:proxy-password@proxy.example:8080?token=proxy-token-canary"
	config.Providers.OpenSubtitles.BaseURL = "https://opensubtitles-user:opensubtitles-pass@api.example.test/v1?api_key=opensubtitles-url-key-canary#opensubtitles-fragment-canary"
	config.Providers.ASSRT.BaseURL = "https://assrt.example.test/api?access_token=assrt-url-token-canary"
	config.Providers.SubHD.BaseURL = "https://subhd.example.test?cookie=subhd-url-cookie-canary"
	config.Providers.SubHD.MirrorURLs = []string{"https://mirror.example.test?auth=mirror-url-auth-canary"}
	config.Providers.OpenSubtitles.Username = "opensubtitles-account-canary"
	config.Providers.OpenSubtitles.APIKey = "opensubtitles-api-canary"
	config.Providers.OpenSubtitles.Password = "opensubtitles-password-canary"
	config.Providers.ASSRT.Token = "assrt-token-canary"
	config.Providers.SubHD.Cookie = "subhd-cookie-canary"
	config.Providers.Custom = []model.CustomProviderSettings{{
		ID: "custom-canary", Name: "Custom Canary", Type: "opensubtitles",
		Enabled: true, BaseURL: "https://custom-url-user:custom-url-pass@provider.example/api?client_secret=custom-url-secret-canary",
		MirrorURLs: []string{"https://custom-mirror.example.test?x-api-key=custom-mirror-key-canary"},
		Cookie:     "custom-cookie-canary", Token: "custom-token-canary",
		APIKey: "custom-api-canary", Username: "custom-account-name",
		Password: "custom-password-canary",
	}}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}

	testServer := httptest.NewServer(New(application, "test", nil).Handler())
	defer testServer.Close()
	response, err := http.Get(testServer.URL + "/api/admin/config")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{
		"opensubtitles-api-canary", "opensubtitles-password-canary",
		"assrt-token-canary", "subhd-cookie-canary",
		"proxy-user", "proxy-password", "proxy-token-canary",
		"custom-cookie-canary", "custom-token-canary", "custom-api-canary", "custom-password-canary", "custom-account-name", "opensubtitles-account-canary",
		"opensubtitles-user", "opensubtitles-pass", "opensubtitles-url-key-canary", "opensubtitles-fragment-canary",
		"assrt-url-token-canary", "subhd-url-cookie-canary", "mirror-url-auth-canary",
		"custom-url-user", "custom-url-pass", "custom-url-secret-canary", "custom-mirror-key-canary",
	} {
		if bytes.Contains(body, []byte(secret)) || strings.Contains(string(body), secret) {
			t.Fatalf("admin config leaked provider secret %q: %s", secret, body)
		}
	}
	for _, flag := range []string{
		"\"api_key_configured\":true",
		"\"username_configured\":true",
		"\"password_configured\":true",
		"\"token_configured\":true",
		"\"cookie_configured\":true",
		"\"proxy_credentials_configured\":true",
		"\"proxy_url\":\"http://proxy.example:8080\"",
	} {
		if !bytes.Contains(body, []byte(flag)) {
			t.Fatalf("admin config did not report secret presence %s: %s", flag, body)
		}
	}

	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatal(err)
	}
	// A GET response is not a PUT DTO; project only editable fields explicitly.
	var display safeConfigResponse
	if err := json.Unmarshal(envelope.Data, &display); err != nil {
		t.Fatal(err)
	}
	request := configRequestFromDisplay(display)
	requestBody, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	updateRequest := httptest.NewRequest(http.MethodPut, "/api/admin/config", bytes.NewReader(requestBody))
	updateRequest.Header.Set("Content-Type", "application/json")
	updateResponse := httptest.NewRecorder()
	New(application, "test", nil).Handler().ServeHTTP(updateResponse, updateRequest)
	if updateResponse.Code != http.StatusOK {
		t.Fatalf("saving secret-safe config response returned %d: %s", updateResponse.Code, updateResponse.Body.String())
	}
	for _, secret := range []string{
		"opensubtitles-api-canary", "opensubtitles-password-canary",
		"assrt-token-canary", "subhd-cookie-canary",
		"proxy-user", "proxy-password", "proxy-token-canary",
	} {
		if bytes.Contains(updateResponse.Body.Bytes(), []byte(secret)) {
			t.Fatalf("config update response leaked provider/proxy secret %q", secret)
		}
	}
	persisted := application.Configuration()
	if persisted.Providers.OpenSubtitles.Username != "opensubtitles-account-canary" ||
		persisted.Providers.Custom[0].Username != "custom-account-name" ||
		persisted.Providers.OpenSubtitles.APIKey != "opensubtitles-api-canary" ||
		persisted.Providers.OpenSubtitles.Password != "opensubtitles-password-canary" ||
		persisted.Providers.ASSRT.Token != "assrt-token-canary" ||
		persisted.Providers.SubHD.Cookie != "subhd-cookie-canary" {
		t.Fatal("saving the secret-safe config response erased stored provider credentials")
	}
	if !strings.Contains(persisted.Settings.ProxyURL, "proxy-user:proxy-password@") ||
		!strings.Contains(persisted.Settings.ProxyURL, "token=proxy-token-canary") {
		t.Fatalf("saving the secret-safe config response erased proxy credentials: %q", persisted.Settings.ProxyURL)
	}
	var nested map[string]any
	if err := json.Unmarshal(requestBody, &nested); err != nil {
		t.Fatal(err)
	}
	nested["revision"] = float64(display.Revision + 1)
	providers := nested["providers"].(map[string]any)
	openSub := providers["opensubtitles"].(map[string]any)
	openSub["username"] = "nested-username-bypass-canary"
	openSub["api_key"] = "nested-api-key-bypass-canary"
	custom := providers["custom"].([]any)[0].(map[string]any)
	custom["username"] = "nested-custom-username-bypass-canary"
	custom["password"] = "nested-custom-password-bypass-canary"
	bypassBody, err := json.Marshal(nested)
	if err != nil {
		t.Fatal(err)
	}
	bypassRequest := httptest.NewRequest(http.MethodPut, "/api/admin/config", bytes.NewReader(bypassBody))
	bypassRequest.Header.Set("Content-Type", "application/json")
	bypassResponse := httptest.NewRecorder()
	New(application, "test", nil).Handler().ServeHTTP(bypassResponse, bypassRequest)
	if bypassResponse.Code != http.StatusBadRequest {
		t.Fatalf("generic config API accepted nested credential injection: %d %s", bypassResponse.Code, bypassResponse.Body.String())
	}
	if application.Configuration().Providers.OpenSubtitles.Username != "opensubtitles-account-canary" || application.Configuration().Providers.Custom[0].Username != "custom-account-name" {
		t.Fatal("rejected nested credential update changed stored usernames")
	}
	if persisted.Providers.OpenSubtitles.BaseURL != "https://opensubtitles-user:opensubtitles-pass@api.example.test/v1?api_key=opensubtitles-url-key-canary#opensubtitles-fragment-canary" ||
		persisted.Providers.ASSRT.BaseURL != "https://assrt.example.test/api?access_token=assrt-url-token-canary" ||
		persisted.Providers.SubHD.BaseURL != "https://subhd.example.test?cookie=subhd-url-cookie-canary" ||
		len(persisted.Providers.SubHD.MirrorURLs) != 1 || persisted.Providers.SubHD.MirrorURLs[0] != "https://mirror.example.test?auth=mirror-url-auth-canary" ||
		persisted.Providers.Custom[0].BaseURL != "https://custom-url-user:custom-url-pass@provider.example/api?client_secret=custom-url-secret-canary" ||
		len(persisted.Providers.Custom[0].MirrorURLs) != 1 || persisted.Providers.Custom[0].MirrorURLs[0] != "https://custom-mirror.example.test?x-api-key=custom-mirror-key-canary" {
		t.Fatalf("saving the secret-safe config response erased provider URL credentials: %+v", persisted.Providers)
	}
}
