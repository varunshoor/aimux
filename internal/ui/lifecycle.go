package ui

import (
	"errors"
	"fmt"
	"strings"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/delegate"
	"github.com/varunshoor/aimux/internal/tmux"
	"github.com/varunshoor/aimux/internal/worktree"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Keep the selected process and checkout snapshot together. Neither the
// cursor nor a newly allocated checkout with the same name grants consent.
type closePrompt struct {
	agent  agent.Agent
	review worktree.Review
}

func (m *model) closeSelected() error {
	id := m.cursor
	if strings.HasPrefix(id, "group:") {
		return errors.New("select an agent to kill")
	}
	if id == "" {
		return nil
	}
	i := m.Index(id)
	// A quick launch publishes its pane ID before the first observer poll
	// picks up the provider process.
	if i >= 0 && m.Agents[i].PID == "" {
		if err := m.Refresh(); err != nil {
			return err
		}
		i = m.Index(id)
	}
	if i < 0 {
		return errors.New("agent already exited")
	}
	a := m.Agents[i]
	if m.settings().Worktrees.AutoCleanup {
		if review, ok := worktree.InteractiveCleanup(m.Session, a); ok {
			if review.UnchangedSinceLaunch() {
				return m.closeAgent(a, &review.Record)
			}
			m.pendingClose = &closePrompt{a, review}
			return nil
		}
		if target, ok := delegate.DismissTarget(a); ok {
			return m.closeAgent(a, &target)
		}
	}
	return m.closeAgent(a, nil)
}

func (m *model) closeAgent(a agent.Agent, cleanup *worktree.Record) error {
	if err := m.Close(a); err != nil {
		return err
	}
	m.origin = ""
	m.sync()
	if cleanup != nil && m.Index(a.Pane) < 0 {
		if err := cleanup.RemoveUnchanged(); err != nil {
			m.cleanupNote(worktree.Summary{Kept: 1})
			m.noteStyle, m.note = warning, m.symbols("Kept worktree · w to view")
		} else {
			m.cleanupNote(worktree.Summary{Removed: 1})
			m.noteStyle, m.note = success, "Deleted worktree + branch"
		}
	}
	m.focusAgent(m.Active)
	return nil
}

func (m *model) closeKey(key tea.KeyMsg) {
	if key.Paste {
		return
	}
	p := m.pendingClose
	switch key.String() {
	case "esc", "ctrl+c", "q", "enter":
		m.pendingClose = nil
	case "y", "n":
		if len(m.closeChoices(m.contentWidth())) > m.rows {
			return
		}
		m.pendingClose = nil
		if err := m.closeAgent(p.agent, nil); err != nil {
			m.report(err)
			return
		}
		if key.String() == "n" || m.Index(p.agent.Pane) >= 0 {
			return
		}
		// Archive only the snapshot shown for this decision. Further edits
		// while the prompt was open leave the checkout in place.
		if err := p.review.Archive(true, worktree.CheckUnused); err != nil {
			m.cleanupNote(worktree.Summary{Kept: 1})
			m.noteStyle, m.note = warning, m.symbols("Kept worktree · w to view")
		} else {
			m.cleanupNote(worktree.Summary{Archived: 1})
			m.noteStyle, m.note = success, m.symbols("Archived · w then u")
		}
	}
}

// Replace the shortcuts while keeping the selected agent visible. Wrap the
// branch so similarly named checkouts can be distinguished by their suffix.
func (m *model) closeChoices(width int) []string {
	var lines []string
	add := func(style, text string) {
		for _, line := range strings.Split(ansi.Wrap(text, max(1, width-1), ""), "\n") {
			lines = append(lines, m.styledLine(style, line, width))
		}
	}
	add(strongWarning, "Worktree has changes")
	add("1", m.pendingClose.review.Record.Branch)
	add(keyHints, "y    Close and archive")
	add(keyHints, "n    Close and keep")
	add(keyHints, "Esc  Cancel")
	return lines
}

// A worker can disappear after a dialog, an automatic delivery or a normal
// pane exit. Never use the cursor or the replacement preview to identify it.
func (m *model) cleanupClosed(previous []agent.Agent) {
	if !m.settings().Worktrees.AutoCleanup {
		return
	}
	var closed []agent.Lineage
	for _, a := range previous {
		if a.Fork.Branch != "" && m.Index(a.Pane) < 0 {
			closed = append(closed, a.Fork)
		}
	}
	m.cleanupNote(worktree.AfterClose(m.settings().Worktrees, closed))
}

func (m *model) cleanupNote(s worktree.Summary) {
	if s != (worktree.Summary{}) && tmux.PaneID.MatchString(m.Sidebar) {
		_ = tmux.Run("set-option", "-pt", m.Sidebar, "@aimux_cleanup_summary", s.String())
	}
	if n := s.Removed + s.Archived + s.Purged; n > 0 {
		m.noteStyle, m.note = success, fmt.Sprintf("Cleaned %d worktrees", n)
	}
}
