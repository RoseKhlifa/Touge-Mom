package questionbank

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// The month's spending counts the calls recorded since its start: settled
// calls at their cost, calls of unknown cost at least at their reservation.
func TestSpendSinceCountsTheCallsRecordedSinceATime(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "spend.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	if err := s.PutRun(ctx, RunRecord{ID: "run-1", Owner: "owner", Status: "running", Data: []byte(`{}`), CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for _, u := range []Usage{
		{ReservedMicroUSD: 10, CostMicroUSD: 8, Status: "settled"},
		{ReservedMicroUSD: 10, CostMicroUSD: 3, Status: "unknown"},
		{ReservedMicroUSD: 10, CostMicroUSD: 40, Status: "unknown"},
		{ReservedMicroUSD: 500, CostMicroUSD: 7, Status: "settled"},
	} {
		u.RunID, u.Provider, u.Model, u.PricingVersion = "run-1", "deepseek", "deepseek-flash", "v1"
		if err := s.RecordUsage(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	// The last call was last month's.
	lastMonth := now.AddDate(0, -1, 0).Format(time.RFC3339Nano)
	if _, err := s.db.ExecContext(ctx, `UPDATE usage_ledger SET created_at=? WHERE id=(SELECT MAX(id) FROM usage_ledger)`, lastMonth); err != nil {
		t.Fatal(err)
	}
	if got, err := s.SpendSince(ctx, now.Add(-time.Minute)); err != nil || got != 8+10+40 {
		t.Fatalf("spent %d %v, want 58", got, err)
	}
	if got, err := s.SpendSince(ctx, now.AddDate(0, -2, 0)); err != nil || got != 65 {
		t.Fatalf("spent %d %v, want 65", got, err)
	}
	// Times compare as instants, whatever the zone and fraction.
	if got, err := s.SpendSince(ctx, now.Add(time.Second).In(time.FixedZone("CST", 8*3600))); err != nil || got != 0 {
		t.Fatalf("spent %d %v after the calls", got, err)
	}
}
