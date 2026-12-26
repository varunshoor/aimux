package provider

import (
	"slices"
	"strings"
	"testing"
)

func TestCompactTranscript(t *testing.T) {
	short := []string{"User: Fix parser", "Assistant: Fixed in parser.go"}
	if got := CompactTranscript(short, 6000); got != "User: Fix parser\n\nAssistant: Fixed in parser.go" {
		t.Fatalf("short transcript altered: %q", got)
	}

	var long []string
	long = append(long, "User: Build the OAuth authentication flow")
	for i := 0; i < 40; i++ {
		long = append(long, "Assistant: "+strings.Repeat("intermediate details ", 15))
		long = append(long, "User: follow-up step "+strings.Repeat("x", 100))
	}
	long = append(long, "Assistant: Final state: all tests pass except token refresh.")

	got := CompactTranscript(long, 1800)
	if len(got) > 1800 {
		t.Fatalf("exceeded maxBytes: %d", len(got))
	}
	if !strings.Contains(got, "Build the OAuth authentication flow") {
		t.Fatalf("lost original request:\n%s", got)
	}
	if !strings.Contains(got, "earlier turns compacted") {
		t.Fatalf("missing compaction marker:\n%s", got)
	}
	if !strings.Contains(got, "Final state: all tests pass except token refresh.") {
		t.Fatalf("lost latest context:\n%s", got)
	}
}

func TestParseContextPercent(t *testing.T) {
	cases := map[string]int{
		"status bar · ctx 82% · Neon": 82,
		"Using 75% of context window": 75,
		"15% context remaining":       85,
		"Error: prompt is too long":   95,
		"Normal idle prompt":          -1,
	}
	for input, want := range cases {
		if got := ParseContextPercent(input); got != want {
			t.Errorf("ParseContextPercent(%q) = %d, want %d", input, got, want)
		}
	}
}

func TestCompactionEnv(t *testing.T) {
	policy := CompactionPolicy{Enabled: true, ThresholdPercent: 75}
	env := CompactionEnv("agy", []string{"PATH=/usr/bin"}, policy)
	if !slices.Contains(env, "AGY_CLI_AUTO_COMPACT_OVERRIDE=75%") {
		t.Fatalf("missing agy compact override: %v", env)
	}
	policy.AgyOverride = "300K"
	env = CompactionEnv("agy", env, policy)
	if !slices.Contains(env, "AGY_CLI_AUTO_COMPACT_OVERRIDE=300K") {
		t.Fatalf("did not replace agy compact override: %v", env)
	}
	if other := CompactionEnv("claude", []string{"PATH=/usr/bin"}, policy); len(other) != 1 {
		t.Fatalf("unexpected env change for claude: %v", other)
	}
}

func TestContextUtilization(t *testing.T) {
	u := Usage{Model: "gemini-4-neon", Breakdown: &TokenUsage{In: 150_000, Read: 50_000, Out: 5_000}}
	if got := ContextUtilization("agy", u, 200_000); got != 82 {
		t.Fatalf("got %d%%, want 82%%", got)
	}
	if got := CompactCommand("grok"); got != "/compact" {
		t.Fatalf("grok compact cmd: %q", got)
	}
}
