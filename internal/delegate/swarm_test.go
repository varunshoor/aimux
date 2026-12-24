package delegate

import (
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/worktree"
)

func TestSwarmValidation(t *testing.T) {
	agents := []Worker{{Provider: "claude", Model: "opus", Effort: "max"}, {Provider: "claude", Model: "sonnet", Effort: "high"}}
	for _, mode := range []string{"compete", "review"} {
		if err := (SwarmRequest{Mode: mode, Task: "test", Workers: agents}).Validate(); err != nil {
			t.Fatal(err)
		}
	}
	for _, req := range []SwarmRequest{
		{Mode: "divide", Task: "test", Workers: agents},
		{Mode: "review", Workers: agents},
		{Mode: "review", Task: "a\x00b", Workers: agents},
		{Mode: "review", Task: strings.Repeat("x", 4097), Workers: agents},
		{Mode: "review", Task: "test", Workers: agents[:1]},
		{Mode: "review", Task: "test", Workers: make([]Worker, 5)},
		{Mode: "review", Task: "test", Workers: append(agents, Worker{Provider: "sh"})},
		{Mode: "review", Task: "test", Workers: append(agents, Worker{Provider: "codex", Model: "--flag"})},
		{Mode: "review", Task: "test", Workers: append(agents, Worker{Provider: "opencode", Model: "vendor/model#low", Effort: "high"})},
	} {
		if req.Validate() == nil {
			t.Fatal(req)
		}
	}
}

func TestSwarmResultRejectsMissingMember(t *testing.T) {
	s := Result{Provider: "swarm-1", Members: []Result{{Pane: "closed"}}, Text: "first\n\x1b[201~other"}
	if s.verify("$1") == nil {
		t.Fatal("allowed stale bundle")
	}
	if got := s.Message("compare"); !strings.Contains(got, "Swarm results from swarm-1") || !strings.Contains(got, "> first\n> other") || strings.Contains(got, "\x1b") {
		t.Fatal(got)
	}
}

func TestSwarmSnapshot(t *testing.T) {
	r := worktree.Record{Source: "repo", ParentRef: "main", StartHead: "hash", StartIndex: "index", StartTree: "tree"}
	if !sameStart(r, r) {
		t.Fatal(r)
	}
	for _, field := range []string{"index", "commit", "tree", "repo", "ref"} {
		other := r
		switch field {
		case "index":
			other.StartIndex = "new"
		case "commit":
			other.StartHead = "new"
		case "tree":
			other.StartTree = "new"
		case "repo":
			other.Source = "new"
		case "ref":
			other.ParentRef = "new"
		}
		if sameStart(r, other) {
			t.Fatal(field)
		}
	}
}
