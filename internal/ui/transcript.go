package ui

import (
	"strings"

	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"
	"github.com/varunshoor/aimux/internal/worktree"

	"github.com/charmbracelet/x/ansi"
)

func (f *forkMenu) loadExcerpt() {
	f.loadExcerptWithPolicy(provider.CompactionPolicy{AutoCompactOnHandoff: true, MaxHandoffBytes: 6000})
}

func (f *forkMenu) loadExcerptWithPolicy(policy provider.CompactionPolicy) {
	f.excerpt = ""
	f.rawExcerpt = ""
	f.compactedExcerpt = ""
	maxBytes := policy.MaxHandoffBytes
	if maxBytes <= 0 {
		maxBytes = 6000
	}
	if _, ok := provider.Builtin(f.source.Provider).(provider.TranscriptReader); ok {
		turns := provider.TranscriptTurns(f.source.Provider, f.thread)
		if len(turns) > 0 {
			f.rawExcerpt = provider.Transcript(f.source.Provider, f.thread)
			f.compactedExcerpt = provider.CompactTranscript(turns, maxBytes)
			if policy.AutoCompactOnHandoff && f.compactedExcerpt != f.rawExcerpt {
				f.excerpt = f.compactedExcerpt
				f.compacted = true
				f.origin = "Compacted context"
			} else {
				f.excerpt = f.rawExcerpt
				f.compacted = false
				f.origin = "Recent messages"
			}
		} else {
			f.excerpt = provider.Builtin(f.source.Provider).(provider.TranscriptReader).Transcript(f.thread)
			f.rawExcerpt = f.excerpt
			f.origin = "Recent messages"
		}
	}
	if f.excerpt == "" {
		// Only use a prompt with evidence of submission on the visible screen.
		// A CLI redraw, scrollback, draft or tool output is not a transcript.
		screen, _ := tmux.Output("capture-pane", "-pJ", "-t", f.source.Pane)
		f.origin = "Visible prompt only"
		if prompt := termtext.VisiblePrompt(screen, true); prompt != "" {
			f.excerpt = provider.ClipMessage("User: " + termtext.Clean(ansi.Strip(prompt)))
			f.rawExcerpt = f.excerpt
		}
	}
}

func checkoutContextSummary(dir string) string {
	var lines []string
	if summary, err := worktree.Git(dir, nil, "status", "--short", "--branch", "--untracked-files=no"); err == nil {
		if text := strings.TrimSpace(string(summary)); text != "" {
			rows := strings.Split(text, "\n")
			lines = append(lines, "Current checkout (tracked files)")
			lines = append(lines, rows[:min(len(rows), 12)]...)
		}
	}
	if stat, err := worktree.Git(dir, nil, "diff", "--shortstat"); err == nil {
		if text := strings.TrimSpace(string(stat)); text != "" {
			lines = append(lines, "Diff: "+text)
		}
	}
	return strings.Join(lines, "\n")
}
