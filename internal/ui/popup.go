package ui

import (
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/delegate"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/session"
	"github.com/varunshoor/aimux/internal/tmux"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type popupDone struct {
	err  error
	task bool
	quit bool
}

// Keep the introduction to one row so the editor and controls stay visible
// on small terminals. Use the same wording when choosing a model or effort.
func (m *model) dialogIntro(width int) string {
	var full, short string
	switch {
	case m.forkMenu != nil && m.forkMenu.handoff:
		full = "Choose what context to share so another agent can continue in this checkout."
		short = "Continue here with another agent."
	case m.forkMenu != nil:
		full = "Start a new conversation from this one to try another approach. Both stay open."
		short = "Branch off from this conversation."
	case m.tasks != nil:
		full = "Give one worker a task to run in the background. It won't see your chat history."
		short = "Give one worker a background task."
	case m.swarm != nil:
		full = m.symbols("Run the same task with 2–4 workers in parallel, then compare their results.")
		short = m.symbols("Run one task with 2–4 workers.")
	}
	if ansi.StringWidth(full) < width {
		return full
	}
	return short
}

func (m *model) launchPopup(kind string) tea.Cmd {
	if i := m.Index(m.cursor); i >= 0 {
		a := m.Agents[i]
		if kind == "swarm" && a.Fork.Swarm == "" && !m.settings().Worktrees.Enabled {
			m.noteStyle, m.note = warning, "Worktrees disabled"
			return nil
		}
		if (kind == "fork" || kind == "handoff" || kind == "swarm") && !slices.Contains(provider.Names, a.Provider) {
			m.noteStyle, m.note = warning, "Interactive only"
			return nil
		}
		if kind == "handoff" && !slices.ContainsFunc(m.workers(), func(id string) bool { return id != a.Provider }) {
			m.noteStyle, m.note = warning, "Need another CLI on PATH"
			return nil
		}
	}
	swarm := kind == "swarm" || kind == "bundle" || kind == "dismiss"
	if swarm {
		if i := m.Index(m.cursor); i < 0 && !strings.HasPrefix(m.cursor, "swarm:") || i >= 0 && m.Agents[i].JobState != "" && m.Agents[i].Fork.Swarm == "" {
			m.noteStyle, m.note = warning, "Select an agent or swarm"
			return nil
		}
	}
	if !swarm && kind != "quit" && kind != "task" && kind != "models" && kind != "worktrees" && kind != "details" && kind != "accounts" && m.Index(m.cursor) < 0 {
		m.noteStyle, m.note = warning, "Select an agent first"
		return nil
	}
	if i := m.Index(m.cursor); i >= 0 && (kind == "handoff" || kind == "fork") && m.Agents[i].JobState != "" {
		m.noteStyle, m.note = warning, "Select interactive agent"
		return nil
	}
	if kind == "send" && m.Agents[m.Index(m.cursor)].JobState != "completed" {
		m.noteStyle, m.note = warning, "Choose a completed task"
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		m.report(err)
		return nil
	}
	m.busy = true
	side, cursor := m.Sidebar, m.cursor
	if kind == "quit" {
		cursor = rand.Text()
	} // approval is valid only for this dialog

	// Release the sidebar's terminal until the dialog exits. The child stays
	// in the same tmux pane, so normal prefix bindings continue to work.
	cmd := exec.Command(exe, "dialog", kind, side, cursor)
	cmd.Dir = m.Dir
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		if kind == "quit" && err == nil {
			approved, e := tmux.Output("show-options", "-pqv", "-t", side, "@aimux_quit")
			_ = tmux.Run("set-option", "-put", side, "@aimux_quit")
			return popupDone{quit: approved == cursor, err: e}
		}
		return popupDone{task: swarm || kind == "task" || kind == "send", err: err}
	})
}

// Keep the window layout intact. If the picker was opened from the agent
// slot, return to that slot even when a launch replaced the original pane.
type paneView struct {
	focus                 string
	agent, zoomed, single bool
}

func activeView(side string) (paneView, error) {
	row, err := tmux.Output("list-panes", "-t", side, "-f", "#{pane_active}", "-F",
		"#{pane_id} #{?@aimux_provider,1,0} #{window_zoomed_flag} #{window_panes}")
	if err != nil {
		return paneView{}, err
	}
	f := strings.Fields(row)
	if len(f) != 4 || !tmux.PaneID.MatchString(f[0]) {
		return paneView{}, errors.New("cannot identify the active pane")
	}
	return paneView{focus: f[0], agent: f[1] == "1", zoomed: f[2] == "1", single: f[3] == "1"}, nil
}

func (v paneView) show(target string, zoom bool) error {
	if v.focus != target {
		if err := tmux.Run("select-pane", "-Z", "-t", target); err != nil {
			return err
		}
	}
	if !v.single && v.zoomed != zoom {
		return tmux.Run("resize-pane", "-Z", "-t", target)
	}
	return nil
}

func (v paneView) restore(side string) error {
	now, err := activeView(side)
	if err != nil || now.focus != side {
		// Respect a manual focus change while the dialog was open.
		return err
	}
	target := v.focus
	if v.agent {
		target, err = tmux.Output("list-panes", "-t", side, "-f", "#{@aimux_provider}", "-F", "#{pane_id}")
		if err != nil {
			return err
		}
		if !tmux.PaneID.MatchString(target) {
			target = side
		}
	}
	return now.show(target, v.zoomed)
}

// Re-read the selection by pane ID, never by list position. Only the
// sidebar runs the default agent startup.
func dialog(cfg config.Config, kind, side, cursor string) (err error) {
	row, err := tmux.Output("display-message", "-p", "-t", side, "#{session_id} #{window_id} #{@aimux_sidebar}")
	if err != nil {
		return err
	}
	fields := strings.Fields(row)
	if len(fields) != 3 || fields[2] != side {
		return errors.New("sidebar unavailable")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	m := newModel(cfg, session.Desk{Session: fields[0], Window: fields[1], Sidebar: side, Dir: cwd})
	m.modal, m.cursor, m.observed = true, cursor, agent.Observations{}
	if err = m.Refresh(); err != nil {
		return err
	}
	if i := m.Index(cursor); i >= 0 {
		a := m.Agents[i]
		m.observed[cursor] = agent.Inspect(a, a.Directory(cwd), agent.Observation{})
	}
	var view tea.Model = m
	// Older sidebars may still run the dialog inside a native popup.
	if os.Getenv("TMUX_PANE") == side {
		before, e := activeView(side)
		if e != nil {
			return e
		}
		view = &dialogFrame{Model: m, appearance: m.appearance, kind: kind, backdrop: m.backdrop(before)}
		defer func() { err = errors.Join(err, before.restore(side)) }()
		if err = before.show(side, true); err != nil {
			return err
		}
	}
	switch kind {
	case "quit":
		m.quitProject, err = tmux.Output("display-message", "-pt", side, "#{session_name}")
		if err != nil {
			return err
		}
	case "swarm", "bundle", "dismiss":
		if err = m.openSwarm(kind); err != nil {
			return err
		}
	case "send":
		if i := m.Index(cursor); i >= 0 {
			source, err := delegate.LiveResult(m.Session, cursor)
			if err == nil {
				if key := m.Agents[i].Fork.TaskKey; key != "" {
					if t, e := delegate.LoadTask(key); e == nil && t.Result == source.Text {
						source.Origin, source.OriginPID = t.Origin, t.OriginPID
					}
				}
				m.openSend(source)
			} else {
				m.send = &sendPage{note: errorText(err), editor: taskEditor()}
			}
		} else {
			return errors.New("task closed")
		}
	case "task":
		if err = m.openTasks(); err != nil {
			return err
		}
	case "models":
		m.newPicker()
	case "worktrees", "merge":
		target := ""
		if i := m.Index(cursor); i >= 0 {
			target = m.Agents[i].Directory(cwd)
		}
		m.initial = m.loadTrees(target, kind == "merge")
	case "details":
		m.standalone = standaloneSession(m.Session)
		m.initial = m.openDetails()
	case "fork", "handoff":
		m.openFork(kind == "handoff")
	case "accounts":
		m.initial = m.openAccounts()
	default:
		return errors.New("unknown dialog")
	}
	if m.note != "" {
		return errors.New(m.note)
	}
	_, err = tea.NewProgram(view, tea.WithAltScreen()).Run()
	return err
}

func (m *model) contentWidth() int {
	if m.modal {
		return max(1, m.cols-2)
	}
	return max(1, m.cols-1)
}
