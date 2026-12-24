package provider

import (
	"slices"
	"testing"
)

func TestEffortFlags(t *testing.T) {
	for _, tc := range []struct {
		provider, id, level string
		want                []string
	}{
		{"claude", "opus", "xhigh", []string{"--model", "opus", "--effort", "xhigh", "message"}},
		{"codex", "gpt-test", "ultra", []string{"--model", "gpt-test", "-c", `model_reasoning_effort="ultra"`, "message"}},
		{"opencode", "vendor/test", "medium", []string{"mini", "--model", "vendor/test#medium", "message"}},
		{"agy", "neon-high", "high", []string{"--model", "neon-high", "message"}},
		{"agy", "", "high", []string{"--effort", "high", "message"}},
	} {
		got, err := (Choice{tc.id, tc.level}).Flags(tc.provider, []string{"message"})
		if err != nil || !slices.Equal(got, tc.want) {
			t.Fatal(tc, got, err)
		}
	}
	if _, err := (Choice{"gpt-test", "--flag"}).Flags("codex", nil); err == nil {
		t.Fatal("invalid effort")
	}
}

func TestCodexNativeForkWithEffort(t *testing.T) {
	flags, err := (Choice{"gpt-test", "high"}).Flags("codex", []string{"fork", "abc", "--cd", "/tmp/tree"})
	want := []string{"fork", "--model", "gpt-test", "-c", "model_reasoning_effort=\"high\"", "abc", "--cd", "/tmp/tree"}
	if err != nil || !slices.Equal(flags, want) {
		t.Fatal(flags, err)
	}
}

func TestPerModelEffort(t *testing.T) {
	rows := Catalog("codex", []byte(`{"models":[{"slug":"demo","supported_reasoning_levels":[{"effort":"low"},{"effort":"persistent"}]},{"slug":"none","supported_reasoning_levels":[]}]}`))
	if len(rows) != 2 || !slices.Equal(rows[0].Efforts("codex"), []string{"low", "persistent"}) || len(rows[1].Efforts("codex")) != 0 {
		t.Fatal(rows)
	}
	open := openCodeCatalog([]byte(`{"data":[{"providerID":"vendor","id":"test","variants":[{"id":"low"},{"id":"high"}]},{"providerID":"other","id":"test","enabled":false}]}`))
	if len(open) != 1 || open[0].ID != "vendor/test" || !slices.Equal(open[0].Levels, []string{"low", "high"}) {
		t.Fatal(open)
	}
	agy := groupAgy(Catalog("agy", []byte("neon-high\tNeon (High)\nneon-low\tNeon (Low)")))
	if len(agy) != 1 || agy[0].Label != "Neon" || !slices.Equal(agy[0].Levels, []string{"low", "high"}) {
		t.Fatal(agy)
	}
}
