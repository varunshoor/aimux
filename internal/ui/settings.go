package ui

import (
	"slices"

	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/session"
)

type appearance struct{ cfg *config.Config }

var defaults = config.Defaults()

func (a appearance) settings() *config.Config {
	if a.cfg == nil {
		return &defaults
	}
	return a.cfg
}

func newModel(c config.Config, d session.Desk) *model {
	d.Width = c.General.SidebarWidth
	d.Commands = c.Providers
	d.DefaultChoices = provider.Preferences{}
	for _, w := range c.Subagents.ResolvedWorkers() {
		if w.Provider != "" && (w.Model != "" || w.Effort != "") {
			if _, exists := d.DefaultChoices[w.Provider]; !exists {
				d.DefaultChoices[w.Provider] = provider.Choice{ID: w.Model, Effort: w.Effort}
			}
		}
	}
	if c.General.DefaultProvider != "" && (c.General.DefaultModel != "" || c.General.DefaultEffort != "") {
		d.DefaultChoices[c.General.DefaultProvider] = provider.Choice{ID: c.General.DefaultModel, Effort: c.General.DefaultEffort}
	}
	return &model{Desk: d, bindings: readBindings(d.Session), appearance: appearance{&c}, available: c.Providers.Available()}
}

func (m *model) providers() []string {
	if m.available == nil {
		return provider.Names
	}
	return m.available
}

func (m *model) workers() []string {
	return slices.DeleteFunc(slices.Clone(m.providers()), func(id string) bool {
		_, ok := m.Commands.Adapter(id).(provider.Worker)
		return !ok
	})
}

// Shortcut positions belong to built-ins and never shift with PATH.
func shortcut(id string) string {
	if i := slices.Index(provider.Names, id); i >= 0 {
		return shortcuts[i]
	}
	return " "
}

func (m *model) launchHints() [2]string {
	var lines [2]string
	for i, id := range provider.Names {
		if slices.Contains(m.providers(), id) {
			row := 0
			if i >= 2 {
				row = 1
			}
			lines[row] += shortcuts[i] + " " + provider.DisplayName(id) + " "
		}
	}
	return lines
}
