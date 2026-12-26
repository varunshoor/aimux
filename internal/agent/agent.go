// Package agent tracks live provider panes, their lineage and observed activity.
package agent

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/varunshoor/aimux/internal/provider"
)

// Agent describes one interactive or worker pane. Pane IDs survive swaps.
type Agent struct {
	Number                                           int
	Choice                                           provider.Choice
	JobState, JobEvent, Activity                     string
	Fork                                             Lineage
	Pane, Provider, Label, Account                   string
	PID, Progress, TerminalTitle, Thread, SavedTitle string
}

// NextNumber picks the first unused positive number for a provider in this
// session.
func NextNumber(agents []Agent, providerID string) int {
	used := map[int]bool{}
	for _, a := range agents {
		if a.Provider == providerID {
			used[a.Number] = true
		}
	}
	for n := 1; ; n++ {
		if !used[n] {
			return n
		}
	}
}

// ProjectTitle recognizes generic titles assigned by a provider at startup.
func ProjectTitle(title, dir string) bool {
	if dir == "" {
		return false
	}
	base := strings.ToLower(filepath.Base(dir))
	s := strings.ToLower(strings.TrimSpace(title))
	suffix, ok := strings.CutPrefix(s, base+"-")
	return s == base || ok && suffix != "" && strings.Trim(suffix, "0123456789") == ""
}

// Directory resolves the checkout, falling back to the project root.
func (a Agent) Directory(project string) string {
	if a.Fork.Dir != "" {
		return a.Fork.Dir
	}
	return project
}

// DisplayName prefers a manual label, then a fork name, then a numbered
// provider name.
func (a Agent) DisplayName() string {
	if a.Label != "" {
		return a.Label
	}
	if a.Fork.Name != "" {
		return a.Fork.Name
	}
	n := a.Number
	if n <= 0 {
		n = 1
	}
	name := a.Provider
	if provider.Builtin(name) == nil {
		name = provider.DisplayName(name)
	}
	return fmt.Sprintf("%s-%d", name, n)
}
