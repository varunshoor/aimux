package provider

import (
	"context"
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
)

// DefaultAgyAccount names the host user's default HOME-backed agy profile.
const DefaultAgyAccount = "default"

var validAccountName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,31}$`)

// ValidAccountName checks whether an agy account profile name is safe for
// filesystem paths and tmux options.
func ValidAccountName(name string) bool {
	return validAccountName.MatchString(name)
}

// AgyAccountConfig defines one named agy account profile in config.toml.
type AgyAccountConfig struct {
	Home     string `toml:"home"`
	Priority int    `toml:"priority"`
}

// AgyAccount represents a resolved agy account profile on disk.
type AgyAccount struct {
	Name     string `json:"name"`
	Home     string `json:"home"`
	Priority int    `json:"priority"`
	Default  bool   `json:"default,omitempty"`
}

// AgyBucket represents one quota window returned by `agy usage --json`.
type AgyBucket struct {
	ID                string    `json:"id"`
	Name              string    `json:"name"`
	Window            string    `json:"window"`
	RemainingFraction float64   `json:"remaining_fraction"`
	ResetTime         time.Time `json:"reset_time,omitempty"`
}

// AgyQuota summarizes the remaining quota across an agy account's model groups.
type AgyQuota struct {
	Account      string
	SignedIn     bool
	Gemini5h     float64
	GeminiWeekly float64
	ThirdParty5h float64
	ThirdPartyWk float64
	HasGemini    bool
	Has3P        bool
	ResetAt      time.Time
	Buckets      []AgyBucket
}

// MinRemaining returns the lowest remaining fraction (0.0-1.0) relevant to the
// requested model (third-party Claude/GPT vs Gemini models).
func (q AgyQuota) MinRemaining(model string) (float64, bool) {
	lower := strings.ToLower(model)
	is3P := strings.Contains(lower, "claude") || strings.Contains(lower, "gpt") || strings.Contains(lower, "opus") || strings.Contains(lower, "sonnet")
	if is3P && q.Has3P {
		return min(q.ThirdParty5h, q.ThirdPartyWk), true
	}
	if q.HasGemini {
		return min(q.Gemini5h, q.GeminiWeekly), true
	}
	if q.Has3P {
		return min(q.ThirdParty5h, q.ThirdPartyWk), true
	}
	return 0, false
}

// Exhausted reports whether the account is at or below thresholdPercent
// remaining quota for the requested model.
func (q AgyQuota) Exhausted(model string, thresholdPercent int) bool {
	rem, ok := q.MinRemaining(model)
	if !ok {
		return false
	}
	return rem*100 <= float64(max(0, thresholdPercent))
}

type agyRegistry struct {
	Active   string       `json:"active,omitempty"`
	Accounts []AgyAccount `json:"accounts,omitempty"`
}

type agyCooldownState struct {
	Active    string               `json:"active,omitempty"`
	Cooldowns map[string]time.Time `json:"cooldowns,omitempty"`
}

func agyAccountsDir() string {
	return filepath.Join(store.Home("XDG_DATA_HOME", ".local/share"), "aimux", "accounts")
}

func agyRegistryPath() string {
	return filepath.Join(agyAccountsDir(), "agy.json")
}

func agyStatePath() string {
	return filepath.Join(agyAccountsDir(), "agy_state.json")
}

// DefaultProfileHome returns the default isolated HOME directory for a named
// agy account profile.
func DefaultProfileHome(name string) (string, error) {
	if !ValidAccountName(name) {
		return "", errors.New("invalid agy account name")
	}
	if name == DefaultAgyAccount {
		return os.UserHomeDir()
	}
	return filepath.Join(agyAccountsDir(), "agy", name), nil
}

func expandAccountHome(raw, name string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return DefaultProfileHome(name)
	}
	if raw == "~" || strings.HasPrefix(raw, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if raw == "~" {
			return home, nil
		}
		return filepath.Join(home, raw[2:]), nil
	}
	if !filepath.IsAbs(raw) {
		return "", errors.New("agy account home must be an absolute path")
	}
	return filepath.Clean(raw), nil
}

func loadAgyRegistry() agyRegistry {
	var reg agyRegistry
	data, err := os.ReadFile(agyRegistryPath())
	if err != nil {
		return reg
	}
	_ = json.Unmarshal(data, &reg)
	return reg
}

func saveAgyRegistry(reg agyRegistry) error {
	if err := os.MkdirAll(agyAccountsDir(), 0700); err != nil {
		return err
	}
	return store.WriteJSON(agyRegistryPath(), reg)
}

func loadAgyState() agyCooldownState {
	var st agyCooldownState
	data, err := os.ReadFile(agyStatePath())
	if err != nil {
		return st
	}
	_ = json.Unmarshal(data, &st)
	if st.Cooldowns == nil {
		st.Cooldowns = map[string]time.Time{}
	}
	return st
}

func saveAgyState(st agyCooldownState) error {
	if err := os.MkdirAll(agyAccountsDir(), 0700); err != nil {
		return err
	}
	return store.WriteJSON(agyStatePath(), st)
}

// ResolveAgyAccounts merges the host's default account, config.toml accounts,
// and dynamically registered accounts in priority order.
func ResolveAgyAccounts(configured map[string]AgyAccountConfig) []AgyAccount {
	byName := map[string]AgyAccount{}
	if hostHome, err := os.UserHomeDir(); err == nil && hostHome != "" {
		byName[DefaultAgyAccount] = AgyAccount{Name: DefaultAgyAccount, Home: hostHome, Priority: 0, Default: true}
	}
	reg := loadAgyRegistry()
	for _, a := range reg.Accounts {
		if !ValidAccountName(a.Name) || a.Home == "" {
			continue
		}
		byName[a.Name] = a
	}
	for name, spec := range configured {
		if !ValidAccountName(name) {
			continue
		}
		home, err := expandAccountHome(spec.Home, name)
		if err != nil {
			continue
		}
		byName[name] = AgyAccount{
			Name:     name,
			Home:     home,
			Priority: spec.Priority,
			Default:  name == DefaultAgyAccount,
		}
	}
	list := make([]AgyAccount, 0, len(byName))
	for _, a := range byName {
		list = append(list, a)
	}
	slices.SortFunc(list, func(a, b AgyAccount) int {
		if a.Priority != b.Priority {
			return a.Priority - b.Priority
		}
		if a.Default != b.Default {
			if a.Default {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return list
}

func agyProfileHomes() []string {
	var homes []string
	reg := loadAgyRegistry()
	for _, a := range reg.Accounts {
		if a.Home != "" && !a.Default {
			homes = append(homes, a.Home)
		}
	}
	return homes
}

// ActiveAgyAccount resolves the currently active account name using runtime
// state, config preference, and finally the first available account.
func ActiveAgyAccount(configured map[string]AgyAccountConfig, preferred string) AgyAccount {
	list := ResolveAgyAccounts(configured)
	if len(list) == 0 {
		return AgyAccount{Name: DefaultAgyAccount}
	}
	st := loadAgyState()
	reg := loadAgyRegistry()
	for _, want := range []string{st.Active, reg.Active, preferred, DefaultAgyAccount} {
		if want == "" {
			continue
		}
		for _, a := range list {
			if a.Name == want {
				return a
			}
		}
	}
	return list[0]
}

// SetActiveAgyAccount persists the active agy account name.
func SetActiveAgyAccount(name string, configured map[string]AgyAccountConfig) (AgyAccount, error) {
	if !ValidAccountName(name) {
		return AgyAccount{}, errors.New("invalid agy account name")
	}
	for _, a := range ResolveAgyAccounts(configured) {
		if a.Name == name {
			st := loadAgyState()
			st.Active = name
			if err := saveAgyState(st); err != nil {
				return AgyAccount{}, err
			}
			return a, nil
		}
	}
	return AgyAccount{}, fmt.Errorf("unknown agy account %q", name)
}

// AddAgyAccount registers a new isolated agy account profile and initializes
// its home directory.
func AddAgyAccount(name, customHome string, priority int) (AgyAccount, error) {
	if !ValidAccountName(name) || name == DefaultAgyAccount {
		return AgyAccount{}, errors.New("choose a unique account name (letters, digits, _ or -, not default)")
	}
	home, err := expandAccountHome(customHome, name)
	if err != nil {
		return AgyAccount{}, err
	}
	if err := EnsureAgyProfileHome(home); err != nil {
		return AgyAccount{}, err
	}
	reg := loadAgyRegistry()
	account := AgyAccount{Name: name, Home: home, Priority: priority}
	updated := false
	for i, existing := range reg.Accounts {
		if existing.Name == name {
			reg.Accounts[i] = account
			updated = true
			break
		}
	}
	if !updated {
		reg.Accounts = append(reg.Accounts, account)
	}
	if err := saveAgyRegistry(reg); err != nil {
		return AgyAccount{}, err
	}
	return account, nil
}

// RemoveAgyAccount unregisters a dynamically added agy account profile.
func RemoveAgyAccount(name string) error {
	if name == DefaultAgyAccount {
		return errors.New("cannot remove the default account")
	}
	reg := loadAgyRegistry()
	before := len(reg.Accounts)
	reg.Accounts = slices.DeleteFunc(reg.Accounts, func(a AgyAccount) bool { return a.Name == name })
	if len(reg.Accounts) == before {
		return fmt.Errorf("account %q is not registered", name)
	}
	if reg.Active == name {
		reg.Active = DefaultAgyAccount
	}
	if err := saveAgyRegistry(reg); err != nil {
		return err
	}
	st := loadAgyState()
	if st.Active == name {
		st.Active = DefaultAgyAccount
	}
	delete(st.Cooldowns, name)
	return saveAgyState(st)
}

// EnsureAgyProfileHome creates an isolated HOME directory for an agy account
// with its own .gemini state while symlinking standard non-.gemini dotfiles
// (such as .gitconfig and .ssh) so coding tools work seamlessly inside the pane.
func EnsureAgyProfileHome(profileHome string) error {
	realHome, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if store.SameDir(realHome, profileHome) {
		return nil
	}
	if err := os.MkdirAll(filepath.Join(profileHome, ".gemini", "antigravity-cli"), 0700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(profileHome, ".gemini", "config"), 0700); err != nil {
		return err
	}
	// Copy mcp_config.json if present and missing in the profile so AIMux MCP
	// remains available across all agy accounts.
	srcMCP := filepath.Join(realHome, ".gemini", "config", "mcp_config.json")
	dstMCP := filepath.Join(profileHome, ".gemini", "config", "mcp_config.json")
	if _, err := os.Stat(dstMCP); errors.Is(err, os.ErrNotExist) {
		if data, err := os.ReadFile(srcMCP); err == nil {
			_ = os.WriteFile(dstMCP, data, 0600)
		}
	}
	// Migrate any fallback unified token file into the file-storage token path
	// used when AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1 is active.
	cliDir := filepath.Join(profileHome, ".gemini", "antigravity-cli")
	unifiedTok := filepath.Join(cliDir, "antigravity-oauth-token-unified")
	fileTok := filepath.Join(cliDir, "antigravity-oauth-token")
	if _, err := os.Stat(fileTok); errors.Is(err, os.ErrNotExist) {
		if data, err := os.ReadFile(unifiedTok); err == nil && len(data) > 0 {
			_ = os.WriteFile(fileTok, data, 0600)
		}
	}
	// Symlink common non-Gemini dotfiles so git, ssh, npm, gh, etc. keep working.
	for _, entry := range []string{".gitconfig", ".gitignore_global", ".ssh", ".npmrc", ".zshrc", ".zprofile", ".bashrc", ".profile"} {
		src := filepath.Join(realHome, entry)
		dst := filepath.Join(profileHome, entry)
		if _, err := os.Lstat(dst); err == nil {
			continue
		}
		if _, err := os.Stat(src); err == nil {
			_ = os.Symlink(src, dst)
		}
	}
	return nil
}

// AgyAccountEnv returns an environment configured for the given agy account,
// isolating HOME for non-default profiles while preserving the host's XDG paths
// so AIMux, gh, and other tools keep sharing configuration.
func AgyAccountEnv(env []string, account AgyAccount) ([]string, error) {
	if account.Name == "" || account.Name == DefaultAgyAccount || account.Home == "" {
		return setEnvVar(env, "AIMUX_AGY_ACCOUNT", DefaultAgyAccount), nil
	}
	if err := EnsureAgyProfileHome(account.Home); err != nil {
		return nil, err
	}
	realHome, _ := os.UserHomeDir()
	out := slices.DeleteFunc(slices.Clone(env), func(entry string) bool {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			return false
		}
		switch key {
		case "ANTIGRAVITY_LS_ADDRESS", "ANTIGRAVITY_CSRF_TOKEN", "ANTIGRAVITY_APP_DATA_DIR",
			"ANTIGRAVITY_PROJECT_ID", "ANTIGRAVITY_AGENT", "ANTIGRAVITY_CONVERSATION_ID",
			"ANTIGRAVITY_ROOT_CONVERSATION_ID", "ANTIGRAVITY_TRAJECTORY_ID":
			return true
		}
		return false
	})
	// Preserve host XDG directories before overriding HOME.
	if os.Getenv("XDG_CONFIG_HOME") == "" && realHome != "" {
		out = setEnvVar(out, "XDG_CONFIG_HOME", filepath.Join(realHome, ".config"))
	}
	if os.Getenv("XDG_DATA_HOME") == "" && realHome != "" {
		out = setEnvVar(out, "XDG_DATA_HOME", filepath.Join(realHome, ".local", "share"))
	}
	out = setEnvVar(out, "HOME", account.Home)
	out = setEnvVar(out, "ANTIGRAVITY_APP_DATA_DIR", filepath.Join(account.Home, ".gemini", "antigravity-cli"))
	out = setEnvVar(out, "AIMUX_AGY_ACCOUNT", account.Name)
	// Force file-based OAuth token storage in isolated profile homes so macOS
	// Keychain never prompts ("Keychain Not Found") or collides across accounts.
	out = setEnvVar(out, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE", "1")
	return out, nil
}

// MarkAgyAccountLimited puts an agy account into cooldown until resetAt (or 30
// minutes when resetAt is unknown/zero).
func MarkAgyAccountLimited(name string, resetAt time.Time) error {
	if !ValidAccountName(name) {
		return errors.New("invalid agy account name")
	}
	if resetAt.IsZero() || time.Until(resetAt) <= 0 {
		resetAt = time.Now().Add(30 * time.Minute)
	}
	st := loadAgyState()
	if st.Cooldowns == nil {
		st.Cooldowns = map[string]time.Time{}
	}
	st.Cooldowns[name] = resetAt
	return saveAgyState(st)
}

// ClearAgyAccountCooldown clears any stored cooldown for an account.
func ClearAgyAccountCooldown(name string) error {
	st := loadAgyState()
	if st.Cooldowns == nil {
		return nil
	}
	delete(st.Cooldowns, name)
	return saveAgyState(st)
}

// AccountCooldown returns the active cooldown expiry for an account, if any.
func AccountCooldown(name string) (time.Time, bool) {
	st := loadAgyState()
	until, ok := st.Cooldowns[name]
	if !ok || !until.After(time.Now()) {
		return time.Time{}, false
	}
	return until, true
}

// ParseAgyUsageJSON parses the JSON output of `agy usage --json`.
func ParseAgyUsageJSON(account string, data []byte) (AgyQuota, error) {
	q := AgyQuota{Account: account, Gemini5h: 1, GeminiWeekly: 1, ThirdParty5h: 1, ThirdPartyWk: 1}
	var payload struct {
		Status  string `json:"status"`
		Command struct {
			Data struct {
				Groups []struct {
					Name    string `json:"name"`
					Buckets []struct {
						ID                string  `json:"id"`
						Name              string  `json:"name"`
						Window            string  `json:"window"`
						RemainingFraction float64 `json:"remaining_fraction"`
						ResetTime         string  `json:"reset_time"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return q, err
	}
	if !strings.EqualFold(payload.Status, "SUCCESS") && len(payload.Command.Data.Groups) == 0 {
		return q, errors.New("agy usage unavailable")
	}
	q.SignedIn = true
	for _, g := range payload.Command.Data.Groups {
		gLower := strings.ToLower(g.Name)
		for _, b := range g.Buckets {
			var reset time.Time
			if b.ResetTime != "" {
				reset, _ = time.Parse(time.RFC3339, b.ResetTime)
			}
			q.Buckets = append(q.Buckets, AgyBucket{
				ID:                b.ID,
				Name:              b.Name,
				Window:            b.Window,
				RemainingFraction: b.RemainingFraction,
				ResetTime:         reset,
			})
			is3P := strings.HasPrefix(strings.ToLower(b.ID), "3p") || strings.Contains(gLower, "claude") || strings.Contains(gLower, "gpt")
			if is3P {
				q.Has3P = true
				if b.Window == "5h" {
					q.ThirdParty5h = b.RemainingFraction
				} else if b.Window == "weekly" {
					q.ThirdPartyWk = b.RemainingFraction
				}
			} else {
				q.HasGemini = true
				if b.Window == "5h" {
					q.Gemini5h = b.RemainingFraction
				} else if b.Window == "weekly" {
					q.GeminiWeekly = b.RemainingFraction
				}
			}
			if b.RemainingFraction <= 0.05 && !reset.IsZero() && (q.ResetAt.IsZero() || reset.Before(q.ResetAt)) {
				q.ResetAt = reset
			}
		}
	}
	return q, nil
}

// CheckAgyQuota queries `agy usage --json` in the specified account's environment.
func CheckAgyQuota(ctx context.Context, path string, account AgyAccount, allowAPI bool) (AgyQuota, error) {
	if path == "" {
		var err error
		path, err = exec.LookPath("agy")
		if err != nil {
			return AgyQuota{Account: account.Name}, err
		}
	}
	env, err := AgyAccountEnv(Environment("agy", allowAPI), account)
	if err != nil {
		return AgyQuota{Account: account.Name}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "usage", "--json")
	cmd.Env = env
	cmd.WaitDelay = 250 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return AgyQuota{Account: account.Name}, err
	}
	return ParseAgyUsageJSON(account.Name, out)
}

// NextHealthyAgyAccount selects the next available agy account (different from
// excludeName) that is not in cooldown, is signed in, and has remaining quota
// above thresholdPercent.
func NextHealthyAgyAccount(ctx context.Context, path, excludeName, model string, configured map[string]AgyAccountConfig, thresholdPercent int, allowAPI bool) (AgyAccount, AgyQuota, bool) {
	accounts := ResolveAgyAccounts(configured)
	if len(accounts) < 2 {
		return AgyAccount{}, AgyQuota{}, false
	}
	now := time.Now()
	st := loadAgyState()
	// Start scanning after excludeName so rotation cycles fairly.
	start := 0
	for i, a := range accounts {
		if a.Name == excludeName {
			start = (i + 1) % len(accounts)
			break
		}
	}
	for offset := 0; offset < len(accounts); offset++ {
		cand := accounts[(start+offset)%len(accounts)]
		if cand.Name == excludeName {
			continue
		}
		if until, ok := st.Cooldowns[cand.Name]; ok && until.After(now) {
			continue
		}
		env, err := AgyAccountEnv(Environment("agy", allowAPI), cand)
		if err != nil {
			continue
		}
		if src := CheckAuth(ctx, "agy", path, model, env); src == SignedOut || (src == API && !allowAPI) {
			continue
		}
		quota, err := CheckAgyQuota(ctx, path, cand, allowAPI)
		if err == nil && quota.Exhausted(model, thresholdPercent) {
			_ = MarkAgyAccountLimited(cand.Name, quota.ResetAt)
			continue
		}
		return cand, quota, true
	}
	return AgyAccount{}, AgyQuota{}, false
}

// IsQuotaLimitError detects quota or rate-limit messages from agy terminal
// output or worker failure diagnostics.
func IsQuotaLimitError(text string) bool {
	s := strings.ToLower(text)
	for _, needle := range []string{
		"rate limit exceeded",
		"quota exceeded",
		"usage limit reached",
		"5-hour limit",
		"five hour limit",
		"weekly limit reached",
		"out of quota",
		"resource_exhausted",
		"quota exhausted",
		"limit reached",
		"too many requests",
		"credits exhausted",
		"429 ",
		"http 429",
	} {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return false
}
