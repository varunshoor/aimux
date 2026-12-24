package ui

import (
	"testing"

	"github.com/varunshoor/aimux/internal/agent"

	tea "github.com/charmbracelet/bubbletea"
)

func TestQuitChecksLiveProcesses(t *testing.T) {
	idle := agent.Agent{Pane: "%1", PID: "10", Provider: "claude"}
	job := agent.Agent{Pane: "%2", PID: "20", Provider: "codex", JobState: "running"}
	done := job
	done.JobState = "completed"
	failed := agent.Agent{Pane: "%3", PID: "30", Provider: "agy", JobState: "failed"}
	if i, w := liveCounts([]agent.Agent{idle, job, failed}); i != 1 || w != 1 {
		t.Fatal(i, w)
	}
	if i, w := liveCounts([]agent.Agent{done, failed}); i+w != 0 {
		t.Fatal("viewers should exit immediately")
	}
	if i, w := liveCounts(nil); i+w != 0 {
		t.Fatal("empty project should exit immediately")
	}
	before := []agent.Agent{idle, job}
	if !coveredByQuit(before, []agent.Agent{idle, done}) {
		t.Fatal("completion should not require reconfirmation")
	}
	if coveredByQuit([]agent.Agent{done}, []agent.Agent{job}) {
		t.Fatal("restarted job was not approved")
	}
	replacement := idle
	replacement.PID = "99"
	if coveredByQuit(before, []agent.Agent{replacement}) {
		t.Fatal("replacement agent was not approved")
	}
	job.JobEvent = "changed"
	if coveredByQuit(before, []agent.Agent{job}) {
		t.Fatal("new attempt was not approved")
	}
}

func TestQuitPopupIgnoresPastedConsent(t *testing.T) {
	m := model{modal: true, quitProject: "project"}
	if m.quitKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y"), Paste: true}) != nil {
		t.Fatal("paste must not approve quit")
	}
	for _, k := range []tea.KeyMsg{{Type: tea.KeyEnter}, {Type: tea.KeyEsc}, {Type: tea.KeyCtrlC}, {Type: tea.KeyRunes, Runes: []rune("n")}} {
		if m.quitKey(k) == nil {
			t.Fatal("expected cancellation", k)
		}
	}
}
