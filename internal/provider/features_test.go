package provider

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestResumeArguments(t *testing.T) {
	for provider, flag := range map[string]string{"claude": "--resume", "codex": "resume", "opencode": "--session", "agy": "--conversation", "grok": "--resume"} {
		got, err := ResumeArgs(provider, "abc-def")
		if err != nil || !slices.Equal(got, []string{flag, "abc-def"}) {
			t.Fatalf("%s %q %v", provider, got, err)
		}
	}
	for _, id := range []string{"--all", "bad;name", "foo\nbar"} {
		if _, err := ResumeArgs("claude", id); err == nil {
			t.Fatalf("accepted %q", id)
		}
	}
}

func TestProjectHistory(t *testing.T) {
	tmp := t.TempDir()
	rows := `{"display":"From another project","project":"/other","sessionId":"other"}
{"display":"Fix billing","project":"/app","sessionId":"one","timestamp":1000}
{"display":"follow-up","project":"/app","sessionId":"one","timestamp":4000}
{"display":"review","workspace":"/app","conversationId":"three","timestamp":3000}
{"display":"/exit","project":"/app","sessionId":"two","timestamp":5000}
{"truncated"`
	file := filepath.Join(tmp, "history.jsonl")
	if err := os.WriteFile(file, []byte(rows), 0600); err != nil {
		t.Fatal(err)
	}
	for provider, title := range map[string]string{"claude": "Fix billing", "agy": "review"} {
		got, err := readHistory(file, provider, "/app")
		if err != nil || len(got) != 1 || got[0].Title != title {
			t.Fatalf("%s %+v %v", provider, got, err)
		}
	}
}

func TestCodexHistory(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 unavailable")
	}
	tmp := t.TempDir()
	t.Setenv("CODEX_HOME", tmp)
	sql := `CREATE TABLE threads(id,name,title,first_user_message,updated_at,archived,has_user_event,cwd,source);
 INSERT INTO threads VALUES ('one','','Fix billing','',100,0,0,'/dev/it''s','cli'),('two','other','','',1,0,1,'/else','cli'),('three','archived','','',1,1,1,'/dev/it''s','cli');`
	if out, err := exec.Command("sqlite3", filepath.Join(tmp, "state_5.sqlite"), sql).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	got, err := History(context.Background(), "codex", "/dev/it's")
	if err != nil || len(got) != 1 || got[0].Title != "Fix billing" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestOpenCodeHistory(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
printf '[{"id":"ses_1","directory":"%s","title":"Review changes","updated":1700000000000},{"id":"ses_2","directory":"/else"}]' "$PWD"
`
	if err := os.WriteFile(filepath.Join(dir, "opencode"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	got, err := History(context.Background(), "opencode", dir)
	if err != nil || len(got) != 1 || got[0].ID != "ses_1" || got[0].Updated != 1700000000 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestOpenCodeSQLiteTranscriptUsageAndActivity(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 unavailable")
	}
	dir := t.TempDir()
	db := filepath.Join(dir, "opencode.db")
	t.Setenv("OPENCODE_DATA", db)
	sql := `
CREATE TABLE session_v2(id TEXT PRIMARY KEY, directory TEXT, title TEXT, model TEXT, tokens_input INTEGER, tokens_output INTEGER, tokens_cache_read INTEGER, tokens_cache_write INTEGER, time_updated INTEGER, time_busy INTEGER, time_idle INTEGER, time_compacting INTEGER, time_archived INTEGER);
CREATE TABLE session_message(id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INTEGER);
CREATE TABLE session_part(message_id TEXT, session_id TEXT, ordinal INTEGER, type TEXT, data TEXT);
INSERT INTO session_v2 VALUES ('ses_42', '` + dir + `', 'Fix SQLite reader', 'openai/gpt-5', 500, 120, 40, 10, 1700000000, 10, 20, 0, NULL);
INSERT INTO session_message VALUES ('m1', 'ses_42', 'user', 1), ('m2', 'ses_42', 'assistant', 2);
INSERT INTO session_part VALUES ('m1', 'ses_42', 0, 'text', '{"text":"Check usage"}'), ('m2', 'ses_42', 0, 'text', '{"text":"Tokens are tracked."}');
`
	if out, err := exec.Command("sqlite3", db, sql).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	if got := Transcript("opencode", "ses_42"); got != "User: Check usage\n\nAssistant: Tokens are tracked." {
		t.Fatalf("unexpected opencode transcript: %q", got)
	}
	model, u, ok := OpenCodeUsage(context.Background(), "ses_42")
	if !ok || model != "openai/gpt-5" || u.In != 500 || u.Out != 120 || u.Read != 40 || u.Write != 10 {
		t.Fatalf("unexpected opencode usage: model=%q u=%+v ok=%v", model, u, ok)
	}
	act := OpenCodeActivity(dir)
	if act.Thread != "ses_42" || act.Status != "idle" || act.Title != "Fix SQLite reader" {
		t.Fatalf("unexpected opencode activity: %+v", act)
	}
}

func TestGrokModelsAndHistory(t *testing.T) {
	rows := Catalog("grok", []byte("Default model: default\n\nAvailable models:\n  * default (default)\n  * grok-4.7 (Grok 4.7)\n"))
	if len(rows) != 2 || rows[0].ID != "default" || rows[1].ID != "grok-4.7" || rows[1].Label != "Grok 4.7" {
		t.Fatalf("unexpected grok catalog: %+v", rows)
	}
	hist := parseGrokHistory([]byte("sess_abc  Refactor auth flow\nwarning: ignored\n"), "/app")
	if len(hist) != 1 || hist[0].ID != "sess_abc" || hist[0].Title != "Refactor auth flow" {
		t.Fatalf("unexpected grok history: %+v", hist)
	}
}
