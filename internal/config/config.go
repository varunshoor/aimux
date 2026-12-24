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
	Theme         Theme             `toml:"theme"`
	Worktrees     Worktrees         `toml:"worktrees"`
	Workers       Workers           `toml:"workers"`
	Notifications Notifications     `toml:"notifications"`
	Providers     provider.Commands `toml:"providers"`
}

type General struct {
	DefaultProvider string `toml:"default_provider"`
	SidebarWidth    int    `toml:"sidebar_width"`
	TypingGuard     bool   `toml:"typing_guard"`
	Icons           string `toml:"icons"`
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

func Defaults() Config {
	return Config{
		General:       General{DefaultProvider: "claude", SidebarWidth: 28, Icons: "unicode", TypingGuard: true},
		Theme:         Theme{Accent: "cyan", Shortcut: "magenta", Activity: "cyan", Warning: "yellow", Error: "red", Unread: "red", Success: "green", Selection: "reverse"},
		Worktrees:     Worktrees{Enabled: true, AutoCleanup: true, ArchiveRetentionDays: 7},
		Notifications: Notifications{Native: true, Tmux: true},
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
		return errors.New("general.default_provider: expected claude, codex, opencode, agy or a configured provider")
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
	return nil
}
