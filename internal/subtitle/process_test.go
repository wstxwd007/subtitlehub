package subtitle

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

func TestProcessZipPrefersASS(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	srt, _ := writer.Create("show.zh.srt")
	srt.Write([]byte("1\n00:00:01,000 --> 00:00:02,000\n中文字幕\n"))
	ass, _ := writer.Create("show.zh.ass")
	ass.Write([]byte("[Script Info]\n[Events]\nDialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,中文字幕\n"))
	writer.Close()
	processor := Processor{CacheDirectory: t.TempDir(), Formats: []string{"ass", "srt"}}
	result, err := processor.Process(context.Background(), model.DownloadedFile{Name: "subtitles.zip", Content: archive.Bytes()})
	if err != nil {
		t.Fatal(err)
	}
	if result.Name != "show.zh.ass" {
		t.Fatalf("expected ASS file, got %s", result.Name)
	}
}

func TestProcessZipRejectsTooManyEntries(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for index := 0; index <= maxArchiveEntries; index++ {
		file, err := writer.Create(fmt.Sprintf("padding/%05d.txt", index))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	processor := Processor{CacheDirectory: t.TempDir()}
	_, err := processor.Process(context.Background(), model.DownloadedFile{Name: "many.zip", Content: archive.Bytes()})
	if err == nil || !strings.Contains(err.Error(), "too many entries") {
		t.Fatalf("expected entry limit error, got %v", err)
	}
}

func TestProcessZipRejectsTooManySubtitleCandidates(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for index := 0; index <= maxArchiveCandidates; index++ {
		file, err := writer.Create(fmt.Sprintf("show-%03d.srt", index))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte("1\n00:00:01,000 --> 00:00:02,000\n字幕\n")); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	processor := Processor{CacheDirectory: t.TempDir()}
	_, err := processor.Process(context.Background(), model.DownloadedFile{Name: "many.zip", Content: archive.Bytes()})
	if err == nil || !strings.Contains(err.Error(), "too many subtitle candidates") {
		t.Fatalf("expected candidate limit error, got %v", err)
	}
}

func TestProcessZipRejectsDeclaredExpansionLimit(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	header := &zip.FileHeader{Name: "oversized.srt", Method: zip.Store}
	header.UncompressedSize64 = maxArchiveUncompressedBytes + 1
	header.CompressedSize64 = 0
	header.CRC32 = 0
	if _, err := writer.CreateRaw(header); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	processor := Processor{CacheDirectory: t.TempDir()}
	_, err := processor.Process(context.Background(), model.DownloadedFile{Name: "large.zip", Content: archive.Bytes()})
	if err == nil || !strings.Contains(err.Error(), "expands beyond") {
		t.Fatalf("expected expansion limit error, got %v", err)
	}
}

func TestProcessZipHonorsCancellation(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	file, _ := writer.Create("show.srt")
	_, _ = file.Write([]byte("1\n00:00:01,000 --> 00:00:02,000\n字幕\n"))
	_ = writer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	processor := Processor{CacheDirectory: t.TempDir()}
	_, err := processor.Process(ctx, model.DownloadedFile{Name: "subtitles.zip", Content: archive.Bytes()})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled context, got %v", err)
	}
}

func TestSelectExternalCandidateEnforcesActualExpansionAndCancellation(t *testing.T) {
	processor := Processor{}
	root := t.TempDir()
	large := filepath.Join(root, "large.bin")
	if err := os.WriteFile(large, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(large, maxArchiveUncompressedBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := processor.selectExternalCandidate(context.Background(), root); err == nil || !strings.Contains(err.Error(), "expands beyond") {
		t.Fatalf("expected actual expansion limit error, got %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := processor.selectExternalCandidate(ctx, t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled context, got %v", err)
	}
}

func TestExternalArchiveCancellationCleansTemporaryDirectory(t *testing.T) {
	bin := t.TempDir()
	command := filepath.Join(bin, "7zz")
	script := "#!/bin/sh\nsleep 5\n"
	if err := os.WriteFile(command, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	cache := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	processor := Processor{CacheDirectory: cache}
	_, err := processor.Process(ctx, model.DownloadedFile{Name: "subtitles.7z", Content: []byte("not-a-real-archive")})
	if err == nil {
		t.Fatal("expected canceled extraction")
	}
	entries, readErr := os.ReadDir(cache)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("temporary extraction directory leaked: %v", entries)
	}
}

func TestBoundedOutputKeepsOnlyTail(t *testing.T) {
	output := &boundedOutput{limit: 8}
	_, _ = output.Write([]byte("12345"))
	_, _ = output.Write([]byte("67890"))
	if got := output.String(); got != "34567890" {
		t.Fatalf("unexpected bounded output: %q", got)
	}
}

func TestDecodeUTF16LE(t *testing.T) {
	text := []rune("字幕测试")
	content := []byte{0xff, 0xfe}
	for _, value := range text {
		pair := make([]byte, 2)
		binary.LittleEndian.PutUint16(pair, uint16(value))
		content = append(content, pair...)
	}
	decoded, err := decodeUTF16(content)
	if err != nil || string(decoded) != "字幕测试" {
		t.Fatalf("decode failed: %q %v", decoded, err)
	}
}

func TestSafeName(t *testing.T) {
	if value := SafeName("../../bad:name?.srt"); value != "bad_name_.srt" {
		t.Fatalf("unexpected safe name: %s", value)
	}
}

func TestProcessRawSubtitleHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := (Processor{}).Process(ctx, model.DownloadedFile{
		Name: "Movie.srt",
		Content: []byte("1\\n00:00:01,000 --> 00:00:02,000\\n中文字幕\\n"),
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled context, got %v", err)
	}
}
