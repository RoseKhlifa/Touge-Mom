package localapp

import (
	"context"
	"time"
)

// The student's spending limits and spending are shown in yuan and kept as
// whole fen (0.01 yuan). Model prices are in US dollars (internal/answer) and
// are converted at a fixed fenPerDollar. DeepSeek bills Chinese accounts in
// yuan at about that rate and the prices are peak estimates, so the amounts
// are approximate and err on the high side.
const (
	fenPerDollar = 720
	// defaultTaskSpendLimitFen applies until the student sets the limit:
	// 15 yuan, about the hosted service's ceiling for one course job.
	defaultTaskSpendLimitFen = 1500
	// maxSpendLimitFen bounds what the settings accept: 10000 yuan.
	maxSpendLimitFen = 1_000_000
)

func validSpendLimit(fen int64) bool { return fen >= 0 && fen <= maxSpendLimitFen }

// fenToMicroUSD rounds down: a limit never comes out higher than set.
func fenToMicroUSD(fen int64) int64 { return fen * 1_000_000 / fenPerDollar }

// microUSDToFen rounds up: spending never shows lower than estimated.
func microUSDToFen(micro int64) int64 {
	if micro <= 0 {
		return 0
	}
	return (micro*fenPerDollar + 999_999) / 1_000_000
}

type spendingView struct {
	// TaskLimitFen and MonthLimitFen are the limits; zero is no limit.
	TaskLimitFen  int64 `json:"task_limit_fen"`
	MonthLimitFen int64 `json:"month_limit_fen"`
	// MonthSpentFen is the model's estimated cost this month so far, calls
	// under way included; absent when it cannot be read.
	MonthSpentFen *int64 `json:"month_spent_fen,omitempty"`
}

func (a *App) applySpendLimits(s settings) {
	a.runtime.SetSpendLimits(fenToMicroUSD(s.TaskSpendLimitFen), fenToMicroUSD(s.MonthSpendLimitFen))
}

func (a *App) spending(s settings) spendingView {
	view := spendingView{TaskLimitFen: s.TaskSpendLimitFen, MonthLimitFen: s.MonthSpendLimitFen}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if summary, err := a.runtime.Spending(ctx); err == nil {
		fen := microUSDToFen(summary.Spent)
		view.MonthSpentFen = &fen
	}
	return view
}
