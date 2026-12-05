package solver

import (
	"context"
	"strings"
	"testing"

	"educoder-cli/internal/answer"
	"educoder-cli/internal/problem"
	"educoder-cli/internal/questionbank"
)

// silentAdapter answers every self-test with only the end marker, as the
// C++ book-list levels did on 2026-11-29, and evaluates formally as scripted.
type silentAdapter struct {
	formalRuntimeRecoveryAdapter
}

func (a *silentAdapter) SelfTest(_ context.Context, _ Target, file problem.SolutionFile, _, _ string) (SelfTest, error) {
	a.selfTests++
	hash, _ := problem.HashFiles([]problem.SolutionFile{file})
	return SelfTest{Completed: true, ProcessFinishedSeen: true, SavedFilesHash: hash}, nil
}

func newSilentAdapter(evaluations ...Evaluation) *silentAdapter {
	return &silentAdapter{formalRuntimeRecoveryAdapter{fakeAdapter: fakeAdapter{snap: formalRuntimeRecoverySnapshot()}, evaluations: evaluations}}
}

var formalPass = Evaluation{Completed: true, Passed: true, Status: "2", TestCount: 1, PassedCount: 1}

// observedAnswer is a classmate's passing editor content kept by collection.
func observedAnswer(id int64, content string) questionbank.Candidate {
	files := candidate(content).Files
	hash, _ := problem.HashFiles(files)
	return questionbank.Candidate{ID: id, Ref: questionbank.Ref{RevisionHash: "rev", ContractHash: "contract"}, FilesHash: hash, Status: "candidate", CandidateInput: questionbank.CandidateInput{Files: files, Source: "collection:platform_observed"}}
}

func TestSilentSelfTestIsJudgedByFormalEvaluation(t *testing.T) {
	store := &fakeStore{candidates: []questionbank.Candidate{observedAnswer(7, "good")}}
	provider := &fakeProvider{}
	adapter := newSilentAdapter(formalPass)
	r, err := New(store, provider, Config{}).Run(context.Background(), adapter, formalRuntimeRecoveryRequest())
	if err != nil || r.Status != "passed" || provider.calls != 0 || adapter.selfTests != 1 || adapter.submits != 1 || r.SelfTestStatus != "unknown" {
		t.Fatalf("result=%+v err=%v model=%d selftests=%d submits=%d", r, err, provider.calls, adapter.selfTests, adapter.submits)
	}
	if len(store.validations) != 2 {
		t.Fatalf("validations=%+v", store.validations)
	}
	self, formal := store.validations[0], store.validations[1]
	if self.Kind != "selftest" || self.Result != "unknown" || self.Terminal || formal.Kind != "formal" || formal.Result != "passed" {
		t.Fatalf("a silent self-test became code evidence: %+v", store.validations)
	}
	if !strings.Contains(strings.Join(r.Diagnostics, "\n"), silentSelfTestMessage) {
		t.Fatalf("diagnostics=%v", r.Diagnostics)
	}
}

// Only the formal evaluation's failure reaches the model; the silent
// self-test is not repair feedback.
func TestSilentSelfTestFormalFailureIsRepaired(t *testing.T) {
	failed := Evaluation{Completed: true, Status: "0", TestCount: 1, Feedback: `共有1组测试集，其中有1组测试结果不匹配。详情如下：` + "\n" + `Public test: input="1" expected="ok" actual="no"`}
	store := &fakeStore{}
	provider := &scriptedProvider{estimateCost: 1, generate: func(_ context.Context, _ answer.Request, n int) (answer.Result, error) {
		return solved([]string{"bad", "good"}[n-1], 1), nil
	}}
	adapter := newSilentAdapter(failed, formalPass)
	r, err := New(store, provider, Config{}).Run(context.Background(), adapter, formalRuntimeRecoveryRequest())
	if err != nil || r.Status != "passed" || len(provider.requests) != 2 || adapter.selfTests != 2 || adapter.submits != 2 {
		t.Fatalf("result=%+v err=%v model=%d selftests=%d submits=%d", r, err, len(provider.requests), adapter.selfTests, adapter.submits)
	}
	for _, f := range provider.requests[1].Feedback {
		if f.Kind == "selftest" {
			t.Fatalf("silent self-test fed to the model: %+v", provider.requests[1].Feedback)
		}
	}
	results := []string{}
	for _, v := range store.validations {
		results = append(results, v.Kind+":"+v.Result)
	}
	if strings.Join(results, " ") != "selftest:unknown formal:failed selftest:unknown formal:passed" {
		t.Fatalf("evidence=%v", results)
	}
}

func TestSilentSelfTestOnlyRejectionIsEvaluatedAgain(t *testing.T) {
	c := observedAnswer(7, "good")
	c.Status = "rejected"
	c.Validations = []questionbank.Validation{{CandidateID: 7, Kind: "selftest", Result: "failed", FilesHash: c.FilesHash, SavedFilesHash: c.FilesHash, Terminal: true, Complete: true, TestCount: 1,
		Feedback: `[{"kind":"selftest","stdin":"1","expected_stdout":"ok","actual_stdout":""}]`}}
	if !silentSelfTestOnlyRejection(c) {
		t.Fatal("a silent-only rejection was not recognized")
	}
	store := &fakeStore{candidates: []questionbank.Candidate{c}}
	provider := &fakeProvider{}
	adapter := newSilentAdapter(formalPass)
	r, err := New(store, provider, Config{}).Run(context.Background(), adapter, formalRuntimeRecoveryRequest())
	if err != nil || r.Status != "passed" || provider.calls != 0 || adapter.submits != 1 || r.CandidateID != 7 {
		t.Fatalf("result=%+v err=%v model=%d submits=%d", r, err, provider.calls, adapter.submits)
	}
	if store.candidates[0].Validations[0].Result != "failed" {
		t.Fatal("the old row was rewritten")
	}

	for name, alter := range map[string]func(*questionbank.Candidate){
		"printed": func(c *questionbank.Candidate) {
			c.Validations[0].Feedback = `[{"kind":"selftest","stdin":"1","expected_stdout":"ok","actual_stdout":"no"}]`
		},
		"message": func(c *questionbank.Candidate) {
			c.Validations[0].Feedback = `[{"kind":"selftest","message":"compile error","stdin":"1","expected_stdout":"ok"}]`
		},
		"no_expected": func(c *questionbank.Candidate) { c.Validations[0].Feedback = `[{"kind":"selftest","stdin":"1"}]` },
		"formal": func(c *questionbank.Candidate) {
			c.Validations = append(c.Validations, questionbank.Validation{Kind: "formal", Result: "failed"})
		},
		"not_rejected": func(c *questionbank.Candidate) { c.Status = "candidate" },
	} {
		copy := c
		copy.Validations = append([]questionbank.Validation(nil), c.Validations...)
		alter(&copy)
		if silentSelfTestOnlyRejection(copy) {
			t.Fatalf("%s: a real failure was treated as silent", name)
		}
	}
}

func TestSilentSelfTestInSelfTestModeIsUnknown(t *testing.T) {
	store := &fakeStore{}
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("good")}}
	adapter := newSilentAdapter(formalPass)
	req := formalRuntimeRecoveryRequest()
	req.Mode = ModeSelfTest
	r, err := New(store, provider, Config{}).Run(context.Background(), adapter, req)
	if err == nil || r.Status != "uncertain" || adapter.submits != 0 || provider.calls != 1 {
		t.Fatalf("result=%+v err=%v submits=%d", r, err, adapter.submits)
	}
}

func TestSilentSelfTestNeedsAnEmptyFinishedStream(t *testing.T) {
	yes, zero := true, 0
	base := SelfTest{Completed: true, ProcessFinishedSeen: true, SavedFilesHash: "h"}
	if !silentSelfTest(base, "ok", "h") {
		t.Fatal("silent stream not recognized")
	}
	for name, st := range map[string]SelfTest{
		"unfinished":     {ProcessFinishedSeen: true, SavedFilesHash: "h"},
		"no_marker":      {Completed: true, SavedFilesHash: "h"},
		"printed":        {Completed: true, ProcessFinishedSeen: true, Output: "no", OutputBytes: 2, SavedFilesHash: "h"},
		"empty_frames":   {Completed: true, ProcessFinishedSeen: true, OutputBytes: 1, SavedFilesHash: "h"},
		"compile_status": {Completed: true, ProcessFinishedSeen: true, CompileOK: &yes, SavedFilesHash: "h"},
		"exit_status":    {Completed: true, ProcessFinishedSeen: true, ExitCode: &zero, SavedFilesHash: "h"},
		"other_code":     {Completed: true, ProcessFinishedSeen: true, SavedFilesHash: "other"},
	} {
		if silentSelfTest(st, "ok", "h") {
			t.Fatalf("%s treated as silent", name)
		}
	}
	if silentSelfTest(base, "", "h") {
		t.Fatal("a sample expecting no output treated as silent")
	}
}
