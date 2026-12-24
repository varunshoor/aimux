package ui

import (
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/worktree"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestCloseWorktreePrompt(t *testing.T) {
	a := agent.Agent{Pane: "%1", Provider: "claude", Label: "Review"}
	m := model{cols: 28, rows: 24, cursor: a.Pane}
	m.Agents = []agent.Agent{a}
	p := &closePrompt{a, worktree.Review{Record: worktree.Record{Branch: "aimux/long-worktree-name-with-suffix-125"}}}
	m.pendingClose = p
	for _, width := range []int{12, 28, 60} {
		m.cols = width
		view := ansi.Strip(m.View())
		lines := strings.Split(view, "\n")
		for _, line := range lines {
			if ansi.StringWidth(line) >= width {
				t.Errorf("row overflows %d columns: %q", width, line)
			}
		}
		for _, text := range []string{p.review.Record.Branch, "Worktreehaschanges", "yCloseandarchive", "nCloseandkeep", "EscCancel"} {
			if !strings.Contains(strings.Join(strings.Fields(view), ""), text) {
				t.Errorf("missing %q at width %d\n%s", text, width, view)
			}
		}
	}
	for _, k := range []tea.KeyMsg{
		{Type: tea.KeyRunes, Runes: []rune("y"), Paste: true},
		{Type: tea.KeyRunes, Runes: []rune("n"), Paste: true},
		{Type: tea.KeyDown},
	} {
		m.Update(k)
		if m.pendingClose != p || m.cursor != a.Pane {
			t.Fatal("paste or navigation changed pending action")
		}
	}
	m.rows = 2
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if m.pendingClose != p {
		t.Fatal("approved a clipped prompt")
	}
	for _, key := range []tea.KeyType{tea.KeyEsc, tea.KeyEnter, tea.KeyCtrlC} {
		m.rows = 24
		m.pendingClose = p
		m.Update(tea.KeyMsg{Type: key})
		if m.pendingClose != nil || m.note != "" || m.cursor != a.Pane {
			t.Fatal("expected cancellation", key)
		}
	}
}
