package delegate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/provider"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type modelRequest struct {
	Provider string `json:"provider" jsonschema:"claude, codex, opencode, agy (Gemini) or grok"`
}

type modelOption struct {
	Model    string   `json:"model"`
	Name     string   `json:"name,omitempty"`
	Efforts  []string `json:"efforts,omitempty"`
	Included string   `json:"included_effort,omitempty"`
}

type modelList struct {
	Provider string        `json:"provider"`
	Models   []modelOption `json:"models"`
}

// Expand the picker's grouped agy variants into literal CLI arguments. Never
// put arbitrary CLI output or display labels into MCP tool descriptions.
func modelOptions(id string, options []provider.Option) []modelOption {
	var rows []modelOption
	for _, opt := range options {
		name := opt.Label
		if name == opt.ID {
			name = ""
		}
		if len(opt.Variants) == 0 {
			rows = append(rows, modelOption{Model: opt.ID, Name: name, Efforts: opt.Efforts(id)})
			continue
		}
		for _, level := range opt.Levels {
			if variant := opt.Variants[level]; variant != "" {
				rows = append(rows, modelOption{Model: variant, Name: name, Included: level})
			}
		}
	}
	return rows
}

func (c Caller) models(ctx context.Context, id string) []modelOption {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return modelOptions(id, provider.DiscoverModels(ctx, id, c.dir))
}

func shortIDs(rows []modelOption) string {
	var ids strings.Builder
	for _, row := range rows {
		if ids.Len() != 0 {
			ids.WriteString(", ")
		}
		if ids.Len()+len(row.Model) > 320 {
			ids.WriteString("…")
			break
		}
		ids.WriteString(row.Model)
	}
	return ids.String()
}

func (c Caller) modelTools(s *mcp.Server) string {
	mcp.AddTool(s, &mcp.Tool{Name: "agent_models", Description: "List local model IDs and optional efforts for provider claude, codex, opencode, agy (Gemini) or grok. Copy model exactly. If included_effort is set, omit effort. No worker is launched."}, func(ctx context.Context, _ *mcp.CallToolRequest, in modelRequest) (*mcp.CallToolResult, modelList, error) {
		if !slices.Contains(provider.Names, in.Provider) {
			return nil, modelList{}, errors.New("choose provider claude, codex, opencode, agy (Gemini) or grok")
		}
		if now, err := currentCaller(); err != nil || now != c {
			return nil, modelList{}, errors.New("original caller unavailable")
		}
		rows := c.models(ctx, in.Provider)
		if len(rows) == 0 {
			return nil, modelList{}, fmt.Errorf("no local %s models found. Check the CLI or omit model and effort for defaults", in.Provider)
		}
		return nil, modelList{Provider: in.Provider, Models: rows}, nil
	})
	hints := ` For Gemini call agent_models with {"provider":"agy"}. Use the exact model ID, including its effort suffix. Omit effort on launch or pass effort="" on retry for suffixed IDs. OpenCode uses model="provider/model". Only use listed efforts.`
	// Keep connection startup bounded. A later agent_models call and launch
	// validation always query the current catalog, even after a timeout here.
	if c.dir != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
		defer cancel()
		if ids := shortIDs(c.models(ctx, "agy")); ids != "" {
			hints += " Local agy IDs include " + ids + "."
		}
	}
	return hints
}

// Validate before allocating any checkout or changing a failed job. Look
// up each provider once per request, even when workers repeat.
func (c Caller) checkModels(ctx context.Context, workers []Worker) error {
	catalog := map[string][]modelOption{}
	for i, w := range workers {
		// With no explicit model the CLI selects the default. Worker.validate
		// has already checked provider-wide flag syntax and effort support.
		if w.Model == "" {
			continue
		}
		rows, ok := catalog[w.Provider]
		if !ok {
			rows = c.models(ctx, w.Provider)
			catalog[w.Provider] = rows
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := w.checkModel(rows); err != nil {
			if len(workers) > 1 {
				return fmt.Errorf("workers[%d] %w", i, err)
			}
			return err
		}
	}
	return nil
}

func (w Worker) checkModel(rows []modelOption) error {
	model, level := w.Model, w.Effort
	if w.Provider == "opencode" {
		if id, variant, ok := strings.Cut(model, "#"); ok {
			model, level = id, variant
		}
	}
	for _, row := range rows {
		if row.Model != model {
			continue
		}
		if level == "" || level == row.Included || slices.Contains(row.Efforts, level) {
			return nil
		}
		if row.Included != "" {
			return fmt.Errorf("agy model %q already includes %q. Clear effort instead of passing %q", model, row.Included, level)
		}
		if len(row.Efforts) == 0 {
			return fmt.Errorf("%s model %q lists no efforts. Omit effort %q", w.Provider, model, level)
		}
		return fmt.Errorf("%s model %q does not support effort %q. Choose %s or omit effort", w.Provider, model, level, strings.Join(row.Efforts, ", "))
	}
	// Other providers allow aliases and private models outside their picker
	// lists. agy supplies the exact launch IDs for each available variant.
	if w.Provider == "agy" {
		if len(rows) == 0 {
			return errors.New("could not verify agy models. Check agent_models or clear model and effort for CLI defaults")
		}
		return fmt.Errorf("unknown agy model %q. Copy an exact ID from agent_models such as %s. Omit effort for suffixed IDs", w.Model, shortIDs(rows))
	}
	return nil
}
