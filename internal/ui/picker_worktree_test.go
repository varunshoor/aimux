package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/testutil"

	"github.com/charmbracelet/x/ansi"
)

func TestNewAgentWorktreeNavigation(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	m := model{modal: true, rows: 20, cols: 66}
	m.Dir = t.TempDir()
	m.newPicker()
	check := func(on bool) {
		t.Helper()
		mark := " "
		if on {
			mark = m.symbols("✓")
		}
		if m.picker.isolated != on || !strings.Contains(ansi.Strip(m.View()), "["+mark+"] New Git worktree") {
			t.Fatalf("expected worktree=%t\n%s", on, m.View())
		}
	}
	check(false)
	m.pickerKey(" ", nil)
	check(true)
	discover := m.pickerKey("c", nil)
	m.Update(discover())
	check(true)
	m.pickerKey("down", nil)
	m.pickerKey("right", nil)
	if m.picker.effort == nil {
		t.Fatal("expected effort page")
	}
	check(true)
	m.pickerKey(" ", nil)
	check(false)
	m.pickerKey("left", nil)
	m.pickerKey(" ", nil)
	for _, key := range []string{"/", "i"} {
		m.pickerKey(key, nil)
		m.pickerKey(" ", []rune(" "))
		if m.picker.query != " " || !m.picker.isolated {
			t.Fatal("space should insert text while editing")
		}
		m.pickerKey("esc", nil)
	}
	m.pickerKey("left", nil)
	check(true)
	m.pickerKey("esc", nil)
	m.newPicker()
	check(false)
}

func TestNewAgentWorktreeUnavailable(t *testing.T) {
	cfg := config.Defaults()
	cfg.Worktrees.Enabled = false
	for _, m := range []*model{
		{appearance: appearance{&cfg}},
		{forkMenu: &forkMenu{}},
		{tasks: &taskPage{}},
		{swarm: &swarmPage{}},
	} {
		m.modal, m.rows, m.cols = true, 20, 66
		m.picker = &modelPicker{}
		m.pickerKey(" ", nil)
		if m.picker.isolated || strings.Contains(ansi.Strip(m.View()), "New Git worktree") {
			t.Fatal("unexpected worktree toggle")
		}
	}
}

func TestNewAgentWorktreeOutsideGit(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	m := model{modal: true, rows: 20, cols: 66}
	m.Dir = t.TempDir()
	m.newPicker()
	m.pickerKey(" ", nil)
	prepare := m.pickerKey("enter", nil)
	if !m.busy || prepare == nil {
		t.Fatal("expected worktree creation")
	}
	m.Update(prepare())
	if m.busy || m.picker == nil || !m.picker.isolated || !strings.Contains(m.picker.note, "Not a Git repository") {
		t.Fatal("expected a recoverable error in the picker")
	}
	m.pickerKey(" ", nil)
	if m.picker.isolated || m.picker.note != "" {
		t.Fatal("could not switch back to the project directory")
	}
}

func TestNewAgentWorktreeLaunchRollback(t *testing.T) {
	repo := testutil.Repo(t)
	m := model{modal: true, available: []string{"claude"}}
	m.Dir = filepath.Join(repo, "sub dir")
	m.newPicker()
	m.pickerKey(" ", nil)
	prepare := m.pickerKey("enter", nil)
	msg := prepare().(newAgentReady)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	if msg.agent.Provider != "claude" || msg.tree.Dir != filepath.Join(msg.tree.Root, "sub dir") {
		t.Fatal(msg)
	}
	// Fail the tmux refresh after creating the checkout.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	m.Update(msg)
	if m.busy || m.picker == nil || m.picker.note == "" {
		t.Fatal("missing launch error")
	}
	if _, err := os.Stat(msg.tree.Root); !os.IsNotExist(err) || testutil.Git(t, repo, "branch", "--list", msg.tree.Branch) != "" {
		t.Fatal("failed launch left a checkout or branch behind")
	}
}
