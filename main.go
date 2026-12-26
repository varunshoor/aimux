// Command aimux manages a session-scoped AI workspace inside tmux.
package main

import (
	"fmt"
	"os"

	"github.com/varunshoor/aimux/internal/delegate"
	"github.com/varunshoor/aimux/internal/session"
	"github.com/varunshoor/aimux/internal/ui"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "aimux:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 1 {
		switch args[0] {
		case "version", "--version":
			printVersion(os.Stdout)
			return nil
		case "doctor":
			return doctor(os.Stdout)
		}
	}
	if len(args) > 0 && args[0] == "cleanup" {
		return delegate.CleanupNamed(args[1:])
	}
	if len(args) > 0 && (args[0] == "accounts" || args[0] == "account") {
		return runAccounts(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "compact" {
		return runCompact(args[1:], os.Stdout)
	}
	if len(args) == 1 && args[0] == "install-cleanup" {
		return session.InstallCleanup()
	}
	if len(args) == 4 && args[0] == "session-closed" {
		return session.CleanupSession(args[1], args[2], args[3])
	}
	if len(args) == 1 && args[0] == "mcp" {
		return delegate.ServeMCP(buildVersion())
	}
	if len(args) >= 4 && args[0] == "interactive" {
		return session.ExecInteractive(args[1], args[2], args[3:])
	}
	if len(args) == 1 && args[0] == "worker" {
		return delegate.RunWorker()
	}
	return ui.Run(args)
}
