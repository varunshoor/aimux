package delegate

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/termtext"
)

// DeliveryMode selects the instruction sent with completed results. The zero
// value keeps delivery manual.
type DeliveryMode string

// These string values are part of saved task records. Keep UI labels separate.
const (
	Summarize DeliveryMode = "Auto-send summary"
	Continue  DeliveryMode = "Auto-send & continue"
)

// Next cycles through the three choices offered to a user.
func (d DeliveryMode) Next() DeliveryMode {
	switch d {
	case "":
		return Summarize
	case Summarize:
		return Continue
	default:
		return ""
	}
}

func (d DeliveryMode) Previous() DeliveryMode {
	switch d {
	case "":
		return Continue
	case Continue:
		return Summarize
	default:
		return ""
	}
}

// Label names the delivery choice shown in task and swarm dialogs.
func (d DeliveryMode) Label() string {
	switch d {
	case Summarize:
		return "Summarize & Wait for Approval"
	case Continue:
		return "Summarize & Continue"
	default:
		return "Manual"
	}
}

// DeliveryPlan binds one delivery decision to the original set of workers.
// A fresh ID per opt-in, shared by the original members of a swarm.
// Nothing in MCP request data or model output can enable delivery.
type DeliveryPlan struct {
	Mode  DeliveryMode
	ID    string
	Count int
}

// NewDelivery creates one receipt ID for a task or an entire swarm.
func NewDelivery(scope string, mode DeliveryMode, n int) DeliveryPlan {
	if mode != Summarize && mode != Continue {
		return DeliveryPlan{}
	}
	return DeliveryPlan{mode, scope + "/" + rand.Text(), n}
}

// Path returns the private receipt path, or an empty string for an invalid
// plan.
func (d DeliveryPlan) Path() string {
	p, err := taskPath(d.ID)
	if err != nil || d.Count < 1 || d.Count > 4 || d.Mode != Summarize && d.Mode != Continue {
		return ""
	}
	return strings.TrimSuffix(p, ".json") + ".delivery"
}

// State returns the saved outcome or an empty string while delivery is pending.
func (d DeliveryPlan) State() string {
	path := d.Path()
	if path == "" {
		return "Manual"
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil || len(data) == 0 {
		return "Check recipient"
	}
	return string(data)
}

// Reserve before touching the composer. Concurrent sidebar and parked
// watchers, or a restart after a partial paste, cannot submit twice.
func (d DeliveryPlan) Reserve(status string) error {
	if d.Path() == "" {
		return errors.New("automatic delivery unavailable")
	}
	f, err := os.OpenFile(d.Path(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(status)
	return errors.Join(err, f.Close())
}

// Label describes pending or completed delivery for the result viewer.
func (d DeliveryPlan) Label() string {
	if d.Mode == "" {
		return ""
	}
	if state := d.State(); state != "" {
		return state
	}
	return "Pending · " + d.Mode.Label() + "   Ctrl+D cancel"
}

// Batch groups a task with its original workers for a single submission.
type Batch struct {
	Task    Task
	Workers []agent.Agent
}

// PendingBatches groups successful workers by delivery ID. A group can still be
// incomplete.
func PendingBatches(agents []agent.Agent) []Batch {
	var groups []Batch
	indexes := map[string]int{}
	for _, a := range agents {
		if a.JobState != "completed" || a.Fork.TaskKey == "" || a.JobEvent == "" {
			continue
		}
		t, err := LoadTask(a.Fork.TaskKey)
		d := t.Delivery
		if err != nil || t.Status != "completed" || t.Provider != a.Provider || t.Dir != a.Fork.Dir || t.Branch != a.Fork.Branch || t.OriginPID == "" || t.Origin != a.Fork.Parent || termtext.Message(t.Result) == "" || d.State() != "" {
			continue
		}
		if d.Count > 1 && (a.Fork.Swarm == "" || t.Attempt != 1) {
			continue
		}
		i, ok := indexes[d.ID]
		if !ok {
			i = len(groups)
			indexes[d.ID] = i
			groups = append(groups, Batch{Task: t})
		}
		g := &groups[i]
		if g.Task.Delivery != d || g.Task.Origin != t.Origin || g.Task.OriginPID != t.OriginPID || g.Task.Prompt != t.Prompt || len(g.Workers) > 0 && g.Workers[0].Fork.Swarm != a.Fork.Swarm {
			continue
		}
		g.Workers = append(g.Workers, a)
	}
	return groups
}

// Source verifies that the full batch still matches the live results.
func (g Batch) Source(session string) (Result, error) {
	t := g.Task
	src := Result{Origin: t.Origin, OriginPID: t.OriginPID, Provider: t.Provider}
	if len(g.Workers) != t.Delivery.Count || len(g.Workers) == 0 {
		return src, errors.New("waiting for workers")
	}
	if len(g.Workers) == 1 {
		src.Pane = g.Workers[0].Pane
	}
	if len(g.Workers) > 1 {
		fork := g.Workers[0].Fork
		src.Provider = fork.SwarmName + " (" + fork.Mode + ")"
	}
	var parts []string
	for _, a := range g.Workers {
		live, err := LiveResult(session, a.Pane)
		current, e := LoadTask(a.Fork.TaskKey)
		if err != nil || e != nil || live.Event != a.JobEvent || live.Provider != a.Provider || current.Result != live.Text || current.Delivery != t.Delivery || current.Status != "completed" {
			return src, errors.New("Worker changed")
		}
		src.Members = append(src.Members, live)
		parts = append(parts, fmt.Sprintf("%s · %s · %s\n%s", provider.DisplayName(a.Provider), a.Fork.Branch, a.Fork.Dir, live.Text))
	}
	src.Text = strings.Join(parts, "\n\n")
	return src, nil
}

// AutomaticMessage quotes the worker output separately from the user's
// instruction.
func (t Task) AutomaticMessage(src Result) string {
	if t.Delivery.Mode == Continue {
		return src.Message("Verify the findings and summarize them for me. Then continue the following task within the existing permissions. Ask before merging or discarding worktrees. Respect all approval prompts.\n\n" + t.Prompt)
	}
	src.Text = "Task\n" + t.Prompt + "\n\n" + src.Text
	return src.Message("")
}
