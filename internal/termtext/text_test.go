package termtext

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestTitleWidth(t *testing.T) {
	title := Title("\033[31mone\t two\n" + strings.Repeat("猫", 60) + "\033[0m")
	if !strings.HasPrefix(title, "one two ") || !strings.HasSuffix(title, "…") || ansi.StringWidth(title) > 100 {
		t.Fatalf("invalid title %q", title)
	}
}

func TestCodexComposerHintIsNotATitle(t *testing.T) {
	screen := "› Ask Codex to do anything\n• Working\n› Review the changes\n• Done"
	if title := PromptTitle(screen); title != "Review the changes" {
		t.Fatal(title)
	}
}

func TestMessagePreservesLinesWithoutTerminalCommands(t *testing.T) {
	got := Message("first\r\n\033[31msecond\033[0m\033[201~\rthird")
	if got != "first\nsecond\nthird" {
		t.Fatalf("message = %q", got)
	}
}
