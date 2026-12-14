package web

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"educoder-cli/internal/jobs"
)

func finishCollection(t *testing.T, m *jobs.Manager, owner string, status string, result string) {
	t.Helper()
	job, _, err := m.Submit(context.Background(), owner, jobs.Request{Mode: "collect_verified"}, func(context.Context, jobs.Request, func(jobs.Event)) (jobs.Outcome, error) {
		return jobs.Outcome{Status: status, Result: json.RawMessage(result)}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		got, err := m.Get(context.Background(), owner, job.ID)
		if err == nil && got.FinishedAt != nil {
			return
		}
	}
	t.Fatal("collection job did not finish")
}

// A login skips the automatic scan while the account's last scan finished
// less than ten minutes ago, complete or not. Failed scans and other owners'
// scans never suppress it.
func TestLoginCollectionCooldown(t *testing.T) {
	m, err := jobs.Open(context.Background(), jobs.Config{Path: filepath.Join(t.TempDir(), "jobs.sqlite"), Workers: 2, CollectionWorkers: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close(context.Background()) })
	if loginCollectionCooldown != 10*time.Minute {
		t.Fatalf("cooldown %v", loginCollectionCooldown)
	}
	now := time.Now()
	t.Cleanup(func() { collectionNow = time.Now })
	at := func(d time.Duration) { collectionNow = func() time.Time { return now.Add(d) } }
	ctx := context.Background()

	if recentCollection(ctx, m, "owner-a") {
		t.Fatal("an account that was never scanned must be scanned")
	}
	finishCollection(t, m, "owner-a", jobs.Succeeded, `{"scan_complete":true,"collected":0}`)
	at(9 * time.Minute)
	if !recentCollection(ctx, m, "owner-a") {
		t.Fatal("a scan nine minutes ago must suppress the login scan")
	}
	at(loginCollectionCooldown + time.Second)
	if recentCollection(ctx, m, "owner-a") {
		t.Fatal("a scan older than ten minutes must not suppress the login scan")
	}
	if recentCollection(ctx, m, "owner-b") {
		t.Fatal("another owner's scan must not suppress this owner's scan")
	}

	finishCollection(t, m, "owner-c", jobs.Succeeded, `{"scan_complete":false}`)
	at(5 * time.Minute)
	if !recentCollection(ctx, m, "owner-c") {
		t.Fatal("an incomplete scan five minutes ago must suppress the login scan")
	}

	finishCollection(t, m, "owner-d", jobs.Failed, `{"scan_complete":false}`)
	at(time.Minute)
	if recentCollection(ctx, m, "owner-d") {
		t.Fatal("a failed scan must not suppress the next one")
	}
}
