package server

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wstxwd007/subtitlehub/internal/app"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

type safeConfigResponse struct {
	Settings model.Settings `json:"settings"`
	ProxyCredentialsConfigured bool `json:"proxy_credentials_configured"`
	Providers safeProviderSettings `json:"providers"`
}

type safeProviderSettings struct {
	OpenSubtitles safeOpenSubtitlesSettings `json:"opensubtitles"`
	ASSRT         safeASSRTSettings         `json:"assrt"`
	SubHD         safeSubHDSettings         `json:"subhd"`
	Custom        []safeCustomProviderSettings `json:"custom"`
	Removed       []string `json:"removed_providers"`
	SearchOrder   []string `json:"search_order"`
	DownloadOrder []string `json:"download_order"`
}

type safeOpenSubtitlesSettings struct {
	Enabled bool `json:"enabled"`
	BaseURL string `json:"base_url"`
	APIKey string `json:"-"`
	APIKeyConfigured bool `json:"api_key_configured"`
	Username string `json:"-"`
	UsernameConfigured bool `json:"username_configured"`
	Password string `json:"-"`
	PasswordConfigured bool `json:"password_configured"`
}

type safeASSRTSettings struct {
	Enabled bool `json:"enabled"`
	BaseURL string `json:"base_url"`
	Token string `json:"-"`
	TokenConfigured bool `json:"token_configured"`
}

type safeSubHDSettings struct {
	Enabled bool `json:"enabled"`
	BaseURL string `json:"base_url"`
	MirrorURLs []string `json:"mirror_urls"`
	Cookie string `json:"-"`
	CookieConfigured bool `json:"cookie_configured"`
	RequestIntervalSeconds int `json:"request_interval_seconds"`
	TimeoutSeconds int `json:"timeout_seconds"`
	CooldownSeconds int `json:"cooldown_seconds"`
}

type safeCustomProviderSettings struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Enabled bool `json:"enabled"`
	BaseURL string `json:"base_url"`
	MirrorURLs []string `json:"mirror_urls"`
	Cookie string `json:"-"`
	CookieConfigured bool `json:"cookie_configured"`
	RequestIntervalSeconds int `json:"request_interval_seconds,omitempty"`
	TimeoutSeconds int `json:"timeout_seconds,omitempty"`
	CooldownSeconds int `json:"cooldown_seconds,omitempty"`
	Token string `json:"-"`
	TokenConfigured bool `json:"token_configured"`
	APIKey string `json:"-"`
	APIKeyConfigured bool `json:"api_key_configured"`
	Username string `json:"-"`
	UsernameConfigured bool `json:"username_configured"`
	Password string `json:"-"`
	PasswordConfigured bool `json:"password_configured"`
}

func toSafeConfigResponse(config app.Config) safeConfigResponse {
	providers := config.Providers
	settings := config.Settings
	redactedProxyURL, proxyCredentialsConfigured := redactProxyURL(settings.ProxyURL)
	settings.ProxyURL = redactedProxyURL
	custom := make([]safeCustomProviderSettings, 0, len(providers.Custom))
	for _, provider := range providers.Custom {
		custom = append(custom, safeCustomProviderSettings{
			ID: provider.ID, Name: provider.Name, Type: provider.Type, Enabled: provider.Enabled,
			BaseURL: app.RedactURLSecrets(provider.BaseURL), MirrorURLs: redactURLList(provider.MirrorURLs),
			CookieConfigured: provider.Cookie != "", RequestIntervalSeconds: provider.RequestIntervalSeconds,
			TimeoutSeconds: provider.TimeoutSeconds, CooldownSeconds: provider.CooldownSeconds,
			TokenConfigured: provider.Token != "", APIKeyConfigured: provider.APIKey != "",
			UsernameConfigured: provider.Username != "", PasswordConfigured: provider.Password != "",
		})
	}
	return safeConfigResponse{
		Settings: settings, ProxyCredentialsConfigured: proxyCredentialsConfigured,
		Providers: safeProviderSettings{
			OpenSubtitles: safeOpenSubtitlesSettings{
				Enabled: providers.OpenSubtitles.Enabled, BaseURL: app.RedactURLSecrets(providers.OpenSubtitles.BaseURL),
				APIKeyConfigured: providers.OpenSubtitles.APIKey != "", UsernameConfigured: providers.OpenSubtitles.Username != "",
				PasswordConfigured: providers.OpenSubtitles.Password != "",
			},
			ASSRT: safeASSRTSettings{
				Enabled: providers.ASSRT.Enabled, BaseURL: app.RedactURLSecrets(providers.ASSRT.BaseURL),
				TokenConfigured: providers.ASSRT.Token != "",
			},
			SubHD: safeSubHDSettings{
				Enabled: providers.SubHD.Enabled, BaseURL: app.RedactURLSecrets(providers.SubHD.BaseURL),
				MirrorURLs: redactURLList(providers.SubHD.MirrorURLs),
				CookieConfigured: providers.SubHD.Cookie != "",
				RequestIntervalSeconds: providers.SubHD.RequestIntervalSeconds,
				TimeoutSeconds: providers.SubHD.TimeoutSeconds, CooldownSeconds: providers.SubHD.CooldownSeconds,
			},
			Custom: custom, Removed: append([]string{}, providers.Removed...),
			SearchOrder: append([]string{}, providers.SearchOrder...),
			DownloadOrder: append([]string{}, providers.DownloadOrder...),
		},
	}
}



func redactURLList(values []string) []string {
	result := make([]string, len(values))
	for index, value := range values {
		result[index] = app.RedactURLSecrets(value)
	}
	return result
}

func (config safeConfigResponse) toAppConfig() app.Config {
	providers := config.Providers
	custom := make([]model.CustomProviderSettings, 0, len(providers.Custom))
	for _, provider := range providers.Custom {
		custom = append(custom, model.CustomProviderSettings{
			ID: provider.ID, Name: provider.Name, Type: provider.Type, Enabled: provider.Enabled,
			BaseURL: provider.BaseURL, MirrorURLs: append([]string{}, provider.MirrorURLs...),
			Cookie: provider.Cookie, RequestIntervalSeconds: provider.RequestIntervalSeconds,
			TimeoutSeconds: provider.TimeoutSeconds, CooldownSeconds: provider.CooldownSeconds,
			Token: provider.Token, APIKey: provider.APIKey, Username: provider.Username,
			Password: provider.Password,
		})
	}
	return app.Config{
		Settings: config.Settings,
		Providers: model.ProviderSettings{
			OpenSubtitles: model.OpenSubtitlesSettings{
				Enabled: providers.OpenSubtitles.Enabled, BaseURL: providers.OpenSubtitles.BaseURL,
				APIKey: providers.OpenSubtitles.APIKey, Username: providers.OpenSubtitles.Username,
				Password: providers.OpenSubtitles.Password,
			},
			ASSRT: model.ASSRTSettings{
				Enabled: providers.ASSRT.Enabled, BaseURL: providers.ASSRT.BaseURL,
				Token: providers.ASSRT.Token,
			},
			SubHD: model.SubHDSettings{
				Enabled: providers.SubHD.Enabled, BaseURL: providers.SubHD.BaseURL,
				MirrorURLs: append([]string{}, providers.SubHD.MirrorURLs...), Cookie: providers.SubHD.Cookie,
				RequestIntervalSeconds: providers.SubHD.RequestIntervalSeconds,
				TimeoutSeconds: providers.SubHD.TimeoutSeconds, CooldownSeconds: providers.SubHD.CooldownSeconds,
			},
			Custom: custom, Removed: append([]string{}, providers.Removed...),
			SearchOrder: append([]string{}, providers.SearchOrder...),
			DownloadOrder: append([]string{}, providers.DownloadOrder...),
		},
	}
}

func redactProxyURL(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", false
	}
	parsed, err := url.Parse(value)
	if err != nil {
		// A malformed value must never be echoed if it might contain credentials.
		return "", true
	}
	configured := parsed.User != nil || parsed.RawQuery != ""
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""
	return parsed.String(), configured
}

func (s *Server) adminOverview(w http.ResponseWriter, _ *http.Request) {
	overview := s.app.VersionedOverview(s.version)
	overview.WebBundle = s.webBundle
	writeAPI(w, http.StatusOK, overview)
}

func (s *Server) adminConfig(w http.ResponseWriter, _ *http.Request) {
	writeAPI(w, http.StatusOK, toSafeConfigResponse(s.app.Configuration()))
}

func (s *Server) adminUpdateConfig(w http.ResponseWriter, r *http.Request) {
	var request safeConfigResponse
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	if providerURLsContainCredentials(request.Providers) {
		writeAPIError(w,http.StatusBadRequest,errors.New("Provider URL credentials must use the dedicated credential interface"))
		return
	}
	if err := s.app.UpdateConfiguration(request.toAppConfig()); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	writeAPI(w, http.StatusOK, toSafeConfigResponse(s.app.Configuration()))
}

func (s *Server) adminSearch(w http.ResponseWriter, r *http.Request) {
	var request model.SearchRequest
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	results, providerErrors, thresholds, err := s.app.SearchWithThresholds(r.Context(), request)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	writeAPI(w, http.StatusOK, map[string]any{
		"results": results, "provider_errors": providerErrors, "provider_names": s.app.ProviderNames(),
		"minimum_score": thresholds.MinimumScore, "minimum_match_grade": thresholds.MinimumMatchGrade,
	})
}

func (s *Server) adminMedia(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, http.StatusOK, s.app.CachedMediaLibrary())
}

func (s *Server) adminMediaRefresh(w http.ResponseWriter, r *http.Request) {
	full := r.URL.Query().Get("full") == "1" || r.URL.Query().Get("full") == "true"
	writeAPI(w, http.StatusAccepted, s.app.StartMediaRefresh(full))
}

func (s *Server) adminMediaRefreshStatus(w http.ResponseWriter, _ *http.Request) {
	writeAPI(w, http.StatusOK, s.app.MediaRefreshStatus())
}

func (s *Server) adminSubtitles(w http.ResponseWriter, _ *http.Request) {
	writeAPI(w, http.StatusOK, s.app.SubtitleInventory())
}

func (s *Server) adminSubtitleDelete(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Items []app.SubtitleDeleteTarget `json:"items"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.app.DeleteMediaSubtitles(request.Items)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	writeAPI(w, http.StatusOK, result)
}

func (s *Server) adminDirectories(w http.ResponseWriter, r *http.Request) {
	listing, err := s.app.BrowseDirectories(r.URL.Query().Get("path"))
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	writeAPI(w, http.StatusOK, listing)
}

func (s *Server) adminMediaImage(w http.ResponseWriter, r *http.Request) {
	imagePath, err := s.app.ValidateMediaImagePath(r.URL.Query().Get("path"))
	if err != nil {
		writeAPIError(w, http.StatusNotFound, err)
		return
	}
	file, err := os.Open(imagePath)
	if err != nil {
		writeAPIError(w, http.StatusNotFound, errors.New("图片文件不可用"))
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		writeAPIError(w, http.StatusNotFound, errors.New("图片文件不可用"))
		return
	}
	if contentType := mime.TypeByExtension(filepath.Ext(imagePath)); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, filepath.Base(imagePath), info.ModTime(), file)
}

func (s *Server) adminMediaDownload(w http.ResponseWriter, r *http.Request) {
	var request struct {
		VideoPath string `json:"video_path"`
		Force     bool   `json:"force"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.app.DownloadBestForMedia(r.Context(), request.VideoPath, request.Force)
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeAPI(w, http.StatusOK, result)
}

func (s *Server) adminMediaSave(w http.ResponseWriter, r *http.Request) {
	var request struct {
		VideoPath string `json:"video_path"`
		FileID    int64  `json:"file_id"`
		Force     bool   `json:"force"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	if request.FileID <= 0 {
		writeAPIError(w, http.StatusBadRequest, errors.New("字幕 ID 无效"))
		return
	}
	result, err := s.app.SaveSearchResultForMedia(r.Context(), request.VideoPath, request.FileID, request.Force)
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeAPI(w, http.StatusOK, result)
}

func (s *Server) adminMediaUpload(w http.ResponseWriter, r *http.Request) {
	const maxUploadBody = 128 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBody)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeAPIError(w, http.StatusBadRequest, errors.New("上传内容无效或超过 128 MiB"))
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	headers := r.MultipartForm.File["files"]
	if len(headers) == 0 {
		headers = r.MultipartForm.File["file"]
	}
	if len(headers) == 0 {
		writeAPIError(w, http.StatusBadRequest, errors.New("请选择要上传的字幕文件"))
		return
	}
	if len(headers) > 100 {
		writeAPIError(w, http.StatusBadRequest, errors.New("一次最多上传 100 个字幕文件"))
		return
	}
	files := make([]app.MediaUploadFile, 0, len(headers))
	for _, header := range headers {
		if header.Size > 32<<20 {
			writeAPIError(w, http.StatusBadRequest, errors.New("单个字幕文件不能超过 32 MiB"))
			return
		}
		stream, err := header.Open()
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, errors.New("无法读取上传的字幕文件"))
			return
		}
		content, readErr := io.ReadAll(io.LimitReader(stream, (32<<20)+1))
		stream.Close()
		if readErr != nil || len(content) > 32<<20 {
			writeAPIError(w, http.StatusBadRequest, errors.New("读取字幕文件失败或文件过大"))
			return
		}
		files = append(files, app.MediaUploadFile{Name: header.Filename, Content: content})
	}
	force, _ := strconv.ParseBool(r.FormValue("force"))
	result, err := s.app.UploadSubtitles(
		r.Context(), r.FormValue("video_path"), r.FormValue("scope"),
		r.FormValue("language"), force, files,
	)
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeAPI(w, http.StatusOK, result)
}

func (s *Server) adminMediaIgnore(w http.ResponseWriter, r *http.Request) {
	var request struct {
		VideoPath string `json:"video_path"`
		Ignored   bool   `json:"ignored"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.app.SetMediaIgnored(request.VideoPath, request.Ignored)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	writeAPI(w, http.StatusOK, result)
}

func (s *Server) adminDownload(w http.ResponseWriter, r *http.Request) {
	var request struct {
		FileID int64 `json:"file_id"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	if request.FileID <= 0 {
		writeAPIError(w, http.StatusBadRequest, errors.New("字幕 ID 无效"))
		return
	}
	savedPath, err := s.app.SaveToDownloads(r.Context(), request.FileID)
	if err != nil {
		writeAPIError(w, http.StatusBadGateway, err)
		return
	}
	writeAPI(w, http.StatusOK, map[string]string{"saved_path": savedPath})
}

func (s *Server) adminScan(w http.ResponseWriter, r *http.Request) {
	taskID, err := s.app.StartScan(r.Context(), false)
	if err != nil {
		writeAPIError(w, http.StatusConflict, err)
		return
	}
	writeAPI(w, http.StatusAccepted, map[string]string{"task_id": taskID})
}

func (s *Server) adminTasks(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, http.StatusOK, s.app.TasksFiltered(
		r.URL.Query().Get("status"), r.URL.Query().Get("scope"),
	))
}

func (s *Server) adminDownloads(w http.ResponseWriter, _ *http.Request) {
	writeAPI(w, http.StatusOK, s.app.Downloads())
}

func (s *Server) adminProviderTest(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, http.StatusOK, s.app.ProviderStatuses(r.Context(), true))
}

func (s *Server) adminProviderTestOne(w http.ResponseWriter, r *http.Request) {
	status, ok := s.app.ProviderStatus(r.Context(), r.PathValue("id"), true)
	if !ok {
		writeAPIError(w, http.StatusNotFound, errors.New("字幕源不存在"))
		return
	}
	writeAPI(w, http.StatusOK, status)
}

func providerURLsContainCredentials(providers safeProviderSettings) bool {
	values := []string{providers.OpenSubtitles.BaseURL, providers.ASSRT.BaseURL, providers.SubHD.BaseURL}
	values = append(values, providers.SubHD.MirrorURLs...)
	for _, provider := range providers.Custom {
		values = append(values, provider.BaseURL)
		values = append(values, provider.MirrorURLs...)
	}
	for _, value := range values {
		if providerURLContainsUnredactedCredentials(value) {
			return true
		}
	}
	return false
}

// A GET /api/admin/config response deliberately masks URL query credentials.
// Permit that exact masked representation to round-trip through the general
// settings form, while still rejecting user-supplied credential values.
func providerURLContainsUnredactedCredentials(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil {
		return app.URLContainsCredentials(value)
	}
	if parsed.User != nil {
		return true
	}
	query := parsed.Query()
	for key, values := range query {
		probe := (&url.URL{Scheme: "https", Host: "redaction.invalid", RawQuery: url.Values{key: values}.Encode()}).String()
		if !app.URLContainsCredentials(probe) {
			continue
		}
		for _, item := range values {
			switch strings.TrimSpace(item) {
			case "[REDACTED]", "REDACTED", "********", "***":
				continue
			default:
				return true
			}
		}
	}
	if parsed.Fragment != "" && app.URLContainsCredentials(value) {
		return true
	}
	return false
}
