package auth

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPasswordChangeRequiresCurrentPassword(t *testing.T) {
	const old = "correct horse battery staple"
	const next = "new secure administrator password"
	path := filepath.Join(t.TempDir(), "admin.json")
	m, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Initialize(old); err != nil {
		t.Fatal(err)
	}
	first, _, err := m.Login("first", old)
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := m.Login("second", old)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.ChangePassword(first, "wrong current password", next); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("incorrect current password: %v", err)
	}
	if err := m.ChangePassword(first, old, "short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("weak password: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) || !m.Validate(first) || !m.Validate(second) {
		t.Fatal("rejected update changed credentials or sessions")
	}
	if err := m.ChangePassword(first, old, next); err != nil {
		t.Fatal(err)
	}
	if m.Validate(first) || m.Validate(second) {
		t.Fatal("old session survived password change")
	}
	if _, _, err := m.Login("old", old); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("old password accepted: %v", err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := reopened.Login("new", next); err != nil {
		t.Fatal("new password failed after reopen")
	}
}

func TestPasswordChangeLimitAcrossSessions(t *testing.T) {
	const old = "correct horse battery staple"
	const next = "new secure administrator password"
	m, err := Open(filepath.Join(t.TempDir(), "admin.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	m.now = func() time.Time { return now }
	if err := m.Initialize(old); err != nil {
		t.Fatal(err)
	}
	a, _, err := m.Login("a", old)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := m.Login("b", old)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < loginLimit; i++ {
		token := a
		if i%2 == 1 {
			token = b
		}
		if err := m.ChangePassword(token, "wrong current password", next); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if err := m.ChangePassword(b, old, next); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("account-wide limit: %v", err)
	}
	c, _, err := m.Login("c", old)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.ChangePassword(c, old, next); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("new session bypassed limit: %v", err)
	}
	now = now.Add(loginWindow + time.Second)
	if err := m.ChangePassword(b, old, next); err != nil {
		t.Fatalf("limit did not expire: %v", err)
	}
}

func TestConcurrentPasswordChangeOnlyOneCommits(t *testing.T) {
	const old = "correct horse battery staple"
	m, err := Open(filepath.Join(t.TempDir(), "admin.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Initialize(old); err != nil {
		t.Fatal(err)
	}
	token, _, err := m.Login("local", old)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	result := make(chan error, 2)
	for _, next := range []string{"first replacement password", "second replacement password"} {
		go func(password string) { <-start; result <- m.ChangePassword(token, old, password) }(next)
	}
	close(start)
	successful := 0
	for i := 0; i < 2; i++ {
		if err := <-result; err == nil {
			successful++
		} else if !errors.Is(err, ErrInvalidSession) {
			t.Fatalf("unexpected concurrent error: %v", err)
		}
	}
	if successful != 1 {
		t.Fatalf("successful updates=%d", successful)
	}
}
