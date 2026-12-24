package ui

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/varunshoor/aimux/internal/tmux"

	"github.com/charmbracelet/x/term"
)

var unsafeSessionChars = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

// Keep session names readable in the tmux picker. Only the full directory
// fingerprint stored on the session identifies a project across launches.
func projectIdentity(dir string) (name, id string) {
	id = fmt.Sprintf("%x", sha256.Sum256([]byte(dir)))
	label := strings.Trim(unsafeSessionChars.ReplaceAllString(filepath.Base(dir), "-"), "-")
	if label == "" {
		label = "project"
	}
	return "aimux-" + label[:min(32, len(label))] + "-" + id[:10], id
}

func projectSession(rows, name, id string) (string, error) {
	collision := false
	for line := range strings.SplitSeq(rows, "\n") {
		fields := strings.SplitN(line, " ", 3)
		if len(fields) != 3 || !tmux.SessionID.MatchString(fields[0]) {
			continue
		}
		if fields[1] == id {
			return fields[0], nil
		}
		if fields[2] == name {
			collision = true
		}
	}
	if collision {
		return "", fmt.Errorf("tmux session %q already exists and does not belong to this project", name)
	}
	return "", nil
}

// launchProject runs only for interactive public launch commands outside tmux.
// Exec the foreground client so terminal resize, signals and detach work as
// they do when tmux is launched directly.
func launchProject(reload bool) error {
	bin, err := exec.LookPath("tmux")
	if err != nil {
		return fmt.Errorf("install tmux and make it available on PATH to run AIMux: %w", err)
	}
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		return errors.New("run aimux in an interactive terminal to start or attach to tmux")
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	name, id := projectIdentity(dir)
	// A missing server is normal on first launch. A plain new-session will
	// refuse an occupied name even if another client wins the creation race.
	rows, _ := tmux.Output("-N", "list-sessions", "-F", "#{session_id} #{@aimux_project} #{session_name}")
	sid, err := projectSession(rows, name, id)
	if err != nil {
		return err
	}
	if sid != "" {
		if err = openWindow(sid, dir, reload); err != nil {
			return err
		}
		return syscall.Exec(bin, []string{"tmux", "attach-session", "-t", sid}, os.Environ())
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := []string{"tmux", "new-session", "-s", name, "-n", "aimux", "-c", tmux.Dir(dir)}
	args = append(args, tmux.Environment()...)
	args = append(args, exe, "sidebar", ";", "set-option", "-t", "="+name+":", "@aimux_project", id)
	return syscall.Exec(bin, args, os.Environ())
}

func standaloneSession(sid string) bool {
	id, err := tmux.Output("show-options", "-qv", "-t", sid, "@aimux_project")
	return err == nil && len(id) == sha256.Size*2
}

func detachProject(sid string) error {
	// Pane input does not identify which attached client pressed Ctrl+C.
	clients, err := tmux.Output("list-clients", "-t", sid, "-F", "#{client_name}")
	if err != nil {
		return err
	}
	if clients == "" || strings.Contains(clients, "\n") {
		return errors.New("multiple clients connected. Use tmux detach")
	}
	return tmux.Run("detach-client", "-t", clients)
}
