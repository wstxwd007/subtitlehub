package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/wstxwd007/subtitlehub/internal/bluray"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

const blurayKind = "bluray_bdmv"

type blurayProgram struct {
	playlist  bluray.Playlist
	path      string
	clips     []string
	signature string
}
type blurayDisc struct {
	playlistCount, parsedCount, missingReferences       int
	invalidReason                                       string
	path, movieDir, root, status, diagnostic, signature string
	programs                                            []blurayProgram
	selected                                            *blurayProgram
	anchor                                              string
	manual, invalidated                                 bool
}

// Every component below (and including) the configured root must be physical.
// Directory labels from display folding are never used as authorization.
func physicalWithin(root, path string) (fs.FileInfo, error) {
	root, path = filepath.Clean(root), filepath.Clean(path)
	if !pathWithinRoot(root, path) {
		return nil, errors.New("路径越过媒体根目录")
	}
	resolvedRoot, resolveErr := filepath.EvalSymlinks(root)
	if resolveErr != nil {
		return nil, resolveErr
	}
	if resolvedRoot != root {
		return nil, errors.New("媒体根路径包含符号链接")
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return nil, err
	}
	current := root
	info, err := os.Lstat(current)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("不允许符号链接")
	}
	if rel != "." {
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			current = filepath.Join(current, part)
			info, err = os.Lstat(current)
			if err != nil {
				return nil, err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return nil, errors.New("不允许符号链接")
			}
		}
	}
	return info, nil
}

func boundedDir(root, path string, limit int) ([]fs.DirEntry, error) {
	info, err := physicalWithin(root, path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("不是目录")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(limit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(entries) > limit {
		return nil, errors.New("目录条目超过安全上限")
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	return entries, nil
}

func discChild(root, dir, name string) (string, error) {
	entries, err := boundedDir(root, dir, bluray.MaxClips*4)
	if err != nil {
		return "", err
	}
	var found string
	for _, e := range entries {
		if strings.EqualFold(e.Name(), name) {
			if found != "" {
				return "", errors.New("大小写重名路径")
			}
			found = filepath.Join(dir, e.Name())
		}
	}
	if found == "" {
		return "", fs.ErrNotExist
	}
	_, err = physicalWithin(root, found)
	return found, err
}

func discDigest(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

func readBoundedDisc(root, path string, limit int64) ([]byte, error) {
	info, err := physicalWithin(root, path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("文件类型或大小不合法")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("文件过大")
	}
	return data, err
}

func discoverBluray(ctx context.Context, root, path string, previous MediaItem) (*blurayDisc, error) {
	d := &blurayDisc{path: path, root: root, status: "unavailable", movieDir: filepath.Dir(path), programs: make([]blurayProgram, 0)}
	if !pathWithinRoot(root, d.movieDir) {
		d.movieDir = path
	}
	streamDir, err := discChild(root, path, "STREAM")
	if err != nil {
		return d, err
	}
	entries, err := boundedDir(root, streamDir, bluray.MaxClips*4)
	if err != nil {
		return d, err
	}
	clips := make(map[string]string)
	for _, e := range entries {
		if !strings.EqualFold(filepath.Ext(e.Name()), ".m2ts") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		if !bluray.ValidID(id) {
			continue
		}
		clip := filepath.Join(streamDir, e.Name())
		info, eErr := physicalWithin(root, clip)
		if eErr != nil || !info.Mode().IsRegular() {
			continue
		}
		if _, exists := clips[id]; exists {
			return d, errors.New("片段大小写重名")
		}
		clips[id] = clip
		if d.anchor == "" {
			d.anchor = clip
		}
	}
	if len(clips) > bluray.MaxClips {
		return d, errors.New("片段数超过安全上限")
	}
	index, err := discChild(root, path, "index.bdmv")
	if err != nil {
		d.diagnostic = "缺少 index.bdmv"
		d.invalidReason = "missing_index"
		return d, nil
	}
	header, err := readBoundedDisc(root, index, 4<<20)
	if err != nil {
		return d, err
	}
	if len(header) < 8 || string(header[:4]) != "INDX" || !discVersion(header[4:8]) {
		d.diagnostic = "index.bdmv 无效"
		d.invalidReason = "invalid_index"
		return d, nil
	}
	indexInfo, _ := physicalWithin(root, index)
	parts := []string{fileStatSignature(index, indexInfo)}
	playlistDir, err := discChild(root, path, "PLAYLIST")
	if err != nil {
		d.diagnostic = "缺少 PLAYLIST"
		d.invalidReason = "missing_playlist"
		return d, nil
	}
	playlistEntries, err := boundedDir(root, playlistDir, bluray.MaxPlaylists*2)
	if err != nil {
		return d, err
	}
	clipInfoDir, clpiErr := discChild(root, path, "CLIPINF")
	if clpiErr != nil {
		d.diagnostic = "CLIPINF 缺失；使用已验证 MPLS/STREAM，未校验 CLPI"
	}
	clipSignatures := make(map[string]string)
	clipChecked := make(map[string]bool)
	clipSignature := func(id string) string {
		if clipChecked[id] {
			return clipSignatures[id]
		}
		clipChecked[id] = true
		clip, ok := clips[id]
		if !ok {
			d.missingReferences++
			return ""
		}
		ci, err := physicalWithin(root, clip)
		if err != nil {
			return ""
		}
		signature := fileStatSignature(clip, ci)
		if clpiErr == nil {
			clpi, err := discChild(root, clipInfoDir, id+".clpi")
			if err != nil {
				return ""
			}
			data, err := readBoundedDisc(root, clpi, 1<<20)
			if err != nil || len(data) < 8 || string(data[:4]) != "HDMV" || !discVersion(data[4:8]) {
				return ""
			}
			info, err := physicalWithin(root, clpi)
			if err != nil {
				return ""
			}
			signature += "|" + fileStatSignature(clpi, info)
		}
		clipSignatures[id] = signature
		return signature
	}
	count := 0
	for _, e := range playlistEntries {
		if err := ctx.Err(); err != nil {
			return d, err
		}
		if !strings.EqualFold(filepath.Ext(e.Name()), ".mpls") {
			continue
		}
		count++
		d.playlistCount = count
		if count > bluray.MaxPlaylists {
			return d, errors.New("播放列表数超过安全上限")
		}
		id := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		if !bluray.ValidID(id) {
			continue
		}
		pPath := filepath.Join(playlistDir, e.Name())
		info, pErr := physicalWithin(root, pPath)
		if pErr != nil {
			continue
		}
		parts = append(parts, fileStatSignature(pPath, info))
		data, pErr := readBoundedDisc(root, pPath, bluray.MaxPlaylistBytes)
		if pErr != nil {
			continue
		}
		p, pErr := bluray.Parse(data)
		if pErr != nil {
			continue
		}
		d.parsedCount++
		p.ID = id
		program := blurayProgram{playlist: p, path: pPath, clips: make([]string, 0, len(p.Items))}
		programParts := []string{fileStatSignature(index, indexInfo), fileStatSignature(pPath, info), discDigest(string(data))}
		valid := true
		for _, item := range p.Items {
			signature := clipSignature(item.ClipID)
			if signature == "" {
				valid = false
				break
			}
			program.clips = append(program.clips, clips[item.ClipID])
			programParts = append(programParts, signature)
		}
		if valid {
			program.signature = discDigest(programParts...)
			d.programs = append(d.programs, program)
		}
	}
	sort.SliceStable(d.programs, func(i, j int) bool {
		if d.programs[i].playlist.Ticks != d.programs[j].playlist.Ticks {
			return d.programs[i].playlist.Ticks > d.programs[j].playlist.Ticks
		}
		return d.programs[i].playlist.ID < d.programs[j].playlist.ID
	})
	programs := make([]bluray.Playlist, 0, len(d.programs))
	for _, p := range d.programs {
		programs = append(programs, p.playlist)
	}
	main, status := bluray.Main(programs)
	d.status = status
	if previous.SelectionManual || previous.SelectionInvalidated {
		d.manual = previous.SelectionManual
		d.invalidated = previous.SelectionInvalidated
		if previous.SelectionManual {
			for i := range d.programs {
				p := &d.programs[i]
				if p.playlist.ID == previous.SelectedPlaylistID && p.signature == previous.SelectionSignature {
					d.selected = p
					d.status = "selected"
					d.invalidated = false
					break
				}
			}
		}
		if d.selected == nil {
			d.invalidated = true
			d.manual = false
			if len(d.programs) > 0 {
				d.status = "ambiguous"
			}
			d.diagnostic = "上次主影片选择已失效，请重新选择播放列表"
		}
	} else if status == "selected" {
		for i := range d.programs {
			if d.programs[i].playlist.ID == main.ID {
				d.selected = &d.programs[i]
				break
			}
		}
	}
	if d.selected != nil {
		d.anchor = d.selected.clips[0]
		parts = append(parts, d.selected.signature)
	}
	d.signature = discDigest(parts...)
	if d.status == "unavailable" {
		d.invalidReason = "no_valid_playlist"
		if d.diagnostic != "" {
			d.diagnostic += "；"
		}
		d.diagnostic += "播放列表损坏或缺失片段"
	}
	return d, nil
}

func discVersion(b []byte) bool {
	return string(b) == "0100" || string(b) == "0200" || string(b) == "0300"
}

func (a *App) discProbeReusable(item MediaItem, d *blurayDisc, settings model.Settings) bool {
	if item.Ignored || d.selected == nil {
		return true
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, clip := range d.selected.clips {
		if clip != d.anchor && !settings.DetectEmbeddedSubtitles {
			continue
		}
		info, err := physicalWithin(d.root, clip)
		if err != nil {
			return false
		}
		cache, ok := a.state.EmbeddedSubtitleCache[clip]
		if !ok || cache.SizeBytes != info.Size() || cache.ModifiedUnix != info.ModTime().UnixNano() || cache.ProbeVersion != videoProbeCacheVersion || (settings.DetectEmbeddedSubtitles && !cache.EmbeddedChecked) || (clip == d.anchor && !cache.VideoDimensionsChecked) {
			return false
		}
	}
	return true
}

func blurayIdentity(d *blurayDisc) mediaIdentityInfo {
	name := filepath.Base(d.movieDir)
	identity := mediaIdentity(d.root, d.anchor, name+".mkv")
	identity.kind = "movie"
	identity.season = 0
	identity.episode = 0
	identity.seriesKey = ""
	identity.seriesTitle = ""
	relative, _ := filepath.Rel(d.root, d.movieDir)
	if relative == "." {
		relative = name
	}
	identity.directory = relative
	identity.directoryPath = d.movieDir
	identity.source = "BluRay"
	for _, dir := range uniquePaths([]string{d.movieDir, d.path}) {
		for _, base := range uniquePaths([]string{"movie.nfo", name + ".nfo", identity.title + ".nfo"}) {
			p, err := discChild(d.root, dir, base)
			if err != nil {
				continue
			}
			if _, err = physicalWithin(d.root, p); err != nil {
				continue
			}
			doc, ok := readNFO(p)
			if !ok {
				continue
			}
			m := metadataFromNFO(doc, p, false)
			if m.Title != "" {
				identity.title = m.Title
			}
			if m.Year > 0 {
				identity.year = m.Year
			}
			identity.originalTitle = m.OriginalTitle
			identity.imdbID = m.IMDBID
			identity.tmdbID = m.TMDBID
			identity.metadataSource = m.Source
			identity.overview = m.Overview
			identity.tagline = m.Tagline
			identity.genres = m.Genres
			identity.rating = m.Rating
			identity.runtime = m.Runtime
			identity.premiered = m.Premiered
			return identity
		}
	}
	return identity
}

func (a *App) blurayMediaItem(ctx context.Context, d *blurayDisc, settings model.Settings, rules []model.IgnoredMediaRule, stats *mediaScanStats) (MediaItem, bool, error) {
	id := blurayIdentity(d)
	info, err := physicalWithin(d.root, d.anchor)
	if err != nil {
		return MediaItem{}, false, err
	}
	rel, _ := filepath.Rel(d.root, d.anchor)
	item := MediaItem{ID: stableMediaEntityID("disc", d.path), MediaID: stableMediaEntityID("movie", d.path), Path: d.anchor, Root: d.root, RelativePath: rel,
		ContainerKind: blurayKind, DiscPath: d.path, Directory: id.directory, DirectoryPath: d.movieDir, Kind: "movie", Name: filepath.Base(d.movieDir), Title: id.title, OriginalTitle: id.originalTitle, Year: id.year,
		Source: "BluRay", ModifiedAt: info.ModTime(), IMDBID: id.imdbID, TMDBID: id.tmdbID, MetadataSource: id.metadataSource, Overview: id.overview, Genres: id.genres, Rating: id.rating, Runtime: id.runtime, Tagline: id.tagline, Premiered: id.premiered,
		PlaylistSelectionStatus: d.status, PlaylistCandidates: make([]BlurayPlaylistCandidate, 0), ClipPaths: make([]string, 0), DiscDiagnostic: d.diagnostic, SelectionManual: d.manual, SelectionInvalidated: d.invalidated,
		Subtitles: make([]MediaSubtitleInfo, 0), EmbeddedSubtitles: make([]model.EmbeddedSubtitleStream, 0), EmbeddedDetection: "disabled"}
	policy := mediaPolicyFor(settings, d.anchor, id)
	item.Category = policy.category
	item.ManualOnly = policy.manualOnly
	item.Ignored, item.IgnoreScope = mediaIgnoredByRules(d.path, "", rules)
	for _, p := range d.programs {
		multi := false
		for _, v := range p.playlist.Items {
			multi = multi || v.MultiAngle
		}
		item.PlaylistCandidates = append(item.PlaylistCandidates, BlurayPlaylistCandidate{ID: p.playlist.ID, DurationSeconds: p.playlist.Seconds(), ClipCount: len(p.clips), MultiAngle: multi})
	}
	if d.selected != nil {
		item.PlaylistPath = d.selected.path
		item.SelectedPlaylistID = d.selected.playlist.ID
		item.SelectionSignature = d.selected.signature
		item.ClipPaths = append(item.ClipPaths, d.selected.clips...)
		item.DurationSeconds = d.selected.playlist.Seconds()
	}
	for _, dir := range uniquePaths([]string{d.movieDir, d.path}) {
		entries, e := boundedDir(d.root, dir, bluray.MaxClips*4)
		if e != nil {
			continue
		}
		for _, entry := range entries {
			p := filepath.Join(dir, entry.Name())
			if !isSubtitleFile(p) || !bluraySubtitleMatches(item, p) {
				continue
			}
			si, e := physicalWithin(d.root, p)
			if e != nil || !si.Mode().IsRegular() {
				continue
			}
			s := inspectSubtitle(p, si)
			item.Subtitles = append(item.Subtitles, s)
			item.HasChineseSubtitle = item.HasChineseSubtitle || s.Chinese
		}
	}
	item.HasSubtitle = len(item.Subtitles) > 0
	changed := false
	seen := map[string]bool{}
	allChinese := len(item.ClipPaths) > 0
	allChecked := true
	for _, clip := range item.ClipPaths {
		if seen[clip] {
			continue
		}
		seen[clip] = true
		if err := ctx.Err(); err != nil {
			return item, changed, err
		}
		ci, e := physicalWithin(d.root, clip)
		if e != nil {
			return item, changed, e
		}
		item.SizeBytes += ci.Size()
		if item.Ignored {
			allChecked = false
			continue
		}
		if !settings.DetectEmbeddedSubtitles && clip != d.anchor {
			continue
		}
		if a.invalidateVideoProbeCacheForFile(clip, ci.Size(), ci.ModTime()) {
			changed = true
			stats.ProbeInvalidated++
		}
		if a.invalidateMovieHashCacheForFile(clip, ci.Size(), ci.ModTime()) {
			changed = true
			stats.MovieHashInvalidated++
		}
		streams, _, c, hit, run, e := a.videoProbeMetadata(ctx, clip, ci.Size(), ci.ModTime(), settings.DetectEmbeddedSubtitles, clip == d.anchor)
		changed = changed || c
		if hit {
			stats.FFprobeReused++
		}
		if run {
			stats.FFprobeRun++
		}
		if e != nil {
			allChecked = false
			allChinese = false
			continue
		}
		allChinese = allChinese && hasChineseEmbeddedStream(streams)
		// Show only tracks present across all selected physical clips. Language
		// status is conservative: one Chinese clip never proves a Chinese film.
		if clip == d.anchor {
			item.EmbeddedSubtitles = streams
		} else {
			item.EmbeddedSubtitles = intersectDiscStreams(item.EmbeddedSubtitles, streams)
		}
	}
	if settings.DetectEmbeddedSubtitles {
		item.EmbeddedDetection = "checked"
		if !allChecked {
			item.EmbeddedDetection = "unavailable"
			item.EmbeddedSubtitles = []model.EmbeddedSubtitleStream{}
		}
		item.HasEmbeddedSubtitle = len(item.EmbeddedSubtitles) > 0
		item.HasEmbeddedChineseSubtitle = allChecked && allChinese && hasChineseEmbeddedStream(item.EmbeddedSubtitles)
	}
	a.mu.RLock()
	probe := a.state.EmbeddedSubtitleCache[d.anchor]
	a.mu.RUnlock()
	if probe.VideoWidth > 0 && probe.VideoHeight > 0 {
		switch {
		case probe.VideoWidth == 1920 && probe.VideoHeight == 1080:
			item.Resolution = "1080p"
		case probe.VideoWidth == 3840 && probe.VideoHeight == 2160:
			item.Resolution = "2160p"
		default:
			item.Resolution = fmt.Sprintf("%dx%d", probe.VideoWidth, probe.VideoHeight)
		}
	}
	item.PosterPath, item.BackdropPath = localArtworkForVideo(filepath.Join(d.movieDir, filepath.Base(d.movieDir)+".mkv"), id, func(candidates []string) string {
		for _, p := range candidates {
			if info, e := physicalWithin(d.root, p); e == nil && info.Mode().IsRegular() && info.Size() > 0 && info.Size() <= maxMediaImageSize {
				return p
			}
		}
		return ""
	})
	return cloneMediaItem(item), changed, nil
}

func intersectDiscStreams(a, b []model.EmbeddedSubtitleStream) []model.EmbeddedSubtitleStream {
	out := make([]model.EmbeddedSubtitleStream, 0)
	for _, x := range a {
		for _, y := range b {
			if x.Codec == y.Codec && x.Language == y.Language && x.Chinese == y.Chinese {
				out = append(out, x)
				break
			}
		}
	}
	return out
}

func bluraySubtitleMatches(item MediaItem, path string) bool {
	dir := filepath.Dir(path)
	if dir != item.DirectoryPath && dir != item.DiscPath {
		return false
	}
	for _, name := range []string{filepath.Base(item.DirectoryPath), item.Title, item.OriginalTitle} {
		if name != "" && subtitleMatchesVideo(name+".mkv", filepath.Base(path)) {
			return true
		}
	}
	return false
}

// resolveBluray is shared by search, download/save, upload, ignore, inventory and
// delete. Client paths may identify only the current indexed physical anchor.
func (a *App) resolveBluray(path string, requireSelected bool) (MediaItem, bool, error) {
	a.mediaMu.RLock()
	var item MediaItem
	found := false
	for _, v := range a.mediaIndex.Library.Items {
		if v.ContainerKind == blurayKind && v.Path == path {
			item = cloneMediaItem(v)
			found = true
			break
		}
	}
	a.mediaMu.RUnlock()
	if !found {
		for dir := filepath.Dir(path); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			if strings.EqualFold(filepath.Base(dir), "BDMV") {
				return item, true, errors.New("该原盘片段不是当前索引登记的操作锚点，请刷新媒体库")
			}
		}
		return item, false, nil
	}
	a.mu.RLock()
	roots := append([]string{}, a.state.Settings.MediaRoots...)
	a.mu.RUnlock()
	root := mediaRootForVideo(effectiveMediaRoots(roots), item.DiscPath)
	if root == "" {
		return item, true, errors.New("原盘已不在媒体目录内")
	}
	if !pathWithinRoot(root, item.DirectoryPath) {
		return item, true, errors.New("媒体目录配置已变化，请刷新媒体库")
	}
	item.Root = root
	if _, err := physicalWithin(root, path); err != nil {
		return item, true, err
	}
	if requireSelected {
		if item.PlaylistSelectionStatus != "selected" {
			return item, true, errors.New("请先选择主播放列表")
		}
		d, err := discoverBluray(context.Background(), root, item.DiscPath, item)
		if err != nil {
			return item, true, err
		}
		valid := false
		for _, p := range d.programs {
			if p.playlist.ID == item.SelectedPlaylistID && p.signature == item.SelectionSignature {
				valid = true
			}
		}
		if !valid || (!item.SelectionManual && (d.status != "selected" || d.selected == nil || d.selected.playlist.ID != item.SelectedPlaylistID)) {
			return item, true, errors.New("主播放列表或片段已变化，请刷新并重新选择")
		}
	}
	return item, true, nil
}

func (a *App) mediaSubtitlePath(path, language, name string) (string, error) {
	language, err := safeSubtitleLanguageTag(language)
	if err != nil {
		return "", err
	}
	item, disc, err := a.resolveBluray(path, true)
	if err != nil {
		return "", err
	}
	if !disc {
		return subtitlePathForVideo(path, language, name), nil
	}
	if _, err := physicalWithin(item.Root, item.DirectoryPath); err != nil {
		return "", err
	}
	target := subtitlePathForVideo(filepath.Join(item.DirectoryPath, filepath.Base(item.DirectoryPath)+".mkv"), language, name)
	if !pathWithinRoot(item.Root, target) || filepath.Dir(target) != item.DirectoryPath {
		return "", errors.New("字幕路径越界")
	}
	if info, e := os.Lstat(target); e == nil && (!info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0) {
		return "", errors.New("字幕目标不是普通文件")
	}
	return target, nil
}

func (a *App) identityForMedia(settings model.Settings, path string) (mediaIdentityInfo, error) {
	item, disc, err := a.resolveBluray(path, true)
	if err != nil {
		return mediaIdentityInfo{}, err
	}
	if disc {
		identity := blurayIdentity(&blurayDisc{root: item.Root, path: item.DiscPath, movieDir: item.DirectoryPath, anchor: item.Path})
		identity.resolution = item.Resolution
		return identity, nil
	}
	return mediaIdentityWithNFO(mediaRootForVideo(settings.MediaRoots, path), path, filepath.Base(path)), nil
}

func (a *App) writeMediaSubtitle(path, language, name string, content []byte, force bool) (string, error) {
	a.subtitleFileMu.Lock()
	defer a.subtitleFileMu.Unlock()
	target, err := a.mediaSubtitlePath(path, language, name)
	if err != nil {
		return "", err
	}
	if !force {
		if err := atomicWriteExclusive(target, content, 0o644); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return target, errors.New("目标字幕已存在；允许覆盖后可替换")
			}
			return target, err
		}
		return target, nil
	}
	return target, atomicWrite(target, content, 0o644)
}

func (a *App) SelectBlurayPlaylist(ctx context.Context, mediaID, playlistID string) (MediaItem, error) {
	if !bluray.ValidID(playlistID) {
		return MediaItem{}, errors.New("无效播放列表 ID")
	}
	a.mediaBuildMu.Lock()
	a.mediaMu.RLock()
	snapshot := a.mediaIndex
	var item MediaItem
	found := false
	for _, v := range snapshot.Library.Items {
		if v.MediaID == mediaID && v.ContainerKind == blurayKind {
			item = cloneMediaItem(v)
			found = true
			break
		}
	}
	a.mediaMu.RUnlock()
	if !found {
		a.mediaBuildMu.Unlock()
		return MediaItem{}, errors.New("原盘未登记")
	}
	resolved, _, err := a.resolveBluray(item.Path, false)
	item = resolved
	if err != nil {
		a.mediaBuildMu.Unlock()
		return MediaItem{}, err
	}
	indexedCandidate := false
	for _, p := range item.PlaylistCandidates {
		if p.ID == playlistID {
			indexedCandidate = true
		}
	}
	if !indexedCandidate {
		a.mediaBuildMu.Unlock()
		return MediaItem{}, errors.New("播放列表尚未登记，请先刷新媒体库")
	}
	d, err := discoverBluray(ctx, item.Root, item.DiscPath, MediaItem{})
	if err != nil {
		a.mediaBuildMu.Unlock()
		return MediaItem{}, err
	}
	var selected *blurayProgram
	for i := range d.programs {
		if d.programs[i].playlist.ID == playlistID {
			selected = &d.programs[i]
			break
		}
	}
	if selected == nil {
		a.mediaBuildMu.Unlock()
		return MediaItem{}, errors.New("播放列表不属于该原盘或引用无效")
	}
	oldPath := item.Path
	d.selected = selected
	d.status = "selected"
	d.manual = true
	d.invalidated = false
	d.anchor = selected.clips[0]
	a.mu.RLock()
	settings := cloneSettings(a.state.Settings)
	rules := append([]model.IgnoredMediaRule{}, a.state.IgnoredMedia...)
	a.mu.RUnlock()
	var changed bool
	item, changed, err = a.blurayMediaItem(ctx, d, settings, rules, &mediaScanStats{})
	if err != nil {
		a.mediaBuildMu.Unlock()
		return MediaItem{}, err
	}
	if changed {
		a.mu.Lock()
		err = a.persistForContextLocked(ctx)
		a.mu.Unlock()
		if err != nil {
			a.mediaBuildMu.Unlock()
			return MediaItem{}, err
		}
	}
	signatures := make(map[string]string, len(snapshot.Signatures))
	for path, sig := range snapshot.Signatures {
		if path != oldPath {
			signatures[path] = sig
		}
	}
	// This provisional signature forces the next incremental rebuild to also
	// incorporate current outer sidecars, without publishing a mixed choice.
	signatures[item.Path] = discDigest(d.signature, selected.signature, "manual-choice")
	snapshot.Signatures = signatures
	// Publish the complete logical item atomically before readers can act.
	snapshot.Library.Items = append([]MediaItem{}, snapshot.Library.Items...)
	for i := range snapshot.Library.Items {
		if snapshot.Library.Items[i].MediaID == mediaID {
			snapshot.Library.Items[i] = item
		}
	}
	recountMediaLibrary(&snapshot.Library)
	if err = a.saveMediaIndex(snapshot); err == nil {
		a.mediaMu.Lock()
		a.mediaIndex = snapshot
		a.mediaMu.Unlock()
	}
	a.mediaBuildMu.Unlock()
	if err != nil {
		return MediaItem{}, err
	}
	a.clearScanRecord(oldPath)
	if oldPath != item.Path {
		a.clearScanRecord(item.Path)
	}
	library, err := a.refreshMediaIndexSync(ctx, false)
	if err != nil {
		return MediaItem{}, err
	}
	for _, v := range library.Items {
		if v.MediaID == mediaID {
			return v, nil
		}
	}
	return MediaItem{}, errors.New("原盘在刷新期间已移除")
}
