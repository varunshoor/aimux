package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/provider"
)

// Release builds supply a tag with -ldflags "-X main.version=...".
var version string

// buildVersion falls back to module metadata for go install builds.
func buildVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

func printVersion(w io.Writer) {
	_, _ = fmt.Fprintf(w, "AIMux %s (%s/%s)\n", buildVersion(), runtime.GOOS, runtime.GOARCH)
}

var tmuxVersion = regexp.MustCompile(`^tmux [0-9]+\.[0-9]+[a-z]?$`)

// A command can exist on an older server without the flags used by AIMux.
var tmuxFlags = regexp.MustCompile(`\[-([a-zA-Z]+)`)

func checkCommands(w io.Writer, commands string) bool {
	flags := map[string]string{}
	for row := range strings.SplitSeq(commands, "\n") {
		name, usage, _ := strings.Cut(row, " ")
		flags[name] = ""
		for _, match := range tmuxFlags.FindAllStringSubmatch(usage, -1) {
			flags[name] += match[1]
		}
	}
	ok := true
	for _, req := range [][2]string{
		{"new-window", "Ee"}, {"select-pane", "Z"}, {"resize-pane", "Z"}, {"swap-pane", "Z"}, {"join-pane", "h"},
		{"respawn-pane", "e"}, {"set-hook", "g"}, {"list-panes", "f"},
	} {
		got, exists := flags[req[0]]
		if !exists {
			_, _ = fmt.Fprintln(w, "Missing tmux command", req[0])
			ok = false
			continue
		}
		for _, flag := range req[1] {
			if !strings.ContainsRune(got, flag) {
				_, _ = fmt.Fprintf(w, "Missing tmux option %s -%c\n", req[0], flag)
				ok = false
			}
		}
	}
	return ok
}

func tmuxProbe(args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "tmux", args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Never print subprocess output, configuration errors or executable paths.
// They can include arguments, project names or other private data.
func doctor(w io.Writer) error {
	printVersion(w)
	ok := true
	cfg, err := config.Load()
	if err != nil {
		_, _ = fmt.Fprintln(w, "Configuration invalid or unreadable. Run aimux open for details.")
		ok = false
	} else {
		path, _ := config.Path()
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			_, _ = fmt.Fprintln(w, "Configuration uses built-in defaults")
		} else {
			_, _ = fmt.Fprintln(w, "Configuration valid")
		}
	}
	if v := tmuxProbe("-V"); v == "" {
		_, _ = fmt.Fprintln(w, "tmux missing or unavailable")
		ok = false
	} else {
		if tmuxVersion.MatchString(v) {
			_, _ = fmt.Fprintln(w, v)
		} else {
			_, _ = fmt.Fprintln(w, "tmux installed")
		}
		// -N prevents starting a server. Never inspect panes or client contents.
		if commands := tmuxProbe("-N", "list-commands", "-F", "#{command_list_name} #{command_list_usage}"); commands != "" {
			if !checkCommands(w, commands) {
				ok = false
			}
			_, _ = fmt.Fprintln(w, "tmux commands checked")
		} else if os.Getenv("TMUX") != "" {
			_, _ = fmt.Fprintln(w, "Cannot query this tmux server")
			ok = false
		} else {
			_, _ = fmt.Fprintln(w, "Run inside tmux to check server features")
		}
	}
	available := cfg.Providers.Available()
	for _, id := range provider.Names {
		state := "missing"
		if slices.Contains(available, id) {
			state = "installed"
		}
		_, _ = fmt.Fprintln(w, id, state)
		if state == "installed" && err == nil {
			path, _ := exec.LookPath(id)
			report := func(scope string, allow bool) {
				source := provider.CheckAuth(context.Background(), id, path, "", provider.Environment(id, allow))
				policy := "inherited API keys filtered"
				if allow {
					policy = "API billing allowed"
				} else if source == provider.API {
					policy = "blocked"
				}
				_, _ = fmt.Fprintf(w, "  %s auth · %s · %s\n", scope, source, policy)
			}
			interactive, worker := cfg.AllowAPI(id, false), cfg.AllowAPI(id, true)
			if interactive == worker {
				report("all", worker)
			} else {
				report("interactive", interactive)
				report("worker", worker)
			}
			if id == "agy" {
				accounts := provider.ResolveAgyAccounts(cfg.Agy.Accounts)
				active := provider.ActiveAgyAccount(cfg.Agy.Accounts, cfg.Agy.ActiveAccount)
				_, _ = fmt.Fprintf(w, "  agy accounts · %d configured · active %s · auto-switch %v\n", len(accounts), active.Name, cfg.Agy.AutoSwitch)
			}
		}
	}
	if err == nil {
		_, _ = fmt.Fprintf(w, "Auto-compaction · enabled %v · threshold %d%% · handoff %v\n", cfg.Compaction.Enabled, cfg.Compaction.ThresholdPercent, cfg.Compaction.AutoCompactOnHandoff)
	}
	if len(cfg.Providers) > 0 {
		count := 0
		for _, id := range available {
			if !slices.Contains(provider.Names, id) {
				count++
			}
		}
		_, _ = fmt.Fprintf(w, "Custom commands available %d/%d\n", count, len(cfg.Providers))
	}
	if len(available) == 0 {
		_, _ = fmt.Fprintln(w, "Install at least one provider on PATH")
		ok = false
	}
	optional := []string{"git", "sqlite3", "lsof"}
	if runtime.GOOS == "darwin" {
		optional = append(optional, "osascript")
	}
	for _, tool := range optional {
		state := "missing"
		if _, err := exec.LookPath(tool); err == nil {
			state = "installed"
		}
		_, _ = fmt.Fprintln(w, "Optional", tool, state)
	}
	if !ok {
		return errors.New("doctor found a required check that failed")
	}
	return nil
}
