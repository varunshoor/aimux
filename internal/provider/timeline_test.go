package provider

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestParseUsageWindow(t *testing.T) {
	cases := map[string]UsageWindow{
		"":         Window7d,
		"7d":       Window7d,
		"30d":      Window30d,
		"90d":      Window90d,
		"180d":     Window180d,
		"all":      WindowAll,
		"all-time": WindowAll,
		"ALL-TIME": WindowAll,
	}
	for input, want := range cases {
		got, err := ParseUsageWindow(input)
		if err != nil || got != want {
			t.Fatalf("ParseUsageWindow(%q) = (%q, %v), want %q", input, got, err, want)
		}
	}
	if _, err := ParseUsageWindow("14d"); err == nil {
		t.Fatal("expected error for unsupported window 14d")
	}
}

func TestFormatTokens(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0"},
		{850, "850"},
		{1500, "1.5K"},
		{125400, "125.4K"},
		{2450000, "2.45M"},
		{108400000, "108.4M"},
		{1250000000, "1.25B"},
	}
	for _, tc := range cases {
		if got := FormatTokens(tc.in); got != tc.want {
			t.Fatalf("FormatTokens(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCollectUsageEventsAcrossProviders(t *testing.T) {
	home := t.TempDir()
	claudeDir := filepath.Join(home, ".claude")
	codexDir := filepath.Join(home, ".codex")
	xdgData := filepath.Join(home, ".local", "share")
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	t.Setenv("CODEX_HOME", codexDir)
	t.Setenv("XDG_DATA_HOME", xdgData)
	t.Setenv("OPENCODE_DATA", "")

	// 1. Claude JSONL (dedup by message.id, ignore sidechain & zero-usage)
	claudeProj := filepath.Join(claudeDir, "projects", "-tmp-demo")
	if err := os.MkdirAll(claudeProj, 0700); err != nil {
		t.Fatal(err)
	}
	claudeData := `{"type":"assistant","timestamp":"2026-12-26T10:00:00Z","sessionId":"s1","message":{"id":"m1","model":"claude-sonnet-4","usage":{"input_tokens":100,"output_tokens":5}}}
{"type":"assistant","timestamp":"2026-12-26T10:00:05Z","sessionId":"s1","message":{"id":"m1","model":"claude-sonnet-4","usage":{"input_tokens":100,"output_tokens":50,"cache_read_input_tokens":200,"cache_creation_input_tokens":25}}}
{"type":"assistant","timestamp":"2026-12-26T10:01:00Z","sessionId":"s1","isSidechain":true,"message":{"id":"m2","model":"claude-sonnet-4","usage":{"input_tokens":999}}}
{"type":"assistant","timestamp":"2026-12-26T10:02:00Z","sessionId":"s1","message":{"id":"m3","model":"<synthetic>","usage":{"input_tokens":0,"output_tokens":0}}}
`
	if err := os.WriteFile(filepath.Join(claudeProj, "s1.jsonl"), []byte(claudeData), 0600); err != nil {
		t.Fatal(err)
	}

	// 2. Codex rollout JSONL (dedup identical totals, don't double-count cached_input_tokens) + SQLite fallback thread
	codexSess := filepath.Join(codexDir, "sessions", "2026", "12", "25")
	if err := os.MkdirAll(codexSess, 0700); err != nil {
		t.Fatal(err)
	}
	rolloutID := "01a2ad3d-f491-7f91-a51e-354d8f03feb6"
	rolloutData := `{"timestamp":"2026-12-25T12:00:00Z","type":"turn_context","payload":{"model":"gpt-5-codex"}}
{"timestamp":"2026-12-25T12:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":400,"output_tokens":100,"total_tokens":1100},"last_token_usage":{"input_tokens":1000,"cached_input_tokens":400,"output_tokens":100,"total_tokens":1100}}}}
{"timestamp":"2026-12-25T12:00:06Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":400,"output_tokens":100,"total_tokens":1100},"last_token_usage":{"input_tokens":1000,"cached_input_tokens":400,"output_tokens":100,"total_tokens":1100}}}}
{"timestamp":"2026-12-25T12:05:00Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1500,"cached_input_tokens":600,"output_tokens":150,"total_tokens":1650},"last_token_usage":{"input_tokens":500,"cached_input_tokens":200,"output_tokens":50,"total_tokens":550}}}}
`
	if err := os.WriteFile(filepath.Join(codexSess, "rollout-2026-12-25T12-00-00-"+rolloutID+".jsonl"), []byte(rolloutData), 0600); err != nil {
		t.Fatal(err)
	}
	// Duplicate rollout in archived_sessions must not be double-counted.
	codexArchived := filepath.Join(codexDir, "archived_sessions")
	if err := os.MkdirAll(codexArchived, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexArchived, "rollout-2026-12-25T12-00-00-"+rolloutID+".jsonl"), []byte(rolloutData), 0600); err != nil {
		t.Fatal(err)
	}

	hasSQLite := false
	if _, err := exec.LookPath("sqlite3"); err == nil {
		hasSQLite = true
		codexDB := filepath.Join(codexDir, "state_5.sqlite")
		ts := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC).Unix()
		sql := `CREATE TABLE threads(id TEXT PRIMARY KEY, model TEXT, tokens_used INTEGER, created_at INTEGER, updated_at INTEGER);
INSERT INTO threads VALUES ('` + rolloutID + `', 'gpt-5-codex', 1650, 1798100000, 1798100000);
INSERT INTO threads VALUES ('fallback-thread', 'gpt-5-mini', 2000, ` + strconv.FormatInt(ts, 10) + `, ` + strconv.FormatInt(ts, 10) + `);`
		if out, err := exec.Command("sqlite3", codexDB, sql).CombinedOutput(); err != nil {
			t.Fatalf("codex sqlite: %s %v", out, err)
		}

		// 3. OpenCode SQLite (session_message + session_v2 fallback)
		ocDir := filepath.Join(xdgData, "opencode")
		if err := os.MkdirAll(ocDir, 0700); err != nil {
			t.Fatal(err)
		}
		ocDB := filepath.Join(ocDir, "opencode.db")
		msgTS := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC).UnixMilli()
		sessTS := time.Date(2026, 10, 15, 15, 0, 0, 0, time.UTC).UnixMilli()
		ocSQL := `
CREATE TABLE session_v2(id TEXT PRIMARY KEY, model TEXT, tokens_input INTEGER, tokens_output INTEGER, tokens_cache_read INTEGER, tokens_cache_write INTEGER, time_created INTEGER, time_updated INTEGER);
CREATE TABLE session_message(id TEXT PRIMARY KEY, session_id TEXT, type TEXT, time_created INTEGER, data TEXT);
INSERT INTO session_v2 VALUES ('ses_msg', '{"id":"glm-5","providerID":"opencode-go"}', 300, 100, 50, 0, ` + strconv.FormatInt(msgTS, 10) + `, ` + strconv.FormatInt(msgTS, 10) + `);
INSERT INTO session_v2 VALUES ('ses_old', '{"id":"kimi-k3","providerID":"opencode-go"}', 400, 100, 0, 0, ` + strconv.FormatInt(sessTS, 10) + `, ` + strconv.FormatInt(sessTS, 10) + `);
INSERT INTO session_message VALUES ('m1', 'ses_msg', 'assistant', ` + strconv.FormatInt(msgTS, 10) + `, '{"model":{"id":"glm-5","providerID":"opencode-go"},"tokens":{"input":300,"output":100,"cache":{"read":50,"write":0}}}');
`
		if out, err := exec.Command("sqlite3", ocDB, ocSQL).CombinedOutput(); err != nil {
			t.Fatalf("opencode sqlite: %s %v", out, err)
		}
	}

	// 4. agy default home + second isolated account home
	agyDefault := filepath.Join(home, ".gemini", "antigravity-cli", "brain", "conv-1", ".system_generated", "logs")
	if err := os.MkdirAll(agyDefault, 0700); err != nil {
		t.Fatal(err)
	}
	agyData1 := `{"type":"PLANNER_RESPONSE","created_at":"2026-12-26T08:00:00Z","model":"gemini-4-neon","input_tokens":500,"output_tokens":100,"cache_read_tokens":250}
{"type":"USER_INPUT","created_at":"2026-12-26T08:00:00Z","content":"hi"}
`
	if err := os.WriteFile(filepath.Join(agyDefault, "transcript.jsonl"), []byte(agyData1), 0600); err != nil {
		t.Fatal(err)
	}

	agyAlt := filepath.Join(xdgData, "aimux", "accounts", "agy", "work", ".gemini", "antigravity-cli", "brain", "conv-2", ".system_generated", "logs")
	if err := os.MkdirAll(agyAlt, 0700); err != nil {
		t.Fatal(err)
	}
	agyData2 := `{"type":"PLANNER_RESPONSE","created_at":"2026-08-01T12:00:00Z","model":"gemini-4-neon","input_tokens":700,"output_tokens":300,"cache_read_tokens":0}
`
	if err := os.WriteFile(filepath.Join(agyAlt, "transcript.jsonl"), []byte(agyData2), 0600); err != nil {
		t.Fatal(err)
	}

	events, err := CollectUsageEvents(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 26, 18, 0, 0, 0, time.UTC)

	// 7d window: Claude (375) + Codex rollout (1650) + OpenCode msg (450 if sqlite3) + agy default (850)
	tl7 := BuildUsageTimeline(events, Window7d, now, "")
	want7 := int64(375 + 1650 + 850)
	if hasSQLite {
		want7 += 450
	}
	if tl7.Total != want7 {
		t.Fatalf("7d total = %d, want %d (providers=%+v)", tl7.Total, want7, tl7.Providers)
	}
	if tl7.TotalDays != 7 {
		t.Fatalf("7d TotalDays = %d, want 7", tl7.TotalDays)
	}

	// Verify Codex breakdown didn't double-count cached_input_tokens:
	// step1: in=600, read=400, out=100 (1100); step2: in=300, read=200, out=50 (550) => in=900, read=600, out=150
	tlCodex7 := BuildUsageTimeline(events, Window7d, now, "codex")
	if tlCodex7.Total != 1650 || tlCodex7.Usage.In != 900 || tlCodex7.Usage.Read != 600 || tlCodex7.Usage.Out != 150 {
		t.Fatalf("unexpected codex 7d usage: total=%d usage=%+v", tlCodex7.Total, tlCodex7.Usage)
	}

	// 30d window adds Codex SQLite fallback (2000 on Dec 1)
	tl30 := BuildUsageTimeline(events, Window30d, now, "")
	want30 := want7
	if hasSQLite {
		want30 += 2000
	}
	if tl30.Total != want30 || tl30.TotalDays != 30 {
		t.Fatalf("30d total=%d days=%d, want total=%d days=30", tl30.Total, tl30.TotalDays, want30)
	}

	// 90d window adds OpenCode session_v2 fallback (500 on Oct 15)
	tl90 := BuildUsageTimeline(events, Window90d, now, "")
	want90 := want30
	if hasSQLite {
		want90 += 500
	}
	if tl90.Total != want90 || tl90.TotalDays != 90 {
		t.Fatalf("90d total=%d days=%d, want total=%d days=90", tl90.Total, tl90.TotalDays, want90)
	}

	// 180d & all-time include agy second account (1000 on Aug 1)
	tl180 := BuildUsageTimeline(events, Window180d, now, "")
	want180 := want90 + 1000
	if tl180.Total != want180 || tl180.TotalDays != 180 {
		t.Fatalf("180d total=%d days=%d, want total=%d days=180", tl180.Total, tl180.TotalDays, want180)
	}

	tlAll := BuildUsageTimeline(events, WindowAll, now, "")
	if tlAll.Total != want180 || tlAll.Since != "2026-08-01" || tlAll.Until != "2026-12-26" {
		t.Fatalf("all-time unexpected: total=%d since=%s until=%s", tlAll.Total, tlAll.Since, tlAll.Until)
	}

	// Verify bucketing preserves total tokens and caps bar count.
	buckets := tl180.Buckets(14)
	if len(buckets) == 0 || len(buckets) > 14 {
		t.Fatalf("unexpected bucket count %d", len(buckets))
	}
	var sumBuckets int64
	for _, b := range buckets {
		sumBuckets += b.Total
	}
	if sumBuckets != tl180.Total {
		t.Fatalf("bucket sum %d != timeline total %d", sumBuckets, tl180.Total)
	}
}
