package worktree

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/tmux"
)

// PanePaths lists checkout locations in use by tmux panes.
// Include parked and shared panes across the whole tmux server. A CLI may
// have changed directory since launch, so check its recorded location too.
func PanePaths() ([]string, error) {
	return panePathsExcept("")
}

// A pre-close check can exclude the selected pane. Removal itself always
// checks every pane again, after the selected process has gone away.
func panePathsExcept(pane string) ([]string, error) {
	args := []string{"list-panes", "-a"}
	if pane != "" {
		if !tmux.PaneID.MatchString(pane) {
			return nil, errors.New("invalid pane")
		}
		args = append(args, "-f", "#{!=:#{pane_id},"+pane+"}")
	}
	args = append(args, "-F", "#{@aimux_fork}\t#{@aimux_workdir}\t#{pane_current_path}")
	rows, err := tmux.Output(args...)
	if err != nil {
		return nil, err
	}
	var paths []string
	for line := range strings.SplitSeq(rows, "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 {
			return nil, errors.New("unable to verify live panes")
		}
		original, err := base64.RawURLEncoding.DecodeString(f[1])
		lineage := agent.DecodeLineage(f[0])
		if err != nil || f[0] != "" && lineage == (agent.Lineage{}) {
			return nil, errors.New("unable to verify original pane directory")
		}
		for _, dir := range []string{lineage.Dir, string(original), f[2]} {
			if dir != "" {
				paths = append(paths, dir)
				if real, err := filepath.EvalSymlinks(dir); err == nil && real != dir {
					paths = append(paths, real)
				}
			}
		}
	}
	return paths, nil
}

// Occupied reports whether a pane uses the given checkout.
func Occupied(root string, paths []string) bool {
	for _, p := range paths {
		if Inside(root, p) {
			return true
		}
	}
	return false
}

// CheckUnused rejects removal while the checkout is in use.
func CheckUnused(r Record) error {
	rows, err := dependentRecords(r.Root, r.Root)
	if err != nil {
		return err
	}
	for _, child := range rows {
		if child.Archived.IsZero() {
			return errors.New("Finish the nested fork " + child.ID() + " first")
		}
	}
	paths, err := PanePaths()
	if err != nil {
		return err
	}
	if Occupied(r.Root, paths) {
		return errors.New("close all panes using this checkout with x first")
	}
	return nil
}

func absent(path string) bool { _, err := os.Lstat(path); return os.IsNotExist(err) }

func (r Record) archiveReady() error {
	for _, file := range []string{"locked", "index.lock", "MERGE_HEAD", "REVERT_HEAD", "CHERRY_PICK_HEAD", "BISECT_START", "rebase-merge", "rebase-apply", "sequencer"} {
		if !absent(filepath.Join(r.GitDir, file)) {
			return errors.New("resolve Git operation or worktree lock first")
		}
	}
	real, err := filepath.EvalSymlinks(r.Root)
	if err != nil || real != r.Root {
		return errors.New("Checkout path changed")
	}
	return nil
}

func (r Record) checkExtraFiles() error {
	ignored, err := Git(r.Root, nil, "ls-files", "--others", "--ignored", "--exclude-standard", "--directory", "-z")
	if err != nil || len(ignored) > 0 {
		return errors.New("ignored files present. Use explicit archive to preserve them")
	}
	// An index snapshot can hide local edits under skip-worktree,
	// assume-unchanged or a submodule entry.
	entries, err := GitText(r.Root, "ls-files", "-v", "--stage", "-z")
	if err != nil {
		return err
	}
	for entry := range strings.SplitSeq(entries, "\x00") {
		if entry != "" && (!strings.HasPrefix(entry, "H ") || strings.HasPrefix(entry, "H 160000 ")) {
			return errors.New("submodule or special index flags require manual archive")
		}
	}
	return nil
}

// Archive preserves a recoverable checkout after rechecking the review.
func (v Review) Archive(discard bool, guard func(Record) error) error {
	return WithLock(v.Record, func(r Record) error {
		if err := r.Validate(); err != nil {
			return err
		}
		if err := r.archiveReady(); err != nil {
			return err
		}
		if err := r.checkParent(); err != nil {
			return err
		}
		r.ArchiveDigest = ""
		if !discard {
			if err := v.safe(); err != nil {
				return err
			}
			if err := r.checkExtraFiles(); err != nil {
				return err
			}
			sum, err := digest(r.Root)
			if err != nil {
				return err
			}
			r.ArchiveDigest = sum
		}
		if err := os.MkdirAll(filepath.Dir(r.Backup()), 0700); err != nil {
			return err
		}
		if !absent(r.Backup()) {
			return errors.New("recovery directory already exists")
		}
		now, err := snapshotAt(r.Root)
		if err != nil {
			return err
		}
		if now != v.Now {
			return errors.New("Checkout changed since review. Refresh first")
		}
		if err = guard(r); err != nil {
			return err
		}
		if err = r.pin(r.Root, "head", now.Head, "saved-index", now.Index); err != nil {
			return err
		}
		// Move the whole directory intact, including ignored files, empty folders
		// and symlinks. Git only unregisters an already absent working directory.
		if err = os.Rename(r.Root, r.Backup()); err != nil {
			return err
		}
		r.Archived = time.Now().UTC()
		r.SavedHead, r.SavedIndex = now.Head, now.Index
		if err = r.Save(); err != nil {
			return errors.Join(err, os.Rename(r.Backup(), r.Root))
		}
		if _, err = Git(r.Source, nil, "worktree", "remove", r.Root); err != nil {
			return errors.Join(err, os.Rename(r.Backup(), r.Root), v.Record.Save())
		}
		if _, err = Git(r.Source, nil, "update-ref", "-d", "refs/heads/"+r.Branch, now.Head); err != nil {
			return fmt.Errorf("archived, branch retained: %w", err)
		}
		return nil
	})
}

// Restore recovers the branch, working files and index of an archive.
func (r Record) Restore() error {
	return WithLock(r, func(r Record) error {
		if r.Archived.IsZero() || !absent(r.Root) {
			return errors.New("Checkout path is in use")
		}
		if err := r.checkParent(); err != nil {
			return err
		}
		real, err := filepath.EvalSymlinks(r.Backup())
		if err != nil || real != r.Backup() {
			return errors.New("recovery directory missing or changed")
		}
		if _, err = Git(r.Source, nil, "worktree", "add", "--no-track", "--no-checkout", "-b", r.Branch, r.Root, r.SavedHead); err != nil {
			return err
		}
		// The new directory contains just Git's registration. Keep the saved
		// filesystem unchanged, then restore the independent staged tree.
		if _, err = Git(r.Root, nil, "read-tree", r.SavedIndex); err != nil {
			return err
		}
		if r.GitDir, err = GitText(r.Root, "rev-parse", "--absolute-git-dir"); err != nil {
			return err
		}
		if err = os.Rename(filepath.Join(r.Root, ".git"), filepath.Join(r.Backup(), ".git")); err != nil {
			return err
		}
		if err = os.Remove(r.Root); err != nil {
			return err
		}
		if err = os.Rename(r.Backup(), r.Root); err != nil {
			return err
		}
		r.Archived = time.Time{}
		r.ArchiveDigest, r.Restored = "", true
		r.SavedHead, r.SavedIndex = "", ""
		if err = r.Save(); err != nil {
			return err
		}
		return r.pin(r.Root, "head", "", "saved-index", "")
	})
}

// Purge permanently removes an eligible archive belonging to the project.
func (r Record) Purge(project string, retention time.Duration) error {
	return r.purge(project, retention, false)
}

func (r Record) purge(project string, retention time.Duration, automatic bool) error {
	return WithLock(r, func(r Record) error {
		if (!automatic && retention < 24*time.Hour) || r.Archived.IsZero() || time.Since(r.Archived) < retention {
			return errors.New("recovery copy is still protected")
		}
		common, err := commonDir(project)
		if err != nil || common != r.Common {
			return errors.New("repository changed")
		}
		real, err := filepath.EvalSymlinks(r.Backup())
		if err != nil || real != r.Backup() || !absent(r.Root) {
			return errors.New("recovery path changed")
		}
		// A nested fork needs its parent directory to be restorable.
		if err := r.noChildren(project); err != nil {
			return err
		}
		if automatic {
			if err := r.verifyArchive(project); err != nil {
				return err
			}
		}
		paths, err := PanePaths()
		if err != nil {
			return err
		}
		if Occupied(real, paths) {
			return errors.New("recovery directory in use")
		}
		if err = os.RemoveAll(real); err != nil {
			return err
		}
		if err = r.pin(project, "head", "", "saved-index", "", "start", "", "index", "", "base", ""); err != nil {
			return err
		}
		return os.Remove(r.path())
	})
}
