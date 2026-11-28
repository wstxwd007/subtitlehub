package app

import (
	"os"
	"path/filepath"
	"strings"
)

type artworkReader func([]string) string

func newCachedArtworkReader(artworkByPath map[string]string) artworkReader {
	cache := make(map[string]string)
	checked := make(map[string]bool)
	return func(candidates []string) string {
		for _, candidate := range uniquePaths(candidates) {
			indexedPath := artworkByPath[strings.ToLower(filepath.Clean(candidate))]
			if indexedPath == "" {
				continue
			}
			candidate = indexedPath
			if checked[candidate] {
				if cache[candidate] != "" {
					return cache[candidate]
				}
				continue
			}
			checked[candidate] = true
			info, err := os.Stat(candidate)
			if err == nil && info.Mode().IsRegular() && info.Size() > 0 && info.Size() <= maxMediaImageSize && isMediaImageFile(candidate) {
				cache[candidate] = candidate
				return candidate
			}
		}
		return ""
	}
}

func localArtworkForVideo(videoPath string, identity mediaIdentityInfo, find artworkReader) (string, string) {
	if identity.kind == "episode" {
		directory := identity.directoryPath
		if directory == "" {
			directory = filepath.Dir(videoPath)
		}
		folderName := filepath.Base(directory)
		poster := find(artworkCandidates(directory, []string{
			"poster", "folder", folderName + "-poster", "season-poster",
		}))
		backdrop := find(artworkCandidates(directory, []string{"fanart", "backdrop", "background"}))
		return poster, backdrop
	}

	directory := filepath.Dir(videoPath)
	stem := strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath))
	folderName := filepath.Base(directory)
	poster := find(artworkCandidates(directory, []string{
		stem + "-poster", stem, "poster", "folder", "cover", folderName + "-poster",
	}))
	backdrop := find(artworkCandidates(directory, []string{
		stem + "-fanart", stem + "-backdrop", "fanart", "backdrop", "background",
	}))
	return poster, backdrop
}

func artworkCandidates(directory string, names []string) []string {
	extensions := []string{".jpg", ".jpeg", ".png", ".webp"}
	paths := make([]string, 0, len(names)*len(extensions))
	for _, name := range names {
		for _, extension := range extensions {
			paths = append(paths, filepath.Join(directory, name+extension))
		}
	}
	return paths
}
