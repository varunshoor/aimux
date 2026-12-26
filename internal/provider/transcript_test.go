package provider

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/termtext"
)

func TestTranscript(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	dir := filepath.Join(home, "projects", "one")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := `{"sessionId":"test","type":"user","message":{"role":"user","content":"Fix parser"}}
{"sessionId":"other","type":"user","message":{"role":"user","content":"Secret"}}
{"sessionId":"test","type":"assistant","isSidechain":true,"message":{"role":"assistant","content":"Internal"}}
{"sessionId":"test","type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"Secrets"}]}}
{"sessionId":"test","type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","text":"internal"},{"type":"text","text":"Done\n  with tests"}]}}
`
	if err := os.WriteFile(filepath.Join(dir, "test.jsonl"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if got := Transcript("claude", "test"); got != "User: Fix parser\n\nAssistant: Done\n  with tests" {
		t.Fatal(got)
	}
	if got := Transcript("claude", "*"); got != "" {
		t.Fatal(got)
	}
}

func TestRolloutMessage(t *testing.T) {
	row := `{"type":"response_item","payload":{"role":"assistant","type":"message","content":[{"type":"output_text","text":"Okay"}]}}`
	if got := parseTurn([]byte(row), "codex", "test"); got != "Assistant: Okay" {
		t.Fatal(got)
	}
	if got := parseTurn([]byte(strings.ReplaceAll(row, "assistant", "developer")), "codex", "test"); got != "" {
		t.Fatal(got)
	}
}

func TestRedraws(t *testing.T) {
	header := strings.Repeat(" ▄█▄ Claude Code v2.1.353\n Opus 5.5 with xhigh effort · Claude Ultra\n", 20)
	if got := termtext.PromptTitle(header + "❯ draft"); got != "" {
		t.Fatal(got)
	}
	if got := termtext.PromptTitle(header + "❯ Fix parser\n● Done\n❯ draft"); got != "Fix parser" {
		t.Fatal(got)
	}
}

func TestLatestVisiblePrompt(t *testing.T) {
	got := termtext.VisiblePrompt("› Earlier question\n• Done\n❯ Latest task\n● Started\n❯ Unsaved text", true)
	if got != "Latest task" {
		t.Fatal(got)
	}
}

func TestAgyTranscriptAndUsage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	id := "conv-123"
	dir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", id, ".system_generated", "logs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := `{"type":"USER_INPUT","content":"<USER_REQUEST>\nFix context switching\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\ntime\n</ADDITIONAL_METADATA>"}
{"type":"PLANNER_RESPONSE","model":"gemini-4-neon-high","input_tokens":1200,"cache_read_tokens":300,"output_tokens":450,"thinking":"private thought"}
{"type":"PLANNER_RESPONSE","model":"gemini-4-neon-high","input_tokens":800,"output_tokens":200,"response":"Updated transcript reader and tests."}
`
	if err := os.WriteFile(filepath.Join(dir, "transcript.jsonl"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if got := Transcript("agy", id); got != "User: Fix context switching\n\nAssistant: Updated transcript reader and tests." {
		t.Fatalf("unexpected agy transcript: %q", got)
	}
	model, u, ok := AgyUsage(t.Context(), id)
	if !ok || model != "gemini-4-neon-high" || u.In != 2000 || u.Out != 650 || u.Read != 300 {
		t.Fatalf("unexpected agy usage: model=%q u=%+v ok=%v", model, u, ok)
	}
}

func TestOpenCodeTranscriptAndGrokMarkdown(t *testing.T) {
	exported := `{"messages":[
		{"role":"user","parts":[{"type":"text","text":"Audit the parser"}]},
		{"role":"assistant","parts":[{"type":"reasoning","text":"hidden"},{"type":"text","text":"Found one nil check gap."}]}
	]}`
	turns := parseOpenCodeExport([]byte(exported))
	if len(turns) != 2 || turns[0] != "User: Audit the parser" || turns[1] != "Assistant: Found one nil check gap." {
		t.Fatalf("unexpected opencode export turns: %#v", turns)
	}

	md := "# Session\n\n## User\nAdd grok support\n\n## Grok\nImplemented provider and tests.\n"
	grokTurns := parseMarkdownTranscript(md)
	if len(grokTurns) != 2 || grokTurns[0] != "User: Add grok support" || grokTurns[1] != "Assistant: Implemented provider and tests." {
		t.Fatalf("unexpected grok markdown turns: %#v", grokTurns)
	}
}
