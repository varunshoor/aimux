package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/worktree"

	"github.com/charmbracelet/x/ansi"
)

func TestSingleSurvivor(t *testing.T) {
	m := model{cols: 28, rows: 16, folded: map[string]bool{"group:%1": true}}
	m.Agents = []agent.Agent{{Pane: "%3", Provider: "codex", Fork: agent.Lineage{Group: "group:%1", Title: "Billing", Dir: "/fork"}}}
	m.cursor = "%3"
	m.toggleGroup()
	if rows := m.treeRows(); len(rows) != 1 || rows[0].heading || m.cursor != "%3" || m.agentTitle(0) != "Billing" || strings.Contains(m.View(), "└─") || m.Agents[0].Directory("") != "/fork" {
		t.Fatal(m.View())
	}
}

func TestWorktreeManagerSeparatesGitOnlyAndArchived(t *testing.T) {
	p := &treePage{entries: []treeEntry{
		{Review: worktree.Review{Record: worktree.Record{Root: "/external", Branch: "test"}}, problem: "Manage this worktree with Git."},
		{Review: worktree.Review{Record: worktree.Record{Root: "/worktrees/test-1", Archived: time.Now()}}},
	}}
	m := model{trees: p, cols: 110, rows: 24}
	for _, key := range []string{"m", "enter", "x", "d"} {
		m.treeKey(key)
		if p.merge || p.confirm != "" || p.diff != "" {
			t.Fatalf("offered %s for an unmanaged worktree", key)
		}
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "1 linked · 1 archived") || !strings.Contains(view, "Git only") ||
		strings.Count(view, p.entries[0].problem) != 1 || strings.Contains(view, "x discard") {
		t.Fatal(view)
	}
}

func TestWorktreeListErrorIsNotAnEmptyInventory(t *testing.T) {
	p := &treePage{}
	p.loaded(scanResult{err: errors.New("cannot list Git worktrees")})
	m := model{trees: p, cols: 72, rows: 20, modal: true}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "Cannot list Git worktrees") || strings.Contains(view, "No linked worktrees") {
		t.Fatal(view)
	}
}

func TestDiffScrollReservesFooter(t *testing.T) {
	m := model{modal: true, cols: 64, rows: 10, trees: &treePage{diff: strings.Repeat("line\n", 30) + "last line"}}
	m.treeKey("end")
	view := m.View()
	checkFooter(t, view, m.rows, "Esc back")
	if !strings.Contains(view, "last line") {
		t.Fatal(view)
	}
}

func TestApplyNeedsExplicitYes(t *testing.T) {
	for _, action := range []string{"apply", "squash"} {
		m := model{trees: &treePage{merge: true, confirm: action}, cols: 72, rows: 20}
		m.treeKey("enter")
		if m.trees.confirm != action {
			t.Fatal("Enter confirmed", action)
		}
	}
}
