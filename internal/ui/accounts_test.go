package ui

import (
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/provider"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestAccountSwitcherViewAndSelection(t *testing.T) {
	home := t.TempDir()
	data := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", data)

	work, err := provider.AddAgyAccount("work", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	m := model{
		modal: true,
		cols:  72,
		rows:  18,
		accounts: &accountPage{
			rows: []accountRow{
				{account: provider.AgyAccount{Name: "default", Home: home, Default: true}, active: true, auth: provider.GoogleLogin, quota: provider.AgyQuota{SignedIn: true, HasGemini: true, Gemini5h: 0.1, GeminiWeekly: 0.2}},
				{account: work, auth: provider.GoogleLogin, quota: provider.AgyQuota{SignedIn: true, HasGemini: true, Gemini5h: 0.9, GeminiWeekly: 0.95}},
			},
		},
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "agy Accounts") || !strings.Contains(view, "work") || !strings.Contains(view, "90%") {
		t.Fatalf("unexpected account switcher view:\n%s", view)
	}
	m.accountKey("down")
	m.accountKey("enter")
	if m.accounts != nil {
		t.Fatal("account switcher should close after Enter")
	}
	if got := provider.ActiveAgyAccount(nil, ""); got.Name != "work" {
		t.Fatalf("expected active account work, got %q", got.Name)
	}
}

func TestHandoffCompactToggle(t *testing.T) {
	f := &forkMenu{
		source:           agent.Agent{Provider: "agy"},
		target:           "claude",
		handoff:          true,
		review:           true,
		compacted:        true,
		origin:           "Compacted context",
		excerpt:          "Compacted checkpoint",
		compactedExcerpt: "Compacted checkpoint",
		rawExcerpt:       "Raw full tail",
	}
	m := model{forkMenu: f, modal: true, cols: 72, rows: 20}
	m.prepareTask()
	m.handoffKey(tea.KeyMsg{Type: tea.KeyCtrlK})
	if f.compacted || f.excerpt != "Raw full tail" || f.origin != "Recent messages" {
		t.Fatalf("Ctrl+K did not toggle to raw: %+v", f)
	}
	m.handoffKey(tea.KeyMsg{Type: tea.KeyCtrlK})
	if !f.compacted || f.excerpt != "Compacted checkpoint" || f.origin != "Compacted context" {
		t.Fatalf("Ctrl+K did not toggle back to compacted: %+v", f)
	}
}
