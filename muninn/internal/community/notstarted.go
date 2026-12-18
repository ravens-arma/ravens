package community

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/ravens-arma/ravens/muninn/internal/initcost"
)

// NotStarted is ravens-data's ci/not-started.json: mod versions that did not start on a game version for a lasting
// reason (a script that does not compile, a needed mod gone from the Workshop). data watch leaves them out until the
// mod or the game has a new version, instead of measuring them again every day (ACE Anvil MANW Ed. 1.5.8 on game
// 1.9.0.42 and a mod with a deleted dependency: two empty review issues a day, 13 to 17 December 2026).
type NotStarted struct {
	Notes []string `json:"notes,omitempty"`
	Mods  []Failed `json:"mods"`
}

// Failed is one mod version that did not start.
type Failed struct {
	GUID    string `json:"guid"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Game    string `json:"game"`
	Reason  string `json:"reason"`
	Date    string `json:"date"`
	Issue   int    `json:"issue,omitempty"` // the review issue of the measurement
}

var notStartedNotes = []string{
	"Mod versions that did not start on a game version for a lasting reason, written by the measuring workflow",
	"(muninn data not-started). muninn data watch leaves them out until the mod or the game has a new version.",
	"Delete an entry to have it measured again.",
}

// ReadNotStarted reads the file; a missing file is an empty list.
func ReadNotStarted(path string) (NotStarted, error) {
	var ns NotStarted
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ns, nil
	} else if err != nil {
		return ns, err
	}
	if err := json.Unmarshal(b, &ns); err != nil {
		return ns, fmt.Errorf("%s: %w", path, err)
	}
	return ns, nil
}

// WriteNotStarted writes the file, sorted by mod name.
func WriteNotStarted(path string, ns NotStarted) error {
	ns.Notes = notStartedNotes
	if ns.Mods == nil {
		ns.Mods = []Failed{}
	}
	sort.SliceStable(ns.Mods, func(i, j int) bool {
		a, b := ns.Mods[i], ns.Mods[j]
		if !strings.EqualFold(a.Name, b.Name) {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
		return a.GUID < b.GUID
	})
	b, err := json.MarshalIndent(ns, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// Find returns the entry for a mod version on a game version.
func (ns NotStarted) Find(guid, version, game string) (Failed, bool) {
	for _, f := range ns.Mods {
		if f.GUID == guid && f.Version == version && f.Game == game {
			return f, true
		}
	}
	return Failed{}, false
}

// Lasting reports whether a reason for not measuring a mod stays until the mod or the game changes. A Workshop or
// network failure, a timeout and a start that broke for the whole run are no verdict on the mod.
func Lasting(reason string) bool {
	r := strings.ToLower(reason)
	for _, passing := range []string{"workshop api", "repeat later", "timed out", "timeout", "could not resolve",
		"no space left", "download"} {
		if strings.Contains(r, passing) {
			return false
		}
	}
	return strings.Contains(r, "did not start") || strings.Contains(r, "not on the workshop any more")
}

// RecordNotStarted adds the mods of a measurement that were not measured for a lasting reason. lookup gives a mod's
// current Workshop name and version when the measurement lacks them (a mod left out before its download). It returns
// the new list and the entries added.
func RecordNotStarted(ns NotStarted, r *initcost.Report, lookup func(guid string) (name, version string), issue int, today string) (NotStarted, []Failed) {
	var added []Failed
	for _, m := range r.Mods {
		if m.Skipped == "" || !Lasting(m.Skipped) || r.Game == "" {
			continue
		}
		v, name := m.Version, m.Name
		if (v == "" || name == "") && lookup != nil {
			n, cur := lookup(m.GUID)
			if v == "" {
				v = cur
			}
			if name == "" {
				name = n
			}
		}
		if v == "" {
			continue // no version to tie it to: it would never be measured again
		}
		if _, ok := ns.Find(m.GUID, v, r.Game); ok {
			continue
		}
		reason := strings.TrimPrefix(m.Skipped, "failed: ")
		if len(reason) > 300 {
			reason = reason[:300] + "…"
		}
		f := Failed{GUID: m.GUID, Name: name, Version: v, Game: r.Game, Reason: reason, Date: today, Issue: issue}
		ns.Mods = append(ns.Mods, f)
		added = append(added, f)
	}
	return ns, added
}

// InReview reads the open review issues (gh issue list --json number,body) and returns, for each mod version in
// their measurements, the issue that holds it: data watch does not measure it again while it waits for review.
func InReview(raw []byte) (map[string]int, error) {
	var issues []struct {
		Number int    `json:"number"`
		Body   string `json:"body"`
	}
	if err := json.Unmarshal(raw, &issues); err != nil {
		return nil, fmt.Errorf("review issues: %w", err)
	}
	out := map[string]int{}
	for _, is := range issues {
		r, err := Extract(is.Body)
		if err != nil {
			continue // not a measurement: nothing to wait for
		}
		for _, m := range r.Mods {
			if m.Version != "" {
				out[ReviewKey(m.GUID, m.Version)] = is.Number
			}
		}
	}
	return out, nil
}

// ReviewKey is the key of InReview's map.
func ReviewKey(guid, version string) string { return strings.ToUpper(guid) + "@" + version }

// Skipper returns, for data watch, why a mod version is not planned: it did not start on game, or its measurement
// waits for review. "" plans it.
func Skipper(ns NotStarted, review map[string]int, game string) func(guid, version string) string {
	return func(guid, version string) string {
		if f, ok := ns.Find(guid, version, game); ok {
			return fmt.Sprintf("did not start on %s (%s, #%d): %s", game, f.Date, f.Issue, f.Reason)
		}
		if n, ok := review[ReviewKey(guid, version)]; ok {
			return fmt.Sprintf("measured, waiting for review in #%d", n)
		}
		return ""
	}
}
