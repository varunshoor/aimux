package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/tmux"
	"github.com/varunshoor/aimux/internal/worktree"
)

// session_id in this hook can refer to a surviving project. hook_session is
// the immutable ID of the session tmux actually destroyed.
const closeCommand = "run-shell -b 'exec #{q:@aimux_cleanup_exe} session-closed #{q:hook_session} #{q:socket_path} #{pid}'"

// InstallCleanup registers one session-close hook without replacing other
// plugins' hooks.
func InstallCleanup() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	hooks, err := tmux.Output("show-hooks", "-g", "session-closed")
	if err != nil {
		return err
	}
	args := []string{"set-option", "-g", "@aimux_cleanup_exe", exe}
	// Keep other plugins' hooks. Concurrent sidebar launches choose the same
	// free slot, and subsequent launches only update the executable path.
	if !strings.Contains(hooks, "#{q:@aimux_cleanup_exe}") {
		for i := 17021; ; i++ {
			slot := fmt.Sprintf("session-closed[%d]", i)
			if !strings.Contains(hooks, slot) {
				args = append(args, ";", "set-hook", "-g", slot, closeCommand)
				break
			}
		}
	}
	return tmux.Run(args...)
}

// A respawned tmux server can reuse pane and session numbers. Check its
// identity and require the old session to be absent even on a manual call.
func cleanupPool(rows, owner, pid string) string {
	var id string
	for row := range strings.SplitSeq(rows, "\n") {
		f := strings.SplitN(row, "\t", 4)
		if len(f) != 4 || f[0] != pid || !tmux.SessionID.MatchString(f[1]) || f[1] == owner {
			return ""
		}
		if f[2] == "1" && f[3] == tmux.Pool {
			id = f[1]
		}
	}
	return id
}

// CleanupSession removes parked panes belonging to the closed session on the
// expected server.
func CleanupSession(owner, socket, pid string) error {
	n, err := strconv.ParseUint(pid, 10, 64)
	if !tmux.SessionID.MatchString(owner) || !filepath.IsAbs(socket) || err != nil || n == 0 {
		return errors.New("invalid session close event")
	}
	sessions, err := tmux.Output("-S", socket, "list-sessions", "-F", "#{pid}\t#{session_id}\t#{@aimux_pool}\t#{session_name}")
	if err != nil {
		return err
	}
	parked := cleanupPool(sessions, owner, pid)
	if parked == "" {
		// A last visible worker may have exited with the window, leaving
		// no parking session. Never sweep a live or reused session ID.
		for row := range strings.SplitSeq(sessions, "\n") {
			f := strings.SplitN(row, "\t", 4)
			if len(f) != 4 || f[0] != pid || f[1] == owner || !tmux.SessionID.MatchString(f[1]) {
				return nil
			}
		}
		return worktree.SessionClosed(owner, socket, pid)
	}
	rows, err := tmux.Output("-S", socket, "list-panes", "-s", "-t", parked, "-f", "#{==:#{@aimux_owner},"+owner+"}", "-F", "#{pane_id} #{@aimux_provider}")
	if err != nil {
		return err
	}
	var problems []error
	for row := range strings.SplitSeq(rows, "\n") {
		pane, providerID, _ := strings.Cut(row, " ")
		if !tmux.PaneID.MatchString(pane) || !provider.ValidPaneProvider(providerID) {
			continue
		}
		// Recheck every target on the server immediately before closing it. Skip
		// panes moved elsewhere or in windows linked to another session.
		condition := "#{==:#{window_linked},0}"
		for _, v := range [][2]string{{"pid", pid}, {"session_id", parked}, {"session_name", tmux.Pool}, {"@aimux_pool", "1"}, {"@aimux_owner", owner}, {"@aimux_provider", providerID}} {
			condition = "#{&&:#{==:#{" + v[0] + "}," + v[1] + "}," + condition + "}"
		}
		if err := tmux.Run("-S", socket, "if-shell", "-F", "-t", pane, condition, "kill-pane -t "+pane); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(append(problems, worktree.SessionClosed(owner, socket, pid))...)
}
