package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/store"
	"github.com/varunshoor/aimux/internal/termtext"
)

// TokenUsage reports input, output and cache token counts.
type TokenUsage struct {
	In    int64 `json:"input_tokens"`
	Out   int64 `json:"output_tokens"`
	Read  int64 `json:"cache_read_input_tokens"`
	Write int64 `json:"cache_creation_input_tokens"`
}

// TotalTokens returns the combined token count across all fields.
func (u TokenUsage) TotalTokens() int64 {
	return u.In + u.Out + u.Read + u.Write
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

var agyConvFile = regexp.MustCompile(`^([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\.(?:db|lock)$`)

// AgyThread resolves the conversation held open by a specific agy process.
func AgyThread(pid string) string {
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
		if !strings.HasPrefix(name, "n/") || (!strings.Contains(name, "/conversations/") && !strings.Contains(name, "/presence/")) {
			continue
		}
		if match := agyConvFile.FindStringSubmatch(filepath.Base(name)); match != nil {
			if id != "" && match[1] != id {
				return ""
			}
			id = match[1]
		}
	}
	return id
}

// AgyUsage totals tokens recorded in an agy conversation transcript.
func AgyUsage(ctx context.Context, id string) (string, TokenUsage, bool) {
	var total TokenUsage
	path := agyTranscriptPath(id)
	if path == "" {
		return "", total, false
	}
	file, err := os.Open(path)
	if err != nil {
		return "", total, false
	}
	defer func() { _ = file.Close() }()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(nil, 16<<20)
	model := ""
	found := false
	for scanner.Scan() {
		if ctx.Err() != nil {
			return "", total, false
		}
		var e struct {
			Type            string `json:"type"`
			Model           string `json:"model"`
			InputTokens     int64  `json:"input_tokens"`
			OutputTokens    int64  `json:"output_tokens"`
			CacheReadTokens int64  `json:"cache_read_tokens"`
		}
		if json.Unmarshal(scanner.Bytes(), &e) != nil || e.Type != "PLANNER_RESPONSE" {
			continue
		}
		if e.InputTokens == 0 && e.OutputTokens == 0 && e.CacheReadTokens == 0 {
			continue
		}
		found = true
		total.In += e.InputTokens
		total.Out += e.OutputTokens
		total.Read += e.CacheReadTokens
		if e.Model != "" {
			model = e.Model
		}
	}
	if scanner.Err() != nil || !found {
		return "", total, false
	}
	return model, total, true
}

// OpenCodeState locates OpenCode's local SQLite database.
func OpenCodeState() string {
	if custom := os.Getenv("OPENCODE_DATA"); custom != "" {
		if info, err := os.Stat(custom); err == nil {
			if info.IsDir() {
				p := filepath.Join(custom, "opencode.db")
				if _, err := os.Stat(p); err == nil {
					return p
				}
			} else {
				return custom
			}
		}
	}
	p := filepath.Join(store.Home("XDG_DATA_HOME", ".local/share"), "opencode", "opencode.db")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}

// OpenCodeActivity reads the latest live session status for a workspace from
// OpenCode's local SQLite database.
func OpenCodeActivity(dir string) Activity {
	if dir == "" {
		return Activity{}
	}
	db := OpenCodeState()
	if db == "" {
		return Activity{}
	}
	alt := strings.TrimPrefix(dir, "/private")
	if alt == dir {
		alt = "/private" + dir
	}
	if !store.SameDir(dir, alt) {
		alt = dir
	}
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	query := `SELECT id, coalesce(title,'') AS title, coalesce(time_busy,0) AS busy, coalesce(time_idle,0) AS idle, coalesce(time_compacting,0) AS compacting FROM session_v2 WHERE time_archived IS NULL AND directory IN ('` + strings.ReplaceAll(dir, "'", "''") + `','` + strings.ReplaceAll(alt, "'", "''") + `') ORDER BY time_updated DESC LIMIT 1`
	b, err := exec.CommandContext(ctx, "sqlite3", "-readonly", "-json", db, query).Output()
	var rows []struct {
		ID         string
		Title      string
		Busy       int64
		Idle       int64
		Compacting int64
	}
	if err != nil || json.Unmarshal(b, &rows) != nil || len(rows) != 1 || !SafeID.MatchString(rows[0].ID) {
		return Activity{}
	}
	r := rows[0]
	status := ""
	if r.Compacting > 0 || (r.Busy > 0 && r.Busy > r.Idle) {
		status = "working"
	} else if r.Idle > 0 {
		status = "idle"
	}
	return Activity{Status: status, Title: termtext.Title(r.Title), Thread: r.ID}
}

// OpenCodeUsage reads token counts for an exact OpenCode session ID from opencode.db.
func OpenCodeUsage(ctx context.Context, id string) (string, TokenUsage, bool) {
	var total TokenUsage
	if !SafeID.MatchString(id) {
		return "", total, false
	}
	db := OpenCodeState()
	if db == "" {
		return "", total, false
	}
	query := "SELECT coalesce(model,'') AS model, tokens_input, tokens_output, tokens_cache_read, tokens_cache_write FROM session_v2 WHERE id='" + id + "'"
	b, err := exec.CommandContext(ctx, "sqlite3", "-readonly", "-json", db, query).Output()
	var rows []struct {
		Model string `json:"model"`
		In    int64  `json:"tokens_input"`
		Out   int64  `json:"tokens_output"`
		Read  int64  `json:"tokens_cache_read"`
		Write int64  `json:"tokens_cache_write"`
	}
	if err != nil || json.Unmarshal(b, &rows) != nil || len(rows) != 1 {
		return "", total, false
	}
	r := rows[0]
	if r.In == 0 && r.Out == 0 && r.Read == 0 && r.Write == 0 {
		return "", total, false
	}
	total = TokenUsage{In: r.In, Out: r.Out, Read: r.Read, Write: r.Write}
	return r.Model, total, true
}

var grokNumber = regexp.MustCompile(`[0-9][0-9,]*`)

// GrokUsage queries persisted token totals for a Grok session ID.
func GrokUsage(ctx context.Context, id string) (string, int64, bool) {
	if !SafeID.MatchString(id) {
		return "", 0, false
	}
	cmd := exec.CommandContext(ctx, "grok", "usage", "--json", id)
	cmd.Env = Environment("grok", false)
	cmd.WaitDelay = 250 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return "", 0, false
	}
	var payload struct {
		Model        string `json:"model"`
		TotalTokens  int64  `json:"total_tokens"`
		InputTokens  int64  `json:"input_tokens"`
		OutputTokens int64  `json:"output_tokens"`
		Tokens       int64  `json:"tokens"`
	}
	if json.Unmarshal(out, &payload) == nil {
		total := payload.TotalTokens
		if total == 0 {
			total = payload.Tokens
		}
		if total == 0 {
			total = payload.InputTokens + payload.OutputTokens
		}
		if total > 0 {
			return payload.Model, total, true
		}
	}
	// Fallback for text output containing a "total" token count line.
	for line := range strings.SplitSeq(strings.ToLower(string(out)), "\n") {
		if !strings.Contains(line, "total") || !strings.Contains(line, "token") {
			continue
		}
		if match := grokNumber.FindString(line); match != "" {
			if n, err := strconv.ParseInt(strings.ReplaceAll(match, ",", ""), 10, 64); err == nil && n > 0 {
				return "", n, true
			}
		}
	}
	return "", 0, false
}
