package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/app"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

func configRequestFromDisplay(c safeConfigResponse) configUpdateRequest {
	p := c.Providers
	customs := make([]customConfigUpdate, 0, len(p.Custom))
	for _, v := range p.Custom {
		customs = append(customs, customConfigUpdate{ID: v.ID, Name: v.Name, Type: v.Type, Enabled: v.Enabled, BaseURL: v.BaseURL, MirrorURLs: v.MirrorURLs, RequestIntervalSeconds: v.RequestIntervalSeconds, TimeoutSeconds: v.TimeoutSeconds, CooldownSeconds: v.CooldownSeconds})
	}
	return configUpdateRequest{Revision: c.Revision, Settings: &c.Settings, Providers: &providerConfigUpdate{OpenSubtitles: &endpointConfigUpdate{Enabled: p.OpenSubtitles.Enabled, BaseURL: p.OpenSubtitles.BaseURL}, ASSRT: &endpointConfigUpdate{Enabled: p.ASSRT.Enabled, BaseURL: p.ASSRT.BaseURL}, SubHD: &subHDConfigUpdate{Enabled: p.SubHD.Enabled, BaseURL: p.SubHD.BaseURL, MirrorURLs: p.SubHD.MirrorURLs, RequestIntervalSeconds: p.SubHD.RequestIntervalSeconds, TimeoutSeconds: p.SubHD.TimeoutSeconds, CooldownSeconds: p.SubHD.CooldownSeconds}, Custom: customs, Removed: p.Removed, SearchOrder: p.SearchOrder, DownloadOrder: p.DownloadOrder}}
}
func TestConfigModelsRejectDisplayAndInjectedSecretFields(t *testing.T) {
	c := app.Config{Providers: model.ProviderSettings{ASSRT: model.ASSRTSettings{BaseURL: "https://example.test?token=url-canary", Token: "field-canary"}}}
	display := toSafeConfigResponse(c, 7)
	body, err := json.Marshal(display)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(body, []byte("canary")) || bytes.Contains(body, []byte("REDACTED")) {
		t.Fatal("display contains a secret or a misleading placeholder")
	}
	decode := func(body []byte) (configUpdateRequest, error) {
		var r configUpdateRequest
		err := decodeJSON(httptest.NewRequest(http.MethodPut, "/api/admin/config", bytes.NewReader(body)), &r)
		return r, err
	}
	if _, err := decode(body); err == nil {
		t.Fatal("GET display object accepted as PUT request")
	}
	payload, err := json.Marshal(configRequestFromDisplay(display))
	if err != nil {
		t.Fatal(err)
	}
	r, err := decode(payload)
	if err != nil {
		t.Fatal(err)
	}
	config, err := r.publicConfig()
	if err != nil {
		t.Fatal(err)
	}
	if r.Revision != 7 || config.Providers.ASSRT.BaseURL != "https://example.test" || config.Providers.ASSRT.Token != "" {
		t.Fatal("incorrect public request conversion")
	}
	injected := strings.Replace(string(payload), `"assrt":{`, `"assrt":{"token":"injected",`, 1)
	if _, err := decode([]byte(injected)); err == nil {
		t.Fatal("injected token field accepted")
	}
	r.Revision = 0
	if _, err := r.publicConfig(); err == nil {
		t.Fatal("missing revision accepted")
	}
}
