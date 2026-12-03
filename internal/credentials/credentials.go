// Package credentials finds and stores the aidf CLI API key.
// Lookup order is environment variable > OS keyring > file. The key value never appears in any message.
package credentials

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/zalando/go-keyring"
)

// Source is where the key came from or was stored.
type Source string

const (
	SourceNone    Source = ""
	SourceEnv     Source = "env"
	SourceKeyring Source = "keyring"
	SourceFile    Source = "file"
)

const (
	keyringService = "aidf"
	keyringUser    = "api_key"
)

// Store combines the keyring and the file fallback. FilePath is <UserConfigDir>/aidf/credentials.
type Store struct {
	FilePath string
}

type fileContent struct {
	APIKey string `json:"api_key"`
}

// Lookup returns the key and its source. If it is nowhere, SourceNone with a nil error.
// Keyring errors count as "none": environments without a keyring, like headless Linux, are common, and the file is the answer there.
func (s Store) Lookup() (string, Source, error) {
	if k := config.Env("API_KEY"); k != "" {
		return k, SourceEnv, nil
	}
	if k, err := keyring.Get(keyringService, keyringUser); err == nil && k != "" {
		return k, SourceKeyring, nil
	}
	b, err := os.ReadFile(s.FilePath)
	if errors.Is(err, fs.ErrNotExist) {
		return "", SourceNone, nil
	}
	if err != nil {
		return "", SourceNone, fmt.Errorf("cannot read the credentials file: %w", err)
	}
	var c fileContent
	if err := json.Unmarshal(b, &c); err != nil {
		return "", SourceNone, fmt.Errorf("invalid credentials file format (%s)", s.FilePath)
	}
	if c.APIKey == "" {
		return "", SourceNone, nil
	}
	return c.APIKey, SourceFile, nil
}

// Save stores in the keyring first and falls back to a file (0600) on failure. It returns where it was stored.
// After saving to the keyring, an old file is removed; otherwise a stale key would come back after the keyring entry is deleted.
func (s Store) Save(key string) (Source, error) {
	if err := keyring.Set(keyringService, keyringUser, key); err == nil {
		if err := removeIfExists(s.FilePath); err != nil {
			return SourceKeyring, err
		}
		return SourceKeyring, nil
	}
	if err := os.MkdirAll(filepath.Dir(s.FilePath), 0o700); err != nil {
		return SourceNone, err
	}
	b, err := json.Marshal(fileContent{APIKey: key})
	if err != nil {
		return SourceNone, err
	}
	f, err := os.OpenFile(s.FilePath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return SourceNone, err
	}
	// OpenFile's mode does not apply to an existing file, so narrow the permissions again.
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return SourceNone, err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return SourceNone, err
	}
	if err := f.Close(); err != nil {
		return SourceNone, err
	}
	return SourceFile, nil
}

// Delete removes the key from both the keyring and the file. It is not an error if neither exists. removed reports whether anything was actually removed.
func (s Store) Delete() (removed bool, err error) {
	// Without a keyring there is nothing to remove, so ignore the error and move on to deleting the file.
	if keyring.Delete(keyringService, keyringUser) == nil {
		removed = true
	}
	if err := os.Remove(s.FilePath); err == nil {
		removed = true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return removed, err
	}
	return removed, nil
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
