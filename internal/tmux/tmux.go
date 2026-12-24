// Package tmux runs commands against the tmux server inherited from the caller.
package tmux

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// Pool names the shared session for parked panes.
const Pool = "_aimux"

// PoolID returns the managed parking session ID or an empty string if absent.
func PoolID() (string, error) {
	rows, err := Output("list-sessions", "-F", "#{session_id} #{session_name} #{@aimux_pool}")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(rows, "\n") {
		id, rest, _ := strings.Cut(line, " ")
		name, marker, _ := strings.Cut(rest, " ")
		if name != Pool {
			continue
		}
		if marker != "1" {
			return "", errors.New("_aimux name is taken")
		}
		return id, nil
	}
	return "", nil
}

// Output runs tmux and removes the trailing newline from its output.
func Output(args ...string) (string, error) {
	out, err := exec.Command("tmux", args...).CombinedOutput()
	s := strings.TrimSuffix(string(out), "\n")
	if err != nil {
		if s == "" {
			s = err.Error()
		}
		return "", fmt.Errorf("%s: %s", args[0], s)
	}
	return s, nil
}

// Run executes a tmux command when only success or failure matters.
func Run(args ...string) error {
	_, err := Output(args...)
	return err
}

// PaneID matches an exact tmux pane identifier.
var PaneID = regexp.MustCompile(`^%[0-9]+$`)

// SessionID matches an exact tmux session identifier.
var SessionID = regexp.MustCompile(`^\$[0-9]+$`)

// Literal protects an argument from tmux's command separator, which applies
// to a trailing semicolon even when arguments bypass the shell.
func Literal(arg string) string {
	if rest, ok := strings.CutSuffix(arg, ";"); ok {
		return rest + `\;`
	}
	return arg
}

// Dir prepares a path for -c, which tmux expands as a format string.
func Dir(path string) string {
	return Literal(strings.ReplaceAll(path, "#", "##"))
}

// Environment passes the caller's lookup paths to a new pane. The server
// environment can predate the shell that started AIMux. Skip empty values:
// some programs treat an empty XDG path as the working directory.
func Environment() []string {
	var args []string
	for _, key := range []string{"PATH", "XDG_CONFIG_HOME", "XDG_DATA_HOME"} {
		if value := os.Getenv(key); value != "" {
			args = append(args, "-e", Literal(key+"="+value))
		}
	}
	return args
}
