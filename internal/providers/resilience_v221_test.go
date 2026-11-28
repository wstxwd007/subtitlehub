package providers

import (
	"bytes"
	"context"
	"crypto/x509"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

type resilienceTestProvider struct {
	mu          sync.Mutex
	id          string
	name        string
	searchErr   error
	checkResult ProviderCheck
	searches    int
	checks      int
}

func (p *resilienceTestProvider) ID() string               { return p.id }
func (p *resilienceTestProvider) Name() string             { return p.name }
func (p *resilienceTestProvider) Kind() string             { return "test" }
func (p *resilienceTestProvider) Enabled() bool            { return true }
func (p *resilienceTestProvider) Configured() bool         { return true }
func (p *resilienceTestProvider) DownloadConfigured() bool { return true }
func (p *resilienceTestProvider) Search(context.Context, model.SearchRequest) ([]model.SearchResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.searches++
	if p.searchErr != nil {
		return nil, p.searchErr
	}
	return []model.SearchResult{{ProviderFileID: "42", Title: "Movie", FileName: "Movie.zh-CN.srt", Language: "zh-cn"}}, nil
}
func (p *resilienceTestProvider) Download(context.Context, model.FileRef) (model.DownloadedFile, error) {
	return model.DownloadedFile{}, nil
}
func (p *resilienceTestProvider) Check(context.Context) ProviderCheck {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.checks++
	return p.checkResult
}
func (p *resilienceTestProvider) counts() (int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.searches, p.checks
}
func (p *resilienceTestProvider) setCheck(result ProviderCheck) {
	p.mu.Lock()
	p.checkResult = result
	p.mu.Unlock()
}

func (p *resilienceTestProvider) setSearchError(err error) {
	p.mu.Lock()
	p.searchErr = err
	p.mu.Unlock()
}

func newResilienceTestManager(providers ...Provider) (*Manager, *bytes.Buffer) {
	providerMap := make(map[string]Provider, len(providers))
	priority := make(map[string]int, len(providers))
	for index, provider := range providers {
		providerMap[provider.ID()] = provider
		priority[provider.ID()] = index
	}
	logBuffer := &bytes.Buffer{}
	return &Manager{
		providers: providerMap, settings: model.Settings{MaxSearchResults: 30},
		statuses: make(map[string]model.ProviderStatus), circuits: make(map[string]circuitState),
		searchPriority: priority, downloadPriority: priority,
		logger: slog.New(slog.NewJSONHandler(logBuffer, nil)),
	}, logBuffer
}

func expiredTLSFailure(providerID, providerName string) error {
	cause := x509.CertificateInvalidError{
		Cert: &x509.Certificate{
			NotBefore: time.Now().Add(-48 * time.Hour),
			NotAfter:  time.Now().Add(-time.Hour),
		},
		Reason: x509.Expired,
	}
	failure, _ := friendlyNetworkFailure(providerID, providerName, "搜索", cause)
	return failure
}

func TestTLSExpiredSearchOpensLongCircuitAndSkipsNextRequest(t *testing.T) {
	failing := &resilienceTestProvider{id: "assrt", name: "ASSRT 射手网"}
	failing.searchErr = expiredTLSFailure(failing.id, failing.name)
	healthy := &resilienceTestProvider{id: "healthy", name: "Healthy"}
	manager, logs := newResilienceTestManager(failing, healthy)

	results, firstErrors := manager.Search(context.Background(), model.SearchRequest{Query: "Movie"})
	if len(results) != 1 || results[0].Provider != healthy.id || !strings.Contains(firstErrors[failing.id], "TLS 证书已过期") {
		t.Fatalf("first search did not preserve partial success: results=%+v errors=%+v", results, firstErrors)
	}
	firstSearches, _ := failing.counts()
	_, secondErrors := manager.Search(context.Background(), model.SearchRequest{Query: "Movie"})
	secondSearches, _ := failing.counts()
	if firstSearches != 1 || secondSearches != 1 || !strings.Contains(secondErrors[failing.id], "自动重试") {
		t.Fatalf("active TLS circuit did not skip: calls=%d/%d errors=%+v", firstSearches, secondSearches, secondErrors)
	}
	manager.mu.RLock()
	circuit := manager.circuits[failing.id]
	status := manager.statuses[failing.id]
	manager.mu.RUnlock()
	if circuit.Category != "tls_expired" || time.Until(circuit.OpenUntil) < 9*time.Minute+55*time.Second {
		t.Fatalf("TLS circuit is not the long cooldown: %+v", circuit)
	}
	if status.RetryAt == nil || status.FailureSince == nil || status.LastFailureAt == nil || status.ConsecutiveFailures != 1 {
		t.Fatalf("TLS runtime status missing: %+v", status)
	}
	if strings.Count(logs.String(), "PROVIDER_FAILURE") != 1 ||
		strings.Count(logs.String(), "PROVIDER_CIRCUIT_OPEN") != 1 {
		t.Fatalf("ordinary circuit skip repeated lifecycle logs: %s", logs.String())
	}
}

func TestProviderCheckFailureOpensCircuitAndSuccessBypassesAndRecovers(t *testing.T) {
	provider := &resilienceTestProvider{id: "assrt", name: "ASSRT 射手网"}
	failure := expiredTLSFailure(provider.id, provider.name)
	provider.setCheck(ProviderCheck{SearchErr: failure, DownloadErr: failure})
	manager, logs := newResilienceTestManager(provider)

	failedStatus, ok := manager.Status(context.Background(), provider.id, true)
	if !ok || failedStatus.SearchHealthy || failedStatus.RetryAt == nil || failedStatus.FailureSince == nil ||
		failedStatus.ConsecutiveFailures != 1 {
		t.Fatalf("failed check did not open observable circuit: %+v", failedStatus)
	}
	firstFailureSince := *failedStatus.FailureSince
	_, errorsByProvider := manager.Search(context.Background(), model.SearchRequest{Query: "Movie"})
	searches, checks := provider.counts()
	if searches != 0 || checks != 1 || !strings.Contains(errorsByProvider[provider.id], "已跳过本次请求") {
		t.Fatalf("search did not honor check circuit: searches=%d checks=%d errors=%+v", searches, checks, errorsByProvider)
	}
	refreshedStatus, ok := manager.Status(context.Background(), provider.id, true)
	_, checks = provider.counts()
	if !ok || checks != 2 || refreshedStatus.ConsecutiveFailures != 2 || refreshedStatus.RetryAt == nil ||
		refreshedStatus.FailureSince == nil || !refreshedStatus.FailureSince.Equal(firstFailureSince) {
		t.Fatalf("manual failed check did not bypass and refresh circuit: status=%+v checks=%d", refreshedStatus, checks)
	}

	provider.setCheck(ProviderCheck{SearchMessage: "搜索接口正常", DownloadMessage: "下载鉴权正常"})
	recoveredStatus, ok := manager.Status(context.Background(), provider.id, true)
	_, checks = provider.counts()
	if !ok || checks != 3 {
		t.Fatalf("manual check did not bypass circuit: ok=%v checks=%d", ok, checks)
	}
	manager.mu.RLock()
	_, circuitExists := manager.circuits[provider.id]
	manager.mu.RUnlock()
	if circuitExists || recoveredStatus.RetryAt != nil || recoveredStatus.FailureSince != nil ||
		recoveredStatus.ConsecutiveFailures != 0 || recoveredStatus.LastSuccessAt == nil {
		t.Fatalf("successful check did not recover runtime state: %+v circuit=%v", recoveredStatus, circuitExists)
	}
	if strings.Count(logs.String(), "PROVIDER_RECOVERED") != 1 {
		t.Fatalf("recovery log count mismatch: %s", logs.String())
	}
	results, providerErrors := manager.Search(context.Background(), model.SearchRequest{Query: "Movie"})
	searches, _ = provider.counts()
	if searches != 1 || len(results) != 1 || len(providerErrors) != 0 {
		t.Fatalf("provider was not restored to search: searches=%d results=%+v errors=%+v", searches, results, providerErrors)
	}
}

func TestCircuitExpiryPreservesFailurePeriodUntilRealSuccess(t *testing.T) {
	provider := &resilienceTestProvider{id: "assrt", name: "ASSRT 射手网"}
	provider.setSearchError(expiredTLSFailure(provider.id, provider.name))
	manager, logs := newResilienceTestManager(provider)

	manager.Search(context.Background(), model.SearchRequest{Query: "Movie"})
	manager.mu.RLock()
	firstCircuit := manager.circuits[provider.id]
	firstStatus := manager.statuses[provider.id]
	manager.mu.RUnlock()
	if firstStatus.FailureSince == nil || firstStatus.LastFailureAt == nil || firstStatus.RetryAt == nil {
		t.Fatalf("first failure state missing: %+v", firstStatus)
	}
	firstFailureSince := *firstStatus.FailureSince
	firstFailureAt := *firstStatus.LastFailureAt

	manager.mu.Lock()
	firstCircuit.OpenUntil = time.Now().Add(-time.Second)
	manager.circuits[provider.id] = firstCircuit
	manager.mu.Unlock()
	expiredStatus, ok := manager.Status(context.Background(), provider.id, false)
	if !ok || expiredStatus.RetryAt != nil || expiredStatus.FailureSince == nil ||
		!expiredStatus.FailureSince.Equal(firstFailureSince) || expiredStatus.ConsecutiveFailures != 1 {
		t.Fatalf("expired cooldown changed continuous failure state: %+v", expiredStatus)
	}

	manager.Search(context.Background(), model.SearchRequest{Query: "Movie"})
	manager.mu.RLock()
	secondCircuit := manager.circuits[provider.id]
	secondStatus := manager.statuses[provider.id]
	manager.mu.RUnlock()
	if secondCircuit.Failures != 2 || secondStatus.ConsecutiveFailures != 2 || secondStatus.RetryAt == nil ||
		secondStatus.FailureSince == nil || !secondStatus.FailureSince.Equal(firstFailureSince) ||
		secondStatus.LastFailureAt == nil || !secondStatus.LastFailureAt.After(firstFailureAt) {
		t.Fatalf("repeated failure reset or failed to reopen circuit: circuit=%+v status=%+v", secondCircuit, secondStatus)
	}

	provider.setSearchError(nil)
	manager.mu.Lock()
	secondCircuit.OpenUntil = time.Now().Add(-time.Second)
	manager.circuits[provider.id] = secondCircuit
	manager.mu.Unlock()
	results, providerErrors := manager.Search(context.Background(), model.SearchRequest{Query: "Movie"})
	recoveredStatus, ok := manager.Status(context.Background(), provider.id, false)
	manager.mu.RLock()
	_, circuitExists := manager.circuits[provider.id]
	manager.mu.RUnlock()
	if len(results) != 1 || len(providerErrors) != 0 || !ok || circuitExists ||
		recoveredStatus.FailureSince != nil || recoveredStatus.RetryAt != nil ||
		recoveredStatus.ConsecutiveFailures != 0 || recoveredStatus.LastSuccessAt == nil {
		t.Fatalf("real success did not end failure period: results=%+v errors=%+v status=%+v circuit=%v",
			results, providerErrors, recoveredStatus, circuitExists)
	}
	if strings.Count(logs.String(), "PROVIDER_RECOVERED") != 1 {
		t.Fatalf("recovery log count mismatch: %s", logs.String())
	}
}

func TestRetryAfterControlsSearchCircuitAndStatus(t *testing.T) {
	provider := &resilienceTestProvider{id: "limited", name: "Limited"}
	provider.searchErr = newProviderFailure(provider.id, "搜索", "Limited 频率或额度限制", &upstreamHTTPError{
		StatusCode: http.StatusTooManyRequests,
		RetryAfter: 2 * time.Minute,
	})
	manager, _ := newResilienceTestManager(provider)
	started := time.Now()
	manager.Search(context.Background(), model.SearchRequest{Query: "Movie"})
	manager.mu.RLock()
	circuit := manager.circuits[provider.id]
	status := manager.statuses[provider.id]
	manager.mu.RUnlock()
	if circuit.OpenUntil.Before(started.Add(119*time.Second)) || status.RetryAt == nil ||
		status.RetryAt.Before(started.Add(119*time.Second)) {
		t.Fatalf("Retry-After did not control circuit/status: circuit=%+v status=%+v", circuit, status)
	}
}

func TestRecoverableNetworkFailuresUseShortCircuit(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{"timeout", context.DeadlineExceeded},
		{"temporary DNS", &net.DNSError{Name: "provider.invalid", Err: "temporary", IsTemporary: true}},
		{"connection reset", &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			failure, ok := friendlyNetworkFailure("provider", "Provider", "搜索", test.err)
			if !ok || !circuitWorthyProviderError(failure) || circuitDelayFor(failure) != defaultCircuitOpenDuration {
				t.Fatalf("short failure classification mismatch: err=%v failure=%+v delay=%v", test.err, failure, circuitDelayFor(failure))
			}
		})
	}
}

func TestProviderCircuitStateSupportsConcurrentChecksAndReads(t *testing.T) {
	provider := &resilienceTestProvider{id: "concurrent", name: "Concurrent"}
	failure := expiredTLSFailure(provider.id, provider.name)
	provider.setCheck(ProviderCheck{SearchErr: failure, DownloadErr: failure})
	manager, _ := newResilienceTestManager(provider)
	var wait sync.WaitGroup
	for index := 0; index < 12; index++ {
		wait.Add(1)
		go func(check bool) {
			defer wait.Done()
			manager.Status(context.Background(), provider.id, check)
		}(index%3 == 0)
	}
	wait.Wait()
	manager.mu.RLock()
	circuit := manager.circuits[provider.id]
	status := manager.statuses[provider.id]
	manager.mu.RUnlock()
	if circuit.Failures == 0 || status.ConsecutiveFailures == 0 || status.RetryAt == nil {
		t.Fatalf("concurrent runtime state was lost: circuit=%+v status=%+v", circuit, status)
	}
}
