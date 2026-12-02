package providers

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

func baseProviderStatus(provider Provider) model.ProviderStatus {
	status := model.ProviderStatus{
		ID: provider.ID(), Name: provider.Name(), Kind: provider.Kind(), Enabled: provider.Enabled(),
		Configured: provider.Configured(), DownloadConfigured: provider.DownloadConfigured(),
		State: "unchecked", Message: "待检测", SearchMessage: "搜索待检测", DownloadMessage: "下载待检测",
	}
	initializeProviderStages(&status, provider)
	if !provider.Enabled() {
		status.State = "disabled"
		status.Message = "已停用"
		status.SearchMessage = "已停用"
		status.DownloadMessage = "已停用"
		setProviderStageMessages(&status, "已停用")
		return status
	}
	if !provider.Configured() {
		status.State = "unconfigured"
		status.Message = "未配置搜索凭据"
		status.SearchMessage = "未配置"
		status.DownloadMessage = "未配置"
		setProviderStageMessages(&status, "未配置")
		return status
	}
	if !provider.DownloadConfigured() {
		status.State = "degraded"
		status.Message = "仅搜索配置，自动下载未配置"
		status.DownloadMessage = "未配置下载鉴权"
	}
	return status
}

func checkedProviderStatus(provider Provider, result ProviderCheck, checkedAt time.Time) model.ProviderStatus {
	status := baseProviderStatus(provider)
	status.SearchCheckedAt = checkedAt
	status.SearchHealthy = result.SearchErr == nil
	if result.SearchErr == nil {
		status.SearchMessage = result.SearchMessage
		if status.SearchMessage == "" {
			status.SearchMessage = "搜索接口正常"
		}
	} else {
		status.SearchMessage = result.SearchErr.Error()
	}
	status.DownloadCheckedAt = checkedAt
	status.DownloadHealthy = result.DownloadErr == nil && provider.DownloadConfigured()
	status.DownloadVerified = result.DownloadVerified
	if result.DownloadErr == nil && provider.DownloadConfigured() {
		status.DownloadMessage = result.DownloadMessage
		if status.DownloadMessage == "" {
			status.DownloadMessage = "下载鉴权正常"
		}
	} else if result.DownloadErr != nil {
		status.DownloadMessage = result.DownloadErr.Error()
	}
	if provider.Kind() == "opensubtitles" && provider.DownloadConfigured() {
		status.AuthCheckedAt = checkedAt
		status.AuthVerified = true
		status.AuthHealthy = result.DownloadErr == nil
		if result.DownloadErr == nil {
			status.AuthMessage = "账号鉴权正常"
		} else {
			status.AuthMessage = result.DownloadErr.Error()
		}
	}
	if provider.Kind() != "opensubtitles" {
		updateGenericCheckedStages(&status, provider, result, checkedAt)
	}
	return recomputeProviderStatus(status)
}

func mergeProviderConfiguration(status model.ProviderStatus, provider Provider) model.ProviderStatus {
	status.ID = provider.ID()
	status.Name = provider.Name()
	status.Kind = provider.Kind()
	status.Enabled = provider.Enabled()
	status.Configured = provider.Configured()
	status.DownloadConfigured = provider.DownloadConfigured()
	return recomputeProviderStatus(status)
}

func mergeProviderRuntimeStatus(status *model.ProviderStatus, cached model.ProviderStatus) {
	status.LastSuccessAt = cached.LastSuccessAt
	status.LastFailureAt = cached.LastFailureAt
	status.FailureSince = cached.FailureSince
	status.RetryAt = cached.RetryAt
	status.ConsecutiveFailures = cached.ConsecutiveFailures
}

// cachedProviderStatus returns the latest in-memory status while keeping
// retry_at strictly tied to an active cooldown. Expiry alone is not recovery:
// the continuous failure fields remain until a real provider request succeeds.
func (m *Manager) cachedProviderStatus(providerID string, now time.Time) (model.ProviderStatus, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	status, exists := m.statuses[providerID]
	if !exists {
		return model.ProviderStatus{}, false
	}
	circuit, circuitExists := m.circuits[providerID]
	if !circuitExists || !circuit.OpenUntil.After(now) {
		status.RetryAt = nil
		m.statuses[providerID] = status
	}
	return status, true
}

func markProviderStatusFailure(status *model.ProviderStatus, failedAt time.Time, circuit circuitState) {
	failedAtCopy := failedAt
	status.LastFailureAt = &failedAtCopy
	if !circuit.FailureSince.IsZero() {
		failureSince := circuit.FailureSince
		status.FailureSince = &failureSince
		status.ConsecutiveFailures = circuit.Failures
	} else {
		if status.FailureSince == nil {
			failureSince := failedAt
			status.FailureSince = &failureSince
		}
		status.ConsecutiveFailures++
	}
	if circuit.OpenUntil.After(failedAt) {
		retryAt := circuit.OpenUntil
		status.RetryAt = &retryAt
	} else {
		status.RetryAt = nil
	}
}

func markProviderStatusSuccess(status *model.ProviderStatus, succeededAt time.Time, clearFailure bool) {
	succeededAtCopy := succeededAt
	status.LastSuccessAt = &succeededAtCopy
	if clearFailure {
		status.FailureSince = nil
		status.RetryAt = nil
		status.ConsecutiveFailures = 0
	}
}

func recomputeProviderStatus(status model.ProviderStatus) model.ProviderStatus {
	status.Healthy = false
	if !status.Enabled {
		status.State = "disabled"
		status.Message = "已停用"
		return status
	}
	if !status.Configured {
		status.State = "unconfigured"
		status.Message = "未配置搜索凭据"
		return status
	}
	status.CheckedAt = latestTime(
		status.SearchCheckedAt, status.DownloadCheckedAt, status.AuthCheckedAt,
		status.LinkCheckedAt, status.FileCheckedAt,
	)
	if !status.SearchCheckedAt.IsZero() && !status.SearchHealthy {
		status.State = "unavailable"
		if isTemporaryStatusMessage(status.SearchMessage) {
			status.Message = "搜索服务暂时不可用"
		} else {
			status.Message = "搜索能力异常"
		}
		return status
	}
	if !status.DownloadConfigured && !status.DownloadCheckedAt.IsZero() && status.SearchCheckedAt.IsZero() {
		status.State = "degraded"
		status.Message = "自动下载未配置，搜索能力待检测"
		return status
	}
	if status.SearchCheckedAt.IsZero() || (status.DownloadConfigured && status.DownloadCheckedAt.IsZero()) {
		status.State = "unchecked"
		if status.SearchCheckedAt.IsZero() {
			status.Message = "待检测"
		} else {
			status.Message = "搜索已检测，下载待检测"
		}
		return status
	}
	if status.SearchHealthy && status.DownloadHealthy && status.DownloadVerified {
		status.State = "healthy"
		status.Healthy = true
		status.Message = "搜索与下载能力正常"
		return status
	}
	if status.SearchHealthy && !status.DownloadConfigured {
		status.State = "degraded"
		status.Message = "仅搜索可用，自动下载未配置"
		return status
	}
	if status.SearchHealthy && status.DownloadHealthy && !status.DownloadVerified {
		status.State = "unchecked"
		status.Message = "搜索与下载鉴权正常，实际下载待验证"
		status.DownloadMessage = "下载鉴权正常，实际下载待验证"
		return status
	}
	if status.SearchHealthy && isTemporaryStatusMessage(status.DownloadMessage) {
		status.State = "unavailable"
		status.Message = "下载服务暂时不可用，搜索仍可用"
		return status
	}
	if status.SearchHealthy || status.DownloadHealthy {
		status.State = "degraded"
		status.Message = "部分能力异常"
		return status
	}
	status.State = "unavailable"
	status.Message = "当前不可用"
	return status
}

func isTemporaryStatusMessage(message string) bool {
	return strings.Contains(message, "暂时不可用") || strings.Contains(message, "频率") ||
		strings.Contains(message, "额度") || strings.Contains(message, "熔断") || strings.Contains(message, "超时")
}

func latestTime(values ...time.Time) time.Time {
	var latest time.Time
	for _, value := range values {
		if value.After(latest) {
			latest = value
		}
	}
	return latest
}

func (m *Manager) noteSearchResult(providerID string, err error) {
	m.mu.Lock()
	provider := m.providers[providerID]
	if provider == nil {
		m.mu.Unlock()
		return
	}
	status, exists := m.statuses[providerID]
	if !exists {
		status = baseProviderStatus(provider)
	}
	now := time.Now()
	status.SearchCheckedAt = now
	status.SearchHealthy = err == nil
	if err == nil {
		status.SearchMessage = "搜索接口正常"
		circuit := m.circuits[providerID]
		clearFailure := !circuit.OpenUntil.After(now)
		markProviderStatusSuccess(&status, now, clearFailure)
	} else {
		status.SearchMessage = err.Error()
		markProviderStatusFailure(&status, now, m.circuits[providerID])
	}
	m.statuses[providerID] = recomputeProviderStatus(mergeProviderConfiguration(status, provider))
	m.mu.Unlock()
}

func (m *Manager) noteDownloadResult(providerID string, err error, openUntil time.Time) {
	m.mu.Lock()
	provider := m.providers[providerID]
	if provider == nil {
		m.mu.Unlock()
		return
	}
	status, exists := m.statuses[providerID]
	if !exists {
		status = baseProviderStatus(provider)
	}
	now := time.Now()
	status.DownloadCheckedAt = now
	status.DownloadHealthy = err == nil
	status.DownloadVerified = true
	if err == nil {
		status.DownloadMessage = "下载接口正常"
		markProviderStatusSuccess(&status, now, true)
	} else {
		status.DownloadMessage = err.Error()
		if openUntil.After(time.Now()) && !strings.Contains(status.DownloadMessage, "熔断") {
			status.DownloadMessage += "；已暂停约 " + formatDurationCN(time.Until(openUntil))
		}
		markProviderStatusFailure(&status, now, m.circuits[providerID])
	}
	if provider.Kind() == "opensubtitles" {
		updateOpenSubtitlesDownloadStages(&status, err, now)
	} else {
		updateGenericDownloadStages(&status, provider, err, now)
	}
	m.statuses[providerID] = recomputeProviderStatus(mergeProviderConfiguration(status, provider))
	m.mu.Unlock()
}

func initializeProviderStages(status *model.ProviderStatus, provider Provider) {
	switch provider.Kind() {
	case "opensubtitles":
		status.AuthMessage = "账号鉴权待检测"
		status.LinkMessage = "下载链接待验证"
		status.FileMessage = "字幕文件待验证"
		if !provider.DownloadConfigured() {
			status.AuthMessage = "未配置用户名和密码"
			status.LinkMessage = "等待下载鉴权配置"
			status.FileMessage = "等待下载鉴权配置"
		}
	default:
		status.AuthMessage = "凭据随搜索请求检测"
		status.LinkMessage = "下载链接待实际下载验证"
		status.FileMessage = "字幕文件待实际下载验证"
	}
}

func setProviderStageMessages(status *model.ProviderStatus, message string) {
	status.AuthMessage = message
	status.LinkMessage = message
	status.FileMessage = message
}

func updateGenericCheckedStages(status *model.ProviderStatus, provider Provider, result ProviderCheck, checkedAt time.Time) {
	if result.SearchErr == nil {
		status.AuthHealthy = true
		status.AuthVerified = true
		status.AuthCheckedAt = checkedAt
		status.AuthMessage = "凭据可用于搜索"
	}
	if result.DownloadVerified {
		status.FileVerified = true
		status.FileHealthy = result.DownloadErr == nil
		status.FileCheckedAt = checkedAt
		status.FileMessage = status.DownloadMessage
		status.LinkVerified = true
		status.LinkHealthy = result.DownloadErr == nil
		status.LinkCheckedAt = checkedAt
		status.LinkMessage = status.DownloadMessage
	}
}

func updateGenericDownloadStages(status *model.ProviderStatus, provider Provider, err error, checkedAt time.Time) {
	status.AuthVerified, status.AuthHealthy, status.AuthCheckedAt = true, err == nil, checkedAt
	status.LinkVerified, status.LinkHealthy, status.LinkCheckedAt = true, err == nil, checkedAt
	status.FileVerified, status.FileHealthy, status.FileCheckedAt = true, err == nil, checkedAt
	status.AuthMessage = "凭据已用于下载请求"
	status.LinkMessage = status.DownloadMessage
	status.FileMessage = status.DownloadMessage
}

func updateOpenSubtitlesDownloadStages(status *model.ProviderStatus, err error, checkedAt time.Time) {
	if err == nil {
		status.AuthHealthy, status.AuthVerified, status.AuthMessage, status.AuthCheckedAt = true, true, "账号鉴权正常", checkedAt
		status.LinkHealthy, status.LinkVerified, status.LinkMessage, status.LinkCheckedAt = true, true, "下载链接生成正常", checkedAt
		status.FileHealthy, status.FileVerified, status.FileMessage, status.FileCheckedAt = true, true, "字幕文件获取正常", checkedAt
		return
	}
	operation := providerFailureOperation(err)
	statusCode := statusCodeFor(err)
	if statusCode == 401 || statusCode == 403 || operation == openSubtitlesAuthOperation {
		status.AuthHealthy, status.AuthVerified, status.AuthMessage, status.AuthCheckedAt = false, true, err.Error(), checkedAt
		status.LinkHealthy, status.LinkVerified, status.LinkMessage, status.LinkCheckedAt = false, false, "等待账号鉴权", time.Time{}
		status.FileHealthy, status.FileVerified, status.FileMessage, status.FileCheckedAt = false, false, "等待账号鉴权", time.Time{}
		return
	}
	if operation == openSubtitlesLinkOperation {
		status.AuthHealthy, status.AuthVerified, status.AuthMessage, status.AuthCheckedAt = true, true, "账号鉴权正常", checkedAt
		status.LinkHealthy, status.LinkVerified, status.LinkMessage, status.LinkCheckedAt = false, true, err.Error(), checkedAt
		status.FileHealthy, status.FileVerified, status.FileMessage, status.FileCheckedAt = false, false, "等待下载链接", time.Time{}
		return
	}
	if operation == openSubtitlesFileOperation {
		status.AuthHealthy, status.AuthVerified, status.AuthMessage, status.AuthCheckedAt = true, true, "账号鉴权正常", checkedAt
		status.LinkHealthy, status.LinkVerified, status.LinkMessage, status.LinkCheckedAt = true, true, "下载链接生成正常", checkedAt
		status.FileHealthy, status.FileVerified, status.FileMessage, status.FileCheckedAt = false, true, err.Error(), checkedAt
	}
}

func mergeObservedDownloadStatus(current, cached model.ProviderStatus) model.ProviderStatus {
	if current.Kind != "opensubtitles" {
		if cached.DownloadVerified {
			current.DownloadVerified = true
			current.DownloadHealthy = cached.DownloadHealthy
			current.DownloadMessage = cached.DownloadMessage
			current.DownloadCheckedAt = cached.DownloadCheckedAt
		}
		if cached.AuthVerified {
			current.AuthHealthy, current.AuthVerified = cached.AuthHealthy, true
			current.AuthMessage, current.AuthCheckedAt = cached.AuthMessage, cached.AuthCheckedAt
		}
		if cached.LinkVerified {
			current.LinkHealthy, current.LinkVerified = cached.LinkHealthy, true
			current.LinkMessage, current.LinkCheckedAt = cached.LinkMessage, cached.LinkCheckedAt
		}
		if cached.FileVerified {
			current.FileHealthy, current.FileVerified = cached.FileHealthy, true
			current.FileMessage, current.FileCheckedAt = cached.FileMessage, cached.FileCheckedAt
		}
		return current
	}
	if current.AuthVerified && !current.AuthHealthy {
		return current
	}
	if cached.DownloadVerified {
		current.DownloadVerified = true
		current.DownloadHealthy = cached.DownloadHealthy
		current.DownloadMessage = cached.DownloadMessage
		current.DownloadCheckedAt = cached.DownloadCheckedAt
	}
	if cached.LinkVerified {
		current.LinkHealthy = cached.LinkHealthy
		current.LinkVerified = true
		current.LinkMessage = cached.LinkMessage
		current.LinkCheckedAt = cached.LinkCheckedAt
	}
	if cached.FileVerified {
		current.FileHealthy = cached.FileHealthy
		current.FileVerified = true
		current.FileMessage = cached.FileMessage
		current.FileCheckedAt = cached.FileCheckedAt
	}
	return current
}

func (m *Manager) openCircuit(providerID string, err error, openUntil time.Time, blockSearch bool) {
	m.mu.Lock()
	if m.circuits == nil {
		m.circuits = make(map[string]circuitState)
	}
	now := time.Now()
	current := m.circuits[providerID]
	firstFailure := current.Failures == 0
	if current.FailureSince.IsZero() {
		current.FailureSince = now
	}
	current.Failures++
	current.OpenUntil = openUntil
	safeErr := m.redactError(err)
	current.LastError = safeErr.Error()
	current.Category = providerFailureCategory(err)
	if current.Category == "" {
		current.Category = "provider_failure"
	}
	current.LastFailure = now
	current.BlockSearch = current.BlockSearch || blockSearch
	m.circuits[providerID] = current
	logger := m.logger
	m.mu.Unlock()
	if logger == nil {
		logger = slog.Default()
	}
	if firstFailure {
		cause := errors.New(m.redactErrorCause(err))

		logger.Warn("PROVIDER_FAILURE",
			"provider", providerID, "operation", providerFailureOperation(err),
			"category", current.Category, "message", safeErr.Error(),
			"retry_at", openUntil, "consecutive_failures", current.Failures, "cause", cause,
		)
	}
	logger.Info("PROVIDER_CIRCUIT_OPEN",
		"provider", providerID, "category", current.Category, "retry_at", openUntil,
		"duration_ms", time.Until(openUntil).Milliseconds(), "consecutive_failures", current.Failures,
	)
}

func (m *Manager) recoverProvider(providerID string, recoveredAt time.Time, clearActive bool) {
	m.mu.Lock()
	circuit, exists := m.circuits[providerID]
	status, statusExists := m.statuses[providerID]
	shouldClear := exists && (clearActive || !circuit.OpenUntil.After(recoveredAt))
	hadFailure := shouldClear
	if shouldClear {
		delete(m.circuits, providerID)
	}
	if statusExists {
		markProviderStatusSuccess(&status, recoveredAt, !exists || shouldClear)
		m.statuses[providerID] = status
	}
	logger := m.logger
	m.mu.Unlock()
	if !hadFailure {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}
	failureSince := circuit.FailureSince
	downtime := int64(0)
	if !failureSince.IsZero() {
		downtime = recoveredAt.Sub(failureSince).Milliseconds()
	}
	logger.Info("PROVIDER_RECOVERED",
		"provider", providerID, "recovered_at", recoveredAt, "failure_since", failureSince,
		"downtime_ms", downtime, "previous_reason", circuit.Category,
		"previous_failures", circuit.Failures,
	)
}

func fairResultLimit(results []model.SearchResult, limit int) []model.SearchResult {
	providers := make(map[string]bool)
	for _, result := range results {
		providers[result.Provider] = true
	}
	if limit > 0 && limit < len(providers) {
		limit = len(providers)
	}
	if limit <= 0 || len(results) <= limit {
		return results
	}
	include := make(map[int]bool, limit)
	seenProvider := make(map[string]bool)
	for index, result := range results {
		if !seenProvider[result.Provider] && len(include) < limit {
			include[index] = true
			seenProvider[result.Provider] = true
		}
	}
	for index := range results {
		if len(include) >= limit {
			break
		}
		include[index] = true
	}
	output := make([]model.SearchResult, 0, limit)
	for index, result := range results {
		if include[index] {
			output = append(output, result)
		}
	}
	return output
}

func formatDurationCN(duration time.Duration) string {
	duration = duration.Round(time.Second)
	if duration < time.Second {
		duration = time.Second
	}
	if duration < time.Minute {
		return fmt.Sprintf("%d 秒", int(duration/time.Second))
	}
	minutes := int((duration + time.Minute - 1) / time.Minute)
	return fmt.Sprintf("%d 分钟", minutes)
}

func (m *Manager) redactErrorCause(err error) string {
	if err == nil { return "" }
	cause := err
	if failure, ok := providerFailureDetails(err); ok && failure.cause != nil { cause = failure.cause }
	return m.redactError(cause).Error()
}
