package worktree

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/varunshoor/aimux/internal/store"
	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"
)

// Record identifies the checkout and its parent independently of display names.
// Metadata lives outside the checkout. Never infer ownership from an aimux/
// branch name, a conversation title, or the current tmux window.
type Record struct {
	Root, Source, Common, GitDir, Branch, ParentRef        string
	StartHead, StartIndex, StartTree, Base, IntegratedHead string
	Title, Provider, TaskKey                               string
	Requested                                              bool
	Archived                                               time.Time
	SavedHead, SavedIndex                                  string
	Created                                                time.Time
	Swarm, Mode, Owner, Socket, Server                     string
	ArchiveDigest                                          string
	Restored                                               bool
}

type snapshot struct{ Tree, Index, Head string }

// ManagedName matches the branch suffixes allocated for AIMux checkouts.
var ManagedName = regexp.MustCompile(`^[a-z0-9]+(?:[.-][a-z0-9]+)*-[0-9]+$`)

// Inside reports whether a path is within the given root.
func Inside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}

// GitText reads a single text result from Git.
func GitText(dir string, args ...string) (string, error) {
	b, err := Git(dir, nil, args...)
	return strings.TrimSuffix(string(b), "\n"), err
}

func commonDir(dir string) (string, error) {
	p, err := GitText(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(p)
}

func branchID(dir string) (string, error) {
	ref, err := GitText(dir, "symbolic-ref", "-q", "HEAD")
	if err != nil {
		return GitText(dir, "rev-parse", "--verify", "HEAD")
	}
	return ref, nil
}

func recordDir() (string, error) {
	data := filepath.Join(store.Home("XDG_DATA_HOME", ".local/share"), "aimux")
	if !filepath.IsAbs(data) {
		return "", errors.New("invalid data directory")
	}
	if err := os.MkdirAll(filepath.Join(data, "records"), 0700); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(filepath.Join(data, "records"))
}

// ID returns the checkout's registry key.
func (r Record) ID() string { return filepath.Base(r.Root) }

func (r Record) ref(suffix string) string { return "refs/aimux/" + r.ID() + "/" + suffix }

func (r Record) path() string {
	return filepath.Join(filepath.Dir(filepath.Dir(r.Root)), "records", r.ID()+".json")
}

// Backup returns the recovery path for an archived checkout.
func (r Record) Backup() string {
	return filepath.Join(filepath.Dir(filepath.Dir(r.Root)), "recovery", r.ID())
}

// Save persists the record outside its working directory.
func (r Record) Save() error {
	return store.WriteJSON(r.path(), r)
}

// Load reads the registry entry for a managed checkout.
func Load(id string) (Record, error) {
	var r Record
	if !ManagedName.MatchString(id) {
		return r, errors.New("invalid worktree id")
	}
	dir, err := recordDir()
	if err != nil {
		return r, err
	}
	b, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(b, &r); err != nil {
		return r, err
	}
	if r.Root != filepath.Join(filepath.Dir(dir), "worktrees", id) || r.Branch != "aimux/"+id || !filepath.IsAbs(r.Source) || !filepath.IsAbs(r.Common) {
		return Record{}, errors.New("invalid worktree record")
	}
	return r, nil
}

// List returns managed Git checkouts and recoverable archives only.
func List(project string) ([]Record, error) {
	managed, _, err := Inventory(project)
	return managed, err
}

// Inventory takes linked checkout paths from Git. Records supply launch
// snapshots, never evidence that a checkout still exists. Keep Git-only
// checkouts separate so they cannot become candidates for cleanup.
func Inventory(project string) (managed []Record, other []Checkout, err error) {
	common, err := commonDir(project)
	if err != nil {
		return nil, nil, errors.New("open a Git project to manage worktrees")
	}
	raw, err := GitText(project, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, nil, err
	}
	// The first entry is the main working tree (or bare repository).
	_, linked, _ := strings.Cut(raw, "\x00\x00")
	for section := range strings.SplitSeq(linked, "\x00\x00") {
		if section == "" {
			continue
		}
		first, fields, _ := strings.Cut(section, "\x00")
		root, ok := strings.CutPrefix(first, "worktree ")
		if !ok || !filepath.IsAbs(root) {
			return nil, nil, errors.New("invalid Git worktree listing")
		}
		w := Checkout{Root: root}
		for field := range strings.SplitSeq(fields, "\x00") {
			if branch, ok := strings.CutPrefix(field, "branch refs/heads/"); ok {
				w.Branch = branch
			}
		}
		r, e := Load(filepath.Base(root))
		if e == nil && r.Common == common && r.Root == root && r.Branch == w.Branch && r.Archived.IsZero() {
			managed = append(managed, r)
		} else {
			other = append(other, w)
		}
	}
	// An archive is no longer a Git worktree. Only an actual recovery
	// directory with matching metadata can be offered for restore.
	dir, err := recordDir()
	if err != nil {
		return nil, nil, err
	}
	recovery := filepath.Join(filepath.Dir(dir), "recovery")
	entries, err := os.ReadDir(recovery)
	if err != nil && !os.IsNotExist(err) {
		return nil, nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		r, e := Load(entry.Name())
		if e == nil && r.Common == common && !r.Archived.IsZero() && r.Backup() == filepath.Join(recovery, entry.Name()) {
			managed = append(managed, r)
		}
	}
	return managed, other, nil
}

// Dependency guards must account for moved checkouts and unreadable records
// before removing a parent. Never infer safety from the visible list alone.
func dependentRecords(project, parent string) ([]Record, error) {
	common, err := commonDir(project)
	if err != nil {
		return nil, err
	}
	return matchingRecords(func(r Record) bool { return r.Common == common && r.Source == parent })
}

func matchingRecords(match func(Record) bool) ([]Record, error) {
	dir, err := recordDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var rows []Record
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !ManagedName.MatchString(id) {
			continue
		}
		r, err := Load(id)
		if err != nil {
			return nil, err
		}
		if match(r) {
			rows = append(rows, r)
		}
	}
	return rows, nil
}

// WithLock serializes mutations and rejects stale records before calling fn.
func WithLock(r Record, fn func(Record) error) error {
	// Serialize mutations by independent sidebars and MCP servers.
	f, err := os.OpenFile(filepath.Join(filepath.Dir(r.path()), ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("another worktree operation is running")
	}
	now, err := Load(r.ID())
	if err != nil {
		return err
	}
	if now != r {
		return errors.New("worktree record changed. Refresh and review again")
	}
	return fn(now)
}

// Validate checks the registry entry against the current Git worktree.
func (r Record) Validate() error {
	if !r.Archived.IsZero() {
		return errors.New("worktree is archived")
	}
	root, err := GitText(r.Root, "rev-parse", "--show-toplevel")
	if err != nil || root != r.Root {
		return errors.New("worktree missing or moved")
	}
	dir, err := GitText(r.Root, "rev-parse", "--absolute-git-dir")
	if err != nil || dir != r.GitDir {
		return errors.New("Checkout identity changed")
	}
	common, err := commonDir(r.Root)
	if err != nil || common != r.Common {
		return errors.New("repository changed")
	}
	branch, err := branchID(r.Root)
	if err != nil || branch != "refs/heads/"+r.Branch {
		return errors.New("Fork branch changed")
	}
	return nil
}

func (r Record) checkParent() error {
	root, err := GitText(r.Source, "rev-parse", "--show-toplevel")
	if err != nil || root != r.Source {
		return errors.New("original parent checkout missing")
	}
	common, err := commonDir(r.Source)
	if err != nil || common != r.Common {
		return errors.New("parent repository changed")
	}
	branch, err := branchID(r.Source)
	if err != nil || branch != r.ParentRef {
		return errors.New("parent is on another branch")
	}
	if b, e := Git(r.Source, nil, "ls-files", "-u", "-z"); e != nil || len(b) != 0 {
		return errors.New("resolve parent conflicts first")
	}
	return nil
}

// Work with an independent copy of Git's index. This preserves which files
// are tracked even for staged deletes, new ignored paths and partial staging.
func tempIndex() (string, func(), error) {
	dir, err := os.MkdirTemp("", "aimux-index-")
	return filepath.Join(dir, "index"), func() { _ = os.RemoveAll(dir) }, err
}

func snapshotAt(root string) (snapshot, error) {
	var s snapshot
	index, done, err := tempIndex()
	if err != nil {
		return s, err
	}
	defer done()
	s.Head, err = GitText(root, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return s, err
	}
	src, err := GitText(root, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return s, err
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		return s, err
	}
	if err = os.WriteFile(index, raw, 0600); err != nil {
		return s, err
	}
	write := func() (string, error) {
		b, e := gitIndex(root, index, nil, "write-tree")
		return strings.TrimSpace(string(b)), e
	}
	if s.Index, err = write(); err != nil {
		return s, err
	}
	if _, err = gitIndex(root, index, nil, "add", "-A", "--", "."); err != nil {
		return s, err
	}
	if s.Tree, err = write(); err != nil {
		return s, err
	}
	if head, e := GitText(root, "rev-parse", "HEAD"); e != nil || head != s.Head {
		return s, errors.New("HEAD changed during snapshot")
	}
	return s, nil
}

func registerTree(w Checkout) error {
	if _, err := recordDir(); err != nil {
		return err
	}
	r := Record{Root: w.Root, Branch: w.Branch, Source: w.source, StartHead: w.head, Created: time.Now().UTC()}
	if pane := os.Getenv("TMUX_PANE"); tmux.PaneID.MatchString(pane) && os.Getenv("TMUX") != "" {
		info, _ := tmux.Output("display-message", "-pt", pane, "#{socket_path}\t#{pid}\t#{session_id}")
		if fields := strings.Split(info, "\t"); len(fields) == 3 {
			r.Socket, r.Server, r.Owner = fields[0], fields[1], fields[2]
		}
	}
	var err error
	if r.Common, err = commonDir(w.Root); err != nil {
		return err
	}
	if r.GitDir, err = GitText(w.Root, "rev-parse", "--absolute-git-dir"); err != nil {
		return err
	}
	if r.ParentRef, err = branchID(w.source); err != nil {
		return err
	}
	snap, err := snapshotAt(w.Root)
	if err != nil {
		return err
	}
	r.StartTree, r.Base, r.StartIndex = snap.Tree, snap.Tree, snap.Index
	// These local refs keep snapshots reachable through git gc without making
	// commits on either branch. Do not push refs/aimux to remotes.
	if err = r.pin(w.Root, "start", snap.Tree, "index", snap.Index, "base", snap.Tree); err != nil {
		return err
	}
	return r.Save()
}

func (r Record) pin(dir string, refs ...string) error {
	var commands bytes.Buffer
	for i := 0; i < len(refs); i += 2 {
		if refs[i+1] == "" {
			fmt.Fprintf(&commands, "delete %s\n", r.ref(refs[i]))
		} else {
			fmt.Fprintf(&commands, "update %s %s\n", r.ref(refs[i]), refs[i+1])
		}
	}
	_, err := Git(dir, commands.Bytes(), "update-ref", "--stdin")
	return err
}

func forgetRecord(w Checkout) error {
	r := Record{Root: w.Root}
	if err := r.pin(w.source, "start", "", "index", "", "base", ""); err != nil {
		return err
	}
	if err := os.Remove(r.path()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Describe associates an agent title and provider with the new checkout.
func (w Checkout) Describe(title, providerID string) error {
	if w.Root == "" {
		return nil
	}
	r, err := Load(filepath.Base(w.Root))
	if err != nil {
		return err
	}
	r.Title, r.Provider = termtext.Title(title), providerID
	return r.Save()
}
