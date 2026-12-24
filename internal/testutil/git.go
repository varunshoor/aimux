// Package testutil creates disposable Git repositories for integration tests.
package testutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Repo creates a committed fixture with an isolated Git configuration and data
// directory.
func Repo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	Git(t, root, "init", "-q")
	Git(t, root, "config", "user.name", "Test")
	Git(t, root, "config", "user.email", "test@example.invalid")
	WriteFile(t, root, "sub dir/file", "base\n")
	WriteFile(t, root, "binary", string([]byte{0, 1, 3}))
	WriteFile(t, root, "gone", "file")
	WriteFile(t, root, ".gitignore", "ignored\n")
	Git(t, root, "add", ".")
	Git(t, root, "commit", "-qm", "base")
	return root
}

// Git runs Git in the fixture and fails the test on error.
func Git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	// Tests can run from a Git hook. Never touch the repository it points to.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return slices.Contains([]string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_PREFIX", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES"}, name)
	})
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// WriteFile creates a file and any missing parent directories in a fixture.
func WriteFile(t *testing.T, dir, name, s string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0644); err != nil {
		t.Fatal(err)
	}
}
