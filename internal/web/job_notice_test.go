package web

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"educoder-cli/internal/jobs"
)

func TestNoticeForTellsWhatTheTaskListShows(t *testing.T) {
	retryAt := time.Now().Add(10 * time.Minute).UTC().Truncate(time.Second)
	cases := []struct {
		name string
		job  jobs.Job
		want JobNotice
	}{{
		name: "homework done",
		job: jobs.Job{ID: "j1", Status: jobs.Succeeded, Request: jobs.Request{Scope: "homework", Course: "c1", HomeworkID: 11},
			Result: json.RawMessage(`{"status":"passed","total_levels":4,"completed_levels":4,"homeworks":[{"course":"c1","homework_id":11,"title":" 列表练习 ","status":"passed","result":{"total_levels":4,"completed_levels":4}}]}`)},
		want: JobNotice{ID: "j1", Titles: []string{"列表练习"}, Homeworks: 1, Levels: 4, Completed: 4, Done: true},
	}, {
		name: "homework unfinished, retried later",
		job: jobs.Job{ID: "j2", Status: jobs.Uncertain, Request: jobs.Request{Scope: "homework", Course: "c1", HomeworkID: 11},
			Result: json.RawMessage(`{"status":"needs_service","reason_code":"platform_busy","total_levels":4,"completed_levels":2,"auto_retry":{"next_at":"` + retryAt.Format(time.RFC3339) + `","attempt":1,"max":3},"homeworks":[{"homework_id":11,"title":"列表练习","status":"needs_service","reason_code":"platform_busy","result":{"total_levels":4,"completed_levels":2}}]}`)},
		want: JobNotice{ID: "j2", Titles: []string{"列表练习"}, Homeworks: 1, Unfinished: 1, Levels: 4, Completed: 2, Reason: "platform_busy", RetryAt: &retryAt},
	}, {
		name: "course with one homework left",
		job: jobs.Job{ID: "j3", Status: jobs.Succeeded, Request: jobs.Request{Scope: "course", Course: "c1"},
			Result: json.RawMessage(`{"status":"completed","homeworks":[{"homework_id":11,"title":"列表练习","status":"passed"},{"homework_id":12,"title":"函数入门","status":"needs_service","reason_code":"answer_unavailable"}]}`)},
		want: JobNotice{ID: "j3", Titles: []string{"列表练习", "函数入门"}, Homeworks: 2, Unfinished: 1, Reason: "answer_unavailable"},
	}, {
		name: "single homework, named by its result",
		job: jobs.Job{ID: "j6", Status: jobs.Succeeded, Request: jobs.Request{Scope: "homework", Course: "c1", HomeworkID: 11},
			Result: json.RawMessage(`{"title":"列表练习","kind":"homework","scope":"homework","status":"passed","total_levels":3,"completed_levels":3,"levels":[]}`)},
		want: JobNotice{ID: "j6", Titles: []string{"列表练习"}, Homeworks: 1, Levels: 3, Completed: 3, Done: true},
	}, {
		name: "failed before reaching its homework",
		job: jobs.Job{ID: "j4", Status: jobs.Failed, Request: jobs.Request{Scope: "homework", Course: "c1", HomeworkID: 11},
			Progress: &jobs.BatchProgress{CurrentHomeworkTitle: "列表练习", CurrentTitle: "第一关"}},
		want: JobNotice{ID: "j4", Titles: []string{"列表练习"}, Homeworks: 1, Unfinished: 1, Reason: ""},
	}, {
		name: "exam handed in and graded",
		job: jobs.Job{ID: "j5", Status: jobs.Succeeded, Request: jobs.Request{Scope: "exercise", Course: "c1", ExerciseID: 7},
			Result: json.RawMessage(`{"title":"期中测验","submitted":true,"score_known":true,"score":"90","max_score":"100"}`)},
		want: JobNotice{ID: "j5", Exam: true, Titles: []string{"期中测验"}, Done: true, Score: "90", MaxScore: "100"},
	}}
	for _, c := range cases {
		got, ok := NoticeFor(c.job)
		if !ok {
			t.Fatalf("%s: no notice", c.name)
		}
		if got.RetryAt != nil && c.want.RetryAt != nil && got.RetryAt.Equal(*c.want.RetryAt) {
			got.RetryAt = c.want.RetryAt
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %#v\nwant %#v", c.name, got, c.want)
		}
	}
}

func TestNoticeForSkipsJobsNobodyNeedsToHearAbout(t *testing.T) {
	for name, job := range map[string]jobs.Job{
		"stopped":    {Status: jobs.Canceled, Request: jobs.Request{Scope: "homework"}},
		"running":    {Status: jobs.Running, Request: jobs.Request{Scope: "homework"}},
		"collection": {Status: jobs.Succeeded, Request: jobs.Request{Mode: "collect_verified"}},
	} {
		if notice, ok := NoticeFor(job); ok {
			t.Errorf("%s: notice %#v", name, notice)
		}
	}
	var heard []JobNotice
	hook := noticeHook(func(n JobNotice) { heard = append(heard, n) })
	hook(jobs.Job{Status: jobs.Canceled})
	hook(jobs.Job{ID: "done", Status: jobs.Succeeded, Request: jobs.Request{Scope: "homework"}})
	if len(heard) != 1 || heard[0].ID != "done" || !heard[0].Done {
		t.Fatalf("heard %#v", heard)
	}
	if noticeHook(nil) != nil {
		t.Fatal("a hook without a listener")
	}
}
