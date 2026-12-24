package worktree

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/tmux"
)

// Usage counts allocated bytes without following symlinks.
func Usage(root string) (int64, error) {
	var bytes int64
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if stat, ok := info.Sys().(*syscall.Stat_t); ok {
			bytes += stat.Blocks * 512
		} else {
			bytes += info.Size()
		}
		return nil
	})
	return bytes, err
}

// A recovery copy can be edited outside Git. Only expire copies that still
// match the exact files and modes checked before a safe archive.
func digest(root string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(h, "%q %d %d\n", name, info.Mode(), info.Size())
		if d.Name() == ".git" && (name != ".git" || !info.Mode().IsRegular()) {
			return errors.New("nested repository")
		}
		switch {
		case info.IsDir():
			return nil
		case info.Mode()&os.ModeSymlink != 0:
			target, e := os.Readlink(path)
			if e != nil {
				return e
			}
			_, _ = fmt.Fprintf(h, "%q\n", target)
		case info.Mode().IsRegular():
			f, e := os.Open(path)
			if e != nil {
				return e
			}
			n, e := io.Copy(h, f)
			closeErr := f.Close()
			if e != nil || closeErr != nil || n != info.Size() {
				return errors.New("file changed while checking worktree")
			}
		default:
			return errors.New("special file in worktree")
		}
		return nil
	})
	return fmt.Sprintf("%x", h.Sum(nil)), err
}

func (r Record) checkServer() error {
	socket, err := tmux.Output("display-message", "-p", "#{socket_path}")
	if err != nil {
		return err
	}
	if socket == "" || r.Socket != "" && socket != r.Socket {
		return errors.New("different tmux server")
	}
	return nil
}

func (r Record) verifyArchive(project string) error {
	if r.ArchiveDigest == "" || r.Requested {
		return errors.New("manual archive requires explicit purge")
	}
	if err := r.checkServer(); err != nil {
		return err
	}
	if err := r.noChildren(project); err != nil {
		return err
	}
	if s, err := digest(r.Backup()); err != nil || s != r.ArchiveDigest {
		return errors.New("recovery files changed")
	}
	v := Review{Record: r, Now: snapshot{Head: r.SavedHead, Index: r.SavedIndex, Tree: r.Base}}
	if r.SavedIndex != r.StartIndex && r.SavedIndex != r.Base {
		return errors.New("independent staged changes")
	}
	return v.safe()
}

func (r Record) noChildren(project string) error {
	rows, err := dependentRecords(project, r.Root)
	if err != nil {
		return err
	}
	if len(rows) > 0 {
		return errors.New("another checkout depends on this one")
	}
	return nil
}

// InteractiveCleanup captures the checkout at the time of an explicit close.
// Shared forks and handoffs may inherit Branch, but only the agent that
// created a checkout gets its generated Name.
func InteractiveCleanup(session string, a agent.Agent) (Review, bool) {
	l := a.Fork
	if a.JobState != "" || l.TaskKey != "" || l.Swarm != "" || l.Handoff || l.Name == "" || l.Branch != "aimux/"+l.Name || !tmux.PaneID.MatchString(a.Pane) || a.PID == "" {
		return Review{}, false
	}
	r, err := Load(l.Name)
	if err != nil || r.Swarm != "" || r.TaskKey != "" || r.Provider != a.Provider || !Inside(r.Root, l.Dir) ||
		r.Owner != session || r.Socket == "" || r.Server == "" {
		return Review{}, false
	}
	server, err := tmux.Output("display-message", "-p", "#{pid}")
	if err != nil || r.Server != server {
		return Review{}, false
	}
	v, err := r.closeReview(a.Pane)
	if err != nil || r.archiveReady() != nil || r.checkParent() != nil {
		return Review{}, false
	}
	if v.UnchangedSinceLaunch() && r.checkExtraFiles() != nil {
		return Review{}, false
	}
	return v, true
}

func (r Record) closeReview(exceptPane string) (Review, error) {
	if err := r.checkServer(); err != nil {
		return Review{}, err
	}
	if r.Requested || r.Restored || r.Base != r.StartTree || !r.Archived.IsZero() {
		return Review{}, errors.New("protected worktree")
	}
	paths, err := panePathsExcept(exceptPane)
	if err != nil {
		return Review{}, err
	}
	if Occupied(r.Root, paths) {
		return Review{}, errors.New("worktree still in use")
	}
	if err := r.noChildren(r.Source); err != nil {
		return Review{}, err
	}
	return Changes(r)
}

// UnchangedSinceLaunch includes staged changes and commits even when
// working files still match the inherited snapshot.
func (v Review) UnchangedSinceLaunch() bool {
	r := v.Record
	return v.Now == (snapshot{Head: r.StartHead, Index: r.StartIndex, Tree: r.StartTree})
}

// RemoveUnchanged is only for explicitly selected or identified swarm
// checkouts. Archive first so interrupted removals leave recoverable files.
func (r Record) RemoveUnchanged() error {
	v, err := r.closeReview("")
	if err != nil {
		return err
	}
	if !v.UnchangedSinceLaunch() {
		return errors.New("worktree has edits, staged changes or commits")
	}
	if err = v.Archive(false, CheckUnused); err != nil {
		return err
	}
	saved, err := Load(r.ID())
	if err != nil {
		return err
	}
	if saved.StartHead != r.StartHead || saved.SavedHead != r.StartHead || saved.SavedIndex != r.StartIndex || saved.Base != r.StartTree || saved.TaskKey != r.TaskKey || saved.Swarm != r.Swarm {
		return errors.New("archive identity changed")
	}
	return saved.purge(r.Source, 0, true)
}

func (r Record) isSwarm() bool {
	return strings.HasPrefix(r.Swarm, "swarm:") && (r.Mode == "review" || r.Mode == "compete")
}

type Summary struct{ Removed, Archived, Purged, Kept int }

func (s Summary) String() string {
	return fmt.Sprintf("Removed %d, archived %d, purged %d, kept %d", s.Removed, s.Archived, s.Purged, s.Kept)
}

// Reconcile never guesses ownership from a branch name. In particular, a
// standalone task can be reopened for revision even after its pane closes.
func Reconcile(records []Record, retention time.Duration) Summary {
	var s Summary
	for _, r := range records {
		// Only the explicitly named legacy command can opt in a checkout
		// whose original tmux server wasn't recorded.
		if r.Socket == "" {
			continue
		}
		switch {
		case !r.Archived.IsZero():
			if r.ArchiveDigest == "" || retention < 24*time.Hour || time.Since(r.Archived) < retention {
				continue
			}
			if err := r.purge(r.Source, retention, true); err == nil {
				s.Purged++
				continue
			}
		case r.Requested || r.Restored:
			continue
		case r.Base != r.StartTree:
			if r.checkServer() != nil || CheckUnused(r) != nil {
				s.Kept++
				continue
			}
			if v, err := Changes(r); err == nil && v.State() == "Integrated" && v.Now.Head == r.IntegratedHead && v.Archive(false, CheckUnused) == nil {
				s.Archived++
				continue
			}
		case r.isSwarm():
			if err := r.RemoveUnchanged(); err == nil {
				s.Removed++
				continue
			}
		default:
			continue
		}
		s.Kept++
	}
	return s
}

// AfterClose limits an event-driven sweep to the panes that just exited.
func AfterClose(policy config.Worktrees, closed []agent.Lineage) Summary {
	if !policy.AutoCleanup {
		return Summary{}
	}
	seen := map[string]bool{}
	var records []Record
	for _, l := range closed {
		id, ok := strings.CutPrefix(l.Branch, "aimux/")
		if !ok || seen[id] {
			continue
		}
		r, err := Load(id)
		if err != nil || !r.Archived.IsZero() || !Inside(r.Root, l.Dir) || r.Swarm != "" && l.Swarm != r.Swarm && (r.TaskKey == "" || l.TaskKey != r.TaskKey) {
			continue
		}
		records = append(records, r)
		seen[id] = true
	}
	return Reconcile(records, policy.Retention())
}

// SessionClosed runs from the session-closed hook after parked panes exit.
// The numeric session ID is meaningful only in its original server process.
func SessionClosed(owner, socket, pid string) error {
	cfg, err := config.Load()
	if err != nil || !cfg.Worktrees.AutoCleanup {
		return err
	}
	records, err := matchingRecords(func(r Record) bool {
		return r.Socket == socket && r.Server == pid && r.Owner == owner && r.Archived.IsZero()
	})
	if err == nil {
		Reconcile(records, cfg.Worktrees.Retention())
	}
	return err
}
