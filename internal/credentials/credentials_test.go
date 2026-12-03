package credentials

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/zalando/go-keyring"
)

func newStore(t *testing.T) Store {
	t.Helper()
	t.Setenv("AIDF_API_KEY", "")
	t.Setenv("AIDF_API_KEY", "")
	return Store{FilePath: filepath.Join(t.TempDir(), "aidf", "credentials")}
}

func TestSaveUsesKeyringWhenAvailable(t *testing.T) {
	keyring.MockInit()
	s := newStore(t)

	src, err := s.Save("secret-1")
	if err != nil || src != SourceKeyring {
		t.Fatalf("Save = %q, %v; want keyring", src, err)
	}
	if _, err := os.Stat(s.FilePath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("must not create a file when saving to the keyring: %v", err)
	}
	key, src, err := s.Lookup()
	if err != nil || key != "secret-1" || src != SourceKeyring {
		t.Fatalf("Lookup = %q, %q, %v", key, src, err)
	}

	if removed, err := s.Delete(); err != nil || !removed {
		t.Fatalf("Delete: %v, removed=%v", err, removed)
	}
	if key, src, _ := s.Lookup(); key != "" || src != SourceNone {
		t.Errorf("key remains after delete: src=%q", src)
	}
	// With nothing to remove, removed is false, so logout does not claim it removed anything.
	if removed, err := s.Delete(); err != nil || removed {
		t.Errorf("second Delete: %v, removed=%v", err, removed)
	}
}

func TestSaveFallsBackToFileWhenKeyringFails(t *testing.T) {
	keyring.MockInitWithError(errors.New("no secret service"))
	s := newStore(t)

	src, err := s.Save("secret-2")
	if err != nil || src != SourceFile {
		t.Fatalf("Save = %q, %v; want file", src, err)
	}
	info, err := os.Stat(s.FilePath)
	if err != nil {
		t.Fatalf("file missing: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	key, src, err := s.Lookup()
	if err != nil || key != "secret-2" || src != SourceFile {
		t.Fatalf("Lookup = %q, %q, %v", key, src, err)
	}

	if removed, err := s.Delete(); err != nil || !removed {
		t.Fatalf("Delete: %v, removed=%v", err, removed)
	}
	if _, err := os.Stat(s.FilePath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("file remains after Delete")
	}
}

func TestLookupIgnoresLegacyADFPrefix(t *testing.T) {
	keyring.MockInit()
	s := newStore(t)
	t.Setenv("ADF_API_KEY", "legacy") // old prefix; the adf name is kept on purpose
	if key, src, err := s.Lookup(); err != nil || key != "" || src != SourceNone {
		t.Fatalf("ADF_API_KEY must not be read: %q, %q, %v", key, src, err)
	}
}

func TestEnvWinsOverStores(t *testing.T) {
	keyring.MockInit()
	s := newStore(t)
	if _, err := s.Save("stored"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AIDF_API_KEY", "legacy")
	t.Setenv("AIDF_API_KEY", "from-env")

	key, src, err := s.Lookup()
	if err != nil || key != "from-env" || src != SourceEnv {
		t.Fatalf("Lookup = %q, %q, %v", key, src, err)
	}
}
