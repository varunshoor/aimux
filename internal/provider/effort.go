package provider

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
)

// Choice records the model and optional effort for one launch.
type Choice struct{ ID, Effort string }

// Preferences maps each provider to its last successful launch choice.
type Preferences map[string]Choice

var validLevel = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,63}$`)

var cliLevels = []string{"low", "medium", "high", "xhigh", "max"}

var agyLevels = []string{"none", "low", "medium", "high", "xhigh", "max"}

// Name formats the selected model and effort for display.
func (c Choice) Name() string {
	name := ModelName(c.ID)
	if c.Effort != "" && !strings.HasSuffix(c.ID, "-"+c.Effort) {
		name += " · " + c.Effort
	}
	return name
}

// Flags merges the model and effort into provider-specific launch arguments.
func (c Choice) Flags(provider string, flags []string) ([]string, error) {
	id, level := c.ID, c.Effort
	if level == "" {
		return ModelFlags(provider, id, flags)
	}
	if !validLevel.MatchString(level) {
		return nil, errors.New("invalid effort level")
	}
	switch provider {
	case "opencode":
		if id == "" || strings.Contains(id, "#") {
			return nil, errors.New("select a model without a variant")
		}
		return ModelFlags(provider, id+"#"+level, flags)
	case "codex":
		config := []string{"-c", "model_reasoning_effort=\"" + level + "\""}
		if len(flags) > 0 && (flags[0] == "fork" || flags[0] == "resume") {
			flags = append([]string{flags[0]}, append(config, flags[1:]...)...)
		} else {
			flags = append(config, flags...)
		}
		return ModelFlags(provider, id, flags)
	case "agy":
		if !slices.Contains(agyLevels, level) {
			return nil, errors.New("unsupported agy effort")
		}
		// agy lists some models as separate IDs for each level.
		if strings.HasSuffix(id, "-"+level) {
			return ModelFlags(provider, id, flags)
		}
	case "claude":
		if !slices.Contains(cliLevels, level) {
			return nil, errors.New("unsupported Claude effort")
		}
	case "grok":
		if !slices.Contains(cliLevels, level) {
			return nil, errors.New("unsupported Grok effort")
		}
		return ModelFlags(provider, id, append([]string{"--reasoning-effort", level}, flags...))
	default:
		return nil, errors.New("unknown provider")
	}
	return ModelFlags(provider, id, append([]string{"--effort", level}, flags...))
}

// Option describes a selectable model and its supported effort levels.
type Option struct {
	ID, Label string
	Levels    []string
	Variants  map[string]string
}

// Matches recognizes both the base model and its provider-specific variants.
func (o Option) Matches(id string) bool {
	if o.ID == id {
		return true
	}
	for _, variant := range o.Variants {
		if variant == id {
			return true
		}
	}
	return false
}

func levelList(levels []string) []string {
	var out []string
	for _, v := range levels {
		if validLevel.MatchString(v) && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// Efforts lists the reasoning levels available for this provider and model.
// Use each CLI's model metadata instead of applying a fixed maximum across
// providers. A nil Codex list denotes an unknown model, not an empty catalog entry.
func (o Option) Efforts(provider string) []string {
	switch provider {
	case "claude":
		if strings.Contains(o.ID, "4-6") || strings.Contains(o.ID, "4.6") {
			return []string{"low", "medium", "high", "max"}
		}
		return cliLevels
	case "codex":
		if o.Levels == nil {
			return []string{"low", "medium", "high", "xhigh"}
		}
	case "agy":
		if len(o.Variants) == 0 {
			return agyLevels
		}
	case "grok":
		if o.Levels == nil {
			return []string{"low", "medium", "high", "xhigh"}
		}
	}
	return o.Levels
}

func groupAgy(options []Option) []Option {
	var rows []Option
	groups := map[string]int{}
	for _, o := range options {
		i := strings.LastIndex(o.ID, "-")
		if i < 1 || !slices.Contains(agyLevels, o.ID[i+1:]) {
			rows = append(rows, o)
			continue
		}
		base, level := o.ID[:i], o.ID[i+1:]
		group, found := groups[base]
		if !found {
			group = len(rows)
			groups[base] = group
			label := o.Label
			if j := strings.LastIndex(label, " ("); j >= 0 && strings.EqualFold(label[j:], " ("+level+")") {
				label = label[:j]
			} else if label == o.ID {
				label = base
			}
			rows = append(rows, Option{ID: o.ID, Label: label, Variants: map[string]string{}})
		}
		rows[group].Variants[level] = o.ID
	}
	for i := range rows {
		for _, l := range agyLevels {
			if rows[i].Variants[l] != "" {
				rows[i].Levels = append(rows[i].Levels, l)
			}
		}
	}
	return rows
}

func openCodeCatalog(data []byte) []Option {
	var response struct {
		Data []struct {
			ID, ProviderID string
			Enabled        *bool
			Variants       []struct{ ID string }
		}
	}
	if json.Unmarshal(data, &response) != nil {
		return nil
	}
	var options []Option
	for _, row := range response.Data {
		id := row.ProviderID + "/" + row.ID
		if row.ID == "" || row.ProviderID == "" || !modelPattern.MatchString(id) || row.Enabled != nil && !*row.Enabled {
			continue
		}
		var levels []string
		for _, v := range row.Variants {
			levels = append(levels, v.ID)
		}
		options = append(options, Option{ID: id, Label: id, Levels: levelList(levels)})
	}
	return options
}
