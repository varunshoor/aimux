package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/agent"
)

func TestCloseRejectsRespawnedPane(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	// Same pane, owner and provider. Only the terminal process changed.
	t.Setenv("ROW", strings.Join([]string{
		"%9", "@1", "project", "0", "50", "claude", "", "222", "",
		"", "", "0", "", "", "", "1", "", "default", "",
	}, "\t"))
	script := "#!/bin/sh\n[ \"$1\" = list-panes ] || exit 1\nprintf '%s\\n' \"$ROW\"\n"
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	d := Desk{Session: "$1", Window: "@1"}
	err := d.Close(agent.Agent{Pane: "%9", Provider: "claude", PID: "111"})
	if err == nil || !strings.Contains(err.Error(), "agent changed") {
		t.Fatal("failed to reject a replacement agent", err)
	}
}

func TestCycle(t *testing.T) {
	d := Desk{}
	if d.Neighbor(1) != "" {
		t.Fatal("expected empty target")
	}
	d.Agents = []agent.Agent{{Pane: "%1"}, {Pane: "%9"}, {Pane: "%10"}}
	for _, tc := range []struct {
		from  string
		delta int
		to    string
	}{
		{"%1", -1, "%10"}, {"%10", 1, "%1"}, {"%9", 1, "%10"}, {"%9", -1, "%1"},
	} {
		d.Active = tc.from
		if got := d.Neighbor(tc.delta); got != tc.to {
			t.Errorf("%s step %d: got %s, want %s", tc.from, tc.delta, got, tc.to)
		}
	}
}
