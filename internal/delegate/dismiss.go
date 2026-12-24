package delegate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/tmux"
	"github.com/varunshoor/aimux/internal/worktree"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type dismissal struct {
	Dismissed []string `json:"dismissed"`
	Removed   []string `json:"removed_worktrees,omitempty"`
	Kept      []string `json:"kept_worktrees,omitempty"`
}

func (c Caller) dismissTools(s *mcp.Server, mu *sync.Mutex) {
	for name, description := range map[string]string{
		"agent_dismiss": "Close one finished MCP worker by job id after reading agent_result and using its findings.",
		"swarm_dismiss": "Close a finished MCP swarm by swarm id after reading swarm_results and using its findings. All members must be finished and read.",
	} {
		mcp.AddTool(s, &mcp.Tool{Name: name, Description: description + " Frees job slots and drops the live results. Cleanup removes only unchanged worktrees when enabled. Keep open for pending retries, edits under review or user requests."}, func(ctx context.Context, _ *mcp.CallToolRequest, in jobRef) (*mcp.CallToolResult, dismissal, error) {
			mu.Lock()
			defer mu.Unlock()
			out, err := c.dismiss(ctx, name, in.ID)
			return nil, out, err
		})
	}
}

// Dismissal acknowledges a review. Merely reading a result must not close
// anything: a caller may still need to retry, inspect a diff or ask a follow-up.
func (c Caller) dismiss(ctx context.Context, name, id string) (out dismissal, err error) {
	var jobs []job
	if name == "swarm_dismiss" {
		run, err := c.swarmControl("swarm_status", id)
		if err != nil {
			return out, err
		}
		jobs = run.Jobs
	} else {
		j, err := c.lookup(id)
		if err != nil {
			return out, err
		}
		jobs = []job{j}
	}
	cfg, err := config.Load()
	if err != nil {
		return out, err
	}
	// Preflight the entire group before closing even the first pane.
	records := make([]worktree.Record, len(jobs))
	for i, j := range jobs {
		if j.Status != "completed" && j.Status != "failed" {
			return out, fmt.Errorf("worker %s is still running. Wait for it to finish", j.ID)
		}
		read, err := tmux.Output("show-options", "-pqv", "-t", j.ID, "@aimux_mcp_read")
		if err != nil || j.event == "" || read != j.event {
			return out, fmt.Errorf("read the latest result for %s with agent_result or swarm_results before dismissal", j.ID)
		}
		r, err := c.jobCheckout(j)
		if err != nil {
			return out, err
		}
		records[i] = r
	}
	if err = ctx.Err(); err != nil {
		return out, err
	}
	for i, j := range jobs {
		// Dismiss checks the exact terminal state and completion event inside
		// tmux. A new attempt can never be killed by an old acknowledgment.
		result := Result{Pane: j.ID, Event: j.event, Failed: j.Status == "failed"}
		if !result.Dismiss(c.session) {
			return out, errors.New("worker changed during dismissal. Check agent_list for remaining jobs")
		}
		out.Dismissed = append(out.Dismissed, j.ID)
		r := records[i]
		if cfg.Worktrees.AutoCleanup {
			// The sidebar may already have reconciled a closed swarm pane.
			if err := r.RemoveUnchanged(); err == nil || missingCheckout(r.Root) {
				out.Removed = append(out.Removed, r.Root)
				continue
			}
		}
		out.Kept = append(out.Kept, r.Root)
	}
	return out, nil
}

func missingCheckout(path string) bool {
	_, err := os.Lstat(path)
	return os.IsNotExist(err)
}
