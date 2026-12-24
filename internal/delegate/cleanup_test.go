package delegate

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/testutil"
	"github.com/varunshoor/aimux/internal/worktree"
)

func TestLegacyCleanup(t *testing.T) {
	src := testutil.Repo(t)
	t.Chdir(src)
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("TMUX", "")
	script := `#!/bin/sh
case "$1" in
display-message) echo /tmp/fixture ;;
list-panes) printf '\t\t%s\n' "$LIVE" ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	review := func(status string) worktree.Record {
		w, err := worktree.Fork(src, "claude", provider.Choice{})
		if err != nil {
			t.Fatal(err)
		}
		r, err := worktree.Load(filepath.Base(w.Root))
		if err != nil {
			t.Fatal(err)
		}
		r.TaskKey = TaskScope(src, "app") + "/" + rand.Text()
		r.Provider = "claude"
		if err = r.Save(); err != nil {
			t.Fatal(err)
		}
		task := Task{Key: r.TaskKey, Provider: r.Provider, Dir: w.Dir, Branch: r.Branch, ReviewOnly: true, Status: status, Result: "saved"}
		if err = task.save(); err != nil {
			t.Fatal(err)
		}
		return r
	}
	old, newer, running := review("failed"), review("completed"), review("running")
	pane := func(r worktree.Record) agent.Agent {
		return agent.Agent{JobState: "completed", Provider: r.Provider, Fork: agent.Lineage{TaskKey: r.TaskKey, Dir: r.Root, Branch: r.Branch, Parent: "%1"}}
	}
	if r, ok := DismissTarget(pane(old)); !ok || r != old {
		t.Fatal("missed legacy review")
	}
	if _, ok := DismissTarget(pane(running)); ok {
		t.Fatal("unverified legacy task")
	}
	wrong := pane(old)
	wrong.Fork.TaskKey = newer.TaskKey
	if _, ok := DismissTarget(wrong); ok {
		t.Fatal("wrong task")
	}
	single := review("completed")
	single.TaskKey = ""
	if err := single.Save(); err != nil {
		t.Fatal(err)
	}
	a := pane(single)
	if r, ok := DismissTarget(a); !ok || r != single {
		t.Fatal("missed MCP job")
	}
	a.JobState = ""
	if _, ok := DismissTarget(a); ok {
		t.Fatal("interactive fork")
	}
	if err := os.WriteFile(filepath.Join(single.Root, "edit"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LIVE", "/")
	if err := single.RemoveUnchanged(); err == nil || single.Validate() != nil {
		t.Fatal("removed changed worker")
	}
	t.Setenv("LIVE", old.Root)
	if CleanupNamed([]string{old.ID()}) == nil || old.Validate() != nil {
		t.Fatal("removed a live worker")
	}
	t.Setenv("LIVE", "/")
	if CleanupNamed([]string{running.ID()}) == nil || running.Validate() != nil {
		t.Fatal("removed a running worker")
	}
	if err := CleanupNamed([]string{old.ID()}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old.Root); !os.IsNotExist(err) || newer.Validate() != nil {
		t.Fatal("wrong target")
	}
	// A later swarm can reuse a freed name. Repeating an old cleanup
	// command must not remove a worker created by this version.
	replacement := review("completed")
	if replacement.ID() != old.ID() {
		t.Fatal("fixture did not reuse the original ID")
	}
	replacement.Swarm, replacement.Mode = "swarm:replacement", "review"
	if err := replacement.Save(); err != nil {
		t.Fatal(err)
	}
	if CleanupNamed([]string{old.ID()}) == nil || replacement.Validate() != nil {
		t.Fatal("removed a later swarm")
	}
	if task, err := LoadTask(old.TaskKey); err != nil || task.Result != "saved" {
		t.Fatal("lost history")
	}
}

func TestMCPRejectsSidebarCheckouts(t *testing.T) {
	src := testutil.Repo(t)
	w, err := worktree.Fork(src, "claude", provider.Choice{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := worktree.Load(filepath.Base(w.Root))
	if err != nil {
		t.Fatal(err)
	}
	r.Provider = "claude"
	r.TaskKey = TaskScope(src, "app") + "/" + rand.Text()
	c := Caller{dir: src}
	for _, swarm := range []bool{false, true} {
		if swarm {
			r.Swarm, r.Mode = "swarm:manual", "review"
		}
		if err := r.Save(); err != nil {
			t.Fatal(err)
		}
		j := job{Provider: r.Provider, Directory: w.Dir, Branch: r.Branch, Swarm: r.Swarm, Mode: r.Mode}
		if _, err := c.jobCheckout(j); err == nil {
			t.Fatalf("accepted a sidebar-created checkout for MCP operations: %+v", j)
		}
	}
	r.TaskKey = ""
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.jobCheckout(job{Provider: r.Provider, Directory: w.Dir, Branch: r.Branch, Swarm: r.Swarm, Mode: r.Mode}); err != nil {
		t.Fatal("rejected matching MCP worker", err)
	}
}
