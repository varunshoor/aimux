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
	}
	return ""
}

type chatMessage struct {
	Type, Role string
	Content    json.RawMessage
}

func parseTurn(line []byte, provider, id string) string {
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
	text = strings.TrimSpace(ansi.Strip(text))
	if text == "" || strings.HasPrefix(text, "<") || strings.HasPrefix(text, "# AGENTS.md instructions") || strings.HasPrefix(text, "This session is being continued from a previous conversation") {
		return ""
	}
	text = strings.Map(func(r rune) rune {
		if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return ' '
		}
		return r
	}, text)
	return map[string]string{"user": "User", "assistant": "Assistant"}[msg.Role] + ": " + text
}

// Transcript returns recent user and assistant messages for a review.
// Keep recent complete turns first. Never include raw records, tools or reasoning.
func Transcript(provider, id string) string {
	path := transcriptPath(provider, id)
	if path == "" {
		return ""
	}
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	const limit = 8 << 20
	data, err := io.ReadAll(io.NewSectionReader(file, max(0, info.Size()-limit), limit))
	if err != nil {
		return ""
	}
	var turns []string
	size := 0
	for len(data) > 0 && size < 6000 {
		i := bytes.LastIndexByte(data, '\n')
		text := parseTurn(data[i+1:], provider, id)
		data = data[:max(0, i)]
		if text == "" || len(turns) > 0 && text == turns[len(turns)-1] {
			continue
		}
		if size+len(text) > 6000 {
			if len(turns) > 0 {
				break
			}
			text = ClipMessage(text)
		}
		turns = append(turns, text)
		size += len(text) + 2
	}
	slices.Reverse(turns)
	return strings.Join(turns, "\n\n")
}

// ClipMessage bounds the excerpt included in a provider prompt.
func ClipMessage(s string) string {
	if len(s) <= 6000 {
		return s
	}
	n := 5980
	for !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "… [truncated]"
}
