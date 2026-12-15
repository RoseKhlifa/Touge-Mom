package taskservice

import (
	"testing"

	"educoder-cli/internal/solver"
)

// A level whose program changes its data files, and that a run could not
// evaluate on restored files, keeps that status and reason through the
// homework batch, so the pages explain it and the homework is retried.
func TestBatchKeepsAWorkspaceChangedLevel(t *testing.T) {
	result := &Result{Status: "workspace_changed", Kind: "programming", Programming: &solver.Result{Status: "workspace_changed", Evaluation: &solver.Evaluation{Completed: true, Status: "-1", TestCount: 2, PassedCount: 1}}}
	if got := terminalBatchStatus(result, nil); got != "workspace_changed" {
		t.Fatalf("terminal status=%q", got)
	}
	if got := batchFailureReason(result, nil); got != "workspace_changed" {
		t.Fatalf("reason=%q", got)
	}
	if deterministicHomeworkFailure("workspace_changed") {
		t.Fatal("a changed workspace blocked the homework as a deterministic failure")
	}
}
