package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/varunshoor/aimux/internal/store"

	"github.com/charmbracelet/x/ansi"
)

func transcriptPath(provider, id string) string {
	if !SafeID.MatchString(id) {
		return ""
	}
	switch provider {
	case "claude":
		files, _ := filepath.Glob(filepath.Join(store.Home("CLAUDE_CONFIG_DIR", ".claude"), "projects", "*", id+".jsonl"))
		if len(files) == 1 {
			return files[0]
		}
	case "codex":
		db := codexState()
		if db == "" {
			return ""
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		b, err := exec.CommandContext(ctx, "sqlite3", "-readonly", db, "SELECT rollout_path FROM threads WHERE id='"+id+"'").Output()
		path := strings.TrimSuffix(string(b), "\n")
		if err == nil && filepath.IsAbs(path) && strings.HasSuffix(path, "-"+id+".jsonl") {
			return path
		}
	case "agy":
		return agyTranscriptPath(id)
	}
	return ""
}

// agyTranscriptPath searches the default agy home and any configured account
// homes for a conversation's transcript.jsonl.
func agyTranscriptPath(id string) string {
	if !SafeID.MatchString(id) {
		return ""
	}
	rel := filepath.Join("brain", id, ".system_generated", "logs", "transcript.jsonl")
	candidates := []string{filepath.Join(store.Home("", ".gemini/antigravity-cli"), rel)}
	for _, root := range agyProfileHomes() {
		candidates = append(candidates, filepath.Join(root, ".gemini", "antigravity-cli", rel))
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

type chatMessage struct {
	Type, Role string
	Content    json.RawMessage
}

func cleanTranscriptText(text string) string {
	text = strings.TrimSpace(ansi.Strip(text))
	if text == "" || strings.HasPrefix(text, "<") || strings.HasPrefix(text, "# AGENTS.md instructions") || strings.HasPrefix(text, "This session is being continued from a previous conversation") {
		return ""
	}
	return strings.Map(func(r rune) rune {
		if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return ' '
		}
		return r
	}, text)
}

func unwrapAgyUserRequest(raw string) string {
	if start := strings.Index(raw, "<USER_REQUEST>"); start >= 0 {
		body := raw[start+len("<USER_REQUEST>"):]
		if end := strings.Index(body, "</USER_REQUEST>"); end >= 0 {
			return strings.TrimSpace(body[:end])
		}
		return strings.TrimSpace(body)
	}
	if cut := strings.Index(raw, "<ADDITIONAL_METADATA>"); cut >= 0 {
		raw = raw[:cut]
	}
	return strings.TrimSpace(raw)
}

func parseTurn(line []byte, provider, id string) string {
	if provider == "agy" {
		var row struct {
			Type     string `json:"type"`
			Content  string `json:"content"`
			Response string `json:"response"`
			Text     string `json:"text"`
		}
		if json.Unmarshal(line, &row) != nil {
			return ""
		}
		switch row.Type {
		case "USER_INPUT":
			text := cleanTranscriptText(unwrapAgyUserRequest(row.Content))
			if text == "" {
				return ""
			}
			return "User: " + text
		case "PLANNER_RESPONSE":
			text := row.Response
			if text == "" {
				text = row.Content
			}
			if text == "" {
				text = row.Text
			}
			text = cleanTranscriptText(text)
			if text == "" {
				return ""
			}
			return "Assistant: " + text
		default:
			return ""
		}
	}
	var row struct {
		Type, SessionID                       string
		IsSidechain, IsMeta, IsCompactSummary bool
		Message, Payload                      chatMessage
	}
	if json.Unmarshal(line, &row) != nil {
		return ""
	}
	msg := row.Message
	switch provider {
	case "claude":
		if row.IsSidechain || row.IsMeta || row.IsCompactSummary || row.SessionID != id || row.Type != msg.Role {
			return ""
		}
	case "codex":
		msg = row.Payload
		if row.Type != "response_item" || msg.Type != "message" {
			return ""
		}
	default:
		return ""
	}
	if msg.Role != "user" && msg.Role != "assistant" {
		return ""
	}
	var text string
	if json.Unmarshal(msg.Content, &text) != nil {
		var blocks []struct{ Type, Text string }
		if json.Unmarshal(msg.Content, &blocks) != nil {
			return ""
		}
		var parts []string
		for _, b := range blocks {
			if b.Type == "text" || b.Type == "input_text" || b.Type == "output_text" {
				parts = append(parts, b.Text)
			}
		}
		text = strings.Join(parts, "\n")
	}
	text = cleanTranscriptText(text)
	if text == "" {
		return ""
	}
	return map[string]string{"user": "User", "assistant": "Assistant"}[msg.Role] + ": " + text
}

// TranscriptTurns returns all sanitized User/Assistant turns in chronological
// order for any supported built-in provider.
func TranscriptTurns(provider, id string) []string {
	if !SafeID.MatchString(id) {
		return nil
	}
	switch provider {
	case "opencode":
		return openCodeTranscriptTurns(id)
	case "grok":
		return grokTranscriptTurns(id)
	}
	path := transcriptPath(provider, id)
	if path == "" {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	const limit = 8 << 20
	data, err := io.ReadAll(io.NewSectionReader(file, max(0, info.Size()-limit), limit))
	if err != nil {
		return nil
	}
	var turns []string
	for line := range bytes.Lines(data) {
		text := parseTurn(bytes.TrimSpace(line), provider, id)
		if text == "" || (len(turns) > 0 && text == turns[len(turns)-1]) {
			continue
		}
		turns = append(turns, text)
	}
	return turns
}

func openCodeTranscriptTurns(id string) []string {
	if db := OpenCodeState(); db != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		query := "SELECT m.type AS role, coalesce(json_extract(p.data, '$.text'), '') AS text FROM session_message m JOIN session_part p ON p.message_id = m.id AND p.session_id = m.session_id WHERE m.session_id = '" + id + "' AND m.type IN ('user', 'assistant') AND p.type = 'text' ORDER BY m.seq ASC, p.ordinal ASC"
		b, err := exec.CommandContext(ctx, "sqlite3", "-readonly", "-json", db, query).Output()
		if err == nil && len(bytes.TrimSpace(b)) > 0 {
			var rows []struct {
				Role string `json:"role"`
				Text string `json:"text"`
			}
			if json.Unmarshal(b, &rows) == nil {
				var turns []string
				for _, r := range rows {
					text := cleanTranscriptText(r.Text)
					if text == "" {
						continue
					}
					role := map[string]string{"user": "User", "assistant": "Assistant"}[r.Role]
					if role == "" {
						continue
					}
					turn := role + ": " + text
					if len(turns) > 0 && turns[len(turns)-1] == turn {
						continue
					}
					turns = append(turns, turn)
				}
				if len(turns) > 0 {
					return turns
				}
			}
		}
	}
	// Fallback to opencode session export JSON when SQLite is unavailable.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "opencode", "session", "export", id)
	cmd.Env = Environment("opencode", false)
	cmd.WaitDelay = 250 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return parseOpenCodeExport(out)
}

func parseOpenCodeExport(data []byte) []string {
	var exported struct {
		Messages []struct {
			Role  string `json:"role"`
			Type  string `json:"type"`
			Text  string `json:"text"`
			Parts []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"messages"`
	}
	if json.Unmarshal(data, &exported) != nil {
		return nil
	}
	var turns []string
	for _, m := range exported.Messages {
		role := m.Role
		if role == "" {
			role = m.Type
		}
		if role != "user" && role != "assistant" {
			continue
		}
		var parts []string
		if m.Text != "" {
			parts = append(parts, m.Text)
		}
		for _, p := range m.Parts {
			if p.Type == "text" && p.Text != "" {
				parts = append(parts, p.Text)
			}
		}
		text := cleanTranscriptText(strings.Join(parts, "\n"))
		if text == "" {
			continue
		}
		turn := map[string]string{"user": "User", "assistant": "Assistant"}[role] + ": " + text
		if len(turns) > 0 && turns[len(turns)-1] == turn {
			continue
		}
		turns = append(turns, turn)
	}
	return turns
}

func grokTranscriptTurns(id string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "grok", "export", id)
	cmd.Env = Environment("grok", false)
	cmd.WaitDelay = 250 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return parseMarkdownTranscript(string(out))
}

func parseMarkdownTranscript(md string) []string {
	var turns []string
	role := ""
	var buf []string
	flush := func() {
		if role == "" {
			buf = nil
			return
		}
		text := cleanTranscriptText(strings.Join(buf, "\n"))
		buf = nil
		if text == "" {
			return
		}
		turn := role + ": " + text
		if len(turns) == 0 || turns[len(turns)-1] != turn {
			turns = append(turns, turn)
		}
	}
	for line := range strings.SplitSeq(md, "\n") {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(strings.TrimLeft(trimmed, "#* "))
		lower = strings.TrimRight(lower, "*: ")
		switch {
		case strings.HasPrefix(trimmed, "#") && (lower == "user" || lower == "human"):
			flush()
			role = "User"
		case strings.HasPrefix(trimmed, "#") && (lower == "assistant" || lower == "grok" || lower == "model"):
			flush()
			role = "Assistant"
		case strings.HasPrefix(trimmed, "User: "):
			flush()
			role = "User"
			buf = append(buf, strings.TrimPrefix(trimmed, "User: "))
		case strings.HasPrefix(trimmed, "Assistant: "):
			flush()
			role = "Assistant"
			buf = append(buf, strings.TrimPrefix(trimmed, "Assistant: "))
		case strings.HasPrefix(trimmed, "Grok: "):
			flush()
			role = "Assistant"
			buf = append(buf, strings.TrimPrefix(trimmed, "Grok: "))
		default:
			if role != "" {
				buf = append(buf, line)
			}
		}
	}
	flush()
	return turns
}

// Transcript returns recent user and assistant messages for a review.
// Keep recent complete turns first. Never include raw records, tools or reasoning.
func Transcript(provider, id string) string {
	all := TranscriptTurns(provider, id)
	if len(all) == 0 {
		return ""
	}
	return joinRecentTurns(all, 6000)
}

func joinRecentTurns(all []string, limit int) string {
	if limit <= 0 {
		limit = 6000
	}
	var turns []string
	size := 0
	for i := len(all) - 1; i >= 0 && size < limit; i-- {
		text := all[i]
		if text == "" || len(turns) > 0 && text == turns[len(turns)-1] {
			continue
		}
		if size+len(text) > limit {
			if len(turns) > 0 {
				break
			}
			text = ClipMessageLimit(text, limit)
		}
		turns = append(turns, text)
		size += len(text) + 2
	}
	slices.Reverse(turns)
	return strings.Join(turns, "\n\n")
}

// ClipMessage bounds the excerpt included in a provider prompt.
func ClipMessage(s string) string {
	return ClipMessageLimit(s, 6000)
}

// ClipMessageLimit bounds a message to at most limit bytes on a valid UTF-8 boundary.
func ClipMessageLimit(s string, limit int) string {
	if limit <= 20 {
		limit = 20
	}
	if len(s) <= limit {
		return s
	}
	n := limit - 20
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "… [truncated]"
}
