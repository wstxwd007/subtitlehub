package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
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
	ErrUninitialized      = errors.New("administrator is not initialized")
	ErrAlreadyInitialized = errors.New("administrator is already initialized")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrRateLimited        = errors.New("login rate limit exceeded")
	ErrInvalidSession     = errors.New("invalid or expired session")
	ErrWeakPassword       = errors.New("password must contain at least 12 characters")
	ErrSessionCapacity    = errors.New("administrator session capacity reached")
)

const (
	argonMemory             uint32 = 32 * 1024
	argonIterations         uint32 = 2
	argonParallelism        uint8  = 1
	argonKeyLength          uint32 = 32
	sessionLifetime                = 12 * time.Hour
	rememberSessionLifetime        = 30 * 24 * time.Hour
	loginWindow                    = 15 * time.Minute
	loginLimit                     = 5
	maxSessions                    = 512
	maxLoginClients                = 1024
	maxConcurrentHashes            = 2
)

type passwordRecord struct {
	Version   int       `json:"version"`
	Salt      string    `json:"salt"`
	Hash      string    `json:"hash"`
	CreatedAt time.Time `json:"created_at"`
}
type session struct {
	ExpiresAt  time.Time `json:"expires_at"`
	CSRFToken  string    `json:"csrf_token"`
	Persistent bool      `json:"-"`
}
type persistedSessionsFile struct {
	Version        int                `json:"version"`
	CredentialHash string             `json:"credential_hash"`
	Sessions       map[string]session `json:"sessions"`
}
type loginAttempt struct {
	StartedAt time.Time
	Count     int
}
type Manager struct {
	mu                     sync.Mutex
	path                   string
	credential             *passwordRecord
	sessions               map[string]session
	attempts               map[string]loginAttempt
	passwordChangeAttempts loginAttempt
	hashSlots              chan struct{}
	setup                  *setupChallenge
	setupIssued            bool
	now                    func() time.Time
}

func NewForRecovery(path string) (*Manager, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("administrator state path is required")
	}
	return &Manager{path: path, sessions: make(map[string]session), attempts: make(map[string]loginAttempt), hashSlots: make(chan struct{}, maxConcurrentHashes), now: time.Now}, nil
}
func Open(path string) (*Manager, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("administrator state path is required")
	}
	m := &Manager{path: path, sessions: make(map[string]session), attempts: make(map[string]loginAttempt), hashSlots: make(chan struct{}, maxConcurrentHashes), now: time.Now}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read administrator state: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("inspect administrator state permissions: %w", err)
	}
	if info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("administrator state permissions are too broad; require mode 0600")
	}
	var record passwordRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return nil, fmt.Errorf("decode administrator state: %w", err)
	}
	salt, se := hex.DecodeString(record.Salt)
	hash, he := hex.DecodeString(record.Hash)
	if record.Version != 1 || se != nil || he != nil || len(salt) != 16 || len(hash) != int(argonKeyLength) {
		return nil, errors.New("unsupported, corrupt, or incomplete administrator state")
	}
	m.credential = &record
	m.loadPersistentSessionsLocked(m.now())
	return m, nil
}
func (m *Manager) Initialized() bool { m.mu.Lock(); defer m.mu.Unlock(); return m.credential != nil }
func (m *Manager) Initialize(password string) error {
	if err := validatePassword(password); err != nil {
		return err
	}
	m.mu.Lock()
	exists := m.credential != nil
	m.mu.Unlock()
	if exists {
		return ErrAlreadyInitialized
	}
	record, err := m.makePasswordRecord(password)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.credential != nil {
		return ErrAlreadyInitialized
	}
	if err := m.persistInitial(record); err != nil {
		return err
	}
	m.credential = &record
	m.setup = nil
	return nil
}
func (m *Manager) Login(remote, password string) (string, time.Time, error) {
	return m.LoginWithRemember(remote, password, false)
}
func (m *Manager) LoginWithRemember(remote, password string, remember bool) (string, time.Time, error) {
	now := m.now()
	key := strings.TrimSpace(remote)
	if key == "" {
		key = "unknown"
	}
	m.mu.Lock()
	m.cleanupLocked(now)
	if m.credential == nil {
		m.mu.Unlock()
		return "", time.Time{}, ErrUninitialized
	}
	attempt, ok := m.attempts[key]
	if !ok && len(m.attempts) >= maxLoginClients {
		m.evictOldestAttemptLocked()
	}
	if !ok || now.Sub(attempt.StartedAt) >= loginWindow {
		attempt = loginAttempt{StartedAt: now}
	}
	if attempt.Count >= loginLimit {
		m.attempts[key] = attempt
		m.mu.Unlock()
		return "", time.Time{}, ErrRateLimited
	}
	attempt.Count++
	m.attempts[key] = attempt
	record := *m.credential
	m.mu.Unlock()
	select {
	case m.hashSlots <- struct{}{}:
	default:
		return "", time.Time{}, ErrRateLimited
	}
	valid := verifyPassword(record, password)
	<-m.hashSlots
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cleanupLocked(m.now())
	if !valid {
		return "", time.Time{}, ErrInvalidCredentials
	}
	if m.credential == nil || m.credential.Hash != record.Hash || m.credential.Salt != record.Salt {
		return "", time.Time{}, ErrInvalidCredentials
	}
	if len(m.sessions) >= maxSessions {
		return "", time.Time{}, ErrSessionCapacity
	}
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return "", time.Time{}, fmt.Errorf("generate session token: %w", err)
	}
	raw := hex.EncodeToString(token)
	csrf := make([]byte, 32)
	if _, err := rand.Read(csrf); err != nil {
		return "", time.Time{}, fmt.Errorf("generate CSRF token: %w", err)
	}
	csrfValue := hex.EncodeToString(csrf)
	lifetime := sessionLifetime
	if remember {
		lifetime = rememberSessionLifetime
	}
	expires := m.now().Add(lifetime)
	m.sessions[tokenDigest(raw)] = session{ExpiresAt: expires, CSRFToken: csrfValue, Persistent: remember}
	delete(m.attempts, key)
	if remember {
		if err := m.persistSessionsLocked(); err != nil {
			delete(m.sessions, tokenDigest(raw))
			return "", time.Time{}, err
		}
	}
	return raw, expires, nil
}
func (m *Manager) Validate(token string) bool {
	if len(token) != 64 {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.cleanupLocked(now)
	current, ok := m.sessions[tokenDigest(token)]
	return ok && now.Before(current.ExpiresAt)
}
func (m *Manager) CSRF(token string) (string, bool) {
	if len(token) != 64 {
		return "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.cleanupLocked(now)
	current, ok := m.sessions[tokenDigest(token)]
	if !ok || !now.Before(current.ExpiresAt) || current.CSRFToken == "" {
		return "", false
	}
	return current.CSRFToken, true
}
func (m *Manager) Logout(token string) {
	if len(token) != 64 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	digest := tokenDigest(token)
	if current, ok := m.sessions[digest]; ok {
		delete(m.sessions, digest)
		if current.Persistent {
			_ = m.persistSessionsLocked()
		}
	}
}

// ChangePassword requires recent proof of the current password, in addition to
// a valid session. Its independent account-wide limit cannot be bypassed by
// rotating sessions or client addresses. Both hashes share the login hash budget.
func (m *Manager) ChangePassword(token, currentPassword, password string) error {
	if len(token) != 64 {
		return ErrInvalidSession
	}
	if currentPassword == "" || len(currentPassword) > 1024 {
		return ErrInvalidCredentials
	}
	if err := validatePassword(password); err != nil {
		return ErrWeakPassword
	}
	key := tokenDigest(token)
	m.mu.Lock()
	now := m.now()
	m.cleanupLocked(now)
	if _, ok := m.sessions[key]; !ok || m.credential == nil {
		m.mu.Unlock()
		return ErrInvalidSession
	}
	if m.passwordChangeAttempts.Count == 0 || now.Sub(m.passwordChangeAttempts.StartedAt) >= loginWindow {
		m.passwordChangeAttempts = loginAttempt{StartedAt: now}
	}
	if m.passwordChangeAttempts.Count >= loginLimit {
		m.mu.Unlock()
		return ErrRateLimited
	}
	select {
	case m.hashSlots <- struct{}{}:
	default:
		m.mu.Unlock()
		return ErrRateLimited
	}
	m.passwordChangeAttempts.Count++
	previous := *m.credential
	m.mu.Unlock()
	defer func() { <-m.hashSlots }()
	if !verifyPassword(previous, currentPassword) {
		return ErrInvalidCredentials
	}
	record, err := m.makePasswordRecord(password)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.sessions[key]
	if !ok || !m.now().Before(current.ExpiresAt) || m.credential == nil || m.credential.Hash != previous.Hash || m.credential.Salt != previous.Salt {
		return ErrInvalidSession
	}
	if err := m.persist(record); err != nil {
		return err
	}
	m.credential = &record
	m.setup = nil
	m.sessions = make(map[string]session)
	m.attempts = make(map[string]loginAttempt)
	m.passwordChangeAttempts = loginAttempt{}
	_ = os.Remove(m.sessionsPath())
	return nil
}

// ResetPassword is exposed only through the local administrator recovery CLI.
func (m *Manager) ResetPassword(password string) error {
	if err := validatePassword(password); err != nil {
		return err
	}
	record, err := m.makePasswordRecord(password)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.persist(record); err != nil {
		return err
	}
	m.credential = &record
	m.setup = nil
	m.sessions = make(map[string]session)
	m.attempts = make(map[string]loginAttempt)
	m.passwordChangeAttempts = loginAttempt{}
	_ = os.Remove(m.sessionsPath())
	return nil
}
func (m *Manager) cleanupLocked(now time.Time) {
	for k, v := range m.sessions {
		if !now.Before(v.ExpiresAt) {
			delete(m.sessions, k)
		}
	}
	for k, v := range m.attempts {
		if now.Sub(v.StartedAt) >= loginWindow {
			delete(m.attempts, k)
		}
	}
}
func (m *Manager) evictOldestAttemptLocked() {
	var key string
	var oldest time.Time
	for k, v := range m.attempts {
		if key == "" || v.StartedAt.Before(oldest) {
			key, oldest = k, v.StartedAt
		}
	}
	if key != "" {
		delete(m.attempts, key)
	}
}
func validatePassword(p string) error {
	if len([]rune(p)) < 12 {
		return ErrWeakPassword
	}
	if len(p) > 1024 {
		return errors.New("password is too long")
	}
	return nil
}
func (m *Manager) makePasswordRecord(p string) (passwordRecord, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return passwordRecord{}, fmt.Errorf("generate password salt: %w", err)
	}
	hash := argon2.IDKey([]byte(p), salt, argonIterations, argonMemory, argonParallelism, argonKeyLength)
	return passwordRecord{Version: 1, Salt: hex.EncodeToString(salt), Hash: hex.EncodeToString(hash), CreatedAt: m.now().UTC()}, nil
}
func verifyPassword(r passwordRecord, p string) bool {
	salt, e := hex.DecodeString(r.Salt)
	if e != nil {
		return false
	}
	expected, e := hex.DecodeString(r.Hash)
	if e != nil || len(salt) != 16 || len(expected) != int(argonKeyLength) {
		return false
	}
	actual := argon2.IDKey([]byte(p), salt, argonIterations, argonMemory, argonParallelism, argonKeyLength)
	return subtle.ConstantTimeCompare(actual, expected) == 1
}
func (m *Manager) persist(record passwordRecord) error        { return m.persistMode(record, false) }
func (m *Manager) persistInitial(record passwordRecord) error { return m.persistMode(record, true) }
func (m *Manager) persistMode(record passwordRecord, exclusive bool) error {
	dir := filepath.Dir(m.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create administrator state directory: %w", err)
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".admin-state-*")
	if err != nil {
		return fmt.Errorf("create administrator state: %w", err)
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if exclusive {
		if err := os.Link(name, m.path); err != nil {
			if errors.Is(err, os.ErrExist) {
				return ErrAlreadyInitialized
			}
			return fmt.Errorf("create administrator state exclusively: %w", err)
		}
	} else if err := os.Rename(name, m.path); err != nil {
		return fmt.Errorf("replace administrator state: %w", err)
	}
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open administrator state directory for sync: %w", err)
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		return fmt.Errorf("sync administrator state directory: %w", err)
	}
	return nil
}
func tokenDigest(token string) string {
	s := sha256.Sum256([]byte(token))
	return hex.EncodeToString(s[:])
}
func (m *Manager) sessionsPath() string { return m.path + ".sessions" }
func (m *Manager) loadPersistentSessionsLocked(now time.Time) {
	if m.credential == nil {
		return
	}
	data, err := os.ReadFile(m.sessionsPath())
	if err != nil {
		return
	}
	info, err := os.Stat(m.sessionsPath())
	if err != nil || info.Mode().Perm()&0077 != 0 {
		return
	}
	var saved persistedSessionsFile
	if err := json.Unmarshal(data, &saved); err != nil || saved.Version != 1 || saved.CredentialHash != m.credential.Hash {
		return
	}
	for digest, item := range saved.Sessions {
		if len(digest) != 64 || item.CSRFToken == "" || !now.Before(item.ExpiresAt) {
			continue
		}
		if len(m.sessions) >= maxSessions {
			break
		}
		item.Persistent = true
		m.sessions[digest] = item
	}
}
func (m *Manager) persistSessionsLocked() error {
	if m.credential == nil {
		return nil
	}
	persisted := make(map[string]session)
	now := m.now()
	for digest, item := range m.sessions {
		if item.Persistent && now.Before(item.ExpiresAt) {
			persisted[digest] = item
		}
	}
	if len(persisted) == 0 {
		if err := os.Remove(m.sessionsPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	dir := filepath.Dir(m.sessionsPath())
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create session directory: %w", err)
	}
	data, err := json.Marshal(persistedSessionsFile{Version: 1, CredentialHash: m.credential.Hash, Sessions: persisted})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".admin-sessions-*")
	if err != nil {
		return fmt.Errorf("create session file: %w", err)
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, m.sessionsPath()); err != nil {
		return fmt.Errorf("replace session file: %w", err)
	}
	return nil
}
