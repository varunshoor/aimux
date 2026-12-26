package agent

import (
	"hash/crc32"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"
)

// Observation records one poll of a pane without retaining its screen contents.
type Observation struct {
	Status, Title, Thread string
	ContextPercent        int
	LimitReached          bool
	checksum              uint32
	changed               time.Time
}

// Observations maps stable pane IDs to the latest poll.
type Observations map[string]Observation

func classify(screen, progress, native string, changed bool) string {
	s := strings.ToLower(screen)
	if termtext.ContainsAny(s, "do you trust", "yes, i trust", "would you like to run", "do you want to proceed", "allow once", "allow this", "waiting for approval", "approve this", "requires your approval", "permission required", "enter to confirm", "accept changes?", "press enter to continue", "would you like to make", "do you want to allow") || progress == "paused" || termtext.ContainsAny(native, "permission", "waiting", "attention", "blocked") {
		return "Input"
	}
	if progress == "error" || native == "error" || provider.IsQuotaLimitError(screen) || termtext.ContainsAny(s, "api error:", "authentication failed", "failed to authenticate", "connection failed:", "rate limit exceeded") {
		return "Error"
	}
	if native == "busy" || native == "working" || native == "running" || progress == "normal" || progress == "indeterminate" || termtext.ContainsAny(s, "esc to interrupt", "esc to cancel", "ctrl+c to interrupt", "ctrl+c to cancel", "esc interrupt", "press esc to stop") {
		return "Working"
	}
	if native == "idle" || native == "shell" {
		return "Idle"
	}
	if changed {
		return "Active"
	}
	return "Idle"
}

// Inspect infers activity from provider metadata and the visible prompt.
func Inspect(a Agent, dir string, prev Observation) Observation {
	o := prev
	if a.JobState != "" {
		o.Status = map[string]string{"running": "Working", "failed": "Error", "completed": "Idle"}[a.JobState]
		return o
	}
	var native string
	if reader, ok := provider.Builtin(a.Provider).(provider.ActivityReader); ok {
		meta := reader.Activity(a.PID, dir)
		native = meta.Status
		if meta.Thread != "" {
			if o.Thread != "" && o.Thread != meta.Thread {
				o.Title = ""
			}
			o.Thread = meta.Thread
			if meta.Title != "" {
				o.Title = meta.Title
			}
		}
	}
	screen, err := tmux.Output("capture-pane", "-pJ", "-t", a.Pane)
	if err != nil {
		return o
	}
	sum := crc32.ChecksumIEEE([]byte(screen))
	if prev.checksum != 0 && sum != prev.checksum {
		o.changed = time.Now()
	}
	o.checksum = sum
	if o.Title == "" {
		o.Title = termtext.PromptTitle(screen)
	}
	if o.Title == "" {
		title := strings.TrimSpace(a.TerminalTitle)
		for _, prefix := range []string{"✳ ", "✻ ", "✶ ", "✢ ", "✽ ", "⠂ ", "OC | ", "OpenCode | ", "Codex | ", "Antigravity | "} {
			if strings.HasPrefix(title, prefix) {
				t := strings.TrimSpace(strings.TrimPrefix(title, prefix))
				if t != "" && !termtext.ContainsAny(t, "Claude Code", "OpenCode", "Codex CLI") {
					o.Title = termtext.Title(t)
				}
			}
		}
	}
	lines := strings.Split(strings.TrimSpace(screen), "\n")
	tail := strings.Join(lines[max(0, len(lines)-14):], "\n")
	o.Status = classify(tail, a.Progress, native, time.Since(o.changed) < 3*time.Second)
	o.ContextPercent = provider.ParseContextPercent(tail)
	o.LimitReached = provider.IsQuotaLimitError(tail)
	return o
}

// PollInterval sets the cadence for sidebar and parked observations.
const PollInterval = 1500 * time.Millisecond

// InspectAll builds a fresh set of observations without changing the previous
// poll.
func InspectAll(list []Agent, dir string, before Observations) Observations {
	result := Observations{}
	for _, a := range list {
		result[a.Pane] = Inspect(a, a.Directory(dir), before[a.Pane])
	}
	return result
}
