package app

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/bluray"
)

func TestAuditCorruptDiscDoesNotPreserveUnrelatedDeletedMovie(t *testing.T) {
	installFakeFFprobe(t)
	root := t.TempDir()
	disc := makeTestDisc(t, root, map[string][]bluray.PlayItem{"00001": testProgram("00001", 7200)})
	movie := filepath.Join(root, "Ordinary.2022.mkv")
	putDiscFile(t, movie, []byte("video"))
	a := openDiscApp(t, root, t.TempDir())
	logs := &bytes.Buffer{}
	a.logger = slog.New(slog.NewTextHandler(logs, nil))
	if got := discLibrary(t, a); got.TotalVideos != 2 {
		t.Fatalf("expected two initial movies, got %+v", got.Items)
	}

	if err := os.Remove(movie); err != nil {
		t.Fatal(err)
	}
	stream := filepath.Join(disc, "STREAM")
	if err := os.Rename(stream, stream+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(stream+".old", stream); err != nil {
		t.Fatal(err)
	}
	got := discLibrary(t, a)
	for _, item := range got.Items {
		if item.Path == movie {
			t.Fatal("unrelated deleted movie incorrectly preserved after one BDMV error")
		}
	}
	if _, ok := a.mediaIndex.Signatures[movie]; ok {
		t.Fatal("deleted movie signature remained")
	}
	if len(got.Items) != 1 || got.TotalVideos != 1 || got.Items[0].DiscPath != disc {
		t.Fatalf("expected only the cached disc, got %+v", got.Items)
	}
	if len(got.Roots) != 1 || !got.Roots[0].Available || got.Roots[0].Error != "" || !strings.Contains(logs.String(), "BLURAY_DISC_INVALID") {
		t.Fatalf("disc error not scoped: roots=%+v logs=%s", got.Roots, logs)
	}
	if _, isDisc, err := a.resolveBluray(got.Items[0].Path, true); !isDisc || err == nil {
		t.Fatal("cached disc allowed operation through a symlink")
	}
}

func TestBlurayLocalUnavailabilityPreservesOnlyItsSnapshot(t *testing.T) {
	installFakeFFprobe(t)
	root := t.TempDir()
	disc := makeTestDisc(t, root, map[string][]bluray.PlayItem{"00001": testProgram("00001", 7200)})
	sibling := makeTestDisc(t, filepath.Join(root, "other"), map[string][]bluray.PlayItem{"00001": testProgram("00002", 3600)})
	movie := filepath.Join(root, "Ordinary.2022.mkv")
	putDiscFile(t, movie, []byte("video"))
	a := openDiscApp(t, root, t.TempDir())
	initial := discLibrary(t, a)
	if initial.TotalVideos != 3 {
		t.Fatalf("expected three initial movies, got %+v", initial.Items)
	}
	anchor := filepath.Join(disc, "STREAM", "00001.m2ts")
	signature := a.mediaIndex.Signatures[anchor]
	if signature == "" {
		t.Fatal("missing initial disc signature")
	}
	if err := os.Rename(filepath.Dir(anchor), filepath.Dir(anchor)+".offline"); err != nil {
		t.Fatal(err)
	}
	putDiscFile(t, movie, []byte("updated video"))
	siblingClip := filepath.Join(sibling, "STREAM", "00002.m2ts")
	putDiscFile(t, siblingClip, []byte("updated clip"))

	got := discLibrary(t, a)
	byPath := make(map[string]MediaItem)
	for _, item := range got.Items {
		byPath[item.Path] = item
	}
	if len(got.Items) != 3 || len(byPath) != 3 || got.TotalVideos != 3 || got.Roots[0].VideoCount != 3 {
		t.Fatalf("incorrect sibling counts: %+v", got)
	}
	if byPath[anchor].DiscPath != disc || a.mediaIndex.Signatures[anchor] != signature {
		t.Fatal("temporarily missing STREAM lost its prior item or signature")
	}
	if byPath[movie].SizeBytes != int64(len("updated video")) || byPath[siblingClip].SizeBytes != int64(len("updated clip")) {
		t.Fatal("healthy siblings were not refreshed")
	}
	if len(got.Roots) != 1 || !got.Roots[0].Available || got.Roots[0].Error != "" {
		t.Fatalf("local error affected root status: %+v", got.Roots)
	}

	// Remove the disc directory from the configured root, not just STREAM.
	if err := os.Rename(filepath.Dir(disc), filepath.Join(t.TempDir(), "removed-disc")); err != nil {
		t.Fatal(err)
	}
	got = discLibrary(t, a)
	if len(got.Items) != 2 || got.TotalVideos != 2 || got.Roots[0].VideoCount != 2 {
		t.Fatalf("removed disc remained in index: %+v", got.Items)
	}
	if _, ok := a.mediaIndex.Signatures[anchor]; ok {
		t.Fatal("removed disc signature remained")
	}
}
