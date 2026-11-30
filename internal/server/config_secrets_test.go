package server

import (
	"bytes"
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
	config.Providers.OpenSubtitles.APIKey = "opensubtitles-api-canary"
	config.Providers.OpenSubtitles.Password = "opensubtitles-password-canary"
	config.Providers.ASSRT.Token = "assrt-token-canary"
	config.Providers.SubHD.Cookie = "subhd-cookie-canary"
	config.Providers.Custom = []model.CustomProviderSettings{{
		ID: "custom-canary", Name: "Custom Canary", Type: "opensubtitles",
		Enabled: true, BaseURL: "https://provider.example",
		Cookie: "custom-cookie-canary", Token: "custom-token-canary",
		APIKey: "custom-api-canary", Username: "custom-user",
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
		"custom-cookie-canary", "custom-token-canary", "custom-api-canary", "custom-password-canary",
	} {
		if bytes.Contains(body, []byte(secret)) || strings.Contains(string(body), secret) {
			t.Fatalf("admin config leaked provider secret %q: %s", secret, body)
		}
	}
	for _, flag := range []string{
		"\"api_key_configured\":true",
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
}
