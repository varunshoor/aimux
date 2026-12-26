package provider

import (
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"regexp"
	"slices"
	"strings"
)

// Interactive is the only capability required for a provider. A user-defined
// command receives its literal argv, never model, MCP or conversation flags.
type Interactive interface {
	Program() string
	Launch(Choice, []string) (args, env []string, err error)
}

type Worker interface {
	WorkerArgs(prompt string, choice Choice) ([]string, error)
}

type NativeFork interface {
	ForkArgs(thread, dir string) []string
}

type Command struct {
	Executable string   `toml:"executable"`
	Args       []string `toml:"args"`
}

func (c Command) Program() string { return c.Executable }

func (c Command) Launch(choice Choice, flags []string) ([]string, []string, error) {
	if choice != (Choice{}) || len(flags) != 0 {
		return nil, nil, errors.New("custom command only supports interactive launch")
	}
	return slices.Clone(c.Args), nil, nil
}

type builtin string

func (b builtin) Program() string { return string(b) }

func (b builtin) Launch(choice Choice, flags []string) ([]string, []string, error) {
	args, err := choice.Flags(string(b), flags)
	if err != nil {
		return nil, nil, err
	}
	return WithMCP(string(b), args)
}

type forking struct{ builtin }

func (b forking) ForkArgs(thread, dir string) []string {
	if !SafeID.MatchString(thread) {
		return nil
	}
	if b.builtin == "claude" || b.builtin == "grok" {
		return []string{"--resume", thread, "--fork-session"}
	}
	return []string{"fork", thread, "--cd", dir}
}

// Commands augments built-ins without changing the set of trusted worker or
// MCP providers. The namespace keeps parked panes identifiable after edits.
type Commands map[string]Command

const customPrefix = "custom."

var customName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func ValidCustomName(name string) bool {
	return customName.MatchString(name) && !slices.Contains(Names, name)
}

func ValidPaneProvider(id string) bool {
	name, custom := strings.CutPrefix(id, customPrefix)
	return custom && ValidCustomName(name) || slices.Contains(Names, id)
}

func Builtin(id string) Interactive {
	switch id {
	case "claude":
		return claude{forking{builtin(id)}}
	case "codex":
		return codex{forking{builtin(id)}}
	case "opencode":
		return opencode{builtin(id)}
	case "agy":
		return agy{builtin(id)}
	case "grok":
		return grok{forking{builtin(id)}}
	}
	return nil
}

func (c Commands) Adapter(id string) Interactive {
	if name, ok := strings.CutPrefix(id, customPrefix); ok {
		if cmd, ok := c[name]; ok {
			return cmd
		}
	}
	return Builtin(id)
}

func (c Commands) Resolve(id string, choice Choice, flags []string) (string, []string, []string, error) {
	a := c.Adapter(id)
	if a == nil {
		return "", nil, nil, errors.New("unknown provider")
	}
	path, err := exec.LookPath(a.Program())
	if err != nil {
		return "", nil, nil, fmt.Errorf("%s missing from PATH", DisplayName(id))
	}
	args, env, err := a.Launch(choice, flags)
	return path, args, env, err
}

// Available preserves the fixed shortcut order regardless of missing tools.
func (c Commands) Available() []string {
	ids := slices.Clone(Names)
	for _, name := range slices.Sorted(maps.Keys(c)) {
		ids = append(ids, customPrefix+name)
	}
	return slices.DeleteFunc(ids, func(id string) bool {
		_, err := exec.LookPath(c.Adapter(id).Program())
		return err != nil
	})
}

// Startup never guesses which alternative provider may spend credits.
func (c Commands) Startup(preferred string, available []string) string {
	if _, custom := c[preferred]; custom {
		preferred = customPrefix + preferred
	}
	for _, id := range []string{preferred, "claude"} {
		if slices.Contains(available, id) {
			return id
		}
	}
	return ""
}

// HandoffArgs is used only after the user reviews the portable prompt.
func (b builtin) HandoffArgs(prompt string) []string {
	if prompt == "" {
		return nil
	}
	switch string(b) {
	case "opencode":
		return []string{"--prompt", prompt}
	case "agy":
		return []string{"--prompt-interactive", prompt}
	case "claude", "codex", "grok":
		return []string{prompt}
	}
	return nil
}

func (b builtin) WorkerArgs(prompt string, choice Choice) ([]string, error) {
	providerID := string(b)
	var args []string
	switch providerID {
	case "claude":
		args = []string{"-p", "--permission-mode", "dontAsk", "--strict-mcp-config", "--verbose", "--output-format", "stream-json", prompt}
	case "codex":
		args = []string{"exec", "--sandbox", "workspace-write", "--json", prompt}
	case "opencode":
		args = []string{"run", "--standalone", "--format", "json", prompt}
	case "agy":
		args = []string{"--sandbox", "--no-server", "--disable-slash-commands", "--output-format", "stream-json", "--print", prompt}
	case "grok":
		args = []string{"--sandbox", "workspace", "--permission-mode", "dontAsk", "--output-format", "stream-json", "-p", prompt}
	default:
		return nil, errors.New("unsupported provider")
	}
	opts, err := choice.Flags(providerID, nil)
	if err != nil {
		return nil, err
	}
	if providerID == "opencode" && len(opts) > 0 {
		// OpenCode's interactive picker prepends mini. The run command
		// accepts the same provider/model#variant directly.
		opts = opts[1:]
	}
	args = append(args[:1], append(opts, args[1:]...)...)
	return args, nil
}
