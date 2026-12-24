package ui

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/worktree"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestAppearance(t *testing.T) {
	cfg := config.Defaults()
	cfg.Theme.Accent = "#3498db"
	cfg.Theme.Selection = "underline"
	m := model{appearance: appearance{&cfg}, cols: 28, rows: 16, cursor: "%2", observed: agent.Observations{"%2": {Status: "Input"}}}
	m.SidebarFocused = true
	l := agent.Lineage{Group: "group:%1", Title: "One"}
	m.Agents = []agent.Agent{{Provider: "claude", Pane: "%1", Fork: l}, {Provider: "codex", Pane: "%2", Fork: l}}
	if view := m.View(); !strings.Contains(view, "\033[1;38;2;52;152;219m") || !strings.Contains(view, "\033[1;4m") || strings.Contains(view, "\uf069") {
		t.Fatal(view)
	}
	cfg.General.Icons = "nerd"
	if !strings.Contains(m.View(), "\uf069") {
		t.Error("missing legacy icons")
	}
	cfg.General.Icons = "ascii"
	check := func(view string) {
		t.Helper()
		for _, r := range ansi.Strip(view) {
			if r > 127 {
				t.Errorf("unexpected %q in %q", r, view)
			}
		}
	}
	check(m.View())
	m.modal = true
	m.picker = &modelPicker{}
	check(m.View())
	m.picker = nil
	m.details = &detailPage{keys: true}
	check(m.View())
	check((&globalInbox{appearance: m.appearance, cols: 45, height: 12, rows: []inboxEntry{{provider: "agy", notice: notice{State: "Error"}}}}).View())
	m.details = nil
	m.modal = false
	m.Agents[1].Fork.Name = "長い名前-日本語-高-456"
	m.Agents[1].Fork.Branch = "aimux/" + m.Agents[1].Fork.Name
	for _, cols := range []int{50, 17, 3, 1, 28, 12, 40} {
		m.cols = cols
		for _, line := range strings.Split(m.View(), "\n") {
			if ansi.StringWidth(line) > cols {
				t.Fatalf("%d: %q", cols, line)
			}
		}
	}
	if got := ansi.Strip(m.agentLine(1, 19, "")); !strings.Contains(got, "456") {
		t.Error(got)
	}
}

func TestStartBanner(t *testing.T) {
	cfg := config.Defaults()
	m := model{appearance: appearance{&cfg}, cols: 100, rows: 30}
	m.Dir = "/project/app"
	view := func() string { return ansi.Strip(m.View()) }
	for _, icons := range []string{"unicode", "nerd", "ascii"} {
		cfg.General.Icons = icons
		got := view()
		rows := strings.Split(strings.TrimSpace(got), "\n")
		if icons == "ascii" {
			if rows[0] != "A I M U X" || len(got) != utf8.RuneCountInString(got) {
				t.Fatalf("unexpected ASCII banner:\n%s", got)
			}
		} else if rows[0] != "⣎⣱ ⢹⠁ ⡷⢾ ⡇⢸ ⢣⡜" || strings.TrimSpace(rows[1]) != "⠇⠸ ⠼⠄ ⠇⠸ ⠣⠜ ⠎⠱" ||
			strings.TrimSpace(rows[2]) != "" || strings.TrimSpace(rows[3]) != "app" {
			t.Fatalf("expected wordmark above project name:\n%s", got)
		}
	}
	cfg.General.Icons = "unicode"
	for _, size := range [][2]int{{100, 15}, {14, 32}} {
		m.cols, m.rows = size[0], size[1]
		if got := view(); strings.Contains(got, "⣎⣱") || !strings.Contains(got, "app") {
			t.Fatalf("banner should yield to the controls at %v:\n%s", size, got)
		}
	}
	m.cols, m.rows = 100, 30
	m.Agents = []agent.Agent{{Provider: "codex", Pane: "%1"}}
	if strings.Contains(view(), "⣎⣱") {
		t.Fatal("wordmark should only appear on the start screen")
	}
}

func TestWorktreeIcon(t *testing.T) {
	cfg := config.Defaults()
	m := model{appearance: appearance{&cfg}, observed: agent.Observations{"%2": {Status: "Idle"}}}
	m.Agents = []agent.Agent{
		{Pane: "%1", Provider: "claude", Fork: agent.Lineage{Group: "group:%1", Dir: "/project"}},
		{Pane: "%2", Provider: "codex", Label: "Review", Fork: agent.Lineage{Group: "group:%1", Branch: "aimux/review"}},
	}
	for mode, icon := range map[string]string{"unicode": "⎇", "ascii": "W", "nerd": "\uf126"} {
		cfg.General.Icons = mode
		if got := ansi.Strip(m.agentLine(0, 28, "")); strings.Contains(got, icon) {
			t.Errorf("%s marked the original checkout: %q", mode, got)
		}
		for _, cursor := range []string{"%1", "%2"} {
			m.cursor = cursor
			got := ansi.Strip(m.agentLine(1, 28, ""))
			if !strings.Contains(got, m.icon("Idle")+" "+icon+" Review") || ansi.StringWidth(got) > 28 {
				t.Errorf("%s missing worktree or status: %q", mode, got)
			}
		}
	}
}

func TestPickerAvailability(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	m := model{available: []string{"codex", "custom.other"}, cols: 60, rows: 18, modal: true}
	m.Commands = provider.Commands{"other": {Executable: "example"}}
	m.Dir = t.TempDir()
	if err := provider.RememberModel(m.Dir, "agy", provider.Choice{}); err != nil {
		t.Fatal(err)
	}
	m.newPicker()
	if got := m.View(); strings.Contains(got, "Claude") || !strings.Contains(got, "d  D  Codex") || !strings.Contains(got, "Interactive only") {
		t.Fatal(got)
	}
	m.pickerKey("down", nil)
	if m.pickerKey("right", nil) != nil || m.picker.provider != "" {
		t.Fatal("custom model picker opened")
	}
	m.tasks = &taskPage{}
	m.newPicker()
	if strings.Contains(m.View(), "other") {
		t.Fatal("custom command in worker list")
	}
	m.available = []string{}
	m.newPicker()
	m.pickerKey("enter", nil)
	if !strings.Contains(m.View(), "Install") {
		t.Fatal(m.View())
	}
}

func TestDisabledWorktrees(t *testing.T) {
	cfg := config.Defaults()
	cfg.Worktrees.Enabled = false
	m := model{appearance: appearance{&cfg}, cursor: "%1", tasks: &taskPage{mode: "edit", shared: true}}
	m.Agents = []agent.Agent{{Pane: "%1", Provider: "agy"}}
	m.openFork(false)
	m.forkKey(" ")
	m.taskKey(tea.KeyMsg{Type: tea.KeyCtrlW})
	if !m.forkMenu.shared || !m.tasks.shared || m.launchPopup("swarm") != nil {
		t.Fatal("isolation enabled")
	}
}

func TestPurgeRequiresConfirmation(t *testing.T) {
	r := worktree.Record{Archived: time.Now().Add(-10 * 24 * time.Hour)}
	p := &treePage{entries: []treeEntry{{Review: worktree.Review{Record: r}}}, retention: 14 * 24 * time.Hour}
	m := model{trees: p}
	m.treeKey("x")
	if p.confirm != "" || !strings.Contains(p.note, "protected") {
		t.Fatal(p)
	}
	p.retention = 3 * 24 * time.Hour
	m.treeKey("x")
	if p.confirm != "purge" {
		t.Fatal(p)
	}
	m.treeKey("enter")
	if p.confirm != "purge" {
		t.Error("Enter must not purge")
	}
	m.treeKey("n")
	if p.confirm != "" {
		t.Fatal("failed to cancel")
	}
}

func TestKeyHints(t *testing.T) {
	b := parseBindings("C-b", "bind-key -T prefix z resize-pane -Z\nbind-key -T prefix F12 switch-client -T aimux")
	if b.hint("zoom") != "Ctrl+b z" || b.hint("i") != "Ctrl+b F12 i" {
		t.Fatal(b)
	}
	b = parseBindings("C-a", "bind-key -T prefix m resize-pane -Z\nbind-key -T prefix i if-shell -F '#{@aimux_pending}' ...")
	if b.hint("zoom") != "Ctrl+a m" || b.hint("i") != "Ctrl+a i" || b.hint("n") != "" {
		t.Fatal(b)
	}
}

func TestCycleShortcuts(t *testing.T) {
	for _, tc := range []struct{ prefix, rows, prev, next string }{
		{"C-a", "bind-key -T prefix [ if-shell @aimux_sidebar F6\nbind-key -T prefix ] if-shell @aimux_sidebar F7", "Ctrl+a [", "Ctrl+a ]"},
		{"C-b", "bind-key -T prefix F12 switch-client -T aimux", "Ctrl+b F12 [", "Ctrl+b F12 ]"},
		{"C-b", "bind-key -T prefix [ copy-mode\nbind-key -T prefix ] paste-buffer", "", ""},
	} {
		m := model{cols: 100, rows: 30, bindings: parseBindings(tc.prefix, tc.rows)}
		view := strings.Join(strings.Fields(ansi.Strip(m.View())), " ")
		if tc.prev == "" {
			if !strings.Contains(view, "[ ] Cycle in sidebar") || strings.Contains(view, "Ctrl+b [") {
				t.Fatal(view)
			}
		} else if !strings.Contains(view, tc.prev+" Previous agent") || !strings.Contains(view, tc.next+" Next agent") {
			t.Fatal(view)
		}
	}
}

func TestSidebarRepaintsFooter(t *testing.T) {
	m := model{cols: 28, cursor: "%2"}
	m.Agents = []agent.Agent{
		{Provider: "claude", Pane: "%1"},
		{Provider: "agy", Pane: "%2", JobState: "running", Fork: agent.Lineage{Swarm: "swarm:1", SwarmName: "swarm-1", Parent: "%1"}},
	}
	for _, rows := range []int{24, 25, 16, 50, 24} {
		m.rows = rows
		m.standalone = !m.standalone
		view := ansi.Strip(m.View())
		if strings.Contains(view, "Ctrl+C detach") != m.standalone {
			t.Fatalf("incorrect detach hint\n%s", view)
		}
		lines := strings.Split(view, "\n")
		if len(lines) != rows || strings.Count(view, "q quit") != 1 || !strings.Contains(lines[rows-1], "q quit") {
			t.Fatalf("incorrect footer after resize to %d rows\n%s", rows, view)
		}
	}
}
