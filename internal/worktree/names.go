package worktree

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/varunshoor/aimux/internal/provider"
)

var namePart = regexp.MustCompile(`[a-z0-9]+(?:\.[a-z0-9]+)*`)

// Use the model actually selected for this launch. A provider default
// may change independently of AIMux, so never guess what it resolves to.
func forkStem(providerID string, choice provider.Choice) string {
	slug := func(s string) string {
		parts := namePart.FindAllString(strings.ToLower(s), -1)
		return strings.Join(parts, "-")
	}
	name := slug(filepath.Base(choice.ID))
	if name == "" {
		name = slug(providerID)
	}
	if name == "" {
		name = "agent"
	}
	level := slug(choice.Effort)
	if level == "" {
		level = "default"
	}
	// Some providers embed the effort in their model ID.
	name = strings.TrimSuffix(name, "-"+level)
	return strings.TrimRight(name[:min(48, len(name))], ".-") + "-" + level
}

// The directory is the exclusive reservation across independent sidebars
// and workers. Archived forks still own their IDs, even with no checkout.
func reserveFork(base, repo, stem string) (string, error) {
	refs, err := GitText(repo, "for-each-ref", "--format=%(refname)", "refs/heads/aimux/", "refs/aimux/")
	if err != nil {
		return "", err
	}
	used := map[string]bool{}
	for ref := range strings.SplitSeq(refs, "\n") {
		ref = strings.TrimPrefix(ref, "refs/heads/aimux/")
		ref = strings.TrimPrefix(ref, "refs/aimux/")
		id, _, _ := strings.Cut(ref, "/")
		used[id] = true
	}
	for serial := 1; ; serial++ {
		id := fmt.Sprintf("%s-%d", stem, serial)
		if !ManagedName.MatchString(id) {
			return "", errors.New("invalid fork name")
		}
		if used[id] {
			continue
		}
		r := Record{Root: filepath.Join(base, id)}
		taken := false
		for _, path := range []string{r.path(), r.Backup()} {
			if _, err := os.Lstat(path); err == nil {
				taken = true
				break
			} else if !os.IsNotExist(err) {
				return "", err
			}
		}
		if taken {
			continue
		}
		if err := os.Mkdir(r.Root, 0700); os.IsExist(err) {
			continue
		} else if err != nil {
			return "", err
		}
		return r.Root, nil
	}
}
