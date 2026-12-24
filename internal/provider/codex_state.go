package provider

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/varunshoor/aimux/internal/store"
)

// codexState returns the newest Codex index. Compare schema versions as
// numbers so state_10 follows state_9.
func codexState() string {
	files, _ := filepath.Glob(filepath.Join(store.Home("CODEX_HOME", ".codex"), "state_*.sqlite"))
	newest, version := "", -1
	for _, path := range files {
		name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "state_"), ".sqlite")
		if n, err := strconv.Atoi(name); err == nil && n > version {
			newest, version = path, n
		}
	}
	return newest
}
