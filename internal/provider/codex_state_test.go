package provider

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCodexStateUsesNewestVersion(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	if got := codexState(); got != "" {
		t.Fatal(got)
	}
	for _, name := range []string{"state_9.sqlite", "state_10.sqlite", "state_old.sqlite"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got := codexState(); filepath.Base(got) != "state_10.sqlite" {
		t.Fatal(got)
	}
}
