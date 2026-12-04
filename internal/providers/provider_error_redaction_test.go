package providers

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func captureDefaultProviderLog(t *testing.T, run func()) string {
	t.Helper()
	previous := slog.Default()
	var output bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
	defer slog.SetDefault(previous)
	run()
	return output.String()
}

func TestProviderNetworkFailureLogsDoNotExposeURLSecrets(t *testing.T) {
	const secret = "provider-query-secret-canary"
	requestErr := &url.Error{
		Op: "Get", URL: "https://provider.example/api?access_token=" + secret,
		Err: errors.New("simulated network failure"),
	}

	logs := captureDefaultProviderLog(t, func() {
		_ = friendlyASSRTErrorFor("assrt", "ASSRT", requestErr)
		provider := &subHDProvider{id: "subhd", name: "SubHD"}
		_ = provider.friendlyError("搜索", requestErr)
	})
	if strings.Contains(logs, secret) {
		t.Fatalf("provider network logs leaked a URL query secret: %s", logs)
	}
	if !strings.Contains(logs, "error_type") {
		t.Fatalf("provider network logs lost the safe error type: %s", logs)
	}
}

type secretLeakRoundTripFunc func(*http.Request) (*http.Response, error)

func (f secretLeakRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestOpenSubtitlesHTTPLogDoesNotExposeTemporaryURLSecrets(t *testing.T) {
	const secret = "signed-download-secret-canary"
	var output bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&output, nil))
	client := &http.Client{Transport: secretLeakRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("simulated network failure")
	})}
	provider := &openSubtitlesProvider{
		client: client, logger: logger, id: "opensubtitles", name: "OpenSubtitles",
	}
	request, err := http.NewRequest(http.MethodGet, "https://download.example/file?token="+secret, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.do(request, "file-get", 0, true); err == nil {
		t.Fatal("expected simulated HTTP failure")
	}
	if strings.Contains(output.String(), secret) {
		t.Fatalf("OpenSubtitles HTTP log leaked a temporary URL secret: %s", output.String())
	}
	if !strings.Contains(output.String(), "error_type") {
		t.Fatalf("OpenSubtitles HTTP log lost the safe error type: %s", output.String())
	}
}
