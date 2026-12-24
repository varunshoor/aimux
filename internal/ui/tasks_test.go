package ui

import (
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/delegate"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestTaskEditor(t *testing.T) {
	m := model{modal: true, cols: 64, rows: 18, tasks: &taskPage{record: delegate.Task{Provider: "claude"}}}
	m.editTask("")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.tasks.busy || m.tasks.note == "" {
		t.Fatal("accepted empty prompt")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n\r\nt"), Paste: true})
	if text := m.tasks.editor.Value(); text != "q\nn\nt" || m.tasks.busy {
		t.Fatal(text)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlW})
	if !m.tasks.shared {
		t.Fatal("checkout toggle")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlW})
	if m.tasks.shared {
		t.Fatal("failed to restore isolation")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.tasks.busy {
		t.Fatal("Enter should submit")
	}
}

func TestUnreadColour(t *testing.T) {
	m := model{inbox: inbox{"%1": {Unread: true}}, folded: map[string]bool{"group:%1": true}}
	m.SidebarFocused = true
	l := agent.Lineage{Group: "group:%1", Title: "Parser"}
	m.Agents = []agent.Agent{{Pane: "%1", Fork: l, Provider: "codex"}, {Pane: "%2", Fork: l}}
	for _, selected := range []bool{false, true} {
		colour := "\033[31m●"
		if selected {
			colour = "\033[41m●"
			m.cursor = l.Group
		}
		heading := m.renderTree(24, 2)[0]
		if !strings.Contains(heading, colour) || !strings.Contains(ansi.Strip(heading), "●1 Parser") {
			t.Fatal(heading)
		}
		if selected {
			m.cursor = "%1"
		}
		m.observed = agent.Observations{"%1": {Status: "Idle"}}
		line := m.agentLine(0, 24, "")
		if got := strings.TrimSpace(ansi.Strip(line)); got != icons["codex"]+" ● codex-1" {
			t.Fatal(got)
		}
		m.observed["%1"] = agent.Observation{Status: "Input"}
		if got := m.agentLine(0, 24, ""); !strings.Contains(got, strings.TrimSuffix(colour, "●")+icons["Input"]) || strings.Contains(got, "●") {
			t.Fatal(got)
		}
		if !strings.Contains(line, colour) || ansi.StringWidth(line) > 24 {
			t.Fatal(line)
		}
	}
}
