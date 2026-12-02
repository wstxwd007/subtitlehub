package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/wstxwd007/subtitlehub/internal/app"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

type providerCredentialStatus struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	Configured map[string]bool `json:"configured"`
}

func credentialStatus(settings model.ProviderSettings) []providerCredentialStatus {
	result := []providerCredentialStatus{
		{ID: "subhd", Type: "subhd", Configured: map[string]bool{"cookie": strings.TrimSpace(settings.SubHD.Cookie) != "", "base_url": app.URLContainsCredentials(settings.SubHD.BaseURL)}},
		{ID: "assrt", Type: "assrt", Configured: map[string]bool{"token": strings.TrimSpace(settings.ASSRT.Token) != "", "base_url": app.URLContainsCredentials(settings.ASSRT.BaseURL)}},
		{ID: "opensubtitles", Type: "opensubtitles", Configured: map[string]bool{"api_key": strings.TrimSpace(settings.OpenSubtitles.APIKey) != "", "username": strings.TrimSpace(settings.OpenSubtitles.Username) != "", "password": strings.TrimSpace(settings.OpenSubtitles.Password) != "", "base_url": app.URLContainsCredentials(settings.OpenSubtitles.BaseURL)}},
	}
	for i, mirror := range settings.SubHD.MirrorURLs {
		result[0].Configured["mirror_url_"+strconv.Itoa(i)] = app.URLContainsCredentials(mirror)
	}
	for _, provider := range settings.Custom {
		fields := map[string]bool{"base_url": app.URLContainsCredentials(provider.BaseURL)}
		for i, mirror := range provider.MirrorURLs {
			fields["mirror_url_"+strconv.Itoa(i)] = app.URLContainsCredentials(mirror)
		}
		switch provider.Type {
		case "subhd":
			fields["cookie"] = strings.TrimSpace(provider.Cookie) != ""
		case "assrt":
			fields["token"] = strings.TrimSpace(provider.Token) != ""
		case "opensubtitles":
			fields["api_key"] = strings.TrimSpace(provider.APIKey) != ""
			fields["username"] = strings.TrimSpace(provider.Username) != ""
			fields["password"] = strings.TrimSpace(provider.Password) != ""
		}
		result = append(result, providerCredentialStatus{ID: provider.ID, Type: provider.Type, Configured: fields})
	}
	return result
}

func (s *Server) providerCredentialStatuses(w http.ResponseWriter, r *http.Request) {
	config, revision := s.app.ConfigurationSnapshot()
	statuses := credentialStatus(config.Providers)
	statuses = append(statuses, providerCredentialStatus{ID: "@proxy", Type: "proxy", Configured: map[string]bool{"url": app.URLContainsCredentials(config.Settings.ProxyURL)}})
	writeAPI(w, http.StatusOK, map[string]any{"providers": statuses, "revision": revision})
}

func (s *Server) updateProviderCredential(w http.ResponseWriter, r *http.Request) {
	providerID := strings.TrimSpace(r.PathValue("id"))
	var request struct {
		Revision uint64 `json:"revision"`
		Field    string `json:"field"`
		Action   string `json:"action"`
		Value    string `json:"value"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, errors.New("invalid credential request"))
		return
	}
	if err := s.app.UpdateProviderCredentialAtRevision(providerID, request.Field, request.Action, request.Value, request.Revision); err != nil {
		if errors.Is(err, app.ErrConfigurationConflict) {
			writeAPIError(w, http.StatusConflict, errors.New("配置已变化，请重新加载后再试"))
			return
		}
		writeAPIError(w, http.StatusBadRequest, errors.New("Provider 凭据更新失败"))
		return
	}
	config, revision := s.app.ConfigurationSnapshot()
	statuses := credentialStatus(config.Providers)
	statuses = append(statuses, providerCredentialStatus{ID: "@proxy", Type: "proxy", Configured: map[string]bool{"url": app.URLContainsCredentials(config.Settings.ProxyURL)}})
	writeAPI(w, http.StatusOK, map[string]any{"providers": statuses, "revision": revision})
}
