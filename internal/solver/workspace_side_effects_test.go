package solver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"educoder-cli/internal/answer"
	"educoder-cli/internal/cloudbank"
	"educoder-cli/internal/educoder"
	"educoder-cli/internal/problem"
	"educoder-cli/internal/questionbank"
)

// plantRecord is what the add-a-plant level of 2026-12-14 prints after adding
// 迎春花 to its data file.
const plantRecord = "迎春花#Jasminum nudiflorum#黑龙江@吉林#落叶灌木"

// plantFiles is a level whose program adds a plant to a data file in the
// level's experiment repository, which the self-test and the formal evaluation
// share. Adding a plant that is not there prints its record and writes it to
// the file; adding one already there prints 增加失败. The file stays changed
// until the repository is reset.
type plantFiles struct {
	fakeAdapter
	plants map[string]bool
	// hidden is a plant the formal evaluation adds in a test it does not
	// show, after the public ones; hiddenBug makes every program fail it.
	hidden    string
	hiddenBug bool
	// note ends the report of a failed evaluation.
	note string
	// resets counts the repository resets; resetErr fails them, and
	// resetKeepsFiles makes them leave the data file as it is.
	resets          int
	resetErr        error
	resetKeepsFiles bool
}

func newPlantFiles() *plantFiles {
	snap := testSnapshot()
	snap.EditMode = "single_file"
	snap.PublicTests = []problem.PublicTest{{Stdin: "大叶风毛菊", ExpectedStdout: "增加失败"}, {Stdin: "迎春花", ExpectedStdout: plantRecord}}
	a := &plantFiles{fakeAdapter: fakeAdapter{snap: snap}}
	a.restore()
	return a
}

// restore is the data file as the platform ships it.
func (a *plantFiles) restore() { a.plants = map[string]bool{"大叶风毛菊": true} }

// ResetRepository is the task page's 重置代码仓库.
func (a *plantFiles) ResetRepository(context.Context, Target) error {
	a.resets++
	if a.resetErr != nil {
		return a.resetErr
	}
	if !a.resetKeepsFiles {
		a.restore()
	}
	return nil
}

// withoutReset is an adapter that cannot reset the repository.
type withoutReset struct{ Adapter }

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
// it there. That failure judged nothing: it is recorded as unknown and not
// reported, and the same code passes after a reset, in the same run. The next
// run of the problem skips the self-test and resets before evaluating.
func TestFormalFailureOnSamplesTheSelfTestPassedResetsTheRepository(t *testing.T) {
	ctx := context.Background()
	bank := openBank(t)
	adapter := newPlantFiles()
	shared := &fakeShared{}
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("good"), candidate("good, again")}}
	r, err := New(bank, provider, Config{Shared: shared}).Run(ctx, adapter, submitRequest("first"))
	if err != nil || r.Status != "passed" || provider.calls != 1 || adapter.selfTests != 2 || adapter.submits != 2 || adapter.resets != 1 || !slices.Contains(r.Diagnostics, workspaceFoundMessage) || !slices.Contains(r.Diagnostics, workspaceResetMessage) {
		t.Fatalf("result=%+v err=%v model=%d selftests=%d submits=%d resets=%d", r, err, provider.calls, adapter.selfTests, adapter.submits, adapter.resets)
	}
	c, err := bank.Candidate(ctx, r.CandidateID)
	if err != nil || c.Status != "upstream_verified" || len(c.Validations) != 4 {
		t.Fatalf("candidate=%+v err=%v", c, err)
	}
	if changed, after := c.Validations[2], c.Validations[3]; changed.Result != "unknown" || changed.RepositoryReset || after.Result != "passed" || !after.RepositoryReset {
		t.Fatalf("rows=%+v", c.Validations)
	}
	if len(shared.reports) != 1 || shared.reports[0].Result != "passed" {
		t.Fatalf("the changed files' failure was reported: %+v", shared.reports)
	}
	// Another account's run: the problem is known to change its files.
	other := newPlantFiles()
	if r, err = New(bank, provider, Config{}).Run(ctx, other, submitRequest("second")); err != nil || r.Status != "passed" || r.ModelCalls != 0 || other.selfTests != 0 || other.resets != 1 || other.submits != 1 {
		t.Fatalf("second run: result=%+v err=%v selftests=%d resets=%d submits=%d", r, err, other.selfTests, other.resets, other.submits)
	}
}

func lastResult(c questionbank.Candidate) string {
	if len(c.Validations) == 0 {
		return ""
	}
	return c.Validations[len(c.Validations)-1].Result
}

// A run with no evaluation left to evaluate the code again stops without a
// model call; the next run resets the repository and the same code passes.
func TestChangedFilesFoundOnTheLastEvaluationLeaveTheAnswerForTheNextRun(t *testing.T) {
	ctx := context.Background()
	bank := openBank(t)
	adapter := newPlantFiles()
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("good"), candidate("good, again")}}
	req := submitRequest("last")
	req.MaxEvaluations = 1
	r, err := New(bank, provider, Config{}).Run(ctx, adapter, req)
	if err != nil || r.Status != "workspace_changed" || provider.calls != 1 || adapter.submits != 1 || adapter.resets != 0 || !slices.Contains(r.Diagnostics, workspaceRetryMessage) {
		t.Fatalf("result=%+v err=%v model=%d submits=%d resets=%d", r, err, provider.calls, adapter.submits, adapter.resets)
	}
	id := r.CandidateID
	if c, _ := bank.Candidate(ctx, id); c.Status == "rejected" || lastResult(c) != "unknown" {
		t.Fatalf("the changed files rejected the answer: %+v", c)
	}
	req.IdempotencyKey = "next"
	if r, err = New(bank, provider, Config{}).Run(ctx, adapter, req); err != nil || r.Status != "passed" || r.CandidateID != id || r.ModelCalls != 0 || adapter.selfTests != 2 || adapter.resets != 1 {
		t.Fatalf("next run: result=%+v err=%v selftests=%d resets=%d", r, err, adapter.selfTests, adapter.resets)
	}
}

// In a level known to change its files, every formal evaluation follows a
// reset and judges the code: a wrong answer, here one printing what a right
// one prints on changed files, is rejected and reported, and the model's
// repair is evaluated in the same run, after another reset.
func TestFlaggedLevelResetsBeforeEveryEvaluation(t *testing.T) {
	ctx := context.Background()
	bank := openBank(t)
	adapter := newPlantFiles()
	right := flagCarrier(t, bank, adapter)
	wrong, err := bank.AddCandidate(ctx, right.Ref, questionbank.CandidateInput{Source: "verified_bank_import", Files: candidate("full").Files})
	if err != nil {
		t.Fatal(err)
	}
	adapter.plants["迎春花"] = true
	shared := &fakeShared{}
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("good, repaired")}}
	r, err := New(bank, provider, Config{Shared: shared}).Run(ctx, adapter, submitRequest("judged"))
	if err != nil || r.Status != "passed" || provider.calls != 1 || adapter.selfTests != 0 || adapter.resets != 2 || adapter.submits != 2 || !slices.Contains(r.Diagnostics, workspaceSkipMessage) {
		t.Fatalf("result=%+v err=%v model=%d selftests=%d resets=%d submits=%d", r, err, provider.calls, adapter.selfTests, adapter.resets, adapter.submits)
	}
	c, _ := bank.Candidate(ctx, wrong.ID)
	if c.Status != "rejected" || !c.Validations[len(c.Validations)-1].RepositoryReset || len(shared.reports) != 2 || shared.reports[0].Result != "failed" || shared.reports[1].Result != "passed" {
		t.Fatalf("the judged failure was not kept or reported: %+v reports=%+v", c, shared.reports)
	}
	if _, ok := StoredAnswerRank(c, "single_file", true); ok {
		t.Fatal("an answer that failed after a reset is still tried")
	}
}

// An answer that failed on files an earlier run had changed is tried again,
// and passes after the reset.
func TestAnswerRejectedOnChangedFilesPassesAfterAReset(t *testing.T) {
	ctx := context.Background()
	bank := openBank(t)
	adapter := newPlantFiles()
	right := flagCarrier(t, bank, adapter)
	adapter.plants["迎春花"] = true
	shared := &fakeShared{}
	r, err := New(bank, nil, Config{Shared: shared}).Run(ctx, adapter, submitRequest("dirty"))
	if err != nil || r.Status != "passed" || r.CandidateID != right.ID || adapter.selfTests != 0 || adapter.resets != 1 || len(shared.reports) != 1 {
		t.Fatalf("result=%+v err=%v selftests=%d resets=%d reports=%+v", r, err, adapter.selfTests, adapter.resets, shared.reports)
	}
}

// A run that cannot reset the repository of a level known to change its
// files evaluates nothing and calls no model.
func TestLevelThatCannotBeResetIsNotEvaluated(t *testing.T) {
	for name, tc := range map[string]struct {
		adapter func(*plantFiles) Adapter
	}{
		"reset refused": {func(a *plantFiles) Adapter {
			a.resetErr = errors.New("头歌拒绝重置代码仓库：作业已截止，不能再作答")
			return a
		}},
		"no reset": {func(a *plantFiles) Adapter { return withoutReset{a} }},
	} {
		t.Run(name, func(t *testing.T) {
			bank := openBank(t)
			plants := newPlantFiles()
			flagCarrier(t, bank, plants)
			provider := &fakeProvider{candidates: []answer.Candidate{candidate("good")}}
			r, err := New(bank, provider, Config{}).Run(context.Background(), tc.adapter(plants), submitRequest(name))
			if err != nil || r.Status != "workspace_changed" || plants.submits != 0 || provider.calls != 0 || !slices.Contains(r.Diagnostics, workspaceResetFailedMessage) {
				t.Fatalf("result=%+v err=%v submits=%d model=%d", r, err, plants.submits, provider.calls)
			}
		})
	}
}

// A failure after a reset on samples the same code printed right in a
// self-test means the reset did not restore the files: it judges nothing,
// and the run stops without a model call.
func TestResetThatLeavesTheFilesChangedJudgesNothing(t *testing.T) {
	ctx := context.Background()
	bank := openBank(t)
	adapter := newPlantFiles()
	right := flagCarrier(t, bank, adapter)
	adapter.plants["迎春花"], adapter.resetKeepsFiles = true, true
	shared := &fakeShared{}
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("good, again")}}
	for run := range 2 {
		r, err := New(bank, provider, Config{Shared: shared}).Run(ctx, adapter, submitRequest(fmt.Sprintf("run %d", run)))
		if err != nil || r.Status != "workspace_changed" || r.CandidateID != right.ID || provider.calls != 0 || len(shared.reports) != 0 || !slices.Contains(r.Diagnostics, workspaceResetIneffectiveMessage) {
			t.Fatalf("run %d: result=%+v err=%v model=%d reports=%+v", run, r, err, provider.calls, shared.reports)
		}
	}
	if c, _ := bank.Candidate(ctx, right.ID); lastResult(c) != "unknown" || !c.Validations[len(c.Validations)-1].RepositoryReset {
		t.Fatalf("rows=%+v", c.Validations)
	}
}

// An answer that passed a complete formal evaluation of this problem is not
// self-tested, so on files an earlier run changed its formal evaluation is
// the first to fail. That pass covered the public tests it fails, so the
// failure judged nothing: the same code passes after a reset and nothing is
// reported against it. The problem is not marked: a fresh repository is
// evaluated without a reset, and the next changed one is met the same way,
// by the pass recorded here when the shared bank does not answer.
func TestVerifiedAnswerFailingOnChangedFilesPassesAfterAReset(t *testing.T) {
	ctx := context.Background()
	bank := openBank(t)
	adapter := newPlantFiles()
	adapter.plants["迎春花"] = true
	shared := &fakeShared{answers: []cloudbank.ProgrammingCandidate{sharedAnswer("good", cloudbank.TrustVerified)}}
	r, err := New(bank, nil, Config{Shared: shared}).Run(ctx, adapter, submitRequest("changed"))
	if err != nil || r.Status != "passed" || r.ModelCalls != 0 || adapter.selfTests != 0 || adapter.submits != 2 || adapter.resets != 1 || !slices.Contains(r.Diagnostics, workspaceSuspectedMessage) || !slices.Contains(r.Diagnostics, workspaceResetMessage) {
		t.Fatalf("result=%+v err=%v selftests=%d submits=%d resets=%d", r, err, adapter.selfTests, adapter.submits, adapter.resets)
	}
	c, err := bank.Candidate(ctx, r.CandidateID)
	if err != nil || len(c.Validations) != 2 || c.Validations[0].Result != "unknown" || c.Validations[0].RepositoryReset || c.Validations[1].Result != "passed" || !c.Validations[1].RepositoryReset {
		t.Fatalf("rows=%+v err=%v", c.Validations, err)
	}
	if len(shared.reports) != 1 || shared.reports[0].Result != "passed" {
		t.Fatalf("the changed files' failure was reported: %+v", shared.reports)
	}
	if all, err := bank.Lookup(ctx, c.Ref); err != nil || ChangesWorkspace(all, "single_file") {
		t.Fatalf("a verified answer's failure marked the problem: err=%v", err)
	}
	fresh := newPlantFiles()
	if r, err = New(bank, nil, Config{Shared: shared}).Run(ctx, fresh, submitRequest("fresh")); err != nil || r.Status != "passed" || fresh.selfTests != 0 || fresh.submits != 1 || fresh.resets != 0 {
		t.Fatalf("fresh repository: result=%+v err=%v selftests=%d submits=%d resets=%d", r, err, fresh.selfTests, fresh.submits, fresh.resets)
	}
	offline := newPlantFiles()
	offline.plants["迎春花"] = true
	if r, err = New(bank, nil, Config{}).Run(ctx, offline, submitRequest("offline")); err != nil || r.Status != "passed" || offline.selfTests != 0 || offline.submits != 2 || offline.resets != 1 {
		t.Fatalf("changed repository, no shared bank: result=%+v err=%v selftests=%d submits=%d resets=%d", r, err, offline.selfTests, offline.submits, offline.resets)
	}
}

// A failure after the reset judges a verified answer, as a platform that
// changed can make once-right code fail: it is reported, and the model's
// repair is evaluated in the same run, after another reset.
func TestVerifiedAnswerThatFailsAfterTheResetIsJudged(t *testing.T) {
	adapter := newPlantFiles()
	shared := &fakeShared{answers: []cloudbank.ProgrammingCandidate{sharedAnswer("full", cloudbank.TrustVerified)}}
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("good, repaired")}}
	r, err := New(openBank(t), provider, Config{Shared: shared}).Run(context.Background(), adapter, submitRequest("changed platform"))
	if err != nil || r.Status != "passed" || provider.calls != 1 || adapter.selfTests != 0 || adapter.submits != 3 || adapter.resets != 2 {
		t.Fatalf("result=%+v err=%v model=%d selftests=%d submits=%d resets=%d", r, err, provider.calls, adapter.selfTests, adapter.submits, adapter.resets)
	}
	if len(shared.reports) != 2 || shared.reports[0].Result != "failed" || !shared.reports[0].FromCloud || shared.reports[1].Result != "passed" {
		t.Fatalf("reports=%+v", shared.reports)
	}
}

// A verified answer that also fails a hidden test is judged at once: its
// pass says nothing about a failure the public tests do not show.
func TestVerifiedAnswerFailingAHiddenTestIsJudged(t *testing.T) {
	adapter := newPlantFiles()
	adapter.plants["迎春花"] = true
	adapter.hidden, adapter.hiddenBug = "桃花", true
	shared := &fakeShared{answers: []cloudbank.ProgrammingCandidate{sharedAnswer("good", cloudbank.TrustVerified)}}
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("bad")}}
	req := submitRequest("hidden")
	req.MaxModelCalls = 1
	r, _ := New(openBank(t), provider, Config{Shared: shared}).Run(context.Background(), adapter, req)
	if adapter.resets != 0 || slices.Contains(r.Diagnostics, workspaceSuspectedMessage) || len(shared.reports) == 0 || shared.reports[0].Result != "failed" {
		t.Fatalf("a hidden failure was put down to the workspace: result=%+v resets=%d reports=%+v", r, adapter.resets, shared.reports)
	}
}

// A row of a failure a changed repository explained judged nothing, so it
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
		if rank, ok := StoredAnswerRank(c, "single_file", false); !ok || rank != 7 {
			t.Errorf("%s: rank=%d ok=%v", name, rank, ok)
		}
	}
	passed := formalRow(base, "run_0", 2, 2, "")
	passed.Result = "passed"
	c := base
	c.Validations = []questionbank.Validation{passed, formalRow(base, "run_1", 2, 0, "\nPublic test: input=\"玫瑰\" expected=\"删除失败\" actual=\"wrong\""), excused}
	if !failedFormallyLast(c, false) {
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
	if r.Status == "workspace_changed" || provider.calls != 2 || adapter.resets != 0 || slices.Contains(r.Diagnostics, workspaceFoundMessage) {
		t.Fatalf("a hidden failure was put down to the workspace: result=%+v model=%d resets=%d", r, provider.calls, adapter.resets)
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

// ResetRepository is the task page's 重置代码仓库, which leaves a query
// level's files as they were.
func (a *queryLevel) ResetRepository(context.Context, Target) error { return nil }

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

// Only a complete formal evaluation of the same problem that passed every
// test, with exactly these bytes saved and submitted, shows that the code
// passes it.
func TestOnlyACompleteFormalPassOfTheSameBytesCounts(t *testing.T) {
	c := questionbank.Candidate{ID: 1, FilesHash: "h", Ref: questionbank.Ref{RevisionHash: "rev", ContractHash: "contract"}}
	pass := formalRow(c, "run_1", 2, 2, "")
	pass.Result = "passed"
	if !formalPassRow(pass, "h", c.Ref) {
		t.Fatal("a full pass was not counted")
	}
	for name, change := range map[string]func(*questionbank.Validation){
		"partial":            func(v *questionbank.Validation) { v.PassedCount = 1 },
		"no test count":      func(v *questionbank.Validation) { v.TestCount, v.PassedCount = 0, 0 },
		"not finished":       func(v *questionbank.Validation) { v.Terminal = false },
		"other bytes saved":  func(v *questionbank.Validation) { v.SavedFilesHash = "other" },
		"other bytes run":    func(v *questionbank.Validation) { v.SubmittedFilesHash = "other" },
		"other revision":     func(v *questionbank.Validation) { v.RevisionHash = "older" },
		"other contract":     func(v *questionbank.Validation) { v.ContractHash = "older" },
		"self-test":          func(v *questionbank.Validation) { v.Kind = "selftest" },
		"terminal workspace": func(v *questionbank.Validation) { v.Kind = "formal_workspace" },
		"failed":             func(v *questionbank.Validation) { v.Result = "failed" },
	} {
		v := pass
		change(&v)
		if formalPassRow(v, "h", c.Ref) {
			t.Errorf("%s: counted as a pass", name)
		}
	}
	if formalPassRow(pass, "", c.Ref) {
		t.Error("a pass of no bytes was counted")
	}
}

func TestWhatAChangedRepositoryExplains(t *testing.T) {
	line := func(input, expected, actual string) string {
		return fmt.Sprintf("\nPublic test: input=%q expected=%q actual=%q", input, expected, actual)
	}
	// The self-test saw the sample with CRLF and final newlines; the
	// evaluation reports it without them.
	passed := map[string]bool{sampleKey("迎春花\r\n", plantRecord+"\r\n"): true, sampleKey("大叶风毛菊", "增加失败"): true}
	header := "共有2组测试集，其中有1组测试结果不匹配。详情如下："
	for name, tc := range map[string]struct {
		feedback      string
		tests, passed int
		// contradicted: every failing test is a sample the self-test passed;
		// publicOnly: every failing test is a listed public test.
		contradicted, publicOnly bool
	}{
		"self-tested sample":       {header + line("迎春花", plantRecord, "增加失败\n"), 2, 1, true, true},
		"sample never self-tested": {header + line("玫瑰", "删除失败", "\n"), 2, 1, false, true},
		"and a hidden test":        {header + line("迎春花", plantRecord, "增加失败\n"), 3, 1, false, false},
		"and another sample":       {header + line("迎春花", plantRecord, "增加失败\n") + line("玫瑰", "删除失败", "\n"), 3, 1, false, true},
		"more listed than failed":  {header + line("迎春花", plantRecord, "增加失败\n") + line("玫瑰", "删除失败", "\n"), 2, 1, false, false},
		"hidden test only":         {header, 2, 1, false, false},
		"malformed line":           {header + "\nPublic test: input=迎春花", 2, 1, false, false},
		"no test count":            {header + line("迎春花", plantRecord, "增加失败\n"), 0, 0, false, false},
	} {
		if got := selfTestsContradicted(tc.feedback, tc.tests, tc.passed, passed); got != tc.contradicted {
			t.Errorf("%s: contradicted=%v, want %v", name, got, tc.contradicted)
		}
		if got := publicFailuresOnly(tc.feedback, tc.tests, tc.passed); got != tc.publicOnly {
			t.Errorf("%s: public only=%v, want %v", name, got, tc.publicOnly)
		}
	}
}

// In a problem whose program changes its files, only a failure after a reset
// judges an answer; the ones before judged nothing, however many.
func TestOnlyAFailureAfterAResetJudgesAnAnswer(t *testing.T) {
	c := questionbank.Candidate{ID: 1, Status: "rejected", FilesHash: "h", Ref: questionbank.Ref{RevisionHash: "rev", ContractHash: "contract"}}
	c.Validations = plantContradiction(c, "run_1")
	if !ChangesWorkspace([]questionbank.Candidate{c}, "single_file") || ChangesWorkspace([]questionbank.Candidate{c}, "terminal") || ChangesWorkspace([]questionbank.Candidate{{ID: 2, FilesHash: "h", Validations: c.Validations[2:]}}, "single_file") {
		t.Fatal("evidence of changed files misread")
	}
	unreset := c
	unreset.Validations = append(slices.Clone(c.Validations), formalRow(c, "run_2", 2, 0, "\nPublic test: input=\"玫瑰\" expected=\"删除失败\" actual=\"wrong\""), formalRow(c, "run_3", 2, 1, plantFailure))
	if !judgedNothingOnlyRejection(unreset, true) || judgedNothingOnlyRejection(unreset, false) || failedFormallyLast(unreset, true) || !failedFormallyLast(unreset, false) {
		t.Fatal("failures with no reset before them judged the answer")
	}
	if rank, ok := StoredAnswerRank(unreset, "single_file", true); !ok || rank != 7 {
		t.Fatalf("rank=%d ok=%v", rank, ok)
	}
	if _, ok := StoredAnswerRank(unreset, "terminal", true); ok {
		t.Fatal("a terminal answer was re-admitted for a single-file problem's evidence")
	}
	judged := unreset
	after := formalRow(c, "run_4", 2, 1, plantFailure)
	after.RepositoryReset = true
	judged.Validations = append(slices.Clone(unreset.Validations), after)
	if judgedNothingOnlyRejection(judged, true) || !failedFormallyLast(judged, true) {
		t.Fatal("a failure after a reset did not judge the answer")
	}
	// An answer that passed formally and then failed only on changed files
	// keeps the rank of a formal pass.
	passed := formalRow(c, "run_0", 2, 2, "")
	passed.Result = "passed"
	earlier := unreset
	earlier.Validations = append([]questionbank.Validation{passed}, unreset.Validations...)
	if rank, ok := StoredAnswerRank(earlier, "single_file", true); !ok || rank != 1 {
		t.Fatalf("rank=%d ok=%v", rank, ok)
	}
}
