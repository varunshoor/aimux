package ui

import (
	"errors"
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/delegate"
	"github.com/varunshoor/aimux/internal/session"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestSendReview(t *testing.T) {
	p := &sendPage{source: delegate.Result{Provider: "codex", Text: strings.Repeat("body\n", 80)}, editor: taskEditor()}
	p.targets = []agent.Agent{{Pane: "%1", Provider: "claude", Label: "review"}, {Pane: "%2", Provider: "codex"}}
	m := model{cols: 60, rows: 18, modal: true, send: p, Desk: session.Desk{Agents: p.targets}}
	m.sizeTask()
	press := func(key tea.KeyType) { m.Update(tea.KeyMsg{Type: key}) }
	press(tea.KeyEnter)
	if !p.review || p.busy || !strings.Contains(ansi.Strip(m.View()), "Send to review") {
		t.Fatal(m.View())
	}
	checkFooter(t, m.View(), m.rows, "Enter send", "Tab review")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a\r\nb"), Paste: true})
	press(tea.KeyTab)
	press(tea.KeyDown)
	checkFooter(t, m.View(), m.rows, "Enter send", "Tab edit")
	if p.editor.Value() != "q\na\nb" || p.offset == 0 || p.busy {
		t.Fatal(p.editor.Value(), p.offset)
	}
	press(tea.KeyEsc)
	press(tea.KeyDown)
	press(tea.KeyEnter)
	if !p.review || p.index != 1 || p.editor.Value() != "q\na\nb" {
		t.Fatal("draft lost")
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !p.busy || cmd == nil {
		t.Fatal("Enter did not send")
	}
	if _, again := m.Update(tea.KeyMsg{Type: tea.KeyEnter}); again != nil {
		t.Fatal("duplicate submission")
	}
	m.finishSend(sendDone{err: errors.New("nothing sent. Could not confirm that codex-1's prompt is empty")})
	m.cols = 40
	m.sizeTask()
	view := strings.Join(strings.Fields(ansi.Strip(m.View())), " ")
	if p.busy || !p.review || p.editor.Value() != "q\na\nb" ||
		!strings.Contains(view, "Nothing sent. Could not confirm that codex-1's prompt is empty") {
		t.Fatal("blocked delivery should keep the draft and show the full reason", view)
	}
}
