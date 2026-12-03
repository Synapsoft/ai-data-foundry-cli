package update

import (
	"fmt"
	"os"
	"path/filepath"
)

// Lock prevents concurrent updates from the same config directory.
// The OS releases the lock when the file is closed or the process exits.
func Lock(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, fmt.Errorf("could not acquire the update lock. Try again after the running update finishes: %w", err)
	}
	return f, nil
}
