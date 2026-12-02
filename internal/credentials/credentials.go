package credentials

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"strconv"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

const envelopePrefix = "shcred:v1:"
const envelopeNamespace = "shcred:"

type keyring struct {
	Version int               `json:"version"`
	Current string            `json:"current_key_id"`
	Keys    map[string]string `json:"keys"`
}

type Manager struct {
	path string
	ring keyring
	syncDirectoryFn func(*os.File) error // test seam for a failure after keyring rename
}

func Open(path string, encryptedDataExists bool) (*Manager, error) {
	m := &Manager{path: path}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		if encryptedDataExists {
			return nil, errors.New("provider encryption keyring is missing; refusing to generate a replacement key")
		}
		m.ring = keyring{Version: 1, Keys: make(map[string]string)}
		if err := m.addKey(); err != nil {
			return nil, err
		}
		if err := m.persist(); err != nil {
			return nil, err
		}
		return m, nil
	}
	if err != nil {
		return nil, fmt.Errorf("inspect provider keyring: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("provider keyring must be a private regular file (0600 or stricter)")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read provider keyring: %w", err)
	}
	if err := json.Unmarshal(data, &m.ring); err != nil {
		return nil, fmt.Errorf("decode provider keyring: %w", err)
	}
	if m.ring.Version != 1 || m.ring.Current == "" || len(m.ring.Keys) == 0 {
		return nil, errors.New("unsupported or incomplete provider keyring")
	}
	for id, encoded := range m.ring.Keys {
		key, decodeErr := base64.RawStdEncoding.DecodeString(encoded)
		if decodeErr != nil || len(key) != 32 || id == "" {
			return nil, errors.New("provider keyring contains an invalid key")
		}
	}
	if _, ok := m.ring.Keys[m.ring.Current]; !ok {
		return nil, errors.New("provider keyring current key is unavailable")
	}
	// A previous process may have stopped after rename but before directory
	// fsync. Do not use that visible key for new writes until durability is
	// established, even on a normal process restart rather than a power loss.
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	err = file.Sync()
	closeErr := file.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	err = dir.Sync()
	closeErr = dir.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return m, nil
}

func (m *Manager) CurrentKeyID() string { return m.ring.Current }

func (m *Manager) addKey() error {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil { return fmt.Errorf("generate provider encryption key: %w", err) }
	idBytes := make([]byte, 8)
	if _, err := rand.Read(idBytes); err != nil { return fmt.Errorf("generate provider key id: %w", err) }
	id := hex.EncodeToString(idBytes)
	m.ring.Keys[id] = base64.RawStdEncoding.EncodeToString(key)
	m.ring.Current = id
	return nil
}

func (m *Manager) Rotate() error {
	previous := keyring{Version: m.ring.Version, Current: m.ring.Current, Keys: make(map[string]string, len(m.ring.Keys))}
	for id, key := range m.ring.Keys {
		previous.Keys[id] = key
	}
	if err := m.addKey(); err != nil {
		return err
	}
	if err := m.persist(); err != nil {
		// A failed directory fsync after rename does not prove the new key
		// will survive a crash. Keep writing with the previous durable key;
		// both possible on-disk versions contain it. Do not activate K2 until
		// the new keyring has been fully synced successfully.
		m.ring = previous
		return err
	}
	return nil
}

// Encrypt/decrypt private copies. Mirror slices otherwise alias the runtime
// configuration (including when the database write subsequently fails).
func cloneCredentialSettings(settings model.ProviderSettings) model.ProviderSettings {
	settings.SubHD.MirrorURLs = cloneCredentialURLs(settings.SubHD.MirrorURLs)
	if settings.Custom != nil {
		settings.Custom = append([]model.CustomProviderSettings{}, settings.Custom...)
		for i := range settings.Custom {
			settings.Custom[i].MirrorURLs = cloneCredentialURLs(settings.Custom[i].MirrorURLs)
		}
	}
	return settings
}
func cloneCredentialURLs(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string{}, values...)
}

func (m *Manager) Seal(settings model.ProviderSettings) (model.ProviderSettings, error) {
	settings = cloneCredentialSettings(settings)
	var err error
	settings.OpenSubtitles.BaseURL, err = m.seal("opensubtitles", "base_url", settings.OpenSubtitles.BaseURL)
	if err != nil {
		return settings, err
	}
	settings.ASSRT.BaseURL, err = m.seal("assrt", "base_url", settings.ASSRT.BaseURL)
	if err != nil {
		return settings, err
	}
	settings.SubHD.BaseURL, err = m.seal("subhd", "base_url", settings.SubHD.BaseURL)
	if err != nil {
		return settings, err
	}
	for i := range settings.SubHD.MirrorURLs {
		settings.SubHD.MirrorURLs[i], err = m.seal("subhd", "mirror_url_"+strconv.Itoa(i), settings.SubHD.MirrorURLs[i])
		if err != nil {
			return settings, err
		}
	}
	settings.OpenSubtitles.Username, err = m.seal("opensubtitles", "username", settings.OpenSubtitles.Username)
	if err != nil {
		return settings, err
	}
	settings.OpenSubtitles.APIKey, err = m.seal("opensubtitles", "api_key", settings.OpenSubtitles.APIKey)
	if err != nil {
		return settings, err
	}
	settings.OpenSubtitles.Password, err = m.seal("opensubtitles", "password", settings.OpenSubtitles.Password)
	if err != nil {
		return settings, err
	}
	settings.ASSRT.Token, err = m.seal("assrt", "token", settings.ASSRT.Token)
	if err != nil {
		return settings, err
	}
	settings.SubHD.Cookie, err = m.seal("subhd", "cookie", settings.SubHD.Cookie)
	if err != nil {
		return settings, err
	}
	for i := range settings.Custom {
		id := settings.Custom[i].ID
		settings.Custom[i].BaseURL, err = m.seal(id, "base_url", settings.Custom[i].BaseURL)
		if err != nil {
			return settings, err
		}
		for j := range settings.Custom[i].MirrorURLs {
			settings.Custom[i].MirrorURLs[j], err = m.seal(id, "mirror_url_"+strconv.Itoa(j), settings.Custom[i].MirrorURLs[j])
			if err != nil {
				return settings, err
			}
		}
		for _, field := range []struct {
			name  string
			value *string
		}{
			{"cookie", &settings.Custom[i].Cookie}, {"token", &settings.Custom[i].Token},
			{"api_key", &settings.Custom[i].APIKey}, {"username", &settings.Custom[i].Username}, {"password", &settings.Custom[i].Password},
		} {
			*field.value, err = m.seal(id, field.name, *field.value)
			if err != nil {
				return settings, err
			}
		}
	}
	return settings, nil
}

func (m *Manager) OpenSettings(settings model.ProviderSettings) (model.ProviderSettings, error) {
	settings = cloneCredentialSettings(settings)
	var err error
	settings.OpenSubtitles.BaseURL, err = m.open("opensubtitles", "base_url", settings.OpenSubtitles.BaseURL)
	if err != nil {
		return settings, err
	}
	settings.ASSRT.BaseURL, err = m.open("assrt", "base_url", settings.ASSRT.BaseURL)
	if err != nil {
		return settings, err
	}
	settings.SubHD.BaseURL, err = m.open("subhd", "base_url", settings.SubHD.BaseURL)
	if err != nil {
		return settings, err
	}
	for i := range settings.SubHD.MirrorURLs {
		settings.SubHD.MirrorURLs[i], err = m.open("subhd", "mirror_url_"+strconv.Itoa(i), settings.SubHD.MirrorURLs[i])
		if err != nil {
			return settings, err
		}
	}
	settings.OpenSubtitles.Username, err = m.open("opensubtitles", "username", settings.OpenSubtitles.Username)
	if err != nil {
		return settings, err
	}
	settings.OpenSubtitles.APIKey, err = m.open("opensubtitles", "api_key", settings.OpenSubtitles.APIKey)
	if err != nil {
		return settings, err
	}
	settings.OpenSubtitles.Password, err = m.open("opensubtitles", "password", settings.OpenSubtitles.Password)
	if err != nil {
		return settings, err
	}
	settings.ASSRT.Token, err = m.open("assrt", "token", settings.ASSRT.Token)
	if err != nil {
		return settings, err
	}
	settings.SubHD.Cookie, err = m.open("subhd", "cookie", settings.SubHD.Cookie)
	if err != nil {
		return settings, err
	}
	for i := range settings.Custom {
		id := settings.Custom[i].ID
		settings.Custom[i].BaseURL, err = m.open(id, "base_url", settings.Custom[i].BaseURL)
		if err != nil {
			return settings, err
		}
		for j := range settings.Custom[i].MirrorURLs {
			settings.Custom[i].MirrorURLs[j], err = m.open(id, "mirror_url_"+strconv.Itoa(j), settings.Custom[i].MirrorURLs[j])
			if err != nil {
				return settings, err
			}
		}
		for _, field := range []struct {
			name  string
			value *string
		}{
			{"cookie", &settings.Custom[i].Cookie}, {"token", &settings.Custom[i].Token},
			{"api_key", &settings.Custom[i].APIKey}, {"username", &settings.Custom[i].Username}, {"password", &settings.Custom[i].Password},
		} {
			*field.value, err = m.open(id, field.name, *field.value)
			if err != nil {
				return settings, err
			}
		}
	}
	return settings, nil
}

func (m *Manager) HasEncrypted(settings model.ProviderSettings) bool {
	values := providerValues(settings)
	for _, value := range values { if IsEncryptedValue(value) { return true } }
	return false
}
func (m *Manager) HasPlaintext(settings model.ProviderSettings) bool {
	values := providerValues(settings)
	for _, value := range values { if value != "" && !IsEncryptedValue(value) { return true } }
	return false
}
func (m *Manager) RequiredKeyIDs(settings model.ProviderSettings) []string {
	set := make(map[string]bool)
	for _, value := range providerValues(settings) {
		if !strings.HasPrefix(value, envelopePrefix) { continue }
		parts := strings.Split(value, ":")
		if len(parts) == 5 && parts[0]+" : "+parts[1] != "" { set[parts[2]] = true }
	}
	result := make([]string, 0, len(set))
	for id := range set { result = append(result, id) }
	return result
}
func providerValues(s model.ProviderSettings) []string {
	values := []string{s.OpenSubtitles.BaseURL,s.ASSRT.BaseURL,s.SubHD.BaseURL,s.OpenSubtitles.Username,s.OpenSubtitles.APIKey,s.OpenSubtitles.Password,s.ASSRT.Token,s.SubHD.Cookie}
	values=append(values,s.SubHD.MirrorURLs...)
	for _,p:=range s.Custom{
		values=append(values,p.BaseURL,p.Cookie,p.Token,p.APIKey,p.Username,p.Password)
		values=append(values,p.MirrorURLs...)
	}
	return values
}

func (m *Manager) seal(provider, field, value string) (string, error) {
	if value == "" { return "", nil }
	if strings.HasPrefix(value, envelopeNamespace) {
		if !strings.HasPrefix(value,envelopePrefix) { return "", errors.New("unsupported provider credential envelope version") }
		plain, err := m.open(provider, field, value); if err != nil { return "", err }
		value = plain
	}
	key, _ := base64.RawStdEncoding.DecodeString(m.ring.Keys[m.ring.Current])
	block, err := aes.NewCipher(key); if err != nil { return "", err }
	aead, err := cipher.NewGCM(block); if err != nil { return "", err }
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil { return "", fmt.Errorf("generate provider credential nonce: %w", err) }
	aad := []byte("subtitlehub/provider/" + provider + "/" + field + "/v1")
	ciphertext := aead.Seal(nil, nonce, []byte(value), aad)
	return envelopePrefix + m.ring.Current + ":" + base64.RawURLEncoding.EncodeToString(nonce) + ":" + base64.RawURLEncoding.EncodeToString(ciphertext), nil
}

func (m *Manager) open(provider, field, value string) (string, error) {
	if value == "" { return value, nil }
	if strings.HasPrefix(value,envelopeNamespace) && !strings.HasPrefix(value,envelopePrefix) { return "", errors.New("unsupported provider credential envelope version") }
	if !strings.HasPrefix(value, envelopePrefix) { return value, nil }
	parts := strings.Split(strings.TrimPrefix(value, envelopePrefix), ":")
	if len(parts) != 3 { return "", errors.New("provider credential envelope is malformed") }
	encodedKey, ok := m.ring.Keys[parts[0]]
	if !ok { return "", fmt.Errorf("provider encryption key version %q is unavailable", parts[0]) }
	key, err := base64.RawStdEncoding.DecodeString(encodedKey); if err != nil { return "", errors.New("provider encryption key is invalid") }
	nonce, err := base64.RawURLEncoding.DecodeString(parts[1]); if err != nil { return "", errors.New("provider credential nonce is malformed") }
	ciphertext, err := base64.RawURLEncoding.DecodeString(parts[2]); if err != nil { return "", errors.New("provider credential ciphertext is malformed") }
	block, err := aes.NewCipher(key); if err != nil { return "", err }
	aead, err := cipher.NewGCM(block); if err != nil { return "", err }
	if len(nonce) != aead.NonceSize() { return "", errors.New("provider credential nonce has an invalid size") }
	aad := []byte("subtitlehub/provider/" + provider + "/" + field + "/v1")
	plain, err := aead.Open(nil, nonce, ciphertext, aad)
	if err != nil { return "", errors.New("provider credential authentication failed") }
	return string(plain), nil
}

func (m *Manager) persist() error {
	if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
		return fmt.Errorf("create provider key directory: %w", err)
	}
	data, err := json.Marshal(m.ring)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(m.path), ".provider-keyring-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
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
	if err := os.Rename(name, m.path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(m.path))
	if err != nil {
		return err
	}
	defer dir.Close()
	if m.syncDirectoryFn != nil {
		return m.syncDirectoryFn(dir)
	}
	return dir.Sync()
}

func ContainsEncrypted(settings model.ProviderSettings) bool {
	for _, value := range providerValues(settings) {
		if IsEncryptedValue(value) { return true }
	}
	return false
}

func ContainsPlaintext(settings model.ProviderSettings) bool {
	for _, value := range providerValues(settings) {
		if value != "" && !IsEncryptedValue(value) { return true }
	}
	return false
}

func ValidateBackupKeyVersions(manifestPath, keyringPath string) error {
	info, err := os.Lstat(manifestPath)
	if err != nil { return fmt.Errorf("inspect backup manifest: %w", err) }
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 { return errors.New("backup manifest must be a private regular file (0600 or stricter)") }
	data, err := os.ReadFile(manifestPath)
	if err != nil { return fmt.Errorf("read backup manifest: %w", err) }
	var manifest struct {
		FormatVersion int `json:"format_version"`
		RequiredKeyIDs []string `json:"required_key_ids"`
		PlaintextCredentials bool `json:"plaintext_credentials"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil { return fmt.Errorf("decode backup manifest: %w", err) }
	if manifest.FormatVersion != 1 { return errors.New("unsupported backup manifest version") }
	if len(manifest.RequiredKeyIDs) == 0 { return nil }
	manager, err := Open(keyringPath, true)
	if err != nil { return err }
	for _, id := range manifest.RequiredKeyIDs {
		if _, ok := manager.ring.Keys[id]; !ok { return fmt.Errorf("backup requires unavailable provider key version %q", id) }
	}
	return nil
}

func IsEncryptedValue(value string) bool { return strings.HasPrefix(value,envelopeNamespace) }
func IsPlaintextValue(value string) bool { return value!="" && !IsEncryptedValue(value) }
func (m *Manager) SealProxyURL(value string) (string,error) {
	if value=="" { return "",nil }
	return m.seal("settings","proxy_url",value)
}
func (m *Manager) OpenProxyURL(value string) (string,error) {
	if value=="" { return "",nil }
	return m.open("settings","proxy_url",value)
}
func (m *Manager) RequiredKeyIDsForState(state model.State) []string {
	set:=make(map[string]bool)
	for _,id:=range m.RequiredKeyIDs(state.Providers){set[id]=true}
	if IsEncryptedValue(state.Settings.ProxyURL) {
		parts:=strings.Split(state.Settings.ProxyURL,":")
		if len(parts)==5 { set[parts[2]]=true }
	}
	result:=make([]string,0,len(set))
	for id:=range set { result=append(result,id) }
	return result
}

func (m *Manager) HasKeyVersion(id string) bool {
	_,ok:=m.ring.Keys[id]
	return ok
}
