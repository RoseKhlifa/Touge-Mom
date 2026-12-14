package taskservice

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"educoder-cli/internal/educoder"
	"educoder-cli/internal/problem"
	"educoder-cli/internal/questionbank"
)

// Scores have no question revision, so a stable progress digest is useful only
// for a finite interval. A deep read periodically rechecks the actual content.
const collectionReceiptLifetime = 24 * time.Hour

func collectionFingerprint(hw educoder.Homework, progress *educoder.HomeworkProgress, current educoder.ChallengeProgress) string {
	type identity struct {
		ID             int64
		Name, Required string
		ST             *int
	}
	roster := make([]identity, 0, len(progress.Challenges))
	for _, p := range progress.Challenges {
		roster = append(roster, identity{p.ChallengeID, p.Name, p.RequiredStatus, p.ST})
	}
	sort.Slice(roster, func(i, j int) bool { return roster[i].ID < roster[j].ID })
	body, _ := json.Marshal(struct {
		Version               string
		HomeworkID            int64
		Name, Shixun, Runtime string
		StudentWorkID         int64
		Count                 int
		Roster                []identity
		Progress              educoder.ChallengeProgress
	}{"verified-collection-v1", hw.ID, hw.Name, hw.ShixunIdentifier, hw.MyShixunIdentifier, hw.StudentWorkID, hw.ChallengeCount, roster, current})
	return problem.HashContent(string(body))
}

func freshCollectionReceipts(hw educoder.Homework, progress *educoder.HomeworkProgress, receipts map[int64]questionbank.CollectionReceipt, now time.Time) map[int64]questionbank.CollectionReceipt {
	fresh := make(map[int64]questionbank.CollectionReceipt)
	for _, p := range progress.Challenges {
		r, ok := receipts[p.ChallengeID]
		if !ok || !p.HasFullScore() || !collectionFresh(r.VerifiedAt, now) || r.Fingerprint != collectionFingerprint(hw, progress, p) {
			continue
		}
		fresh[p.ChallengeID] = r
	}
	return fresh
}

// collectionLastingSkips are the skips the level itself decides, which reading
// it again before its progress changes would repeat: what kind of task it is,
// what its questions hold and what its evaluation shows. A skip that a moment
// decides (the score or the editor changed while it was read, context that
// did not load) is read again next time, and so is one that turns on whether
// the teacher shows the results (a missing answer sheet, result or answer),
// since showing them changes no progress.
var collectionLastingSkips = map[string]bool{
	"terminal_submitted_script_unobservable": true,
	"programming_evaluation_unconfirmed":     true,
	"programming_submitted_source_unproven":  true,
	"unsupported_task_kind":                  true,
	"objective_status_unconfirmed":           true,
	"objective_media_content_unproven":       true,
	"objective_actual_answer_invalid":        true,
	"objective_contract_invalid":             true,
	"objective_question_identity_mismatch":   true,
	"objective_result_position_mismatch":     true,
	"unsupported_objective_question_kind":    true,
}

// reuseCollectionReceipt counts a level from its receipt as reading it would:
// its answers as duplicates, or a skip receipt's skip.
func reuseCollectionReceipt(summary *CollectionSummary, receipt questionbank.CollectionReceipt) {
	summary.Levels++
	summary.ReusedLevels++
	if receipt.Skip != "" {
		summary.skip(receipt.Skip, receipt.Unconfirmed)
		return
	}
	summary.ReusedQuestions += receipt.Questions
	summary.Duplicates += receipt.Questions
	summary.Reasons["verified_checkpoint_reused"]++
}

// collectionRowDigest identifies what the homework list says about the
// student's work on a homework, the finished level count above all: while it
// is unchanged, so is the progress the level receipts were checked against.
// Deadlines are left out, since extending one changes nothing collected.
func collectionRowDigest(hw educoder.Homework) string {
	body, _ := json.Marshal(struct {
		Version, Name, Shixun, Runtime string
		ID, WorkID, StudentWorkID      int64
		Status                         []string
		IsShixun                       bool
		Enter, Challenges, Finished    int
		WorkStatus                     json.RawMessage
		Uncommitted                    *bool
		Passed                         any
	}{"collection-row-v1", hw.Name, hw.ShixunIdentifier, hw.MyShixunIdentifier, hw.ID, hw.WorkID, hw.StudentWorkID, hw.Status, hw.IsShixun,
		hw.EnterStatus, hw.ChallengeCount, hw.FinishedCount, hw.WorkStatus, hw.Uncommitted, hw.StudentPassedTime})
	return problem.HashContent(string(body))
}

// homeworkCheckpointable reports whether a homework's row in the homework
// list can stand for its progress: its roster is complete and the levels the
// row counts as finished are the levels at full score. Then a level can only
// reach full score by becoming finished, which changes the row; a level
// passed below full score could reach it unseen.
func homeworkCheckpointable(hw educoder.Homework, rosterComplete bool, levels int) bool {
	return rosterComplete && hw.FinishedCount == levels
}

// homeworkCheckpoint returns the receipts a homework is counted from without
// reading its progress, and how many levels it has at full score: its row
// must read as when its checkpoint was made, and every receipt must still be
// fresh and backed by the bank. reuse is nil when the progress must be read;
// a checkpoint that no longer holds is dropped then, so that only a new
// reading makes another.
func (h *Collector) homeworkCheckpoint(ctx context.Context, s *CollectionSummary, owner, course string, hw educoder.Homework, digest string, now time.Time) (reuse []questionbank.CollectionReceipt, levels int) {
	checkpoint, ok, err := h.Bank.CollectionHomework(ctx, owner, course, hw.ID)
	if err != nil || !ok {
		homeworkCheckpointError(ctx, s, err)
		return nil, 0
	}
	if checkpoint.Digest != digest || !collectionFresh(checkpoint.VerifiedAt, now) || hw.FinishedCount != checkpoint.Levels {
		homeworkCheckpointError(ctx, s, h.Bank.DeleteCollectionHomework(ctx, owner, course, hw.ID))
		return nil, 0
	}
	reuse = []questionbank.CollectionReceipt{}
	if checkpoint.Levels == 0 {
		return reuse, 0
	}
	receipts, err := h.Bank.CollectionReceipts(ctx, owner, course, hw.ID)
	if err != nil {
		homeworkCheckpointError(ctx, s, err)
		return nil, 0
	}
	ids := make([]int64, 0, len(receipts))
	for id, receipt := range receipts {
		if collectionFresh(receipt.VerifiedAt, now) {
			ids = append(ids, id)
		}
	}
	if len(ids) != checkpoint.Levels {
		homeworkCheckpointError(ctx, s, h.Bank.DeleteCollectionHomework(ctx, owner, course, hw.ID))
		return nil, 0
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		reuse = append(reuse, receipts[id])
	}
	return reuse, checkpoint.Levels
}

// recordHomework makes the checkpoint of a homework that can have one once
// each of its levels at full score holds a fresh receipt.
func (h *Collector) recordHomework(ctx context.Context, s *CollectionSummary, owner, course string, hw educoder.Homework, progress *educoder.HomeworkProgress, digest string, levels int, now time.Time) {
	receipts, err := h.Bank.CollectionReceipts(ctx, owner, course, hw.ID)
	if err != nil || len(receipts) < levels {
		homeworkCheckpointError(ctx, s, err)
		return
	}
	if fresh := freshCollectionReceipts(hw, progress, receipts, now); len(fresh) == levels {
		h.saveHomework(ctx, s, owner, course, hw.ID, homeworkCheckpoint(digest, fresh))
	}
}

func (h *Collector) saveHomework(ctx context.Context, s *CollectionSummary, owner, course string, homework int64, checkpoint questionbank.CollectionHomework) {
	homeworkCheckpointError(ctx, s, h.Bank.PutCollectionHomework(ctx, owner, course, homework, checkpoint))
}

// homeworkCheckpointError counts a homework checkpoint that could not be
// read, saved or dropped. A checkpoint only saves reads and proves nothing,
// so the scan goes on and reads what it would have counted from it.
func homeworkCheckpointError(ctx context.Context, s *CollectionSummary, err error) {
	if err != nil && ctx.Err() == nil {
		s.Failed++
		s.Reasons["homework_checkpoint_failed"]++
	}
}

// homeworkCheckpoint is the checkpoint of a homework whose levels at full
// score hold these receipts: it lasts as long as the oldest of them.
func homeworkCheckpoint(digest string, receipts map[int64]questionbank.CollectionReceipt) questionbank.CollectionHomework {
	checkpoint := questionbank.CollectionHomework{Digest: digest, Levels: len(receipts)}
	for _, receipt := range receipts {
		if checkpoint.VerifiedAt.IsZero() || receipt.VerifiedAt.Before(checkpoint.VerifiedAt) {
			checkpoint.VerifiedAt = receipt.VerifiedAt
		}
	}
	return checkpoint
}

// collectionFresh reports whether a checkpoint verified at at is still within
// collectionReceiptLifetime of now.
func collectionFresh(at, now time.Time) bool {
	return !at.After(now) && now.Sub(at) < collectionReceiptLifetime
}
