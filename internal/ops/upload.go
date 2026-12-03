package ops

import (
	"errors"
	"fmt"
	"os"
)

// MaxUploadBytes caps the upload file size.
const MaxUploadBytes = 100 << 20 // 100MB

// AccessError is returned when the upload path cannot be accessed (Lstat failed).
// The fix depends on where aidf is running, so adapters add the hint text.
type AccessError struct {
	Path string
	Err  error
}

func (e *AccessError) Error() string {
	return fmt.Sprintf("cannot access the file: %v", e.Err)
}

func (e *AccessError) Unwrap() error { return e.Err }

// ValidateUploadPath validates a path before upload: regular file only, rejects symlinks and directories, 100MB or less.
func ValidateUploadPath(path string) error {
	if path == "" {
		return errors.New("path is required")
	}
	fi, err := os.Lstat(path) // Lstat: look at the link itself without following it
	if err != nil {
		return &AccessError{Path: path, Err: err}
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return errors.New("symbolic links cannot be uploaded")
	}
	if fi.IsDir() {
		return errors.New("directories cannot be uploaded. Specify a file path")
	}
	if !fi.Mode().IsRegular() {
		return errors.New("only regular files can be uploaded")
	}
	if fi.Size() > MaxUploadBytes {
		return fmt.Errorf("file exceeds 100MB (%d bytes)", fi.Size())
	}
	return nil
}
