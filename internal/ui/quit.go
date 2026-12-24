package ui

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/tmux"

	tea "github.com/charmbracelet/bubbletea"
)

func liveCounts(agents []agent.Agent) (interactive, workers int) {
	for _, a := range agents {
		switch a.JobState {
		case "":
			interactive++ // even idle agents can have unsent input
		case "completed", "failed": // only a result viewer remains
		default:
			workers++
		}
	}
	return
}

func (m *model) quitView(d *dialogLayout) {
	add := d.add
	agents, workers := liveCounts(m.Agents)
	add(heading, "Quit AIMux in "+m.quitProject+"?")
	add("0", fmt.Sprintf("Interactive agents  %d     Running workers  %d", agents, workers))
	add("0", "")
	add(strongWarning, "Unsent input and running work can be lost.")
	add("0", "Saved history and unmerged changes stay on disk.")
	d.hint("y stop all and quit     n / Esc cancel")
}

func (m *model) quitKey(v tea.KeyMsg) tea.Cmd {
	if v.Paste {
		return nil
	}
	switch v.String() {
	case "y":
		if err := tmux.Run("set-option", "-pt", m.Sidebar, "@aimux_quit", m.cursor); err != nil {
			m.report(err)
		}
		return tea.Quit
	case "n", "esc", "q", "ctrl+c", "enter":
		return tea.Quit
	}
	return nil
}

// Never apply an earlier approval to a replacement process or a worker
// that started while the prompt was open. Finished viewers need no consent.
func coveredByQuit(before, after []agent.Agent) bool {
	for _, a := range after {
		if a.JobState == "completed" || a.JobState == "failed" {
			continue
		}
		if !slices.ContainsFunc(before, func(old agent.Agent) bool {
			return old.Pane == a.Pane && old.PID == a.PID && old.Provider == a.Provider && old.JobState == a.JobState && old.JobEvent == a.JobEvent
		}) {
			return false
		}
	}
	return true
}

func (m *model) stopAll() tea.Cmd {
	if err := m.stopProject(); err != nil {
		m.report(err)
		return nil
	}
	m.closing = true
	return tea.Quit
}

func (m *model) stopProject() error {
	before := m.Agents
	if err := m.Refresh(); err != nil {
		return err
	}
	if !coveredByQuit(before, m.Agents) {
		return errors.New(m.symbols("agents changed · press q again"))
	}
	// A standalone project's last window should return to the invoking shell.
	if !m.standalone {
		if err := m.KeepSession(); err != nil {
			return err
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// Stop interactive callers before their workers. The sidebar stays alive
	// until all tracked panes are gone. Leave other windows and projects alone.
	for _, interactive := range []bool{true, false} {
		for _, a := range m.Agents {
			if (a.JobState == "") != interactive {
				continue
			}
			if !tmux.PaneID.MatchString(a.Pane) || !provider.ValidPaneProvider(a.Provider) {
				return errors.New("unknown agent pane")
			}
			if _, err := strconv.ParseUint(a.PID, 10, 64); err != nil {
				return errors.New("invalid agent process")
			}
			location := "#{||:#{&&:#{==:#{session_id}," + m.Session + "},#{==:#{window_id}," + m.Window + "}},#{&&:#{==:#{session_name}," + tmux.Pool + "},#{==:#{@aimux_pool},1}}}"
			condition := "#{&&:#{==:#{window_linked},0}," + location + "}"
			for _, v := range [][2]string{{"@aimux_owner", m.Session}, {"@aimux_provider", a.Provider}, {"pane_pid", a.PID}} {
				condition = "#{&&:#{==:#{" + v[0] + "}," + v[1] + "}," + condition + "}"
			}
			if a.JobState == "completed" || a.JobState == "failed" {
				condition = "#{&&:#{==:#{@aimux_job_state}," + a.JobState + "}," + condition + "}"
			}
			// A provider may exit on its own between enumeration and kill. The
			// final refresh checks the outcome, including any late-arriving jobs.
			_ = tmux.Run("if-shell", "-F", "-t", a.Pane, condition, "kill-pane -t "+a.Pane)
		}
	}
	if err := m.Refresh(); err != nil {
		return err
	}
	if len(m.Agents) != 0 {
		return errors.New(m.symbols("some agents remain · check before quitting"))
	}
	m.cleanupClosed(before)
	m.inbox = inbox{}
	m.savedInbox = ""
	if err := m.saveInbox(); err != nil {
		return err
	}
	// Prefix+c can open a fresh default agent in the original directory.
	// No parked watcher or pane ID survives a full quit.
	return tmux.Run("set-option", "-t", m.Session, "@aimux_return", "fresh",
		";", "set-option", "-t", m.Session, "@aimux_exe", exe,
		";", "set-option", "-t", m.Session, "@aimux_dir", m.Dir,
		";", "set-option", "-ut", m.Session, "@aimux_mail",
		";", "set-option", "-ut", m.Session, "@aimux_watch")
}
