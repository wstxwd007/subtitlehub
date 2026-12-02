package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/credentials"
	"github.com/wstxwd007/subtitlehub/internal/matcher"
	"github.com/wstxwd007/subtitlehub/internal/model"
	"github.com/wstxwd007/subtitlehub/internal/providers"
	"github.com/wstxwd007/subtitlehub/internal/store"
	"github.com/wstxwd007/subtitlehub/internal/subtitle"
)

const (
	maxFileRefs  = 3000
	maxTasks     = 500
	maxDownloads = 500
)

type App struct {
	mu              sync.RWMutex
	mediaMu         sync.RWMutex
	mediaBuildMu    sync.Mutex
	movieHashMu     sync.Mutex
	subtitleFileMu  sync.Mutex
	downloadsMu     sync.Mutex
	state           model.State
	store           *store.Store
	credentialKeys  *credentials.Manager
	persistStateFn  func(model.State) error // injectable persistence seam for failure-path regression tests
	providers       *providers.Manager
	processor       subtitle.Processor
	dataDir         string
	startedAt       time.Time
	runCtx          context.Context
	runCancel       context.CancelFunc
	lifecycleMu     sync.Mutex
	closeOnce       sync.Once
	closeErr        error
	scanning                atomic.Bool
	mediaRefreshing         atomic.Bool
	mediaRefreshPending     atomic.Bool
	mediaRefreshFullPending atomic.Bool
	closing                 atomic.Bool
	stateSaveCount          atomic.Uint64
	configRevision          atomic.Uint64
	wg              sync.WaitGroup
	logger          *slog.Logger
	mediaIndex      mediaIndexSnapshot
	mediaRefresh    MediaRefreshStatus
}

type statePersistBatch struct {
	dirty    bool
	original *model.State
}

type statePersistBatchKey struct{}

type Overview struct {
	Version        string                 `json:"version"`
	WebBundle      string                 `json:"web_bundle,omitempty"`
	UptimeSeconds  int64                  `json:"uptime_seconds"`
	Scanning       bool                   `json:"scanning"`
	Counters       model.Counters         `json:"counters"`
	ProviderStatus []model.ProviderStatus `json:"provider_status"`
	RecentTasks    []model.Task           `json:"recent_tasks"`
}

type Config struct {
	Settings  model.Settings         `json:"settings"`
	Providers model.ProviderSettings `json:"providers"`
}

func Open(dataDir string, logger *slog.Logger) (*App, error) {
	if dataDir == "" {
		dataDir = "/data"
	}
	if logger == nil {
		logger = slog.Default()
	}
	for _, directory := range []string{
		dataDir,
		filepath.Join(dataDir, "cache"),
		filepath.Join(dataDir, "downloads"),
	} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			return nil, err
		}
	}
	database, err := store.Open(filepath.Join(dataDir, "subtitlehub.db"))
	if err != nil {
		return nil, err
	}
	state, exists, err := database.Load()
	if err != nil {
		database.Close()
		return nil, err
	}
	if exists && (state.Version < 0 || state.Version > model.StateVersion) {
		database.Close()
		return nil, fmt.Errorf("unsupported application state version %d", state.Version)
	}
	keyPath := filepath.Join(dataDir, "provider-keys.json")
	hasEncryptedCredentials := exists && (credentials.ContainsEncrypted(state.Providers) || credentials.IsEncryptedValue(state.Settings.ProxyURL))
	hasPlaintextCredentials := exists && (credentials.ContainsPlaintext(state.Providers) || credentials.IsPlaintextValue(state.Settings.ProxyURL))
	var keyManager *credentials.Manager
	// If encrypted values already exist, validate their keyring before doing
	// anything that could change durable state. Never synthesize a replacement.
	if hasEncryptedCredentials {
		keyManager, err = credentials.Open(keyPath, true)
		if err != nil { database.Close(); return nil, fmt.Errorf("provider credential encryption unavailable: %w", err) }
	}
	needsMigrationBackup := exists && (state.Version < model.StateVersion || hasPlaintextCredentials)
	if needsMigrationBackup {
		backupPath := filepath.Join(dataDir, "backups", fmt.Sprintf("pre-migration-%d.db", time.Now().UnixNano()))
		if err := database.BackupTo(backupPath); err != nil {
			database.Close()
			return nil, fmt.Errorf("backup state before migration: %w", err)
		}
		requiredKeyIDs := []string{}
		if keyManager != nil { requiredKeyIDs = keyManager.RequiredKeyIDsForState(state) }
		manifest := struct {
			FormatVersion int `json:"format_version"`
			StateVersion int `json:"state_version"`
			RequiredKeyIDs []string `json:"required_key_ids"`
			PlaintextCredentials bool `json:"plaintext_credentials"`
		}{1, state.Version, requiredKeyIDs, hasPlaintextCredentials}
		data, marshalErr := json.Marshal(manifest)
		if marshalErr != nil { _ = os.Remove(backupPath); database.Close(); return nil, marshalErr }
		if writeErr := atomicWrite(backupPath+".manifest.json", data, 0o600); writeErr != nil {
			_ = os.Remove(backupPath)
			database.Close()
			return nil, fmt.Errorf("write migration backup manifest: %w", writeErr)
		}
	}
	if keyManager == nil {
		keyManager, err = credentials.Open(keyPath, false)
		if err != nil {
			database.Close()
			return nil, fmt.Errorf("provider credential encryption unavailable: %w", err)
		}
	}
	if exists {
		state.Providers, err = keyManager.OpenSettings(state.Providers)
		if err != nil {
			database.Close()
			return nil, fmt.Errorf("decrypt provider credentials: %w", err)
		}
		state.Settings.ProxyURL, err = keyManager.OpenProxyURL(state.Settings.ProxyURL)
		if err != nil { database.Close(); return nil, fmt.Errorf("decrypt proxy credentials: %w",err) }
		state = migrateState(state)
	} else {
		state = defaultState()
	}
	// Counters describe only the current process' active or most recently
	// completed scan. Keeping yesterday's values after a restart looked like
	// cumulative statistics and was misleading.
	state.Counters = model.Counters{}
	manager, err := providers.NewManager(state.Settings, state.Providers, logger)
	if err != nil {
		database.Close()
		return nil, err
	}
	application := &App{
		state: state, store: database, credentialKeys: keyManager, providers: manager, dataDir: dataDir,
		processor: subtitle.Processor{CacheDirectory: filepath.Join(dataDir, "cache"), Formats: state.Settings.PreferredFormats},
		startedAt: time.Now(), logger: logger,
	}
	application.configRevision.Store(1)
	application.loadMediaIndex()
	if err := application.persistLocked(); err != nil {
		manager.Close()
		database.Close()
		return nil, err
	}
	if err := application.pruneManagedDownloads(); err != nil {
		application.logger.Warn("DOWNLOAD_RETENTION_FAILED", "error", err)
	}
	return application, nil
}

func (a *App) Close() error {
	a.closeOnce.Do(func() {
		a.lifecycleMu.Lock()
		a.closing.Store(true)
		a.mu.Lock()
		cancel := a.runCancel
		manager := a.providers
		a.mu.Unlock()
		a.lifecycleMu.Unlock()
		if cancel != nil {
			cancel()
		}
		a.wg.Wait()
		manager.Close()
		a.closeErr = a.store.Close()
	})
	return a.closeErr
}

func (a *App) Start(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	a.lifecycleMu.Lock()
	if a.closing.Load() {
		a.lifecycleMu.Unlock()
		return
	}
	a.mu.Lock()
	if a.runCancel != nil {
		a.mu.Unlock()
		a.lifecycleMu.Unlock()
		return
	}
	a.runCtx, a.runCancel = context.WithCancel(ctx)
	runCtx := a.runCtx
	a.mu.Unlock()
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.scheduler(runCtx)
	}()
	a.lifecycleMu.Unlock()
	if len(a.mediaRoots()) > 0 {
		a.StartMediaRefresh(false)
	}
}

func (a *App) VersionedOverview(version string) Overview {
	a.mu.RLock()
	counters := a.state.Counters
	recent := cloneTasks(a.state.Tasks)
	manager := a.providers
	a.mu.RUnlock()
	if len(recent) > 8 {
		recent = recent[:8]
	}
	return Overview{
		Version: version, UptimeSeconds: int64(time.Since(a.startedAt).Seconds()), Scanning: a.scanning.Load(),
		Counters: counters, ProviderStatus: manager.Statuses(context.Background(), false),
		RecentTasks: recent,
	}
}

var ErrConfigurationConflict = errors.New("配置已被其他请求修改，请重新加载后再试")

func (a *App) Configuration() Config {
	config, _ := a.ConfigurationSnapshot()
	return config
}

func (a *App) ConfigurationSnapshot() (Config, uint64) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return Config{Settings: cloneSettings(a.state.Settings), Providers: cloneProviderSettings(a.state.Providers)}, a.configRevision.Load()
}

func (a *App) UpdateConfiguration(config Config) error {
	return a.updateConfiguration(config, nil, nil)
}

func (a *App) UpdateProviderCredential(providerID, field, action, value string) error {
	_, revision := a.ConfigurationSnapshot()
	return a.UpdateProviderCredentialAtRevision(providerID, field, action, value, revision)
}

func (a *App) UpdateProviderCredentialAtRevision(providerID, field, action, value string, expected uint64) error {
	if action != "replace" && action != "clear" {
		return errors.New("凭据操作无效")
	}
	if action == "replace" {
		if strings.TrimSpace(value) == "" || isMaskedCredential(value) || strings.HasPrefix(value, "shcred:") || len(value) > 16*1024 || strings.ContainsAny(value, "\r\n\x00") {
			return errors.New("凭据内容无效")
		}
	} else if value != "" {
		return errors.New("清除凭据时不得提交内容")
	}
	config, revision := a.ConfigurationSnapshot()
	if expected != revision {
		return ErrConfigurationConflict
	}
	if field == "base_url" || strings.HasPrefix(field, "mirror_url_") || providerID == "@proxy" {
		if err := updateURLCredential(&config, providerID, field, action, value); err != nil {
			return err
		}
		return a.updateConfiguration(config, &revision, nil, true)
	}
	clear := make(map[string]struct{})
	key := providerID + "." + field
	if action == "clear" {
		clear[key] = struct{}{}
	}
	set := func(target *string) { *target = value }
	switch providerID {
	case "subhd":
		if field != "cookie" {
			return errors.New("Provider 凭据字段无效")
		}
		if providerIDListed(config.Providers.Removed, providerID) {
			return errors.New("字幕源已移除")
		}
		set(&config.Providers.SubHD.Cookie)
	case "assrt":
		if field != "token" {
			return errors.New("Provider 凭据字段无效")
		}
		if providerIDListed(config.Providers.Removed, providerID) {
			return errors.New("字幕源已移除")
		}
		set(&config.Providers.ASSRT.Token)
	case "opensubtitles":
		if field != "api_key" && field != "password" && field != "username" {
			return errors.New("Provider 凭据字段无效")
		}
		if providerIDListed(config.Providers.Removed, providerID) {
			return errors.New("字幕源已移除")
		}
		switch field {
		case "api_key":
			set(&config.Providers.OpenSubtitles.APIKey)
		case "password":
			set(&config.Providers.OpenSubtitles.Password)
		case "username":
			set(&config.Providers.OpenSubtitles.Username)
		}
	default:
		found := false
		for index := range config.Providers.Custom {
			provider := &config.Providers.Custom[index]
			if provider.ID != providerID {
				continue
			}
			found = true
			switch provider.Type {
			case "subhd":
				if field != "cookie" {
					return errors.New("Provider 凭据字段无效")
				}
				set(&provider.Cookie)
			case "assrt":
				if field != "token" {
					return errors.New("Provider 凭据字段无效")
				}
				set(&provider.Token)
			case "opensubtitles":
				if field != "api_key" && field != "password" && field != "username" {
					return errors.New("Provider 凭据字段无效")
				}
				switch field {
				case "api_key":
					set(&provider.APIKey)
				case "password":
					set(&provider.Password)
				case "username":
					set(&provider.Username)
				}
			default:
				return errors.New("Provider 协议类型无效")
			}
			break
		}
		if !found {
			return errors.New("字幕源不存在")
		}
	}
	return a.updateConfiguration(config, &revision, clear, true)
}

func isMaskedCredential(value string) bool {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "[redacted]" || normalized == "redacted" || normalized == "(redacted)" {
		return true
	}
	runes := []rune(normalized)
	if len(runes) == 0 {
		return false
	}
	for _, r := range runes {
		if r != '*' && r != '•' && r != '●' && r != '·' {
			return false
		}
	}
	return true
}

func (a *App) updateConfiguration(config Config, expectedRevision *uint64, clearSecrets map[string]struct{}, exact ...bool) error {
	if err := validateConfiguredMediaRoots(config.Settings.MediaRoots); err != nil {
		return err
	}
	if err := validateCustomProviders(config.Providers.Custom); err != nil {
		return err
	}
	a.lifecycleMu.Lock()
	if a.closing.Load() {
		a.lifecycleMu.Unlock()
		return errors.New("服务正在关闭")
	}
	a.mu.Lock()
	if expectedRevision != nil && a.configRevision.Load() != *expectedRevision {
		a.mu.Unlock()
		a.lifecycleMu.Unlock()
		return ErrConfigurationConflict
	}
	isCleared := func(key string) bool { _, ok := clearSecrets[key]; return ok }
	current := a.state
	previousMediaFingerprint := mediaSettingsFingerprintFor(current.Settings)
	previousScanFingerprint := scanAttemptFingerprint(current.Settings, current.Providers)
	settings := normalizeSettings(config.Settings)
	providerSettings := normalizeProviders(config.Providers)
	// Internal legacy callers may still use the historical omission semantics.
	// HTTP updates and explicit credential operations use a fully resolved candidate.
	if len(exact) == 0 || !exact[0] {
		settings.ProxyURL = preserveProxyURLCredentials(current.Settings.ProxyURL, settings.ProxyURL)
		providerSettings = preserveProviderURLSecrets(current.Providers, providerSettings)
		openSubtitlesRemoved := providerIDListed(providerSettings.Removed, "opensubtitles")
		assrtRemoved := providerIDListed(providerSettings.Removed, "assrt")
		subhdRemoved := providerIDListed(providerSettings.Removed, "subhd")
		// Empty secret fields mean "leave unchanged" for existing providers. This
		// lets the API omit credentials from responses without erasing them when
		// the user saves unrelated settings or temporarily disables a provider.
		if providerSettings.OpenSubtitles.APIKey == "" && !openSubtitlesRemoved && !isCleared("opensubtitles.api_key") {
			providerSettings.OpenSubtitles.APIKey = current.Providers.OpenSubtitles.APIKey
		}
		if providerSettings.OpenSubtitles.Username == "" && !openSubtitlesRemoved && !isCleared("opensubtitles.username") {
			providerSettings.OpenSubtitles.Username = current.Providers.OpenSubtitles.Username
		}
		if providerSettings.OpenSubtitles.Password == "" && !openSubtitlesRemoved && !isCleared("opensubtitles.password") {
			providerSettings.OpenSubtitles.Password = current.Providers.OpenSubtitles.Password
		}
		if providerSettings.ASSRT.Token == "" && !assrtRemoved && !isCleared("assrt.token") {
			providerSettings.ASSRT.Token = current.Providers.ASSRT.Token
		}
		if providerSettings.SubHD.Cookie == "" && !subhdRemoved && !isCleared("subhd.cookie") {
			providerSettings.SubHD.Cookie = current.Providers.SubHD.Cookie
		}
		currentCustom := make(map[string]model.CustomProviderSettings, len(current.Providers.Custom))
		for _, provider := range current.Providers.Custom {
			currentCustom[provider.ID] = provider
		}
		for index := range providerSettings.Custom {
			previous, exists := currentCustom[providerSettings.Custom[index].ID]
			if !exists {
				continue
			}
			if providerSettings.Custom[index].Type != previous.Type {
				// A protocol change invalidates every credential from the previous
				// provider type. Do not trust secret fields echoed by a stale or
				// full-configuration client when the type changes.
				providerSettings.Custom[index].BaseURL = PublicURL(providerSettings.Custom[index].BaseURL)
				for mirrorIndex := range providerSettings.Custom[index].MirrorURLs {
					providerSettings.Custom[index].MirrorURLs[mirrorIndex] = PublicURL(providerSettings.Custom[index].MirrorURLs[mirrorIndex])
				}
				providerSettings.Custom[index].Cookie = ""
				providerSettings.Custom[index].Token = ""
				providerSettings.Custom[index].APIKey = ""
				providerSettings.Custom[index].Username = ""
				providerSettings.Custom[index].Password = ""
				continue
			}
			if providerSettings.Custom[index].Cookie == "" && !isCleared(providerSettings.Custom[index].ID+".cookie") {
				providerSettings.Custom[index].Cookie = previous.Cookie
			}
			if providerSettings.Custom[index].Token == "" && !isCleared(providerSettings.Custom[index].ID+".token") {
				providerSettings.Custom[index].Token = previous.Token
			}
			if providerSettings.Custom[index].APIKey == "" && !isCleared(providerSettings.Custom[index].ID+".api_key") {
				providerSettings.Custom[index].APIKey = previous.APIKey
			}
			if providerSettings.Custom[index].Username == "" && !isCleared(providerSettings.Custom[index].ID+".username") {
				providerSettings.Custom[index].Username = previous.Username
			}
			if providerSettings.Custom[index].Password == "" && !isCleared(providerSettings.Custom[index].ID+".password") {
				providerSettings.Custom[index].Password = previous.Password
			}
		}
	}
	manager, err := providers.NewManager(settings, providerSettings, a.logger)
	if err != nil {
		a.mu.Unlock()
		a.lifecycleMu.Unlock()
		return err
	}

	// Persist a candidate state before publishing it to readers or replacing the
	// active provider manager. If SQLite rejects the write (for example, disk
	// full or an I/O error), the current in-memory configuration and providers
	// must remain the last durable version.
	candidate := current
	candidate.Settings = settings
	candidate.Providers = providerSettings
	if previousScanFingerprint != scanAttemptFingerprint(settings, providerSettings) {
		candidate.ScanRecords = make(map[string]model.ScanRecord)
	}
	candidate.UpdatedAt = time.Now()
	if err := a.saveState(candidate); err != nil {
		a.mu.Unlock()
		manager.Close()
		a.lifecycleMu.Unlock()
		return err
	}

	oldManager := a.providers
	a.state = candidate
	a.stateSaveCount.Add(1)
	a.configRevision.Add(1)
	a.providers = manager
	a.processor.Formats = settings.PreferredFormats
	a.mu.Unlock()
	oldManager.Close()
	a.lifecycleMu.Unlock()
	if previousMediaFingerprint != mediaSettingsFingerprintFor(settings) {
		a.InvalidateMediaIndex()
		a.mu.RLock()
		running := a.runCtx != nil
		a.mu.RUnlock()
		if running {
			a.StartMediaRefresh(false)
		}
	}
	return nil
}

// RedactURLSecrets removes URL userinfo, sensitive query values, and fragments
// before provider endpoints are returned to the browser. The original values
// remain in the durable configuration and are restored on an unchanged update.
func URLContainsCredentials(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return true
	}
	if parsed.User != nil || parsed.Fragment != "" {
		return true
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return true
	}
	for key := range query {
		if sensitiveURLQueryKey(key) {
			return true
		}
	}
	return false
}

func RedactURLSecrets(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return ""
	}
	parsed.User = nil
	query := parsed.Query()
	for key := range query {
		if sensitiveURLQueryKey(key) {
			query.Set(key, "[REDACTED]")
		}
	}
	parsed.RawQuery = query.Encode()
	parsed.ForceQuery = false
	parsed.Fragment = ""
	return parsed.String()
}

func sensitiveURLQueryKey(value string) bool {
	key := strings.ToLower(strings.NewReplacer("-", "_", ".", "_").Replace(strings.TrimSpace(value)))
	return key == "key" || key == "apikey" || key == "api_key" || key == "username" || key == "user" || key == "pwd" || key == "jwt" || key == "sid" || key == "accesskey" || strings.Contains(key, "session") ||
		strings.HasSuffix(key, "_key") || strings.Contains(key, "token") ||
		strings.Contains(key, "auth") || strings.Contains(key, "password") ||
		strings.Contains(key, "passwd") || strings.Contains(key, "cookie") ||
		strings.Contains(key, "secret") || strings.Contains(key, "signature") ||
		strings.HasSuffix(key, "_sig") || strings.Contains(key, "credential")
}

func preserveProviderURLSecrets(previous, next model.ProviderSettings) model.ProviderSettings {
	next.OpenSubtitles.BaseURL = preserveURLSecrets(previous.OpenSubtitles.BaseURL, next.OpenSubtitles.BaseURL)
	next.ASSRT.BaseURL = preserveURLSecrets(previous.ASSRT.BaseURL, next.ASSRT.BaseURL)
	next.SubHD.BaseURL = preserveURLSecrets(previous.SubHD.BaseURL, next.SubHD.BaseURL)
	next.SubHD.MirrorURLs = preserveURLListSecrets(previous.SubHD.MirrorURLs, next.SubHD.MirrorURLs)

	previousCustom := make(map[string]model.CustomProviderSettings, len(previous.Custom))
	for _, provider := range previous.Custom {
		previousCustom[provider.ID] = provider
	}
	for index := range next.Custom {
		old, ok := previousCustom[next.Custom[index].ID]
		if !ok || old.Type != next.Custom[index].Type {
			continue
		}
		next.Custom[index].BaseURL = preserveURLSecrets(old.BaseURL, next.Custom[index].BaseURL)
		next.Custom[index].MirrorURLs = preserveURLListSecrets(old.MirrorURLs, next.Custom[index].MirrorURLs)
	}
	return next
}

func preserveURLSecrets(previous, next string) string {
	if strings.TrimSpace(previous) != "" && RedactURLSecrets(previous) == RedactURLSecrets(next) {
		return previous
	}
	return next
}

func preserveURLListSecrets(previous, next []string) []string {
	byRedacted := make(map[string][]string, len(previous))
	for _, value := range previous {
		key := RedactURLSecrets(value)
		if key != "" {
			byRedacted[key] = append(byRedacted[key], value)
		}
	}
	result := append([]string{}, next...)
	for index, value := range result {
		key := RedactURLSecrets(value)
		if candidates := byRedacted[key]; key != "" && len(candidates) > 0 {
			result[index] = candidates[0]
			byRedacted[key] = candidates[1:]
		}
	}
	return result
}

func preserveProxyURLCredentials(previous, next string) string {
	if strings.TrimSpace(next) == "" {
		return ""
	}
	oldURL, oldErr := url.Parse(strings.TrimSpace(previous))
	newURL, newErr := url.Parse(strings.TrimSpace(next))
	if newErr != nil {
		return next
	}
	if oldErr == nil && oldURL != nil && newURL != nil &&
		strings.EqualFold(oldURL.Scheme, newURL.Scheme) &&
		strings.EqualFold(oldURL.Host, newURL.Host) {
		if newURL.User == nil {
			newURL.User = oldURL.User
		}
		if newURL.RawQuery == "" {
			newURL.RawQuery = oldURL.RawQuery
		}
	}
	return newURL.String()
}

func scanAttemptFingerprint(settings model.Settings, providerSettings model.ProviderSettings) string {
	payload, _ := json.Marshal(struct {
		AutoDownload        bool                   `json:"auto_download"`
		MinimumScore        int                    `json:"minimum_score"`
		MinimumMatchGrade   model.MatchGrade       `json:"minimum_match_grade"`
		Languages           []string               `json:"languages"`
		Formats             []string               `json:"formats"`
		SubtitleLanguageTag string                 `json:"subtitle_language_tag"`
		Providers           model.ProviderSettings `json:"providers"`
	}{
		AutoDownload: settings.AutoDownload, MinimumScore: settings.MinimumScore,
		MinimumMatchGrade: settings.MinimumMatchGrade,
		Languages:         settings.PreferredLanguages, Formats: settings.PreferredFormats,
		SubtitleLanguageTag: settings.SubtitleLanguageTag, Providers: providerSettings,
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func (a *App) Search(ctx context.Context, request model.SearchRequest) ([]model.SearchResult, map[string]string, error) {
	results, providerErrors, _, err := a.searchAndRegister(ctx, request, false)
	return results, providerErrors, err
}

// SearchWithMinimumScore returns the threshold from the same settings snapshot
// used for this search, so the UI cannot drift if settings change concurrently.
func (a *App) SearchWithMinimumScore(ctx context.Context, request model.SearchRequest) ([]model.SearchResult, map[string]string, int, error) {
	results, errors, thresholds, err := a.searchAndRegister(ctx, request, false)
	return results, errors, thresholds.MinimumScore, err
}

func (a *App) searchForDownload(ctx context.Context, request model.SearchRequest) ([]model.SearchResult, map[string]string, error) {
	results, providerErrors, _, err := a.searchAndRegister(ctx, request, true)
	return results, providerErrors, err
}

type SearchThresholds struct {
	MinimumScore      int
	MinimumMatchGrade model.MatchGrade
}

func (a *App) SearchWithThresholds(ctx context.Context, request model.SearchRequest) ([]model.SearchResult, map[string]string, SearchThresholds, error) {
	return a.searchAndRegister(ctx, request, false)
}

func (a *App) searchAndRegister(ctx context.Context, request model.SearchRequest, requireDownload bool) ([]model.SearchResult, map[string]string, SearchThresholds, error) {
	request.Query = strings.TrimSpace(request.Query)
	request.VideoPath = strings.TrimSpace(request.VideoPath)
	if request.VideoPath != "" {
		videoPath, err := a.validateMediaVideoPath(request.VideoPath)
		if err != nil {
			return nil, nil, SearchThresholds{}, err
		}
		request.VideoPath = videoPath
		a.mu.RLock()
		settings := cloneSettings(a.state.Settings)
		a.mu.RUnlock()
		identity, identityErr := a.identityForMedia(settings, videoPath)
		if identityErr != nil {
			return nil, nil, SearchThresholds{}, identityErr
		}
		enriched := mediaSearchRequest(settings, identity, videoPath)
		request.MediaKind = enriched.MediaKind
		request.SeriesIMDBID = enriched.SeriesIMDBID
		request.SeriesTMDBID = enriched.SeriesTMDBID
		request.EpisodeIMDBID = enriched.EpisodeIMDBID
		request.EpisodeTMDBID = enriched.EpisodeTMDBID
		request.IMDBID = enriched.IMDBID
		request.TMDBID = enriched.TMDBID
		if request.SeasonNumber == 0 {
			request.SeasonNumber = enriched.SeasonNumber
		}
		if request.EpisodeNumber == 0 {
			request.EpisodeNumber = enriched.EpisodeNumber
		}
		if request.Year == 0 {
			request.Year = enriched.Year
		}
		request.MovieHash = ""
		discItem, isDisc, discErr := a.resolveBluray(videoPath, true)
		if discErr != nil {
			return nil, nil, SearchThresholds{}, discErr
		}
		if isDisc {
			request.Query = enriched.Query
			request.VideoSource = discItem.Source
			request.VideoResolution = discItem.Resolution
			reason := "unproven_complete_bluray_file"
			if len(discItem.ClipPaths) > 1 {
				reason = "multi_clip_bluray"
			}
			a.logger.Info("BLURAY_MEDIA_ACTION", "disc_path_id", discItem.ID, "action", "search", "moviehash_skipped", true, "reason", reason)
		} else if movieHash, hashErr := a.movieHashForVideoContext(ctx, videoPath); hashErr != nil {
			a.logger.Warn("MOVIEHASH_CALCULATE_FAILED", "path_id", movieHashPathID(videoPath), "reason", movieHashFailureReason(hashErr))
		} else {
			request.MovieHash = movieHash
		}
	}
	if len([]rune(request.Query)) < 3 && request.IMDBID == "" && request.TMDBID == "" && request.MovieHash == "" {
		return nil, nil, SearchThresholds{}, errors.New("搜索词至少需要 3 个字符")
	}
	a.mu.RLock()
	settings := a.state.Settings
	manager := a.providers
	a.mu.RUnlock()
	if request.Languages == "" {
		request.Languages = strings.Join(settings.PreferredLanguages, ",")
	}
	result := make([]model.SearchResult, 0)
	providerErrors := make(map[string]string)
	if requireDownload {
		result, providerErrors = manager.SearchForDownload(ctx, request)
	} else {
		result, providerErrors = manager.Search(ctx, request)
	}
	if result == nil {
		result = make([]model.SearchResult, 0)
	}
	if providerErrors == nil {
		providerErrors = make(map[string]string)
	}
	err := a.registerSearchResults(result)
	return result, providerErrors, SearchThresholds{settings.MinimumScore, settings.MinimumMatchGrade}, err
}

func (a *App) FileRef(id int64) (model.FileRef, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, ref := range a.state.FileRefs {
		if ref.ID == id {
			return ref, true
		}
	}
	return model.FileRef{}, false
}

func (a *App) Download(ctx context.Context, fileID int64, clientName string) (model.DownloadedFile, error) {
	return a.download(ctx, fileID, clientName)
}

func (a *App) download(ctx context.Context, fileID int64, clientName string) (model.DownloadedFile, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return model.DownloadedFile{}, err
	}
	file, err := a.downloadProcessed(ctx, fileID, clientName)
	if err != nil {
		return model.DownloadedFile{}, err
	}
	if err := ctx.Err(); err != nil {
		return model.DownloadedFile{}, err
	}
	if err := a.recordProcessedDownload(ctx, fileID, clientName, file); err != nil {
		return model.DownloadedFile{}, err
	}
	return file, nil
}

func (a *App) downloadProcessed(ctx context.Context, fileID int64, _ string) (model.DownloadedFile, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return model.DownloadedFile{}, err
	}
	ref, ok := a.FileRef(fileID)
	if !ok {
		return model.DownloadedFile{}, errors.New("字幕记录已过期，请重新搜索")
	}
	a.mu.RLock()
	manager := a.providers
	processor := a.processor
	processor.Formats = append([]string(nil), a.processor.Formats...)
	a.mu.RUnlock()
	file, err := manager.Download(ctx, ref)
	if err != nil {
		return model.DownloadedFile{}, err
	}
	if err := ctx.Err(); err != nil {
		return model.DownloadedFile{}, err
	}
	file, err = processor.Process(ctx, file)
	if err != nil {
		return model.DownloadedFile{}, err
	}
	if err := ctx.Err(); err != nil {
		return model.DownloadedFile{}, err
	}
	return file, nil
}

func (a *App) recordProcessedDownload(ctx context.Context, fileID int64, clientName string, file model.DownloadedFile) error {
	ref, ok := a.FileRef(fileID)
	if !ok {
		return errors.New("字幕记录已过期，请重新搜索")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	record := model.DownloadRecord{
		ID: randomHex(8), FileID: fileID, Provider: ref.Provider,
		ProviderNameSnapshot: ref.ProviderNameSnapshot, ProviderType: ref.ProviderType,
		Name: file.Name, Score: ref.Score, MatchGrade: ref.MatchGrade, ReleaseFitLevel: ref.ReleaseFitLevel,
		IdentityFit: ref.IdentityFit, ReleaseFit: ref.ReleaseFit, Client: clientName, CreatedAt: time.Now(),
	}
	if batch, ok := ctx.Value(statePersistBatchKey{}).(*statePersistBatch); ok {
		a.state.Downloads = append([]model.DownloadRecord{record}, a.state.Downloads...)
		trimState(&a.state)
		batch.dirty = true
		return nil
	}
	next := cloneState(a.state)
	next.Downloads = append([]model.DownloadRecord{record}, next.Downloads...)
	trimState(&next)
	return a.persistCandidateLocked(next)
}

func (a *App) SaveToDownloads(ctx context.Context, fileID int64) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	file, err := a.Download(ctx, fileID, "web")
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	a.downloadsMu.Lock()
	defer a.downloadsMu.Unlock()
	path := uniquePath(filepath.Join(a.dataDir, "downloads"), file.Name)
	if err := atomicWriteExclusive(path, file.Content, 0o644); err != nil {
		return "", err
	}
	if err := a.setLastDownloadPath(fileID, path, ""); err != nil {
		if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			a.logger.Warn("DOWNLOAD_ROLLBACK_FAILED", "path", path, "error", removeErr)
		}
		return "", fmt.Errorf("保存下载记录失败：%w", err)
	}
	if err := a.pruneManagedDownloadsLocked(); err != nil {
		a.logger.Warn("DOWNLOAD_RETENTION_FAILED", "error", err)
	}
	return path, nil
}

func (a *App) pruneManagedDownloads() error {
	a.downloadsMu.Lock()
	defer a.downloadsMu.Unlock()
	return a.pruneManagedDownloadsLocked()
}

func (a *App) pruneManagedDownloadsLocked() error {
	root := filepath.Clean(filepath.Join(a.dataDir, "downloads"))
	a.mu.RLock()
	referenced := make(map[string]struct{}, len(a.state.Downloads))
	for _, record := range a.state.Downloads {
		path := filepath.Clean(record.SavedPath)
		if record.SavedPath != "" && filepath.Dir(path) == root && pathWithinRoot(root, path) {
			referenced[path] = struct{}{}
		}
	}
	a.mu.RUnlock()
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	removed := 0
	for _, entry := range entries {
		path := filepath.Clean(filepath.Join(root, entry.Name()))
		if filepath.Dir(path) != root || !pathWithinRoot(root, path) {
			continue
		}
		if _, keep := referenced[path]; keep {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return removeErr
		}
		removed++
	}
	if removed > 0 {
		a.logger.Info("DOWNLOAD_RETENTION", "removed", removed, "retained_history", len(referenced))
	}
	return nil
}

func (a *App) Tasks() []model.Task {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return cloneTasks(a.state.Tasks)
}

func (a *App) TasksFiltered(status, scope string) []model.Task {
	a.mu.RLock()
	defer a.mu.RUnlock()
	latestScanID := ""
	if scope == "latest-scan" {
		latestScanID = a.state.Counters.ScanID
	}
	result := make([]model.Task, 0)
	for _, task := range a.state.Tasks {
		if status != "" && status != "all" && task.Status != status {
			continue
		}
		if scope == "latest-scan" && (latestScanID == "" || task.ScanID != latestScanID) {
			continue
		}
		copy := task
		copy.Targets = append([]string{}, task.Targets...)
		if task.Summary != nil {
			summary := *task.Summary
			copy.Summary = &summary
		}
		result = append(result, copy)
	}
	return result
}

func (a *App) Downloads() []model.DownloadRecord {
	a.mu.RLock()
	defer a.mu.RUnlock()
	output := append([]model.DownloadRecord{}, a.state.Downloads...)
	return output
}

func (a *App) ProviderStatuses(ctx context.Context, check bool) []model.ProviderStatus {
	a.mu.RLock()
	manager := a.providers
	a.mu.RUnlock()
	return manager.Statuses(ctx, check)
}

func (a *App) ProviderStatus(ctx context.Context, providerID string, check bool) (model.ProviderStatus, bool) {
	a.mu.RLock()
	manager := a.providers
	a.mu.RUnlock()
	return manager.Status(ctx, providerID, check)
}

func (a *App) ProviderNames() map[string]string {
	a.mu.RLock()
	manager := a.providers
	a.mu.RUnlock()
	return manager.ProviderNames()
}

func (a *App) StartScan(ctx context.Context, automatic bool) (string, error) {
	a.lifecycleMu.Lock()
	if a.closing.Load() {
		a.lifecycleMu.Unlock()
		return "", errors.New("服务正在关闭")
	}
	if !a.scanning.CompareAndSwap(false, true) {
		a.lifecycleMu.Unlock()
		return "", errors.New("已有扫描任务正在运行")
	}
	if len(a.mediaRoots()) == 0 {
		a.scanning.Store(false)
		a.lifecycleMu.Unlock()
		return "", errors.New("请先在服务设置中选择具体媒体目录；/media 根目录不会被扫描")
	}
	mediaRoots := a.mediaRoots()
	task := model.Task{
		ID: randomHex(8), Type: model.TaskTypeScan, Status: model.TaskStatusRunning,
		Target: strings.Join(mediaRoots, ", "), Targets: append([]string{}, mediaRoots...),
		Message: "正在扫描媒体目录", StartedAt: time.Now(),
	}
	task.ScanID = task.ID
	a.addTask(task)
	a.mu.RLock()
	if a.runCtx != nil {
		ctx = a.runCtx
	}
	a.mu.RUnlock()
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer a.scanning.Store(false)
		outcome, err := a.scanWithSummary(ctx, automatic, task.ID)
		if err != nil {
			a.finishTask(task.ID, model.TaskStatusFailed, err.Error(), "", 0)
			return
		}
		a.finishTaskWithSummary(task.ID, model.TaskStatusSuccess, outcome.Message, "", 0, &outcome.Summary)
	}()
	a.lifecycleMu.Unlock()
	return task.ID, nil
}

func (a *App) scan(ctx context.Context, automatic bool, scanIDs ...string) (string, error) {
	outcome, err := a.scanWithSummary(ctx, automatic, scanIDs...)
	return outcome.Message, err
}

type scanOutcome struct {
	Message string
	Summary model.TaskSummary
}

func (a *App) scanWithSummary(ctx context.Context, automatic bool, scanIDs ...string) (outcome scanOutcome, resultErr error) {
	if ctx == nil {
		ctx = context.Background()
	}
	batch := &statePersistBatch{}
	a.mu.RLock()
	originalState := cloneState(a.state)
	settings := cloneSettings(a.state.Settings)
	a.mu.RUnlock()
	batch.original = &originalState
	ctx = context.WithValue(ctx, statePersistBatchKey{}, batch)
	defer func() {
		if err := a.flushStatePersistBatch(batch); resultErr == nil && err != nil {
			resultErr = err
		}
	}()
	scanID := randomHex(8)
	if len(scanIDs) > 0 && scanIDs[0] != "" {
		scanID = scanIDs[0]
	}
	progress := scanProgress{startedAt: time.Now(), scanID: scanID}
	if err := a.publishScanProgressForContext(ctx, progress, true, false); err != nil {
		return scanOutcome{}, err
	}
	library, err := a.MediaLibrary(ctx)
	if err != nil {
		_ = a.publishScanProgressForContext(ctx, progress, true, true)
		return scanOutcome{}, fmt.Errorf("更新媒体索引失败：%w", err)
	}
	signatures := a.mediaIndexSignatures()
	now := time.Now()
	failureGroups := make(map[string]string)
	var missing, manualOnly, existing, embedded, ignored, deferred int
	for _, item := range library.Items {
		if err := ctx.Err(); err != nil {
			_ = a.publishScanProgressForContext(ctx, progress, true, true)
			return scanOutcome{}, err
		}
		if item.Ignored {
			ignored++
			continue
		}
		if item.ManualOnly || (item.ContainerKind == blurayKind && item.PlaylistSelectionStatus != "selected") {
			manualOnly++
			continue
		}
		if item.HasChineseSubtitle {
			existing++
			continue
		}
		if settings.DetectEmbeddedSubtitles && settings.SkipEmbeddedChinese && item.HasEmbeddedChineseSubtitle {
			embedded++
			continue
		}
		missing++
		signature := signatures[item.Path]
		if automatic && !a.scanRecordDue(item.Path, signature, now) {
			deferred++
			continue
		}

		progress.scanned++
		_ = a.publishScanProgressForContext(ctx, progress, false, false)
		// Episode and series IDs intentionally remain runtime-only so the existing
		// media index stays compatible. Re-read the small NFO sidecars before a
		// search instead of collapsing both identity levels from the cached item.
		identity := mediaIdentityWithNFO(item.Root, item.Path, filepath.Base(item.Path))
		if item.ContainerKind == blurayKind {
			identity = mediaIdentityFromItem(item)
		}
		request := mediaSearchRequest(settings, identity, item.Path)
		searchCtx, cancel := context.WithTimeout(ctx, time.Duration(settings.RequestTimeoutSeconds)*time.Second)
		results, providerErrors, searchErr := a.searchForDownload(searchCtx, request)
		cancel()
		if searchErr != nil || len(results) == 0 || !hasEligibleDownloadCandidate(results, settings.MinimumMatchGrade) {
			progress.failed++
			_ = a.publishScanProgressForContext(ctx, progress, false, false)
			message, category, provider := scanSearchFailure(searchErr, results, providerErrors, settings.MinimumMatchGrade)
			a.recordScanFailureForContext(ctx, item.Path, signature, category, message, now)
			task := model.Task{
				ID: randomHex(8), Type: model.TaskTypeDownload, Status: model.TaskStatusFailed, Target: item.Path,
				Message: message, Provider: provider, ScanID: scanID, Category: category,
				Occurrences: 1, Targets: []string{item.Path}, StartedAt: time.Now(), FinishedAt: time.Now(),
			}
			applyTaskEvidence(&task, relevantCandidate(results, nil))
			a.addOrMergeScanFailure(ctx, failureGroups, category+"\x00"+provider+"\x00"+message, task)
			continue
		}

		progress.matched++
		_ = a.publishScanProgressForContext(ctx, progress, false, false)
		if !settings.AutoDownload && automatic {
			a.recordScanPauseForContext(ctx, item.Path, signature, "matched", 24*time.Hour, now)
			continue
		}
		file, selected, attempts, downloadErr := a.downloadBestCandidate(
			ctx, results, settings.MinimumMatchGrade, item.Path, item.DurationSeconds,
			"scanner", settings.RequestTimeoutSeconds,
		)
		if downloadErr != nil {
			progress.failed++
			_ = a.publishScanProgressForContext(ctx, progress, false, false)
			provider := ""
			if len(attempts) > 0 {
				provider = attempts[0].Provider
			}
			message := downloadErr.Error()
			a.recordScanFailureForContext(ctx, item.Path, signature, "download", message, now)
			task := model.Task{
				ID: randomHex(8), Type: model.TaskTypeDownload, Status: model.TaskStatusFailed, Target: item.Path,
				Message: message, Provider: provider, Score: highestCandidateScore(results),
				ScanID: scanID, Category: "download", Occurrences: 1, Targets: []string{item.Path},
				StartedAt: time.Now(), FinishedAt: time.Now(),
			}
			applyTaskEvidence(&task, relevantCandidate(results, attempts))
			a.addOrMergeScanFailure(ctx, failureGroups, "download\x00"+candidateAttemptKey(attempts)+"\x00"+message, task)
			continue
		}
		if err := ctx.Err(); err != nil {
			_ = a.publishScanProgressForContext(ctx, progress, true, true)
			return scanOutcome{}, err
		}
		destination, writeErr := a.writeMediaSubtitle(item.Path, settings.SubtitleLanguageTag, file.Name, file.Content, settings.Overwrite)
		if writeErr != nil {
			progress.failed++
			_ = a.publishScanProgressForContext(ctx, progress, false, false)
			message := "写入媒体目录失败：" + writeErr.Error()
			a.recordScanFailureForContext(ctx, item.Path, signature, "write", message, now)
			task := model.Task{
				ID: randomHex(8), Type: model.TaskTypeDownload, Status: model.TaskStatusFailed, Target: item.Path,
				Message: message, Provider: selected.Provider, Score: selected.Score,
				ScanID: scanID, Category: "write", Occurrences: 1, Targets: []string{item.Path},
				StartedAt: time.Now(), FinishedAt: time.Now(),
			}
			applyTaskEvidence(&task, selected)
			a.addOrMergeScanFailure(ctx, failureGroups, "write\x00"+message, task)
			continue
		}
		progress.downloaded++
		_ = a.publishScanProgressForContext(ctx, progress, false, false)
		a.patchMediaIndexSubtitle(item.Path, destination)
		a.clearScanRecordForContext(ctx, item.Path)
		a.addTaskForContext(ctx, model.Task{
			ID: randomHex(8), Type: model.TaskTypeDownload, Status: model.TaskStatusSuccess, Target: item.Path,
			Message: fallbackTaskMessage(attempts, selected, destination), Provider: selected.Provider,
			Score: selected.Score, MatchGrade: selected.MatchGrade, ReleaseFitLevel: selected.ReleaseFitLevel, IdentityFit: selected.IdentityFit, ReleaseFit: selected.ReleaseFit, MatchGradeReasons: append([]string{}, selected.MatchGradeReasons...), ScanID: scanID, Category: "download",
			StartedAt: time.Now(), FinishedAt: time.Now(),
		})
	}
	err = a.publishScanProgressForContext(ctx, progress, true, true)
	if progress.downloaded > 0 {
		a.InvalidateMediaIndex()
		a.StartMediaRefresh(false)
	}
	message := fmt.Sprintf(
		"索引 %d 个视频，实际处理 %d，仅手动 %d，已有外挂中文 %d，内嵌中文 %d，缺少字幕 %d，延后重试 %d，已忽略 %d，匹配 %d，下载 %d，失败 %d",
		library.TotalVideos, progress.scanned, manualOnly, existing, embedded, missing, deferred, ignored,
		progress.matched, progress.downloaded, progress.failed,
	)
	return scanOutcome{Message: message, Summary: model.TaskSummary{
		Indexed: library.TotalVideos, Processed: int(progress.scanned), ManualOnly: manualOnly,
		ExternalChinese: existing, EmbeddedChinese: embedded, Missing: missing, Deferred: deferred,
		Ignored: ignored, Matched: int(progress.matched), Downloaded: int(progress.downloaded), Failed: int(progress.failed),
	}}, err
}

func mediaIdentityFromItem(item MediaItem) mediaIdentityInfo {
	return mediaIdentityInfo{
		title: item.Title, originalTitle: item.OriginalTitle, year: item.Year,
		season: item.Season, episode: item.Episode, resolution: item.Resolution, source: item.Source,
		kind: item.Kind, directory: item.Directory, directoryPath: item.DirectoryPath,
		seriesKey: item.SeriesKey, seriesTitle: item.SeriesTitle,
		imdbID: item.IMDBID, tmdbID: item.TMDBID, metadataSource: item.MetadataSource,
		overview: item.Overview, tagline: item.Tagline, genres: append([]string(nil), item.Genres...),
		rating: item.Rating, runtime: item.Runtime, premiered: item.Premiered,
		episodeTitle: item.EpisodeTitle, episodeOverview: item.EpisodeOverview,
	}
}

func (a *App) scanRecordDue(path, signature string, now time.Time) bool {
	a.mu.RLock()
	record, exists := a.state.ScanRecords[path]
	a.mu.RUnlock()
	if !exists || record.Signature != signature || record.NextRetryAt.IsZero() {
		return true
	}
	return !now.Before(record.NextRetryAt)
}

func scanRetryDelay(failureCount int) time.Duration {
	switch failureCount {
	case 0, 1:
		return 6 * time.Hour
	case 2:
		return 12 * time.Hour
	default:
		return 24 * time.Hour
	}
}

func (a *App) recordScanFailure(path, signature, outcome, message string, now time.Time) {
	a.recordScanFailureForContext(context.Background(), path, signature, outcome, message, now)
}

func (a *App) recordScanFailureForContext(ctx context.Context, path, signature, outcome, message string, now time.Time) {
	a.mu.Lock()
	record := a.state.ScanRecords[path]
	if record.Signature != signature {
		record = model.ScanRecord{Signature: signature}
	}
	record.FailureCount++
	record.LastOutcome = outcome
	record.LastError = message
	record.LastAttempt = now
	record.NextRetryAt = now.Add(scanRetryDelay(record.FailureCount))
	a.state.ScanRecords[path] = record
	_ = a.persistForContextLocked(ctx)
	a.mu.Unlock()
}

func (a *App) recordScanPause(path, signature, outcome string, delay time.Duration, now time.Time) {
	a.recordScanPauseForContext(context.Background(), path, signature, outcome, delay, now)
}

func (a *App) recordScanPauseForContext(ctx context.Context, path, signature, outcome string, delay time.Duration, now time.Time) {
	a.mu.Lock()
	a.state.ScanRecords[path] = model.ScanRecord{
		Signature: signature, LastOutcome: outcome, LastAttempt: now, NextRetryAt: now.Add(delay),
	}
	_ = a.persistForContextLocked(ctx)
	a.mu.Unlock()
}

func (a *App) clearScanRecord(path string) {
	a.clearScanRecordForContext(context.Background(), path)
}

func (a *App) clearScanRecordForContext(ctx context.Context, path string) {
	a.mu.Lock()
	if _, exists := a.state.ScanRecords[path]; exists {
		delete(a.state.ScanRecords, path)
		_ = a.persistForContextLocked(ctx)
	}
	a.mu.Unlock()
}

type scanProgress struct {
	startedAt  time.Time
	scanID     string
	scanned    int
	matched    int
	downloaded int
	failed     int
	skipped    int
}

func (a *App) publishScanProgress(progress scanProgress, persist, finished bool) error {
	return a.publishScanProgressForContext(context.Background(), progress, persist, finished)
}

func (a *App) publishScanProgressForContext(ctx context.Context, progress scanProgress, persist, finished bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	lastScanAt := progress.startedAt
	if finished {
		lastScanAt = time.Now()
	}
	a.state.Counters = model.Counters{
		ScanID:        progress.scanID,
		ScannedVideos: int64(progress.scanned), MatchedSubtitles: int64(progress.matched),
		Downloaded: int64(progress.downloaded), Failed: int64(progress.failed),
		SkippedExisting: int64(progress.skipped), LastScanAt: lastScanAt,
	}
	if persist {
		return a.persistForContextLocked(ctx)
	}
	return nil
}

func (a *App) scheduler(ctx context.Context) {
	for {
		minutes := a.scanInterval()
		timer := time.NewTimer(time.Duration(minutes) * time.Minute)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			if _, err := a.StartScan(ctx, true); err != nil {
				a.logger.Debug("scheduled scan skipped", "error", err)
			}
		}
	}
}

func (a *App) registerSearchResults(results []model.SearchResult) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	next := cloneState(a.state)
	for index := range results {
		results[index].ScoreReasons = append([]string{}, results[index].ScoreReasons...)
		results[index].MatchGradeReasons = append([]string{}, results[index].MatchGradeReasons...)
		results[index].FileID = registerFileRefInState(&next, results[index])
	}
	return a.persistCandidateLocked(next)
}

func registerFileRefInState(state *model.State, result model.SearchResult) int64 {
	providerName, providerType := result.ProviderName, result.ProviderType
	if providerName == "" {
		providerName, providerType = providerIdentityFromSettings(state.Providers, result.Provider)
	}
	key := result.Provider + "\x00" + result.ProviderFileID + "\x00" + result.FileName
	for index, ref := range state.FileRefs {
		if ref.Provider+"\x00"+ref.ProviderFileID+"\x00"+ref.Name == key {
			if providerName != "" {
				state.FileRefs[index].ProviderNameSnapshot = providerName
				state.FileRefs[index].ProviderType = providerType
			}
			state.FileRefs[index].Score = result.Score
			state.FileRefs[index].ScoreReasons = append([]string{}, result.ScoreReasons...)
			state.FileRefs[index].MatchGrade = result.MatchGrade
			state.FileRefs[index].MatchGradeReasons = append([]string{}, result.MatchGradeReasons...)
			state.FileRefs[index].ReleaseFitLevel = result.ReleaseFitLevel
			state.FileRefs[index].IdentityFit = result.IdentityFit
			state.FileRefs[index].ReleaseFit = result.ReleaseFit
			return ref.ID
		}
	}
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(key))
	id := int64(hash.Sum32()%900000 + 100000)
	for attempts := 0; attempts < 900000; attempts++ {
		collision := false
		for _, ref := range state.FileRefs {
			if ref.ID == id {
				collision = true
				break
			}
		}
		if !collision {
			break
		}
		id++
		if id > 999999 {
			id = 100000
		}
	}
	state.FileRefs = append([]model.FileRef{{
		ID: id, Provider: result.Provider, ProviderNameSnapshot: providerName,
		ProviderType: providerType, ProviderFileID: result.ProviderFileID,
		Name: result.FileName, Format: result.Format, Language: result.Language,
		DownloadURL: result.DownloadURL, Title: result.Title, Release: result.Release,
		Score: result.Score, ScoreReasons: append([]string{}, result.ScoreReasons...),
		MatchGrade: result.MatchGrade, MatchGradeReasons: append([]string{}, result.MatchGradeReasons...),
		ReleaseFitLevel: result.ReleaseFitLevel, IdentityFit: result.IdentityFit, ReleaseFit: result.ReleaseFit, CreatedAt: time.Now(),
	}}, state.FileRefs...)
	trimState(state)
	return id
}

func (a *App) addTask(task model.Task) {
	a.addTaskForContext(context.Background(), task)
}

func (a *App) addTaskForContext(ctx context.Context, task model.Task) {
	task.MatchGradeReasons = append([]string{}, task.MatchGradeReasons...)
	if task.Occurrences <= 0 {
		task.Occurrences = 1
	}
	if task.Target != "" && len(task.Targets) == 0 {
		task.Targets = []string{task.Target}
	}
	a.mu.Lock()
	if task.Provider != "" && task.ProviderNameSnapshot == "" {
		task.ProviderNameSnapshot, task.ProviderType = providerIdentityFromSettings(a.state.Providers, task.Provider)
	}
	a.state.Tasks = append([]model.Task{task}, a.state.Tasks...)
	trimState(&a.state)
	_ = a.persistForContextLocked(ctx)
	a.mu.Unlock()
}

func (a *App) addOrMergeScanFailure(ctx context.Context, groups map[string]string, key string, task model.Task) {
	if existingID := groups[key]; existingID != "" {
		a.mu.Lock()
		for index := range a.state.Tasks {
			if a.state.Tasks[index].ID != existingID {
				continue
			}
			a.state.Tasks[index].Occurrences++
			if len(a.state.Tasks[index].Targets) < 100 {
				a.state.Tasks[index].Targets = append(a.state.Tasks[index].Targets, task.Target)
			}
			a.state.Tasks[index].FinishedAt = task.FinishedAt
			existing := &a.state.Tasks[index]
			if task.MatchGrade != "" && (existing.MatchGrade == "" || matcher.GradeRank(task.MatchGrade) > matcher.GradeRank(existing.MatchGrade)) {
				applyTaskEvidence(existing, model.SearchResult{Score: task.Score, MatchGrade: task.MatchGrade, ReleaseFitLevel: task.ReleaseFitLevel, IdentityFit: task.IdentityFit, ReleaseFit: task.ReleaseFit, MatchGradeReasons: task.MatchGradeReasons})
			}
			break
		}
		_ = a.persistForContextLocked(ctx)
		a.mu.Unlock()
		return
	}
	if task.Occurrences <= 0 {
		task.Occurrences = 1
	}
	if task.Target != "" && len(task.Targets) == 0 {
		task.Targets = []string{task.Target}
	}
	groups[key] = task.ID
	a.addTaskForContext(ctx, task)
}

func scanSearchFailure(
	searchErr error,
	results []model.SearchResult,
	providerErrors map[string]string,
	minimumGrade model.MatchGrade,
) (message, category, provider string) {
	if searchErr != nil {
		return "字幕搜索失败：" + searchErr.Error(), "search", ""
	}
	if len(results) == 0 {
		if len(providerErrors) > 0 {
			return "所有可用字幕源均未返回候选；" + providerErrorSummary(providerErrors), "search", firstProviderID(providerErrors)
		}
		return "所有已启用字幕源均未找到字幕候选", "not-found", ""
	}
	return automaticCandidateFailure(results, minimumGrade)
}

func hasEligibleDownloadCandidate(results []model.SearchResult, minimumGrade model.MatchGrade) bool {
	for _, result := range results {
		if matcher.IsAutoDownloadEligible(result, minimumGrade) {
			return true
		}
	}
	return false
}

func highestCandidateScore(results []model.SearchResult) int {
	best := 0
	for _, result := range results {
		if result.Score > best {
			best = result.Score
		}
	}
	return best
}

func highestCandidateProvider(results []model.SearchResult) string {
	bestRank := -1
	provider := ""
	for _, result := range results {
		if rank := matcher.GradeRank(result.MatchGrade); rank > bestRank {
			bestRank = rank
			provider = result.Provider
		}
	}
	return provider
}

func providerErrorSummary(providerErrors map[string]string) string {
	ids := make([]string, 0, len(providerErrors))
	for id := range providerErrors {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, providerDisplayName(id, "")+"："+providerErrors[id])
	}
	return strings.Join(parts, "；")
}

func firstProviderID(providerErrors map[string]string) string {
	ids := make([]string, 0, len(providerErrors))
	for id := range providerErrors {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

func candidateAttemptKey(attempts []candidateAttempt) string {
	providers := make([]string, 0, len(attempts))
	seen := make(map[string]bool)
	for _, attempt := range attempts {
		if !seen[attempt.Provider] {
			providers = append(providers, attempt.Provider)
			seen[attempt.Provider] = true
		}
	}
	if len(providers) == 0 {
		return "unknown"
	}
	return strings.Join(providers, ",")
}

func (a *App) finishTask(id, status, message, provider string, score int, evidence ...model.SearchResult) {
	a.finishTaskWithSummary(id, status, message, provider, score, nil, evidence...)
}

func (a *App) finishTaskWithSummary(id, status, message, provider string, score int, summary *model.TaskSummary, evidence ...model.SearchResult) {
	a.mu.Lock()
	for index := range a.state.Tasks {
		if a.state.Tasks[index].ID == id {
			a.state.Tasks[index].Status = status
			a.state.Tasks[index].Message = message
			if len(evidence) > 0 && evidence[0].Provider != "" {
				provider = evidence[0].Provider
			}
			a.state.Tasks[index].Provider = provider
			if provider != "" {
				a.state.Tasks[index].ProviderNameSnapshot, a.state.Tasks[index].ProviderType =
					providerIdentityFromSettings(a.state.Providers, provider)
			}
			a.state.Tasks[index].Score = score
			if len(evidence) > 0 {
				applyTaskEvidence(&a.state.Tasks[index], evidence[0])
			}
			if summary != nil {
				copy := *summary
				a.state.Tasks[index].Summary = &copy
			}
			a.state.Tasks[index].FinishedAt = time.Now()
			break
		}
	}
	_ = a.persistLocked()
	a.mu.Unlock()
}

func (a *App) setLastDownloadPath(fileID int64, path, videoPath string) error {
	if fileID <= 0 {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	next := cloneState(a.state)
	found := false
	for index := range next.Downloads {
		if next.Downloads[index].FileID == fileID {
			next.Downloads[index].SavedPath = path
			next.Downloads[index].VideoPath = videoPath
			found = true
			break
		}
	}
	if !found {
		return errors.New("下载记录已过期，请重新搜索")
	}
	return a.persistCandidateLocked(next)
}

func (a *App) persistCandidateLocked(next model.State) error {
	next.UpdatedAt = time.Now()
	if err := a.saveState(next); err != nil {
		return err
	}
	a.state = next
	a.stateSaveCount.Add(1)
	return nil
}

func (a *App) persistLocked() error {
	a.state.UpdatedAt = time.Now()
	if err := a.saveState(a.state); err != nil {
		return err
	}
	a.stateSaveCount.Add(1)
	return nil
}


func (a *App) saveState(state model.State) error {
	if a.persistStateFn != nil {
		return a.persistStateFn(state)
	}
	if a.credentialKeys == nil {
		return errors.New("provider credential keyring is unavailable")
	}
	sealed, err := a.credentialKeys.Seal(state.Providers)
	if err != nil { return fmt.Errorf("encrypt provider credentials: %w", err) }
	state.Providers = sealed
	state.Settings.ProxyURL, err = a.credentialKeys.SealProxyURL(state.Settings.ProxyURL)
	if err != nil { return fmt.Errorf("encrypt proxy credentials: %w",err) }
	return a.store.Save(state)
}

// RotateProviderCredentialKey stages a new key while retaining every prior
// version. The database is committed with the new key before callers may
// arrange retirement; a failed write therefore leaves all old data decryptable.
func (a *App) RotateProviderCredentialKey() error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if a.closing.Load() { return errors.New("service is closing") }
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.credentialKeys == nil { return errors.New("provider credential keyring is unavailable") }
	if err := a.credentialKeys.Rotate(); err != nil { return err }
	if err := a.persistLocked(); err != nil {
		return fmt.Errorf("new key is durable but credential database rotation did not commit; previous keys retained: %w", err)
	}
	return nil
}

// BackupTo creates a consistent database snapshot and a non-secret manifest
// that records the exact key versions required to decrypt its credentials.
func (a *App) BackupTo(destination string) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if a.closing.Load() { return errors.New("service is closing") }
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.credentialKeys == nil { return errors.New("provider credential keyring is unavailable") }
	// Read the exact durable row being snapshotted. During an interrupted key
	// rotation the keyring may already contain a new current key while SQLite
	// still uses the previous one; the manifest must describe the database,
	// not a hypothetical re-encryption of the in-memory state.
	durable, found, err := a.store.Load()
	if err != nil { return err }
	if !found { return errors.New("cannot back up a database without an application state row") }
	if err := a.store.BackupTo(destination); err != nil { return err }
	manifest := struct {
		FormatVersion int `json:"format_version"`
		StateVersion int `json:"state_version"`
		RequiredKeyIDs []string `json:"required_key_ids"`
		PlaintextCredentials bool `json:"plaintext_credentials"`
	}{1, durable.Version, a.credentialKeys.RequiredKeyIDsForState(durable), a.credentialKeys.HasPlaintext(durable.Providers) || credentials.IsPlaintextValue(durable.Settings.ProxyURL)}
	data, err := json.Marshal(manifest)
	if err != nil { _ = os.Remove(destination); return err }
	if err := atomicWrite(destination+".manifest.json", data, 0o600); err != nil {
		_ = os.Remove(destination)
		return fmt.Errorf("write backup manifest: %w", err)
	}
	return nil
}

func (a *App) persistForContextLocked(ctx context.Context) error {
	if ctx != nil {
		if batch, ok := ctx.Value(statePersistBatchKey{}).(*statePersistBatch); ok {
			a.state.UpdatedAt = time.Now()
			batch.dirty = true
			return nil
		}
	}
	return a.persistLocked()
}

func (a *App) flushStatePersistBatch(batch *statePersistBatch) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !batch.dirty {
		return nil
	}
	if err := a.persistLocked(); err != nil {
		if batch.original != nil {
			a.state = *batch.original
		}
		batch.dirty = false
		return err
	}
	batch.dirty = false
	batch.original = nil
	return nil
}

func (a *App) scanInterval() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.state.Settings.ScanIntervalMinutes < 5 {
		return 60
	}
	return a.state.Settings.ScanIntervalMinutes
}

func (a *App) mediaRoots() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]string(nil), a.state.Settings.MediaRoots...)
}

func defaultState() model.State {
	return migrateState(model.State{
		Version:  model.StateVersion,
		Settings: model.Settings{SkipEmbeddedChinese: true},
	})
}

func migrateState(state model.State) model.State {
	for index := range state.Tasks {
		if state.Tasks[index].Occurrences <= 0 {
			state.Tasks[index].Occurrences = 1
		}
		if state.Tasks[index].Target != "" && len(state.Tasks[index].Targets) == 0 {
			state.Tasks[index].Targets = []string{state.Tasks[index].Target}
		}
	}
	state.Version = model.StateVersion
	state.Settings = normalizeSettings(state.Settings)
	state.Providers = normalizeProviders(state.Providers)
	for index := range state.FileRefs {
		state.FileRefs[index].ScoreReasons = append([]string{}, state.FileRefs[index].ScoreReasons...)
		state.FileRefs[index].MatchGradeReasons = append([]string{}, state.FileRefs[index].MatchGradeReasons...)
		if state.FileRefs[index].ProviderNameSnapshot == "" {
			state.FileRefs[index].ProviderNameSnapshot, state.FileRefs[index].ProviderType =
				providerIdentityFromSettings(state.Providers, state.FileRefs[index].Provider)
		}
	}
	for index := range state.Tasks {
		if state.Tasks[index].Provider != "" && state.Tasks[index].ProviderNameSnapshot == "" {
			state.Tasks[index].ProviderNameSnapshot, state.Tasks[index].ProviderType =
				providerIdentityFromSettings(state.Providers, state.Tasks[index].Provider)
		}
	}
	for index := range state.Downloads {
		if state.Downloads[index].ProviderNameSnapshot == "" {
			state.Downloads[index].ProviderNameSnapshot, state.Downloads[index].ProviderType =
				providerIdentityFromSettings(state.Providers, state.Downloads[index].Provider)
		}
	}
	for path, entry := range state.EmbeddedSubtitleCache {
		entry.Streams = append([]model.EmbeddedSubtitleStream{}, entry.Streams...)
		state.EmbeddedSubtitleCache[path] = entry
	}
	// Public collection fields must remain JSON arrays even when an existing
	// database contains nil slices. Returning null makes older/newer web bundles
	// fail while rendering `.length`, which used to leave overview and download
	// panels stuck on their loading skeletons.
	state.FileRefs = append([]model.FileRef{}, state.FileRefs...)
	state.Tasks = cloneTasks(state.Tasks)
	state.Downloads = append([]model.DownloadRecord{}, state.Downloads...)
	state.IgnoredMedia = append([]model.IgnoredMediaRule{}, state.IgnoredMedia...)
	if state.EmbeddedSubtitleCache == nil {
		state.EmbeddedSubtitleCache = make(map[string]model.EmbeddedSubtitleCacheEntry)
	}
	if state.MovieHashCache == nil {
		state.MovieHashCache = make(map[string]model.MovieHashCacheEntry)
	}
	if state.ScanRecords == nil {
		state.ScanRecords = make(map[string]model.ScanRecord)
	}
	trimState(&state)
	return state
}

func normalizeSettings(settings model.Settings) model.Settings {
	settings.MediaRoots = cleanPaths(settings.MediaRoots)
	settings.ManualOnlyDirectories = cleanOptionalPaths(settings.ManualOnlyDirectories)
	if settings.ScanIntervalMinutes < 5 {
		settings.ScanIntervalMinutes = 60
	}
	if len(settings.PreferredLanguages) == 0 {
		settings.PreferredLanguages = []string{"zh-cn", "ze", "zh-tw"}
	}
	if len(settings.PreferredFormats) == 0 {
		settings.PreferredFormats = []string{"ass", "srt", "ssa"}
	}
	if settings.MinimumMatchGrade == "" {
		settings.MinimumMatchGrade = matcher.GradeFromLegacyMinimumScore(settings.MinimumScore)
	} else {
		settings.MinimumMatchGrade = matcher.NormalizeMinimumGrade(settings.MinimumMatchGrade)
	}
	settings.MinimumScore = matcher.LegacyMinimumScore(settings.MinimumMatchGrade)
	if settings.MaxSearchResults <= 0 || settings.MaxSearchResults > 100 {
		settings.MaxSearchResults = 30
	}
	if languageTag, err := safeSubtitleLanguageTag(settings.SubtitleLanguageTag); err == nil {
		settings.SubtitleLanguageTag = languageTag
	} else {
		// Never allow a persisted or API-supplied language value to become part
		// of a filesystem path. Fall back to the product's safe default.
		settings.SubtitleLanguageTag = "zh-CN"
	}
	if settings.RequestTimeoutSeconds < 5 || settings.RequestTimeoutSeconds > 300 {
		settings.RequestTimeoutSeconds = 30
	}
	return settings
}

func normalizeProviders(settings model.ProviderSettings) model.ProviderSettings {
	if settings.ASSRT.BaseURL == "" {
		settings.ASSRT.BaseURL = "https://api.assrt.net"
	}
	if settings.OpenSubtitles.BaseURL == "" {
		settings.OpenSubtitles.BaseURL = "https://api.opensubtitles.com/api/v1"
	}
	settings.SubHD = normalizeSubHDConfig(settings.SubHD)
	removed := make([]string, 0, len(settings.Removed))
	removedSet := make(map[string]bool, 3)
	for _, id := range settings.Removed {
		id = strings.ToLower(strings.TrimSpace(id))
		if (id == "subhd" || id == "assrt" || id == "opensubtitles") && !removedSet[id] {
			removed = append(removed, id)
			removedSet[id] = true
		}
	}
	settings.Removed = removed
	if removedSet["subhd"] {
		settings.SubHD = normalizeSubHDConfig(model.SubHDSettings{})
	}
	if removedSet["assrt"] {
		settings.ASSRT = model.ASSRTSettings{BaseURL: "https://api.assrt.net"}
	}
	if removedSet["opensubtitles"] {
		settings.OpenSubtitles = model.OpenSubtitlesSettings{BaseURL: "https://api.opensubtitles.com/api/v1"}
	}
	reserved := map[string]bool{"subhd": true, "assrt": true, "opensubtitles": true, "local": true}
	known := make(map[string]bool)
	for _, id := range []string{"subhd", "assrt", "opensubtitles"} {
		if !removedSet[id] {
			known[id] = true
		}
	}
	custom := make([]model.CustomProviderSettings, 0, len(settings.Custom))
	for index, provider := range settings.Custom {
		provider.Type = strings.ToLower(strings.TrimSpace(provider.Type))
		if provider.Type != "assrt" && provider.Type != "opensubtitles" && provider.Type != "subhd" {
			continue
		}
		provider.ID = strings.ToLower(strings.TrimSpace(provider.ID))
		if provider.ID == "" || !validProviderID(provider.ID) || reserved[provider.ID] {
			provider.ID = fmt.Sprintf("custom-%s-%d", provider.Type, index+1)
		}
		for reserved[provider.ID] {
			provider.ID += "-copy"
		}
		reserved[provider.ID] = true
		known[provider.ID] = true
		provider.Name = strings.TrimSpace(provider.Name)
		if provider.Name == "" {
			provider.Name = "自定义" + strings.ToUpper(provider.Type)
		}
		if provider.BaseURL == "" {
			if provider.Type == "assrt" {
				provider.BaseURL = "https://api.assrt.net"
			} else if provider.Type == "opensubtitles" {
				provider.BaseURL = "https://api.opensubtitles.com/api/v1"
			} else {
				provider.BaseURL = "https://subhd.me"
			}
		}
		if provider.Type == "subhd" {
			subhd := normalizeSubHDConfig(model.SubHDSettings{
				BaseURL: provider.BaseURL, MirrorURLs: provider.MirrorURLs,
				RequestIntervalSeconds: provider.RequestIntervalSeconds,
				TimeoutSeconds:         provider.TimeoutSeconds,
				CooldownSeconds:        provider.CooldownSeconds,
			})
			provider.BaseURL = subhd.BaseURL
			provider.MirrorURLs = subhd.MirrorURLs
			provider.RequestIntervalSeconds = subhd.RequestIntervalSeconds
			provider.TimeoutSeconds = subhd.TimeoutSeconds
			provider.CooldownSeconds = subhd.CooldownSeconds
		}
		provider.MirrorURLs = append([]string{}, provider.MirrorURLs...)
		custom = append(custom, provider)
	}
	settings.Custom = custom
	settings.SearchOrder = normalizeProviderOrder(settings.SearchOrder, known, custom)
	settings.DownloadOrder = normalizeProviderOrder(settings.DownloadOrder, known, custom)
	return settings
}

func providerIDListed(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func normalizeProviderOrder(values []string, known map[string]bool, custom []model.CustomProviderSettings) []string {
	order := make([]string, 0, len(values)+3+len(custom))
	ordered := make(map[string]bool)
	for _, id := range values {
		id = strings.ToLower(strings.TrimSpace(id))
		if known[id] && !ordered[id] {
			order = append(order, id)
			ordered[id] = true
		}
	}
	for _, id := range []string{"subhd", "assrt", "opensubtitles"} {
		if known[id] && !ordered[id] {
			order = append(order, id)
			ordered[id] = true
		}
	}
	for _, provider := range custom {
		if !ordered[provider.ID] {
			order = append(order, provider.ID)
			ordered[provider.ID] = true
		}
	}
	return order
}

func providerIdentityFromSettings(settings model.ProviderSettings, id string) (string, string) {
	switch id {
	case "subhd":
		return "SubHD Web", "subhd"
	case "assrt":
		return "ASSRT 射手网", "assrt"
	case "opensubtitles":
		return "OpenSubtitles", "opensubtitles"
	case "local":
		return "目录导入（旧版已移除）", "local"
	}
	for _, provider := range settings.Custom {
		if provider.ID == id {
			return provider.Name, provider.Type
		}
	}
	return id, "unknown"
}

func validateCustomProviders(custom []model.CustomProviderSettings) error {
	seen := map[string]bool{"subhd": true, "assrt": true, "opensubtitles": true, "local": true}
	for _, provider := range custom {
		id := strings.ToLower(strings.TrimSpace(provider.ID))
		kind := strings.ToLower(strings.TrimSpace(provider.Type))
		name := strings.TrimSpace(provider.Name)
		if length := len([]rune(name)); length < 1 || length > 40 {
			return fmt.Errorf("字幕源显示名称必须为 1～40 个字符")
		}
		if id == "" || !validProviderID(id) {
			return fmt.Errorf("自定义字幕源 ID %q 无效，只能使用小写字母、数字、短横线和下划线", provider.ID)
		}
		if seen[id] {
			return fmt.Errorf("字幕源 ID %q 重复或与内置字幕源冲突", id)
		}
		if kind != "assrt" && kind != "opensubtitles" && kind != "subhd" {
			return fmt.Errorf("字幕源 %q 的协议类型无效", provider.Name)
		}
		seen[id] = true
	}
	return nil
}

func validProviderID(value string) bool {
	if value == "" {
		return false
	}
	for _, character := range value {
		if (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') || character == '-' || character == '_' {
			continue
		}
		return false
	}
	return true
}

func trimState(state *model.State) {
	if len(state.FileRefs) > maxFileRefs {
		state.FileRefs = state.FileRefs[:maxFileRefs]
	}
	if len(state.Tasks) > maxTasks {
		state.Tasks = state.Tasks[:maxTasks]
	}
	if len(state.Downloads) > maxDownloads {
		state.Downloads = state.Downloads[:maxDownloads]
	}
}

func cloneSettings(settings model.Settings) model.Settings {
	settings.MediaRoots = append([]string{}, settings.MediaRoots...)
	settings.ManualOnlyDirectories = append([]string{}, settings.ManualOnlyDirectories...)
	settings.PreferredLanguages = append([]string{}, settings.PreferredLanguages...)
	settings.PreferredFormats = append([]string{}, settings.PreferredFormats...)
	return settings
}

func cloneProviderSettings(settings model.ProviderSettings) model.ProviderSettings {
	settings.SubHD.MirrorURLs = append([]string{}, settings.SubHD.MirrorURLs...)
	settings.Removed = append([]string{}, settings.Removed...)
	settings.Custom = append([]model.CustomProviderSettings{}, settings.Custom...)
	for index := range settings.Custom {
		settings.Custom[index].MirrorURLs = append([]string{}, settings.Custom[index].MirrorURLs...)
	}
	settings.SearchOrder = append([]string{}, settings.SearchOrder...)
	settings.DownloadOrder = append([]string{}, settings.DownloadOrder...)
	return settings
}

func normalizeSubHDConfig(settings model.SubHDSettings) model.SubHDSettings {
	settings.BaseURL = strings.TrimRight(strings.TrimSpace(settings.BaseURL), "/")
	if settings.BaseURL == "" {
		settings.BaseURL = "https://subhd.me"
	}
	if settings.MirrorURLs == nil {
		settings.MirrorURLs = []string{"https://subhd.one", "https://subhd.top", "https://subhd.cc"}
	} else {
		seen := make(map[string]bool)
		mirrors := make([]string, 0, len(settings.MirrorURLs))
		for _, mirror := range settings.MirrorURLs {
			mirror = strings.TrimRight(strings.TrimSpace(mirror), "/")
			if mirror == "" || mirror == settings.BaseURL || seen[mirror] {
				continue
			}
			seen[mirror] = true
			mirrors = append(mirrors, mirror)
		}
		settings.MirrorURLs = mirrors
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

func cleanOptionalPaths(paths []string) []string {
	seen := map[string]bool{}
	output := make([]string, 0, len(paths))
	for _, path := range paths {
		path = filepath.Clean(strings.TrimSpace(path))
		if path == "." || path == "" || !filepath.IsAbs(path) || seen[path] {
			continue
		}
		seen[path] = true
		output = append(output, path)
	}
	sort.Strings(output)
	return output
}

func cloneTasks(tasks []model.Task) []model.Task {
	output := append([]model.Task{}, tasks...)
	for index := range output {
		output[index].Targets = append([]string{}, output[index].Targets...)
		output[index].MatchGradeReasons = append([]string{}, output[index].MatchGradeReasons...)
		if output[index].Summary != nil {
			summary := *output[index].Summary
			output[index].Summary = &summary
		}
	}
	return output
}

func cleanPaths(paths []string) []string {
	seen := map[string]bool{}
	output := make([]string, 0, len(paths))
	for _, path := range paths {
		path = filepath.Clean(strings.TrimSpace(path))
		if path == "." || path == "" || path == string(filepath.Separator) || path == "/media" || !filepath.IsAbs(path) || seen[path] {
			continue
		}
		seen[path] = true
		output = append(output, path)
	}
	sort.Strings(output)
	return output
}

func validateConfiguredMediaRoots(paths []string) error {
	for _, path := range paths {
		path = filepath.Clean(strings.TrimSpace(path))
		if path == string(filepath.Separator) || path == "/media" {
			return errors.New("不能扫描根目录或 /media；请选择 /media 下需要扫描的具体文件夹")
		}
	}
	return nil
}

func isVideoFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mkv", ".mp4", ".avi", ".mov", ".m4v", ".ts", ".m2ts", ".wmv", ".flv", ".webm", ".iso",
		".rmvb", ".rm", ".mpg", ".mpeg":
		return true
	default:
		return false
	}
}

func hasChineseSubtitle(videoPath string) bool {
	directory := filepath.Dir(videoPath)
	entries, err := os.ReadDir(directory)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !isSubtitleFile(name) {
			continue
		}
		if !subtitleMatchesVideo(filepath.Base(videoPath), name) {
			continue
		}
		path := filepath.Join(directory, name)
		info, infoErr := entry.Info()
		if infoErr == nil && inspectSubtitle(path, info).Chinese {
			return true
		}
	}
	return false
}

func hasChineseEmbeddedStream(streams []model.EmbeddedSubtitleStream) bool {
	for _, stream := range streams {
		if stream.Chinese {
			return true
		}
	}
	return false
}

func subtitlePathForVideo(videoPath, languageTag, downloadedName string) string {
	ext := strings.ToLower(filepath.Ext(downloadedName))
	if ext == "" || len(ext) > 5 {
		ext = ".srt"
	}
	stem := strings.TrimSuffix(videoPath, filepath.Ext(videoPath))
	return stem + "." + languageTag + ext
}

func atomicWrite(path string, content []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".subtitlehub-*")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if _, err := temporary.Write(content); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Chmod(mode); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryPath, path)
}

func atomicWriteExclusive(path string, content []byte, mode fs.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(dir, ".subtitlehub-exclusive-*")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if _, err := temporary.Write(content); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Chmod(mode); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	// A hard link publishes the already-complete inode atomically and fails
	// with EEXIST instead of replacing a file created by another process.
	return os.Link(temporaryPath, path)
}

func uniquePath(directory, name string) string {
	name = subtitle.SafeName(name)
	path := filepath.Join(directory, name)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return path
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for index := 2; index < 10000; index++ {
		candidate := filepath.Join(directory, base+"-"+strconv.Itoa(index)+ext)
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
	}
	return filepath.Join(directory, base+"-"+randomHex(4)+ext)
}

func randomHex(bytesCount int) string {
	value := make([]byte, bytesCount)
	if _, err := rand.Read(value); err != nil {
		stamp := sha256.Sum256([]byte(fmt.Sprintf("%d", time.Now().UnixNano())))
		return hex.EncodeToString(stamp[:bytesCount])
	}
	return hex.EncodeToString(value)
}

func CloneJSON[T any](value T) T {
	payload, _ := json.Marshal(value)
	var output T
	_ = json.Unmarshal(payload, &output)
	return output
}

// cloneState preserves initialized public collections and internal maps that
// JSON omitempty would otherwise turn into nil when cloning an empty state.
func cloneState(state model.State) model.State {
	return migrateState(CloneJSON(state))
}
