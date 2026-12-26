package ui

import (
	"slices"
	"strings"

	"github.com/varunshoor/aimux/internal/tmux"
)

// Only advertise a shortcut if it exists in the active tmux key tables.
type bindings struct {
	prefix, trigger string
	keys            map[string]string
}

func readBindings(session string) bindings {
	prefix, _ := tmux.Output("show-options", "-Av", "-t", session, "prefix")
	rows, _ := tmux.Output("list-keys", "-T", "prefix")
	return parseBindings(prefix, rows)
}

func parseBindings(prefix, rows string) bindings {
	b := bindings{prefix: strings.Replace(prefix, "C-", "Ctrl+", 1), keys: map[string]string{}}
	for row := range strings.SplitSeq(rows, "\n") {
		_, tail, ok := strings.Cut(row, "-T prefix")
		if !ok {
			continue
		}
		fields := strings.Fields(tail)
		if len(fields) < 2 {
			continue
		}
		key := strings.Trim(fields[0], "\"'")
		action := strings.Join(fields[1:], " ")
		switch {
		case action == "switch-client -T aimux":
			b.trigger = key
		case action == "resize-pane -Z":
			b.keys["zoom"] = key
		case action == "select-pane -L":
			b.keys["left"] = key
		case strings.Contains(action, "@aimux_pending"):
			b.keys["i"] = key
		case strings.Contains(action, "@aimux_bin"):
			b.keys["I"] = key
		case strings.Contains(action, "@aimux_panel"):
			b.keys["c"] = key
		case strings.Contains(action, "@aimux_sidebar"):
			for code, id := range map[string]string{"F6": "[", "F7": "]", "F8": "Enter", "F11": "n"} {
				if strings.Contains(action, code) {
					b.keys[id] = key
				}
			}
		}
	}
	return b
}

func (b bindings) hint(id string) string {
	if b.prefix == "" || b.prefix == "None" {
		return ""
	}
	if key := b.keys[id]; key != "" {
		return b.prefix + " " + key
	}
	if b.trigger != "" && id != "left" && id != "zoom" {
		return b.prefix + " " + b.trigger + " " + id
	}
	return ""
}

func (m *model) help() []detailLine {
	rows := []detailLine{{heading, "Agents"}}
	add := func(text string) { rows = append(rows, detailLine{keyHints, m.symbols(text)}) }
	for _, hint := range m.launchHints() {
		if hint != "" {
			add(hint)
		}
	}
	if m.settings().Worktrees.Enabled {
		add("n           New agent · Space toggles worktree")
	} else {
		add("n           New agent · models")
	}
	add("Enter       Use selection   → models / effort")
	add("↑↓ or j/k   Preview")
	add("Enter       Focus   [ ] cycle in sidebar")
	add("Esc         Undo preview")
	add("r           Rename")
	add("i           Next unread agent")
	workers := m.workers()
	if len(workers) > 0 {
		add("u           Resume")
	}
	add("x           Kill agent")
	add("q           Stop all and exit")
	if m.standalone {
		add("Ctrl+C      Detach and keep agents running")
	} else {
		add("Ctrl+C      Park and exit")
	}
	rows = append(rows, detailLine{heading, "Forks"})
	if len(workers) > 0 {
		add("f           Fork agent")
		add("C           Compact context")
		if slices.Contains(m.providers(), "agy") {
			add("A           Switch agy account")
		}
		add("t           Task · Tab history")
		if m.settings().Worktrees.Enabled {
			add("s           Swarm · Enter compares · Space folds")
			add("Space in f  Worktree on/off")
		}
		add("b           Review and send results")
		add("Ctrl+D      Task or swarm · choose what happens when done")
		if len(workers) > 1 {
			add("h           Hand off here")
		}
	}
	add("m           Merge changes")
	add("w           Worktrees")
	add("Space       Fold group")
	add("r on group  Rename group")
	first := true
	for _, pair := range [][2]string{
		{"c", "Show sidebar"}, {"n", "New agent while zoomed"},
		{"i", "Next unread agent"}, {"I", "Inbox across projects"},
		{"zoom", "Toggle zoom"}, {"[", "Previous agent"}, {"]", "Next agent"},
		{"Enter", "Last agent"}, {"left", "Move left"},
	} {
		if hint := m.bindings.hint(pair[0]); hint != "" {
			if first {
				rows = append(rows, detailLine{heading, "tmux"})
				first = false
			}
			add(hint + "   " + pair[1])
		}
	}
	return rows
}
