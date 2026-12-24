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
	for provider, flag := range map[string]string{"claude": "--resume", "codex": "resume", "opencode": "--session", "agy": "--conversation"} {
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
