package ui

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/testutil"
)

func TestClaudeUsage(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	testutil.WriteFile(t, root, "projects/one/session-1.jsonl", `{"type":"assistant","sessionId":"session-1","message":{"id":"first","model":"model-1","usage":{"input_tokens":100,"output_tokens":1}}}
{"type":"assistant","sessionId":"session-1","message":{"id":"first","model":"model-1","usage":{"input_tokens":100,"output_tokens":20,"cache_read_input_tokens":51}}}
{"type":"assistant","sessionId":"session-1","message":{"id":"second","model":"model-2","usage":{"input_tokens":5,"output_tokens":1,"cache_creation_input_tokens":40}}}
{"type":"assistant","sessionId":"other","message":{"id":"third","usage":{"input_tokens":1000}}}
{"type":"assistant","sessionId":"session-1","isSidechain":true,"message":{"id":"four","usage":{"input_tokens":300}}}
`)
	model, u, ok := provider.ClaudeUsage(context.Background(), "session-1")
	if !ok || model != "model-2" || u.In != 105 || u.Out != 21 || u.Read != 51 || u.Write != 40 {
		t.Fatal(model, u, ok)
	}
	var p detailPage
	p.usage(context.Background(), "agy", "session-1")
	if p.rows[0].text != "Tokens unavailable" {
		t.Fatal(p.rows)
	}
}

func TestCodexUsage(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("CODEX_HOME", tmp)
	if err := exec.Command("sqlite3", filepath.Join(tmp, "state_5.sqlite"), "create table threads(id,model,tokens_used); insert into threads values('uuid','test-model',2026),('other','other',9999);").Run(); err != nil {
		t.Fatal(err)
	}
	var p detailPage
	p.usage(context.Background(), "codex", "uuid")
	if len(p.rows) != 2 || p.rows[0].text != "test-model" || p.rows[1].text != "Tokens 2026" {
		t.Fatal(p.rows)
	}
}

func TestDetailView(t *testing.T) {
	p := &detailPage{}
	p.add("0", strings.Repeat("long/path/", 45))
	m := model{cols: 28, rows: 10, details: p}
	m.detailKey("pgdown")
	if p.offset == 0 || len(strings.Split(m.View(), "\n")) > m.rows {
		t.Fatal("scroll failed")
	}
	m.detailKey("tab")
	if !strings.Contains(m.View(), "Agents") {
		t.Fatal(m.View())
	}
	m.detailKey("?")
	if m.details != nil {
		t.Fatal("details still open")
	}
}
