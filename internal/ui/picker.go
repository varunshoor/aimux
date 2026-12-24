package ui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/delegate"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/tmux"
	"github.com/varunshoor/aimux/internal/worktree"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type modelPicker struct {
	isolated        bool
	provider        string
	prefs           provider.Preferences
	effort          *effortPage
	index           int
	options         []provider.Option
	query, note     string
	editing, custom bool
	cancel          context.CancelFunc
}

type catalogMsg struct {
	page *modelPicker
	rows []provider.Option
}

func (m *model) pickerProviders() []string {
	if m.tasks != nil {
		return m.workers()
	}
	return m.providers()
}

func (m *model) newPicker() {
	prefs, last := provider.LoadPreferences(m.Dir)
	ids := m.pickerProviders()
	if _, saved := prefs[last]; !saved || !slices.Contains(ids, last) {
		last = m.Commands.Startup(m.settings().General.DefaultProvider, ids)
	}
	m.picker = &modelPicker{prefs: prefs, index: max(0, slices.Index(ids, last))}
}

func (m *model) chooseModel(providerID string) tea.Cmd {
	catalog, ok := m.Commands.Adapter(providerID).(provider.Models)
	if !ok {
		m.picker.note = "Interactive only"
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	p := &modelPicker{provider: providerID, prefs: m.picker.prefs, isolated: m.picker.isolated, cancel: cancel}
	p.setOptions(nil)
	m.picker = p
	dir := m.Dir
	if m.swarm != nil {
		dir = m.swarm.source.Directory(dir)
	}
	if m.tasks != nil {
		dir = m.tasks.source
	}
	if f := m.forkMenu; f != nil {
		dir = f.source.Directory(dir)
	}
	return func() tea.Msg {
		defer cancel()
		return catalogMsg{p, catalog.DiscoverModels(ctx, dir)}
	}
}

func (p *modelPicker) setOptions(rows []provider.Option) {
	id := p.prefs[p.provider].ID
	if len(p.options) > 0 {
		id = p.options[p.index].ID
	}
	p.options = []provider.Option{{Label: "CLI default"}}
	p.options = append(p.options, rows...)
	p.index = slices.IndexFunc(p.options, func(x provider.Option) bool { return x.Matches(id) })
	if p.index < 0 {
		p.index = len(p.options)
		p.options = append(p.options, provider.Option{ID: id, Label: id + "  ·  saved"})
	}
}

func (p *modelPicker) filtered() []provider.Option {
	if p.query == "" || p.custom {
		return p.options
	}
	rows := []provider.Option{}
	for _, o := range p.options {
		if strings.Contains(strings.ToLower(o.Label+" "+o.ID), strings.ToLower(p.query)) {
			rows = append(rows, o)
		}
	}
	return rows
}

// Forks, tasks and swarms already choose their checkout in their own menus.
func (m *model) canPickWorktree() bool {
	return m.forkMenu == nil && m.tasks == nil && m.swarm == nil && m.settings().Worktrees.Enabled
}

func (m *model) pickerKey(key string, runes []rune) tea.Cmd {
	p := m.picker
	if key == " " && !p.editing && m.canPickWorktree() {
		p.isolated = !p.isolated
		p.note = ""
		return nil
	}
	if m.tasks != nil && p.provider == "" && key == "tab" {
		m.picker = nil
		m.taskHistory()
		return nil
	}
	if p.effort != nil && key != "q" && key != "ctrl+c" {
		return m.effortKey(key)
	}
	if p.editing && key != "ctrl+c" {
		switch key {
		case "esc":
			p.editing, p.custom, p.query, p.note = false, false, "", ""
			p.index = 0
			return nil
		case "enter":
			if p.custom {
				return m.pickModel(strings.TrimSpace(p.query), true)
			}
			if len(p.filtered()) == 0 {
				return nil
			}
			p.editing = false
			return nil
		case "backspace":
			if s := []rune(p.query); len(s) > 0 {
				p.query = string(s[:len(s)-1])
			}
		case "up", "down":
			if !p.custom && len(p.filtered()) > 0 {
				p.editing = false
				return m.pickerKey(key, nil)
			}
		default:
			for _, r := range runes {
				if unicode.IsPrint(r) && len(p.query) < 256 {
					p.query += string(r)
				}
			}
		}
		p.note = ""
		p.index = 0
		return nil
	}
	if key == "ctrl+c" || key == "q" || key == "esc" || key == "left" || key == "h" {
		if p.cancel != nil {
			p.cancel()
		}
		m.picker = nil
		if m.swarm != nil {
			return nil
		}
		if key == "ctrl+c" || key == "q" {
			m.forkMenu = nil
			m.tasks = nil
			return nil
		}
		if p.provider == "" {
			m.tasks = nil
		}
		if p.provider != "" && m.forkMenu == nil {
			m.picker = &modelPicker{prefs: p.prefs, isolated: p.isolated, index: max(0, slices.Index(m.pickerProviders(), p.provider))}
		}
		return nil
	}
	if p.provider == "" {
		if i := slices.Index(shortcuts, key); i >= 0 && slices.Contains(m.pickerProviders(), provider.Names[i]) {
			return m.chooseModel(provider.Names[i])
		}
	}
	n := len(m.pickerProviders())
	if p.provider != "" {
		if p.cancel != nil {
			return nil
		}
		n = len(p.filtered())
		if key == "/" || key == "i" {
			p.query, p.editing, p.custom, p.note, p.index = "", true, key == "i", "", 0
			return nil
		}
	}
	if n == 0 {
		return nil
	}
	p.note = ""
	switch key {
	case "up", "k":
		p.index = (p.index + n - 1) % n
	case "down", "j":
		p.index = (p.index + 1) % n
	case "home":
		p.index = 0
	case "end":
		p.index = n - 1
	case "pgdown":
		p.index = min(n-1, p.index+max(1, m.rows-9))
	case "pgup":
		p.index = max(0, p.index-max(1, m.rows-9))
	case "enter", "right", "l":
		if p.provider == "" {
			providerID := m.pickerProviders()[p.index]
			if key != "enter" {
				if !slices.Contains(provider.Names, providerID) {
					p.note = m.symbols("Interactive only · Enter to launch")
					return nil
				}
				return m.chooseModel(providerID)
			}
			// Accept the exact settings shown, without fetching a catalog.
			p.provider = providerID
			cmd := m.launchChoice(p.prefs[providerID])
			if m.picker == p {
				p.provider = ""
			} // launch error, stay on the provider row
			return cmd
		}
		return m.pickModel(p.filtered()[p.index].ID, key == "enter")
	}
	return nil
}

func (m *model) pickModel(id string, quick bool) tea.Cmd {
	p := m.picker
	if p.custom && id == "" {
		p.note = "Enter a model ID"
		return nil
	}
	if _, err := provider.ModelFlags(p.provider, id, nil); err != nil {
		p.note = errorText(err)
		return nil
	}
	o := provider.Option{ID: id, Label: provider.ModelName(id)}
	for _, row := range p.options {
		if row.Matches(id) {
			o = row
			break
		}
	}
	if p.openEffort(o) {
		if quick {
			return m.effortKey("enter")
		}
		return nil
	}
	return m.launchChoice(provider.Choice{ID: id})
}

func (m *model) launchChoice(choice provider.Choice) tea.Cmd {
	p := m.picker
	if _, err := choice.Flags(p.provider, nil); err != nil {
		p.note = errorText(err)
		return nil
	}
	if sw := m.swarm; sw != nil {
		slot := &sw.setup.Slots[sw.index-1]
		slot.Model, slot.Effort = choice.ID, choice.Effort
		m.picker = nil
		return nil
	}
	if t := m.tasks; t != nil {
		t.record = delegate.Task{Provider: p.provider, Choice: choice}
		m.picker = nil
		m.editTask(t.draft)
		return nil
	}
	if f := m.forkMenu; f != nil {
		f.models[p.provider] = choice
		f.picked = p.provider
		m.picker = nil
		return m.forkKey("enter")
	}
	a := agent.Agent{Provider: p.provider, Choice: choice}
	if p.isolated && m.canPickWorktree() {
		m.busy = true
		dir := m.Dir
		return func() tea.Msg {
			w, err := worktree.Fork(dir, a.Provider, a.Choice)
			return newAgentReady{a, w, err}
		}
	}
	m.startNewAgent(a, worktree.Checkout{})
	return nil
}

type newAgentReady struct {
	agent agent.Agent
	tree  worktree.Checkout
	err   error
}

// A fresh conversation has no parent pane or inherited transcript.
func (m *model) startNewAgent(a agent.Agent, w worktree.Checkout) {
	err := m.Refresh()
	if err == nil && w.Root != "" {
		name := filepath.Base(w.Root)
		title := provider.DisplayName(a.Provider) + " " + a.Choice.Name()
		a.Fork = agent.Lineage{Group: "group:" + name, Title: title, Dir: w.Dir, Branch: w.Branch, Name: name}
		err = w.Describe(title, a.Provider)
	}
	if err == nil {
		err = m.Start(a, nil)
	}
	if err != nil {
		m.picker.note = errorText(errors.Join(err, w.Rollback()))
		return
	}
	if slices.Contains(provider.Names, a.Provider) {
		m.savePreference(a.Provider, a.Choice)
	}
	m.picker = nil
}

func (m *model) savePreference(providerID string, choice provider.Choice) {
	if err := provider.RememberModel(m.Dir, providerID, choice); err != nil {
		_ = tmux.Run("display-message", "-t", m.Sidebar, "aimux launched the agent but could not save its model preference")
	}
}

func (m *model) pickerView(d *dialogLayout) {
	width, add := d.width, d.add
	p := m.picker
	if m.busy {
		add(strongActivity, m.symbols("Creating Git worktree…"))
		add("2", "Copying nonignored changes")
		return
	}
	header := "New agent"
	if m.swarm != nil {
		header = "Swarm"
	}
	if m.tasks != nil {
		header = "New task"
	}
	if f := m.forkMenu; f != nil {
		header = "Fork"
		if f.handoff {
			header = "Handoff"
		}
	}
	page := "CLI"
	if p.provider != "" {
		section := "Model"
		if p.effort != nil {
			section = "Effort"
		}
		page = provider.DisplayName(p.provider) + m.symbols("  ›  ") + section
	}
	add(heading, header+m.symbols("  ›  ")+page)
	intro := m.dialogIntro(width)
	if intro != "" {
		add("0", intro)
	}
	if m.canPickWorktree() {
		style, mark := "0", " "
		if p.isolated {
			style, mark = strongSuccess, m.symbols("✓")
		}
		hint := "   Space toggle"
		if p.editing {
			hint = ""
		}
		add(style, "["+mark+"] New Git worktree"+hint)
	}
	if p.effort != nil {
		p.effortView(d)
		return
	}
	if p.provider == "" {
		if !m.canPickWorktree() && intro == "" {
			add("0", "")
		}
		ids := m.pickerProviders()
		if len(ids) == 0 {
			add(warning, "Install a supported CLI on PATH, then reopen AIMux")
			d.hint("Esc cancel")
		} else if !slices.Contains(provider.Names, ids[p.index]) {
			d.hint("Enter launch   Esc cancel")
		} else {
			d.fitHint("Enter use selection   → models   Esc cancel", "Enter use   → models   Esc cancel")
		}
		if m.tasks != nil {
			d.hint("Tab  Task history")
		}
		limit := d.room()
		if p.note != "" {
			limit--
		}
		limit = max(1, limit)
		start := max(0, p.index-limit+1)
		for i := start; i < min(start+limit, len(ids)); i++ {
			providerID := ids[i]
			style := "0"
			if i == p.index {
				style = selected
			}
			if !slices.Contains(provider.Names, providerID) {
				add(style, "   >  "+provider.DisplayName(providerID)+"   Interactive only")
				continue
			}
			name := m.symbols(p.prefs[providerID].Name())
			if m.tasks == nil && providerID == "opencode" && p.prefs[providerID].ID != "" {
				name += m.symbols(" · mini")
			}
			line := ansi.Truncate(fmt.Sprintf("%s  %s  %-11s %s", shortcut(providerID), m.icon(providerID), provider.DisplayName(providerID), name), max(1, width-5), m.symbols("…"))
			add(style, line+strings.Repeat(" ", max(1, width-4-ansi.StringWidth(line)))+m.symbols(" ›"))
		}
		if p.note != "" {
			add(warning, p.note)
		}
		return
	}
	if m.tasks == nil && m.swarm == nil && p.provider == "opencode" {
		add("0", m.symbols("CLI default opens full UI · model picks open mini"))
	}
	if p.cancel != nil {
		add(activity, m.symbols("Loading models…"))
		d.hint("← back")
		return
	}
	if p.custom {
		add("0", "")
		add("1", "Model ID   "+p.query+m.symbols("▏"))
		d.hint("Enter choose   Esc cancel")
		if p.note != "" {
			add(warning, p.note)
		}
		return
	}
	if p.query != "" || p.editing {
		add("1", "Filter   "+p.query+m.symbols("▏"))
	} else {
		add("0", "")
	}
	rows := p.filtered()
	if p.editing {
		d.fitHint("↑↓ browse   Enter finish filter   Esc reset", "↑↓ browse  Enter finish  Esc reset")
	} else {
		action := "start"
		if m.forkMenu != nil || m.tasks != nil || m.swarm != nil {
			action = "choose"
		}
		if len(rows) > 0 && len(rows[p.index].Efforts(p.provider)) > 0 {
			action += "   → effort"
		}
		d.hint("Enter " + action + "   ← back")
		d.hint("/ filter    i enter model ID")
	}
	limit := d.room() - 1 // model name and position
	if p.note != "" || len(p.options) == 1 {
		limit--
	}
	limit = max(1, limit)
	start := min(max(0, p.index-limit/2), max(0, len(rows)-limit))
	for i := start; i < min(start+limit, len(rows)); i++ {
		o := rows[i]
		mark := " "
		saved := o.Matches(p.prefs[p.provider].ID)
		if saved {
			mark = m.symbols("✓")
		}
		suffix := ""
		if len(o.Efforts(p.provider)) > 0 {
			suffix = m.symbols("  ›")
		}
		add(optionStyle(i == p.index, saved), mark+"  "+o.Label+suffix)
	}
	if len(rows) == 0 {
		add(warning, "No matches")
	}
	if p.note != "" {
		add(warning, p.note)
	} else if len(p.options) == 1 {
		add(warning, m.symbols("No list available · i for a model ID"))
	}
	if len(rows) > 0 {
		add("0", fmt.Sprintf("%d/%d    %s", p.index+1, len(rows), provider.ModelName(rows[p.index].ID)))
	}
}
