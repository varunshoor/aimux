package worktree

import (
	"testing"

	"github.com/varunshoor/aimux/internal/provider"
)

func TestMissingGitDoesNotShare(t *testing.T) {
	if _, err := Fork(t.TempDir(), "claude", provider.Choice{}); err == nil {
		t.Fatal("must require explicit shared directory")
	}
}
