package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/wstxwd007/subtitlehub/internal/matcher"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

const (
	maxResponseBytes       = 8 << 20
	maxDownloadBytes       = 64 << 20
	providerUserAgent      = "SubtitleHub/0.2.25"
	openSubtitlesUserAgent = "SubtitleHub v0.2.25"
)

type Provider interface {
	ID() string
	Name() string
	Kind() string
	Enabled() bool
	Configured() bool
	DownloadConfigured() bool
	Search(context.Context, model.SearchRequest) ([]model.SearchResult, error)
	Download(context.Context, model.FileRef) (model.DownloadedFile, error)
	Check(context.Context) ProviderCheck
}

type ProviderCheck struct {
	SearchErr        error
	DownloadErr      error
	DownloadVerified bool
	SearchMessage    string
	DownloadMessage  string
}

type circuitState struct {
	Failures     int
	OpenUntil    time.Time
	LastError    string
	Category     string
	FailureSince time.Time
	LastFailure  time.Time
	BlockSearch  bool
}

type Manager struct {
	mu               sync.RWMutex
	providers        map[string]Provider
	settings         model.Settings
	statuses         map[string]model.ProviderStatus
	circuits         map[string]circuitState
	searchPriority   map[string]int
	downloadPriority map[string]int
	logger           *slog.Logger
	sensitiveValues  []string
	idleClosers      []idleConnectionCloser
	closeOnce        sync.Once
}

type idleConnectionCloser interface {
	CloseIdleConnections()
}

func NewManager(settings model.Settings, providerSettings model.ProviderSettings, loggers ...*slog.Logger) (*Manager, error) {
	client, err := newHTTPClient(settings.ProxyURL, settings.RequestTimeoutSeconds)
	if err != nil {
		return nil, err
	}
	logger := slog.Default()
	if len(loggers) > 0 && loggers[0] != nil {
		logger = loggers[0]
	}
	openClient, err := newOpenSubtitlesHTTPClient(settings.ProxyURL, settings.RequestTimeoutSeconds)
	if err != nil {
		client.CloseIdleConnections()
		return nil, err
	}
	m := &Manager{
		settings:         settings,
		statuses:         make(map[string]model.ProviderStatus),
		circuits:         make(map[string]circuitState),
		searchPriority:   make(map[string]int),
		downloadPriority: make(map[string]int),
		logger:           logger,
		idleClosers:      []idleConnectionCloser{client, openClient},
	}
	m.sensitiveValues = collectSensitiveValues(settings, providerSettings)
	m.providers = make(map[string]Provider)
	removed := make(map[string]bool, len(providerSettings.Removed))
	for _, id := range providerSettings.Removed {
		removed[id] = true
	}
	if !removed["subhd"] {
		m.providers["subhd"] = newSubHD(client, providerSettings.SubHD)
	}
	if !removed["assrt"] {
		m.providers["assrt"] = newASSRT(client, providerSettings.ASSRT)
	}
	if !removed["opensubtitles"] {
		m.providers["opensubtitles"] = newOpenSubtitlesWithIdentity(openClient, providerSettings.OpenSubtitles, "opensubtitles", "OpenSubtitles", logger)
	}
	for _, custom := range providerSettings.Custom {
		if _, exists := m.providers[custom.ID]; exists || strings.TrimSpace(custom.ID) == "" {
			continue
		}
		switch strings.ToLower(custom.Type) {
		case "assrt":
			m.providers[custom.ID] = newASSRTWithIdentity(client, model.ASSRTSettings{
				Enabled: custom.Enabled, BaseURL: custom.BaseURL, Token: custom.Token,
			}, custom.ID, custom.Name)
		case "opensubtitles":
			m.providers[custom.ID] = newOpenSubtitlesWithIdentity(openClient, model.OpenSubtitlesSettings{
				Enabled: custom.Enabled, BaseURL: custom.BaseURL, APIKey: custom.APIKey,
				Username: custom.Username, Password: custom.Password,
			}, custom.ID, custom.Name, logger)
		case "subhd":
			m.providers[custom.ID] = newSubHDWithIdentity(client, model.SubHDSettings{
				Enabled: custom.Enabled, BaseURL: custom.BaseURL, MirrorURLs: custom.MirrorURLs,
				Cookie: custom.Cookie, RequestIntervalSeconds: custom.RequestIntervalSeconds,
				TimeoutSeconds: custom.TimeoutSeconds, CooldownSeconds: custom.CooldownSeconds,
			}, custom.ID, custom.Name)
		}
	}
	m.searchPriority = buildProviderPriority(providerSettings.SearchOrder, m.providers)
	m.downloadPriority = buildProviderPriority(providerSettings.DownloadOrder, m.providers)
	return m, nil
}

// Close releases pooled idle HTTP connections. It is intentionally idempotent
// and does not interrupt requests that are currently in flight.
func (m *Manager) Close() {
	if m == nil {
		return
	}
	m.closeOnce.Do(func() {
		for _, closer := range m.idleClosers {
			if closer != nil {
				closer.CloseIdleConnections()
			}
		}
	})
}

func (m *Manager) Search(ctx context.Context, request model.SearchRequest) ([]model.SearchResult, map[string]string) {
	return m.search(ctx, request, false)
}

func (m *Manager) SearchForDownload(ctx context.Context, request model.SearchRequest) ([]model.SearchResult, map[string]string) {
	return m.search(ctx, request, true)
}

func (m *Manager) search(ctx context.Context, request model.SearchRequest, requireDownload bool) ([]model.SearchResult, map[string]string) {
	m.mu.RLock()
	list := make([]Provider, 0, len(m.providers))
	settings := m.settings
	preflightErrors := make(map[string]string)
	for _, provider := range m.providers {
		if provider.Enabled() && provider.Configured() {
			if requireDownload && !provider.DownloadConfigured() {
				preflightErrors[provider.ID()] = provider.Name() + " 未配置下载鉴权，已跳过"
				continue
			}
			if circuit := m.circuits[provider.ID()]; circuit.OpenUntil.After(time.Now()) && (requireDownload || circuit.BlockSearch) {
				operation := "下载熔断中"
				if circuit.BlockSearch {
					operation = "上游请求暂停中"
				}
				preflightErrors[provider.ID()] = fmt.Sprintf(
					"%s；%s，约 %s 后自动重试，已跳过本次请求",
					circuit.LastError, operation, formatDurationCN(time.Until(circuit.OpenUntil)),
				)
				continue
			}
			list = append(list, provider)
		}
	}
	m.mu.RUnlock()

	type response struct {
		id      string
		name    string
		kind    string
		results []model.SearchResult
		err     error
	}
	responses := make(chan response, len(list))
	var wg sync.WaitGroup
	for _, provider := range list {
		wg.Add(1)
		go func(current Provider) {
			defer wg.Done()
			results, err := current.Search(ctx, request)
			responses <- response{
				id: current.ID(), name: current.Name(), kind: current.Kind(), results: results, err: err,
			}
		}(provider)
	}
	go func() {
		wg.Wait()
		close(responses)
	}()

	combined := make([]model.SearchResult, 0)
	errorsByProvider := preflightErrors
	for item := range responses {
		if item.err != nil {
			safeErr := m.redactError(item.err)
			errorsByProvider[item.id] = safeErr.Error()
			if circuitWorthyProviderError(item.err) {
				delay := circuitDelayFor(item.err)
				m.openCircuit(item.id, item.err, time.Now().Add(delay), true)
			}
			m.noteSearchResult(item.id, safeErr)
			continue
		}
		m.recoverProvider(item.id, time.Now(), true)
		m.noteSearchResult(item.id, nil)
		for index := range item.results {
			item.results[index].Provider = item.id
			item.results[index].ProviderName = item.name
			item.results[index].ProviderType = item.kind
			matcher.AssessResult(request, &item.results[index], settings.PreferredLanguages, settings.PreferredFormats)
		}
		combined = append(combined, item.results...)
	}
	priority := m.searchPriority
	if requireDownload {
		priority = m.downloadPriority
	}
	matcher.SortWithProviderPriority(request, combined, priority)
	limit := settings.MaxSearchResults
	if limit <= 0 {
		limit = 30
	}
	combined = fairResultLimit(combined, limit)
	return combined, errorsByProvider
}

func (m *Manager) Download(ctx context.Context, ref model.FileRef) (model.DownloadedFile, error) {
	m.mu.RLock()
	provider := m.providers[ref.Provider]
	circuit := m.circuits[ref.Provider]
	m.mu.RUnlock()
	if provider == nil {
		return model.DownloadedFile{}, fmt.Errorf("unknown provider %q", ref.Provider)
	}
	if !provider.DownloadConfigured() {
		operation := "下载"
		if provider.Kind() == "opensubtitles" {
			operation = openSubtitlesAuthOperation
		}
		err := newConfigurationFailure(provider.ID(), operation, provider.Name()+" 仅配置了搜索凭据，不能下载；请补全下载鉴权信息")
		m.noteDownloadResult(provider.ID(), err, time.Time{})
		return model.DownloadedFile{}, err
	}
	if circuit.OpenUntil.After(time.Now()) {
		remaining := time.Until(circuit.OpenUntil).Round(time.Second)
		if remaining < time.Second {
			remaining = time.Second
		}
		err := newProviderFailure(
			provider.ID(), "下载",
			fmt.Sprintf("%s；下载已熔断，约 %s 后自动重试；正在改用其他字幕源", circuit.LastError, formatDurationCN(remaining)),
			errors.New(circuit.LastError),
		)
		if failure, ok := providerFailureDetails(err); ok {
			failure.providerWide = true
			err = &failure
		}
		return model.DownloadedFile{}, err
	}

	var lastErr error
	for attempt := 0; attempt <= len(downloadRetryDelays); attempt++ {
		file, err := provider.Download(ctx, ref)
		if err == nil {
			m.recoverProvider(provider.ID(), time.Now(), true)
			m.noteDownloadResult(provider.ID(), nil, time.Time{})
			return file, nil
		}
		lastErr = err
		if isRateLimited(err) {
			delay := retryAfterFor(err)
			if delay <= 0 {
				delay = defaultCircuitOpenDuration
			}
			openUntil := time.Now().Add(delay)
			m.openCircuit(provider.ID(), err, openUntil, true)
			safeErr := m.redactError(err)
			m.noteDownloadResult(provider.ID(), safeErr, openUntil)
			return model.DownloadedFile{}, safeErr
		}
		if !retryableProviderError(err) || attempt == len(downloadRetryDelays) {
			break
		}
		if err := waitForRetry(ctx, downloadRetryDelays[attempt]); err != nil {
			return model.DownloadedFile{}, err
		}
	}

	openUntil := time.Time{}
	if circuitWorthyProviderError(lastErr) {
		openUntil = time.Now().Add(circuitDelayFor(lastErr))
		m.openCircuit(provider.ID(), lastErr, openUntil, true)
	}
	safeErr := m.redactError(lastErr)
	m.noteDownloadResult(provider.ID(), safeErr, openUntil)
	return model.DownloadedFile{}, safeErr
}

func (m *Manager) Statuses(ctx context.Context, check bool) []model.ProviderStatus {
	m.mu.RLock()
	list := make([]Provider, 0, len(m.providers))
	for _, provider := range m.providers {
		list = append(list, provider)
	}
	m.mu.RUnlock()
	sort.Slice(list, func(i, j int) bool { return list[i].ID() < list[j].ID() })
	statuses := make([]model.ProviderStatus, 0, len(list))
	for _, provider := range list {
		statuses = append(statuses, m.providerStatus(ctx, provider, check))
	}
	return statuses
}

func (m *Manager) Status(ctx context.Context, providerID string, check bool) (model.ProviderStatus, bool) {
	m.mu.RLock()
	provider := m.providers[providerID]
	m.mu.RUnlock()
	if provider == nil {
		return model.ProviderStatus{}, false
	}
	return m.providerStatus(ctx, provider, check), true
}

func (m *Manager) ProviderNames() map[string]string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	names := make(map[string]string, len(m.providers))
	for id, provider := range m.providers {
		names[id] = provider.Name()
	}
	return names
}

func (m *Manager) providerStatus(ctx context.Context, provider Provider, check bool) model.ProviderStatus {
	status := baseProviderStatus(provider)
	if check && provider.Enabled() && provider.Configured() {
		checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		result := provider.Check(checkCtx)
		cancel()
		checkedAt := time.Now()
		safeResult := result
		safeResult.SearchErr = m.redactError(result.SearchErr)
		safeResult.DownloadErr = m.redactError(result.DownloadErr)
		status = checkedProviderStatus(provider, safeResult, checkedAt)
		cached, cachedExists := m.cachedProviderStatus(provider.ID(), checkedAt)
		// A connectivity/authentication probe must not erase a more
		// authoritative result from the real download chain.
		if cachedExists {
			status = mergeObservedDownloadStatus(status, cached)
			mergeProviderRuntimeStatus(&status, cached)
		}
		checkErr := result.SearchErr
		if checkErr == nil {
			checkErr = result.DownloadErr
		}
		if checkErr == nil {
			m.recoverProvider(provider.ID(), checkedAt, true)
			markProviderStatusSuccess(&status, checkedAt, true)
		} else {
			if circuitWorthyProviderError(checkErr) {
				m.openCircuit(provider.ID(), checkErr, checkedAt.Add(circuitDelayFor(checkErr)), true)
			}
			m.mu.RLock()
			circuit := m.circuits[provider.ID()]
			m.mu.RUnlock()
			markProviderStatusFailure(&status, checkedAt, circuit)
		}
		status = recomputeProviderStatus(status)
		m.mu.Lock()
		m.statuses[provider.ID()] = status
		m.mu.Unlock()
	} else if provider.Enabled() && provider.Configured() {
		cached, exists := m.cachedProviderStatus(provider.ID(), time.Now())
		if exists {
			status = mergeProviderConfiguration(cached, provider)
		}
	}
	return status
}

func newHTTPClient(proxyAddress string, timeoutSeconds int) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = 32
	transport.MaxIdleConnsPerHost = 8
	transport.IdleConnTimeout = 60 * time.Second
	if strings.TrimSpace(proxyAddress) != "" {
		proxyURL, err := url.Parse(proxyAddress)
		if err != nil || proxyURL.Scheme == "" || proxyURL.Host == "" {
			return nil, errors.New("invalid proxy URL")
		}
		transport.Proxy = http.ProxyURL(proxyURL)
	}
	if timeoutSeconds <= 0 {
		timeoutSeconds = 30
	}
	return &http.Client{Transport: transport, Timeout: time.Duration(timeoutSeconds) * time.Second}, nil
}

// OpenSubtitles gets an isolated standard Go transport. Keep protocol
// negotiation under net/http's control so TLS ALPN and the selected response
// parser can never disagree. An empty application proxy also deliberately
// ignores ambient HTTP_PROXY/HTTPS_PROXY variables inside the container.
func newOpenSubtitlesHTTPClient(proxyAddress string, timeoutSeconds int) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ForceAttemptHTTP2 = true
	if strings.TrimSpace(proxyAddress) == "" {
		transport.Proxy = nil
	} else {
		proxyURL, err := url.Parse(proxyAddress)
		if err != nil || proxyURL.Scheme == "" || proxyURL.Host == "" {
			return nil, errors.New("invalid proxy URL")
		}
		transport.Proxy = http.ProxyURL(proxyURL)
	}
	transport.MaxIdleConns = 16
	transport.MaxIdleConnsPerHost = 4
	transport.IdleConnTimeout = 60 * time.Second
	if timeoutSeconds <= 0 {
		timeoutSeconds = 30
	}
	return &http.Client{Transport: transport, Timeout: time.Duration(timeoutSeconds) * time.Second}, nil
}

func readResponse(response *http.Response, limit int64) ([]byte, error) {
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("response exceeds %d bytes", limit)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message := strings.TrimSpace(string(body))
		lowerMessage := strings.ToLower(message)
		contentType := strings.ToLower(response.Header.Get("Content-Type"))
		if strings.Contains(contentType, "text/html") || strings.HasPrefix(lowerMessage, "<!doctype html") || strings.HasPrefix(lowerMessage, "<html") {
			message = ""
		}
		if len(message) > 300 {
			message = message[:300]
		}
		return nil, &upstreamHTTPError{
			StatusCode: response.StatusCode,
			RetryAfter: parseRetryAfter(response.Header.Get("Retry-After"), time.Now()),
			Message:    message,
		}
	}
	return body, nil
}

func fetchFile(ctx context.Context, client *http.Client, address string, headers map[string]string) (model.DownloadedFile, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return model.DownloadedFile{}, err
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := client.Do(request)
	if err != nil {
		return model.DownloadedFile{}, err
	}
	body, err := readResponse(response, maxDownloadBytes)
	if err != nil {
		return model.DownloadedFile{}, err
	}
	name := fileNameFromResponse(response, address)
	return model.DownloadedFile{Name: name, Content: body, ContentType: response.Header.Get("Content-Type")}, nil
}

func fileNameFromResponse(response *http.Response, address string) string {
	if disposition := response.Header.Get("Content-Disposition"); disposition != "" {
		if _, params, err := parseMediaType(disposition); err == nil && params["filename"] != "" {
			return filepath.Base(params["filename"])
		}
	}
	if parsed, err := url.Parse(address); err == nil {
		if name := filepath.Base(parsed.Path); name != "." && name != "/" && name != "" {
			return name
		}
	}
	return "subtitle.srt"
}

// parseMediaType is kept behind this helper so providers.go only exposes the
// small part of mime.ParseMediaType needed by the downloader.
func parseMediaType(value string) (string, map[string]string, error) {
	return parseMIME(value)
}

type assrtProvider struct {
	client   *http.Client
	settings model.ASSRTSettings
	pacer    *requestPacer
	id       string
	name     string
}

func newASSRT(client *http.Client, settings model.ASSRTSettings) Provider {
	return newASSRTWithIdentity(client, settings, "assrt", "ASSRT 射手网")
}

func newASSRTWithIdentity(client *http.Client, settings model.ASSRTSettings, id, name string) Provider {
	if settings.BaseURL == "" {
		settings.BaseURL = "https://api.assrt.net"
	}
	if strings.TrimSpace(name) == "" {
		name = "ASSRT 兼容源"
	}
	return &assrtProvider{client: client, settings: settings, pacer: newRequestPacer(assrtRequestInterval), id: id, name: name}
}

func (p *assrtProvider) ID() string               { return p.id }
func (p *assrtProvider) Name() string             { return p.name }
func (p *assrtProvider) Kind() string             { return "assrt" }
func (p *assrtProvider) Enabled() bool            { return p.settings.Enabled }
func (p *assrtProvider) Configured() bool         { return strings.TrimSpace(p.settings.Token) != "" }
func (p *assrtProvider) DownloadConfigured() bool { return p.Configured() }

func (p *assrtProvider) Search(ctx context.Context, query model.SearchRequest) ([]model.SearchResult, error) {
	keyword := strings.TrimSpace(query.Query)
	if len([]rune(keyword)) < 3 {
		return nil, errors.New("ASSRT 搜索词至少需要 3 个字符")
	}
	values := url.Values{"q": {keyword}, "cnt": {"15"}, "pos": {"0"}, "is_file": {"1"}}
	address := strings.TrimRight(p.settings.BaseURL, "/") + "/v1/sub/search?" + values.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+p.settings.Token)
	request.Header.Set("User-Agent", providerUserAgent)
	if err := p.pacer.Wait(ctx); err != nil {
		return nil, err
	}
	response, err := p.client.Do(request)
	if err != nil {
		return nil, p.friendlyError(err)
	}
	body, err := readResponse(response, maxResponseBytes)
	if err != nil {
		return nil, p.friendlyError(err)
	}
	var payload assrtSearchResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, p.friendlyError(fmt.Errorf("decode ASSRT search response: %w", err))
	}
	if payload.Status != 0 {
		return nil, p.statusError(payload.Status, payload.Error, payload.ErrorMessage)
	}
	results := make([]model.SearchResult, 0, len(payload.Sub.Subtitles))
	for _, subtitle := range payload.Sub.Subtitles {
		language := assrtLanguage(subtitle.Language.Description)
		format := normalizeFormat(subtitle.Subtype, subtitle.VideoName)
		name := subtitle.VideoName
		if name == "" {
			name = subtitle.NativeName
		}
		results = append(results, model.SearchResult{
			Provider: p.id, ProviderFileID: strconv.Itoa(subtitle.ID), Title: subtitle.NativeName,
			Release: subtitle.VideoName, FileName: ensureSubtitleExtension(name, format), Format: format,
			Language: language, Rating: float64(subtitle.VoteScore) / 10, UploadDate: subtitle.UploadTime,
			Trusted: subtitle.ReleaseSite != "", DownloadCount: subtitle.DownloadCount,
		})
	}
	return results, nil
}

func (p *assrtProvider) Download(ctx context.Context, ref model.FileRef) (model.DownloadedFile, error) {
	values := url.Values{"id": {ref.ProviderFileID}}
	address := strings.TrimRight(p.settings.BaseURL, "/") + "/v1/sub/detail?" + values.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return model.DownloadedFile{}, err
	}
	request.Header.Set("Authorization", "Bearer "+p.settings.Token)
	request.Header.Set("User-Agent", providerUserAgent)
	if err := p.pacer.Wait(ctx); err != nil {
		return model.DownloadedFile{}, err
	}
	response, err := p.client.Do(request)
	if err != nil {
		return model.DownloadedFile{}, p.friendlyError(err)
	}
	body, err := readResponse(response, maxResponseBytes)
	if err != nil {
		return model.DownloadedFile{}, p.friendlyError(err)
	}
	var payload assrtDetailResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return model.DownloadedFile{}, p.friendlyError(fmt.Errorf("decode ASSRT detail response: %w", err))
	}
	if payload.Status != 0 {
		return model.DownloadedFile{}, p.statusError(payload.Status, payload.Error, payload.ErrorMessage)
	}
	if len(payload.Sub.Subtitles) == 0 {
		return model.DownloadedFile{}, errors.New("ASSRT 没有返回字幕详情")
	}
	detail := payload.Sub.Subtitles[0]
	downloadURL := detail.URL
	if best := bestASSRTFile(detail.Files); best.URL != "" {
		downloadURL = best.URL
	}
	if downloadURL == "" {
		return model.DownloadedFile{}, errors.New("ASSRT did not return a download link")
	}
	file, err := fetchFile(ctx, p.client, downloadURL, map[string]string{"User-Agent": providerUserAgent})
	if err != nil {
		return model.DownloadedFile{}, p.friendlyError(err)
	}
	if detail.FileName != "" && (file.Name == "subtitle.srt" || filepath.Ext(file.Name) == "") {
		file.Name = detail.FileName
	}
	return file, nil
}

func (p *assrtProvider) Check(ctx context.Context) ProviderCheck {
	err := p.testConnection(ctx)
	if err != nil {
		return ProviderCheck{SearchErr: err, DownloadErr: err}
	}
	return ProviderCheck{
		SearchMessage:    "Token 与额度接口正常",
		DownloadMessage:  "Token 正常，真实字幕下载待验证",
		DownloadVerified: false,
	}
}

func (p *assrtProvider) testConnection(ctx context.Context) error {
	address := strings.TrimRight(p.settings.BaseURL, "/") + "/v1/user/quota"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+p.settings.Token)
	request.Header.Set("User-Agent", providerUserAgent)
	if err := p.pacer.Wait(ctx); err != nil {
		return err
	}
	response, err := p.client.Do(request)
	if err != nil {
		return p.friendlyError(err)
	}
	body, err := readResponse(response, maxResponseBytes)
	if err != nil {
		return p.friendlyError(err)
	}
	var payload struct {
		Status       int    `json:"status"`
		Error        string `json:"error"`
		ErrorMessage string `json:"errormsg"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return p.friendlyError(fmt.Errorf("decode ASSRT quota response: %w", err))
	}
	if payload.Status != 0 {
		return p.statusError(payload.Status, payload.Error, payload.ErrorMessage)
	}
	return nil
}

func friendlyASSRTError(err error) error {
	return friendlyASSRTErrorFor("assrt", "ASSRT", err)
}

func (p *assrtProvider) friendlyError(err error) error {
	return friendlyASSRTErrorFor(p.id, p.name, err)
}

func friendlyASSRTErrorFor(providerID, providerName string, err error) error {
	if err == nil {
		return nil
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "http 509") || strings.Contains(message, "30900") ||
		strings.Contains(message, "exceeding request limits") {
		return newRateLimitFailure(
			providerID, "请求", providerName+" 请求频率超限，请约 1 分钟后再试（同一 Token/IP 每分钟最多 20 次）", time.Minute,
		)
	}
	statusCode := statusCodeFor(err)
	if statusCode == http.StatusBadGateway || statusCode == http.StatusServiceUnavailable || statusCode == http.StatusGatewayTimeout {
		return newProviderFailure(
			providerID, "请求", fmt.Sprintf("%s 服务暂时不可用（HTTP %d）", providerName, statusCode), err,
		)
	}
	slog.Warn("ASSRT provider request failed", "provider", providerID, "operation", "请求", "error_type", fmt.Sprintf("%T", err))
	switch {
	case statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden:
		return newProviderFailure(providerID, "请求", providerName+" Token 鉴权失败，请检查字幕源设置", err)
	case strings.Contains(message, "unmarshal"), strings.Contains(message, "decode"), strings.Contains(message, "json"):
		return newProviderFailure(providerID, "请求", providerName+" 响应解析失败", err)
	}
	if networkFailure, ok := friendlyNetworkFailure(providerID, providerName, "请求", err); ok {
		return networkFailure
	}
	return newProviderFailure(providerID, "请求", providerName+" 请求失败，请查看服务日志", err)
}

func assrtStatusError(status int, messages ...string) error {
	return assrtStatusErrorFor("assrt", "ASSRT", status, messages...)
}

func (p *assrtProvider) statusError(status int, messages ...string) error {
	return assrtStatusErrorFor(p.id, p.name, status, messages...)
}

func assrtStatusErrorFor(providerID, providerName string, status int, messages ...string) error {
	message := ""
	for _, candidate := range messages {
		if strings.TrimSpace(candidate) != "" {
			message = strings.TrimSpace(candidate)
			break
		}
	}
	if message == "" {
		message = "上游返回错误"
	}
	return friendlyASSRTErrorFor(providerID, providerName, fmt.Errorf("ASSRT error %d: %s", status, message))
}

type assrtSearchResponse struct {
	Status       int    `json:"status"`
	Error        string `json:"error"`
	ErrorMessage string `json:"errormsg"`
	Sub          struct {
		Subtitles assrtSubtitleList `json:"subs"`
	} `json:"sub"`
}

type assrtDetailResponse struct {
	Status       int    `json:"status"`
	Error        string `json:"error"`
	ErrorMessage string `json:"errormsg"`
	Sub          struct {
		Subtitles assrtDetailList `json:"subs"`
	} `json:"sub"`
}

// ASSRT usually returns sub.subs as an array, but a single result is also
// emitted as an object by some upstream responses. Accept both shapes so a
// valid one-result search cannot leave the Web UI reporting a decode failure.
type assrtSubtitleList []assrtSubtitle

func (items *assrtSubtitleList) UnmarshalJSON(data []byte) error {
	return unmarshalASSRTList(data, (*[]assrtSubtitle)(items))
}

type assrtDetailList []assrtDetail

func (items *assrtDetailList) UnmarshalJSON(data []byte) error {
	return unmarshalASSRTList(data, (*[]assrtDetail)(items))
}

func unmarshalASSRTList[T any](data []byte, destination *[]T) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		*destination = nil
		return nil
	}
	switch data[0] {
	case '[':
		return json.Unmarshal(data, destination)
	case '{':
		var item T
		if err := json.Unmarshal(data, &item); err != nil {
			return err
		}
		*destination = []T{item}
		return nil
	default:
		return fmt.Errorf("expected an object or array, got %q", data[0])
	}
}

type assrtSubtitle struct {
	ID            int    `json:"id"`
	NativeName    string `json:"native_name"`
	VideoName     string `json:"videoname"`
	Subtype       string `json:"subtype"`
	UploadTime    string `json:"upload_time"`
	VoteScore     int    `json:"vote_score"`
	DownloadCount int    `json:"down_count"`
	ReleaseSite   string `json:"release_site"`
	Language      struct {
		Description string `json:"desc"`
	} `json:"lang"`
}

type assrtDetail struct {
	assrtSubtitle
	FileName string      `json:"filename"`
	URL      string      `json:"url"`
	Files    []assrtFile `json:"filelist"`
}

type assrtFile struct {
	URL  string `json:"url"`
	Name string `json:"f"`
	Size string `json:"s"`
}

func bestASSRTFile(files []assrtFile) assrtFile {
	bestRank := 999
	var best assrtFile
	for _, file := range files {
		rank := formatRank(strings.TrimPrefix(strings.ToLower(filepath.Ext(file.Name)), "."))
		if rank < bestRank {
			best, bestRank = file, rank
		}
	}
	return best
}

type openSubtitlesProvider struct {
	client   *http.Client
	settings model.OpenSubtitlesSettings
	logger   *slog.Logger
	id       string
	name     string
	mu       sync.Mutex
	token    string
	apiBase  string
	tokenAt  time.Time
}

const (
	openSubtitlesAuthOperation = "账号鉴权"
	openSubtitlesLinkOperation = "下载链接生成"
	openSubtitlesFileOperation = "字幕文件获取"
)

func newOpenSubtitles(client *http.Client, settings model.OpenSubtitlesSettings) Provider {
	return newOpenSubtitlesWithIdentity(client, settings, "opensubtitles", "OpenSubtitles", slog.Default())
}

func newOpenSubtitlesWithIdentity(
	client *http.Client,
	settings model.OpenSubtitlesSettings,
	id, name string,
	logger *slog.Logger,
) Provider {
	if settings.BaseURL == "" {
		settings.BaseURL = "https://api.opensubtitles.com/api/v1"
	}
	if strings.TrimSpace(name) == "" {
		name = "OpenSubtitles 兼容源"
	}
	if logger == nil {
		logger = slog.Default()
	}
	settings.BaseURL = normalizeOpenSubtitlesBase(settings.BaseURL)
	return &openSubtitlesProvider{
		client: client, settings: settings, apiBase: settings.BaseURL,
		id: id, name: name, logger: logger,
	}
}

func (p *openSubtitlesProvider) ID() string       { return p.id }
func (p *openSubtitlesProvider) Name() string     { return p.name }
func (p *openSubtitlesProvider) Kind() string     { return "opensubtitles" }
func (p *openSubtitlesProvider) Enabled() bool    { return p.settings.Enabled }
func (p *openSubtitlesProvider) Configured() bool { return strings.TrimSpace(p.settings.APIKey) != "" }
func (p *openSubtitlesProvider) DownloadConfigured() bool {
	return p.Configured() && strings.TrimSpace(p.settings.Username) != "" && strings.TrimSpace(p.settings.Password) != ""
}

func (p *openSubtitlesProvider) Search(ctx context.Context, query model.SearchRequest) ([]model.SearchResult, error) {
	strategies := openSubtitlesSearchStrategies(query)
	results := make([]model.SearchResult, 0)
	seenFiles := make(map[string]bool)
	for _, strategy := range strategies {
		address := p.baseURL() + "/subtitles?" + strategy.Values.Encode()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return results, err
		}
		p.setHeaders(request, false)
		response, err := p.do(request, "search", 0, false)
		if err != nil {
			return results, p.operationError("搜索", err)
		}
		body, err := readResponse(response, maxResponseBytes)
		if err != nil {
			return results, p.operationError("搜索", err)
		}
		var payload osSearchResponse
		if err := json.Unmarshal(body, &payload); err != nil {
			p.logger.Warn("OpenSubtitles response decode failed", "provider", p.id, "operation", "search", "error", err)
			return results, newProviderFailure(p.id, "搜索", p.name+" 搜索响应解析失败", err)
		}
		before := len(results)
		results = appendUniqueOpenSubtitlesResults(results, payload, p.id, strategy, seenFiles)
		p.logger.Info("OpenSubtitles search strategy",
			"provider", p.id,
			"strategy", strategy.Name,
			"match_method", strategy.MatchMethod,
			"query", strategy.Values.Get("query"),
			"year", strategy.Values.Get("year"),
			"languages", strategy.Values.Get("languages"),
			"raw_results", len(payload.Data),
			"unique_results", len(results)-before,
			"returned_results", len(results),
		)
		if len(results) > 0 {
			break
		}
	}
	return results, nil
}

type openSubtitlesSearchStrategy struct {
	Name          string
	MatchMethod   string
	IdentityLevel string
	Values        url.Values
}

func openSubtitlesSearchStrategies(query model.SearchRequest) []openSubtitlesSearchStrategy {
	common := url.Values{}
	setValue(common, "languages", openSubtitlesLanguages(query.Languages))
	setInt(common, "season_number", query.SeasonNumber)
	setInt(common, "episode_number", query.EpisodeNumber)
	setValue(common, "type", query.Type)
	setInt(common, "page", query.Page)
	setValue(common, "hearing_impaired", query.HearingImpaired)
	setValue(common, "machine_translated", query.MachineTranslated)
	setValue(common, "ai_translated", query.AITranslated)

	strategies := make([]openSubtitlesSearchStrategy, 0, 8)
	add := func(name, matchMethod, identityLevel string, extra url.Values) {
		values := cloneURLValues(common)
		for key, items := range extra {
			values[key] = append([]string(nil), items...)
		}
		encoded := values.Encode()
		for _, existing := range strategies {
			if existing.Values.Encode() == encoded {
				return
			}
		}
		if values.Get("query") == "" && values.Get("imdb_id") == "" &&
			values.Get("tmdb_id") == "" && values.Get("moviehash") == "" {
			return
		}
		strategies = append(strategies, openSubtitlesSearchStrategy{
			Name: name, MatchMethod: matchMethod, IdentityLevel: identityLevel, Values: values,
		})
	}

	if hash := strings.TrimSpace(query.MovieHash); hash != "" {
		level := model.IdentityLevelMovie
		if query.MediaKind == "episode" || query.EpisodeNumber > 0 {
			level = ""
		}
		add("moviehash", "moviehash", level, url.Values{"moviehash": {hash}})
	}
	isEpisode := query.MediaKind == "episode" || query.EpisodeNumber > 0
	if isEpisode && (query.EpisodeIMDBID != "" || query.EpisodeTMDBID != "" || query.SeriesIMDBID != "" || query.SeriesTMDBID != "") {
		if id := strings.TrimPrefix(strings.TrimSpace(query.EpisodeIMDBID), "tt"); id != "" {
			add("episode-imdb-id", "imdb", model.IdentityLevelEpisode, url.Values{"imdb_id": {id}})
		}
		if id := strings.TrimSpace(query.EpisodeTMDBID); id != "" {
			add("episode-tmdb-id", "tmdb", model.IdentityLevelEpisode, url.Values{"tmdb_id": {id}})
		}
		if id := strings.TrimPrefix(strings.TrimSpace(query.SeriesIMDBID), "tt"); id != "" {
			add("series-imdb-id", "imdb", model.IdentityLevelSeries, url.Values{"imdb_id": {id}})
		}
		if id := strings.TrimSpace(query.SeriesTMDBID); id != "" {
			add("series-tmdb-id", "tmdb", model.IdentityLevelSeries, url.Values{"tmdb_id": {id}})
		}
	} else {
		level := model.IdentityLevelMovie
		if isEpisode {
			level = model.IdentityLevelEpisode
		}
		if id := strings.TrimPrefix(strings.TrimSpace(query.IMDBID), "tt"); id != "" {
			add("imdb-id", "imdb", level, url.Values{"imdb_id": {id}})
		}
		if id := strings.TrimSpace(query.TMDBID); id != "" {
			add("tmdb-id", "tmdb", level, url.Values{"tmdb_id": {id}})
		}
	}

	fullTitle := strings.TrimSpace(query.Query)
	parsed := matcher.Parse(fullTitle)
	looseTitle := strings.TrimSpace(parsed.Title)
	year := query.Year
	if year == 0 {
		year = parsed.Year
	}
	title := openSubtitlesTitleWithoutYear(fullTitle, year)
	if title == "" {
		title = looseTitle
	}
	cleanTitle := cleanOpenSubtitlesQuery(title)
	if year > 0 {
		add("title-year", "title", "", url.Values{"query": {title}, "year": {strconv.Itoa(year)}})
		add("clean-title-year", "title", "", url.Values{"query": {cleanTitle}, "year": {strconv.Itoa(year)}})
	}
	add("full-title", "title", "", url.Values{"query": {fullTitle}})
	add("clean-title", "title", "", url.Values{"query": {cleanOpenSubtitlesQuery(fullTitle)}})
	add("loose-title", "title", "", url.Values{"query": {looseTitle}})
	return strategies
}

func cloneURLValues(values url.Values) url.Values {
	result := make(url.Values, len(values))
	for key, items := range values {
		result[key] = append([]string(nil), items...)
	}
	return result
}

func cleanOpenSubtitlesQuery(value string) string {
	return strings.Join(strings.Fields(strings.Map(func(character rune) rune {
		if unicode.IsLetter(character) || unicode.IsNumber(character) {
			return character
		}
		return ' '
	}, value)), " ")
}

func openSubtitlesTitleWithoutYear(value string, year int) string {
	if year <= 0 {
		return strings.TrimSpace(value)
	}
	yearText := strconv.Itoa(year)
	for _, marker := range []string{"(" + yearText + ")", "[" + yearText + "]", yearText} {
		value = strings.ReplaceAll(value, marker, " ")
	}
	return strings.Trim(strings.TrimSpace(value), "-_.()[] ")
}

func openSubtitlesLanguages(value string) string {
	ordered := []string{"zh-cn", "ze", "zh-tw"}
	seen := map[string]bool{"zh-cn": true, "ze": true, "zh-tw": true}
	for _, language := range strings.Split(value, ",") {
		language = strings.ToLower(strings.TrimSpace(language))
		if language == "" || seen[language] {
			continue
		}
		seen[language] = true
		ordered = append(ordered, language)
	}
	return strings.Join(ordered, ",")
}

func appendUniqueOpenSubtitlesResults(
	results []model.SearchResult,
	payload osSearchResponse,
	providerID string,
	strategy openSubtitlesSearchStrategy,
	seen map[string]bool,
) []model.SearchResult {
	for _, subtitle := range payload.Data {
		for _, file := range subtitle.Attributes.Files {
			key := strconv.Itoa(file.FileID)
			if file.FileID == 0 {
				key = subtitle.Attributes.Language + "\x00" + file.FileName
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			format := normalizeFormat(filepath.Ext(file.FileName), file.FileName)
			identityLevel := strategy.IdentityLevel
			if subtitle.Attributes.FeatureDetails.SeasonNumber > 0 || subtitle.Attributes.FeatureDetails.EpisodeNumber > 0 {
				identityLevel = model.IdentityLevelEpisode
			}
			results = append(results, model.SearchResult{
				Provider: providerID, ProviderFileID: strconv.Itoa(file.FileID),
				Title: subtitle.Attributes.FeatureDetails.Title, Release: subtitle.Attributes.Release,
				FileName: file.FileName, Format: format, Language: subtitle.Attributes.Language,
				DownloadCount: subtitle.Attributes.DownloadCount, Rating: subtitle.Attributes.Ratings,
				UploadDate: subtitle.Attributes.UploadDate, HearingImpaired: subtitle.Attributes.HearingImpaired,
				MachineTranslated: subtitle.Attributes.MachineTranslated, AITranslated: subtitle.Attributes.AITranslated,
				Trusted: subtitle.Attributes.FromTrusted, Year: subtitle.Attributes.FeatureDetails.Year,
				SeasonNumber:  subtitle.Attributes.FeatureDetails.SeasonNumber,
				EpisodeNumber: subtitle.Attributes.FeatureDetails.EpisodeNumber,
				IMDBID:        subtitle.Attributes.FeatureDetails.IMDBID,
				TMDBID:        subtitle.Attributes.FeatureDetails.TMDBID,
				IMDBIDLevel:   identityLevel,
				TMDBIDLevel:   identityLevel,
				MatchMethod:   strategy.MatchMethod,
			})
		}
	}
	return results
}

func (p *openSubtitlesProvider) Download(ctx context.Context, ref model.FileRef) (model.DownloadedFile, error) {
	if !p.DownloadConfigured() {
		return model.DownloadedFile{}, newConfigurationFailure(
			p.ID(), openSubtitlesAuthOperation, "OpenSubtitles 仅配置了 API Key，可搜索但不能下载；请填写用户名和密码",
		)
	}
	fileID, err := strconv.Atoi(ref.ProviderFileID)
	if err != nil {
		return model.DownloadedFile{}, errors.New("invalid OpenSubtitles file ID")
	}
	download, err := p.requestDownloadLink(ctx, fileID)
	if err != nil {
		return model.DownloadedFile{}, err
	}
	file, err := p.fetchDownloadFile(ctx, download.Link)
	if err == nil && download.FileName != "" {
		file.Name = filepath.Base(download.FileName)
	}
	return file, err
}

type openSubtitlesDownloadLink struct {
	Link     string `json:"link"`
	FileName string `json:"file_name"`
}

// requestDownloadLink retries authentication exactly once on HTTP 401. It does
// not retry ordinary 5xx responses here; the manager's bounded backoff and
// provider fallback remain the single place that controls those retries.
func (p *openSubtitlesProvider) requestDownloadLink(ctx context.Context, fileID int) (openSubtitlesDownloadLink, error) {
	for attempt := 0; attempt < 2; attempt++ {
		if err := p.ensureLogin(ctx); err != nil {
			return openSubtitlesDownloadLink{}, err
		}
		payload, _ := json.Marshal(map[string]any{"file_id": fileID})
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL()+"/download", bytes.NewReader(payload))
		if err != nil {
			return openSubtitlesDownloadLink{}, err
		}
		request.Header.Set("Content-Type", "application/json")
		p.setHeaders(request, true)
		response, err := p.do(request, "download-link", fileID, false)
		if err != nil {
			return openSubtitlesDownloadLink{}, p.operationError(openSubtitlesLinkOperation, err)
		}
		body, err := readResponse(response, maxResponseBytes)
		if err != nil {
			if statusCodeFor(err) == http.StatusUnauthorized && attempt == 0 {
				p.clearToken()
				continue
			}
			return openSubtitlesDownloadLink{}, p.operationError(openSubtitlesLinkOperation, err)
		}
		var download openSubtitlesDownloadLink
		if err := json.Unmarshal(body, &download); err != nil {
			p.logger.Warn("OpenSubtitles response decode failed", "provider", p.id, "operation", "download-link", "error", err)
			return openSubtitlesDownloadLink{}, p.operationError(
				openSubtitlesLinkOperation, fmt.Errorf("下载链接响应解析失败：%w", err),
			)
		}
		if download.Link == "" {
			return openSubtitlesDownloadLink{}, p.operationError(
				openSubtitlesLinkOperation, errors.New("下载链接响应中没有临时文件地址"),
			)
		}
		return download, nil
	}
	return openSubtitlesDownloadLink{}, p.operationError(openSubtitlesAuthOperation, errors.New("重新登录后仍未通过鉴权"))
}

// fetchDownloadFile retries the temporary file URL itself. Retrying the whole
// provider download would call POST /download again and may unnecessarily
// consume another OpenSubtitles download allowance.
func (p *openSubtitlesProvider) fetchDownloadFile(ctx context.Context, address string) (model.DownloadedFile, error) {
	var lastErr error
	for attempt := 0; attempt <= len(downloadRetryDelays); attempt++ {
		request, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if requestErr != nil {
			return model.DownloadedFile{}, requestErr
		}
		request.Header.Set("User-Agent", openSubtitlesUserAgent)
		request.Header.Set("Accept", "*/*")
		response, requestErr := p.do(request, "file-get", 0, true)
		var file model.DownloadedFile
		if requestErr == nil {
			body, readErr := readResponse(response, maxDownloadBytes)
			if readErr == nil {
				file = model.DownloadedFile{
					Name: fileNameFromResponse(response, address), Content: body,
					ContentType: response.Header.Get("Content-Type"),
				}
				return file, nil
			}
			requestErr = readErr
		}
		lastErr = p.operationError(openSubtitlesFileOperation, requestErr)
		if isRateLimited(lastErr) || !temporaryProviderError(lastErr) || attempt == len(downloadRetryDelays) {
			break
		}
		if waitErr := waitForRetry(ctx, downloadRetryDelays[attempt]); waitErr != nil {
			return model.DownloadedFile{}, lastErr
		}
	}
	if temporaryProviderError(lastErr) && !isRateLimited(lastErr) {
		lastErr = markProviderRetryHandled(lastErr)
	}
	return model.DownloadedFile{}, lastErr
}

func (p *openSubtitlesProvider) Check(ctx context.Context) ProviderCheck {
	result := ProviderCheck{}
	values := url.Values{"query": {"subtitlehub-healthcheck"}, "languages": {"zh-cn"}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL()+"/subtitles?"+values.Encode(), nil)
	if err != nil {
		result.SearchErr = err
	} else {
		p.setHeaders(request, false)
		response, requestErr := p.do(request, "check-search", 0, false)
		if requestErr != nil {
			result.SearchErr = p.operationError("搜索", requestErr)
		} else if _, requestErr = readResponse(response, maxResponseBytes); requestErr != nil {
			result.SearchErr = p.operationError("搜索", requestErr)
		}
	}

	if !p.DownloadConfigured() {
		result.DownloadErr = newConfigurationFailure(
			p.ID(), "下载", "需要用户名和密码才能自动下载",
		)
		return result
	}
	result.DownloadErr = p.checkAccount(ctx)
	return result
}

func (p *openSubtitlesProvider) checkAccount(ctx context.Context) error {
	for attempt := 0; attempt < 2; attempt++ {
		if err := p.ensureLogin(ctx); err != nil {
			return err
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL()+"/infos/user", nil)
		if err != nil {
			return err
		}
		p.setHeaders(request, true)
		response, err := p.do(request, "account-check", 0, false)
		if err != nil {
			return p.operationError(openSubtitlesAuthOperation, err)
		}
		if _, err = readResponse(response, maxResponseBytes); err != nil {
			if statusCodeFor(err) == http.StatusUnauthorized && attempt == 0 {
				p.clearToken()
				continue
			}
			return p.operationError(openSubtitlesAuthOperation, err)
		}
		return nil
	}
	return p.operationError(openSubtitlesAuthOperation, errors.New("重新登录后仍未通过鉴权"))
}

func (p *openSubtitlesProvider) ensureLogin(ctx context.Context) error {
	if p.settings.Username == "" || p.settings.Password == "" {
		return newConfigurationFailure(p.ID(), openSubtitlesAuthOperation, "OpenSubtitles 下载需要用户名和密码")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token != "" && time.Since(p.tokenAt) < 11*time.Hour {
		return nil
	}
	payload, _ := json.Marshal(map[string]string{"username": p.settings.Username, "password": p.settings.Password})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.apiBase+"/login", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	p.setHeaders(request, false)
	response, err := p.do(request, "login", 0, false)
	if err != nil {
		return p.operationError(openSubtitlesAuthOperation, err)
	}
	body, err := readResponse(response, maxResponseBytes)
	if err != nil {
		return p.operationError(openSubtitlesAuthOperation, err)
	}
	var login struct {
		Token   string `json:"token"`
		BaseURL string `json:"base_url"`
	}
	if err := json.Unmarshal(body, &login); err != nil {
		p.logger.Warn("OpenSubtitles response decode failed", "provider", p.id, "operation", "login", "error", err)
		return p.operationError(
			openSubtitlesAuthOperation, fmt.Errorf("登录响应解析失败：%w", err),
		)
	}
	if login.Token == "" {
		return p.operationError(
			openSubtitlesAuthOperation, errors.New("登录成功响应中没有令牌"),
		)
	}
	p.token, p.tokenAt = login.Token, time.Now()
	if login.BaseURL != "" {
		p.apiBase = normalizeOpenSubtitlesBase(login.BaseURL)
	}
	return nil
}

func (p *openSubtitlesProvider) setHeaders(request *http.Request, includeToken bool) {
	request.Header.Set("Api-Key", p.settings.APIKey)
	request.Header.Set("User-Agent", openSubtitlesUserAgent)
	request.Header.Set("Accept", "application/json")
	if includeToken {
		p.mu.Lock()
		token := p.token
		p.mu.Unlock()
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
	}
}

func (p *openSubtitlesProvider) do(
	request *http.Request,
	operation string,
	fileID int,
	temporaryURL bool,
) (*http.Response, error) {
	started := time.Now()
	response, err := p.client.Do(request)
	path := request.URL.Path
	if temporaryURL {
		path = "<temporary-url>"
	}
	attributes := []any{
		"provider", p.id,
		"operation", operation,
		"method", request.Method,
		"host", request.URL.Host,
		"path", path,
		"user_agent", request.Header.Get("User-Agent"),
		"accept", request.Header.Get("Accept"),
		"content_type", request.Header.Get("Content-Type"),
		"auth", request.Header.Get("Authorization") != "",
		"duration_ms", time.Since(started).Milliseconds(),
	}
	if fileID > 0 {
		attributes = append(attributes, "file_id", fileID)
	}
	if response != nil {
		attributes = append(attributes,
			"protocol", response.Proto,
			"status", response.StatusCode,
			"request_id", firstHeader(response.Header, "X-Request-ID", "Request-ID"),
			"backend", firstHeader(response.Header, "X-Backend", "Backend"),
			"cf_ray", response.Header.Get("CF-Ray"),
		)
	}
	if err != nil {
		// Do not log err.Error(): net/url errors include the complete request URL,
		// which may contain signed download query parameters or configured URL secrets.
		attributes = append(attributes, "error_type", fmt.Sprintf("%T", err))
		p.logger.Warn("OpenSubtitles HTTP", attributes...)
	} else {
		p.logger.Info("OpenSubtitles HTTP", attributes...)
	}
	return response, err
}

func firstHeader(header http.Header, names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(header.Get(name)); value != "" {
			return value
		}
	}
	return ""
}

func (p *openSubtitlesProvider) clearToken() {
	p.mu.Lock()
	p.token = ""
	p.tokenAt = time.Time{}
	p.mu.Unlock()
}

func friendlyOpenSubtitlesError(err error) error {
	return openSubtitlesOperationError("请求", err)
}

func openSubtitlesOperationError(operation string, err error) error {
	return openSubtitlesOperationErrorFor("opensubtitles", "OpenSubtitles", operation, err)
}

func (p *openSubtitlesProvider) operationError(operation string, err error) error {
	return openSubtitlesOperationErrorFor(p.id, p.name, operation, err)
}

func openSubtitlesOperationErrorFor(providerID, providerName, operation string, err error) error {
	if err == nil {
		return nil
	}
	statusCode := statusCodeFor(err)
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "malformed http response") &&
		(strings.Contains(message, "http/1.x transport connection broken") || strings.Contains(message, "http/2")):
		return newProviderFailure(
			providerID, operation, providerName+" HTTP 协议协商异常", err,
		)
	case statusCode == http.StatusBadGateway || statusCode == http.StatusServiceUnavailable || statusCode == http.StatusGatewayTimeout:
		return newProviderFailure(
			providerID, operation,
			fmt.Sprintf("%s %s接口暂时不可用（HTTP %d）", providerName, operation, statusCode), err,
		)
	case statusCode == http.StatusTooManyRequests:
		detail := "请稍后再试"
		if delay := retryAfterFor(err); delay > 0 {
			detail = "约 " + formatDurationCN(delay) + " 后可重试"
		}
		return newProviderFailure(
			providerID, operation,
			fmt.Sprintf("%s 频率或下载额度限制（HTTP 429），%s", providerName, detail), err,
		)
	case statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden:
		return newProviderFailure(
			providerID, operation,
			providerName+" API Key、用户名或密码鉴权失败，请检查字幕源设置", err,
		)
	case statusCode >= 500:
		return newProviderFailure(
			providerID, operation,
			fmt.Sprintf("%s %s接口暂时不可用（HTTP %d）", providerName, operation, statusCode), err,
		)
	}
	if networkFailure, ok := friendlyNetworkFailure(providerID, providerName, operation, err); ok {
		return networkFailure
	}
	return newProviderFailure(
		providerID, operation, fmt.Sprintf("%s %s失败，请查看服务日志", providerName, operation), err,
	)
}

func (p *openSubtitlesProvider) baseURL() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.apiBase
}

type osSearchResponse struct {
	Data []struct {
		Attributes struct {
			Language          string  `json:"language"`
			DownloadCount     int     `json:"download_count"`
			HearingImpaired   bool    `json:"hearing_impaired"`
			Ratings           float64 `json:"ratings"`
			FromTrusted       bool    `json:"from_trusted"`
			AITranslated      bool    `json:"ai_translated"`
			MachineTranslated bool    `json:"machine_translated"`
			UploadDate        string  `json:"upload_date"`
			Release           string  `json:"release"`
			FeatureDetails    struct {
				Title         string `json:"title"`
				Year          int    `json:"year"`
				SeasonNumber  int    `json:"season_number"`
				EpisodeNumber int    `json:"episode_number"`
				IMDBID        int    `json:"imdb_id"`
				TMDBID        int    `json:"tmdb_id"`
			} `json:"feature_details"`
			Files []struct {
				FileID   int    `json:"file_id"`
				FileName string `json:"file_name"`
			} `json:"files"`
		} `json:"attributes"`
	} `json:"data"`
}

func setValue(values url.Values, key, value string) {
	if strings.TrimSpace(value) != "" {
		values.Set(key, value)
	}
}

func setInt(values url.Values, key string, value int) {
	if value > 0 {
		values.Set(key, strconv.Itoa(value))
	}
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func buildProviderPriority(order []string, providers map[string]Provider) map[string]int {
	ordered := append([]string(nil), order...)
	for _, fallback := range []string{"subhd", "assrt", "opensubtitles"} {
		if _, exists := providers[fallback]; exists && !containsString(ordered, fallback) {
			ordered = append(ordered, fallback)
		}
	}
	remaining := make([]string, 0, len(providers))
	for id := range providers {
		if !containsString(ordered, id) {
			remaining = append(remaining, id)
		}
	}
	sort.Strings(remaining)
	ordered = append(ordered, remaining...)
	priority := make(map[string]int, len(ordered))
	for index, id := range ordered {
		if _, exists := priority[id]; !exists {
			priority[id] = index
		}
	}
	return priority
}

func normalizeOpenSubtitlesBase(value string) string {
	value = strings.TrimRight(strings.TrimSpace(value), "/")
	if !strings.Contains(value, "://") {
		value = "https://" + value
	}
	if !strings.HasSuffix(value, "/api/v1") {
		value += "/api/v1"
	}
	return value
}

func assrtLanguage(description string) string {
	if strings.Contains(description, "繁") && !strings.Contains(description, "简") {
		return "zh-tw"
	}
	if strings.Contains(description, "双语") || strings.Contains(description, "双") {
		return "zh-en"
	}
	return "zh-cn"
}

func normalizeFormat(values ...string) string {
	for _, value := range values {
		value = strings.ToLower(value)
		for _, format := range []string{"ass", "ssa", "srt", "vtt", "sub"} {
			if strings.Contains(value, format) {
				return format
			}
		}
	}
	return "srt"
}

func ensureSubtitleExtension(name, format string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "subtitle"
	}
	if formatRank(strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")) >= 999 {
		name += "." + format
	}
	return filepath.Base(name)
}

func formatRank(format string) int {
	switch strings.ToLower(strings.TrimPrefix(format, ".")) {
	case "ass":
		return 0
	case "ssa":
		return 1
	case "srt":
		return 2
	case "vtt":
		return 3
	case "sub":
		return 4
	default:
		return 999
	}
}

func languageFromName(name string) string {
	lower := strings.ToLower(name)
	if strings.Contains(lower, "cht") || strings.Contains(lower, "zh-tw") || strings.Contains(lower, "繁") {
		return "zh-tw"
	}
	if strings.Contains(lower, "eng") || strings.Contains(lower, ".en.") {
		return "en"
	}
	return "zh-cn"
}

func sharesToken(a, b []string) bool {
	set := make(map[string]bool, len(a))
	for _, token := range a {
		set[token] = true
	}
	for _, token := range b {
		if set[token] {
			return true
		}
	}
	return false
}


var providerSecretAssignmentPattern = regexp.MustCompile("(?i)(authorization|cookie|api[-_ ]?key|key|token|password|secret|credential)[\\\"']?\\s*[:=]\\s*(\\\"[^\\\"]*\\\"|'[^']*'|[^\\s,;&]+)")
var providerBearerPattern = regexp.MustCompile("(?i)bearer\\s+[a-z0-9._~+/=-]+")

type redactedProviderError struct { message string; cause error }
func (e *redactedProviderError) Error() string { return e.message }
func (e *redactedProviderError) Unwrap() error { return e.cause }

func (m *Manager) redactError(err error) error {
	if err == nil { return nil }
	message := err.Error()
	for _, secret := range m.sensitiveValues {
		if secret != "" && len(secret) >= 3 { message = strings.ReplaceAll(message, secret, "[REDACTED]") }
	}
	message = providerBearerPattern.ReplaceAllString(message, "Bearer [REDACTED]")
	message = providerSecretAssignmentPattern.ReplaceAllString(message, "$1=[REDACTED]")
	return &redactedProviderError{message: message, cause: err}
}

func collectSensitiveValues(settings model.Settings, providers model.ProviderSettings) []string {
	values := []string{providers.SubHD.Cookie, providers.ASSRT.Token, providers.OpenSubtitles.Username, providers.OpenSubtitles.APIKey, providers.OpenSubtitles.Password}
	for _, provider := range providers.Custom {
		values = append(values, provider.Cookie, provider.Token, provider.APIKey, provider.Username, provider.Password)
	}
	for _, raw := range []string{settings.ProxyURL, providers.SubHD.BaseURL, providers.ASSRT.BaseURL, providers.OpenSubtitles.BaseURL} {
		values = append(values, sensitiveURLValues(raw)...)
	}
	for _, provider := range providers.Custom {
		values = append(values, sensitiveURLValues(provider.BaseURL)...)
		for _, mirror := range provider.MirrorURLs { values = append(values, sensitiveURLValues(mirror)...)}
	}
	for _, mirror := range providers.SubHD.MirrorURLs { values = append(values, sensitiveURLValues(mirror)...)}
	return values
}

func sensitiveURLValues(raw string) []string {
	parsed, err := url.Parse(raw)
	if err != nil { return nil }
	var values []string
	if parsed.User != nil {
		if name := parsed.User.Username(); name != "" { values = append(values, name) }
		if password, ok := parsed.User.Password(); ok && password != "" { values = append(values, password) }
	}
	for key, entries := range parsed.Query() {
		lower := strings.ToLower(key)
		if strings.Contains(lower,"key") || strings.Contains(lower,"token") || strings.Contains(lower,"auth") || strings.Contains(lower,"pass") || strings.Contains(lower,"secret") || strings.Contains(lower,"cookie") || strings.Contains(lower,"credential") {
			values = append(values, entries...)
		}
	}
	return values
}
