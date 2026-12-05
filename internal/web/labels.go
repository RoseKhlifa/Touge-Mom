package web

import (
	"strconv"
	"strings"
	"sync"
)

// A job reports progress several times per second and a classroom job reports
// from parallel workers, so the memo is both a write filter and goroutine
// safe in its own right, rather than relying on the caller's locking.
type labelMemo struct {
	mu   sync.Mutex
	seen map[string]bool
}

// first reports whether this course/assignment label is new to the job.
func (m *labelMemo) first(course string, id int64, name string) bool {
	key := course + "|" + strconv.FormatInt(id, 10) + "|" + name
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen[key] {
		return false
	}
	if m.seen == nil {
		m.seen = map[string]bool{}
	}
	// Bound the memo: a job plans at most a hundred assignments, and a renamed
	// one must still be able to refresh its label.
	if len(m.seen) >= 512 {
		m.seen = map[string]bool{}
	}
	m.seen[key] = true
	return true
}

// adminContextText trims a label or diagnostic and bounds it to max runes.
func adminContextText(value string, max int) string {
	value = strings.TrimSpace(value)
	r := []rune(value)
	if len(r) > max {
		value = string(r[:max]) + "…"
	}
	return value
}
