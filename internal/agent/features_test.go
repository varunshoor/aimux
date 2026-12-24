package agent

import (
	"testing"

	"github.com/varunshoor/aimux/internal/termtext"

	"github.com/charmbracelet/x/ansi"
)

func TestGroupLabel(t *testing.T) {
	for title, want := range map[string]string{
		"so that everything is idiomatic":            "idiomatic",
		"Fix the parser":                             "fix-parser",
		"Could you please review the checkout flow?": "review-checkout",
		"\033[32mOAuth\033[m   callbacks / review":   "oauth-callbacks",
		"CLI":                         "CLI",
		"認証 チェック 修正":                  "認証-チェック",
		"concurrency instrumentation": "concurrency",
		"abcdefghijklmnopqrstuv":      "abcdefghijklmnopqrst",
		"myapp-42":                    "Conversation",
		"...":                         "Conversation",
	} {
		l := Lineage{Title: title}
		if got := l.GroupLabel("/tmp/myapp"); got != want || ansi.StringWidth(got) > 20 {
			t.Errorf("GroupLabel(%q) = %q, want %q", title, got, want)
		}
	}
	manual := Lineage{Title: "My checkout review", Renamed: true}
	if got := manual.GroupLabel(""); got != manual.Title {
		t.Fatalf("manual label changed to %q", got)
	}
}

func TestDetection(t *testing.T) {
	for _, tc := range []struct{ screen, progress, native, want string }{
		{"Working (esc to interrupt)", "", "", "Working"},
		{"Do you want to proceed?", "", "busy", "Input"},
		{"", "paused", "", "Input"}, {"", "error", "", "Error"},
		{"", "", "idle", "Idle"}, {"", "", "busy", "Working"},
	} {
		if got := classify(tc.screen, tc.progress, tc.native, false); got != tc.want {
			t.Errorf("%+v: got %s", tc, got)
		}
	}
	if got := termtext.PromptTitle("› Fix billing\n• Working (esc to interrupt)"); got != "Fix billing" {
		t.Fatal(got)
	}
	if got := termtext.PromptTitle("❯ unfinished draft"); got != "" {
		t.Fatal(got)
	}
}
