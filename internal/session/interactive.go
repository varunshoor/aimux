package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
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
	return syscall.Exec(path, argv, env)
}
