package solver

import (
	"context"
	"fmt"
	"testing"
	"time"

	"educoder-cli/internal/answer"
	"educoder-cli/internal/questionbank"
	"educoder-cli/internal/spend"
)

// storeLedger totals what a fake store's ledger recorded, as the question
// bank does: per question, and since a time (all of it, plus earlier).
type storeLedger struct {
	store   *fakeStore
	earlier int64
}

func (l storeLedger) SpendSince(context.Context, time.Time) (int64, error) {
	total := l.earlier
	for _, u := range l.store.usages {
		total += u.CostMicroUSD
	}
	return total, nil
}

func (l storeLedger) QuestionSpend(_ context.Context, question string) (int64, error) {
	var total int64
	for _, u := range l.store.usages {
		if u.Question == question {
			total += u.CostMicroUSD
		}
	}
	return total, nil
}

// The student's spending limits stop a programming level before a call is
// sent and name the limit: the level's own once what its calls cost reaches
// it, the month's before a call that could pass it. Every call is recorded
// for the level.
func TestSpendingLimitsStopProgrammingCallsBeforeTheyAreSent(t *testing.T) {
	ctx := context.Background()
	bad := func(_ context.Context, _ answer.Request, n int) (answer.Result, error) {
		return solved(fmt.Sprintf("bad-%d", n), 8), nil
	}
	req := recoveryRequest()
	req.MaxModelCalls, req.MaxEvaluations, req.BudgetMicroUSD = 3, 3, 1000
	level := questionbank.LevelQuestion(req.Course, req.HomeworkID, req.Game)

	// The level may cost 15: the first call (8) leaves it under, so the
	// repair goes although its estimate (10) would pass the limit; then the
	// level has cost 16 and gets no third call.
	store := &fakeStore{}
	p := &scriptedProvider{estimateCost: 10, generate: bad}
	wallet := spend.New(storeLedger{store: store})
	wallet.SetLimits(15, 0)
	r, err := New(store, p, Config{}).Run(spend.With(ctx, wallet), &fakeAdapter{snap: testSnapshot()}, req)
	if err != nil || r.Status != "budget_exhausted" || r.ReasonCode != "spend_limit_question" || r.ModelCalls != 2 || len(p.requests) != 2 || len(store.usages) != 2 || r.CostMicroUSD != 16 {
		t.Fatalf("question: result=%+v requests=%d usage=%d err=%v", r, len(p.requests), len(store.usages), err)
	}
	for _, u := range store.usages {
		if u.Question != level {
			t.Fatalf("call recorded for %q, want %q", u.Question, level)
		}
	}
	// What the level cost stays with it: another run of it sends nothing.
	p = &scriptedProvider{estimateCost: 10, generate: bad}
	r, err = New(store, p, Config{}).Run(spend.With(ctx, wallet), &fakeAdapter{snap: testSnapshot()}, req)
	if err != nil || r.ReasonCode != "spend_limit_question" || len(p.requests) != 0 {
		t.Fatalf("second run: result=%+v requests=%d err=%v", r, len(p.requests), err)
	}

	// The month: earlier runs recorded 95 of 100; nothing is sent.
	store, p = &fakeStore{}, &scriptedProvider{estimateCost: 10, generate: bad}
	wallet = spend.New(storeLedger{store: store, earlier: 95})
	wallet.SetLimits(0, 100)
	r, err = New(store, p, Config{}).Run(spend.With(ctx, wallet), &fakeAdapter{snap: testSnapshot()}, req)
	if err != nil || r.Status != "budget_exhausted" || r.ReasonCode != "spend_limit_month" || r.ModelCalls != 0 || len(p.requests) != 0 || len(store.usages) != 0 {
		t.Fatalf("month: result=%+v requests=%d err=%v", r, len(p.requests), err)
	}

	// Without a wallet, as in the hosted service, nothing changes.
	store, p = &fakeStore{}, &scriptedProvider{estimateCost: 10, generate: bad}
	r, err = New(store, p, Config{}).Run(ctx, &fakeAdapter{snap: testSnapshot()}, req)
	if err != nil || r.ReasonCode != "" || r.ModelCalls != 3 {
		t.Fatalf("no wallet: result=%+v err=%v", r, err)
	}
	for _, u := range store.usages {
		if u.Question != level {
			t.Fatalf("call recorded for %q without a wallet, want %q", u.Question, level)
		}
	}
}

// A call the service refused (a wrong key, an empty balance) or that never
// reached it cost nothing: it is not recorded and gives its reservation back,
// so failures before the student fixes the key do not use up the level's
// limit. A call that may have been charged is recorded at its reservation.
func TestRefusedCallsDoNotUseUpTheLevelsLimit(t *testing.T) {
	ctx := context.Background()
	req := recoveryRequest()
	req.MaxModelCalls, req.MaxEvaluations, req.BudgetMicroUSD = 3, 3, 1000
	store := &fakeStore{}
	wallet := spend.New(storeLedger{store: store})
	wallet.SetLimits(15, 0)
	refused := &scriptedProvider{estimateCost: 10, generate: func(context.Context, answer.Request, int) (answer.Result, error) {
		return answer.Result{}, &answer.Error{Kind: "upstream_error", HTTPStatus: 401}
	}}
	for run := range 3 {
		r, err := New(store, refused, Config{}).Run(spend.With(ctx, wallet), &fakeAdapter{snap: testSnapshot()}, req)
		if err == nil || r.Status != "model_error" || r.ReservedMicroUSD != 0 || r.CostMicroUSD != 0 || len(store.usages) != 0 {
			t.Fatalf("refused run %d: result=%+v usage=%+v err=%v", run, r, store.usages, err)
		}
	}
	// With the key fixed the level is still open.
	good := &scriptedProvider{estimateCost: 10, generate: func(context.Context, answer.Request, int) (answer.Result, error) {
		return solved("good", 3), nil
	}}
	r, err := New(store, good, Config{}).Run(spend.With(ctx, wallet), &fakeAdapter{snap: testSnapshot()}, req)
	if err != nil || r.Status != "selftest_passed" || len(store.usages) != 1 || store.usages[0].Status != "settled" {
		t.Fatalf("after the key was fixed: result=%+v usage=%+v err=%v", r, store.usages, err)
	}
	// A call that may have been charged keeps its reservation in the ledger.
	store = &fakeStore{}
	unanswered := &scriptedProvider{estimateCost: 10, generate: func(context.Context, answer.Request, int) (answer.Result, error) {
		return answer.Result{}, &answer.Error{Kind: "timeout", BilledUnknown: true}
	}}
	r, _ = New(store, unanswered, Config{}).Run(ctx, &fakeAdapter{snap: testSnapshot()}, req)
	if r.ReservedMicroUSD != 10 || len(store.usages) != 1 || store.usages[0].Status != "unknown" || store.usages[0].ReservedMicroUSD != 10 {
		t.Fatalf("possibly charged call: result=%+v usage=%+v", r, store.usages)
	}
}
