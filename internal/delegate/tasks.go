// Package delegate manages one-shot workers and interactive session messages.
package delegate

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/store"
	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"
	"github.com/varunshoor/aimux/internal/worktree"
)

// Task stores the latest attempt of a user-initiated background task.
// One private record per manual task. The worktree retains the same key so
// a retry cannot silently attach to a different checkout with a recycled name.
type Task struct {
	Delivery                                           DeliveryPlan
	ReviewOnly                                         bool
	Origin, OriginPID                                  string
	Key, Provider, Prompt, Dir, Branch, Status, Result string
	Choice                                             provider.Choice
	Attempt                                            int
	Updated                                            time.Time
}

var taskKeyPattern = regexp.MustCompile(`^[0-9a-f]{64}/[A-Z2-7]{26}$`)

// TaskScope separates saved tasks by project directory and session name.
func TaskScope(dir, sessionName string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(dir+"\x00"+sessionName)))
}

func taskHome() string {
	return filepath.Join(store.Home("XDG_DATA_HOME", ".local/share"), "aimux", "tasks")
}

func taskPath(key string) (string, error) {
	if !taskKeyPattern.MatchString(key) || !filepath.IsAbs(taskHome()) {
		return "", errors.New("invalid task key")
	}
	return filepath.Join(taskHome(), key+".json"), nil
}

// LoadTask reads a saved task by its scoped key.
func LoadTask(key string) (Task, error) {
	var t Task
	path, err := taskPath(key)
	if err != nil {
		return t, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return t, err
	}
	if json.Unmarshal(data, &t) != nil || t.Key != key || !slices.Contains(provider.Names, t.Provider) || !filepath.IsAbs(t.Dir) {
		return Task{}, errors.New("invalid task record")
	}
	return t, nil
}

func (t Task) save() error {
	path, err := taskPath(t.Key)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return store.WriteJSON(path, t)
}

func (t Task) finish(status, result string) error {
	current, err := LoadTask(t.Key)
	if err != nil {
		return err
	}
	if current.Attempt != t.Attempt || current.Status != "running" {
		return errors.New("Task attempt changed")
	}
	t.Status, t.Result, t.Updated = status, result, time.Now()
	return t.save()
}

// ListTasks reads the history for one project and session.
func ListTasks(scope string) ([]Task, error) {
	entries, err := os.ReadDir(filepath.Join(taskHome(), scope))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var tasks []Task
	for _, entry := range entries {
		if id, ok := strings.CutSuffix(entry.Name(), ".json"); ok {
			if t, err := LoadTask(scope + "/" + id); err == nil {
				tasks = append(tasks, t)
			}
		}
	}
	slices.SortFunc(tasks, func(a, b Task) int { return b.Updated.Compare(a.Updated) })
	return tasks, nil
}

// Checkout verifies that the original task still owns the worktree.
func (t Task) Checkout() (worktree.Record, error) {
	r, err := worktree.Load(strings.TrimPrefix(t.Branch, "aimux/"))
	if err != nil || t.Branch != r.Branch || t.Key != r.TaskKey || !worktree.Inside(r.Root, t.Dir) {
		return worktree.Record{}, errors.New("original worktree unavailable")
	}
	if !r.Archived.IsZero() {
		return worktree.Record{}, errors.New("archived · restore with w first")
	}
	return r, r.Validate()
}

// TaskPanes identifies live task panes owned by the session.
// Include parked workers. The sidebar ID can change when a parked project reopens.
func TaskPanes(session string) (map[string]string, error) {
	rows, err := tmux.Output("list-panes", "-a", "-f", "#{==:#{@aimux_owner},"+session+"}", "-F", "#{pane_id} #{@aimux_fork}")
	if err != nil {
		return nil, err
	}
	panes := map[string]string{}
	for line := range strings.SplitSeq(rows, "\n") {
		pane, s, _ := strings.Cut(line, " ")
		if key := agent.DecodeLineage(s).TaskKey; key != "" {
			panes[key] = pane
		}
	}
	return panes, nil
}

// LinkTaskGroups reconnects worker rows to their interactive parents.
// Attach manual workers on first sight, including panes created before
// grouping was supported. Keep @aimux_job owned by the sidebar so sharing
// a group never gives an MCP client access to the user's private task.
func LinkTaskGroups(agents []agent.Agent) {
	for i := range agents {
		child := &agents[i]
		if child.Fork.TaskKey == "" || child.Fork.Group != "" {
			continue
		}
		t, err := LoadTask(child.Fork.TaskKey)
		if err != nil || t.OriginPID == "" {
			continue
		}
		for j := range agents {
			parent := &agents[j]
			if parent.Pane != t.Origin || parent.PID != t.OriginPID || parent.JobState != "" {
				continue
			}
			group := parent.Fork
			if group.Group == "" {
				group.Group = "group:" + parent.Pane
				group.Title = parent.Label
				group.Renamed = parent.Label != ""
				if group.Title == "" {
					group.Title = parent.SavedTitle
				}
				if group.Title == "" {
					screen, _ := tmux.Output("capture-pane", "-pJ", "-t", parent.Pane)
					group.Title = termtext.PromptTitle(screen)
				}
				if group.Title == "" {
					group.Title = "Conversation"
				}
				if tmux.Run("set-option", "-pt", parent.Pane, "@aimux_fork", group.Encode()) != nil {
					break
				}
				parent.Fork = group
			}
			child.Fork.Parent = parent.Pane
			child.Fork.Group, child.Fork.Title, child.Fork.Renamed = group.Group, group.Title, group.Renamed
			_ = tmux.Run("set-option", "-pt", child.Pane, "@aimux_fork", child.Fork.Encode())
			break
		}
	}
}

// RunTask starts a new attempt in a shared or isolated checkout.
func (c Caller) RunTask(scope string, t Task, shared bool) error {
	if !slices.Contains(provider.Names, t.Provider) || strings.TrimSpace(t.Prompt) == "" || len(t.Prompt) > 4096 || strings.ContainsRune(t.Prompt, 0) {
		return errors.New("enter a task of 1–4096 bytes")
	}
	if _, err := exec.LookPath(t.Provider); err != nil {
		return err
	}
	if _, err := t.Choice.Flags(t.Provider, nil); err != nil {
		return err
	}
	if t.Key != "" {
		if !strings.HasPrefix(t.Key, scope+"/") {
			return errors.New("Task belongs to another project")
		}
		previous, err := LoadTask(t.Key)
		if err != nil {
			return err
		}
		if previous.Attempt != t.Attempt {
			return errors.New("Task changed · refresh first")
		}
		previous.Prompt = t.Prompt
		previous.Delivery = t.Delivery
		if previous.Branch == "" {
			return c.dispatchTask(previous)
		}
		r, err := previous.Checkout()
		if err != nil {
			return err
		}
		return worktree.WithLock(r, func(worktree.Record) error { return c.dispatchTask(previous) })
	}
	t.Key = scope + "/" + rand.Text()
	t.Dir = c.dir
	if shared {
		return c.dispatchTask(t)
	}
	w, err := worktree.Fork(c.dir, t.Provider, t.Choice)
	if err != nil {
		return errors.New(strings.Replace(err.Error(), "Space selects the current directory.", "Ctrl+W selects the shared checkout.", 1))
	}
	t.Dir, t.Branch = w.Dir, w.Branch
	r, err := worktree.Load(filepath.Base(w.Root))
	if err == nil {
		r.TaskKey, r.Provider, r.Title = t.Key, t.Provider, termtext.Title(t.Prompt)
		err = r.Save()
	}
	if err == nil {
		err = c.dispatchTask(t)
	}
	if err != nil {
		return errors.Join(err, w.Rollback())
	}
	return nil
}

func (c Caller) dispatchTask(t Task) error {
	owner, err := tmux.Output("display-message", "-pt", c.pane, "#{session_id} #{@aimux_sidebar}")
	if err != nil || owner != c.session+" "+c.pane {
		return errors.New("sidebar unavailable")
	}
	panes, err := TaskPanes(c.session)
	if err != nil {
		return err
	}
	id := panes[t.Key]
	var old Task
	if t.Attempt > 0 {
		old, err = LoadTask(t.Key)
		if err != nil || old.Attempt != t.Attempt {
			return errors.New("Task has changed")
		}
		if id != "" {
			ready, err := tmux.Output("display-message", "-pt", id, "#{@aimux_job_state} #{@aimux_can_revise} #{pane_in_mode}")
			if err != nil || ready != "completed 1 0" && ready != "failed 1 0" {
				return errors.New("wait for the worker to finish")
			}
		}
	}
	t.Attempt++
	t.Status, t.Result, t.Updated = "running", "", time.Now()
	if err = t.save(); err != nil {
		return err
	}
	if id != "" {
		err = queueRevision(id, t.Prompt, nil)
	} else {
		child := agent.Lineage{Dir: t.Dir, Branch: t.Branch, TaskKey: t.Key, Name: strings.TrimPrefix(t.Branch, "aimux/")}
		spec := Worker{Provider: t.Provider, Model: t.Choice.ID, Effort: t.Choice.Effort}
		_, err = c.launchWorker(context.Background(), child, taskRequest{Worker: spec, Task: t.Prompt}, agent.Lineage{}, false)
	}
	if err != nil {
		if old.Key != "" {
			return errors.Join(err, old.save())
		}
		path, _ := taskPath(t.Key)
		return errors.Join(err, os.Remove(path))
	}
	return nil
}

func queueRevision(id, task string, override *provider.Choice) error {
	var args []string
	if override != nil {
		args = append(args, "set-option", "-pt", id, "@aimux_model", override.ID, ";",
			"set-option", "-pt", id, "@aimux_effort", override.Effort, ";")
	}
	args = append(args, "set-option", "-pu", "-t", id, "@aimux_retry_task",
		";", "set-option", "-pu", "-t", id, "@aimux_job_event",
		";", "set-option", "-pu", "-t", id, "@aimux_progress", ";", "set-option", "-pt", id, "@aimux_task", base64.RawURLEncoding.EncodeToString([]byte(task)),
		";", "set-option", "-pt", id, "@aimux_job_state", "running",
		";", "send-keys", "-t", id, "Enter")
	return tmux.Run(args...)
}
