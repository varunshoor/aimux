package ui

import (
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"
)

func TestHandoffDoesNotFork(t *testing.T) {
	f := forkMenu{handoff: true, shared: true, target: "claude", source: agent.Agent{Provider: "claude"}, thread: "known", excerpt: "User: review"}
	if f.native("claude") || !strings.Contains(f.flags("/work")[0], "handoff") {
		t.Fatal("handoff must use reviewed context")
	}
}
