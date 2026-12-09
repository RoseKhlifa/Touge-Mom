package taskservice

import (
	"context"
	"errors"
	"testing"
	"time"

	"educoder-cli/internal/educoder"
	"educoder-cli/internal/solver"
	"educoder-cli/internal/spend"
)

func spendingMonth(recorded int64, task, month int64) *spend.Month {
	m := spend.NewMonth(func(context.Context, time.Time) (int64, error) { return recorded, nil })
	m.SetLimits(task, month)
	return m
}

// The student's spending limits stop an objective level before the model is
// called and name the limit; a call they allow settles at what it cost.
func TestSpendingLimitsStopObjectiveLevelsBeforeTheModel(t *testing.T) {
	// The month: earlier runs recorded 970 of 1000, the call would need 50.
	client, submits := objectiveServer(t, `"13.3"`, false)
	p := &fakeProvider{estimated: 50}
	ctx := spend.WithJob(context.Background(), spendingMonth(970, 0, 1000).Start())
	r, e := New(bank(t), p, Config{BudgetMicroUSD: 100}).Run(ctx, client, req(solver.ModeSubmit), nil)
	if e != nil || r.Status != "budget_exhausted" || r.ReasonCode != "spend_limit_month" || p.objectiveCalls.Load() != 0 || submits.Load() != 0 {
		t.Fatalf("month: r=%+v e=%v calls=%d", r, e, p.objectiveCalls.Load())
	}

	// The task: 60 allows the call; it cost 2, so 58 more fit and 59 do not.
	client, submits = objectiveServer(t, `"13.3"`, false)
	p = &fakeProvider{estimated: 50}
	job := spendingMonth(0, 60, 0).Start()
	r, e = New(bank(t), p, Config{BudgetMicroUSD: 100}).Run(spend.WithJob(context.Background(), job), client, req(solver.ModeSubmit), nil)
	if e != nil || r.Status != "passed" || p.objectiveCalls.Load() != 1 || submits.Load() != 1 {
		t.Fatalf("task: r=%+v e=%v", r, e)
	}
	hold, err := job.Reserve(context.Background(), 58)
	if err != nil {
		t.Fatalf("the call's reservation was not released: %v", err)
	}
	hold.Settle(0, true)
	var limit *spend.LimitError
	if _, err := job.Reserve(context.Background(), 59); !errors.As(err, &limit) || limit.Scope != spend.ScopeTask {
		t.Fatalf("the call's cost was not counted: %v", err)
	}
}

// An exercise stops the same way, with the limit as its reason.
func TestSpendingLimitsStopExercisesBeforeTheModel(t *testing.T) {
	p := &exerciseModel{}
	s := exerciseService(t, p)
	x := &exerciseFake{paper: syntheticExercisePaper()}
	ctx := spend.WithJob(context.Background(), spendingMonth(0, 9, 0).Start())
	r, e := s.runExercise(ctx, x, exerciseReq(), nil)
	if e != nil || r.Status != "budget_exhausted" || r.ReasonCode != "spend_limit_task" || p.calls != 0 || x.saves != 0 || x.commits != 0 {
		t.Fatalf("result=%+v err=%v calls=%d", r, e, p.calls)
	}
}

// A homework names the limit as the reason it stopped, and goes on to the
// next level where the platform allows it: the bank may answer that one for
// free. The run's own budget still stops the homework.
func TestASpendingLimitLetsTheHomeworkGoOn(t *testing.T) {
	limited := &Result{Status: "budget_exhausted", ReasonCode: "spend_limit_month"}
	if got := batchFailureReason(limited, nil); got != "spend_limit_month" {
		t.Fatalf("reason %q", got)
	}
	trueValue := true
	task := &educoder.Task{SkipLevel: &trueValue}
	task.Shixun.TaskPass = &trueValue
	if !mayContinueAfterLevel(task, limited, nil) {
		t.Fatal("a spending limit stopped the homework")
	}
	if mayContinueAfterLevel(task, &Result{Status: "budget_exhausted"}, nil) {
		t.Fatal("the run's own budget no longer stops the homework")
	}
	if deterministicHomeworkFailure("spend_limit_task") || deterministicHomeworkFailure("spend_limit_month") {
		t.Fatal("a spending limit must not pause the homework for a day")
	}
}
