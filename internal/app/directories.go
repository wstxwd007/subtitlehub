package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const maxMediaImageSize = 25 << 20

type DirectoryRoot struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type DirectoryEntry struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	HasChildren bool   `json:"has_children"`
}

type DirectoryListing struct {
	Roots   []DirectoryRoot  `json:"roots"`
	Current string           `json:"current"`
	Parent  string           `json:"parent,omitempty"`
	Entries []DirectoryEntry `json:"entries"`
}

type resolvedBrowseRoot struct {
	path     string
	resolved string
}

// BrowseDirectories exposes a deliberately small view of the container file
// system for the Web directory picker. It never allows navigation above
// /media or outside an already configured media root.
func (a *App) BrowseDirectories(requestedPath string) (DirectoryListing, error) {
	roots := a.directoryBrowseRoots()
	if len(roots) == 0 {
		return DirectoryListing{}, errors.New("没有可浏览的媒体挂载目录；请先把 NAS 目录挂载到容器 /media")
	}
	current := strings.TrimSpace(requestedPath)
	if current == "" {
		current = roots[0].path
	}
	current = filepath.Clean(current)
	if !filepath.IsAbs(current) {
		return DirectoryListing{}, errors.New("目录必须是容器内的绝对路径")
	}
	resolvedCurrent, err := filepath.EvalSymlinks(current)
	if err != nil {
		return DirectoryListing{}, fmt.Errorf("目录不可用：%w", err)
	}
	info, err := os.Stat(resolvedCurrent)
	if err != nil || !info.IsDir() {
		return DirectoryListing{}, errors.New("所选路径不是可用目录")
	}
	root, ok := containingBrowseRoot(roots, resolvedCurrent)
	if !ok {
		return DirectoryListing{}, errors.New("只能浏览 /media 或已配置的媒体目录")
	}

	entries, err := os.ReadDir(current)
	if err != nil {
		return DirectoryListing{}, fmt.Errorf("无法读取目录：%w", err)
	}
	listing := DirectoryListing{
		Roots:   make([]DirectoryRoot, 0, len(roots)),
		Current: current,
		Entries: make([]DirectoryEntry, 0),
	}
	for _, candidate := range roots {
		name := filepath.Base(candidate.path)
		if candidate.path == "/media" {
			name = "媒体挂载（/media）"
		}
		listing.Roots = append(listing.Roots, DirectoryRoot{Name: name, Path: candidate.path})
	}
	if parent := filepath.Dir(current); parent != current {
		if resolvedParent, resolveErr := filepath.EvalSymlinks(parent); resolveErr == nil && pathWithinRoot(root.resolved, resolvedParent) {
			listing.Parent = parent
		}
	}
	for _, entry := range entries {
		if shouldSkipMediaDirectory(entry.Name()) {
			continue
		}
		entryPath := filepath.Join(current, entry.Name())
		entryInfo, statErr := os.Stat(entryPath)
		if statErr != nil || !entryInfo.IsDir() {
			continue
		}
		resolvedEntry, resolveErr := filepath.EvalSymlinks(entryPath)
		if resolveErr != nil || !pathWithinAnyBrowseRoot(roots, resolvedEntry) {
			continue
		}
		listing.Entries = append(listing.Entries, DirectoryEntry{
			Name: entry.Name(), Path: entryPath, HasChildren: directoryHasVisibleChildren(entryPath, roots),
		})
	}
	sort.SliceStable(listing.Entries, func(i, j int) bool {
		return strings.ToLower(listing.Entries[i].Name) < strings.ToLower(listing.Entries[j].Name)
	})
	return listing, nil
}

// ValidateMediaImagePath validates and resolves a local NASTools/Kodi artwork
// path before the HTTP layer serves it.
func (a *App) ValidateMediaImagePath(requestedPath string) (string, error) {
	imagePath := filepath.Clean(strings.TrimSpace(requestedPath))
	if imagePath == "." || !filepath.IsAbs(imagePath) || !isMediaImageFile(imagePath) {
		return "", errors.New("图片路径无效")
	}
	resolvedImage, err := filepath.EvalSymlinks(imagePath)
	if err != nil {
		return "", errors.New("图片文件不可用")
	}
	info, err := os.Stat(resolvedImage)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxMediaImageSize {
		return "", errors.New("图片文件不可用或过大")
	}
	a.mu.RLock()
	configuredRoots := append([]string(nil), a.state.Settings.MediaRoots...)
	a.mu.RUnlock()
	for _, configuredRoot := range configuredRoots {
		resolvedRoot, resolveErr := filepath.EvalSymlinks(configuredRoot)
		if resolveErr == nil && pathWithinRoot(resolvedRoot, resolvedImage) {
			return resolvedImage, nil
		}
	}
	return "", errors.New("图片不在已配置的媒体目录中")
}

func (a *App) directoryBrowseRoots() []resolvedBrowseRoot {
	a.mu.RLock()
	configuredRoots := append([]string(nil), a.state.Settings.MediaRoots...)
	a.mu.RUnlock()
	candidates := append([]string{"/media"}, configuredRoots...)
	seen := make(map[string]bool)
	roots := make([]resolvedBrowseRoot, 0, len(candidates))
	for _, candidate := range candidates {
		candidate = filepath.Clean(strings.TrimSpace(candidate))
		if candidate == "." || !filepath.IsAbs(candidate) {
			continue
		}
		info, err := os.Stat(candidate)
		if err != nil || !info.IsDir() {
			continue
		}
		resolved, err := filepath.EvalSymlinks(candidate)
		if err != nil || seen[resolved] {
			continue
		}
		containedByExisting := false
		for _, existing := range roots {
			if pathWithinRoot(existing.resolved, resolved) {
				containedByExisting = true
				break
			}
		}
		if containedByExisting {
			continue
		}
		seen[resolved] = true
		roots = append(roots, resolvedBrowseRoot{path: candidate, resolved: resolved})
	}
	// Prefer /media as the initial root, then keep configured roots stable.
	sort.SliceStable(roots, func(i, j int) bool {
		if roots[i].path == "/media" {
			return true
		}
		if roots[j].path == "/media" {
			return false
		}
		return strings.ToLower(roots[i].path) < strings.ToLower(roots[j].path)
	})
	return roots
}

func containingBrowseRoot(roots []resolvedBrowseRoot, target string) (resolvedBrowseRoot, bool) {
	var best resolvedBrowseRoot
	found := false
	for _, root := range roots {
		if pathWithinRoot(root.resolved, target) && (!found || len(root.resolved) > len(best.resolved)) {
			best, found = root, true
		}
	}
	return best, found
}

func pathWithinAnyBrowseRoot(roots []resolvedBrowseRoot, target string) bool {
	_, ok := containingBrowseRoot(roots, target)
	return ok
}

func directoryHasVisibleChildren(directory string, roots []resolvedBrowseRoot) bool {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if shouldSkipMediaDirectory(entry.Name()) {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		info, statErr := os.Stat(path)
		if statErr != nil || !info.IsDir() {
			continue
		}
		resolved, resolveErr := filepath.EvalSymlinks(path)
		if resolveErr == nil && pathWithinAnyBrowseRoot(roots, resolved) {
			return true
		}
	}
	return false
}

func isMediaImageFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		return true
	default:
		return false
	}
}
