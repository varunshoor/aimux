package worktree

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/testutil"
)

func TestNames(t *testing.T) {
	for _, tc := range []struct{ provider, model, level, want string }{
		{"claude", "opus", "max", "opus-max"},
		{"codex", "gpt-5.4", "xhigh", "gpt-5.4-xhigh"},
		{"opencode", "vendor/Model:1+p", "high", "model-1-p-high"},
		{"agy", "mock-high", "high", "mock-high"},
		{"codex", "", "", "codex-default"},
		{"claude", "../..", "", "claude-default"},
	} {
		got := forkStem(tc.provider, provider.Choice{ID: tc.model, Effort: tc.level})
		if got != tc.want || !ManagedName.MatchString(got+"-1") {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
	if !ManagedName.MatchString("fork-3984385853") {
		t.Fatal("legacy checkout lost")
	}
	for _, s := range []string{"../opus-1", "dir/opus-1", "name..foo-1", "a\nb-1", "-1", "foo-"} {
		if ManagedName.MatchString(s) {
			t.Fatalf("bad name %q", s)
		}
	}
}

func TestForkReservations(t *testing.T) {
	src := testutil.Repo(t)
	base := filepath.Join(os.Getenv("XDG_DATA_HOME"), "aimux", "worktrees")
	testutil.Git(t, src, "branch", "aimux/opus-max-1")
	testutil.Git(t, src, "update-ref", "refs/aimux/opus-max-2/base", "HEAD")
	testutil.WriteFile(t, filepath.Dir(base), "records/opus-max-3.json", "reserved")
	testutil.WriteFile(t, filepath.Dir(base), "recovery/opus-max-4/file", "archived")
	testutil.WriteFile(t, base, "opus-max-5/file", "in use")
	type result struct {
		dir string
		err error
	}
	done := make(chan result, 2)
	for range 2 {
		go func() { dir, err := reserveFork(base, src, "opus-max"); done <- result{dir, err} }()
	}
	got := map[string]bool{}
	for range 2 {
		r := <-done
		if r.err != nil {
			t.Fatal(r.err)
		}
		got[filepath.Base(r.dir)] = true
	}
	if !got["opus-max-6"] || !got["opus-max-7"] {
		t.Fatal(got)
	}
}
