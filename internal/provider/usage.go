package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/store"
)

// TokenUsage reports Claude's input, output and cache counts.
type TokenUsage struct {
	In    int64 `json:"input_tokens"`
	Out   int64 `json:"output_tokens"`
	Read  int64 `json:"cache_read_input_tokens"`
	Write int64 `json:"cache_creation_input_tokens"`
}

// ClaudeUsage totals tokens for a local conversation without double counting
// streamed blocks.
// Claude emits multiple content blocks with the same message ID. Count
// the final usage record for each response, excluding sidechain messages.
func ClaudeUsage(ctx context.Context, id string) (string, TokenUsage, bool) {
	var total TokenUsage
	if !SafeID.MatchString(id) {
		return "", total, false
	}
	files, _ := filepath.Glob(filepath.Join(store.Home("CLAUDE_CONFIG_DIR", ".claude"), "projects", "*", id+".jsonl"))
	if len(files) != 1 {
		return "", total, false
	}
	file, err := os.Open(files[0])
	if err != nil {
		return "", total, false
	}
	defer func() { _ = file.Close() }()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(nil, 16<<20)
	seen := map[string]TokenUsage{}
	model := ""
	for scanner.Scan() {
		if ctx.Err() != nil {
			return "", total, false
		}
		var e struct {
			Type, SessionID string
			IsSidechain     bool
			Message         struct {
				ID, Model string
				Usage     *TokenUsage
			}
		}
		if json.Unmarshal(scanner.Bytes(), &e) != nil || e.Type != "assistant" || e.IsSidechain || e.SessionID != id || e.Message.ID == "" || e.Message.Usage == nil {
			continue
		}
		seen[e.Message.ID] = *e.Message.Usage
		model = e.Message.Model
	}
	if scanner.Err() != nil || len(seen) == 0 {
		return "", total, false
	}
	for _, u := range seen {
		total.In += u.In
		total.Out += u.Out
		total.Read += u.Read
		total.Write += u.Write
	}
	return model, total, true
}

// A rollout held open by this exact Codex process is usable only when
// unambiguous. Never infer the session from recency in a shared directory.
var rolloutName = regexp.MustCompile(`^rollout-.*-([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\.jsonl$`)

// CodexThread resolves the rollout held open by a specific Codex process.
func CodexThread(pid string) string {
	if pid == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	data, err := exec.CommandContext(ctx, "lsof", "-nP", "-p", pid, "-Fn").Output()
	if err != nil {
		return ""
	}
	id := ""
	for name := range strings.SplitSeq(string(data), "\n") {
		if !strings.HasPrefix(name, "n/") || !strings.Contains(name, "/sessions/") {
			continue
		}
		if match := rolloutName.FindStringSubmatch(filepath.Base(name)); match != nil {
			if id != "" && match[1] != id {
				return ""
			}
			id = match[1]
		}
	}
	return id
}

// CodexUsage returns the model and token total for an exact local thread ID.
func CodexUsage(ctx context.Context, id string) (string, int64, bool) {
	if !SafeID.MatchString(id) {
		return "", 0, false
	}
	db := codexState()
	if db == "" {
		return "", 0, false
	}
	query := "SELECT model, tokens_used FROM threads WHERE id='" + id + "'"
	b, err := exec.CommandContext(ctx, "sqlite3", "-readonly", "-json", db, query).Output()
	var rows []struct {
		Model  string
		Tokens *int64 `json:"tokens_used"`
	}
	if err != nil || json.Unmarshal(b, &rows) != nil || len(rows) != 1 || rows[0].Tokens == nil {
		return "", 0, false
	}
	return rows[0].Model, *rows[0].Tokens, true
}
