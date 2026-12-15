package web

import (
	"context"
	"errors"
	"testing"
	"time"

	"educoder-cli/internal/spend"
)

// With the student's spending limits (the desktop client), every job carries
// the wallet with the limits in force, and the month's spending and the calls
// by question can be read for the settings page. The hosted service has no
// limits.
func TestTheStudentsSpendingLimitsGoWithEveryJob(t *testing.T) {
	for _, name := range []string{"DEEPSEEK_API_KEY_FILE", "DEEPSEEK_API_KEY", "DEEPSEEK_BASE_URL"} {
		t.Setenv(name, "")
	}
	ctx := context.Background()
	open := func(limits bool) *JobRuntime {
		t.Helper()
		cfg := DefaultConfig()
		cfg.DataDir, cfg.SpendLimits = t.TempDir(), limits
		runtime, err := NewJobRuntime(cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			closing, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			_ = runtime.Close(closing)
		})
		return runtime
	}

	hosted := open(false)
	hosted.SetSpendLimits(1, 1)
	if spend.From(hosted.jobContext(ctx)) != nil {
		t.Fatal("a hosted job got a wallet")
	}
	if _, err := hosted.Spending(ctx); err == nil {
		t.Fatal("the hosted service reports spending limits")
	}

	desktop := open(true)
	desktop.SetSpendLimits(100, 1000)
	wallet := spend.From(desktop.jobContext(ctx))
	if wallet == nil {
		t.Fatal("a desktop job has no wallet")
	}
	var limit *spend.LimitError
	if _, err := wallet.Reserve(ctx, "level:c/1/g", 1001); !errors.As(err, &limit) || limit.Scope != spend.ScopeMonth {
		t.Fatalf("month limit: %v", err)
	}
	hold, err := wallet.Reserve(ctx, "level:c/1/g", 60)
	if err != nil {
		t.Fatal(err)
	}
	summary, err := desktop.Spending(ctx)
	if err != nil || summary.QuestionLimit != 100 || summary.MonthLimit != 1000 || summary.Spent != 60 {
		t.Fatalf("summary %+v %v", summary, err)
	}
	hold.Release()
	// Every job shares the one wallet: a new limit applies to the next call.
	desktop.SetSpendLimits(0, 0)
	if hold, err := spend.From(desktop.jobContext(ctx)).Reserve(ctx, "level:c/1/g", 5000); err != nil {
		t.Fatalf("no limits: %v", err)
	} else {
		hold.Release()
	}
	if log, err := desktop.SpendByQuestion(ctx, 10); err != nil || len(log) != 0 {
		t.Fatalf("an empty ledger lists %+v %v", log, err)
	}

	for _, code := range []string{"spend_limit_question", "spend_limit_month", "spend_limit_task"} {
		if got := consumerReason(code); got != code {
			t.Fatalf("%s is published as %q", code, got)
		}
	}
}
