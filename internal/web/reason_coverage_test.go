package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"educoder-cli/internal/jobs"
)

// Every reason a run can give has a category the pages explain. A code that
// only fell into service_followup leaves a student reading "not finished"
// with no why: in December 2026 every question whose images Educoder moved to
// a new CDN stopped that way. The reasons are read from the source of the
// code that writes them, so a new one cannot be added without a category.
func TestEveryReasonARunGivesIsExplained(t *testing.T) {
	var (
		// out.ReasonCode = "x", ReasonCode: "x", result.StopReason = "x"
		single = regexp.MustCompile(`(?:ReasonCode|StopReason)\s*(?:=|:)\s*"([a-z_]+)"`)
		// out.Status, out.ReasonCode = "status", "x"
		pair = regexp.MustCompile(`Status,\s*[\w.\[\]]*(?:ReasonCode|StopReason)\s*=\s*"[a-z_]*",\s*"([a-z_]*)"`)
		// needsService("x", ...), imageError("x")
		call     = regexp.MustCompile(`\b(?:needsService|imageError)\("([a-z_]+)"`)
		returned = regexp.MustCompile(`return "([a-z_]+)"`)
		// case "a", "b": return r.Status, the statuses that are their own reason
		statusCase = regexp.MustCompile(`case ([^:\n]+):\s*\n(?:\s*//[^\n]*\n)*\s*return r\.Status`)
		literal    = regexp.MustCompile(`"([a-z_]+)"`)
	)
	var files []string
	for _, pattern := range []string{"../taskservice/*.go", "../solver/*.go", "../jobs/*.go", "*.go", "../educoder/question_images.go"} {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range matches {
			// Tests, and the admin pages, which show operators the codes.
			if strings.HasSuffix(file, "_test.go") || strings.HasPrefix(filepath.Base(file), "admin") {
				continue
			}
			files = append(files, file)
		}
	}
	found := map[string]string{}
	add := func(code, file string) {
		if code != "" {
			if _, ok := found[code]; !ok {
				found[code] = file
			}
		}
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		for _, line := range strings.Split(text, "\n") {
			if m := pair.FindStringSubmatch(line); m != nil {
				add(m[1], file)
			} else {
				for _, m := range single.FindAllStringSubmatch(line, -1) {
					add(m[1], file)
				}
			}
			for _, m := range call.FindAllStringSubmatch(line, -1) {
				add(m[1], file)
			}
		}
		// What batchFailureReason returns becomes a level's reason as is.
		if start := strings.Index(text, "\nfunc batchFailureReason("); start >= 0 {
			body := text[start+1:]
			if end := strings.Index(body, "\nfunc "); end >= 0 {
				body = body[:end]
			}
			for _, m := range returned.FindAllStringSubmatch(body, -1) {
				add(m[1], file)
			}
			for _, m := range statusCase.FindAllStringSubmatch(body, -1) {
				for _, l := range literal.FindAllStringSubmatch(m[1], -1) {
					add(l[1], file)
				}
			}
		}
	}
	// The scan must keep finding what it looks for.
	for _, code := range []string{"objective_image_redirect", "objective_image_unavailable", "task_precheck_failed", "unanswered_questions", "workspace_changed", "scan_limit"} {
		if _, ok := found[code]; !ok {
			t.Errorf("the scan no longer finds %q", code)
		}
	}
	for code, file := range found {
		if !consumerReasonVocabulary[code] && consumerReasonCodes[code] == "" {
			t.Errorf("%s gives the reason %q, which consumerReasonCodes does not map to a category", file, code)
		}
	}
}

// The levels a run never reached say so, and a generic reason comes with its
// code only where the build publishes it (the desktop client).
func TestUnreachedLevelsAndCausesInTheConsumerView(t *testing.T) {
	result := `{"status":"needs_service","reason_code":"service_required","homeworks":[{"title":"作业","status":"needs_service","result":{"status":"resource_unavailable","reason_code":"objective_image_unavailable","levels":[
		{"position":1,"title":"一","status":"passed"},
		{"position":2,"title":"二","status":"resource_unavailable","reason_code":"objective_image_redirect"},
		{"position":3,"title":"三","status":"failed","reason_code":"brand_new_internal_code"},
		{"position":4,"title":"四","status":"planned"}]}}]}`
	job := toConsumerDetail(jobs.Job{Status: jobs.Failed, Request: jobs.Request{Mode: "submit", Scope: "course"}, Result: json.RawMessage(result)})
	if len(job.Result.Homeworks) != 1 || len(job.Result.Homeworks[0].Levels) != 4 {
		t.Fatalf("view: %+v", job.Result)
	}
	homework, levels := job.Result.Homeworks[0], job.Result.Homeworks[0].Levels
	if homework.Reason != "image_unavailable" || levels[1].Reason != "image_unsupported" || levels[3].Reason != "not_reached" {
		t.Fatalf("reasons: homework %q, levels %q %q %q", homework.Reason, levels[1].Reason, levels[2].Reason, levels[3].Reason)
	}
	if levels[2].Reason != "service_followup" {
		t.Fatalf("an unknown code is %q", levels[2].Reason)
	}
	wantCause := ""
	if publishCauses {
		wantCause = "brand_new_internal_code"
	}
	if levels[2].Cause != wantCause || levels[1].Cause != "" || homework.Cause != "" {
		t.Fatalf("causes %q %q %q, want %q behind the generic reason only", homework.Cause, levels[1].Cause, levels[2].Cause, wantCause)
	}
	// The job's own stop line: a job that stopped for a code the page cannot
	// name carries it the same way.
	stopped := toConsumerDetail(jobs.Job{Status: jobs.Failed, Request: jobs.Request{Mode: "submit", Scope: "homework"}, Result: json.RawMessage(`{"status":"failed","reason_code":"another_new_internal_code","levels":[{"position":1,"title":"一","status":"failed","reason_code":"another_new_internal_code"}]}`)})
	wantJobCause := ""
	if publishCauses {
		wantJobCause = "another_new_internal_code"
	}
	if stopped.Result.Reason != "service_followup" || stopped.Result.Cause != wantJobCause {
		t.Fatalf("job reason %q cause %q, want the cause %q", stopped.Result.Reason, stopped.Result.Cause, wantJobCause)
	}
	if job.Result.Cause != "" {
		t.Fatalf("a job stopped for a named reason carries a code: %q", job.Result.Cause)
	}
	for _, view := range []consumerJob{job, stopped} {
		body, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		if !publishCauses && (strings.Contains(string(body), "brand_new_internal_code") || strings.Contains(string(body), "another_new_internal_code")) {
			t.Fatalf("the hosted service published an internal code: %s", body)
		}
	}
	// A level still planned while its job runs is waiting, not unreached.
	running := toConsumerDetail(jobs.Job{Status: jobs.Running, Request: jobs.Request{Mode: "submit", Scope: "course"}, Result: json.RawMessage(result)})
	if got := running.Result.Homeworks[0].Levels[3]; got.Reason == "not_reached" {
		t.Fatalf("a running job's next level reads %+v", got)
	}
	// A malformed code is never repeated, even by the desktop client.
	if got := publicCause("service_followup", "secret-ish code"); got != "" {
		t.Fatalf("published %q", got)
	}
}

// Each category has its line in the pages (progressReasons in
// web/src/progress.ts), so a category is never shown as a bare code.
func TestEveryCategoryHasItsLine(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "progress.ts"))
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`(?s)export const progressReasons[^{]*\{(.*?)\n\};`).FindSubmatch(source)
	if block == nil {
		t.Fatal("progressReasons not found in web/src/progress.ts")
	}
	lines := map[string]bool{}
	for _, match := range regexp.MustCompile(`(?m)^\s*([a-z_]+):`).FindAllSubmatch(block[1], -1) {
		lines[string(match[1])] = true
	}
	for category := range consumerReasonVocabulary {
		if !lines[category] {
			t.Errorf("the pages have no line for the category %q", category)
		}
	}
}
