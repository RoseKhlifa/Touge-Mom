package main

import (
	"fmt"
	"strings"
	"time"

	"educoder-cli/internal/web"
)

// statusLine is the tray's line about the jobs queued or running.
func statusLine(active int) string {
	switch {
	case active <= 0:
		return "没有在做的作业"
	case active == 1:
		return "正在做作业"
	default:
		return fmt.Sprintf("正在做作业 · %d 个任务", active)
	}
}

// The window puts the questions about closing it in its own dialogs (see
// onCloseQuestion in ui/src/env.ts): the program sends closeQuestion with the
// question's id and kind, the window sends closeShown with the id as soon as
// it has it, and closeAnswer with the kind and the student's choice. closeTray
// asks, the first time the window is closed while jobs run, whether closing
// keeps the program at work in the tray (choice closeTray) or quits (choice
// closeQuit), which is then what closing does; closeQuit asks whether to quit
// and stop the jobs. Dismissing a question changes nothing.
const (
	closeQuestion = "tougemom:close-question"
	closeShown    = "tougemom:close-shown"
	closeAnswer   = "tougemom:close-answer"
	closeTray     = "tray"
	closeQuit     = "quit"
	// closeWait is how long the window has to take a question before the
	// system's dialog asks instead.
	closeWait = 5 * time.Second
)

// noticeReasons say briefly why a job is unfinished, in the codes the window
// explains at length (progressReasons in web/src/progress.ts). Others are
// left to the window.
var noticeReasons = map[string]string{
	"platform_busy":        "头歌评测资源紧张，评测没能开始",
	"platform_unavailable": "头歌暂时读不到内容",
	"retry_later":          "这次结果没有确认，可以直接重试",
	"answer_unavailable":   "没能生成通过的答案",
	"question_conflict":    "题目要求和公开样例矛盾，等课程方核对",
	"score_withheld":       "答案通过了评测，但头歌这关没给满分",
	"resource_gone":        "题目依赖的网页已经失效，需要老师处理",
	"workspace_changed":    "这关的程序会改动头歌代码仓库里的数据，这次没能评测，重试时会先重置代码仓库",
	"model_key_required":   "题库里没有现成的答案，要在设置里填写 API key 才能做",
	"unsupported":          "这部分暂不支持自动完成",
	"image_unavailable":    "有题目的图片没下载下来，可以直接重试",
	"image_unsupported":    "有题目的图片读不了，先跳过了",
	"environment_limit":    "图形实验环境到了上限，关掉别处开着的图形实验再重试",
	"level_mismatch":       "有关卡的信息和关卡清单对不上，先跳过了",
	"exam_locked":          "考试被锁定了，要先在头歌解锁",
	"not_started":          "考试还没开始",
	"paper_changed":        "试卷有变化，可以直接重试",
	"unanswered":           "试卷里还有题没作答，没有交卷",
	"storage_failed":       "做题记录没能保存，可以直接重试",
	"quota_reached":        "到了本次处理上限，剩下的可以再执行",
	"spend_limit_question": "有的题花到了你设的每题上限，先放下了",
	"spend_limit_month":    "本月的模型花费到了你设的上限",
	"spend_limit_task":     "这次任务的模型花费到了你设的上限",
	"deadline_passed":      "已经截止",
	"paused_cooldown":      "上次失败后没有新进展，已暂停重试",
	"interrupted":          "处理被中断，可以直接重试",
}

// beijing is the time zone of the window's times (Educoder's).
var beijing = time.FixedZone("CST", 8*60*60)

// noticeText words a finished job for a system notification, as the task
// list does: the title says what happened, the body what to know next.
func noticeText(n web.JobNotice, now time.Time) (title, body string) {
	name := "这份作业"
	if n.Exam {
		name = "这场考试"
	}
	if len(n.Titles) > 0 {
		name = "《" + n.Titles[0] + "》"
	}
	switch {
	case n.Exam && n.Done:
		title = name + "已交卷"
		body = "成绩以头歌公布为准。"
		if n.Score != "" {
			body = "得分 " + n.Score
			if n.MaxScore != "" {
				body += " / " + n.MaxScore
			}
			body += "。"
		}
	case n.Exam:
		title, body = name+"没有交卷", why(n, now)
	case n.Homeworks > 1 && n.Done:
		title, body = fmt.Sprintf("%d 份作业都做完了", n.Homeworks), titles(n)+"。"
	case n.Homeworks > 1:
		title, body = fmt.Sprintf("有 %d 份作业没做完", max(n.Unfinished, 1)), why(n, now)
	case n.Done:
		title, body = name+"做完了", "全部完成。"
		if n.Levels > 0 {
			body = fmt.Sprintf("必做 %d 关全部通过。", n.Levels)
		}
	default:
		title, body = name+"没做完", why(n, now)
		if n.Levels > 0 {
			body = fmt.Sprintf("通过了 %d / %d 关。", min(n.Completed, n.Levels), n.Levels) + body
		}
	}
	return title, body
}

// why says why a job is unfinished and when it is retried.
func why(n web.JobNotice, now time.Time) string {
	line := "打开头歌妈妈看看原因。"
	if reason, ok := noticeReasons[n.Reason]; ok {
		line = reason + "。"
	}
	if n.RetryAt != nil && n.RetryAt.After(now) {
		at := n.RetryAt.In(beijing)
		day := ""
		if y, m, d := at.Date(); y != now.In(beijing).Year() || m != now.In(beijing).Month() || d != now.In(beijing).Day() {
			day = "明天 "
		}
		line += day + at.Format("15:04") + " 会自动重试。"
	}
	return line
}

// titles names the homeworks of a job that did several.
func titles(n web.JobNotice) string {
	if len(n.Titles) == 0 {
		return "打开头歌妈妈看看结果"
	}
	names := "《" + strings.Join(n.Titles, "》《") + "》"
	if n.Homeworks > len(n.Titles) {
		names += fmt.Sprintf("等 %d 份", n.Homeworks)
	}
	return names
}
