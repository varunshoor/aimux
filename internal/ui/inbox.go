package ui

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/session"
	"github.com/varunshoor/aimux/internal/tmux"
)

// Store only the last meaningful state per pane. Acknowledgments must
// survive reloads and parking without persisting prompts or terminal text.
type notice struct {
	State, Event string
	Unread       bool
	Since        int64
}

type inbox map[string]notice

func (b inbox) observe(a agent.Agent, status string, focused bool) bool {
	n := b[a.Pane]
	fresh := false
	switch status {
	case "Working", "Input", "Error", "Idle":
		if status != n.State || a.JobEvent != n.Event {
			fresh = status == "Input" || status == "Error" ||
				status == "Idle" && (n.State == "Working" || a.JobState == "completed")
			n = notice{State: status, Event: a.JobEvent, Unread: fresh}
			if fresh {
				n.Since = time.Now().UnixNano()
			}
		}
		// Transient output between Working and Idle is common. Activity
		// alone, such as resizing the terminal, is not a completed turn.
	}
	if focused {
		n.Unread = false
	}
	b[a.Pane] = n
	return fresh && n.Unread
}

func (b inbox) next(agents []agent.Agent) string {
	best := ""
	for _, a := range agents {
		n := b[a.Pane]
		if !n.Unread {
			continue
		}
		old := b[best]
		// Surface blockers before finished work, oldest first within each class.
		if best == "" || old.State == "Idle" && n.State != "Idle" ||
			(old.State == "Idle") == (n.State == "Idle") && n.Since < old.Since {
			best = a.Pane
		}
	}
	return best
}

func (m *model) loadInbox() {
	encoded, _ := tmux.Output("show-options", "-qv", "-t", m.Session, "@aimux_inbox")
	raw, _ := base64.RawURLEncoding.DecodeString(encoded)
	if json.Unmarshal(raw, &m.inbox) != nil || m.inbox == nil {
		m.inbox = inbox{}
	}
}

func (m *model) pruneInbox() {
	for id := range m.inbox {
		if m.Index(id) < 0 {
			delete(m.inbox, id)
		}
	}
}

const badge = "AI #{@aimux_pending} · "

// Add a session-local prefix only while needed. Leave Powerline and any
// existing local overrides intact, restoring inheritance on the last read.
func (m *model) saveInbox() error {
	raw, err := json.Marshal(m.inbox)
	if err != nil {
		return err
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	if encoded == m.savedInbox {
		return nil
	}
	working, attention, completed := m.inbox.counts()
	count := attention + completed
	sid := m.Session
	args := []string{"set-option", "-t", sid, "@aimux_inbox", encoded, ";", "set-option", "-t", sid, "@aimux_pending", strconv.Itoa(count),
		";", "set-option", "-t", sid, "@aimux_counts", fmt.Sprintf("%d:%d:%d", working, attention, completed)}
	right, err := tmux.Output("show-options", "-Aqv", "-t", sid, "status-right")
	if err != nil {
		return err
	}
	original, installed := strings.CutPrefix(right, badge)
	if !installed {
		original, installed = strings.CutPrefix(right, asciiSymbols.Replace(badge))
	}
	fallback := count > 0 && !strings.Contains(original, "AIMUX_COUNTS=")
	if fallback && !installed {
		local, err := tmux.Output("show-options", "-q", "-t", sid, "status-right")
		if err != nil {
			return err
		}
		args = append(args, ";", "set-option", "-t", sid, "@aimux_inherit", strconv.FormatBool(local == ""),
			";", "set-option", "-t", sid, "status-right", m.symbols(badge)+right)
	} else if !fallback && installed {
		inherit, _ := tmux.Output("show-options", "-qv", "-t", sid, "@aimux_inherit")
		if inherit == "true" {
			args = append(args, ";", "set-option", "-ut", sid, "status-right")
		} else {
			args = append(args, ";", "set-option", "-t", sid, "status-right", original)
		}
		args = append(args, ";", "set-option", "-ut", sid, "@aimux_inherit")
	}
	if err = tmux.Run(args...); err == nil {
		m.savedInbox = encoded
	}
	return err
}

func (b inbox) counts() (working, attention, completed int) {
	for _, n := range b {
		switch {
		case n.State == "Working":
			working++
		case n.Unread && n.State == "Idle":
			completed++
		case n.Unread:
			attention++
		}
	}
	return
}

func (m *model) markRead(id string) {
	if n := m.inbox[id]; n.Unread {
		n.Unread = false
		m.inbox[id] = n
		m.report(m.saveInbox())
	}
}

func (m *model) jumpInbox() { m.jumpToNotice("") }

func (m *model) jumpToNotice(id string) {
	if err := m.Refresh(); err != nil {
		m.report(err)
		return
	}
	m.pruneInbox()
	if id == "" {
		id = m.inbox.next(m.Agents)
	} else if !m.inbox[id].Unread || m.Index(id) < 0 {
		m.noteStyle, m.note = "0", "That notification has cleared"
		return
	}
	if id == "" {
		m.noteStyle, m.note = success, "AIMux inbox clear"
		m.report(m.saveInbox())
		return
	}
	if err := m.Focus(id); err != nil {
		m.report(err)
		return
	}
	if err := tmux.Run("select-window", "-t", m.Session+":"+m.Window); err != nil {
		m.report(err)
		return
	}
	m.focusAgent(id)
	m.origin, m.note = "", ""
	m.markRead(id)
}

// q closes the sidebar. Run the same observation loop without a UI
// until the project reopens, its last agent exits or the session dies.
// The original sidebar pane ID uniquely identifies this parking cycle.
func watchParked(cfg config.Config, sid, token string) error {
	current := func() bool {
		owner, err := tmux.Output("show-options", "-qv", "-t", sid, "@aimux_watch")
		return err == nil && owner == token
	}
	if !tmux.PaneID.MatchString(token) || !current() {
		return nil
	}
	dir, err := tmux.Output("show-options", "-qv", "-t", sid, "@aimux_dir")
	if err != nil {
		return err
	}
	m := newModel(cfg, session.Desk{Session: sid, Dir: dir})
	m.loadInbox()
	for current() {
		if err = m.Refresh(); err != nil {
			return err
		}
		m.observed = agent.InspectAll(m.Agents, m.Dir, m.observed)
		if !current() {
			return nil
		}
		if err = m.updateInbox(); err != nil {
			return err
		}
		if len(m.Agents) == 0 {
			return nil
		}
		time.Sleep(agent.PollInterval)
	}
	return nil
}
