// Package worktree creates isolated Git checkouts and integrates reviewed changes.
package worktree

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/store"
)

// Checkout holds the paths and branch allocated while preparing a fork.
type Checkout struct {
	Dir, Root, Branch, source, head string
}

// Git runs Git with the checkout environment isolated from caller overrides.
func Git(dir string, input []byte, args ...string) ([]byte, error) {
	return gitIndex(dir, "", input, args...)
}

func gitIndex(dir, index string, input []byte, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "color.ui=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = gitEnvironment()
	if index != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
	}
	cmd.Stdin = bytes.NewReader(input)
	b, err := cmd.Output()
	if e, ok := err.(*exec.ExitError); ok {
		return nil, fmt.Errorf("%s: %s", args[0], strings.TrimSpace(string(e.Stderr)))
	}
	return b, err
}

// Rollback unwinds an incomplete checkout creation.
// Only called before any provider has been launched into this new checkout.
func (w Checkout) Rollback() error {
	if w.Root == "" {
		return nil
	}
	if _, err := Git(w.source, nil, "worktree", "remove", "--force", w.Root); err != nil {
		return err
	}
	if err := forgetRecord(w); err != nil {
		return err
	}
	// Compare against the starting commit so a changed branch is never deleted.
	_, err := Git(w.source, nil, "update-ref", "-d", "refs/heads/"+w.Branch, w.head)
	return err
}

// Fork creates an isolated checkout including nonignored local changes.
func Fork(dir, providerID string, choice provider.Choice) (Checkout, error) {
	top, err := Git(dir, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return Checkout{}, errors.New("not a Git repository. Space selects the current directory")
	}
	src := strings.TrimSuffix(string(top), "\n")
	head, err := Git(src, nil, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return Checkout{}, errors.New("no commit to fork. Space selects the current directory")
	}
	abs, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return Checkout{}, err
	}
	rel, err := filepath.Rel(src, abs)
	if err != nil || !filepath.IsLocal(rel) {
		return Checkout{}, errors.New("source outside repository")
	}
	if conflicts, err := Git(src, nil, "ls-files", "-u", "-z"); err != nil || len(conflicts) > 0 {
		return Checkout{}, errors.New("resolve Git conflicts before forking")
	}
	// Enumerate before creating any directories, including when HOME is a repo.
	extra, err := Git(src, nil, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return Checkout{}, err
	}
	return createCheckout(src, rel, strings.TrimSpace(string(head)), providerID, choice, func(w Checkout) error {
		return w.copyChanges(extra)
	})
}

// ForkStart recreates the launch snapshot, independent of subsequent edits in
// either the parent or this worker. Restore the files first (including untracked
// paths), then restore the index without rewriting the files.
func (r Record) ForkStart(dir, providerID string, choice provider.Choice) (Checkout, error) {
	if err := r.Validate(); err != nil {
		return Checkout{}, err
	}
	if err := r.checkParent(); err != nil {
		return Checkout{}, err
	}
	rel, err := filepath.Rel(r.Root, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return Checkout{}, errors.New("worker directory outside checkout")
	}
	for _, ref := range []struct{ name, want string }{
		{r.ref("start"), r.StartTree}, {r.ref("index"), r.StartIndex}, {r.StartHead + "^{commit}", r.StartHead},
	} {
		got, err := GitText(r.Source, "rev-parse", "--verify", "--end-of-options", ref.name)
		if err != nil || got != ref.want {
			return Checkout{}, errors.New("original launch snapshot unavailable")
		}
	}
	return createCheckout(r.Source, rel, r.StartHead, providerID, choice, func(w Checkout) error {
		if _, err := Git(w.Root, nil, "read-tree", "--reset", "-u", r.StartTree); err != nil {
			return err
		}
		_, err := Git(w.Root, nil, "read-tree", r.StartIndex)
		return err
	})
}

func createCheckout(src, rel, head, providerID string, choice provider.Choice, prepare func(Checkout) error) (Checkout, error) {
	base := filepath.Join(store.Home("XDG_DATA_HOME", ".local/share"), "aimux", "worktrees")
	if !filepath.IsAbs(base) {
		return Checkout{}, errors.New("worktree path must be absolute")
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return Checkout{}, err
	}
	base, err := filepath.EvalSymlinks(base)
	if err != nil {
		return Checkout{}, err
	}
	if Inside(src, base) {
		return Checkout{}, errors.New("set XDG_DATA_HOME outside the source checkout")
	}
	root, err := reserveFork(base, src, forkStem(providerID, choice))
	if err != nil {
		return Checkout{}, err
	}
	w := Checkout{source: src, Root: root, Dir: filepath.Join(root, rel), Branch: "aimux/" + filepath.Base(root), head: head}
	if _, err = Git(src, nil, "worktree", "add", "--quiet", "--no-track", "-b", w.Branch, root, w.head); err != nil {
		_ = os.Remove(root) // only if still empty
		return Checkout{}, err
	}
	if err = prepare(w); err == nil {
		err = os.MkdirAll(w.Dir, 0755)
	}
	if err == nil {
		err = registerTree(w)
	}
	if err != nil {
		if cleanup := w.Rollback(); cleanup != nil {
			return Checkout{}, fmt.Errorf("check %s: %w", root, err)
		}
		return Checkout{}, err
	}
	return w, nil
}

func (w Checkout) copyChanges(extra []byte) error {
	// Replay HEAD -> index and index -> working tree separately, preserving
	// partially staged files, modes, deletes and binary edits without stashing.
	for _, staged := range []bool{true, false} {
		args := []string{"diff", "--no-ext-diff", "--no-textconv", "--binary", "--full-index", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/", "--ignore-submodules=none"}
		apply := []string{"apply", "--whitespace=nowarn"}
		if staged {
			args = append(args, "--cached", w.head)
			apply = append(apply, "--index")
		}
		patch, err := Git(w.source, nil, append(args, "--")...)
		if err != nil {
			return err
		}
		if len(patch) > 0 {
			if _, err = Git(w.Root, patch, append(apply, "-")...); err != nil {
				return fmt.Errorf("copy changes: %w", err)
			}
		}
	}
	for name := range bytes.SplitSeq(extra, []byte{0}) {
		if len(name) == 0 {
			continue
		}
		if err := w.copyUntracked(string(name)); err != nil {
			return fmt.Errorf("copy %s: %w", name, err)
		}
	}
	if head, err := Git(w.source, nil, "rev-parse", "HEAD"); err != nil || strings.TrimSpace(string(head)) != w.head {
		return errors.New("source moved. Retry fork")
	}
	return nil
}

func (w Checkout) copyUntracked(name string) error {
	if !filepath.IsLocal(name) {
		return errors.New("unsafe relative path")
	}
	src, dst := filepath.Join(w.source, name), filepath.Join(w.Root, name)
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
		return errors.New("nested repository or special file")
	}
	if err = os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		link, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(link, dst)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func gitEnvironment() []string {
	var env []string
	// A terminal started from a Git hook may carry overrides for another tree.
	for _, v := range os.Environ() {
		k, _, _ := strings.Cut(v, "=")
		switch k {
		case "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_PREFIX":
			continue
		}
		env = append(env, v)
	}
	env = append(env, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	return env
}
