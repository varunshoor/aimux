package provider

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAgyAccountLifecycle(t *testing.T) {
	home := t.TempDir()
	data := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", data)

	// Prepare host dotfiles and MCP config so profile init copies/symlinks them.
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\nname = Test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	mcpDir := filepath.Join(home, ".gemini", "config")
	if err := os.MkdirAll(mcpDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mcpDir, "mcp_config.json"), []byte(`{"mcpServers":{"aimux":{}}}`), 0600); err != nil {
		t.Fatal(err)
	}

	acct, err := AddAgyAccount("work", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(acct.Home, filepath.Join("aimux", "accounts", "agy", "work")) {
		t.Fatalf("unexpected home: %s", acct.Home)
	}
	if _, err := os.Stat(filepath.Join(acct.Home, ".gemini", "config", "mcp_config.json")); err != nil {
		t.Fatalf("mcp_config.json not copied: %v", err)
	}
	if info, err := os.Lstat(filepath.Join(acct.Home, ".gitconfig")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected .gitconfig symlink: %v", err)
	}

	list := ResolveAgyAccounts(nil)
	if len(list) != 2 || list[0].Name != DefaultAgyAccount || list[1].Name != "work" {
		t.Fatalf("unexpected account list: %+v", list)
	}

	if _, err := SetActiveAgyAccount("work", nil); err != nil {
		t.Fatal(err)
	}
	if got := ActiveAgyAccount(nil, ""); got.Name != "work" {
		t.Fatalf("active = %q, want work", got.Name)
	}

	env, err := AgyAccountEnv([]string{"PATH=/usr/bin"}, acct)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(env, "HOME="+acct.Home) || !slices.Contains(env, "AIMUX_AGY_ACCOUNT=work") || !slices.Contains(env, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1") {
		t.Fatalf("missing profile env: %v", env)
	}
	// Verify unified fallback token is migrated automatically to file token storage.
	unified := filepath.Join(acct.Home, ".gemini", "antigravity-cli", "antigravity-oauth-token-unified")
	if err := os.WriteFile(unified, []byte(`{"access_token":"demo"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := EnsureAgyProfileHome(acct.Home); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(acct.Home, ".gemini", "antigravity-cli", "antigravity-oauth-token")); err != nil || string(got) != `{"access_token":"demo"}` {
		t.Fatalf("expected migrated file token, got %q err=%v", string(got), err)
	}

	if err := RemoveAgyAccount("work"); err != nil {
		t.Fatal(err)
	}
	if got := ActiveAgyAccount(nil, ""); got.Name != DefaultAgyAccount {
		t.Fatalf("expected fallback to default, got %q", got.Name)
	}
}

func TestParseAgyUsageAndFailover(t *testing.T) {
	sample := `{
		"status":"SUCCESS",
		"command":{"name":"usage","data":{"groups":[
			{"name":"Gemini Models","buckets":[
				{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.39,"reset_time":"2026-12-31T10:00:08Z"},
				{"id":"gemini-5h","window":"5h","remaining_fraction":0.02,"reset_time":"2026-12-26T22:26:53Z"}
			]},
			{"name":"Claude and GPT models","buckets":[
				{"id":"3p-weekly","window":"weekly","remaining_fraction":1.0},
				{"id":"3p-5h","window":"5h","remaining_fraction":0.95}
			]}
		]}}
	}`
	q, err := ParseAgyUsageJSON("default", []byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if !q.SignedIn || !q.HasGemini || !q.Has3P {
		t.Fatalf("unexpected quota flags: %+v", q)
	}
	if !q.Exhausted("gemini-4-neon", 5) {
		t.Fatalf("expected gemini exhausted at 2%% <= 5%%: %+v", q)
	}
	if q.Exhausted("claude-opus", 5) {
		t.Fatalf("did not expect 3p exhausted at 95%%: %+v", q)
	}

	// Verify automatic failover picks the healthy backup account.
	home := t.TempDir()
	data := t.TempDir()
	bin := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", data)

	backup, err := AddAgyAccount("backup", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	stub := filepath.Join(bin, "agy")
	script := `#!/bin/sh
if [ "$1" = "login" ] && [ "$2" = "--status" ]; then
  echo "Signed in as user"
  exit 0
fi
if [ "$1" = "usage" ] && [ "$2" = "--json" ]; then
  if [ "$AIMUX_AGY_ACCOUNT" = "backup" ]; then
    echo '{"status":"SUCCESS","command":{"data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":0.85},{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.90}]}]}}}'
  else
    echo '{"status":"SUCCESS","command":{"data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":0.0}]}]}}}'
  fi
  exit 0
fi
exit 1
`
	if err := os.WriteFile(stub, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}

	if err := MarkAgyAccountLimited(DefaultAgyAccount, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	next, quota, ok := NextHealthyAgyAccount(context.Background(), stub, DefaultAgyAccount, "gemini-4-neon", nil, 5, false)
	if !ok || next.Name != backup.Name || quota.Gemini5h < 0.8 {
		t.Fatalf("failover failed: ok=%v next=%+v quota=%+v", ok, next, quota)
	}
	if !IsQuotaLimitError("Error: 5-hour limit reached (RESOURCE_EXHAUSTED)") {
		t.Fatal("failed to detect quota error")
	}
	if IsQuotaLimitError("All unit tests passed") {
		t.Fatal("false positive quota error")
	}
}
