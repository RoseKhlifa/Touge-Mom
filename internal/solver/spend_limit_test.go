package solver

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"educoder-cli/internal/answer"
	"educoder-cli/internal/spend"
)

// The student's spending limits stop a programming level before a call is
// sent, name the limit, and count what the calls they allowed cost.
func TestSpendingLimitsStopProgrammingCallsBeforeTheyAreSent(t *testing.T) {
	ctx := context.Background()
	month := func(recorded, task, limit int64) *spend.Month {
		m := spend.NewMonth(func(context.Context, time.Time) (int64, error) { return recorded, nil })
		m.SetLimits(task, limit)
		return m
	}
	bad := func(_ context.Context, _ answer.Request, n int) (answer.Result, error) {
		return solved(fmt.Sprintf("bad-%d", n), 8), nil
	}
	req := recoveryRequest()
	req.MaxModelCalls, req.MaxEvaluations, req.BudgetMicroUSD = 3, 3, 1000

	// The task allows 15: the first call (10 expected, 8 spent) goes, the
	// repair (8 + 10) does not.
	store := &fakeStore{}
	p := &scriptedProvider{estimateCost: 10, generate: bad}
	job := month(0, 15, 0).Start()
	r, err := New(store, p, Config{}).Run(spend.WithJob(ctx, job), &fakeAdapter{snap: testSnapshot()}, req)
	if err != nil || r.Status != "budget_exhausted" || r.ReasonCode != "spend_limit_task" || r.ModelCalls != 1 || len(p.requests) != 1 || len(store.usages) != 1 || r.CostMicroUSD != 8 {
		t.Fatalf("task: result=%+v requests=%d usage=%d err=%v", r, len(p.requests), len(store.usages), err)
	}
	if hold, err := job.Reserve(ctx, 7); err != nil {
		t.Fatalf("the call's reservation was kept: %v", err)
	} else {
		hold.Settle(0, true)
	}
	var limit *spend.LimitError
	if _, err := job.Reserve(ctx, 8); !errors.As(err, &limit) {
		t.Fatalf("the call's cost was not counted: %v", err)
	}

	// The month: earlier runs recorded 95 of 100; nothing is sent.
	store, p = &fakeStore{}, &scriptedProvider{estimateCost: 10, generate: bad}
	r, err = New(store, p, Config{}).Run(spend.WithJob(ctx, month(95, 0, 100).Start()), &fakeAdapter{snap: testSnapshot()}, req)
	if err != nil || r.Status != "budget_exhausted" || r.ReasonCode != "spend_limit_month" || r.ModelCalls != 0 || len(p.requests) != 0 || len(store.usages) != 0 {
		t.Fatalf("month: result=%+v requests=%d err=%v", r, len(p.requests), err)
	}

	// Without a wallet, as in the hosted service, nothing changes.
	store, p = &fakeStore{}, &scriptedProvider{estimateCost: 10, generate: bad}
	r, err = New(store, p, Config{}).Run(ctx, &fakeAdapter{snap: testSnapshot()}, req)
	if err != nil || r.ReasonCode != "" || r.ModelCalls != 3 {
		t.Fatalf("no wallet: result=%+v err=%v", r, err)
	}
}
