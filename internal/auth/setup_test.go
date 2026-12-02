package auth

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func freshSetup(t *testing.T) (*Manager, string) {
	t.Helper()
	m, err := Open(filepath.Join(t.TempDir(), "admin-auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	code, err := m.BeginSetup()
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 48 || !m.SetupAvailable() {
		t.Fatal("bootstrap not available")
	}
	return m, code
}

func TestSetupOneTimeAndExistingAccount(t *testing.T) {
	m, code := freshSetup(t)
	if _, err := m.BeginSetup(); !errors.Is(err, ErrSetupUnavailable) {
		t.Fatal("second challenge issued")
	}
	if err := m.CompleteSetup(code, "short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatal("weak password accepted")
	}
	if err := m.CompleteSetup(code, "correct horse battery staple"); err != nil {
		t.Fatal(err)
	}
	if !m.Initialized() || m.SetupAvailable() {
		t.Fatal("incorrect completed setup state")
	}
	if err := m.CompleteSetup(code, "different password 123"); !errors.Is(err, ErrSetupUnavailable) {
		t.Fatal("code replay accepted")
	}
	if _, err := m.BeginSetup(); !errors.Is(err, ErrSetupUnavailable) {
		t.Fatal("challenge regenerated")
	}
	info, err := os.Stat(m.path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatal("unsafe file permissions")
	}
	reopened, err := Open(m.path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.BeginSetup(); !errors.Is(err, ErrSetupUnavailable) {
		t.Fatal("existing account enabled setup")
	}
	if _, _, err := reopened.Login("local", "correct horse battery staple"); err != nil {
		t.Fatal(err)
	}
}

func TestSetupExpiryAndRestart(t *testing.T) {
	m, code := freshSetup(t)
	now := m.setup.expires
	m.now = func() time.Time { return now }
	if m.SetupAvailable() {
		t.Fatal("expired code reported available")
	}
	if err := m.CompleteSetup(code, "correct horse battery staple"); !errors.Is(err, ErrSetupUnavailable) {
		t.Fatal("expired code accepted")
	}
	restarted, err := Open(m.path)
	if err != nil {
		t.Fatal(err)
	}
	newCode, err := restarted.BeginSetup()
	if err != nil {
		t.Fatal(err)
	}
	if newCode == code {
		t.Fatal("code reused after restart")
	}
	if err := restarted.CompleteSetup(code, "correct horse battery staple"); !errors.Is(err, ErrInvalidSetupCode) {
		t.Fatal("old code accepted")
	}
	if err := restarted.CompleteSetup(newCode, "correct horse battery staple"); err != nil {
		t.Fatal(err)
	}
}

func TestSetupGlobalAttemptLimit(t *testing.T) {
	m, code := freshSetup(t)
	for i := 0; i < setupAttemptLimit; i++ {
		if err := m.CompleteSetup("wrong", "correct horse battery staple"); !errors.Is(err, ErrInvalidSetupCode) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if m.SetupAvailable() {
		t.Fatal("rate limit not enforced")
	}
	if err := m.CompleteSetup(code, "correct horse battery staple"); !errors.Is(err, ErrSetupUnavailable) {
		t.Fatal("locked challenge accepted")
	}
	if m.Initialized() {
		t.Fatal("unexpected credential")
	}
}

func TestSetupConcurrentOnlyOneWinner(t *testing.T) {
	m, code := freshSetup(t)
	const count = 8
	var wg sync.WaitGroup
	results := make(chan error, count)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); results <- m.CompleteSetup(code, "correct horse battery staple") }()
	}
	wg.Wait()
	close(results)
	winners := 0
	for err := range results {
		if err == nil {
			winners++
		} else if !errors.Is(err, ErrSetupUnavailable) {
			t.Fatal(err)
		}
	}
	if winners != 1 {
		t.Fatalf("winners=%d", winners)
	}
}

func TestSetupCannotOverwriteExternalCLIInitialization(t *testing.T) {
	m, code := freshSetup(t)
	cli, err := Open(m.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := cli.Initialize("local administrator password"); err != nil {
		t.Fatal(err)
	}
	if m.SetupAvailable() {
		t.Fatal("external credential did not disable setup")
	}
	if err := m.CompleteSetup(code, "different password 123"); !errors.Is(err, ErrSetupUnavailable) {
		t.Fatal("web overwrote external credential")
	}
	// The stale manager must also fail if directly asked to initialize.
	if err := m.Initialize("different password 123"); !errors.Is(err, ErrAlreadyInitialized) {
		t.Fatalf("exclusive initialization: %v", err)
	}
	reopened, err := Open(m.path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := reopened.Login("local", "local administrator password"); err != nil {
		t.Fatal(err)
	}
}

func TestSetupConcurrentManagersCannotOverwrite(t *testing.T) {
	m, code := freshSetup(t)
	cli, err := Open(m.path)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	go func() { results <- m.CompleteSetup(code, "web administrator password") }()
	go func() { results <- cli.Initialize("local administrator password") }()
	winners := 0
	for i := 0; i < 2; i++ {
		err := <-results
		if err == nil {
			winners++
		} else if !errors.Is(err, ErrAlreadyInitialized) && !errors.Is(err, ErrSetupUnavailable) {
			t.Fatal(err)
		}
	}
	if winners != 1 {
		t.Fatalf("winners=%d", winners)
	}
	if _, err := Open(m.path); err != nil {
		t.Fatal(err)
	}
}

func TestSetupPersistenceFailureDoesNotInitialize(t *testing.T) {
	m, code := freshSetup(t)
	// A missing parent is recoverable; a regular file in its place is not.
	dir := filepath.Dir(m.path)
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(dir)
	if err := m.CompleteSetup(code, "correct horse battery staple"); err == nil {
		t.Fatal("failed storage accepted")
	}
	if m.Initialized() || m.SetupAvailable() {
		t.Fatal("failed storage enabled authentication")
	}
}
