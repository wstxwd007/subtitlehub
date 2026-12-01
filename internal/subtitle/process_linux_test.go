//go:build linux

package subtitle

import (
	"context"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestSelectExternalCandidateRejectsNamedPipeSubtitle(t *testing.T) {
	root := t.TempDir()
	pipe := filepath.Join(root, "named-pipe.srt")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := (Processor{}).selectExternalCandidate(context.Background(), root)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("named pipe was accepted as a subtitle candidate")
		}
	case <-time.After(time.Second):
		t.Fatal("archive candidate selection blocked while opening a named pipe")
	}
}
