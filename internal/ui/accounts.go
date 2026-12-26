package ui

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/provider"

	tea "github.com/charmbracelet/bubbletea"
)

type accountRow struct {
	account  provider.AgyAccount
	auth     provider.AuthSource
	quota    provider.AgyQuota
	cooldown time.Time
	active   bool
}

type accountPage struct {
	rows      []accountRow
	index     int
	loading   bool
	note      string
	noteStyle string
}

type accountsLoaded struct {
	rows []accountRow
}

func (m *model) openAccounts() tea.Cmd {
	m.accounts = &accountPage{loading: true, noteStyle: "0"}
	return m.loadAccounts()
}

func (m *model) loadAccounts() tea.Cmd {
	cfg := m.settings()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		accounts := provider.ResolveAgyAccounts(cfg.Agy.Accounts)
		active := provider.ActiveAgyAccount(cfg.Agy.Accounts, cfg.Agy.ActiveAccount)
		path, _ := exec.LookPath("agy")
		allow := cfg.AllowAPI("agy", false)
		rows := make([]accountRow, 0, len(accounts))
		for _, a := range accounts {
			row := accountRow{account: a, active: a.Name == active.Name}
			if until, ok := provider.AccountCooldown(a.Name); ok {
				row.cooldown = until
			}
			if path != "" {
				if env, err := provider.AgyAccountEnv(provider.Environment("agy", allow), a); err == nil {
					row.auth = provider.CheckAuth(ctx, "agy", path, "", env)
					if row.auth != provider.SignedOut {
						if q, err := provider.CheckAgyQuota(ctx, path, a, allow); err == nil {
							row.quota = q
						}
					}
				}
			}
			rows = append(rows, row)
		}
		return accountsLoaded{rows: rows}
	}
}

func (m *model) accountKey(key string) tea.Cmd {
	p := m.accounts
	if key == "esc" || key == "q" || key == "ctrl+c" {
		m.accounts = nil
		return nil
	}
	if p.loading {
		return nil
	}
	p.note = ""
	n := len(p.rows)
	if n == 0 {
		if key == "r" {
			p.loading = true
			return m.loadAccounts()
		}
		return nil
	}
	switch key {
	case "up", "k":
		p.index = (p.index + n - 1) % n
	case "down", "j":
		p.index = (p.index + 1) % n
	case "r":
		p.loading = true
		return m.loadAccounts()
	case "c":
		selected := p.rows[p.index].account
		if err := provider.ClearAgyAccountCooldown(selected.Name); err != nil {
			p.noteStyle, p.note = failure, errorText(err)
			return nil
		}
		p.loading = true
		return m.loadAccounts()
	case "enter":
		selected := p.rows[p.index].account
		if _, err := provider.SetActiveAgyAccount(selected.Name, m.settings().Agy.Accounts); err != nil {
			p.noteStyle, p.note = failure, errorText(err)
			return nil
		}
		m.accounts = nil
	case "s":
		selected := p.rows[p.index].account
		i := m.Index(m.cursor)
		if i < 0 || m.Agents[i].Provider != "agy" {
			p.noteStyle, p.note = warning, "Select an agy pane to hot-swap"
			return nil
		}
		if _, err := provider.SetActiveAgyAccount(selected.Name, m.settings().Agy.Accounts); err != nil {
			p.noteStyle, p.note = failure, errorText(err)
			return nil
		}
		if err := m.switchAgyPaneToAccount(m.Agents[i], selected, m.observed[m.Agents[i].Pane]); err != nil {
			p.noteStyle, p.note = failure, errorText(err)
			return nil
		}
		m.accounts = nil
	}
	return nil
}

func (m *model) accountView(d *dialogLayout) {
	add := d.add
	p := m.accounts
	add(heading, "agy Accounts")
	if p.loading {
		add(strongActivity, m.symbols("Checking agy accounts & quota…"))
		d.hint("Esc cancel")
		return
	}
	if len(p.rows) == 0 {
		add(warning, "No agy accounts configured")
		add("0", "Run: aimux accounts add <name>")
		d.hint("Esc close")
		return
	}
	for idx, row := range p.rows {
		mark := " "
		if row.active {
			mark = m.symbols("✓")
		}
		status := string(row.auth)
		if status == "" {
			status = "unverified"
		}
		if row.quota.SignedIn && row.quota.HasGemini {
			status = fmt.Sprintf("5h %.0f%% · wk %.0f%%", row.quota.Gemini5h*100, row.quota.GeminiWeekly*100)
		}
		if !row.cooldown.IsZero() && row.cooldown.After(time.Now()) {
			status += " · cooldown"
		}
		style := optionStyle(idx == p.index, row.active)
		add(style, fmt.Sprintf("%s  %-14s %s", mark, row.account.Name, status))
	}
	add("2", strings.Repeat(m.symbols("─"), max(1, d.width-1)))
	add("0", "Add more: aimux accounts add <name>")
	if p.note != "" {
		add(p.noteStyle, p.note)
	}
	canSwap := false
	if i := m.Index(m.cursor); i >= 0 && m.Agents[i].Provider == "agy" {
		canSwap = true
	}
	if canSwap {
		d.fitHint("Enter set active   s swap pane w/ context   c clear cooldown   r refresh   Esc", "Enter active  s swap  r refresh  Esc")
	} else {
		d.fitHint("Enter set active   c clear cooldown   r refresh   Esc close", "Enter active  r refresh  Esc")
	}
}
