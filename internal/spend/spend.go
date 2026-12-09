// Package spend keeps model spending within the limits a student sets in the
// desktop client: at most so much for one job (a task) and for one calendar
// month. Each model call reserves its estimated cost before it is sent and
// settles to what it cost after, so calls running at the same time cannot pass
// a limit together.
//
// A job carries its wallet (Job) in its context; code that calls the model
// reserves through JobFrom(ctx). Without a wallet, as in the hosted service,
// nothing is reserved or refused.
package spend

import (
	"context"
	"sync"
	"time"
)

// LimitError says that a call was not sent because it could take spending past
// a limit.
type LimitError struct {
	// Scope is "task" for the job's own limit or "month" for the month's.
	Scope string
	// LimitMicroUSD is the limit in micro-USD.
	LimitMicroUSD int64
}

func (e *LimitError) Error() string {
	if e.Scope == ScopeMonth {
		return "达到本月的模型花费上限"
	}
	return "达到每次任务的模型花费上限"
}

// Reason is the stop reason a run records when this limit refused a call.
func (e *LimitError) Reason() string { return "spend_limit_" + e.Scope }

// The scopes of a LimitError.
const (
	ScopeTask  = "task"
	ScopeMonth = "month"
)

// IsLimitReason reports whether a stop reason is a spending limit's.
func IsLimitReason(reason string) bool {
	return reason == "spend_limit_"+ScopeTask || reason == "spend_limit_"+ScopeMonth
}

// Month holds the limits and the calls of every job under way. What earlier
// calls of the month cost comes from the usage ledger, which records each call
// before it settles here.
type Month struct {
	mu sync.Mutex
	// recorded totals the ledger since a time, counting a call of unknown cost
	// at least at its reservation.
	recorded func(ctx context.Context, since time.Time) (int64, error)
	now      func() time.Time
	// Limits in micro-USD; zero is no limit.
	task, month int64
	// reserved is what calls sent and not yet settled may cost.
	reserved int64
}

// NewMonth returns limits without any limit set. recorded totals the usage
// ledger since a time.
func NewMonth(recorded func(ctx context.Context, since time.Time) (int64, error)) *Month {
	return &Month{recorded: recorded, now: time.Now}
}

// SetLimits replaces the limits, in micro-USD; zero is no limit. A job keeps
// the task limit it started with; the month's applies to the next call.
func (m *Month) SetLimits(task, month int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.task, m.month = max(task, 0), max(month, 0)
}

// Start returns the wallet of a job starting now.
func (m *Month) Start() *Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	return &Job{m: m, limit: m.task}
}

// MonthStart is the first instant of the calendar month of t, in t's zone.
func MonthStart(t time.Time) time.Time {
	y, mo, _ := t.Date()
	return time.Date(y, mo, 1, 0, 0, 0, 0, t.Location())
}

// Summary is the state the settings page shows.
type Summary struct {
	// TaskLimit and MonthLimit are in micro-USD; zero is no limit.
	TaskLimit, MonthLimit int64
	// Spent is what the calls recorded this month cost, and the calls under
	// way may cost.
	Spent int64
}

// Summary reads this month's spending.
func (m *Month) Summary(ctx context.Context) (Summary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	spent, err := m.spentLocked(ctx)
	return Summary{TaskLimit: m.task, MonthLimit: m.month, Spent: spent}, err
}

func (m *Month) spentLocked(ctx context.Context) (int64, error) {
	recorded, err := m.recorded(ctx, MonthStart(m.now()))
	if err != nil {
		return 0, err
	}
	return recorded + m.reserved, nil
}

// Job is the wallet of one job.
type Job struct {
	m     *Month
	limit int64
	// spent and reserved are guarded by m.mu.
	spent, reserved int64
}

// Reserve claims the estimated cost of one call about to be sent. It fails
// with a *LimitError when the call could take the job's or the month's
// spending past its limit, or with the ledger's error when the month's
// spending cannot be read while a month limit is set. A nil Job reserves
// nothing and never fails.
func (j *Job) Reserve(ctx context.Context, estimate int64) (*Hold, error) {
	if j == nil {
		return nil, nil
	}
	estimate = max(estimate, 0)
	m := j.m
	m.mu.Lock()
	defer m.mu.Unlock()
	if j.limit > 0 && j.spent+j.reserved+estimate > j.limit {
		return nil, &LimitError{Scope: ScopeTask, LimitMicroUSD: j.limit}
	}
	if m.month > 0 {
		// Rows written but not yet settled count twice, briefly: the check
		// errs on the side of the limit.
		spent, err := m.spentLocked(ctx)
		if err != nil {
			return nil, err
		}
		if spent+estimate > m.month {
			return nil, &LimitError{Scope: ScopeMonth, LimitMicroUSD: m.month}
		}
	}
	j.reserved += estimate
	m.reserved += estimate
	return &Hold{j: j, amount: estimate}, nil
}

// Hold is the reservation of one call.
type Hold struct {
	j      *Job
	amount int64
	done   bool
}

// Settle replaces the reservation with what the call cost; a cost that is not
// known counts at least the reservation. Call it after the ledger records the
// call, or with zero when the call was never sent. A nil Hold does nothing,
// and only the first Settle counts.
func (h *Hold) Settle(cost int64, known bool) {
	if h == nil {
		return
	}
	m := h.j.m
	m.mu.Lock()
	defer m.mu.Unlock()
	if h.done {
		return
	}
	h.done = true
	if !known {
		cost = max(cost, h.amount)
	}
	h.j.reserved -= h.amount
	m.reserved -= h.amount
	h.j.spent += max(cost, 0)
}

type jobKey struct{}

// WithJob returns ctx carrying the job's wallet.
func WithJob(ctx context.Context, job *Job) context.Context {
	return context.WithValue(ctx, jobKey{}, job)
}

// JobFrom returns the wallet ctx carries, or nil.
func JobFrom(ctx context.Context) *Job {
	job, _ := ctx.Value(jobKey{}).(*Job)
	return job
}
