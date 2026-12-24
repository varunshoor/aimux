package ui

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"

	"github.com/charmbracelet/x/ansi"
)

func TestNotificationAudience(t *testing.T) {
	const off = "$1\t%1\tattached,UTF-8\t/dev/ttys001"
	const on = "$1\t%2\tattached,focused,UTF-8\t/dev/ttys002"
	for _, tc := range []struct {
		rows             string
		count            int
		background, seen bool
	}{
		{"", 0, false, false},
		{off, 1, true, false},
		{off + "\n" + on, 2, false, true},
		{off + "\n" + strings.Replace(on, "$1", "$2", 1), 1, false, false},
	} {
		a := clientAudience(tc.rows, "$1")
		if len(a.clients) != tc.count || a.background != tc.background || a.seen["%2"] != tc.seen || a.seen["%1"] {
			t.Fatalf("%+v", a)
		}
	}
}

func TestSwarmNotificationCounts(t *testing.T) {
	l := agent.Lineage{Swarm: "swarm:abc", SwarmName: "swarm-2"}
	m := model{inbox: inbox{}, observed: agent.Observations{"%1": {Status: "Idle"}, "%2": {Status: "Working"}, "%3": {Status: "Working"}}}
	m.Agents = []agent.Agent{
		{Pane: "%1", Fork: l, JobState: "completed", JobEvent: "first"},
		{Pane: "%2", Fork: l, JobState: "running"},
		{Pane: "%3", Provider: "codex"},
	}
	check := func(work, attention, done int) {
		t.Helper()
		w, a, d := m.inbox.counts()
		if w != work || a != attention || d != done {
			t.Fatalf("got %d/%d/%d", w, a, d)
		}
	}
	if got := m.notifications(nil); len(got) != 0 {
		t.Fatal(got)
	}
	check(2, 0, 1)
	m.Agents[1].JobState, m.Agents[1].JobEvent = "failed", "second"
	m.observed["%2"] = agent.Observation{Status: "Error"}
	got := m.notifications(nil)
	if len(got) != 1 || got[0].message != "⚡ swarm-2 · 2/2 complete · 1 failed" || !got[0].urgent {
		t.Fatal(got)
	}
	check(1, 1, 1)
	if got = m.notifications(nil); len(got) > 0 {
		t.Fatal("repeated summary", got)
	}
	m.notifications(map[string]bool{"%1": true, "%2": true})
	check(1, 0, 0)
	m.Agents[1].JobState, m.Agents[1].JobEvent = "completed", "retry"
	m.observed["%2"] = agent.Observation{Status: "Idle"}
	m.observed["%3"] = agent.Observation{Status: "Input"}
	got = m.notifications(nil)
	if len(got) != 2 || got[0].message != "codex-1 needs input" || got[1].message != "⚡ swarm-2 · 2/2 complete" {
		t.Fatal(got)
	}
	check(0, 1, 1)
}

func TestAllProjectsInbox(t *testing.T) {
	encode := func(b inbox) string {
		raw, _ := json.Marshal(b)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	a := encode(inbox{"%3": {State: "Idle", Unread: true, Since: 1}, "%4": {State: "Error", Unread: true, Since: 2}, "%6": {State: "Error", Unread: true, Since: 3}})
	b := encode(inbox{"%1": {State: "Input", Unread: true, Since: 10}, "%2": {State: "Idle"}})
	child := agent.Lineage{SwarmName: "swarm-3", Name: "opus-high-1"}
	rows := inboxEntries("$1\t"+a+"\tproject one\n$2\t"+b+"\tapp/web",
		"$1\t%3\tclaude\t\t"+child.Encode()+"\t0\t\n$2\t%1\tcodex\t2\t\t0\t\n$2\t%2\tcodex\t3\t\t0\t\n$1\t%4\tagy\t1\t\t1\tdead\n$2\t%6\tcodex\t1\t\t0\tother")
	if len(rows) != 2 || rows[0].pane != "%1" || rows[0].project != "app/web" || rows[0].name != "codex-2" || rows[1].name != "swarm-3 / opus-high-1" {
		t.Fatal(rows)
	}
	p := globalInbox{rows: rows, height: 8, cols: 42}
	for _, line := range strings.Split(p.View(), "\n") {
		if ansi.StringWidth(line) > 42 {
			t.Fatal(line)
		}
	}
}
