package session

import (
	"errors"
	"os"
	"strings"

	"github.com/varunshoor/aimux/internal/tmux"
)

// KeepSession ensures the project survives closing its last window.
func (d *Desk) KeepSession() error {
	count, err := tmux.Output("display-message", "-p", "-t", d.Sidebar, "#{session_windows}")
	if err != nil {
		return err
	}
	if count == "1" {
		// Retain the owning session even if AIMux was its only window.
		if err := tmux.Run("new-window", "-d", "-t", d.Session+":", "-c", tmux.Dir(d.Dir), "-n", "console"); err != nil {
			return err
		}
	}
	return nil
}

// Park moves the visible agent into the shared parking session without stopping
// it.
// Ctrl+C parks the agents without terminating their processes.
func (d *Desk) Park() error {
	if err := d.KeepSession(); err != nil {
		return err
	}
	if d.Active == "" {
		return nil
	}
	id, err := tmux.PoolID()
	if err != nil {
		return err
	}
	if id == "" {
		// The temporary window expires by itself after break-pane succeeds.
		id, err = tmux.Output("new-session", "-dP", "-F", "#{session_id}", "-s", tmux.Pool, "-n", "init", "/bin/sleep", "2")
		if err != nil {
			return err
		}
		if err = tmux.Run("set-option", "-t", id, "@aimux_pool", "1"); err != nil {
			return err
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return tmux.Run("set-option", "-t", d.Session, "@aimux_return", d.Active,
		";", "set-option", "-t", d.Session, "@aimux_exe", exe,
		";", "set-option", "-t", d.Session, "@aimux_dir", tmux.Literal(d.Dir), ";", "break-pane", "-d", "-s", d.Active, "-t", id+":", "-n", "parked",
		";", "set-option", "-t", d.Session, "@aimux_watch", d.Sidebar,
		";", "run-shell", "-b", "-t", d.Sidebar, "exec /usr/bin/env #{?@aimux_config_home,XDG_CONFIG_HOME=#{q:@aimux_config_home},} #{?@aimux_data_home,XDG_DATA_HOME=#{q:@aimux_data_home},} PATH=#{q:@aimux_path} #{q:@aimux_exe} watch #{q:session_id} #{q:pane_id}")
}

// ReloadSidebar replaces the verified sidebar process, preserving its agents.
// Reload is explicitly requested by the user. Verify both the window metadata
// and the current process before replacing only AIMux's own sidebar.
func ReloadSidebar(session, window, pane string) error {
	details, err := tmux.Output("display-message", "-p", "-t", pane, "#{session_id} #{window_id} #{pane_id} #{@pane_name} #{pane_current_command} #{pane_current_path}")
	if err != nil {
		return err
	}
	prefix := session + " " + window + " " + pane + " aimux aimux "
	dir, ok := strings.CutPrefix(details, prefix)
	if !ok || dir == "" {
		return errors.New("cannot verify sidebar process and directory")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := append([]string{"respawn-pane", "-k", "-t", pane, "-c", tmux.Dir(dir)}, tmux.Environment()...)
	return tmux.Run(append(args, exe, "sidebar")...)
}
