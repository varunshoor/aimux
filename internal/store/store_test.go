package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteJSONReplacesPrivateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "task.json")
	for _, value := range []string{"initial task", "new"} {
		if err := WriteJSON(path, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := WriteJSON(path, make(chan int)); err == nil {
		t.Fatal("invalid JSON replaced the previous record")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != `"new"` {
		t.Fatalf("saved record = %q, error = %v", got, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0600 {
		t.Fatalf("permissions = %o, want 0600", mode)
	}
}

func TestHomeIgnoresRelativeOverride(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for value, want := range map[string]string{"": filepath.Join(home, "data"), "relative": filepath.Join(home, "data"), "/absolute": "/absolute"} {
		t.Setenv("AIMUX_TEST_HOME", value)
		if got := Home("AIMUX_TEST_HOME", "data"); got != want {
			t.Errorf("%q: got %q, want %q", value, got, want)
		}
	}
}
