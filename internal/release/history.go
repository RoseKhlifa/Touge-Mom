package release

import (
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// HistoryEntry is one version in the client's version history: what it
// changed, for the students who use it.
type HistoryEntry struct {
	Version string `json:"version"`
	// Date is the day it was released, YYYY-MM-DD in China time.
	Date string `json:"date"`
	// Title sums the version up in a line.
	Title string `json:"title"`
	// Notes are its release notes in Markdown.
	Notes string `json:"notes"`
}

// Limits of the history a manifest carries. A client refuses a manifest
// beyond them, so they leave room to grow: the release workflow puts in far
// less (HistoryInManifest).
const (
	maxHistoryEntries = 500
	maxHistoryBytes   = 512 << 10
	maxTitleBytes     = 400
	// HistoryInManifest is how many of the newest versions the release
	// workflow puts into a manifest, as far as historyBudget allows.
	HistoryInManifest = 30
	historyBudget     = 256 << 10
	// MaxTitleRunes is how long history.md lets a title be.
	MaxTitleRunes = 40
)

// chinaTime is the time of the version history's dates.
var chinaTime = time.FixedZone("CST", 8*60*60)

//go:embed history.md
var historyFile string

var builtIn = sync.OnceValues(func() ([]HistoryEntry, error) { return ParseHistory(historyFile) })

// History is the version history built into this program, newest first,
// from history.md; its tests make sure the file reads.
func History() []HistoryEntry {
	entries, err := builtIn()
	if err != nil {
		return nil
	}
	return append([]HistoryEntry(nil), entries...)
}

// ParseHistory reads a version history written like history.md: a comment
// may come first, then each version under a line "## VERSION · DATE ·
// TITLE", newest first, with its notes below. Headings in the notes start
// with ### or more.
func ParseHistory(text string) ([]HistoryEntry, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if rest, ok := strings.CutPrefix(strings.TrimLeft(text, " \n"), "<!--"); ok {
		_, after, found := strings.Cut(rest, "-->")
		if !found {
			return nil, errors.New("history: the comment at the top is not closed")
		}
		text = after
	}
	var entries []HistoryEntry
	var notes []string
	finish := func() {
		if len(entries) > 0 {
			entries[len(entries)-1].Notes = strings.TrimSpace(strings.Join(notes, "\n"))
		}
		notes = notes[:0]
	}
	for number, line := range strings.Split(text, "\n") {
		head, isEntry := strings.CutPrefix(line, "## ")
		switch {
		case isEntry:
			finish()
			parts := strings.Split(head, " · ")
			if len(parts) != 3 {
				return nil, fmt.Errorf("history line %d: want \"## VERSION · DATE · TITLE\"", number+1)
			}
			entries = append(entries, HistoryEntry{Version: strings.TrimSpace(parts[0]), Date: strings.TrimSpace(parts[1]), Title: strings.TrimSpace(parts[2])})
		case strings.HasPrefix(line, "# ") || line == "#" || line == "##":
			return nil, fmt.Errorf("history line %d: headings in the notes start with ###", number+1)
		case len(entries) == 0:
			if strings.TrimSpace(line) != "" {
				return nil, fmt.Errorf("history line %d: text before the first version", number+1)
			}
		default:
			notes = append(notes, line)
		}
	}
	finish()
	if len(entries) == 0 {
		return nil, errors.New("history lists no version")
	}
	for _, entry := range entries {
		if n := utf8.RuneCountInString(entry.Title); n > MaxTitleRunes {
			return nil, fmt.Errorf("history %s: the title has %d characters, more than %d", entry.Version, n, MaxTitleRunes)
		}
		if entry.Notes == "" {
			return nil, fmt.Errorf("history %s: no notes", entry.Version)
		}
		if entry.Date == "" {
			return nil, fmt.Errorf("history %s: no date", entry.Version)
		}
	}
	if err := checkHistory(entries, nil); err != nil {
		return nil, err
	}
	return entries, nil
}

// checkHistory checks a history: each entry valid, newest first, and none
// newer than the release when one is given.
func checkHistory(entries []HistoryEntry, newest *Version) error {
	if len(entries) > maxHistoryEntries {
		return fmt.Errorf("history has %d entries, more than %d", len(entries), maxHistoryEntries)
	}
	size := 0
	var last *Version
	var lastDate string
	for _, entry := range entries {
		version, err := ParseVersion(entry.Version)
		if err != nil {
			return fmt.Errorf("history: %w", err)
		}
		if newest != nil && version.Compare(*newest) > 0 {
			return fmt.Errorf("history lists %s, newer than the release", entry.Version)
		}
		if last != nil && version.Compare(*last) >= 0 {
			return fmt.Errorf("history lists %s after %s; newest first, each once", entry.Version, last)
		}
		if entry.Date != "" {
			if _, err := time.Parse(time.DateOnly, entry.Date); err != nil {
				return fmt.Errorf("history %s: invalid date %q", entry.Version, entry.Date)
			}
			if lastDate != "" && entry.Date > lastDate {
				return fmt.Errorf("history %s: released %s, after the newer %s", entry.Version, entry.Date, lastDate)
			}
			lastDate = entry.Date
		}
		if len(entry.Title) > maxTitleBytes || strings.ContainsFunc(entry.Title, unicode.IsControl) {
			return fmt.Errorf("history %s: invalid title", entry.Version)
		}
		if len(entry.Notes) > MaxNotesBytes {
			return fmt.Errorf("history %s: notes are longer than %d bytes", entry.Version, MaxNotesBytes)
		}
		size += len(entry.Title) + len(entry.Notes)
		last = &version
	}
	if size > maxHistoryBytes {
		return fmt.Errorf("history is larger than %d bytes", maxHistoryBytes)
	}
	return nil
}

// ForManifest is the history the release workflow puts into the manifest
// of a version: the newest HistoryInManifest entries up to it, as many as
// historyBudget holds.
func ForManifest(entries []HistoryEntry, version Version) []HistoryEntry {
	var out []HistoryEntry
	size := 0
	for _, entry := range entries {
		v, err := ParseVersion(entry.Version)
		if err != nil || v.Compare(version) > 0 {
			continue
		}
		size += len(entry.Title) + len(entry.Notes)
		if len(out) == HistoryInManifest || size > historyBudget {
			break
		}
		out = append(out, entry)
	}
	return out
}

// Changes is the release's version history, newest first: the one the
// manifest carries or, when it carries none (manifests before 0.1.220), the
// given one up to the release. The release itself always heads it, told by
// its notes when the history does not list it.
func (m *Manifest) Changes(fallback []HistoryEntry) []HistoryEntry {
	source := m.History
	if len(source) == 0 {
		source = fallback
	}
	version := m.ParsedVersion()
	var out []HistoryEntry
	for _, entry := range source {
		if v, err := ParseVersion(entry.Version); err == nil && v.Compare(version) <= 0 {
			out = append(out, entry)
		}
	}
	if len(out) == 0 || out[0].Version != m.Version {
		out = append([]HistoryEntry{m.ownEntry()}, out...)
	}
	return out
}

// Newer keeps the entries of a history newer than a version, for an update
// from it.
func Newer(entries []HistoryEntry, current Version) []HistoryEntry {
	var out []HistoryEntry
	for _, entry := range entries {
		if v, err := ParseVersion(entry.Version); err == nil && v.Compare(current) > 0 {
			out = append(out, entry)
		}
	}
	return out
}

// ownEntry describes the release from the manifest alone.
func (m *Manifest) ownEntry() HistoryEntry {
	entry := HistoryEntry{Version: m.Version, Title: headline(m.Notes), Notes: m.Notes}
	if published, err := time.Parse(time.RFC3339, m.PubDate); err == nil {
		entry.Date = published.In(chinaTime).Format(time.DateOnly)
	}
	return entry
}

// headline makes a title of the notes' first line.
func headline(notes string) string {
	plain := strings.NewReplacer("**", "", "`", "")
	for _, line := range strings.Split(notes, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#-*+> "))
		line = strings.TrimRight(plain.Replace(line), "：:。.，,；; ")
		if line == "" {
			continue
		}
		if runes := []rune(line); len(runes) > MaxTitleRunes {
			line = string(runes[:MaxTitleRunes-1]) + "…"
		}
		return line
	}
	return ""
}
