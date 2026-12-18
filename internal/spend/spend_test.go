package spend

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// ledger is the usage ledger: what each call cost, by the time it was
// recorded and the question it was made for.
type ledger struct {
	mu    sync.Mutex
	calls []call
	err   error
}

type call struct {
	at       time.Time
	question string
	cost     int64
}

func (l *ledger) record(at time.Time, question string, cost int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, call{at, question, cost})
}

func (l *ledger) SpendSince(_ context.Context, t time.Time) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil {
		return 0, l.err
	}
	var total int64
	for _, c := range l.calls {
		if !c.at.Before(t) {
			total += c.cost
		}
	}
	return total, nil
}

func (l *ledger) QuestionSpend(_ context.Context, question string) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil {
		return 0, l.err
	}
	var total int64
	for _, c := range l.calls {
		if c.question == question {
			total += c.cost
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

// A question gets calls until what the ledger recorded for it reaches its
// limit, in whichever job they came: the call that reaches it is sent, so a
// question may end a little past its limit, and estimates do not count.
func TestAQuestionStopsOnceItHasCostItsLimit(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.Local)
	book := &ledger{}
	w := New(book)
	w.now = func() time.Time { return now }

	// No limits: nothing is refused.
	hold, err := w.Reserve(ctx, "level:a/1/x", 1<<40)
	if err != nil || hold == nil {
		t.Fatalf("reserve without limits: %v %v", hold, err)
	}
	hold.Release()

	w.SetLimits(500, 0)
	// An estimate far over the limit does not stop the first call.
	first, err := w.Reserve(ctx, "level:a/1/x", 5000)
	if err != nil {
		t.Fatalf("first call: %v", err)
	}
	book.record(now, "level:a/1/x", 300)
	first.Release()
	// 300 of 500: one more call, which takes the question past its limit.
	second, err := w.Reserve(ctx, "level:a/1/x", 5000)
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	book.record(now, "level:a/1/x", 250)
	second.Release()
	if _, err := w.Reserve(ctx, "level:a/1/x", 1); limitScope(t, err) != ScopeQuestion {
		t.Fatalf("the question went on past its limit: %v", err)
	}
	// Another question, and a call for no question, are not stopped by it.
	if _, err := w.Reserve(ctx, "level:a/1/y", 1); err != nil {
		t.Fatalf("another question: %v", err)
	}
	if _, err := w.Reserve(ctx, "", 1); err != nil {
		t.Fatalf("no question: %v", err)
	}
	// A higher limit lets the question go on, at once.
	w.SetLimits(1000, 0)
	if _, err := w.Reserve(ctx, "level:a/1/x", 1); err != nil {
		t.Fatalf("after raising the limit: %v", err)
	}
	w.SetLimits(0, 0)
	if _, err := w.Reserve(ctx, "level:a/1/x", 1); err != nil {
		t.Fatalf("without a limit: %v", err)
	}
}

// The calls of a month together spend at most the month's limit: calls under
// way count at their estimate until the ledger records them, and what earlier
// calls recorded this month counts too.
func TestCallsStayWithinTheMonthsLimit(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local)
	book := &ledger{calls: []call{
		{now.AddDate(0, -1, 0), "level:a/1/x", 900}, // last month does not count
		{now.Add(-time.Hour), "level:a/1/x", 300},   // earlier this month does
	}}
	w := New(book)
	w.now = func() time.Time { return now }
	w.SetLimits(0, 2000)
	a, err := w.Reserve(ctx, "level:a/1/y", 600)
	if err != nil {
		t.Fatal(err)
	}
	// 300 earlier and 600 under way: 1100 is left.
	if _, err := w.Reserve(ctx, "level:a/1/z", 1101); limitScope(t, err) != ScopeMonth {
		t.Fatalf("passed the month: %v", err)
	}
	b, err := w.Reserve(ctx, "level:a/1/z", 1100)
	if err != nil {
		t.Fatalf("within the month: %v", err)
	}
	summary, err := w.Summary(ctx)
	if err != nil || summary.Spent != 2000 || summary.QuestionLimit != 0 || summary.MonthLimit != 2000 {
		t.Fatalf("summary %+v %v", summary, err)
	}
	// The call cost less than expected: the rest is free again once the ledger
	// has it; releasing twice counts once.
	book.record(now, "level:a/1/y", 200)
	a.Release()
	a.Release()
	b.Release()
	if summary, _ := w.Summary(ctx); summary.Spent != 500 {
		t.Fatalf("spent %d, want 500", summary.Spent)
	}
	// A lower limit applies to the next call.
	w.SetLimits(0, 500)
	if _, err := w.Reserve(ctx, "", 1); limitScope(t, err) != ScopeMonth {
		t.Fatalf("the lower month limit did not apply: %v", err)
	}
	// A new month starts from what the ledger has for it.
	now = now.AddDate(0, 1, 0)
	if _, err := w.Reserve(ctx, "", 500); err != nil {
		t.Fatalf("new month: %v", err)
	}
}

// A limit cannot be checked without the ledger, so a call is not sent;
// without limits the ledger is not needed.
func TestAnUnreadableLedgerStopsCallsOnlyUnderALimit(t *testing.T) {
	ctx := context.Background()
	book := &ledger{err: errors.New("disk")}
	w := New(book)
	hold, err := w.Reserve(ctx, "level:a/1/x", 10)
	if err != nil {
		t.Fatalf("no limits: %v", err)
	}
	hold.Release()
	for _, limits := range [][2]int64{{1000, 0}, {0, 5000}} {
		w.SetLimits(limits[0], limits[1])
		if _, err := w.Reserve(ctx, "level:a/1/x", 10); err == nil || errors.As(err, new(*LimitError)) {
			t.Fatalf("limits %v: want the ledger's error, got %v", limits, err)
		}
	}
	if w.reserved != 0 {
		t.Fatalf("refused calls kept %d reserved", w.reserved)
	}
}

// slowLedger keeps its first read waiting until let is closed.
type slowLedger struct {
	ledger
	once         sync.Once
	reading, let chan struct{}
}

func (l *slowLedger) wait() {
	first := false
	l.once.Do(func() { first = true })
	if first {
		close(l.reading)
		<-l.let
	}
}

func (l *slowLedger) SpendSince(ctx context.Context, t time.Time) (int64, error) {
	l.wait()
	return l.ledger.SpendSince(ctx, t)
}

func (l *slowLedger) QuestionSpend(ctx context.Context, question string) (int64, error) {
	l.wait()
	return l.ledger.QuestionSpend(ctx, question)
}

// soon fails the test when f does not return at once.
func soon(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("%s waited for another call's read of the ledger", what)
	}
}

// A slow read of the ledger holds up no other call: while one call waits on
// it, others are checked and end, the limits change and the settings page
// reads the month. Calls checked at the same time still stay within the
// month's limit together.
func TestASlowLedgerHoldsUpNoOtherCall(t *testing.T) {
	ctx := context.Background()
	book := &slowLedger{reading: make(chan struct{}), let: make(chan struct{})}
	var once sync.Once
	let := func() { once.Do(func() { close(book.let) }) }
	defer let()
	w := New(book)
	w.SetLimits(0, 1000)
	type reserved struct {
		hold *Hold
		err  error
	}
	slow := make(chan reserved, 1)
	go func() {
		hold, err := w.Reserve(ctx, "level:a/1/x", 600)
		slow <- reserved{hold, err}
	}()
	<-book.reading

	// 600 is under way: 600 more could pass the limit, 400 cannot.
	var err error
	soon(t, "a call", func() { _, err = w.Reserve(ctx, "level:a/1/y", 600) })
	if limitScope(t, err) != ScopeMonth {
		t.Fatalf("passed the month: %v", err)
	}
	var hold *Hold
	soon(t, "a call", func() { hold, err = w.Reserve(ctx, "level:a/1/z", 400) })
	if err != nil {
		t.Fatalf("within the month: %v", err)
	}
	var summary Summary
	soon(t, "the settings page", func() { summary, err = w.Summary(ctx) })
	if err != nil || summary.Spent != 1000 {
		t.Fatalf("summary %+v %v", summary, err)
	}
	soon(t, "a call ending", hold.Release)
	soon(t, "a change of the limits", func() { w.SetLimits(0, 2000) })

	let()
	got := <-slow
	if got.err != nil || got.hold == nil {
		t.Fatalf("the slow call: %v", got.err)
	}
	got.hold.Release()
	if w.reserved != 0 {
		t.Fatalf("%d still reserved", w.reserved)
	}
}

// Code that calls the model finds the wallet in its context; without one it
// reserves nothing.
func TestTheWalletTravelsInTheContext(t *testing.T) {
	ctx := context.Background()
	if From(ctx) != nil {
		t.Fatal("a wallet out of nowhere")
	}
	var none *Wallet
	hold, err := none.Reserve(ctx, "level:a/1/x", 1<<40)
	if hold != nil || err != nil {
		t.Fatalf("nil wallet: %v %v", hold, err)
	}
	hold.Release()
	book := &ledger{calls: []call{{time.Now(), "level:a/1/x", 5}}}
	w := New(book)
	w.SetLimits(5, 0)
	if From(With(ctx, w)) != w {
		t.Fatal("the wallet did not travel")
	}
	if _, err := From(With(ctx, w)).Reserve(ctx, "level:a/1/x", 1); limitScope(t, err) != ScopeQuestion {
		t.Fatalf("limit through the context: %v", err)
	}
	if (&LimitError{Scope: ScopeMonth}).Reason() != "spend_limit_month" || (&LimitError{Scope: ScopeQuestion}).Reason() != "spend_limit_question" {
		t.Fatal("reasons")
	}
	if !IsLimitReason("spend_limit_question") || !IsLimitReason("spend_limit_month") || IsLimitReason("spend_limit_task") || IsLimitReason("budget_exhausted") {
		t.Fatal("limit reasons")
	}
}

func TestMonthStartIsInTheLocalZone(t *testing.T) {
	zone := time.FixedZone("CST", 8*3600)
	got := MonthStart(time.Date(2026, 12, 1, 3, 0, 0, 0, zone))
	if !got.Equal(time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC)) {
		t.Fatalf("month start %v", got)
	}
}
