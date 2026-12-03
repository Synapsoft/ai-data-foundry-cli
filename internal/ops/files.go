package ops

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// WriteFileAtomic writes with fill to a temp file in path's directory, then renames it to path.
// On failure the temp file is removed, so no half-written file is left at path. An existing file is replaced.
// The directory is created if missing. It returns the byte count fill returned.
func WriteFileAtomic(path string, fill func(w io.Writer) (int64, error)) (int64, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, fmt.Errorf("failed to create directory: %w", err)
	}
	f, err := os.CreateTemp(dir, ".aidf-*.tmp")
	if err != nil {
		return 0, fmt.Errorf("failed to create file: %w", err)
	}
	tmp := f.Name()
	n, ferr := fill(f)
	if cerr := f.Close(); ferr == nil && cerr != nil {
		ferr = fmt.Errorf("failed to write file: %w", cerr)
	}
	if ferr == nil {
		if err := os.Rename(tmp, path); err != nil {
			ferr = fmt.Errorf("failed to save file: %w", err)
		}
	}
	if ferr != nil {
		_ = os.Remove(tmp)
		return 0, ferr
	}
	return n, nil
}
