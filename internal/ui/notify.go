package ui

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"
)

// The selected pane of an unfocused terminal has not been seen. A parked
// agent is active in its own window but has no attached client there.
type audience struct {
	clients    []string
	seen       map[string]bool
	background bool
}

func clientAudience(rows, sessionID string) audience {
	a := audience{seen: map[string]bool{}, background: rows != ""}
	for line := range strings.SplitSeq(rows, "\n") {
		f := strings.SplitN(line, "\t", 4)
		if len(f) != 4 {
			continue
		}
		focused := slices.Contains(strings.Split(f[2], ","), "focused")
		if focused {
			a.background = false
		}
		if f[0] != sessionID {
			continue
		}
		a.clients = append(a.clients, f[3])
		if focused {
			a.seen[f[1]] = true
		}
	}
	return a
}

func reason(state string) string {
	switch state {
	case "Input":
		return "needs input"
	case "Error":
		return "error"
	default:
		return "finished"
	}
}

type notification struct {
	message string
	urgent  bool
}

// Keep per-worker unread states and progress. Only the last worker to
// finish generates a swarm alert, including failures in the summary.
func (m *model) notifications(seen map[string]bool) []notification {
	var alerts []notification
	type progress struct {
		name                string
		total, done, failed int
		changed, unread     bool
	}
	groups := map[string]*progress{}
	var order []*progress
	for i, a := range m.Agents {
		before := m.inbox[a.Pane]
		fresh := m.inbox.observe(a, m.observed[a.Pane].Status, seen[a.Pane])
		n := m.inbox[a.Pane]
		id := a.Fork.Swarm
		if id == "" {
			if fresh {
				alerts = append(alerts, notification{m.memberName(i) + " " + reason(n.State), n.State != "Idle"})
			}
			continue
		}
		g := groups[id]
		if g == nil {
			g = &progress{name: a.Fork.SwarmName}
			groups[id] = g
			order = append(order, g)
		}
		g.total++
		if n.State == "Idle" || n.State == "Error" {
			g.done++
			if n.State == "Error" {
				g.failed++
			}
			g.changed = g.changed || n.Event != before.Event || n.State != before.State
			g.unread = g.unread || n.Unread
		}
	}
	for _, g := range order {
		if !g.changed || !g.unread || g.done != g.total {
			continue
		}
		s := fmt.Sprintf(m.symbols("⚡ %s · %d/%d complete"), g.name, g.done, g.total)
		if g.failed > 0 {
			s += fmt.Sprintf(m.symbols(" · %d failed"), g.failed)
		}
		alerts = append(alerts, notification{s, g.failed > 0})
	}
	slices.SortStableFunc(alerts, func(a, b notification) int {
		if a.urgent == b.urgent {
			return 0
		}
		if a.urgent {
			return -1
		}
		return 1
	})
	return alerts
}

func (m *model) updateInbox() error {
	m.autoDeliver()
	m.pruneInbox()
	rows, err := tmux.Output("list-clients", "-F", "#{session_id}\t#{pane_id}\t#{client_flags}\t#{client_name}")
	if err != nil {
		return err
	}
	a := clientAudience(rows, m.Session)
	alerts := m.notifications(a.seen)
	if err = m.saveInbox(); err != nil || len(alerts) == 0 {
		return err
	}
	message := alerts[0].message
	if len(alerts) > 1 {
		message += fmt.Sprintf(" (+%d)", len(alerts)-1)
	}
	if m.settings().Notifications.Tmux {
		hint := readBindings(m.Session).hint("i")
		if hint == "" {
			hint = "sidebar i"
		}
		for _, client := range a.clients {
			_ = tmux.Run("display-message", "-c", client, "-l", "-d", "2400", m.symbols("aimux · ")+message+m.symbols(" · ")+hint)
		}
	}
	if m.settings().Notifications.Native && runtime.GOOS == "darwin" && a.background {
		project, e := tmux.Output("display-message", "-pt", m.Session+":", "#{session_name}")
		if e == nil {
			go notifyMac(project, message)
		}
	}
	return nil
}

// Arguments are data, never AppleScript source. No conversation text or
// result bodies leave the pane. Notification Center delivery is best effort.
const notificationScript = `on run argv
	display notification (item 2 of argv) with title (item 1 of argv)
end run`

func notifyMac(project, message string) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "osascript", "-", "AIMux · "+termtext.Clean(project), termtext.Clean(message))
	cmd.Stdin = strings.NewReader(notificationScript)
	_ = cmd.Run()
}
