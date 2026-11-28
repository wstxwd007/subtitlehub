package providers

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var downloadRetryDelays = []time.Duration{time.Second, 3 * time.Second, 8 * time.Second}

// ASSRT applies its request quota to search, detail and quota endpoints
// together. 3.2 seconds keeps one SubtitleHub process below 20 API calls per
// minute while leaving a little room for clock and scheduling differences.
var assrtRequestInterval = 3200 * time.Millisecond

const defaultCircuitOpenDuration = 90 * time.Second
const tlsCircuitOpenDuration = 10 * time.Minute

type requestPacer struct {
	mu       sync.Mutex
	interval time.Duration
	next     time.Time
}

func newRequestPacer(interval time.Duration) *requestPacer {
	return &requestPacer{interval: interval}
}

func (p *requestPacer) Wait(ctx context.Context) error {
	if p == nil || p.interval <= 0 {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if delay := time.Until(p.next); delay > 0 {
		if err := waitForRetry(ctx, delay); err != nil {
			return err
		}
	}
	p.next = time.Now().Add(p.interval)
	return nil
}

type upstreamHTTPError struct {
	StatusCode int
	RetryAfter time.Duration
	Message    string
}

func (e *upstreamHTTPError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("upstream returned HTTP %d", e.StatusCode)
	}
	return fmt.Sprintf("upstream returned HTTP %d: %s", e.StatusCode, e.Message)
}

type providerFailure struct {
	provider     string
	operation    string
	category     string
	statusCode   int
	retryAfter   time.Duration
	temporary    bool
	rateLimited  bool
	providerWide bool
	retryHandled bool
	message      string
	cause        error
}

func (e *providerFailure) Error() string { return e.message }
func (e *providerFailure) Unwrap() error { return e.cause }

func newProviderFailure(provider, operation, message string, cause error) error {
	failure := &providerFailure{
		provider: provider, operation: operation, message: message, cause: cause,
	}
	var upstream *upstreamHTTPError
	if errors.As(cause, &upstream) {
		failure.statusCode = upstream.StatusCode
		failure.retryAfter = upstream.RetryAfter
		failure.rateLimited = upstream.StatusCode == http.StatusTooManyRequests
		failure.temporary = upstream.StatusCode >= 500 || upstream.StatusCode == http.StatusTooManyRequests
		failure.providerWide = failure.temporary || upstream.StatusCode == http.StatusUnauthorized ||
			upstream.StatusCode == http.StatusForbidden
		switch {
		case upstream.StatusCode == http.StatusTooManyRequests:
			failure.category = "rate_limited"
		case upstream.StatusCode >= 500:
			failure.category = "upstream_5xx"
		case upstream.StatusCode == http.StatusUnauthorized || upstream.StatusCode == http.StatusForbidden:
			failure.category = "auth"
		}
	} else {
		var networkError net.Error
		if errors.As(cause, &networkError) && (networkError.Timeout() || networkError.Temporary()) {
			failure.temporary = true
			failure.providerWide = true
		}
	}
	return failure
}

// friendlyNetworkFailure recognizes only transport-level failures shared by
// providers. HTTP status, authentication and provider-specific errors remain
// the responsibility of each provider's error handler.
func friendlyNetworkFailure(provider, providerName, operation string, err error) (error, bool) {
	diagnostic, ok := classifyNetworkFailure(operation, err)
	if !ok {
		return nil, false
	}
	return &providerFailure{
		provider: provider, operation: operation, category: diagnostic.category,
		retryAfter: diagnostic.retryAfter, temporary: true, providerWide: true,
		message: providerName + " " + diagnostic.message, cause: err,
	}, true
}

type networkFailureDiagnostic struct {
	category   string
	message    string
	retryAfter time.Duration
}

func classifyNetworkFailure(operation string, err error) (networkFailureDiagnostic, bool) {
	if err == nil {
		return networkFailureDiagnostic{}, false
	}

	var certificateInvalid x509.CertificateInvalidError
	if errors.As(err, &certificateInvalid) {
		now := time.Now()
		if certificateInvalid.Cert != nil {
			switch {
			case !certificateInvalid.Cert.NotBefore.IsZero() && now.Before(certificateInvalid.Cert.NotBefore):
				return networkFailureDiagnostic{"tls_not_yet_valid", "TLS 证书尚未生效，请检查系统时间或等待上游证书生效", tlsCircuitOpenDuration}, true
			case !certificateInvalid.Cert.NotAfter.IsZero() && now.After(certificateInvalid.Cert.NotAfter):
				return networkFailureDiagnostic{"tls_expired", "TLS 证书已过期，请等待上游续签证书", tlsCircuitOpenDuration}, true
			}
		}
		return networkFailureDiagnostic{"tls_unverified", "TLS 证书无法验证", tlsCircuitOpenDuration}, true
	}
	var unknownAuthority x509.UnknownAuthorityError
	var hostnameError x509.HostnameError
	var verificationError *tls.CertificateVerificationError
	if errors.As(err, &unknownAuthority) || errors.As(err, &hostnameError) || errors.As(err, &verificationError) {
		return networkFailureDiagnostic{"tls_unverified", "TLS 证书无法验证", tlsCircuitOpenDuration}, true
	}

	var dnsError *net.DNSError
	if errors.As(err, &dnsError) {
		if dnsError.IsTemporary || dnsError.IsTimeout {
			return networkFailureDiagnostic{category: "dns_failure", message: "DNS 解析暂时失败"}, true
		}
		return networkFailureDiagnostic{category: "dns_failure", message: "域名解析失败"}, true
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return networkFailureDiagnostic{category: "connection_refused", message: "连接被拒绝"}, true
	}
	if errors.Is(err, syscall.ECONNRESET) {
		return networkFailureDiagnostic{category: "connection_reset", message: "连接被上游重置"}, true
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return networkFailureDiagnostic{category: "timeout", message: networkTimeoutMessage(operation)}, true
	}
	var networkError net.Error
	if errors.As(err, &networkError) && networkError.Timeout() {
		return networkFailureDiagnostic{category: "timeout", message: networkTimeoutMessage(operation)}, true
	}

	// Compatibility fallback for transports that flatten certificate errors.
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "certificate has expired"), strings.Contains(lower, "certificate is expired"):
		return networkFailureDiagnostic{"tls_expired", "TLS 证书已过期，请等待上游续签证书", tlsCircuitOpenDuration}, true
	case strings.Contains(lower, "certificate is not yet valid"), strings.Contains(lower, "certificate has not yet become valid"):
		return networkFailureDiagnostic{"tls_not_yet_valid", "TLS 证书尚未生效，请检查系统时间或等待上游证书生效", tlsCircuitOpenDuration}, true
	case strings.Contains(lower, "certificate signed by unknown authority"), strings.Contains(lower, "failed to verify certificate"):
		return networkFailureDiagnostic{"tls_unverified", "TLS 证书无法验证", tlsCircuitOpenDuration}, true
	case strings.Contains(lower, "connection refused"):
		return networkFailureDiagnostic{category: "connection_refused", message: "连接被拒绝"}, true
	case strings.Contains(lower, "connection reset by peer"):
		return networkFailureDiagnostic{category: "connection_reset", message: "连接被上游重置"}, true
	case strings.Contains(lower, "timeout"), strings.Contains(lower, "deadline exceeded"):
		return networkFailureDiagnostic{category: "timeout", message: networkTimeoutMessage(operation)}, true
	}
	return networkFailureDiagnostic{}, false
}

func networkTimeoutMessage(operation string) string {
	operation = strings.TrimSpace(operation)
	if operation == "" || operation == "请求" {
		return "请求超时"
	}
	if strings.HasSuffix(operation, "请求") {
		return operation + "超时"
	}
	return operation + "请求超时"
}

func newConfigurationFailure(provider, operation, message string) error {
	return &providerFailure{
		provider: provider, operation: operation, providerWide: true, message: message,
	}
}

func newRateLimitFailure(provider, operation, message string, retryAfter time.Duration) error {
	return &providerFailure{
		provider: provider, operation: operation, category: "rate_limited", retryAfter: retryAfter,
		temporary: true, rateLimited: true, providerWide: true, message: message,
	}
}

func providerFailureDetails(err error) (providerFailure, bool) {
	var failure *providerFailure
	if !errors.As(err, &failure) {
		return providerFailure{}, false
	}
	return *failure, true
}

func retryableProviderError(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if failure, ok := providerFailureDetails(err); ok {
		if strings.HasPrefix(failure.category, "tls_") {
			return false
		}
		return failure.temporary && !failure.rateLimited && !failure.retryHandled
	}
	var upstream *upstreamHTTPError
	if errors.As(err, &upstream) {
		return upstream.StatusCode == http.StatusBadGateway ||
			upstream.StatusCode == http.StatusServiceUnavailable ||
			upstream.StatusCode == http.StatusGatewayTimeout
	}
	var networkError net.Error
	return errors.As(err, &networkError) && (networkError.Timeout() || networkError.Temporary())
}

func temporaryProviderError(err error) bool {
	if failure, ok := providerFailureDetails(err); ok {
		return failure.temporary
	}
	var upstream *upstreamHTTPError
	if errors.As(err, &upstream) {
		return upstream.StatusCode == http.StatusTooManyRequests || upstream.StatusCode >= 500
	}
	var networkError net.Error
	return errors.As(err, &networkError) && (networkError.Timeout() || networkError.Temporary())
}

func markProviderRetryHandled(err error) error {
	var failure *providerFailure
	if errors.As(err, &failure) {
		failure.retryHandled = true
	}
	return err
}

func providerFailureOperation(err error) string {
	if failure, ok := providerFailureDetails(err); ok {
		return failure.operation
	}
	return ""
}

func providerFailureCategory(err error) string {
	if failure, ok := providerFailureDetails(err); ok {
		return failure.category
	}
	return ""
}

func circuitWorthyProviderError(err error) bool {
	if failure, ok := providerFailureDetails(err); ok {
		return failure.temporary && failure.providerWide
	}
	return temporaryProviderError(err)
}

func circuitDelayFor(err error) time.Duration {
	if delay := retryAfterFor(err); delay > 0 {
		return delay
	}
	return defaultCircuitOpenDuration
}

// ShouldSkipProvider reports whether another candidate from the same provider
// would predictably fail as well. The app uses it to move directly to another
// provider instead of producing a row of identical failures.
func ShouldSkipProvider(err error) bool {
	if failure, ok := providerFailureDetails(err); ok {
		return failure.providerWide
	}
	var upstream *upstreamHTTPError
	if errors.As(err, &upstream) {
		return upstream.StatusCode == http.StatusTooManyRequests || upstream.StatusCode >= 500
	}
	var networkError net.Error
	if errors.As(err, &networkError) && (networkError.Timeout() || networkError.Temporary()) {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "频率超限") || strings.Contains(message, "鉴权失败") ||
		strings.Contains(message, "暂时不可用") || strings.Contains(message, "熔断")
}

func retryAfterFor(err error) time.Duration {
	if failure, ok := providerFailureDetails(err); ok {
		return failure.retryAfter
	}
	var upstream *upstreamHTTPError
	if errors.As(err, &upstream) {
		return upstream.RetryAfter
	}
	return 0
}

func statusCodeFor(err error) int {
	if failure, ok := providerFailureDetails(err); ok {
		return failure.statusCode
	}
	var upstream *upstreamHTTPError
	if errors.As(err, &upstream) {
		return upstream.StatusCode
	}
	return 0
}

func isRateLimited(err error) bool {
	if failure, ok := providerFailureDetails(err); ok {
		return failure.rateLimited
	}
	return statusCodeFor(err) == http.StatusTooManyRequests
}

func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds < 0 {
			return 0
		}
		return time.Duration(seconds) * time.Second
	}
	if retryAt, err := http.ParseTime(value); err == nil && retryAt.After(now) {
		return retryAt.Sub(now)
	}
	return 0
}

type skipProviderWaitTestKey struct{}

// WithoutProviderWaitForTest skips pacing and retry timers only for the
// supplied test context. Retry decisions, attempt limits and cancellation
// remain unchanged; production requests never set this key.
func WithoutProviderWaitForTest(ctx context.Context) context.Context {
	return context.WithValue(ctx, skipProviderWaitTestKey{}, true)
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	if ctx.Value(skipProviderWaitTestKey{}) == true {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
