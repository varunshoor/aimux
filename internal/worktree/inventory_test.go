package worktree

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/varunshoor/aimux/internal/testutil"
)

func TestInventoryFollowsGit(t *testing.T) {
	src := testutil.Repo(t)
	r := setupTree(t, src)
	testutil.Git(t, src, "worktree", "remove", r.Root)
	// Git leaves the branch and AIMux snapshot refs behind. Neither
	// should keep a removed worktree in the manager or startup sweep.
	refs := testutil.Git(t, src, "for-each-ref", r.ref(""))
	if refs == "" {
		t.Fatal("expected pinned launch snapshots")
	}
	if rows, err := List(src); err != nil || len(rows) != 0 {
		t.Fatalf("removed checkout still listed: %v %v", rows, err)
	}
	testutil.Git(t, src, "branch", "-d", r.Branch)
	testutil.WriteFile(t, r.Root, "unrelated", "keep")
	if managed, other, err := Inventory(src); err != nil || len(managed)+len(other) != 0 {
		t.Fatalf("stale metadata resurrected a checkout: %v %v %v", managed, other, err)
	}
	if _, err := Load(r.ID()); err != nil || refs != testutil.Git(t, src, "for-each-ref", r.ref("")) ||
		contents(t, r.Root, "unrelated") != "keep" {
		t.Fatal("inventory changed files or snapshot data")
	}
}

func TestInventoryKeepsUnmanagedWorktreesSeparate(t *testing.T) {
	src := testutil.Repo(t)
	managed := setupTree(t, src)
	moved := setupTree(t, src)
	dest := filepath.Join(t.TempDir(), "moved checkout")
	testutil.Git(t, src, "worktree", "move", moved.Root, dest)
	detached := filepath.Join(t.TempDir(), "detached\ncheckout")
	testutil.Git(t, src, "worktree", "add", "--detach", detached)
	rows, other, err := Inventory(managed.Root)
	if err != nil || len(rows) != 1 || rows[0] != managed || len(other) != 2 {
		t.Fatalf("unexpected inventory: %v %v %v", rows, other, err)
	}
	branches := map[string]string{}
	for _, w := range other {
		branches[w.Root] = w.Branch
	}
	for path, branch := range map[string]string{dest: moved.Branch, detached: ""} {
		root, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := branches[root]; !ok || got != branch {
			t.Fatalf("wrong Git worktree for %q: %v", path, branches)
		}
	}
}

func TestInventoryRequiresRecoveryDirectory(t *testing.T) {
	src := testutil.Repo(t)
	r := setupTree(t, src)
	if err := inspectTree(t, r).Archive(false, func(Record) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if rows, err := List(src); err != nil || len(rows) != 1 || rows[0].Archived.IsZero() {
		t.Fatalf("missing recovery: %v %v", rows, err)
	}
	if err := os.Rename(r.Backup(), r.Backup()+".moved"); err != nil {
		t.Fatal(err)
	}
	if rows, err := List(src); err != nil || len(rows) != 0 {
		t.Fatalf("offered a missing recovery copy: %v %v", rows, err)
	}
}
