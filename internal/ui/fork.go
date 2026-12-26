package ui

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"
	"github.com/varunshoor/aimux/internal/worktree"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type forkMenu struct {
	task                                         *handoffTask
	available                                    []string
	disabled                                     bool
	models                                       provider.Preferences
	picked                                       string
	source                                       agent.Agent
	origin, title, thread, target, excerpt, note string
	rawExcerpt, compactedExcerpt                 string
	compacted                                    bool
	handoff, shared, noRepo, building, review    bool
	offset                                       int
}

type forkReady struct {
	tree worktree.Checkout
	err  error
}

func (m *model) openFork(handoff bool) {
	i := m.Index(m.cursor)
	if i < 0 {
		m.noteStyle, m.note = warning, "Select an agent to fork"
		return
	}
	a := m.Agents[i]
	obs := m.observed[a.Pane]
	if _, ok := provider.Builtin(a.Provider).(provider.ActivityReader); ok {
		obs = agent.Inspect(a, a.Directory(m.Dir), obs)
	}
	id := provider.ThreadID(a.Provider, a.PID, obs.Thread, a.Thread)
	title := a.Fork.Title
	if title == "" {
		title = a.Label
		if title == "" {
			title = obs.Title
			if agent.ProjectTitle(title, m.Dir) {
				title = ""
			}
		}
		if title == "" {
			title = a.SavedTitle
			if agent.ProjectTitle(title, m.Dir) {
				title = ""
			}
		}
		if title == "" {
			title = "Conversation"
		}
	}
	f := &forkMenu{source: a, title: title, thread: id, handoff: handoff, shared: handoff, target: a.Provider}
	f.available = slices.DeleteFunc(slices.Clone(m.providers()), func(id string) bool {
		_, ok := m.Commands.Adapter(id).(provider.Handoff)
		return !ok
	})
	choices := f.choices()
	if len(choices) == 0 {
		m.noteStyle, m.note = warning, "No compatible provider installed"
		return
	}
	if !slices.Contains(choices, f.target) {
		f.target = choices[0]
	}
	if !m.settings().Worktrees.Enabled {
		f.shared, f.disabled = true, true
	} else if !handoff {
		if _, err := worktree.Git(a.Directory(m.Dir), nil, "rev-parse", "--show-toplevel"); err != nil && strings.Contains(strings.ToLower(err.Error()), "not a git repository") {
			// Only offer the current folder when Git positively reports no repo.
			// Other errors must not silently downgrade an isolated fork.
			f.shared, f.noRepo = true, true
		}
	}
	f.models, _ = provider.LoadPreferences(m.Dir)
	m.forkMenu = f
}

func (f *forkMenu) choices() []string {
	ids := f.available
	if ids == nil {
		ids = provider.Names
	}
	if !f.handoff {
		return ids
	}
	return slices.DeleteFunc(slices.Clone(ids), func(p string) bool { return p == f.source.Provider })
}

// A portable fork is a new interactive conversation. The excerpt is never
// passed through a shell or sent without the review action in forkKey.
func (f forkMenu) native(providerID string) bool {
	_, ok := provider.Builtin(providerID).(provider.NativeFork)
	return ok && !f.handoff && f.source.Provider == providerID && provider.SafeID.MatchString(f.thread)
}

func (f forkMenu) flags(dir string) []string {
	if f.native(f.target) {
		return provider.Builtin(f.target).(provider.NativeFork).ForkArgs(f.thread, dir)
	}
	if h, ok := provider.Builtin(f.target).(provider.Handoff); ok {
		return h.HandoffArgs(f.prompt())
	}
	return nil
}

func (m *model) forkKey(key string) tea.Cmd {
	f := m.forkMenu
	if f.building {
		return nil
	}
	if key == "esc" || key == "q" || key == "ctrl+c" {
		m.forkMenu = nil
		return nil
	}
	f.note = ""
	if f.review {
		switch key {
		case "left":
			f.review = false
			return nil
		case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
			page := m.reviewHeight()
			n := strings.Count(ansi.Hardwrap(f.excerpt, max(1, m.contentWidth()-1), true), "\n") + 1
			delta := map[string]int{"up": -1, "k": -1, "down": 1, "j": 1, "pgup": -page, "pgdown": page, "home": -f.offset, "end": n}[key]
			f.offset = max(0, min(f.offset+delta, n-page))
			return nil
		case "n":
			f.excerpt = ""
		case "enter":
			// Confirm the preview as shown. An empty excerpt supplies no prompt.
		default:
			return nil
		}
	} else {
		if key == " " && !f.handoff && !f.noRepo && !f.disabled {
			f.shared = !f.shared
			return nil
		}
		switch key {
		case "right", "l":
			m.picker = &modelPicker{prefs: f.models}
			return m.chooseModel(f.target)
		case "up", "k", "down", "j":
			list := f.choices()
			step := 1
			if key == "up" || key == "k" {
				step = -1
			}
			f.target = list[(slices.Index(list, f.target)+step+len(list))%len(list)]
			return nil
		case "enter":
			// Confirm the highlighted provider using the same path as its shortcut.
		default:
			i := slices.Index(shortcuts, key)
			if i < 0 {
				return nil
			}
			if f.handoff && provider.Names[i] == f.source.Provider {
				f.note = "Select a different provider"
				return nil
			}
			if !slices.Contains(f.choices(), provider.Names[i]) {
				f.note = "Provider unavailable"
				return nil
			}
			f.target = provider.Names[i]
		}
		if _, err := exec.LookPath(f.target); err != nil {
			f.note = "Missing " + f.target
			return nil
		}
		if !f.native(f.target) {
			f.loadExcerptWithPolicy(m.settings().Compaction.Policy())
			if f.handoff && f.excerpt != "" {
				if summary := checkoutContextSummary(f.source.Directory(m.Dir)); summary != "" {
					f.excerpt = summary + "\n\n" + f.excerpt
					if f.rawExcerpt != "" {
						f.rawExcerpt = summary + "\n\n" + f.rawExcerpt
					}
					if f.compactedExcerpt != "" {
						f.compactedExcerpt = summary + "\n\n" + f.compactedExcerpt
					}
				}
			}
			f.offset = 0
			f.review = true
			if f.handoff {
				m.prepareTask()
			}
			return nil
		}
	}
	f.building = true
	shared, source := f.shared, f.source.Directory(m.Dir)
	providerID, choice := f.target, f.models[f.target]
	return func() tea.Msg {
		if shared {
			return forkReady{tree: worktree.Checkout{Dir: source}}
		}
		w, err := worktree.Fork(source, providerID, choice)
		return forkReady{w, err}
	}
}

func (m *model) finishFork(result forkReady) {
	f := m.forkMenu
	if f == nil {
		return
	}
	f.building = false
	if result.err != nil {
		f.review = false
		f.note = errorText(result.err)
		return
	}
	w := result.tree
	if err := m.Refresh(); err != nil || m.Index(f.source.Pane) < 0 {
		f.note = "Source unavailable"
		f.review = false
		if err := w.Rollback(); err != nil {
			f.note = errorText(err)
			f.review = false
		}
		return
	}
	parent := m.Agents[m.Index(f.source.Pane)]
	first := parent.Fork.Group == ""
	if first {
		parent.Fork = agent.Lineage{Group: "group:" + parent.Pane, Title: f.title, Renamed: f.source.Label != "", Dir: parent.Directory(m.Dir)}
	}
	child := parent.Fork
	child.Handoff = f.handoff
	child.Dir = w.Dir
	child.Parent = parent.Pane
	child.Name = ""
	if w.Branch != "" {
		child.Branch = w.Branch
		child.Name = filepath.Base(w.Root)
	}
	err := w.Describe(f.title, f.target)
	if err == nil {
		err = m.Start(agent.Agent{Provider: f.target, Fork: child, Choice: f.models[f.target]}, f.flags(w.Dir))
	}
	if err != nil {
		f.note = errorText(err)
		f.review = false
		if err := w.Rollback(); err != nil {
			f.note = errorText(err)
			f.review = false
		}
		return
	}
	if f.picked == f.target {
		m.savePreference(f.target, f.models[f.target])
	}
	// Move the old conversation title onto the group only after successful
	// launch. Leave the original process, conversation and checkout intact.
	if first {
		err = tmux.Run("set-option", "-p", "-t", parent.Pane, "@aimux_fork", parent.Fork.Encode(),
			";", "set-option", "-pu", "-t", parent.Pane, "@aimux_label")
		if err != nil {
			f.note = errorText(err)
			f.review = false
		}
	}
	if f.note != "" {
		return
	}
	m.forkMenu = nil
	m.origin = ""
	m.sync()
	m.focusAgent(m.Active)
}

func (m *model) forkView(d *dialogLayout) {
	width, add := d.width, d.add
	f := m.forkMenu
	if f.building {
		add(strongActivity, "Starting "+provider.DisplayName(f.target)+m.symbols("…"))
		return
	}
	if f.review {
		if f.excerpt == "" {
			add(heading, "Start "+provider.DisplayName(f.target)+"?")
			add("0", m.dialogIntro(width))
			add(warning, "No conversation text available")
			d.action("Enter start without context")
			d.hint("Esc cancel")
			return
		}
		add(heading, "Share with "+provider.DisplayName(f.target)+"?")
		add("0", m.dialogIntro(width))
		add("2", f.origin)
		d.action("Enter sends this text")
		d.fitHint("↑↓ / PgUp / PgDn review   n start without text   Esc cancel", "↑↓ review  n start without text  Esc")
		d.warning = f.note
		wrapped := strings.Split(ansi.Hardwrap(f.excerpt, max(1, width-1), true), "\n")
		limit := m.reviewHeight()
		start := min(f.offset, max(0, len(wrapped)-limit))
		add("2", fmt.Sprintf(m.symbols("Lines %d–%d of %d"), start+1, min(len(wrapped), start+limit), len(wrapped)))
		for _, line := range wrapped[start:min(len(wrapped), start+limit)] {
			style := "0"
			if strings.HasPrefix(line, "User: ") {
				style = heading
			} else if strings.HasPrefix(line, "Assistant: ") {
				style = "1"
			}
			add(style, line)
		}
		return
	}
	if f.handoff {
		add(heading, "Hand off from "+provider.DisplayName(f.source.Provider))
	} else {
		add(heading, "Fork conversation")
	}
	action := "review"
	if f.native(f.target) {
		action = "fork"
	}
	hint := "Enter " + action + "   → models"
	if !f.handoff && !f.noRepo && !f.disabled {
		d.fitHint(hint+"   Space toggle   Esc cancel", "Enter "+action+" → models Space tree Esc")
	} else {
		d.hint(hint + "   Esc cancel")
	}
	choices := f.choices()
	extra := d.room() - len(choices) - 2 // checkout mode and path or explanation
	if extra > 0 {
		add("0", m.dialogIntro(width))
	}
	if extra > 1 {
		group := f.source.Fork
		if group.Group == "" {
			group.Title, group.Renamed = f.title, f.source.Label != ""
		}
		add("2", group.GroupLabel(m.Dir))
	}
	for _, p := range choices {
		mode := "Review text"
		if f.native(p) {
			mode = "Native fork"
		}
		style, cursor := "0", " "
		if p == f.target {
			style, cursor = selected, m.symbols("›")
		}
		name := f.models[p].Name()
		if p == "opencode" && f.models[p].ID != "" {
			name += m.symbols(" · mini")
		}
		add(style, fmt.Sprintf(m.symbols("%s %s  %s  %-10s %-12s %s ›"), cursor, shortcut(p), m.icon(p), provider.DisplayName(p), mode, name))
	}
	if f.handoff {
		add(strongWarning, m.symbols("Same checkout · original stays open"))
		add("0", displayPath(f.source.Directory(m.Dir)))
	} else if f.disabled {
		add(strongWarning, m.symbols("Shared folder · worktrees disabled"))
	} else if f.noRepo {
		add(strongWarning, m.symbols("Shared folder · outside Git"))
		add("0", displayPath(f.source.Directory(m.Dir)))
	} else if f.shared {
		add(strongWarning, "[ ] Share current folder")
	} else {
		add(strongSuccess, m.symbols("[✓] New Git worktree"))
		add("2", "Copies nonignored changes")
	}
	if f.note != "" {
		for _, line := range strings.Split(ansi.Hardwrap(termtext.Clean(f.note), max(1, width-1), true), "\n") {
			add(warning, line)
		}
	}
}
