package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/delegate"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/store"
	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"
	"github.com/varunshoor/aimux/internal/worktree"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type detailLine struct{ style, text string }

type detailPage struct {
	rows   []detailLine
	keys   bool
	offset int
}

type detailResult struct {
	page *detailPage
	rows []detailLine
}

func (p *detailPage) add(style, text string) {
	p.rows = append(p.rows, detailLine{style, termtext.Clean(text)})
}

func (p *detailPage) field(label, value string) {
	if value != "" {
		p.add("2", label)
		p.add("0", value)
	}
}

func (m *model) openDetails() tea.Cmd {
	p := &detailPage{}
	m.details = p
	i := m.Index(m.cursor)
	if i < 0 {
		for j, a := range m.Agents {
			if a.Fork.Group == "" || a.Fork.Group != m.cursor && a.Fork.Swarm != m.cursor {
				continue
			}
			if len(p.rows) == 0 {
				p.add(heading, "Conversation")
				p.add("1", a.Fork.Title)
			}
			p.field(m.memberName(j), a.Directory(m.Dir))
		}
		if len(p.rows) == 0 {
			p.keys = true
		}
		return nil
	}
	a := m.Agents[i]
	dir := a.Directory(m.Dir)
	title := m.agentTitle(i)
	o := m.observed[a.Pane]
	parent := ""
	if a.Fork.Parent != "" {
		parent = "Closed agent"
		if j := m.Index(a.Fork.Parent); j >= 0 {
			parent = m.memberName(j)
		}
	}
	p.add("2", m.symbols("Reading details…"))
	return func() tea.Msg {
		var info detailPage
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		o = agent.Inspect(a, dir, o)
		id := provider.ThreadID(a.Provider, a.PID, o.Thread, a.Thread)
		if o.Status == "" {
			o.Status = "Starting"
		}
		info.add(heading, m.icon(a.Provider)+" "+provider.DisplayName(a.Provider)+"  "+m.icon(o.Status)+" "+o.Status)
		info.add("1", title)
		conversation := o.Title
		if conversation == "" || agent.ProjectTitle(conversation, m.Dir) {
			conversation = a.SavedTitle
		}
		if conversation != title && conversation != a.Fork.Title && !agent.ProjectTitle(conversation, m.Dir) {
			info.field("Conversation", conversation)
		}
		if id, err := tmux.Output("show-options", "-pqv", "-t", a.Pane, "@aimux_model"); err == nil {
			info.field("Launch model", id)
		}
		if effort, err := tmux.Output("show-options", "-pqv", "-t", a.Pane, "@aimux_effort"); err == nil {
			info.field("Launch effort", effort)
		}
		if a.Provider == "agy" {
			acct := a.Account
			if acct == "" {
				acct, _ = tmux.Output("show-options", "-pqv", "-t", a.Pane, "@aimux_account")
			}
			if acct != "" {
				info.field("Account", acct)
			}
		}
		if o.ContextPercent >= 0 && o.ContextPercent <= 100 && (o.ContextPercent > 0 || o.LimitReached) {
			info.field("Context", fmt.Sprintf("%d%%", o.ContextPercent))
		}
		if o.LimitReached {
			info.field("Quota", "Limit reached")
		}
		info.field("Group", a.Fork.Title)
		if a.JobState != "" {
			if a.Fork.TaskKey != "" {
				info.field("Task", "t to view result or revise")
			} else {
				info.field("Delegated by", parent)
			}
			info.field("Job", a.JobState)
			if a.Activity != "" {
				info.field("Activity", delegate.FirstActivity(a.Activity))
			}
		} else if a.Fork.Handoff {
			info.field("Handed off from", parent)
		} else {
			info.field("Forked from", parent)
		}
		info.gitDetails(dir)
		if _, ok := provider.Builtin(a.Provider).(provider.UsageReader); ok {
			info.add(heading, "Usage")
			info.usage(ctx, a.Provider, id)
		}
		if a.Provider == "agy" {
			acctName := a.Account
			if acctName == "" {
				acctName = provider.ActiveAgyAccount(m.settings().Agy.Accounts, m.settings().Agy.ActiveAccount).Name
			}
			for _, acct := range provider.ResolveAgyAccounts(m.settings().Agy.Accounts) {
				if acct.Name == acctName {
					if q, err := provider.CheckAgyQuota(ctx, "", acct, m.settings().AllowAPI("agy", false)); err == nil && q.SignedIn {
						if q.HasGemini {
							info.add("0", fmt.Sprintf("Gemini quota  5h %.0f%%  wk %.0f%%", q.Gemini5h*100, q.GeminiWeekly*100))
						}
						if q.Has3P {
							info.add("0", fmt.Sprintf("3P quota      5h %.0f%%  wk %.0f%%", q.ThirdParty5h*100, q.ThirdPartyWk*100))
						}
					}
					break
				}
			}
		}
		info.add(heading, "Process")
		info.field("Session ID", id)
		if a.PID != "" {
			info.add("0", "PID "+a.PID)
			b, err := exec.CommandContext(ctx, "ps", "-p", a.PID, "-o", "etime=,pcpu=,rss=").Output()
			if parts := strings.Fields(string(b)); err == nil && len(parts) == 3 {
				info.add("0", "Elapsed "+parts[0])
				mem, _ := strconv.Atoi(parts[2])
				info.add("0", fmt.Sprintf("CPU %s%%  RSS %d MiB", parts[1], mem/1024))
			}
		}
		return detailResult{p, info.rows}
	}
}

func displayPath(path string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(path, home+"/") {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}

func (p *detailPage) gitDetails(dir string) {
	top, err := worktree.Git(dir, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		p.field("Directory", dir)
		p.add("2", "No Git checkout")
		return
	}
	root := strings.TrimSuffix(string(top), "\n")
	p.add(heading, "Worktree")
	branch, _ := worktree.Git(root, nil, "branch", "--show-current")
	name := strings.TrimSpace(string(branch))
	if name == "" {
		name = "Detached HEAD"
	}
	p.add("1", name)
	if head, err := worktree.Git(root, nil, "rev-parse", "--short", "HEAD"); err == nil {
		p.add("0", "HEAD "+strings.TrimSpace(string(head)))
	}
	if status, err := worktree.Git(root, nil, "status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all"); err == nil {
		staged, dirty, untracked := 0, 0, 0
		for entry := range strings.SplitSeq(string(status), "\x00") {
			if len(entry) < 2 {
				continue
			}
			if entry[:2] == "??" {
				untracked++
				continue
			}
			if entry[0] != ' ' {
				staged++
			}
			if entry[1] != ' ' {
				dirty++
			}
		}
		if staged+dirty+untracked == 0 {
			p.add(success, "Clean")
		} else {
			p.add(warning, fmt.Sprintf("%d staged / %d unstaged", staged, dirty))
			p.add(warning, fmt.Sprintf("%d untracked", untracked))
		}
	} else {
		p.add("2", "Git status unavailable")
	}
	p.field("Path", displayPath(root))
	if !store.SameDir(dir, root) {
		p.field("Agent directory", displayPath(dir))
	}
	if common, err := worktree.Git(root, nil, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil {
		repo := filepath.Dir(strings.TrimSuffix(string(common), "\n"))
		if !store.SameDir(root, repo) {
			p.field("Main repository", displayPath(repo))
		}
	}
}

func (p *detailPage) usage(ctx context.Context, providerID, id string) {
	reader, ok := provider.Builtin(providerID).(provider.UsageReader)
	if ok {
		if usage, found := reader.Usage(ctx, id); found {
			if usage.Model != "" {
				p.add("0", usage.Model)
			}
			if u := usage.Breakdown; u != nil {
				p.add("0", fmt.Sprintf("Input  %d", u.In))
				p.add("0", fmt.Sprintf("Output %d", u.Out))
				p.add("0", fmt.Sprintf("Cache read  %d", u.Read))
				p.add("0", fmt.Sprintf("Cache write %d", u.Write))
			} else {
				p.add("0", fmt.Sprintf("Tokens %d", usage.Total))
			}
			return
		}
	}
	p.add("2", "Tokens unavailable")
}

func (m *model) detailLines(width int) []detailLine {
	p := m.details
	rows := p.rows
	if p.keys {
		rows = m.help()
	}
	var out []detailLine
	for i := 0; i < len(rows); i++ {
		line := rows[i]
		if width >= 54 && line.style == "2" && i+1 < len(rows) && rows[i+1].style == "0" && ansi.StringWidth(line.text) < 20 {
			i++
			line = detailLine{"0", fmt.Sprintf("%-20s%s", line.text, rows[i].text)}
		}
		if line.style == heading && width >= 54 && i > 0 {
			out = append(out, detailLine{"0", ""})
		}
		for _, s := range strings.Split(ansi.Hardwrap(line.text, max(1, width-1), true), "\n") {
			out = append(out, detailLine{line.style, s})
		}
	}
	return out
}

func (m *model) detailKey(key string) tea.Cmd {
	p := m.details
	switch key {
	case "esc", "?", "q", "ctrl+c":
		m.details = nil
	case "tab":
		p.keys = !p.keys
		p.offset = 0
	case "up", "k":
		p.offset = max(0, p.offset-1)
	case "down", "j":
		p.offset++
	case "pgdown":
		p.offset += max(1, m.detailHeight()-1)
	case "pgup":
		p.offset = max(0, p.offset-max(1, m.detailHeight()-1))
	case "r":
		return m.openDetails()
	}
	if m.details != nil {
		p.offset = min(p.offset, max(0, len(m.detailLines(m.contentWidth()))-m.detailHeight()))
	}
	return nil
}

func (m *model) detailHeight() int {
	// Project, divider and either one or two shortcut lines.
	if m.contentWidth() < 54 {
		return max(1, m.rows-4)
	}
	return max(1, m.rows-3)
}

func (m *model) detailView(d *dialogLayout) {
	width, add := d.width, d.add
	p := m.details
	rows := m.detailLines(width)
	start := min(p.offset, max(0, len(rows)-m.detailHeight()))
	end := min(len(rows), start+m.detailHeight())
	for _, l := range rows[start:end] {
		add(l.style, l.text)
	}
	hint := "Tab keys"
	if p.keys {
		hint = "Tab info"
	}
	if width >= 54 {
		d.hint(fmt.Sprintf("↑↓ %d/%d    %s    r refresh    ? close", end, len(rows), hint))
		return
	}
	d.hint(fmt.Sprintf("↑↓ %d/%d  %s", end, len(rows), hint))
	d.hint("r refresh    ? close")
}
