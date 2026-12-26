// Package session manages one project's sidebar, preview and parked panes.
package session

import (
	"encoding/base64"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/delegate"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"
)

// Desk tracks the panes belonging to one tmux session. Refresh reconciles it
// with the server.
type Desk struct {
	Commands                      provider.Commands
	DefaultChoices                provider.Preferences
	Session, Window, Sidebar, Dir string
	Width                         int
	Agents                        []agent.Agent
	Active, Last, published       string
	SidebarFocused                bool
	SidebarBackground             string
}

// Index locates a pane in sidebar order, returning -1 if absent.
func (d *Desk) Index(id string) int {
	return slices.IndexFunc(d.Agents, func(a agent.Agent) bool { return a.Pane == id })
}

// Neighbor returns the pane a given offset from the preview, wrapping at either
// end.
func (d *Desk) Neighbor(delta int) string {
	n := len(d.Agents)
	if n == 0 {
		return ""
	}
	return d.Agents[(d.Index(d.Active)+delta+n)%n].Pane
}

// Refresh rebuilds the pane list and restores a missing preview.
// The tmux server owns the process list. Rebuild it in creation order, even
// after panes change windows, an agent exits or the sidebar is reopened.
func (d *Desk) Refresh() error {
	filter := "#{||:#{==:#{pane_id}," + d.Sidebar + "},#{==:#{@aimux_owner}," + d.Session + "}}"
	rows, err := tmux.Output("list-panes", "-a", "-f", filter, "-F", "#{pane_id}\t#{window_id}\t#{session_name}\t#{pane_dead}\t#{pane_unzoomed_width}\t#{@aimux_provider}\t#{@aimux_label}\t#{pane_pid}\t#{pane_pb_state}\t#{@aimux_thread}\t#{@aimux_title}\t#{pane_active}\t#{@aimux_fork}\t#{@aimux_job_state}\t#{@aimux_job_event}\t#{@aimux_number}\t#{@aimux_progress}\t#{?#{==:#{pane_bg},default},#{theme},#{pane_bg}}\t#{pane_title}\t#{@aimux_account}")
	if err != nil {
		return err
	}
	var agents []agent.Agent
	current := ""
	for _, line := range strings.Split(rows, "\n") {
		f := strings.SplitN(line, "\t", 20)
		if len(f) < 19 {
			continue
		}
		account := ""
		if len(f) >= 20 {
			account = f[19]
		}
		if f[0] == d.Sidebar {
			d.SidebarFocused = f[11] == "1"
			d.SidebarBackground = f[17]
			if f[1] == d.Window && d.Active != "" {
				if w, _ := strconv.Atoi(f[4]); w >= 12 && w <= 60 {
					d.Width = w
				}
			}
			continue
		}
		if f[3] == "1" || f[5] == "" || (f[1] != d.Window && f[2] != tmux.Pool) {
			continue
		}
		if f[1] == d.Window {
			current = f[0]
		}
		number, _ := strconv.Atoi(f[15])
		agents = append(agents, agent.Agent{Number: number, Pane: f[0], Provider: f[5], Label: f[6], Account: account, PID: f[7], Progress: f[8], Thread: f[9], SavedTitle: f[10], Fork: agent.DecodeLineage(f[12]), JobState: f[13], JobEvent: f[14], Activity: delegate.DecodeProgress(f[16]), TerminalTitle: f[18]})
	}
	slices.SortFunc(agents, func(a, b agent.Agent) int {
		i, _ := strconv.Atoi(a.Pane[1:])
		j, _ := strconv.Atoi(b.Pane[1:])
		return i - j
	})
	// Assign names to panes from earlier versions, in creation order.
	for i := range agents {
		a := &agents[i]
		if a.Number <= 0 && a.Fork.Name == "" {
			a.Number = agent.NextNumber(agents, a.Provider)
			if err := tmux.Run("set-option", "-pt", a.Pane, "@aimux_number", strconv.Itoa(a.Number)); err != nil {
				return err
			}
		}
	}
	delegate.LinkTaskGroups(agents)
	previousParent := ""
	if i := d.Index(d.Active); i >= 0 {
		previousParent = d.Agents[i].Fork.Parent
	}
	d.Agents = agent.Group(agents)
	d.Active = current
	if d.Sidebar != "" && current == "" && len(agents) > 0 {
		return d.SwitchTo(d.replacement("", previousParent), !d.SidebarFocused)
	}
	return d.PublishActive()
}

// PublishActive updates the preview label for status bars.
func (d *Desk) PublishActive() error {
	if d.Sidebar == "" || d.Window == "" {
		return nil
	}
	name := ""
	if i := d.Index(d.Active); i >= 0 {
		a := d.Agents[i]
		name = a.DisplayName()
		label := a.Provider
		if provider.Builtin(label) == nil {
			label = provider.DisplayName(label)
		}
		if !strings.HasPrefix(strings.ToLower(name), label) {
			name = label + " · " + name
		}
		name = strings.ReplaceAll(termtext.Title(name), "#", "＃")
	}
	if d.published == name {
		return nil
	}
	if err := tmux.Run("set-option", "-wt", d.Window, "@aimux_active", name); err != nil {
		return err
	}
	d.published = name
	return nil
}

// Focus shows a pane and sends keyboard input to it.
func (d *Desk) Focus(id string) error { return d.SwitchTo(id, true) }

// SwitchTo changes the preview, optionally transferring keyboard focus.
func (d *Desk) SwitchTo(id string, focus bool) error {
	if id == "" {
		return nil
	}
	if d.Index(id) < 0 {
		return errors.New("agent has exited")
	}
	if id != d.Active {
		var err error
		if d.Active == "" {
			err = tmux.Run("join-pane", "-hd", "-s", id, "-t", d.Sidebar, ";", "resize-pane", "-t", d.Sidebar, "-x", strconv.Itoa(d.Width))
		} else {
			err = tmux.Run("swap-pane", "-dZ", "-s", id, "-t", d.Active)
		}
		if err != nil {
			return err
		}
		d.Last, d.Active = d.Active, id
	}
	if err := d.PublishActive(); err != nil {
		return err
	}
	if !focus {
		return nil
	}
	if err := tmux.Run("select-pane", "-Z", "-t", id); err != nil {
		return err
	}
	d.SidebarFocused = false
	return nil
}

// Launch opens a provider with the last saved choice for this project,
// falling back to configured global defaults when no project choice is saved.
func (d *Desk) Launch(providerID string) error {
	prefs, _ := provider.LoadPreferences(d.Dir)
	choice := prefs[providerID]
	if choice == (provider.Choice{}) && d.DefaultChoices != nil {
		choice = d.DefaultChoices[providerID]
	}
	return d.Start(agent.Agent{Provider: providerID, Choice: choice}, nil)
}

// Resume opens the specified provider conversation in a new pane.
func (d *Desk) Resume(providerID string, selected provider.Conversation) error {
	adapter, ok := d.Commands.Adapter(providerID).(provider.Resumable)
	if !ok {
		return errors.New("resume unavailable")
	}
	flags, err := adapter.ResumeArgs(selected.ID)
	if err != nil {
		return err
	}
	return d.Start(agent.Agent{Provider: providerID, Thread: selected.ID, SavedTitle: selected.Title}, flags)
}

// Start creates a pane and sets ownership before executing the provider.
func (d *Desk) Start(a agent.Agent, flags []string) error {
	providerID, dir := a.Provider, a.Directory(d.Dir)
	path, flags, environment, err := d.Commands.Resolve(providerID, a.Choice, flags)
	if err != nil {
		return err
	}
	argv := append([]string{path}, flags...)
	if provider.Builtin(providerID) != nil {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		argv = append([]string{exe, "interactive", providerID, a.Choice.ID}, argv...)
	}
	var args []string
	if d.Active == "" {
		args = []string{"split-window", "-hd", "-t", d.Sidebar}
	} else {
		poolSession, err := tmux.PoolID()
		if err != nil {
			return err
		}
		if poolSession == "" {
			args = []string{"new-session", "-d", "-s", tmux.Pool, "-n", "parked"}
		} else {
			args = []string{"new-window", "-dE", "-t", poolSession + ":", "-n", "parked"}
		}
	}
	// Start the provider only after moving its empty pane into the project.
	// new-session has no empty-pane flag, so the very first parking window
	// uses a short-lived placeholder. No running processes are needed after it.
	args = append(args, "-P", "-F", "#{pane_id} #{session_id}", "-c", tmux.Dir(dir))
	switch args[0] {
	case "split-window":
		args = append(args, "")
	case "new-session":
		args = append(args, "/bin/sleep", "30")
	}
	created, err := tmux.Output(args...)
	if err != nil {
		return err
	}
	id, poolID, _ := strings.Cut(created, " ")
	opts := []string{"set-option", "-p", "-t", id, "@aimux_owner", d.Session,
		";", "set-option", "-p", "-t", id, "@aimux_workdir", base64.RawURLEncoding.EncodeToString([]byte(dir)),
		";", "set-option", "-p", "-t", id, "@aimux_provider", providerID,
		";", "set-option", "-p", "-t", id, "@aimux_model", a.Choice.ID,
		";", "set-option", "-p", "-t", id, "@aimux_effort", a.Choice.Effort,
		";", "set-option", "-p", "-t", id, "@pane_name", providerID}
	if a.Fork.Name == "" {
		a.Number = agent.NextNumber(d.Agents, providerID)
		opts = append(opts, ";", "set-option", "-pt", id, "@aimux_number", strconv.Itoa(a.Number))
	}
	if args[0] == "new-session" {
		opts = append(opts, ";", "set-option", "-t", poolID, "@aimux_pool", "1")
	}
	if d.Active == "" {
		opts = append(opts, ";", "resize-pane", "-t", d.Sidebar, "-x", strconv.Itoa(d.Width))
	}
	if a.Fork.Group != "" {
		opts = append(opts, ";", "set-option", "-p", "-t", id, "@aimux_fork", a.Fork.Encode())
	}
	if a.Thread != "" {
		opts = append(opts, ";", "set-option", "-p", "-t", id, "@aimux_thread", a.Thread, ";", "set-option", "-p", "-t", id, "@aimux_title", tmux.Literal(termtext.Title(a.SavedTitle)))
	}
	if a.Account != "" && provider.ValidAccountName(a.Account) {
		opts = append(opts, ";", "set-option", "-p", "-t", id, "@aimux_account", a.Account)
	}
	if err = tmux.Run(opts...); err != nil {
		return err
	}
	a.Pane = id
	d.Agents = agent.Group(append(d.Agents, a))
	if d.Active == "" {
		d.Active = id
	}
	// Launch into the preview slot. Enter explicitly transfers focus.
	if err = d.SwitchTo(id, false); err != nil {
		return err
	}
	spawn := []string{"respawn-pane"}
	if args[0] == "new-session" {
		spawn = append(spawn, "-k")
	}
	spawn = append(spawn, environment...)
	spawn = append(spawn, "-t", id, "-c", tmux.Dir(dir))
	spawn = append(spawn, tmux.Environment()...)
	spawn = append(spawn, "/usr/bin/env")
	for _, arg := range argv {
		spawn = append(spawn, tmux.Literal(arg))
	}
	// The first sidebar keystroke can arrive before the next observer poll.
	// Pin drafts and delayed actions to the process we just launched.
	pid, err := tmux.Output(append(spawn, ";", "display-message", "-pt", id, "#{pane_pid}")...)
	if i := d.Index(id); err == nil && i >= 0 {
		d.Agents[i].PID = pid
	}
	return err
}

// Prefer the last preview, then the fork parent, then the first surviving agent.
func (d *Desk) replacement(exclude, parent string) string {
	for _, id := range []string{d.Last, parent} {
		if id != "" && id != exclude && d.Index(id) >= 0 {
			return id
		}
	}
	for _, a := range d.Agents {
		if a.Pane != exclude {
			return a.Pane
		}
	}
	return ""
}

// Close stops one agent owned by this session. Swap the next preview into
// the existing slot first so tmux never expands and reflows the sidebar.
func (d *Desk) Close(expected agent.Agent) error {
	id := expected.Pane
	if pid, err := strconv.ParseUint(expected.PID, 10, 64); err != nil || pid == 0 || !tmux.PaneID.MatchString(id) {
		return errors.New("cannot verify agent process")
	}
	if err := d.Refresh(); err != nil {
		return err
	}
	i := d.Index(id)
	if i < 0 {
		return errors.New("agent already exited")
	}
	current := d.Agents[i]
	if current.PID != expected.PID || current.Provider != expected.Provider || current.Fork != expected.Fork || (current.JobState == "") != (expected.JobState == "") {
		return errors.New("agent changed. Select it again")
	}
	if id == d.Active {
		if next := d.replacement(id, d.Agents[i].Fork.Parent); next != "" {
			if err := d.SwitchTo(next, false); err != nil {
				return err
			}
		}
	}
	// A pane can be respawned with the same ID while a prompt is open.
	condition := "#{&&:#{==:#{@aimux_owner}," + d.Session + "},#{==:#{pane_pid}," + expected.PID + "}}"
	out, err := tmux.Output("if-shell", "-F", "-t", id, condition, "kill-pane -t "+id, "display-message -p changed")
	if err == nil && out != "" {
		return errors.New("agent changed. Select it again")
	}
	return err
}
