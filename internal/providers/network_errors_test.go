package providers

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

func TestFriendlyNetworkFailureCertificateValidity(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "expired",
			err: x509.CertificateInvalidError{
				Cert: &x509.Certificate{NotBefore: now.Add(-48 * time.Hour), NotAfter: now.Add(-time.Hour)},
				Reason: x509.Expired,
			},
			want: "TLS 证书已过期",
		},
		{
			name: "not yet valid",
			err: x509.CertificateInvalidError{
				Cert: &x509.Certificate{NotBefore: now.Add(time.Hour), NotAfter: now.Add(48 * time.Hour)},
				Reason: x509.Expired,
			},
			want: "TLS 证书尚未生效",
		},
		{
			name: "unknown authority",
			err:  x509.UnknownAuthorityError{Cert: &x509.Certificate{}},
			want: "TLS 证书无法验证",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			wrapped := &url.Error{Op: "Get", URL: "https://provider.invalid", Err: fmt.Errorf("TLS handshake: %w", test.err)}
			friendly, ok := friendlyNetworkFailure("assrt", "ASSRT 射手网", "请求", wrapped)
			if !ok || !strings.Contains(friendly.Error(), test.want) {
				t.Fatalf("friendly error = %v, want %q", friendly, test.want)
			}
			if !errors.Is(friendly, test.err) {
				t.Fatal("friendly error does not retain the certificate cause")
			}
		})
	}
}

func TestCheckedProviderStatusKeepsConcreteNetworkSearchMessage(t *testing.T) {
	provider := &networkFailureProvider{id: "ASSRT 射手网"}
	cause := x509.CertificateInvalidError{
		Cert: &x509.Certificate{NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(-time.Hour)},
		Reason: x509.Expired,
	}
	searchErr, _ := friendlyNetworkFailure(provider.id, provider.Name(), "请求", cause)
	status := checkedProviderStatus(provider, ProviderCheck{SearchErr: searchErr, DownloadErr: searchErr}, time.Now())
	if status.SearchHealthy || !strings.Contains(status.SearchMessage, "TLS 证书已过期") {
		t.Fatalf("concrete search status was lost: %+v", status)
	}
	if status.Message == status.SearchMessage || status.Message != "搜索能力异常" {
		t.Fatalf("summary status should remain distinct: %+v", status)
	}
}

func TestFriendlyNetworkFailureDNSDoesNotExposeResolverDetail(t *testing.T) {
	cause := &net.DNSError{Name: "resolver.example.invalid", Server: "192.0.2.53:53", Err: "resolver debug detail"}
	friendly, ok := friendlyNetworkFailure("assrt", "ASSRT 射手网", "请求", &url.Error{Op: "Get", URL: "https://assrt.invalid", Err: cause})
	if !ok || friendly.Error() != "ASSRT 射手网 域名解析失败" {
		t.Fatalf("friendly error = %v", friendly)
	}
	if strings.Contains(friendly.Error(), cause.Name) || strings.Contains(friendly.Error(), cause.Server) || strings.Contains(friendly.Error(), cause.Err) {
		t.Fatalf("friendly error leaks resolver detail: %q", friendly.Error())
	}
	if !errors.Is(friendly, cause) {
		t.Fatal("friendly error does not retain the DNS cause")
	}
}

func TestFriendlyNetworkFailureTimeoutRefusedAndReset(t *testing.T) {
	tests := []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, "OpenSubtitles 搜索请求超时"},
		{&net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}, "OpenSubtitles 连接被拒绝"},
		{&net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}, "OpenSubtitles 连接被上游重置"},
	}
	for _, test := range tests {
		friendly, ok := friendlyNetworkFailure("opensubtitles", "OpenSubtitles", "搜索", test.err)
		if !ok || friendly.Error() != test.want {
			t.Errorf("friendly error = %v, want %q", friendly, test.want)
		}
	}
}

func TestProviderSpecificErrorsStillTakePrecedence(t *testing.T) {
	assrtTests := []struct {
		err  error
		want string
	}{
		{&upstreamHTTPError{StatusCode: 401}, "Token 鉴权失败"},
		{errors.New("ASSRT error 30900: exceeding request limits"), "请求频率超限"},
		{&upstreamHTTPError{StatusCode: 503}, "服务暂时不可用（HTTP 503）"},
		{errors.New("decode ASSRT response: invalid json"), "响应解析失败"},
		{errors.New("request timeout"), "请求超时"},
	}
	for _, test := range assrtTests {
		if got := friendlyASSRTErrorFor("assrt", "ASSRT 射手网", test.err).Error(); !strings.Contains(got, test.want) {
			t.Errorf("ASSRT error = %q, want %q", got, test.want)
		}
	}

	openSubtitlesTests := []struct {
		err  error
		want string
	}{
		{&upstreamHTTPError{StatusCode: 401}, "鉴权失败"},
		{&upstreamHTTPError{StatusCode: 429}, "频率或下载额度限制"},
		{&upstreamHTTPError{StatusCode: 503}, "接口暂时不可用（HTTP 503）"},
		{errors.New(`net/http: HTTP/1.x transport connection broken: malformed HTTP response "HTTP/2"`), "HTTP 协议协商异常"},
	}
	for _, test := range openSubtitlesTests {
		if got := openSubtitlesOperationErrorFor("opensubtitles", "OpenSubtitles", "搜索", test.err).Error(); !strings.Contains(got, test.want) {
			t.Errorf("OpenSubtitles error = %q, want %q", got, test.want)
		}
	}
}

type networkFailureProvider struct {
	id     string
	result *model.SearchResult
}

func (p *networkFailureProvider) ID() string               { return p.id }
func (p *networkFailureProvider) Name() string             { return p.id }
func (p *networkFailureProvider) Kind() string             { return "test" }
func (p *networkFailureProvider) Enabled() bool            { return true }
func (p *networkFailureProvider) Configured() bool         { return true }
func (p *networkFailureProvider) DownloadConfigured() bool { return true }
func (p *networkFailureProvider) Search(context.Context, model.SearchRequest) ([]model.SearchResult, error) {
	if p.result != nil {
		return []model.SearchResult{*p.result}, nil
	}
	err, _ := friendlyNetworkFailure(p.id, p.id, "搜索", &net.DNSError{Name: "failed.invalid", Err: "no such host"})
	return nil, err
}
func (p *networkFailureProvider) Download(context.Context, model.FileRef) (model.DownloadedFile, error) {
	return model.DownloadedFile{}, nil
}
func (p *networkFailureProvider) Check(context.Context) ProviderCheck { return ProviderCheck{} }

func TestNetworkFailureRemainsIsolatedToOneProvider(t *testing.T) {
	failing := &networkFailureProvider{id: "failing"}
	healthy := &networkFailureProvider{id: "healthy", result: &model.SearchResult{
		ProviderFileID: "42", Title: "Movie", FileName: "Movie.zh-CN.srt", Language: "zh-cn",
	}}
	manager := &Manager{
		providers: map[string]Provider{failing.id: failing, healthy.id: healthy},
		settings: model.Settings{MaxSearchResults: 30}, statuses: make(map[string]model.ProviderStatus),
		circuits: make(map[string]circuitState), searchPriority: map[string]int{healthy.id: 0, failing.id: 1},
		downloadPriority: map[string]int{healthy.id: 0, failing.id: 1},
	}
	results, providerErrors := manager.Search(context.Background(), model.SearchRequest{Query: "Movie"})
	if len(results) != 1 || results[0].Provider != healthy.id {
		t.Fatalf("healthy provider result lost: %+v", results)
	}
	if len(providerErrors) != 1 || !strings.Contains(providerErrors[failing.id], "域名解析失败") {
		t.Fatalf("partial provider error missing: %+v", providerErrors)
	}
}
