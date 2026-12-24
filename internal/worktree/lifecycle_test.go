package worktree

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/testutil"
)

func lifecycleRepo(t *testing.T) string {
	t.Helper()
	src := testutil.Repo(t)
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("PARKED", "")
	t.Setenv("LIVE", "/")
	script := `#!/bin/sh
case "$1" in
display-message) if [ "$3" = '#{pid}' ]; then echo 123; else echo /tmp/fixture; fi ;;
list-panes) printf '\t%s\t%s\n' "$PARKED" "$LIVE" ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return src
}

func swarmTree(t *testing.T, src string) Record {
	t.Helper()
	r := setupTree(t, src)
	r.Mode, r.Swarm, r.Socket, r.Server, r.Owner = "review", "swarm:test", "/tmp/fixture", "123", "$1"
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestInteractiveCleanup(t *testing.T) {
	src := lifecycleRepo(t)
	testutil.WriteFile(t, src, "extra", "inherited")
	r := setupTree(t, src)
	r.Provider, r.Socket, r.Server, r.Owner = "claude", "/tmp/fixture", "123", "$1"
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	a := agent.Agent{Pane: "%9", PID: "75", Provider: r.Provider, Fork: agent.Lineage{
		Name: r.ID(), Branch: r.Branch, Dir: r.Root, Group: "group:" + r.ID(),
	}}
	if got, ok := InteractiveCleanup("$1", a); !ok || got.Record != r || !got.UnchangedSinceLaunch() {
		t.Fatal("missing standalone worktree", got)
	}
	a.Fork.Parent = "%7"
	a.Label = "renamed"
	if _, ok := InteractiveCleanup("$1", a); !ok {
		t.Fatal("missed renamed fork")
	}
	if _, ok := InteractiveCleanup("$2", a); ok {
		t.Fatal("other project")
	}
	for _, change := range []func(*agent.Agent){
		func(a *agent.Agent) { a.Fork.Name = "" },
		func(a *agent.Agent) { a.Fork.Handoff = true },
		func(a *agent.Agent) { a.JobState = "completed" },
		func(a *agent.Agent) { a.Fork.TaskKey = "task" },
		func(a *agent.Agent) { a.Fork.Swarm = "swarm:1" },
		func(a *agent.Agent) { a.Fork.Dir = src },
		func(a *agent.Agent) { a.Provider = "codex" },
	} {
		other := a
		change(&other)
		if _, ok := InteractiveCleanup("$1", other); ok {
			t.Fatalf("offered removal to unrelated agent %+v", other)
		}
	}
	t.Setenv("PARKED", base64.RawURLEncoding.EncodeToString([]byte(r.Root)))
	if _, ok := InteractiveCleanup("$1", a); ok {
		t.Fatal("another pane is using this checkout")
	}
	t.Setenv("PARKED", "")
	testutil.WriteFile(t, r.Root, "ignored", "keep")
	if _, ok := InteractiveCleanup("$1", a); ok {
		t.Fatal("offered deletion with ignored files")
	}
	if err := os.Remove(filepath.Join(r.Root, "ignored")); err != nil {
		t.Fatal(err)
	}
	requirePrompt := func(reason string) Review {
		t.Helper()
		v, ok := InteractiveCleanup("$1", a)
		if !ok || v.UnchangedSinceLaunch() || r.RemoveUnchanged() == nil {
			t.Fatal("expected confirmation for", reason)
		}
		return v
	}
	testutil.WriteFile(t, r.Root, "untracked", "keep")
	requirePrompt("untracked file")
	if err := os.Remove(filepath.Join(r.Root, "untracked")); err != nil {
		t.Fatal(err)
	}
	// The working files are identical to launch in both cases below.
	testutil.Git(t, r.Root, "add", "extra")
	requirePrompt("staging an inherited file")
	testutil.Git(t, r.Root, "reset", "-q", "HEAD", "--", "extra")
	testutil.Git(t, r.Root, "commit", "--allow-empty", "-qm", "new commit")
	review := requirePrompt("new commit")
	// A later approval must fail if the target changed while the user
	// was reading the prompt. The same branch and name are insufficient.
	now := r
	now.Requested = true
	if err := now.Save(); err != nil {
		t.Fatal(err)
	}
	if _, ok := InteractiveCleanup("$1", a); ok || review.Archive(true, CheckUnused) == nil || now.Validate() != nil {
		t.Fatal("stale approval removed a protected checkout")
	}
}

func TestCloseUnchangedSwarm(t *testing.T) {
	src := lifecycleRepo(t)
	testutil.WriteFile(t, src, "gone", "staged")
	testutil.Git(t, src, "add", "gone")
	testutil.WriteFile(t, src, "gone", "unstaged")
	testutil.WriteFile(t, src, "extra", "inherited")
	r := swarmTree(t, src)
	standalone := setupTree(t, src)
	a := agent.Lineage{Branch: r.Branch, Dir: r.Root, Swarm: r.Swarm}
	cfg := config.Defaults().Worktrees
	if !cfg.AutoCleanup {
		t.Fatal("cleanup disabled by default")
	}
	if got := AfterClose(config.Worktrees{}, []agent.Lineage{a}); got != (Summary{}) {
		t.Fatal(got)
	}
	t.Setenv("PARKED", base64.RawURLEncoding.EncodeToString([]byte(r.Root)))
	if got := AfterClose(cfg, []agent.Lineage{a}); got.Kept != 1 {
		t.Fatal(got)
	}
	t.Setenv("PARKED", "")
	t.Setenv("LIVE", filepath.Join(r.Root, "sub dir"))
	if got := Reconcile([]Record{r, standalone}, cfg.Retention()); got != (Summary{Kept: 1}) {
		t.Fatal(got)
	}
	t.Setenv("LIVE", "/")
	if got := AfterClose(cfg, []agent.Lineage{a, a}); got != (Summary{Removed: 1}) {
		t.Fatal(got)
	}
	if !absent(r.Root) || !absent(r.Backup()) || !absent(r.path()) || standalone.Validate() != nil ||
		testutil.Git(t, src, "for-each-ref", "refs/heads/"+r.Branch, r.ref("")) != "" ||
		contents(t, src, "extra") != "inherited" || contents(t, src, "gone") != "unstaged" {
		t.Fatal("bad cleanup scope")
	}
}

func TestSessionClosedAndStartup(t *testing.T) {
	src := lifecycleRepo(t)
	r := swarmTree(t, src)
	r.Mode = "compete"
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	other := swarmTree(t, src)
	other.Owner = "$2"
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][3]string{{r.Owner, r.Socket, "456"}, {r.Owner, "/other", r.Server}} {
		if err := SessionClosed(args[0], args[1], args[2]); err != nil || absent(r.Root) {
			t.Fatal(err)
		}
	}
	if err := SessionClosed(r.Owner, r.Socket, r.Server); err != nil || !absent(r.Root) || other.Validate() != nil {
		t.Fatal(err)
	}
	if got := Reconcile([]Record{other}, 24*time.Hour); got.Removed != 1 {
		t.Fatal(got)
	}
}

func TestProtectSwarmWork(t *testing.T) {
	src := lifecycleRepo(t)
	for _, kind := range []string{"untracked", "ignored", "staged", "commit", "hidden", "requested", "other server", "missing socket", "nested", "invalid pane"} {
		t.Run(kind, func(t *testing.T) {
			r := swarmTree(t, src)
			switch kind {
			case "untracked", "ignored":
				testutil.WriteFile(t, r.Root, kind, "keep")
			case "staged":
				testutil.WriteFile(t, r.Root, "gone", "keep")
				testutil.Git(t, r.Root, "add", "gone")
				testutil.WriteFile(t, r.Root, "gone", "file")
			case "commit":
				testutil.Git(t, r.Root, "commit", "--allow-empty", "-qm", "keep")
			case "hidden":
				testutil.Git(t, r.Root, "update-index", "--assume-unchanged", "gone")
				testutil.WriteFile(t, r.Root, "gone", "secret")
			case "requested":
				r.Requested = true
			case "missing socket":
				r.Socket = ""
			case "other server":
				r.Socket = "/other"
			case "nested":
				setupTree(t, r.Root)
			case "invalid pane":
				t.Setenv("PARKED", "!")
			}
			if err := r.Save(); err != nil {
				t.Fatal(err)
			}
			if got := Reconcile([]Record{r}, 24*time.Hour); got.Removed+got.Archived != 0 || r.Validate() != nil {
				t.Fatal(got)
			}
		})
	}
}

func TestIntegrationRetention(t *testing.T) {
	for _, kind := range []string{"expire", "backup edited", "parent changed", "restore", "discard", "legacy", "new commit"} {
		t.Run(kind, func(t *testing.T) {
			src := lifecycleRepo(t)
			r := setupTree(t, src)
			r.Socket = "/tmp/fixture"
			if err := r.Save(); err != nil {
				t.Fatal(err)
			}
			testutil.WriteFile(t, r.Root, "change", "merged")
			v := inspectTree(t, r)
			run := func() Summary {
				current, err := Load(r.ID())
				if err != nil {
					t.Fatal(err)
				}
				return Reconcile([]Record{current}, 7*24*time.Hour)
			}
			if kind == "discard" {
				if err := v.Archive(true, CheckUnused); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := v.Integrate(nil, false); err != nil {
					t.Fatal(err)
				}
				if kind == "new commit" {
					testutil.Git(t, r.Root, "commit", "--allow-empty", "-qm", "keep")
					if got := run(); got.Archived != 0 || absent(r.Root) {
						t.Fatal(got)
					}
					return
				}
				if got := run(); got.Archived != 1 {
					t.Fatal(got)
				}
			}
			if got := run(); got.Purged != 0 || absent(r.Backup()) {
				t.Fatal(got)
			}
			saved, err := Load(r.ID())
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "restore":
				if err = saved.Restore(); err != nil {
					t.Fatal(err)
				}
				if got := run(); got.Archived != 0 || absent(r.Root) {
					t.Fatal(got)
				}
				return
			case "backup edited":
				testutil.WriteFile(t, saved.Backup(), "change", "edited")
			case "parent changed":
				testutil.WriteFile(t, src, "change", "modified")
			case "legacy":
				saved.ArchiveDigest = ""
			}
			saved.Archived = time.Now().UTC().Add(-8 * 24 * time.Hour)
			if err = saved.Save(); err != nil {
				t.Fatal(err)
			}
			if got := run(); (got.Purged == 1) != (kind == "expire") || absent(r.Backup()) != (kind == "expire") {
				t.Fatal(got)
			}
		})
	}
}
