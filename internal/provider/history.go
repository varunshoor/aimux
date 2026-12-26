package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/varunshoor/aimux/internal/store"
	"github.com/varunshoor/aimux/internal/termtext"
)

// Conversation identifies a resumable entry in a provider's local history.
type Conversation struct {
	ID        string
	Title     string
	Updated   int64
	Directory string
}

// SafeID accepts the restricted identifier format used for transcript lookup.
var SafeID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

// ResumeArgs builds arguments for a specific saved conversation.
func ResumeArgs(provider, id string) ([]string, error) {
	if id == "" {
		return nil, nil
	}
	if !SafeID.MatchString(id) {
		return nil, errors.New("invalid conversation ID")
	}
	flag := map[string]string{"claude": "--resume", "codex": "resume", "opencode": "--session", "agy": "--conversation", "grok": "--resume"}[provider]
	if flag == "" {
		return nil, errors.New("unknown provider")
	}
	return []string{flag, id}, nil
}

// History reads provider-owned history for the requested directory.
func History(ctx context.Context, provider, dir string) ([]Conversation, error) {
	var rows []Conversation
	switch provider {
	case "claude", "agy":
		root := store.Home("CLAUDE_CONFIG_DIR", ".claude")
		if provider == "agy" {
			root = store.Home("", ".gemini/antigravity-cli")
		}
		return readHistory(filepath.Join(root, "history.jsonl"), provider, dir)
	case "codex":
		db := codexState()
		if db == "" {
			return nil, nil
		}
		// Read only title metadata for this exact working directory.
		alt := strings.TrimPrefix(dir, "/private")
		if alt == dir {
			alt = "/private" + dir
		}
		if !store.SameDir(dir, alt) {
			alt = dir
		}
		query := `SELECT id, substr(coalesce(nullif(name,''),nullif(title,''),first_user_message),1,160) AS title, updated_at AS updated FROM threads WHERE archived=0 AND (has_user_event=1 OR length(first_user_message)>0 OR length(title)>0 OR length(name)>0) AND cwd IN ('` + strings.ReplaceAll(dir, "'", "''") + `','` + strings.ReplaceAll(alt, "'", "''") + `') AND source='cli' ORDER BY updated_at DESC LIMIT 60`
		data, err := exec.CommandContext(ctx, "sqlite3", "-readonly", "-json", db, query).Output()
		if err != nil {
			return nil, errors.New("cannot read Codex index")
		}
		if len(data) == 0 {
			return nil, nil
		}
		if err = json.Unmarshal(data, &rows); err != nil {
			return nil, errors.New("unknown Codex format")
		}
	case "opencode":
		cmd := exec.CommandContext(ctx, "opencode", "session", "list", "--format", "json", "--max-count", "100")
		cmd.Env = Environment(provider, false)
		cmd.Dir = dir
		data, err := cmd.Output()
		if err != nil {
			return nil, errors.New("OpenCode list failed")
		}
		if err = json.Unmarshal(data, &rows); err != nil {
			return nil, errors.New("unknown OpenCode format")
		}
		rows = slices.DeleteFunc(rows, func(r Conversation) bool { return !store.SameDir(r.Directory, dir) })
	case "grok":
		cmd := exec.CommandContext(ctx, "grok", "sessions", "list", "--limit", "60")
		cmd.Env = Environment(provider, false)
		cmd.Dir = dir
		data, err := cmd.Output()
		if err != nil {
			return nil, errors.New("Grok list failed")
		}
		rows = parseGrokHistory(data, dir)
	default:
		return nil, errors.New("unknown provider")
	}
	rows = slices.DeleteFunc(rows, func(r Conversation) bool { return !SafeID.MatchString(r.ID) })
	for i := range rows {
		rows[i].Title = termtext.Title(rows[i].Title)
		if rows[i].Updated > 1e12 {
			rows[i].Updated /= 1000
		}
	}
	return rows, nil
}

func readHistory(path, provider, dir string) ([]Conversation, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	offset := max(0, st.Size()-8<<20)
	data, err := io.ReadAll(io.NewSectionReader(f, offset, 8<<20))
	if err != nil {
		return nil, err
	}
	byID := make(map[string]Conversation)
	for line := range bytes.Lines(data) {
		var row struct {
			Project, Workspace, Display, SessionID, ConversationID string
			Timestamp                                              int64
		}
		if json.Unmarshal(line, &row) != nil {
			continue
		}
		cwd, id := row.Project, row.SessionID
		if provider == "agy" {
			cwd, id = row.Workspace, row.ConversationID
			if u, err := url.Parse(cwd); err == nil && u.Scheme == "file" {
				cwd = u.Path
			}
		}
		if !store.SameDir(cwd, dir) || !SafeID.MatchString(id) {
			continue
		}
		r := byID[id]
		r.ID = id
		r.Updated = row.Timestamp / 1000
		if r.Title == "" && !strings.HasPrefix(strings.TrimSpace(row.Display), "/") {
			r.Title = termtext.Title(row.Display)
		}
		byID[id] = r
	}
	rows := make([]Conversation, 0, len(byID))
	for _, r := range byID {
		if r.Title != "" {
			rows = append(rows, r)
		}
	}
	slices.SortFunc(rows, func(a, b Conversation) int { return int(b.Updated - a.Updated) })
	return rows[:min(len(rows), 60)], nil
}

func parseGrokHistory(data []byte, dir string) []Conversation {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil
	}
	if trimmed[0] == '[' {
		var rows []Conversation
		if json.Unmarshal(trimmed, &rows) == nil {
			rows = slices.DeleteFunc(rows, func(r Conversation) bool {
				return r.Directory != "" && !store.SameDir(r.Directory, dir)
			})
			return rows
		}
	}
	var rows []Conversation
	for line := range strings.SplitSeq(string(trimmed), "\n") {
		line = strings.TrimSpace(line)
		lower := strings.ToLower(line)
		if line == "" || strings.HasPrefix(lower, "no sessions") || strings.HasPrefix(lower, "warning:") || strings.HasPrefix(lower, "id ") || strings.HasPrefix(line, "---") {
			continue
		}
		id, rest, _ := strings.Cut(line, "\t")
		if rest == "" {
			id, rest, _ = strings.Cut(line, "  ")
		}
		if rest == "" {
			id, rest, _ = strings.Cut(line, " ")
		}
		id = strings.TrimSpace(id)
		if !SafeID.MatchString(id) {
			continue
		}
		title := termtext.Title(strings.TrimSpace(rest))
		if title == "" {
			title = id
		}
		rows = append(rows, Conversation{ID: id, Title: title, Directory: dir})
	}
	return rows[:min(len(rows), 60)]
}
