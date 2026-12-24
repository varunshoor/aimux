package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/varunshoor/aimux/internal/provider"

	tea "github.com/charmbracelet/bubbletea"
)

type historyMsg struct {
	provider string
	rows     []provider.Conversation
	err      error
}

func historyCmd(providerID, dir string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		reader, ok := provider.Builtin(providerID).(provider.Resumable)
		if !ok {
			return historyMsg{provider: providerID, err: errors.New("resume unavailable")}
		}
		rows, err := reader.History(ctx, dir)
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		return historyMsg{providerID, rows, err}
	}
}

func (m *model) resumeKey(key string) tea.Cmd {
	if key == "esc" || key == "q" || key == "ctrl+c" {
		m.historyProvider = ""
		m.historyRows = nil
		m.note = ""
		return nil
	}
	if i := slices.Index(shortcuts, key); i >= 0 && slices.Contains(m.providers(), provider.Names[i]) {
		m.historyProvider = provider.Names[i]
		m.historyRows = nil
		m.historyIndex = 0
		m.noteStyle, m.note = activity, m.symbols("Loading…")
		return historyCmd(m.historyProvider, m.Dir)
	}
	n := len(m.historyRows)
	if n == 0 {
		return nil
	}
	switch key {
	case "up", "k":
		m.historyIndex = (m.historyIndex + n - 1) % n
	case "down", "j":
		m.historyIndex = (m.historyIndex + 1) % n
	case "enter":
		selected := m.historyRows[m.historyIndex]
		providerID := m.historyProvider
		m.historyProvider = ""
		m.historyRows = nil
		m.note = ""
		m.sync()
		for _, a := range m.Agents {
			if a.Provider == providerID && (a.Thread == selected.ID || m.observed[a.Pane].Thread == selected.ID) {
				m.report(m.SwitchTo(a.Pane, false))
				m.focusAgent(m.Active)
				return nil
			}
		}
		m.report(m.Resume(providerID, selected))
		m.focusAgent(m.Active)
	}
	return nil
}

func (m *model) resumeView(d *dialogLayout) {
	add := d.add
	add(heading, "Resume  /  "+m.historyProvider)
	for _, line := range m.launchHints() {
		if line != "" {
			d.hint(line)
		}
	}
	d.hint("↑↓ select  ↵ open  Esc")
	if m.note != "" {
		add(m.noteStyle, m.note)
	}
	count := max(1, d.room()/2)
	start := max(0, m.historyIndex-count+1)
	for i, row := range m.historyRows[start:min(len(m.historyRows), start+count)] {
		color := "0"
		if start+i == m.historyIndex {
			color = selected
		}
		title := row.Title
		if title == "" {
			title = "Untitled"
		}
		add(color, title)
		add("2", fmt.Sprintf(m.symbols("  %s · %s"), time.Unix(row.Updated, 0).Format("02 Jan 06 15:04"), row.ID[max(0, len(row.ID)-6):]))
	}
}
