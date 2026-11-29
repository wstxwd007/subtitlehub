package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

// Version 6 replaces per-M2TS disc entries with stable BDMV logical movies.
// Version 5 snapshots are rebuilt without invalidating physical video caches.
const mediaIndexVersion = 6

// Include this in every media signature. Bump it whenever identity, logical
// directory or series derivation changes; unchanged files will then be
// reclassified instead of reusing a structurally stale MediaItem.
const mediaIdentityVersion = 3

// MediaRefreshStatus is intentionally small so the web UI can poll progress
// without repeatedly transferring the complete media catalogue.
type MediaRefreshStatus struct {
	Running    bool      `json:"running"`
	Full       bool      `json:"full"`
	Phase      string    `json:"phase"`
	Discovered int       `json:"discovered"`
	Processed  int       `json:"processed"`
	Added      int       `json:"added"`
	Updated    int       `json:"updated"`
	Reused     int       `json:"reused"`
	Removed    int       `json:"removed"`
	Error      string    `json:"error,omitempty"`
	StartedAt  time.Time `json:"started_at,omitempty"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
}

type mediaIndexSnapshot struct {
	Version             int               `json:"version"`
	SettingsFingerprint string            `json:"settings_fingerprint"`
	Signatures          map[string]string `json:"signatures"`
	Library             MediaLibrary      `json:"library"`
	Stale               bool              `json:"-"`
}

type mediaSidecarCandidate struct {
	path string
	info fs.FileInfo
}

type mediaScanStats struct {
	Roots                int
	FilesSeen            int
	FFprobeRun           int
	FFprobeReused        int
	ProbeInvalidated     int
	MovieHashInvalidated int
}

func (a *App) mediaIndexPath() string {
	return filepath.Join(a.dataDir, "cache", "media-index.json")
}

func (a *App) loadMediaIndex() {
	content, err := os.ReadFile(a.mediaIndexPath())
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			a.logInvalidMediaIndex("read_failed", 0, err)
		}
		return
	}
	var snapshot mediaIndexSnapshot
	if err := json.Unmarshal(content, &snapshot); err != nil {
		a.logInvalidMediaIndex("invalid_json", 0, err)
		return
	}
	if snapshot.Version != mediaIndexVersion {
		a.logInvalidMediaIndex("unsupported_version", snapshot.Version, nil)
		return
	}
	if reason := invalidMediaIndexReason(snapshot); reason != "" {
		a.logInvalidMediaIndex(reason, snapshot.Version, nil)
		return
	}
	snapshot.Library.Items = nonNilMediaItems(snapshot.Library.Items)
	snapshot.Library.Roots = nonNilMediaRoots(snapshot.Library.Roots)
	// Counter semantics can evolve independently from the cached item format.
	// Recount on load so an upgrade never exposes stale aggregate values.
	recountMediaLibrary(&snapshot.Library)
	snapshot.Library.IndexReady = true
	snapshot.Stale = snapshot.SettingsFingerprint != a.mediaSettingsFingerprint()
	a.mediaMu.Lock()
	a.mediaIndex = snapshot
	a.mediaMu.Unlock()
	a.logger.Info("MEDIA_INDEX_LOAD", "index_version", snapshot.Version, "source", a.mediaIndexPath(),
		"items", len(snapshot.Library.Items), "signatures", len(snapshot.Signatures), "stale", snapshot.Stale)
}

func invalidMediaIndexReason(snapshot mediaIndexSnapshot) string {
	if strings.TrimSpace(snapshot.SettingsFingerprint) == "" {
		return "missing_settings_fingerprint"
	}
	if snapshot.Signatures == nil {
		return "missing_signatures"
	}
	if snapshot.Library.Items == nil {
		return "missing_items"
	}
	if snapshot.Library.Roots == nil {
		return "missing_roots"
	}
	items := make(map[string]bool, len(snapshot.Library.Items))
	for _, item := range snapshot.Library.Items {
		path := filepath.Clean(strings.TrimSpace(item.Path))
		if path == "." || path == "" {
			return "invalid_item_path"
		}
		if snapshot.Signatures[path] == "" {
			return "missing_item_signature"
		}
		if items[path] {
			return "duplicate_item_path"
		}
		if item.ContainerKind == blurayKind {
			if !filepath.IsAbs(item.DiscPath) || !pathWithinRoot(item.Root, item.DiscPath) || !pathWithinRoot(item.DiscPath, item.Path) || !pathWithinRoot(item.Root, item.DirectoryPath) || item.MediaID != stableMediaEntityID("movie", item.DiscPath) {
				return "invalid_disc_identity"
			}
			if item.MovieHashEligible || len(item.ClipPaths) > 1024 || len(item.PlaylistCandidates) > 512 {
				return "invalid_disc_metadata"
			}
			for _, clip := range item.ClipPaths {
				if !pathWithinRoot(item.DiscPath, clip) || !strings.EqualFold(filepath.Ext(clip), ".m2ts") {
					return "invalid_disc_clip"
				}
			}
			switch item.PlaylistSelectionStatus {
			case "selected":
				if len(item.ClipPaths) == 0 || item.ClipPaths[0] != item.Path || item.SelectedPlaylistID == "" || item.SelectionSignature == "" || !pathWithinRoot(item.DiscPath, item.PlaylistPath) {
					return "invalid_disc_selection"
				}
			case "ambiguous", "unavailable":
			default:
				return "invalid_disc_status"
			}
		}
		items[path] = true
	}
	for path, signature := range snapshot.Signatures {
		if strings.TrimSpace(path) == "" || strings.TrimSpace(signature) == "" || !items[filepath.Clean(path)] {
			return "orphan_signature"
		}
	}
	return ""
}

func (a *App) logInvalidMediaIndex(reason string, storedVersion int, err error) {
	attributes := []any{
		"path", a.mediaIndexPath(), "reason", reason, "index_version", storedVersion,
		"expected_version", mediaIndexVersion, "action", "rebuild",
	}
	if err != nil {
		attributes = append(attributes, "error", err)
	}
	a.logger.Warn("MEDIA_INDEX_INVALID", attributes...)
}

// publishMediaIndexSnapshot makes a completed index visible only after its
// durable cache has been written successfully.
func (a *App) publishMediaIndexSnapshot(snapshot mediaIndexSnapshot) error {
	if err := a.saveMediaIndex(snapshot); err != nil {
		return err
	}
	a.mediaMu.Lock()
	a.mediaIndex = snapshot
	a.mediaMu.Unlock()
	return nil
}

func (a *App) saveMediaIndex(snapshot mediaIndexSnapshot) error {
	snapshot.Version = mediaIndexVersion
	snapshot.Stale = false
	snapshot.Library.Items = nonNilMediaItems(snapshot.Library.Items)
	snapshot.Library.Roots = nonNilMediaRoots(snapshot.Library.Roots)
	snapshot.Library.Refreshing = false
	snapshot.Library.Refresh = MediaRefreshStatus{}
	snapshot.Library.IndexReady = true
	snapshot.Library.IndexStale = false
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("编码媒体索引失败：%w", err)
	}
	if err := atomicWrite(a.mediaIndexPath(), payload, 0o644); err != nil {
		return fmt.Errorf("保存媒体索引失败：%w", err)
	}
	return nil
}

func (a *App) mediaSettingsFingerprint() string {
	a.mu.RLock()
	settings := cloneSettings(a.state.Settings)
	a.mu.RUnlock()
	return mediaSettingsFingerprintFor(settings)
}

func mediaSettingsFingerprintFor(settings model.Settings) string {
	payload, _ := json.Marshal(struct {
		IdentityVersion  int      `json:"identity_version"`
		Roots            []string `json:"roots"`
		Manual           []string `json:"manual"`
		AutoChinese      bool     `json:"auto_chinese"`
		AutoSeries       bool     `json:"auto_series"`
		DetectEmbedded   bool     `json:"detect_embedded"`
		SkipEmbedded     bool     `json:"skip_embedded"`
		SubtitleLanguage string   `json:"subtitle_language"`
	}{
		IdentityVersion: mediaIdentityVersion,
		Roots:           effectiveMediaRoots(settings.MediaRoots), Manual: settings.ManualOnlyDirectories,
		AutoChinese: settings.AutoDownloadChinese, AutoSeries: settings.AutoDownloadSeries,
		DetectEmbedded: settings.DetectEmbeddedSubtitles, SkipEmbedded: settings.SkipEmbeddedChinese,
		SubtitleLanguage: settings.SubtitleLanguageTag,
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func effectiveMediaRoots(roots []string) []string {
	candidates := make([]string, 0, len(roots))
	seen := make(map[string]bool, len(roots))
	for _, root := range roots {
		root = filepath.Clean(strings.TrimSpace(root))
		if root == "." || root == "" || seen[root] {
			continue
		}
		seen[root] = true
		candidates = append(candidates, root)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if len(candidates[i]) != len(candidates[j]) {
			return len(candidates[i]) < len(candidates[j])
		}
		return candidates[i] < candidates[j]
	})
	effective := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		covered := false
		for _, parent := range effective {
			if pathWithinRoot(parent, candidate) {
				covered = true
				break
			}
		}
		if !covered {
			effective = append(effective, candidate)
		}
	}
	sort.Strings(effective)
	return effective
}

func (a *App) InvalidateMediaIndex() {
	a.mediaMu.Lock()
	a.mediaIndex.Stale = true
	a.mediaMu.Unlock()
}

// CachedMediaLibrary never touches the mounted media tree. It returns the last
// completed index immediately and starts a background refresh when no index is
// available yet.
func (a *App) CachedMediaLibrary() MediaLibrary {
	a.mediaMu.RLock()
	library := cloneMediaLibrary(a.mediaIndex.Library)
	ready := a.mediaIndex.Version == mediaIndexVersion && library.IndexReady
	stale := a.mediaIndex.Stale
	status := a.mediaRefresh
	a.mediaMu.RUnlock()
	if !ready && !status.Running && !a.closing.Load() {
		status = a.StartMediaRefresh(false)
	}
	library.IndexReady = ready
	library.IndexStale = stale
	library.Refreshing = status.Running
	library.Refresh = status
	return library
}

func (a *App) MediaRefreshStatus() MediaRefreshStatus {
	a.mediaMu.RLock()
	defer a.mediaMu.RUnlock()
	return a.mediaRefresh
}

func (a *App) mediaIndexSignatures() map[string]string {
	a.mediaMu.RLock()
	defer a.mediaMu.RUnlock()
	output := make(map[string]string, len(a.mediaIndex.Signatures))
	for path, signature := range a.mediaIndex.Signatures {
		output[path] = signature
	}
	return output
}

// patchMediaIndexSubtitle makes a successful manual download/upload visible
// immediately. The following background refresh then recalculates the durable
// signature without making the browser wait for a NAS-wide directory walk.
func (a *App) patchMediaIndexSubtitle(videoPath, subtitlePath string) {
	info, err := os.Stat(subtitlePath)
	if err != nil {
		return
	}
	subtitleInfo := inspectSubtitle(subtitlePath, info)
	a.mediaMu.Lock()
	changed := false
	for index := range a.mediaIndex.Library.Items {
		item := &a.mediaIndex.Library.Items[index]
		if filepath.Clean(item.Path) != filepath.Clean(videoPath) {
			continue
		}
		item.Subtitles = append(make([]MediaSubtitleInfo, 0, len(item.Subtitles)), item.Subtitles...)
		replaced := false
		for subtitleIndex := range item.Subtitles {
			if filepath.Clean(item.Subtitles[subtitleIndex].Path) == filepath.Clean(subtitlePath) {
				item.Subtitles[subtitleIndex] = subtitleInfo
				replaced = true
				break
			}
		}
		if !replaced {
			item.Subtitles = append(item.Subtitles, subtitleInfo)
		}
		sort.SliceStable(item.Subtitles, func(i, j int) bool {
			if item.Subtitles[i].Chinese != item.Subtitles[j].Chinese {
				return item.Subtitles[i].Chinese
			}
			return strings.ToLower(item.Subtitles[i].Name) < strings.ToLower(item.Subtitles[j].Name)
		})
		item.HasSubtitle = len(item.Subtitles) > 0
		item.HasChineseSubtitle = false
		for _, subtitle := range item.Subtitles {
			item.HasChineseSubtitle = item.HasChineseSubtitle || subtitle.Chinese
		}
		changed = true
		break
	}
	if changed {
		recountMediaLibrary(&a.mediaIndex.Library)
		a.mediaIndex.Stale = true
	}
	a.mediaMu.Unlock()
}

// patchMediaIndexSubtitlesRemoved keeps subtitle management immediately
// consistent with the media library. A background incremental refresh then
// persists the updated sidecar signature without making the UI wait.
func (a *App) patchMediaIndexSubtitlesRemoved(videoPath string, removedPaths []string) {
	removed := make(map[string]struct{}, len(removedPaths))
	for _, path := range removedPaths {
		removed[filepath.Clean(path)] = struct{}{}
	}
	a.mediaMu.Lock()
	changed := false
	for index := range a.mediaIndex.Library.Items {
		item := &a.mediaIndex.Library.Items[index]
		if filepath.Clean(item.Path) != filepath.Clean(videoPath) {
			continue
		}
		kept := make([]MediaSubtitleInfo, 0, len(item.Subtitles))
		for _, subtitle := range item.Subtitles {
			if _, deleted := removed[filepath.Clean(subtitle.Path)]; !deleted {
				kept = append(kept, subtitle)
			}
		}
		if len(kept) == len(item.Subtitles) {
			break
		}
		item.Subtitles = kept
		item.HasSubtitle = len(kept) > 0
		item.HasChineseSubtitle = false
		for _, subtitle := range kept {
			item.HasChineseSubtitle = item.HasChineseSubtitle || subtitle.Chinese
		}
		changed = true
		break
	}
	if changed {
		recountMediaLibrary(&a.mediaIndex.Library)
		a.mediaIndex.Stale = true
	}
	a.mediaMu.Unlock()
}

func (a *App) patchMediaIndexIgnored(videoPath, seriesKey string, ignored bool) {
	a.mediaMu.Lock()
	changed := false
	for index := range a.mediaIndex.Library.Items {
		item := &a.mediaIndex.Library.Items[index]
		matches := filepath.Clean(item.Path) == filepath.Clean(videoPath)
		if seriesKey != "" {
			matches = item.SeriesKey == seriesKey
		}
		if !matches {
			continue
		}
		item.Ignored = ignored
		if seriesKey != "" {
			item.IgnoreScope = "series"
		} else {
			item.IgnoreScope = "video"
		}
		if !ignored {
			item.IgnoreScope = ""
		}
		changed = true
	}
	if changed {
		recountMediaLibrary(&a.mediaIndex.Library)
		a.mediaIndex.Stale = true
	}
	a.mediaMu.Unlock()
}

func (a *App) StartMediaRefresh(full bool) MediaRefreshStatus {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	return a.startMediaRefreshLocked(full)
}

// startMediaRefreshLocked requires lifecycleMu. Requests received while a
// refresh is running are coalesced into one follow-up refresh; a full request
// upgrades that follow-up instead of being silently discarded.
func (a *App) startMediaRefreshLocked(full bool) MediaRefreshStatus {
	if a.closing.Load() {
		return MediaRefreshStatus{Phase: "error", Error: "服务正在关闭"}
	}
	if !a.mediaRefreshing.CompareAndSwap(false, true) {
		a.mediaRefreshPending.Store(true)
		if full {
			a.mediaRefreshFullPending.Store(true)
		}
		return a.MediaRefreshStatus()
	}
	status := MediaRefreshStatus{Running: true, Full: full, Phase: "inventory", StartedAt: time.Now()}
	a.mediaMu.Lock()
	a.mediaRefresh = status
	a.mediaMu.Unlock()
	a.mu.RLock()
	ctx := a.runCtx
	a.mu.RUnlock()
	if ctx == nil {
		ctx = context.Background()
	}
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		_, err := a.refreshMediaIndexSync(ctx, full)
		a.mediaMu.Lock()
		finished := a.mediaRefresh
		finished.Running = false
		finished.FinishedAt = time.Now()
		if err != nil {
			finished.Phase = "error"
			finished.Error = friendlyMediaIndexError(err)
		} else {
			finished.Phase = "complete"
			finished.Error = ""
		}
		a.mediaRefresh = finished
		a.mediaMu.Unlock()

		a.lifecycleMu.Lock()
		a.mediaRefreshing.Store(false)
		if a.mediaRefreshPending.Swap(false) && !a.closing.Load() {
			nextFull := a.mediaRefreshFullPending.Swap(false)
			a.InvalidateMediaIndex()
			a.startMediaRefreshLocked(nextFull)
		} else {
			a.mediaRefreshFullPending.Store(false)
		}
		a.lifecycleMu.Unlock()
	}()
	return status
}

func (a *App) refreshMediaIndexSync(ctx context.Context, full bool) (MediaLibrary, error) {
	startedAt := time.Now()
	a.mediaBuildMu.Lock()
	defer a.mediaBuildMu.Unlock()
	a.mediaMu.RLock()
	previous := cloneMediaIndexSnapshot(a.mediaIndex)
	a.mediaMu.RUnlock()
	hadCompatibleIndex := previous.Version == mediaIndexVersion
	snapshot, probeCacheChanged, stats, err := a.buildMediaIndex(ctx, previous, full)
	if err != nil {
		return MediaLibrary{}, err
	}
	if probeCacheChanged {
		a.mu.Lock()
		_ = a.persistForContextLocked(ctx)
		a.mu.Unlock()
	}
	a.pruneMediaStateForContext(ctx, snapshot.Signatures, snapshot.Library.Items)
	snapshot.Library.IndexReady = true
	// Persist the completed snapshot before publishing it to readers. If the
	// cache write fails, keep serving the previous in-memory snapshot rather
	// than exposing an index that cannot survive a restart.
	if err := a.publishMediaIndexSnapshot(snapshot); err != nil {
		return snapshot.Library, err
	}
	mode := "incremental"
	if full || !hadCompatibleIndex {
		mode = "rebuild"
	}
	added, updated, reused, removed := mediaIndexChangeSummary(previous.Signatures, snapshot.Signatures)
	a.logger.Info("MEDIA_SCAN_RESULT", "mode", mode, "index_version", mediaIndexVersion,
		"discovered", len(snapshot.Signatures), "added", added, "updated", updated,
		"reused", reused, "removed", removed, "items", len(snapshot.Library.Items),
		"duration_ms", time.Since(startedAt).Milliseconds())
	a.logger.Info("MEDIA_SCAN_PERF", "roots", stats.Roots,
		"files_seen", stats.FilesSeen, "videos", len(snapshot.Signatures),
		"ffprobe_run", stats.FFprobeRun, "ffprobe_reused", stats.FFprobeReused,
		"ffprobe_invalidated", stats.ProbeInvalidated,
		"moviehash_invalidated", stats.MovieHashInvalidated,
		"duration_ms", time.Since(startedAt).Milliseconds())
	return snapshot.Library, nil
}

func mediaIndexChangeSummary(previous, current map[string]string) (added, updated, reused, removed int) {
	for path, signature := range current {
		oldSignature, existed := previous[path]
		switch {
		case !existed:
			added++
		case oldSignature == signature:
			reused++
		default:
			updated++
		}
	}
	for path := range previous {
		if _, exists := current[path]; !exists {
			removed++
		}
	}
	return
}

// The private context key permits deterministic filesystem failures in tests
// without a process-global hook or changes to production walking behavior.
type mediaIndexWalkDirTestKey struct{}

func walkMediaIndexRoot(ctx context.Context, root string, fn fs.WalkDirFunc) error {
	if walk, ok := ctx.Value(mediaIndexWalkDirTestKey{}).(func(string, fs.WalkDirFunc) error); ok {
		return walk(root, fn)
	}
	return filepath.WalkDir(root, fn)
}

func (a *App) buildMediaIndex(ctx context.Context, previous mediaIndexSnapshot, full bool) (mediaIndexSnapshot, bool, mediaScanStats, error) {
	a.mu.RLock()
	settings := cloneSettings(a.state.Settings)
	ignoredRules := append([]model.IgnoredMediaRule(nil), a.state.IgnoredMedia...)
	a.mu.RUnlock()
	fingerprint := a.mediaSettingsFingerprint()
	previousItems := make(map[string]MediaItem, len(previous.Library.Items))
	reusableItems := make(map[string]MediaItem, len(previous.Library.Items))
	for _, item := range previous.Library.Items {
		previousItems[item.Path] = item
	}
	if previous.SettingsFingerprint == fingerprint && !full {
		for _, item := range previous.Library.Items {
			reusableItems[item.Path] = item
		}
	}

	library := MediaLibrary{
		Roots: make([]MediaRootStatus, 0, len(settings.MediaRoots)), Items: make([]MediaItem, 0),
		ScannedAt: time.Now(), EmbeddedDetectionEnabled: settings.DetectEmbeddedSubtitles,
		IndexReady: true,
	}
	videos := make([]mediaVideoCandidate, 0)
	subtitlesByDirectory := make(map[string][]mediaSidecarCandidate)
	artworkByPath := make(map[string]string)
	directorySidecars := make(map[string][]string)
	seenVideos := make(map[string]bool)
	seenSidecars := make(map[string]bool)
	unavailableRoots := make(map[string]bool)
	unavailableDiscItems := make(map[string]bool)
	unavailableSubtrees := make(map[string][]string)
	effectiveRoots := effectiveMediaRoots(settings.MediaRoots)
	effectiveRootSet := make(map[string]bool, len(effectiveRoots))
	for _, root := range effectiveRoots {
		effectiveRootSet[filepath.Clean(root)] = true
	}
	walkedRoots := make(map[string]bool, len(effectiveRoots))
	stats := mediaScanStats{Roots: len(effectiveRoots)}

	for _, root := range settings.MediaRoots {
		status := MediaRootStatus{Path: root}
		info, err := os.Stat(root)
		if err != nil {
			status.Error = err.Error()
			unavailableRoots[filepath.Clean(root)] = true
			library.Roots = append(library.Roots, status)
			continue
		}
		if !info.IsDir() {
			status.Error = "不是目录"
			unavailableRoots[filepath.Clean(root)] = true
			library.Roots = append(library.Roots, status)
			continue
		}
		status.Available = true
		cleanRoot := filepath.Clean(root)
		if !effectiveRootSet[cleanRoot] || walkedRoots[cleanRoot] {
			library.Roots = append(library.Roots, status)
			continue
		}
		walkedRoots[cleanRoot] = true
		walkErr := walkMediaIndexRoot(ctx, root, func(path string, entry fs.DirEntry, walkErr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if walkErr != nil {
				if status.Error == "" {
					status.Error = walkErr.Error()
				}
				if filepath.Clean(path) == cleanRoot {
					unavailableRoots[cleanRoot] = true
					status.Available = false
				} else if !errors.Is(walkErr, fs.ErrNotExist) {
					// A readable root may contain a temporarily unreadable
					// directory. Preserve only that still-physical subtree;
					// removed directories and symlinks are not retention roots.
					if info, err := physicalWithin(root, path); err == nil && info.IsDir() {
						subtree := filepath.Clean(path)
						unavailableSubtrees[cleanRoot] = append(unavailableSubtrees[cleanRoot], subtree)
						reason := "read_failed"
						if errors.Is(walkErr, fs.ErrPermission) {
							reason = "permission_denied"
						}
						a.logger.Warn("MEDIA_SCAN_SUBTREE_UNAVAILABLE",
							"root_path_id", stableMediaEntityID("root", cleanRoot),
							"subtree_path_id", stableMediaEntityID("subtree", subtree),
							"reason", reason)
					}
				}
				return nil
			}
			if entry.IsDir() {
				if strings.EqualFold(entry.Name(), "BDMV") {
					var old MediaItem
					for _, prior := range previousItems {
						if prior.ContainerKind == blurayKind && prior.DiscPath == path {
							old = prior
							break
						}
					}
					disc, discErr := discoverBluray(ctx, root, path, old)
					if discErr != nil {
						if ctx.Err() != nil {
							return ctx.Err()
						}
						a.logger.Warn("BLURAY_DISC_INVALID", "disc_path_id", stableMediaEntityID("disc", path), "reason", "structure_unavailable")
						if old.Path != "" && filepath.Clean(old.Root) == cleanRoot {
							// Keep only this disc's snapshot, and only while the
							// disc directory itself still exists inside the root.
							if info, err := physicalWithin(root, path); err == nil && info.IsDir() {
								unavailableDiscItems[old.Path] = true
								return filepath.SkipDir
							}
						}
						if disc != nil {
							disc.status = "unavailable"
							disc.diagnostic = "原盘结构不可用"
						}
					}
					if disc != nil && disc.anchor != "" && len(videos) < maxMediaLibraryItems {
						if info, e := physicalWithin(root, disc.anchor); e == nil {
							rel, _ := filepath.Rel(root, disc.anchor)
							videos = append(videos, mediaVideoCandidate{path: disc.anchor, root: root, relativePath: rel, info: info, disc: disc})
							seenVideos[disc.anchor] = true
							if old.Path == "" {
								a.logger.Info("BLURAY_DISC_DISCOVERED", "disc_path_id", stableMediaEntityID("disc", path), "status", disc.status, "playlist_count", disc.playlistCount, "parsed_count", disc.parsedCount, "missing_references", disc.missingReferences, "reason", disc.invalidReason)
							}
						}
					} else if len(videos) >= maxMediaLibraryItems {
						library.Truncated = true
					} else {
						a.logger.Warn("BLURAY_DISC_INVALID", "disc_path_id", stableMediaEntityID("disc", path), "reason", "no_verified_stream", "playlist_count", disc.playlistCount, "parsed_count", disc.parsedCount, "missing_references", disc.missingReferences)
					}
					// Never fall back to treating a broken disc as dozens of films.
					return filepath.SkipDir
				}
				if path != root && shouldSkipMediaDirectory(entry.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			stats.FilesSeen++
			if entry.Type()&os.ModeSymlink != 0 {
				return nil
			}
			cleanPath := filepath.Clean(path)
			fileInfo, infoErr := entry.Info()
			if infoErr != nil {
				return nil
			}
			if isVideoFile(cleanPath) {
				if seenVideos[cleanPath] {
					return nil
				}
				seenVideos[cleanPath] = true
				if len(videos) >= maxMediaLibraryItems {
					library.Truncated = true
					return nil
				}
				relativePath, relErr := filepath.Rel(root, cleanPath)
				if relErr != nil {
					relativePath = entry.Name()
				}
				videos = append(videos, mediaVideoCandidate{path: cleanPath, root: root, relativePath: relativePath, info: fileInfo})
				return nil
			}
			if !isMediaIndexSidecar(cleanPath) || seenSidecars[cleanPath] {
				return nil
			}
			seenSidecars[cleanPath] = true
			directory := filepath.Dir(cleanPath)
			directorySidecars[directory] = append(directorySidecars[directory], fileStatSignature(cleanPath, fileInfo))
			if isSubtitleFile(cleanPath) {
				subtitlesByDirectory[directory] = append(subtitlesByDirectory[directory], mediaSidecarCandidate{path: cleanPath, info: fileInfo})
			}
			if isMediaImageFile(cleanPath) {
				artworkByPath[strings.ToLower(cleanPath)] = cleanPath
			}
			return nil
		})
		if walkErr != nil {
			if errors.Is(walkErr, context.Canceled) || errors.Is(walkErr, context.DeadlineExceeded) {
				return mediaIndexSnapshot{}, false, stats, walkErr
			}
			status.Error = walkErr.Error()
		}
		library.Roots = append(library.Roots, status)
	}

	for directory := range directorySidecars {
		sort.Strings(directorySidecars[directory])
	}
	currentSignatures := make(map[string]string, len(videos))
	for index := range videos {
		videos[index].signature = mediaVideoSignature(videos[index], fingerprint, directorySidecars)
		if videos[index].disc != nil {
			d := videos[index].disc
			// Include direct BDMV sidecars, which traversal intentionally skips.
			entries, _ := boundedDir(d.root, d.path, 4096)
			parts := []string{videos[index].signature, d.signature, d.status, d.diagnostic}
			for _, e := range entries {
				p := filepath.Join(d.path, e.Name())
				if isMediaIndexSidecar(p) {
					if info, err := physicalWithin(d.root, p); err == nil && info.Mode().IsRegular() {
						parts = append(parts, fileStatSignature(p, info))
					}
				}
			}
			videos[index].signature = discDigest(parts...)
		}
		currentSignatures[videos[index].path] = videos[index].signature
	}
	preservedItems := make([]MediaItem, 0)
	for path, item := range previousItems {
		preserve := unavailableRoots[filepath.Clean(item.Root)] || unavailableDiscItems[path]
		for _, subtree := range unavailableSubtrees[filepath.Clean(item.Root)] {
			if pathWithinRoot(subtree, path) {
				preserve = true
				break
			}
		}
		if !preserve {
			continue
		}
		if _, discovered := currentSignatures[path]; discovered {
			continue
		}
		signature := previous.Signatures[path]
		if signature == "" {
			continue
		}
		item = cloneMediaItem(item)
		identity := mediaIdentityFromItem(item)
		policy := mediaPolicyFor(settings, item.Path, identity)
		item.Category = policy.category
		item.ManualOnly = policy.manualOnly
		ignorePath := item.Path
		if item.ContainerKind == blurayKind {
			ignorePath = item.DiscPath
		}
		item.Ignored, item.IgnoreScope = mediaIgnoredByRules(ignorePath, item.SeriesKey, ignoredRules)
		preservedItems = append(preservedItems, item)
		currentSignatures[path] = signature
	}
	removed := 0
	for path := range previous.Signatures {
		if _, exists := currentSignatures[path]; !exists {
			removed++
		}
	}
	totalItems := len(videos) + len(preservedItems)
	a.setMediaRefreshProgress("metadata", totalItems, 0, 0, 0, 0, removed)

	readNFOCached := newCachedNFOReader()
	findArtworkCached := newCachedArtworkReader(artworkByPath)
	probeCacheChanged := false
	activeVideosByRoot := make(map[string]int)
	added, updated, reused := 0, 0, 0
	for index, video := range videos {
		if err := ctx.Err(); err != nil {
			return mediaIndexSnapshot{}, probeCacheChanged, stats, err
		}
		if video.disc != nil {
			d := video.disc
			item, exists := reusableItems[video.path]
			if exists && previous.Signatures[video.path] == video.signature && a.discProbeReusable(item, d, settings) {
				item = cloneMediaItem(item)
				reused++
			} else {
				var changed bool
				var err error
				item, changed, err = a.blurayMediaItem(ctx, d, settings, ignoredRules, &stats)
				if err != nil {
					if ctx.Err() != nil {
						return mediaIndexSnapshot{}, probeCacheChanged, stats, ctx.Err()
					}
					// One disappearing/unreadable disc must not abort siblings.
					a.logger.Warn("BLURAY_DISC_INVALID", "disc_path_id", stableMediaEntityID("disc", d.path), "reason", "metadata_unavailable")
					d.selected = nil
					d.status = "unavailable"
					d.diagnostic = "原盘片段暂不可用，请刷新后重试"
					var retryErr error
					item, changed, retryErr = a.blurayMediaItem(ctx, d, settings, ignoredRules, &stats)
					if retryErr != nil {
						delete(currentSignatures, video.path)
						continue
					}
				}
				a.logger.Info("BLURAY_PLAYLIST_PARSE", "disc_path_id", item.ID, "playlist_count", d.playlistCount, "parsed_count", d.parsedCount, "missing_references", d.missingReferences, "reason", d.invalidReason)
				probeCacheChanged = probeCacheChanged || changed
				if _, ok := previousItems[video.path]; ok {
					updated++
				} else {
					added++
				}
			}
			item.Ignored, item.IgnoreScope = mediaIgnoredByRules(d.path, "", ignoredRules)
			appendMediaLibraryItem(&library, item, activeVideosByRoot)
			event := "BLURAY_MAIN_FEATURE_SELECTED"
			if d.status == "ambiguous" {
				event = "BLURAY_MAIN_FEATURE_AMBIGUOUS"
			} else if d.status == "unavailable" {
				event = "BLURAY_DISC_INVALID"
			}
			if !exists || previous.Signatures[video.path] != video.signature {
				a.logger.Info(event, "disc_path_id", item.ID, "playlist_id", item.SelectedPlaylistID, "clip_count", len(item.ClipPaths), "duration_seconds", item.DurationSeconds, "status", d.status, "playlist_count", d.playlistCount, "parsed_count", d.parsedCount, "missing_references", d.missingReferences, "reason", d.invalidReason)
			}
			a.setMediaRefreshProgress("metadata", totalItems, index+1, added, updated, reused, removed)
			continue
		}
		item, existed := reusableItems[video.path]
		if existed && previous.Signatures[video.path] == video.signature {
			item = cloneMediaItem(item)
			reused++
		} else {
			identity := mediaIdentityWithNFOReader(video.root, video.path, video.info.Name(), readNFOCached)
			posterPath, backdropPath := localArtworkForVideo(video.path, identity, findArtworkCached)
			item = MediaItem{
				ID:            stableMediaEntityID("video", video.path),
				ContainerKind: "file", MovieHashEligible: true,
				Path: video.path, Root: video.root, RelativePath: video.relativePath,
				Directory: identity.directory, DirectoryPath: identity.directoryPath,
				Kind: identity.kind, SeriesKey: identity.seriesKey, SeriesTitle: identity.seriesTitle,
				Name: video.info.Name(), Title: identity.title, OriginalTitle: identity.originalTitle, Year: identity.year,
				Season: identity.season, Episode: identity.episode, Resolution: identity.resolution,
				Source: identity.source, SizeBytes: video.info.Size(), ModifiedAt: video.info.ModTime(),
				Subtitles: make([]MediaSubtitleInfo, 0), IMDBID: identity.imdbID, TMDBID: identity.tmdbID,
				MetadataSource: identity.metadataSource, Overview: identity.overview, Tagline: identity.tagline,
				Genres: append([]string(nil), identity.genres...), Rating: identity.rating, Runtime: identity.runtime,
				Premiered: identity.premiered, EpisodeTitle: identity.episodeTitle,
				EpisodeOverview: identity.episodeOverview, PosterPath: posterPath, BackdropPath: backdropPath,
			}
			if identity.kind == "episode" {
				item.MediaID = stableMediaEntityID("series", identity.seriesKey)
			} else {
				item.MediaID = stableMediaEntityID("movie", video.path)
			}
			policy := mediaPolicyFor(settings, video.path, identity)
			item.Category = policy.category
			item.ManualOnly = policy.manualOnly
			for _, candidate := range subtitleCandidatesForVideo(video.path, identity.directoryPath, subtitlesByDirectory) {
				if !subtitleMatchesVideo(video.info.Name(), filepath.Base(candidate.path)) {
					continue
				}
				subtitleInfo := inspectSubtitle(candidate.path, candidate.info)
				item.Subtitles = append(item.Subtitles, subtitleInfo)
				item.HasChineseSubtitle = item.HasChineseSubtitle || subtitleInfo.Chinese
			}
			sort.SliceStable(item.Subtitles, func(i, j int) bool {
				if item.Subtitles[i].Chinese != item.Subtitles[j].Chinese {
					return item.Subtitles[i].Chinese
				}
				return strings.ToLower(item.Subtitles[i].Name) < strings.ToLower(item.Subtitles[j].Name)
			})
			item.HasSubtitle = len(item.Subtitles) > 0
			item.EmbeddedDetection = "disabled"
			if _, wasPresent := previous.Signatures[video.path]; wasPresent {
				updated++
			} else {
				added++
			}
		}
		item.Ignored, item.IgnoreScope = mediaIgnoredByRules(video.path, item.SeriesKey, ignoredRules)
		if a.invalidateVideoProbeCacheForFile(video.path, video.info.Size(), video.info.ModTime()) {
			probeCacheChanged = true
			stats.ProbeInvalidated++
		}
		if a.invalidateMovieHashCacheForFile(video.path, video.info.Size(), video.info.ModTime()) {
			probeCacheChanged = true
			stats.MovieHashInvalidated++
		}
		if !item.Ignored {
			streams, durationSeconds, changed, cacheHit, probeRun, probeErr := a.videoProbeMetadata(
				ctx, video.path, video.info.Size(), video.info.ModTime(), settings.DetectEmbeddedSubtitles,
			)
			probeCacheChanged = probeCacheChanged || changed
			if cacheHit {
				stats.FFprobeReused++
			} else if probeRun {
				stats.FFprobeRun++
			}
			if probeErr == nil {
				item.DurationSeconds = durationSeconds
			}
			if settings.DetectEmbeddedSubtitles {
				if probeErr != nil {
					item.EmbeddedDetection = "unavailable"
					if library.EmbeddedDetectionError == "" {
						library.EmbeddedDetectionError = probeErr.Error()
					}
				} else {
					item.EmbeddedDetection = "checked"
					item.EmbeddedSubtitles = streams
					item.HasEmbeddedSubtitle = len(streams) > 0
					item.HasEmbeddedChineseSubtitle = hasChineseEmbeddedStream(streams)
				}
			} else {
				item.EmbeddedDetection = "disabled"
				item.EmbeddedSubtitles = make([]model.EmbeddedSubtitleStream, 0)
				item.HasEmbeddedSubtitle = false
				item.HasEmbeddedChineseSubtitle = false
			}
		}
		appendMediaLibraryItem(&library, item, activeVideosByRoot)
		a.setMediaRefreshProgress("metadata", totalItems, index+1, added, updated, reused, removed)
	}
	for index, item := range preservedItems {
		appendMediaLibraryItem(&library, item, activeVideosByRoot)
		reused++
		a.setMediaRefreshProgress("metadata", totalItems, len(videos)+index+1, added, updated, reused, removed)
	}
	for index := range library.Roots {
		library.Roots[index].VideoCount = activeVideosByRoot[library.Roots[index].Path]
	}
	sortMediaItems(library.Items)
	library.Items = nonNilMediaItems(library.Items)
	library.Roots = nonNilMediaRoots(library.Roots)
	a.setMediaRefreshProgress("saving", totalItems, totalItems, added, updated, reused, removed)
	return mediaIndexSnapshot{
		Version: mediaIndexVersion, SettingsFingerprint: fingerprint,
		Signatures: currentSignatures, Library: library,
	}, probeCacheChanged, stats, nil
}

func subtitleCandidatesForVideo(
	videoPath, logicalDirectory string,
	byDirectory map[string][]mediaSidecarCandidate,
) []mediaSidecarCandidate {
	actualDirectory := filepath.Clean(filepath.Dir(videoPath))
	logicalDirectory = filepath.Clean(logicalDirectory)
	directories := []string{actualDirectory}
	if logicalDirectory != actualDirectory {
		directories = append(directories, logicalDirectory)
	}
	seen := make(map[string]struct{})
	output := make([]mediaSidecarCandidate, 0)
	for _, directory := range directories {
		for _, candidate := range byDirectory[directory] {
			cleanPath := filepath.Clean(candidate.path)
			if _, exists := seen[cleanPath]; exists {
				continue
			}
			seen[cleanPath] = struct{}{}
			output = append(output, candidate)
		}
	}
	return output
}

func (a *App) setMediaRefreshProgress(phase string, discovered, processed, added, updated, reused, removed int) {
	if !a.mediaRefreshing.Load() {
		return
	}
	a.mediaMu.Lock()
	a.mediaRefresh.Phase = phase
	a.mediaRefresh.Discovered = discovered
	a.mediaRefresh.Processed = processed
	a.mediaRefresh.Added = added
	a.mediaRefresh.Updated = updated
	a.mediaRefresh.Reused = reused
	a.mediaRefresh.Removed = removed
	a.mediaMu.Unlock()
}

func (a *App) pruneMediaState(signatures map[string]string) {
	a.pruneMediaStateForContext(context.Background(), signatures)
}

func (a *App) pruneMediaStateForContext(ctx context.Context, signatures map[string]string, items ...[]MediaItem) {
	physical := make(map[string]bool, len(signatures))
	for path := range signatures {
		physical[path] = true
	}
	for _, list := range items {
		for _, item := range list {
			for _, clip := range item.ClipPaths {
				physical[clip] = true
			}
		}
	}
	a.mu.Lock()
	changed := false
	for path := range a.state.EmbeddedSubtitleCache {
		if !physical[path] {
			delete(a.state.EmbeddedSubtitleCache, path)
			changed = true
		}
	}
	for path := range a.state.ScanRecords {
		if _, exists := signatures[path]; !exists {
			delete(a.state.ScanRecords, path)
			changed = true
		}
	}
	for path := range a.state.MovieHashCache {
		if !physical[path] {
			delete(a.state.MovieHashCache, path)
			changed = true
		}
	}
	if changed {
		_ = a.persistForContextLocked(ctx)
	}
	a.mu.Unlock()
}

func mediaVideoSignature(video mediaVideoCandidate, settingsFingerprint string, sidecars map[string][]string) string {
	parts := []string{settingsFingerprint, fileStatSignature(video.path, video.info)}
	root := filepath.Clean(video.root)
	for directory := filepath.Dir(video.path); ; directory = filepath.Dir(directory) {
		parts = append(parts, sidecars[directory]...)
		if directory == root || directory == filepath.Dir(directory) || !pathWithinRoot(root, directory) {
			break
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

func fileStatSignature(path string, info fs.FileInfo) string {
	return filepath.Clean(path) + "|" + fmt.Sprint(info.Size()) + "|" + fmt.Sprint(info.ModTime().UnixNano())
}

func stableMediaEntityID(kind, value string) string {
	sum := sha256.Sum256([]byte(kind + "\x00" + filepath.Clean(value)))
	return kind + "_" + hex.EncodeToString(sum[:12])
}

func isMediaIndexSidecar(path string) bool {
	return isSubtitleFile(path) || isMediaImageFile(path) || strings.EqualFold(filepath.Ext(path), ".nfo")
}

func mediaIgnoredByRules(videoPath, seriesKey string, rules []model.IgnoredMediaRule) (bool, string) {
	for _, rule := range rules {
		if rule.Scope == "series" && rule.SeriesKey != "" && rule.SeriesKey == seriesKey {
			return true, "series"
		}
		if rule.Scope == "video" && filepath.Clean(rule.Path) == filepath.Clean(videoPath) {
			return true, "video"
		}
	}
	return false, ""
}

func appendMediaLibraryItem(library *MediaLibrary, item MediaItem, activeVideosByRoot map[string]int) {
	if item.Ignored {
		library.IgnoredVideos++
		library.Items = append(library.Items, item)
		return
	}
	library.TotalVideos++
	activeVideosByRoot[item.Root]++
	if item.HasSubtitle {
		library.WithSubtitle++
	}
	if item.ManualOnly {
		library.ManualOnlyVideos++
	} else if item.ContainerKind != blurayKind || item.PlaylistSelectionStatus == "selected" {
		library.AutoEligibleVideos++
	}
	if item.HasChineseSubtitle {
		library.WithChineseSubtitle++
	}
	if !mediaItemHasChineseCoverage(item) {
		library.MissingChinese++
	}
	if item.HasEmbeddedChineseSubtitle {
		library.WithEmbeddedChinese++
	}
	library.Items = append(library.Items, item)
}

func recountMediaLibrary(library *MediaLibrary) {
	library.TotalVideos = 0
	library.WithSubtitle = 0
	library.WithChineseSubtitle = 0
	library.WithEmbeddedChinese = 0
	library.MissingChinese = 0
	library.ManualOnlyVideos = 0
	library.AutoEligibleVideos = 0
	library.IgnoredVideos = 0
	rootCounts := make(map[string]int)
	for _, item := range library.Items {
		if item.Ignored {
			library.IgnoredVideos++
			continue
		}
		library.TotalVideos++
		rootCounts[item.Root]++
		if item.HasSubtitle {
			library.WithSubtitle++
		}
		if item.HasChineseSubtitle {
			library.WithChineseSubtitle++
		}
		if !mediaItemHasChineseCoverage(item) {
			library.MissingChinese++
		}
		if item.HasEmbeddedChineseSubtitle {
			library.WithEmbeddedChinese++
		}
		if item.ManualOnly {
			library.ManualOnlyVideos++
		} else if item.ContainerKind != blurayKind || item.PlaylistSelectionStatus == "selected" {
			library.AutoEligibleVideos++
		}
	}
	for index := range library.Roots {
		library.Roots[index].VideoCount = rootCounts[library.Roots[index].Path]
	}
}

func mediaItemHasChineseCoverage(item MediaItem) bool {
	return item.HasChineseSubtitle || item.HasEmbeddedChineseSubtitle
}

func sortMediaItems(items []MediaItem) {
	sort.SliceStable(items, func(i, j int) bool {
		left, right := items[i], items[j]
		if !strings.EqualFold(left.DirectoryPath, right.DirectoryPath) {
			return strings.ToLower(left.DirectoryPath) < strings.ToLower(right.DirectoryPath)
		}
		if left.SeriesKey != right.SeriesKey {
			return strings.ToLower(left.SeriesKey) < strings.ToLower(right.SeriesKey)
		}
		if left.ManualOnly != right.ManualOnly {
			return !left.ManualOnly
		}
		if left.Ignored != right.Ignored {
			return !left.Ignored
		}
		leftCovered := mediaItemHasChineseCoverage(left)
		rightCovered := mediaItemHasChineseCoverage(right)
		if leftCovered != rightCovered {
			return !leftCovered
		}
		if left.Season != right.Season {
			return left.Season < right.Season
		}
		if left.Episode != right.Episode {
			return left.Episode < right.Episode
		}
		return strings.ToLower(left.RelativePath) < strings.ToLower(right.RelativePath)
	})
}

func cloneMediaItem(item MediaItem) MediaItem {
	item.ClipPaths = append([]string{}, item.ClipPaths...)
	item.PlaylistCandidates = append([]BlurayPlaylistCandidate{}, item.PlaylistCandidates...)
	// `subtitles` is a required JSON collection. Appending an empty slice to a
	// nil destination turns it back into nil, which encoding/json serializes as
	// null. The browser legitimately treats it as a collection and calls
	// .length/.map(), so preserve [] across incremental index reuse.
	item.Subtitles = append(make([]MediaSubtitleInfo, 0, len(item.Subtitles)), item.Subtitles...)
	item.EmbeddedSubtitles = append([]model.EmbeddedSubtitleStream{}, item.EmbeddedSubtitles...)
	item.Genres = append([]string{}, item.Genres...)
	return item
}

func nonNilMediaItems(items []MediaItem) []MediaItem {
	if items == nil {
		return make([]MediaItem, 0)
	}
	output := make([]MediaItem, len(items))
	for index, item := range items {
		output[index] = cloneMediaItem(item)
	}
	return output
}

func nonNilMediaRoots(roots []MediaRootStatus) []MediaRootStatus {
	output := make([]MediaRootStatus, len(roots))
	copy(output, roots)
	return output
}

func cloneMediaLibrary(library MediaLibrary) MediaLibrary {
	library.Items = nonNilMediaItems(library.Items)
	library.Roots = nonNilMediaRoots(library.Roots)
	return library
}

func cloneMediaIndexSnapshot(snapshot mediaIndexSnapshot) mediaIndexSnapshot {
	signatures := make(map[string]string, len(snapshot.Signatures))
	for path, signature := range snapshot.Signatures {
		signatures[path] = signature
	}
	snapshot.Signatures = signatures
	snapshot.Library = cloneMediaLibrary(snapshot.Library)
	return snapshot
}

func friendlyMediaIndexError(err error) string {
	if errors.Is(err, context.Canceled) {
		return "媒体目录刷新已取消"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "媒体目录刷新超时"
	}
	message := strings.TrimSpace(err.Error())
	if message == "" {
		return "媒体目录刷新失败"
	}
	return message
}
