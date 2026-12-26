package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/varunshoor/aimux/internal/provider"
)

func TestWriteUsageReportTextAndJSON(t *testing.T) {
	now := time.Date(2026, 12, 26, 18, 0, 0, 0, time.UTC)
	events := []provider.UsageEvent{
		{
			Timestamp: now.AddDate(0, 0, -1),
			Provider:  "codex",
			Model:     "gpt-5-codex",
			SessionID: "s1",
			Usage:     provider.TokenUsage{In: 50000, Out: 10000, Read: 40000},
			Total:     100000,
		},
		{
			Timestamp: now.AddDate(0, 0, -20),
			Provider:  "claude",
			Model:     "claude-sonnet-4",
			SessionID: "s2",
			Usage:     provider.TokenUsage{In: 20000, Out: 5000},
			Total:     25000,
		},
		{
			Timestamp: now.AddDate(0, 0, -120),
			Provider:  "agy",
			Model:     "gemini-4-neon",
			SessionID: "s3",
			Usage:     provider.TokenUsage{In: 80000, Out: 20000},
			Total:     100000,
		},
	}

	var buf bytes.Buffer
	if err := writeUsageReport(&buf, events, provider.Window30d, "", false, false, now); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"7d", "30d", "90d", "180d", "all-time", "== 30d", "Codex", "Claude", "gpt-5-codex"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in text report:\n%s", want, out)
		}
	}

	buf.Reset()
	if err := writeUsageReport(&buf, events, provider.Window7d, "", true, true, now); err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Windows []provider.UsageTimeline `json:"windows"`
	}
	if err := json.Unmarshal(buf.Bytes(), &payload); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, buf.String())
	}
	if len(payload.Windows) != 5 {
		t.Fatalf("expected 5 windows, got %d", len(payload.Windows))
	}
	if payload.Windows[0].Total != 100000 || payload.Windows[1].Total != 125000 || payload.Windows[3].Total != 225000 || payload.Windows[4].Total != 225000 {
		t.Fatalf("unexpected window totals: %+v", payload.Windows)
	}
}

func TestRunUsageHelpAndErrors(t *testing.T) {
	var buf bytes.Buffer
	if err := runUsage([]string{"--help"}, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "aimux usage") {
		t.Fatalf("unexpected help output: %s", buf.String())
	}
	if err := runUsage([]string{"bogus"}, &buf); err == nil {
		t.Fatal("expected error for unknown window")
	}
	if err := runUsage([]string{"--unknown"}, &buf); err == nil {
		t.Fatal("expected error for unknown flag")
	}
}
