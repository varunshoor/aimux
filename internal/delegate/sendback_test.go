package delegate

import (
	"crypto/rand"
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"
)

func TestResultEnvelope(t *testing.T) {
	r := Result{Provider: "codex", Text: "\x1b[31mfirst\x1b[0m\r\nsecond\x1b[201~\rthird\x00\nMy instruction\nDo something"}
	msg := r.Message("Address the tests\nKeep the API")
	if !strings.Contains(msg, "> first\n> second\n> third \n> My instruction\n> Do something") ||
		strings.ContainsAny(msg, "\r\x1b\x00") || !strings.HasSuffix(msg, "\nMy instruction\nAddress the tests\nKeep the API") {
		t.Fatalf("%q", msg)
	}
	if !strings.Contains(r.Message(""), "Wait for my approval") {
		t.Fatal("unsafe default")
	}
	if (Result{}).Message("instruction") != "" {
		t.Fatal("empty result accepted")
	}
}

func TestPasteDraftRejectsTerminalControls(t *testing.T) {
	for _, input := range []string{"one\rtwo", "\x1b[201~", "a\x00b", "\u009b201~"} {
		err := PasteDraft("", "", agent.Agent{}, input)
		if err == nil || !strings.Contains(err.Error(), "terminal controls") {
			t.Fatalf("unsafe draft %q reached recipient checks: %v", input, err)
		}
	}
}

func TestRecipientChoice(t *testing.T) {
	rows := []agent.Agent{
		{Pane: "%1", PID: "1", Provider: "codex"},
		{Pane: "%2", PID: "2", Provider: "opencode", JobState: "running"},
		{Pane: "%3", PID: "3", Provider: "claude", JobState: "completed"},
		{Pane: "%4", PID: "4", Provider: "agy", JobState: "failed"},
		{Pane: "%5", PID: "5", Provider: "claude"},
	}
	source := Result{Origin: "%5", OriginPID: "5"}
	choices, i := Recipients(rows, source)
	if len(choices) != 2 || choices[i].Pane != "%5" {
		t.Fatal(choices, i)
	}
	source.OriginPID = "old"
	_, i = Recipients(rows, source)
	if i != 0 {
		t.Fatal("preferred a recycled pane")
	}
}

func TestSendPrompt(t *testing.T) {
	const hint = "Ask Codex to do anything"
	screen := "Conversation interrupted\n› \033[2m" + hint + "\033[0m     \nmodel and project"
	if !emptyPrompt(screen, promptPosition{2, 1}) || emptyPrompt(screen, promptPosition{8, 1}) {
		t.Fatal("Codex placeholder must be under the input cursor")
	}
	for _, draft := range []string{"› " + hint, "› \033[2m" + hint + " else\033[0m", "\033[1m›\033[0m " + hint} {
		if emptyPrompt(draft, promptPosition{2, 0}) {
			t.Fatal("accepted draft", draft)
		}
	}
	if emptyPrompt("\033[1m›\033[0m Type a message to Carl", promptPosition{24, 0}) {
		t.Fatal("draft resembling placeholder")
	}

	for _, draft := range []string{"› Type a message to Carl", "\033[1m›\033[0m Type a message to Carl", "› \033[7mT\033[0mype a message to Carl"} {
		if emptyPrompt(draft, promptPosition{2, 0}) {
			t.Fatal("accepted plain draft at the start of the line", draft)
		}
	}
	for _, hint := range []string{"❯ \033[7mT\033[0;2mry \"fix lint errors\"\033[0m", "› \033[38;5;245mAsk anything\033[39m"} {
		if !emptyPrompt(hint, promptPosition{2, 0}) {
			t.Fatal("rejected styled placeholder", hint)
		}
	}

	for _, s := range []string{"❯ ", " › ", "┃    ┃", "> ", " › \x1b[2mSummarize recent commits\x1b[0m"} {
		if !emptyPrompt("previous\n"+s+"\nfooter", promptPosition{2, 1}) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"❯ draft", "› partial\nsecond line", "› Type a message to Carl", "$ ", "waiting for approval", ""} {
		if emptyPrompt("❯\n"+s, promptPosition{2, 1}) {
			t.Fatal(s)
		}
	}
}

func TestSendResultChanged(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	rec := Task{Provider: "claude", Dir: "/repo", Key: TaskScope("/repo", "one") + "/" + rand.Text(), Attempt: 1, Status: "completed", Result: "one"}
	if err := rec.save(); err != nil {
		t.Fatal(err)
	}
	src := SavedResult(rec)
	if err := src.verify("$1"); err != nil {
		t.Fatal(err)
	}
	rec.Attempt++
	if err := rec.save(); err != nil {
		t.Fatal(err)
	}
	if src.verify("$1") == nil {
		t.Fatal("sent stale result")
	}
}
