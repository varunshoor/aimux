package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorRedactsAndOnlyProbesLoginStatus(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("PATH", dir)
	t.Setenv("TMUX", "")
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("tmux", "#!/bin/sh\ncase $1 in -V) echo tmux 3.8a;; -N) echo 'new-window [-dE] [-e environment]\nselect-pane [-Z]\nresize-pane [-Z]\nswap-pane [-dZ]\njoin-pane [-dh]\nrespawn-pane [-e env]\nset-hook [-g]\nlist-panes [-f filter]';; *) exit 1;; esac\n")
	write("codex", "#!/bin/sh\nif [ \"$*\" = 'login status' ] && [ -z \"${OPENAI_API_KEY+x}\" ]; then echo 'Logged in using ChatGPT (private)' >&2; exit 0; fi\n: > "+filepath.Join(dir, "launched")+"\n")
	t.Setenv("OPENAI_API_KEY", "private")
	if err := os.Mkdir(filepath.Join(dir, "aimux"), 0700); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	write("aimux/config.toml", "[providers.private]\nexecutable='codex'\nargs=['private prompt']\n")
	if err := doctor(&buf); err != nil || strings.Contains(buf.String(), "private") || !strings.Contains(buf.String(), "codex installed") || !strings.Contains(buf.String(), "ChatGPT") {
		t.Fatal(buf.String(), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "launched")); !os.IsNotExist(err) {
		t.Error("ran provider")
	}
	buf.Reset()
	write("aimux/config.toml", "private prompt = 'secret'")
	if err := doctor(&buf); err == nil || strings.Contains(buf.String(), "secret") || strings.Contains(buf.String(), "private") {
		t.Fatal(buf.String(), err)
	}
}

func TestDoctorRejectsUnsupportedTmuxFlags(t *testing.T) {
	var out bytes.Buffer
	if checkCommands(&out, "new-window [-ade] [-e environment]\nselect-pane [-L]") ||
		!strings.Contains(out.String(), "new-window -E") ||
		!strings.Contains(out.String(), "select-pane -Z") ||
		!strings.Contains(out.String(), "Missing tmux command swap-pane") {
		t.Fatal(out.String())
	}
}
