package delegate

import (
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/provider"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestWorkerLabel(t *testing.T) {
	for input, want := range map[string]string{
		"":                             "",
		"\x1b[31m\t;\n\x1b[0m":         "",
		"\x1b[32mOAuth\x1b[0m\nreview": "OAuth review",
		"  Test\t gaps and edge cases": "Test gaps",
		"Parser; review;":              "Parser review",
		"認証 確認":                        "認証 確認",
		strings.Repeat("a", 30):        strings.Repeat("a", 23) + "…",
	} {
		if got := workerLabel(input); got != want {
			t.Errorf("workerLabel(%q) = %q, want %q", input, got, want)
		}
	}
}

// Exercise the discovery messages a client sees before it calls any tool.
func TestDelegationDiscovery(t *testing.T) {
	for _, tt := range []struct {
		name      string
		worktrees bool
	}{
		{"enabled", true},
		{"disabled", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			server := Caller{}.mcpServer(tt.worktrees, "test")
			client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
			a, b := mcp.NewInMemoryTransports()
			ss, err := server.Connect(ctx, a, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = ss.Close() }()
			cs, err := client.Connect(ctx, b, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = cs.Close() }()

			instructions := cs.InitializeResult().Instructions
			list, err := cs.ListTools(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			tools := make(map[string]string)
			for _, tool := range list.Tools {
				tools[tool.Name] = tool.Description
			}
			for _, name := range []string{"session_list", "session_send", "session_inbox"} {
				if tools[name] == "" || !strings.Contains(instructions, name) {
					t.Errorf("missing interactive messaging guidance for %s", name)
				}
			}
			for _, name := range []string{"agent_spawn", "swarm_spawn", "swarm_add", "agent_retry", "agent_models"} {
				desc, offered := tools[name]
				if offered != tt.worktrees || strings.Contains(instructions, name) != offered {
					t.Fatalf("%s availability and instructions disagree with worktree settings", name)
				}
				if !offered {
					continue
				}
				if name == "agent_models" {
					continue
				}
				for _, hint := range []string{"agent_models", "Gemini", `{"provider":"agy"}`, "effort", "model"} {
					if !strings.Contains(desc, hint) {
						t.Errorf("missing %s guidance in %s", hint, name)
					}
				}
				if name == "agent_retry" || name == "swarm_add" {
					continue
				}
				for _, id := range provider.Names {
					label := provider.DisplayName(id)
					if !strings.Contains(desc, label) || !strings.Contains(instructions, label) {
						t.Errorf("%s missing from %s discovery metadata", label, name)
					}
				}
			}
			if tt.worktrees {
				for _, phrase := range []string{`provider="codex"`, "top-level label", "agent_wait", "agent_result", "swarm_wait", "swarm_results", "agent_dismiss", "swarm_dismiss", "user authorization"} {
					if !strings.Contains(instructions, phrase) {
						t.Errorf("missing delegation guidance for %q", phrase)
					}
				}
			}
		})
	}
}

func TestSubagentDefaultsAndRollover(t *testing.T) {
	sub := config.Subagents{
		Workers: []config.SubagentWorker{
			{Provider: "agy", Model: "gemini-4-neon-low", Label: "Neon Low"},
			{Provider: "agy", Model: "gemini-helium-xhigh", Label: "Helium XHigh"},
		},
	}
	inst := subagentInstructions(sub)
	if !strings.Contains(inst, `gemini-4-neon-low`) || !strings.Contains(inst, `gemini-helium-xhigh`) {
		t.Fatalf("missing subagent instructions: %s", inst)
	}
	w := Worker{}
	applySubagentDefaults(&w, sub)
	if w.Provider != "agy" || w.Model != "gemini-4-neon-low" {
		t.Fatalf("unexpected defaulted worker: %+v", w)
	}
	rollover := buildWorkerRolloverTask("Fix parser", "", []string{"Edit parser.go", "Run go"}, 4000)
	if !strings.Contains(rollover, "Fix parser") || !strings.Contains(rollover, "Account rollover checkpoint") || !strings.Contains(rollover, "Edit parser.go") {
		t.Fatalf("unexpected rollover prompt:\n%s", rollover)
	}
}
