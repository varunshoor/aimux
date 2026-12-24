package ui

import (
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/session"

	"github.com/charmbracelet/x/ansi"
)

func TestExistingConversationGroupLabel(t *testing.T) {
	l := agent.Lineage{Group: "group:%1", Title: "so that everything is idiomatic"}
	m := model{cursor: l.Group, folded: map[string]bool{}}
	m.Agents = []agent.Agent{
		{Pane: "%1", Provider: "codex", Fork: l},
		{Pane: "%2", Provider: "claude", Fork: l},
	}
	for _, folded := range []bool{false, true} {
		m.folded[l.Group] = folded
		if line := ansi.Strip(m.renderTree(28, 6)[0]); !strings.HasSuffix(strings.TrimSpace(line), " idiomatic") {
			t.Fatal(line)
		}
	}
	m.openDetails()
	if got := m.details.rows[1].text; got != l.Title {
		t.Fatalf("lost the original title in details: %q", got)
	}
	m.Agents = m.Agents[:1]
	if got := m.agentTitle(0); got != "idiomatic" {
		t.Fatalf("single remaining agent lost its label: %q", got)
	}
	m.Agents[0].Fork.Renamed = true
	if got := m.agentTitle(0); got != l.Title {
		t.Fatalf("manual group name changed: %q", got)
	}
}

func TestAgentNumbering(t *testing.T) {
	m := model{Desk: session.Desk{Dir: "/dev/dotfiles"}, observed: agent.Observations{"%1": {Title: "dotfiles-85"}}}
	m.Agents = []agent.Agent{{Pane: "%1", Provider: "claude", Number: 1}, {Pane: "%2", Provider: "claude", Number: 2, Label: "review"}, {Pane: "%3", Provider: "codex", Number: 1}}
	if m.agentTitle(0) != "claude-1" || m.agentTitle(1) != "review" || agent.NextNumber(m.Agents, "claude") != 3 || agent.NextNumber(m.Agents, "codex") != 2 {
		t.Fatal(m.Agents)
	}
	m.Agents = m.Agents[1:]
	m.Agents[0].Label = ""
	m.Agents[0].Fork.Title = "dotfiles-52"
	if m.agentTitle(0) != "claude-2" || agent.NextNumber(m.Agents, "claude") != 1 {
		t.Fatal(m.Agents)
	}
}
