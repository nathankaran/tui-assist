package ta

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/zalando/go-keyring"
)

const (
	keyringService     = "tui-assist"
	keyringUserKey     = "username"
	keyringPasswordKey = "password"
)

// Credentials holds a student's TeachAssist login credentials.
type Credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// CredentialStore loads, saves, and clears credentials across environment
// variables, the Linux system keyring (Secret Service), and a 0600 fallback file.
type CredentialStore struct {
	FallbackPath string
	KeyringGet   func(service, user string) (string, error)
	KeyringSet   func(service, user, password string) error
	KeyringDel   func(service, user string) error
	Getenv       func(key string) string
}

// DefaultCredentialsPath returns `~/.config/tui-assist/credentials.json` (via os.UserConfigDir).
func DefaultCredentialsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tui-assist", "credentials.json"), nil
}

// DefaultCredentialStore returns a CredentialStore configured with os.Getenv,
// github.com/zalando/go-keyring, and DefaultCredentialsPath.
func DefaultCredentialStore() (*CredentialStore, error) {
	p, err := DefaultCredentialsPath()
	if err != nil {
		return nil, err
	}
	return &CredentialStore{
		FallbackPath: p,
		KeyringGet:   keyring.Get,
		KeyringSet:   keyring.Set,
		KeyringDel:   keyring.Delete,
		Getenv:       os.Getenv,
	}, nil
}

// LoadCredentials resolves TeachAssist credentials in priority order:
//  1. TA_USERNAME & TA_PASSWORD environment variables (source "env")
//  2. Linux system keyring via go-keyring (source "keyring")
//  3. Fallback 0600 JSON file at ~/.config/tui-assist/credentials.json (source "file")
//
// Returns (nil, "", nil) if no credentials are stored anywhere.
func LoadCredentials() (*Credentials, string, error) {
	store, err := DefaultCredentialStore()
	if err != nil {
		return nil, "", err
	}
	return store.Load()
}

// SaveCredentials stores credentials in the Linux system keyring, falling back
// cleanly to a 0600 JSON file if no Secret Service daemon is available.
func SaveCredentials(creds Credentials) error {
	store, err := DefaultCredentialStore()
	if err != nil {
		return err
	}
	return store.Save(creds)
}

// ClearCredentials removes saved credentials from both the system keyring and
// the fallback credentials file.
func ClearCredentials() error {
	store, err := DefaultCredentialStore()
	if err != nil {
		return err
	}
	return store.Clear()
}

// Load resolves credentials using the store's configured backends.
func (s *CredentialStore) Load() (*Credentials, string, error) {
	// 1. Environment variables
	if s.Getenv != nil {
		user := strings.TrimSpace(s.Getenv("TA_USERNAME"))
		pass := s.Getenv("TA_PASSWORD")
		if user != "" && pass != "" {
			return &Credentials{Username: user, Password: pass}, "env", nil
		}
	}

	// 2. System keyring
	if s.KeyringGet != nil {
		user, uErr := s.KeyringGet(keyringService, keyringUserKey)
		pass, pErr := s.KeyringGet(keyringService, keyringPasswordKey)
		if uErr == nil && pErr == nil && strings.TrimSpace(user) != "" && pass != "" {
			return &Credentials{Username: strings.TrimSpace(user), Password: pass}, "keyring", nil
		}
	}

	// 3. Fallback 0600 file
	if s.FallbackPath != "" {
		data, err := os.ReadFile(s.FallbackPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, "", nil
			}
			return nil, "", err
		}
		var creds Credentials
		if err := json.Unmarshal(data, &creds); err != nil {
			return nil, "", err
		}
		creds.Username = strings.TrimSpace(creds.Username)
		if creds.Username != "" && creds.Password != "" {
			return &creds, "file", nil
		}
	}

	return nil, "", nil
}

// Save tries the system keyring first and falls back to the 0600 JSON file on error.
func (s *CredentialStore) Save(creds Credentials) error {
	creds.Username = strings.TrimSpace(creds.Username)
	if creds.Username == "" || creds.Password == "" {
		return errors.New("username and password are required")
	}

	if s.KeyringSet != nil {
		uErr := s.KeyringSet(keyringService, keyringUserKey, creds.Username)
		pErr := s.KeyringSet(keyringService, keyringPasswordKey, creds.Password)
		if uErr == nil && pErr == nil {
			// Remove stale fallback file if keyring succeeded.
			if s.FallbackPath != "" {
				_ = os.Remove(s.FallbackPath)
			}
			return nil
		}
	}

	if s.FallbackPath == "" {
		return errors.New("no credential storage backend available")
	}

	dir := filepath.Dir(s.FallbackPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".credentials-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, s.FallbackPath)
}

// Clear removes stored credentials from both keyring and fallback file.
func (s *CredentialStore) Clear() error {
	if s.KeyringDel != nil {
		_ = s.KeyringDel(keyringService, keyringUserKey)
		_ = s.KeyringDel(keyringService, keyringPasswordKey)
	}
	if s.FallbackPath != "" {
		err := os.Remove(s.FallbackPath)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
