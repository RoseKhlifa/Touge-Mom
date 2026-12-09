//go:build !hosted

package web

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"educoder-cli/internal/educoder"
	"educoder-cli/internal/jobs"
)

// The desktop client starts again, at the next sign-in, the jobs quitting
// stopped: each once, oldest first, and never one the student stopped, one a
// newer job replaced, or one that stopped more than a week ago.
func TestJobsQuittingStoppedStartAgainAtTheNextSignIn(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "jobs.sqlite")
	owner := accountJobOwner("student01")
	homework := func(id int64) jobs.Request {
		return jobs.Request{Mode: "submit", Scope: "homework", Course: "COURSE1", HomeworkID: id}
	}
	open := func() *jobs.Manager {
		t.Helper()
		m, err := jobs.Open(ctx, jobs.Config{Path: path, Workers: 1, PerOwnerPending: 8})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	quit := func(m *jobs.Manager) {
		t.Helper()
		closing, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if err := m.Close(closing); err != nil {
			t.Fatal(err)
		}
	}
	submit := func(m *jobs.Manager, req jobs.Request, exec jobs.Executor) jobs.Job {
		t.Helper()
		job, _, err := m.Submit(ctx, owner, req, exec)
		if err != nil {
			t.Fatal(err)
		}
		return job
	}
	blocked := func(started chan struct{}) jobs.Executor {
		return func(ctx context.Context, _ jobs.Request, _ func(jobs.Event)) (jobs.Outcome, error) {
			if started != nil {
				close(started)
			}
			<-ctx.Done()
			return jobs.Outcome{}, ctx.Err()
		}
	}
	done := func(context.Context, jobs.Request, func(jobs.Event)) (jobs.Outcome, error) {
		return jobs.Outcome{Status: jobs.Succeeded}, nil
	}

	// First run: homework 1 runs, 4, 2 and 3 wait; the student stops 2.
	first := open()
	running := make(chan struct{})
	one := submit(first, homework(1), blocked(running))
	<-running
	four := submit(first, homework(4), blocked(nil))
	two := submit(first, homework(2), blocked(nil))
	submit(first, homework(3), blocked(nil))
	if _, err := first.Cancel(ctx, owner, two.ID); err != nil {
		t.Fatal(err)
	}
	quit(first)
	// Second run: homework 3 is done anew, so the stopped run is out of date.
	second := open()
	again := submit(second, homework(3), done)
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if job, _ := second.Get(ctx, owner, again.ID); job.Status == jobs.Succeeded {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("homework 3 did not finish")
		}
	}
	quit(second)

	// Third run: signing in starts homework 1 and 4 again, in that order.
	third := open()
	defer quit(third)
	var mu sync.Mutex
	var ran []int64
	finished := make(chan struct{}, 8)
	run := func(_ context.Context, _ EducoderClient, _ string, req jobs.Request, _ func(jobs.Event)) (jobs.Outcome, error) {
		mu.Lock()
		ran = append(ran, req.HomeworkID)
		mu.Unlock()
		finished <- struct{}{}
		return jobs.Outcome{Status: jobs.Succeeded}, nil
	}
	cfg := DefaultConfig()
	cfg.ResumeStoppedJobs = true
	fake := &fakeClient{user: educoder.User{UserID: 4567890, Login: "student01"}}
	server := NewServerWithFactory(cfg, func(string) EducoderClient { return fake })
	server.AttachJobs(&JobRuntime{manager: third, run: run, modelConcurrency: 1})
	if _, err := server.ResumeSession(ctx, fake, fake.user); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		select {
		case <-finished:
		case <-time.After(3 * time.Second):
			t.Fatalf("ran %v, want homework 1 and 4", ran)
		}
	}
	mu.Lock()
	if len(ran) != 2 || ran[0] != 1 || ran[1] != 4 {
		t.Fatalf("ran %v, want [1 4]", ran)
	}
	mu.Unlock()
	list, err := third.List(ctx, owner, 100)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, job := range list {
		keys[job.Request.IdempotencyKey] = true
	}
	if !keys["resume-job:"+one.ID] || !keys["resume-job:"+four.ID] {
		t.Fatalf("the new runs do not name the stopped ones: %v", keys)
	}
	// Signing in again starts nothing: the new runs are the newest now.
	if _, err := server.ResumeSession(ctx, fake, fake.user); err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
		t.Fatalf("a second sign-in started more: %v", ran)
	case <-time.After(100 * time.Millisecond):
	}

	// A job stopped more than a week ago stays stopped.
	running = make(chan struct{})
	submit(third, homework(5), blocked(running))
	<-running
	quit(third)
	fourth := open()
	defer quit(fourth)
	later := NewServerWithFactory(cfg, func(string) EducoderClient { return fake })
	later.AttachJobs(&JobRuntime{manager: fourth, run: run, modelConcurrency: 1})
	later.store.now = func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }
	if _, err := later.ResumeSession(ctx, fake, fake.user); err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
		t.Fatalf("started a job stopped long ago: %v", ran)
	case <-time.After(100 * time.Millisecond):
	}
}
