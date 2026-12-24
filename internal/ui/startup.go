package ui

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/session"
	"github.com/varunshoor/aimux/internal/tmux"

	tea "github.com/charmbracelet/bubbletea"
)

// Run opens a project window or runs the requested sidebar, dialog or observer.
func Run(args []string) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		return usage(args)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	applyLegacyAppearance(&cfg)
	if len(args) == 3 && args[0] == "watch" {
		return watchParked(cfg, args[1], args[2])
	}
	if len(args) == 3 && args[0] == "inbox" {
		return showGlobalInbox(cfg, args[1], args[2])
	}
	target := ""
	if len(args) == 2 && args[0] == "sidebar-inbox" && tmux.PaneID.MatchString(args[1]) {
		target = args[1]
		args = args[:1]
	}
	jump := len(args) == 1 && args[0] == "sidebar-inbox"
	if jump {
		args = []string{"sidebar"}
	}
	if len(args) == 4 && (args[0] == "dialog" || args[0] == "popup") {
		return dialog(cfg, args[1], args[2], args[3])
	}
	if len(args) > 1 || len(args) == 1 && args[0] != "open" && args[0] != "sidebar" && args[0] != "reload" {
		return usage(args)
	}
	open := len(args) == 0 || args[0] == "open" || args[0] == "reload"
	reload := len(args) == 1 && args[0] == "reload"
	if open && os.Getenv("TMUX") == "" && os.Getenv("TMUX_PANE") == "" {
		return launchProject(reload)
	}
	pane := os.Getenv("TMUX_PANE")
	if os.Getenv("TMUX") == "" || pane == "" {
		return errors.New("run inside a tmux project session")
	}
	info, err := tmux.Output("display-message", "-p", "-t", pane, "#{session_id} #{window_id} #{window_panes} #{window_name}")
	if err != nil {
		return err
	}
	parts := strings.SplitN(info, " ", 4)
	if len(parts) != 4 {
		return errors.New("unable to identify the current tmux window")
	}
	sid, win := parts[0], parts[1]
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	if open {
		return openWindow(sid, cwd, reload)
	}
	existing, _ := tmux.Output("show-options", "-wqv", "-t", win, "@aimux_sidebar")
	if existing != pane && (parts[2] != "1" || parts[3] != "aimux") {
		return errors.New("sidebar requires a single-pane window named aimux")
	}
	if err := tmux.Run("set-option", "-w", "-t", win, "@aimux_sidebar", pane, ";", "set-option", "-wt", win, "@aimux_models_key", "1", ";", "set-option", "-p", "-t", pane, "@pane_name", "aimux", ";", "set-option", "-w", "-t", win, "automatic-rename", "off"); err != nil {
		return err
	}
	defer func() {
		_ = tmux.Run("set-option", "-wu", "-t", win, "@aimux_sidebar", ";", "set-option", "-wu", "-t", win, "@aimux_models_key", ";", "set-option", "-wu", "-t", win, "@aimux_active")
	}()
	m := newModel(cfg, session.Desk{Session: sid, Window: win, Sidebar: pane, Dir: cwd})
	// A watcher and shortcut-driven reopen inherit the server environment,
	// which can predate the shell that ran aimux open.
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	opts := []string{"set-option", "-t", sid, "@aimux_panel", pane,
		";", "set-option", "-t", sid, "@aimux_bin", exe,
		";", "set-option", "-ut", sid, "@aimux_watch",
		";", "set-option", "-t", sid, "@aimux_config_home", tmux.Literal(os.Getenv("XDG_CONFIG_HOME")),
		";", "set-option", "-t", sid, "@aimux_data_home", tmux.Literal(os.Getenv("XDG_DATA_HOME")),
		";", "set-option", "-t", sid, "@aimux_path", tmux.Literal(os.Getenv("PATH")),
		";", "set-option", "-t", sid, "@aimux_accent", cfg.Theme.Accent,
		";", "set-option", "-t", sid, "@aimux_icons", cfg.General.Icons}
	if cfg.General.Icons == "ascii" {
		opts = append(opts, ";", "set-option", "-wt", win, "pane-border-lines", "simple", ";", "set-option", "-wt", win, "@aimux_ascii", "1")
	} else if old, _ := tmux.Output("show-options", "-wqv", "-t", win, "@aimux_ascii"); old == "1" {
		for _, key := range []string{"pane-border-lines", "@aimux_ascii"} {
			opts = append(opts, ";", "set-option", "-wut", win, key)
		}
	}
	if err = tmux.Run(opts...); err != nil {
		return err
	}
	defer func() { _ = tmux.Run("set-option", "-ut", sid, "@aimux_panel") }()
	m.standalone = standaloneSession(sid)
	m.loadInbox()
	m.report(session.InstallCleanup())
	m.start()
	_ = tmux.Run("set-option", "-u", "-t", sid, "@aimux_return")
	if jump {
		m.jumpToNotice(target)
	}
	_, err = tea.NewProgram(m, tea.WithAltScreen(), tea.WithReportFocus()).Run()
	return err
}

func usage(args []string) error {
	fmt.Println("Usage: aimux [open | reload | sidebar | cleanup | mcp | doctor | version]\n  cleanup ID...   Remove only named, unchanged, finished review worktrees.\n  doctor   Check configuration, tmux and installed CLIs.\n  version  Show the AIMux build version.\n  mcp      Serve messaging and delegation tools over stdio in an AIMux agent pane.\n  open     Open AIMux here. Outside tmux, start or reattach to a project session.\n  reload   Reload just the AIMux sidebar, or open a new one.\n  sidebar  Run in an empty aimux window (for tmuxinator).")
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		return nil
	}
	return errors.New("unknown command")
}

// The original tmuxinator setup sources aimux.tmux.conf. Recognize its
// existing shortcut too, so upgrading the binary needs no dotfile edits.
func applyLegacyAppearance(c *config.Config) {
	path, err := config.Path()
	if err != nil || os.Getenv("TMUX") == "" {
		return
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		return
	}
	on, _ := tmux.Output("show-options", "-gqv", "@aimux_legacy_appearance")
	if on == "" {
		binding, _ := tmux.Output("list-keys", "-T", "prefix", "n")
		if strings.Contains(binding, "@aimux_sidebar") && strings.Contains(binding, "@aimux_models_key") {
			on = "1"
		}
	}
	if on == "1" {
		c.General.Icons = "nerd"
		c.Theme.Unread = "#dc2626"
	}
}

func openWindow(sid, cwd string, reload bool) error {
	windows, err := tmux.Output("list-windows", "-t", sid, "-F", "#{window_id} #{@aimux_sidebar} #{window_name}")
	if err != nil {
		return err
	}
	conflict := false
	for _, line := range strings.Split(windows, "\n") {
		fields := strings.SplitN(line, " ", 3)
		if len(fields) != 3 {
			continue
		}
		if !tmux.PaneID.MatchString(fields[1]) {
			conflict = conflict || fields[2] == "aimux"
			continue
		}
		if reload {
			if err := session.ReloadSidebar(sid, fields[0], fields[1]); err != nil {
				return err
			}
		}
		return tmux.Run("select-window", "-t", sid+":"+fields[0])
	}
	if conflict {
		return errors.New("an unrelated window named aimux already exists")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if saved, _ := tmux.Output("show-options", "-qv", "-t", sid, "@aimux_return"); saved != "" {
		if dir, _ := tmux.Output("show-options", "-qv", "-t", sid, "@aimux_dir"); dir != "" {
			cwd = dir
		}
	}
	args := append([]string{"new-window", "-a", "-t", sid + ":^", "-n", "aimux", "-c", tmux.Dir(cwd)}, tmux.Environment()...)
	return tmux.Run(append(args, exe, "sidebar")...)
}
