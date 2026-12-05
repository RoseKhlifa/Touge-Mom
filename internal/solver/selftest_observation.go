package solver

import (
	"encoding/json"

	"educoder-cli/internal/answer"
	"educoder-cli/internal/questionbank"
)

// silentSelfTestMessage is the diagnostic and stored note for a silent
// self-test.
const silentSelfTestMessage = "自测运行没有返回任何输出（头歌没有执行或没有回传结果），说明不了代码对错，交给正式评测判定"

// silentSelfTest reports an editor self-test that finished without streaming
// anything: no output, no compile or exit status, only the end marker, for a
// sample that expects output. It says nothing about the code. On 2026-11-29
// nine C++ levels of one homework (基于顺序表的图书信息管理) answered every
// self-test this way, including with six answers classmates had passed the
// same levels with; counted as wrong code, each level spent all its model
// calls and stopped. The formal evaluation, which does not affect the score of
// a code level, judges such a candidate instead.
func silentSelfTest(st SelfTest, expected, codeHash string) bool {
	return st.Completed && st.ProcessFinishedSeen && !st.Matches && st.Output == "" && st.OutputBytes == 0 &&
		st.CompileOK == nil && st.ExitCode == nil && expected != "" && (st.SavedFilesHash == "" || st.SavedFilesHash == codeHash)
}

// silentSelfTestOnlyRejection reports an answer rejected only by silent
// self-tests, which runs before 2026-11-30 recorded as failed code. Such an
// answer is evaluated again; its old rows are kept as they are.
func silentSelfTestOnlyRejection(c questionbank.Candidate) bool {
	if c.Status != "rejected" {
		return false
	}
	found := false
	for _, v := range c.Validations {
		if v.Result != "failed" {
			continue
		}
		if v.Kind != "selftest" {
			return false
		}
		var feedback []answer.Feedback
		if json.Unmarshal([]byte(v.Feedback), &feedback) != nil || len(feedback) == 0 {
			return false
		}
		for _, f := range feedback {
			if f.Kind != "selftest" || f.Message != "" || f.ActualStdout != "" || f.ExpectedStdout == "" {
				return false
			}
		}
		found = true
	}
	return found
}
