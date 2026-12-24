package ui

import (
	"fmt"
	"strings"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/delegate"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type sendPage struct {
	source        delegate.Result
	targets       []agent.Agent
	index, offset int
	review, busy  bool
	note          string
	editor        textarea.Model
}

type sendDone struct {
	pasted bool
	err    error
}

func (m *model) openSend(source delegate.Result) {
	// A history entry may still have a live worker. Capture its exact
	// completion before review, so a subsequent retry cannot be closed.
	if source.Key != "" {
		if panes, err := delegate.TaskPanes(m.Session); err == nil {
			if id := panes[source.Key]; id != "" {
				if live, err := delegate.LiveResult(m.Session, id); err == nil && live.Text == source.Text && live.Provider == source.Provider {
					source.Pane, source.Event = id, live.Event
				}
			}
		}
	}
	p := &sendPage{source: source, editor: taskEditor()}
	m.send = p
	p.editor.Placeholder = m.symbols("Add an instruction or leave blank for a summary…")
	p.editor.CharLimit = 0
	m.sizeTask()
	m.refreshRecipients()
}

func (m *model) refreshRecipients() {
	p := m.send
	p.note = ""
	if err := m.Refresh(); err != nil {
		p.note = errorText(err)
		p.targets = nil
		return
	}
	p.targets, p.index = delegate.Recipients(m.Agents, p.source)
	if len(p.targets) == 0 {
		p.note = "Start an interactive agent in this project first"
	}
	if termtext.Message(p.source.Text) == "" {
		p.targets = nil
		p.note = "No task output to send"
	}
	for _, a := range p.targets {
		m.observed[a.Pane] = agent.Inspect(a, a.Directory(m.Dir), agent.Observation{})
	}
}

func (m *model) sendKey(v tea.KeyMsg) tea.Cmd {
	p := m.send
	key := v.String()
	if p.busy {
		return nil
	}
	if !p.review {
		n := len(p.targets)
		switch key {
		case "esc", "q", "ctrl+c", "left":
			m.send = nil
		case "r":
			m.refreshRecipients()
		case "up", "k", "down", "j":
			if n > 0 {
				step := 1
				if key == "up" || key == "k" {
					step = -1
				}
				p.index = (p.index + step + n) % n
				p.note = ""
			}
		case "enter", "right", "l":
			if n == 0 {
				return nil
			}
			p.review, p.offset, p.note = true, 0, ""
			p.editor.Focus()
		}
		return nil
	}
	if !v.Paste {
		switch key {
		case "ctrl+c":
			m.send = nil
			return nil
		case "esc":
			p.review, p.note = false, ""
			p.editor.Blur()
			return nil
		case "tab":
			if p.editor.Focused() {
				p.editor.Blur()
			} else {
				p.editor.Focus()
			}
			return nil
		case "enter":
			target := p.targets[p.index]
			message := p.source.Message(p.editor.Value())
			sessionID, dir, source := m.Session, m.Dir, p.source
			p.busy, p.note = true, ""
			return func() tea.Msg {
				pasted, err := delegate.DeliverResult(sessionID, dir, source, target, message)
				return sendDone{pasted, err}
			}
		case "alt+enter", "alt+ctrl+j":
			v = tea.KeyMsg{Type: tea.KeyEnter}
		}
	}
	if !p.editor.Focused() {
		switch key {
		case "up", "k":
			p.offset--
		case "down", "j":
			p.offset++
		case "pgup":
			p.offset -= max(1, m.rows-p.editor.Height()-8)
		case "pgdown":
			p.offset += max(1, m.rows-p.editor.Height()-8)
		case "home":
			p.offset = 0
		case "end":
			p.offset = 1 << 20
		}
		return nil
	}
	p.note = ""
	var cmd tea.Cmd
	p.editor, cmd = p.editor.Update(cleanPaste(v))
	return cmd
}

func (m *model) finishSend(v sendDone) tea.Cmd {
	p := m.send
	if p == nil {
		return nil
	}
	p.busy = false
	if v.err != nil && !v.pasted {
		p.note = errorText(v.err)
		return nil
	}
	target := p.targets[p.index]
	status := "sent"
	if v.err != nil {
		status = "pasted"
	}
	if v.err == nil {
		sources := p.source.Members
		if p.source.Pane != "" {
			sources = []delegate.Result{p.source}
		}
		for _, source := range sources {
			if !source.Dismiss(m.Session) {
				status = "retained"
			}
		}
	}
	_ = tmux.Run("set-option", "-pt", m.Sidebar, "@aimux_delivery", status+" "+target.Pane)
	m.closing = true
	return tea.Quit
}

func (m *model) sendView(d *dialogLayout) {
	p := m.send
	width, add := d.width, d.add
	if !p.review {
		add(heading, m.symbols("Send back   ·   ")+provider.DisplayName(p.source.Provider)+" result")
		add("1", "Choose an agent")
		d.fitHint("↑↓ move   Enter review   r refresh   Esc cancel", "↑↓ move  Enter review  r refresh Esc")
		if p.note != "" {
			add(strongWarning, p.note)
		}
		count := max(1, d.room()-2)
		start := max(0, p.index-count+1)
		for i := start; i < min(len(p.targets), start+count); i++ {
			a := p.targets[i]
			state := m.observed[a.Pane].Status
			style := statusColors[state]
			if state == "Idle" {
				style = success
			}
			label := m.agentTitle(m.Index(a.Pane))
			if a.Fork.Group != "" {
				label += m.symbols("   ·   ") + a.Fork.GroupLabel(m.Dir)
			}
			d.body = append(d.body, m.fieldLine(i == p.index, style, m.icon(a.Provider)+"  ", fmt.Sprintf("%-9s", state), "  "+label, width))
		}
		if len(p.targets) > 0 {
			a := p.targets[p.index]
			add("2", strings.Repeat(m.symbols("─"), max(1, width-1)))
			add("0", provider.DisplayName(a.Provider)+"   "+displayPath(a.Directory(m.Dir)))
		}
		return
	}
	a := p.targets[p.index]
	add(heading, "Send to "+m.agentTitle(m.Index(a.Pane))+m.symbols("   ·   ")+provider.DisplayName(a.Provider))
	add("1", "Instruction (optional)")
	for _, line := range strings.Split(p.editor.View(), "\n") {
		d.body = append(d.body, " "+line)
	}
	if p.busy {
		add(strongActivity, m.symbols("Sending…"))
	} else {
		action := "Enter send"
		if len(p.source.Members) > 0 {
			action += " & close swarm"
		} else if p.source.Pane != "" {
			action += " & close worker"
		}
		if width < 43 {
			d.action(action + "   Esc back")
		} else {
			d.action(action + "   Esc recipients")
		}
		if p.editor.Focused() {
			d.hint("Alt+Enter newline   Tab review")
		} else {
			d.hint("↑↓ scroll   Tab edit")
		}
	}
	if p.note != "" {
		for _, line := range strings.Split(ansi.Wrap(p.note, max(1, width-1), ""), "\n") {
			add(strongFailure, line)
		}
	}
	wrapped := strings.Split(ansi.Hardwrap(p.source.Message(p.editor.Value()), max(1, width-1), true), "\n")
	count := max(1, d.room()-1)
	p.offset = max(0, min(p.offset, len(wrapped)-count))
	end := min(len(wrapped), p.offset+count)
	add(heading, fmt.Sprintf(m.symbols("Outgoing message   %d–%d of %d"), p.offset+1, end, len(wrapped)))
	for _, s := range wrapped[p.offset:end] {
		add("0", s)
	}
}
