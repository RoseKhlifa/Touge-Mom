// Package spend keeps model spending within the limits a student sets in the
// desktop client: at most so much for one question (one level of a homework,
// or one exam paper) and for one calendar month.
//
// A question's limit counts what the usage ledger recorded for the question,
// over every job that worked on it: a question that has cost its limit gets no
// more calls, so its last call may take it a little past the limit. The
// month's limit is strict: each call reserves its estimated cost before it is
// sent and holds it until the ledger records the call, so calls running at
// the same time cannot pass the limit together. Estimates are upper bounds,
// several times what a call usually costs, which is why the question's limit
// does not hold its calls to them.
//
// A job carries the wallet in its context (With); code that calls the model
// reserves through From(ctx). Without a wallet, as in the hosted service,
// nothing is reserved or refused.
package spend

import (
	"context"
	"sync"
	"time"
)

// LimitError says that a call was not sent because of a limit.
type LimitError struct {
	// Scope is ScopeQuestion or ScopeMonth.
	Scope string
	// LimitMicroUSD is the limit in micro-USD.
	LimitMicroUSD int64
}

func (e *LimitError) Error() string {
	if e.Scope == ScopeMonth {
		return "达到本月的模型花费上限"
	}
	return "这道题的模型花费到了每题上限"
}

// Reason is the stop reason a run records when this limit refused a call.
func (e *LimitError) Reason() string { return "spend_limit_" + e.Scope }

// The scopes of a LimitError.
const (
	ScopeQuestion = "question"
	ScopeMonth    = "month"
)

// IsLimitReason reports whether a stop reason is a spending limit's.
func IsLimitReason(reason string) bool {
	return reason == "spend_limit_"+ScopeQuestion || reason == "spend_limit_"+ScopeMonth
}

// Ledger reads what the recorded calls cost, a call whose cost is not known
// counting at least its reservation (questionbank.Store).
type Ledger interface {
	// SpendSince totals the calls recorded since a time.
	SpendSince(ctx context.Context, since time.Time) (int64, error)
	// QuestionSpend totals the calls recorded for a question.
	QuestionSpend(ctx context.Context, question string) (int64, error)
}

// Wallet holds the limits and the calls under way.
type Wallet struct {
	mu     sync.Mutex
	ledger Ledger
	now    func() time.Time
	// Limits in micro-USD; zero is no limit.
	question, month int64
	// reserved is what calls sent and not yet recorded may cost.
	reserved int64
}

// New returns a wallet without any limit set.
func New(ledger Ledger) *Wallet {
	return &Wallet{ledger: ledger, now: time.Now}
}

// SetLimits replaces the limits, in micro-USD, from the next call on; zero is
// no limit.
func (w *Wallet) SetLimits(question, month int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.question, w.month = max(question, 0), max(month, 0)
}

// MonthStart is the first instant of the calendar month of t, in t's zone.
func MonthStart(t time.Time) time.Time {
	y, mo, _ := t.Date()
	return time.Date(y, mo, 1, 0, 0, 0, 0, t.Location())
}

// Summary is the state the settings page shows.
type Summary struct {
	// QuestionLimit and MonthLimit are in micro-USD; zero is no limit.
	QuestionLimit, MonthLimit int64
	// Spent is what the calls recorded this month cost, and the calls under
	// way may cost.
	Spent int64
}

// Summary reads this month's spending.
func (w *Wallet) Summary(ctx context.Context) (Summary, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	spent, err := w.spentLocked(ctx)
	return Summary{QuestionLimit: w.question, MonthLimit: w.month, Spent: spent}, err
}

func (w *Wallet) spentLocked(ctx context.Context) (int64, error) {
	recorded, err := w.ledger.SpendSince(ctx, MonthStart(w.now()))
	if err != nil {
		return 0, err
	}
	return recorded + w.reserved, nil
}

// Reserve claims the estimated cost of one call about to be sent for a
// question ("" when the call is for none). It fails with a *LimitError when
// the question has cost its limit or when the call could take the month's
// spending past its limit, or with the ledger's error when what a limit counts
// cannot be read. A nil Wallet reserves nothing and never fails.
func (w *Wallet) Reserve(ctx context.Context, question string, estimate int64) (*Hold, error) {
	if w == nil {
		return nil, nil
	}
	estimate = max(estimate, 0)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.question > 0 && question != "" {
		spent, err := w.ledger.QuestionSpend(ctx, question)
		if err != nil {
			return nil, err
		}
		if spent >= w.question {
			return nil, &LimitError{Scope: ScopeQuestion, LimitMicroUSD: w.question}
		}
	}
	if w.month > 0 {
		// Rows recorded but not yet released count twice, briefly: the check
		// errs on the side of the limit.
		spent, err := w.spentLocked(ctx)
		if err != nil {
			return nil, err
		}
		if spent+estimate > w.month {
			return nil, &LimitError{Scope: ScopeMonth, LimitMicroUSD: w.month}
		}
	}
	w.reserved += estimate
	return &Hold{w: w, amount: estimate}, nil
}

// Hold is the reservation of one call.
type Hold struct {
	w      *Wallet
	amount int64
	done   bool
}

// Release ends the reservation. Call it once the ledger records the call, or
// when the call was never sent. A nil Hold does nothing, and only the first
// Release counts.
func (h *Hold) Release() {
	if h == nil {
		return
	}
	w := h.w
	w.mu.Lock()
	defer w.mu.Unlock()
	if h.done {
		return
	}
	h.done = true
	w.reserved -= h.amount
}

type walletKey struct{}

// With returns ctx carrying the wallet.
func With(ctx context.Context, w *Wallet) context.Context {
	return context.WithValue(ctx, walletKey{}, w)
}

// From returns the wallet ctx carries, or nil.
func From(ctx context.Context) *Wallet {
	w, _ := ctx.Value(walletKey{}).(*Wallet)
	return w
}
