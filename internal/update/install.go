package update

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const mirror = "https://synapfoundry.ai/static/mcp/"
const maxAssetSize = 128 << 20

// Asset finds the release asset installable on the current platform.
func (m Manifest) Asset() (string, string, error) {
	extension := ".tar.gz"
	if runtime.GOOS == "windows" {
		extension = ".zip"
	}
	version := strings.TrimPrefix(m.Version, "v")
	name := fmt.Sprintf("aidf_%s_%s_%s%s", version, runtime.GOOS, runtime.GOARCH, extension)
	base := mirror + "v" + version + "/"
	if m.BaseURL != base {
		return "", "", errors.New("unexpected release asset URL")
	}
	var checksum string
	for _, asset := range m.Assets {
		if asset.Name != name {
			continue
		}
		if checksum != "" {
			return "", "", fmt.Errorf("duplicate release asset: %s", name)
		}
		digest, err := hex.DecodeString(asset.SHA256)
		if err != nil || len(digest) != sha256.Size {
			return "", "", fmt.Errorf("invalid release asset SHA-256 format: %s", name)
		}
		checksum = asset.SHA256
	}
	if checksum == "" {
		return "", "", fmt.Errorf("no aidf v%s release asset for this platform", version)
	}
	return base + name, checksum, nil
}

// Install verifies the release asset and replaces the current binary.
// userAgent (from useragent.String) is sent with the download request.
func Install(ctx context.Context, m Manifest, userAgent string) error {
	url, checksum, err := m.Asset()
	if err != nil {
		return err
	}
	dest, err := os.Executable()
	if err != nil {
		return err
	}
	dest, err = filepath.EvalSymlinks(dest)
	if err != nil {
		return err
	}
	binary := "aidf"
	if runtime.GOOS == "windows" {
		binary = "aidf.exe"
	}
	return install(ctx, dest, url, checksum, binary, userAgent)
}

func install(ctx context.Context, dest, url, checksum, binary, userAgent string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	setUserAgent(req, userAgent)
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed (HTTP %d)", resp.StatusCode)
	}
	archive, err := os.CreateTemp("", "aidf-release-*")
	if err != nil {
		return err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(archive, hash), io.LimitReader(resp.Body, maxAssetSize+1))
	if err != nil {
		return err
	}
	if size > maxAssetSize || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), checksum) {
		return errors.New("release asset size or SHA-256 verification failed")
	}

	staged, err := os.CreateTemp(filepath.Dir(dest), ".aidf-update-*")
	if err != nil {
		return err
	}
	defer os.Remove(staged.Name())
	defer staged.Close()
	if err := extractBinary(archive, size, binary, staged); err != nil {
		return err
	}
	if err := staged.Chmod(0755); err != nil {
		return err
	}
	if err := staged.Sync(); err != nil {
		return err
	}
	if err := staged.Close(); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		// A running exe cannot be overwritten, so it is renamed twice, and dest is empty in between.
		// Catch signals so Ctrl+C or closing the console does not end the process in this window. If it is killed,
		// rename aidf.exe.old back to aidf.exe as described in docs/cli.md.
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
		defer signal.Stop(signals)
		backup := dest + ".old"
		if err := os.Remove(backup); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Rename(dest, backup); err != nil {
			return err
		}
		if err := os.Rename(staged.Name(), dest); err != nil {
			if restoreErr := os.Rename(backup, dest); restoreErr != nil {
				return fmt.Errorf("%w; failed to restore the previous executable: rename %s to %s: %w", err, backup, dest, restoreErr)
			}
			return err
		}
		return nil
	}
	return os.Rename(staged.Name(), dest)
}

func extractBinary(archive *os.File, size int64, binary string, dest io.Writer) error {
	if binary == "aidf.exe" {
		z, err := zip.NewReader(archive, size)
		if err != nil {
			return err
		}
		for _, entry := range z.File {
			if entry.Name != binary || !entry.Mode().IsRegular() {
				continue
			}
			f, err := entry.Open()
			if err != nil {
				return err
			}
			defer f.Close()
			return copyBinary(dest, f)
		}
	} else {
		z, err := gzip.NewReader(io.NewSectionReader(archive, 0, size))
		if err != nil {
			return err
		}
		defer z.Close()
		reader := tar.NewReader(z)
		for {
			entry, err := reader.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return err
			}
			if entry.Name == binary && entry.Typeflag == tar.TypeReg {
				return copyBinary(dest, reader)
			}
		}
	}
	return fmt.Errorf("release asset has no %s file", binary)
}

func copyBinary(dest io.Writer, src io.Reader) error {
	size, err := io.Copy(dest, io.LimitReader(src, maxAssetSize+1))
	if err != nil {
		return err
	}
	if size == 0 || size > maxAssetSize {
		return errors.New("invalid binary size")
	}
	return nil
}
