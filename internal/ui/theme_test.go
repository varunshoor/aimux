package ui

import (
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/delegate"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestShortcutColours(t *testing.T) {
	cfg := config.Defaults()
	cfg.Theme.Shortcut = "#123456"
	m := model{appearance: appearance{&cfg}, cols: 28, rows: 18}
	m.Agents = []agent.Agent{{Pane: "%1", Provider: "codex", Label: "Enter x", Fork: agent.Lineage{Branch: "aimux/test"}}}
	const key = "\033[1;38;2;18;52;86m"
	view := m.View()
	if !strings.Contains(view, key+"n\033[0m models") || !strings.Contains(view, key+"x\033[0m kill") {
		t.Fatal(view)
	}
	if !strings.Contains(view, "\033[32m"+m.icon("worktree")+"\033[0m Enter x") {
		t.Fatal("worktree colour must stop before the agent label", view)
	}
	for _, width := range []int{1, 9, 26, 55} {
		const text = "↑↓ select   Enter open   Ctrl+D change   Esc cancel"
		got := m.styledLine(keyHints, text, width)
		if ansi.Strip(got) != ansi.Strip(m.styledLine("0", text, width)) || ansi.StringWidth(got) > width {
			t.Fatalf("shortcut styling changed layout at %d columns: %q", width, got)
		}
	}
}

func TestCompletedWorkerMarker(t *testing.T) {
	cfg := config.Defaults()
	m := model{appearance: appearance{&cfg}, observed: agent.Observations{"%1": {Status: "Idle"}}, inbox: inbox{}}
	m.SidebarFocused = true
	m.Agents = []agent.Agent{{Pane: "%1", Provider: "codex", JobState: "completed", Label: "Review"}}
	for mode, tick := range map[string]string{"unicode": "✓", "nerd": "\uf00c", "ascii": "v"} {
		cfg.General.Icons = mode
		for _, tc := range []struct{ cursor, selection, colour string }{
			{"", "reverse", "32"}, {"%1", "reverse", "42"}, {"%1", "underline", "32"},
		} {
			cfg.Theme.Selection, m.cursor = tc.selection, tc.cursor
			line := m.agentLine(0, 26, "")
			if !strings.Contains(line, "\033["+tc.colour+"m"+tick) || !strings.Contains(ansi.Strip(line), tick+" Review") || ansi.StringWidth(line) > 26 {
				t.Fatalf("%s %s lost the completion marker: %q", mode, tc.selection, line)
			}
		}
	}
	cfg.General.Icons = "unicode"
	m.inbox["%1"] = notice{Unread: true}
	if got := ansi.Strip(m.agentLine(0, 26, "")); !strings.Contains(got, "● Review") {
		t.Fatal("lost unread marker", got)
	}
	delete(m.inbox, "%1")
	m.Agents[0].JobState = ""
	if got := ansi.Strip(m.agentLine(0, 26, "")); !strings.Contains(got, "○ Review") {
		t.Fatal("interactive idle should stay distinct", got)
	}
	m.Agents[0].JobState = "failed"
	m.observed["%1"] = agent.Observation{Status: "Error"}
	if got := ansi.Strip(m.agentLine(0, 26, "")); !strings.Contains(got, "! Review") {
		t.Fatal("lost failure marker", got)
	}
}

func TestStatusFieldAndSelection(t *testing.T) {
	cfg := config.Defaults()
	cfg.Theme.Activity = "blue"
	look := appearance{&cfg}
	for state, code := range map[string]string{"running": "34", "failed": "31", "completed": "32", "cancelled": "33"} {
		row := look.fieldLine(false, jobStyle(state), "worker ", state, "  output", 32)
		if !strings.Contains(row, "worker \033["+code+"m"+state+"\033[0m  output") {
			t.Fatal(row)
		}
	}
	for selection, code := range map[string]string{"reverse": "1;7", "underline": "1;4"} {
		cfg.Theme.Selection = selection
		row := look.fieldLine(true, failure, "worker ", "failed", "  output", 32)
		if !strings.HasPrefix(row, "\033["+code+"m") || strings.Contains(row, "\033[31m") || ansi.StringWidth(row) != 32 {
			t.Fatal(row)
		}
	}
}

func TestTaskAndSwarmDeliveryAppearance(t *testing.T) {
	a := agent.Agent{Pane: "%1", Provider: "codex", PID: "22"}
	for _, cols := range []int{48, 65, 108} {
		m := model{modal: true, cols: cols, rows: 18, tasks: &taskPage{origin: a.Pane, originPID: a.PID}}
		m.Agents = []agent.Agent{a}
		m.editTask("Check the parser")
		for _, expected := range []string{"\033[1;33mSummarize & Wait for Approval", "\033[1;36mSummarize & Continue"} {
			m.taskKey(tea.KeyMsg{Type: tea.KeyCtrlD})
			view := m.View()
			for _, want := range []string{"\033[1;32m New worktree", "\033[1;35mCtrl+D", expected, "codex-1 receives", "Check the parser", "4096 bytes"} {
				if !strings.Contains(view, want) {
					t.Fatalf("missing %q at %d columns\n%s", want, cols, view)
				}
			}
		}
		m.tasks = nil
		m.swarm = &swarmPage{source: a, editor: taskEditor(), setup: swarmSetup{Slots: []swarmSlot{
			{Worker: delegate.Worker{Provider: "claude"}, Enabled: true},
			{Worker: delegate.Worker{Provider: "codex"}},
		}}}
		m.swarmKey(tea.KeyMsg{Type: tea.KeyCtrlD})
		view := m.View()
		if !strings.Contains(view, "\033[32m ✓") || !strings.Contains(view, "\033[0m ○") || !strings.Contains(view, "codex-1 receives") {
			t.Fatal(view)
		}
	}
}
