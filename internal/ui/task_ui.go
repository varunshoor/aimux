package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/delegate"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type taskPage struct {
	delivery                         delegate.DeliveryMode
	origin, originPID                string
	scope, source, mode, note, draft string
	busy, shared                     bool
	editor                           textarea.Model
	record                           delegate.Task
	history                          []delegate.Task
	index, offset                    int
}

type taskSubmitted struct{ err error }

type taskTick struct{}

func (p *taskPage) recipient() string {
	if p.record.Key != "" {
		return p.record.Origin
	}
	return p.origin
}

func (m *model) openTasks() error {
	name, err := tmux.Output("display-message", "-pt", m.Sidebar, "#{session_name}")
	if err != nil {
		return err
	}
	p := &taskPage{shared: !m.settings().Worktrees.Enabled, scope: delegate.TaskScope(m.Dir, name), source: m.Dir, editor: taskEditor()}
	m.tasks = p
	if i := m.Index(m.cursor); i >= 0 {
		a := m.Agents[i]
		if a.Fork.TaskKey != "" {
			m.initial = m.showTask(a.Fork.TaskKey)
			return nil
		}
		p.source = a.Directory(m.Dir)
		if a.JobState == "" && provider.Builtin(a.Provider) != nil {
			p.origin, p.originPID = a.Pane, a.PID
		}
	}
	if len(m.workers()) == 0 {
		m.taskHistory()
	} else {
		m.newPicker()
	}
	return nil
}

func (m *model) taskHistory() {
	p := m.tasks
	p.mode, p.note, p.index, p.history = "history", "", 0, nil
	rows, err := delegate.ListTasks(p.scope)
	if err != nil {
		p.note = errorText(err)
		return
	}
	panes, err := delegate.TaskPanes(m.Session)
	if err != nil {
		p.note = errorText(err)
		return
	}
	for i, t := range rows {
		if t.Status == "running" && panes[t.Key] == "" {
			rows[i].Status = "stopped"
		}
	}
	p.history = rows
}

func (m *model) showTask(key string) tea.Cmd {
	p := m.tasks
	t, err := delegate.LoadTask(key)
	if err != nil || !strings.HasPrefix(key, p.scope+"/") {
		m.taskHistory()
		p.note = "Task unavailable in this project"
		return nil
	}
	p.mode, p.record, p.note = "result", t, ""
	panes, err := delegate.TaskPanes(m.Session)
	if err != nil {
		p.note = errorText(err)
		return nil
	}
	pane := panes[key]
	if t.Status == "running" {
		if pane == "" {
			p.record.Status = "stopped"
			return nil
		}
		encoded, _ := tmux.Output("show-options", "-pqv", "-t", pane, "@aimux_progress")
		p.record.Result = delegate.DecodeProgress(encoded)
		return tea.Tick(time.Second, func(time.Time) tea.Msg { return taskTick{} })
	}
	if pane != "" {
		event, _ := tmux.Output("show-options", "-pqv", "-t", pane, "@aimux_job_event")
		if event != "" {
			_ = tmux.Run("set-option", "-pt", m.Sidebar, "@aimux_task_read", key+" "+event)
		}
	}
	return nil
}

func (m *model) editTask(text string) {
	p := m.tasks
	p.mode, p.note = "edit", ""
	p.editor = taskEditor()
	p.editor.Placeholder = m.symbols("Describe the task and expected result…")
	p.editor.CharLimit = 0
	m.sizeTask()
	p.editor.SetValue(text)
	p.editor.Focus()
}

func (m *model) taskKey(v tea.KeyMsg) tea.Cmd {
	p := m.tasks
	key := v.String()
	if p.busy {
		return nil
	}
	if p.mode == "edit" {
		p.note = ""
		if !v.Paste {
			if next := deliveryKey(p.delivery, key, !p.editor.Focused()); next != p.delivery {
				if p.record.Key == "" && p.originPID != "" || p.record.Key != "" && p.record.OriginPID != "" {
					p.delivery = next
					m.sizeTask()
				} else {
					p.note = "Choose an interactive agent to enable delivery"
				}
				return nil
			}
			if !p.editor.Focused() {
				switch key {
				case "enter", "down", "tab", "shift+tab", "esc":
					return p.editor.Focus()
				}
			}
			switch key {
			case "ctrl+c", "esc":
				if p.record.Key != "" {
					return m.showTask(p.record.Key)
				}
				m.tasks = nil
				return nil
			case "up", "shift+tab":
				if key == "shift+tab" || upToDelivery(&p.editor) {
					p.editor.Blur()
					return nil
				}
			case "ctrl+w":
				if m.settings().Worktrees.Enabled && p.record.Key == "" {
					p.shared = !p.shared
				}
				return nil
			case "tab":
				if p.record.Key == "" {
					p.draft = p.editor.Value()
					p.mode = ""
					m.newPicker()
				}
				return nil
			case "enter":
				task := p.record
				task.Delivery = delegate.NewDelivery(p.scope, p.delivery, 1)
				if task.Key == "" {
					task.Origin, task.OriginPID = p.origin, p.originPID
				}
				task.Prompt = strings.TrimSpace(p.editor.Value())
				if len(task.Prompt) == 0 {
					p.note = "Enter instructions first"
					return nil
				}
				if len(task.Prompt) > 4096 {
					p.note = "Task exceeds 4096 bytes"
					return nil
				}
				p.busy = true
				c := delegate.NewCaller(m.Sidebar, m.Session, p.source)
				scope, shared := p.scope, p.shared
				return func() tea.Msg { return taskSubmitted{c.RunTask(scope, task, shared)} }
			case "alt+enter", "alt+ctrl+j":
				v = tea.KeyMsg{Type: tea.KeyEnter}
			}
		}
		var cmd tea.Cmd
		p.editor, cmd = p.editor.Update(cleanPaste(v))
		return cmd
	}
	switch key {
	case "ctrl+c", "q":
		m.tasks = nil
	case "ctrl+d":
		if p.mode == "result" && p.record.Delivery.State() == "" {
			if err := p.record.Delivery.Reserve("Auto-send cancelled"); err != nil {
				p.note = errorText(err)
			}
		}
	case "n":
		p.delivery = ""
		p.mode, p.draft, p.shared = "", "", !m.settings().Worktrees.Enabled
		m.newPicker()
	case "esc", "tab":
		if p.mode == "result" {
			m.taskHistory()
		} else if key == "tab" {
			m.newPicker()
		} else {
			m.tasks = nil
		}
	case "up", "k", "down", "j", "pgup", "pgdown":
		step := 1
		if key == "pgup" || key == "pgdown" {
			step = max(1, m.rows-9)
			if p.mode == "result" {
				step = max(1, step-len(m.deliveryStatus(m.contentWidth(), p.record.Delivery)))
			}
		}
		if key == "up" || key == "k" || key == "pgup" {
			step = -step
		}
		if p.mode == "history" {
			p.index = max(0, min(len(p.history)-1, p.index+step))
		} else {
			p.offset = max(0, p.offset+step)
		}
	case "enter":
		if p.mode == "history" && len(p.history) > 0 {
			p.offset = 0
			return m.showTask(p.history[p.index].Key)
		}
	case "b":
		if p.mode == "history" {
			if len(p.history) == 0 {
				return nil
			}
			if p.history[p.index].Status != "completed" {
				p.note = "Choose a completed task"
				return nil
			}
			p.offset = 0
			if cmd := m.showTask(p.history[p.index].Key); cmd != nil {
				return cmd
			}
		}
		if p.mode == "result" && p.record.Status == "completed" {
			m.openSend(delegate.SavedResult(p.record))
		} else {
			p.note = "Choose a completed task"
		}
	case "r", "R", "m":
		if p.mode == "history" {
			m.taskHistory()
			return nil
		}
		t := p.record
		if t.Status == "running" {
			return nil
		}
		if t.Branch != "" {
			if _, err := t.Checkout(); err != nil {
				p.note = errorText(err)
				return nil
			}
		}
		if key == "m" {
			if t.Branch == "" {
				p.note = m.symbols("Shared checkout · changes already in place")
				return nil
			}
			m.tasks = nil
			return m.loadTrees(t.Dir, true)
		}
		text := ""
		if key == "R" {
			text = t.Prompt
		}
		p.delivery = ""
		m.editTask(text)
	}
	return nil
}

func (m *model) taskView(d *dialogLayout) {
	p, t := m.tasks, m.tasks.record
	width, add := d.width, d.add
	d.warning = p.note
	if p.mode == "history" {
		add(heading, fmt.Sprintf(m.symbols("Task history   ·   %d"), len(p.history)))
		d.fitHint("↑↓ select   Enter result   n new   r refresh   Esc close", "↑↓  Enter result  n new r refresh Esc")
		if len(p.history) == 0 {
			add("2", "No saved tasks in this project")
		}
		count := max(1, d.room())
		start := max(0, p.index-count+1)
		for i := start; i < min(start+count, len(p.history)); i++ {
			item := p.history[i]
			d.body = append(d.body, m.fieldLine(i == p.index, jobStyle(item.Status), item.Updated.Local().Format("Jan 02 15:04")+"  ",
				fmt.Sprintf("%-9s", item.Status), " "+m.icon(item.Provider)+"  "+termtext.Title(item.Prompt), width))
		}
		return
	}
	providerID := provider.DisplayName(t.Provider) + m.symbols("   ·   ") + t.Choice.Name()
	if p.mode == "edit" {
		add(heading, m.symbols("Task   ›   ")+providerID)
		delivery, detail := m.deliveryHint(p.delivery, p.recipient(), !p.editor.Focused())
		if m.rows >= 10+len(delivery)+len(detail) {
			add("0", m.dialogIntro(width))
			delivery = append(delivery, detail...)
		}
		if t.Key != "" {
			if t.Branch == "" {
				add(strongWarning, m.symbols("Same checkout · shared edits   ")+displayPath(t.Dir))
			} else {
				add(success, "Same checkout   "+displayPath(t.Dir))
			}
			add("0", m.symbols("Fresh turn · include any instructions the worker needs"))
		} else {
			if p.shared {
				add(strongWarning, m.symbols("Shared checkout · edits go directly into this folder"))
			} else {
				add(strongSuccess, m.symbols("New worktree · isolated copy of this checkout"))
			}
			add("0", displayPath(p.source))
		}
		d.body = append(d.body, delivery...)
		if p.busy {
			add(strongActivity, m.symbols("Starting task…"))
			return
		}
		for _, line := range strings.Split(p.editor.View(), "\n") {
			d.body = append(d.body, " "+line)
		}
		if !p.editor.Focused() {
			d.hint("← → change delivery")
			d.hint("↓ or Enter edit task   Esc back")
		} else {
			d.fitHint("Enter run   Alt+Enter newline   Esc cancel", "Enter run   Alt+Enter newline   Esc")
			if t.Key != "" {
				d.hint("↑ delivery")
			} else if !m.settings().Worktrees.Enabled {
				d.fitHint("↑ delivery   Tab model   Worktrees disabled", "↑ delivery   Tab model")
			} else {
				d.fitHint("↑ delivery   Tab model   Ctrl+W switch checkout", "↑ delivery  Tab model Ctrl+W checkout")
			}
		}
		if d.room() > 0 {
			add("2", fmt.Sprintf(m.symbols("%d/4096 bytes · no chat attached · saved locally"), len(p.editor.Value())))
		}
		return
	}
	d.body = append(d.body, m.fieldLine(false, jobStyle(t.Status), "", t.Status, fmt.Sprintf(m.symbols("   ·   %s   ·   Run %d"), providerID, t.Attempt), width))
	if t.Branch == "" {
		add(strongWarning, "Shared checkout   "+displayPath(t.Dir))
	} else {
		add("0", displayPath(t.Dir))
	}
	d.body = append(d.body, m.deliveryStatus(width, t.Delivery)...)
	if t.Status != "running" {
		hint := "r revise   R retry"
		if t.Status == "completed" {
			hint = "b send back   " + hint
		}
		if t.Branch != "" {
			hint += "   m merge"
		}
		d.hint(hint)
	}
	d.hint("↑↓ scroll   Tab history   n new   q close")
	add("2", strings.Repeat(m.symbols("─"), max(0, width-1)))
	result := t.Result
	if result == "" {
		result = "No output"
	}
	section := "Result"
	if t.Status == "running" {
		section = "Recent activity"
		if t.Result == "" {
			result = m.symbols("Working…")
		}
	}
	text := "Task\n" + t.Prompt + "\n\n" + section + "\n" + result
	lines := strings.Split(ansi.Hardwrap(text, max(1, width-1), true), "\n")
	count := max(1, d.room())
	p.offset = min(p.offset, max(0, len(lines)-count))
	for _, line := range lines[p.offset:min(len(lines), p.offset+count)] {
		style := "0"
		if line == "Task" || line == section {
			style = heading
		}
		add(style, line)
	}
}
