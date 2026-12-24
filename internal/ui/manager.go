package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/tmux"
	"github.com/varunshoor/aimux/internal/worktree"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type treeEntry struct {
	worktree.Review
	active  bool
	size    int64
	since   time.Time
	problem string
}

type treePage struct {
	appearance
	retention                    time.Duration
	entries                      []treeEntry
	index, file, offset          int
	loading, merge, offer        bool
	selected                     map[string]bool
	confirm, note, message, diff string
	noteStyle                    string
}

type scanResult struct {
	entries []treeEntry
	target  string
	merge   bool
	err     error
}

func scanTrees(project, target string, merge bool) scanResult {
	result := scanResult{target: target, merge: merge}
	records, other, err := worktree.Inventory(project)
	if err != nil {
		result.err = err
		return result
	}
	paths, err := worktree.PanePaths()
	if err != nil {
		result.err = err
		return result
	}
	for _, r := range records {
		item := treeEntry{Review: worktree.Review{Record: r}, since: r.Created}
		path := r.Root
		if !r.Archived.IsZero() {
			path = r.Backup()
			item.since = r.Archived
		}
		if item.since.IsZero() {
			if info, e := os.Stat(filepath.Join(path, ".git")); e == nil {
				item.since = info.ModTime()
			}
		}
		if size, e := worktree.Usage(path); e == nil {
			item.size = size
		} else {
			item.size = -1
		}
		if r.Archived.IsZero() {
			item.active = worktree.Occupied(r.Root, paths)
			item.Review, err = worktree.Changes(r)
			if err != nil {
				item.problem = errorText(err)
			}
		}
		result.entries = append(result.entries, item)
	}
	for _, w := range other {
		title := w.Branch
		if title == "" {
			title = "Detached HEAD"
		}
		r := worktree.Record{Root: w.Root, Branch: w.Branch, Title: title}
		result.entries = append(result.entries, treeEntry{Review: worktree.Review{Record: r},
			active: worktree.Occupied(w.Root, paths), size: -1, problem: "No AIMux snapshot. Manage this worktree with Git."})
	}
	slices.SortStableFunc(result.entries, func(a, b treeEntry) int {
		if a.Record.Archived.IsZero() != b.Record.Archived.IsZero() {
			if a.Record.Archived.IsZero() {
				return -1
			}
			return 1
		}
		if a.Record.Requested != b.Record.Requested {
			if a.Record.Requested {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Record.Root, b.Record.Root)
	})
	return result
}

func (m *model) loadTrees(target string, merge bool) tea.Cmd {
	if m.trees == nil {
		m.trees = &treePage{appearance: m.appearance, noteStyle: "0"}
		if !merge && tmux.PaneID.MatchString(m.Sidebar) {
			m.trees.note, _ = tmux.Output("show-options", "-pqv", "-t", m.Sidebar, "@aimux_cleanup_summary")
		}
	}
	m.trees.retention = m.settings().Worktrees.Retention()
	m.trees.loading = true
	dir := m.Dir
	return func() tea.Msg { return scanTrees(dir, target, merge) }
}

func (p *treePage) loaded(result scanResult) {
	p.loading = false
	offer := p.offer
	p.offer = false
	p.entries = result.entries
	p.index, p.file, p.offset = 0, 0, 0
	p.merge = false
	p.confirm, p.diff, p.message = "", "", ""
	if result.err != nil {
		p.note, p.noteStyle = errorText(result.err), failure
		return
	}
	for i, item := range p.entries {
		if worktree.Inside(item.Record.Root, result.target) {
			p.index = i
			if result.merge {
				p.open()
			} else if offer && !item.active && item.problem == "" && item.State() == "Integrated" {
				p.confirm = "archive"
			}
			return
		}
	}
	if result.merge {
		p.note = "Choose a fork below. Shared checkouts need no merge."
	}
}

func (p *treePage) open() {
	item := p.entries[p.index]
	if item.problem != "" {
		p.note = item.problem
		return
	}
	if !item.Record.Archived.IsZero() {
		p.confirm = "restore"
		return
	}
	p.merge = true
	p.file = 0
	p.selected = map[string]bool{}
	for _, file := range item.Files {
		p.selected[file.Path] = true
	}
	p.check()
}

func (p *treePage) check() {
	v := p.entries[p.index].Review
	p.message = ""
	if len(v.Files) > 0 {
		if err := v.Preview(p.selected, false); err != nil {
			p.message = errorText(err)
		}
	}
}

func (p *treePage) selectedCount() int {
	n := 0
	for _, on := range p.selected {
		if on {
			n++
		}
	}
	return n
}

func (p *treePage) showDiff() {
	e := p.entries[p.index]
	if len(e.Files) == 0 {
		p.note = "No changes to preview"
		return
	}
	var paths []string
	if p.merge {
		paths = []string{e.Files[p.file].Path}
	}
	b, err := worktree.Diff(e.Record, e.Record.Base, e.Now.Tree, paths, false)
	if err != nil {
		p.note = errorText(err)
		return
	}
	p.offset = 0
	p.diff = strings.TrimSuffix(ansi.Strip(string(b)), "\n")
}

func (p *treePage) diffLines(width int) []string {
	return strings.Split(ansi.Hardwrap(p.diff, max(1, width-1), true), "\n")
}

func (m *model) treeKey(key string) tea.Cmd {
	p := m.trees
	if p.loading {
		if key == "esc" || key == "ctrl+c" {
			m.trees = nil
		}
		return nil
	}
	if key == "ctrl+c" || key == "q" {
		m.trees = nil
		return nil
	}
	p.note, p.noteStyle = "", warning
	if p.diff != "" {
		page := max(1, m.rows-4)
		switch key {
		case "esc", "d":
			p.diff = ""
			return nil
		case "up", "k":
			p.offset--
		case "down", "j":
			p.offset++
		case "pgup":
			p.offset -= page
		case "pgdown":
			p.offset += page
		case "home":
			p.offset = 0
		case "end":
			p.offset = len(p.diff)
		}
		p.offset = max(0, min(p.offset, len(p.diffLines(m.contentWidth()))-page))
		return nil
	}
	if p.confirm != "" {
		if key == "esc" || key == "n" {
			p.confirm = ""
			return nil
		}
		if key == "y" {
			return m.finishAction()
		}
		return nil
	}
	if key == "esc" {
		if p.merge {
			p.merge = false
			p.message = ""
		} else {
			m.trees = nil
		}
		return nil
	}
	if len(p.entries) == 0 {
		if key == "r" {
			return m.loadTrees("", false)
		}
		return nil
	}
	e := p.entries[p.index]
	if key == "r" {
		return m.loadTrees(e.Record.Root, p.merge)
	}
	if key == "up" || key == "k" || key == "down" || key == "j" {
		step := 1
		if key == "up" || key == "k" {
			step = -1
		}
		if !p.merge {
			p.index = (p.index + step + len(p.entries)) % len(p.entries)
		} else if len(e.Files) > 0 {
			p.file = (p.file + step + len(e.Files)) % len(e.Files)
		}
		return nil
	}
	if key == "c" && !p.merge {
		p.confirm = "clean"
		return nil
	}
	if e.problem != "" {
		p.note = e.problem
		return nil
	}
	if !e.Record.Archived.IsZero() {
		if key == "enter" || key == "u" {
			p.confirm = "restore"
		}
		if key == "x" {
			if time.Since(e.Record.Archived) < p.retention {
				p.note = "Recovery protected until " + e.Record.Archived.Add(p.retention).Local().Format("02 Jan 2006 15:04")
			} else {
				p.confirm = "purge"
			}
		}
		return nil
	}
	switch key {
	case "d":
		p.showDiff()
	case "x":
		if e.active {
			p.note = "Close panes using this worktree first"
		} else {
			p.confirm = "discard"
		}
	case "m", "enter", "s":
		if !p.merge {
			p.open()
			return nil
		}
		if err := e.Preview(p.selected, key == "s"); err != nil {
			p.note = errorText(err)
			return nil
		}
		p.confirm = "apply"
		if key == "s" {
			p.confirm = "squash"
		}
	case " ":
		if p.merge && len(e.Files) > 0 {
			name := e.Files[p.file].Path
			p.selected[name] = !p.selected[name]
			p.check()
		}
	case "a":
		if p.merge {
			all := p.selectedCount() == len(e.Files)
			for _, file := range e.Files {
				p.selected[file.Path] = !all
			}
			p.check()
		}
	}
	return nil
}

func (m *model) finishAction() tea.Cmd {
	p := m.trees
	action := p.confirm
	p.confirm = ""
	item := p.entries[p.index]
	r := item.Record
	var err error
	p.noteStyle = success
	switch action {
	case "apply", "squash":
		err = item.Integrate(p.selected, action == "squash")
		if err == nil {
			p.note = m.symbols("Applied to parent · unstaged")
			if action == "squash" {
				p.note = "Committed to parent"
			}
			if p.selectedCount() == len(item.Files) {
				if item.active {
					p.note += m.symbols(" · close agents with x")
				} else if m.settings().Worktrees.AutoCleanup {
					if latest, e := worktree.Load(r.ID()); e == nil && worktree.Reconcile([]worktree.Record{latest}, p.retention).Archived == 1 {
						p.note += m.symbols(" · Archived · u restores")
					} else {
						p.note += m.symbols(" · worktree kept")
					}
				} else {
					p.offer = true
				}
			}
		}
	case "discard", "archive":
		err = item.Archive(action == "discard", worktree.CheckUnused)
		p.note = m.symbols("Archived · u restores the checkout")
	case "restore":
		err = r.Restore()
		p.note = "Worktree restored"
	case "purge":
		err = r.Purge(m.Dir, p.retention)
		p.note = "Recovery removed"
	case "clean":
		count, kept := 0, 0
		var skipped []string
		for _, e := range p.entries {
			if !e.Record.Archived.IsZero() {
				continue
			}
			if e.active || e.problem != "" || len(e.Files) != 0 {
				kept++
				continue
			}
			if why := e.Archive(false, worktree.CheckUnused); why != nil {
				skipped = append(skipped, why.Error())
			} else {
				count++
			}
		}
		p.note = fmt.Sprintf("Archived %d safe worktrees, kept %d", count, kept+len(skipped))
		if len(skipped) > 0 {
			p.noteStyle = warning
			p.note += m.symbols(" · Skipped: ") + skipped[0]
		}
	default:
		err = errors.New("unknown action")
	}
	if err != nil {
		p.note, p.noteStyle = errorText(err), failure
		return nil
	}
	return m.loadTrees(r.Root, false)
}

func (p *treePage) protection() string {
	if p.retention == 24*time.Hour {
		return "Recovery stays protected for one day."
	}
	return fmt.Sprintf("Recovery stays protected for %d days.", p.retention/(24*time.Hour))
}

func diffStyle(line string) string {
	switch {
	case strings.HasPrefix(line, "+"):
		return success
	case strings.HasPrefix(line, "-"):
		return failure
	case strings.HasPrefix(line, "@@"):
		return accent
	}
	return "0"
}

func (p *treePage) view(d *dialogLayout) {
	width, rows, add := d.width, d.rows, d.add
	if p.loading {
		add(strongActivity, p.symbols("Checking worktrees…"))
		return
	}
	if p.diff != "" {
		diff := p.diffLines(width)
		d.hint("↑↓ / PgUp / PgDn scroll   Esc back")
		page := max(1, d.room()-1)
		start := max(0, min(p.offset, len(diff)-page))
		end := min(len(diff), start+page)
		add(heading, fmt.Sprintf(p.symbols("Diff    %d–%d of %d"), start+1, end, len(diff)))
		for _, s := range diff[start:end] {
			add(diffStyle(s), s)
		}
		return
	}
	if len(p.entries) == 0 {
		add(heading, "Worktrees")
		if p.noteStyle != failure {
			add("0", "No linked worktrees or recovery copies")
		}
		if p.note != "" {
			add(p.noteStyle, p.note)
		}
		d.hint("r refresh   Esc close")
		return
	}
	item := p.entries[p.index]
	r := item.Record
	if p.confirm != "" {
		prompt := map[string]string{
			"apply":   "Apply selected changes unstaged?",
			"squash":  "Apply and commit selected changes?",
			"archive": "Archive this integrated worktree?",
			"discard": "Archive this checkout including unmerged edits?",
			"restore": "Restore this branch and checkout?",
			"clean":   "Archive all safe, inactive worktrees here?",
			"purge":   "Permanently delete this recovery copy?",
		}
		style := strongWarning
		if p.confirm == "purge" {
			style = strongFailure
		}
		add(style, prompt[p.confirm])
		if p.confirm == "clean" {
			add("0", "Skips live, unmerged and unavailable worktrees.")
			add("0", p.protection())
		} else {
			add("1", r.Branch+"   "+r.Title)
			if p.confirm == "apply" || p.confirm == "squash" {
				add("0", fmt.Sprintf(p.symbols("%d files → %s"), p.selectedCount(), displayPath(r.Source)))
				add("0", "Parent branch   "+strings.TrimPrefix(r.ParentRef, "refs/heads/"))
			} else if r.Archived.IsZero() {
				add("0", displayPath(r.Root))
				add("0", p.protection())
			} else {
				add("0", displayPath(r.Backup()))
			}
		}
		if p.note != "" {
			add(p.noteStyle, p.note)
		}
		d.hint("y confirm   Esc cancel")
		return
	}
	if p.merge {
		add(heading, p.symbols("Merge changes   ·   ")+r.Title)
		add("0", r.Branch+p.symbols(" → ")+strings.TrimPrefix(r.ParentRef, "refs/heads/"))
		add("0", "Parent   "+displayPath(r.Source))
		add("1", fmt.Sprintf("%d of %d files selected", p.selectedCount(), len(item.Files)))
		if len(item.Files) == 0 {
			add("2", item.State())
		}
		start := max(0, p.file-max(1, rows-12)+1)
		for i := start; i < min(len(item.Files), start+max(1, rows-12)); i++ {
			f := item.Files[i]
			mark := " "
			if p.selected[f.Path] {
				mark = p.symbols("✓")
			}
			style := optionStyle(i == p.file, p.selected[f.Path])
			add(style, fmt.Sprintf("[%s] %s  %-12s %s", mark, f.Kind, p.symbols(f.Stats), f.Path))
		}
		if p.message != "" {
			add(warning, p.message)
		} else if len(item.Files) > 0 {
			add(success, p.symbols("✓ Patch applies cleanly"))
		}
		d.fitHint("↑↓ move   Space select   a all/none   d diff", "↑↓  Space select  a all/none  d diff")
		d.fitHint("Enter apply   s squash   x discard   Esc keep", "Enter apply  s squash  x discard  Esc")
	} else {
		var disk int64
		archived := 0
		for _, e := range p.entries {
			disk += max(0, e.size)
			if !e.Record.Archived.IsZero() {
				archived++
			}
		}
		add(heading, fmt.Sprintf(p.symbols("Worktrees · %d linked · %d archived · %s   ● in use   ○ inactive"), len(p.entries)-archived, archived, diskSize(disk)))
		start := max(0, p.index-max(1, rows-11)+1)
		for i := start; i < min(len(p.entries), start+max(1, rows-11)); i++ {
			e := p.entries[i]
			state := e.State()
			if e.Record.Requested && e.Record.Archived.IsZero() {
				state = "Review requested"
			}
			if e.problem != "" {
				state = "Unavailable"
				if e.Record.Common == "" {
					state = "Git only"
				}
			}
			if !e.Record.Archived.IsZero() {
				state = "Archived"
			}
			live := p.symbols("○")
			if e.active {
				live = p.symbols("●")
			}
			style := "0"
			switch state {
			case "Unavailable":
				style = failure
			case "Review requested", "Unmerged":
				style = warning
			case "Integrated":
				style = success
			case "Archived":
				style = "2"
			}
			d.body = append(d.body, p.fieldLine(i == p.index, style, live+" ", fmt.Sprintf("%-12s", state),
				fmt.Sprintf(" %3d %8s %4s  %s  %s  %s", len(e.Files), diskSize(e.size), treeAge(e.since), p.icon(e.Record.Provider), e.Record.ID(), e.Record.Title), width))
		}
		add("2", strings.Repeat(p.symbols("─"), max(1, width-1)))
		if !r.Archived.IsZero() {
			add("0", displayPath(r.Backup()))
			label := "Manual purge after "
			if r.Socket != "" && r.ArchiveDigest != "" && p.settings().Worktrees.AutoCleanup {
				label = "Auto-purge eligible after "
			}
			add("0", label+r.Archived.Add(p.retention).Local().Format("02 Jan 2006 15:04"))
			d.hint("u restore   x purge expired   Esc close")
		} else {
			add("0", displayPath(r.Root))
			if item.problem != "" {
				add(warning, item.problem)
				d.hint("↑↓ move")
			} else {
				add("0", p.symbols("→ ")+displayPath(r.Source)+"   "+strings.TrimPrefix(r.ParentRef, "refs/heads/"))
				d.hint("↑↓ move   m review   d diff   x discard")
			}
		}
		d.hint("c clean safe   r refresh   Esc close")
	}
	if p.note != "" && p.note != item.problem {
		add(p.noteStyle, p.note)
	}
}

func diskSize(n int64) string {
	switch {
	case n < 0:
		return "?"
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%d KiB", n/1024)
	}
}

func treeAge(since time.Time) string {
	if since.IsZero() {
		return "?"
	}
	d := max(0, time.Since(since))
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	case d >= time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
}
