package auth

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecoveryReplacesCorruptState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin.json")
	if err := os.WriteFile(path, []byte("{corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("corrupt state was accepted")
	}
	recovery, err := NewForRecovery(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := recovery.ResetPassword("recovered secure password"); err != nil {
		t.Fatal(err)
	}
	restored, err := Open(path)
	if err != nil {
		t.Fatalf("recovered state did not reopen: %v", err)
	}
	if !restored.Initialized() {
		t.Fatal("recovered administrator is not initialized")
	}
	if _, _, err := restored.Login("local", "recovered secure password"); err != nil {
		t.Fatalf("recovered password rejected: %v", err)
	}
}

func TestReloadInvalidatesAllProcessSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin.json")
	manager, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Initialize("correct horse battery staple"); err != nil {
		t.Fatal(err)
	}
	token, _, err := manager.Login("local", "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Validate(token) {
		t.Fatal("session survived process restart")
	}
}

func TestRememberLoginSurvivesRestartAndRevokesOnLogoutOrPasswordChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin.json")
	manager, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Initialize("correct horse battery staple"); err != nil {
		t.Fatal(err)
	}
	token, expires, err := manager.LoginWithRemember("local", "correct horse battery staple", true)
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(expires) < 29*24*time.Hour {
		t.Fatalf("expected ~30d session lifetime, got %v", time.Until(expires))
	}

	reloaded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.Validate(token) {
		t.Fatal("remembered session did not survive restart")
	}
	if csrf, ok := reloaded.CSRF(token); !ok || csrf == "" {
		t.Fatal("remembered session lost CSRF token after restart")
	}

	reloaded.Logout(token)
	afterLogout, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if afterLogout.Validate(token) {
		t.Fatal("logged-out remembered session survived restart")
	}

	token2, _, err := afterLogout.LoginWithRemember("local", "correct horse battery staple", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := afterLogout.ChangePassword(token2, "correct horse battery staple", "new stronger passphrase 2026"); err != nil {
		t.Fatal(err)
	}
	afterChange, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if afterChange.Validate(token2) {
		t.Fatal("remembered session survived password change")
	}
}

func TestSessionCacheCapacityIsBounded(t *testing.T) {
	manager, err := Open(filepath.Join(t.TempDir(), "admin.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Initialize("correct horse battery staple"); err != nil {
		t.Fatal(err)
	}
	manager.mu.Lock()
	for i := 0; i < maxSessions; i++ {
		manager.sessions[fmt.Sprintf("session-%d", i)] = session{ExpiresAt: manager.now().Add(time.Hour), CSRFToken: "token"}
	}
	manager.mu.Unlock()
	if _, _, err := manager.Login("client", "correct horse battery staple"); !errors.Is(err, ErrSessionCapacity) {
		t.Fatalf("expected session capacity rejection, got %v", err)
	}
}

func TestExpiredSessionsAndLoginAttemptsAreCleanedUp(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	manager, err := Open(filepath.Join(t.TempDir(), "admin.json"))
	if err != nil {
		t.Fatal(err)
	}
	manager.now = func() time.Time { return now }
	if err := manager.Initialize("correct horse battery staple"); err != nil {
		t.Fatal(err)
	}
	token, _, err := manager.Login("client", "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(sessionLifetime + time.Second)
	if manager.Validate(token) {
		t.Fatal("expired session remained valid")
	}
	manager.mu.Lock()
	if len(manager.sessions) != 0 {
		t.Fatalf("expired sessions were not cleaned up: %d", len(manager.sessions))
	}
	manager.mu.Unlock()

	for i := 0; i < loginLimit; i++ {
		if _, _, err := manager.Login("rate-limited-client", "wrong password"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d returned %v", i+1, err)
		}
	}
	if _, _, err := manager.Login("rate-limited-client", "correct horse battery staple"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected login rate limit, got %v", err)
	}
	now = now.Add(loginWindow + time.Second)
	if _, _, err := manager.Login("rate-limited-client", "correct horse battery staple"); err != nil {
		t.Fatalf("login limit did not reset after its window: %v", err)
	}
}

func TestLoginAttemptClientCacheRemainsBounded(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	manager, err := Open(filepath.Join(t.TempDir(), "admin.json"))
	if err != nil {
		t.Fatal(err)
	}
	manager.now = func() time.Time { return now }
	if err := manager.Initialize("correct horse battery staple"); err != nil {
		t.Fatal(err)
	}
	manager.mu.Lock()
	for i := 0; i < maxLoginClients; i++ {
		manager.attempts[fmt.Sprintf("client-%d", i)] = loginAttempt{StartedAt: now, Count: 1}
	}
	manager.mu.Unlock()
	if _, _, err := manager.Login("new-client", "wrong password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unexpected login result: %v", err)
	}
	manager.mu.Lock()
	defer manager.mu.Unlock()
	if len(manager.attempts) > maxLoginClients {
		t.Fatalf("login attempt cache grew beyond bound: %d", len(manager.attempts))
	}
	if _, ok := manager.attempts["new-client"]; !ok {
		t.Fatal("new client attempt was not tracked after bounded eviction")
	}
}
