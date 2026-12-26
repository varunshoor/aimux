package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/provider"
)

func runUsage(args []string, w io.Writer) error {
	if len(args) > 0 && (args[0] == "import-t3" || args[0] == "import") {
		return runUsageImportT3(args[1:], w)
	}
	window := provider.Window7d
	windowSet := false
	providerFilter := ""
	asJSON := false
	allWindows := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "-h", "--help", "help":
			_, _ = fmt.Fprint(w, `Show local token usage timeline across providers (no network calls).

Usage:
  aimux usage [7d|30d|90d|180d|all] [--provider ID] [--all-windows] [--json]
  aimux usage import-t3 [--t3-dir PATH] [--json]

Options:
  --provider ID    Filter to one provider (claude, codex, opencode, agy)
  --all-windows    Render timelines for all five windows (7d, 30d, 90d, 180d, all-time)
  --t3-dir PATH    Custom T3 directory or userdata path for import-t3 (default ~/.t3/userdata)
  --json           Emit structured JSON output
`)
			return nil
		case "--json":
			asJSON = true
		case "--all-windows", "--all":
			allWindows = true
		case "--provider", "-p":
			if i+1 >= len(args) {
				return errors.New("--provider requires a provider ID")
			}
			i++
			providerFilter = strings.ToLower(strings.TrimSpace(args[i]))
		default:
			if strings.HasPrefix(arg, "--provider=") {
				providerFilter = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(arg, "--provider=")))
				continue
			}
			if strings.HasPrefix(arg, "-") {
				return fmt.Errorf("unknown usage flag %q", arg)
			}
			if windowSet {
				return fmt.Errorf("unexpected extra argument %q", arg)
			}
			parsed, err := provider.ParseUsageWindow(arg)
			if err != nil {
				return err
			}
			window = parsed
			windowSet = true
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	events, err := provider.CollectUsageEvents(ctx)
	if err != nil {
		return err
	}
	return writeUsageReport(w, events, window, providerFilter, allWindows, asJSON, time.Now())
}

func runUsageImportT3(args []string, w io.Writer) error {
	t3Dir := ""
	asJSON := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "-h", "--help", "help":
			_, _ = fmt.Fprint(w, `Import local T3 Code token usage caches into AIMux.

Usage:
  aimux usage import-t3 [--t3-dir PATH] [--json]
`)
			return nil
		case "--json":
			asJSON = true
		case "--t3-dir":
			if i+1 >= len(args) {
				return errors.New("--t3-dir requires a path")
			}
			i++
			t3Dir = args[i]
		default:
			if strings.HasPrefix(arg, "--t3-dir=") {
				t3Dir = strings.TrimPrefix(arg, "--t3-dir=")
				continue
			}
			return fmt.Errorf("unknown import-t3 argument %q", arg)
		}
	}
	res, err := provider.ImportT3Usage(t3Dir)
	if err != nil {
		return err
	}
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	_, _ = fmt.Fprintf(w, "Imported %d T3 usage events (%s tokens) from %s\n", res.Events, provider.FormatTokens(res.TotalTokens), res.SourceDir)
	if res.Since != "" {
		_, _ = fmt.Fprintf(w, "Range:  %s .. %s\n", res.Since, res.Until)
	}
	_, _ = fmt.Fprintf(w, "Stored: %s\n", res.StoredPath)
	keys := make([]string, 0, len(res.ByProvider))
	for k := range res.ByProvider {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		if res.ByProvider[a] != res.ByProvider[b] {
			if res.ByProvider[a] > res.ByProvider[b] {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	for _, k := range keys {
		_, _ = fmt.Fprintf(w, "  %-10s  %s\n", provider.DisplayName(k), provider.FormatTokens(res.ByProvider[k]))
	}
	return nil
}

func writeUsageReport(w io.Writer, events []provider.UsageEvent, window provider.UsageWindow, providerFilter string, allWindows, asJSON bool, now time.Time) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if allWindows {
			type bundle struct {
				GeneratedAt time.Time                `json:"generated_at"`
				Provider    string                   `json:"provider,omitempty"`
				Windows     []provider.UsageTimeline `json:"windows"`
			}
			out := bundle{GeneratedAt: now, Provider: providerFilter}
			for _, win := range provider.UsageWindows {
				out.Windows = append(out.Windows, provider.BuildUsageTimeline(events, win, now, providerFilter))
			}
			return enc.Encode(out)
		}
		return enc.Encode(provider.BuildUsageTimeline(events, window, now, providerFilter))
	}

	summaries := make([]provider.UsageTimeline, 0, len(provider.UsageWindows))
	for _, win := range provider.UsageWindows {
		summaries = append(summaries, provider.BuildUsageTimeline(events, win, now, providerFilter))
	}

	title := "AIMux Token Usage Timeline"
	if providerFilter != "" {
		title += " (" + provider.DisplayName(providerFilter) + ")"
	}
	_, _ = fmt.Fprintln(w, title)
	_, _ = fmt.Fprintln(w, strings.Repeat("─", len(title)))
	_, _ = fmt.Fprintf(w, "%-10s %10s %9s %11s %12s %s\n", "Window", "Total", "Sessions", "Active Days", "Avg/Active", "Peak Day")
	for _, tl := range summaries {
		peak := "-"
		if tl.PeakDay != "" {
			peak = fmt.Sprintf("%s (%s)", tl.PeakDay, provider.FormatTokens(tl.PeakTokens))
		}
		active := fmt.Sprintf("%d/%d", tl.ActiveDays, tl.TotalDays)
		if tl.TotalDays == 0 {
			active = "0/0"
		}
		_, _ = fmt.Fprintf(w, "%-10s %10s %9d %11s %12s %s\n",
			tl.RangeLabel,
			provider.FormatTokens(tl.Total),
			tl.Sessions,
			active,
			provider.FormatTokens(tl.AvgPerActive),
			peak,
		)
	}

	if allWindows {
		for _, tl := range summaries {
			_, _ = fmt.Fprintln(w)
			renderTextTimeline(w, tl)
		}
		return nil
	}

	for _, tl := range summaries {
		if tl.Range == window {
			_, _ = fmt.Fprintln(w)
			renderTextTimeline(w, tl)
			break
		}
	}
	return nil
}

func renderTextTimeline(w io.Writer, tl provider.UsageTimeline) {
	span := "no recorded usage"
	if tl.Since != "" {
		span = fmt.Sprintf("%s .. %s", tl.Since, tl.Until)
	}
	_, _ = fmt.Fprintf(w, "== %s (%s) ==\n", tl.RangeLabel, span)
	if tl.Total == 0 {
		_, _ = fmt.Fprintln(w, "No token usage recorded in this window.")
		return
	}
	_, _ = fmt.Fprintf(w, "Total: %s   In: %s   Out: %s   Cache read: %s   Cache write: %s\n",
		provider.FormatTokens(tl.Total),
		provider.FormatTokens(tl.Usage.In),
		provider.FormatTokens(tl.Usage.Out),
		provider.FormatTokens(tl.Usage.Read),
		provider.FormatTokens(tl.Usage.Write),
	)

	buckets := tl.Buckets(14)
	var maxTok int64
	for _, b := range buckets {
		if b.Total > maxTok {
			maxTok = b.Total
		}
	}
	const barWidth = 28
	_, _ = fmt.Fprintln(w, "\nTimeline:")
	for _, b := range buckets {
		barLen := 0
		if maxTok > 0 && b.Total > 0 {
			barLen = max(1, int((b.Total*barWidth+maxTok/2)/maxTok))
			if barLen > barWidth {
				barLen = barWidth
			}
		}
		bar := strings.Repeat("█", barLen) + strings.Repeat("░", barWidth-barLen)
		_, _ = fmt.Fprintf(w, "  %-13s  %s  %8s\n", b.Label, bar, provider.FormatTokens(b.Total))
	}

	if len(tl.Providers) > 0 {
		_, _ = fmt.Fprintln(w, "\nBy Provider:")
		for _, p := range tl.Providers {
			pct := 0.0
			if tl.Total > 0 {
				pct = float64(p.Total) * 100 / float64(tl.Total)
			}
			_, _ = fmt.Fprintf(w, "  %-10s  %8s  (%5.1f%%)  %3d sessions\n",
				provider.DisplayName(p.Provider),
				provider.FormatTokens(p.Total),
				pct,
				p.Sessions,
			)
		}
	}

	if len(tl.TopModels) > 0 {
		_, _ = fmt.Fprintln(w, "\nTop Models:")
		limit := min(5, len(tl.TopModels))
		for _, m := range tl.TopModels[:limit] {
			_, _ = fmt.Fprintf(w, "  %-10s  %-32s  %8s\n",
				provider.DisplayName(m.Provider),
				m.Model,
				provider.FormatTokens(m.Total),
			)
		}
	}
}
