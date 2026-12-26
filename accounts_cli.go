package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/provider"
)

func runAccounts(args []string, w io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	sub := "list"
	if len(args) > 0 {
		sub = args[0]
		args = args[1:]
	}
	switch sub {
	case "list", "status":
		return listAccounts(cfg, w)
	case "add":
		if len(args) == 0 {
			return errors.New("usage: aimux accounts add <name> [--home PATH] [--priority N] [--no-login]")
		}
		name := args[0]
		home := ""
		priority := 10
		doLogin := true
		for i := 1; i < len(args); i++ {
			switch args[i] {
			case "--no-login":
				doLogin = false
			case "--home":
				if i+1 >= len(args) {
					return errors.New("--home requires a path")
				}
				i++
				home = args[i]
			case "--priority":
				if i+1 >= len(args) {
					return errors.New("--priority requires an integer")
				}
				i++
				p, err := strconv.Atoi(args[i])
				if err != nil {
					return errors.New("invalid --priority integer")
				}
				priority = p
			default:
				return fmt.Errorf("unknown flag %q", args[i])
			}
		}
		acct, err := provider.AddAgyAccount(name, home, priority)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(w, "Added agy account %q (home: %s)\n", acct.Name, acct.Home)
		if doLogin {
			return loginAccount(cfg, acct)
		}
		return nil
	case "login":
		if len(args) != 1 {
			return errors.New("usage: aimux accounts login <name>")
		}
		acct, ok := findAccount(cfg, args[0])
		if !ok {
			return fmt.Errorf("unknown agy account %q (add it first with: aimux accounts add %s)", args[0], args[0])
		}
		return loginAccount(cfg, acct)
	case "use":
		if len(args) != 1 {
			return errors.New("usage: aimux accounts use <name>")
		}
		acct, err := provider.SetActiveAgyAccount(args[0], cfg.Agy.Accounts)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(w, "Active agy account set to %q\n", acct.Name)
		return nil
	case "next":
		model := ""
		if len(args) > 0 {
			model = args[0]
		}
		active := provider.ActiveAgyAccount(cfg.Agy.Accounts, cfg.Agy.ActiveAccount)
		path, err := exec.LookPath("agy")
		if err != nil {
			return errors.New("agy missing from PATH")
		}
		next, quota, ok := provider.NextHealthyAgyAccount(context.Background(), path, active.Name, model, cfg.Agy.Accounts, cfg.Agy.SwitchThresholdPercent, cfg.AllowAPI("agy", false))
		if !ok {
			return errors.New("no healthy fallback agy account available")
		}
		if _, err := provider.SetActiveAgyAccount(next.Name, cfg.Agy.Accounts); err != nil {
			return err
		}
		if quota.SignedIn && quota.HasGemini {
			_, _ = fmt.Fprintf(w, "Switched agy account: %s -> %s (5h %.0f%%, weekly %.0f%%)\n", active.Name, next.Name, quota.Gemini5h*100, quota.GeminiWeekly*100)
		} else {
			_, _ = fmt.Fprintf(w, "Switched agy account: %s -> %s\n", active.Name, next.Name)
		}
		return nil
	case "remove", "rm":
		if len(args) != 1 {
			return errors.New("usage: aimux accounts remove <name>")
		}
		if err := provider.RemoveAgyAccount(args[0]); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(w, "Removed agy account %q\n", args[0])
		return nil
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(w, `Manage multiple agy accounts for automatic limit failover.

Usage:
  aimux accounts list
  aimux accounts add <name> [--home PATH] [--priority N] [--no-login]
  aimux accounts login <name>
  aimux accounts use <name>
  aimux accounts next [model]
  aimux accounts remove <name>
`)
		return nil
	default:
		return fmt.Errorf("unknown accounts subcommand %q (try: list, add, login, use, next, remove)", sub)
	}
}

func findAccount(cfg config.Config, name string) (provider.AgyAccount, bool) {
	for _, a := range provider.ResolveAgyAccounts(cfg.Agy.Accounts) {
		if a.Name == name {
			return a, true
		}
	}
	return provider.AgyAccount{}, false
}

func listAccounts(cfg config.Config, w io.Writer) error {
	accounts := provider.ResolveAgyAccounts(cfg.Agy.Accounts)
	active := provider.ActiveAgyAccount(cfg.Agy.Accounts, cfg.Agy.ActiveAccount)
	path, _ := exec.LookPath("agy")
	allow := cfg.AllowAPI("agy", false)
	ctx := context.Background()
	for _, a := range accounts {
		mark := " "
		if a.Name == active.Name {
			mark = "*"
		}
		status := "agy not on PATH"
		if path != "" {
			env, err := provider.AgyAccountEnv(provider.Environment("agy", allow), a)
			if err != nil {
				status = "error"
			} else {
				src := provider.CheckAuth(ctx, "agy", path, "", env)
				status = string(src)
				if src != provider.SignedOut {
					if q, err := provider.CheckAgyQuota(ctx, path, a, allow); err == nil && q.SignedIn {
						var parts []string
						if q.HasGemini {
							parts = append(parts, fmt.Sprintf("gemini 5h=%.0f%% wk=%.0f%%", q.Gemini5h*100, q.GeminiWeekly*100))
						}
						if q.Has3P {
							parts = append(parts, fmt.Sprintf("3p 5h=%.0f%% wk=%.0f%%", q.ThirdParty5h*100, q.ThirdPartyWk*100))
						}
						if len(parts) > 0 {
							status += " · " + strings.Join(parts, " · ")
						}
					}
				}
			}
		}
		if until, ok := provider.AccountCooldown(a.Name); ok {
			status += fmt.Sprintf(" · cooldown until %s", until.Local().Format(time.Kitchen))
		}
		_, _ = fmt.Fprintf(w, "%s %-14s %s\n", mark, a.Name, status)
	}
	return nil
}

func loginAccount(cfg config.Config, acct provider.AgyAccount) error {
	path, err := exec.LookPath("agy")
	if err != nil {
		return errors.New("agy missing from PATH")
	}
	env, err := provider.AgyAccountEnv(provider.Environment("agy", cfg.AllowAPI("agy", false)), acct)
	if err != nil {
		return err
	}
	cmd := exec.Command(path, "login")
	cmd.Env = env
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func runCompact(args []string, w io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	dryRun := false
	for _, a := range args {
		switch a {
		case "--dry-run":
			dryRun = true
		case "-h", "--help", "help":
			_, _ = fmt.Fprint(w, `Run offline conversation compaction and display active compaction settings.

Usage:
  aimux compact [--dry-run]
`)
			return nil
		default:
			return fmt.Errorf("unknown compact argument %q", a)
		}
	}
	_, _ = fmt.Fprintf(w, "Auto-compaction: enabled=%v threshold=%d%% handoff_compact=%v\n",
		cfg.Compaction.Enabled, cfg.Compaction.ThresholdPercent, cfg.Compaction.AutoCompactOnHandoff)
	path, err := exec.LookPath("agy")
	if err != nil {
		return nil
	}
	for _, acct := range provider.ResolveAgyAccounts(cfg.Agy.Accounts) {
		env, err := provider.AgyAccountEnv(provider.Environment("agy", cfg.AllowAPI("agy", false)), acct)
		if err != nil {
			continue
		}
		cmdArgs := []string{"conversations", "compact"}
		if dryRun {
			cmdArgs = append(cmdArgs, "--dry-run")
		} else {
			cmdArgs = append(cmdArgs, "--yes")
		}
		cmd := exec.Command(path, cmdArgs...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err == nil && len(out) > 0 {
			_, _ = fmt.Fprintf(w, "[agy:%s]\n%s\n", acct.Name, strings.TrimSpace(string(out)))
		}
	}
	return nil
}
