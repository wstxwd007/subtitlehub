package app

import (
	"io"
	"log/slog"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

func TestUpdateConfigurationPreservesOmittedProviderSecrets(t *testing.T) {
	application, err := Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()

	config := application.Configuration()
	config.Providers.OpenSubtitles.APIKey = "opensubtitles-api-canary"
	config.Providers.OpenSubtitles.Password = "opensubtitles-password-canary"
	config.Providers.ASSRT.Token = "assrt-token-canary"
	config.Providers.SubHD.Cookie = "subhd-cookie-canary"
	config.Providers.Custom = []model.CustomProviderSettings{{
		ID: "custom-test", Name: "Custom Test", Type: "subhd", BaseURL: "https://subhd.example",
		Cookie: "custom-cookie-canary", Token: "custom-token-canary",
		APIKey: "custom-api-canary", Password: "custom-password-canary",
	}}
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}

	config = application.Configuration()
	config.Providers.OpenSubtitles.Enabled = false
	config.Providers.OpenSubtitles.APIKey = ""
	config.Providers.OpenSubtitles.Password = ""
	config.Providers.ASSRT.Enabled = false
	config.Providers.ASSRT.Token = ""
	config.Providers.SubHD.Enabled = false
	config.Providers.SubHD.Cookie = ""
	config.Providers.Custom[0].Enabled = false
	config.Providers.Custom[0].Cookie = ""
	config.Providers.Custom[0].Token = ""
	config.Providers.Custom[0].APIKey = ""
	config.Providers.Custom[0].Password = ""
	if err := application.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}

	actual := application.Configuration().Providers
	checks := map[string]string{
		"OpenSubtitles API key": actual.OpenSubtitles.APIKey,
		"OpenSubtitles password": actual.OpenSubtitles.Password,
		"ASSRT token": actual.ASSRT.Token,
		"SubHD cookie": actual.SubHD.Cookie,
		"custom cookie": actual.Custom[0].Cookie,
		"custom token": actual.Custom[0].Token,
		"custom API key": actual.Custom[0].APIKey,
		"custom password": actual.Custom[0].Password,
	}
	for label, got := range checks {
		if got == "" {
			t.Errorf("%s was erased by an unrelated config update", label)
		}
	}
}
