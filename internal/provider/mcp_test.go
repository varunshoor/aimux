package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInteractiveMCP(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENCODE_CONFIG_CONTENT", `{"n":9007199254740993,"mcp":{"servers":{"other":{"type":"local","command":["existing"]}}}}`)
	for _, provider := range Names {
		t.Run(provider, func(t *testing.T) {
			flags, env, err := WithMCP(provider, []string{"--model", "example"})
			if err != nil || !slices.Contains(flags, "example") {
				t.Fatal(flags, err)
			}
			switch provider {
			case "claude":
				var c struct {
					MCPServers map[string]struct {
						Command string
						Args    []string
					}
				}
				if len(flags) != 4 || flags[2] != "--mcp-config" || json.Unmarshal([]byte(flags[3]), &c) != nil || c.MCPServers["aimux"].Command != exe || !slices.Equal(c.MCPServers["aimux"].Args, []string{"mcp"}) {
					t.Fatal(flags)
				}
			case "codex":
				for _, option := range []string{`mcp_servers.aimux.command="` + exe + `"`, `mcp_servers.aimux.args=["mcp"]`, "mcp_servers.aimux.enabled=true", `mcp_servers.aimux.env_vars=["TMUX","TMUX_PANE","XDG_DATA_HOME","XDG_CONFIG_HOME"]`} {
					if !slices.Contains(flags, option) {
						t.Fatal(flags)
					}
				}
			case "opencode":
				if !slices.Contains(flags, "--standalone") || len(env) != 0 {
					t.Fatal(flags, env)
				}
				env, err := OpenCodeEnvironment(os.Environ())
				if err != nil {
					t.Fatal(err)
				}
				var c struct {
					N   int64
					MCP struct {
						Servers map[string]struct {
							Command []string
							Enabled bool
						}
					}
				}
				if err := json.Unmarshal([]byte(strings.TrimPrefix(env[len(env)-1], "OPENCODE_CONFIG_CONTENT=")), &c); err != nil {
					t.Fatal(err)
				}
				s := c.MCP.Servers
				if c.N != 9007199254740993 || !s["aimux"].Enabled || !slices.Equal(s["aimux"].Command, []string{exe, "mcp"}) || !slices.Equal(s["other"].Command, []string{"existing"}) {
					t.Fatal(c)
				}
			case "agy":
				if !slices.Contains(flags, "--no-server") {
					t.Fatal(flags)
				}
			case "grok":
				if len(env) != 0 {
					t.Fatal(flags, env)
				}
			default:
				t.Fatal("missing coverage for", provider)
			}
		})
	}
}

func TestCodexInteractiveMode(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n[ \"$*\" = --help ] || exit 1\necho \"$HELP\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, command := range [][]string{nil, {"resume", "previous"}, {"fork", "parent", "--cd", "/work"}} {
		args, _, err := Builtin("codex").Launch(Choice{ID: "example", Effort: "high"}, command)
		if err != nil {
			t.Fatal(err)
		}
		argv := append([]string{exe}, args...)
		if got := CodexInteractiveArgs(slices.Clone(argv), []string{"HELP=--model --sandbox"}); !slices.Equal(got, argv) {
			t.Fatalf("changed flags on older Codex: %q", got)
		}
		got := CodexInteractiveArgs(slices.Clone(argv), []string{"HELP=  --no-daemon  Run without the shared server"})
		if !slices.Equal(got, append([]string{exe, "--no-daemon"}, args...)) {
			t.Fatalf("lost per-pane settings: %q", got)
		}
	}
}

func TestOpenCodeConfig(t *testing.T) {
	for _, raw := range []string{"", "{}"} {
		if got, err := openCodeMCP(raw, "/tmp/aimux"); err != nil || !strings.Contains(got, `"mcp":{"servers":{"aimux":`) {
			t.Fatal(got, err)
		}
	}
	for _, raw := range []string{"null", "{", "{}{}", `{"mcp":{"servers":false}}`} {
		if _, err := openCodeMCP(raw, "/tmp/aimux"); err == nil {
			t.Fatal("overwrote invalid config", raw)
		}
	}
}
