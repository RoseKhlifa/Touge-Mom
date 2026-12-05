package solver

import (
	"context"
	"path"
	"regexp"
	"strings"
	"time"

	"educoder-cli/internal/problem"
)

var (
	traceFrame   = regexp.MustCompile(`^\s*File "([^"]+)", line \d+, in .+$`)
	deadPageLine = regexp.MustCompile(`^(urllib\.error\.HTTPError: HTTP Error (404|410)\b|requests\.exceptions\.HTTPError: (404|410) )`)
)

// deadExternalPage reports a program that failed because a web page the level
// needs no longer exists (HTTP 404/410), fetched by code the student cannot
// change: the platform's test script, or the fixed part of the starter file
// outside its Begin/End region. No answer can pass then. On 2026-11-29 a
// scraping level's fixed code and test script both fetched a 国防科技大学 page
// that now returns 404, and several students paid for 16 model calls on it.
// A 404 from the student's own code is an ordinary failure.
func deadExternalPage(output string, snap problem.Snapshot) bool {
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	dead := false
	for _, line := range lines {
		if deadPageLine.MatchString(strings.TrimSpace(line)) {
			dead = true
		}
	}
	if !dead || len(snap.Files) != 1 {
		return false
	}
	// The innermost frame outside the Python libraries made the request.
	callerFile, callerSource := "", ""
	for i, line := range lines {
		m := traceFrame.FindStringSubmatch(line)
		if m == nil || strings.Contains(m[1], "/lib/python") || strings.Contains(m[1], "-packages/") {
			continue
		}
		callerFile, callerSource = m[1], ""
		if i+1 < len(lines) {
			callerSource = strings.TrimSpace(lines[i+1])
		}
	}
	if callerFile == "" || callerSource == "" {
		return false
	}
	if path.Base(callerFile) != path.Base(snap.Files[0].Path) {
		return true
	}
	fixed, ok := fixedRegion(snap.Files[0].CurrentContent)
	return ok && strings.Contains(fixed, callerSource)
}

// fixedRegion is the starter text outside its Begin/End answer region.
func fixedRegion(content string) (string, bool) {
	marks := answerRegionMarker.FindAllStringIndex(content, -1)
	if len(marks) < 2 {
		return "", false
	}
	return content[:marks[0][0]] + content[marks[len(marks)-1][1]:], true
}

// stopOnDeadPage ends the run without a model repair: the platform has to fix
// the level, not the student.
func (s *Service) stopOnDeadPage(ctx context.Context, result *Result, state runState, created time.Time) (*Result, error) {
	result.Status = "upstream_resource_gone"
	result.Diagnostics = append(result.Diagnostics, "题目依赖的网页已经失效（HTTP 404），是题目固定代码或平台测试脚本在请求它，任何答案都无法通过，已停止且不再调用模型")
	state.Result = *result
	_ = s.persist(ctx, result.RunID, state, result.Status, created)
	return result, nil
}
