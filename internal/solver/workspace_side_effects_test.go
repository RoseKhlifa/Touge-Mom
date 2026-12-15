package solver

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"educoder-cli/internal/answer"
	"educoder-cli/internal/educoder"
	"educoder-cli/internal/problem"
	"educoder-cli/internal/questionbank"
)

// plantRecord is what the add-a-plant level of 2026-12-14 prints after adding
// 迎春花 to its data file.
const plantRecord = "迎春花#Jasminum nudiflorum#黑龙江@吉林#落叶灌木"

// plantFiles is a level whose program adds a plant to a data file in the
// Educoder workspace, which the self-test and the formal evaluation share.
// Adding a plant that is not there prints its record and writes it to the
// file; adding one already there prints 增加失败.
type plantFiles struct {
	fakeAdapter
	plants map[string]bool
	// hidden is a plant the formal evaluation adds in a test it does not
	// show, after the public ones; hiddenBug makes every program fail it.
	hidden    string
	hiddenBug bool
	// note ends the report of a failed evaluation.
	note string
}

func newPlantFiles() *plantFiles {
	snap := testSnapshot()
	snap.EditMode = "single_file"
	snap.PublicTests = []problem.PublicTest{{Stdin: "大叶风毛菊", ExpectedStdout: "增加失败"}, {Stdin: "迎春花", ExpectedStdout: plantRecord}}
	a := &plantFiles{fakeAdapter: fakeAdapter{snap: snap}}
	a.restore()
	return a
}

// restore is the platform resetting a workspace left unused for an hour.
func (a *plantFiles) restore() { a.plants = map[string]bool{"大叶风毛菊": true} }

// run executes a program: code starting with "good" is right, and code
// starting with "full" finds every plant already there.
func (a *plantFiles) run(code, input string) string {
	switch {
	case strings.HasPrefix(code, "full"):
		return "增加失败\r\n"
	case !strings.HasPrefix(code, "good"):
		return "wrong\r\n"
	}
	if a.plants[input] {
		return "增加失败\r\n"
	}
	a.plants[input] = true
	if input == "迎春花" {
		return plantRecord + "\r\n"
	}
	return input + "\r\n"
}

func (a *plantFiles) SelfTest(_ context.Context, _ Target, file problem.SolutionFile, input, expected string) (SelfTest, error) {
	a.selfTests++
	out := a.run(file.Content, input)
	return SelfTest{Completed: true, ProcessFinishedSeen: true, Output: out, Matches: educoder.PublicOutputMatches(out, expected)}, nil
}

func (a *plantFiles) Submit(_ context.Context, _ Target, file problem.SolutionFile) (Evaluation, error) {
	a.submits++
	var hidden []func() bool
	if a.hidden != "" {
		hidden = append(hidden, func() bool {
			out := a.run(file.Content, a.hidden)
			return !a.hiddenBug && educoder.PublicOutputMatches(out, a.hidden)
		})
	}
	eval := evaluate(a.snap.PublicTests, func(test problem.PublicTest) (string, string) {
		return a.run(file.Content, test.Stdin), test.ExpectedStdout
	}, hidden...)
	if !eval.Passed {
		eval.Feedback += a.note
	}
	return eval, nil
}

// evaluate builds a formal evaluation as EducoderAdapter.Submit reports it.
// run returns a public test's actual output and the expected output the
// platform checks it against; hidden runs the tests it does not show, after
// those, each reporting whether it passed.
func evaluate(tests []problem.PublicTest, run func(problem.PublicTest) (actual, expected string), hidden ...func() bool) Evaluation {
	passed, lines := 0, ""
	for _, test := range tests {
		actual, expected := run(test)
		if educoder.PublicOutputMatches(actual, expected) {
			passed++
			continue
		}
		lines += fmt.Sprintf("\nPublic test: input=%q expected=%q actual=%q", test.Stdin, expected, actual)
	}
	for _, test := range hidden {
		if test() {
			passed++
		}
	}
	count := len(tests) + len(hidden)
	eval := Evaluation{Completed: true, Passed: passed == count, Status: "2", TestCount: count, PassedCount: passed}
	if !eval.Passed {
		eval.Status = "-1"
		eval.Feedback = fmt.Sprintf("共有%d组测试集，其中有%d组测试结果不匹配。详情如下：", count, count-passed) + lines
	}
	return eval
}

func openBank(t *testing.T) *questionbank.Store {
	t.Helper()
	bank, err := questionbank.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bank.Close() })
	return bank
}

func submitRequest(key string) Request {
	req := recoveryRequest()
	req.Mode = ModeSubmit
	req.IdempotencyKey = key
	return req
}

// The self-test of 迎春花 adds it, so the formal test of the same sample finds
// it there. The failure is recorded as unknown and the run stops without a
// model call; once the workspace is restored, the next run skips the self-test
// and the same code passes.
func TestFormalFailureOnSamplesTheSelfTestPassedIsTheWorkspace(t *testing.T) {
	bank := openBank(t)
	adapter := newPlantFiles()
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("good"), candidate("good")}}
	r, err := New(bank, provider, Config{}).Run(context.Background(), adapter, submitRequest("first"))
	if err != nil || r.Status != "workspace_changed" || provider.calls != 1 || adapter.selfTests != 2 || adapter.submits != 1 || !slices.Contains(r.Diagnostics, workspaceChangedMessage) {
		t.Fatalf("result=%+v err=%v model=%d selftests=%d submits=%d", r, err, provider.calls, adapter.selfTests, adapter.submits)
	}
	if c, err := bank.Candidate(context.Background(), r.CandidateID); err != nil || c.Status == "rejected" || lastResult(c) != "unknown" {
		t.Fatalf("the workspace's failure judged the code: %+v %v", c, err)
	}
	adapter.restore()
	r, err = New(bank, nil, Config{}).Run(context.Background(), adapter, submitRequest("second"))
	if err != nil || r.Status != "passed" || r.ModelCalls != 0 || adapter.selfTests != 2 || adapter.submits != 2 || !slices.Contains(r.Diagnostics, workspaceSkipMessage) {
		t.Fatalf("restored workspace: result=%+v err=%v selftests=%d submits=%d", r, err, adapter.selfTests, adapter.submits)
	}
}

func lastResult(c questionbank.Candidate) string {
	if len(c.Validations) == 0 {
		return ""
	}
	return c.Validations[len(c.Validations)-1].Result
}

// Until the workspace is restored, a level whose program changes its files is
// evaluated once per run and the run stops, without a self-test or a model
// call; a failure that looks like the changed files is not the code's, up to
// a bound, after which it is.
func TestLevelThatChangesItsFilesStopsAfterAFormalFailure(t *testing.T) {
	ctx := context.Background()
	bank := openBank(t)
	adapter := newPlantFiles()
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("good"), candidate("bad")}}
	r, err := New(bank, provider, Config{}).Run(ctx, adapter, submitRequest("run 1"))
	if err != nil || r.Status != "workspace_changed" {
		t.Fatalf("result=%+v err=%v", r, err)
	}
	id := r.CandidateID
	for run, want := range []string{"unknown", "failed"} {
		r, err = New(bank, provider, Config{}).Run(ctx, adapter, submitRequest(fmt.Sprintf("run %d", run+2)))
		c, _ := bank.Candidate(ctx, id)
		if err != nil || r.Status != "workspace_changed" || r.CandidateID != id || provider.calls != 1 || adapter.selfTests != 2 || lastResult(c) != want {
			t.Fatalf("run %d: result=%+v err=%v model=%d selftests=%d recorded=%q", run+2, r, err, provider.calls, adapter.selfTests, lastResult(c))
		}
	}
	if !slices.Contains(r.Diagnostics, workspaceRepairLaterMessage) {
		t.Fatalf("diagnostics=%q", r.Diagnostics)
	}
	c, _ := bank.Candidate(ctx, id)
	if _, ok := StoredAnswerRank(c, "single_file", WorkspaceSymptoms([]questionbank.Candidate{c}, "single_file")); ok {
		t.Fatal("an answer that failed in more runs than the excuses allow is still tried")
	}
}

// In a level whose program changes its files, a formal failure that neither
// the code's self-tests nor the problem's symptoms explain judges the code:
// it is rejected and reported, the run stops, and the next run, once the
// workspace is restored, goes on to the next answer.
func TestFlaggedLevelJudgesAFailureTheWorkspaceDoesNotExplain(t *testing.T) {
	ctx := context.Background()
	bank := openBank(t)
	adapter := newPlantFiles()
	right := flagCarrier(t, bank, adapter)
	wrong, err := bank.AddCandidate(ctx, right.Ref, questionbank.CandidateInput{Source: "collection:platform_observed", Files: candidate("bad").Files})
	if err != nil {
		t.Fatal(err)
	}
	shared := &fakeShared{}
	r, err := New(bank, nil, Config{Shared: shared}).Run(ctx, adapter, submitRequest("judged"))
	if err != nil || r.Status != "workspace_changed" || r.CandidateID != wrong.ID || adapter.selfTests != 0 || !slices.Contains(r.Diagnostics, workspaceRepairLaterMessage) {
		t.Fatalf("result=%+v err=%v selftests=%d", r, err, adapter.selfTests)
	}
	if c, _ := bank.Candidate(ctx, wrong.ID); c.Status != "rejected" || len(shared.reports) != 1 || shared.reports[0].Result != "failed" {
		t.Fatalf("the judged failure was not kept or reported: %+v reports=%+v", c, shared.reports)
	}
	adapter.restore()
	r, err = New(bank, nil, Config{}).Run(ctx, adapter, submitRequest("next"))
	if err != nil || r.Status != "passed" || r.CandidateID != right.ID || r.ModelCalls != 0 {
		t.Fatalf("result=%+v err=%v", r, err)
	}
}

// What a right program printed in a changed workspace also explains the same
// failure of code that was never self-tested, such as a student's answer
// collected from the platform: it is not rejected, nor reported to the shared
// bank, and passes once the workspace is restored.
func TestSymptomExplainsAFailureOfCodeNeverSelfTested(t *testing.T) {
	ctx := context.Background()
	bank := openBank(t)
	adapter := newPlantFiles()
	right := flagCarrier(t, bank, adapter)
	collected, err := bank.AddCandidate(ctx, right.Ref, questionbank.CandidateInput{Source: "collection:platform_observed", Files: candidate("good, collected").Files})
	if err != nil {
		t.Fatal(err)
	}
	adapter.plants["迎春花"] = true
	shared := &fakeShared{}
	r, err := New(bank, nil, Config{Shared: shared}).Run(ctx, adapter, submitRequest("changed"))
	if err != nil || r.Status != "workspace_changed" || r.CandidateID != collected.ID || !slices.Contains(r.Diagnostics, workspaceStaleMessage) || len(shared.reports) != 0 {
		t.Fatalf("result=%+v err=%v reports=%+v", r, err, shared.reports)
	}
	if c, _ := bank.Candidate(ctx, collected.ID); c.Status == "rejected" || lastResult(c) != "unknown" {
		t.Fatalf("the changed workspace rejected the answer: %+v", c)
	}
	adapter.restore()
	if r, err = New(bank, nil, Config{}).Run(ctx, adapter, submitRequest("restored")); err != nil || r.Status != "passed" || r.CandidateID != collected.ID {
		t.Fatalf("result=%+v err=%v", r, err)
	}
}

// An evaluation leaves the files of every test it ran changed, so in a level
// known to change its files the next one in that workspace fails the hidden
// tests as well. A failing public sample that shows the changed workspace
// puts the whole failure down to it: a right answer is neither rejected nor
// reported, and passes once the workspace is restored.
func TestChangedWorkspaceExplainsTheHiddenFailuresToo(t *testing.T) {
	ctx := context.Background()
	bank := openBank(t)
	adapter := newPlantFiles()
	adapter.hidden = "桃花"
	right := flagCarrier(t, bank, adapter)
	collected, err := bank.AddCandidate(ctx, right.Ref, questionbank.CandidateInput{Source: "collection:platform_observed", Files: candidate("good, collected").Files})
	if err != nil {
		t.Fatal(err)
	}
	adapter.plants["迎春花"], adapter.plants["桃花"] = true, true
	shared := &fakeShared{}
	r, err := New(bank, nil, Config{Shared: shared}).Run(ctx, adapter, submitRequest("changed"))
	if err != nil || r.Status != "workspace_changed" || r.CandidateID != collected.ID || r.Evaluation == nil || r.Evaluation.TestCount-r.Evaluation.PassedCount != 2 || !slices.Contains(r.Diagnostics, workspaceStaleMessage) || len(shared.reports) != 0 {
		t.Fatalf("result=%+v err=%v reports=%+v", r, err, shared.reports)
	}
	if c, _ := bank.Candidate(ctx, collected.ID); c.Status == "rejected" || lastResult(c) != "unknown" {
		t.Fatalf("the changed workspace rejected the answer: %+v", c)
	}
	adapter.restore()
	if r, err = New(bank, nil, Config{}).Run(ctx, adapter, submitRequest("restored")); err != nil || r.Status != "passed" || r.CandidateID != collected.ID {
		t.Fatalf("result=%+v err=%v", r, err)
	}
}

// A wrong answer that prints what a right one prints in a changed workspace
// is excused in maxWorkspaceExcuses runs and judged in the next, however its
// rows were stored: on the LF copy a run makes of an answer stored with CRLF
// line endings, or with the evaluation's report withheld from storage.
func TestWorkspaceExcusesAreBoundedHoweverTheRowsAreStored(t *testing.T) {
	for name, tc := range map[string]struct{ code, note string }{
		"as stored":       {code: "full"},
		"crlf":            {code: "full\r\nint main() {}\r\n"},
		"withheld report": {code: "full", note: "\n编译输出见 https://example.invalid/build.log?token=private"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			bank := openBank(t)
			adapter := newPlantFiles()
			adapter.note = tc.note
			right := flagCarrier(t, bank, adapter)
			if _, err := bank.AddCandidate(ctx, right.Ref, questionbank.CandidateInput{Source: "verified_bank_import", Files: []problem.SolutionFile{{Path: "main.cpp", Content: tc.code}}}); err != nil {
				t.Fatal(err)
			}
			var c questionbank.Candidate
			for run, want := range []string{"unknown", "unknown", "failed"} {
				r, err := New(bank, nil, Config{}).Run(ctx, adapter, submitRequest(fmt.Sprintf("run %d", run+1)))
				c, _ = bank.Candidate(ctx, r.CandidateID)
				if err != nil || r.Status != "workspace_changed" || r.ModelCalls != 0 || !strings.HasPrefix(c.Files[0].Content, "full\n") && c.Files[0].Content != "full" || lastResult(c) != want {
					t.Fatalf("run %d: result=%+v err=%v recorded=%q", run+1, r, err, lastResult(c))
				}
			}
			stored := c.Validations[len(c.Validations)-1].Feedback
			if withheld := stored == publicText("https://example.invalid/?token=private"); withheld != (tc.note != "") {
				t.Fatalf("report stored as %q", stored)
			}
			if _, ok := StoredAnswerRank(c, "single_file", map[string]bool{failingTest{sampleKey("迎春花", plantRecord), "增加失败"}.symptom(): true}); ok {
				t.Fatal("an answer judged after its excuses is still tried")
			}
		})
	}
}

// A row of a failure a changed workspace explained judged nothing, so it
// leaves the other rules that order or re-admit an answer as they were.
func TestExcusedRowsJudgeNothingForTheOtherRules(t *testing.T) {
	files := candidate("good").Files
	hash, err := problem.HashFiles(files)
	if err != nil {
		t.Fatal(err)
	}
	base := questionbank.Candidate{ID: 1, Status: "rejected", FilesHash: hash, CandidateInput: questionbank.CandidateInput{Files: files}, Ref: questionbank.Ref{RevisionHash: "rev", ContractHash: "contract"}}
	excused := formalRow(base, "run_2", 2, 1, plantFailure)
	excused.Result = "unknown"
	for name, failure := range map[string]answer.Feedback{
		"start-up log in front":     {Kind: "selftest", Stdin: "x", ExpectedStdout: "ok", ActualStdout: "Building prefix dict\nok\n"},
		"runner that did not start": {Kind: "selftest", Stdin: "x", ExpectedStdout: "ok", ActualStdout: "Django启动失败\n", Message: "Django启动失败\n"},
	} {
		c := base
		c.Validations = []questionbank.Validation{selfTestRow(base, "run_1", "failed", failure), excused}
		if rank, ok := StoredAnswerRank(c, "single_file", nil); !ok || rank != 7 {
			t.Errorf("%s: rank=%d ok=%v", name, rank, ok)
		}
	}
	passed := formalRow(base, "run_0", 2, 2, "")
	passed.Result = "passed"
	c := base
	c.Validations = []questionbank.Validation{passed, formalRow(base, "run_1", 2, 0, "\nPublic test: input=\"玫瑰\" expected=\"删除失败\" actual=\"wrong\""), excused}
	if !failedFormallyLast(c) {
		t.Fatal("an excused evaluation hid the failure before it")
	}
}

// flagCarrier stores a right answer whose formal evaluation contradicted its
// self-tests before 2026-12-15, which recorded it as failed.
func flagCarrier(t *testing.T, bank *questionbank.Store, adapter Adapter) questionbank.Candidate {
	t.Helper()
	ctx := context.Background()
	loaded, err := adapter.Load(ctx, Target{})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := bank.UpsertSnapshot(ctx, loaded.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := bank.AddCandidate(ctx, ref, questionbank.CandidateInput{Source: "model", Files: []problem.SolutionFile{{Path: "main.cpp", Content: "good"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range plantContradiction(stored, "run_old") {
		if err := bank.RecordValidation(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	c, err := bank.Candidate(ctx, stored.ID)
	if err != nil || c.Status != "rejected" {
		t.Fatalf("flag carrier: %+v %v", c, err)
	}
	return c
}

// plantContradiction is the evidence of 2026-12-14: both samples passed in
// the self-test, then the formal test of 迎春花 printed 增加失败.
func plantContradiction(c questionbank.Candidate, run string) []questionbank.Validation {
	return []questionbank.Validation{
		selfTestRow(c, run, "passed", answer.Feedback{Kind: "selftest_passed", Stdin: "大叶风毛菊", ExpectedStdout: "增加失败", ActualStdout: "增加失败\r\n"}),
		selfTestRow(c, run, "passed", answer.Feedback{Kind: "selftest_passed", Stdin: "迎春花", ExpectedStdout: plantRecord, ActualStdout: plantRecord + "\r\n"}),
		formalRow(c, run, 2, 1, plantFailure),
	}
}

var plantFailure = fmt.Sprintf("\nPublic test: input=%q expected=%q actual=%q", "迎春花", plantRecord, "增加失败\n")

// In a level not known to change its files, a formal failure on a sample the
// self-test passed is still the code's when another test failed too, here a
// hidden one: that failure is no evidence that the program changes its files.
func TestFormalFailureBeyondTheSelfTestedSamplesIsRepaired(t *testing.T) {
	adapter := newPlantFiles()
	adapter.hidden, adapter.hiddenBug = "桃花", true
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("good"), candidate("bad")}}
	req := submitRequest("hidden")
	req.MaxModelCalls = 2
	r, _ := New(openBank(t), provider, Config{}).Run(context.Background(), adapter, req)
	if r.Status == "workspace_changed" || provider.calls != 2 || slices.Contains(r.Diagnostics, workspaceChangedMessage) {
		t.Fatalf("a hidden failure was put down to the workspace: result=%+v model=%d", r, provider.calls)
	}
}

// queryLevel is a level whose public samples list an input without its
// expected output (2026-12-14, 基于BF算法的植物关键信息查询). The formal
// evaluation checks the program against the outputs the platform did not show.
type queryLevel struct {
	fakeAdapter
	outputs map[string]string
}

func newQueryLevel(tests ...problem.PublicTest) *queryLevel {
	snap := testSnapshot()
	snap.EditMode = "single_file"
	snap.PublicTests = tests
	return &queryLevel{fakeAdapter: fakeAdapter{snap: snap}, outputs: map[string]string{"枝条弯曲": "落萼叶下珠", "龙骨瓣近半月形": "南岭黄檀\n闽槐", "花瓣不存在": "山桂花\n栀子皮", "先端截形或圆形": "粗茎秦艽"}}
}

func (a *queryLevel) run(code, input string) string {
	if code != "good" {
		return "wrong\r\n"
	}
	return strings.ReplaceAll(a.outputs[input], "\n", "\r\n") + "\r\n"
}

func (a *queryLevel) SelfTest(_ context.Context, _ Target, file problem.SolutionFile, input, expected string) (SelfTest, error) {
	a.selfTests++
	out := a.run(file.Content, input)
	return SelfTest{Completed: true, ProcessFinishedSeen: true, Output: out, Matches: educoder.PublicOutputMatches(out, expected)}, nil
}

func (a *queryLevel) Submit(_ context.Context, _ Target, file problem.SolutionFile) (Evaluation, error) {
	a.submits++
	return evaluate(a.snap.PublicTests, func(test problem.PublicTest) (string, string) {
		return a.run(file.Content, test.Stdin), a.outputs[test.Stdin]
	}), nil
}

func TestSamplesWithoutExpectedOutputAreLeftToTheFormalEvaluation(t *testing.T) {
	adapter := newQueryLevel(problem.PublicTest{Stdin: "枝条弯曲"}, problem.PublicTest{Stdin: "龙骨瓣近半月形", ExpectedStdout: "\n"}, problem.PublicTest{Stdin: "花瓣不存在", ExpectedStdout: "山桂花\n栀子皮"})
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("good")}}
	r, err := New(openBank(t), provider, Config{}).Run(context.Background(), adapter, submitRequest("bf"))
	if err != nil || r.Status != "passed" || provider.calls != 1 || adapter.selfTests != 1 || adapter.submits != 1 || !slices.Contains(r.Diagnostics, fmt.Sprintf(noOracleSkipMessage, 2)) {
		t.Fatalf("result=%+v err=%v model=%d selftests=%d submits=%d", r, err, provider.calls, adapter.selfTests, adapter.submits)
	}
}

func TestLevelWithOnlyInputSamplesGoesStraightToTheFormalEvaluation(t *testing.T) {
	adapter := newQueryLevel(problem.PublicTest{Stdin: "先端截形或圆形"})
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("good")}}
	r, err := New(openBank(t), provider, Config{}).Run(context.Background(), adapter, submitRequest("kmp"))
	if err != nil || r.Status != "passed" || adapter.selfTests != 0 || adapter.submits != 1 || r.SelfTestStatus != "skipped" {
		t.Fatalf("result=%+v err=%v selftests=%d submits=%d", r, err, adapter.selfTests, adapter.submits)
	}
}

// Answers that runs before 2026-12-15 rejected on such samples, on a changed
// workspace, or on both, are tried again before the model is paid.
func TestAnswersRejectedOnlyByWhatJudgedNothingAreTriedAgain(t *testing.T) {
	ctx := context.Background()
	inputOnly := func(c questionbank.Candidate) []questionbank.Validation {
		return []questionbank.Validation{
			selfTestRow(c, "run_old", "failed", answer.Feedback{Kind: "selftest", Message: "落萼叶下珠\r\n", Stdin: "枝条弯曲", ActualStdout: "落萼叶下珠\r\n"}),
			selfTestRow(c, "run_old", "passed", answer.Feedback{Kind: "selftest_passed", Stdin: "花瓣不存在", ExpectedStdout: "山桂花\n栀子皮", ActualStdout: "山桂花\r\n栀子皮\r\n"}),
		}
	}
	for name, tc := range map[string]struct {
		adapter Adapter
		rows    func(stored questionbank.Candidate) []questionbank.Validation
	}{
		"input-only sample": {
			adapter: newQueryLevel(problem.PublicTest{Stdin: "枝条弯曲"}, problem.PublicTest{Stdin: "花瓣不存在", ExpectedStdout: "山桂花\n栀子皮"}),
			rows:    inputOnly,
		},
		"changed workspace": {
			adapter: newPlantFiles(),
			rows:    func(c questionbank.Candidate) []questionbank.Validation { return plantContradiction(c, "run_old") },
		},
		"both": {
			adapter: newQueryLevel(problem.PublicTest{Stdin: "枝条弯曲"}, problem.PublicTest{Stdin: "花瓣不存在", ExpectedStdout: "山桂花\n栀子皮"}),
			rows: func(c questionbank.Candidate) []questionbank.Validation {
				return append(inputOnly(c), formalRow(c, "run_old", 2, 1, fmt.Sprintf("\nPublic test: input=%q expected=%q actual=%q", "花瓣不存在", "山桂花\n栀子皮", "")))
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			bank := openBank(t)
			loaded, err := tc.adapter.Load(ctx, Target{})
			if err != nil {
				t.Fatal(err)
			}
			ref, err := bank.UpsertSnapshot(ctx, loaded.Snapshot)
			if err != nil {
				t.Fatal(err)
			}
			stored, err := bank.AddCandidate(ctx, ref, questionbank.CandidateInput{Source: "collection:platform_observed", Files: candidate("good").Files})
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range tc.rows(stored) {
				if err := bank.RecordValidation(ctx, row); err != nil {
					t.Fatal(err)
				}
			}
			if c, err := bank.Candidate(ctx, stored.ID); err != nil || c.Status != "rejected" {
				t.Fatalf("stored answer is not rejected: %+v %v", c, err)
			}
			r, err := New(bank, nil, Config{}).Run(ctx, tc.adapter, submitRequest(name))
			if err != nil || r.Status != "passed" || r.ModelCalls != 0 || r.CandidateID != stored.ID {
				t.Fatalf("result=%+v err=%v", r, err)
			}
		})
	}
}

func selfTestRow(c questionbank.Candidate, run, result string, f answer.Feedback) questionbank.Validation {
	return questionbank.Validation{CandidateID: c.ID, Kind: "selftest", Result: result, FilesHash: c.FilesHash, SavedFilesHash: c.FilesHash, RevisionHash: c.RevisionHash, ContractHash: c.ContractHash, Feedback: feedbackString([]answer.Feedback{f}), RunID: run, Terminal: true, Complete: true, TestCount: 1, PassedCount: boolInt(result == "passed")}
}

func formalRow(c questionbank.Candidate, run string, tests, passed int, lines string) questionbank.Validation {
	return questionbank.Validation{CandidateID: c.ID, Kind: "formal", Result: "failed", FilesHash: c.FilesHash, SavedFilesHash: c.FilesHash, SubmittedFilesHash: c.FilesHash, RevisionHash: c.RevisionHash, ContractHash: c.ContractHash, Feedback: fmt.Sprintf("共有%d组测试集，其中有%d组测试结果不匹配。详情如下：", tests, tests-passed) + lines, RunID: run, Terminal: true, Complete: true, TestCount: tests, PassedCount: passed}
}

func TestWhatAChangedWorkspaceExplains(t *testing.T) {
	line := func(input, expected, actual string) string {
		return fmt.Sprintf("\nPublic test: input=%q expected=%q actual=%q", input, expected, actual)
	}
	// The self-test saw the sample with CRLF and final newlines; the
	// evaluation reports it without them.
	passed := map[string]bool{sampleKey("迎春花\r\n", plantRecord+"\r\n"): true, sampleKey("大叶风毛菊", "增加失败"): true}
	symptoms := map[string]bool{failingTest{sampleKey("火焰草", "火焰草#记录"), "删除失败"}.symptom(): true}
	header := "共有2组测试集，其中有1组测试结果不匹配。详情如下："
	for name, tc := range map[string]struct {
		feedback      string
		tests, passed int
		// contradicted: every failing test is a sample the self-test
		// passed; shown: a failing sample shows a changed workspace.
		contradicted, shown bool
	}{
		"self-tested sample":       {header + line("迎春花", plantRecord, "增加失败\n"), 2, 1, true, true},
		"known symptom":            {header + line("火焰草", "火焰草#记录", "删除失败\r\n"), 2, 1, false, true},
		"other output":             {header + line("火焰草", "火焰草#记录", "wrong\n"), 2, 1, false, false},
		"sample never self-tested": {header + line("玫瑰", "删除失败", "\n"), 2, 1, false, false},
		"and a hidden test":        {header + line("迎春花", plantRecord, "增加失败\n"), 3, 1, false, true},
		"and another sample":       {header + line("迎春花", plantRecord, "增加失败\n") + line("玫瑰", "删除失败", "\n"), 3, 1, false, true},
		"more listed than failed":  {header + line("迎春花", plantRecord, "增加失败\n") + line("玫瑰", "删除失败", "\n"), 2, 1, false, false},
		"hidden test only":         {header, 2, 1, false, false},
		"malformed line":           {header + "\nPublic test: input=迎春花", 2, 1, false, false},
		"no test count":            {header + line("迎春花", plantRecord, "增加失败\n"), 0, 0, false, false},
	} {
		if got := selfTestsContradicted(tc.feedback, tc.tests, tc.passed, passed); got != tc.contradicted {
			t.Errorf("%s: contradicted=%v, want %v", name, got, tc.contradicted)
		}
		if got := changedWorkspaceShows(tc.feedback, tc.tests, tc.passed, passed, symptoms); got != tc.shown {
			t.Errorf("%s: shown=%v, want %v", name, got, tc.shown)
		}
	}
}

func TestWorkspaceEvidenceAndItsBound(t *testing.T) {
	c := questionbank.Candidate{ID: 1, Status: "rejected", FilesHash: "h", Ref: questionbank.Ref{RevisionHash: "rev", ContractHash: "contract"}}
	c.Validations = plantContradiction(c, "run_1")
	symptoms := WorkspaceSymptoms([]questionbank.Candidate{c}, "single_file")
	if len(symptoms) != 1 || !symptoms[failingTest{sampleKey("迎春花", plantRecord), "增加失败"}.symptom()] || len(WorkspaceSymptoms([]questionbank.Candidate{c}, "terminal")) != 0 {
		t.Fatalf("symptoms=%v", symptoms)
	}
	// Failures recorded as failed before 2026-12-15, in however many runs,
	// leave every excuse; each run that excused a failure uses one, whatever
	// storage kept of its report.
	legacy := c
	legacy.Validations = append(slices.Clone(c.Validations), formalRow(c, "run_2", 2, 1, plantFailure), formalRow(c, "run_3", 2, 1, plantFailure))
	for excuses, want := range map[int]bool{0: true, 1: true, 2: false} {
		bounded := legacy
		bounded.Validations = slices.Clone(legacy.Validations)
		for run := range excuses {
			row := formalRow(c, fmt.Sprintf("run_excused_%d", run), 2, 1, plantFailure)
			row.Result, row.Feedback = "unknown", publicText("?token=private https://example.invalid/?token=private")
			bounded.Validations = append(bounded.Validations, row, row)
		}
		if got := excusedRuns(bounded); got != excuses {
			t.Errorf("%d runs counted as %d", excuses, got)
		}
		if got := judgedNothingOnlyRejection(bounded, symptoms); got != want {
			t.Errorf("after %d excused runs re-admitted=%v, want %v", excuses, got, want)
		}
	}
	if failedFormallyLast(questionbank.Candidate{FilesHash: "h", Validations: c.Validations}) {
		t.Fatal("a contradicted formal failure counted as the code's")
	}
	judged := c
	judged.Validations = append(append([]questionbank.Validation(nil), c.Validations...), formalRow(c, "run_2", 2, 0, "\nPublic test: input=\"玫瑰\" expected=\"删除失败\" actual=\"wrong\""))
	if !failedFormallyLast(judged) || judgedNothingOnlyRejection(judged, symptoms) {
		t.Fatal("a failure nothing explains was excused")
	}
	if rank, ok := StoredAnswerRank(c, "single_file", symptoms); !ok || rank != 7 {
		t.Fatalf("rank=%d ok=%v", rank, ok)
	}
}
