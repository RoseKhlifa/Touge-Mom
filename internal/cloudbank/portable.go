package cloudbank

import (
	"strconv"
	"strings"

	"educoder-cli/internal/problem"
)

// PortableSnapshot returns the part of a problem snapshot that may leave the
// student's computer: the problem itself, without the contents of the
// student's editor and without the read-only repository files, which only
// help a model and are not part of the fingerprint. Its fingerprint is the
// snapshot's own.
func PortableSnapshot(s problem.Snapshot) problem.Snapshot {
	out := s
	out.Files = append([]problem.File(nil), s.Files...)
	for i := range out.Files {
		out.Files[i].CurrentContent = ""
		out.Files[i].CurrentContentHash = ""
	}
	out.ReadOnlyFiles = nil
	out.ContextHash = ""
	out.ReadOnlyContext = nil
	return out
}

// CompareVersions compares two release versions such as 0.1.197 component by
// component. ok is false when either is not a dotted list of numbers.
func CompareVersions(a, b string) (cmp int, ok bool) {
	x, okA := parseVersion(a)
	y, okB := parseVersion(b)
	if !okA || !okB {
		return 0, false
	}
	for i := 0; i < len(x) || i < len(y); i++ {
		var p, q int
		if i < len(x) {
			p = x[i]
		}
		if i < len(y) {
			q = y[i]
		}
		if p != q {
			if p < q {
				return -1, true
			}
			return 1, true
		}
	}
	return 0, true
}

func parseVersion(v string) ([]int, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	parts := strings.Split(v, ".")
	if v == "" || len(parts) > 4 {
		return nil, false
	}
	out := make([]int, len(parts))
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || part != strconv.Itoa(n) {
			return nil, false
		}
		out[i] = n
	}
	return out, true
}
