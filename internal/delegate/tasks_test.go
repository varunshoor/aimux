package delegate

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/testutil"
	"github.com/varunshoor/aimux/internal/worktree"
)

func TestTaskResults(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	scope := TaskScope("/repo", "one")
	record := Task{Key: scope + "/" + rand.Text(), Provider: "claude", Prompt: "Fix it", Dir: "/repo", Status: "running", Attempt: 1, Updated: time.Now()}
	if err := record.save(); err != nil {
		t.Fatal(err, record.Key)
	}
	path, _ := taskPath(record.Key)
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("record permissions")
	}
	if err := record.finish("completed", "all done"); err != nil {
		t.Fatal(err)
	}
	if err := record.finish("failed", "stale"); err == nil {
		t.Fatal("overwrote completed run")
	}
	for _, other := range []string{TaskScope("/repo", "two"), TaskScope("/other", "one")} {
		if list, err := ListTasks(other); err != nil || len(list) > 0 {
			t.Fatal("task crossed sessions")
		}
	}
	list, err := ListTasks(scope)
	if err != nil || len(list) != 1 || list[0].Result != "all done" {
		t.Fatal(list, err)
	}
	if _, err := taskPath("../file"); err == nil {
		t.Fatal("path accepted")
	}
}

func TestTaskWorkerArgs(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, tc := range []struct{ provider, id, level, want string }{
		{"claude", "opus", "max", "-p --model opus --effort max --permission-mode dontAsk"},
		{"codex", "gpt-5.4", "xhigh", "exec --model gpt-5.4 -c model_reasoning_effort=\"xhigh\" --sandbox workspace-write"},
		{"opencode", "vendor/sample", "high", "run --model vendor/sample#high"},
		{"agy", "mock-high", "high", "--sandbox --model mock-high --no-server --disable-slash-commands --output-format stream-json --print"},
	} {
		cmd, err := workerCommand(context.Background(), tc.provider, "literal $(foo)", provider.Choice{ID: tc.id, Effort: tc.level})
		if err != nil {
			t.Fatal(err)
		}
		args := cmd.Args[1:]
		if !strings.HasPrefix(strings.Join(args[:len(args)-1], " "), tc.want) || !strings.HasSuffix(args[len(args)-1], "literal $(foo)") {
			t.Fatal(args)
		}
	}
}

func TestTaskCheckoutIdentity(t *testing.T) {
	root := testutil.Repo(t)
	w, err := worktree.Fork(root, "claude", provider.Choice{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := worktree.Load(filepath.Base(w.Root))
	if err != nil {
		t.Fatal(err)
	}
	r.TaskKey = "original"
	if err = r.Save(); err != nil {
		t.Fatal(err)
	}
	old := Task{Key: "another", Dir: w.Dir, Branch: w.Branch}
	if _, err = old.Checkout(); err == nil {
		t.Fatal("reused name attaches to wrong worktree")
	}
	old.Key = "original"
	if _, err = old.Checkout(); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeWorkerAPIKey(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("ANTHROPIC_API_KEY", "dummy-key")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "dummy-login")
	t.Setenv("ANTHROPIC_API_KEY_OTHER", "keep")
	check := func(id string, allow bool) {
		t.Helper()
		cmd, err := workerCommand(context.Background(), id, "task", provider.Choice{})
		if err != nil {
			t.Fatal(err)
		}
		env := cmd.Environ()
		if slices.Contains(env, "ANTHROPIC_API_KEY=dummy-key") != allow ||
			!slices.Contains(env, "CLAUDE_CODE_OAUTH_TOKEN=dummy-login") ||
			!slices.Contains(env, "ANTHROPIC_API_KEY_OTHER=keep") ||
			os.Getenv("ANTHROPIC_API_KEY") != "dummy-key" {
			t.Fatalf("unexpected %s worker credentials", id)
		}
	}
	check("claude", false)
	check("codex", false)
	testutil.WriteFile(t, base, "aimux/config.toml", "[workers]\nclaude_use_api_key=true\n")
	check("claude", true)
	testutil.WriteFile(t, base, "aimux/config.toml", "[workers]\nclaude_use_api_key=1\n")
	if cmd, err := workerCommand(context.Background(), "claude", "task", provider.Choice{}); err == nil || cmd != nil {
		t.Fatal("invalid billing configuration allowed a launch")
	}
}

func TestWorkerRejectsSavedAPIKeyUntilProviderOptIn(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("OPENAI_API_KEY", "fixture")
	t.Setenv("ANTHROPIC_API_KEY", "unrelated")
	path := filepath.Join(dir, "codex")
	if err := os.WriteFile(path, []byte(`#!/bin/sh
[ "$*" = "login status" ] || exit 2
echo "Logged in using an API key - private" >&2
`), 0700); err != nil {
		t.Fatal(err)
	}
	run := func(allowed bool) {
		t.Helper()
		cmd, err := workerCommand(context.Background(), "codex", "review", provider.Choice{})
		if !allowed {
			if err == nil || cmd != nil || !strings.Contains(err.Error(), "blocked") || strings.Contains(err.Error(), "private") {
				t.Fatal(err)
			}
			return
		}
		if err != nil || !slices.Contains(cmd.Env, "OPENAI_API_KEY=fixture") || slices.Contains(cmd.Env, "ANTHROPIC_API_KEY=unrelated") {
			t.Fatal("wrong opt-in", err)
		}
	}
	run(false)
	testutil.WriteFile(t, dir, "aimux/config.toml", "[billing]\nallow_api_keys=['codex']\n")
	run(true)
	testutil.WriteFile(t, dir, "aimux/config.toml", "[billing]\nallow_api_keys=['agy']\n")
	run(false)
}
