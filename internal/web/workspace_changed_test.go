package web

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"educoder-cli/internal/jobs"
	"educoder-cli/internal/taskservice"
)

// A level whose program changed the data files in its workspace is a known
// failure of the homework, explained to the student in its own words, and is
// retried automatically only once the platform has had time to restore the
// workspace.
func TestWorkspaceChangedLevelWaitsForTheWorkspaceToBeRestored(t *testing.T) {
	batch := &taskservice.BatchResult{Status: "workspace_changed", ReasonCode: "workspace_changed", TotalLevels: 2, CompletedLevels: 1, FailedLevels: 1,
		Levels: []taskservice.BatchLevel{{ChallengeID: 1, Status: "passed"}, {ChallengeID: 2, Status: "workspace_changed", ReasonCode: "workspace_changed"}}}
	out, err := homeworkOutcome(batch, errors.New("a later level stopped"))
	if err != nil || out.Status != jobs.Failed || out.ErrorCode != "HOMEWORK_BATCH_FAILED" {
		t.Fatalf("outcome=%+v err=%v", out, err)
	}
	if got := consumerReason("workspace_changed"); got != "workspace_changed" {
		t.Fatalf("consumer reason=%q", got)
	}

	now := time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC)
	old := autoRetryNow
	autoRetryNow = func() time.Time { return now }
	t.Cleanup(func() { autoRetryNow = old })
	nextAt := func(raw string) time.Time {
		t.Helper()
		var result struct {
			AutoRetry *autoRetryPlan `json:"auto_retry"`
		}
		planned := withAutoRetryPlan(jobs.Outcome{Status: jobs.Failed, Result: json.RawMessage(raw)}, 1)
		if err := json.Unmarshal(planned.Result, &result); err != nil || result.AutoRetry == nil {
			t.Fatalf("no plan for %s: %v", raw, err)
		}
		return result.AutoRetry.NextAt
	}
	homework := `{"status":"workspace_changed","reason_code":"workspace_changed","levels":[{"status":"passed"},{"status":"workspace_changed","reason_code":"workspace_changed"},{"status":"planned"}]}`
	course := `{"status":"needs_service","homeworks":[{"status":"passed"},{"status":"needs_service","reason_code":"service_required","result":{"levels":[{"status":"workspace_changed","reason_code":"workspace_changed"}]}}]}`
	for _, raw := range []string{homework, course} {
		if !platformOnlyStop(json.RawMessage(raw)) || !workspaceChangedStop(json.RawMessage(raw)) {
			t.Fatalf("not retried as a changed workspace: %s", raw)
		}
		if got := nextAt(raw); !got.Equal(now.Add(workspaceResetWait)) {
			t.Fatalf("retry at %s, want %s", got, now.Add(workspaceResetWait))
		}
	}
	busy := `{"status":"needs_service","levels":[{"status":"resource_unavailable","reason_code":"resource_unavailable"}]}`
	if workspaceChangedStop(json.RawMessage(busy)) || !nextAt(busy).Equal(now.Add(autoRetryDelays[0])) {
		t.Fatal("a busy platform waits for the workspace too")
	}
	mixed := `{"status":"attempts_exhausted","levels":[{"status":"workspace_changed","reason_code":"workspace_changed"},{"status":"attempts_exhausted","reason_code":"attempts_exhausted"}]}`
	if platformOnlyStop(json.RawMessage(mixed)) {
		t.Fatal("a level the model could not solve was retried automatically")
	}
}
