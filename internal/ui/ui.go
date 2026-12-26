// Package ui implements the sidebar and its modal views with Bubble Tea.
package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/delegate"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/session"
	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"
	"github.com/varunshoor/aimux/internal/worktree"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

var shortcuts = []string{"c", "d", "o", "a", "g"}

type tick time.Time

func poll() tea.Cmd {
	return tea.Tick(agent.PollInterval, func(t time.Time) tea.Msg { return tick(t) })
}

type model struct {
	bindings bindings
	appearance
	available       []string
	readyDeliveries map[string]bool
	pendingClose    *closePrompt
	stroke          *pendingStroke
	draft           *sidebarDraft
	quitProject     string
	swarm           *swarmPage
	send            *sendPage
	tasks           *taskPage
	picker          *modelPicker
	trees           *treePage
	accounts        *accountPage
	lastCompact     map[string]time.Time
	lastFailover    map[string]time.Time
	modal, busy     bool
	standalone      bool
	initial         tea.Cmd
	details         *detailPage
	closing         bool
	folded          map[string]bool
	forkMenu        *forkMenu
	session.Desk
	cols, rows                  int
	cursor, rename, input, note string
	noteStyle                   string
	origin, beforePreview       string
	observed                    agent.Observations
	inbox                       inbox
	savedInbox                  string
	historyProvider             string
	historyRows                 []provider.Conversation
	historyIndex                int
}

// Run once before the UI starts. Never relaunch an agent on a refresh or
// when the user deliberately exits the last CLI.
func (m *model) start() {
	m.Last, _ = tmux.Output("show-options", "-qv", "-t", m.Session, "@aimux_return")
	if m.Last == "fresh" {
		m.Last = ""
	}
	if err := m.Refresh(); err != nil {
		m.report(err)
		return
	}
	if len(m.Agents) == 0 {
		if id := m.Commands.Startup(m.settings().General.DefaultProvider, m.providers()); id != "" {
			m.report(m.Launch(id))
		}
	}
	m.focusAgent(m.Active)
}

func (m *model) Init() tea.Cmd {
	if m.modal {
		return m.initial
	}
	if !m.settings().Worktrees.AutoCleanup {
		return m.observe()
	}
	dir, retention := m.Dir, m.settings().Worktrees.Retention()
	return tea.Batch(m.observe(), func() tea.Msg {
		records, err := worktree.List(dir)
		if err != nil {
			return nil
		}
		return worktree.Reconcile(records, retention)
	})
}

func (m *model) agentTitle(i int) string {
	a := m.Agents[i]
	if !m.hasSiblings(i) && a.Label == "" && a.Fork.Title != "" && a.Fork.Name == "" {
		if title := a.Fork.GroupLabel(m.Dir); a.Fork.Renamed || title != "Conversation" {
			return title
		}
	}
	return m.memberName(i)
}

var statusColors = map[string]string{
	"Working": activity, "Active": activity, "Input": strongWarning, "Error": strongFailure, "Idle": "2", "Starting": "2",
}

func (m *model) agentLine(i, width int, indent string) string {
	a := m.Agents[i]
	focused := m.SidebarFocused && a.Pane == m.cursor
	state := m.observed[a.Pane].Status
	color, ok := statusColors[state]
	if !ok {
		state = "Starting"
		color = statusColors[state]
	}
	unread := m.inbox[a.Pane].Unread
	glyph := m.icon(state)
	// Keep the inbox marker until the user reads the result. Interactive
	// agents also become idle, but only a worker has a final outcome.
	completed := a.JobState == "completed"
	if completed {
		glyph, color = m.icon("Completed"), success
	}
	if unread && state != "Error" && state != "Input" {
		glyph = m.symbols("●")
	}
	if indent != "" && !focused {
		indent = "\033[2m" + indent + "\033[0m"
	}
	if a.Fork.TaskKey != "" && a.Fork.Swarm == "" {
		indent += m.symbols("▶ ")
	}
	prefix := " " + indent + m.icon(a.Provider) + " "
	namePrefix := " "
	if a.Fork.Branch != "" {
		branch := m.icon("worktree")
		if !focused {
			branch = "\033[" + m.code(success) + "m" + branch + "\033[0m"
		}
		namePrefix += branch + " "
	}
	name := termtext.Clean(m.agentTitle(i))
	// Keep model, effort and serial distinguishable in a narrow sidebar.
	if a.Label == "" && a.Fork.Name != "" {
		available := width - ansi.StringWidth(prefix+glyph+namePrefix)
		if ansi.StringWidth(name) > available && available >= 8 {
			suffix := min(available-4, 10)
			name = ansi.Truncate(name, available-suffix, m.symbols("…")) + ansi.TruncateLeft(name, ansi.StringWidth(name)-suffix, "")
		}
	}
	if !focused && i+1 < len(m.Agents) && m.Agents[i+1].WorkerOf(a) {
		name = "\033[" + m.code(heading) + "m" + name + "\033[0m"
	}
	title := namePrefix + name
	if a.JobState == "running" && a.Activity != "" {
		title += m.symbols(" · ") + delegate.FirstActivity(a.Activity)
	}
	if focused {
		// Keep the selected glyphs legible on both light and dark themes.
		line := ansi.Truncate(prefix+glyph+title, width, m.symbols("…"))
		line = "\033[" + m.code(selected) + "m" + line + strings.Repeat(" ", max(0, width-ansi.StringWidth(line))) + "\033[0m"
		if unread {
			line = m.colorMarker(line, glyph, selected, m.settings().Theme.Unread)
		} else if completed {
			line = m.colorMarker(line, glyph, selected, m.settings().Theme.Success)
		}
		return line
	}
	status := "\033[" + m.code(color) + "m" + glyph + "\033[0m"
	if unread {
		status = m.colorMarker(glyph, glyph, "", m.settings().Theme.Unread)
	}
	return ansi.Truncate(prefix+status+title, width, m.symbols("…"))
}

func (m *model) report(err error) {
	if err != nil {
		m.noteStyle, m.note = failure, errorText(err)
	}
}

func (m *model) sync() {
	old, previous := m.Active, m.Agents
	if err := m.Refresh(); err != nil {
		m.report(err)
		return
	}
	m.cleanupClosed(previous)
	if !m.SidebarFocused || m.Index(m.origin) < 0 {
		m.origin = ""
	}
	if old != m.Active || rowIndex(m.treeRows(), m.cursor) < 0 {
		m.focusAgent(m.Active)
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.closing {
		return m, tea.Quit
	}
	// Only an isolated shortcut reaches the usual dispatch after the delay.
	switch v := msg.(type) {
	case *pendingStroke:
		if m.stroke != v {
			return m, nil
		}
		m.stroke = nil
		if !m.guardSidebar() || m.cursor != v.cursor || v.agent.PID != "" && m.selectedAgent().PID != v.agent.PID {
			return m, nil
		}
		msg = v.key
	case tea.KeyMsg:
		if m.guardSidebar() {
			if cmd, handled := m.guardKey(v); handled {
				return m, cmd
			}
		}
	case tea.FocusMsg:
		m.SidebarFocused = true
	case tea.BlurMsg:
		m.SidebarFocused = false
		m.stroke = nil
	}
	switch v := msg.(type) {
	case worktree.Summary:
		m.cleanupNote(v)
	case tea.WindowSizeMsg:
		if m.cols == v.Width && m.rows == v.Height {
			return m, nil
		}
		m.cols, m.rows = v.Width, v.Height
		m.sizeTask()
		if m.modal {
			return m, nil
		}
		// tmuxinator can attach and split during the first paint. Confirm the
		// final PTY size once the layout settles. Bubble Tea invalidates its
		// line cache on WindowSizeMsg, so a separate clear would flash a blank frame.
		return m, tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg {
			return tea.WindowSize()()
		})
	case catalogMsg:
		if m.picker == v.page {
			m.picker.cancel = nil
			m.picker.setOptions(v.rows)
		}
	case scanResult:
		if m.trees != nil {
			m.trees.loaded(v)
		}
	case swarmStarted:
		if p := m.swarm; p != nil {
			p.busy = false
			if v.err != nil {
				p.note = errorText(v.err)
				return m, nil
			}
			if err := p.setup.save(m.Dir); err != nil {
				_ = tmux.Run("display-message", "-t", m.Sidebar, "Swarm started but the configuration could not be saved")
			}
			m.closing = true
			return m, tea.Quit
		}
	case swarmTick:
		if p := m.swarm; p != nil && p.id != "" {
			if m.send == nil && m.trees == nil && !p.confirm {
				if err := m.Refresh(); err != nil {
					p.note = errorText(err)
				} else {
					p.refresh(m)
				}
			}
			return m, swarmPoll()
		}
	case sendDone:
		return m, m.finishSend(v)
	case taskSubmitted:
		if m.tasks != nil {
			m.tasks.busy = false
			if v.err != nil {
				m.tasks.note = errorText(v.err)
				return m, nil
			}
			if m.tasks.record.Key == "" {
				m.savePreference(m.tasks.record.Provider, m.tasks.record.Choice)
			}
			return m, tea.Quit
		}
	case taskTick:
		if p := m.tasks; p != nil && p.mode == "result" && p.record.Status == "running" && m.trees == nil && m.picker == nil {
			return m, m.showTask(p.record.Key)
		}
	case popupDone:
		m.busy = false
		if v.quit && v.err == nil {
			return m, m.stopAll()
		}
		old := m.Active
		m.sync()
		if old != m.Active {
			if m.Index(old) >= 0 {
				m.Last = old
			}
			m.origin = ""
		}
		m.report(v.err)
		if v.task {
			delivery, _ := tmux.Output("show-options", "-pqv", "-t", m.Sidebar, "@aimux_delivery")
			if status, pane, ok := strings.Cut(delivery, " "); ok {
				_ = tmux.Run("set-option", "-pu", "-t", m.Sidebar, "@aimux_delivery")
				m.noteStyle, m.note = success, "Message submitted"
				if i := m.Index(pane); i >= 0 {
					m.noteStyle, m.note = success, "Sent to "+m.agentTitle(i)
				}
				if status == "retained" {
					m.noteStyle, m.note = success, m.symbols("Sent · task kept")
				}
				if status == "pasted" {
					m.noteStyle, m.note = warning, m.symbols("Pasted · check recipient")
				}
			}
			m.pruneInbox()
			m.report(m.saveInbox())
			read, _ := tmux.Output("show-options", "-pqv", "-t", m.Sidebar, "@aimux_task_read")
			_ = tmux.Run("set-option", "-pu", "-t", m.Sidebar, "@aimux_task_read")
			for _, a := range m.Agents {
				if a.JobState != "" && (read == a.Pane+" "+a.JobEvent || a.Fork.TaskKey != "" && a.JobEvent != "" && read == a.Fork.TaskKey+" "+a.JobEvent) {
					m.inbox.observe(a, agent.Inspect(a, m.Dir, agent.Observation{}).Status, true)
					m.report(m.saveInbox())
					break
				}
			}
		}
	case tick:
		if m.busy || m.pendingClose != nil {
			return m, poll()
		}
		m.sync()
		return m, m.observe()
	case agent.Observations:
		m.observed = v
		m.report(m.updateInbox())
		if cmd := m.checkAutomation(); cmd != nil {
			return m, tea.Batch(poll(), cmd)
		}
		return m, poll()
	case autoActionMsg:
		if v.note != "" {
			m.noteStyle, m.note = v.style, v.note
		}
		if v.refreshUI {
			m.sync()
			m.focusAgent(m.Active)
		}
		return m, nil
	case accountsLoaded:
		if m.accounts != nil {
			m.accounts.loading = false
			m.accounts.rows = v.rows
			m.accounts.index = 0
			for i, r := range v.rows {
				if r.active {
					m.accounts.index = i
					break
				}
			}
		}
	case detailResult:
		if v.page == m.details {
			m.details.rows = v.rows
		}
	case newAgentReady:
		m.busy = false
		if v.err != nil {
			m.picker.note = errorText(v.err)
			return m, nil
		}
		m.startNewAgent(v.agent, v.tree)
		if m.picker == nil {
			return m, tea.Quit
		}
	case forkReady:
		m.finishFork(v)
		if m.modal && m.forkMenu == nil {
			return m, tea.Quit
		}
	case historyMsg:
		if m.historyProvider == v.provider {
			m.historyRows = v.rows
			m.historyIndex = 0
			m.note = ""
			if len(v.rows) == 0 {
				m.noteStyle, m.note = "0", "No saved conversations"
			}
			m.report(v.err)
		}
	case tea.KeyMsg:
		key := v.String()
		if m.busy {
			return m, nil
		}
		if m.pendingClose != nil {
			m.closeKey(v)
			return m, nil
		}
		if m.modal {
			if m.quitProject != "" {
				return m, m.quitKey(v)
			}
			var cmd tea.Cmd
			if m.send != nil {
				cmd = m.sendKey(v)
			} else if m.picker != nil {
				cmd = m.pickerKey(key, v.Runes)
			} else if m.trees != nil {
				cmd = m.treeKey(key)
			} else if m.swarm != nil {
				cmd = m.swarmKey(v)
			} else if m.tasks != nil {
				cmd = m.taskKey(v)
			} else if m.details != nil {
				cmd = m.detailKey(key)
			} else if m.accounts != nil {
				cmd = m.accountKey(key)
			} else if m.forkMenu != nil {
				if m.forkMenu.review && m.forkMenu.task != nil {
					cmd = m.handoffKey(v)
				} else {
					cmd = m.forkKey(key)
				}
			}
			if m.swarm == nil && m.send == nil && m.tasks == nil && m.picker == nil && m.trees == nil && m.details == nil && m.accounts == nil && m.forkMenu == nil {
				return m, tea.Quit
			}
			return m, cmd
		}
		if key == "f11" {
			return m, m.launchPopup("models")
		}
		if key == "f10" {
			id, _ := tmux.Output("show-options", "-pqv", "-t", m.Sidebar, "@aimux_jump")
			if tmux.PaneID.MatchString(id) {
				_ = tmux.Run("set-option", "-pu", "-t", m.Sidebar, "@aimux_jump")
				m.jumpToNotice(id)
			}
			return m, nil
		}
		if key == "f9" || key == "i" && m.rename == "" && m.historyProvider == "" {
			m.jumpInbox()
			return m, nil
		}
		if m.historyProvider != "" {
			return m, m.resumeKey(key)
		}
		m.note = ""
		if m.rename != "" {
			switch key {
			case "esc", "ctrl+c":
				m.rename = ""
			case "enter":
				m.report(m.renameRow(m.rename, strings.TrimSpace(m.input)))
				m.rename = ""
			case "backspace":
				if r := []rune(m.input); len(r) > 0 {
					m.input = string(r[:len(r)-1])
				}
			default:
				for _, r := range v.Runes {
					if unicode.IsPrint(r) && ansi.StringWidth(m.input) < 40 {
						m.input += string(r)
					}
				}
			}
			return m, nil
		}
		if strings.HasPrefix(m.cursor, "swarm:") {
			switch key {
			case "enter", "right", "l", "s":
				return m, m.launchPopup("swarm")
			case "b":
				return m, m.launchPopup("bundle")
			case "x":
				return m, m.launchPopup("dismiss")
			case "r":
				m.noteStyle, m.note = warning, "Rename a worker or conversation"
				return m, nil
			}
		}
		switch key {
		case "s":
			return m, m.launchPopup("swarm")
		case "b":
			return m, m.launchPopup("send")
		case "t":
			return m, m.launchPopup("task")
		case "n":
			return m, m.launchPopup("models")
		case "m":
			return m, m.launchPopup("merge")
		case "w":
			return m, m.launchPopup("worktrees")
		case "?":
			return m, m.launchPopup("details")
		case "h":
			return m, m.launchPopup("handoff")
		case "f":
			return m, m.launchPopup("fork")
		case "A":
			return m, m.launchPopup("accounts")
		case "C":
			m.compactSelected()
		case " ":
			m.toggleGroup()
		case "j", "down":
			m.report(m.preview(1))
		case "k", "up":
			m.report(m.preview(-1))
		case "esc":
			if m.origin != "" && m.Index(m.origin) >= 0 {
				m.report(m.SwitchTo(m.origin, false))
				m.Last = m.beforePreview
				m.focusAgent(m.Active)
			}
			m.origin = ""
		case "x":
			if !v.Paste {
				m.report(m.closeSelected())
			}
		case "u":
			if len(m.workers()) == 0 {
				m.noteStyle, m.note = warning, "No resumable provider"
				break
			}
			m.historyProvider = "Select agent"
			m.historyRows = nil
		case "r":
			if m.cursor != "" {
				m.rename = m.cursor
				m.input = ""
			}
		case "enter", "right", "l", "f6", "f7", "f8", "[", "]":
			m.sync()
			target := m.cursor
			if strings.HasPrefix(target, "group:") && (key == "enter" || key == "right" || key == "l") {
				m.toggleGroup()
				break
			}
			switch key {
			case "[", "f6":
				target = m.Neighbor(-1)
			case "]", "f7":
				target = m.Neighbor(1)
			case "f8":
				target = m.Last
				if m.Index(target) < 0 {
					target = m.Neighbor(-1)
				}
			}
			if err := m.Focus(target); err != nil {
				m.report(err)
			} else {
				m.markRead(target)
			}
			m.origin = ""
			m.focusAgent(m.Active)
		case "q":
			if v.Paste {
				return m, nil
			}
			if err := m.Refresh(); err != nil {
				m.report(err)
				break
			}
			if agents, workers := liveCounts(m.Agents); agents+workers > 0 {
				return m, m.launchPopup("quit")
			}
			return m, m.stopAll()
		case "ctrl+c":
			if m.standalone {
				m.report(detachProject(m.Session))
				break
			}
			if err := m.Refresh(); err != nil {
				m.report(err)
				break
			}
			m.pruneInbox()
			m.report(m.saveInbox())
			if err := m.Park(); err != nil {
				m.report(err)
				break
			}
			m.closing = true
			return m, tea.Quit
		default:
			if i := slices.Index(shortcuts, key); i >= 0 {
				m.sync()
				m.report(m.Launch(provider.Names[i]))
				m.origin = ""
				m.focusAgent(m.Active)
			} else if m.guardSidebar() && len(m.Agents) > 0 && v.Type == tea.KeyRunes && !v.Alt {
				m.beginDraft(m.selectedAgent(), string(v.Runes))
			}
		}
	default:
		if m.draft != nil {
			var cmd tea.Cmd
			m.draft.editor, cmd = m.draft.editor.Update(msg)
			return m, cmd
		}
		if p := m.send; p != nil && p.review && p.editor.Focused() && !p.busy {
			var cmd tea.Cmd
			p.editor, cmd = p.editor.Update(msg)
			return m, cmd
		}
		if p := m.swarm; p != nil && p.id == "" && p.editor.Focused() && !p.busy && m.picker == nil {
			var cmd tea.Cmd
			p.editor, cmd = p.editor.Update(msg)
			return m, cmd
		}
		if p := m.tasks; p != nil && p.mode == "edit" && !p.busy {
			var cmd tea.Cmd
			p.editor, cmd = p.editor.Update(msg)
			return m, cmd
		}
		if f := m.forkMenu; f != nil && f.review && f.task != nil && f.task.field.Focused() {
			var cmd tea.Cmd
			f.task.field, cmd = f.task.field.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

func (m *model) View() string {
	if m.cols < 1 || m.rows < 1 {
		return ""
	}
	width := m.contentWidth()
	if !m.modal && len(m.Agents) == 0 {
		width = min(44, width)
	}
	if m.pendingClose != nil {
		var lines []string
		add := func(color, content string) { lines = append(lines, m.styledLine(color, content, width)) }
		choices := m.closeChoices(width)
		if len(choices) > m.rows {
			add(warning, "Resize or press Esc")
		} else {
			if room := m.rows - len(choices); room >= 4 {
				add(heading, filepath.Base(m.Dir))
				add("2", strings.Repeat(m.symbols("─"), width-1))
				lines = append(lines, m.renderTree(width, room-3)...)
				for len(lines) < room-1 {
					add("0", "")
				}
				add("2", strings.Repeat(m.symbols("─"), width-1))
			}
			lines = append(lines, choices...)
		}
		return strings.Join(lines, "\n")
	}
	d := dialogLayout{appearance: m.appearance, width: width, rows: m.rows}
	if m.draft != nil {
		m.draft.view(&d)
		return d.view()
	}
	if m.quitProject != "" {
		m.quitView(&d)
		return d.view()
	}
	titleStyle := heading
	if m.SidebarFocused && !m.modal && m.historyProvider == "" {
		titleStyle = focusedHeading
	}
	d.add(titleStyle, filepath.Base(m.Dir))
	switch {
	case m.send != nil:
		m.sendView(&d)
	case m.picker != nil:
		m.pickerView(&d)
	case m.trees != nil:
		m.trees.view(&d)
	case m.swarm != nil:
		m.swarmView(&d)
	case m.tasks != nil:
		m.taskView(&d)
	case m.details != nil:
		m.detailView(&d)
	case m.accounts != nil:
		m.accountView(&d)
	case m.forkMenu != nil:
		if m.forkMenu.review && m.forkMenu.task != nil && !m.forkMenu.building {
			m.handoffView(&d)
		} else {
			m.forkView(&d)
		}
	case m.historyProvider != "":
		m.resumeView(&d)
	default:
		return m.sidebarView(width, d.body)
	}
	return d.view()
}

func (m *model) sidebarView(width int, lines []string) string {
	add := func(color, content string) { lines = append(lines, m.styledLine(color, content, width)) }
	add("2", strings.Repeat(m.symbols("─"), max(0, width-1)))
	if len(m.Agents) == 0 {
		if len(m.providers()) == 0 {
			add(strongWarning, "No agent CLI found")
			add("0", "Install claude, codex, opencode, agy or grok")
			add("0", "on PATH, then run aimux reload")
		} else {
			add("1", "Start an agent")
			for _, id := range m.providers() {
				if !slices.Contains(provider.Names, id) {
					add("0", "n   "+provider.DisplayName(id)+"   (interactive)")
					break
				}
			}
		}
		add("2", m.Dir)
		add("0", "")
	} else {
		// Reserve two header lines and six footer lines.
		count := m.rows - 8
		if m.rename != "" || m.note != "" {
			count--
		}
		count = max(1, count)
		lines = append(lines, m.renderTree(width, count)...)
	}
	if m.rename != "" {
		add(warning, m.symbols("Name › ")+m.input+m.symbols("▏"))
	} else if m.note != "" {
		add(m.noteStyle, m.note)
	}
	// Paint the last row too. Leaving it untouched can preserve a stale
	// copy of the shortcuts when tmux reflows a zoomed sidebar.
	for len(m.Agents) > 0 && len(lines) < m.rows-6 {
		add("0", "")
	}
	divider := ""
	if m.standalone {
		divider = "Ctrl+C detach "
	}
	add("2", divider+strings.Repeat(m.symbols("─"), max(0, width-1-len(divider))))
	hints := m.launchHints()
	workers := m.workers()
	if len(workers) > 0 {
		h1 := hints[1]
		if ansi.StringWidth(" "+h1+"t task") > width {
			h1 = strings.Replace(h1, "o OpenCode ", "o OC ", 1)
		}
		add(keyHints, hints[0]+"n models")
		add(keyHints, h1+"t task")
	} else {
		add(keyHints, "n new agent")
		add(keyHints, "t task history")
	}
	if len(m.Agents) > 0 {
		if strings.HasPrefix(m.cursor, "swarm:") {
			add(keyHints, "Enter compare   b send all")
			add(keyHints, "Space fold  ? info i inbox")
			add(keyHints, "x dismiss  q quit  w trees")
		} else {
			i := m.Index(m.cursor)
			if i >= 0 && m.Agents[i].Fork.Swarm != "" {
				if m.Agents[i].JobState == "completed" {
					add(keyHints, "b send back   s compare")
				} else {
					add(keyHints, "s compare     Space fold")
				}
			} else if i >= 0 && m.Agents[i].JobState == "completed" {
				add(keyHints, "b send back   i inbox")
			} else {
				actions := "f fork"
				if len(workers) > 1 {
					actions += " h handoff"
				}
				if m.settings().Worktrees.Enabled {
					actions += " s swarm"
				}
				if i >= 0 && !slices.Contains(provider.Names, m.Agents[i].Provider) {
					actions = "Enter focus   i inbox"
				}
				add(keyHints, actions)
			}
			if len(workers) > 0 {
				add(keyHints, "r name u resume ? m merge")
			} else {
				add(keyHints, "r name   ? info")
			}
			add(keyHints, "x kill q quit w worktrees")
		}
	} else {
		add("0", "")
		add(keyHints, "Enter       Focus agent")
		previous, next := m.bindings.hint("["), m.bindings.hint("]")
		if previous != "" && next != "" {
			add(keyHints, fmt.Sprintf("%-11s Previous agent", previous))
			add(keyHints, fmt.Sprintf("%-11s Next agent", next))
		} else {
			add(keyHints, "[ ]         Cycle in sidebar")
		}
		if key := m.bindings.hint("left"); key != "" {
			add(keyHints, key+"   Return to sidebar")
		}
		if key := m.bindings.hint("zoom"); key != "" {
			add(keyHints, key+"   Toggle zoom")
		}
		add("0", "")
		add(keyHints, "w worktrees")
		if len(workers) > 0 {
			add(keyHints, "u resume      q quit")
		} else {
			add(keyHints, "q quit")
		}
		lines = m.withStartBanner(lines, width)
		if m.cols > 50 && m.rows >= len(lines) {
			indent := strings.Repeat(" ", (m.cols-width)/2)
			for i := range lines {
				lines[i] = indent + lines[i]
			}
			return strings.Repeat("\n", (m.rows-len(lines))/2) + strings.Join(lines, "\n")
		}
	}
	return strings.Join(lines[:min(len(lines), m.rows)], "\n")
}

// The devkit-style AIMUX wordmark uses two rows of Braille cells.
// Keep the launch keys visible when the terminal is short or narrow.
func (m *model) withStartBanner(lines []string, width int) []string {
	art := []string{
		"⣎⣱ ⢹⠁ ⡷⢾ ⡇⢸ ⢣⡜",
		"⠇⠸ ⠼⠄ ⠇⠸ ⠣⠜ ⠎⠱",
	}
	if m.settings().General.Icons == "ascii" {
		art = []string{"A I M U X"}
	}
	w := ansi.StringWidth(art[0])
	if width < w+1 || m.rows < len(lines)+len(art)+1 {
		return lines
	}
	indent := strings.Repeat(" ", (width-1-w)/2)
	for i, row := range art {
		art[i] = m.styledLine(heading, indent+row, width)
	}
	return append(append(art, ""), lines...)
}

// Capitalize sentences at the display boundary, leaving Go errors composable.
func errorText(err error) string {
	text := err.Error()
	if len(text) > 0 && text[0] >= 'a' && text[0] <= 'z' {
		return strings.ToUpper(text[:1]) + text[1:]
	}
	return text
}
