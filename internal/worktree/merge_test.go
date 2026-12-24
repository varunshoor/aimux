package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/testutil"
)

func setupTree(t *testing.T, src string) Record {
	t.Helper()
	w, err := Fork(src, "claude", provider.Choice{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Load(filepath.Base(w.Root))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func inspectTree(t *testing.T, r Record) Review {
	t.Helper()
	now, err := Load(r.ID())
	if err != nil {
		t.Fatal(err)
	}
	v, err := Changes(now)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func contents(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMergeDirtyParent(t *testing.T) {
	src := testutil.Repo(t)
	testutil.WriteFile(t, src, "sub dir/file", "staged\n")
	testutil.Git(t, src, "add", "sub dir/file")
	testutil.WriteFile(t, src, "sub dir/file", "unstaged\n")
	testutil.WriteFile(t, src, "extra", "from parent")
	r := setupTree(t, src)
	if got := inspectTree(t, r); len(got.Files) != 0 {
		t.Fatal(got.Files)
	}
	testutil.WriteFile(t, r.Root, "sub dir/file", "from fork\n")
	testutil.WriteFile(t, r.Root, "binary", string([]byte{0, 2, 9}))
	testutil.WriteFile(t, r.Root, "new [file]", "hello")
	testutil.Git(t, r.Root, "rm", "-q", "gone")
	v := inspectTree(t, r)
	if len(v.Files) != 4 {
		t.Fatal(v.Files)
	}
	if v.Preview(nil, true) == nil {
		t.Fatal("squash of dirty parent allowed")
	}
	testutil.WriteFile(t, src, "extra", "independent")
	if err := v.Integrate(map[string]bool{"sub dir/file": true, "new [file]": true}, false); err != nil {
		t.Fatal(err)
	}
	if contents(t, src, "sub dir/file") != "from fork\n" || contents(t, src, "new [file]") != "hello" || contents(t, src, "extra") != "independent" || testutil.Git(t, src, "show", ":sub dir/file") != "staged\n" {
		t.Fatal("incorrect selected delta")
	}
	if err := v.Integrate(nil, false); err == nil {
		t.Fatal("stale selection accepted")
	}
	v = inspectTree(t, r)
	if len(v.Files) != 2 {
		t.Fatal(v.Files)
	}
	if err := v.Integrate(nil, false); err != nil {
		t.Fatal(err)
	}
	if !absent(filepath.Join(src, "gone")) || contents(t, src, "binary") != contents(t, r.Root, "binary") {
		t.Fatal("missing binary or deletion")
	}
	v = inspectTree(t, r)
	if v.State() != "Integrated" {
		t.Fatal(v)
	}
	if err := v.safe(); err != nil {
		t.Fatal(err)
	}
}

func TestConflictAndStaleReview(t *testing.T) {
	src := testutil.Repo(t)
	r := setupTree(t, src)
	testutil.WriteFile(t, r.Root, "gone", "fork")
	testutil.WriteFile(t, r.Root, "new", "new")
	v := inspectTree(t, r)
	testutil.WriteFile(t, src, "gone", "parent")
	if v.Preview(nil, false) == nil || v.Integrate(nil, false) == nil || contents(t, src, "gone") != "parent" || !absent(filepath.Join(src, "new")) {
		t.Fatal("conflict not protected")
	}
	testutil.WriteFile(t, r.Root, "new", "updated")
	if v.Integrate(map[string]bool{"new": true}, false) == nil {
		t.Fatal("stale worktree accepted")
	}
}

func TestSquash(t *testing.T) {
	src := testutil.Repo(t)
	r := setupTree(t, src)
	testutil.WriteFile(t, r.Root, "new", "feature")
	testutil.Git(t, r.Root, "add", "new")
	testutil.Git(t, r.Root, "commit", "-qm", "test")
	if err := inspectTree(t, r).Integrate(nil, true); err != nil {
		t.Fatal(err)
	}
	if testutil.Git(t, src, "rev-list", "--count", "HEAD") != "2\n" || testutil.Git(t, src, "status", "--porcelain") != "" {
		t.Fatal("missing squash")
	}
}

func TestArchiveRestore(t *testing.T) {
	src := testutil.Repo(t)
	r := setupTree(t, src)
	testutil.WriteFile(t, r.Root, "gone", "staged")
	testutil.Git(t, r.Root, "add", "gone")
	testutil.WriteFile(t, r.Root, "gone", "local")
	testutil.WriteFile(t, r.Root, "ignored", "ignored")
	testutil.WriteFile(t, r.Root, "new", "untracked")
	v := inspectTree(t, r)
	free := func(Record) error { return nil }
	if err := v.Archive(false, free); err == nil {
		t.Fatal("unmerged archived by safe cleanup")
	}
	if err := v.Archive(true, func(Record) error { return errors.New("busy") }); err == nil {
		t.Fatal("busy pane ignored")
	}
	if err := v.Archive(true, free); err != nil {
		t.Fatal(err)
	}
	if !absent(r.Root) || strings.Contains(testutil.Git(t, src, "worktree", "list"), r.Root) || testutil.Git(t, src, "branch", "--list", r.Branch) != "" {
		t.Fatal("checkout not cleaned")
	}
	rows, err := List(src)
	if err != nil || len(rows) != 1 || rows[0].Archived.IsZero() {
		t.Fatal(rows, err)
	}
	if err = rows[0].Purge(src, 7*24*time.Hour); err == nil {
		t.Fatal("early expiry")
	}
	if err = rows[0].Restore(); err != nil {
		t.Fatal(err)
	}
	if contents(t, r.Root, "gone") != "local" || contents(t, r.Root, "ignored") != "ignored" || contents(t, r.Root, "new") != "untracked" || testutil.Git(t, r.Root, "show", ":gone") != "staged" {
		t.Fatal("restore lost files")
	}
	if after := inspectTree(t, r); after.Now != v.Now {
		t.Fatal(after.Now, v.Now)
	}
}

func TestNestedMergeAndBranchProtection(t *testing.T) {
	root := testutil.Repo(t)
	outer := setupTree(t, root)
	testutil.WriteFile(t, outer.Root, "feature", "first")
	inner := setupTree(t, outer.Root)
	testutil.WriteFile(t, inner.Root, "feature", "second")
	v := inspectTree(t, inner)
	if err := v.Integrate(nil, false); err != nil {
		t.Fatal(err)
	}
	if contents(t, outer.Root, "feature") != "second" || !absent(filepath.Join(root, "feature")) {
		t.Fatal("nested merge skipped its parent")
	}
	if err := CheckUnused(outer); err == nil || !strings.Contains(err.Error(), "nested fork") {
		t.Fatal("active child did not protect parent", err)
	}
	v = inspectTree(t, outer)
	testutil.Git(t, root, "switch", "-qc", "somewhere-else")
	if err := v.Integrate(nil, false); err == nil || !absent(filepath.Join(root, "feature")) {
		t.Fatal("wrote to wrong branch")
	}
}

func TestCleanupGuards(t *testing.T) {
	root := testutil.Repo(t)
	r := setupTree(t, root)
	v := inspectTree(t, r)
	free := func(Record) error { return nil }
	testutil.WriteFile(t, r.Root, "ignored", "local")
	if err := v.Archive(false, free); err == nil {
		t.Fatal("automatic cleanup of ignored data")
	}
	testutil.WriteFile(t, r.Root, "gone", "unreviewed")
	if err := v.Archive(true, free); err == nil {
		t.Fatal("archived a stale review")
	}
	testutil.WriteFile(t, r.Root, "gone", "staged only")
	testutil.Git(t, r.Root, "add", "gone")
	testutil.WriteFile(t, r.Root, "gone", "file")
	v = inspectTree(t, r)
	if err := v.safe(); err == nil {
		t.Fatal("ignored a distinct staged version")
	}
	if !Occupied(r.Root, []string{filepath.Join(r.Root, "some", "dir")}) || Occupied(r.Root, []string{r.Root + "2"}) {
		t.Fatal("pane path matching")
	}
}

func TestCleanupKeepsCommitsAfterIntegration(t *testing.T) {
	src := testutil.Repo(t)
	r := setupTree(t, src)
	testutil.WriteFile(t, r.Root, "change", "merged")
	if err := inspectTree(t, r).Integrate(nil, false); err != nil {
		t.Fatal(err)
	}
	// Both trees still match, but the branch now holds a separate commit.
	testutil.Git(t, r.Root, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-qm", "later work")
	free := func(Record) error { return nil }
	if err := inspectTree(t, r).Archive(false, free); err == nil || absent(r.Root) {
		t.Fatal("bulk cleanup removed a branch with new commits", err)
	}
}

func TestPurgeKeepsParentOfArchivedFork(t *testing.T) {
	src := lifecycleRepo(t)
	outer := setupTree(t, src)
	inner := setupTree(t, outer.Root)
	free := func(Record) error { return nil }
	for _, r := range []Record{inner, outer} {
		if err := inspectTree(t, r).Archive(true, free); err != nil {
			t.Fatal(err)
		}
		saved, err := Load(r.ID())
		if err != nil {
			t.Fatal(err)
		}
		saved.Archived = time.Now().UTC().Add(-8 * 24 * time.Hour)
		if err = saved.Save(); err != nil {
			t.Fatal(err)
		}
	}
	purge := func(r Record) error {
		saved, err := Load(r.ID())
		if err != nil {
			t.Fatal(err)
		}
		return saved.Purge(src, 7*24*time.Hour)
	}
	if err := purge(outer); err == nil || absent(outer.Backup()) {
		t.Fatal("purged the parent of a recoverable fork", err)
	}
	if err := purge(inner); err != nil {
		t.Fatal(err)
	}
	if err := purge(outer); err != nil {
		t.Fatal(err)
	}
}
