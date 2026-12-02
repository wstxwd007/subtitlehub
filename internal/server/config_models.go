package server

import (
	"errors"

	"github.com/wstxwd007/subtitlehub/internal/app"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

type safeConfigResponse struct {
	Revision                   uint64               `json:"revision"`
	Settings                   model.Settings       `json:"settings"`
	ProxyCredentialsConfigured bool                 `json:"proxy_credentials_configured"`
	Providers                  safeProviderSettings `json:"providers"`
}

type safeProviderSettings struct {
	OpenSubtitles safeOpenSubtitlesSettings    `json:"opensubtitles"`
	ASSRT         safeASSRTSettings            `json:"assrt"`
	SubHD         safeSubHDSettings            `json:"subhd"`
	Custom        []safeCustomProviderSettings `json:"custom"`
	Removed       []string                     `json:"removed_providers"`
	SearchOrder   []string                     `json:"search_order"`
	DownloadOrder []string                     `json:"download_order"`
}

type safeOpenSubtitlesSettings struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"base_url"`

	APIKeyConfigured bool `json:"api_key_configured"`

	UsernameConfigured bool `json:"username_configured"`

	PasswordConfigured bool `json:"password_configured"`
}

type safeASSRTSettings struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"base_url"`

	TokenConfigured bool `json:"token_configured"`
}

type safeSubHDSettings struct {
	Enabled    bool     `json:"enabled"`
	BaseURL    string   `json:"base_url"`
	MirrorURLs []string `json:"mirror_urls"`

	CookieConfigured       bool `json:"cookie_configured"`
	RequestIntervalSeconds int  `json:"request_interval_seconds"`
	TimeoutSeconds         int  `json:"timeout_seconds"`
	CooldownSeconds        int  `json:"cooldown_seconds"`
}

type safeCustomProviderSettings struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Enabled    bool     `json:"enabled"`
	BaseURL    string   `json:"base_url"`
	MirrorURLs []string `json:"mirror_urls"`

	CookieConfigured       bool `json:"cookie_configured"`
	RequestIntervalSeconds int  `json:"request_interval_seconds,omitempty"`
	TimeoutSeconds         int  `json:"timeout_seconds,omitempty"`
	CooldownSeconds        int  `json:"cooldown_seconds,omitempty"`

	TokenConfigured bool `json:"token_configured"`

	APIKeyConfigured bool `json:"api_key_configured"`

	UsernameConfigured bool `json:"username_configured"`

	PasswordConfigured bool `json:"password_configured"`
}

func toSafeConfigResponse(config app.Config, revision uint64) safeConfigResponse {
	providers := config.Providers
	settings := config.Settings
	redactedProxyURL, proxyCredentialsConfigured := app.PublicURL(settings.ProxyURL), app.URLContainsCredentials(settings.ProxyURL)
	settings.ProxyURL = redactedProxyURL
	custom := make([]safeCustomProviderSettings, 0, len(providers.Custom))
	for _, provider := range providers.Custom {
		custom = append(custom, safeCustomProviderSettings{
			ID: provider.ID, Name: provider.Name, Type: provider.Type, Enabled: provider.Enabled,
			BaseURL: app.PublicURL(provider.BaseURL), MirrorURLs: redactURLList(provider.MirrorURLs),
			CookieConfigured: provider.Cookie != "", RequestIntervalSeconds: provider.RequestIntervalSeconds,
			TimeoutSeconds: provider.TimeoutSeconds, CooldownSeconds: provider.CooldownSeconds,
			TokenConfigured: provider.Token != "", APIKeyConfigured: provider.APIKey != "",
			UsernameConfigured: provider.Username != "", PasswordConfigured: provider.Password != "",
		})
	}
	return safeConfigResponse{
		Revision: revision, Settings: settings, ProxyCredentialsConfigured: proxyCredentialsConfigured,
		Providers: safeProviderSettings{
			OpenSubtitles: safeOpenSubtitlesSettings{
				Enabled: providers.OpenSubtitles.Enabled, BaseURL: app.PublicURL(providers.OpenSubtitles.BaseURL),
				APIKeyConfigured: providers.OpenSubtitles.APIKey != "", UsernameConfigured: providers.OpenSubtitles.Username != "",
				PasswordConfigured: providers.OpenSubtitles.Password != "",
			},
			ASSRT: safeASSRTSettings{
				Enabled: providers.ASSRT.Enabled, BaseURL: app.PublicURL(providers.ASSRT.BaseURL),
				TokenConfigured: providers.ASSRT.Token != "",
			},
			SubHD: safeSubHDSettings{
				Enabled: providers.SubHD.Enabled, BaseURL: app.PublicURL(providers.SubHD.BaseURL),
				MirrorURLs:             redactURLList(providers.SubHD.MirrorURLs),
				CookieConfigured:       providers.SubHD.Cookie != "",
				RequestIntervalSeconds: providers.SubHD.RequestIntervalSeconds,
				TimeoutSeconds:         providers.SubHD.TimeoutSeconds, CooldownSeconds: providers.SubHD.CooldownSeconds,
			},
			Custom: custom, Removed: append([]string{}, providers.Removed...),
			SearchOrder:   append([]string{}, providers.SearchOrder...),
			DownloadOrder: append([]string{}, providers.DownloadOrder...),
		},
	}
}

func redactURLList(values []string) []string {
	result := make([]string, len(values))
	for index, value := range values {
		result[index] = app.PublicURL(value)
	}
	return result
}

// Separate request schema: no credential fields or configured flags are accepted.
// Strict JSON decoding rejects attempts to replay the GET object or inject secrets.
type configUpdateRequest struct {
	Revision  uint64                `json:"revision"`
	Settings  *model.Settings       `json:"settings"`
	Providers *providerConfigUpdate `json:"providers"`
}
type endpointConfigUpdate struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"base_url"`
}
type subHDConfigUpdate struct {
	Enabled                bool     `json:"enabled"`
	BaseURL                string   `json:"base_url"`
	MirrorURLs             []string `json:"mirror_urls"`
	RequestIntervalSeconds int      `json:"request_interval_seconds"`
	TimeoutSeconds         int      `json:"timeout_seconds"`
	CooldownSeconds        int      `json:"cooldown_seconds"`
}
type customConfigUpdate struct {
	ID                     string   `json:"id"`
	Name                   string   `json:"name"`
	Type                   string   `json:"type"`
	Enabled                bool     `json:"enabled"`
	BaseURL                string   `json:"base_url"`
	MirrorURLs             []string `json:"mirror_urls"`
	RequestIntervalSeconds int      `json:"request_interval_seconds,omitempty"`
	TimeoutSeconds         int      `json:"timeout_seconds,omitempty"`
	CooldownSeconds        int      `json:"cooldown_seconds,omitempty"`
}
type providerConfigUpdate struct {
	OpenSubtitles *endpointConfigUpdate `json:"opensubtitles"`
	ASSRT         *endpointConfigUpdate `json:"assrt"`
	SubHD         *subHDConfigUpdate    `json:"subhd"`
	Custom        []customConfigUpdate  `json:"custom"`
	Removed       []string              `json:"removed_providers"`
	SearchOrder   []string              `json:"search_order"`
	DownloadOrder []string              `json:"download_order"`
}

func (r configUpdateRequest) publicConfig() (app.Config, error) {
	if r.Revision == 0 || r.Settings == nil || r.Providers == nil {
		return app.Config{}, errors.New("缺少配置或 Revision，请重新加载")
	}
	p := r.Providers
	if p.OpenSubtitles == nil || p.ASSRT == nil || p.SubHD == nil || p.Custom == nil || p.Removed == nil || p.SearchOrder == nil || p.DownloadOrder == nil || p.SubHD.MirrorURLs == nil {
		return app.Config{}, errors.New("配置更新缺少必要字段，请重新加载")
	}
	custom := make([]model.CustomProviderSettings, 0, len(p.Custom))
	for _, v := range p.Custom {
		custom = append(custom, model.CustomProviderSettings{ID: v.ID, Name: v.Name, Type: v.Type, Enabled: v.Enabled, BaseURL: v.BaseURL, MirrorURLs: v.MirrorURLs, RequestIntervalSeconds: v.RequestIntervalSeconds, TimeoutSeconds: v.TimeoutSeconds, CooldownSeconds: v.CooldownSeconds})
	}
	return app.Config{Settings: *r.Settings, Providers: model.ProviderSettings{
		OpenSubtitles: model.OpenSubtitlesSettings{Enabled: p.OpenSubtitles.Enabled, BaseURL: p.OpenSubtitles.BaseURL},
		ASSRT:         model.ASSRTSettings{Enabled: p.ASSRT.Enabled, BaseURL: p.ASSRT.BaseURL},
		SubHD:         model.SubHDSettings{Enabled: p.SubHD.Enabled, BaseURL: p.SubHD.BaseURL, MirrorURLs: p.SubHD.MirrorURLs, RequestIntervalSeconds: p.SubHD.RequestIntervalSeconds, TimeoutSeconds: p.SubHD.TimeoutSeconds, CooldownSeconds: p.SubHD.CooldownSeconds},
		Custom:        custom, Removed: p.Removed, SearchOrder: p.SearchOrder, DownloadOrder: p.DownloadOrder,
	}}, nil
}
