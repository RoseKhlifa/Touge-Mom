package taskservice

import (
	"context"
	"testing"
	"time"

	"educoder-cli/internal/educoder"
	"educoder-cli/internal/questionbank"
	"educoder-cli/internal/solver"
	"educoder-cli/internal/spend"
)

// fixedLedger says what the month and every question have cost so far.
type fixedLedger struct{ month, question int64 }

func (l fixedLedger) SpendSince(context.Context, time.Time) (int64, error) { return l.month, nil }
func (l fixedLedger) QuestionSpend(context.Context, string) (int64, error) { return l.question, nil }

func wallet(ledger spend.Ledger, question, month int64) *spend.Wallet {
	w := spend.New(ledger)
	w.SetLimits(question, month)
	return w
}

// The student's spending limits stop an objective level before the model is
// called and name the limit; a call they allow is recorded for the level,
// under its name in the spending log.
func TestSpendingLimitsStopObjectiveLevelsBeforeTheModel(t *testing.T) {
	// The month: earlier runs recorded 970 of 1000, the call would need 50.
	client, submits := objectiveServer(t, `"13.3"`, false)
	p := &fakeProvider{estimated: 50}
	ctx := spend.With(context.Background(), wallet(fixedLedger{month: 970}, 0, 1000))
	r, e := New(bank(t), p, Config{BudgetMicroUSD: 100}).Run(ctx, client, req(solver.ModeSubmit), nil)
	if e != nil || r.Status != "budget_exhausted" || r.ReasonCode != "spend_limit_month" || p.objectiveCalls.Load() != 0 || submits.Load() != 0 {
		t.Fatalf("month: r=%+v e=%v calls=%d", r, e, p.objectiveCalls.Load())
	}

	// The level has cost its limit already: nothing is sent.
	client, submits = objectiveServer(t, `"13.3"`, false)
	p = &fakeProvider{estimated: 50}
	ctx = spend.With(context.Background(), wallet(fixedLedger{question: 60}, 60, 0))
	r, e = New(bank(t), p, Config{BudgetMicroUSD: 100}).Run(ctx, client, req(solver.ModeSubmit), nil)
	if e != nil || r.Status != "budget_exhausted" || r.ReasonCode != "spend_limit_question" || p.objectiveCalls.Load() != 0 || submits.Load() != 0 {
		t.Fatalf("question: r=%+v e=%v calls=%d", r, e, p.objectiveCalls.Load())
	}

	// Under its limit the call goes, though its estimate would pass it, and
	// the ledger has it for the level.
	client, submits = objectiveServer(t, `"13.3"`, false)
	p = &fakeProvider{estimated: 50}
	store := bank(t)
	ctx = spend.With(context.Background(), wallet(store, 10, 0))
	r, e = New(store, p, Config{BudgetMicroUSD: 100}).Run(ctx, client, req(solver.ModeSubmit), nil)
	if e != nil || r.Status != "passed" || p.objectiveCalls.Load() != 1 || submits.Load() != 1 {
		t.Fatalf("allowed: r=%+v e=%v", r, e)
	}
	level := req(solver.ModeSubmit)
	question := questionbank.LevelQuestion(level.Course, level.HomeworkID, level.Game)
	if spent, err := store.QuestionSpend(context.Background(), question); err != nil || spent != r.CostMicroUSD || spent == 0 {
		t.Fatalf("level spent %d (%v), run cost %d", spent, err, r.CostMicroUSD)
	}
	log, err := store.SpendByQuestion(context.Background(), 10)
	if err != nil || len(log) != 1 || log[0].Question != question || log[0].Title != "choice" || len(log[0].Calls) != 1 || !log[0].Passed {
		t.Fatalf("log %+v %v", log, err)
	}
}

// An exercise stops the same way, with the limit as its reason; its calls
// are recorded for the paper.
func TestSpendingLimitsStopExercisesBeforeTheModel(t *testing.T) {
	p := &exerciseModel{}
	s := exerciseService(t, p)
	x := &exerciseFake{paper: syntheticExercisePaper()}
	ctx := spend.With(context.Background(), wallet(fixedLedger{question: 9}, 9, 0))
	r, e := s.runExercise(ctx, x, exerciseReq(), nil)
	if e != nil || r.Status != "budget_exhausted" || r.ReasonCode != "spend_limit_question" || p.calls != 0 || x.saves != 0 || x.commits != 0 {
		t.Fatalf("result=%+v err=%v calls=%d", r, e, p.calls)
	}
}

// A homework names the limit as the reason it stopped, and goes on to the
// next level where the platform allows it: the bank may answer that one for
// free, and the level's limit is its own. The run's own budget still stops
// the homework.
func TestASpendingLimitLetsTheHomeworkGoOn(t *testing.T) {
	trueValue := true
	task := &educoder.Task{SkipLevel: &trueValue}
	task.Shixun.TaskPass = &trueValue
	for _, reason := range []string{"spend_limit_question", "spend_limit_month"} {
		limited := &Result{Status: "budget_exhausted", ReasonCode: reason}
		if got := batchFailureReason(limited, nil); got != reason {
			t.Fatalf("reason %q", got)
		}
		if !mayContinueAfterLevel(task, limited, nil) {
			t.Fatalf("%s stopped the homework", reason)
		}
		if deterministicHomeworkFailure(reason) {
			t.Fatalf("%s must not pause the homework for a day", reason)
		}
	}
	if mayContinueAfterLevel(task, &Result{Status: "budget_exhausted"}, nil) {
		t.Fatal("the run's own budget no longer stops the homework")
	}
}

// Under the student's limits the service's own budgets step aside: a run, a
// homework and a course get far more than any question needs, and the course
// keeps room for its homeworks to run at once.
func TestTheStudentsLimitsReplaceTheServiceBudgets(t *testing.T) {
	plain := New(bank(t), nil, Config{})
	if plain.cfg.BudgetMicroUSD != 50000 || plain.homeworkBudget() != batchBudgetMicroUSD {
		t.Fatalf("hosted budgets %d %d", plain.cfg.BudgetMicroUSD, plain.homeworkBudget())
	}
	student := New(bank(t), nil, Config{StudentLimits: true, BudgetMicroUSD: 100})
	if student.cfg.BudgetMicroUSD != studentLimitsBudgetMicroUSD || student.homeworkBudget() != studentLimitsBudgetMicroUSD {
		t.Fatalf("student budgets %d %d", student.cfg.BudgetMicroUSD, student.homeworkBudget())
	}
}
