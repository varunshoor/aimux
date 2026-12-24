package ui

import (
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"

	"github.com/charmbracelet/x/ansi"
)

func TestInboxEvents(t *testing.T) {
	b := inbox{}
	a := agent.Agent{Pane: "%3"}
	for i, tc := range []struct {
		status                 string
		focused, fresh, unread bool
	}{
		{"Idle", false, false, false},
		{"Active", false, false, false},
		{"Idle", false, false, false},
		{"Working", false, false, false},
		{"Active", false, false, false},
		{"Idle", false, true, true},
		{"Idle", false, false, true},
		{"Idle", true, false, false},
		{"Idle", false, false, false},
		{"Working", false, false, false},
		{"Input", false, true, true},
		{"Input", true, false, false},
		{"Input", false, false, false},
		{"Working", false, false, false},
		{"Error", false, true, true},
		{"Working", false, false, false},
		{"Idle", true, false, false},
		{"Idle", false, false, false},
	} {
		if got := b.observe(a, tc.status, tc.focused); got != tc.fresh || b[a.Pane].Unread != tc.unread {
			t.Fatalf("step %d: fresh %t, notice %+v", i, got, b[a.Pane])
		}
	}
}

func TestFastRevision(t *testing.T) {
	b := inbox{}
	a := agent.Agent{Pane: "%5", JobState: "completed", JobEvent: "1"}
	if !b.observe(a, "Idle", false) {
		t.Fatal("missed fast job")
	}
	b.observe(a, "Idle", true)
	if b.observe(a, "Idle", false) {
		t.Fatal("duplicate alert")
	}
	a.JobEvent = "2"
	if !b.observe(a, "Idle", false) {
		t.Fatal("missed fast revision")
	}
}

func TestInboxOrderAndFold(t *testing.T) {
	m := model{inbox: inbox{}, folded: map[string]bool{"group:%1": true}}
	l := agent.Lineage{Group: "group:%1", Title: "Parser"}
	m.Agents = []agent.Agent{{Pane: "%1", Fork: l}, {Pane: "%2", Fork: l}, {Pane: "%3"}}
	m.inbox["%1"] = notice{State: "Idle", Unread: true, Since: 1}
	m.inbox["%2"] = notice{State: "Input", Unread: true, Since: 3}
	m.inbox["%3"] = notice{State: "Error", Unread: true, Since: 2}
	m.inbox["%4"] = notice{State: "Error", Unread: true}
	m.pruneInbox()
	if len(m.inbox) != 3 || !strings.Contains(ansi.Strip(m.renderTree(25, 3)[0]), "●2 Parser") {
		t.Fatal("wrong folded count")
	}
	for _, want := range []string{"%3", "%2", "%1", ""} {
		if got := m.inbox.next(m.Agents); got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
		delete(m.inbox, want)
	}
}
