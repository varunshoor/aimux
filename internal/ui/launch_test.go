package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectIdentity(t *testing.T) {
	name, id := projectIdentity("/one/app")
	other, otherID := projectIdentity("/two/app")
	if name == other || id == otherID || !strings.HasPrefix(name, "aimux-app-") {
		t.Fatalf("independent directories shared a session: %s %s", name, other)
	}
	for _, path := range []string{"/", "/a.b:c #; $HOME", "/中文", "/" + strings.Repeat("ab", 100)} {
		n, _ := projectIdentity(path)
		if unsafeSessionChars.MatchString(n) || len(n) > 50 {
			t.Error(n)
		}
	}
	if sid, err := projectSession("$3  "+name, name, id); err == nil || sid != "" {
		t.Fatal("accepted unrelated session")
	}
	if sid, err := projectSession("$7 "+otherID+" "+other+"\n$5 "+id+" renamed project", name, id); err != nil || sid != "$5" {
		t.Fatal(sid, err)
	}
	if sid, err := projectSession("$1  "+name+"-test", name, id); err != nil || sid != "" {
		t.Fatal(sid, err)
	}
}

func TestLaunchOutsideTmux(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	for _, args := range [][]string{nil, {"open"}, {"reload"}} {
		if err := Run(args); err == nil || !strings.Contains(err.Error(), "install tmux") {
			t.Fatal(args, err)
		}
	}
	if err := Run([]string{"sidebar"}); err == nil || !strings.Contains(err.Error(), "inside a tmux") {
		t.Fatal(err)
	}
	t.Setenv("TMUX", "/tmp/fixture,1,0")
	if err := Run(nil); err == nil || !strings.Contains(err.Error(), "inside a tmux") {
		t.Fatal("attempted nested launch", err)
	}
	t.Setenv("TMUX", "")
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	stdin := os.Stdin
	defer func() { os.Stdin = stdin }()
	os.Stdin = f
	if err := Run(nil); err == nil || !strings.Contains(err.Error(), "interactive terminal") {
		t.Fatal(err)
	}
}
