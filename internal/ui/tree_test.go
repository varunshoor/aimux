package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/config"

	"github.com/charmbracelet/x/ansi"
)

func TestDelegationTree(t *testing.T) {
	// Two interactive peers launch workers in alternating order. A handoff
	// also records a parent but must remain at the conversation level.
	root := agent.Lineage{Group: "group:%1", Title: "checkout"}
	child := root
	child.Parent = "%1"
	swarm := child
	swarm.Swarm, swarm.SwarmName = "swarm:one", "Tests"
	task := root
	task.Parent, task.TaskKey = "%2", "manual"
	handoff := child
	handoff.Handoff = true
	m := model{inbox: inbox{}, folded: map[string]bool{}, observed: agent.Observations{}}
	m.Agents = agent.Group([]agent.Agent{
		{Pane: "%1", Provider: "codex", Fork: root},
		{Pane: "%2", Provider: "claude", Fork: child},
		{Pane: "%3", Provider: "agy", Fork: task, JobState: "completed", Label: "Audit"},
		{Pane: "%4", Provider: "codex", Fork: child, JobState: "completed", Label: "Plan"},
		{Pane: "%5", Provider: "claude", Fork: swarm, JobState: "completed", Label: "API"},
		{Pane: "%6", Provider: "opencode", Fork: handoff},
		{Pane: "%7", Provider: "agy", Fork: swarm, JobState: "running", Label: "Edges"},
		{Pane: "%8", Provider: "codex", Number: 2},
	})
	for _, a := range m.Agents {
		m.observed[a.Pane] = agent.Observation{Status: "Idle"}
	}
	m.observed["%7"] = agent.Observation{Status: "Working"}
	lines := m.renderTree(32, 12)
	want := []string{
		" ▾ checkout",
		" ├─ D ○ codex-1",
		" │  ├─ D ✓ Plan",
		" │  └─ ▾ ⚡ Tests  1/2",
		" │     ├─ C ✓ API",
		" │     └─ A ◐ Edges",
		" ├─ C ○ claude-1",
		" │  └─ ▶ A ✓ Audit",
		" └─ O ○ opencode-1",
		" D ○ codex-2",
	}
	if got := ansi.Strip(strings.Join(lines, "\n")); got != strings.Join(want, "\n") {
		t.Fatalf("unexpected tree:\n%s", got)
	}
	if !strings.Contains(lines[1], "\033[1;36mcodex-1\033[0m") || !strings.Contains(lines[6], "\033[1;36mclaude-1\033[0m") ||
		strings.Contains(lines[8], "\033[1;36m") || !strings.Contains(lines[2], "\033[2m│  ├─ \033[0m") {
		t.Fatalf("parent or branch styling: %q", lines)
	}
	order := []string{"%1", "%4", "%5", "%7", "%2", "%3", "%6", "%8"}
	for i, id := range order {
		m.Active = id
		if next := m.Neighbor(1); next != order[(i+1)%len(order)] {
			t.Fatalf("cycle from %s goes to %s", id, next)
		}
	}
	m.inbox["%7"] = notice{Unread: true}
	m.cursor = swarm.Swarm
	m.toggleGroup()
	rows := m.treeRows()
	if rowIndex(rows, "%7") != -1 || rowIndex(rows, "%4") == -1 || rowIndex(rows, "%2") != rowIndex(rows, swarm.Swarm)+1 ||
		!strings.Contains(ansi.Strip(m.renderTree(34, 12)[3]), "│  └─ ▸ ●1 ⚡ Tests  1/2") {
		t.Fatal("folding a swarm hid siblings or lost its unread count", rows)
	}
	m.cursor = root.Group
	m.toggleGroup()
	if len(m.treeRows()) != 2 {
		t.Fatal(m.treeRows())
	}
	m.focusAgent("%7")
	if len(m.treeRows()) != len(want) || m.cursor != "%7" {
		t.Fatal("jump did not expand both levels")
	}

	// When the original exits, its workers stay visible. The surviving
	// interactive fork should only own its own manual task.
	m.Agents = agent.Group(slices.Clone(m.Agents[1:]))
	if got := ansi.Strip(strings.Join(m.renderTree(32, 12), "\n")); !strings.Contains(got, " ├─ D ✓ Plan\n ├─ ▾ ⚡ Tests") ||
		!strings.Contains(got, " ├─ C ○ claude-1\n │  └─ ▶ A ✓ Audit") {
		t.Fatal(got)
	}
}

func TestSingleParentTree(t *testing.T) {
	root := agent.Lineage{Group: "group:%1", Title: "checkout"}
	child := root
	child.Parent = "%1"
	cfg := config.Defaults()
	cfg.Theme.Accent = "#248877"
	m := model{appearance: appearance{&cfg}, observed: agent.Observations{"%1": {Status: "Working"}}}
	m.SidebarFocused = true
	m.Agents = []agent.Agent{
		{Pane: "%1", Provider: "codex", Fork: root},
		{Pane: "%2", Provider: "claude", Fork: child, JobState: "completed", Label: "Review"},
	}
	lines := m.renderTree(27, 6)
	if got := ansi.Strip(strings.Join(lines, "\n")); got != " ▾ checkout\n D ◐ codex-1\n └─ C ✓ Review" || !strings.Contains(lines[1], "\033[1;38;2;36;136;119mcodex-1") {
		t.Fatal(lines)
	}
	for _, mode := range []string{"unicode", "nerd", "ascii"} {
		cfg.General.Icons = mode
		for _, selectedPane := range []string{"%1", "%2"} {
			m.cursor = selectedPane
			for _, width := range []int{1, 4, 12, 27} {
				for _, line := range m.renderTree(width, 6) {
					if ansi.StringWidth(line) > width || mode == "ascii" && strings.IndexFunc(line, func(r rune) bool { return r > 127 }) != -1 {
						t.Fatalf("mode %s width %d: %q", mode, width, line)
					}
				}
			}
			row := m.renderTree(27, 6)[m.Index(selectedPane)+1]
			if !strings.Contains(row, "\033[1;7m") || strings.Contains(row, "\033[2m") || ansi.StringWidth(row) != 27 {
				t.Fatalf("selected row lost contrast or padding: %q", row)
			}
		}
	}
}

func TestInactiveSidebarSelection(t *testing.T) {
	cfg := config.Defaults()
	cfg.Theme.Accent = "#248877"
	m := model{appearance: appearance{&cfg}, inbox: inbox{"%1": {Unread: true}}}
	m.SidebarBackground = "#e4e2de"
	root := agent.Lineage{Group: "group:one", Title: "Checkout"}
	child := root
	child.Parent, child.Swarm, child.SwarmName = "%1", "swarm:one", "Review"
	child.Branch = "aimux/review"
	m.Agents = []agent.Agent{
		{Pane: "%1", Provider: "codex", Fork: root},
		{Pane: "%2", Provider: "claude", Fork: child, JobState: "completed"},
	}
	for _, mode := range []string{"unicode", "nerd", "ascii"} {
		cfg.General.Icons = mode
		for i, row := range m.treeRows() {
			m.cursor = row.key
			m.SidebarFocused = true
			focused := m.renderTree(27, 6)[i]
			m.SidebarFocused = false
			lines := m.renderTree(27, 6)
			line := lines[i]
			if !strings.HasPrefix(line, "\033[48;5;251;") || strings.Contains(line, "\033[1;7m") ||
				strings.Count(line, "\033[0m") != 1 || !strings.HasSuffix(line, "\033[0m") {
				t.Fatalf("expected a continuous grey background on %s: %q", row.key, line)
			}
			for j, other := range lines {
				if i != j && strings.Contains(other, "48;5;251") {
					t.Fatalf("highlight leaked to row %d: %q", j, other)
				}
			}
			if ansi.StringWidth(line) != 27 || ansi.Strip(line) != ansi.Strip(focused) {
				t.Fatalf("selection shifted %s: %q -> %q", row.key, focused, line)
			}
			if !strings.Contains(lines[1], "\033[31m"+m.symbols("●")) ||
				!strings.Contains(lines[3], "\033[32m"+m.icon("Completed")) ||
				!strings.Contains(lines[3], "\033[32m"+m.icon("worktree")) {
				t.Fatalf("lost status colours: %q", lines)
			}
		}
	}
}

func TestInactiveSelectionPalette(t *testing.T) {
	for _, bg := range []string{"#e4e2de", "colour253", "white", "default", "light"} {
		if darkPane(bg) {
			t.Errorf("expected light palette for %q", bg)
		}
	}
	for _, bg := range []string{"#181824", "colour237", "black", "dark"} {
		line := inactiveSelection(" label", 12, bg)
		if !strings.HasPrefix(line, "\033[48;5;238;") || ansi.StringWidth(line) != 12 {
			t.Errorf("expected dark palette for %q, got %q", bg, line)
		}
	}
}
