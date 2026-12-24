package ui

import (
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/delegate"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

const shortcutDelay = 150 * time.Millisecond

// The timer returns the same pointer, so a cancelled keystroke can never
// trigger a later shortcut, even if the same key is pressed again.
type pendingStroke struct {
	key    tea.KeyMsg
	cursor string
	agent  agent.Agent
}

type sidebarDraft struct {
	editor  textarea.Model
	target  agent.Agent
	problem string
}

func (m *model) guardSidebar() bool {
	return m.settings().General.TypingGuard && !m.modal && !m.busy && m.pendingClose == nil && m.rename == "" && m.historyProvider == ""
}

func (m *model) selectedAgent() agent.Agent {
	if i := m.Index(m.cursor); i >= 0 {
		return m.Agents[i]
	}
	return agent.Agent{}
}

func (m *model) guardKey(key tea.KeyMsg) (tea.Cmd, bool) {
	// Bubble Tea can coalesce ordinary input. A chunk such as "enter"
	// is literal text, even when its spelling matches a named key.
	if key.Type == tea.KeyRunes && len(key.Runes) > 1 {
		key.Paste = true
	}
	key = cleanPaste(key)
	if key.Type == tea.KeySpace {
		key.Runes = []rune{' '}
	}
	if m.draft != nil {
		return m.editDraft(key), true
	}
	first := m.stroke
	m.stroke = nil
	if key.Type == tea.KeyUp || key.Type == tea.KeyDown {
		m.SidebarFocused = true
	}
	if first == nil && len(m.Agents) == 0 {
		return nil, false
	}
	text := !key.Alt && (key.Type == tea.KeyRunes || key.Type == tea.KeySpace)
	if !text && !key.Paste {
		if first != nil && key.Type == tea.KeyEnter {
			m.beginDraft(first.agent, string(first.key.Runes))
			return nil, true
		}
		return nil, first != nil && (key.Type == tea.KeyEsc || key.Type == tea.KeyBackspace)
	}
	m.SidebarFocused = true
	if first != nil {
		m.beginDraft(first.agent, string(first.key.Runes)+string(key.Runes))
		return nil, true
	}
	if key.Paste || len(key.Runes) != 1 {
		m.beginDraft(m.selectedAgent(), string(key.Runes))
		return nil, true
	}
	stroke := &pendingStroke{key: key, cursor: m.cursor, agent: m.selectedAgent()}
	m.stroke = stroke
	return tea.Tick(shortcutDelay, func(time.Time) tea.Msg { return stroke }), true
}

func (m *model) beginDraft(a agent.Agent, text string) {
	d := &sidebarDraft{editor: taskEditor()}
	d.editor.CharLimit = 0
	d.editor.Placeholder = m.symbols("Type your draft…")
	d.editor.Prompt = m.symbols("│ ")
	d.editor.Focus()
	d.editor.SetValue(text)
	if targets, _ := delegate.Recipients([]agent.Agent{a}, delegate.Result{}); len(targets) > 0 && a.PID != "" {
		d.target = a
	}
	m.draft = d
}

func (m *model) editDraft(key tea.KeyMsg) tea.Cmd {
	d := m.draft
	switch key.String() {
	case "esc", "ctrl+c":
		m.draft = nil
	case "tab":
		targets, i := delegate.Recipients(m.Agents, delegate.Result{Origin: d.target.Pane})
		if len(targets) == 0 {
			d.problem = "No interactive agents"
			return nil
		}
		if targets[i].Pane == d.target.Pane {
			i = (i + 1) % len(targets)
		}
		d.target, d.problem = targets[i], ""
	case "alt+enter":
		d.editor.InsertString("\n")
	case "enter":
		if d.target.Pane == "" {
			d.problem = "Press Tab to pick an agent"
			return nil
		}
		if err := delegate.PasteDraft(m.Session, m.Dir, d.target, d.editor.Value()); err != nil {
			d.problem = errorText(err)
			return nil
		}
		// The paste succeeded. Don't offer a duplicate if focus fails.
		m.draft, m.origin, m.note = nil, "", ""
		if err := m.Focus(d.target.Pane); err != nil {
			m.noteStyle, m.note = warning, "Pasted. Check "+d.target.DisplayName()
			return nil
		}
		m.markRead(d.target.Pane)
		m.focusAgent(m.Active)
	default:
		d.problem = ""
		var cmd tea.Cmd
		d.editor, cmd = d.editor.Update(key)
		return cmd
	}
	return nil
}

func (d *sidebarDraft) view(layout *dialogLayout) {
	layout.add(heading, "Unsent draft")
	if d.target.Pane == "" {
		layout.add(warning, "Choose an agent")
	} else {
		layout.add("1", "To "+d.target.DisplayName())
	}
	layout.hint("Enter paste only")
	layout.hint("Tab agent   Esc discard")
	if d.problem != "" {
		for _, line := range strings.Split(ansi.Wrap(d.problem, max(1, layout.width-1), ""), "\n") {
			layout.add(warning, line)
		}
	}
	d.editor.SetWidth(max(4, layout.width-1))
	d.editor.SetHeight(max(1, layout.room()))
	for _, line := range strings.Split(d.editor.View(), "\n") {
		layout.body = append(layout.body, ansi.Truncate(" "+line, layout.width, ""))
	}
}
