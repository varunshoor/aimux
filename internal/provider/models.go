package provider

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/store"
	"github.com/varunshoor/aimux/internal/termtext"

	"github.com/charmbracelet/x/ansi"
)

var modelPattern = regexp.MustCompile(`^[A-Za-z0-9_@][A-Za-z0-9_./+@:#-]{0,255}$`)

// ModelName describes a model ID, including an unspecified CLI default.
func ModelName(id string) string {
	if id == "" {
		return "CLI default"
	}
	return id
}

// ModelFlags inserts the model option in the position expected by each CLI.
func ModelFlags(provider, id string, flags []string) ([]string, error) {
	if id == "" {
		return flags, nil
	}
	if !modelPattern.MatchString(id) || !slices.Contains(Names, provider) {
		return nil, errors.New("invalid model ID")
	}
	opt := []string{"--model", id}
	switch provider {
	case "opencode":
		// OpenCode 2.5 supports --model on mini, but rejects it in the full TUI.
		if !strings.Contains(id, "/") {
			return nil, errors.New("use provider/model")
		}
		opt = append([]string{"mini"}, opt...)
	case "codex":
		if len(flags) > 0 && (flags[0] == "fork" || flags[0] == "resume") {
			return append([]string{flags[0]}, append(opt, flags[1:]...)...), nil
		}
	}
	return append(opt, flags...), nil
}

// Independent files prevent two launches from overwriting each other's
// provider preference. A directory is stable across tmux server restarts.
type preference struct {
	Choice
	Updated int64
}

// PrefDir resolves the project-specific preferences directory.
func PrefDir(project string) string {
	if abs, err := filepath.EvalSymlinks(project); err == nil {
		project = abs
	}
	return filepath.Join(store.Home("XDG_DATA_HOME", ".local/share"), "aimux", "models", fmt.Sprintf("%x", sha256.Sum256([]byte(project))))
}

// LoadPreferences returns the saved choices and most recently selected
// provider.
func LoadPreferences(project string) (Preferences, string) {
	dir := PrefDir(project)
	prefs := Preferences{}
	last := Names[0]
	var newest int64
	for _, provider := range Names {
		var pref preference
		data, err := os.ReadFile(filepath.Join(dir, provider+".json"))
		if err != nil || json.Unmarshal(data, &pref) != nil {
			continue
		}
		if _, err = pref.Flags(provider, nil); err != nil {
			continue
		}
		prefs[provider] = pref.Choice
		if pref.Updated > newest {
			last, newest = provider, pref.Updated
		}
	}
	return prefs, last
}

// RememberModel atomically updates one provider's settings.
func RememberModel(project, provider string, choice Choice) error {
	if !slices.Contains(Names, provider) {
		return errors.New("unknown provider")
	}
	if _, err := choice.Flags(provider, nil); err != nil {
		return err
	}
	dir := PrefDir(project)
	if !filepath.IsAbs(dir) {
		return errors.New("invalid data directory")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return store.WriteJSON(filepath.Join(dir, provider+".json"), preference{choice, time.Now().UnixNano()})

}

// Catalog parses a provider's model list into picker options.
func Catalog(provider string, data []byte) []Option {
	var options []Option
	seen := map[string]bool{}
	add := func(id, label string) {
		if !modelPattern.MatchString(id) || seen[id] {
			return
		}
		if label == "" {
			label = id
		}
		seen[id] = true
		options = append(options, Option{ID: id, Label: termtext.Title(label)})
	}
	switch provider {
	case "claude":
		for _, id := range []string{"opus", "sonnet", "haiku", "fable"} {
			add(id, id)
		}
	case "codex":
		var list struct {
			Models []struct {
				Slug, Visibility string
				Levels           []struct{ Effort string } `json:"supported_reasoning_levels"`
			}
		}
		if json.Unmarshal(data, &list) == nil {
			for _, item := range list.Models {
				if item.Visibility == "list" || item.Visibility == "" {
					before := len(options)
					add(item.Slug, item.Slug)
					if item.Levels != nil && len(options) > before {
						levels := []string{}
						for _, level := range item.Levels {
							levels = append(levels, level.Effort)
						}
						options[before].Levels = append([]string{}, levelList(levels)...)
					}
				}
			}
		}
	case "opencode", "agy":
		for line := range strings.SplitSeq(ansi.Strip(string(data)), "\n") {
			id, label, _ := strings.Cut(strings.TrimSpace(line), "\t")
			if provider == "opencode" && !strings.Contains(id, "/") {
				continue
			}
			add(id, label)
		}
	case "grok":
		for line := range strings.SplitSeq(ansi.Strip(string(data)), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			lower := strings.ToLower(line)
			if strings.HasPrefix(lower, "available models") || strings.HasPrefix(lower, "default model") || strings.HasPrefix(lower, "you are not authenticated") || strings.HasPrefix(lower, "warning:") {
				continue
			}
			if id, label, ok := strings.Cut(line, "\t"); ok {
				add(strings.TrimSpace(id), strings.TrimSpace(label))
				continue
			}
			line = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "* "), "- "))
			id, rest, hasRest := strings.Cut(line, " ")
			label := id
			if hasRest {
				rest = strings.TrimSpace(rest)
				if strings.HasPrefix(rest, "(") && strings.HasSuffix(rest, ")") {
					label = strings.TrimSpace(rest[1 : len(rest)-1])
				} else if rest != "" {
					label = rest
				}
			}
			add(id, label)
		}
	}
	return options
}

// DiscoverModels loads available models from the local CLI or its cache.
func DiscoverModels(ctx context.Context, provider, dir string) []Option {
	// A model-listing subprocess may load the user's MCP registry. It is
	// never an interactive AIMux caller, even when launched by aimux mcp.
	env := slices.DeleteFunc(Environment(provider, false), func(entry string) bool {
		return strings.HasPrefix(entry, "TMUX_PANE=")
	})
	var args []string
	switch provider {
	case "claude":
		return Catalog(provider, nil)
	case "codex":
		data, _ := os.ReadFile(filepath.Join(store.Home("CODEX_HOME", ".codex"), "models_cache.json"))
		if rows := Catalog(provider, data); len(rows) > 0 {
			return rows
		}
		args = []string{"debug", "models", "--bundled"}
	case "agy":
		args = []string{"models"}
	case "grok":
		args = []string{"models"}
	case "opencode":
		// A cold OpenCode service may return an empty snapshot until plugins settle.
		for attempt := 0; attempt < 2; attempt++ {
			api := exec.CommandContext(ctx, provider, "api", "GET", "/api/model")
			api.Env = env
			api.Dir = dir
			api.WaitDelay = 500 * time.Millisecond
			data, err := api.Output()
			if err != nil {
				break
			}
			if rows := openCodeCatalog(data); len(rows) > 0 {
				return rows
			}
			if attempt == 0 {
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(600 * time.Millisecond):
				}
			}
		}
		args = []string{"models", "--standalone"}
	default:
		return nil
	}
	cmd := exec.CommandContext(ctx, provider, args...)
	cmd.Env = env
	cmd.Dir = dir
	cmd.WaitDelay = 500 * time.Millisecond
	data, err := cmd.Output()
	if err != nil {
		return nil
	}
	rows := Catalog(provider, data)
	if provider == "agy" {
		return groupAgy(rows)
	}
	return rows
}
