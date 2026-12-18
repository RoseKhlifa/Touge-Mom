package taskservice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"educoder-cli/internal/answer"
	"educoder-cli/internal/educoder"
	"educoder-cli/internal/questionbank"
	"educoder-cli/internal/spend"
)

const noProgressFuseTTL = 24 * time.Hour

// noProgressPolicyVersion changes only when fuse semantics change. Ordinary
// patch releases must not silently erase a valid no-progress cooldown.
// policy-3 (2026-11-27): an HBase start prompt used to count as failed code,
// so fuses set from it were not evidence that a retry cannot progress.
// policy-4 (2026-11-27): a self-test that printed the expected output after
// extra log lines no longer counts as failed code.
// policy-5 (2026-11-29): a Django start failure no longer counts as failed
// code, and a dead external page stops its level.
// policy-6 (2026-11-30): a self-test that returned nothing at all no longer
// counts as failed code; the formal evaluation judges it.
const noProgressPolicyVersion = "scheduler-policy-6"

type homeworkBlock struct {
	Kind         string    `json:"kind"`
	Course       string    `json:"course"`
	HomeworkID   int64     `json:"homework_id"`
	Reason       string    `json:"reason"`
	Fingerprint  string    `json:"fingerprint"`
	Version      string    `json:"version"`
	BankRevision string    `json:"bank_revision"`
	BlockedAt    time.Time `json:"blocked_at"`
	BlockedUntil time.Time `json:"blocked_until"`
}

func homeworkBlockKey(req Request) string {
	hash := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d", req.Owner, req.Course, req.HomeworkID)))
	return "homework-fuse-" + hex.EncodeToString(hash[:])
}

func deterministicHomeworkFailure(reason string) bool {
	switch reason {
	case "attempts_exhausted", "generation_stalled", "selftest_failed", "unsupported_multifile", "model_response_invalid", "upstream_resource_gone":
		return true
	}
	return false
}

func homeworkProgressFingerprint(hw educoder.Homework, progress *educoder.HomeworkProgress) string {
	if _, _, valid := educoder.RequiredHomeworkCounts(hw, progress); !valid {
		return ""
	}
	levels := append([]educoder.ChallengeProgress(nil), progress.Challenges...)
	sort.Slice(levels, func(i, j int) bool { return levels[i].ChallengeID < levels[j].ChallengeID })
	// Failed evaluations increment EvaluateCount without changing completion.
	// It is intentionally excluded: otherwise a failed attempt defeats its own
	// no-progress fuse. All identity, requirement and score fields remain bound.
	for i := range levels {
		levels[i].EvaluateCount = 0
	}
	raw, _ := json.Marshal(struct {
		Shixun string
		Count  int
		Levels []educoder.ChallengeProgress
	}{hw.ShixunIdentifier, hw.ChallengeCount, levels})
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:])
}

func (s *Service) homeworkFuse(ctx context.Context, req Request, hw educoder.Homework, progress *educoder.HomeworkProgress, now time.Time) (*homeworkBlock, error) {
	fingerprint := homeworkProgressFingerprint(hw, progress)
	if fingerprint == "" {
		return nil, nil // unknown roster is never completion or fuse evidence
	}
	record, err := s.store.FindRunByIdempotency(ctx, ownerHash(req.Owner), homeworkBlockKey(req))
	if errors.Is(err, questionbank.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var block homeworkBlock
	if err = json.Unmarshal(record.Data, &block); err != nil {
		return nil, err
	}
	if block.Kind != "homework_no_progress" || block.Course != req.Course || block.HomeworkID != req.HomeworkID || !deterministicHomeworkFailure(block.Reason) || block.Version != noProgressPolicyVersion || block.Fingerprint != fingerprint || now.Before(block.BlockedAt) || !now.Before(block.BlockedUntil) {
		return nil, nil
	}
	revision, err := s.store.ReusableEvidenceRevisionForHomework(ctx, ownerHash(req.Owner), req.Course, req.HomeworkID)
	if err != nil {
		return nil, err
	}
	if revision != block.BankRevision {
		return nil, nil
	}
	return &block, nil
}

func (s *Service) rememberHomeworkFailure(ctx context.Context, req Request, hw educoder.Homework, before, after *educoder.HomeworkProgress, batch *BatchResult, now time.Time) error {
	if batch == nil || !deterministicHomeworkFailure(batch.ReasonCode) || batch.Status == "passed" {
		return nil
	}
	fingerprint := homeworkProgressFingerprint(hw, before)
	if fingerprint == "" || fingerprint != homeworkProgressFingerprint(hw, after) {
		return nil
	}
	revision, err := s.store.ReusableEvidenceRevisionForHomework(ctx, ownerHash(req.Owner), req.Course, req.HomeworkID)
	if err != nil {
		return err
	}
	block := homeworkBlock{Kind: "homework_no_progress", Course: req.Course, HomeworkID: req.HomeworkID, Reason: batch.ReasonCode, Fingerprint: fingerprint, Version: noProgressPolicyVersion, BankRevision: revision, BlockedAt: now, BlockedUntil: now.Add(noProgressFuseTTL)}
	raw, err := json.Marshal(block)
	if err != nil {
		return err
	}
	key := homeworkBlockKey(req)
	return s.store.PutRun(ctx, questionbank.RunRecord{ID: key, Owner: ownerHash(req.Owner), IdempotencyKey: key, Status: "blocked_deterministic", Data: raw, CreatedAt: now, UpdatedAt: now})
}

func mayContinueAfterLevel(task *educoder.Task, result *Result, err error) bool {
	if task == nil || !task.CanContinueAfterConfirmedFailure() || result == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if err != nil {
		var providerErr *answer.Error
		if !errors.As(err, &providerErr) && !runtimeFailureBeforeFormal(result, err) {
			// An untyped error may represent an unknown formal write or persistence
			// failure. Only confirmed model failures and typed pre-write graphic
			// failures can continue to another independent level.
			return false
		}
	}
	switch batchFailureReason(result, err) {
	case "editor_changed", "submission_uncertain", "verification_unconfirmed", "budget_exhausted", "canceled":
		return false
	}
	if result.Programming != nil {
		p := result.Programming
		// An unfinished evaluation may be one the platform is still running,
		// unless it is known never to have started.
		if p.Status == "uncertain" || p.Status == "verification_unconfirmed" || (p.Evaluation != nil && !p.Evaluation.Completed && !runtimeFailureBeforeFormal(result, err)) {
			return false
		}
	}
	switch result.Status {
	case "public_contract_conflict", "context_unavailable", "attempts_exhausted", "selftest_failed", "generation_stalled", "model_error", "invalid_candidate", "resource_unavailable", "prewrite_error", "save_unverified", "saved_not_submitted", "save_error", "workspace_changed":
		return true
	case "score_withheld":
		// Proven answers the platform scored below full: the next levels do
		// not depend on this one's score.
		return true
	case "budget_exhausted":
		// The student's spending limit stopped the model before a call, not
		// this level's chances: later levels the bank answers cost nothing.
		return spend.IsLimitReason(result.ReasonCode)
	}
	return false
}

// runtimeFailureBeforeFormal reports a level that failed before anything formal
// reached the platform: a self-test or formal evaluation the platform refused to
// start, an exhausted environment quota or busy runtime, or a save that stopped
// before its build. Such a level may wait while the others run and is retried
// once at the end of the homework. It is deliberately narrow: a build that was
// sent or accepted stays fail-closed, since replaying it could duplicate a
// submission.
func runtimeFailureBeforeFormal(result *Result, err error) bool {
	var refused *educoder.SelfTestRefusedError
	if errors.As(err, &refused) {
		return true
	}
	var buildRefused *educoder.EvaluationRefusedError
	if errors.As(err, &buildRefused) {
		return true
	}
	var mutation *educoder.GraphicMutationError
	if errors.As(err, &mutation) {
		switch mutation.Stage {
		case educoder.GraphicStagePrewrite, educoder.GraphicStageSaveUnconfirmed, educoder.GraphicStageSavedNotSubmitted:
			return true
		default:
			return false
		}
	}
	var quota *educoder.GraphicEnvironmentQuotaError
	var resource *educoder.GraphicRuntimeResourceError
	if errors.As(err, &quota) || errors.As(err, &resource) {
		return true
	}
	// A run read back from the store has its explicit stages but not its
	// error: a job that resumes defers the level as the first pass did.
	if result != nil && result.Programming != nil {
		p := result.Programming
		if p.SelfTestStatus == "unavailable" && p.Evaluation == nil {
			return true
		}
		if p.Evaluation != nil {
			switch p.Evaluation.Status {
			case "build_refused", "prewrite_error", "resource_unavailable", "saved_not_submitted", "save_unverified", "save_error", "editor_changed":
				return true
			}
		}
	}
	return false
}
