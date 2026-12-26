package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestProviderDiscovery(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	commands := Commands{"demo": {Executable: "example", Args: []string{"--name", "a b", "$HOME", ";"}}}
	if got := commands.Available(); len(got) != 0 {
		t.Fatal(got)
	}
	for _, id := range []string{"codex", "claude", "agy", "opencode", "grok", "example"} {
		if err := os.WriteFile(filepath.Join(dir, id), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
			t.Fatal(err)
		}
		if id == "codex" {
			ids := commands.Available()
			if !slices.Equal(ids, []string{"codex"}) || commands.Startup("agy", ids) != "" || commands.Startup("codex", ids) != "codex" {
				t.Fatal(ids)
			}
		}
	}
	ids := commands.Available()
	if !slices.Equal(ids, []string{"claude", "codex", "opencode", "agy", "grok", "custom.demo"}) || commands.Startup("demo", ids) != "custom.demo" || commands.Startup("missing", ids) != "claude" {
		t.Fatal(ids)
	}
	path, args, env, err := commands.Resolve("custom.demo", Choice{}, nil)
	if err != nil || path != filepath.Join(dir, "example") || !slices.Equal(args, commands["demo"].Args) || len(env) != 0 {
		t.Fatal(path, args, env, err)
	}
	if _, _, _, err := commands.Resolve("custom.demo", Choice{}, []string{"secret"}); err == nil {
		t.Error("passed a prompt to a custom command")
	}
	if _, ok := commands.Adapter("custom.demo").(Worker); ok {
		t.Error("custom workers enabled")
	}
	for _, id := range []string{"unknown", "custom.claude", "custom.x,foo", "custom.#{pid}"} {
		if ValidPaneProvider(id) {
			t.Error(id)
		}
	}
}

func TestBuiltinCapabilities(t *testing.T) {
	for _, id := range Names {
		a := Commands(nil).Adapter(id)
		if a.Program() != id {
			t.Fatal(id)
		}
		w, ok := a.(Worker)
		if !ok {
			t.Fatal(id)
		}
		args, err := w.WorkerArgs("literal $HOME", Choice{})
		if err != nil || args[len(args)-1] != "literal $HOME" {
			t.Fatal(args, err)
		}
		n, native := a.(NativeFork)
		if native != (id == "claude" || id == "codex" || id == "grok") || native && n.ForkArgs("--all", "") != nil {
			t.Fatal(id)
		}
	}
}

// Fixtures contain only relevant option names from the local --help output.
// Check both root and subcommand options without running or authenticating a CLI.
func TestRecordedFlags(t *testing.T) {
	t.Setenv("OPENCODE_CONFIG_CONTENT", "")
	for _, id := range Names {
		t.Run(id, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", id+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var data struct {
				Version string
				Flags   map[string][]string
			}
			if err = json.Unmarshal(raw, &data); err != nil {
				t.Fatal(err)
			}
			check := func(args []string) {
				t.Helper()
				command := ""
				for _, arg := range args {
					if _, ok := data.Flags[arg]; ok {
						command = arg
						continue
					}
					if strings.HasPrefix(arg, "-") && !slices.Contains(data.Flags[command], arg) {
						t.Errorf("%s %s %s does not list %s", id, data.Version, command, arg)
					}
				}
			}
			a := Builtin(id)
			resume, err := a.(Resumable).ResumeArgs("example")
			if err != nil {
				t.Fatal(err)
			}
			launches := [][]string{nil, resume, a.(Handoff).HandoffArgs("reviewed text")}
			if fork, ok := a.(NativeFork); ok {
				launches = append(launches, fork.ForkArgs("example", "/example"))
			}
			choice := Choice{ID: "vendor/sample", Effort: "high"}
			for _, flags := range launches {
				args, _, err := a.Launch(choice, flags)
				if err != nil {
					t.Fatal(err)
				}
				check(args)
			}
			worker, err := a.(Worker).WorkerArgs("test", choice)
			if err != nil {
				t.Fatal(err)
			}
			check(worker)
		})
	}
}

func TestOptionalToolsUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	if got := ThreadID("codex", "123", "", "saved"); got != "saved" {
		t.Fatal(got)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("CODEX_HOME"), "state_5.sqlite"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := Builtin("codex").(UsageReader).Usage(t.Context(), "saved"); ok {
		t.Error("reported usage without sqlite3")
	}
	if _, _, err := Builtin("codex").Launch(Choice{}, nil); err != nil {
		t.Fatal(err)
	}
}
