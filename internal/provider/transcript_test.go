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
