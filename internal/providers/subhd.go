package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/wstxwd007/subtitlehub/internal/matcher"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

const subHDUserAgent = "SubtitleHub/0.2.24 (+self-hosted personal subtitle manager)"

var (
	subHDSearchCardPattern = regexp.MustCompile(`(?is)<div[^>]*class=["'][^"']*float-start[^"']*f16[^"']*fw-bold[^"']*["'][^>]*>\s*<a[^>]*href\s*=\s*["']/a/([A-Za-z0-9]+)["'][^>]*>(.*?)</a>\s*</div>.*?<div[^>]*class=["'][^"']*view-text[^"']*text-secondary[^"']*["'][^>]*>\s*<a[^>]*href\s*=\s*["']/a/([A-Za-z0-9]+)["'][^>]*>(.*?)</a>\s*</div>\s*<div[^>]*class=["'][^"']*text-truncate[^"']*py-2[^"']*f11[^"']*["'][^>]*>(.*?)</div>`)
	subHDTagPattern        = regexp.MustCompile(`(?is)<[^>]+>`)
	subHDEmptyPattern      = regexp.MustCompile(`共\s*0\s*条`)
	subHDSubtitleIDPattern = regexp.MustCompile(`^[A-Za-z0-9]+$`)
)

type subHDProvider struct {
	client    *http.Client
	settings  model.SubHDSettings
	pacer     *requestPacer
	id        string
	name      string
	operation sync.Mutex
	baseMu    sync.Mutex
	active    string
}

func newSubHD(client *http.Client, settings model.SubHDSettings) Provider {
	return newSubHDWithIdentity(client, settings, "subhd", "SubHD Web")
}

func newSubHDWithIdentity(client *http.Client, settings model.SubHDSettings, id, name string) Provider {
	settings = normalizeSubHDSettings(settings)
	if strings.TrimSpace(name) == "" {
		name = "SubHD Web"
	}
	jar, _ := cookiejar.New(nil)
	providerClient := &http.Client{
		Transport: client.Transport,
		Timeout:   time.Duration(settings.TimeoutSeconds) * time.Second,
		Jar:       jar,
	}
	return &subHDProvider{
		client: providerClient, settings: settings,
		pacer: newRequestPacer(time.Duration(settings.RequestIntervalSeconds) * time.Second),
		id:    id, name: name,
	}
}

func (p *subHDProvider) ID() string               { return p.id }
func (p *subHDProvider) Name() string             { return p.name }
func (p *subHDProvider) Kind() string             { return "subhd" }
func (p *subHDProvider) Enabled() bool            { return p.settings.Enabled }
func (p *subHDProvider) Configured() bool         { return len(p.baseURLs()) > 0 }
func (p *subHDProvider) DownloadConfigured() bool { return p.Configured() }

func (p *subHDProvider) Search(ctx context.Context, request model.SearchRequest) ([]model.SearchResult, error) {
	p.operation.Lock()
	defer p.operation.Unlock()

	term := subHDSearchTerm(request)
	if utf8.RuneCountInString(term) < 2 {
		return nil, errors.New("SubHD 搜索词至少需要 2 个字符")
	}
	var failures []string
	for _, baseURL := range p.orderedBaseURLs() {
		address := baseURL + "/search/" + url.PathEscape(term)
		body, err := p.getHTML(ctx, address, "")
		if err != nil {
			failures = append(failures, subHDHost(baseURL)+"："+err.Error())
			continue
		}
		results, err := parseSubHDSearch(body, p.id)
		if err != nil {
			failures = append(failures, subHDHost(baseURL)+"："+err.Error())
			continue
		}
		p.rememberBase(baseURL)
		return results, nil
	}
	return nil, p.allMirrorsFailed("搜索", failures)
}

func (p *subHDProvider) Download(ctx context.Context, ref model.FileRef) (model.DownloadedFile, error) {
	p.operation.Lock()
	defer p.operation.Unlock()

	subtitleID := strings.TrimSpace(ref.ProviderFileID)
	if !subHDSubtitleIDPattern.MatchString(subtitleID) {
		return model.DownloadedFile{}, errors.New("SubHD 字幕 ID 无效，请重新搜索")
	}
	var failures []string
	for _, baseURL := range p.orderedBaseURLs() {
		file, err := p.downloadFrom(ctx, baseURL, subtitleID, ref)
		if err != nil {
			failures = append(failures, subHDHost(baseURL)+"："+err.Error())
			continue
		}
		p.rememberBase(baseURL)
		return file, nil
	}
	return model.DownloadedFile{}, p.allMirrorsFailed("下载", failures)
}

func (p *subHDProvider) Check(ctx context.Context) ProviderCheck {
	results, err := p.Search(ctx, model.SearchRequest{Query: "Avatar"})
	if err != nil {
		return ProviderCheck{SearchErr: err, DownloadErr: err, SearchMessage: err.Error()}
	}
	if len(results) == 0 {
		err = errors.New("SubHD 搜索页可以访问，但没有解析到测试结果")
		return ProviderCheck{SearchErr: err, DownloadErr: err, SearchMessage: err.Error()}
	}
	active := p.currentBase()
	message := "搜索与网页解析正常"
	if host := subHDHost(active); host != "" {
		message += "（" + host + "）"
	}
	return ProviderCheck{
		SearchMessage: message, DownloadMessage: "真实下载待首次任务验证",
		DownloadVerified: false,
	}
}

func (p *subHDProvider) downloadFrom(
	ctx context.Context,
	baseURL, subtitleID string,
	ref model.FileRef,
) (model.DownloadedFile, error) {
	detailURL := baseURL + "/a/" + url.PathEscape(subtitleID)
	detail, err := p.getHTML(ctx, detailURL, baseURL+"/")
	if err != nil {
		return model.DownloadedFile{}, err
	}
	if !bytes.Contains(detail, []byte(`data-sid="`+subtitleID+`"`)) &&
		!bytes.Contains(detail, []byte(`data-sid='`+subtitleID+`'`)) {
		return model.DownloadedFile{}, errors.New("字幕详情页结构已变化，未找到下载入口")
	}

	prepareURL := baseURL + "/api/sub/prepare-download"
	var prepared struct {
		Success bool   `json:"success"`
		URL     string `json:"url"`
		Message string `json:"msg"`
	}
	if err := p.postJSON(ctx, prepareURL, detailURL, map[string]string{"sid": subtitleID}, &prepared); err != nil {
		return model.DownloadedFile{}, err
	}
	if !prepared.Success || !strings.HasPrefix(prepared.URL, "/down/") {
		return model.DownloadedFile{}, p.webFlowError("准备下载", prepared.Message)
	}

	downloadPageURL, err := resolveSubHDPath(baseURL, prepared.URL)
	if err != nil {
		return model.DownloadedFile{}, err
	}
	downloadPage, err := p.getHTML(ctx, downloadPageURL, detailURL)
	if err != nil {
		return model.DownloadedFile{}, err
	}
	if !bytes.Contains(downloadPage, []byte("/api/sub/down")) {
		return model.DownloadedFile{}, errors.New("SubHD 下载页结构已变化，未找到文件请求入口")
	}

	var link struct {
		Success bool   `json:"success"`
		Pass    bool   `json:"pass"`
		URL     string `json:"url"`
		Message string `json:"msg"`
	}
	if err := p.postJSON(ctx, baseURL+"/api/sub/down", downloadPageURL, map[string]string{"sid": subtitleID}, &link); err != nil {
		return model.DownloadedFile{}, err
	}
	if !link.Success || !link.Pass || strings.TrimSpace(link.URL) == "" {
		return model.DownloadedFile{}, p.webFlowError("获取临时下载链接", link.Message)
	}
	parsedLink, err := url.Parse(link.URL)
	if err != nil || (parsedLink.Scheme != "http" && parsedLink.Scheme != "https") || parsedLink.Host == "" {
		return model.DownloadedFile{}, errors.New("SubHD 返回了无效的临时下载链接")
	}

	if err := p.pacer.Wait(ctx); err != nil {
		return model.DownloadedFile{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedLink.String(), nil)
	if err != nil {
		return model.DownloadedFile{}, err
	}
	request.Header.Set("Accept", "application/octet-stream, application/zip, */*")
	request.Header.Set("User-Agent", subHDUserAgent)
	fileClient := *p.client
	fileClient.Jar = nil // SubHD's browser flow fetches the signed file URL with credentials omitted.
	response, err := fileClient.Do(request)
	if err != nil {
		return model.DownloadedFile{}, p.friendlyError("字幕文件获取", err)
	}
	body, err := readResponse(response, maxDownloadBytes)
	if err != nil {
		return model.DownloadedFile{}, p.friendlyError("字幕文件获取", err)
	}
	if len(body) == 0 {
		return model.DownloadedFile{}, errors.New("SubHD 返回了空字幕文件")
	}
	name := fileNameFromResponse(response, parsedLink.String())
	if name == "subtitle.srt" || filepath.Ext(name) == "" {
		name = ensureSubtitleExtension(ref.Release, ref.Format)
	}
	return model.DownloadedFile{Name: name, Content: body, ContentType: response.Header.Get("Content-Type")}, nil
}

func (p *subHDProvider) getHTML(ctx context.Context, address, referer string) ([]byte, error) {
	if err := p.pacer.Wait(ctx); err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	p.setWebHeaders(request, referer)
	response, err := p.client.Do(request)
	if err != nil {
		return nil, p.friendlyError("网页请求", err)
	}
	body, err := readResponse(response, maxResponseBytes)
	if err != nil {
		return nil, p.friendlyError("网页请求", err)
	}
	if subHDChallengePage(body) {
		return nil, p.webFlowError("网页请求", "站点要求验证码或 Cloudflare 人机验证")
	}
	return body, nil
}

func (p *subHDProvider) postJSON(
	ctx context.Context,
	address, referer string,
	payload any,
	destination any,
) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if err := p.pacer.Wait(ctx); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return err
	}
	p.setWebHeaders(request, referer)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json; charset=utf-8")
	if parsed, parseErr := url.Parse(address); parseErr == nil {
		request.Header.Set("Origin", parsed.Scheme+"://"+parsed.Host)
	}
	response, err := p.client.Do(request)
	if err != nil {
		return p.friendlyError("网页下载流程", err)
	}
	responseBody, err := readResponse(response, maxResponseBytes)
	if err != nil {
		return p.friendlyError("网页下载流程", err)
	}
	if err := json.Unmarshal(responseBody, destination); err != nil {
		return fmt.Errorf("SubHD 下载流程返回了无法解析的响应：%w", err)
	}
	return nil
}

func (p *subHDProvider) setWebHeaders(request *http.Request, referer string) {
	request.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")
	request.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.7")
	request.Header.Set("User-Agent", subHDUserAgent)
	if referer != "" {
		request.Header.Set("Referer", referer)
	}
	if cookie := strings.TrimSpace(p.settings.Cookie); cookie != "" && !strings.ContainsAny(cookie, "\r\n") {
		request.Header.Set("Cookie", cookie)
	}
}

func (p *subHDProvider) friendlyError(operation string, err error) error {
	if err == nil {
		return nil
	}
	status := statusCodeFor(err)
	cooldown := time.Duration(p.settings.CooldownSeconds) * time.Second
	if cooldown <= 0 {
		cooldown = 2 * time.Minute
	}
	switch {
	case status == http.StatusTooManyRequests:
		retryAfter := retryAfterFor(err)
		if retryAfter <= 0 {
			retryAfter = cooldown
		}
		return newRateLimitFailure(p.id, operation, p.name+" 请求频率受限（HTTP 429），已暂停并改用下一字幕源", retryAfter)
	case status == http.StatusForbidden:
		return &providerFailure{
			provider: p.id, operation: operation, category: "access_denied", statusCode: status,
			retryAfter: cooldown, temporary: true, rateLimited: true, providerWide: true,
			message: p.name + " 拒绝了网页请求（HTTP 403）；如页面要求验证码，请在浏览器完成后填写 Cookie，SubtitleHub 不会绕过验证",
			cause:   err,
		}
	case status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout:
		return &providerFailure{
			provider: p.id, operation: operation, category: "upstream_5xx", statusCode: status,
			retryAfter: cooldown, temporary: true, providerWide: true,
			message: fmt.Sprintf("%s %s暂时不可用（HTTP %d）", p.name, operation, status), cause: err,
		}
	}
	slog.Warn("SubHD provider request failed", "provider", p.id, "operation", operation, "error", redactProviderText(err.Error(), p.settings.Cookie))
	if networkFailure, ok := friendlyNetworkFailure(p.id, p.name, operation, err); ok {
		return networkFailure
	}
	return newProviderFailure(p.id, operation, p.name+" "+operation+"失败，请查看服务日志", err)
}

func (p *subHDProvider) webFlowError(operation, message string) error {
	message = strings.TrimSpace(message)
	if message == "" {
		message = "网页下载流程未通过"
	}
	cooldown := time.Duration(p.settings.CooldownSeconds) * time.Second
	if cooldown <= 0 {
		cooldown = 2 * time.Minute
	}
	lower := strings.ToLower(message)
	if strings.Contains(message, "验证码") || strings.Contains(message, "人机") ||
		strings.Contains(lower, "captcha") || strings.Contains(lower, "cloudflare") {
		return &providerFailure{
			provider: p.id, operation: operation, retryAfter: cooldown,
			temporary: true, rateLimited: true, providerWide: true,
			message: p.name + " 需要网页验证；请在浏览器完成验证后填写 Cookie，SubtitleHub 不会绕过验证码",
		}
	}
	return &providerFailure{
		provider: p.id, operation: operation, providerWide: true,
		temporary: true, retryHandled: true, retryAfter: cooldown,
		message: p.name + " " + operation + "失败：" + message,
	}
}

func (p *subHDProvider) allMirrorsFailed(operation string, failures []string) error {
	if len(failures) == 0 {
		return newConfigurationFailure(p.id, operation, p.name+" 没有可用地址")
	}
	message := p.name + " 所有地址均无法完成" + operation + "：" + strings.Join(failures, "；")
	last := failures[len(failures)-1]
	return &providerFailure{
		provider: p.id, operation: operation, providerWide: true,
		temporary: true, retryHandled: true,
		retryAfter: time.Duration(p.settings.CooldownSeconds) * time.Second,
		message:    message, cause: errors.New(last),
	}
}

func (p *subHDProvider) baseURLs() []string {
	return normalizedSubHDBaseURLs(p.settings.BaseURL, p.settings.MirrorURLs)
}

func (p *subHDProvider) orderedBaseURLs() []string {
	bases := p.baseURLs()
	p.baseMu.Lock()
	active := p.active
	p.baseMu.Unlock()
	if active == "" || len(bases) < 2 || bases[0] == active {
		return bases
	}
	ordered := make([]string, 0, len(bases))
	for _, candidate := range bases {
		if candidate == active {
			ordered = append(ordered, candidate)
			break
		}
	}
	for _, candidate := range bases {
		if candidate != active {
			ordered = append(ordered, candidate)
		}
	}
	return ordered
}

func (p *subHDProvider) rememberBase(baseURL string) {
	p.baseMu.Lock()
	p.active = baseURL
	p.baseMu.Unlock()
}

func (p *subHDProvider) currentBase() string {
	p.baseMu.Lock()
	defer p.baseMu.Unlock()
	return p.active
}

func normalizeSubHDSettings(settings model.SubHDSettings) model.SubHDSettings {
	if strings.TrimSpace(settings.BaseURL) == "" {
		settings.BaseURL = "https://subhd.me"
	}
	if settings.MirrorURLs == nil {
		settings.MirrorURLs = []string{"https://subhd.one", "https://subhd.top", "https://subhd.cc"}
	}
	if settings.RequestIntervalSeconds < 2 || settings.RequestIntervalSeconds > 60 {
		settings.RequestIntervalSeconds = 3
	}
	if settings.TimeoutSeconds < 5 || settings.TimeoutSeconds > 300 {
		settings.TimeoutSeconds = 30
	}
	if settings.CooldownSeconds < 30 || settings.CooldownSeconds > 3600 {
		settings.CooldownSeconds = 120
	}
	return settings
}

func normalizedSubHDBaseURLs(baseURL string, mirrors []string) []string {
	candidates := append([]string{baseURL}, mirrors...)
	seen := make(map[string]bool)
	result := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		candidate = strings.TrimRight(strings.TrimSpace(candidate), "/")
		if candidate == "" {
			continue
		}
		if !strings.Contains(candidate, "://") {
			candidate = "https://" + candidate
		}
		parsed, err := url.Parse(candidate)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			continue
		}
		parsed.RawQuery, parsed.Fragment = "", ""
		candidate = strings.TrimRight(parsed.String(), "/")
		key := strings.ToLower(candidate)
		if !seen[key] {
			seen[key] = true
			result = append(result, candidate)
		}
	}
	return result
}

func subHDSearchTerm(request model.SearchRequest) string {
	parsed := matcher.Parse(request.Query)
	term := strings.TrimSpace(parsed.Title)
	if term == "" {
		term = strings.TrimSpace(request.Query)
	}
	season, episode := request.SeasonNumber, request.EpisodeNumber
	if season == 0 {
		season = parsed.Season
	}
	if episode == 0 {
		episode = parsed.Episode
	}
	if episode > 0 {
		if season > 0 {
			term += fmt.Sprintf(" S%02dE%02d", season, episode)
		} else {
			term += fmt.Sprintf(" E%02d", episode)
		}
	} else {
		year := request.Year
		if year == 0 {
			year = parsed.Year
		}
		if year > 0 && !strings.Contains(term, strconv.Itoa(year)) {
			term += " " + strconv.Itoa(year)
		}
	}
	runes := []rune(strings.Join(strings.Fields(term), " "))
	if len(runes) > 160 {
		runes = runes[:160]
	}
	return string(runes)
}

func parseSubHDSearch(body []byte, providerID string) ([]model.SearchResult, error) {
	if subHDChallengePage(body) {
		return nil, errors.New("SubHD 页面要求验证码或 Cloudflare 人机验证")
	}
	matches := subHDSearchCardPattern.FindAllSubmatch(body, -1)
	if len(matches) == 0 {
		plain := stripSubHDHTML(string(body))
		if subHDEmptyPattern.MatchString(plain) {
			return nil, nil
		}
		if strings.Contains(plain, "的搜索结果") {
			return nil, errors.New("SubHD 搜索页结构已变化，未能解析字幕列表")
		}
		return nil, errors.New("SubHD 返回的不是可识别的搜索页面")
	}
	results := make([]model.SearchResult, 0, len(matches))
	seen := make(map[string]bool)
	for _, match := range matches {
		if len(match) < 6 {
			continue
		}
		id := string(match[1])
		if id == "" || id != string(match[3]) || seen[id] {
			continue
		}
		seen[id] = true
		title := stripSubHDHTML(string(match[2]))
		release := stripSubHDHTML(string(match[4]))
		metadata := stripSubHDHTML(string(match[5]))
		format := subHDFormat(metadata)
		language := subHDLanguage(metadata)
		parsed := matcher.ParseRelease(release)
		results = append(results, model.SearchResult{
			Provider: providerID, ProviderFileID: id, Title: title, Release: release,
			FileName: ensureSubtitleExtension(release, format), Format: format, Language: language,
			Trusted: subHDTrusted(metadata), AITranslated: strings.Contains(metadata, "AI翻译") || strings.Contains(metadata, "AI校对"),
			Year: parsed.Year, SeasonNumber: parsed.Season, EpisodeNumber: parsed.Episode,
		})
	}
	if len(results) == 0 {
		return nil, errors.New("SubHD 搜索结果结构已变化，未能提取有效字幕")
	}
	return results, nil
}

func stripSubHDHTML(value string) string {
	value = subHDTagPattern.ReplaceAllString(value, " ")
	value = html.UnescapeString(value)
	return strings.Join(strings.Fields(value), " ")
}

func subHDFormat(metadata string) string {
	upper := strings.ToUpper(metadata)
	for _, format := range []string{"ASS", "SSA", "SRT", "VTT", "SUB"} {
		if strings.Contains(upper, format) {
			return strings.ToLower(format)
		}
	}
	return "srt"
}

func subHDLanguage(metadata string) string {
	hasSimplified := strings.Contains(metadata, "简体")
	hasTraditional := strings.Contains(metadata, "繁体")
	hasEnglish := strings.Contains(metadata, "英语") || strings.Contains(metadata, "英文")
	if hasSimplified && hasEnglish {
		return "zh-en"
	}
	if hasSimplified {
		return "zh-cn"
	}
	if hasTraditional && hasEnglish {
		return "zh-tw-en"
	}
	if hasTraditional {
		return "zh-tw"
	}
	if hasEnglish {
		return "en"
	}
	return "und"
}

func subHDTrusted(metadata string) bool {
	for _, marker := range []string{"官方字幕", "原创翻译", "精选推荐", "转载精修"} {
		if strings.Contains(metadata, marker) {
			return true
		}
	}
	return false
}

func subHDChallengePage(body []byte) bool {
	lower := strings.ToLower(string(body))
	return strings.Contains(lower, "<title>just a moment") ||
		strings.Contains(lower, "cf-chl-") || strings.Contains(lower, "captcha-container")
}

func resolveSubHDPath(baseURL, pathValue string) (string, error) {
	base, err := url.Parse(baseURL + "/")
	if err != nil {
		return "", err
	}
	reference, err := url.Parse(pathValue)
	if err != nil {
		return "", err
	}
	resolved := base.ResolveReference(reference)
	if !strings.EqualFold(resolved.Scheme, base.Scheme) || !strings.EqualFold(resolved.Host, base.Host) {
		return "", errors.New("SubHD 返回了跨站下载页面地址")
	}
	return resolved.String(), nil
}

func subHDHost(baseURL string) string {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}

func redactProviderText(value string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" && len(secret) >= 3 { value = strings.ReplaceAll(value, secret, "[REDACTED]") }
	}
	value = providerBearerPattern.ReplaceAllString(value, "Bearer [REDACTED]")
	return providerSecretAssignmentPattern.ReplaceAllString(value, "$1=[REDACTED]")
}
