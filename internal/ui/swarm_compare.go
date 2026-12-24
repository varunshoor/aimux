package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/delegate"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"
	"github.com/varunshoor/aimux/internal/worktree"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type swarmTick struct{}

func swarmPoll() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return swarmTick{} })
}

type swarmMember struct {
	agent.Agent
	result         delegate.Result
	stats, problem string
}

func (a swarmMember) duration() string {
	end := time.Now()
	if a.JobState != "running" {
		if n, err := strconv.ParseInt(a.JobEvent, 10, 64); err == nil {
			end = time.Unix(0, n)
		}
	}
	return max(time.Second, end.Sub(time.Unix(0, a.Fork.Started)).Round(time.Second)).String()
}

func changeSummary(files []worktree.Change) string {
	plus, minus, binary := 0, 0, 0
	for _, file := range files {
		var a, d int
		if _, err := fmt.Sscanf(file.Stats, "+%d  −%d", &a, &d); err != nil {
			binary++
			continue
		}
		plus += a
		minus += d
	}
	out := fmt.Sprintf("%d   +%d −%d", len(files), plus, minus)
	if binary > 0 {
		out += fmt.Sprintf("  %d binary", binary)
	}
	return out
}

// Snapshot the diff once per completion, never once per redraw. r explicitly
// reloads changes made after completion, including manual worktree edits.
func (p *swarmPage) refresh(m *model) {
	selected, event := "", ""
	cache := map[string]swarmMember{}
	if p.index < len(p.members) {
		selected, event = p.members[p.index].Pane, p.members[p.index].JobEvent
	}
	for _, a := range p.members {
		cache[a.Pane] = a
	}
	p.members = nil
	for _, a := range m.Agents {
		if a.Fork.Swarm != p.id {
			continue
		}
		if len(p.members) == 0 {
			p.plan = delegate.DeliveryPlan{}
			if a.Fork.TaskKey != "" {
				if t, e := delegate.LoadTask(a.Fork.TaskKey); e == nil && t.Delivery.Count > 1 {
					p.plan = t.Delivery
				}
			}
		}
		member := swarmMember{Agent: a, stats: m.symbols("…")}
		if old, ok := cache[a.Pane]; ok && old.JobState == a.JobState && old.JobEvent == a.JobEvent {
			member = old
			member.Agent = a
		} else if a.JobState != "running" {
			var err error
			member.result, err = delegate.WorkerResult(m.Session, a.Pane, a.JobState == "failed")
			if err != nil {
				member.problem = errorText(err)
			}
			member.stats = "unavailable"
			if r, e := worktree.Load(strings.TrimPrefix(a.Fork.Branch, "aimux/")); e == nil {
				if v, e := worktree.Changes(r); e == nil {
					member.stats = changeSummary(v.Files)
				}
			}
		}
		if a.Pane == selected {
			p.index = len(p.members)
		}
		p.members = append(p.members, member)
	}
	p.index = max(0, min(p.index, len(p.members)-1))
	if len(p.members) == 0 || p.members[p.index].Pane != selected || p.members[p.index].JobEvent != event || p.members[p.index].JobState == "running" {
		p.diff, p.offset = "", 0
	}
}

func (p *swarmPage) bundle(m *model) {
	if len(p.members) == 0 {
		p.note = "Swarm closed"
		return
	}
	first := p.members[0].Fork
	source := delegate.Result{Origin: first.Parent, Provider: first.SwarmName + " (" + first.Mode + ")"}
	var parts []string
	for _, a := range p.members {
		if a.JobState == "running" {
			p.note = "Wait for all workers to finish"
			return
		}
		if a.problem != "" {
			p.note = a.problem
			return
		}
		source.Members = append(source.Members, a.result)
		parts = append(parts, fmt.Sprintf(m.symbols("%s · %s · %s\n%s"), provider.DisplayName(a.Provider), a.Fork.Branch, a.JobState, a.result.Text))
	}
	source.Text = strings.Join(parts, "\n\n")
	m.openSend(source)
	m.send.editor.SetValue("Compare these results, flag disagreements and recommend next steps. Wait for my approval before making changes.")
}

func (p *swarmPage) compareKey(m *model, key string) tea.Cmd {
	p.note = ""
	if p.confirm {
		switch key {
		case "y":
			if err := m.Refresh(); err != nil {
				p.note = errorText(err)
				p.confirm = false
				return nil
			}
			for _, a := range m.Agents {
				if a.Fork.Swarm == p.id && a.JobState != "" {
					if err := tmux.Run("if-shell", "-Ft", a.Pane, "#{==:#{@aimux_owner},"+m.Session+"}", "kill-pane -t "+a.Pane); err != nil {
						p.note = errorText(err)
						p.confirm = false
						return nil
					}
				}
			}
			m.swarm = nil
		case "esc", "q", "n", "ctrl+c":
			p.confirm = false
		}
		return nil
	}
	if key == "ctrl+d" && p.plan.State() == "" {
		if e := p.plan.Reserve("Auto-send cancelled"); e != nil {
			p.note = e.Error()
		}
		return nil
	}
	if key == "q" || key == "ctrl+c" {
		m.swarm = nil
		return nil
	}
	if key == "esc" {
		if p.diff != "" {
			p.diff = ""
			p.offset = 0
		} else {
			m.swarm = nil
		}
		return nil
	}
	if len(p.members) == 0 {
		return nil
	}
	a := p.members[p.index]
	switch key {
	case "up", "k", "down", "j":
		step := 1
		if key == "up" || key == "k" {
			step = -1
		}
		p.index = (p.index + step + len(p.members)) % len(p.members)
		p.diff, p.offset = "", 0
	case "pgup", "pgdown", "end":
		height := max(1, m.rows-len(p.members)-7-len(m.deliveryStatus(m.contentWidth(), p.plan)))
		if key == "pgup" {
			p.offset = max(0, p.offset-max(1, height-1))
			break
		}
		last := max(0, len(p.output(m.contentWidth()))-height)
		if key == "pgdown" {
			last = min(last, p.offset+max(1, height-1))
		}
		p.offset = last
	case "home":
		p.offset = 0
	case "x":
		p.confirm = true
	case "b":
		p.bundle(m)
	case "m":
		if a.JobState == "running" {
			p.note = "Wait for this worker to finish"
			return nil
		}
		return m.loadTrees(a.Fork.Dir, true)
	case "r":
		if err := m.Refresh(); err != nil {
			p.note = errorText(err)
			return nil
		}
		p.members = nil
		p.diff = ""
		p.offset = 0
		p.refresh(m)
	case "d":
		p.offset = 0
		if p.diff != "" {
			p.diff = ""
			return nil
		}
		if a.JobState == "running" {
			p.note = "Wait for this worker to finish"
			return nil
		}
		r, err := worktree.Load(strings.TrimPrefix(a.Fork.Branch, "aimux/"))
		if err != nil {
			p.note = errorText(err)
			return nil
		}
		v, err := worktree.Changes(r)
		if err != nil {
			p.note = errorText(err)
			return nil
		}
		if len(v.Files) == 0 {
			p.note = "No changes"
			return nil
		}
		data, err := worktree.Diff(r, r.Base, v.Now.Tree, nil, false)
		if err != nil {
			p.note = errorText(err)
			return nil
		}
		if len(data) > 131072 {
			data = append(data[:131072], []byte("\nPreview truncated. Open m to review files.")...)
		}
		p.diff = termtext.Message(string(data))
	}
	return nil
}

func (p *swarmPage) compareView(d *dialogLayout) {
	width, add := d.width, d.add
	if len(p.members) == 0 {
		add(strongWarning, "Swarm closed")
		d.hint("Esc back")
		return
	}
	a := p.members[p.index]
	done := 0
	for _, j := range p.members {
		if j.JobState != "running" {
			done++
		}
	}
	add(heading, fmt.Sprintf(d.symbols("%s   ·   %s   ·   %d/%d finished"), a.Fork.SwarmName, a.Fork.Mode, done, len(p.members)))
	d.body = append(d.body, d.deliveryStatus(width, p.plan)...)
	labelWidth := max(9, min(32, width-41))
	add("2", fmt.Sprintf("%-*s  %-10s  %-7s  %s", labelWidth, "Worker", "Status", "Time", "Activity / Files   Changes"))
	for i, j := range p.members {
		name := ansi.Truncate(j.DisplayName(), labelWidth, d.symbols("…"))
		stats := d.symbols(j.stats)
		if j.JobState == "running" {
			stats = delegate.FirstActivity(j.Activity)
		}
		d.body = append(d.body, d.fieldLine(i == p.index, jobStyle(j.JobState), fmt.Sprintf("%-*s  ", labelWidth, name),
			fmt.Sprintf("%-10s", j.JobState), fmt.Sprintf("  %-7s  %s", j.duration(), stats), width))
	}
	if p.confirm {
		add(strongWarning, "Stop and dismiss all workers? Unmerged edits are kept.")
		d.hint("y confirm   Esc cancel")
		return
	}
	d.fitHint("↑↓ select   d diff   m merge   b send all   x dismiss", "↑↓ d diff m merge b send all x stop")
	d.hint("PgUp/PgDn scroll   r refresh   Esc back")
	d.warning = p.note
	section := "Result"
	if a.JobState == "running" {
		section = "Recent activity"
	}
	if p.diff != "" {
		section = "Diff"
	}
	add(heading, section+d.symbols("   ·   ")+provider.DisplayName(a.Provider)+d.symbols("   ·   ")+a.Fork.Branch)
	wrapped := p.output(width)
	count := max(1, d.room())
	start := min(p.offset, max(0, len(wrapped)-count))
	for _, line := range wrapped[start:min(start+count, len(wrapped))] {
		style := "0"
		if p.diff != "" {
			style = diffStyle(line)
		}
		add(style, line)
	}
}

func (p *swarmPage) output(width int) []string {
	a := p.members[p.index]
	text := a.result.Text
	if a.JobState == "running" {
		text = a.Activity
		if text == "" {
			text = "Working…"
		}
	} else if a.problem != "" {
		text = a.problem
	} else if text == "" {
		text = "No output"
	}
	if p.diff != "" {
		text = p.diff
	}
	return strings.Split(ansi.Hardwrap(termtext.Message(text), max(1, width-2), true), "\n")
}
