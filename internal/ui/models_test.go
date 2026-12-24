package ui

import (
	"testing"

	"github.com/varunshoor/aimux/internal/provider"
)

func TestPickerModelNavigation(t *testing.T) {
	m := model{modal: true, rows: 16, cols: 60}
	p := &modelPicker{provider: "claude", prefs: provider.Preferences{"claude": {ID: "sonnet"}}}
	m.picker = p
	p.setOptions(provider.Catalog("claude", nil))
	if p.options[p.index].ID != "sonnet" {
		t.Fatal("lost saved selection")
	}
	m.pickerKey("/", nil)
	m.pickerKey("op", []rune("op"))
	if rows := p.filtered(); len(rows) != 1 || rows[0].ID != "opus" {
		t.Fatal(rows)
	}
	m.pickerKey("esc", nil)
	m.pickerKey("left", nil)
	if m.picker == nil || m.picker.provider != "" || m.picker.prefs["claude"].ID != "sonnet" {
		t.Fatal("back should preserve preference")
	}
}
