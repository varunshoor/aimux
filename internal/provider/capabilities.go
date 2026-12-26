package provider

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/varunshoor/aimux/internal/store"
	"github.com/varunshoor/aimux/internal/termtext"
)

type Resumable interface {
	History(context.Context, string) ([]Conversation, error)
	ResumeArgs(string) ([]string, error)
}

type Models interface {
	DiscoverModels(context.Context, string) []Option
}

type Handoff interface {
	HandoffArgs(string) []string
}

type TranscriptReader interface {
	Transcript(string) string
}

type Activity struct{ Status, Title, Thread string }

type ActivityReader interface {
	Activity(pid, dir string) Activity
}

type Usage struct {
	Model     string
	Breakdown *TokenUsage
	Total     int64
}

type UsageReader interface {
	Usage(context.Context, string) (Usage, bool)
}

func (b builtin) History(ctx context.Context, dir string) ([]Conversation, error) {
	return History(ctx, string(b), dir)
}

func (b builtin) ResumeArgs(thread string) ([]string, error) { return ResumeArgs(string(b), thread) }

func (b builtin) DiscoverModels(ctx context.Context, dir string) []Option {
	return DiscoverModels(ctx, string(b), dir)
}

func (b builtin) Transcript(thread string) string { return Transcript(b.Program(), thread) }

type claude struct{ forking }
type codex struct{ forking }
type opencode struct{ builtin }
type agy struct{ builtin }
type grok struct{ forking }

func (claude) Activity(pid, dir string) Activity {
	if pid == "" || filepath.Base(pid) != pid {
		return Activity{}
	}
	data, err := os.ReadFile(filepath.Join(store.Home("CLAUDE_CONFIG_DIR", ".claude"), "sessions", pid+".json"))
	var meta struct{ Cwd, Name, Status, SessionID string }
	if err != nil || json.Unmarshal(data, &meta) != nil || !store.SameDir(meta.Cwd, dir) || !SafeID.MatchString(meta.SessionID) {
		return Activity{}
	}
	return Activity{strings.ToLower(meta.Status), termtext.Title(meta.Name), meta.SessionID}
}

func (claude) Usage(ctx context.Context, thread string) (Usage, bool) {
	model, u, ok := ClaudeUsage(ctx, thread)
	return Usage{Model: model, Breakdown: &u}, ok
}

func (codex) Usage(ctx context.Context, thread string) (Usage, bool) {
	model, tokens, ok := CodexUsage(ctx, thread)
	return Usage{Model: model, Total: tokens}, ok
}

func (opencode) Activity(_ string, dir string) Activity {
	return OpenCodeActivity(dir)
}

func (opencode) Usage(ctx context.Context, thread string) (Usage, bool) {
	model, u, ok := OpenCodeUsage(ctx, thread)
	return Usage{Model: model, Breakdown: &u}, ok
}

func (agy) Usage(ctx context.Context, thread string) (Usage, bool) {
	model, u, ok := AgyUsage(ctx, thread)
	return Usage{Model: model, Breakdown: &u}, ok
}

func (grok) Usage(ctx context.Context, thread string) (Usage, bool) {
	model, tokens, ok := GrokUsage(ctx, thread)
	return Usage{Model: model, Total: tokens}, ok
}

// ThreadID is an on-demand lookup. Avoid running lsof in the polling loop.
func ThreadID(id, pid, observed, saved string) string {
	switch id {
	case "codex":
		if live := CodexThread(pid); live != "" {
			return live
		}
	case "agy":
		if live := AgyThread(pid); live != "" {
			return live
		}
	}
	if observed != "" {
		return observed
	}
	return saved
}
