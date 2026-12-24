package tmux

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPoolID(t *testing.T) {
	dir := t.TempDir()
	err := os.WriteFile(filepath.Join(dir, "tmux"), []byte("#!/bin/sh\nprintf '%s\\n' \"$SESSIONS\"\n"), 0700)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	for _, tc := range []struct {
		rows, want string
		conflict   bool
	}{
		{"$1 app 1", "", false},
		{"$1 app \n$2 _aimux 1", "$2", false},
		{"$3 _aimux ", "", true},
	} {
		t.Setenv("SESSIONS", tc.rows)
		got, err := PoolID()
		if got != tc.want || (err != nil) != tc.conflict {
			t.Errorf("sessions %q: got %q, %v", tc.rows, got, err)
		}
	}
}

func TestArguments(t *testing.T) {
	for path, want := range map[string]string{"/src/app": "/src/app", "/src/C#": "/src/C##", "/src/#(id)": "/src/##(id)", "/src/a;": `/src/a\;`, "/src/a;b": "/src/a;b"} {
		if got := Dir(path); got != want {
			t.Errorf("Dir(%q) = %q, want %q", path, got, want)
		}
	}
	t.Setenv("PATH", "/bin")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "/data;")
	if got := Environment(); !slices.Equal(got, []string{"-e", "PATH=/bin", "-e", "XDG_CONFIG_HOME=", "-e", `XDG_DATA_HOME=/data\;`}) {
		t.Error(got)
	}
}
