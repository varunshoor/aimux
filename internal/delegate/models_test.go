package delegate

import (
	"slices"
	"strings"
	"testing"

	"github.com/varunshoor/aimux/internal/provider"
)

func TestAgyModelArguments(t *testing.T) {
	options := []provider.Option{
		{ID: "sample-high", Label: "Gemini Sample", Levels: []string{"low", "high"},
			Variants: map[string]string{"high": "sample-high", "low": "sample-low"}},
		{ID: "plain", Label: "Another model"},
	}
	rows := modelOptions("agy", options)
	if len(rows) != 3 || rows[0].Model != "sample-low" || rows[0].Included != "low" ||
		rows[1].Model != "sample-high" || rows[1].Included != "high" ||
		rows[1].Name != "Gemini Sample" || len(rows[1].Efforts) != 0 ||
		!slices.Contains(rows[2].Efforts, "high") {
		t.Fatal(rows)
	}
	if got := shortIDs(rows); got != "sample-low, sample-high, plain" {
		t.Fatal(got)
	}
	for _, tc := range []struct {
		model, effort, problem string
	}{
		{"sample-low", "", ""},
		{"sample-high", "high", ""},
		{"plain", "high", ""},
		{"sample-high", "low", "already includes"},
		{"sample", "high", "sample-high"},
		{"sample-max", "", "unknown agy model"},
		{"Gemini Sample", "", "invalid"},
		{"sample-high", "x-high", "effort"},
	} {
		spec := Worker{Provider: "agy", Model: tc.model, Effort: tc.effort}
		err := spec.validate()
		if err == nil {
			err = spec.checkModel(rows)
		}
		if tc.problem == "" && err != nil || tc.problem != "" && (err == nil || !strings.Contains(err.Error(), tc.problem)) {
			t.Errorf("%+v got %v, want %q", spec, err, tc.problem)
		}
	}
	if err := (Worker{Provider: "agy", Model: "unverified"}).checkModel(nil); err == nil {
		t.Error("accepted unverified agy ID")
	}
}

func TestPerModelEfforts(t *testing.T) {
	for _, tc := range []struct {
		provider, model, level string
		valid                  bool
	}{
		{"codex", "example", "high", true},
		{"codex", "example", "xhigh", false},
		{"codex", "no-effort", "high", false},
		{"codex", "private", "high", true},
		{"opencode", "vendor/example", "high", true},
		{"opencode", "vendor/example#high", "", true},
		{"opencode", "vendor/example#low", "", false},
		{"opencode", "vendor/example#high", "high", false},
	} {
		rows := []modelOption{{Model: "example", Efforts: []string{"high"}}, {Model: "vendor/example", Efforts: []string{"high"}}, {Model: "no-effort"}}
		spec := Worker{Provider: tc.provider, Model: tc.model, Effort: tc.level}
		if valid := spec.validate() == nil && spec.checkModel(rows) == nil; valid != tc.valid {
			t.Errorf("%+v got valid=%v", spec, valid)
		}
	}
}

func TestRetrySettings(t *testing.T) {
	old := job{Provider: "agy", Model: "example-low", Effort: "low"}
	model, level, clear := "example-high", "high", ""
	for _, tc := range []struct {
		request retryRequest
		want    provider.Choice
	}{
		{retryRequest{}, provider.Choice{ID: old.Model, Effort: old.Effort}},
		{retryRequest{Model: &model, Effort: &level}, provider.Choice{ID: model, Effort: level}},
		{retryRequest{Model: &model, Effort: &clear}, provider.Choice{ID: model}},
		{retryRequest{Model: &clear, Effort: &clear}, provider.Choice{}},
	} {
		got, err := tc.request.choice(old)
		if err != nil || got != tc.want {
			t.Errorf("got %+v, %v, want %+v", got, err, tc.want)
		}
	}
}
