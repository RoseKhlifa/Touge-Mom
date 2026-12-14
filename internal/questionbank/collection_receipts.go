package questionbank

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"educoder-cli/internal/problem"
)

// Collection receipts contain only a server-derived account key, task IDs,
// hashes and references to already verified bank records. A receipt is a local
// checkpoint, never independent evidence that an answer is correct. A receipt
// with a skip reason records instead that reading the level found nothing it
// could collect, for a reason the level itself decides (see Skip).
// collection_homeworks holds the homework checkpoints (CollectionHomework).
const collectionReceiptSchema = `CREATE TABLE IF NOT EXISTS collection_receipts (
 owner TEXT NOT NULL, course TEXT NOT NULL, homework_id INTEGER NOT NULL,
 challenge_id INTEGER NOT NULL, fingerprint TEXT NOT NULL,
 verified_at INTEGER NOT NULL, questions INTEGER NOT NULL,
 objective_answer_ids TEXT NOT NULL, code_candidate_id INTEGER NOT NULL,
 skip_reason TEXT NOT NULL DEFAULT '', unconfirmed INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(owner,course,homework_id,challenge_id));
CREATE TABLE IF NOT EXISTS collection_homeworks (
 owner TEXT NOT NULL, course TEXT NOT NULL, homework_id INTEGER NOT NULL,
 digest TEXT NOT NULL, verified_at INTEGER NOT NULL, levels INTEGER NOT NULL,
 PRIMARY KEY(owner,course,homework_id));`

// migrateCollectionReceipts adds the skip columns to banks created before
// skip receipts; earlier rows are answer receipts.
func migrateCollectionReceipts(tx *sql.Tx) error {
	columns, err := objectiveTableColumns(tx, "collection_receipts")
	if err != nil {
		return err
	}
	for _, spec := range []struct{ name, ddl string }{
		{"skip_reason", `ALTER TABLE collection_receipts ADD COLUMN skip_reason TEXT NOT NULL DEFAULT ''`},
		{"unconfirmed", `ALTER TABLE collection_receipts ADD COLUMN unconfirmed INTEGER NOT NULL DEFAULT 0`},
	} {
		if columns[spec.name] {
			continue
		}
		if _, err = tx.Exec(spec.ddl); err != nil {
			return err
		}
	}
	return nil
}

type CollectionReceipt struct {
	Fingerprint        string
	VerifiedAt         time.Time
	Questions          int
	ObjectiveAnswerIDs []int64
	CodeCandidateID    int64
	// Skip is the reason reading the level collected nothing, for a skip
	// receipt; it then has no questions or evidence. Unconfirmed is the skip's
	// own flag (taskservice.CollectionSummary.Unconfirmed).
	Skip        string
	Unconfirmed bool
}

var collectionSkipReason = regexp.MustCompile(`^[a-z][a-z_]{0,63}$`)

func validCollectionReceiptScope(owner, course string, homeworkID int64) bool {
	return collectionOwner.MatchString(owner) && collectionID.MatchString(course) && homeworkID > 0
}

func validCollectionReceipt(r CollectionReceipt) bool {
	stamp := r.VerifiedAt.UnixNano()
	if !objectiveSHA256Pattern.MatchString(r.Fingerprint) || r.VerifiedAt.IsZero() || stamp <= 0 || !time.Unix(0, stamp).Equal(r.VerifiedAt) {
		return false
	}
	if r.Skip != "" || r.Unconfirmed {
		return collectionSkipReason.MatchString(r.Skip) && r.Questions == 0 && len(r.ObjectiveAnswerIDs) == 0 && r.CodeCandidateID == 0
	}
	if r.Questions <= 0 {
		return false
	}
	if r.CodeCandidateID > 0 {
		return r.Questions == 1 && len(r.ObjectiveAnswerIDs) == 0
	}
	if r.CodeCandidateID < 0 || len(r.ObjectiveAnswerIDs) != r.Questions {
		return false
	}
	for _, id := range r.ObjectiveAnswerIDs {
		if id <= 0 {
			return false
		}
	}
	return true
}

// CollectionReceipts returns only checkpoints whose referenced answers still
// have reusable bank evidence. Missing or invalidated records are omitted so
// an interrupted collection or a later bank correction cannot hide questions.
func (s *Store) CollectionReceipts(ctx context.Context, owner, course string, homeworkID int64) (map[int64]CollectionReceipt, error) {
	if !validCollectionReceiptScope(owner, course, homeworkID) {
		return nil, errors.New("invalid collection receipt query")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT challenge_id,fingerprint,verified_at,questions,objective_answer_ids,code_candidate_id,skip_reason,unconfirmed
 FROM collection_receipts WHERE owner=? AND course=? AND homework_id=?`, owner, course, homeworkID)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]CollectionReceipt)
	for rows.Next() {
		var challengeID, stamp int64
		var raw string
		var r CollectionReceipt
		if err = rows.Scan(&challengeID, &r.Fingerprint, &stamp, &r.Questions, &raw, &r.CodeCandidateID, &r.Skip, &r.Unconfirmed); err != nil {
			break
		}
		r.VerifiedAt = time.Unix(0, stamp).UTC()
		if challengeID > 0 && json.Unmarshal([]byte(raw), &r.ObjectiveAnswerIDs) == nil && validCollectionReceipt(r) {
			out[challengeID] = r
		}
	}
	if err == nil {
		err = rows.Err()
	}
	closeErr := rows.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	// Release the receipt query before inspecting bank evidence: the bank uses
	// one SQLite connection to keep its connection-local PRAGMAs in effect.
	// The objective answers of all receipts are checked in one query.
	var ids []int64
	for _, r := range out {
		ids = append(ids, r.ObjectiveAnswerIDs...)
	}
	reusable, err := s.reusableObjectiveAnswers(ctx, ids)
	if err != nil {
		return nil, err
	}
	for challengeID, r := range out {
		valid, err := s.collectionReceiptEvidence(ctx, r, reusable)
		if err != nil {
			return nil, err
		}
		if !valid {
			delete(out, challengeID)
		}
	}
	return out, nil
}

// PutCollectionReceipt is called only after authenticated collection has
// matched the current target fingerprint and persisted every verified answer.
// Partial collections must not write a receipt.
func (s *Store) PutCollectionReceipt(ctx context.Context, owner, course string, homeworkID, challengeID int64, r CollectionReceipt) error {
	if !validCollectionReceiptScope(owner, course, homeworkID) || challengeID <= 0 || !validCollectionReceipt(r) {
		return errors.New("invalid collection receipt")
	}
	reusable, err := s.reusableObjectiveAnswers(ctx, r.ObjectiveAnswerIDs)
	if err != nil {
		return err
	}
	valid, err := s.collectionReceiptEvidence(ctx, r, reusable)
	if err != nil {
		return err
	}
	if !valid {
		return errors.New("collection receipt has no reusable answer evidence")
	}
	ids := r.ObjectiveAnswerIDs
	if ids == nil {
		ids = []int64{}
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO collection_receipts(owner,course,homework_id,challenge_id,fingerprint,verified_at,questions,objective_answer_ids,code_candidate_id,skip_reason,unconfirmed)
 VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(owner,course,homework_id,challenge_id) DO UPDATE SET
 fingerprint=excluded.fingerprint,verified_at=excluded.verified_at,questions=excluded.questions,
 objective_answer_ids=excluded.objective_answer_ids,code_candidate_id=excluded.code_candidate_id,
 skip_reason=excluded.skip_reason,unconfirmed=excluded.unconfirmed`,
		owner, course, homeworkID, challengeID, r.Fingerprint, r.VerifiedAt.UnixNano(), r.Questions, marshal(ids), r.CodeCandidateID, r.Skip, r.Unconfirmed)
	return err
}

func (s *Store) DeleteCollectionReceipt(ctx context.Context, owner, course string, homeworkID, challengeID int64) error {
	if !validCollectionReceiptScope(owner, course, homeworkID) || challengeID <= 0 {
		return errors.New("invalid collection receipt target")
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM collection_receipts WHERE owner=? AND course=? AND homework_id=? AND challenge_id=?`, owner, course, homeworkID, challengeID)
	return err
}

// collectionReceiptEvidence reports whether the bank still holds what a
// receipt refers to; reusable holds the objective answers that may be reused
// (reusableObjectiveAnswers). A skip receipt refers to nothing.
func (s *Store) collectionReceiptEvidence(ctx context.Context, r CollectionReceipt, reusable map[int64]bool) (bool, error) {
	if r.Skip != "" {
		return true, nil
	}
	if r.CodeCandidateID > 0 {
		c, err := s.Candidate(ctx, r.CodeCandidateID)
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		hash, err := problem.HashFiles(c.Files)
		return err == nil && hash == c.FilesHash && c.Status == "upstream_verified", nil
	}
	for _, id := range r.ObjectiveAnswerIDs {
		if !reusable[id] {
			return false, nil
		}
	}
	return len(r.ObjectiveAnswerIDs) > 0, nil
}

// reusableObjectiveAnswers returns which of ids are verified answers to
// questions whose resources are complete, a few hundred at a time.
func (s *Store) reusableObjectiveAnswers(ctx context.Context, ids []int64) (map[int64]bool, error) {
	out := make(map[int64]bool, len(ids))
	const chunk = 400
	for start := 0; start < len(ids); start += chunk {
		part := ids[start:min(start+chunk, len(ids))]
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		rows, err := s.db.QueryContext(ctx, `SELECT a.id FROM objective_answers a
 JOIN objective_questions q ON q.question_key=a.question_key AND q.resource_complete=1
 WHERE a.id IN (?`+strings.Repeat(",?", len(part)-1)+`)
 AND EXISTS(SELECT 1 FROM objective_answer_verifications v WHERE v.answer_id=a.id AND v.verified=1)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			if err = rows.Scan(&id); err != nil {
				break
			}
			out[id] = true
		}
		if err == nil {
			err = rows.Err()
		}
		if closeErr := rows.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// CollectionHomework is the checkpoint of one homework of one account: while
// its row in the homework list read Digest, every level its progress showed at
// full score held a fresh level checkpoint (a receipt), Levels of them, the
// earliest verified at VerifiedAt. A scan that finds the row unchanged counts
// the homework from those receipts without reading its progress.
type CollectionHomework struct {
	Digest     string
	VerifiedAt time.Time
	Levels     int
}

func validCollectionHomework(h CollectionHomework) bool {
	stamp := h.VerifiedAt.UnixNano()
	return objectiveSHA256Pattern.MatchString(h.Digest) && h.Levels >= 0 && stamp > 0 && time.Unix(0, stamp).Equal(h.VerifiedAt)
}

// CollectionHomework returns the homework's checkpoint, if it has one.
func (s *Store) CollectionHomework(ctx context.Context, owner, course string, homeworkID int64) (CollectionHomework, bool, error) {
	if !validCollectionReceiptScope(owner, course, homeworkID) {
		return CollectionHomework{}, false, errors.New("invalid collection homework query")
	}
	var h CollectionHomework
	var stamp int64
	err := s.db.QueryRowContext(ctx, `SELECT digest,verified_at,levels FROM collection_homeworks WHERE owner=? AND course=? AND homework_id=?`,
		owner, course, homeworkID).Scan(&h.Digest, &stamp, &h.Levels)
	if errors.Is(err, sql.ErrNoRows) {
		return CollectionHomework{}, false, nil
	}
	if err != nil {
		return CollectionHomework{}, false, err
	}
	h.VerifiedAt = time.Unix(0, stamp).UTC()
	return h, validCollectionHomework(h), nil
}

// PutCollectionHomework records the homework's checkpoint.
func (s *Store) PutCollectionHomework(ctx context.Context, owner, course string, homeworkID int64, h CollectionHomework) error {
	if !validCollectionReceiptScope(owner, course, homeworkID) || !validCollectionHomework(h) {
		return errors.New("invalid collection homework checkpoint")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO collection_homeworks(owner,course,homework_id,digest,verified_at,levels) VALUES(?,?,?,?,?,?)
 ON CONFLICT(owner,course,homework_id) DO UPDATE SET digest=excluded.digest,verified_at=excluded.verified_at,levels=excluded.levels`,
		owner, course, homeworkID, h.Digest, h.VerifiedAt.UnixNano(), h.Levels)
	return err
}

// DeleteCollectionHomework drops the homework's checkpoint, once a scan found
// a level of it without one.
func (s *Store) DeleteCollectionHomework(ctx context.Context, owner, course string, homeworkID int64) error {
	if !validCollectionReceiptScope(owner, course, homeworkID) {
		return errors.New("invalid collection homework target")
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM collection_homeworks WHERE owner=? AND course=? AND homework_id=?`, owner, course, homeworkID)
	return err
}
