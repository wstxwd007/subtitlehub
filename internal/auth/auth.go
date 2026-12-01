package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

var (
	ErrUninitialized = errors.New("administrator is not initialized")
	ErrAlreadyInitialized = errors.New("administrator is already initialized")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrRateLimited = errors.New("login rate limit exceeded")
	ErrInvalidSession = errors.New("invalid or expired session")
	ErrWeakPassword = errors.New("password must contain at least 12 characters")
)

const (
	argonMemory = 64 * 1024
	argonIterations = 3
	argonParallelism = 2
	argonKeyLength = 32
	sessionLifetime = 12 * time.Hour
	loginWindow = 15 * time.Minute
	loginLimit = 5
)

type passwordRecord struct {
	Version int `json:"version"`
	Salt string `json:"salt"`
	Hash string `json:"hash"`
	CreatedAt time.Time `json:"created_at"`
}

type session struct {
	ExpiresAt time.Time
}

type loginAttempt struct {
	StartedAt time.Time
	Count int
}

// Manager owns the single administrator credential and process-local sessions.
// Sessions intentionally expire on process restart; no bearer token is persisted.
type Manager struct {
	mu sync.Mutex
	path string
	credential *passwordRecord
	sessions map[string]session
	attempts map[string]loginAttempt
	now func() time.Time
}

func Open(path string) (*Manager, error) {
	m := &Manager{path: path, sessions: make(map[string]session), attempts: make(map[string]loginAttempt), now: time.Now}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil { return nil, fmt.Errorf("read administrator state: %w", err) }
	var record passwordRecord
	if err := json.Unmarshal(data, &record); err != nil { return nil, fmt.Errorf("decode administrator state: %w", err) }
	if record.Version != 1 || record.Salt == "" || record.Hash == "" { return nil, errors.New("unsupported or incomplete administrator state") }
	m.credential = &record
	return m, nil
}

func (m *Manager) Initialized() bool {
	m.mu.Lock(); defer m.mu.Unlock()
	return m.credential != nil
}

func (m *Manager) Initialize(password string) error {
	m.mu.Lock(); defer m.mu.Unlock()
	if m.credential != nil { return ErrAlreadyInitialized }
	if len([]rune(password)) < 12 { return ErrWeakPassword }
	record, err := makePasswordRecord(password, m.now())
	if err != nil { return err }
	if err := m.persist(record); err != nil { return err }
	m.credential = &record
	return nil
}

func (m *Manager) Login(remote, password string) (string, time.Time, error) {
	m.mu.Lock(); defer m.mu.Unlock()
	if m.credential == nil { return "", time.Time{}, ErrUninitialized }
	now := m.now()
	key := strings.TrimSpace(remote)
	if key == "" { key = "unknown" }
	attempt := m.attempts[key]
	if now.Sub(attempt.StartedAt) >= loginWindow { attempt = loginAttempt{StartedAt: now} }
	if attempt.Count >= loginLimit { m.attempts[key] = attempt; return "", time.Time{}, ErrRateLimited }
	if !verifyPassword(*m.credential, password) {
		attempt.Count++
		m.attempts[key] = attempt
		return "", time.Time{}, ErrInvalidCredentials
	}
	delete(m.attempts, key)
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil { return "", time.Time{}, fmt.Errorf("generate session token: %w", err) }
	raw := hex.EncodeToString(token)
	expires := now.Add(sessionLifetime)
	m.sessions[tokenDigest(raw)] = session{ExpiresAt: expires}
	return raw, expires, nil
}

func (m *Manager) Validate(token string) bool {
	m.mu.Lock(); defer m.mu.Unlock()
	key := tokenDigest(token)
	current, ok := m.sessions[key]
	if !ok { return false }
	if !m.now().Before(current.ExpiresAt) { delete(m.sessions, key); return false }
	return true
}

func (m *Manager) Logout(token string) {
	m.mu.Lock(); defer m.mu.Unlock()
	delete(m.sessions, tokenDigest(token))
}

func (m *Manager) ChangePassword(token, password string) error {
	m.mu.Lock(); defer m.mu.Unlock()
	if m.credential == nil { return ErrUninitialized }
	current, ok := m.sessions[tokenDigest(token)]
	if !ok || !m.now().Before(current.ExpiresAt) { return ErrInvalidSession }
	if len([]rune(password)) < 12 { return ErrWeakPassword }
	record, err := makePasswordRecord(password, m.now())
	if err != nil { return err }
	// Persist first: a failed write must not invalidate the current credential.
	if err := m.persist(record); err != nil { return err }
	m.credential = &record
	m.sessions = make(map[string]session)
	return nil
}

func (m *Manager) persist(record passwordRecord) error {
	if err := os.MkdirAll(filepath.Dir(m.path), 0700); err != nil { return fmt.Errorf("create administrator state directory: %w", err) }
	data, err := json.Marshal(record)
	if err != nil { return err }
	tmp, err := os.CreateTemp(filepath.Dir(m.path), ".admin-state-*")
	if err != nil { return fmt.Errorf("create administrator state: %w", err) }
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil { tmp.Close(); return err }
	if _, err := tmp.Write(data); err != nil { tmp.Close(); return err }
	if err := tmp.Sync(); err != nil { tmp.Close(); return err }
	if err := tmp.Close(); err != nil { return err }
	if err := os.Rename(tmpName, m.path); err != nil { return fmt.Errorf("replace administrator state: %w", err) }
	dir, err := os.Open(filepath.Dir(m.path))
	if err == nil { _ = dir.Sync(); _ = dir.Close() }
	return nil
}

func makePasswordRecord(password string, now time.Time) (passwordRecord, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil { return passwordRecord{}, fmt.Errorf("generate password salt: %w", err) }
	hash := argon2.IDKey([]byte(password), salt, argonIterations, argonMemory, argonParallelism, argonKeyLength)
	return passwordRecord{Version: 1, Salt: hex.EncodeToString(salt), Hash: hex.EncodeToString(hash), CreatedAt: now.UTC()}, nil
}

func verifyPassword(record passwordRecord, password string) bool {
	salt, err := hex.DecodeString(record.Salt); if err != nil { return false }
	expected, err := hex.DecodeString(record.Hash); if err != nil { return false }
	actual := argon2.IDKey([]byte(password), salt, argonIterations, argonMemory, argonParallelism, uint32(len(expected)))
	return len(actual) == len(expected) && subtleEqual(actual, expected)
}

func subtleEqual(a, b []byte) bool {
	if len(a) != len(b) { return false }
	var diff byte
	for i := range a { diff |= a[i] ^ b[i] }
	return diff == 0
}

func tokenDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
