package provider

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestImportT3UsageAndDeduplication(t *testing.T) {
	home := t.TempDir()
	xdgData := filepath.Join(home, ".local", "share")
	t3Dir := filepath.Join(home, ".t3", "userdata")
	claudeDir := filepath.Join(home, ".claude")
	codexDir := filepath.Join(home, ".codex")
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", xdgData)
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	t.Setenv("CODEX_HOME", codexDir)
	t.Setenv("OPENCODE_DATA", "")
	t.Setenv("T3_HOME", "")

	if err := os.MkdirAll(t3Dir, 0700); err != nil {
		t.Fatal(err)
	}

	ts1 := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC).UnixMilli()
	ts2 := time.Date(2026, 12, 25, 14, 0, 0, 0, time.UTC).UnixMilli()

	// Antigravity cache with duplicate conversation across two profile DBs + model enum fallback.
	agJSON := `{
  "version": 2,
  "strings": ["gemini-4-neon", "", "conv-agy-1"],
  "databases": {
    "/a/conv-agy-1.db": {
      "m": [[1533, 0]],
      "c": [
        [` + strconv.FormatInt(ts1, 10) + `, 0, 2, 1000, 2000, 0, 500, 100, "antigravity:1:k1", 1533, 0, 2, ["antigravity:1:k1"]],
        [` + strconv.FormatInt(ts2, 10) + `, 1, 2, 400, 600, 0, 200, 50, "antigravity:2:k2", 1533, 0, 2, ["antigravity:2:k2"]]
      ]
    },
    "/b/conv-agy-1.db": {
      "m": [[1533, 0]],
      "c": [
        [` + strconv.FormatInt(ts1, 10) + `, 0, 2, 1000, 2000, 0, 500, 100, "antigravity:1:k1", 1533, 0, 2, ["antigravity:1:k1"]],
        [` + strconv.FormatInt(ts2, 10) + `, 1, 2, 400, 600, 0, 200, 50, "antigravity:99:alias", 1533, 0, 2, ["antigravity:2:k2"]]
      ]
    }
  }
}`
	if err := os.WriteFile(filepath.Join(t3Dir, "usage-antigravity-cache-v1.json"), []byte(agJSON), 0600); err != nil {
		t.Fatal(err)
	}

	// Scan cache with a Claude session (duplicated on live disk) and a historical Codex session (not on live disk).
	scanJSON := `{
  "version": 21,
  "models": ["claude-opus-5", "gpt-5-codex"],
  "sessions": ["live-claude-sess", "archived-codex-sess"],
  "files": {
    "/claude/live-claude-sess.jsonl": {
      "p": "claude",
      "r": [
        [` + strconv.FormatInt(ts1, 10) + `, 0, 0, 100, 200, 0, 50, 0, "msg_1:req_1"]
      ]
    },
    "/codex/rollout-archived.jsonl.zst": {
      "p": "codex",
      "r": [
        [` + strconv.FormatInt(ts2, 10) + `, 1, 1, 3000, 5000, 0, 1000, 0, "codex_1"]
      ]
    }
  }
}`
	if err := os.WriteFile(filepath.Join(t3Dir, "usage-scan-cache-v21.json"), []byte(scanJSON), 0600); err != nil {
		t.Fatal(err)
	}

	// Live Claude file for live-claude-sess (must supersede T3 scan cache copy).
	claudeProj := filepath.Join(claudeDir, "projects", "-tmp-app")
	if err := os.MkdirAll(claudeProj, 0700); err != nil {
		t.Fatal(err)
	}
	liveClaude := `{"type":"assistant","timestamp":"2026-12-24T12:00:00Z","sessionId":"live-claude-sess","message":{"id":"msg_1","model":"claude-opus-5","usage":{"input_tokens":100,"cache_read_input_tokens":200,"output_tokens":50}}}
`
	if err := os.WriteFile(filepath.Join(claudeProj, "live-claude-sess.jsonl"), []byte(liveClaude), 0600); err != nil {
		t.Fatal(err)
	}

	res, err := ImportT3Usage("")
	if err != nil {
		t.Fatalf("ImportT3Usage failed: %v", err)
	}
	// Agy: 3500 + 1200 = 4700 (deduped from 2 DBs); Claude: 350; Codex: 9000 => 14050
	if res.ByProvider["agy"] != 4700 || res.ByProvider["codex"] != 9000 || res.ByProvider["claude"] != 350 {
		t.Fatalf("unexpected import totals: %+v", res.ByProvider)
	}

	// CollectUsageEvents should include agy (4700) + archived codex (9000) + live claude (350, NOT 700!).
	events, err := CollectUsageEvents(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	tl := BuildUsageTimeline(events, Window7d, time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC), "")
	if tl.Total != 14050 {
		t.Fatalf("merged total = %d, want 14050 (providers=%+v)", tl.Total, tl.Providers)
	}
	// Verify second agy row resolved its model from db.m enum map!
	if len(tl.TopModels) == 0 {
		t.Fatal("expected top models")
	}
	foundNeon := false
	for _, m := range tl.TopModels {
		if m.Provider == "agy" && m.Model == "gemini-4-neon" && m.Total == 4700 {
			foundNeon = true
		}
	}
	if !foundNeon {
		t.Fatalf("expected agy gemini-4-neon = 4700 (using enum map fallback), got %+v", tl.TopModels)
	}
}
