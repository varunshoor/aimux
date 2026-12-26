package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/tmux"
)

// ExecInteractive runs inside the destination pane. Replace this process so
// tmux continues to report the provider PID for history and activity tracking.
func ExecInteractive(id, model string, argv []string) error {
	path, err := exec.LookPath(id)
	if provider.Builtin(id) == nil || err != nil || len(argv) == 0 || argv[0] != path {
		return errors.New("invalid interactive provider")
	}
	cfg, err := config.Load()
	if err != nil {
		return errors.New("cannot load AIMux billing settings. Check aimux doctor")
	}
	allow := cfg.AllowAPI(id, false)
	env := provider.Environment(id, allow)
	env = provider.CompactionEnv(id, env, cfg.Compaction.Policy())
	if id == "agy" {
		env, err = prepareAgyAccount(context.Background(), cfg, path, model, env, allow)
		if err != nil {
			return err
		}
	}
	if !allow {
		source := provider.CheckAuth(context.Background(), id, path, model, env)
		if warning := source.Warning(); warning != "" {
			message := "AIMux · " + id + " · " + warning
			fmt.Fprintln(os.Stderr, message)
			if pane := os.Getenv("TMUX_PANE"); tmux.PaneID.MatchString(pane) {
				_ = tmux.Run("display-message", "-t", pane, "-d", "5000", message)
			}
			if source == provider.API {
				return errors.New(warning)
			}
		}
	}
	if id == "opencode" {
		if env, err = provider.OpenCodeEnvironment(env); err != nil {
			return err
		}
	}
	if id == "codex" {
		argv = provider.CodexInteractiveArgs(argv, env)
	}
	argv = provider.PermissionArgs(id, argv, cfg.PermissionMode(id), false)
	argv = provider.CompactionArgs(id, argv, cfg.Compaction.Policy(), false)
	return syscall.Exec(path, argv, env)
}

func prepareAgyAccount(ctx context.Context, cfg config.Config, path, model string, env []string, allow bool) ([]string, error) {
	pane := os.Getenv("TMUX_PANE")
	requested := ""
	if tmux.PaneID.MatchString(pane) {
		requested, _ = tmux.Output("show-options", "-pqv", "-t", pane, "@aimux_account")
		requested = strings.TrimSpace(requested)
	}
	accounts := provider.ResolveAgyAccounts(cfg.Agy.Accounts)
	account := provider.ActiveAgyAccount(cfg.Agy.Accounts, cfg.Agy.ActiveAccount)
	if requested != "" {
		for _, a := range accounts {
			if a.Name == requested {
				account = a
				break
			}
		}
	} else if cfg.Agy.AutoSwitch && len(accounts) > 1 {
		// If the active account is currently in cooldown or exhausted, rotate
		// proactively before launching the new interactive agy session.
		needSwitch := false
		if _, limited := provider.AccountCooldown(account.Name); limited {
			needSwitch = true
		} else if q, err := provider.CheckAgyQuota(ctx, path, account, allow); err == nil && q.Exhausted(model, cfg.Agy.SwitchThresholdPercent) {
			_ = provider.MarkAgyAccountLimited(account.Name, q.ResetAt)
			needSwitch = true
		}
		if needSwitch {
			if next, _, ok := provider.NextHealthyAgyAccount(ctx, path, account.Name, model, cfg.Agy.Accounts, cfg.Agy.SwitchThresholdPercent, allow); ok {
				prev := account.Name
				account = next
				_, _ = provider.SetActiveAgyAccount(account.Name, cfg.Agy.Accounts)
				msg := fmt.Sprintf("AIMux · agy quota low on %s · using account %s", prev, account.Name)
				fmt.Fprintln(os.Stderr, msg)
				if tmux.PaneID.MatchString(pane) {
					_ = tmux.Run("display-message", "-t", pane, "-d", "5000", msg)
				}
			}
		}
	}
	if tmux.PaneID.MatchString(pane) && account.Name != "" {
		_ = tmux.Run("set-option", "-p", "-t", pane, "@aimux_account", account.Name)
	}
	return provider.AgyAccountEnv(env, account)
}
