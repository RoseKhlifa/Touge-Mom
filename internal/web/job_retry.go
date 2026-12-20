package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"educoder-cli/internal/educoder"
	"educoder-cli/internal/jobs"
)

// Only whole-assignment service jobs can be resumed by the consumer. Exams,
// collection and technical single-level operations keep their own lifecycles.
func isRestartableRequest(req jobs.Request) bool {
	if req.Mode != "submit" || req.Game != "" || req.ExerciseID != 0 {
		return false
	}
	switch req.Scope {
	case "homework", "course", "all":
		return true
	}
	return false
}

// canRetryJob offers a new run for any stopped whole-assignment job. A new run
// reads the platform first and skips levels that are already at full score, so
// a stop whose last result was not confirmed is simply run again; there is no
// separate read-only recheck step (removed 2026-11-27).
func canRetryJob(job jobs.Job) bool {
	if !isRestartableRequest(job.Request) {
		return false
	}
	switch job.Status {
	case jobs.Failed, jobs.Canceled, jobs.Interrupted, jobs.Uncertain:
		return true
	}
	return false
}

func emptyRetryBody(r *http.Request) error {
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, 1025))
	if err != nil {
		return err
	}
	if len(body) > 1024 {
		return errors.New("retry body is too large")
	}
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil || fields == nil || len(fields) != 0 {
		return errors.New("retry accepts only an empty body or object")
	}
	return nil
}

func (s *Server) handleJobRetry(w http.ResponseWriter, r *http.Request, requestID string, session Session, id string) {
	// Resolve ownership before any eligibility response; another account must
	// receive exactly the same not-found response as an unknown job ID.
	original, err := s.jobs.manager.Get(r.Context(), sessionJobOwner(session), id)
	if err != nil {
		s.jobError(w, requestID, err)
		return
	}
	if err = emptyRetryBody(r); err != nil {
		s.writeError(w, requestID, http.StatusBadRequest, "INVALID_REQUEST", "重新执行时无需提供任务参数")
		return
	}
	if !canRetryJob(original) {
		s.writeError(w, requestID, http.StatusConflict, "JOB_NOT_RETRYABLE", "当前任务暂不支持重新执行，请刷新进度后再试")
		return
	}
	if jobsRequireModel && !s.jobs.ModelConfigured() {
		s.writeError(w, requestID, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "服务暂时不可用，管理员正在处理，请稍后再试")
		return
	}
	req := original.Request
	// This key belongs to the original job, not a browser click. Manager keeps
	// the key after completion, so repeated clicks cannot create a second run.
	req.IdempotencyKey = "retry-job:" + original.ID
	s.submitConsumerJob(w, r, requestID, session, req)
}

func (s *Server) submitConsumerJob(w http.ResponseWriter, r *http.Request, requestID string, session Session, req jobs.Request) {
	if s.config.JobGate != nil {
		if err := s.config.JobGate(); err != nil {
			s.writeError(w, requestID, http.StatusUpgradeRequired, "CLIENT_TOO_OLD", err.Error())
			return
		}
	}
	job, reused, err := s.submitSessionJob(r.Context(), session, req)
	if err != nil {
		s.jobError(w, requestID, err)
		return
	}
	w.Header().Set("Location", "/api/jobs/"+job.ID)
	if reused {
		w.Header().Set("X-Job-Reused", "true")
	}
	s.writeJSON(w, requestID, http.StatusAccepted, toConsumerJob(job))
}

func (s *Server) submitSessionJob(ctx context.Context, session Session, req jobs.Request) (jobs.Job, bool, error) {
	owner := sessionJobOwner(session)
	// Capture only the current authenticated client. Retries never reuse an
	// expired executor closure or deserialize account credentials from a job.
	return s.jobs.manager.Submit(ctx, owner, req, func(ctx context.Context, request jobs.Request, report func(jobs.Event)) (jobs.Outcome, error) {
		return s.runAuthorized(ctx, owner, func(ctx context.Context) (jobs.Outcome, error) {
			if !session.ExpiresAt.After(s.store.now()) {
				return jobs.Outcome{Status: jobs.Failed, ErrorCode: "OWNER_LOGIN_REQUIRED", Message: "用户登录已过期，请重新登录后再执行"}, nil
			}
			// The progress callback runs on the executor's reporting path, which
			// a classroom job holds its own lock across. Remember each label
			// once per target instead of writing on every event.
			var labels labelMemo
			out, err := s.jobs.run(ctx, session.Client, owner, request, func(event jobs.Event) {
				if p := event.Progress; p != nil && p.CurrentCourse != "" && p.CurrentHomeworkID > 0 && p.CurrentHomeworkTitle != "" {
					if labels.first(p.CurrentCourse, p.CurrentHomeworkID, p.CurrentHomeworkTitle) {
						s.rememberHomeworkLabels(ctx, p.CurrentCourse, []educoder.Homework{{ID: p.CurrentHomeworkID, Name: p.CurrentHomeworkTitle}})
					}
				}
				report(event)
			})
			if chargeErr := s.chargeOutcome(ctx, owner, request.IdempotencyKey, out.Result); chargeErr != nil {
				out.Status = jobs.Failed
				out.ErrorCode = "BILLING_CHARGE_FAILED"
				out.Message = "任务完成，但余额记录失败，请联系管理员"
				if err == nil {
					err = chargeErr
				}
			}
			out = s.planAutoRetry(ctx, request, out, err)
			s.rememberResultLabels(ctx, request, out.Result, false)
			return out, err
		})
	})
}
