package ui

import (
	"errors"
	"fmt"
	"strings"

	"github.com/varunshoor/aimux/internal/tmux"

	"github.com/charmbracelet/x/ansi"
)

type treeRow struct {
	key     string
	index   int
	heading bool
	indent  string
}

// Keep the checkout lineage for merge and later forks. A heading is only
// meaningful while two or more adjacent members share it.
func (m *model) hasSiblings(i int) bool {
	g := m.Agents[i].Fork.Group
	return g != "" && (i > 0 && m.Agents[i-1].Fork.Group == g || i+1 < len(m.Agents) && m.Agents[i+1].Fork.Group == g)
}

func (m *model) treeRows() []treeRow {
	rows := make([]treeRow, 0, len(m.Agents))
	for start := 0; start < len(m.Agents); {
		g := m.Agents[start].Fork.Group
		end := start + 1
		for g != "" && end < len(m.Agents) && m.Agents[end].Fork.Group == g {
			end++
		}
		grouped := end > start+1
		if grouped {
			rows = append(rows, treeRow{key: g, index: start, heading: true})
		}
		if !grouped || !m.folded[g] {
			rows = m.appendPeers(rows, start, end, "", grouped)
		}
		start = end
	}
	return rows
}

// A branch's continuation passes through its descendants only when another
// peer follows it. Keep the same geometry when a swarm is folded.
func (m *model) branch(prefix string, last bool) (indent, continuation string) {
	if last {
		return prefix + m.symbols("└─ "), prefix + "   "
	}
	return prefix + m.symbols("├─ "), prefix + m.symbols("│  ")
}

// agent.Group puts each interactive pane immediately before its jobs. Treat
// a swarm as one sibling of a standalone job, with its own member rows.
func (m *model) appendPeers(rows []treeRow, start, end int, prefix string, joined bool) []treeRow {
	for i := start; i < end; {
		a := m.Agents[i]
		swarm := a.Fork.Swarm
		next := i + 1
		if swarm != "" {
			for next < end && m.Agents[next].Fork.Swarm == swarm {
				next++
			}
		} else {
			for next < end && m.Agents[next].WorkerOf(a) {
				next++
			}
		}
		indent, below := prefix, prefix
		// A single parent needs no extra elbow above its workers. Save
		// that column space for names and progress in narrow sidebars.
		onlyParent := swarm == "" && i == start && next == end && next > i+1
		if joined && !onlyParent {
			indent, below = m.branch(prefix, next == end)
		}
		if swarm != "" {
			rows = append(rows, treeRow{key: swarm, index: i, heading: true, indent: indent})
			if !m.folded[swarm] {
				for j := i; j < next; j++ {
					member, _ := m.branch(below, j+1 == next)
					rows = append(rows, treeRow{key: m.Agents[j].Pane, index: j, indent: member})
				}
			}
		} else {
			rows = append(rows, treeRow{key: a.Pane, index: i, indent: indent})
			if next > i+1 {
				rows = m.appendPeers(rows, i+1, next, below, true)
			}
		}
		i = next
	}
	return rows
}

func rowIndex(rows []treeRow, id string) int {
	for i, r := range rows {
		if r.key == id {
			return i
		}
	}
	return -1
}

func (m *model) rowGroup(id string) string {
	for _, a := range m.Agents {
		if a.Pane == id || a.Fork.Group == id {
			return a.Fork.Group
		}
	}
	return ""
}

func (m *model) focusAgent(id string) {
	delete(m.folded, m.rowGroup(id))
	if i := m.Index(id); i >= 0 {
		delete(m.folded, m.Agents[i].Fork.Swarm)
	}
	m.cursor = id
}

func (m *model) toggleGroup() {
	g := m.rowGroup(m.cursor)
	if strings.HasPrefix(m.cursor, "swarm:") {
		g = m.cursor
	}
	if i := m.Index(m.cursor); i >= 0 {
		if id := m.Agents[i].Fork.Swarm; id != "" {
			g = id
		} else if !m.hasSiblings(i) {
			return
		}
	}
	if g == "" {
		return
	}
	if m.folded == nil {
		m.folded = map[string]bool{}
	}
	m.folded[g] = !m.folded[g]
	m.cursor = g
}

func (m *model) preview(delta int) error {
	// Agents can exit or start between polls. Never step onto a closed pane.
	m.sync()
	rows := m.treeRows()
	if len(rows) == 0 {
		return nil
	}
	i := rowIndex(rows, m.cursor)
	r := rows[(i+delta+len(rows))%len(rows)]
	if r.heading || r.key == m.Active {
		m.cursor = r.key
		return nil
	}
	if m.origin == "" {
		m.origin, m.beforePreview = m.Active, m.Last
	}
	if err := m.SwitchTo(r.key, false); err != nil {
		return err
	}
	m.cursor = r.key
	m.Last = m.origin
	if m.origin == r.key {
		m.Last = m.beforePreview
		m.origin = ""
	}
	return nil
}

func (m *model) renameRow(key, title string) error {
	if strings.HasPrefix(key, "group:") {
		if title == "" {
			return errors.New("choose a group name")
		}
		for i := range m.Agents {
			a := &m.Agents[i]
			if a.Fork.Group != key {
				continue
			}
			l := a.Fork
			l.Title = title
			l.Renamed = true
			if err := tmux.Run("set-option", "-p", "-t", a.Pane, "@aimux_fork", l.Encode()); err != nil {
				return err
			}
			a.Fork = l
		}
		return nil
	}
	i := m.Index(key)
	if i < 0 {
		return errors.New("agent exited")
	}
	if err := tmux.Run("set-option", "-p", "-t", key, "@aimux_label", title); err != nil {
		return err
	}
	m.Agents[i].Label = title
	return m.PublishActive()
}

func (m *model) memberName(i int) string {
	return m.Agents[i].DisplayName()
}

func (m *model) renderTree(width, count int) []string {
	rows := m.treeRows()
	start := max(0, rowIndex(rows, m.cursor)-count+1)
	var lines []string
	for _, r := range rows[start:min(len(rows), start+count)] {
		a := m.Agents[r.index]
		var line string
		if r.heading {
			marker := m.symbols("▾ ")
			if m.folded[r.key] {
				marker = m.symbols("▸ ")
				n := 0
				for _, member := range m.Agents {
					if member.Fork.Group == r.key && m.inbox[member.Pane].Unread {
						n++
					}
				}
				if n > 0 {
					marker += fmt.Sprintf(m.symbols("●%d "), n)
				}
			}
			style := heading
			if m.SidebarFocused && r.key == m.cursor {
				style = selected
			}
			var title string
			if r.key == a.Fork.Swarm {
				done, total, unread := 0, 0, 0
				for _, member := range m.Agents {
					if member.Fork.Swarm != r.key {
						continue
					}
					total++
					if member.JobState != "running" {
						done++
					}
					if m.inbox[member.Pane].Unread {
						unread++
					}
				}
				if m.folded[r.key] && unread > 0 {
					marker += fmt.Sprintf(m.symbols("●%d "), unread)
				}
				marker = r.indent + marker
				icon := m.symbols("⚡ ")
				counts := fmt.Sprintf("  %d/%d", done, total)
				room := width - 1 - ansi.StringWidth(marker+icon+counts)
				title = icon + ansi.Truncate(a.Fork.SwarmName, max(0, room), m.symbols("…")) + counts
			} else {
				title = a.Fork.GroupLabel(m.Dir)
			}
			line = m.styledLine(style, marker+title, width)
			if strings.Contains(marker, m.symbols("●")) {
				line = m.colorMarker(line, m.symbols("●"), style, m.settings().Theme.Unread)
			}
			if r.indent != "" && style != selected {
				line = strings.Replace(line, r.indent, "\033[0;2m"+r.indent+"\033[0;"+m.code(style)+"m", 1)
			}
		} else {
			line = m.agentLine(r.index, width, r.indent)
		}
		if !m.SidebarFocused && r.key == m.cursor {
			line = inactiveSelection(line, width, m.SidebarBackground)
		}
		lines = append(lines, line)
	}
	return lines
}
