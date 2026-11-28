package app

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

const openSubtitlesHashChunkSize int64 = 64 * 1024

var (
	errMovieHashTooSmall   = errors.New("video is too small for MovieHash")
	errMovieHashNotRegular = errors.New("video for MovieHash is not a regular file")
)

func calculateOpenSubtitlesMovieHash(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open video for MovieHash: %w", err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return "", fmt.Errorf("stat video for MovieHash: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", errMovieHashNotRegular
	}
	if info.Size() < 2*openSubtitlesHashChunkSize {
		return "", fmt.Errorf("%w: %d bytes", errMovieHashTooSmall, info.Size())
	}

	hash := uint64(info.Size())
	buffer := make([]byte, openSubtitlesHashChunkSize)
	if _, err := io.ReadFull(file, buffer); err != nil {
		return "", fmt.Errorf("read MovieHash head: %w", err)
	}
	hash = addMovieHashWords(hash, buffer)
	if _, err := file.Seek(-openSubtitlesHashChunkSize, io.SeekEnd); err != nil {
		return "", fmt.Errorf("seek MovieHash tail: %w", err)
	}
	if _, err := io.ReadFull(file, buffer); err != nil {
		return "", fmt.Errorf("read MovieHash tail: %w", err)
	}
	hash = addMovieHashWords(hash, buffer)
	return fmt.Sprintf("%016x", hash), nil
}

func addMovieHashWords(hash uint64, buffer []byte) uint64 {
	for offset := 0; offset+8 <= len(buffer); offset += 8 {
		hash += binary.LittleEndian.Uint64(buffer[offset : offset+8])
	}
	return hash
}

func movieHashPathID(path string) string {
	sum := sha256.Sum256([]byte(path))
	return hex.EncodeToString(sum[:6])
}

func movieHashFailureReason(err error) string {
	switch {
	case errors.Is(err, errMovieHashTooSmall):
		return "file_too_small"
	case errors.Is(err, errMovieHashNotRegular):
		return "not_regular_file"
	case errors.Is(err, os.ErrPermission):
		return "permission_denied"
	case errors.Is(err, os.ErrNotExist):
		return "file_not_found"
	default:
		return "read_failed"
	}
}

func (a *App) movieHashForVideo(path string) (string, error) {
	return a.movieHashForVideoContext(context.Background(), path)
}

func (a *App) invalidateMovieHashCacheForFile(path string, size int64, modified time.Time) bool {
	a.movieHashMu.Lock()
	defer a.movieHashMu.Unlock()
	a.mu.Lock()
	entry, cached := a.state.MovieHashCache[path]
	changed := cached && (entry.SizeBytes != size || entry.ModifiedUnixNano != modified.UnixNano())
	if changed {
		delete(a.state.MovieHashCache, path)
	}
	a.mu.Unlock()
	if changed {
		a.logger.Info("MOVIEHASH_CACHE_INVALIDATED", "path_id", movieHashPathID(path),
			"size_changed", entry.SizeBytes != size, "mtime_changed", entry.ModifiedUnixNano != modified.UnixNano())
	}
	return changed
}

func (a *App) movieHashForVideoContext(ctx context.Context, path string) (string, error) {
	a.movieHashMu.Lock()
	defer a.movieHashMu.Unlock()

	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("stat video for MovieHash: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", errMovieHashNotRegular
	}

	a.mu.RLock()
	entry, cached := a.state.MovieHashCache[path]
	a.mu.RUnlock()
	if cached && entry.SizeBytes == info.Size() && entry.ModifiedUnixNano == info.ModTime().UnixNano() && entry.MovieHash != "" {
		a.logger.Debug("MOVIEHASH_CACHE_HIT", "path_id", movieHashPathID(path), "size_bytes", info.Size())
		return entry.MovieHash, nil
	}
	if cached {
		a.logger.Info("MOVIEHASH_CACHE_INVALIDATED", "path_id", movieHashPathID(path),
			"size_changed", entry.SizeBytes != info.Size(), "mtime_changed", entry.ModifiedUnixNano != info.ModTime().UnixNano())
	}

	movieHash, err := calculateOpenSubtitlesMovieHash(path)
	if err != nil {
		if cached {
			a.mu.Lock()
			delete(a.state.MovieHashCache, path)
			persistErr := a.persistForContextLocked(ctx)
			a.mu.Unlock()
			if persistErr != nil {
				a.logger.Warn("MOVIEHASH_CACHE_PERSIST_FAILED", "path_id", movieHashPathID(path), "error", persistErr)
			}
		}
		return "", err
	}

	a.mu.Lock()
	if a.state.MovieHashCache == nil {
		a.state.MovieHashCache = make(map[string]model.MovieHashCacheEntry)
	}
	a.state.MovieHashCache[path] = model.MovieHashCacheEntry{
		SizeBytes: info.Size(), ModifiedUnixNano: info.ModTime().UnixNano(),
		MovieHash: movieHash, CalculatedAt: time.Now(),
	}
	persistErr := a.persistForContextLocked(ctx)
	a.mu.Unlock()
	if persistErr != nil {
		a.logger.Warn("MOVIEHASH_CACHE_PERSIST_FAILED", "path_id", movieHashPathID(path), "error", persistErr)
	}
	a.logger.Info("MOVIEHASH_CALCULATED", "path_id", movieHashPathID(path), "size_bytes", info.Size())
	return movieHash, nil
}
