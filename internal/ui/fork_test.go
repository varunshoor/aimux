package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/testutil"

	"github.com/charmbracelet/x/ansi"
)

func TestTree(t *testing.T) {
	l := agent.Lineage{Group: "group:%1", Title: "Billing fixes", Dir: "/tmp/with space"}
	if agent.DecodeLineage(l.Encode()) != l {
		t.Fatal("lineage roundtrip")
	}
	m := model{cols: 28, rows: 18, cursor: "%3"}
	m.Agents = agent.Group([]agent.Agent{
		{Pane: "%1", Provider: "claude", Fork: l},
		{Pane: "%2", Provider: "opencode", Label: "Standalone"},
		{Pane: "%3", Provider: "codex", Fork: l},
		{Pane: "%4", Provider: "codex", Fork: l, Number: 2},
	})
	m.Active = "%1"
	if m.Neighbor(1) != "%3" {
		t.Fatal("order")
	}
	v := strings.Split(ansi.Strip(m.View()), "\n")
	for i, want := range []string{"▾ billing-fixes", "claude-1", "codex-1", "codex-2", "Standalone"} {
		if !strings.HasSuffix(strings.TrimSpace(v[2+i]), want) {
			t.Fatal(v)
		}
	}
	if strings.TrimSpace(v[2]) != "▾ billing-fixes" {
		t.Fatal("header should have no provider")
	}
	m.toggleGroup()
	if len(m.treeRows()) != 2 || m.cursor != l.Group {
		t.Fatal("collapse failed")
	}
	if err := m.closeSelected(); err == nil {
		t.Fatal("must not kill group")
	}
	m.toggleGroup()
	if len(m.treeRows()) != 5 {
		t.Fatal("expand failed")
	}
}

func TestForkMenuGroupLabel(t *testing.T) {
	for _, handoff := range []bool{false, true} {
		f := &forkMenu{source: agent.Agent{Provider: "claude"}, title: "Can you fix the parser for me?", target: "codex", handoff: handoff}
		m := model{forkMenu: f, modal: true, cols: 72, rows: 20}
		if view := ansi.Strip(m.View()); !strings.Contains(view, "fix-parser") || strings.Contains(view, f.title) {
			t.Fatal(view)
		}
		f.title = "My parser project"
		f.source.Label = f.title
		if view := ansi.Strip(m.View()); !strings.Contains(view, f.title) {
			t.Fatal("manual name lost", view)
		}
	}
}

func TestForkFlags(t *testing.T) {
	f := forkMenu{source: agent.Agent{Provider: "claude"}, target: "claude", thread: "thread-123"}
	if !slices.Equal(f.flags("/child"), []string{"--resume", "thread-123", "--fork-session"}) {
		t.Fatal(f.flags("/child"))
	}
	f.target = "codex"
	if f.native(f.target) || len(f.flags("/child")) != 0 {
		t.Fatal("cross-provider reused id")
	}
	f.source.Provider = "codex"
	if !slices.Equal(f.flags("/child"), []string{"fork", "thread-123", "--cd", "/child"}) {
		t.Fatal(f.flags("/child"))
	}
	f.thread = ""
	f.excerpt = "previous task"
	for _, p := range provider.Names {
		f.target = p
		if f.native(p) {
			t.Fatal("no ID should use portable flow")
		}
		if !strings.Contains(strings.Join(f.flags("/child"), " "), "previous task") {
			t.Fatal(p)
		}
	}
}

func TestProviderSelection(t *testing.T) {
	for _, tc := range []struct {
		handoff     bool
		initial, up string
	}{
		{false, "codex", "claude"},
		{true, "claude", "grok"},
	} {
		f := &forkMenu{source: agent.Agent{Provider: "codex"}, handoff: tc.handoff, shared: tc.handoff, target: tc.initial}
		m := model{forkMenu: f, modal: true, cols: 74, rows: 22}
		for _, step := range []struct{ key, want string }{
			{"up", tc.up}, {"down", tc.initial}, {"k", tc.up}, {"j", tc.initial}, {" ", tc.initial},
		} {
			if m.forkKey(step.key) != nil || f.target != step.want || f.review || f.building {
				t.Fatalf("key %q moved to %q, want %q without starting", step.key, f.target, step.want)
			}
			line := "› " + shortcuts[slices.Index(provider.Names, step.want)]
			if !strings.Contains(ansi.Strip(m.View()), line) {
				t.Fatalf("missing focus %q in %s", line, m.View())
			}
		}
		if !f.shared {
			t.Error("shared checkout expected")
		}
		if tc.handoff && strings.Contains(m.View(), icons["codex"]) {
			t.Fatal("handoff offered its own source")
		}
	}
}

func TestEmptyReviewStartsWithoutPrompt(t *testing.T) {
	for _, handoff := range []bool{false, true} {
		for _, key := range []string{"enter", "n", "esc"} {
			f := &forkMenu{source: agent.Agent{Provider: "claude"}, target: "codex", review: true, shared: true, handoff: handoff}
			m := model{forkMenu: f, modal: true, cols: 70, rows: 20}
			m.Dir = t.TempDir()
			if !strings.Contains(m.View(), "Enter start without context") {
				t.Fatal(m.View())
			}
			cmd := m.forkKey(key)
			if key == "esc" {
				if cmd != nil || m.forkMenu != nil {
					t.Fatal("Escape must cancel")
				}
				continue
			}
			if cmd == nil || !f.building || len(f.flags(m.Dir)) != 0 {
				t.Fatalf("%s must launch without a prompt", key)
			}
			if msg := cmd().(forkReady); msg.err != nil || msg.tree.Dir != m.Dir {
				t.Fatal(msg)
			}
		}
	}
}

func TestDefaultNonGitFork(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	m := model{cursor: "%1"}
	m.Dir = t.TempDir()
	m.Agents = []agent.Agent{{Pane: "%1", Provider: "agy"}}
	m.openFork(false)
	if !m.forkMenu.noRepo || !m.forkMenu.shared {
		t.Fatal("offered an unavailable worktree")
	}
	m.forkKey(" ")
	if !m.forkMenu.shared {
		t.Fatal("toggled to an unavailable worktree")
	}
	m.Dir = testutil.Repo(t)
	m.openFork(false)
	if m.forkMenu.noRepo || m.forkMenu.shared {
		t.Fatal("repository should default to isolated worktree")
	}
}
