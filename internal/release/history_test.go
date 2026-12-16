package release

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

// The history built into the program reads, lists each version once from the
// newest, and lists none newer than the release about to be made from this
// code: the next patch version, whose notes are written before the release
// raises VERSION.
func TestTheBuiltInHistoryReads(t *testing.T) {
	entries, err := ParseHistory(historyFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := History(); len(got) != len(entries) || got[0] != entries[0] {
		t.Fatalf("History() gives %d entries, the file %d", len(got), len(entries))
	}
	data, err := os.ReadFile("../../VERSION")
	if err != nil {
		t.Fatal(err)
	}
	code, err := ParseVersion(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	next := Version{Major: code.Major, Minor: code.Minor, Patch: code.Patch + 1}
	if err := checkHistory(entries, &next); err != nil {
		t.Fatalf("against VERSION %s: %v", code, err)
	}
	for _, entry := range entries {
		if entry.Title == "" {
			t.Errorf("%s has no title", entry.Version)
		}
	}
	// History hands out a copy.
	History()[0].Title = "changed"
	if History()[0].Title == "changed" {
		t.Fatal("the built-in history can be changed from outside")
	}
}

func TestHistoryFilesAreRead(t *testing.T) {
	text := "\r\n<!--\r\n说明\r\n## 不是版本\r\n-->\r\n\r\n## 1.2.4 · 2026-12-20 · 第二版\r\n\r\n这一版：\r\n\r\n### 新功能\r\n\r\n- 一\r\n\r\n## 1.2.3 · 2026-12-19 · 第一版\r\n第一版。\r\n"
	entries, err := ParseHistory(text)
	if err != nil {
		t.Fatal(err)
	}
	want := []HistoryEntry{
		{Version: "1.2.4", Date: "2026-12-20", Title: "第二版", Notes: "这一版：\n\n### 新功能\n\n- 一"},
		{Version: "1.2.3", Date: "2026-12-19", Title: "第一版", Notes: "第一版。"},
	}
	if fmt.Sprint(entries) != fmt.Sprint(want) {
		t.Fatalf("read %q", entries)
	}
	long := strings.Repeat("题", MaxTitleRunes+1)
	for name, bad := range map[string]string{
		"nothing":             "<!-- 只有说明 -->\n",
		"text before":         "说明\n## 1.2.3 · 2026-12-19 · 第一版\n说明\n",
		"open comment":        "<!-- 说明\n## 1.2.3 · 2026-12-19 · 第一版\n说明\n",
		"no title":            "## 1.2.3 · 2026-12-19\n说明\n",
		"version":             "## v1.2.3 · 2026-12-19 · 第一版\n说明\n",
		"date":                "## 1.2.3 · 2026/12/19 · 第一版\n说明\n",
		"no date":             "## 1.2.3 ·  · 第一版\n说明\n",
		"no notes":            "## 1.2.3 · 2026-12-19 · 第一版\n\n",
		"title too long":      "## 1.2.3 · 2026-12-19 · " + long + "\n说明\n",
		"oldest first":        "## 1.2.3 · 2026-12-19 · 一\n说明\n## 1.2.4 · 2026-12-20 · 二\n说明\n",
		"twice":               "## 1.2.3 · 2026-12-19 · 一\n说明\n## 1.2.3 · 2026-12-19 · 二\n说明\n",
		"dates go back":       "## 1.2.4 · 2026-12-18 · 二\n说明\n## 1.2.3 · 2026-12-19 · 一\n说明\n",
		"a level 1 heading":   "## 1.2.3 · 2026-12-19 · 一\n# 新功能\n说明\n",
		"an empty heading":    "## 1.2.3 · 2026-12-19 · 一\n##\n说明\n",
		"a control character": "## 1.2.3 · 2026-12-19 · 一\u0007\n说明\n",
	} {
		if _, err := ParseHistory(bad); err == nil {
			t.Errorf("%s read", name)
		}
	}
}

// A manifest carries the history up to its release; one without it borrows
// the given history, and the release heads either, told by its own notes
// when the history does not list it.
func TestTheReleaseHeadsItsHistory(t *testing.T) {
	history := []HistoryEntry{
		{Version: "1.2.4", Date: "2026-12-21", Title: "未来", Notes: "还没发布"},
		{Version: "1.2.3", Date: "2026-12-20", Title: "这一版", Notes: "第三版"},
		{Version: "1.2.2", Date: "2026-12-19", Title: "上一版", Notes: "第二版"},
		{Version: "1.2.1", Date: "2026-12-18", Title: "第一版", Notes: "第一版"},
	}
	m := sample("1.2.3", []string{"https://update.touge.mom/touge-mom/releases/v1.2.3/"}, map[string][]byte{FileWindowsAMD64: []byte("program")})
	versions := func(entries []HistoryEntry) string {
		var out []string
		for _, entry := range entries {
			out = append(out, entry.Version)
		}
		return strings.Join(out, " ")
	}
	if got := versions(m.Changes(history)); got != "1.2.3 1.2.2 1.2.1" {
		t.Fatalf("borrowed history %s", got)
	}
	m.History = ForManifest(history, m.ParsedVersion())
	if got := versions(m.History); got != "1.2.3 1.2.2 1.2.1" {
		t.Fatalf("history for the manifest %s", got)
	}
	data, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseManifest(data)
	if err != nil {
		t.Fatal(err)
	}
	if got := versions(parsed.Changes(nil)); got != "1.2.3 1.2.2 1.2.1" || parsed.Changes(nil)[1].Notes != "第二版" {
		t.Fatalf("carried history %s", got)
	}
	from, _ := ParseVersion("1.2.1")
	if got := versions(Newer(parsed.Changes(nil), from)); got != "1.2.3 1.2.2" {
		t.Fatalf("newer than 1.2.1: %s", got)
	}

	// A release the history does not list is told by its notes, on its day
	// in China time.
	m.History = nil
	m.PubDate, m.Notes = "2026-12-20T18:30:00Z", "这一版加了**版本历史**：\n\n- 一"
	own := m.Changes(history[2:])
	if versions(own) != "1.2.3 1.2.2 1.2.1" || own[0] != (HistoryEntry{Version: "1.2.3", Date: "2026-12-21", Title: "这一版加了版本历史", Notes: m.Notes}) {
		t.Fatalf("own entry %+v", own)
	}
	m.Notes = "## " + strings.Repeat("长", 60)
	if title := m.Changes(nil)[0].Title; utf8.RuneCountInString(title) != MaxTitleRunes || !strings.HasSuffix(title, "…") {
		t.Fatalf("long title %q", title)
	}
}

func TestManifestHistoryIsChecked(t *testing.T) {
	good := func() *Manifest {
		m := sample("1.2.3", []string{"https://update.touge.mom/touge-mom/releases/v1.2.3/"}, map[string][]byte{FileWindowsAMD64: []byte("program")})
		m.History = []HistoryEntry{{Version: "1.2.3", Date: "2026-12-20", Title: "这一版", Notes: "说明"}, {Version: "1.2.2", Title: "上一版", Notes: "说明"}}
		return m
	}
	if err := good().Validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Manifest){
		"newer than the release": func(m *Manifest) { m.History[0].Version = "1.2.4" },
		"oldest first":           func(m *Manifest) { m.History[0], m.History[1] = m.History[1], m.History[0] },
		"twice":                  func(m *Manifest) { m.History[1].Version = "1.2.3" },
		"version":                func(m *Manifest) { m.History[1].Version = "1.2" },
		"date":                   func(m *Manifest) { m.History[0].Date = "2026-13-01" },
		"title":                  func(m *Manifest) { m.History[0].Title = "一\n二" },
		"notes":                  func(m *Manifest) { m.History[0].Notes = strings.Repeat("x", MaxNotesBytes+1) },
		"too many": func(m *Manifest) {
			m.History = nil
			for i := maxHistoryEntries; i >= 0; i-- {
				m.History = append(m.History, HistoryEntry{Version: fmt.Sprintf("1.1.%d", i), Notes: "说明"})
			}
		},
		"too large": func(m *Manifest) {
			for i := range 10 {
				m.History = append(m.History, HistoryEntry{Version: fmt.Sprintf("1.1.%d", 10-i), Notes: strings.Repeat("x", MaxNotesBytes)})
			}
		},
	} {
		m := good()
		change(m)
		if err := m.Validate(); err == nil {
			t.Errorf("%s passed", name)
		}
	}
}

// The release workflow puts the newest versions into a manifest, no more
// than HistoryInManifest and within historyBudget.
func TestTheManifestTakesTheNewestHistory(t *testing.T) {
	var history []HistoryEntry
	for i := 40; i >= 1; i-- {
		history = append(history, HistoryEntry{Version: fmt.Sprintf("1.0.%d", i), Notes: "说明"})
	}
	at, _ := ParseVersion("1.0.35")
	got := ForManifest(history, at)
	if len(got) != HistoryInManifest || got[0].Version != "1.0.35" || got[len(got)-1].Version != "1.0.6" {
		t.Fatalf("%d entries from %s to %s", len(got), got[0].Version, got[len(got)-1].Version)
	}
	big := strings.Repeat("x", 60<<10)
	for i := range history {
		history[i].Notes = big
	}
	if got := ForManifest(history, at); len(got) != historyBudget/len(big) {
		t.Fatalf("%d entries of %d bytes in a budget of %d", len(got), len(big), historyBudget)
	}
}
