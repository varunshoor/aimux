package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/delegate"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/store"
	"github.com/varunshoor/aimux/internal/tmux"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
)

type swarmSlot struct {
	delegate.Worker
	Enabled bool
}

type swarmSetup struct {
	Mode  string
	Slots []swarmSlot
}

type swarmPage struct {
	plan          delegate.DeliveryPlan
	source        agent.Agent
	origin        delegate.SwarmOrigin
	setup         swarmSetup
	editor        textarea.Model
	index, offset int
	note          string
	busy, confirm bool
	id            string
	members       []swarmMember
	diff          string
}

type swarmStarted struct{ err error }

func swarmPrefs(dir string, sub config.Subagents) swarmSetup {
	var s swarmSetup
	raw, err := os.ReadFile(filepath.Join(provider.PrefDir(dir), "swarm.json"))
	if err == nil && json.Unmarshal(raw, &s) == nil && len(s.Slots) >= 4 && len(s.Slots) <= 7 && s.request("test").Validate() == nil {
		valid := true
		for i, slot := range s.Slots {
			if !slices.Contains(provider.Names, slot.Provider) || i < 4 && provider.Names[i] != slot.Provider {
				valid = false
			}
		}
		if valid {
			return s
		}
	}
	s = swarmSetup{Mode: "compete"}
	prefs, _ := provider.LoadPreferences(dir)
	if resolved := sub.ResolvedWorkers(); len(resolved) >= 2 {
		// Place the first configured worker for each provider into its canonical
		// row, and append any additional same-provider workers as extra rows.
		primary := map[string]config.SubagentWorker{}
		var extras []config.SubagentWorker
		for _, w := range resolved {
			if !slices.Contains(provider.Names, w.Provider) {
				continue
			}
			if _, taken := primary[w.Provider]; !taken {
				primary[w.Provider] = w
			} else {
				extras = append(extras, w)
			}
		}
		for _, p := range provider.Names {
			if w, ok := primary[p]; ok {
				ch := provider.Choice{ID: w.Model, Effort: w.Effort}
				if ch == (provider.Choice{}) {
					ch = prefs[p]
				}
				s.Slots = append(s.Slots, swarmSlot{delegate.Worker{Provider: p, Model: ch.ID, Effort: ch.Effort, Label: w.Label}, true})
			} else {
				s.Slots = append(s.Slots, swarmSlot{delegate.Worker{Provider: p, Model: prefs[p].ID, Effort: prefs[p].Effort}, false})
			}
		}
		for _, w := range extras {
			if len(s.Slots) >= 7 {
				break
			}
			ch := provider.Choice{ID: w.Model, Effort: w.Effort}
			if ch == (provider.Choice{}) {
				ch = prefs[w.Provider]
			}
			s.Slots = append(s.Slots, swarmSlot{delegate.Worker{Provider: w.Provider, Model: ch.ID, Effort: ch.Effort, Label: w.Label}, true})
		}
		return s
	}
	for i, p := range provider.Names {
		s.Slots = append(s.Slots, swarmSlot{delegate.Worker{Provider: p, Model: prefs[p].ID, Effort: prefs[p].Effort}, i < 2})
	}
	return s
}

func (s swarmSetup) save(dir string) error {
	path := provider.PrefDir(dir)
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	return store.WriteJSON(filepath.Join(path, "swarm.json"), s)
}

func (s swarmSetup) request(task string) delegate.SwarmRequest {
	req := delegate.SwarmRequest{Mode: s.Mode, Task: strings.TrimSpace(task)}
	for _, slot := range s.Slots {
		if slot.Enabled {
			req.Workers = append(req.Workers, slot.Worker)
		}
	}
	return req
}

func (m *model) openSwarm(action string) error {
	p := &swarmPage{}
	m.swarm = p
	if strings.HasPrefix(m.cursor, "swarm:") {
		p.id = m.cursor
	} else if i := m.Index(m.cursor); i >= 0 {
		p.source = m.Agents[i]
		p.id = p.source.Fork.Swarm
	} else {
		return errors.New("choose an interactive agent")
	}
	if p.id != "" {
		p.confirm = action == "dismiss"
		p.refresh(m)
		for i, member := range p.members {
			if member.Pane == m.cursor {
				p.index = i
			}
		}
		if action == "bundle" {
			p.bundle(m)
		}
		m.initial = swarmPoll()
		return nil
	}
	if p.source.JobState != "" {
		return errors.New("choose an interactive agent")
	}
	name, err := tmux.Output("display-message", "-pt", m.Sidebar, "#{session_name}")
	if err != nil {
		return err
	}
	p.origin = delegate.SwarmOrigin{Sidebar: m.Sidebar, Scope: delegate.TaskScope(m.Dir, name), PID: p.source.PID}
	if !m.settings().Worktrees.Enabled {
		return errors.New("worktrees disabled")
	}
	p.setup = swarmPrefs(m.Dir, m.settings().Subagents)
	available := m.workers()
	for i, slot := range p.setup.Slots {
		if !slices.Contains(available, slot.Provider) {
			p.setup.Slots[i].Enabled = false
		}
	}
	p.editor = taskEditor()
	p.editor.Placeholder = m.symbols("Describe the shared objective…")
	p.editor.CharLimit = 0
	return nil
}

// Mode is first, followed by one row per worker and then Delivery.
func (p *swarmPage) deliveryIndex() int {
	return len(p.setup.Slots) + 1
}

func (m *model) swarmKey(v tea.KeyMsg) tea.Cmd {
	p := m.swarm
	if p.busy {
		return nil
	}
	if p.id != "" {
		return p.compareKey(m, v.String())
	}
	p.note = ""
	key := v.String()
	if !v.Paste {
		focused := !p.editor.Focused() && p.index == p.deliveryIndex()
		if next := deliveryKey(p.origin.Delivery, key, focused); next != p.origin.Delivery {
			p.origin.Delivery = next
			m.sizeTask()
			return nil
		}
	}
	if p.editor.Focused() {
		if !v.Paste {
			switch key {
			case "ctrl+c":
				m.swarm = nil
				return nil
			case "esc", "tab", "shift+tab":
				p.editor.Blur()
				return nil
			case "up":
				if upToDelivery(&p.editor) {
					p.index = p.deliveryIndex()
					p.editor.Blur()
					return nil
				}
			case "alt+enter", "alt+ctrl+j":
				v = tea.KeyMsg{Type: tea.KeyEnter}
			case "enter":
				req := p.setup.request(p.editor.Value())
				if err := req.Validate(); err != nil {
					p.note = errorText(err)
					return nil
				}
				p.busy = true
				c := delegate.NewCaller(p.source.Pane, m.Session, p.source.Directory(m.Dir))
				origin := p.origin
				return func() tea.Msg {
					_, err := c.StartSwarm(context.Background(), req, &origin)
					return swarmStarted{err}
				}
			}
		}
		var cmd tea.Cmd
		p.editor, cmd = p.editor.Update(cleanPaste(v))
		return cmd
	}
	if v.Paste {
		return nil
	}
	n := p.deliveryIndex() + 1
	worker := p.index > 0 && p.index < p.deliveryIndex()
	switch key {
	case "esc", "q", "ctrl+c":
		m.swarm = nil
	case "up", "k":
		p.index = (p.index + n - 1) % n
	case "down", "j":
		p.index = (p.index + 1) % n
	case "tab", "enter", "shift+tab":
		return p.editor.Focus()
	case "left", "right", " ", "l", "h":
		if p.index == 0 {
			if p.setup.Mode == "compete" {
				p.setup.Mode = "review"
			} else {
				p.setup.Mode = "compete"
			}
		} else if worker {
			slot := &p.setup.Slots[p.index-1]
			if !slices.Contains(m.workers(), slot.Provider) {
				p.note = "Provider unavailable"
				return nil
			}
			switch key {
			case " ":
				if !slot.Enabled && len(p.setup.request("").Workers) >= 4 {
					p.note = "Four workers maximum"
					return nil
				}
				slot.Enabled = !slot.Enabled
			case "right", "l":
				m.picker = &modelPicker{prefs: provider.Preferences{slot.Provider: slot.Choice()}}
				return m.chooseModel(slot.Provider)
			}
		}
	case "+", "=":
		if !worker {
			p.note = "Select a worker to duplicate"
			return nil
		}
		if len(p.setup.request("").Workers) >= 4 || len(p.setup.Slots) >= 7 {
			p.note = "Disable a worker or remove a duplicate first"
			return nil
		}
		slot := p.setup.Slots[p.index-1]
		if !slices.Contains(m.workers(), slot.Provider) {
			p.note = "Provider unavailable"
			return nil
		}
		slot.Enabled = true
		p.setup.Slots = append(p.setup.Slots, slot)
		p.index = len(p.setup.Slots)
		m.sizeTask()
	case "-", "backspace":
		if worker && p.index > len(provider.Names) {
			p.setup.Slots = slices.Delete(p.setup.Slots, p.index-1, p.index)
			p.index = min(p.index, len(p.setup.Slots))
			m.sizeTask()
		} else {
			p.note = m.symbols("Space toggles a worker. − removes a duplicate")
		}
	}
	return nil
}

// Reserve a divider or warning and two shortcut rows in either focus
// state so switching between workers and the objective keeps the editor still.
const swarmFooterRows = 3

func (m *model) swarmHeader(width int) []string {
	p := m.swarm
	var lines []string
	add := func(style, text string) { lines = append(lines, m.styledLine(style, text, width)) }
	req := p.setup.request("")
	add(heading, fmt.Sprintf(m.symbols("New swarm   ·   %d workers   ·   separate worktrees"), len(req.Workers)))
	focused := func(i int) bool { return p.index == i && !p.editor.Focused() }
	delivery, detail := m.deliveryHint(p.origin.Delivery, p.source.Pane, focused(p.deliveryIndex()))
	// On short screens leave room for the project, heading, mode and at
	// least one editable line. Collapse whole explanations before controls.
	room := m.rows - len(p.setup.Slots) - swarmFooterRows - 4
	if room > len(delivery)+len(detail) {
		add("0", m.dialogIntro(width))
	}
	if room >= len(delivery)+len(detail) {
		delivery = append(delivery, detail...)
	}
	mode := m.symbols("Compete  ›  Independent implementations")
	if p.setup.Mode == "review" {
		mode = m.symbols("Review   ›  Ask each worker to report findings without edits")
	}
	prefix := fmt.Sprintf("%-*s", settingValueColumn(width)-2, "Mode")
	add(optionStyle(focused(0), false), prefix+m.symbols("‹ ")+mode)
	// Scroll the worker list around the selection if even the compact
	// header would crowd out the objective or the footer.
	count := max(1, min(len(p.setup.Slots), m.rows-swarmFooterRows-len(lines)-len(delivery)-2))
	start := max(0, min(p.index, len(p.setup.Slots))-count)
	workers := m.workers()
	for i := start; i < min(start+count, len(p.setup.Slots)); i++ {
		s := p.setup.Slots[i]
		if !slices.Contains(workers, s.Provider) {
			style := "2"
			if focused(i + 1) {
				style = selected
			}
			add(style, "-  "+provider.DisplayName(s.Provider)+"   unavailable")
			continue
		}
		mark := m.symbols("○")
		if s.Enabled {
			mark = m.symbols("✓")
		}
		add(optionStyle(focused(i+1), s.Enabled), fmt.Sprintf("%s  %s  %-10s  %s", mark, m.icon(s.Provider), provider.DisplayName(s.Provider), s.Choice().Name()))
	}
	return append(lines, delivery...)
}

func (m *model) swarmView(d *dialogLayout) {
	p := m.swarm
	if p.id != "" {
		p.compareView(d)
		return
	}
	d.body = append(d.body, m.swarmHeader(d.width)...)
	if p.busy {
		d.add(strongActivity, m.symbols("Preparing worktrees…"))
		return
	}
	for _, line := range strings.Split(p.editor.View(), "\n") {
		d.body = append(d.body, " "+line)
	}
	d.warning = p.note
	if p.editor.Focused() {
		d.hint("Enter launch swarm   Alt+Enter newline")
		d.hint("Tab or Esc workers   Ctrl+C cancel")
	} else if p.index == p.deliveryIndex() {
		d.hint("↑↓ move   ← → change delivery")
		d.fitHint("Enter or Tab edit objective   Esc cancel", "Enter or Tab edit   Esc cancel")
	} else if d.width < 62 {
		d.hint("↑↓ move  Space toggle  → configure")
		d.hint("Enter or Tab edit   Esc cancel")
	} else {
		d.hint("↑↓ move   Space toggle   → configure   + duplicate   − remove")
		d.hint("Enter or Tab edit objective   Esc cancel")
	}
}
