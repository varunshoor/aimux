package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/varunshoor/aimux/internal/store"
)

// UsageWindow identifies a supported token usage timeline range.
type UsageWindow string

const (
	Window7d   UsageWindow = "7d"
	Window30d  UsageWindow = "30d"
	Window90d  UsageWindow = "90d"
	Window180d UsageWindow = "180d"
	WindowAll  UsageWindow = "all"
)

// UsageWindows lists all supported timeline windows in display order.
var UsageWindows = []UsageWindow{Window7d, Window30d, Window90d, Window180d, WindowAll}

// Label returns the human-readable label for a timeline window.
func (w UsageWindow) Label() string {
	if w == WindowAll {
		return "all-time"
	}
	return string(w)
}

// Days returns the number of calendar days covered by a fixed window, or 0 for all-time.
func (w UsageWindow) Days() int {
	switch w {
	case Window7d:
		return 7
	case Window30d:
		return 30
	case Window90d:
		return 90
	case Window180d:
		return 180
	default:
		return 0
	}
}

// ParseUsageWindow parses user-supplied range names such as 7d, 30d, 90d, 180d, all, or all-time.
func ParseUsageWindow(raw string) (UsageWindow, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "7d", "7":
		return Window7d, nil
	case "30d", "30":
		return Window30d, nil
	case "90d", "90":
		return Window90d, nil
	case "180d", "180":
		return Window180d, nil
	case "all", "all-time", "alltime":
		return WindowAll, nil
	default:
		return "", fmt.Errorf("unknown usage window %q (expected 7d, 30d, 90d, 180d, or all-time)", raw)
	}
}

// UsageEvent records one timestamped token usage entry from a local provider log.
type UsageEvent struct {
	Timestamp time.Time
	Provider  string
	Model     string
	SessionID string
	Usage     TokenUsage
	Total     int64
}

// DayUsage summarizes token usage for a single local calendar day (YYYY-MM-DD).
type DayUsage struct {
	Date       string           `json:"date"`
	Total      int64            `json:"total"`
	Usage      TokenUsage       `json:"usage"`
	ByProvider map[string]int64 `json:"by_provider,omitempty"`
	Sessions   int              `json:"sessions"`
}

// ProviderSummary aggregates token usage for one provider across a timeline window.
type ProviderSummary struct {
	Provider string     `json:"provider"`
	Total    int64      `json:"total"`
	Usage    TokenUsage `json:"usage"`
	Sessions int        `json:"sessions"`
}

// ModelUsage summarizes token usage for one provider/model pair.
type ModelUsage struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Total    int64  `json:"total"`
}

// TimelineBucket represents a single chart bar spanning one or more calendar days.
type TimelineBucket struct {
	Label      string           `json:"label"`
	StartDate  string           `json:"start_date"`
	EndDate    string           `json:"end_date"`
	Days       int              `json:"days"`
	Total      int64            `json:"total"`
	Usage      TokenUsage       `json:"usage"`
	ByProvider map[string]int64 `json:"by_provider,omitempty"`
}

// UsageTimeline aggregates local token usage over a requested time window.
type UsageTimeline struct {
	Range        UsageWindow       `json:"range"`
	RangeLabel   string            `json:"range_label"`
	Provider     string            `json:"provider,omitempty"`
	GeneratedAt  time.Time         `json:"generated_at"`
	Since        string            `json:"since,omitempty"`
	Until        string            `json:"until"`
	Total        int64             `json:"total"`
	Usage        TokenUsage        `json:"usage"`
	Sessions     int               `json:"sessions"`
	ActiveDays   int               `json:"active_days"`
	TotalDays    int               `json:"total_days"`
	AvgPerActive int64             `json:"avg_per_active_day"`
	PeakDay      string            `json:"peak_day,omitempty"`
	PeakTokens   int64             `json:"peak_tokens"`
	Daily        []DayUsage        `json:"daily"`
	Providers    []ProviderSummary `json:"providers"`
	TopModels    []ModelUsage      `json:"top_models,omitempty"`
}

func tokenSum(u TokenUsage) int64 {
	return u.In + u.Out + u.Read + u.Write
}

func addTokenUsage(dst *TokenUsage, src TokenUsage) {
	dst.In += src.In
	dst.Out += src.Out
	dst.Read += src.Read
	dst.Write += src.Write
}

// FormatTokens formats a token count compactly for display (e.g. 1.2B, 42.5M, 18.3K, 850).
func FormatTokens(n int64) string {
	neg := ""
	if n < 0 {
		neg = "-"
		n = -n
	}
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%s%.2fB", neg, float64(n)/1e9)
	case n >= 100_000_000:
		return fmt.Sprintf("%s%.1fM", neg, float64(n)/1e6)
	case n >= 1_000_000:
		return fmt.Sprintf("%s%.2fM", neg, float64(n)/1e6)
	case n >= 100_000:
		return fmt.Sprintf("%s%.1fK", neg, float64(n)/1e3)
	case n >= 1_000:
		return fmt.Sprintf("%s%.1fK", neg, float64(n)/1e3)
	default:
		return fmt.Sprintf("%s%d", neg, n)
	}
}

// CollectUsageEvents scans local provider logs and databases for timestamped
// token usage across Claude, Codex, OpenCode, and agy (plus any imported T3
// usage archive) without making network calls.
func CollectUsageEvents(ctx context.Context) ([]UsageEvent, error) {
	scanners := []func(context.Context) []UsageEvent{
		scanClaudeUsage,
		scanCodexUsage,
		scanOpenCodeUsage,
		scanAgyUsage,
	}
	results := make([][]UsageEvent, len(scanners))
	var wg sync.WaitGroup
	for i, fn := range scanners {
		wg.Add(1)
		go func(idx int, scan func(context.Context) []UsageEvent) {
			defer wg.Done()
			results[idx] = scan(ctx)
		}(i, fn)
	}
	var imported []UsageEvent
	wg.Add(1)
	go func() {
		defer wg.Done()
		imported = loadImportedT3Usage()
	}()
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	events := mergeLiveAndImportedUsage(results, imported)
	slices.SortFunc(events, func(a, b UsageEvent) int {
		if a.Timestamp.Before(b.Timestamp) {
			return -1
		}
		if a.Timestamp.After(b.Timestamp) {
			return 1
		}
		if a.Provider != b.Provider {
			return strings.Compare(a.Provider, b.Provider)
		}
		return strings.Compare(a.SessionID, b.SessionID)
	})
	return events, nil
}

// mergeLiveAndImportedUsage combines live provider scans with any persisted T3
// import without double-counting sessions present in both. When a Codex thread
// only has a summary-only SQLite fallback on disk (e.g. compressed .jsonl.zst),
// T3's per-turn events supersede the summary-only row for higher fidelity.
func mergeLiveAndImportedUsage(liveBatches [][]UsageEvent, imported []UsageEvent) []UsageEvent {
	totalLen := len(imported)
	for _, batch := range liveBatches {
		totalLen += len(batch)
	}
	if len(imported) == 0 {
		events := make([]UsageEvent, 0, totalLen)
		for _, batch := range liveBatches {
			events = append(events, batch...)
		}
		return events
	}

	// Track live sessions that have detailed per-turn usage (Usage breakdown > 0)
	// vs summary-only fallback sessions (Usage breakdown == 0).
	liveDetailed := map[string]bool{}
	importedSessions := map[string]bool{}
	for _, ev := range imported {
		if ev.SessionID != "" {
			importedSessions[ev.Provider+":"+ev.SessionID] = true
		}
	}
	events := make([]UsageEvent, 0, totalLen)
	for _, batch := range liveBatches {
		for _, ev := range batch {
			key := ev.Provider + ":" + ev.SessionID
			hasBreakdown := tokenSum(ev.Usage) > 0
			if !hasBreakdown && ev.SessionID != "" && importedSessions[key] {
				// Prefer richer per-turn T3 events over summary-only fallback.
				continue
			}
			if ev.SessionID != "" {
				liveDetailed[key] = true
			}
			events = append(events, ev)
		}
	}
	for _, ev := range imported {
		if ev.SessionID != "" && liveDetailed[ev.Provider+":"+ev.SessionID] {
			continue
		}
		events = append(events, ev)
	}
	return events
}

// BuildUsageTimeline aggregates collected events into a timeline for the requested
// window and optional provider filter.
func BuildUsageTimeline(events []UsageEvent, window UsageWindow, now time.Time, providerFilter string) UsageTimeline {
	if now.IsZero() {
		now = time.Now()
	}
	loc := now.Location()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	filter := strings.ToLower(strings.TrimSpace(providerFilter))

	t := UsageTimeline{
		Range:       window,
		RangeLabel:  window.Label(),
		Provider:    filter,
		GeneratedAt: now,
		Until:       today.Format("2006-01-02"),
	}

	var startDay time.Time
	hasStart := false
	if days := window.Days(); days > 0 {
		startDay = today.AddDate(0, 0, -(days - 1))
		hasStart = true
	}

	// Filter events by provider and window start.
	type dayAccum struct {
		total      int64
		usage      TokenUsage
		byProvider map[string]int64
		sessions   map[string]struct{}
	}
	daysMap := map[string]*dayAccum{}
	type provAccum struct {
		total    int64
		usage    TokenUsage
		sessions map[string]struct{}
	}
	provMap := map[string]*provAccum{}
	modelMap := map[string]ModelUsage{}
	allSessions := map[string]struct{}{}

	var earliestDay time.Time
	for _, ev := range events {
		if filter != "" && ev.Provider != filter {
			continue
		}
		tok := ev.Total
		if tok <= 0 {
			tok = tokenSum(ev.Usage)
		}
		if tok <= 0 || ev.Timestamp.IsZero() {
			continue
		}
		ts := ev.Timestamp.In(loc)
		evDay := time.Date(ts.Year(), ts.Month(), ts.Day(), 0, 0, 0, 0, loc)
		if evDay.After(today) {
			// Clamp minor clock skew into today so active usage is never lost.
			evDay = today
		}
		if hasStart && evDay.Before(startDay) {
			continue
		}
		if earliestDay.IsZero() || evDay.Before(earliestDay) {
			earliestDay = evDay
		}

		dateKey := evDay.Format("2006-01-02")
		da := daysMap[dateKey]
		if da == nil {
			da = &dayAccum{byProvider: map[string]int64{}, sessions: map[string]struct{}{}}
			daysMap[dateKey] = da
		}
		da.total += tok
		addTokenUsage(&da.usage, ev.Usage)
		da.byProvider[ev.Provider] += tok

		sessKey := ev.Provider + ":" + ev.SessionID
		if ev.SessionID != "" {
			da.sessions[sessKey] = struct{}{}
			allSessions[sessKey] = struct{}{}
		}

		pa := provMap[ev.Provider]
		if pa == nil {
			pa = &provAccum{sessions: map[string]struct{}{}}
			provMap[ev.Provider] = pa
		}
		pa.total += tok
		addTokenUsage(&pa.usage, ev.Usage)
		if ev.SessionID != "" {
			pa.sessions[sessKey] = struct{}{}
		}

		if ev.Model != "" {
			mk := ev.Provider + "\x00" + ev.Model
			mu := modelMap[mk]
			mu.Provider = ev.Provider
			mu.Model = ev.Model
			mu.Total += tok
			modelMap[mk] = mu
		}

		t.Total += tok
		addTokenUsage(&t.Usage, ev.Usage)
	}

	if !hasStart {
		if !earliestDay.IsZero() {
			startDay = earliestDay
			hasStart = true
		}
	}
	if hasStart {
		t.Since = startDay.Format("2006-01-02")
		for cur := startDay; !cur.After(today); cur = cur.AddDate(0, 0, 1) {
			key := cur.Format("2006-01-02")
			du := DayUsage{Date: key}
			if da := daysMap[key]; da != nil {
				du.Total = da.total
				du.Usage = da.usage
				du.ByProvider = da.byProvider
				du.Sessions = len(da.sessions)
				if du.Total > 0 {
					t.ActiveDays++
					if du.Total > t.PeakTokens {
						t.PeakTokens = du.Total
						t.PeakDay = key
					}
				}
			}
			t.Daily = append(t.Daily, du)
		}
		t.TotalDays = len(t.Daily)
	}

	t.Sessions = len(allSessions)
	if t.ActiveDays > 0 {
		t.AvgPerActive = t.Total / int64(t.ActiveDays)
	}

	for prov, pa := range provMap {
		t.Providers = append(t.Providers, ProviderSummary{
			Provider: prov,
			Total:    pa.total,
			Usage:    pa.usage,
			Sessions: len(pa.sessions),
		})
	}
	slices.SortFunc(t.Providers, func(a, b ProviderSummary) int {
		if a.Total != b.Total {
			if a.Total > b.Total {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Provider, b.Provider)
	})

	for _, mu := range modelMap {
		t.TopModels = append(t.TopModels, mu)
	}
	slices.SortFunc(t.TopModels, func(a, b ModelUsage) int {
		if a.Total != b.Total {
			if a.Total > b.Total {
				return -1
			}
			return 1
		}
		if a.Provider != b.Provider {
			return strings.Compare(a.Provider, b.Provider)
		}
		return strings.Compare(a.Model, b.Model)
	})
	if len(t.TopModels) > 8 {
		t.TopModels = t.TopModels[:8]
	}

	return t
}

// Buckets groups daily usage into at most maxBars display buckets so long
// ranges (90d, 180d, all-time) stay compact and readable.
func (t UsageTimeline) Buckets(maxBars int) []TimelineBucket {
	n := len(t.Daily)
	if n == 0 {
		return nil
	}
	if maxBars <= 0 || n <= maxBars {
		out := make([]TimelineBucket, 0, n)
		for _, d := range t.Daily {
			out = append(out, TimelineBucket{
				Label:      shortDate(d.Date),
				StartDate:  d.Date,
				EndDate:    d.Date,
				Days:       1,
				Total:      d.Total,
				Usage:      d.Usage,
				ByProvider: cloneIntMap(d.ByProvider),
			})
		}
		return out
	}
	span := (n + maxBars - 1) / maxBars
	// Align multi-day spans to crisp weekly/biweekly intervals when close.
	switch {
	case span <= 7 && (n+6)/7 <= maxBars:
		span = 7
	case span <= 14 && (n+13)/14 <= maxBars:
		span = 14
	case span <= 30 && (n+29)/30 <= maxBars:
		span = 30
	}
	// Group from the end so the most recent bucket always ends on today.
	var buckets []TimelineBucket
	for end := n; end > 0; end -= span {
		start := max(0, end-span)
		b := TimelineBucket{
			StartDate:  t.Daily[start].Date,
			EndDate:    t.Daily[end-1].Date,
			Days:       end - start,
			ByProvider: map[string]int64{},
		}
		for i := start; i < end; i++ {
			d := t.Daily[i]
			b.Total += d.Total
			addTokenUsage(&b.Usage, d.Usage)
			for p, v := range d.ByProvider {
				b.ByProvider[p] += v
			}
		}
		if len(b.ByProvider) == 0 {
			b.ByProvider = nil
		}
		if b.StartDate == b.EndDate {
			b.Label = shortDate(b.StartDate)
		} else {
			b.Label = shortDateRange(b.StartDate, b.EndDate)
		}
		buckets = append(buckets, b)
	}
	slices.Reverse(buckets)
	return buckets
}

func cloneIntMap(src map[string]int64) map[string]int64 {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]int64, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func shortDate(iso string) string {
	if tm, err := time.Parse("2006-01-02", iso); err == nil {
		return tm.Format("Jan 02")
	}
	return iso
}

func shortDateRange(startISO, endISO string) string {
	s, err1 := time.Parse("2006-01-02", startISO)
	e, err2 := time.Parse("2006-01-02", endISO)
	if err1 != nil || err2 != nil {
		return startISO
	}
	if s.Year() == e.Year() && s.Month() == e.Month() {
		return fmt.Sprintf("%s %02d-%02d", s.Format("Jan"), s.Day(), e.Day())
	}
	return fmt.Sprintf("%s-%s", s.Format("Jan02"), e.Format("Jan02"))
}

func parseTimestamp(raw string, fallback time.Time) time.Time {
	raw = strings.TrimSpace(raw)
	if raw != "" {
		if ts, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			return ts
		}
		if ts, err := time.Parse(time.RFC3339, raw); err == nil {
			return ts
		}
	}
	return fallback
}

func unixToTime(v int64) time.Time {
	if v <= 0 {
		return time.Time{}
	}
	if v > 1_000_000_000_000 {
		return time.UnixMilli(v)
	}
	return time.Unix(v, 0)
}

func scanClaudeUsage(ctx context.Context) []UsageEvent {
	base := filepath.Join(store.Home("CLAUDE_CONFIG_DIR", ".claude"), "projects")
	mainFiles, _ := filepath.Glob(filepath.Join(base, "*", "*.jsonl"))
	subFiles, _ := filepath.Glob(filepath.Join(base, "*", "*", "subagents", "*.jsonl"))
	var events []UsageEvent
	for _, path := range mainFiles {
		if ctx.Err() != nil {
			return events
		}
		events = append(events, scanClaudeFile(ctx, path, false)...)
	}
	for _, path := range subFiles {
		if ctx.Err() != nil {
			return events
		}
		events = append(events, scanClaudeFile(ctx, path, true)...)
	}
	return events
}

func scanClaudeFile(ctx context.Context, path string, includeSidechain bool) []UsageEvent {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = file.Close() }()
	var fallback time.Time
	if info, err := file.Stat(); err == nil {
		fallback = info.ModTime()
	}
	defaultSession := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	type entry struct {
		ts        time.Time
		model     string
		sessionID string
		usage     TokenUsage
	}
	seen := map[string]entry{}
	order := []string{}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(nil, 16<<20)
	for scanner.Scan() {
		if ctx.Err() != nil {
			return nil
		}
		line := scanner.Bytes()
		if !bytes.Contains(line, []byte(`"usage"`)) {
			continue
		}
		var row struct {
			Type        string `json:"type"`
			Timestamp   string `json:"timestamp"`
			SessionID   string `json:"sessionId"`
			IsSidechain bool   `json:"isSidechain"`
			Message     struct {
				ID    string      `json:"id"`
				Model string      `json:"model"`
				Usage *TokenUsage `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &row) != nil || row.Type != "assistant" || (!includeSidechain && row.IsSidechain) || row.Message.ID == "" || row.Message.Usage == nil {
			continue
		}
		u := *row.Message.Usage
		if tokenSum(u) <= 0 {
			continue
		}
		sid := row.SessionID
		if sid == "" {
			sid = defaultSession
		}
		if _, ok := seen[row.Message.ID]; !ok {
			order = append(order, row.Message.ID)
		}
		seen[row.Message.ID] = entry{
			ts:        parseTimestamp(row.Timestamp, fallback),
			model:     cleanModelName(row.Message.Model),
			sessionID: sid,
			usage:     u,
		}
	}
	out := make([]UsageEvent, 0, len(order))
	for _, id := range order {
		e := seen[id]
		out = append(out, UsageEvent{
			Timestamp: e.ts,
			Provider:  "claude",
			Model:     e.model,
			SessionID: e.sessionID,
			Usage:     e.usage,
			Total:     tokenSum(e.usage),
		})
	}
	return out
}

func scanCodexUsage(ctx context.Context) []UsageEvent {
	type threadMeta struct {
		id        string
		model     string
		tokens    int64
		createdAt int64
		updatedAt int64
	}
	metaByID := map[string]threadMeta{}
	if db := codexState(); db != "" {
		if _, err := exec.LookPath("sqlite3"); err == nil {
			query := "SELECT id, coalesce(model,'') AS model, coalesce(tokens_used,0) AS tokens_used, coalesce(created_at,0) AS created_at, coalesce(updated_at,0) AS updated_at FROM threads WHERE coalesce(tokens_used,0) > 0"
			if b, err := exec.CommandContext(ctx, "sqlite3", "-readonly", "-json", db, query).Output(); err == nil && len(bytes.TrimSpace(b)) > 0 {
				var rows []struct {
					ID        string `json:"id"`
					Model     string `json:"model"`
					Tokens    int64  `json:"tokens_used"`
					CreatedAt int64  `json:"created_at"`
					UpdatedAt int64  `json:"updated_at"`
				}
				if json.Unmarshal(b, &rows) == nil {
					for _, r := range rows {
						metaByID[r.ID] = threadMeta{
							id:        r.ID,
							model:     cleanModelName(r.Model),
							tokens:    r.Tokens,
							createdAt: r.CreatedAt,
							updatedAt: r.UpdatedAt,
						}
					}
				}
			}
		}
	}

	var events []UsageEvent
	seenThreads := map[string]bool{}
	codexRoot := store.Home("CODEX_HOME", ".codex")
	for _, sub := range []string{"sessions", "archived_sessions"} {
		_ = filepath.WalkDir(filepath.Join(codexRoot, sub), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
				return nil
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			threadID := ""
			if match := rolloutName.FindStringSubmatch(d.Name()); match != nil {
				threadID = match[1]
			} else {
				threadID = strings.TrimSuffix(d.Name(), ".jsonl")
			}
			if seenThreads[threadID] {
				return nil
			}
			modelHint := metaByID[threadID].model
			evs := scanCodexRollout(ctx, path, threadID, modelHint)
			if len(evs) > 0 {
				seenThreads[threadID] = true
				events = append(events, evs...)
			}
			return nil
		})
	}

	for id, m := range metaByID {
		if seenThreads[id] || m.tokens <= 0 {
			continue
		}
		ts := unixToTime(m.updatedAt)
		if ts.IsZero() {
			ts = unixToTime(m.createdAt)
		}
		if ts.IsZero() {
			continue
		}
		events = append(events, UsageEvent{
			Timestamp: ts,
			Provider:  "codex",
			Model:     m.model,
			SessionID: id,
			Total:     m.tokens,
		})
	}
	return events
}

type codexTokenCounts struct {
	InputTokens           int64 `json:"input_tokens"`
	CachedInputTokens     int64 `json:"cached_input_tokens"`
	CacheWriteInputTokens int64 `json:"cache_write_input_tokens"`
	OutputTokens          int64 `json:"output_tokens"`
	TotalTokens           int64 `json:"total_tokens"`
}

func (c codexTokenCounts) toUsage() (TokenUsage, int64) {
	// Codex reports cached_input_tokens as a subset of input_tokens.
	uncached := max(int64(0), c.InputTokens-c.CachedInputTokens)
	u := TokenUsage{
		In:    uncached,
		Out:   max(int64(0), c.OutputTokens),
		Read:  max(int64(0), c.CachedInputTokens),
		Write: max(int64(0), c.CacheWriteInputTokens),
	}
	tot := c.TotalTokens
	if sum := tokenSum(u); tot <= 0 || sum > tot {
		tot = sum
	}
	return u, tot
}

func scanCodexRollout(ctx context.Context, path, threadID, modelHint string) []UsageEvent {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = file.Close() }()
	var fallback time.Time
	if info, err := file.Stat(); err == nil {
		fallback = info.ModTime()
	}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(nil, 16<<20)
	model := modelHint
	var prevTotals codexTokenCounts
	var events []UsageEvent
	for scanner.Scan() {
		if ctx.Err() != nil {
			return events
		}
		line := scanner.Bytes()
		hasToken := bytes.Contains(line, []byte(`"token_count"`))
		hasCtx := !hasToken && bytes.Contains(line, []byte(`"turn_context"`))
		if !hasToken && !hasCtx {
			continue
		}
		var row struct {
			Timestamp string          `json:"timestamp"`
			Type      string          `json:"type"`
			Payload   json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(line, &row) != nil {
			continue
		}
		if row.Type == "turn_context" {
			var tc struct {
				Model string `json:"model"`
			}
			if json.Unmarshal(row.Payload, &tc) == nil && tc.Model != "" {
				model = cleanModelName(tc.Model)
			}
			continue
		}
		if row.Type != "event_msg" {
			continue
		}
		var payload struct {
			Type string `json:"type"`
			Info *struct {
				TotalTokenUsage *codexTokenCounts `json:"total_token_usage"`
				LastTokenUsage  *codexTokenCounts `json:"last_token_usage"`
			} `json:"info"`
		}
		if json.Unmarshal(row.Payload, &payload) != nil || payload.Type != "token_count" || payload.Info == nil {
			continue
		}
		var step codexTokenCounts
		if ttu := payload.Info.TotalTokenUsage; ttu != nil && ttu.TotalTokens > 0 {
			if ttu.TotalTokens == prevTotals.TotalTokens {
				continue
			}
			if payload.Info.LastTokenUsage != nil && payload.Info.LastTokenUsage.TotalTokens > 0 {
				step = *payload.Info.LastTokenUsage
			} else if ttu.TotalTokens > prevTotals.TotalTokens {
				step = codexTokenCounts{
					InputTokens:           max(int64(0), ttu.InputTokens-prevTotals.InputTokens),
					CachedInputTokens:     max(int64(0), ttu.CachedInputTokens-prevTotals.CachedInputTokens),
					CacheWriteInputTokens: max(int64(0), ttu.CacheWriteInputTokens-prevTotals.CacheWriteInputTokens),
					OutputTokens:          max(int64(0), ttu.OutputTokens-prevTotals.OutputTokens),
					TotalTokens:           ttu.TotalTokens - prevTotals.TotalTokens,
				}
			}
			prevTotals = *ttu
		} else if ltu := payload.Info.LastTokenUsage; ltu != nil && ltu.TotalTokens > 0 {
			step = *ltu
		}
		u, tot := step.toUsage()
		if tot <= 0 {
			continue
		}
		events = append(events, UsageEvent{
			Timestamp: parseTimestamp(row.Timestamp, fallback),
			Provider:  "codex",
			Model:     model,
			SessionID: threadID,
			Usage:     u,
			Total:     tot,
		})
	}
	return events
}

func openCodeTimelineDB() string {
	if custom := os.Getenv("OPENCODE_DATA"); custom != "" {
		if info, err := os.Stat(custom); err == nil {
			if info.IsDir() {
				p := filepath.Join(custom, "opencode.db")
				if _, err := os.Stat(p); err == nil {
					return p
				}
			} else {
				return custom
			}
		}
	}
	p := filepath.Join(store.Home("XDG_DATA_HOME", ".local/share"), "opencode", "opencode.db")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}

func scanOpenCodeUsage(ctx context.Context) []UsageEvent {
	db := openCodeTimelineDB()
	if db == "" {
		return nil
	}
	if _, err := exec.LookPath("sqlite3"); err != nil {
		return nil
	}
	var events []UsageEvent
	seenSessions := map[string]bool{}

	msgQuery := `SELECT session_id, time_created,
		coalesce(json_extract(data, '$.model.providerID'), '') AS provider_id,
		coalesce(json_extract(data, '$.model.id'), '') AS model_id,
		coalesce(CAST(json_extract(data, '$.tokens.input') AS INTEGER), 0) AS tok_in,
		coalesce(CAST(json_extract(data, '$.tokens.output') AS INTEGER), 0) AS tok_out,
		coalesce(CAST(json_extract(data, '$.tokens.cache.read') AS INTEGER), 0) AS tok_read,
		coalesce(CAST(json_extract(data, '$.tokens.cache.write') AS INTEGER), 0) AS tok_write
		FROM session_message
		WHERE type = 'assistant'
		AND (coalesce(CAST(json_extract(data, '$.tokens.input') AS INTEGER), 0)
		   + coalesce(CAST(json_extract(data, '$.tokens.output') AS INTEGER), 0)
		   + coalesce(CAST(json_extract(data, '$.tokens.cache.read') AS INTEGER), 0)
		   + coalesce(CAST(json_extract(data, '$.tokens.cache.write') AS INTEGER), 0)) > 0`
	if b, err := exec.CommandContext(ctx, "sqlite3", "-readonly", "-json", db, msgQuery).Output(); err == nil && len(bytes.TrimSpace(b)) > 0 {
		var rows []struct {
			SessionID  string `json:"session_id"`
			Created    int64  `json:"time_created"`
			ProviderID string `json:"provider_id"`
			ModelID    string `json:"model_id"`
			In         int64  `json:"tok_in"`
			Out        int64  `json:"tok_out"`
			Read       int64  `json:"tok_read"`
			Write      int64  `json:"tok_write"`
		}
		if json.Unmarshal(b, &rows) == nil {
			for _, r := range rows {
				u := TokenUsage{In: r.In, Out: r.Out, Read: r.Read, Write: r.Write}
				tot := tokenSum(u)
				ts := unixToTime(r.Created)
				if tot <= 0 || ts.IsZero() {
					continue
				}
				seenSessions[r.SessionID] = true
				model := r.ModelID
				if r.ProviderID != "" && model != "" && !strings.Contains(model, "/") {
					model = r.ProviderID + "/" + model
				}
				events = append(events, UsageEvent{
					Timestamp: ts,
					Provider:  "opencode",
					Model:     cleanModelName(model),
					SessionID: r.SessionID,
					Usage:     u,
					Total:     tot,
				})
			}
		}
	}

	sessQuery := `SELECT id, coalesce(model,'') AS model, coalesce(tokens_input,0) AS tok_in, coalesce(tokens_output,0) AS tok_out, coalesce(tokens_cache_read,0) AS tok_read, coalesce(tokens_cache_write,0) AS tok_write, coalesce(time_created,0) AS time_created, coalesce(time_updated,0) AS time_updated FROM session_v2 WHERE (coalesce(tokens_input,0) + coalesce(tokens_output,0) + coalesce(tokens_cache_read,0) + coalesce(tokens_cache_write,0)) > 0`
	if b, err := exec.CommandContext(ctx, "sqlite3", "-readonly", "-json", db, sessQuery).Output(); err == nil && len(bytes.TrimSpace(b)) > 0 {
		var rows []struct {
			ID      string `json:"id"`
			Model   string `json:"model"`
			In      int64  `json:"tok_in"`
			Out     int64  `json:"tok_out"`
			Read    int64  `json:"tok_read"`
			Write   int64  `json:"tok_write"`
			Created int64  `json:"time_created"`
			Updated int64  `json:"time_updated"`
		}
		if json.Unmarshal(b, &rows) == nil {
			for _, r := range rows {
				if seenSessions[r.ID] {
					continue
				}
				u := TokenUsage{In: r.In, Out: r.Out, Read: r.Read, Write: r.Write}
				tot := tokenSum(u)
				ts := unixToTime(r.Updated)
				if ts.IsZero() {
					ts = unixToTime(r.Created)
				}
				if tot <= 0 || ts.IsZero() {
					continue
				}
				events = append(events, UsageEvent{
					Timestamp: ts,
					Provider:  "opencode",
					Model:     parseOpenCodeModel(r.Model),
					SessionID: r.ID,
					Usage:     u,
					Total:     tot,
				})
			}
		}
	}

	return events
}

func parseOpenCodeModel(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "{") {
		var m struct {
			ID         string `json:"id"`
			ProviderID string `json:"providerID"`
		}
		if json.Unmarshal([]byte(raw), &m) == nil && m.ID != "" {
			if m.ProviderID != "" && !strings.Contains(m.ID, "/") {
				return cleanModelName(m.ProviderID + "/" + m.ID)
			}
			return cleanModelName(m.ID)
		}
	}
	return cleanModelName(raw)
}

func agyTimelineRoots() []string {
	seen := map[string]bool{}
	var roots []string
	add := func(dir string) {
		if dir == "" {
			return
		}
		cleaned := filepath.Clean(dir)
		if seen[cleaned] {
			return
		}
		seen[cleaned] = true
		roots = append(roots, cleaned)
	}
	add(store.Home("", ".gemini/antigravity-cli"))

	// Also inspect any multi-account agy profile homes under XDG_DATA_HOME/aimux/accounts.
	accountsDir := filepath.Join(store.Home("XDG_DATA_HOME", ".local/share"), "aimux", "accounts")
	if data, err := os.ReadFile(filepath.Join(accountsDir, "agy.json")); err == nil {
		var reg struct {
			Accounts []struct {
				Home string `json:"home"`
			} `json:"accounts"`
		}
		if json.Unmarshal(data, &reg) == nil {
			for _, a := range reg.Accounts {
				if a.Home != "" {
					add(filepath.Join(a.Home, ".gemini", "antigravity-cli"))
				}
			}
		}
	}
	if matches, _ := filepath.Glob(filepath.Join(accountsDir, "agy", "*", ".gemini", "antigravity-cli")); len(matches) > 0 {
		for _, m := range matches {
			add(m)
		}
	}
	return roots
}

func scanAgyUsage(ctx context.Context) []UsageEvent {
	var events []UsageEvent
	seenPaths := map[string]bool{}
	for _, root := range agyTimelineRoots() {
		files, _ := filepath.Glob(filepath.Join(root, "brain", "*", ".system_generated", "logs", "transcript.jsonl"))
		for _, path := range files {
			if ctx.Err() != nil {
				return events
			}
			cleaned := filepath.Clean(path)
			if seenPaths[cleaned] {
				continue
			}
			seenPaths[cleaned] = true
			events = append(events, scanAgyFile(ctx, cleaned)...)
		}
	}
	return events
}

func scanAgyFile(ctx context.Context, path string) []UsageEvent {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = file.Close() }()
	var fallback time.Time
	if info, err := file.Stat(); err == nil {
		fallback = info.ModTime()
	}
	// .../brain/<convID>/.system_generated/logs/transcript.jsonl
	convID := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(path))))
	scanner := bufio.NewScanner(file)
	scanner.Buffer(nil, 16<<20)
	var events []UsageEvent
	for scanner.Scan() {
		if ctx.Err() != nil {
			return events
		}
		line := scanner.Bytes()
		if !bytes.Contains(line, []byte(`"PLANNER_RESPONSE"`)) {
			continue
		}
		var row struct {
			Type            string `json:"type"`
			CreatedAt       string `json:"created_at"`
			Model           string `json:"model"`
			InputTokens     int64  `json:"input_tokens"`
			OutputTokens    int64  `json:"output_tokens"`
			CacheReadTokens int64  `json:"cache_read_tokens"`
		}
		if json.Unmarshal(line, &row) != nil || row.Type != "PLANNER_RESPONSE" {
			continue
		}
		u := TokenUsage{
			In:   max(int64(0), row.InputTokens),
			Out:  max(int64(0), row.OutputTokens),
			Read: max(int64(0), row.CacheReadTokens),
		}
		tot := tokenSum(u)
		if tot <= 0 {
			continue
		}
		events = append(events, UsageEvent{
			Timestamp: parseTimestamp(row.CreatedAt, fallback),
			Provider:  "agy",
			Model:     cleanModelName(row.Model),
			SessionID: convID,
			Usage:     u,
			Total:     tot,
		})
	}
	return events
}

func cleanModelName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || s == "<synthetic>" {
		return ""
	}
	return s
}
