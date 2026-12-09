package web

import (
	"context"
	"errors"
	"testing"
	"time"

	"educoder-cli/internal/spend"
)

// With the student's spending limits (the desktop client), every job carries
// a wallet with the task limit in force as it starts, and the month's
// spending can be read for the settings page. The hosted service has neither.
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
	if spend.JobFrom(hosted.jobContext(ctx)) != nil {
		t.Fatal("a hosted job got a wallet")
	}
	if _, err := hosted.Spending(ctx); err == nil {
		t.Fatal("the hosted service reports spending limits")
	}

	desktop := open(true)
	desktop.SetSpendLimits(100, 1000)
	job := spend.JobFrom(desktop.jobContext(ctx))
	if job == nil {
		t.Fatal("a desktop job has no wallet")
	}
	var limit *spend.LimitError
	if _, err := job.Reserve(ctx, 101); !errors.As(err, &limit) || limit.Scope != spend.ScopeTask {
		t.Fatalf("task limit: %v", err)
	}
	hold, err := job.Reserve(ctx, 60)
	if err != nil {
		t.Fatal(err)
	}
	summary, err := desktop.Spending(ctx)
	if err != nil || summary.TaskLimit != 100 || summary.MonthLimit != 1000 || summary.Spent != 60 {
		t.Fatalf("summary %+v %v", summary, err)
	}
	hold.Settle(0, true)
	// A job started after the limit changed takes the new one.
	desktop.SetSpendLimits(0, 1000)
	if hold, err := spend.JobFrom(desktop.jobContext(ctx)).Reserve(ctx, 500); err != nil {
		t.Fatalf("no task limit: %v", err)
	} else {
		hold.Settle(0, true)
	}

	for _, code := range []string{"spend_limit_task", "spend_limit_month"} {
		if got := consumerReason(code); got != code {
			t.Fatalf("%s is published as %q", code, got)
		}
	}
}
