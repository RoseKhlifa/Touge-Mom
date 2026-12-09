package localapp

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// The spending limits start at 15 yuan a task and no monthly limit, are
// saved with the settings, take effect at once and survive a restart; a
// file from before they existed gets the defaults.
func TestSpendingLimitsAreSetInYuanAndApplyAtOnce(t *testing.T) {
	dir, secrets := t.TempDir(), NewMemorySecrets()
	// A settings file from an earlier version, without the limits.
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"upload_answers_off":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	app := openTest(t, dir, secrets)
	first := settingsOf(t, call(t, app, http.MethodGet, "/api/local/settings", "", nil))
	if first.Spending.TaskLimitFen != 1500 || first.Spending.MonthLimitFen != 0 || first.Spending.MonthSpentFen == nil || *first.Spending.MonthSpentFen != 0 || first.UploadAnswers {
		t.Fatalf("defaults %+v", first)
	}
	summary, err := app.runtime.Spending(context.Background())
	if err != nil || summary.TaskLimit != 2083333 || summary.MonthLimit != 0 {
		t.Fatalf("limits in force %+v %v", summary, err)
	}

	saved := settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"task_spend_limit_fen":0,"month_spend_limit_fen":5000}`, nil))
	if saved.Spending.TaskLimitFen != 0 || saved.Spending.MonthLimitFen != 5000 {
		t.Fatalf("saved %+v", saved.Spending)
	}
	if summary, _ := app.runtime.Spending(context.Background()); summary.TaskLimit != 0 || summary.MonthLimit != 6944444 {
		t.Fatalf("new limits not in force %+v", summary)
	}
	for name, body := range map[string]string{
		"negative":  `{"task_spend_limit_fen":-1}`,
		"too high":  `{"month_spend_limit_fen":1000001}`,
		"fractions": `{"task_spend_limit_fen":1.5}`,
	} {
		if r := call(t, app, http.MethodPost, "/api/local/settings", body, nil); r.Status != http.StatusBadRequest {
			t.Errorf("%s: status=%d body=%s", name, r.Status, r.Body)
		}
	}
	if err := app.Close(context.Background()); err != nil {
		t.Fatal(err)
	}

	// No limit stays no limit after a restart.
	again := openTest(t, dir, secrets)
	restored := settingsOf(t, call(t, again, http.MethodGet, "/api/local/settings", "", nil))
	if restored.Spending.TaskLimitFen != 0 || restored.Spending.MonthLimitFen != 5000 {
		t.Fatalf("restored %+v", restored.Spending)
	}
	if summary, _ := again.runtime.Spending(context.Background()); summary.TaskLimit != 0 || summary.MonthLimit != 6944444 {
		t.Fatalf("restored limits not in force %+v", summary)
	}
}

func TestSpendingConvertsBetweenYuanAndDollars(t *testing.T) {
	for _, tc := range []struct{ fen, micro int64 }{{0, 0}, {720, 1_000_000}, {1500, 2_083_333}, {1, 1388}} {
		if got := fenToMicroUSD(tc.fen); got != tc.micro {
			t.Errorf("%d fen = %d µUSD, want %d", tc.fen, got, tc.micro)
		}
	}
	// Spending rounds up to the next fen.
	for _, tc := range []struct{ micro, fen int64 }{{0, 0}, {-5, 0}, {1, 1}, {1_000_000, 720}, {2_083_333, 1500}, {2_083_334, 1501}} {
		if got := microUSDToFen(tc.micro); got != tc.fen {
			t.Errorf("%d µUSD = %d fen, want %d", tc.micro, got, tc.fen)
		}
	}
}
