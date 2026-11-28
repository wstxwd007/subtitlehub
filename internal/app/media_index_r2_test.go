package app

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/bluray"
)

// Deliver a real WalkDir callback error and prevent the underlying walker from
// reading that subtree. Unlike chmod, this always triggers under Docker root.
func subtreeFaultContext(faults map[string]error, calls *int) context.Context {
	walk := func(root string, fn fs.WalkDirFunc) error {
		return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if fault, ok := faults[filepath.Clean(path)]; ok && err == nil {
				*calls++
				if err := fn(path, entry, &fs.PathError{Op: "readdir", Path: path, Err: fault}); err != nil {
					return err
				}
				if entry != nil && entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			return fn(path, entry, err)
		})
	}
	return context.WithValue(context.Background(), mediaIndexWalkDirTestKey{}, walk)
}

func r2Scan(t *testing.T, a *App, ctx context.Context, full bool) MediaLibrary {
	t.Helper()
	lib, err := a.refreshMediaIndexSync(ctx, full)
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

func r2Items(t *testing.T, lib MediaLibrary, want int) map[string]MediaItem {
	t.Helper()
	got := make(map[string]MediaItem)
	for _, item := range lib.Items {
		if _, duplicate := got[item.Path]; duplicate {
			t.Fatalf("duplicate media path %s", item.Path)
		}
		got[item.Path] = item
	}
	if len(got) != want || lib.TotalVideos != want {
		t.Fatalf("incorrect logical count: want=%d library=%+v", want, lib)
	}
	return got
}

func TestAuditTransientNestedDirectoryShouldNotLoseOldMovie(t *testing.T) {
	for _, full := range []bool{false, true} {
		name := "incremental"
		if full {
			name = "full"
		}
		t.Run(name, func(t *testing.T) {
			installFakeFFprobe(t)
			root := t.TempDir()
			unavailable := filepath.Join(root, "unavailable")
			nested := filepath.Join(unavailable, "Nested.2026.MKV")
			removedDuringOutage := filepath.Join(unavailable, "Removed.2026.mkv")
			healthy := filepath.Join(root, "Healthy.2026.mkv")
			deleted := filepath.Join(root, "Deleted.2026.mkv")
			similarPrefix := filepath.Join(root, "unavailable-sibling", "Deleted.2026.mkv")
			for _, path := range []string{nested, removedDuringOutage, healthy, deleted, similarPrefix} {
				putDiscFile(t, path, []byte("video"))
			}
			disc := makeTestDisc(t, filepath.Join(root, "healthy-disc"), map[string][]bluray.PlayItem{"00001": testProgram("00001", 7200)})
			clip := filepath.Join(disc, "STREAM", "00001.m2ts")
			a := openDiscApp(t, root, t.TempDir())
			r2Items(t, discLibrary(t, a), 6)
			nestedSignature := a.mediaIndex.Signatures[nested]
			logs := &bytes.Buffer{}
			a.logger = slog.New(slog.NewTextHandler(logs, nil))
			for _, path := range []string{deleted, similarPrefix, removedDuringOutage} {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			putDiscFile(t, healthy, []byte("healthy updated"))
			putDiscFile(t, clip, []byte("clip updated"))
			putDiscFile(t, nested, []byte("nested updated while inaccessible"))
			added := filepath.Join(unavailable, "Added.2026.mkv")
			putDiscFile(t, added, []byte("new"))
			calls := 0
			ctx := subtreeFaultContext(map[string]error{unavailable: fs.ErrPermission}, &calls)
			got := r2Items(t, r2Scan(t, a, ctx, full), 4)
			if calls != 1 {
				t.Fatalf("test did not inject the directory error exactly once: %d", calls)
			}
			if _, ok := got[nested]; !ok {
				t.Fatal("temporarily inaccessible non-BDMV folder incorrectly deleted old item")
			}
			if a.mediaIndex.Signatures[nested] != nestedSignature || got[nested].SizeBytes != 5 {
				t.Fatal("inaccessible subtree did not retain its exact prior snapshot/signature")
			}
			if _, ok := got[removedDuringOutage]; !ok {
				t.Fatal("unknown deletion inside unreadable subtree should wait for recovery")
			}
			for _, path := range []string{deleted, similarPrefix} {
				if _, exists := a.mediaIndex.Signatures[path]; exists {
					t.Fatalf("unreadable subtree preserved unrelated deleted file: %s", path)
				}
			}
			if got[healthy].SizeBytes != int64(len("healthy updated")) || got[clip].SizeBytes != int64(len("clip updated")) {
				t.Fatal("healthy ordinary/BDMV siblings did not update")
			}
			if !a.mediaIndex.Library.Roots[0].Available || a.mediaIndex.Library.Roots[0].VideoCount != 4 {
				t.Fatal("subtree failure incorrectly marked the root unavailable or duplicated counts")
			}
			if strings.Count(logs.String(), "MEDIA_SCAN_SUBTREE_UNAVAILABLE") != 1 {
				t.Fatal("expected one subtree warning")
			}
			for _, line := range strings.Split(logs.String(), "\n") {
				if strings.Contains(line, "MEDIA_SCAN_SUBTREE_UNAVAILABLE") && (strings.Contains(line, root) || !strings.Contains(line, "permission_denied")) {
					t.Fatalf("subtree warning leaked path or lost error category: %s", line)
				}
			}
			recovered := r2Items(t, discLibrary(t, a), 4)
			if recovered[nested].SizeBytes != int64(len("nested updated while inaccessible")) || recovered[added].Path == "" || recovered[removedDuringOutage].Path != "" {
				t.Fatal("recovered subtree did not reflect actual additions, updates and deletions")
			}
			if a.mediaIndex.Signatures[nested] == nestedSignature {
				t.Fatal("recovered subtree reused its stale signature")
			}
			r2Items(t, discLibrary(t, a), 4)
		})
	}
}

func TestSubtreePreservationRejectsDeletedMovedAndSymlinkDirectories(t *testing.T) {
	for _, mode := range []string{"deleted", "moved_outside", "symlink_outside", "symlink_inside", "file_replacement"} {
		t.Run(mode, func(t *testing.T) {
			installFakeFFprobe(t)
			root := t.TempDir()
			dir := filepath.Join(root, "unavailable")
			old := filepath.Join(dir, "Nested.2026.mkv")
			putDiscFile(t, old, []byte("old"))
			healthy := filepath.Join(root, "Healthy.2026.mkv")
			putDiscFile(t, healthy, []byte("healthy"))
			a := openDiscApp(t, root, t.TempDir())
			r2Items(t, discLibrary(t, a), 2)
			moved := filepath.Join(t.TempDir(), "moved")
			if err := os.Rename(dir, moved); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "symlink_outside":
				if err := os.Symlink(moved, dir); err != nil {
					t.Fatal(err)
				}
			case "symlink_inside":
				target := filepath.Join(root, "inside-empty")
				if err := os.Mkdir(target, 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, dir); err != nil {
					t.Fatal(err)
				}
			case "file_replacement":
				putDiscFile(t, dir, []byte("not a directory"))
			case "deleted":
				if err := os.Remove(filepath.Join(moved, filepath.Base(old))); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(moved); err != nil {
					t.Fatal(err)
				}
			}
			calls := 0
			ctx := subtreeFaultContext(map[string]error{dir: fs.ErrPermission}, &calls)
			got := r2Items(t, r2Scan(t, a, ctx, false), 1)
			if got[healthy].Path == "" || a.mediaIndex.Signatures[old] != "" {
				t.Fatal("invalid old directory was preserved or healthy sibling lost")
			}
			if mode == "symlink_outside" {
				if _, err := a.validateMediaVideoPath(old); err == nil {
					t.Fatal("outside-root symlink was authorized for media operations")
				}
			}
			r2Items(t, discLibrary(t, a), 1)
		})
	}
}

func TestRootDiscAndOrdinarySubtreeFailuresRemainIndependent(t *testing.T) {
	installFakeFFprobe(t)
	root, offlineRoot := t.TempDir(), filepath.Join(t.TempDir(), "offline-root")
	nestedDir := filepath.Join(root, "unavailable")
	nested := filepath.Join(nestedDir, "Nested.2026.mkv")
	healthy := filepath.Join(root, "Healthy.2026.mkv")
	deleted := filepath.Join(root, "Deleted.2026.mkv")
	offline := filepath.Join(offlineRoot, "Offline.2026.mkv")
	for _, path := range []string{nested, healthy, deleted, offline} {
		putDiscFile(t, path, []byte("video"))
	}
	disc := makeTestDisc(t, root, map[string][]bluray.PlayItem{"00001": testProgram("00001", 7200)})
	a := openDiscApp(t, root, t.TempDir())
	c := a.Configuration()
	c.Settings.MediaRoots = []string{root, offlineRoot}
	if err := a.UpdateConfiguration(c); err != nil {
		t.Fatal(err)
	}
	r2Items(t, discLibrary(t, a), 5)
	if err := os.Rename(offlineRoot, filepath.Join(t.TempDir(), "offline")); err != nil {
		t.Fatal(err)
	}
	stream := filepath.Join(disc, "STREAM")
	if err := os.Rename(stream, stream+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(stream+".old", stream); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(deleted); err != nil {
		t.Fatal(err)
	}
	putDiscFile(t, healthy, []byte("healthy changed"))
	calls := 0
	ctx := subtreeFaultContext(map[string]error{nestedDir: syscall.EIO}, &calls)
	got := r2Items(t, r2Scan(t, a, ctx, false), 4)
	if calls != 1 || got[nested].Path == "" || got[offline].Path == "" || got[healthy].SizeBytes != int64(len("healthy changed")) {
		t.Fatal("root/disc/subtree failures polluted one another")
	}
	if a.mediaIndex.Signatures[deleted] != "" {
		t.Fatal("unrelated deletion was masked")
	}
	if !a.mediaIndex.Library.Roots[0].Available || a.mediaIndex.Library.Roots[1].Available {
		t.Fatal("root availability was not scoped")
	}
	c = a.Configuration()
	c.Settings.MediaRoots = []string{root}
	if err := a.UpdateConfiguration(c); err != nil {
		t.Fatal(err)
	}
	r2Items(t, r2Scan(t, a, ctx, false), 3)
	if a.mediaIndex.Signatures[offline] != "" {
		t.Fatal("removed root remained in the index")
	}
	c.Settings.MediaRoots = []string{}
	if err := a.UpdateConfiguration(c); err != nil {
		t.Fatal(err)
	}
	r2Items(t, r2Scan(t, a, ctx, false), 0)
}

func TestSubtreeWalkFailureHonorsContextCancellation(t *testing.T) {
	installFakeFFprobe(t)
	root := t.TempDir()
	path := filepath.Join(root, "Movie.mkv")
	putDiscFile(t, path, []byte("video"))
	a := openDiscApp(t, root, t.TempDir())
	r2Items(t, discLibrary(t, a), 1)
	walk := func(root string, fn fs.WalkDirFunc) error {
		return fn(root, nil, fs.ErrPermission)
	}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), mediaIndexWalkDirTestKey{}, walk))
	cancel()
	if _, err := a.MediaLibrary(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation was hidden by a walk error: %v", err)
	}
	r2Items(t, a.CachedMediaLibrary(), 1)
}
