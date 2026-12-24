// Package store resolves local paths and writes private application records.
package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Home resolves an absolute override or a path relative to the user's home.
func Home(env, sub string) string {
	if env != "" {
		if v := os.Getenv(env); filepath.IsAbs(v) {
			return v
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, sub)
}

// SameDir recognizes equivalent paths reported by tmux and the operating
// system.
// macOS resolves /var and /tmp to /private/... when tmux reports a pane path.
func SameDir(a, b string) bool {
	if a == b {
		return true
	}
	if !filepath.IsAbs(a) || !filepath.IsAbs(b) {
		return false
	}
	if filepath.Clean("/private"+a) != b && filepath.Clean("/private"+b) != a {
		return false
	}
	left, err := os.Stat(a)
	if err != nil {
		return false
	}
	right, err := os.Stat(b)
	return err == nil && os.SameFile(left, right)
}

// WriteJSON atomically replaces a private file in an existing directory.
func WriteJSON(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".record-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	err = errors.Join(err, tmp.Close())
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
