package app

import (
	"context"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestStartMediaRefreshQueuesOneFollowUpAndPreservesFullRequest(t *testing.T) {
	root := t.TempDir()
	mediaRoot := filepath.Join(root, "media")
	if err := os.MkdirAll(mediaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	application, err := Open(filepath.Join(root, "data"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	config := application.Configuration()
	config.Settings.MediaRoots = []string{mediaRoot}
	if err := application.UpdateConfiguration(config); err != nil {
		application.Close()
		t.Fatal(err)
	}

	firstEntered := make(chan struct{}, 1)
	secondStatus := make(chan MediaRefreshStatus, 1)
	releaseFirst := make(chan struct{})
	var released atomic.Bool
	release := func() {
		if released.CompareAndSwap(false, true) {
			close(releaseFirst)
		}
	}
	defer release()

	var calls atomic.Int32
	walk := func(path string, fn fs.WalkDirFunc) error {
		switch calls.Add(1) {
		case 1:
			firstEntered <- struct{}{}
			<-releaseFirst
		case 2:
			secondStatus <- application.MediaRefreshStatus()
		}
		return filepath.WalkDir(path, fn)
	}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), mediaIndexWalkDirTestKey{}, walk))
	application.mu.Lock()
	application.runCtx = ctx
	application.runCancel = cancel
	application.mu.Unlock()
	defer func() {
		cancel()
		if err := application.Close(); err != nil {
			t.Errorf("close app: %v", err)
		}
	}()

	application.StartMediaRefresh(false)
	select {
	case <-firstEntered:
	case <-time.After(10 * time.Second):
		t.Fatal("first media refresh did not reach the filesystem walk")
	}

	// A full refresh requested during the first scan must not be discarded.
	application.StartMediaRefresh(true)
	release()

	select {
	case status := <-secondStatus:
		if !status.Running || !status.Full {
			t.Fatalf("queued refresh did not preserve full mode: %+v", status)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("queued follow-up media refresh did not start")
	}

	deadline := time.After(10 * time.Second)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if calls.Load() >= 2 && !application.MediaRefreshStatus().Running {
			break
		}
		select {
		case <-ticker.C:
		case <-deadline:
			t.Fatalf("media refresh queue did not drain: calls=%d status=%+v", calls.Load(), application.MediaRefreshStatus())
		}
	}
}
