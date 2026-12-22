// Package depot holds the file operations shared by the commands that publish into a push depot.
package depot

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
)

// HashFile returns the hex-encoded SHA-256 hash of the file at path.
func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// CopyBinary copies src to dst with mode 0755, creating dst's directory. The filename in the depot
// is the one the client installs, so it is dst's to choose and need not match the depot entry.
func CopyBinary(src, dst string) error {
	srcFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer srcFile.Close()
	return replaceFile(dst, srcFile, 0755)
}

// WriteFile writes data to dst with mode 0644, creating dst's directory.
func WriteFile(dst string, data []byte) error {
	return replaceFile(dst, bytes.NewReader(data), 0644)
}

// replaceFile puts the content of r at dst by renaming a finished temp file from the same directory,
// so a reader sees the old file or the new one, never a partial one.
func replaceFile(dst string, r io.Reader, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".push-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // a no-op once renamed

	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}
