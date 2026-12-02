package app

import (
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

var errPublicURL = errors.New("URL 无效或包含凭据；请通过独立凭据接口更新")

// PublicURL is an editable projection, not an encoded secret or a placeholder.
// Remove secret keys entirely, including userinfo and fragments. Never pass it
// to persistence as a credential-bearing endpoint without an explicit merge.
func PublicURL(value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil {
		return ""
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return ""
	}
	for key := range q {
		if sensitiveURLQueryKey(key) {
			q.Del(key)
		}
	}
	u.User = nil
	u.Fragment = ""
	u.RawFragment = ""
	u.RawQuery = q.Encode()
	u.ForceQuery = false
	return u.String()
}

func endpointURL(value string, proxy bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || u.Hostname() == "" || u.Opaque != "" {
		return nil, errPublicURL
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" && !(proxy && (scheme == "socks5" || scheme == "socks5h")) {
		return nil, errPublicURL
	}
	if _, err := url.ParseQuery(u.RawQuery); err != nil {
		return nil, errPublicURL
	}
	return u, nil
}

func validatePublicURL(value string, proxy bool) error {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	u, err := endpointURL(value, proxy)
	if err != nil {
		return err
	}
	if u.User != nil || u.Fragment != "" || URLContainsCredentials(value) {
		return errPublicURL
	}
	return nil
}

func origin(value string) string {
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Hostname()) + ":" + port
}
func sameOrigin(a, b string) bool { return origin(a) != "" && origin(a) == origin(b) }
func sameOriginSet(a string, am []string, b string, bm []string) bool {
	if !sameOrigin(a, b) {
		return false
	}
	x := map[string]bool{origin(a): true}
	y := map[string]bool{origin(b): true}
	for _, v := range am {
		x[origin(v)] = true
	}
	for _, v := range bm {
		y[origin(v)] = true
	}
	if x[""] || y[""] || len(x) != len(y) {
		return false
	}
	for v := range x {
		if !y[v] {
			return false
		}
	}
	return true
}

// Only match hidden URL credentials to the original endpoint. On a same-path
// public query edit, preserve hidden values; on a different origin/path the
// caller must explicitly configure new URL credentials.
func mergePublicURL(previous, next string) string {
	if next == "" || previous == "" {
		return next
	}
	if PublicURL(previous) == PublicURL(next) {
		return previous
	}
	if !sameOrigin(previous, next) {
		return next
	}
	old, e1 := url.Parse(previous)
	updated, e2 := url.Parse(next)
	if e1 != nil || e2 != nil || old.EscapedPath() != updated.EscapedPath() {
		return next
	}
	oq, e1 := url.ParseQuery(old.RawQuery)
	nq, e2 := url.ParseQuery(updated.RawQuery)
	if e1 != nil || e2 != nil {
		return next
	}
	for k, v := range oq {
		if sensitiveURLQueryKey(k) {
			nq[k] = append([]string(nil), v...)
		}
	}
	updated.User = old.User
	updated.RawQuery = nq.Encode()
	return updated.String()
}

func mergePublicMirrors(previous, next []string) ([]string, error) {
	result := append([]string{}, next...)
	// Exact public projections only; no positional credential inheritance.
	byPublic := map[string][]string{}
	for _, v := range previous {
		key := PublicURL(v)
		byPublic[key] = append(byPublic[key], v)
	}
	for i, v := range result {
		choices := byPublic[PublicURL(v)]
		if len(choices) > 1 {
			return nil, errors.New("备用地址存在歧义，请先明确删除或调整重复地址")
		}
		if len(choices) == 1 {
			result[i] = choices[0]
		}
	}
	return result, nil
}

// UpdatePublicConfiguration accepts only the non-secret settings projection.
// Revision is mandatory at the HTTP boundary. The merge is resolved against
// one snapshot; the commit rechecks that revision under the application lock.
func (a *App) UpdatePublicConfiguration(next Config, expected uint64) error {
	current, revision := a.ConfigurationSnapshot()
	if expected != revision {
		return ErrConfigurationConflict
	}
	if err := validateCustomProviders(next.Providers.Custom); err != nil {
		return err
	}
	// Reject secrets before normalizing or merging any caller-supplied fields.
	p := next.Providers
	if p.OpenSubtitles.APIKey != "" || p.OpenSubtitles.Username != "" || p.OpenSubtitles.Password != "" || p.ASSRT.Token != "" || p.SubHD.Cookie != "" {
		return errors.New("普通配置更新不得包含凭据")
	}
	for _, v := range p.Custom {
		if v.Cookie != "" || v.Token != "" || v.APIKey != "" || v.Username != "" || v.Password != "" {
			return errors.New("普通配置更新不得包含凭据")
		}
	}
	urls := []string{p.OpenSubtitles.BaseURL, p.ASSRT.BaseURL, p.SubHD.BaseURL}
	urls = append(urls, p.SubHD.MirrorURLs...)
	for _, v := range p.Custom {
		urls = append(urls, v.BaseURL)
		urls = append(urls, v.MirrorURLs...)
	}
	for _, v := range urls {
		if err := validatePublicURL(v, false); err != nil {
			return err
		}
	}
	if err := validatePublicURL(next.Settings.ProxyURL, true); err != nil {
		return err
	}
	next.Settings.ProxyURL = mergePublicURL(current.Settings.ProxyURL, next.Settings.ProxyURL)
	p = normalizeProviders(p)
	old := current.Providers
	if !providerIDListed(p.Removed, "opensubtitles") && !providerIDListed(old.Removed, "opensubtitles") && sameOrigin(old.OpenSubtitles.BaseURL, p.OpenSubtitles.BaseURL) {
		p.OpenSubtitles.BaseURL = mergePublicURL(old.OpenSubtitles.BaseURL, p.OpenSubtitles.BaseURL)
		p.OpenSubtitles.APIKey = old.OpenSubtitles.APIKey
		p.OpenSubtitles.Username = old.OpenSubtitles.Username
		p.OpenSubtitles.Password = old.OpenSubtitles.Password
	}
	if !providerIDListed(p.Removed, "assrt") && !providerIDListed(old.Removed, "assrt") && sameOrigin(old.ASSRT.BaseURL, p.ASSRT.BaseURL) {
		p.ASSRT.BaseURL = mergePublicURL(old.ASSRT.BaseURL, p.ASSRT.BaseURL)
		p.ASSRT.Token = old.ASSRT.Token
	}
	if !providerIDListed(p.Removed, "subhd") && !providerIDListed(old.Removed, "subhd") && sameOriginSet(old.SubHD.BaseURL, old.SubHD.MirrorURLs, p.SubHD.BaseURL, p.SubHD.MirrorURLs) {
		p.SubHD.BaseURL = mergePublicURL(old.SubHD.BaseURL, p.SubHD.BaseURL)
		mirrors, err := mergePublicMirrors(old.SubHD.MirrorURLs, p.SubHD.MirrorURLs)
		if err != nil {
			return err
		}
		p.SubHD.MirrorURLs = mirrors
		p.SubHD.Cookie = old.SubHD.Cookie
	}
	byID := map[string]model.CustomProviderSettings{}
	for _, v := range old.Custom {
		byID[v.ID] = v
	}
	for i := range p.Custom {
		v := &p.Custom[i]
		prev, ok := byID[v.ID]
		if !ok || prev.Type != v.Type || !sameOriginSet(prev.BaseURL, prev.MirrorURLs, v.BaseURL, v.MirrorURLs) {
			continue
		}
		v.BaseURL = mergePublicURL(prev.BaseURL, v.BaseURL)
		mirrors, err := mergePublicMirrors(prev.MirrorURLs, v.MirrorURLs)
		if err != nil {
			return err
		}
		v.MirrorURLs = mirrors
		// Keep existing same-boundary data intact (including dormant legacy fields).
		// A type or origin change above intentionally discards all old credentials.
		v.Cookie, v.Token, v.APIKey, v.Username, v.Password = prev.Cookie, prev.Token, prev.APIKey, prev.Username, prev.Password
	}
	next.Providers = p
	return a.updateConfiguration(next, &revision, nil, true)
}

// URL credentials have an explicit replace/clear path. A replacement must
// match the saved public endpoint; change the ordinary endpoint first.
func updateURLCredential(config *Config, id, field, action, value string) error {
	var target *string
	var mirrors []string
	proxy := id == "@proxy"
	switch id {
	case "@proxy":
		if field != "url" {
			return errPublicURL
		}
		target = &config.Settings.ProxyURL
	case "assrt":
		if providerIDListed(config.Providers.Removed, id) {
			return errPublicURL
		}
		target = &config.Providers.ASSRT.BaseURL
	case "opensubtitles":
		if providerIDListed(config.Providers.Removed, id) {
			return errPublicURL
		}
		target = &config.Providers.OpenSubtitles.BaseURL
	case "subhd":
		if providerIDListed(config.Providers.Removed, id) {
			return errPublicURL
		}
		target = &config.Providers.SubHD.BaseURL
		mirrors = config.Providers.SubHD.MirrorURLs
	default:
		for i := range config.Providers.Custom {
			v := &config.Providers.Custom[i]
			if v.ID == id {
				target = &v.BaseURL
				mirrors = v.MirrorURLs
				break
			}
		}
	}
	if target == nil {
		return errPublicURL
	}
	if !proxy && field != "base_url" {
		i, err := strconv.Atoi(strings.TrimPrefix(field, "mirror_url_"))
		if err != nil || i < 0 || i >= len(mirrors) || field != "mirror_url_"+strconv.Itoa(i) {
			return errPublicURL
		}
		target = &mirrors[i]
	}
	if action == "clear" {
		*target = PublicURL(*target)
		return nil
	}
	u, err := endpointURL(value, proxy)
	if err != nil || u.Fragment != "" || PublicURL(value) != PublicURL(*target) {
		return errPublicURL
	}
	if u.User != nil {
		pw, _ := u.User.Password()
		if isMaskedCredential(u.User.Username()) || isMaskedCredential(pw) {
			return errPublicURL
		}
	}
	for k, values := range u.Query() {
		if sensitiveURLQueryKey(k) {
			for _, v := range values {
				if strings.TrimSpace(v) == "" || isMaskedCredential(v) {
					return errPublicURL
				}
			}
		}
	}
	if !URLContainsCredentials(value) {
		return errPublicURL
	}
	*target = value
	return nil
}
