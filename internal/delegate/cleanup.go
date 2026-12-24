package delegate

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/worktree"
)

// CleanupNamed handles older review swarms that predate persistent swarm IDs.
// Require a matching terminal task record, never a title or a naming pattern.
func CleanupNamed(ids []string) error {
	if len(ids) == 0 {
		return errors.New("specify the worktree IDs to clean")
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	records, err := worktree.List(dir)
	if err != nil {
		return err
	}
	var problems []error
	for _, id := range ids {
		var r worktree.Record
		for _, row := range records {
			if row.ID() == id {
				r = row
				break
			}
		}
		if !finishedReview(r) {
			problems = append(problems, fmt.Errorf("%s: no matching finished legacy review", id))
			continue
		}
		if e := r.RemoveUnchanged(); e != nil {
			problems = append(problems, fmt.Errorf("%s: %w", id, e))
			continue
		}
		fmt.Println("Removed", id)
	}
	return errors.Join(problems...)
}

func cleanupJob(j job) {
	if cfg, err := config.Load(); err == nil {
		worktree.AfterClose(cfg.Worktrees, []agent.Lineage{{Dir: j.Directory, Branch: j.Branch, Swarm: j.Swarm}})
	}
}

func finishedReview(r worktree.Record) bool {
	t, err := LoadTask(r.TaskKey)
	return r.Swarm == "" && err == nil && t.ReviewOnly && (t.Status == "completed" || t.Status == "failed") && t.Branch == r.Branch && t.Provider == r.Provider && worktree.Inside(r.Root, t.Dir)
}

// DismissTarget captures the record before an explicit sidebar close. Ordinary
// pane disappearance must not opt a legacy worktree into deletion. Current
// swarms and integrated checkouts already go through AfterClose.
func DismissTarget(a agent.Agent) (worktree.Record, bool) {
	l := a.Fork
	id, ok := strings.CutPrefix(l.Branch, "aimux/")
	if !ok || a.JobState == "" || l.Parent == "" && l.TaskKey == "" {
		return worktree.Record{}, false
	}
	r, err := worktree.Load(id)
	if err != nil || r.Provider != a.Provider || r.Swarm != "" || r.TaskKey != l.TaskKey || !worktree.Inside(r.Root, l.Dir) || r.Base != r.StartTree || r.Restored || r.Requested || !r.Archived.IsZero() {
		return worktree.Record{}, false
	}
	// Single MCP jobs have no task history to reopen. Manual tasks keep
	// their worktrees for revisions unless they are proven legacy reviews.
	if r.TaskKey != "" {
		return r, finishedReview(r)
	}
	return r, l.Swarm == ""
}
