package cloudsync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"educoder-cli/internal/cloudbank"
	"educoder-cli/internal/problem"
	"educoder-cli/internal/questionbank"
)

func init() { sendInterval = 5 * time.Millisecond }

// fakeBank records what reaches the shared bank and answers as told.
type fakeBank struct {
	mu       sync.Mutex
	requests int
	reports  []cloudbank.ProgrammingReport
	items    int
	status   map[string]int // path prefix -> status to answer with
	minimum  string
}

func (f *fakeBank) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	for prefix, status := range f.status {
		if strings.HasPrefix(r.URL.Path, prefix) {
			if status == http.StatusUpgradeRequired {
				w.WriteHeader(status)
				json.NewEncoder(w).Encode(cloudbank.ErrorBody{Error: cloudbank.ErrorDetail{Code: cloudbank.CodeClientTooOld, MinimumVersion: f.minimum}})
				return
			}
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(status)
			return
		}
	}
	switch {
	case r.URL.Path == "/v1/status":
		json.NewEncoder(w).Encode(cloudbank.Status{MinimumVersion: f.minimum})
	case r.URL.Path == "/v1/programming/reports":
		var report cloudbank.ProgrammingReport
		json.NewDecoder(r.Body).Decode(&report)
		f.reports = append(f.reports, report)
		w.WriteHeader(http.StatusAccepted)
	case r.URL.Path == "/v1/objective/reports":
		var report cloudbank.ObjectiveReport
		json.NewDecoder(r.Body).Decode(&report)
		f.items += len(report.Items)
		w.WriteHeader(http.StatusAccepted)
	case strings.HasPrefix(r.URL.Path, "/v1/programming/"):
		json.NewEncoder(w).Encode(cloudbank.ProgrammingCandidates{Candidates: []cloudbank.ProgrammingCandidate{{Files: []problem.SolutionFile{{Path: "main.py", Content: "print(1)"}}, Trust: cloudbank.TrustVerified}}})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeBank) counts() (requests, reports, items int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests, len(f.reports), f.items
}

func open(t *testing.T, base, path string, sharing func() bool) *Sync {
	t.Helper()
	client, err := cloudbank.New(base, "0.1.199", cloudbank.NewInstallID(), nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(Options{Client: client, Version: "0.1.199", Path: path, Sharing: sharing})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func report(content string) cloudbank.ProgrammingReport {
	return cloudbank.ProgrammingReport{Files: []problem.SolutionFile{{Path: "main.py", Content: content}}, Result: cloudbank.ResultPassed, Kind: cloudbank.KindFormal, TestCount: 1, PassedCount: 1}
}

func ref() questionbank.Ref {
	return questionbank.Ref{RevisionHash: strings.Repeat("a", 64), ContractHash: strings.Repeat("b", 64)}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestOutboxSurvivesARestartAndIsSent(t *testing.T) {
	bank := &fakeBank{}
	server := httptest.NewServer(bank)
	defer server.Close()
	path := filepath.Join(t.TempDir(), "cloudsync.sqlite")
	first := open(t, server.URL, path, nil)
	first.AddIdentity("student01")
	first.ReportProgramming(report("print(1)"))
	first.ReportProgramming(report("print(2)"))
	first.ReportObjective(cloudbank.ObjectiveReport{Items: make([]cloudbank.ObjectiveResult, cloudbank.MaxObjectiveKeys+1)})
	if got := first.State().Pending; got != 4 {
		t.Fatalf("pending = %d, want 4 (two answers, objective report in two parts)", got)
	}
	first.Close()
	if requests, _, _ := bank.counts(); requests != 0 {
		t.Fatal("a report went out before Run")
	}

	second := open(t, server.URL, path, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go second.Run(ctx)
	eventually(t, "the outbox to drain", func() bool {
		_, reports, items := bank.counts()
		return reports == 2 && items == cloudbank.MaxObjectiveKeys+1
	})
	eventually(t, "the state to settle", func() bool { st := second.State(); return st.Pending == 0 && st.Sent == 4 })
}

// A read of the outbox whose context ends while it runs must not keep the
// file open after Close. Before modernc.org/sqlite v1.40.1 the driver lost
// the statement such a read was stepping, so the database stayed open, with
// a read transaction that keeps the write-ahead log from being folded back,
// until the program ended. Windows shows it: an open file cannot be removed.
func TestAReadCutShortLetsGoOfTheOutbox(t *testing.T) {
	for i := range 100 {
		path := filepath.Join(t.TempDir(), "cloudsync.sqlite")
		s := open(t, "http://127.0.0.1:1", path, nil)
		ctx, cancel := context.WithCancel(context.Background())
		go func() { time.Sleep(time.Duration(i%40) * 25 * time.Microsecond); cancel() }()
		for ctx.Err() == nil {
			s.sendOne(ctx) // the outbox is empty: each call is one read
		}
		s.Close()
		if err := os.Remove(path); err != nil {
			t.Fatalf("attempt %d: the outbox is still open after Close: %v", i+1, err)
		}
	}
}

func TestReportsNeverNameTheStudent(t *testing.T) {
	s := open(t, "http://127.0.0.1:1", filepath.Join(t.TempDir(), "o.sqlite"), nil)
	s.ReportProgramming(report("print('hi')"))
	if s.State().Pending != 0 {
		t.Fatal("shared an answer before knowing whom to look for")
	}
	s.AddIdentity("Student01", "学生甲", "a", "123", "4567890")
	for _, content := range []string{"# 作者：学生甲\nprint(1)", "// student01 wrote this", "id = 4567890"} {
		s.ReportProgramming(report(content))
	}
	if s.State().Pending != 0 {
		t.Fatal("shared an answer that names the student")
	}
	s.ReportProgramming(report("print(123)")) // too short to be an identity
	s.ReportProgramming(report(strings.Repeat("#", cloudbank.MaxAnswerBytes+1)))
	if s.State().Pending != 1 {
		t.Fatalf("pending = %d, want only the clean answer", s.State().Pending)
	}
}

func TestSharingOffQueuesAndSendsNothing(t *testing.T) {
	bank := &fakeBank{}
	server := httptest.NewServer(bank)
	defer server.Close()
	var mu sync.Mutex
	on := true
	sharing := func() bool { mu.Lock(); defer mu.Unlock(); return on }
	s := open(t, server.URL, filepath.Join(t.TempDir(), "o.sqlite"), sharing)
	s.AddIdentity("student01")
	s.ReportProgramming(report("print(1)"))
	mu.Lock()
	on = false
	mu.Unlock()
	s.ReportProgramming(report("print(2)"))
	if s.State().Pending != 1 {
		t.Fatal("queued while sharing was off")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)
	time.Sleep(100 * time.Millisecond)
	if _, reports, _ := bank.counts(); reports != 0 {
		t.Fatal("sent while sharing was off")
	}
	// Lookups go on whatever the setting.
	if len(s.ProgrammingCandidates(context.Background(), ref())) != 1 {
		t.Fatal("lookups stopped with sharing")
	}
}

func TestUnreachableBankIsSkippedForAWhile(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	base := server.URL
	server.Close() // nothing listens there any more
	s := open(t, base, filepath.Join(t.TempDir(), "o.sqlite"), nil)
	if got := s.ProgrammingCandidates(context.Background(), ref()); got != nil || s.State().Reachable {
		t.Fatalf("got %v, state %+v", got, s.State())
	}
	started := time.Now()
	for range 5 {
		s.ProgrammingCandidates(context.Background(), ref())
		s.ObjectiveAnswers(context.Background(), []string{strings.Repeat("c", 64)})
	}
	if time.Since(started) > 50*time.Millisecond {
		t.Fatal("kept trying an unreachable bank")
	}
	s.mu.Lock()
	s.offlineUntil = time.Time{}
	s.mu.Unlock()
	if s.usable() != true {
		t.Fatal("the pause never ends")
	}
}

func TestBusyBankPausesLookupsButNotForAReportsLimit(t *testing.T) {
	bank := &fakeBank{status: map[string]int{"/v1/programming/reports": http.StatusTooManyRequests}}
	server := httptest.NewServer(bank)
	defer server.Close()
	s := open(t, server.URL, filepath.Join(t.TempDir(), "o.sqlite"), nil)
	s.AddIdentity("student01")
	s.ReportProgramming(report("print(1)"))
	s.sendOne(context.Background())
	if !s.usable() {
		t.Fatal("a limited report paused lookups")
	}
	bank.mu.Lock()
	bank.status = map[string]int{"/v1/programming/": http.StatusTooManyRequests}
	bank.mu.Unlock()
	if s.ProgrammingCandidates(context.Background(), ref()) != nil || s.usable() {
		t.Fatal("a limited lookup did not pause lookups")
	}
	if !s.State().Reachable {
		t.Fatal("a busy bank is shown as unreachable")
	}
}

func TestTooOldClientStopsJobsAndKeepsItsReports(t *testing.T) {
	bank := &fakeBank{minimum: "0.2.0"}
	server := httptest.NewServer(bank)
	defer server.Close()
	s := open(t, server.URL, filepath.Join(t.TempDir(), "o.sqlite"), nil)
	if s.Gate() != nil {
		t.Fatal("refused before the bank said so")
	}
	s.AddIdentity("student01")
	s.ReportProgramming(report("print(1)"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx) // reads /v1/status first
	eventually(t, "the minimum version", func() bool { return s.Gate() != nil })
	if err := s.Gate(); !strings.Contains(err.Error(), "0.2.0") {
		t.Fatalf("gate = %v", err)
	}
	requests, _, _ := bank.counts()
	if s.ProgrammingCandidates(context.Background(), ref()) != nil {
		t.Fatal("a too-old client still asks the bank")
	}
	if after, reports, _ := bank.counts(); after != requests || reports != 0 || s.State().Pending != 1 {
		t.Fatalf("requests %d -> %d, reports %d, pending %d", requests, after, reports, s.State().Pending)
	}
}

func TestRefusedReportsAreDroppedAndBusyOnesKept(t *testing.T) {
	bank := &fakeBank{status: map[string]int{"/v1/programming/reports": http.StatusBadRequest, "/v1/objective/reports": http.StatusServiceUnavailable}}
	server := httptest.NewServer(bank)
	defer server.Close()
	s := open(t, server.URL, filepath.Join(t.TempDir(), "o.sqlite"), nil)
	s.AddIdentity("student01")
	s.ReportProgramming(report("print(1)"))
	s.ReportObjective(cloudbank.ObjectiveReport{Items: make([]cloudbank.ObjectiveResult, 1)})
	for range 2 {
		s.sendOne(context.Background())
	}
	var attempts int
	var nextAt int64
	if err := s.db.QueryRow(`SELECT attempts, next_at FROM outbox`).Scan(&attempts, &nextAt); err != nil {
		t.Fatalf("the busy report is gone: %v", err)
	}
	if s.State().Pending != 1 || attempts != 1 || nextAt <= time.Now().Unix() {
		t.Fatalf("pending %d, attempts %d, next in %ds", s.State().Pending, attempts, nextAt-time.Now().Unix())
	}
}

// A report that could not be sent leaves the lookups alone: a level asked in a
// pause goes to the student's paid model, and one slow upload of a large
// answer timing out said nothing about the lookups (audit of 2026-12-17).
func TestAFailedUploadDoesNotPauseLookups(t *testing.T) {
	bank := &fakeBank{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/reports") {
			// The connection drops before any reply: a network failure.
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				conn.Close()
			}
			return
		}
		bank.ServeHTTP(w, r)
	}))
	defer server.Close()
	s := open(t, server.URL, filepath.Join(t.TempDir(), "o.sqlite"), nil)
	s.AddIdentity("student01")
	s.ReportProgramming(report("print(1)"))
	s.sendOne(context.Background())
	if !s.usable() {
		t.Fatal("a failed upload paused the lookups")
	}
	if got := s.ProgrammingCandidates(context.Background(), ref()); len(got) != 1 {
		t.Fatalf("lookup after a failed upload = %v", got)
	}
	if _, reports, _ := bank.counts(); reports != 0 || s.State().Pending != 1 {
		t.Fatalf("reports %d, pending %d", reports, s.State().Pending)
	}
}

// A client the bank refused works again once the bank lowers its minimum
// version, without a restart, and the bank is asked again sooner meanwhile.
func TestATooOldClientWorksAgainWhenTheMinimumIsLowered(t *testing.T) {
	bank := &fakeBank{minimum: "0.2.0"}
	server := httptest.NewServer(bank)
	defer server.Close()
	s := open(t, server.URL, filepath.Join(t.TempDir(), "o.sqlite"), nil)
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	checked := now
	if s.statusDue(checked) {
		t.Fatal("a fresh read is due again at once")
	}
	s.checkStatus(context.Background())
	if s.Gate() == nil || !s.State().TooOld {
		t.Fatal("the bank's minimum was not applied")
	}
	now = now.Add(tooOldInterval)
	if !s.statusDue(checked) {
		t.Fatal("a refused client waits hours to ask again")
	}
	bank.mu.Lock()
	bank.minimum = "0.1.0"
	bank.mu.Unlock()
	s.checkStatus(context.Background())
	if s.Gate() != nil || s.State().TooOld || s.State().MinimumVersion != "" || !s.usable() {
		t.Fatalf("still refused after the minimum was lowered: %+v", s.State())
	}
	if s.statusDue(now) {
		t.Fatal("a working client asks again at once")
	}
}
