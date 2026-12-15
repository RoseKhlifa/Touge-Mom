package solver

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"educoder-cli/internal/answer"
	"educoder-cli/internal/cloudbank"
	"educoder-cli/internal/problem"
	"educoder-cli/internal/questionbank"
)

// fakeShared is the desktop client's shared bank as the solver sees it.
type fakeShared struct {
	mu      sync.Mutex
	answers []cloudbank.ProgrammingCandidate
	asked   int
	reports []cloudbank.ProgrammingReport
}

func (f *fakeShared) ProgrammingCandidates(context.Context, questionbank.Ref) []cloudbank.ProgrammingCandidate {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked++
	return f.answers
}

func (f *fakeShared) ReportProgramming(report cloudbank.ProgrammingReport) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reports = append(f.reports, report)
}

func sharedAnswer(content string, trust cloudbank.Trust) cloudbank.ProgrammingCandidate {
	return cloudbank.ProgrammingCandidate{Files: candidate(content).Files, Trust: trust}
}

func emptyBank(t *testing.T) *questionbank.Store {
	t.Helper()
	bank, err := questionbank.Open(filepath.Join(t.TempDir(), "client.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bank.Close() })
	return bank
}

func TestSharedBankAnswerIsTriedBeforeTheModelAndItsPassReported(t *testing.T) {
	bank := emptyBank(t)
	shared := &fakeShared{answers: []cloudbank.ProgrammingCandidate{sharedAnswer("good", cloudbank.TrustVerified), sharedAnswer("bad", cloudbank.TrustUnconfirmed)}}
	adapter := &importedAdapter{fakeAdapter: fakeAdapter{snap: testSnapshot()}}
	req := recoveryRequest()
	req.Mode = ModeSubmit
	r, err := New(bank, nil, Config{Shared: shared}).Run(context.Background(), adapter, req)
	if err != nil || r.Status != "passed" || r.ModelCalls != 0 || adapter.selfTests != 1 || adapter.submits != 1 {
		t.Fatalf("the bank's confirmed answer was not used first: result=%+v err=%v tests=%d", r, err, adapter.selfTests)
	}
	used, err := bank.Candidate(context.Background(), r.CandidateID)
	if err != nil || used.Source != SourceCloudVerified || used.Files[0].Content != "good" {
		t.Fatalf("used %+v err=%v", used, err)
	}
	if shared.asked != 1 || len(shared.reports) != 1 {
		t.Fatalf("asked %d times, %d reports", shared.asked, len(shared.reports))
	}
	got := shared.reports[0]
	if got.Result != cloudbank.ResultPassed || got.Kind != cloudbank.KindFormal || !got.FromCloud || got.TestCount != 1 || got.PassedCount != 1 || got.Files[0].Content != "good" {
		t.Fatalf("report = %+v", got)
	}
	// The bank recomputes the fingerprint from the report and must land on
	// the problem this run solved, without the student's editor contents.
	again, err := problem.Prepare(got.Snapshot)
	if err != nil || again.RevisionHash != used.RevisionHash || again.ContractHash != used.ContractHash {
		t.Fatalf("reported snapshot names another problem: %v", err)
	}
	for _, f := range got.Snapshot.Files {
		if f.CurrentContent != "" {
			t.Fatal("the report carries the student's editor contents")
		}
	}
}

func TestSelfTestFailuresAreNotReportedOnlyFormalResults(t *testing.T) {
	bank := emptyBank(t)
	shared := &fakeShared{answers: []cloudbank.ProgrammingCandidate{sharedAnswer("bad", cloudbank.TrustVerified)}}
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("good")}}
	adapter := &importedAdapter{fakeAdapter: fakeAdapter{snap: testSnapshot()}}
	req := recoveryRequest()
	req.Mode = ModeSubmit
	r, err := New(bank, provider, Config{Shared: shared}).Run(context.Background(), adapter, req)
	if err != nil || r.Status != "passed" || r.ModelCalls != 1 || adapter.submits != 1 {
		t.Fatalf("result=%+v err=%v", r, err)
	}
	if len(shared.reports) != 1 || shared.reports[0].Files[0].Content != "good" || shared.reports[0].FromCloud {
		t.Fatalf("reports = %+v", shared.reports)
	}
}

func TestGenerateOnlyRunsDoNotAskTheSharedBank(t *testing.T) {
	shared := &fakeShared{answers: []cloudbank.ProgrammingCandidate{sharedAnswer("good", cloudbank.TrustVerified)}}
	adapter := &importedAdapter{fakeAdapter: fakeAdapter{snap: testSnapshot()}}
	req := recoveryRequest()
	req.Mode = ModeGenerateOnly
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("good")}}
	if _, err := New(emptyBank(t), provider, Config{Shared: shared}).Run(context.Background(), adapter, req); err != nil {
		t.Fatal(err)
	}
	if shared.asked != 0 || len(shared.reports) != 0 {
		t.Fatalf("asked %d, reports %d", shared.asked, len(shared.reports))
	}
}

// An answer the shared bank verified passed a complete formal evaluation of
// this exact problem for other students, so its editor code goes straight to
// the formal evaluation, as code that passed here does, also when the same
// bytes were stored earlier from a student's editor and keep that source. An
// unconfirmed answer is self-tested first. On 2026-12-15 the client spent over
// half of a 21-level homework self-testing verified answers, and the
// self-tests of the add-a-plant level changed the file its evaluation read.
func TestAnswerTheSharedBankVerifiedIsNotSelfTested(t *testing.T) {
	for name, tc := range map[string]struct {
		trust                     cloudbank.Trust
		observedBefore            bool
		selfTests, submits, reset int
	}{
		"verified":                  {trust: cloudbank.TrustVerified, submits: 1},
		"verified, observed before": {trust: cloudbank.TrustVerified, observedBefore: true, submits: 1},
		"unconfirmed":               {trust: cloudbank.TrustUnconfirmed, selfTests: 2, submits: 2, reset: 1},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			bank := emptyBank(t)
			adapter := newPlantFiles()
			if tc.observedBefore {
				loaded, err := adapter.Load(ctx, Target{})
				if err != nil {
					t.Fatal(err)
				}
				ref, err := bank.UpsertSnapshot(ctx, loaded.Snapshot)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := bank.AddCandidate(ctx, ref, questionbank.CandidateInput{Source: "collection:platform_observed", Files: candidate("good").Files}); err != nil {
					t.Fatal(err)
				}
			}
			shared := &fakeShared{answers: []cloudbank.ProgrammingCandidate{sharedAnswer("good", tc.trust)}}
			r, err := New(bank, nil, Config{Shared: shared}).Run(ctx, adapter, submitRequest(name))
			if err != nil || r.Status != "passed" || adapter.selfTests != tc.selfTests || adapter.submits != tc.submits || adapter.resets != tc.reset || slices.Contains(r.Diagnostics, sharedVerifiedSkipMessage) != (tc.trust == cloudbank.TrustVerified) {
				t.Fatalf("result=%+v err=%v selftests=%d submits=%d resets=%d", r, err, adapter.selfTests, adapter.submits, adapter.resets)
			}
			if tc.observedBefore && r.Source != "collection:platform_observed" {
				t.Fatalf("source=%s", r.Source)
			}
		})
	}
}

func TestSharedAnswersRankAroundTheStudentsOwnCode(t *testing.T) {
	rank := func(source string) int {
		r, ok := storedAnswerRank(questionbank.Candidate{Status: "candidate", CandidateInput: questionbank.CandidateInput{Source: source}}, false, false)
		if !ok {
			t.Fatalf("%s left out", source)
		}
		return r
	}
	if !(rank("verified_bank_import") == rank(SourceCloudVerified) && rank(SourceCloudVerified) < rank("collection:platform_observed") && rank("collection:platform_observed") < rank(SourceCloudUnconfirmed) && rank(SourceCloudUnconfirmed) < rank("model")) {
		t.Fatal("shared answers are ranked out of place")
	}
	if passed, _ := storedAnswerRank(questionbank.Candidate{Status: "upstream_verified", CandidateInput: questionbank.CandidateInput{Source: "model"}}, false, false); passed >= rank(SourceCloudVerified) {
		t.Fatal("an answer that passed here must come before the bank's")
	}
}

func TestReportSharedSkipsResultsThatProveNothing(t *testing.T) {
	shared := &fakeShared{}
	s := New(&fakeStore{}, nil, Config{Shared: shared})
	snap, err := problem.Prepare(testSnapshot())
	if err != nil {
		t.Fatal(err)
	}
	files := candidate("x").Files
	s.reportShared(snap, files, "formal", Evaluation{Completed: true, Passed: true}, nil)                                // no test count
	s.reportShared(snap, files, "formal", Evaluation{Completed: true, Passed: true, TestCount: 3, PassedCount: 2}, nil)  // partial "pass"
	s.reportShared(snap, files, "formal", Evaluation{Completed: true, Passed: false, TestCount: 2, PassedCount: 2}, nil) // contradictory
	if len(shared.reports) != 0 {
		t.Fatalf("reported %+v", shared.reports)
	}
	s.reportShared(snap, files, "formal", Evaluation{Completed: true, Passed: false, TestCount: 2, PassedCount: 1, Feedback: "expected 3, got 4"}, &questionbank.Candidate{CandidateInput: questionbank.CandidateInput{Source: SourceCloudUnconfirmed}})
	if len(shared.reports) != 1 || shared.reports[0].Result != cloudbank.ResultFailed || !shared.reports[0].FromCloud {
		t.Fatalf("a real failure was not reported: %+v", shared.reports)
	}
}
