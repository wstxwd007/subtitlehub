package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"os"
	"time"
)

const setupLifetime = 30 * time.Minute
const setupAttemptLimit = 10

var ErrSetupUnavailable = errors.New("administrator setup unavailable")
var ErrInvalidSetupCode = errors.New("invalid setup code")

type setupChallenge struct {
	digest   [32]byte
	expires  time.Time
	failures int
}

// BeginSetup is called once at service startup, never by an HTTP request.
// Only its caller receives the raw code. Existing or unreadable state disables setup.
func (m *Manager) BeginSetup() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.credential != nil || m.setupIssued {
		return "", ErrSetupUnavailable
	}
	if _, err := os.Lstat(m.path); !errors.Is(err, os.ErrNotExist) {
		return "", ErrSetupUnavailable
	}
	var random [24]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	code := hex.EncodeToString(random[:])
	m.setupIssued = true
	m.setup = &setupChallenge{digest: sha256.Sum256([]byte(code)), expires: m.now().Add(setupLifetime)}
	return code, nil
}

func (m *Manager) setupAvailableLocked() bool {
	if m.credential != nil || m.setup == nil || !m.now().Before(m.setup.expires) || m.setup.failures >= setupAttemptLimit {
		return false
	}
	_, err := os.Lstat(m.path)
	return errors.Is(err, os.ErrNotExist)
}

// SetupAvailable exposes only readiness, not the code or its digest.
func (m *Manager) SetupAvailable() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.setupAvailableLocked()
}

// CompleteSetup serializes first initialization and consumes the challenge before
// attempting durable persistence. Exclusive creation also protects against the
// separate local CLI process creating a credential between check and commit.
func (m *Manager) CompleteSetup(code, password string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.setupAvailableLocked() {
		return ErrSetupUnavailable
	}
	supplied := sha256.Sum256([]byte(code))
	if len(code) != 48 || subtle.ConstantTimeCompare(supplied[:], m.setup.digest[:]) != 1 {
		m.setup.failures++
		return ErrInvalidSetupCode
	}
	if err := validatePassword(password); err != nil {
		return ErrWeakPassword
	}
	record, err := m.makePasswordRecord(password)
	if err != nil {
		return err
	}
	if !m.now().Before(m.setup.expires) {
		return ErrSetupUnavailable
	}
	// No second attempt after a commit attempt, including uncertain fsync outcomes.
	m.setup = nil
	if err := m.persistInitial(record); err != nil {
		return err
	}
	m.credential = &record
	return nil
}
