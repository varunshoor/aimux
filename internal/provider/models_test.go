package provider

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestModelFlags(t *testing.T) {
	for _, tc := range []struct {
		cli, id    string
		args, want []string
	}{
		{"claude", "opus", []string{"--resume", "abc", "--fork-session"}, []string{"--model", "opus", "--resume", "abc", "--fork-session"}},
		{"codex", "example", []string{"fork", "abc", "--cd", "/tree"}, []string{"fork", "--model", "example", "abc", "--cd", "/tree"}},
		{"opencode", "vendor/one", []string{"--prompt", "hi"}, []string{"mini", "--model", "vendor/one", "--prompt", "hi"}},
		{"opencode", "", []string{"--prompt", "hi"}, []string{"--prompt", "hi"}},
		{"agy", "example", []string{"--prompt-interactive", "hi"}, []string{"--model", "example", "--prompt-interactive", "hi"}},
	} {
		got, err := ModelFlags(tc.cli, tc.id, tc.args)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Fatal(tc, got, err)
		}
	}
	for _, id := range []string{"--auto", "foo;run", "ok\nbad", "bad model"} {
		if _, err := ModelFlags("codex", id, nil); err == nil {
			t.Fatal(id)
		}
	}
}

func TestCatalog(t *testing.T) {
	data := []byte(`{"models":[{"slug":"show","visibility":"list"},{"slug":"hide","visibility":"hide"},{"slug":"show"}]}`)
	if rows := Catalog("codex", data); len(rows) != 1 || rows[0].ID != "show" {
		t.Fatal(rows)
	}
	if rows := Catalog("agy", []byte("sample-high\tSample (High)\n")); len(rows) != 1 || rows[0].Label != "Sample (High)" {
		t.Fatal(rows)
	}
	if rows := Catalog("opencode", []byte("Loading...\nprovider/first\nprovider/first\nprovider/second\n")); len(rows) != 2 {
		t.Fatal(rows)
	}
}

func TestPreferenceScope(t *testing.T) {
	data, a, b := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	if err := RememberModel(a, "claude", Choice{ID: "opus"}); err != nil {
		t.Fatal(err)
	}
	if err := RememberModel(a, "codex", Choice{ID: "example"}); err != nil {
		t.Fatal(err)
	}
	prefs, last := LoadPreferences(a)
	if last != "codex" || prefs["codex"].ID != "example" || prefs["claude"].ID != "opus" {
		t.Fatal(last, prefs)
	}
	if other, _ := LoadPreferences(b); len(other) > 0 {
		t.Fatal(other)
	}
	if err := RememberModel(a, "claude", Choice{ID: ""}); err != nil {
		t.Fatal(err)
	}
	if prefs, last = LoadPreferences(a); prefs["claude"].ID != "" || last != "claude" {
		t.Fatal(prefs, last)
	}
	if err := os.WriteFile(filepath.Join(PrefDir(a), "codex.json"), []byte(`{"ID":"--bad"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if prefs, _ = LoadPreferences(a); prefs["codex"].ID != "" {
		t.Fatal(prefs)
	}
}
