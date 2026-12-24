// Package termtext extracts and sanitizes text from terminal output.
package termtext

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// Title collapses whitespace and bounds a label to 100 terminal columns.
func Title(s string) string {
	s = strings.Join(strings.Fields(Clean(ansi.Strip(s))), " ")
	return ansi.Truncate(s, 100, "…")
}

// ContainsAny reports whether text contains at least one of the given
// substrings.
func ContainsAny(text string, words ...string) bool {
	for _, word := range words {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}

// PromptTitle extracts a short title from the first visible submitted prompt.
// Require a response or activity below it to exclude unsent drafts.
func PromptTitle(screen string) string { return Title(VisiblePrompt(screen, false)) }

// VisiblePrompt finds the first or last prompt followed by evidence of
// activity.
func VisiblePrompt(screen string, latest bool) string {
	var found string
	lines := strings.Split(screen, "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "❯ ") && !strings.HasPrefix(line, "› ") && !strings.HasPrefix(line, "┃ ") && !strings.HasPrefix(line, "> ") {
			continue
		}
		text := strings.TrimSpace(strings.TrimLeft(line, "❯›┃> "))
		if text == "" || text == "Ask Codex to do anything" || strings.HasPrefix(text, "/") || ContainsAny(strings.ToLower(text), "try \"", "ask anything", "type a message", "use /", "for shortcuts", "write tests for @filename", "what would you like") {
			continue
		}
		for _, after := range lines[i+1:] {
			s := strings.TrimSpace(after)
			if strings.HasPrefix(s, "❯ ") || strings.HasPrefix(s, "› ") || strings.HasPrefix(s, "> ") {
				break
			}
			if strings.HasPrefix(s, "•") || strings.HasPrefix(s, "●") || strings.HasPrefix(s, "✦") || strings.HasPrefix(s, "╹") || ContainsAny(s, "esc to interrupt", "esc to cancel", "▣  Build", "▣  Plan") {
				if !latest {
					return text
				}
				found = text
				break
			}
		}
	}
	return found
}

// Message removes terminal controls while preserving line breaks for bracketed
// paste.
// In particular, never let pasted output end the bracketed paste early.
func Message(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(strings.ToValidUTF8(s, ""))))
}

// Clean replaces control characters with spaces for single-line rendering.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}
