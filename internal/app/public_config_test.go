package app

import (
	"errors"
	"io"
	"log/slog"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

// Model what the HTTP public DTO contains, independently of its implementation.
func publicConfigFixture(c Config) Config {
	c.Settings.ProxyURL = PublicURL(c.Settings.ProxyURL)
	p := &c.Providers
	p.OpenSubtitles.BaseURL = PublicURL(p.OpenSubtitles.BaseURL)
	p.OpenSubtitles.APIKey = ""
	p.OpenSubtitles.Username = ""
	p.OpenSubtitles.Password = ""
	p.ASSRT.BaseURL = PublicURL(p.ASSRT.BaseURL)
	p.ASSRT.Token = ""
	p.SubHD.BaseURL = PublicURL(p.SubHD.BaseURL)
	p.SubHD.Cookie = ""
	for i := range p.SubHD.MirrorURLs {
		p.SubHD.MirrorURLs[i] = PublicURL(p.SubHD.MirrorURLs[i])
	}
	for i := range p.Custom {
		v := &p.Custom[i]
		v.BaseURL = PublicURL(v.BaseURL)
		v.Cookie = ""
		v.Token = ""
		v.APIKey = ""
		v.Username = ""
		v.Password = ""
		for j := range v.MirrorURLs {
			v.MirrorURLs[j] = PublicURL(v.MirrorURLs[j])
		}
	}
	return c
}
func newPublicTestApp(t *testing.T) *App {
	t.Helper()
	a, err := Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	return a
}
func TestPublicConfigPreservesRuntimeAndDurableURLCredentials(t *testing.T) {
	a := newPublicTestApp(t)
	c := a.Configuration()
	c.Settings.ProxyURL = "http://proxy-user:proxy-secret@proxy.test:8080?token=proxy-token"
	c.Providers.ASSRT.BaseURL = "https://a.test/api?token=url-token&lang=zh"
	c.Providers.ASSRT.Token = "field-token"
	c.Providers.SubHD.MirrorURLs = []string{"https://mirror.test/api?auth=mirror-secret"}
	c.Providers.SubHD.Cookie = "cookie-secret"
	c.Providers.Custom = []model.CustomProviderSettings{{ID: "custom-sub", Name: "custom", Type: "subhd", BaseURL: "https://custom.test", MirrorURLs: []string{"https://mirror2.test?api_key=mirror2-secret"}, Cookie: "custom-cookie"}}
	if err := a.UpdateConfiguration(c); err != nil {
		t.Fatal(err)
	}
	runtime, rev := a.ConfigurationSnapshot()
	if !reflect.DeepEqual(runtime.Providers.SubHD.MirrorURLs, c.Providers.SubHD.MirrorURLs) || !reflect.DeepEqual(runtime.Providers.Custom[0].MirrorURLs, c.Providers.Custom[0].MirrorURLs) {
		t.Fatal("saving encrypted database mutated runtime mirrors")
	}
	edit := publicConfigFixture(runtime)
	edit.Providers.ASSRT.BaseURL = "https://a.test/api?lang=en"
	edit.Settings.AutoDownload = !edit.Settings.AutoDownload
	if err := a.UpdatePublicConfiguration(edit, rev); err != nil {
		t.Fatal(err)
	}
	got := a.Configuration()
	u, _ := url.Parse(got.Providers.ASSRT.BaseURL)
	if u.Query().Get("token") != "url-token" || u.Query().Get("lang") != "en" || got.Providers.ASSRT.Token != "field-token" {
		t.Fatal("public edit lost or corrupted credentials")
	}
	if got.Settings.ProxyURL != c.Settings.ProxyURL || !reflect.DeepEqual(got.Providers.SubHD.MirrorURLs, c.Providers.SubHD.MirrorURLs) || !reflect.DeepEqual(got.Providers.Custom[0].MirrorURLs, c.Providers.Custom[0].MirrorURLs) {
		t.Fatal("unrelated save lost URL credentials")
	}
	durable, found, err := a.store.Load()
	if err != nil || !found {
		t.Fatal("durable state unavailable")
	}
	if !strings.HasPrefix(durable.Providers.SubHD.MirrorURLs[0], "shcred:v1:") || !strings.HasPrefix(durable.Providers.Custom[0].MirrorURLs[0], "shcred:v1:") {
		t.Fatal("mirrors not encrypted at rest")
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(a.dataDir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if !reflect.DeepEqual(reopened.Configuration().Providers, got.Providers) {
		t.Fatal("credentials or endpoint configuration changed after restart")
	}
}
func TestPublicConfigRejectsInjectedSecretsAndStaleRevision(t *testing.T) {
	a := newPublicTestApp(t)
	c, rev := a.ConfigurationSnapshot()
	edit := publicConfigFixture(c)
	for _, value := range []string{"https://u:p@evil.test", "https://evil.test?token=secret", "https://evil.test?token=%5BREDACTED%5D", "https://evil.test?x=a;token=secret", "https://evil.test#private"} {
		edit.Providers.ASSRT.BaseURL = value
		if err := a.UpdatePublicConfiguration(edit, rev); err == nil {
			t.Errorf("credential-bearing or malformed URL accepted: %q", value)
		}
	}
	edit = publicConfigFixture(c)
	edit.Providers.ASSRT.Token = "nested-injection"
	if err := a.UpdatePublicConfiguration(edit, rev); err == nil {
		t.Fatal("secret field accepted")
	}
	edit = publicConfigFixture(c)
	if err := a.UpdateProviderCredentialAtRevision("assrt", "token", "replace", "new-secret", rev); err != nil {
		t.Fatal(err)
	}
	if err := a.UpdatePublicConfiguration(edit, rev); !errors.Is(err, ErrConfigurationConflict) {
		t.Fatalf("stale update: %v", err)
	}
	if err := a.UpdateProviderCredentialAtRevision("assrt", "token", "clear", "", rev); !errors.Is(err, ErrConfigurationConflict) {
		t.Fatalf("stale clear: %v", err)
	}
	if a.Configuration().Providers.ASSRT.Token != "new-secret" {
		t.Fatal("stale update overwrote secret")
	}
}
func TestPublicConfigInvalidatesCredentialsAcrossSecurityBoundaries(t *testing.T) {
	a := newPublicTestApp(t)
	c := a.Configuration()
	c.Providers.ASSRT.BaseURL = "https://old.test?token=old-url"
	c.Providers.ASSRT.Token = "old-token"
	c.Providers.SubHD.Cookie = "old-cookie"
	c.Providers.Custom = []model.CustomProviderSettings{{ID: "custom-os", Name: "custom", Type: "opensubtitles", BaseURL: "https://same.test/api?key=old-key", APIKey: "old-key", Username: "user", Password: "old-pass"}}
	if err := a.UpdateConfiguration(c); err != nil {
		t.Fatal(err)
	}
	c, rev := a.ConfigurationSnapshot()
	edit := publicConfigFixture(c)
	edit.Providers.ASSRT.BaseURL = "https://new.test"
	edit.Providers.SubHD.MirrorURLs = append(edit.Providers.SubHD.MirrorURLs, "https://new-mirror.test")
	edit.Providers.Custom[0].Type = "assrt"
	if err := a.UpdatePublicConfiguration(edit, rev); err != nil {
		t.Fatal(err)
	}
	got := a.Configuration().Providers
	if got.ASSRT.Token != "" || got.SubHD.Cookie != "" || got.Custom[0].APIKey != "" || got.Custom[0].Password != "" || got.Custom[0].Username != "" || URLContainsCredentials(got.Custom[0].BaseURL) || URLContainsCredentials(got.ASSRT.BaseURL) {
		t.Fatal("old credentials survived security boundary change")
	}
}
func TestExplicitURLCredentialReplaceClearAndRollback(t *testing.T) {
	a := newPublicTestApp(t)
	c, rev := a.ConfigurationSnapshot()
	edit := publicConfigFixture(c)
	edit.Providers.ASSRT.BaseURL = "https://a.test/api"
	edit.Settings.ProxyURL = "http://proxy.test:8080"
	if err := a.UpdatePublicConfiguration(edit, rev); err != nil {
		t.Fatal(err)
	}
	_, rev = a.ConfigurationSnapshot()
	if err := a.UpdateProviderCredentialAtRevision("assrt", "base_url", "replace", "https://evil.test/api?token=secret", rev); err == nil {
		t.Fatal("URL credential action changed endpoint")
	}
	if err := a.UpdateProviderCredentialAtRevision("assrt", "base_url", "replace", "https://a.test/api?token=***", rev); err == nil {
		t.Fatal("accepted mask as credential")
	}
	if err := a.UpdateProviderCredentialAtRevision("assrt", "base_url", "replace", "https://a.test/api?token=secret", rev); err != nil {
		t.Fatal(err)
	}
	_, rev = a.ConfigurationSnapshot()
	if err := a.UpdateProviderCredentialAtRevision("@proxy", "url", "replace", "http://u:p@proxy.test:8080", rev); err != nil {
		t.Fatal(err)
	}
	before, rev := a.ConfigurationSnapshot()
	oldManager := a.providers
	a.persistStateFn = func(model.State) error { return errors.New("disk full") }
	if err := a.UpdateProviderCredentialAtRevision("assrt", "base_url", "clear", "", rev); err == nil {
		t.Fatal("clear succeeded despite failed persistence")
	}
	after, actualRev := a.ConfigurationSnapshot()
	if actualRev != rev || !reflect.DeepEqual(before, after) || oldManager != a.providers {
		t.Fatal("failed write changed published runtime state")
	}
	a.persistStateFn = nil
	if err := a.UpdateProviderCredentialAtRevision("assrt", "base_url", "clear", "", rev); err != nil {
		t.Fatal(err)
	}
	if a.Configuration().Providers.ASSRT.BaseURL != "https://a.test/api" {
		t.Fatal("explicit clear failed")
	}
	_, rev = a.ConfigurationSnapshot()
	if err := a.UpdateProviderCredentialAtRevision("@proxy", "url", "clear", "", rev); err != nil {
		t.Fatal(err)
	}
	if a.Configuration().Settings.ProxyURL != "http://proxy.test:8080" {
		t.Fatal("proxy clear removed endpoint or retained credentials")
	}
}
