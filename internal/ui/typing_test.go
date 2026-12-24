package ui

import (
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func typingSidebar() *model {
	m := &model{cols: 28, rows: 20, cursor: "%1"}
	m.Active = m.cursor
	m.Agents = []agent.Agent{
		{Pane: "%1", PID: "11", Provider: "codex"},
		{Pane: "%2", PID: "22", Provider: "claude", JobState: "completed"},
		{Pane: "%3", PID: "33", Provider: "claude"},
	}
	return m
}

func typed(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func TestSidebarShortcutDelay(t *testing.T) {
	m := typingSidebar()
	_, cmd := m.Update(typed("r"))
	if m.stroke == nil || m.rename != "" || cmd == nil {
		t.Fatal("shortcut did not wait for more text")
	}
	m.Update(m.stroke)
	if m.rename != "%1" || m.stroke != nil {
		t.Fatal("isolated shortcut did not reach rename")
	}
	m.Update(typed("test"))
	if m.draft != nil || m.input != "test" {
		t.Fatal("typing guard intercepted rename")
	}
}

func TestSidebarTypingGuardOptOut(t *testing.T) {
	m := typingSidebar()
	cfg := defaults
	cfg.General.TypingGuard = false
	m.cfg = &cfg
	m.Update(typed("r"))
	if m.rename != "%1" || m.stroke != nil || m.draft != nil {
		t.Fatal("shortcut should work immediately when typing guard is disabled")
	}
}

func TestSidebarDraftKeepsOriginalTarget(t *testing.T) {
	m := typingSidebar()
	m.Update(typed("s"))
	m.Active, m.cursor = "%3", "%3"
	m.Update(typed("top"))
	if m.draft == nil || m.draft.target.Pane != "%1" || m.draft.target.PID != "11" {
		t.Fatal("draft followed the new selection")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.Update(typed("r"))
	old := m.stroke
	m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	m.Update(typed("r"))
	m.Update(old)
	if m.rename != "" || m.stroke == nil {
		t.Fatal("an old timer released the next shortcut early")
	}
	m.Update(m.stroke)
	if m.rename != "%3" {
		t.Fatal("new shortcut did not fire")
	}
}

func TestSidebarDraftCancelsShortcut(t *testing.T) {
	for _, first := range []string{"s", "t", "x", "q", "r", "c", "j", "?", "["} {
		t.Run(first, func(t *testing.T) {
			m := typingSidebar()
			m.Update(typed(first))
			delayed := m.stroke
			if delayed == nil {
				t.Fatal("shortcut ran immediately")
			}
			m.Update(typed("e"))
			m.Update(tea.KeyMsg{Type: tea.KeySpace})
			m.Update(typed("enter"))
			m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
			m.Update(typed("日本語"))
			if m.draft == nil || m.draft.editor.Value() != first+"e enter\n日本語" || m.draft.target.Pane != "%1" {
				t.Fatalf("incorrect recovered draft\n%s", m.View())
			}
			m.Update(tea.KeyMsg{Type: tea.KeyEsc})
			m.Update(delayed)
			if m.draft != nil || m.stroke != nil || m.busy || m.rename != "" || m.closing {
				t.Fatal("cancelled shortcut fired after discard")
			}
		})
	}
}

func TestSidebarPasteAndRecipient(t *testing.T) {
	m := typingSidebar()
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x"), Paste: true})
	if m.draft == nil || m.draft.editor.Value() != "x" || m.stroke != nil {
		t.Fatal("paste became a shortcut")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("\r\nnext\x1b"), Paste: true})
	if m.draft.editor.Value() != "x\nnext" {
		t.Fatalf("unexpected paste %q", m.draft.editor.Value())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.draft.target.Pane != "%3" {
		t.Fatal("Tab should skip workers")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.draft.target.Pane != "%1" {
		t.Fatal("Tab should wrap")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.cursor = "%2"
	m.Update(typed("test"))
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.draft == nil || m.draft.target.Pane != "" || m.draft.problem == "" {
		t.Fatal("a worker should require explicit recipient selection")
	}
}

func TestSidebarFocusAndCancellation(t *testing.T) {
	m := typingSidebar()
	m.Dir = "/code/aimux"
	m.Update(tea.FocusMsg{})
	rows := strings.Split(m.View(), "\n")
	if rows[0] != m.styledLine(focusedHeading, "aimux", 27) || ansi.StringWidth(rows[0]) != 27 ||
		strings.TrimSpace(ansi.Strip(rows[1])) != strings.Repeat("─", 26) {
		t.Fatalf("expected highlighted project name above divider: %q", rows[:2])
	}
	m.Update(typed("r"))
	cancelled := m.stroke
	m.Update(tea.BlurMsg{})
	m.Update(cancelled)
	if m.rename != "" || strings.Split(m.View(), "\n")[0] != m.styledLine(heading, "aimux", 27) {
		t.Fatal("focus loss left a shortcut or a highlighted title")
	}
	m.Update(typed("r"))
	m.Agents[0].PID = "99"
	m.Update(m.stroke)
	if m.rename != "" {
		t.Fatal("stale shortcut acted on a replacement process")
	}
	m.Update(typed("s"))
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.draft == nil || m.draft.editor.Value() != "s" {
		t.Fatal("quick Enter should preserve a single character for review")
	}
	for _, width := range []int{12, 28, 60} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 12})
		rows := strings.Split(ansi.Strip(m.View()), "\n")
		if len(rows) != 12 || !strings.Contains(rows[10], "Enter") || !strings.Contains(rows[11], "Tab") {
			t.Fatalf("unexpected draft layout at %d: %q", width, rows)
		}
		for _, row := range rows {
			if ansi.StringWidth(row) >= width {
				t.Fatalf("row exceeds %d columns: %q", width, row)
			}
		}
	}
}
