package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"educoder-cli/internal/web"
)

func TestNoticeTextSaysWhatHappenedAndWhatNext(t *testing.T) {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, beijing)
	soon, tomorrow := now.Add(30*time.Minute), time.Date(2026, 12, 16, 1, 30, 0, 0, beijing)
	cases := []struct {
		notice      web.JobNotice
		title, body string
	}{
		{web.JobNotice{Titles: []string{"列表练习"}, Homeworks: 1, Levels: 4, Completed: 4, Done: true}, "《列表练习》做完了", "必做 4 关全部通过。"},
		{web.JobNotice{Homeworks: 1, Done: true}, "这份作业做完了", "全部完成。"},
		{web.JobNotice{Titles: []string{"列表练习"}, Homeworks: 1, Unfinished: 1, Levels: 4, Completed: 2, Reason: "platform_busy", RetryAt: &soon},
			"《列表练习》没做完", "通过了 2 / 4 关。头歌评测资源紧张，评测没能开始。09:30 会自动重试。"},
		{web.JobNotice{Titles: []string{"列表练习"}, Homeworks: 1, Unfinished: 1, Reason: "spend_limit_month", RetryAt: &tomorrow},
			"《列表练习》没做完", "本月的模型花费到了你设的上限。明天 01:30 会自动重试。"},
		{web.JobNotice{Homeworks: 1, Unfinished: 1, Reason: "service_followup"}, "这份作业没做完", "打开头歌妈妈看看原因。"},
		{web.JobNotice{Titles: []string{"列表练习", "函数入门", "字典"}, Homeworks: 5, Done: true}, "5 份作业都做完了", "《列表练习》《函数入门》《字典》等 5 份。"},
		{web.JobNotice{Titles: []string{"列表练习", "函数入门"}, Homeworks: 2, Unfinished: 1, Reason: "answer_unavailable"}, "有 1 份作业没做完", "没能生成通过的答案。"},
		{web.JobNotice{Exam: true, Titles: []string{"期中测验"}, Done: true, Score: "90", MaxScore: "100"}, "《期中测验》已交卷", "得分 90 / 100。"},
		{web.JobNotice{Exam: true, Done: true}, "这场考试已交卷", "成绩以头歌公布为准。"},
		{web.JobNotice{Exam: true, Titles: []string{"期中测验"}, Reason: "deadline_passed"}, "《期中测验》没有交卷", "已经截止。"},
	}
	for _, c := range cases {
		title, body := noticeText(c.notice, now)
		if title != c.title || body != c.body {
			t.Errorf("noticeText(%+v) = %q, %q; want %q, %q", c.notice, title, body, c.title, c.body)
		}
	}
	// A retry already due is not promised.
	past := now.Add(-time.Minute)
	if _, body := noticeText(web.JobNotice{Homeworks: 1, Unfinished: 1, Reason: "platform_busy", RetryAt: &past}, now); body != "头歌评测资源紧张，评测没能开始。" {
		t.Errorf("past retry: %q", body)
	}
}

// The notices use the reason codes the window explains.
func TestNoticeReasonsAreTheWindowsCodes(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "web", "src", "progress.ts"))
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`(?s)export const progressReasons[^{]*\{(.*?)\n\};`).FindSubmatch(source)
	if block == nil {
		t.Fatal("progressReasons not found in web/src/progress.ts")
	}
	codes := map[string]bool{}
	for _, match := range regexp.MustCompile(`(?m)^\s*([a-z_]+):`).FindAllSubmatch(block[1], -1) {
		codes[string(match[1])] = true
	}
	for code := range noticeReasons {
		if !codes[code] {
			t.Errorf("%s is not a reason the window explains", code)
		}
	}
}

func TestStatusLineCountsTheJobs(t *testing.T) {
	for active, want := range map[int]string{0: "没有在做的作业", 1: "正在做作业", 3: "正在做作业 · 3 个任务"} {
		if got := statusLine(active); got != want {
			t.Errorf("statusLine(%d) = %q, want %q", active, got, want)
		}
	}
}
