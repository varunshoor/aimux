// Package config reads user preferences. Project data is managed separately.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/provider"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Billing       Billing           `toml:"billing"`
	General       General           `toml:"general"`
	Subagents     Subagents         `toml:"subagents"`
	Permissions   map[string]string `toml:"permissions"`
	Theme         Theme             `toml:"theme"`
	Worktrees     Worktrees         `toml:"worktrees"`
	Workers       Workers           `toml:"workers"`
	Notifications Notifications     `toml:"notifications"`
	Compaction    Compaction        `toml:"compaction"`
	Agy           Agy               `toml:"agy"`
	Providers     provider.Commands `toml:"providers"`
}

// PermissionMode returns the configured permission preset for a built-in provider.
func (c Config) PermissionMode(id string) string {
	if c.Permissions == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(c.Permissions[id]))
}

type General struct {
	DefaultProvider string `toml:"default_provider"`
	DefaultModel    string `toml:"default_model"`
	DefaultEffort   string `toml:"default_effort"`
	SidebarWidth    int    `toml:"sidebar_width"`
	TypingGuard     bool   `toml:"typing_guard"`
	Icons           string `toml:"icons"`
}

type SubagentWorker struct {
	Provider string `toml:"provider"`
	Model    string `toml:"model"`
	Effort   string `toml:"effort"`
	Label    string `toml:"label"`
}

type Subagents struct {
	DefaultProvider string           `toml:"default_provider"`
	DefaultModel    string           `toml:"default_model"`
	DefaultEffort   string           `toml:"default_effort"`
	DefaultCount    int              `toml:"default_count"`
	Workers         []SubagentWorker `toml:"workers"`
}

// ResolvedWorkers returns the configured default subagent lineup, preferring
// explicit [[subagents.workers]] entries over scalar default_* fields.
func (s Subagents) ResolvedWorkers() []SubagentWorker {
	if len(s.Workers) > 0 {
		return slices.Clone(s.Workers)
	}
	if s.DefaultProvider == "" {
		return nil
	}
	count := s.DefaultCount
	if count <= 0 {
		count = 1
	}
	out := make([]SubagentWorker, 0, count)
	for range count {
		out = append(out, SubagentWorker{
			Provider: s.DefaultProvider,
			Model:    s.DefaultModel,
			Effort:   s.DefaultEffort,
		})
	}
	return out
}

type Theme struct {
	Accent    string `toml:"accent"`
	Shortcut  string `toml:"shortcut"`
	Activity  string `toml:"activity"`
	Warning   string `toml:"warning"`
	Error     string `toml:"error"`
	Unread    string `toml:"unread"`
	Success   string `toml:"success"`
	Selection string `toml:"selection"`
}

type Worktrees struct {
	AutoCleanup          bool `toml:"auto_cleanup"`
	Enabled              bool `toml:"enabled"`
	ArchiveRetentionDays int  `toml:"archive_retention_days"`
}

type Billing struct {
	AllowAPIKeys []string `toml:"allow_api_keys"`
}

// AllowAPI keeps the original Claude worker opt-in scoped to workers.
func (c Config) AllowAPI(id string, worker bool) bool {
	return slices.Contains(c.Billing.AllowAPIKeys, id) || worker && id == "claude" && c.Workers.ClaudeUseAPIKey
}

type Workers struct {
	ClaudeUseAPIKey bool `toml:"claude_use_api_key"`
}

func (w Worktrees) Retention() time.Duration {
	return time.Duration(w.ArchiveRetentionDays) * 24 * time.Hour
}

type Notifications struct {
	Native bool `toml:"native"`
	Tmux   bool `toml:"tmux"`
}

type Compaction struct {
	Enabled              bool   `toml:"enabled"`
	ThresholdPercent     int    `toml:"threshold_percent"`
	MaxContextTokens     int64  `toml:"max_context_tokens"`
	AgyOverride          string `toml:"agy_override"`
	AutoCompactOnHandoff bool   `toml:"auto_compact_on_handoff"`
	MaxHandoffBytes      int    `toml:"max_handoff_bytes"`
}

func (c Compaction) Policy() provider.CompactionPolicy {
	return provider.CompactionPolicy{
		Enabled:              c.Enabled,
		ThresholdPercent:     c.ThresholdPercent,
		MaxContextTokens:     c.MaxContextTokens,
		AgyOverride:          c.AgyOverride,
		AutoCompactOnHandoff: c.AutoCompactOnHandoff,
		MaxHandoffBytes:      c.MaxHandoffBytes,
	}
}

type Agy struct {
	AutoSwitch             bool                                 `toml:"auto_switch"`
	SwitchThresholdPercent int                                  `toml:"switch_threshold_percent"`
	ActiveAccount          string                               `toml:"active_account"`
	Accounts               map[string]provider.AgyAccountConfig `toml:"accounts"`
}

func Defaults() Config {
	return Config{
		General:       General{DefaultProvider: "claude", SidebarWidth: 28, Icons: "unicode", TypingGuard: true},
		Theme:         Theme{Accent: "cyan", Shortcut: "magenta", Activity: "cyan", Warning: "yellow", Error: "red", Unread: "red", Success: "green", Selection: "reverse"},
		Worktrees:     Worktrees{Enabled: true, AutoCleanup: true, ArchiveRetentionDays: 7},
		Notifications: Notifications{Native: true, Tmux: true},
		Compaction: Compaction{
			Enabled:              true,
			ThresholdPercent:     80,
			MaxContextTokens:     200_000,
			AutoCompactOnHandoff: true,
			MaxHandoffBytes:      6000,
		},
		Agy: Agy{
			AutoSwitch:             true,
			SwitchThresholdPercent: 5,
			ActiveAccount:          provider.DefaultAgyAccount,
		},
	}
}

// Path uses XDG on macOS too. Relative XDG paths are invalid and ignored.
func Path() (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(base) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "aimux", "config.toml"), nil
}

func Load() (Config, error) {
	path, err := Path()
	if err != nil {
		return Config{}, err
	}
	return Read(path)
}

func Read(path string) (Config, error) {
	c := Defaults()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return Config{}, err
	}
	meta, err := toml.Decode(string(data), &c)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if keys := meta.Undecoded(); len(keys) > 0 {
		return Config{}, fmt.Errorf("%s: unknown setting %s (see config.example.toml)", path, keys[0])
	}
	if err := c.validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

var colour = regexp.MustCompile(`^(default|black|red|green|yellow|blue|magenta|cyan|white|#[0-9a-fA-F]{6})$`)

func (c Config) validate() error {
	for _, id := range c.Billing.AllowAPIKeys {
		if !slices.Contains(provider.Names, id) {
			return errors.New("billing.allow_api_keys: expected built-in provider names")
		}
	}
	for name, cmd := range c.Providers {
		if !provider.ValidCustomName(name) {
			return fmt.Errorf("providers.%s: expected a unique lowercase name starting with a letter (letters, digits, _ or -, up to 32 characters)", name)
		}
		if strings.TrimSpace(cmd.Executable) == "" || strings.ContainsAny(cmd.Executable, "\x00\r\n") || strings.Contains(cmd.Executable, "/") && !filepath.IsAbs(cmd.Executable) {
			return fmt.Errorf("providers.%s.executable: expected a command name or absolute path", name)
		}
		for _, arg := range cmd.Args {
			if strings.ContainsRune(arg, 0) {
				return fmt.Errorf("providers.%s.args: expected strings without NUL", name)
			}
		}
	}
	if _, ok := c.Providers[c.General.DefaultProvider]; !ok && !slices.Contains(provider.Names, c.General.DefaultProvider) {
		return errors.New("general.default_provider: expected claude, codex, opencode, agy, grok or a configured provider")
	}
	if (c.General.DefaultModel != "" || c.General.DefaultEffort != "") && slices.Contains(provider.Names, c.General.DefaultProvider) {
		choice := provider.Choice{ID: c.General.DefaultModel, Effort: c.General.DefaultEffort}
		if _, err := choice.Flags(c.General.DefaultProvider, nil); err != nil {
			return fmt.Errorf("general.default_model/default_effort: %w", err)
		}
	}
	if c.Subagents.DefaultProvider != "" {
		if !slices.Contains(provider.Names, c.Subagents.DefaultProvider) {
			return errors.New("subagents.default_provider: expected claude, codex, opencode, agy or grok")
		}
		choice := provider.Choice{ID: c.Subagents.DefaultModel, Effort: c.Subagents.DefaultEffort}
		if _, err := choice.Flags(c.Subagents.DefaultProvider, nil); err != nil {
			return fmt.Errorf("subagents.default_model/default_effort: %w", err)
		}
	}
	if c.Subagents.DefaultCount != 0 && (c.Subagents.DefaultCount < 1 || c.Subagents.DefaultCount > 4) {
		return errors.New("subagents.default_count: expected an integer from 1 to 4")
	}
	if len(c.Subagents.Workers) > 4 {
		return errors.New("subagents.workers: at most 4 default workers allowed")
	}
	for i, w := range c.Subagents.Workers {
		if !slices.Contains(provider.Names, w.Provider) {
			return fmt.Errorf("subagents.workers[%d].provider: expected claude, codex, opencode, agy or grok", i)
		}
		choice := provider.Choice{ID: w.Model, Effort: w.Effort}
		if _, err := choice.Flags(w.Provider, nil); err != nil {
			return fmt.Errorf("subagents.workers[%d]: %w", i, err)
		}
	}
	if w := c.General.SidebarWidth; w < 12 || w > 60 {
		return errors.New("general.sidebar_width: expected an integer from 12 to 60")
	}
	switch c.General.Icons {
	case "unicode", "ascii", "nerd":
	default:
		return errors.New("general.icons: expected unicode, ascii or nerd")
	}
	switch c.Theme.Selection {
	case "reverse", "underline":
	default:
		return errors.New("theme.selection: expected reverse or underline")
	}
	for key, value := range map[string]string{"accent": c.Theme.Accent, "shortcut": c.Theme.Shortcut, "activity": c.Theme.Activity, "warning": c.Theme.Warning, "error": c.Theme.Error, "unread": c.Theme.Unread, "success": c.Theme.Success} {
		if !colour.MatchString(value) {
			return fmt.Errorf("theme.%s: expected default, a basic ANSI colour name or #RRGGBB", key)
		}
	}
	if n := c.Worktrees.ArchiveRetentionDays; n < 1 || n > 106751 {
		return errors.New("worktrees.archive_retention_days: expected an integer from 1 to 106751")
	}
	if p := c.Compaction.ThresholdPercent; p < 10 || p > 99 {
		return errors.New("compaction.threshold_percent: expected an integer from 10 to 99")
	}
	if c.Compaction.MaxContextTokens < 1000 {
		return errors.New("compaction.max_context_tokens: expected at least 1000")
	}
	if c.Compaction.MaxHandoffBytes < 512 || c.Compaction.MaxHandoffBytes > 32768 {
		return errors.New("compaction.max_handoff_bytes: expected an integer from 512 to 32768")
	}
	if strings.ContainsAny(c.Compaction.AgyOverride, "\x00\r\n") {
		return errors.New("compaction.agy_override: invalid characters")
	}
	if t := c.Agy.SwitchThresholdPercent; t < 0 || t > 50 {
		return errors.New("agy.switch_threshold_percent: expected an integer from 0 to 50")
	}
	if c.Agy.ActiveAccount != "" && !provider.ValidAccountName(c.Agy.ActiveAccount) {
		return errors.New("agy.active_account: expected a valid account name")
	}
	for name, mode := range c.Permissions {
		if !slices.Contains(provider.Names, name) {
			return fmt.Errorf("permissions.%s: expected built-in provider name", name)
		}
		switch strings.ToLower(strings.TrimSpace(mode)) {
		case "", "default", "bypass", "approve_for_me", "approve-for-me", "auto":
		default:
			return fmt.Errorf("permissions.%s: expected default, bypass, approve_for_me or auto", name)
		}
	}
	for name, acc := range c.Agy.Accounts {
		if !provider.ValidAccountName(name) {
			return fmt.Errorf("agy.accounts.%s: expected a valid account name (letters, digits, _ or -)", name)
		}
		if acc.Home != "" && (strings.ContainsAny(acc.Home, "\x00\r\n") || (!strings.HasPrefix(acc.Home, "~/") && acc.Home != "~" && !filepath.IsAbs(acc.Home))) {
			return fmt.Errorf("agy.accounts.%s.home: expected an absolute path or ~/...", name)
		}
	}
	return nil
}
