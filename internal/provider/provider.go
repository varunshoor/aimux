// Package provider adapts model settings, history and launch arguments to each CLI.
package provider

import "strings"

// Names lists supported executable names in sidebar order.
var Names = []string{"claude", "codex", "opencode", "agy", "grok"}

// DisplayName returns the user-facing name for a provider.
func DisplayName(key string) string {
	if name := map[string]string{"claude": "Claude", "codex": "Codex", "opencode": "OpenCode", "agy": "agy", "grok": "Grok"}[key]; name != "" {
		return name
	}
	return strings.TrimPrefix(key, customPrefix)
}
