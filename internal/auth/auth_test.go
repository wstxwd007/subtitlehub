package auth

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestInitializeLoginAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "admin.json")
	manager, err := Open(path); if err != nil { t.Fatal(err) }
	if manager.Initialized() { t.Fatal("unexpected initialized state") }
	if err := manager.Initialize("correct horse battery staple"); err != nil { t.Fatal(err) }
	if err := manager.Initialize("another secure password"); !errors.Is(err, ErrAlreadyInitialized) { t.Fatalf("expected already initialized, got %v", err) }
	token, expires, err := manager.Login("127.0.0.1", "correct horse battery staple")
	if err != nil { t.Fatal(err) }
	if !expires.After(time.Now()) || !manager.Validate(token) { t.Fatal("expected valid session") }
	manager.Logout(token)
	if manager.Validate(token) { t.Fatal("session remained valid after logout") }
	reloaded, err := Open(path); if err != nil { t.Fatal(err) }
	if !reloaded.Initialized() { t.Fatal("credential was not persisted") }
}

func TestLoginRateLimit(t *testing.T) {
	manager, err := Open(filepath.Join(t.TempDir(), "admin.json")); if err != nil { t.Fatal(err) }
	if err := manager.Initialize("correct horse battery staple"); err != nil { t.Fatal(err) }
	for i := 0; i < loginLimit; i++ {
		if _, _, err := manager.Login("client", "wrong password"); !errors.Is(err, ErrInvalidCredentials) { t.Fatalf("attempt %d: %v", i, err) }
	}
	if _, _, err := manager.Login("client", "correct horse battery staple"); !errors.Is(err, ErrRateLimited) { t.Fatalf("expected rate limit, got %v", err) }
}

func TestPasswordChangeRevokesSessions(t *testing.T) {
	manager, err := Open(filepath.Join(t.TempDir(), "admin.json")); if err != nil { t.Fatal(err) }
	if err := manager.Initialize("correct horse battery staple"); err != nil { t.Fatal(err) }
	token, _, err := manager.Login("client", "correct horse battery staple"); if err != nil { t.Fatal(err) }
	if err := manager.ChangePassword(token, "a different secure password"); err != nil { t.Fatal(err) }
	if manager.Validate(token) { t.Fatal("password change did not revoke session") }
	if _, _, err := manager.Login("client", "correct horse battery staple"); !errors.Is(err, ErrInvalidCredentials) { t.Fatalf("old password accepted: %v", err) }
	if _, _, err := manager.Login("client", "a different secure password"); err != nil { t.Fatalf("new password rejected: %v", err) }
}
