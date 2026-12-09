package web

import (
	"context"
	"slices"
	"time"

	"educoder-cli/internal/jobs"
)

// The desktop client stops the jobs under way when the student quits, and
// starts them again at the next sign-in (Config.ResumeStoppedJobs). A new run
// reads the platform first and skips the levels already at full score, so it
// carries on where the last one stopped.

// resumeWindow bounds how long ago a job may have stopped and still start
// again: after a week the student has likely moved on and deadlines passed.
const resumeWindow = 7 * 24 * time.Hour

// stoppedByQuitting reports whether the program stopped the job by quitting
// (or crashing), not a person, a failure or the job finishing.
func stoppedByQuitting(job jobs.Job) bool {
	switch job.Status {
	case jobs.Interrupted:
		return true
	case jobs.Canceled:
		return job.ErrorCode == "service_shutdown"
	}
	return false
}

func sameTarget(a, b jobs.Request) bool {
	return a.Mode == b.Mode && a.Scope == b.Scope && a.Course == b.Course && a.HomeworkID == b.HomeworkID && a.ExerciseID == b.ExerciseID && a.Game == b.Game
}

// resumeStoppedJobs starts again, oldest first, each whole-assignment job of
// the session's account that quitting stopped in the last week, unless a
// newer job has the same target (one the student stopped, retried or started
// anew says what they want now). Each stopped job starts again once: the new
// run's key names it. It returns how many started.
func (s *Server) resumeStoppedJobs(ctx context.Context, session Session) int {
	if s.jobs == nil || s.jobs.manager == nil || jobsRequireModel && !s.jobs.ModelConfigured() {
		return 0
	}
	if s.config.JobGate != nil && s.config.JobGate() != nil {
		return 0
	}
	list, err := s.jobs.manager.List(ctx, sessionJobOwner(session), 100)
	if err != nil {
		return 0
	}
	now := s.store.now()
	var seen []jobs.Request
	var stopped []jobs.Job
	for _, job := range list { // newest first
		if !isRestartableRequest(job.Request) || slices.ContainsFunc(seen, func(target jobs.Request) bool { return sameTarget(target, job.Request) }) {
			continue
		}
		seen = append(seen, job.Request)
		if stoppedByQuitting(job) && job.FinishedAt != nil && now.Sub(*job.FinishedAt) < resumeWindow {
			stopped = append(stopped, job)
		}
	}
	started := 0
	for i := len(stopped) - 1; i >= 0; i-- {
		req := stopped[i].Request
		req.IdempotencyKey = "resume-job:" + stopped[i].ID
		if _, reused, err := s.submitSessionJob(ctx, session, req); err == nil && !reused {
			started++
		}
	}
	return started
}
