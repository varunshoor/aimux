package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"

	"github.com/charmbracelet/x/ansi"
)

func TestSidebarFits(t *testing.T) {
	m := model{cols: 28, rows: 15}
	for i := 0; i < 20; i++ {
		m.Agents = append(m.Agents, agent.Agent{Pane: "%1", Provider: "claude", Label: "a very long label with 日本語 and more"})
	}
	lines := strings.Split(m.View(), "\n")
	if len(lines) > m.rows {
		t.Fatal("too many rows")
	}
	for _, line := range lines {
		if ansi.StringWidth(line) > m.cols {
			t.Errorf("line wraps: %q", line)
		}
	}
}

func TestAgentTitles(t *testing.T) {
	m := model{cols: 28, rows: 24}
	m.Agents = []agent.Agent{
		{Pane: "%60", Provider: "claude"},
		{Pane: "%61", Provider: "codex"},
		{Pane: "%70", Provider: "claude", Number: 2},
		{Pane: "%71", Provider: "opencode", Label: "Review"},
	}
	for i, want := range []string{"claude-1", "codex-1", "claude-2", "Review"} {
		if got := m.agentTitle(i); got != want {
			t.Errorf("title %d: got %q, want %q", i, got, want)
		}
	}
	if strings.Contains(m.View(), "%") {
		t.Error("tmux pane ID leaked into sidebar")
	}
}

func TestCompactAgentRows(t *testing.T) {
	m := model{cols: 28, rows: 15, observed: agent.Observations{}}
	m.SidebarFocused = true
	states := []string{"Starting", "Working", "Input", "Idle", "Error", "Active", "Idle", "Working"}
	for i, state := range states {
		id := fmt.Sprintf("%%%d", i)
		m.Agents = append(m.Agents, agent.Agent{Pane: id, Provider: "codex", Label: fmt.Sprintf("Task %d", i)})
		m.observed[id] = agent.Observation{Status: state, Title: fmt.Sprintf("Task %d", i)}
	}
	for _, selected := range []int{0, 7} {
		m.cursor = m.Agents[selected].Pane
		lines := strings.Split(ansi.Strip(m.View()), "\n")
		// Seven agents fit between the header and shortcuts in fifteen lines.
		for row := 0; row < 7; row++ {
			i := row + max(0, selected-6)
			want := fmt.Sprintf("%s %s Task %d", icons["codex"], icons[states[i]], i)
			if got := strings.TrimSpace(lines[row+2]); got != want {
				t.Errorf("row %d: %q, want %q", row, got, want)
			}
		}
		if !strings.Contains(lines[14], "q quit") {
			t.Fatal("footer was clipped")
		}
	}
	m.rename = m.cursor
	if got := ansi.Strip(m.View()); !strings.Contains(got, "Task 7") || !strings.Contains(got, "Name ›") || !strings.Contains(got, "q quit") {
		t.Fatalf("rename clipped UI: %q", got)
	}
}
