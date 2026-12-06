package app

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// secretsMode is the only acceptable mode for /data/secrets.json: the file holds
// the admin-scoped Jellyfin API key and the one-time bootstrap code.
const secretsMode os.FileMode = 0o600

// Secrets is the on-disk shape of /data/secrets.json. It is never written to
// SQLite, never returned by the API, and never logged.
type Secrets struct {
	JellyfinAPIKey     string     `json:"jellyfin_api_key,omitempty"`
	BootstrapCode      string     `json:"bootstrap_code,omitempty"`
	BootstrapCreatedAt *time.Time `json:"bootstrap_created_at,omitempty"`
	BootstrapUsedAt    *time.Time `json:"bootstrap_used_at,omitempty"`
}

// SecretStore owns /data/secrets.json.
type SecretStore struct {
	path string

	mu            sync.Mutex
	secrets       Secrets
	permTightened bool
}

// OpenSecretStore loads secrets.json, creating it when absent. Existing files
// with looser permissions are tightened to 0600; SetPermTightened reports that
// so the caller can log a warning without exposing contents.
//
// A file that exists but does not parse is an error: silently replacing it
// would throw away the API key.
func OpenSecretStore(path string) (*SecretStore, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("app: secrets path is required")
	}
	s := &SecretStore{path: path}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return nil, fmt.Errorf("app: create secrets directory: %w", err)
		}
		if err := s.persist(Secrets{}); err != nil {
			return nil, err
		}
		return s, nil
	case err != nil:
		return nil, fmt.Errorf("app: stat secrets file: %w", err)
	}

	if perm := info.Mode().Perm(); perm != secretsMode {
		if err := os.Chmod(path, secretsMode); err != nil {
			return nil, fmt.Errorf("app: tighten secrets file permissions: %w", err)
		}
		s.permTightened = true
	}

	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("app: read secrets file: %w", err)
	}
	if len(strings.TrimSpace(string(contents))) > 0 {
		if err := json.Unmarshal(contents, &s.secrets); err != nil {
			return nil, fmt.Errorf("app: parse secrets file %q: %w", path, err)
		}
	}
	return s, nil
}

// PermTightened reports whether an existing file had broader permissions and was
// repaired on open.
func (s *SecretStore) PermTightened() bool { return s.permTightened }

// Ready verifies the secrets file still exists with mode 0600.
func (s *SecretStore) Ready() error {
	info, err := os.Stat(s.path)
	if err != nil {
		return fmt.Errorf("app: stat secrets file: %w", err)
	}
	if perm := info.Mode().Perm(); perm != secretsMode {
		return fmt.Errorf("app: secrets file mode is %o, want %o", perm, secretsMode)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("app: secrets path is not a regular file")
	}
	return nil
}

// APIKey returns the stored Jellyfin API key, or "" when setup has not run.
func (s *SecretStore) APIKey() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.secrets.JellyfinAPIKey
}

// Snapshot returns a copy of the current secrets.
func (s *SecretStore) Snapshot() Secrets {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.secrets
}

// EnsureBootstrapCode creates a one-time bootstrap code when there is none, or
// when the previous one was already used. It returns true when a new code was
// generated.
func (s *SecretStore) EnsureBootstrapCode(now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.secrets.BootstrapCode != "" && s.secrets.BootstrapUsedAt == nil {
		return false, nil
	}
	code, err := NewBootstrapCode()
	if err != nil {
		return false, err
	}
	createdAt := now.UTC()
	s.secrets.BootstrapCode = code
	s.secrets.BootstrapCreatedAt = &createdAt
	s.secrets.BootstrapUsedAt = nil
	if err := s.persist(s.secrets); err != nil {
		return false, err
	}
	return true, nil
}

// RotateBootstrapCode replaces the bootstrap code unconditionally. Recovery path
// for a lost code before setup completes.
func (s *SecretStore) RotateBootstrapCode(now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	code, err := NewBootstrapCode()
	if err != nil {
		return "", err
	}
	createdAt := now.UTC()
	s.secrets.BootstrapCode = code
	s.secrets.BootstrapCreatedAt = &createdAt
	s.secrets.BootstrapUsedAt = nil
	if err := s.persist(s.secrets); err != nil {
		return "", err
	}
	return code, nil
}

// SetAPIKey stores the Jellyfin API key.
func (s *SecretStore) SetAPIKey(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.secrets.JellyfinAPIKey = key
	return s.persist(s.secrets)
}

// MarkBootstrapUsed consumes the bootstrap code so it cannot be replayed.
func (s *SecretStore) MarkBootstrapUsed(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	usedAt := now.UTC()
	s.secrets.BootstrapUsedAt = &usedAt
	return s.persist(s.secrets)
}

// VerifyBootstrapCode compares a candidate against the stored code in constant
// time, after normalizing case, spaces, and dashes.
func (s *SecretStore) VerifyBootstrapCode(candidate string) bool {
	s.mu.Lock()
	stored := s.secrets.BootstrapCode
	used := s.secrets.BootstrapUsedAt
	s.mu.Unlock()

	if stored == "" || used != nil {
		return false
	}
	return BootstrapCodesEqual(stored, candidate)
}

// persist writes the secrets atomically with 0600 permissions. A rename inside
// the same directory keeps a crash from leaving a truncated file.
func (s *SecretStore) persist(secrets Secrets) error {
	payload, err := json.MarshalIndent(secrets, "", "  ")
	if err != nil {
		return fmt.Errorf("app: encode secrets: %w", err)
	}
	payload = append(payload, '\n')

	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".secrets-*.json")
	if err != nil {
		return fmt.Errorf("app: create temporary secrets file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		// Remove is a no-op after a successful rename.
		_ = os.Remove(tmpName)
	}()

	if err := tmp.Chmod(secretsMode); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("app: set secrets permissions: %w", err)
	}
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("app: write secrets: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("app: sync secrets: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("app: close secrets: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("app: replace secrets file: %w", err)
	}
	if err := os.Chmod(s.path, secretsMode); err != nil {
		return fmt.Errorf("app: enforce secrets permissions: %w", err)
	}
	return nil
}

// bootstrapAlphabet omits characters that are easy to confuse when typed from a
// phone screen: 0/O and 1/I.
const bootstrapAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// bootstrapCodeLength is the number of random characters; 8 characters over a
// 32-symbol alphabet is 40 bits, plenty for a LAN-only first-run gate.
const bootstrapCodeLength = 8

// NewBootstrapCode returns a code formatted XXXX-XXXX.
func NewBootstrapCode() (string, error) {
	buf := make([]byte, bootstrapCodeLength)
	raw := make([]byte, bootstrapCodeLength)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("app: generate bootstrap code: %w", err)
	}
	for i, b := range raw {
		// 256 % 32 == 0, so masking the low five bits is unbiased.
		buf[i] = bootstrapAlphabet[b&31]
	}
	return string(buf[:4]) + "-" + string(buf[4:]), nil
}

// normalizeBootstrapCode removes dashes, spaces, and case differences.
func normalizeBootstrapCode(code string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(code)) {
		switch r {
		case '-', ' ', '\t':
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// BootstrapCodesEqual compares two codes in constant time. Hashing first keeps
// the comparison length-independent.
func BootstrapCodesEqual(stored, candidate string) bool {
	storedHash := sha256.Sum256([]byte(normalizeBootstrapCode(stored)))
	candidateHash := sha256.Sum256([]byte(normalizeBootstrapCode(candidate)))
	return subtle.ConstantTimeCompare(storedHash[:], candidateHash[:]) == 1
}
