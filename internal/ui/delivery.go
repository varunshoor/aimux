package ui

import (
	"os"
	"strings"

	"github.com/varunshoor/aimux/internal/delegate"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/x/ansi"
)

// Run from the existing session observer, even while parked. Require two
// clean polls and submit at most one turn per pass. Never guess a new target.
func (m *model) autoDeliver() {
	if m.busy || m.modal || m.pendingClose != nil {
		return
	}
	ready := map[string]bool{}
	defer func() { m.readyDeliveries = ready }()
	for _, g := range delegate.PendingBatches(m.Agents) {
		t := g.Task
		i := m.Index(t.Origin)
		if len(g.Workers) != t.Delivery.Count || i < 0 || m.observed[t.Origin].Status != "Idle" {
			continue
		}
		target := m.Agents[i]
		if target.PID != t.OriginPID || target.JobState != "" || target.Fork.TaskKey != "" || delegate.ReadyRecipient(m.Session, m.Dir, target) != nil {
			continue
		}
		if !m.readyDeliveries[t.Delivery.ID] {
			ready[t.Delivery.ID] = true
			continue
		}
		src, err := g.Source(m.Session)
		if err != nil {
			continue
		}
		_, err = delegate.SendChecked(m.Session, m.Dir, src, target, t.AutomaticMessage(src), func() error {
			return t.Delivery.Reserve("Check recipient before sending again")
		})
		if err == nil {
			_ = os.WriteFile(t.Delivery.Path(), []byte("Sent to "+target.DisplayName()), 0600)
			for _, s := range src.Members {
				s.Dismiss(m.Session)
			}
			if m.Sidebar != "" {
				m.sync()
			} else {
				previous := m.Agents
				if m.Refresh() == nil {
					m.cleanupClosed(previous)
				}
			}
		}
		clear(ready)
		return
	}
	messages, err := delegate.PendingMessages(m.Session, m.Agents)
	if err != nil {
		m.report(err)
		return
	}
	for _, d := range messages {
		if m.observed[d.Target.Pane].Status != "Idle" || delegate.ReadyRecipient(m.Session, m.Dir, d.Target) != nil {
			continue
		}
		if !m.readyDeliveries[d.ID()] {
			ready[d.ID()] = true
			continue
		}
		m.report(d.Submit(m.Session, m.Dir))
		clear(ready)
		return
	}
}

// Leave Up to the editor until the cursor is on its first visual line.
func upToDelivery(editor *textarea.Model) bool {
	return editor.Line() == 0 && editor.LineInfo().RowOffset == 0
}

func deliveryKey(mode delegate.DeliveryMode, key string, focused bool) delegate.DeliveryMode {
	if key == "ctrl+d" {
		return mode.Next()
	}
	if focused {
		switch key {
		case "left", "h":
			return mode.Previous()
		case "right", "l", " ":
			return mode.Next()
		}
	}
	return mode
}

// Leave the same space for the category in the Mode and Delivery rows.
func settingValueColumn(width int) int {
	if width < 48 {
		return 9
	}
	return 11
}

// Keep the header separate so short dialogs can hide the explanation
// without losing a wrapped option or its shortcut.
func (m *model) deliveryHint(mode delegate.DeliveryMode, pane string, focused bool) (header, detail []string) {
	name := "The starting agent"
	if i := m.Index(pane); i >= 0 {
		name = ansi.Truncate(m.Agents[i].DisplayName(), 22, m.symbols("…"))
	}
	var description string
	style, descriptionStyle := "1", "0"
	switch mode {
	case delegate.Summarize:
		style = strongWarning
		description = name + " receives the results and waits for your approval before editing."
	case delegate.Continue:
		style = strongActivity
		description = name + " receives the results and continues the task with its current permissions."
	default:
		descriptionStyle = keyHints
		description = "Nothing is sent automatically. Select the finished worker in the sidebar and press b to choose which agent gets the result."
		if m.swarm != nil {
			description = "Nothing is sent automatically. Select the finished swarm in the sidebar and press b to choose which agent gets the results."
		}
	}
	width := m.contentWidth()
	space := max(1, width-1)
	col := settingValueColumn(width)
	prefix := "Delivery" + strings.Repeat(" ", col-len("Delivery"))
	suffix := ""
	if width >= 50 {
		prefix, suffix = m.symbols("Delivery ‹ "), m.symbols(" ›")
	}
	// Size for the longest option so the shortcut stays put while cycling.
	key := "Ctrl+D change"
	if col+len(delegate.Summarize.Label())+ansi.StringWidth(suffix)+3+len(key) > space {
		key = "Ctrl+D"
	}
	hint := m.styledLine(keyHints, key, width)
	labelWidth := max(1, space-col-ansi.StringWidth(hint))
	label := strings.Split(ansi.Wrap(mode.Label()+suffix, labelWidth, ""), "\n")
	gap := max(0, labelWidth-ansi.StringWidth(label[0]))
	if focused {
		header = append(header, m.fieldLine(true, style, prefix, label[0], strings.Repeat(" ", gap+1)+key, width))
		style = selected
	} else {
		row := m.fieldLine(false, style, prefix, label[0], "", width)
		header = append(header, ansi.Truncate(row+strings.Repeat(" ", gap)+hint, width, ""))
	}
	indent := strings.Repeat(" ", col)
	for _, line := range label[1:] {
		header = append(header, m.styledLine(style, indent+line, width))
	}
	if space < 50 {
		indent = ""
	}
	for _, line := range strings.Split(ansi.Wrap(description, space-len(indent), ""), "\n") {
		detail = append(detail, m.styledLine(descriptionStyle, indent+line, width))
	}
	return header, detail
}

// Keep the cancellation shortcut visible even when the full mode label wraps.
func (a appearance) deliveryStatus(width int, plan delegate.DeliveryPlan) []string {
	label := plan.Label()
	if label == "" {
		return nil
	}
	style := warning
	switch {
	case strings.HasPrefix(label, "Sent to "):
		style = success
	case strings.HasPrefix(label, "Pending"):
		style = activity
	}
	lines := strings.Split(ansi.Wrap(label, max(1, width-1), ""), "\n")
	for i, line := range lines {
		lines[i] = a.styledLine(style, line, width)
	}
	return lines
}
