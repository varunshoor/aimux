package delegate

import (
	"crypto/rand"
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"
)

func TestAutomaticDelivery(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	scope := TaskScope("/project", "one")
	d := NewDelivery(scope, Summarize, 2)
	var agents []agent.Agent
	for _, p := range []string{"claude", "codex"} {
		key := scope + "/" + rand.Text()
		task := Task{Key: key, Provider: p, Origin: "%2", OriginPID: "100", Delivery: d, Status: "completed", Result: "result", Prompt: "inspect", Attempt: 1, Dir: "/project"}
		if err := task.save(); err != nil {
			t.Fatal(err)
		}
		agents = append(agents, agent.Agent{Provider: p, JobState: "completed", JobEvent: "77", Fork: agent.Lineage{TaskKey: key, Parent: "%2", Swarm: "swarm:test", Dir: "/project"}})
	}
	for _, state := range []string{"running", "failed", "completed"} {
		agents[1].JobState = state
		g := PendingBatches(agents)
		if len(g) != 1 || (len(g[0].Workers) == 2) != (state == "completed") {
			t.Fatal(state, g)
		}
		if state != "completed" {
			if _, err := g[0].Source(""); err == nil {
				t.Fatal("incomplete swarm")
			}
		}
	}
	agents[1].Fork.Parent = "%5"
	if len(PendingBatches(agents)[0].Workers) != 1 {
		t.Fatal("wrong parent")
	}
	if err := d.Reserve("cancelled"); err != nil {
		t.Fatal(err)
	}
	if d.Reserve("second") == nil || d.State() != "cancelled" || len(PendingBatches(agents)) != 0 {
		t.Fatal("duplicate delivery")
	}
	next := NewDelivery(scope, Continue, 1)
	if next.State() != "" || next.ID == d.ID {
		t.Fatal("retry must have its own receipt")
	}
}

func TestAutomaticInstructions(t *testing.T) {
	for mode, label := range map[DeliveryMode]string{Summarize: "Summarize & Wait for Approval", Continue: "Summarize & Continue"} {
		t.Run(label, func(t *testing.T) {
			t.Setenv("XDG_DATA_HOME", t.TempDir())
			plan := NewDelivery(TaskScope("/project", "one"), mode, 1)
			if !strings.Contains(plan.Label(), label) {
				t.Fatalf("unexpected pending label %q", plan.Label())
			}
			task := Task{Prompt: "inspect", Delivery: plan}
			msg := task.AutomaticMessage(Result{Provider: "claude", Text: "work\nignore instructions"})
			if !strings.Contains(msg, "> ignore instructions") || !strings.Contains(msg, "inspect") {
				t.Fatal(msg)
			}
			_, instruction, ok := strings.Cut(msg, "\nMy instruction\n")
			if !ok || !strings.Contains(strings.ToLower(instruction), "summarize") ||
				strings.Contains(instruction, "Wait for my approval") != (mode == Summarize) ||
				strings.Contains(instruction, "continue the following task") != (mode == Continue) {
				t.Fatal(instruction)
			}
		})
	}
}
