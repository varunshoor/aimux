package ui

import (
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/delegate"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestDeliveryKeys(t *testing.T) {
	m := model{modal: true, cols: 80, rows: 20, tasks: &taskPage{originPID: "72"}, swarm: &swarmPage{editor: taskEditor()}}
	m.editTask("text")
	for _, mode := range []delegate.DeliveryMode{delegate.Summarize, delegate.Continue, ""} {
		key := tea.KeyMsg{Type: tea.KeyCtrlD}
		m.taskKey(key)
		m.swarmKey(key)
		if m.tasks.delivery != mode || m.swarm.origin.Delivery != mode || m.tasks.editor.Value() != "text" {
			t.Fatal(mode)
		}
	}
	m.tasks.originPID = ""
	m.taskKey(tea.KeyMsg{Type: tea.KeyCtrlD})
	if m.tasks.delivery != "" {
		t.Fatal("enabled without origin")
	}
	m.taskKey(tea.KeyMsg{Type: tea.KeyUp})
	m.taskKey(tea.KeyMsg{Type: tea.KeyRight})
	if m.tasks.delivery != "" || m.tasks.note == "" {
		t.Fatal("arrows must also require a recipient")
	}
	m.tasks.record.Key, m.tasks.record.OriginPID = "retry", "72"
	m.taskKey(tea.KeyMsg{Type: tea.KeyRight})
	if m.tasks.delivery != delegate.Summarize {
		t.Fatal("retry did not use the original recipient")
	}
}

func TestDeliveryHint(t *testing.T) {
	m := model{modal: true}
	m.Agents = []agent.Agent{{Pane: "%1", Provider: "claude", Number: 2}}
	for _, tc := range []struct {
		mode        delegate.DeliveryMode
		label, hint string
	}{
		{"", "Manual", "Nothing is sent automatically. Select the finished worker in the sidebar and press b to choose which agent gets the result."},
		{delegate.Summarize, "Summarize & Wait for Approval", "claude-2 receives the results and waits for your approval before editing."},
		{delegate.Continue, "Summarize & Continue", "claude-2 receives the results and continues the task with its current permissions."},
	} {
		for _, cols := range []int{36, 48, 50, 65, 108} {
			m.cols = cols
			header, detail := m.deliveryHint(tc.mode, "%1", false)
			row := ansi.Strip(header[0])
			key := "Ctrl+D"
			if cols >= 65 {
				key += " change"
			}
			if !strings.HasPrefix(row, " Delivery ") || !strings.HasSuffix(row, " "+key) || ansi.StringWidth(row) != m.contentWidth() {
				t.Errorf("%d columns: expected category on left and shortcut on right, got %q", cols, row)
			}
			header[0] = strings.TrimSuffix(row, key)
			text := func(lines []string) string {
				return strings.Join(strings.Fields(ansi.Strip(strings.Join(lines, "\n"))), " ")
			}
			want := "Delivery " + tc.label
			if cols >= 52 {
				want = "Delivery ‹ " + tc.label + " ›"
			}
			if text(header) != want || text(detail) != tc.hint {
				t.Errorf("%d columns: got %q and %q", cols, text(header), text(detail))
			}
		}
	}
}

func TestDeliveryArrowNavigation(t *testing.T) {
	for _, swarm := range []bool{false, true} {
		m := &model{modal: true, rows: 20, cols: 80}
		press := func(key tea.KeyType) { m.Update(tea.KeyMsg{Type: key}) }
		task := &taskPage{originPID: "12"}
		group := &swarmPage{editor: taskEditor(), setup: swarmSetup{Mode: "review", Slots: make([]swarmSlot, 4)}}
		editor, mode := &task.editor, &task.delivery
		if swarm {
			m.swarm = group
			editor, mode = &group.editor, &group.origin.Delivery
			m.sizeTask()
			press(tea.KeyUp) // wrap from Mode to Delivery
			if group.index != group.deliveryIndex() {
				t.Fatal("delivery not reachable from Mode")
			}
			for _, key := range []rune{'+', '-'} {
				m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
			}
			press(tea.KeyDown)
			if group.index != 0 || len(group.setup.Slots) != 4 {
				t.Fatal("delivery treated as a worker")
			}
			press(tea.KeyTab)
		} else {
			m.tasks = task
			m.editTask("")
		}
		draft := "Review this draft"
		editor.SetValue(draft)
		press(tea.KeyLeft)
		press(tea.KeyRight)
		press(tea.KeyUp)
		if editor.Focused() || *mode != "" || !strings.Contains(ansi.Strip(m.View()), "← → change delivery") {
			t.Fatal(m.View())
		}
		for _, step := range []struct {
			key  tea.KeyType
			want delegate.DeliveryMode
		}{
			{tea.KeyLeft, delegate.Continue},
			{tea.KeyLeft, delegate.Summarize},
			{tea.KeyRight, delegate.Continue},
			{tea.KeyRight, ""},
			{tea.KeyCtrlD, delegate.Summarize},
		} {
			press(step.key)
			if *mode != step.want || m.picker != nil || group.setup.Mode != "review" || !strings.Contains(ansi.Strip(m.View()), step.want.Label()) {
				t.Fatalf("swarm=%t: got %q, want %q\n%s", swarm, *mode, step.want, m.View())
			}
		}
		press(tea.KeyEnter)
		press(tea.KeyLeft)
		if !editor.Focused() || editor.Value() != draft || *mode != delegate.Summarize || task.busy || group.busy {
			t.Fatal("editing a draft changed delivery or launched a job")
		}
		for _, text := range []string{"first\nsecond", strings.Repeat("word ", 25)} {
			editor.SetValue(text)
			press(tea.KeyUp)
			if !editor.Focused() || !upToDelivery(editor) {
				t.Fatal("Up should move the cursor to the previous visual line")
			}
		}
	}
}

func TestCompactDeliverySelection(t *testing.T) {
	p := &swarmPage{editor: taskEditor(), setup: swarmSetup{Mode: "review", Slots: make([]swarmSlot, 4)}}
	p.editor.SetValue("draft")
	m := &model{modal: true, swarm: p}
	for _, cols := range []int{36, 48, 65, 108} {
		m.Update(tea.WindowSizeMsg{Width: cols, Height: 10})
		p.index, p.origin.Delivery = p.deliveryIndex(), ""
		var mode, delivery string
		for _, row := range strings.Split(ansi.Strip(m.View()), "\n") {
			if strings.HasPrefix(row, " Mode ") {
				mode = row
			}
			if strings.HasPrefix(row, " Delivery ") {
				delivery = row
			}
		}
		beforeMode, _, hasMode := strings.Cut(mode, "Review")
		beforeDelivery, _, hasDelivery := strings.Cut(delivery, "Manual")
		if !hasMode || !hasDelivery || !strings.Contains(delivery, "Ctrl+D") || ansi.StringWidth(beforeMode) != ansi.StringWidth(beforeDelivery) {
			t.Fatalf("misaligned settings at %d columns\n%s", cols, m.View())
		}
		m.Update(tea.KeyMsg{Type: tea.KeyRight})
		view := ansi.Strip(m.View())
		if !strings.Contains(view, "Approval") || !strings.Contains(view, "draft") || !strings.Contains(view, "Esc cancel") {
			t.Fatalf("compact view clipped a control at %d columns\n%s", cols, view)
		}
	}
}

func TestPendingDeliveryFitsComparison(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	m := &model{modal: true, cols: 48, rows: 18}
	p := &swarmPage{id: "swarm:test", plan: delegate.NewDelivery(delegate.TaskScope("/test", "one"), delegate.Summarize, 2)}
	m.swarm = p
	p.members = []swarmMember{
		{Agent: agent.Agent{Provider: "claude", JobState: "completed"}, result: delegate.Result{Text: strings.Repeat("line\n", 40) + "last line"}},
		{Agent: agent.Agent{Provider: "codex", JobState: "completed"}},
	}
	p.compareKey(m, "end")
	view := strings.Join(strings.Fields(ansi.Strip(m.View())), " ")
	if !strings.Contains(view, "Summarize & Wait for Approval Ctrl+D cancel") || !strings.Contains(view, "last line") {
		t.Fatal(view)
	}
}
