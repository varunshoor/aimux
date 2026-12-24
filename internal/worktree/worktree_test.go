package worktree

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/testutil"
)

func TestForkWorkspace(t *testing.T) {
	src := testutil.Repo(t)
	testutil.WriteFile(t, src, "sub dir/file", "staged\n")
	testutil.Git(t, src, "add", "sub dir/file")
	testutil.WriteFile(t, src, "sub dir/file", "unstaged\n")
	testutil.WriteFile(t, src, "binary", string([]byte{0, 2, 255, 3}))
	testutil.Git(t, src, "rm", "-q", "gone")
	testutil.WriteFile(t, src, "new/fresh", "new")
	testutil.WriteFile(t, src, "ignored", "secret")
	if err := os.Symlink("fresh", filepath.Join(src, "new", "link")); err != nil {
		t.Fatal(err)
	}
	before := testutil.Git(t, src, "status", "--porcelain")
	w, err := Fork(filepath.Join(src, "sub dir"), "claude", provider.Choice{})
	if err != nil {
		t.Fatal(err)
	}
	if w.Dir != filepath.Join(w.Root, "sub dir") || testutil.Git(t, w.Dir, "branch", "--show-current") != w.Branch+"\n" {
		t.Fatal(w)
	}
	if got := testutil.Git(t, w.Root, "status", "--porcelain"); got != before {
		t.Errorf("status %q, want %q", got, before)
	}
	if got := testutil.Git(t, w.Root, "show", ":sub dir/file"); got != "staged\n" {
		t.Fatal(got)
	}
	for _, name := range []string{"sub dir/file", "new/fresh", "binary"} {
		a, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(w.Root, name))
		if err != nil || string(a) != string(b) {
			t.Fatal(name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(w.Root, "ignored")); !os.IsNotExist(err) {
		t.Fatal("copied ignored file")
	}
	if v, err := os.Readlink(filepath.Join(w.Root, "new/link")); err != nil || v != "fresh" {
		t.Fatal(err)
	}
	testutil.WriteFile(t, w.Dir, "file", "independent\n")
	if got := testutil.Git(t, src, "status", "--porcelain"); got != before {
		t.Errorf("source changed: %s", got)
	}
	if got, _ := os.ReadFile(filepath.Join(src, "sub dir/file")); string(got) != "unstaged\n" {
		t.Fatal("source modified")
	}
	if err := w.Rollback(); err != nil {
		t.Fatal(err)
	}
	if testutil.Git(t, src, "branch", "--list", "aimux/*") != "" {
		t.Fatal("branch leaked")
	}
}

func TestForkStartPreservesOriginalSnapshot(t *testing.T) {
	src := testutil.Repo(t)
	testutil.WriteFile(t, src, "sub dir/file", "staged\n")
	testutil.Git(t, src, "add", "sub dir/file")
	testutil.WriteFile(t, src, "sub dir/file", "unstaged\n")
	testutil.WriteFile(t, src, "extra", "original")
	anchor := setupTree(t, src)
	testutil.Git(t, src, "commit", "-qm", "advance parent")
	for _, dir := range []string{src, anchor.Root} {
		testutil.WriteFile(t, dir, "extra", "later")
		testutil.WriteFile(t, dir, "sub dir/file", "changed")
	}
	w, err := anchor.ForkStart(filepath.Join(anchor.Root, "sub dir"), "codex", provider.Choice{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Load(filepath.Base(w.Root))
	if err != nil || r.StartTree != anchor.StartTree || r.StartIndex != anchor.StartIndex || r.StartHead != anchor.StartHead {
		t.Fatalf("snapshot mismatch: %+v, %v", r, err)
	}
	if contents(t, w.Dir, "file") != "unstaged\n" || contents(t, w.Root, "extra") != "original" ||
		testutil.Git(t, w.Root, "show", ":sub dir/file") != "staged\n" {
		t.Fatal("original staged, unstaged or untracked content changed")
	}
	if err := w.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err = anchor.ForkStart(src, "codex", provider.Choice{}); err == nil {
		t.Fatal("accepted a directory outside the worker checkout")
	}
	testutil.Git(t, src, "update-ref", "-d", anchor.ref("start"))
	if _, err = anchor.ForkStart(anchor.Root, "codex", provider.Choice{}); err == nil {
		t.Fatal("accepted a missing snapshot")
	}
}

func TestBadSnapshotLeavesNoFork(t *testing.T) {
	src := testutil.Repo(t)
	nested := filepath.Join(src, "nested")
	if err := os.Mkdir(nested, 0755); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, nested, "init", "-q")
	testutil.WriteFile(t, nested, "notes", "local")
	before := testutil.Git(t, src, "worktree", "list")
	if _, err := Fork(src, "claude", provider.Choice{}); err == nil {
		t.Fatal("unexpected nested repository copy")
	}
	if testutil.Git(t, src, "worktree", "list") != before || testutil.Git(t, src, "branch", "--list", "aimux/*") != "" {
		t.Fatal("failed fork left resources behind")
	}
	if got, err := os.ReadFile(filepath.Join(nested, "notes")); err != nil || string(got) != "local" {
		t.Fatal("parent changed")
	}
}
