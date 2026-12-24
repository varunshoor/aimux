package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func taskFixture(text string) *model {
	m := &model{cols: 66, rows: 20, modal: true, forkMenu: &forkMenu{review: true, handoff: true, shared: true, target: "codex", excerpt: text, origin: "Recent messages"}}
	m.prepareTask()
	return m
}

func TestHandoffTaskKeys(t *testing.T) {
	m := taskFixture("User: context")
	f := m.forkMenu
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n\r\nstep three\nstep four"), Paste: true})
	if f.building || m.forkMenu == nil || f.taskText() != "q\nn\nstep three\nstep four" {
		t.Fatalf("task %q", f.taskText())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if f.task.field.Focused() {
		t.Fatal("expected context review")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if !f.task.field.Focused() {
		t.Fatal("expected editor")
	}
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil || !f.building {
		t.Fatal("Enter should send")
	}
	got := f.flags("/work")
	if len(got) != 1 || !strings.Contains(got[0], "User: context") || !strings.HasSuffix(got[0], f.taskText()) || strings.Contains(got[0], "wait for my instructions") {
		t.Fatal(got)
	}
}

func TestHandoffTaskOptional(t *testing.T) {
	m := taskFixture("private background")
	f := m.forkMenu
	if !strings.Contains(f.prompt(), "wait for my instructions") {
		t.Fatal(f.prompt())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlT})
	if f.prompt() != "" {
		t.Fatal("excluded context sent")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("Fix the tests")})
	if s := f.prompt(); strings.Contains(s, "private background") || !strings.Contains(s, "Fix the tests") {
		t.Fatal(s)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlT})
	if !strings.Contains(f.prompt(), "private background") {
		t.Fatal("failed to restore context")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.forkMenu != nil || f.building {
		t.Fatal("cancel should not launch")
	}
	m = taskFixture("")
	if m.forkMenu.prompt() != "" {
		t.Fatal("expected blank start")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("Check $(echo demo)")})
	if s := m.forkMenu.prompt(); !strings.Contains(s, "Check $(echo demo)") || strings.Contains(s, "excerpt") {
		t.Fatal(s)
	}
}
