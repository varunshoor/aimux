package ui

import (
	"github.com/varunshoor/aimux/internal/provider"

	tea "github.com/charmbracelet/bubbletea"
)

type effortPage struct {
	option provider.Option
	levels []string
	index  int
}

func (p *modelPicker) openEffort(o provider.Option) bool {
	levels := o.Efforts(p.provider)
	if len(levels) == 0 {
		return false
	}
	if len(o.Variants) == 0 {
		levels = append([]string{""}, levels...)
	}
	pref := p.prefs[p.provider]
	index := 0
	if o.Matches(pref.ID) {
		for i, level := range levels {
			if level == pref.Effort || (len(o.Variants) > 0 && o.Variants[level] == pref.ID) {
				index = i
			}
		}
	} else if len(o.Variants) > 0 {
		for i, level := range levels {
			if o.Variants[level] == o.ID {
				index = i
			}
		}
	}
	p.effort = &effortPage{option: o, levels: levels, index: index}
	return true
}

func (m *model) effortKey(key string) tea.Cmd {
	p := m.picker
	e := p.effort
	n := len(e.levels)
	p.note = ""
	switch key {
	case "esc", "left", "h":
		p.effort = nil
	case "up", "k":
		e.index = (e.index + n - 1) % n
	case "down", "j":
		e.index = (e.index + 1) % n
	case "home":
		e.index = 0
	case "end":
		e.index = n - 1
	case "enter", "right", "l":
		level := e.levels[e.index]
		id := e.option.ID
		if variant := e.option.Variants[level]; variant != "" {
			id = variant
		}
		return m.launchChoice(provider.Choice{ID: id, Effort: level})
	}
	return nil
}

func (p *modelPicker) effortView(d *dialogLayout) {
	add := d.add
	d.hint("↑↓ select   Enter confirm   ← models")
	e := p.effort
	add("1", e.option.Label)
	add("0", "")
	limit := d.room()
	if p.note != "" {
		limit--
	}
	limit = max(1, limit)
	start := max(0, e.index-limit+1)
	pref := p.prefs[p.provider]
	for i := start; i < min(len(e.levels), start+limit); i++ {
		l := e.levels[i]
		mark := " "
		saved := e.option.Matches(pref.ID) && (len(e.option.Variants) == 0 && pref.Effort == l || len(e.option.Variants) > 0 && e.option.Variants[l] == pref.ID)
		if saved {
			mark = d.symbols("✓")
		}
		add(optionStyle(i == e.index, saved), mark+"  "+provider.ModelName(l))
	}
	if p.note != "" {
		add(warning, p.note)
	}
}
