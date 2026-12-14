package web

import (
	"strings"
	"time"

	"educoder-cli/internal/jobs"
)

// JobNotice is what a finished job tells the student outside the window, in
// the desktop client's system notification: what the task list shows, in
// brief and without identifiers.
type JobNotice struct {
	// ID is the job's.
	ID string
	// Exam is a test (scope exercise); otherwise the job did homework.
	Exam bool
	// Titles name the homeworks the job covered, at most noticeTitles, or the
	// exam.
	Titles []string
	// Homeworks counts the homeworks the job covered, Unfinished those it
	// left unfinished.
	Homeworks, Unfinished int
	// Levels and Completed count the required levels and those passed.
	Levels, Completed int
	// Done is whether everything was finished: every homework complete, or
	// the exam handed in.
	Done bool
	// Reason says why it is unfinished, in the codes the window explains
	// (progressReasons in web/src/progress.ts); empty when Done or unknown.
	Reason string
	// RetryAt is when an automatic retry is due; nil without one.
	RetryAt *time.Time
	// Score and MaxScore are the exam's, once Educoder has published them.
	Score, MaxScore string
}

// noticeTitles bounds the titles a notice names.
const noticeTitles = 3

// noticeHook passes the jobs worth a notice to learn, nil without it.
func noticeHook(learn func(JobNotice)) func(jobs.Job) {
	if learn == nil {
		return nil
	}
	return func(j jobs.Job) {
		if notice, ok := NoticeFor(j); ok {
			learn(notice)
		}
	}
}

// NoticeFor describes a finished job for a notification, in the terms of
// the window's task list (consumerView). It is false for the jobs that need
// none: those the student stopped or quitting stopped, and question-bank
// collections.
func NoticeFor(j jobs.Job) (JobNotice, bool) {
	if j.Status != jobs.Succeeded && j.Status != jobs.Failed && j.Status != jobs.Uncertain {
		return JobNotice{}, false
	}
	view := consumerView(j, false)
	if view.Kind == "collection" {
		return JobNotice{}, false
	}
	notice := JobNotice{ID: j.ID, Levels: view.Result.TotalLevels, Completed: view.Result.CompletedLevels, Reason: view.Result.Reason}
	if retry := view.Result.AutoRetry; retry != nil {
		at := retry.NextAt
		notice.RetryAt = &at
	}
	if j.Request.Scope == "exercise" {
		notice.Exam = true
		notice.Done = view.Status == "submitted" || view.Status == "graded"
		if view.Result.ScoreKnown {
			notice.Score, notice.MaxScore = view.Result.Score, view.Result.MaxScore
		}
		notice.add(view.Result.Title)
	} else {
		for _, item := range view.Result.Homeworks {
			notice.Homeworks++
			if item.Status != "completed" {
				notice.Unfinished++
			}
			notice.add(item.Title)
		}
		if notice.Homeworks == 0 {
			// A single homework's result names it but lists no homeworks.
			notice.Homeworks = 1
			if view.Status != "completed" {
				notice.Unfinished = 1
			}
			notice.add(view.Result.Title)
		}
		notice.Done = view.Status == "completed" && notice.Unfinished == 0
		if !notice.Done && notice.Reason == "" {
			notice.Reason = firstAttentionReason(view.Result.Homeworks, view.Result.Levels)
		}
	}
	if notice.Done {
		notice.Reason, notice.RetryAt = "", nil
	}
	return notice, true
}

func (n *JobNotice) add(title string) {
	if title = strings.TrimSpace(title); title != "" && len(n.Titles) < noticeTitles {
		n.Titles = append(n.Titles, title)
	}
}
