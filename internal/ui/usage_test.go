package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/varunshoor/aimux/internal/provider"

	"github.com/charmbracelet/x/ansi"
)

func TestUsageViewAndNavigation(t *testing.T) {
	now := time.Date(2026, 12, 26, 18, 0, 0, 0, time.UTC)
	events := []provider.UsageEvent{
		{
			Timestamp: now.AddDate(0, 0, -1),
			Provider:  "codex",
			Model:     "gpt-5-codex",
			SessionID: "c1",
			Usage:     provider.TokenUsage{In: 60000, Out: 15000, Read: 25000},
			Total:     100000,
		},
		{
			Timestamp: now.AddDate(0, 0, -45),
			Provider:  "claude",
			Model:     "claude-sonnet-4",
			SessionID: "s2",
			Usage:     provider.TokenUsage{In: 40000, Out: 10000},
			Total:     50000,
		},
		{
			Timestamp: now.AddDate(0, 0, -150),
			Provider:  "agy",
			Model:     "gemini-4-neon",
			SessionID: "a3",
			Usage:     provider.TokenUsage{In: 80000, Out: 20000},
			Total:     100000,
		},
	}

	m := model{
		modal: true,
		cols:  92,
		rows:  30,
		usage: &usagePage{
			events: events,
			now:    now,
		},
	}

	view7 := ansi.Strip(m.View())
	if !strings.Contains(view7, "Token Usage Timeline") || !strings.Contains(view7, "[1:7d]") || !strings.Contains(view7, "100.0K") {
		t.Fatalf("unexpected 7d usage view:\n%s", view7)
	}

	// Switch to 90d via key "3"
	m.usageKey("3")
	if m.usage.window() != provider.Window90d {
		t.Fatalf("expected 90d window, got %s", m.usage.window())
	}
	view90 := ansi.Strip(m.View())
	if !strings.Contains(view90, "[3:90d]") || !strings.Contains(view90, "150.0K") {
		t.Fatalf("unexpected 90d usage view:\n%s", view90)
	}

	// Switch to all-time via key "5"
	m.usageKey("5")
	if m.usage.window() != provider.WindowAll {
		t.Fatalf("expected all-time window, got %s", m.usage.window())
	}
	viewAll := ansi.Strip(m.View())
	if !strings.Contains(viewAll, "[5:all-time]") || !strings.Contains(viewAll, "250.0K") {
		t.Fatalf("unexpected all-time usage view:\n%s", viewAll)
	}

	// Cycle provider filter
	m.usageKey("p")
	if m.usage.provider == "" {
		t.Fatal("expected provider filter to advance from all")
	}

	// Close on Esc
	m.usageKey("esc")
	if m.usage != nil {
		t.Fatal("usage page should close on Esc")
	}
}
