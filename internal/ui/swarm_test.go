package ui

import (
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/delegate"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/worktree"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestSwarmPreferencesAndPicker(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	dir := t.TempDir()
	m := &model{modal: true, cols: 65, rows: 19, swarm: &swarmPage{setup: swarmPrefs(dir, config.Subagents{}), editor: taskEditor()}}
	m.Dir = dir
	m.sizeTask()
	p := m.swarm
	if p.setup.Mode != "compete" || len(p.setup.request("task").Workers) != 2 {
		t.Fatal(p.setup)
	}
	m.swarmKey(tea.KeyMsg{Type: tea.KeyRight})
	m.swarmKey(tea.KeyMsg{Type: tea.KeyDown})
	m.swarmKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'+'}})
	m.swarmKey(tea.KeyMsg{Type: tea.KeyRight})
	m.launchChoice(provider.Choice{ID: "opus", Effort: "high"})
	added := len(provider.Names)
	if m.picker != nil || p.setup.Slots[0].Model != "" || p.setup.Slots[added].Effort != "high" {
		t.Fatal(p.setup)
	}
	m.swarmKey(tea.KeyMsg{Type: tea.KeyEnter})
	m.swarmKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("multi")})
	m.swarmKey(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	m.swarmKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("line")})
	if p.editor.Value() != "multi\nline" || p.busy {
		t.Fatal(p.editor.Value())
	}
	if err := p.setup.save(dir); err != nil {
		t.Fatal(err)
	}
	got := swarmPrefs(dir, config.Subagents{})
	if got.Mode != "review" || len(got.request("task").Workers) != 3 || got.Slots[added] != p.setup.Slots[added] {
		t.Fatal(got)
	}
	if swarmPrefs(t.TempDir(), config.Subagents{}).Mode != "compete" {
		t.Fatal("preferences crossed projects")
	}
	sub := swarmPrefs(t.TempDir(), config.Subagents{
		Workers: []config.SubagentWorker{
			{Provider: "agy", Model: "gemini-4-neon-low", Label: "Neon Low"},
			{Provider: "agy", Model: "gemini-helium-xhigh", Label: "Helium XHigh"},
		},
	})
	workers := sub.request("task").Workers
	if len(workers) != 2 || workers[0].Provider != "agy" || workers[0].Model != "gemini-4-neon-low" || workers[1].Provider != "agy" || workers[1].Model != "gemini-helium-xhigh" {
		t.Fatalf("unexpected subagent default swarm slots: %+v", workers)
	}
	for _, line := range strings.Split(m.View(), "\n") {
		if ansi.StringWidth(line) > m.cols {
			t.Fatal(line)
		}
	}
}

func TestSwarmObjectiveAboveFooter(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	p := &swarmPage{setup: swarmPrefs(t.TempDir(), config.Subagents{}), editor: taskEditor()}
	p.editor.Placeholder = "Describe the shared objective…"
	m := &model{modal: true, swarm: p}
	m.Dir = "/work/app"
	for _, size := range []tea.WindowSizeMsg{{Width: 110, Height: 33}, {Width: 64, Height: 18}, {Width: 48, Height: 14}, {Width: 48, Height: 10}} {
		m.Update(size)
		view := ansi.Strip(m.View())
		lines := strings.Split(view, "\n")
		if len(lines) != size.Height || !strings.Contains(lines[len(lines)-2], "Space toggle") || !strings.Contains(lines[len(lines)-1], "Esc cancel") ||
			!strings.Contains(strings.Join(lines[:len(lines)-2], "\n"), "Describe the shared objective") {
			t.Fatalf("worker selection at %v\n%s", size, view)
		}
		if size.Height >= 18 {
			text := strings.Join(strings.Fields(view), " ")
			if !strings.Contains(text, "Nothing is sent automatically.") || !strings.Contains(text, "swarm in the sidebar") || !strings.Contains(text, "press b to choose which agent gets the results") {
				t.Fatal(text)
			}
		}
		m.swarmKey(tea.KeyMsg{Type: tea.KeyTab})
		m.swarmKey(tea.KeyMsg{Type: tea.KeyEnter})
		lines = strings.Split(ansi.Strip(m.View()), "\n")
		if len(lines) != size.Height || p.note == "" || !strings.Contains(lines[len(lines)-3], p.note) ||
			!strings.Contains(lines[len(lines)-2], "Alt+Enter") || !strings.Contains(lines[len(lines)-1], "Ctrl+C cancel") {
			t.Fatalf("editing with a warning at %v\n%s", size, strings.Join(lines, "\n"))
		}
		m.swarmKey(tea.KeyMsg{Type: tea.KeyEsc})
	}
}

func TestSwarmRowsAndInbox(t *testing.T) {
	id := "swarm:test"
	l := agent.Lineage{Group: "group:%1", Title: "Parser"}
	child := l
	child.Swarm, child.SwarmName = id, "swarm-1"
	m := &model{inbox: inbox{"%4": {Unread: true}}, cursor: id}
	m.Agents = agent.Group([]agent.Agent{
		{Pane: "%1", Provider: "claude", Fork: l},
		{Pane: "%2", Provider: "agy", Fork: child, JobState: "running"},
		{Pane: "%3", Provider: "claude", Fork: l},
		{Pane: "%4", Provider: "codex", Fork: agent.DecodeLineage(child.Encode()), JobState: "completed"},
	})
	render := func() string { return ansi.Strip(strings.Join(m.renderTree(30, 10), "\n")) }
	if got := render(); !strings.Contains(got, "swarm-1  1/2") || !strings.Contains(got, "│  └─") || m.Agents[2].Pane != "%4" {
		t.Fatal(got)
	}
	m.Agents[1].Fork.SwarmName = "Concurrency scenarios"
	if got := render(); !strings.Contains(got, "Concurrency") || !strings.Contains(got, "…  1/2") {
		t.Fatal("long swarm label hid the progress count", got)
	}
	m.toggleGroup()
	if rows := m.treeRows(); len(rows) != 4 || rowIndex(rows, "%4") != -1 || !strings.Contains(render(), "●1") {
		t.Fatal(rows, render())
	}
	m.cursor = l.Group
	m.toggleGroup()
	if len(m.treeRows()) != 1 {
		t.Fatal(render())
	}
	m.focusAgent("%4")
	if rowIndex(m.treeRows(), "%4") < 0 {
		t.Fatal(render())
	}
	m.Agents = m.Agents[1:2]
	m.cursor = id
	if len(m.treeRows()) != 2 {
		t.Fatal(render())
	}
	m.toggleGroup()
	if len(m.treeRows()) != 1 {
		t.Fatal(render())
	}
}

func TestChangeSummary(t *testing.T) {
	got := changeSummary([]worktree.Change{{Stats: "+4  −3"}, {Stats: "+12  −0"}, {Stats: "binary"}})
	if got != "3   +16 −3  1 binary" {
		t.Fatal(got)
	}
}

func TestSwarmComparisonWithFailedAndRunningWorkers(t *testing.T) {
	m := &model{modal: true, rows: 17, cols: 70}
	p := &swarmPage{id: "swarm:test"}
	m.swarm = p
	l := agent.Lineage{Swarm: p.id, SwarmName: "swarm-1", Mode: "review", Name: "claude-default-1"}
	p.members = []swarmMember{
		{Agent: agent.Agent{Pane: "%2", Provider: "claude", JobState: "failed", Fork: l}, result: delegate.Result{Failed: true, Text: strings.Repeat("log line\n", 60) + "failed here"}},
		{Agent: agent.Agent{Pane: "%3", Provider: "codex", JobState: "running", Fork: l}},
	}
	p.compareKey(m, "b")
	if m.send != nil || !strings.Contains(p.note, "Wait") {
		t.Fatal("incomplete bundle")
	}
	p.compareKey(m, "end")
	if !strings.Contains(m.View(), "failed here") {
		t.Fatal(m.View())
	}
	p.compareKey(m, "pgup")
	if strings.Contains(m.View(), "failed here") {
		t.Fatal(m.View())
	}
	p.compareKey(m, "down")
	if !strings.Contains(m.View(), "Working…") || p.offset != 0 {
		t.Fatal(m.View())
	}
	p.compareKey(m, "m")
	if m.trees != nil || !strings.Contains(p.note, "Wait") {
		t.Fatal(p.note)
	}
	p.compareKey(m, "x")
	p.compareKey(m, "esc")
	if p.confirm || m.swarm == nil {
		t.Fatal("dismissal cancelled")
	}
}
