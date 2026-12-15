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
// plant write data_edit/plant.txt in the workspace the formal evaluation runs
// in: the self-test of 迎春花 added it, and the formal test of the same sample
// seconds later found it there and printed 增加失败, as did every later run in
// that workspace until the platform restored it after about an hour without
// use. A formal failure in which every failing test is a public sample that
// the same code printed exactly in a self-test is the evidence: the code did
// not change, the files it reads did, and what it printed then is what a right
// program prints in a changed workspace (a symptom). From then on the
// problem's runs skip the self-test, which would change what the formal
// evaluation reads. A formal failure there in which a failing public sample
// shows a symptom, or one the same code printed right in a self-test, ran in a
// changed workspace, which can fail any other test as well, hidden ones
// included; an earlier evaluation leaves the files of every test it ran
// changed. Such a failure does not judge the code: it is recorded as unknown,
// is not reported to the shared bank, and the run stops without a model call,
// in at most maxWorkspaceExcuses runs for one answer. Any other formal failure
// judges the code as usual, but the run stops too, since the evaluation itself
// changed the files the next one would read; the next run, once the workspace
// is restored, repairs it.
//
// The levels of one experiment share its files, so a level that changes them
// can also change what another level reads. Only a level's own runs are
// recognised.

const (
	// noOracleSkipMessage is the diagnostic for samples that give no
	// expected output.
	noOracleSkipMessage = "有 %d 组公开样例只给了输入、没有给预期输出，自测无从判断，交给正式评测判定"
	// workspaceSkipMessage is the diagnostic for a level whose program
	// changes the files its runs read.
	workspaceSkipMessage = "这一关的程序会改动头歌工作区里的数据文件，自测会改掉正式评测要读的数据，所以跳过自测直接正式评测"
	// workspaceChangedMessage reports the first formal failure on samples the
	// same code passed in a self-test.
	workspaceChangedMessage = "同一份代码自测通过的样例在正式评测中失败：这一关的程序会改动头歌工作区里的数据文件，正式评测读到的是被改过的数据，不是代码错了。答案已保留，没有调用模型；以后这道题跳过自测直接正式评测。头歌环境闲置约一小时会恢复原始数据，之后再执行这一关即可"
	// workspaceStaleMessage reports a formal failure that the changed
	// workspace explains.
	workspaceStaleMessage = "这一关的程序会改动头歌工作区里的数据文件，这次正式评测的失败和数据被改过时的表现一样，不算代码错了。答案已保留，没有调用模型；头歌环境闲置约一小时会恢复原始数据，之后再执行这一关即可"
	// workspaceRepairLaterMessage reports a formal failure of the code in a
	// level whose program changes its files.
	workspaceRepairLaterMessage = "这份代码没有通过正式评测。这一关的程序会改动头歌工作区里的数据文件，评测本身也改了数据，现在接着评测修改后的代码会误判，所以本次先停在这里、没有调用模型；头歌环境闲置约一小时恢复原始数据后，再执行这一关会接着修改代码"
)

// maxWorkspaceExcuses bounds the runs in which formal failures of one answer
// are put down to a changed workspace, counted from the rows those runs
// recorded (see excusedRow). A workspace is restored after about an hour
// without use, which a run started sooner does not wait for; failing in more
// runs than this, the answer is wrong. Failures that runs before 2026-12-15
// recorded as failed are not counted: each of those runs had changed the
// files in its own self-test.
const maxWorkspaceExcuses = 2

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

// symptom identifies what a program printed for a sample.
func (t failingTest) symptom() string { return t.sample + "\x00" + t.actual }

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
	failing, ok := failingPublicTests(feedback)
	if !ok || len(failing) == 0 || testCount <= 0 || passedCount < 0 || testCount-passedCount != len(failing) {
		return false
	}
	for _, test := range failing {
		if !passed[test.sample] {
			return false
		}
	}
	return true
}

// changedWorkspaceShows reports a completed formal failure, in a problem
// whose program changes its files, that ran in a changed workspace: a listed
// failing public sample is one the same code printed exactly in a self-test
// (passed), or shows what a right program printed in a changed workspace
// (symptoms). The changed files can fail any other test of that evaluation
// as well, hidden ones included.
func changedWorkspaceShows(feedback string, testCount, passedCount int, passed, symptoms map[string]bool) bool {
	failing, ok := failingPublicTests(feedback)
	if !ok || testCount <= 0 || passedCount < 0 || testCount-passedCount < len(failing) {
		return false
	}
	for _, test := range failing {
		if passed[test.sample] || symptoms[test.symptom()] {
			return true
		}
	}
	return false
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
// filesHash that did not pass: failed, or unknown when a changed workspace
// explained it.
func formalFailureRow(v questionbank.Validation, filesHash string) bool {
	return v.Kind == "formal" && (v.Result == "failed" || v.Result == "unknown") && v.Terminal && v.Complete && v.FilesHash == filesHash
}

// workspaceFailure reports whether validations[i] is a formal failure of the
// source with filesHash that a changed workspace explains: it contradicts the
// source's earlier self-tests, or, given the symptoms of a problem whose
// program changes its files, shows them (see changedWorkspaceShows).
func workspaceFailure(validations []questionbank.Validation, i int, filesHash string, symptoms map[string]bool) bool {
	v := validations[i]
	if !formalFailureRow(v, filesHash) {
		return false
	}
	passed := selfTestPasses(validations[:i], filesHash, v.RevisionHash, v.ContractHash)
	return selfTestsContradicted(v.Feedback, v.TestCount, v.PassedCount, passed) ||
		len(symptoms) > 0 && changedWorkspaceShows(v.Feedback, v.TestCount, v.PassedCount, passed, symptoms)
}

// excusedRow reports the row of a formal failure of the source with filesHash
// that a run put down to a changed workspace, which it records as unknown.
// No other formal row is unknown, terminal and complete: an evaluation that
// did not finish or could not be read is unknown but not terminal. The row is
// told apart without reading its feedback, which storage may have withheld.
func excusedRow(v questionbank.Validation, filesHash string) bool {
	return v.Kind == "formal" && v.Result == "unknown" && v.Terminal && v.Complete && v.FilesHash == filesHash
}

// excusedRuns counts the runs that put a formal failure of c down to a
// changed workspace.
func excusedRuns(c questionbank.Candidate) int {
	runs, n := map[string]bool{}, 0
	for _, v := range c.Validations {
		if excusedRow(v, c.FilesHash) && (v.RunID == "" || !runs[v.RunID]) {
			runs[v.RunID] = true
			n++
		}
	}
	return n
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

// WorkspaceSymptoms returns, from all the stored answers to one problem, what
// a right program printed for its public samples in a workspace it had
// changed: the failing tests of formal evaluations that contradicted the same
// code's self-tests. A problem with any has a program that changes the files
// its runs read (see workspace_side_effects.go).
func WorkspaceSymptoms(candidates []questionbank.Candidate, editMode string) map[string]bool {
	symptoms := map[string]bool{}
	if editMode != "single_file" {
		return symptoms
	}
	for _, c := range candidates {
		for i, v := range c.Validations {
			if !workspaceFailure(c.Validations, i, c.FilesHash, nil) {
				continue
			}
			failing, _ := failingPublicTests(v.Feedback)
			for _, test := range failing {
				symptoms[test.symptom()] = true
			}
		}
	}
	return symptoms
}

// judgedNothingOnlyRejection reports an answer rejected only by evidence that
// judged nothing about its code: self-tests of samples that give no expected
// output, and formal failures that a changed workspace explains. Such an
// answer is evaluated again, until runs have put its failures down to a
// changed workspace maxWorkspaceExcuses times; its rows are kept as they are.
func judgedNothingOnlyRejection(c questionbank.Candidate, symptoms map[string]bool) bool {
	if c.Status != "rejected" || c.FilesHash == "" {
		return false
	}
	found := false
	for i, v := range c.Validations {
		if v.Result != "failed" {
			continue
		}
		if !inputOnlyFailure(v) && !workspaceFailure(c.Validations, i, c.FilesHash, symptoms) {
			return false
		}
		found = true
	}
	return found && excusedRuns(c) < maxWorkspaceExcuses
}
