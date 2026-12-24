package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/varunshoor/aimux/internal/provider"
)

func TestRememberedAgyEffort(t *testing.T) {
	agy := []provider.Option{{
		ID: "neon", Label: "Neon", Levels: []string{"low", "high"},
		Variants: map[string]string{"low": "neon-low", "high": "neon-high"},
	}}
	p := modelPicker{provider: "agy", prefs: provider.Preferences{"agy": {ID: "neon-low"}}}
	p.setOptions(agy)
	p.openEffort(p.options[p.index])
	if p.effort.levels[p.effort.index] != "low" {
		t.Fatal("existing agy selection lost")
	}
}

func TestEffortRemembered(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	dir := t.TempDir()
	choice := provider.Choice{ID: "opus", Effort: "max"}
	if err := provider.RememberModel(dir, "claude", choice); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(provider.PrefDir(dir), "codex.json"), []byte(`{"ID":"gpt-old","Updated":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	prefs, _ := provider.LoadPreferences(dir)
	if prefs["claude"] != choice || prefs["codex"].ID != "gpt-old" || prefs["codex"].Effort != "" {
		t.Fatal(prefs)
	}
	m := model{picker: &modelPicker{provider: "claude", prefs: prefs}}
	m.picker.setOptions(provider.Catalog("claude", nil))
	m.pickerKey("right", nil)
	e := m.picker.effort
	if e == nil || e.levels[e.index] != "max" {
		t.Fatal("effort not restored")
	}
	m.pickerKey("left", nil)
	if m.picker.effort != nil || m.picker.prefs["claude"] != choice {
		t.Fatal("back changed preference")
	}
}

func TestDefaultSelection(t *testing.T) {
	pref := provider.Choice{ID: "opus", Effort: "max"}
	for _, level := range []string{"provider", "model", "other model"} {
		p := &modelPicker{prefs: provider.Preferences{"claude": pref}}
		m := model{picker: p, tasks: &taskPage{}, cols: 72, rows: 22}
		want := pref
		if level != "provider" {
			p.provider = "claude"
			p.setOptions([]provider.Option{{ID: "opus", Label: "Opus"}, {ID: "sonnet", Label: "Sonnet"}})
			if level == "other model" {
				p.index = 2
				want = provider.Choice{ID: "sonnet"}
			}
		}
		m.pickerKey("enter", nil)
		if m.picker != nil || m.tasks.mode != "edit" || m.tasks.record.Provider != "claude" || m.tasks.record.Choice != want {
			t.Fatal(level, m.tasks.record)
		}
	}
}
