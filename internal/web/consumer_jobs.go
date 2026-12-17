package web

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"educoder-cli/internal/jobs"
)

// This allowlist is the API boundary, not a UI hiding rule. Operator events,
// provider failures, generated answers, usage and execution settings stay out.
type consumerJob struct {
	ID        string            `json:"id"`
	Status    string            `json:"status"`
	Phase     string            `json:"phase"`
	Kind      string            `json:"kind"`
	Request   jobs.Request      `json:"request"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
	StartedAt *time.Time        `json:"started_at,omitempty"`
	Message   string            `json:"message"`
	CanRetry  bool              `json:"can_retry"`
	CanCancel bool              `json:"can_cancel"`
	Result    consumerResult    `json:"result"`
	Progress  *consumerProgress `json:"progress,omitempty"`
}
type consumerResult struct {
	Attention string `json:"attention,omitempty"`
	Reason    string `json:"reason,omitempty"`
	// Cause is the code behind a generic job-level reason, published by the
	// single-user build only, as for an item (consumerItem.Cause).
	Cause              string             `json:"cause,omitempty"`
	AutoRetry          *consumerAutoRetry `json:"auto_retry,omitempty"`
	Title              string             `json:"title,omitempty"`
	ExerciseID         int64              `json:"exercise_id,omitempty"`
	TotalQuestions     int                `json:"total_questions,omitempty"`
	CompletedQuestions int                `json:"completed_questions,omitempty"`
	Submitted          bool               `json:"submitted,omitempty"`
	ScoreKnown         bool               `json:"score_known,omitempty"`
	Score              string             `json:"score,omitempty"`
	MaxScore           string             `json:"max_score,omitempty"`
	ServiceStatus      string             `json:"service_status"`
	TotalHomeworks     int                `json:"total_homeworks"`
	CompletedHomeworks int                `json:"completed_homeworks"`
	TotalLevels        int                `json:"total_levels"`
	CompletedLevels    int                `json:"completed_levels"`
	CurrentTitle       string             `json:"current_title,omitempty"`
	Homeworks          []consumerItem     `json:"homeworks,omitempty"`
	Levels             []consumerItem     `json:"levels,omitempty"`
}

// consumerAutoRetry mirrors the scheduled automatic retry the executor records.
// It is validated, not trusted: an unparseable or out-of-range schedule is
// dropped so the page never promises a retry that will not happen.
type consumerAutoRetry struct {
	NextAt  time.Time `json:"next_at"`
	Attempt int       `json:"attempt,omitempty"`
	Max     int       `json:"max,omitempty"`
}

// consumerItem is one assignment or level in the progress tree. Assignments and
// levels share this shape so the consumer and operator views can render the
// same component for a live job and for a finished record.
type consumerItem struct {
	Position   int    `json:"position,omitempty"`
	Title      string `json:"title"`
	CourseName string `json:"course_name,omitempty"`
	// Course and HomeworkID identify an assignment entry so the page can
	// update that assignment's progress the moment the job ends, instead of
	// waiting for a fresh read of the whole course.
	Course     string `json:"course,omitempty"`
	HomeworkID int64  `json:"homework_id,omitempty"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	// Cause is the code behind a generic reason (service_followup), in the
	// single-user build only (publishCauses).
	Cause           string         `json:"cause,omitempty"`
	TotalLevels     int            `json:"total_levels,omitempty"`
	CompletedLevels int            `json:"completed_levels,omitempty"`
	SkippedLevels   int            `json:"skipped_levels,omitempty"`
	CurrentPosition int            `json:"current_position,omitempty"`
	CurrentTitle    string         `json:"current_title,omitempty"`
	Stage           string         `json:"stage,omitempty"`
	StartedAt       *time.Time     `json:"started_at,omitempty"`
	UpdatedAt       *time.Time     `json:"updated_at,omitempty"`
	Levels          []consumerItem `json:"levels,omitempty"`
}
type summaryItem struct {
	Position   int    `json:"position"`
	Title      string `json:"title"`
	CourseName string `json:"course_name"`
	Course     string `json:"course"`
	HomeworkID int64  `json:"homework_id"`
	Status     string `json:"status"`
	ReasonCode string `json:"reason_code"`
	Result     *struct {
		Status          string `json:"status"`
		ReasonCode      string `json:"reason_code"`
		TotalLevels     int    `json:"total_levels"`
		CompletedLevels int    `json:"completed_levels"`
		SkippedLevels   int    `json:"skipped_levels"`
		CurrentPosition int    `json:"current_position"`
		CurrentTitle    string `json:"current_title"`
		// Levels stays raw so the frequently polled list endpoint skips it and
		// only the single-job detail pays for the nested decode.
		Levels json.RawMessage `json:"levels"`
	} `json:"result"`
}

// consumerReasonCodes translates internal execution reasons into the small
// vocabulary the consumer API publishes. Internal codes are operator data and
// are never repeated verbatim: a user gets a stable category their page can
// explain, and an unmapped internal state degrades to service_followup rather
// than leaking a new code name.
var consumerReasonCodes = map[string]string{
	"already_passed": "already_passed", "skipped": "already_passed",
	"no_required_levels": "no_required_levels", "no_active_homework": "no_required_levels",
	"deadline_passed": "deadline_passed",

	// Educoder could not give us a runtime or a reading right now. The user can
	// simply run it again later; this is not a staff hand-off.
	"resource_unavailable": "platform_busy", "runtime_initialization_failed": "platform_busy",
	"progress_unavailable": "platform_unavailable", "course_sync_failed": "platform_unavailable",
	"homework_sync_failed": "platform_unavailable", "request_timeout": "platform_unavailable",
	"upstream_error": "platform_unavailable",

	// A question's images could not be read, so no model can answer it (an
	// answer from the bank is still used). "Unavailable" is a failed download,
	// worth a retry; the others are images kept somewhere, or in a form, this
	// program does not read.
	"objective_image_unavailable": "image_unavailable",
	"objective_image_redirect":    "image_unsupported", "objective_image_unsupported": "image_unsupported",
	"objective_image_invalid": "image_unsupported", "objective_image_limit": "image_unsupported",

	// Educoder's limit on the graphic environments one account has open.
	"environment_quota_exhausted": "environment_limit",

	// A result we could not confirm. Running the assignment again reads the
	// platform first and skips what already passed, so it is simply retried.
	"uncertain": "retry_later", "submission_uncertain": "retry_later",
	"verification_unconfirmed": "retry_later", "assignment_verification_unconfirmed": "retry_later",
	"assignment_roster_incomplete": "retry_later", "editor_changed": "retry_later",
	"selftest_stream_unconfirmed": "retry_later", "recovery_recheck_required": "retry_later",

	// Explicitly before formal evaluation: safe to run again.
	"saved_not_submitted": "retry_later", "save_unverified": "retry_later", "save_error": "retry_later",
	"prewrite_error": "retry_later", "selftest_connection_failed": "retry_later",

	// We could not produce an answer that passes. Nothing for the user to fix.
	"model_error": "answer_unavailable", "model_timeout": "answer_unavailable",
	"model_network_error": "answer_unavailable", "model_rate_limited": "answer_unavailable",
	"model_provider_missing": "answer_unavailable", "model_provider_payment_required": "answer_unavailable",
	"invalid_output_json": "answer_unavailable", "model_response_invalid": "answer_unavailable",
	"model_output_truncated": "answer_unavailable", "generation_stalled": "answer_unavailable",
	"invalid_candidate": "answer_unavailable", "attempts_exhausted": "answer_unavailable",
	"selftest_failed": "answer_unavailable", "context_unavailable": "answer_unavailable",
	"model_generation_failed": "answer_unavailable", "exercise_candidate_contract": "answer_unavailable",
	"estimate_failed": "answer_unavailable",

	// Tests (scope exercise): the paper's state on Educoder, and the checks
	// before handing it in.
	"locked": "exam_locked", "not_started": "not_started", "expired": "deadline_passed",
	"paper_changed": "paper_changed", "identity_mismatch": "paper_changed",
	"unanswered_questions": "unanswered", "unsupported_question": "unsupported",
	"answer_readback_unconfirmed": "retry_later", "answer_save_unconfirmed": "retry_later",
	"commit_readiness_unconfirmed": "retry_later", "submitted_state_unconfirmed": "retry_later",

	"public_contract_conflict": "question_conflict",

	// Correct answers that the platform gave no points; nothing to repair.
	"score_withheld": "score_withheld",

	// The question bank had no answer and no model key is set (desktop client
	// without an API key). Entering a key in the settings page fixes it.
	"needs_provider": "model_key_required",

	// The level fetches a web page that no longer exists; no answer passes.
	"upstream_resource_gone": "resource_gone",

	// The level's program changes the data files in its Educoder code
	// repository, and this run could not evaluate it on restored files: the
	// repository could not be reset, or the evaluations ran out. The next run
	// resets the repository before evaluating.
	"workspace_changed": "workspace_changed",

	"unsupported_homework": "unsupported", "unsupported_roster": "unsupported",
	"unsupported_multifile": "unsupported", "unsupported_question_kind": "unsupported",

	// What Educoder shows for a level does not match the homework's list of
	// levels, so an answer could land in the wrong place; it is left alone.
	"task_identity_mismatch": "level_mismatch", "task_precheck_failed": "level_mismatch",
	"runtime_roster_ambiguous": "level_mismatch",

	// The desktop client's student set these limits; a higher limit, or the
	// next month, lets the rest run. Jobs of versions before 0.1.219 stopped
	// at a limit for the whole job (spend_limit_task).
	"spend_limit_question": "spend_limit_question", "spend_limit_month": "spend_limit_month",
	"spend_limit_task": "spend_limit_task",

	"budget_exhausted": "quota_reached", "budget_unavailable": "quota_reached", "model_budget_exhausted": "quota_reached",
	// Collecting the answers already passed (scope all, mode collect_verified).
	"read_budget_limit": "quota_reached", "scan_limit": "quota_reached", "scan_incomplete": "quota_reached",
	"collection_stopped": "platform_unavailable",
	"course_limit":       "quota_reached", "homework_limit": "quota_reached",
	"time_limit": "quota_reached", "deadline_exceeded": "quota_reached", "context_deadline_exceeded": "quota_reached",

	"unchanged_failure_cooldown": "paused_cooldown", "blocker_state_unavailable": "paused_cooldown",

	"canceled":    "stopped",
	"interrupted": "interrupted", "service_restarted": "interrupted", "service_shutdown": "interrupted",
	"execution_interrupted": "interrupted", "previous_execution_interrupted": "interrupted",

	// The records of the run could not be written: on the desktop client
	// this computer's files, a full disk or a file another program holds.
	"checkpoint_persistence_failed": "storage_failed", "usage_persistence_failed": "storage_failed",
	"verification_persistence_failed": "storage_failed", "blocker_state_persistence_failed": "storage_failed",

	// A level the run never reached because it stopped earlier: an earlier
	// level that must pass first, a limit, or the student stopping it.
	"not_reached": "not_reached",

	// Only these restate "not finished" without a cause; every reason a run
	// can give has its own category above (TestEveryReasonARunGivesIsExplained).
	"service_required": "service_followup", "execution_failed": "service_followup",
	"needs_service": "service_followup", "precheck_failed": "service_followup", "failed": "service_followup",
}

// notReached reports a level or homework the run never started (still
// planned when the run ended), so the page can say it was not reached
// rather than that it failed.
func notReached(status, parentStatus string) bool {
	switch status {
	case "planned", "pending", "waiting", "":
		return parentStatus != jobs.Running && parentStatus != jobs.Queued
	}
	return false
}

// causePattern is the shape of an internal reason code.
var causePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// publicCause is the internal code behind the generic category, when the
// build publishes it (publishCauses) and it is a well-formed code.
func publicCause(category, code string) string {
	if !publishCauses || category != "service_followup" {
		return ""
	}
	code = strings.ToLower(strings.TrimSpace(code))
	if !causePattern.MatchString(code) {
		return ""
	}
	return code
}

// consumerReasonVocabulary is the published category set, derived from the
// mapping so the two cannot drift. Mapping is idempotent: an already-published
// category (for example one read back from a child entry) passes through.
var consumerReasonVocabulary = func() map[string]bool {
	out := map[string]bool{}
	for _, value := range consumerReasonCodes {
		out[value] = true
	}
	return out
}()

func consumerReason(values ...string) string {
	unmapped := false
	for _, value := range values {
		code := strings.ToLower(strings.TrimSpace(value))
		if code == "" {
			continue
		}
		if consumerReasonVocabulary[code] {
			return code
		}
		if mapped, ok := consumerReasonCodes[code]; ok {
			return mapped
		}
		// Keep looking: a later, more specific cause is worth more to the user
		// than the generic follow-up an unknown code degrades to.
		unmapped = true
	}
	if unmapped {
		return "service_followup"
	}
	return ""
}

// consumerStatus maps every execution state onto the four states the consumer
// pages render. A parent that is no longer running cannot leave a child
// claiming to be in progress.
func consumerStatus(status, parentStatus string) string {
	out := "support"
	switch status {
	case "passed", "skipped", "completed", "succeeded", "skipped_optional", "optional":
		out = "completed"
	case "running", "processing":
		out = "processing"
	case "planned", "pending", "waiting", "":
		out = "waiting"
	}
	if out != "completed" && parentStatus != jobs.Running && parentStatus != jobs.Queued {
		return "support"
	}
	if out == "processing" && parentStatus == jobs.Queued {
		return "waiting"
	}
	return out
}

func consumerItems(items []summaryItem, parentStatus string, detail bool) []consumerItem {
	out := make([]consumerItem, 0, min(len(items), 100))
	for _, item := range items {
		if len(out) >= 100 {
			break
		}
		entry := consumerItem{Position: item.Position, Title: adminContextText(item.Title, 200), CourseName: adminContextText(item.CourseName, 200), Status: consumerStatus(item.Status, parentStatus), HomeworkID: max(item.HomeworkID, 0)}
		if educoderIdentifier(item.Course) == nil {
			entry.Course = item.Course
		}
		reason := item.ReasonCode
		if batch := item.Result; batch != nil {
			if batch.ReasonCode != "" {
				reason = batch.ReasonCode
			}
			entry.TotalLevels, entry.CompletedLevels, entry.SkippedLevels = batch.TotalLevels, batch.CompletedLevels, batch.SkippedLevels
			entry.CurrentPosition, entry.CurrentTitle = batch.CurrentPosition, adminContextText(batch.CurrentTitle, 200)
			if detail && len(batch.Levels) > 0 {
				var levels []summaryItem
				if json.Unmarshal(batch.Levels, &levels) == nil {
					entry.Levels = consumerItems(levels, parentStatus, false)
				}
			}
		}
		if entry.Status != "completed" {
			entry.Reason = consumerReason(reason)
			if entry.Reason == "" && notReached(item.Status, parentStatus) {
				entry.Reason = "not_reached"
			}
			entry.Cause = publicCause(entry.Reason, reason)
		} else if code := consumerReason(reason); code == "already_passed" || code == "no_required_levels" {
			// A completed assignment explains itself only when it was skipped.
			entry.Reason = code
		} else if item.Status == "skipped" || item.Status == "skipped_optional" {
			entry.Reason = "already_passed"
		}
		out = append(out, entry)
	}
	return out
}

type consumerProgress struct {
	TotalQuestions     int            `json:"total_questions,omitempty"`
	CompletedQuestions int            `json:"completed_questions,omitempty"`
	TotalHomeworks     int            `json:"total_homeworks"`
	CompletedHomeworks int            `json:"completed_homeworks"`
	SkippedHomeworks   int            `json:"skipped_homeworks,omitempty"`
	AttentionHomeworks int            `json:"attention_homeworks,omitempty"`
	TotalLevels        int            `json:"total_levels"`
	CompletedLevels    int            `json:"completed_levels"`
	CurrentTitle       string         `json:"current_title,omitempty"`
	CurrentPosition    int            `json:"current_position,omitempty"`
	CurrentLevel       string         `json:"current_level,omitempty"`
	Stage              string         `json:"stage,omitempty"`
	Homeworks          []consumerItem `json:"homeworks,omitempty"`
}

// consumerLiveItems projects the live snapshot the executor publishes. Levels
// are included only for the single-job detail endpoint.
func consumerLiveItems(items []jobs.HomeworkProgress, detail bool) []consumerItem {
	if len(items) == 0 {
		return nil
	}
	out := make([]consumerItem, 0, min(len(items), 100))
	for _, item := range items {
		if len(out) >= 100 {
			break
		}
		entry := consumerItem{
			Title: item.Title, CourseName: item.CourseName, HomeworkID: max(item.HomeworkID, 0), Status: consumerLiveStatus(item.Status), Reason: consumerReason(item.ReasonCode),
			TotalLevels: item.TotalLevels, CompletedLevels: item.CompletedLevels, SkippedLevels: item.SkippedLevels,
			CurrentPosition: item.CurrentPosition, CurrentTitle: item.CurrentTitle, Stage: item.Stage,
			StartedAt: item.StartedAt, UpdatedAt: item.UpdatedAt,
		}
		// The page finds the assignment a row is about by these, as in the
		// settled result: a single-assignment job's row has no title yet.
		if educoderIdentifier(item.Course) == nil {
			entry.Course = item.Course
		}
		if entry.Title == "" {
			// A single-assignment job reports its levels before its own name is
			// resolved; the card above already names the target.
			entry.Title = "本次作业"
		}
		if detail {
			for _, level := range item.Levels {
				if len(entry.Levels) >= 100 {
					break
				}
				entry.Levels = append(entry.Levels, consumerItem{Position: level.Position, Title: level.Title, Status: consumerLiveStatus(level.Status)})
			}
		}
		out = append(out, entry)
	}
	return out
}

func consumerLiveStatus(status string) string {
	switch status {
	case "passed":
		return "completed"
	case "skipped":
		return "completed"
	case "running":
		return "processing"
	case "waiting":
		return "waiting"
	default:
		return "support"
	}
}

func toConsumerJob(j jobs.Job) consumerJob    { return consumerView(j, false) }
func toConsumerDetail(j jobs.Job) consumerJob { return consumerView(j, true) }

func consumerView(j jobs.Job, detail bool) consumerJob {
	status, message := "support", "本次处理已暂停，已完成进度保留，剩余内容待跟进"
	switch j.Status {
	case jobs.Queued:
		status, message = "waiting", "已接收，正在安排处理"
	case jobs.Running:
		status, message = "processing", "正在为你处理作业"
	case jobs.Succeeded:
		status, message = "completed", "已完成"
	case jobs.Canceled:
		status, message = "canceled", "本次处理已停止"
	}
	req := j.Request
	req.IdempotencyKey = ""
	out := consumerJob{ID: j.ID, Status: status, Phase: status, Kind: "service", Request: req, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt, StartedAt: j.StartedAt, Message: message, CanRetry: canRetryJob(j), CanCancel: isRestartableRequest(req) && (j.Status == jobs.Queued || j.Status == jobs.Running)}
	if req.Mode == "collect_verified" {
		out.Kind = "collection"
	}
	out.Result.ServiceStatus = status
	if status == "support" {
		var reason retryResultState
		if json.Unmarshal(j.Result, &reason) == nil && hasPublicContractConflict(reason) {
			out.Result.Attention = "upstream_question_conflict"
		}
	}
	// Decode a tiny typed projection; never copy the executor result map.
	var summary struct {
		Status             string             `json:"status"`
		ReasonCode         string             `json:"reason_code"`
		StopReason         string             `json:"stop_reason"`
		AutoRetry          *consumerAutoRetry `json:"auto_retry"`
		Title              string             `json:"title"`
		ExerciseID         int64              `json:"exercise_id"`
		TotalQuestions     int                `json:"total_questions"`
		CompletedQuestions int                `json:"completed_questions"`
		Submitted          bool               `json:"submitted"`
		ScoreKnown         bool               `json:"score_known"`
		Score              string             `json:"score"`
		MaxScore           string             `json:"max_score"`
		TotalHomeworks     int                `json:"total_homeworks"`
		CompletedHomeworks int                `json:"completed_homeworks"`
		TotalLevels        int                `json:"total_levels"`
		CompletedLevels    int                `json:"completed_levels"`
		Homeworks          []summaryItem      `json:"homeworks"`
		Levels             []summaryItem      `json:"levels"`
	}
	// A field with an unexpected JSON type leaves only that field empty;
	// encoding/json still fills every other field, so keep them.
	var typeErr *json.UnmarshalTypeError
	if err := json.Unmarshal(j.Result, &summary); err == nil || errors.As(err, &typeErr) {
		out.Result.TotalHomeworks, out.Result.CompletedHomeworks = summary.TotalHomeworks, summary.CompletedHomeworks
		out.Result.TotalLevels, out.Result.CompletedLevels = summary.TotalLevels, summary.CompletedLevels
		out.Result.Homeworks, out.Result.Levels = consumerItems(summary.Homeworks, j.Status, detail), consumerItems(summary.Levels, j.Status, false)
		out.Result.AutoRetry = publicAutoRetry(summary.AutoRetry)
		if status == "support" || status == "canceled" {
			// The reason comes from the public result only. ErrorCode is an
			// operator field and never crosses this boundary. A specific cause
			// beats the generic batch verdict: "a classroom needs service" says
			// nothing a user can act on, "Educoder is busy" does.
			child := firstAttentionReason(out.Result.Homeworks, out.Result.Levels)
			out.Result.Reason = consumerReason(specificReason(summary.ReasonCode), specificReason(summary.StopReason), child, summary.ReasonCode, summary.StopReason, summary.Status)
			out.Result.Cause = publicCause(out.Result.Reason, firstCode(specificReason(summary.ReasonCode), specificReason(summary.StopReason), firstAttentionCause(out.Result.Homeworks, out.Result.Levels), summary.ReasonCode, summary.StopReason, summary.Status))
		}
	}
	if req.Scope == "homework" {
		// The homework's name, once the job has read it (also while it runs,
		// below), so the page need not call it after its course.
		out.Result.Title = adminContextText(summary.Title, 500)
	}
	if req.Scope == "exercise" {
		out.Kind = "exercise"
		out.Result.Title = adminContextText(summary.Title, 500)
		out.Result.ExerciseID = req.ExerciseID
		out.Result.TotalQuestions, out.Result.CompletedQuestions = summary.TotalQuestions, summary.CompletedQuestions
		out.Result.Submitted, out.Result.ScoreKnown = summary.Submitted, summary.ScoreKnown
		if summary.ScoreKnown {
			out.Result.Score = adminContextText(summary.Score, 80)
			out.Result.MaxScore = adminContextText(summary.MaxScore, 80)
		}
		if summary.Submitted {
			out.Status, out.Phase, out.Message = "submitted", "submitted", "已交卷，成绩以头歌公布为准"
			if summary.ScoreKnown {
				out.Status, out.Phase, out.Message = "graded", "graded", "考试成绩已公布"
			}
		} else if j.Status == jobs.Succeeded {
			// An exercise's successful executor response cannot manufacture a
			// confirmed submission or full-score result.
			out.Status, out.Phase, out.Message = "support", "support", "考试状态正在核对"
		}
		out.Result.ServiceStatus = out.Status
	}
	if p := j.Progress; p != nil {
		if out.Result.TotalHomeworks == 0 {
			out.Result.TotalHomeworks, out.Result.CompletedHomeworks = p.TotalHomeworks, p.CompletedHomeworks
		}
		if out.Result.TotalLevels == 0 {
			out.Result.TotalLevels, out.Result.CompletedLevels = p.TotalLevels, p.CompletedLevels
		}
		title := p.CurrentHomeworkTitle
		if title == "" {
			title = p.CurrentTitle
		}
		out.Result.CurrentTitle = strings.TrimSpace(title)
		if req.Scope == "homework" && out.Result.Title == "" {
			out.Result.Title = adminContextText(p.CurrentHomeworkTitle, 500)
		}
		out.Progress = &consumerProgress{TotalHomeworks: out.Result.TotalHomeworks, CompletedHomeworks: out.Result.CompletedHomeworks, SkippedHomeworks: p.SkippedHomeworks, AttentionHomeworks: p.NeedsServiceHomeworks, TotalLevels: out.Result.TotalLevels, CompletedLevels: out.Result.CompletedLevels, CurrentTitle: out.Result.CurrentTitle}
		if j.Status == jobs.Running || j.Status == jobs.Queued {
			out.Progress.CurrentPosition, out.Progress.CurrentLevel = p.CurrentPosition, strings.TrimSpace(p.CurrentTitle)
			out.Progress.Stage = p.Stage
			out.Progress.Homeworks = consumerLiveItems(p.Homeworks, detail)
		}
		if req.Scope == "exercise" {
			if out.Result.TotalQuestions == 0 {
				out.Result.TotalQuestions, out.Result.CompletedQuestions = p.TotalQuestions, p.CompletedQuestions
			}
			out.Progress.TotalQuestions, out.Progress.CompletedQuestions = out.Result.TotalQuestions, out.Result.CompletedQuestions
			if out.Result.Title == "" {
				out.Result.Title = adminContextText(p.CurrentExerciseTitle, 500)
			}
		}
	}
	return out
}

// publicAutoRetry keeps only a schedule that is both parseable and plausible.
// The page renders a promise to the user, so an implausible value is dropped.
func publicAutoRetry(value *consumerAutoRetry) *consumerAutoRetry {
	if value == nil || value.NextAt.IsZero() || value.Attempt < 0 || value.Attempt > 100 || value.Max < 0 || value.Max > 100 {
		return nil
	}
	if value.Max > 0 && value.Attempt > value.Max {
		return nil
	}
	if autoRetryNow().Sub(value.NextAt) > autoRetryWindow {
		// The launch window has passed; the page must not keep promising it.
		return nil
	}
	out := *value
	out.NextAt = out.NextAt.UTC()
	return &out
}

func firstAttentionReason(groups ...[]consumerItem) string {
	for _, items := range groups {
		for _, item := range items {
			if item.Status != "completed" && item.Reason != "" && item.Reason != "service_followup" {
				return item.Reason
			}
		}
	}
	return ""
}

// firstCode is the first of values that is set.
func firstCode(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// firstAttentionCause is the first unfinished item's published cause.
func firstAttentionCause(groups ...[]consumerItem) string {
	for _, items := range groups {
		for _, item := range items {
			if item.Status != "completed" && item.Cause != "" {
				return item.Cause
			}
		}
	}
	return ""
}

// specificReason drops the batch-level verdicts that only restate "this job
// did not finish". They are kept as a last resort, after any child cause.
func specificReason(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "service_required", "execution_failed", "needs_service", "failed", "recovery_recheck_required", "":
		return ""
	}
	return value
}

// retryResultState is the nested status shape shared by level, homework and
// course results.
type retryResultState struct {
	Status     string             `json:"status"`
	ReasonCode string             `json:"reason_code"`
	Result     *retryResultState  `json:"result"`
	Homeworks  []retryResultState `json:"homeworks"`
	Levels     []retryResultState `json:"levels"`
}

func hasPublicContractConflict(result retryResultState) bool {
	if result.Status == "public_contract_conflict" || result.ReasonCode == "public_contract_conflict" {
		return true
	}
	if result.Result != nil && hasPublicContractConflict(*result.Result) {
		return true
	}
	for _, child := range result.Homeworks {
		if hasPublicContractConflict(child) {
			return true
		}
	}
	for _, child := range result.Levels {
		if hasPublicContractConflict(child) {
			return true
		}
	}
	return false
}
