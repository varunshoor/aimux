package ui

import (
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"

	"github.com/charmbracelet/x/ansi"
)

func (f *forkMenu) loadExcerpt() {
	f.excerpt = ""
	if reader, ok := provider.Builtin(f.source.Provider).(provider.TranscriptReader); ok {
		f.excerpt = reader.Transcript(f.thread)
	}
	f.origin = "Recent messages"
	if f.excerpt == "" {
		// Only use a prompt with evidence of submission on the visible screen.
		// A CLI redraw, scrollback, draft or tool output is not a transcript.
		screen, _ := tmux.Output("capture-pane", "-pJ", "-t", f.source.Pane)
		f.origin = "Visible prompt only"
		if prompt := termtext.VisiblePrompt(screen, true); prompt != "" {
			f.excerpt = provider.ClipMessage("User: " + termtext.Clean(ansi.Strip(prompt)))
		}
	}
}
