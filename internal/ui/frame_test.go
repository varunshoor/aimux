package ui

import (
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/delegate"
	"github.com/varunshoor/aimux/internal/provider"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func checkFooter(t *testing.T, view string, height int, want ...string) {
	t.Helper()
	lines := strings.Split(ansi.Strip(view), "\n")
	if len(lines) != height || !strings.Contains(lines[height-len(want)-1], "────") {
		t.Fatalf("missing footer divider at height %d\n%s", height, view)
	}
	for i, text := range want {
		if !strings.Contains(lines[height-len(want)+i], text) {
			t.Fatalf("expected %q in footer row %d\n%s", text, i, view)
		}
	}
}

func TestTaskFooterThroughPickerAndEditor(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 110, Height: 33}, {Width: 64, Height: 18}, {Width: 48, Height: 10}} {
		p := &modelPicker{index: 3, note: "Review the selection"}
		m := &model{modal: true, tasks: &taskPage{editor: taskEditor()}, picker: p}
		m.Update(size)
		checkFooter(t, m.View(), m.rows, "Enter use selection", "Task history")
		if view := ansi.Strip(m.View()); !strings.Contains(view, "agy") || !strings.Contains(view, p.note) {
			t.Fatalf("provider selection or note hidden\n%s", view)
		}
		p.provider, p.index, p.note = "codex", 49, ""
		p.options = make([]provider.Option, 50)
		p.options[p.index] = provider.Option{ID: "last", Label: "Selected model"}
		checkFooter(t, m.View(), m.rows, "Enter choose", "i enter model ID")
		if !strings.Contains(m.View(), "Selected model") {
			t.Fatal(m.View())
		}
		p.effort = &effortPage{levels: []string{"low", "high"}, index: 1}
		checkFooter(t, m.View(), m.rows, "Enter confirm")
		m.picker = nil
		m.editTask("Check this draft")
		checkFooter(t, m.View(), m.rows, "Enter run", "Tab model")
		if !strings.Contains(ansi.Strip(m.View()), "Check this draft") {
			t.Fatal(m.View())
		}
		m.tasks.mode = "history"
		m.tasks.history = make([]delegate.Task, 50)
		m.tasks.index = 49
		m.tasks.history[49].Prompt = "Last task"
		checkFooter(t, m.View(), m.rows, "Enter result")
		if !strings.Contains(ansi.Strip(m.View()), "Last task") {
			t.Fatal(m.View())
		}
	}
}

func TestDialogFooters(t *testing.T) {
	for _, tc := range []struct {
		name  string
		m     *model
		hints []string
	}{
		{"agent", &model{picker: &modelPicker{}}, []string{"Enter use selection"}},
		{"filter", &model{picker: &modelPicker{provider: "codex", editing: true}}, []string{"Esc reset"}},
		{"fork", &model{forkMenu: &forkMenu{target: "claude"}}, []string{"Enter review"}},
		{"handoff", taskFixture("user message"), []string{"Enter sends context", "Tab review"}},
		{"send", &model{send: &sendPage{editor: taskEditor()}}, []string{"Enter review"}},
		{"resume", &model{historyProvider: "codex"}, []string{"Claude", "OpenCode", "open"}},
		{"worktrees", &model{trees: &treePage{}}, []string{"r refresh"}},
		{"merge", &model{trees: &treePage{merge: true, entries: []treeEntry{{}}}}, []string{"Space select", "Enter apply"}},
		{"diff", &model{trees: &treePage{diff: "short diff"}}, []string{"Esc back"}},
		{"comparison", &model{swarm: &swarmPage{id: "swarm:1", members: []swarmMember{{}}}}, []string{"b send all", "Esc back"}},
		{"result", &model{tasks: &taskPage{mode: "result", editor: taskEditor(), record: delegate.Task{Status: "completed"}}}, []string{"b send back", "Tab history"}},
		{"details", &model{details: &detailPage{}}, []string{"Tab keys"}},
		{"quit", &model{quitProject: "demo"}, []string{"y stop all and quit"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.m
			m.modal, m.rows, m.cols = true, 32, 110
			m.sizeTask()
			checkFooter(t, m.View(), m.rows, tc.hints...)
			// Inner dimensions of a framed dialog on a 44×12 terminal.
			m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
			lines := strings.Split(ansi.Strip(m.View()), "\n")
			for _, line := range lines[len(lines)-len(tc.hints):] {
				if strings.Contains(line, "…") {
					t.Fatalf("clipped shortcut after resize: %s", line)
				}
			}
		})
	}
	inbox := &globalInbox{cols: 80, height: 19}
	checkFooter(t, inbox.View(), inbox.height, "Enter jump")
}

func TestDialogFrame(t *testing.T) {
	for _, mode := range []string{"unicode", "ascii"} {
		cfg := config.Defaults()
		cfg.General.Icons = mode
		child := &model{modal: true, appearance: appearance{&cfg}, picker: &modelPicker{}}
		child.Dir = "/work/demo"
		frame := &dialogFrame{Model: child, appearance: child.appearance, kind: "models"}
		for range 42 {
			frame.backdrop = append(frame.backdrop, "Sidebar · "+strings.Repeat("界", 118))
		}
		for _, size := range []tea.WindowSizeMsg{{Width: 130, Height: 40}, {Width: 80, Height: 23}, {Width: 44, Height: 12}, {Width: 38, Height: 10}, {Width: 160, Height: 42}} {
			frame.Update(size)
			view := frame.View()
			lines := strings.Split(ansi.Strip(view), "\n")
			for _, line := range lines {
				if ansi.StringWidth(line) > size.Width-1 {
					t.Fatalf("overflow at %v: %q", size, line)
				}
			}
			if size.Width < 44 {
				if view != child.View() {
					t.Fatal("frame obscured a small terminal")
				}
				continue
			}
			if len(lines) != size.Height || frame.top > 0 && !strings.Contains(lines[0], "Sidebar") || !strings.Contains(view, "New agent") {
				t.Fatalf("missing backdrop or content at %v\n%s", size, view)
			}
			if size.Width >= 80 && (child.cols != 64 || child.rows != 18) {
				t.Fatalf("unexpected picker size %d x %d", child.cols, child.rows)
			}
			border := "╭─ models "
			if mode == "ascii" {
				border = "+- models "
			}
			if !strings.HasPrefix(ansi.Cut(lines[frame.top], frame.left, size.Width), border) {
				t.Fatalf("border position %q", lines[frame.top])
			}
			bottom := frame.top + frame.boxHeight - 1
			rule := "────"
			if mode == "ascii" {
				rule = "----"
			}
			if !strings.Contains(lines[bottom-2], rule) || !strings.Contains(lines[bottom-1], "Esc cancel") {
				t.Fatalf("picker shortcuts moved after resize to %v\n%s", size, view)
			}
			if strings.Contains(ansi.Cut(lines[frame.top+1], frame.left, frame.left+frame.boxWidth), "界") {
				t.Fatal("background escaped clipping")
			}
		}
	}
}

func TestDialogIntroductions(t *testing.T) {
	for _, cols := range []int{40, 64, 108} {
		check := func(m *model, title, brief, full string) {
			t.Helper()
			m.cols, m.rows, m.modal = cols, 18, true
			m.Dir = "/work/demo"
			m.sizeTask()
			lines := strings.Split(ansi.Strip(m.View()), "\n")
			want := brief
			if cols == 108 {
				want = full
			}
			if len(lines) < 3 || !strings.Contains(lines[1], title) || !strings.Contains(lines[2], want) || strings.Contains(lines[2], "…") {
				t.Fatalf("%s at %d columns: missing introduction %q below heading\n%s", title, cols, want, strings.Join(lines, "\n"))
			}
		}

		task := &model{tasks: &taskPage{editor: taskEditor()}, picker: &modelPicker{}}
		check(task, "New task", "one worker", "chat history")
		task.picker = nil
		task.editTask("Review the tests")
		check(task, "Task", "one worker", "chat history")
		fork := &model{forkMenu: &forkMenu{title: "Previous conversation", target: "claude"}}
		check(fork, "Fork conversation", "Branch off", "Both stay open")
		fork.forkMenu.handoff = true
		check(fork, "Hand off", "another agent", "this checkout")
		fork.forkMenu.review = true
		fork.prepareTask()
		check(fork, "Share with", "another agent", "this checkout")
		swarm := &model{swarm: &swarmPage{editor: taskEditor()}}
		check(swarm, "New swarm", "2–4 workers", "compare their results")
	}
}

func TestReviewFitsAfterIntroduction(t *testing.T) {
	for _, handoff := range []bool{false, true} {
		m := taskFixture(strings.Repeat("context\n", 40) + "last message")
		if !handoff {
			m.forkMenu.handoff = false
			m.forkMenu.task = nil
		}
		for _, size := range []tea.WindowSizeMsg{{Width: 66, Height: 20}, {Width: 40, Height: 10}} {
			m.Update(size)
			m.forkKey("end")
			view := ansi.Strip(m.View())
			if !strings.Contains(view, "last message") || !strings.Contains(view, "Esc") {
				t.Fatalf("review clipped, handoff=%t\n%s", handoff, view)
			}
		}
	}
}
