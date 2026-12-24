package ui

import (
	"github.com/varunshoor/aimux/internal/agent"

	tea "github.com/charmbracelet/bubbletea"
)

// Run pane reads off the keyboard event loop. Do not persist captures.
func (m *model) observe() tea.Cmd {
	list := append([]agent.Agent(nil), m.Agents...)
	before, dir := m.observed, m.Dir
	return func() tea.Msg { return agent.InspectAll(list, dir, before) }
}
