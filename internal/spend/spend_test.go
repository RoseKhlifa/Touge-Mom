package spend

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// ledger is the usage ledger: what each call cost, by the time it was recorded.
type ledger struct {
	mu    sync.Mutex
	calls map[time.Time]int64
	err   error
}

func (l *ledger) record(at time.Time, cost int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls[at] += cost
}

func (l *ledger) since(_ context.Context, t time.Time) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil {
		return 0, l.err
	}
	var total int64
	for at, cost := range l.calls {
		if !at.Before(t) {
			total += cost
		}
	}
	return total, nil
}

func limitScope(t *testing.T, err error) string {
	t.Helper()
	var limit *LimitError
	if !errors.As(err, &limit) {
		t.Fatalf("want a limit, got %v", err)
	}
	return limit.Scope
}

// A job spends at most its limit, and the jobs of a month together at most
// the month's: calls under way count, what they cost replaces what they were
// expected to cost, and what earlier runs recorded this month counts too.
func TestCallsStayWithinTheJobsAndTheMonthsLimit(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local)
	book := &ledger{calls: map[time.Time]int64{
		now.AddDate(0, -1, 0): 900, // last month does not count
		now.Add(-time.Hour):   300, // an earlier run this month does
	}}
	month := NewMonth(book.since)
	month.now = func() time.Time { return now }

	// No limits: nothing is refused.
	free := month.Start()
	hold, err := free.Reserve(ctx, 5000)
	if err != nil || hold == nil {
		t.Fatalf("reserve without limits: %v %v", hold, err)
	}
	hold.Settle(0, true)

	month.SetLimits(1000, 2000)
	one, two := month.Start(), month.Start()
	a, err := one.Reserve(ctx, 600)
	if err != nil {
		t.Fatal(err)
	}
	// The job's limit counts its call under way.
	if _, err := one.Reserve(ctx, 500); limitScope(t, err) != ScopeTask {
		t.Fatalf("job one passed its limit: %v", err)
	}
	// The call cost less than expected: the rest is free again.
	book.record(now, 200)
	a.Settle(200, true)
	b, err := one.Reserve(ctx, 800)
	if err != nil {
		t.Fatalf("job one after a cheap call: %v", err)
	}
	// The month: 300 earlier, 200 recorded, 800 under way; 700 is left.
	if _, err := two.Reserve(ctx, 701); limitScope(t, err) != ScopeMonth {
		t.Fatalf("job two passed the month: %v", err)
	}
	c, err := two.Reserve(ctx, 700)
	if err != nil {
		t.Fatalf("job two within the month: %v", err)
	}
	summary, err := month.Summary(ctx)
	if err != nil || summary.Spent != 2000 || summary.TaskLimit != 1000 || summary.MonthLimit != 2000 {
		t.Fatalf("summary %+v %v", summary, err)
	}
	// A call whose cost is unknown counts at least what it reserved; settling
	// twice counts once; a call never sent costs nothing.
	book.record(now, 800)
	b.Settle(10, false)
	b.Settle(10, false)
	if _, err := one.Reserve(ctx, 1); limitScope(t, err) != ScopeTask {
		t.Fatalf("job one forgot its unknown call: %v", err)
	}
	c.Settle(0, true)
	if summary, _ := month.Summary(ctx); summary.Spent != 1300 {
		t.Fatalf("spent %d, want 1300", summary.Spent)
	}

	// A job keeps the task limit it started with; the month's applies at once.
	month.SetLimits(0, 1300)
	if _, err := one.Reserve(ctx, 1); limitScope(t, err) != ScopeTask {
		t.Fatalf("job one lost its limit: %v", err)
	}
	if _, err := month.Start().Reserve(ctx, 1); limitScope(t, err) != ScopeMonth {
		t.Fatalf("the lower month limit did not apply: %v", err)
	}
	// A new month starts from what the ledger has for it.
	now = now.AddDate(0, 1, 0)
	if _, err := month.Start().Reserve(ctx, 1300); err != nil {
		t.Fatalf("new month: %v", err)
	}
}

// The month's limit cannot be checked without the ledger, so a call is not
// sent; without a month limit the ledger is not needed.
func TestAnUnreadableLedgerStopsCallsOnlyUnderAMonthLimit(t *testing.T) {
	ctx := context.Background()
	book := &ledger{calls: map[time.Time]int64{}, err: errors.New("disk")}
	month := NewMonth(book.since)
	month.SetLimits(1000, 0)
	hold, err := month.Start().Reserve(ctx, 10)
	if err != nil {
		t.Fatalf("task limit only: %v", err)
	}
	hold.Settle(10, true)
	month.SetLimits(1000, 5000)
	if _, err := month.Start().Reserve(ctx, 10); err == nil || errors.As(err, new(*LimitError)) {
		t.Fatalf("want the ledger's error, got %v", err)
	}
}

// Code that calls the model finds the job's wallet in its context; without
// one it reserves nothing.
func TestTheWalletTravelsInTheContext(t *testing.T) {
	ctx := context.Background()
	if job := JobFrom(ctx); job != nil {
		t.Fatal("a wallet out of nowhere")
	}
	var none *Job
	hold, err := none.Reserve(ctx, 1<<40)
	if hold != nil || err != nil {
		t.Fatalf("nil wallet: %v %v", hold, err)
	}
	hold.Settle(1, false)
	month := NewMonth(func(context.Context, time.Time) (int64, error) { return 0, nil })
	month.SetLimits(5, 0)
	job := month.Start()
	if JobFrom(WithJob(ctx, job)) != job {
		t.Fatal("the wallet did not travel")
	}
	if _, err := JobFrom(WithJob(ctx, job)).Reserve(ctx, 6); limitScope(t, err) != ScopeTask {
		t.Fatalf("limit through the context: %v", err)
	}
	if (&LimitError{Scope: ScopeMonth}).Reason() != "spend_limit_month" || (&LimitError{Scope: ScopeTask}).Reason() != "spend_limit_task" {
		t.Fatal("reasons")
	}
}

func TestMonthStartIsInTheLocalZone(t *testing.T) {
	zone := time.FixedZone("CST", 8*3600)
	got := MonthStart(time.Date(2026, 12, 1, 3, 0, 0, 0, zone))
	if !got.Equal(time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC)) {
		t.Fatalf("month start %v", got)
	}
}
