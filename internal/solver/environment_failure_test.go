package solver

import (
	"context"
	"fmt"
	"testing"

	"educoder-cli/internal/answer"
	"educoder-cli/internal/educoder"
	"educoder-cli/internal/problem"
	"educoder-cli/internal/questionbank"
)

// The harness report when the Django server serving a level's pages did not
// start (2026-11-29, 网页数据解析).
const djangoDown = "Django启动失败\r\n日志如下：\r\n"

// scriptedSelfTestAdapter returns outputs in order, then the fake's own result.
type scriptedSelfTestAdapter struct {
	fakeAdapter
	outputs []string
	calls   int
}

func (a *scriptedSelfTestAdapter) SelfTest(ctx context.Context, target Target, file problem.SolutionFile, input, expected string) (SelfTest, error) {
	a.calls++
	if a.calls <= len(a.outputs) {
		out := a.outputs[a.calls-1]
		return SelfTest{Completed: true, ProcessFinishedSeen: true, Output: out, Matches: educoder.PublicOutputMatches(out, expected)}, nil
	}
	return a.fakeAdapter.SelfTest(ctx, target, file, input, expected)
}

func TestDjangoStartFailureIsRetriedNotCountedAsCode(t *testing.T) {
	store := &fakeStore{}
	adapter := &scriptedSelfTestAdapter{fakeAdapter: fakeAdapter{snap: formalRuntimeRecoverySnapshot()}, outputs: []string{djangoDown, djangoDown}}
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("good")}}
	r, err := New(store, provider, Config{}).Run(context.Background(), adapter, recoveryRequest())
	if err != nil || r.Status != "selftest_passed" || provider.calls != 1 || adapter.calls != 3 {
		t.Fatalf("result=%+v err=%v model=%d selftests=%d", r, err, provider.calls, adapter.calls)
	}
	for _, v := range store.validations[:2] {
		if v.Result != "unknown" {
			t.Fatalf("Django start failure became code evidence: %+v", store.validations)
		}
	}
}

func TestFormalDjangoStartFailureReevaluatesTheSameCode(t *testing.T) {
	store := &fakeStore{}
	down := fmt.Sprintf("共有1组测试集，其中有1组测试结果不匹配。详情如下：\nPublic test: input=%q expected=%q actual=%q", "", "ok", "Django启动失败\n日志如下：\n")
	adapter := &formalRuntimeRecoveryAdapter{fakeAdapter: fakeAdapter{snap: formalRuntimeRecoverySnapshot()}, evaluations: []Evaluation{
		{Completed: true, Status: "0", Feedback: down, TestCount: 1},
		{Completed: true, Passed: true, Status: "2", TestCount: 1, PassedCount: 1},
	}}
	provider := &fakeProvider{candidates: []answer.Candidate{candidate("good")}}
	r, err := New(store, provider, Config{}).Run(context.Background(), adapter, formalRuntimeRecoveryRequest())
	if err != nil || r.Status != "passed" || provider.calls != 1 || adapter.submits != 2 || adapter.submitted[0] != adapter.submitted[1] {
		t.Fatalf("result=%+v err=%v model=%d submits=%d", r, err, provider.calls, adapter.submits)
	}
	formal := []string{}
	for _, v := range store.validations {
		if v.Kind == "formal" {
			formal = append(formal, v.Result)
		}
	}
	if len(formal) != 2 || formal[0] != "unknown" || formal[1] != "passed" {
		t.Fatalf("formal evidence = %v", formal)
	}
}

// Answers 247 and 230 had passed three times; one Django failure recorded as
// "failed" must not drop them.
func TestAnswerFailedOnlyByDjangoStaysFirstInLine(t *testing.T) {
	down := fmt.Sprintf("共有1组测试集，其中有1组测试结果不匹配。详情如下：\nPublic test: input=%q expected=%q actual=%q", "", "ok", "Django启动失败\n日志如下：\n")
	c := questionbank.Candidate{Status: "rejected", Validations: []questionbank.Validation{{Kind: "formal", Result: "passed"}, {Kind: "formal", Result: "failed", Feedback: down}}}
	if failedFormallyLast(c, false) {
		t.Fatal("a Django start failure counted as the last formal result")
	}
	if rank, ok := storedAnswerRank(c, false, false); !ok || rank != 1 {
		t.Fatalf("rank = %d %v", rank, ok)
	}
}

// The scraping level's fixed code and test script fetch a page that is gone.
const deadPageTrace = "Traceback (most recent call last):\r\n  File \"data_analysis_test.py\", line 4, in <module>\r\n    import data_analysis\r\n  File \"/data/workspace/myshixun/step3/data_analysis.py\", line 8, in <module>\r\n    webpage = req.urlopen(url)      # 根据超链访问链接的网页\r\n  File \"/usr/local/lib/python3.6/urllib/request.py\", line 223, in urlopen\r\n    return opener.open(url, data, timeout)\r\nurllib.error.HTTPError: HTTP Error 404: Not Found\r\n"

func deadPageSnapshot() problem.Snapshot {
	snap := formalRuntimeRecoverySnapshot()
	snap.Files = []problem.File{{Path: "step3/data_analysis.py", Filename: "data_analysis.py", Language: "python", StarterProvenance: "unknown",
		CurrentContent: "import urllib.request as req\nurl = 'https://example.edu/gone.htm'\nwebpage = req.urlopen(url)      # 根据超链访问链接的网页\n\ndef step3():\n#********** Begin *********#\n    pass\n#********** End **********#\n"}}
	return snap
}

func TestDeadExternalPage(t *testing.T) {
	snap := deadPageSnapshot()
	if !deadExternalPage(deadPageTrace, snap) {
		t.Fatal("404 from the fixed starter code not recognized")
	}
	harness := "Traceback (most recent call last):\n  File \"data_analysis_test.py\", line 9, in <module>\n    webpage = req.urlopen(url)\n  File \"/usr/local/lib/python3.6/urllib/request.py\", line 650, in http_error_default\n    raise HTTPError(req.full_url, code, msg, hdrs, fp)\nurllib.error.HTTPError: HTTP Error 404: Not Found\n"
	if !deadExternalPage(harness, snap) {
		t.Fatal("404 from the test script not recognized")
	}
	own := "Traceback (most recent call last):\n  File \"/data/workspace/myshixun/step3/data_analysis.py\", line 7, in step3\n    page = req.urlopen('https://example.edu/typo.htm')\nurllib.error.HTTPError: HTTP Error 404: Not Found\n"
	if deadExternalPage(own, snap) {
		t.Fatal("a 404 from the student's own code stopped the level")
	}
	if deadExternalPage("Traceback...\nurllib.error.HTTPError: HTTP Error 500: Server Error\n", snap) {
		t.Fatal("a server error was treated as a dead page")
	}
}

func TestDeadExternalPageStopsWithoutRepair(t *testing.T) {
	adapter := &scriptedSelfTestAdapter{fakeAdapter: fakeAdapter{snap: deadPageSnapshot()}, outputs: []string{deadPageTrace, deadPageTrace, deadPageTrace}}
	provider := &fakeProvider{candidates: []answer.Candidate{{Kind: "programming", Language: "python", Files: []problem.SolutionFile{{Path: "step3/data_analysis.py", Content: "x"}}}}}
	r, err := New(&fakeStore{}, provider, Config{}).Run(context.Background(), adapter, recoveryRequest())
	if err != nil || r.Status != "upstream_resource_gone" || provider.calls != 1 || adapter.calls != 1 {
		t.Fatalf("result=%+v err=%v model=%d selftests=%d", r, err, provider.calls, adapter.calls)
	}
}
