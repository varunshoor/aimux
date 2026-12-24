package agent

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"unicode"

	"github.com/varunshoor/aimux/internal/termtext"

	"github.com/charmbracelet/x/ansi"
)

// Lineage identifies the source, group and checkout of a pane.
// Each member carries enough lineage to reconstruct its group after the
// original exits. The parent pointer names the exact fork source.
type Lineage struct {
	Swarm, SwarmName, Mode                           string
	Started                                          int64
	Handoff, Renamed                                 bool
	Group, Title, Parent, Dir, Branch, Name, TaskKey string
}

// GroupLabel keeps generated sidebar headings compact without changing the
// original conversation title used by details or the group's identity.
func (l Lineage) GroupLabel(project string) string {
	if l.Renamed {
		return l.Title
	}
	if l.Title == "" || l.Title == "Conversation" || ProjectTitle(l.Title, project) {
		return "Conversation"
	}
	const limit = 20
	words := strings.FieldsFunc(termtext.Title(l.Title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
	if len(words) == 1 {
		return ansi.Truncate(words[0], limit, "")
	}
	var label string
	for _, word := range words {
		word = strings.ToLower(word)
		switch word {
		case "a", "an", "and", "are", "as", "at", "be", "can", "could", "do", "does", "everything",
			"for", "from", "how", "i", "in", "is", "it", "me", "my", "of", "on", "our", "please",
			"so", "that", "the", "this", "to", "we", "what", "with", "would", "you", "your":
			continue
		}
		if label == "" {
			label = ansi.Truncate(word, limit, "")
			continue
		}
		if pair := label + "-" + word; ansi.StringWidth(pair) <= limit {
			return pair
		}
		break
	}
	if label == "" {
		return "Conversation"
	}
	return label
}

// Encode serializes the group metadata for a tmux pane option.
func (l Lineage) Encode() string {
	b, _ := json.Marshal(l)
	return base64.RawURLEncoding.EncodeToString(b)
}

// DecodeLineage treats missing or malformed metadata as an ungrouped pane.
func DecodeLineage(s string) Lineage {
	var l Lineage
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || json.Unmarshal(b, &l) != nil {
		return Lineage{}
	}
	return l
}

// WorkerOf distinguishes delegated jobs from interactive forks and handoffs,
// which also record their source pane but remain independent peers.
func (a Agent) WorkerOf(parent Agent) bool {
	return a.JobState != "" && a.Fork.Parent != "" && a.Fork.Parent == parent.Pane &&
		parent.JobState == "" && parent.Fork.Swarm == "" &&
		a.Fork.Group != "" && a.Fork.Group == parent.Fork.Group
}

// Group orders panes for navigation through the expanded conversation tree.
func Group(agents []Agent) []Agent {
	// Independent launchers can allocate pane IDs between swarm members.
	rows := cluster(cluster(agents, func(l Lineage) string { return l.Swarm }), func(l Lineage) string { return l.Group })
	// Keep each live owner's workers together, preserving launch order and
	// entire swarms. Jobs whose owner exited stay in the conversation.
	parents := make(map[string]*Agent)
	for i := range rows {
		if rows[i].JobState == "" && rows[i].Fork.Group != "" {
			parents[rows[i].Pane] = &rows[i]
		}
	}
	if len(parents) == 0 {
		return rows
	}
	children := make(map[string][]Agent)
	for _, a := range rows {
		if p := parents[a.Fork.Parent]; p != nil && a.WorkerOf(*p) {
			children[p.Pane] = append(children[p.Pane], a)
		}
	}
	if len(children) == 0 {
		return rows
	}
	out := make([]Agent, 0, len(rows))
	for _, a := range rows {
		if p := parents[a.Fork.Parent]; p != nil && a.WorkerOf(*p) {
			continue
		}
		out = append(out, a)
		out = append(out, children[a.Pane]...)
	}
	return out
}

func cluster(agents []Agent, key func(Lineage) string) []Agent {
	groups := map[string][]Agent{}
	for _, a := range agents {
		if g := key(a.Fork); g != "" {
			groups[g] = append(groups[g], a)
		}
	}
	if len(groups) == 0 {
		return agents
	}
	out := make([]Agent, 0, len(agents))
	for _, a := range agents {
		if g := key(a.Fork); g != "" {
			out = append(out, groups[g]...)
			delete(groups, g)
		} else {
			out = append(out, a)
		}
	}
	return out
}
