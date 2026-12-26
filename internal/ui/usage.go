package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/provider"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type usagePage struct {
	events    []provider.UsageEvent
	windowIdx int
	provider  string // "" means all providers
	offset    int
	loading   bool
	err       string
	now       time.Time
}

type usageLoaded struct {
	events []provider.UsageEvent
	now    time.Time
	err    error
}

func (m *model) openUsage() tea.Cmd {
	m.usage = &usagePage{loading: true}
	return m.loadUsage()
}

func (m *model) loadUsage() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		events, err := provider.CollectUsageEvents(ctx)
		return usageLoaded{events: events, now: time.Now(), err: err}
	}
}

func (p *usagePage) window() provider.UsageWindow {
	if p.windowIdx < 0 || p.windowIdx >= len(provider.UsageWindows) {
		return provider.Window7d
	}
	return provider.UsageWindows[p.windowIdx]
}

func (p *usagePage) providerChoices() []string {
	choices := []string{""}
	seen := map[string]bool{}
	for _, name := range provider.Names {
		seen[name] = true
		choices = append(choices, name)
	}
	for _, ev := range p.events {
		if ev.Provider != "" && !seen[ev.Provider] {
			seen[ev.Provider] = true
			choices = append(choices, ev.Provider)
		}
	}
	return choices
}

func (m *model) usageKey(key string) tea.Cmd {
	p := m.usage
	switch key {
	case "esc", "q", "U", "ctrl+c":
		m.usage = nil
		return nil
	}
	if p.loading {
		return nil
	}
	n := len(provider.UsageWindows)
	switch key {
	case "1", "2", "3", "4", "5":
		idx := int(key[0] - '1')
		if idx >= 0 && idx < n {
			p.windowIdx = idx
			p.offset = 0
		}
	case "left", "h", "shift+tab":
		p.windowIdx = (p.windowIdx + n - 1) % n
		p.offset = 0
	case "right", "l", "tab":
		p.windowIdx = (p.windowIdx + 1) % n
		p.offset = 0
	case "p":
		choices := p.providerChoices()
		cur := 0
		for i, c := range choices {
			if c == p.provider {
				cur = i
				break
			}
		}
		p.provider = choices[(cur+1)%len(choices)]
		p.offset = 0
	case "r":
		p.loading = true
		p.err = ""
		p.offset = 0
		return m.loadUsage()
	case "up", "k":
		p.offset = max(0, p.offset-1)
	case "down", "j":
		p.offset++
	case "pgup":
		p.offset = max(0, p.offset-max(1, m.rows-6))
	case "pgdown":
		p.offset += max(1, m.rows-6)
	case "home":
		p.offset = 0
	}
	return nil
}

func (m *model) usageLines(width int) []detailLine {
	p := m.usage
	var rows []detailLine
	add := func(style, text string) {
		rows = append(rows, detailLine{style, text})
	}
	now := p.now
	if now.IsZero() {
		now = time.Now()
	}

	tl := provider.BuildUsageTimeline(p.events, p.window(), now, p.provider)
	filterLabel := "All providers"
	if p.provider != "" {
		filterLabel = provider.DisplayName(p.provider)
	}
	span := "no data"
	if tl.Since != "" {
		span = tl.Since + m.symbols(" – ") + tl.Until
	}
	add("2", filterLabel+m.symbols(" · ")+span)

	// 5-window comparison strip
	var stripParts []string
	for _, win := range provider.UsageWindows {
		wt := provider.BuildUsageTimeline(p.events, win, now, p.provider)
		part := fmt.Sprintf("%s %s", win.Label(), provider.FormatTokens(wt.Total))
		if win == tl.Range {
			part = "[" + part + "]"
		}
		stripParts = append(stripParts, part)
	}
	add("0", strings.Join(stripParts, "  "))

	if tl.Total == 0 {
		add("0", "")
		add("2", "No local token usage recorded for this range.")
		return rows
	}

	add("0", "")
	add(heading, "Summary")
	add("1", fmt.Sprintf("Total %s   Sessions %d   Active %d/%dd   Avg/active %s",
		provider.FormatTokens(tl.Total),
		tl.Sessions,
		tl.ActiveDays,
		tl.TotalDays,
		provider.FormatTokens(tl.AvgPerActive),
	))
	if tl.PeakDay != "" {
		add("0", fmt.Sprintf("Peak  %s (%s)", tl.PeakDay, provider.FormatTokens(tl.PeakTokens)))
	}
	if tl.Usage.In > 0 || tl.Usage.Out > 0 || tl.Usage.Read > 0 || tl.Usage.Write > 0 {
		add("0", fmt.Sprintf("In %s   Out %s   Cache read %s   Cache write %s",
			provider.FormatTokens(tl.Usage.In),
			provider.FormatTokens(tl.Usage.Out),
			provider.FormatTokens(tl.Usage.Read),
			provider.FormatTokens(tl.Usage.Write),
		))
	}

	// Timeline bar chart
	add("0", "")
	add(heading, "Timeline ("+tl.RangeLabel+")")
	buckets := tl.Buckets(14)
	var maxTok int64
	for _, b := range buckets {
		if b.Total > maxTok {
			maxTok = b.Total
		}
	}
	fullChar, emptyChar := "█", "░"
	if m.settings().General.Icons == "ascii" {
		fullChar, emptyChar = "#", "."
	}
	barWidth := max(8, min(32, width-28))
	for _, b := range buckets {
		barLen := 0
		if maxTok > 0 && b.Total > 0 {
			barLen = max(1, int((b.Total*int64(barWidth)+maxTok/2)/maxTok))
			if barLen > barWidth {
				barLen = barWidth
			}
		}
		bar := strings.Repeat(fullChar, barLen) + strings.Repeat(emptyChar, barWidth-barLen)
		style := "0"
		if b.Total == maxTok && maxTok > 0 {
			style = accent
		} else if b.Total == 0 {
			style = "2"
		}
		add(style, fmt.Sprintf("%-13s  %s  %8s", b.Label, bar, provider.FormatTokens(b.Total)))
	}

	// Provider breakdown
	if len(tl.Providers) > 0 {
		add("0", "")
		add(heading, "Providers")
		pBarWidth := max(6, min(20, width-42))
		for _, ps := range tl.Providers {
			pct := 0.0
			if tl.Total > 0 {
				pct = float64(ps.Total) * 100 / float64(tl.Total)
			}
			barLen := 0
			if tl.Total > 0 && ps.Total > 0 {
				barLen = max(1, int((ps.Total*int64(pBarWidth)+tl.Total/2)/tl.Total))
				if barLen > pBarWidth {
					barLen = pBarWidth
				}
			}
			bar := strings.Repeat(fullChar, barLen) + strings.Repeat(emptyChar, pBarWidth-barLen)
			add("0", fmt.Sprintf("%s %-9s %8s (%4.1f%%)  %s  %d sess",
				m.icon(ps.Provider),
				provider.DisplayName(ps.Provider),
				provider.FormatTokens(ps.Total),
				pct,
				bar,
				ps.Sessions,
			))
		}
	}

	// Top models
	if len(tl.TopModels) > 0 {
		add("0", "")
		add(heading, "Top Models")
		limit := min(5, len(tl.TopModels))
		for _, mu := range tl.TopModels[:limit] {
			modelName := ansi.Truncate(mu.Model, max(12, width-28), m.symbols("…"))
			add("0", fmt.Sprintf("%-9s  %-28s  %8s",
				provider.DisplayName(mu.Provider),
				modelName,
				provider.FormatTokens(mu.Total),
			))
		}
	}

	var wrapped []detailLine
	for _, r := range rows {
		for _, s := range strings.Split(ansi.Hardwrap(r.text, max(1, width-1), true), "\n") {
			wrapped = append(wrapped, detailLine{r.style, s})
		}
	}
	return wrapped
}

func (m *model) usageView(d *dialogLayout) {
	p := m.usage
	// Render title + range tabs at top.
	var tabs []string
	for i, win := range provider.UsageWindows {
		label := fmt.Sprintf("%d:%s", i+1, win.Label())
		if i == p.windowIdx {
			label = "[" + label + "]"
		}
		tabs = append(tabs, label)
	}
	d.add(heading, "Token Usage Timeline   "+strings.Join(tabs, "  "))

	if p.loading {
		d.add(strongActivity, m.symbols("Scanning local provider token usage…"))
		d.hint("Esc cancel")
		return
	}
	if p.err != "" {
		d.add(failure, p.err)
		d.hint("r retry   Esc close")
		return
	}

	d.fitHint("← → / Tab window   p provider   ↑↓ scroll   r refresh   Esc close", "← → window  p provider  ↑↓  r  Esc")
	rows := m.usageLines(d.width)
	room := d.room()
	if room < 1 {
		room = 1
	}
	maxOff := max(0, len(rows)-room)
	if p.offset > maxOff {
		p.offset = maxOff
	}
	start := p.offset
	end := min(len(rows), start+room)
	for _, l := range rows[start:end] {
		d.add(l.style, l.text)
	}
}
