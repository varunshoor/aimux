package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/store"
)

// T3ImportResult summarizes one T3 usage import into AIMux's local data store.
type T3ImportResult struct {
	SourceDir   string           `json:"source_dir"`
	StoredPath  string           `json:"stored_path"`
	ImportedAt  time.Time        `json:"imported_at"`
	Events      int              `json:"events"`
	TotalTokens int64            `json:"total_tokens"`
	ByProvider  map[string]int64 `json:"by_provider"`
	Since       string           `json:"since,omitempty"`
	Until       string           `json:"until,omitempty"`
}

type storedT3Event struct {
	Timestamp int64      `json:"ts"`
	Provider  string     `json:"provider"`
	Model     string     `json:"model,omitempty"`
	SessionID string     `json:"session_id,omitempty"`
	Usage     TokenUsage `json:"usage"`
	Total     int64      `json:"total"`
}

type storedT3Archive struct {
	Version    int             `json:"version"`
	SourceDir  string          `json:"source_dir"`
	ImportedAt time.Time       `json:"imported_at"`
	Events     []storedT3Event `json:"events"`
}

// T3ImportPath returns the path where imported T3 usage events are persisted.
func T3ImportPath() string {
	return filepath.Join(store.Home("XDG_DATA_HOME", ".local/share"), "aimux", "usage", "t3_import.json")
}

// ResolveT3UserDataDir locates T3's local userdata directory.
func ResolveT3UserDataDir(custom string) (string, error) {
	candidates := []string{}
	if strings.TrimSpace(custom) != "" {
		dir := custom
		if dir == "~" || strings.HasPrefix(dir, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				if dir == "~" {
					dir = home
				} else {
					dir = filepath.Join(home, dir[2:])
				}
			}
		}
		candidates = append(candidates, dir, filepath.Join(dir, "userdata"))
	} else {
		if env := strings.TrimSpace(os.Getenv("T3_HOME")); env != "" {
			candidates = append(candidates, filepath.Join(env, "userdata"), env)
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			candidates = append(candidates, filepath.Join(home, ".t3", "userdata"))
		}
	}
	for _, dir := range candidates {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		if matches, _ := filepath.Glob(filepath.Join(dir, "usage-*.json")); len(matches) > 0 {
			return filepath.Clean(dir), nil
		}
	}
	if custom != "" {
		return "", fmt.Errorf("no T3 usage cache files found in %s", custom)
	}
	return "", errors.New("no T3 usage cache files found in ~/.t3/userdata (pass --t3-dir to specify a custom path)")
}

// ImportT3Usage imports local T3 token usage caches (Antigravity, Claude, Codex,
// OpenCode, and any other T3-tracked providers) into AIMux's persistent usage store.
// Re-running replaces the imported snapshot idempotently without duplicating records.
func ImportT3Usage(customDir string) (T3ImportResult, error) {
	dir, err := ResolveT3UserDataDir(customDir)
	if err != nil {
		return T3ImportResult{}, err
	}

	var events []UsageEvent
	seenKeys := map[string]bool{}
	seenProviders := map[string]bool{}

	if path := newestVersionedFile(dir, "usage-antigravity-cache-v", ".json"); path != "" {
		evs := parseT3AntigravityCache(path, seenKeys)
		for _, ev := range evs {
			seenProviders[ev.Provider] = true
		}
		events = append(events, evs...)
	}
	if path := newestVersionedFile(dir, "usage-scan-cache-v", ".json"); path != "" {
		evs := parseT3ScanCache(path, seenKeys)
		for _, ev := range evs {
			seenProviders[ev.Provider] = true
		}
		events = append(events, evs...)
	}
	if path := newestVersionedFile(dir, "usage-opencode-cache-v", ".json"); path != "" {
		evs := parseT3OpenCodeCache(path, seenKeys)
		for _, ev := range evs {
			seenProviders[ev.Provider] = true
		}
		events = append(events, evs...)
	}
	if path := newestVersionedFile(dir, "usage-summary-cache-v", ".json"); path != "" {
		events = append(events, parseT3SummaryFallback(path, seenProviders)...)
	}

	if len(events) == 0 {
		return T3ImportResult{}, fmt.Errorf("no token usage events found in %s", dir)
	}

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

	now := time.Now().UTC()
	archive := storedT3Archive{
		Version:    1,
		SourceDir:  dir,
		ImportedAt: now,
		Events:     make([]storedT3Event, 0, len(events)),
	}
	res := T3ImportResult{
		SourceDir:  dir,
		StoredPath: T3ImportPath(),
		ImportedAt: now,
		Events:     len(events),
		ByProvider: map[string]int64{},
	}
	var earliest, latest time.Time
	for _, ev := range events {
		tot := ev.Total
		if tot <= 0 {
			tot = tokenSum(ev.Usage)
		}
		archive.Events = append(archive.Events, storedT3Event{
			Timestamp: ev.Timestamp.UnixMilli(),
			Provider:  ev.Provider,
			Model:     ev.Model,
			SessionID: ev.SessionID,
			Usage:     ev.Usage,
			Total:     tot,
		})
		res.TotalTokens += tot
		res.ByProvider[ev.Provider] += tot
		if earliest.IsZero() || ev.Timestamp.Before(earliest) {
			earliest = ev.Timestamp
		}
		if latest.IsZero() || ev.Timestamp.After(latest) {
			latest = ev.Timestamp
		}
	}
	if !earliest.IsZero() {
		res.Since = earliest.Local().Format("2006-01-02")
		res.Until = latest.Local().Format("2006-01-02")
	}

	if err := os.MkdirAll(filepath.Dir(res.StoredPath), 0700); err != nil {
		return T3ImportResult{}, err
	}
	if err := store.WriteJSON(res.StoredPath, archive); err != nil {
		return T3ImportResult{}, err
	}
	return res, nil
}

func loadImportedT3Usage() []UsageEvent {
	data, err := os.ReadFile(T3ImportPath())
	if err != nil {
		return nil
	}
	var archive storedT3Archive
	if json.Unmarshal(data, &archive) != nil || len(archive.Events) == 0 {
		return nil
	}
	out := make([]UsageEvent, 0, len(archive.Events))
	for _, e := range archive.Events {
		ts := unixToTime(e.Timestamp)
		tot := e.Total
		if tot <= 0 {
			tot = tokenSum(e.Usage)
		}
		if ts.IsZero() || tot <= 0 {
			continue
		}
		out = append(out, UsageEvent{
			Timestamp: ts,
			Provider:  normalizeT3Provider(e.Provider),
			Model:     cleanModelName(e.Model),
			SessionID: e.SessionID,
			Usage:     e.Usage,
			Total:     tot,
		})
	}
	return out
}

func newestVersionedFile(dir, prefix, suffix string) string {
	matches, _ := filepath.Glob(filepath.Join(dir, prefix+"*"+suffix))
	best, bestVer := "", -1
	for _, p := range matches {
		base := filepath.Base(p)
		mid := strings.TrimSuffix(strings.TrimPrefix(base, prefix), suffix)
		if v, err := strconv.Atoi(mid); err == nil && v > bestVer {
			best, bestVer = p, v
		}
	}
	return best
}

func normalizeT3Provider(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "antigravity", "agy":
		return "agy"
	case "claude", "claudeagent", "claude-code":
		return "claude"
	case "codex":
		return "codex"
	case "opencode":
		return "opencode"
	case "grok":
		return "grok"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func jsonInt64(raw json.RawMessage) int64 {
	if len(raw) == 0 {
		return 0
	}
	var n int64
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return int64(f)
	}
	return 0
}

func jsonString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return ""
}

func jsonStringSlice(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var out []string
	if json.Unmarshal(raw, &out) == nil {
		return out
	}
	return nil
}

func lookupString(table []string, idx int64) string {
	if idx < 0 || int(idx) >= len(table) {
		return ""
	}
	return table[idx]
}

// parseT3AntigravityCache parses usage-antigravity-cache-v*.json, deduplicating
// shared conversations across multiple profile DBs via primary and alias keys
// and resolving missing per-row model names from each DB's model enum map.
func parseT3AntigravityCache(path string, seenKeys map[string]bool) []UsageEvent {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var cache struct {
		Strings   []string `json:"strings"`
		Databases map[string]struct {
			Models [][]int64           `json:"m"`
			Rows   [][]json.RawMessage `json:"c"`
		} `json:"databases"`
	}
	if json.Unmarshal(data, &cache) != nil {
		return nil
	}

	dbPaths := make([]string, 0, len(cache.Databases))
	for p := range cache.Databases {
		dbPaths = append(dbPaths, p)
	}
	slices.Sort(dbPaths)

	var events []UsageEvent
	for _, dbPath := range dbPaths {
		db := cache.Databases[dbPath]
		modelByEnum := map[int64]string{}
		for _, pair := range db.Models {
			if len(pair) >= 2 {
				if name := lookupString(cache.Strings, pair[1]); name != "" {
					modelByEnum[pair[0]] = name
				}
			}
		}
		fallbackSession := strings.TrimSuffix(filepath.Base(dbPath), ".db")
		for _, row := range db.Rows {
			if len(row) < 7 {
				continue
			}
			var key string
			if len(row) > 8 {
				key = jsonString(row[8])
			}
			var aliases []string
			if len(row) > 12 {
				aliases = jsonStringSlice(row[12])
			}
			if key != "" && seenKeys[key] {
				continue
			}
			dup := false
			for _, a := range aliases {
				if a != "" && seenKeys[a] {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			if key != "" {
				seenKeys[key] = true
			}
			for _, a := range aliases {
				if a != "" {
					seenKeys[a] = true
				}
			}

			ts := unixToTime(jsonInt64(row[0]))
			if ts.IsZero() {
				continue
			}
			u := TokenUsage{
				In:    max(int64(0), jsonInt64(row[3])),
				Read:  max(int64(0), jsonInt64(row[4])),
				Write: max(int64(0), jsonInt64(row[5])),
				Out:   max(int64(0), jsonInt64(row[6])),
			}
			tot := tokenSum(u)
			if tot <= 0 {
				continue
			}
			model := cleanModelName(lookupString(cache.Strings, jsonInt64(row[1])))
			if model == "" && len(row) > 9 {
				model = cleanModelName(modelByEnum[jsonInt64(row[9])])
			}
			sid := lookupString(cache.Strings, jsonInt64(row[2]))
			if sid == "" {
				sid = fallbackSession
			}
			events = append(events, UsageEvent{
				Timestamp: ts,
				Provider:  "agy",
				Model:     model,
				SessionID: sid,
				Usage:     u,
				Total:     tot,
			})
		}
	}
	return events
}

// parseT3ScanCache parses usage-scan-cache-v*.json covering Claude (including
// subagents), Codex (including .jsonl.zst archived rollouts), and other CLIs.
func parseT3ScanCache(path string, seenKeys map[string]bool) []UsageEvent {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var cache struct {
		Models   []string `json:"models"`
		Sessions []string `json:"sessions"`
		Files    map[string]struct {
			Provider string              `json:"p"`
			Rows     [][]json.RawMessage `json:"r"`
		} `json:"files"`
	}
	if json.Unmarshal(data, &cache) != nil {
		return nil
	}

	filePaths := make([]string, 0, len(cache.Files))
	for p := range cache.Files {
		filePaths = append(filePaths, p)
	}
	slices.Sort(filePaths)

	var events []UsageEvent
	for _, fp := range filePaths {
		f := cache.Files[fp]
		prov := normalizeT3Provider(f.Provider)
		if prov == "" {
			continue
		}
		for _, row := range f.Rows {
			if len(row) < 7 {
				continue
			}
			if len(row) > 8 {
				if key := jsonString(row[8]); key != "" {
					scoped := prov + ":" + key
					if seenKeys[scoped] {
						continue
					}
					seenKeys[scoped] = true
				}
			}
			ts := unixToTime(jsonInt64(row[0]))
			if ts.IsZero() {
				continue
			}
			u := TokenUsage{
				In:    max(int64(0), jsonInt64(row[3])),
				Read:  max(int64(0), jsonInt64(row[4])),
				Write: max(int64(0), jsonInt64(row[5])),
				Out:   max(int64(0), jsonInt64(row[6])),
			}
			tot := tokenSum(u)
			if tot <= 0 {
				continue
			}
			model := cleanModelName(lookupString(cache.Models, jsonInt64(row[1])))
			sid := lookupString(cache.Sessions, jsonInt64(row[2]))
			events = append(events, UsageEvent{
				Timestamp: ts,
				Provider:  prov,
				Model:     model,
				SessionID: sid,
				Usage:     u,
				Total:     tot,
			})
		}
	}
	return events
}

// parseT3OpenCodeCache parses usage-opencode-cache-v*.json.
func parseT3OpenCodeCache(path string, seenKeys map[string]bool) []UsageEvent {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var cache struct {
		Strings   []string `json:"strings"`
		Databases map[string]struct {
			Rows [][]json.RawMessage `json:"r"`
		} `json:"databases"`
	}
	if json.Unmarshal(data, &cache) != nil {
		return nil
	}

	var events []UsageEvent
	for _, db := range cache.Databases {
		for _, row := range db.Rows {
			if len(row) < 8 {
				continue
			}
			if len(row) > 10 {
				if key := jsonString(row[10]); key != "" {
					if seenKeys[key] {
						continue
					}
					seenKeys[key] = true
				}
			}
			ts := unixToTime(jsonInt64(row[0]))
			if ts.IsZero() {
				continue
			}
			u := TokenUsage{
				In:    max(int64(0), jsonInt64(row[4])),
				Read:  max(int64(0), jsonInt64(row[5])),
				Write: max(int64(0), jsonInt64(row[6])),
				Out:   max(int64(0), jsonInt64(row[7])),
			}
			tot := tokenSum(u)
			if tot <= 0 {
				continue
			}
			model := cleanModelName(lookupString(cache.Strings, jsonInt64(row[2])))
			if model == "" {
				model = cleanModelName(lookupString(cache.Strings, jsonInt64(row[1])))
			}
			sid := lookupString(cache.Strings, jsonInt64(row[3]))
			events = append(events, UsageEvent{
				Timestamp: ts,
				Provider:  "opencode",
				Model:     model,
				SessionID: sid,
				Usage:     u,
				Total:     tot,
			})
		}
	}
	return events
}

// parseT3SummaryFallback imports daily buckets from usage-summary-cache-v*.json
// strictly for providers not already covered by raw per-event T3 caches.
func parseT3SummaryFallback(path string, coveredProviders map[string]bool) []UsageEvent {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var cache struct {
		Entries []struct {
			Summary struct {
				SinceDay string `json:"sinceDay"`
				Buckets  []struct {
					Day      string `json:"day"`
					Provider string `json:"provider"`
					Model    string `json:"model"`
					Totals   struct {
						In    int64 `json:"uncachedInputTokens"`
						Read  int64 `json:"cachedInputTokens"`
						Write int64 `json:"cacheCreationTokens"`
						Out   int64 `json:"outputTokens"`
					} `json:"totals"`
				} `json:"buckets"`
			} `json:"summary"`
		} `json:"entries"`
	}
	if json.Unmarshal(data, &cache) != nil || len(cache.Entries) == 0 {
		return nil
	}
	// Pick the entry covering the widest date span (earliest sinceDay).
	bestIdx := 0
	for i := 1; i < len(cache.Entries); i++ {
		if len(cache.Entries[i].Summary.Buckets) > len(cache.Entries[bestIdx].Summary.Buckets) ||
			(cache.Entries[i].Summary.SinceDay != "" && cache.Entries[i].Summary.SinceDay < cache.Entries[bestIdx].Summary.SinceDay) {
			bestIdx = i
		}
	}
	var events []UsageEvent
	for _, b := range cache.Entries[bestIdx].Summary.Buckets {
		prov := normalizeT3Provider(b.Provider)
		if prov == "" || coveredProviders[prov] {
			continue
		}
		day, err := time.ParseInLocation("2006-01-02", b.Day, time.Local)
		if err != nil {
			continue
		}
		u := TokenUsage{
			In:    max(int64(0), b.Totals.In),
			Out:   max(int64(0), b.Totals.Out),
			Read:  max(int64(0), b.Totals.Read),
			Write: max(int64(0), b.Totals.Write),
		}
		tot := tokenSum(u)
		if tot <= 0 {
			continue
		}
		events = append(events, UsageEvent{
			Timestamp: day.Add(12 * time.Hour),
			Provider:  prov,
			Model:     cleanModelName(b.Model),
			SessionID: "t3-" + prov + "-" + b.Day,
			Usage:     u,
			Total:     tot,
		})
	}
	return events
}
