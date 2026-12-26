package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/varunshoor/aimux/internal/provider"
)

func TestLoad(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	path, err := Path()
	if err != nil || path != filepath.Join(home, ".config/aimux/config.toml") {
		t.Fatal(path, err)
	}
	if got, err := Load(); err != nil || !reflect.DeepEqual(got, Defaults()) {
		t.Fatal(got, err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatal("created configuration directory")
	}
	choice := provider.Choice{ID: "saved", Effort: "high"}
	if err := provider.RememberModel(home, "codex", choice); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, _ = Path()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`[general]
default_provider="test"
typing_guard=false
[providers.test]
executable="test-cli"
args=["--name","space here"]
[worktrees]
auto_cleanup=false
archive_retention_days=14
[notifications]
tmux=false`), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if !Defaults().General.TypingGuard || c.General.TypingGuard {
		t.Fatal("typing guard should default to on and respect an explicit opt-out")
	}
	if err != nil || c.General.DefaultProvider != "test" || c.General.SidebarWidth != 28 || !c.Notifications.Native || c.Notifications.Tmux || c.Worktrees.AutoCleanup || c.Worktrees.Retention() != 14*24*time.Hour || len(c.Providers["test"].Args) != 2 {
		t.Fatal(c, err)
	}
	if prefs, last := provider.LoadPreferences(home); last != "codex" || prefs[last] != choice {
		t.Fatal(prefs, last)
	}
}

func TestInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.toml")
	for key, value := range map[string]string{
		"billing.allow_api_keys": `["typo"]`, "general.icons": `"colour"`, "general.default_provider": `"unknown"`,
		"general.sidebar_width": "11", "theme.accent": `"#ff00zz"`, "theme.shortcut": `"rainbow"`, "theme.selection": `"none"`,
		"workers.claude_use_api_key": `"yes"`, "notifications.tmux": `"false"`, "worktrees.archive_retention_days": "0", "worktrees.auto_cleanup": "1",
		"compaction.threshold_percent": "5", "compaction.max_context_tokens": "100", "compaction.max_handoff_bytes": "100",
		"agy.switch_threshold_percent": "60", "agy.active_account": `"bad/name"`, "agy.accounts.work.home": `"relative/path"`,
		"subagents.default_provider": `"unknown"`, "subagents.default_count": "5",
		"permissions.codex": `"invalid_mode"`, "permissions.unknown": `"bypass"`,
		"providers.other.executable": `"./from-project"`, "unknown.option": "1",
	} {
		if err := os.WriteFile(path, []byte(key+"="+value), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(path); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), key) {
			t.Errorf("%s: %v", key, err)
		}
	}
}

func TestExample(t *testing.T) {
	c, err := Read("../../config.example.toml")
	if err != nil || c.General.Icons != "nerd" || c.Theme.Unread != "#dc2626" || c.Theme.Shortcut != "magenta" {
		t.Fatal(c, err)
	}
}
