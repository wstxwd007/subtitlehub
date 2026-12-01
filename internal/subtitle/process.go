package subtitle

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/wstxwd007/subtitlehub/internal/matcher"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

const (
	maxExtractedSubtitleBytes   = 16 << 20
	maxArchiveEntries           = 4096
	maxArchiveCandidates        = 128
	maxArchiveUncompressedBytes = 128 << 20
	maxArchiveTemporaryBytes    = 256 << 20
	maxArchiveCommandOutput     = 64 << 10
	externalArchiveTimeout      = 30 * time.Second
)

type Processor struct {
	CacheDirectory string
	Formats        []string
}

func (p Processor) Process(ctx context.Context, input model.DownloadedFile) (model.DownloadedFile, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return model.DownloadedFile{}, err
	}
	if len(input.Content) == 0 {
		return model.DownloadedFile{}, errors.New("downloaded subtitle is empty")
	}
	ext := strings.ToLower(filepath.Ext(input.Name))
	var selected model.DownloadedFile
	var err error
	switch {
	case bytes.HasPrefix(input.Content, []byte{'P', 'K', 3, 4}) || ext == ".zip":
		selected, err = p.fromZip(ctx, input)
	case ext == ".rar" || ext == ".7z" || bytes.HasPrefix(input.Content, []byte("7z\xbc\xaf'\x1c")):
		selected, err = p.fromExternalArchive(ctx, input)
	default:
		selected = input
	}
	if err != nil {
		return model.DownloadedFile{}, err
	}
	if len(selected.Content) > maxExtractedSubtitleBytes {
		return model.DownloadedFile{}, fmt.Errorf("subtitle exceeds %d-byte limit", maxExtractedSubtitleBytes)
	}
	selected.Name = SafeName(selected.Name)
	selected.Content, err = normalizeEncoding(ctx, p.CacheDirectory, selected.Content)
	if err != nil {
		return model.DownloadedFile{}, err
	}
	if !looksLikeSubtitle(selected.Content, selected.Name) {
		return model.DownloadedFile{}, fmt.Errorf("%s does not look like a supported subtitle", selected.Name)
	}
	selected.ContentType = "text/plain; charset=utf-8"
	return selected, nil
}

func (p Processor) fromZip(ctx context.Context, input model.DownloadedFile) (model.DownloadedFile, error) {
	reader, err := zip.NewReader(bytes.NewReader(input.Content), int64(len(input.Content)))
	if err != nil {
		return model.DownloadedFile{}, fmt.Errorf("open ZIP subtitle: %w", err)
	}
	if len(reader.File) > maxArchiveEntries {
		return model.DownloadedFile{}, fmt.Errorf("ZIP archive has too many entries: %d > %d", len(reader.File), maxArchiveEntries)
	}
	var total uint64
	for _, file := range reader.File {
		if ^uint64(0)-total < file.UncompressedSize64 {
			return model.DownloadedFile{}, errors.New("ZIP archive uncompressed size overflows")
		}
		total += file.UncompressedSize64
		if total > maxArchiveUncompressedBytes {
			return model.DownloadedFile{}, fmt.Errorf("ZIP archive expands beyond %d-byte limit", maxArchiveUncompressedBytes)
		}
	}
	best := model.DownloadedFile{}
	bestRank := 1000
	candidates := 0
	for _, file := range reader.File {
		if err := ctx.Err(); err != nil {
			return model.DownloadedFile{}, err
		}
		if file.FileInfo().IsDir() || file.UncompressedSize64 > maxExtractedSubtitleBytes {
			continue
		}
		rank := p.rank(file.Name)
		if rank >= 999 {
			continue
		}
		candidates++
		if candidates > maxArchiveCandidates {
			return model.DownloadedFile{}, fmt.Errorf("ZIP archive has too many subtitle candidates: %d > %d", candidates, maxArchiveCandidates)
		}
		stream, err := file.Open()
		if err != nil {
			continue
		}
		content, readErr := io.ReadAll(io.LimitReader(stream, maxExtractedSubtitleBytes+1))
		stream.Close()
		if readErr != nil || len(content) > maxExtractedSubtitleBytes {
			continue
		}
		if matcher.IsChineseText(content) {
			rank -= 10
		}
		if rank < bestRank {
			best = model.DownloadedFile{Name: filepath.Base(file.Name), Content: content}
			bestRank = rank
		}
	}
	if len(best.Content) == 0 {
		return model.DownloadedFile{}, errors.New("ZIP archive contains no supported subtitle")
	}
	return best, nil
}

func (p Processor) fromExternalArchive(ctx context.Context, input model.DownloadedFile) (model.DownloadedFile, error) {
	if len(input.Content) > maxArchiveTemporaryBytes {
		return model.DownloadedFile{}, fmt.Errorf("archive exceeds %d-byte temporary storage limit", maxArchiveTemporaryBytes)
	}
	command := "7zz"
	if _, err := exec.LookPath(command); err != nil {
		command = "7z"
		if _, secondErr := exec.LookPath(command); secondErr != nil {
			return model.DownloadedFile{}, errors.New("RAR/7z subtitle requires the 7zz command")
		}
	}
	root := p.CacheDirectory
	if root == "" {
		root = os.TempDir()
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return model.DownloadedFile{}, err
	}
	work, err := os.MkdirTemp(root, "extract-")
	if err != nil {
		return model.DownloadedFile{}, err
	}
	defer os.RemoveAll(work)
	archivePath := filepath.Join(work, SafeName(input.Name))
	if err := os.WriteFile(archivePath, input.Content, 0o600); err != nil {
		return model.DownloadedFile{}, err
	}
	outputDirectory := filepath.Join(work, "out")
	if err := os.Mkdir(outputDirectory, 0o700); err != nil {
		return model.DownloadedFile{}, err
	}
	extractCtx, cancel := context.WithTimeout(ctx, externalArchiveTimeout)
	defer cancel()
	cmd := exec.CommandContext(extractCtx, command, "x", "-y", "-bd", "-o"+outputDirectory, archivePath)
	output := &boundedOutput{limit: maxArchiveCommandOutput}
	cmd.Stdout = output
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		return model.DownloadedFile{}, fmt.Errorf("start archive extraction: %w", err)
	}
	limitExceeded := make(chan struct{}, 1)
	monitorDone := make(chan struct{})
	monitorStopped := make(chan struct{})
	go monitorTemporaryDirectory(extractCtx, work, cancel, limitExceeded, monitorDone, monitorStopped)
	waitErr := cmd.Wait()
	close(monitorDone)
	<-monitorStopped
	if waitErr != nil {
		message := strings.TrimSpace(output.String())
		if len(message) > 400 {
			message = message[len(message)-400:]
		}
		select {
		case <-limitExceeded:
			return model.DownloadedFile{}, fmt.Errorf("extract archive: temporary storage exceeds %d-byte limit", maxArchiveTemporaryBytes)
		default:
		}
		if extractCtx.Err() != nil {
			return model.DownloadedFile{}, fmt.Errorf("extract archive: %w", extractCtx.Err())
		}
		return model.DownloadedFile{}, fmt.Errorf("extract archive: %w: %s", waitErr, message)
	}
	select {
	case <-limitExceeded:
		return model.DownloadedFile{}, fmt.Errorf("extract archive: temporary storage exceeds %d-byte limit", maxArchiveTemporaryBytes)
	default:
	}
	if temporaryDirectorySize(work) > maxArchiveTemporaryBytes {
		return model.DownloadedFile{}, fmt.Errorf("extract archive: temporary storage exceeds %d-byte limit", maxArchiveTemporaryBytes)
	}
	return p.selectExternalCandidate(extractCtx, outputDirectory)
}

func (p Processor) selectExternalCandidate(ctx context.Context, outputDirectory string) (model.DownloadedFile, error) {
	bestPath := ""
	bestRank := 1000
	entries := 0
	candidates := 0
	var total int64
	err := filepath.WalkDir(outputDirectory, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == outputDirectory {
			return nil
		}
		entries++
		if entries > maxArchiveEntries {
			return fmt.Errorf("archive has too many extracted entries: %d > %d", entries, maxArchiveEntries)
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, statErr := entry.Info()
		if statErr != nil {
			return statErr
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		total += info.Size()
		if total > maxArchiveUncompressedBytes {
			return fmt.Errorf("archive expands beyond %d-byte limit", maxArchiveUncompressedBytes)
		}
		if info.Size() > maxExtractedSubtitleBytes {
			return nil
		}
		if rank := p.rank(entry.Name()); rank < 999 {
			candidates++
			if candidates > maxArchiveCandidates {
				return fmt.Errorf("archive has too many subtitle candidates: %d > %d", candidates, maxArchiveCandidates)
			}
			if rank < bestRank {
				bestPath = path
				bestRank = rank
			}
		}
		return nil
	})
	if err != nil {
		return model.DownloadedFile{}, err
	}
	if bestPath == "" {
		return model.DownloadedFile{}, errors.New("archive contains no supported subtitle")
	}
	file, err := os.Open(bestPath)
	if err != nil {
		return model.DownloadedFile{}, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxExtractedSubtitleBytes+1))
	if err != nil {
		return model.DownloadedFile{}, err
	}
	if len(content) > maxExtractedSubtitleBytes {
		return model.DownloadedFile{}, fmt.Errorf("subtitle exceeds %d-byte limit", maxExtractedSubtitleBytes)
	}
	return model.DownloadedFile{Name: filepath.Base(bestPath), Content: content}, nil
}

type boundedOutput struct {
	mu    sync.Mutex
	limit int
	data  []byte
}

func (w *boundedOutput) Write(content []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(content) >= w.limit {
		w.data = append(w.data[:0], content[len(content)-w.limit:]...)
	} else {
		overflow := len(w.data) + len(content) - w.limit
		if overflow > 0 {
			copy(w.data, w.data[overflow:])
			w.data = w.data[:len(w.data)-overflow]
		}
		w.data = append(w.data, content...)
	}
	return len(content), nil
}

func (w *boundedOutput) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return string(w.data)
}

func monitorTemporaryDirectory(
	ctx context.Context,
	root string,
	cancel context.CancelFunc,
	exceeded chan<- struct{},
	done <-chan struct{},
	stopped chan<- struct{},
) {
	defer close(stopped)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case <-ticker.C:
			if temporaryDirectorySize(root) > maxArchiveTemporaryBytes {
				select {
				case exceeded <- struct{}{}:
				default:
				}
				cancel()
				return
			}
		}
	}
}

func temporaryDirectorySize(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if info, infoErr := entry.Info(); infoErr == nil {
			total += info.Size()
		}
		if total > maxArchiveTemporaryBytes {
			return filepath.SkipAll
		}
		return nil
	})
	return total
}

func (p Processor) rank(name string) int {
	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	for index, preferred := range p.Formats {
		if strings.EqualFold(format, preferred) {
			return index
		}
	}
	switch format {
	case "ass":
		return 10
	case "ssa":
		return 11
	case "srt":
		return 12
	case "vtt":
		return 13
	case "sub":
		return 14
	default:
		return 999
	}
}

func normalizeEncoding(ctx context.Context, cacheDirectory string, content []byte) ([]byte, error) {
	content = bytes.TrimPrefix(content, []byte{0xef, 0xbb, 0xbf})
	if utf8.Valid(content) {
		return content, nil
	}
	if len(content) >= 2 && ((content[0] == 0xff && content[1] == 0xfe) || (content[0] == 0xfe && content[1] == 0xff)) {
		return decodeUTF16(content)
	}
	root := cacheDirectory
	if root == "" {
		root = os.TempDir()
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(root, "charset-*.sub")
	if err != nil {
		return nil, err
	}
	path := file.Name()
	defer os.Remove(path)
	if _, err := file.Write(content); err != nil {
		file.Close()
		return nil, err
	}
	file.Close()
	encodings := []string{}
	if _, err := exec.LookPath("uchardet"); err == nil {
		if output, detectErr := exec.CommandContext(ctx, "uchardet", path).Output(); detectErr == nil {
			if detected := strings.TrimSpace(string(output)); detected != "" && !strings.EqualFold(detected, "unknown") {
				encodings = append(encodings, detected)
			}
		}
	}
	encodings = append(encodings, "GB18030", "BIG5", "WINDOWS-1252")
	if _, err := exec.LookPath("iconv"); err == nil {
		seen := map[string]bool{}
		for _, encoding := range encodings {
			key := strings.ToUpper(encoding)
			if seen[key] {
				continue
			}
			seen[key] = true
			output, convertErr := exec.CommandContext(ctx, "iconv", "-f", encoding, "-t", "UTF-8", path).Output()
			if convertErr == nil && utf8.Valid(output) {
				return bytes.TrimPrefix(output, []byte{0xef, 0xbb, 0xbf}), nil
			}
		}
	}
	return nil, errors.New("unable to convert subtitle encoding to UTF-8")
}

func decodeUTF16(content []byte) ([]byte, error) {
	if len(content)%2 != 0 {
		content = content[:len(content)-1]
	}
	littleEndian := content[0] == 0xff
	content = content[2:]
	values := make([]uint16, 0, len(content)/2)
	for index := 0; index+1 < len(content); index += 2 {
		if littleEndian {
			values = append(values, binary.LittleEndian.Uint16(content[index:index+2]))
		} else {
			values = append(values, binary.BigEndian.Uint16(content[index:index+2]))
		}
	}
	return []byte(string(utf16.Decode(values))), nil
}

func looksLikeSubtitle(content []byte, name string) bool {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	text := string(content)
	switch ext {
	case "ass", "ssa":
		return strings.Contains(text, "[Script Info]") || strings.Contains(text, "Dialogue:")
	case "vtt":
		return strings.Contains(text, "WEBVTT") || strings.Contains(text, "-->")
	case "srt", "sub", "":
		return strings.Contains(text, "-->") || strings.Contains(text, "{0}{")
	default:
		return false
	}
}

func SafeName(value string) string {
	value = filepath.Base(strings.TrimSpace(value))
	value = strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', 0:
			return '_'
		default:
			if r < 32 {
				return -1
			}
			return r
		}
	}, value)
	value = strings.Trim(value, " .")
	if value == "" {
		return "subtitle.srt"
	}
	if len([]byte(value)) > 180 {
		ext := filepath.Ext(value)
		base := strings.TrimSuffix(value, ext)
		for len([]byte(base+ext)) > 180 && len(base) > 0 {
			_, size := utf8.DecodeLastRuneInString(base)
			base = base[:len(base)-size]
		}
		value = base + ext
	}
	return value
}
