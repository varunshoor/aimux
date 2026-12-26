package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// WithMCP adds per-process MCP settings to an interactive launch.
// Each interactive process needs its own pane environment, including CLIs
// which would normally reuse a server from another terminal.
func WithMCP(provider string, flags []string) ([]string, []string, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, nil, err
	}
	switch provider {
	case "claude":
		config, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"aimux": map[string]any{"command": exe, "args": []string{"mcp"}}}})
		flags = append(flags, "--mcp-config", string(config))
	case "codex":
		flags = append([]string{"-c", fmt.Sprintf("mcp_servers.aimux.command=%q", exe), "-c", `mcp_servers.aimux.args=["mcp"]`, "-c", "mcp_servers.aimux.enabled=true", "-c", `mcp_servers.aimux.env_vars=["TMUX","TMUX_PANE","XDG_DATA_HOME","XDG_CONFIG_HOME"]`}, flags...)
	case "opencode":
		// OpenCodeEnvironment adds the server inside the destination pane.
		flags = append(flags, "--standalone")
	case "agy":
		// agy reads MCP servers from its user registry, not --settings.
		flags = append(flags, "--no-server")
	case "grok":
		// grok reads MCP servers from its user registry (~/.grok).
	}
	return flags, nil, nil
}

// CodexInteractiveArgs requests embedded mode explicitly. The per-pane MCP
// overrides already require it, so avoid a warning about automatic fallback.
// Probe in the destination pane so an older CLI still starts normally.
func CodexInteractiveArgs(argv, env []string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], "--help")
	cmd.Env = env
	cmd.WaitDelay = 100 * time.Millisecond
	help, err := cmd.Output()
	if err == nil && slices.Contains(strings.Fields(string(help)), "--no-daemon") {
		return slices.Insert(argv, 1, "--no-daemon")
	}
	return argv
}

// OpenCodeEnvironment adds the MCP server to OpenCode's inline configuration.
// That configuration can hold API keys, so build it in the destination
// process and never pass it through tmux arguments, which ps can show.
func OpenCodeEnvironment(env []string) ([]string, error) {
	const name = "OPENCODE_CONFIG_CONTENT="
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	raw := ""
	env = slices.DeleteFunc(slices.Clone(env), func(entry string) bool {
		value, ok := strings.CutPrefix(entry, name)
		if ok {
			raw = value
		}
		return ok
	})
	config, err := openCodeMCP(raw, exe)
	if err != nil {
		return nil, err
	}
	return append(env, name+config), nil
}

// OpenCode 2.x reads inline config in addition to files on disk. Preserve
// other servers and user settings without round-tripping numbers as floats.
func openCodeMCP(raw, exe string) (string, error) {
	config := map[string]any{}
	if strings.TrimSpace(raw) != "" {
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		if !json.Valid([]byte(raw)) || dec.Decode(&config) != nil || config == nil {
			return "", errors.New("invalid OPENCODE_CONFIG_CONTENT")
		}
	}
	obj := config
	for _, key := range []string{"mcp", "servers"} {
		if _, ok := obj[key]; !ok {
			obj[key] = map[string]any{}
		}
		var ok bool
		if obj, ok = obj[key].(map[string]any); !ok {
			return "", fmt.Errorf("expected object for %s in OPENCODE_CONFIG_CONTENT", key)
		}
	}
	obj["aimux"] = map[string]any{"type": "local", "command": []string{exe, "mcp"}, "enabled": true}
	data, err := json.Marshal(config)
	return string(data), err
}
