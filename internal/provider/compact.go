package provider

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// CompactionPolicy controls proactive and handoff context compaction.
type CompactionPolicy struct {
	Enabled              bool
	ThresholdPercent     int
	MaxContextTokens     int64
	AgyOverride          string
	AutoCompactOnHandoff bool
	MaxHandoffBytes      int
}

// DefaultContextWindow estimates the usable context token budget for a provider
// and optional model when the CLI does not expose an explicit ceiling.
func DefaultContextWindow(providerID, model string, fallback int64) int64 {
	m := strings.ToLower(model)
	switch {
	case strings.Contains(m, "gemini"), providerID == "agy":
		return 250_000
	case strings.Contains(m, "grok"), providerID == "grok":
		return 256_000
	case strings.Contains(m, "codex"), strings.Contains(m, "gpt-5"), providerID == "codex":
		return 200_000
	case strings.Contains(m, "opus"), strings.Contains(m, "sonnet"), strings.Contains(m, "haiku"), providerID == "claude":
		return 200_000
	}
	if fallback > 0 {
		return fallback
	}
	return 200_000
}

// ContextUtilization computes the rounded percentage (0-100) of context window
// currently used based on token usage.
func ContextUtilization(providerID string, u Usage, fallbackWindow int64) int {
	var used int64
	if u.Breakdown != nil {
		// Current turn context is dominated by input + cache read + output.
		used = u.Breakdown.In + u.Breakdown.Read + u.Breakdown.Out
	} else {
		used = u.Total
	}
	if used <= 0 {
		return 0
	}
	window := DefaultContextWindow(providerID, u.Model, fallbackWindow)
	if window <= 0 {
		return 0
	}
	pct := int((used * 100) / window)
	return min(100, max(0, pct))
}

var (
	agyCtxPattern     = regexp.MustCompile(`(?i)\bctx\s+([0-9]{1,3})%`)
	genericCtxPattern = regexp.MustCompile(`(?i)\b([0-9]{1,3})%\s+(?:of\s+)?context`)
	ctxLeftPattern    = regexp.MustCompile(`(?i)\b([0-9]{1,3})%\s+context\s+(?:left|remaining)`)
)

// ParseContextPercent extracts a visible context utilization percentage (0-100)
// from a provider's terminal screen when rendered (e.g. agy's "ctx 82%").
// Returns -1 when no context indicator is present.
func ParseContextPercent(screen string) int {
	if match := agyCtxPattern.FindStringSubmatch(screen); match != nil {
		if n, err := strconv.Atoi(match[1]); err == nil && n >= 0 && n <= 100 {
			return n
		}
	}
	if match := ctxLeftPattern.FindStringSubmatch(screen); match != nil {
		if n, err := strconv.Atoi(match[1]); err == nil && n >= 0 && n <= 100 {
			return 100 - n
		}
	}
	if match := genericCtxPattern.FindStringSubmatch(screen); match != nil {
		if n, err := strconv.Atoi(match[1]); err == nil && n >= 0 && n <= 100 {
			return n
		}
	}
	lower := strings.ToLower(screen)
	if strings.Contains(lower, "context window full") || strings.Contains(lower, "context limit reached") || strings.Contains(lower, "prompt is too long") || strings.Contains(lower, "run /compact") {
		return 95
	}
	return -1
}

// CompactionEnv returns provider-specific environment overrides to align native
// CLI auto-compaction with AIMux's compaction settings.
func CompactionEnv(providerID string, env []string, p CompactionPolicy) []string {
	if !p.Enabled {
		return env
	}
	if providerID == "agy" {
		override := strings.TrimSpace(p.AgyOverride)
		if override == "" && p.ThresholdPercent > 0 && p.ThresholdPercent < 100 {
			override = fmt.Sprintf("%d%%", p.ThresholdPercent)
		}
		if override != "" {
			env = setEnvVar(env, "AGY_CLI_AUTO_COMPACT_OVERRIDE", override)
		}
	}
	return env
}

// CompactCommand returns the interactive slash command to trigger in-session
// context compaction for a built-in provider.
func CompactCommand(providerID string) string {
	switch providerID {
	case "claude", "codex", "opencode", "agy", "grok":
		return "/compact"
	}
	return ""
}

// CompactTranscript builds a high-signal compacted checkpoint from a full list
// of chronological User/Assistant turns. Unlike a raw tail slice, it preserves
// the original user goal, notes omitted middle turns, and keeps the most recent
// turns within maxBytes.
func CompactTranscript(turns []string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = 6000
	}
	if len(turns) == 0 {
		return ""
	}
	full := strings.Join(turns, "\n\n")
	if len(full) <= maxBytes {
		return full
	}

	// Preserve the first user turn (the overarching objective) whenever possible.
	firstIdx := -1
	for i, turn := range turns {
		if strings.HasPrefix(turn, "User: ") {
			firstIdx = i
			break
		}
	}
	if firstIdx < 0 {
		return joinRecentTurns(turns, maxBytes)
	}

	header := "Compacted conversation checkpoint\n\nOriginal request:\n" + ClipMessageLimit(turns[firstIdx], min(maxBytes/3, 1400))
	remaining := maxBytes - len(header) - 120
	if remaining < 400 {
		return joinRecentTurns(turns, maxBytes)
	}

	// Collect as many recent turns after firstIdx as fit in remaining budget.
	var tail []string
	used := 0
	omitted := 0
	for i := len(turns) - 1; i > firstIdx; i-- {
		t := turns[i]
		if t == "" {
			continue
		}
		if used+len(t)+2 > remaining {
			if len(tail) == 0 {
				tail = append(tail, ClipMessageLimit(t, remaining))
				omitted = i - firstIdx - 1
			} else {
				omitted = i - firstIdx
			}
			break
		}
		tail = append(tail, t)
		used += len(t) + 2
	}
	for i, j := 0, len(tail)-1; i < j; i, j = i+1, j-1 {
		tail[i], tail[j] = tail[j], tail[i]
	}

	var b strings.Builder
	b.WriteString(header)
	if omitted > 0 {
		fmt.Fprintf(&b, "\n\n[%d earlier turns compacted]", omitted)
	}
	if len(tail) > 0 {
		b.WriteString("\n\nLatest context:\n")
		b.WriteString(strings.Join(tail, "\n\n"))
	}
	return ClipMessageLimit(b.String(), maxBytes)
}

func setEnvVar(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			if !replaced {
				out = append(out, prefix+value)
				replaced = true
			}
			continue
		}
		out = append(out, entry)
	}
	if !replaced {
		out = append(out, prefix+value)
	}
	return out
}
