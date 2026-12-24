package ui

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type inboxEntry struct {
	session, project, pane, name, provider string
	notice
}

func allNotices() ([]inboxEntry, error) {
	sessions, err := tmux.Output("list-sessions", "-F", "#{session_id}\t#{@aimux_inbox}\t#{session_name}")
	if err != nil {
		return nil, err
	}
	panes, err := tmux.Output("list-panes", "-a", "-f", "#{@aimux_owner}", "-F", "#{@aimux_owner}\t#{pane_id}\t#{@aimux_provider}\t#{@aimux_number}\t#{@aimux_fork}\t#{pane_dead}\t#{@aimux_label}")
	if err != nil {
		return nil, err
	}
	return inboxEntries(sessions, panes), nil
}

// Join on the owning session, never the current window. Parked agents are
// often in another session. Ignore stale entries for panes that have exited.
func inboxEntries(sessions, panes string) []inboxEntry {
	projects := map[string]string{}
	boxes := map[string]inbox{}
	for line := range strings.SplitSeq(sessions, "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 || !tmux.SessionID.MatchString(f[0]) || f[1] == "" {
			continue
		}
		raw, err := base64.RawURLEncoding.DecodeString(f[1])
		var b inbox
		if err != nil || json.Unmarshal(raw, &b) != nil {
			continue
		}
		projects[f[0]], boxes[f[0]] = termtext.Clean(f[2]), b
	}
	var rows []inboxEntry
	for line := range strings.SplitSeq(panes, "\n") {
		f := strings.SplitN(line, "\t", 7)
		if len(f) != 7 || !tmux.PaneID.MatchString(f[1]) || !provider.ValidPaneProvider(f[2]) || f[5] != "0" {
			continue
		}
		n := boxes[f[0]][f[1]]
		if !n.Unread {
			continue
		}
		number, _ := strconv.Atoi(f[3])
		a := agent.Agent{Provider: f[2], Number: number, Fork: agent.DecodeLineage(f[4]), Label: f[6]}
		name := a.DisplayName()
		if a.Fork.SwarmName != "" {
			name = a.Fork.SwarmName + " / " + name
		}
		rows = append(rows, inboxEntry{f[0], projects[f[0]], f[1], termtext.Clean(name), f[2], n})
	}
	slices.SortStableFunc(rows, func(a, b inboxEntry) int {
		if (a.State == "Idle") != (b.State == "Idle") {
			if a.State == "Idle" {
				return 1
			}
			return -1
		}
		if a.Since < b.Since {
			return -1
		}
		if a.Since > b.Since {
			return 1
		}
		return strings.Compare(a.pane, b.pane)
	})
	return rows
}

type globalInbox struct {
	appearance
	rows                []inboxEntry
	index, cols, height int
	client, note        string
}

type inboxTick struct{}

func (p *globalInbox) Init() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return inboxTick{} })
}

func (p *globalInbox) refresh() {
	rows, err := allNotices()
	if err != nil {
		p.note = errorText(err)
		return
	}
	if p.index < len(p.rows) {
		old := p.rows[p.index]
		if i := slices.IndexFunc(rows, func(r inboxEntry) bool { return r.pane == old.pane && r.session == old.session }); i >= 0 {
			p.index = i
		}
	}
	p.rows = rows
	p.index = max(0, min(p.index, len(rows)-1))
}

func (p *globalInbox) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		p.cols, p.height = v.Width, v.Height
	case inboxTick:
		p.refresh()
		return p, p.Init()
	case tea.KeyMsg:
		p.note = ""
		n := len(p.rows)
		switch v.String() {
		case "esc", "q", "ctrl+c":
			return p, tea.Quit
		case "r":
			p.refresh()
		case "up", "k":
			if n > 0 {
				p.index = (p.index + n - 1) % n
			}
		case "down", "j":
			if n > 0 {
				p.index = (p.index + 1) % n
			}
		case "home":
			p.index = 0
		case "end":
			p.index = max(0, n-1)
		case "enter", "right", "l":
			if n == 0 {
				return p, nil
			}
			row := p.rows[p.index]
			if err := row.open(p.client); err != nil {
				p.note = errorText(err)
				p.refresh()
				return p, nil
			}
			return p, tea.Quit
		}
	}
	return p, nil
}

func (p *globalInbox) View() string {
	width := max(1, p.cols-1)
	d := dialogLayout{appearance: p.appearance, width: width, rows: p.height}
	d.fitHint("↑↓ select   Enter jump   r refresh   Esc close", "↑↓ select  Enter jump  r refresh  Esc")
	add := d.add
	add(heading, fmt.Sprintf(p.symbols("Inbox   ·   All projects   ·   %d unread"), len(p.rows)))
	add("2", strings.Repeat(p.symbols("─"), max(0, width-1)))
	limit := max(1, p.height-5)
	start := max(0, p.index-limit+1)
	for i := start; i < min(start+limit, len(p.rows)); i++ {
		r := p.rows[i]
		style, glyph := unreadStyle, p.symbols("●")
		if r.State == "Input" {
			style, glyph = strongWarning, p.icon("Input")
		}
		if r.State == "Error" {
			style, glyph = strongFailure, p.icon("Error")
		}
		if i == p.index {
			style = selected
		}
		project := ansi.Truncate(r.project, max(8, width/3), p.symbols("…"))
		add(style, fmt.Sprintf(p.symbols("%s %-11s  %s  ·  %s %s"), glyph, reason(r.State), project, p.icon(r.provider), r.name))
	}
	if len(p.rows) == 0 {
		add("0", "No unread agents")
	}
	if p.note != "" {
		add(strongWarning, p.note)
	}
	return d.view()
}

func (r inboxEntry) open(client string) error {
	latest, err := allNotices()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(latest, func(item inboxEntry) bool {
		return item.session == r.session && item.pane == r.pane && item.Since == r.Since
	}) {
		return errors.New("notification changed. Choose again")
	}
	panel, err := tmux.Output("show-options", "-qv", "-t", r.session, "@aimux_panel")
	if err != nil {
		return err
	}
	if tmux.PaneID.MatchString(panel) {
		row, e := tmux.Output("display-message", "-pt", panel, "#{session_id} #{@aimux_sidebar} #{pane_current_command}")
		if e != nil || row != r.session+" "+panel+" aimux" {
			return errors.New("sidebar unavailable")
		}
		err = tmux.Run("set-option", "-pt", panel, "@aimux_jump", r.pane, ";", "send-keys", "-t", panel, "F10")
	} else {
		parked, _ := tmux.Output("show-options", "-qv", "-t", r.session, "@aimux_return")
		dir, e := tmux.Output("show-options", "-qv", "-t", r.session, "@aimux_dir")
		if e != nil || !tmux.PaneID.MatchString(parked) || dir == "" {
			return errors.New("reopen AIMux in that project")
		}
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		args := []string{"new-window", "-ad", "-t", r.session + ":^", "-n", "aimux", "-c", tmux.Dir(dir)}
		if path, _ := tmux.Output("show-options", "-qv", "-t", r.session, "@aimux_path"); path != "" {
			base, _ := tmux.Output("show-options", "-qv", "-t", r.session, "@aimux_config_home")
			data, _ := tmux.Output("show-options", "-qv", "-t", r.session, "@aimux_data_home")
			args = append(args, "-e", tmux.Literal("PATH="+path))
			if base != "" {
				args = append(args, "-e", tmux.Literal("XDG_CONFIG_HOME="+base))
			}
			if data != "" {
				args = append(args, "-e", tmux.Literal("XDG_DATA_HOME="+data))
			}
		}
		err = tmux.Run(append(args, exe, "sidebar-inbox", r.pane)...)
	}
	if err != nil {
		return err
	}
	return tmux.Run("switch-client", "-c", client, "-t", r.session)
}

func showGlobalInbox(cfg config.Config, client, socket string) error {
	if err := os.Setenv("TMUX", socket+",0,0"); err != nil {
		return err
	}
	p := &globalInbox{appearance: appearance{&cfg}, client: client}
	p.refresh()
	_, err := tea.NewProgram(&dialogFrame{Model: p, appearance: p.appearance, kind: "inbox"}, tea.WithAltScreen()).Run()
	return err
}
