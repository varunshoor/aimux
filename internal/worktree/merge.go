package worktree

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Change describes one path relative to the fork's baseline.
type Change struct{ Path, Kind, Stats string }

// Review pairs a recorded baseline with the current snapshot and changed files.
type Review struct {
	Record Record
	Now    snapshot
	Files  []Change
}

// Changes compares current files against the recorded baseline.
func Changes(r Record) (Review, error) {
	v := Review{Record: r}
	if err := r.Validate(); err != nil {
		return v, err
	}
	snap, err := snapshotAt(r.Root)
	if err != nil {
		return v, err
	}
	v.Now = snap
	if snap.Tree == r.Base {
		return v, nil
	}
	diff := func(flag string) ([]byte, error) {
		return Git(r.Root, nil, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", flag, "-z", r.Base, snap.Tree, "--")
	}
	names, err := diff("--name-status")
	if err != nil {
		return v, err
	}
	nums, err := diff("--numstat")
	if err != nil {
		return v, err
	}
	stats := map[string]string{}
	for line := range strings.SplitSeq(string(nums), "\x00") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) == 3 {
			stats[f[2]] = "+" + f[0] + "  −" + f[1]
			if f[0] == "-" {
				stats[f[2]] = "binary"
			}
		}
	}
	parts := strings.Split(string(names), "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		v.Files = append(v.Files, Change{parts[i+1], parts[i], stats[parts[i+1]]})
	}
	return v, nil
}

// Diff renders a patch between two snapshots, optionally restricting paths.
func Diff(r Record, from, to string, paths []string, binary bool) ([]byte, error) {
	args := []string{"--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--full-index", "--src-prefix=a/", "--dst-prefix=b/"}
	if binary {
		args = append(args, "--binary")
	}
	args = append(args, from, to, "--")
	return Git(r.Root, nil, append(args, paths...)...)
}

func (v Review) patch(selected map[string]bool) ([]byte, error) {
	if len(v.Files) == 0 {
		return nil, errors.New("no changes to apply")
	}
	var paths []string
	for _, f := range v.Files {
		if selected == nil || selected[f.Path] {
			paths = append(paths, f.Path)
		}
	}
	if len(paths) == 0 {
		return nil, errors.New("select at least one file")
	}
	if len(paths) == len(v.Files) {
		paths = nil
	}
	patch, err := Diff(v.Record, v.Record.Base, v.Now.Tree, paths, true)
	if err != nil {
		return nil, err
	}
	if len(patch) == 0 {
		return nil, errors.New("no changes to apply")
	}
	// A pathspec for a file that became a directory also matches descendants.
	// Refuse a partial selection if Git broadened it during patch generation.
	if paths != nil {
		names, err := Git(v.Record.Root, patch, "apply", "--numstat", "-z")
		if err != nil {
			return nil, err
		}
		count := 0
		for line := range bytes.SplitSeq(names, []byte{0}) {
			if len(line) == 0 {
				continue
			}
			cols := bytes.SplitN(line, []byte{'\t'}, 3)
			if len(cols) != 3 || !selected[string(cols[2])] {
				return nil, errors.New("select all related paths for a file/directory replacement")
			}
			count++
		}
		if count != len(paths) {
			return nil, errors.New("selection changed")
		}
	}
	return patch, nil
}

func preflight(r Record, patch []byte, squash bool) error {
	if err := r.checkParent(); err != nil {
		return err
	}
	if squash {
		status, err := Git(r.Source, nil, "status", "--porcelain=v1", "-z")
		if err != nil || len(status) != 0 {
			return errors.New("squash requires a clean parent. Apply unstaged instead")
		}
	}
	if _, err := Git(r.Source, patch, "apply", "--check", "--whitespace=nowarn"); err != nil {
		return fmt.Errorf("conflict in parent · %w", err)
	}
	return nil
}

// Preview checks whether the selected changes can be applied to the parent.
func (v Review) Preview(selected map[string]bool, squash bool) error {
	patch, err := v.patch(selected)
	if err != nil {
		return err
	}
	return preflight(v.Record, patch, squash)
}

func (v Review) advance(patch []byte) (string, error) {
	index, done, err := tempIndex()
	if err != nil {
		return "", err
	}
	defer done()
	root := v.Record.Root
	if _, err = gitIndex(root, index, nil, "read-tree", v.Record.Base); err != nil {
		return "", err
	}
	if _, err = gitIndex(root, index, patch, "apply", "--cached", "--whitespace=nowarn"); err != nil {
		return "", err
	}
	b, err := gitIndex(root, index, nil, "write-tree")
	return strings.TrimSpace(string(b)), err
}

// Integrate revalidates the review, applies selected files and advances their
// baseline.
// Only the interactive popup calls integrate. Confirm against the exact
// reviewed state and use apply's default all-or-nothing conflict behaviour.
func (v Review) Integrate(selected map[string]bool, squash bool) error {
	return WithLock(v.Record, func(r Record) error {
		if err := r.Validate(); err != nil {
			return err
		}
		patch, err := v.patch(selected)
		if err != nil {
			return err
		}
		next, err := v.advance(patch)
		if err != nil {
			return err
		}
		now, err := snapshotAt(r.Root)
		if err != nil {
			return err
		}
		if now != v.Now {
			return errors.New("Fork changed. Refresh and review again")
		}
		if err = preflight(r, patch, squash); err != nil {
			return err
		}
		args := []string{"apply", "--whitespace=nowarn"}
		if squash {
			args = append(args, "--index")
		}
		if _, err = Git(r.Source, patch, args...); err != nil {
			return err
		}
		r.Base, r.Requested, r.Restored = next, false, false
		r.IntegratedHead = now.Head
		if err = r.pin(r.Root, "base", next); err == nil {
			err = r.Save()
		}
		if err != nil {
			return fmt.Errorf("applied to parent but could not record progress: %w", err)
		}
		if squash {
			// Use normal commit configuration and hooks. Never include an unrelated
			// staged file, even if another process staged it after the clean check.
			staged, err := GitText(r.Source, "write-tree")
			if err != nil {
				return errors.New("applied and staged. Check the parent index before committing")
			}
			head, err := GitText(r.Source, "rev-parse", "HEAD^{tree}")
			if err != nil {
				return errors.New("applied and staged. Check parent HEAD")
			}
			expected := v
			expected.Record.Base = head
			tree, err := expected.advance(patch)
			if err != nil || tree != staged {
				return errors.New("applied and staged. Parent changed, commit manually")
			}
			cmd := exec.Command("git", "commit", "-m", "Integrate "+r.Branch)
			cmd.Dir = r.Source
			cmd.Env = gitEnvironment()
			if out, e := cmd.CombinedOutput(); e != nil {
				return fmt.Errorf("applied and staged. Commit failed: %s", strings.TrimSpace(string(out)))
			}
		}
		return nil
	})
}

// State describes the integration state for the worktree manager.
func (v Review) State() string {
	if len(v.Files) > 0 {
		return "Unmerged"
	}
	if v.Record.Base != v.Record.StartTree {
		return "Integrated"
	}
	return "No changes"
}

func (v Review) safe() error {
	r := v.Record
	if len(v.Files) > 0 {
		return errors.New("unmerged changes. Review them first")
	}
	if err := r.checkParent(); err != nil {
		return err
	}
	if v.Now.Index != r.StartIndex && v.Now.Index != v.Now.Tree {
		staged, err := GitText(r.Root, "diff", "--name-only", "-z", "--no-renames", r.StartIndex, v.Now.Index)
		if err != nil {
			return err
		}
		unstaged, err := GitText(r.Root, "diff", "--name-only", "-z", "--no-renames", v.Now.Index, v.Now.Tree)
		if err != nil {
			return err
		}
		changes := map[string]bool{}
		for p := range strings.SplitSeq(staged, "\x00") {
			changes[p] = true
		}
		for p := range strings.SplitSeq(unstaged, "\x00") {
			if p != "" && changes[p] {
				return errors.New("Fork has separate staged changes")
			}
		}
	}
	if v.Now.Head != r.StartHead && r.Base == r.StartTree {
		return errors.New("Fork has its own commits")
	}
	if r.Base != r.StartTree && r.IntegratedHead != "" && v.Now.Head != r.IntegratedHead {
		return errors.New("Fork has commits made after integration")
	}
	if r.Base != r.StartTree {
		// Archived checkouts have no active worktree. Both trees are pinned
		// in the shared repository.
		source := r
		source.Root = r.Source
		patch, err := Diff(source, r.StartTree, r.Base, nil, true)
		if err != nil {
			return err
		}
		if _, err := Git(r.Source, patch, "apply", "--reverse", "--check", "--whitespace=nowarn"); err != nil {
			return errors.New("parent no longer matches the integrated patch")
		}
	}
	return nil
}
