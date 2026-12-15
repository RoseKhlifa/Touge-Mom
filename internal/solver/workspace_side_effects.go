package solver

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"educoder-cli/internal/answer"
	"educoder-cli/internal/educoder"
	"educoder-cli/internal/problem"
	"educoder-cli/internal/questionbank"
)

// Two kinds of level mislead the editor self-test. Both were met on one course
// on 2026-12-14 (数据结构课程设计C/C++版--植物百科数据的管理与分析), where they
// rejected correct answers and paid the model to repair them.
//
// A public sample may give an input without its expected output: the BF and
// KMP query levels list 枝条弯曲 with an empty expected output, and code
// printing 落萼叶下珠 failed the self-test for it. Such a sample shows the input
// only; it is not run, and the formal evaluation judges it.
//
// A program may change the files it reads. The levels that add or delete a
// plant write data_edit/plant.txt in the level's experiment repository, which
// the self-test and the formal evaluation both run on: the self-test of 迎春花
// added it, and the formal test of the same sample seconds later found it
// there and printed 增加失败. The change stays (one account's file was still
// changed the next day) until the repository is reset, as the task page's
// 重置代码仓库 does, which restores the initial files of all the experiment's
// levels, data included, and keeps their pass status and scores; the course
// itself tells students to reset the repository after a failed evaluation.
//
// A formal failure in which every failing test is a public sample that the
// same code printed exactly in a self-test is the evidence: the code did not
// change, the files it reads did. That failure judged nothing: it is recorded
// as unknown and is not reported to the shared bank, and the same code is
// evaluated again after a reset. From then on the problem's runs skip the
// self-test, which would change what the formal evaluation reads, and reset
// the repository before every formal evaluation, which then judges the code
// as anywhere else (Validation.RepositoryReset marks its row), repairs
// included. A run that cannot reset stops without evaluating. A failure after
// a reset on samples the same code printed right in a self-test means the
// reset did not restore the files: it judges nothing either and stops the run.
// Failures in such a problem that no reset preceded judged nothing; an answer
// they rejected is evaluated again, after a reset.
//
// Code that passed a complete formal evaluation of the same problem, here or,
// by the shared bank's word, for other students (see adoptShared), is not
// self-tested, so no self-test can show the change. Its pass is the same
// evidence: a failure before any reset only on public tests, all of which
// that pass covered, judged nothing, and the same code is evaluated again
// after a reset. A failure after that reset judges the code, as a platform
// that changed can make once-right code fail. This evidence does not mark the
// problem for later runs: a fresh repository needs no reset, and the next
// failure of the same kind is met the same way.
//
// The levels of one experiment share its repository, so a level that changes
// its files can also change what another level reads. Only a level's own runs
// are recognised.

const (
	// noOracleSkipMessage is the diagnostic for samples that give no
	// expected output.
	noOracleSkipMessage = "有 %d 组公开样例只给了输入、没有给预期输出，自测无从判断，交给正式评测判定"
	// workspaceSkipMessage is the diagnostic for a level whose program
	// changes the files its runs read.
	workspaceSkipMessage = "这一关的程序会改动头歌代码仓库里的数据文件，自测会改掉正式评测要读的数据，所以跳过自测，每次正式评测前先重置代码仓库"
	// workspaceResetMessage reports a reset before a formal evaluation.
	workspaceResetMessage = "正式评测前已重置这门实训的代码仓库，数据文件恢复原样；各关编辑器里的代码也恢复成初始代码，已通关的关卡和成绩不受影响"
	// workspaceFoundMessage reports the first formal failure on samples the
	// same code passed in a self-test.
	workspaceFoundMessage = "同一份代码自测通过的样例在正式评测中失败：这一关的程序会改动头歌代码仓库里的数据文件，正式评测读到的是被自测改过的数据，不算代码错了。以后这道题跳过自测，正式评测前先重置代码仓库"
	// workspaceSuspectedMessage reports a failure, before any reset, only on
	// public tests of a problem the same code passed formally.
	workspaceSuspectedMessage = "这份代码在相同题目下正式评测满分通过过，这次却只在公开样例上失败：这一关的程序可能改动过头歌代码仓库里的数据文件，不算代码错了；先重置代码仓库，再用同一份代码评测一次"
	// workspaceRetryMessage reports that failure in a run that cannot
	// evaluate the code again after a reset.
	workspaceRetryMessage = "答案已保留，没有调用模型；再执行这一关时会重置代码仓库后再评测"
	// workspaceResetFailedMessage reports a run that evaluated nothing
	// because it could not reset the repository.
	workspaceResetFailedMessage = "这一关的程序会改动头歌代码仓库里的数据文件，正式评测前要先重置代码仓库，这次没能重置，所以没有评测、也没有调用模型，答案已保留。可以在头歌打开这一关，点“重置代码仓库”后再执行这一关"
	// workspaceResetIneffectiveMessage reports a failure after a reset on
	// samples the same code passed in a self-test.
	workspaceResetIneffectiveMessage = "正式评测前已重置代码仓库，但同一份代码自测通过的样例仍然失败，数据文件像是没有恢复，不算代码错了；答案已保留，没有调用模型。可以在头歌打开这一关，手动点“重置代码仓库”后再执行这一关"
)

// normalizeOutput ignores line endings and final newlines, in which the
// snapshot, a self-test and an evaluation's report of one test may differ.
func normalizeOutput(s string) string {
	return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}

// sampleKey identifies a public sample by its input and expected output.
func sampleKey(stdin, expected string) string {
	return normalizeOutput(stdin) + "\x00" + normalizeOutput(expected)
}

// judgingSamples returns the public samples a self-test can judge by and the
// number it leaves out (see problem.PublicTest.InputOnly).
func judgingSamples(tests []problem.PublicTest) ([]problem.PublicTest, int) {
	var judged []problem.PublicTest
	for _, test := range tests {
		if !test.InputOnly() {
			judged = append(judged, test)
		}
	}
	return judged, len(tests) - len(judged)
}

// inputOnlyFailure reports a self-test row that failed only on samples that
// give no expected output, which runs before 2026-12-15 counted as wrong code.
func inputOnlyFailure(v questionbank.Validation) bool {
	if v.Kind != "selftest" || v.Result != "failed" {
		return false
	}
	var feedback []answer.Feedback
	if json.Unmarshal([]byte(v.Feedback), &feedback) != nil || len(feedback) == 0 {
		return false
	}
	for _, f := range feedback {
		if f.Kind != "selftest" || !(problem.PublicTest{Stdin: f.Stdin, ExpectedStdout: f.ExpectedStdout}).InputOnly() {
			return false
		}
	}
	return true
}

// failingTest is a failing public test as an evaluation reports it: its sample
// key and what the program printed.
type failingTest struct{ sample, actual string }

// failingPublicTests returns every failing public test an evaluation's
// feedback lists (see EducoderAdapter.Submit); ok is false when a listed test
// does not parse.
func failingPublicTests(feedback string) (tests []failingTest, ok bool) {
	for _, line := range strings.Split(strings.ReplaceAll(feedback, "\r\n", "\n"), "\n") {
		if !strings.HasPrefix(line, "Public test: ") {
			continue
		}
		var input, expected, actual string
		const format = "Public test: input=%q expected=%q actual=%q"
		if n, err := fmt.Sscanf(line, format, &input, &expected, &actual); err != nil || n != 3 || line != fmt.Sprintf(format, input, expected, actual) {
			return nil, false
		}
		tests = append(tests, failingTest{sampleKey(input, expected), normalizeOutput(actual)})
	}
	return tests, true
}

// selfTestsContradicted reports a completed formal failure in which every
// failing test is a listed public sample that the same code printed exactly
// the expected output for in a self-test (passed): the code did not change,
// so the files it reads did.
func selfTestsContradicted(feedback string, testCount, passedCount int, passed map[string]bool) bool {
	failing, ok := publicFailures(feedback, testCount, passedCount)
	if !ok {
		return false
	}
	for _, test := range failing {
		if !passed[test.sample] {
			return false
		}
	}
	return true
}

// publicFailures returns the failing tests of a completed formal failure in
// which every failing test is a listed public test; ok is false otherwise.
func publicFailures(feedback string, testCount, passedCount int) (failing []failingTest, ok bool) {
	failing, ok = failingPublicTests(feedback)
	if !ok || len(failing) == 0 || testCount <= 0 || passedCount < 0 || testCount-passedCount != len(failing) {
		return nil, false
	}
	return failing, true
}

// publicFailuresOnly reports a completed formal failure in which every failing
// test is a listed public test.
func publicFailuresOnly(feedback string, testCount, passedCount int) bool {
	_, ok := publicFailures(feedback, testCount, passedCount)
	return ok
}

// selfTestPasses returns the samples that the source with filesHash printed
// exactly the expected output for in the given self-test rows, under one
// problem revision and contract.
func selfTestPasses(validations []questionbank.Validation, filesHash, revision, contract string) map[string]bool {
	passed := map[string]bool{}
	for _, v := range validations {
		if v.Kind != "selftest" || v.Result != "passed" || !v.Terminal || !v.Complete || v.FilesHash != filesHash || v.SavedFilesHash != "" && v.SavedFilesHash != filesHash || v.RevisionHash != revision || v.ContractHash != contract {
			continue
		}
		var feedback []answer.Feedback
		if json.Unmarshal([]byte(v.Feedback), &feedback) != nil {
			continue
		}
		for _, f := range feedback {
			if f.Kind == "selftest_passed" && educoder.PublicOutputMatches(f.ActualStdout, f.ExpectedStdout) {
				passed[sampleKey(f.Stdin, f.ExpectedStdout)] = true
			}
		}
	}
	return passed
}

// formalFailureRow reports a completed formal evaluation of the source with
// filesHash that did not pass: failed, or unknown when a changed repository
// explained it.
func formalFailureRow(v questionbank.Validation, filesHash string) bool {
	return v.Kind == "formal" && (v.Result == "failed" || v.Result == "unknown") && v.Terminal && v.Complete && v.FilesHash == filesHash
}

// workspaceFailure reports whether validations[i] is a formal failure of the
// source with filesHash that contradicts the source's earlier self-tests (see
// selfTestsContradicted).
func workspaceFailure(validations []questionbank.Validation, i int, filesHash string) bool {
	v := validations[i]
	if !formalFailureRow(v, filesHash) {
		return false
	}
	return selfTestsContradicted(v.Feedback, v.TestCount, v.PassedCount, selfTestPasses(validations[:i], filesHash, v.RevisionHash, v.ContractHash))
}

// excusedRow reports the row of a formal failure of the source with filesHash
// that a changed repository explained, which a run records as unknown. No
// other formal row is unknown, terminal and complete: an evaluation that did
// not finish or could not be read is unknown but not terminal. The row is told
// apart without reading its feedback, which storage may have withheld.
func excusedRow(v questionbank.Validation, filesHash string) bool {
	return v.Kind == "formal" && v.Result == "unknown" && v.Terminal && v.Complete && v.FilesHash == filesHash
}

// withoutExcusedRows returns c without its excused rows (see excusedRow),
// which judged nothing about its code, for the rules that re-admit an answer
// its environment rejected: those read the rest as they did before such rows
// existed.
func withoutExcusedRows(c questionbank.Candidate) questionbank.Candidate {
	hash := c.FilesHash
	excused := func(v questionbank.Validation) bool { return excusedRow(v, hash) }
	if slices.ContainsFunc(c.Validations, excused) {
		c.Validations = slices.DeleteFunc(slices.Clone(c.Validations), excused)
	}
	return c
}

// ChangesWorkspace reports, from all the stored answers to one problem,
// whether its program changes the files its runs read: a formal evaluation
// of some answer failed on public samples that the same code printed right in
// a self-test (see workspace_side_effects.go).
func ChangesWorkspace(candidates []questionbank.Candidate, editMode string) bool {
	if editMode != "single_file" {
		return false
	}
	for _, c := range candidates {
		for i := range c.Validations {
			if workspaceFailure(c.Validations, i, c.FilesHash) {
				return true
			}
		}
	}
	return false
}

// unresetFailure reports a failure, in a problem whose program changes its
// files, that no repository reset preceded: it ran on files that an earlier
// run may have changed, so it judged nothing about the code.
func unresetFailure(v questionbank.Validation, workspaceChanging bool) bool {
	return workspaceChanging && v.Result == "failed" && !v.RepositoryReset
}

// judgedNothingOnlyRejection reports an answer rejected only by evidence that
// judged nothing about its code: self-tests of samples that give no expected
// output and, in a problem whose program changes its files, failures that no
// repository reset preceded. Such an answer is evaluated again, after a reset,
// until a failure after a reset judges it; its rows are kept as they are.
func judgedNothingOnlyRejection(c questionbank.Candidate, workspaceChanging bool) bool {
	if c.Status != "rejected" || c.FilesHash == "" {
		return false
	}
	found := false
	for _, v := range c.Validations {
		if v.Result != "failed" {
			continue
		}
		if !inputOnlyFailure(v) && !unresetFailure(v, workspaceChanging) {
			return false
		}
		found = true
	}
	return found
}
