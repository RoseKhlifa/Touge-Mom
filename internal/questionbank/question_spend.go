package questionbank

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"educoder-cli/internal/problem"
)

// The usage ledger names the question each model call was made for: one level
// of a homework (LevelQuestion) or one exam paper (ExerciseQuestion). The
// desktop client limits what one question may cost with QuestionSpend and
// lists the calls question by question with SpendByQuestion; question_labels
// keeps the names the student knows a question by (LabelQuestion).
const questionSpendSchema = `CREATE INDEX IF NOT EXISTS usage_question ON usage_ledger(question);
CREATE TABLE IF NOT EXISTS question_labels (
 question TEXT PRIMARY KEY, homework TEXT NOT NULL, position INTEGER NOT NULL,
 title TEXT NOT NULL, updated_at TEXT NOT NULL);`

// LevelQuestion is the question of one level of a homework, or "" when the
// level is not named.
func LevelQuestion(course string, homeworkID int64, game string) string {
	if course == "" || game == "" || homeworkID < 0 {
		return ""
	}
	return "level:" + course + "/" + strconv.FormatInt(homeworkID, 10) + "/" + game
}

// ExerciseQuestion is the question of one exam paper, or "" when it is not
// named.
func ExerciseQuestion(course string, exerciseID int64) string {
	if course == "" || exerciseID <= 0 {
		return ""
	}
	return "exercise:" + course + "/" + strconv.FormatInt(exerciseID, 10)
}

// questionKeyOfRun derives the question of a run recorded before the ledger
// named it, from the run's target (levels) or result (exam papers). It must
// produce what LevelQuestion and ExerciseQuestion do.
const questionKeyOfRun = `CASE
 WHEN NOT json_valid(r.data_json) THEN ''
 WHEN r.id LIKE 'exercise\_%' ESCAPE '\' THEN
  CASE WHEN COALESCE(json_extract(r.data_json,'$.result.course'),'')<>'' AND COALESCE(json_extract(r.data_json,'$.result.exercise_id'),0)>0
   THEN 'exercise:'||json_extract(r.data_json,'$.result.course')||'/'||json_extract(r.data_json,'$.result.exercise_id') ELSE '' END
 WHEN COALESCE(json_extract(r.data_json,'$.target.Course'),'')<>'' AND COALESCE(json_extract(r.data_json,'$.target.Game'),'')<>'' AND COALESCE(json_extract(r.data_json,'$.target.HomeworkID'),0)>=0
  THEN 'level:'||json_extract(r.data_json,'$.target.Course')||'/'||COALESCE(json_extract(r.data_json,'$.target.HomeworkID'),0)||'/'||json_extract(r.data_json,'$.target.Game')
 ELSE '' END`

// migrateQuestionSpend adds the question column to ledgers recorded before it
// and names the questions of the calls already recorded, with the titles their
// runs kept: a programming level's from its problem, an exam paper's from its
// result.
func migrateQuestionSpend(tx *sql.Tx) error {
	columns, err := objectiveTableColumns(tx, "usage_ledger")
	if err != nil {
		return err
	}
	added := !columns["question"]
	if added {
		if _, err = tx.Exec(`ALTER TABLE usage_ledger ADD COLUMN question TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(questionSpendSchema); err != nil {
		return err
	}
	if err = forgetRefusedCalls(tx); err != nil {
		return err
	}
	if !added {
		return nil
	}
	if _, err = tx.Exec(`WITH keyed AS (SELECT r.id AS run_id, ` + questionKeyOfRun + ` AS question FROM solver_runs r WHERE r.id IN (SELECT DISTINCT run_id FROM usage_ledger WHERE question=''))
UPDATE usage_ledger SET question=keyed.question FROM keyed WHERE usage_ledger.run_id=keyed.run_id AND usage_ledger.question='' AND keyed.question<>''`); err != nil {
		return err
	}
	stamp := now()
	if _, err = tx.Exec(`INSERT OR IGNORE INTO question_labels(question,homework,position,title,updated_at)
SELECT l.question,'',0,p.title,? FROM usage_ledger l JOIN solver_runs r ON r.id=l.run_id
 JOIN problem_revisions v ON json_valid(r.data_json) AND v.revision_hash=json_extract(r.data_json,'$.snapshot_ref.revision_hash')
 JOIN problems p ON p.id=v.problem_id
 WHERE l.question LIKE 'level:%' AND p.title<>'' GROUP BY l.question`, stamp); err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT OR IGNORE INTO question_labels(question,homework,position,title,updated_at)
SELECT l.question,'',0,json_extract(r.data_json,'$.result.title'),? FROM usage_ledger l JOIN solver_runs r ON r.id=l.run_id
 WHERE l.question LIKE 'exercise:%' AND json_valid(r.data_json) AND COALESCE(json_extract(r.data_json,'$.result.title'),'')<>'' GROUP BY l.question`, stamp)
	return err
}

// refusedCallsForgotten marks a ledger whose calls recorded before 0.1.221 were
// checked by forgetRefusedCalls.
const refusedCallsForgotten = "refused_calls_forgotten"

// forgetRefusedCalls, once per ledger, removes the calls recorded before
// 0.1.221 that cannot have cost money. Those versions recorded every failed
// call at its reservation, including the ones the service refused and the
// ones that never reached it, so a wrong key or a service outage used up the
// question's and the month's limits. The rows do not say which call failed
// how, but a call that came back within a minute with no usage, no finish
// reason and no cost above its reservation was turned away or never
// connected: a reply cut off after the answer was generated, or a gateway
// giving up on a slow one, comes after a minute or more. Slower calls may
// have generated and stay. (Production, 2026-12-17: of 14 such rows the 9
// under a minute were HTTP 503 and 402 refusals; the other 5 were replies cut
// off after two and four minutes.)
func forgetRefusedCalls(tx *sql.Tx) error {
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS ledger_corrections (name TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return err
	}
	var done int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM ledger_corrections WHERE name=?`, refusedCallsForgotten).Scan(&done); err != nil || done > 0 {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM usage_ledger WHERE status<>'settled' AND input_tokens=0 AND cached_input_tokens=0 AND output_tokens=0
 AND finish_reason='' AND cost_micro_usd<=reserved_micro_usd AND latency_millis<60000`); err != nil {
		return err
	}
	_, err := tx.Exec(`INSERT INTO ledger_corrections(name,applied_at) VALUES(?,?)`, refusedCallsForgotten, now())
	return err
}

// QuestionSpend totals what the calls recorded for a question cost; a call
// whose cost is not known counts at least its reservation, as SpendSince
// does.
func (s *Store) QuestionSpend(ctx context.Context, question string) (int64, error) {
	if question == "" {
		return 0, nil
	}
	var total int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(CASE WHEN status='settled' THEN cost_micro_usd ELSE MAX(cost_micro_usd,reserved_micro_usd) END),0) FROM usage_ledger WHERE question=?`, question).Scan(&total)
	return total, err
}

// QuestionLabel is what the student knows a question by: its homework (or
// training) and, for a level, its number and title; an exam paper has its
// title only.
type QuestionLabel struct {
	Question string
	Homework string
	Position int
	Title    string
}

const maxLabelRunes = 200

func cleanLabel(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > maxLabelRunes {
		s = string([]rune(s)[:maxLabelRunes])
	}
	if problem.ValidatePublicText(s) != nil {
		return ""
	}
	return s
}

// LabelQuestion records the names of a question before its calls, replacing
// earlier ones; a name not given keeps the one recorded.
func (s *Store) LabelQuestion(ctx context.Context, label QuestionLabel) error {
	if label.Question == "" || len(label.Question) > 512 || !utf8.ValidString(label.Question) {
		return errors.New("invalid question")
	}
	homework, title := cleanLabel(label.Homework), cleanLabel(label.Title)
	if homework == "" && title == "" {
		return nil
	}
	position := max(label.Position, 0)
	_, err := s.db.ExecContext(ctx, `INSERT INTO question_labels(question,homework,position,title,updated_at) VALUES(?,?,?,?,?)
ON CONFLICT(question) DO UPDATE SET
 homework=CASE WHEN excluded.homework<>'' THEN excluded.homework ELSE question_labels.homework END,
 position=CASE WHEN excluded.position>0 THEN excluded.position ELSE question_labels.position END,
 title=CASE WHEN excluded.title<>'' THEN excluded.title ELSE question_labels.title END,
 updated_at=excluded.updated_at`, label.Question, homework, position, title, now())
	return err
}

// QuestionCall is one recorded model call.
type QuestionCall struct {
	At                time.Time
	Model             string
	InputTokens       int64
	CachedInputTokens int64
	OutputTokens      int64
	// CostMicroUSD is what the call cost, or at least its reservation when
	// Known is false.
	CostMicroUSD  int64
	Known         bool
	FinishReason  string
	LatencyMillis int64
}

// QuestionSpending is one question's model calls.
type QuestionSpending struct {
	// Question is "" for the calls recorded without one.
	Question string
	// The question's names, when recorded (QuestionLabel).
	Homework string
	Position int
	Title    string
	// Course and, for a level, HomeworkID and Game, or for an exam paper,
	// ExerciseID: read back from Question.
	Course     string
	HomeworkID int64
	Game       string
	ExerciseID int64
	// Calls in the order they were made.
	Calls        []QuestionCall
	CostMicroUSD int64
	// Passed says that a run of the question that called the model passed.
	Passed bool
}

// parseQuestion reads a question made by LevelQuestion or ExerciseQuestion.
func parseQuestion(q string) (course string, homeworkID int64, game string, exerciseID int64) {
	if rest, ok := strings.CutPrefix(q, "level:"); ok {
		parts := strings.SplitN(rest, "/", 3)
		if len(parts) == 3 {
			id, err := strconv.ParseInt(parts[1], 10, 64)
			if err == nil {
				return parts[0], id, parts[2], 0
			}
		}
		return "", 0, "", 0
	}
	if rest, ok := strings.CutPrefix(q, "exercise:"); ok {
		if course, id, found := strings.Cut(rest, "/"); found {
			if n, err := strconv.ParseInt(id, 10, 64); err == nil {
				return course, 0, "", n
			}
		}
	}
	return "", 0, "", 0
}

// maxSpendQuestions bounds one listing.
const maxSpendQuestions = 500

// SpendByQuestion lists the questions whose calls were recorded most recently,
// at most limit of them, newest first, each with all its calls.
func (s *Store) SpendByQuestion(ctx context.Context, limit int) ([]QuestionSpending, error) {
	if limit <= 0 || limit > maxSpendQuestions {
		limit = maxSpendQuestions
	}
	rows, err := s.db.QueryContext(ctx, `SELECT question FROM usage_ledger GROUP BY question ORDER BY MAX(julianday(created_at)) DESC, MAX(id) DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	var order []string
	for rows.Next() {
		var q string
		if err := rows.Scan(&q); err != nil {
			rows.Close()
			return nil, err
		}
		order = append(order, q)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(order) == 0 {
		return []QuestionSpending{}, nil
	}
	out := make([]QuestionSpending, len(order))
	index := make(map[string]int, len(order))
	args := make([]any, len(order))
	for i, q := range order {
		out[i] = QuestionSpending{Question: q, Calls: []QuestionCall{}}
		out[i].Course, out[i].HomeworkID, out[i].Game, out[i].ExerciseID = parseQuestion(q)
		index[q] = i
		args[i] = q
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(order)), ",")
	labels, err := s.db.QueryContext(ctx, `SELECT question,homework,position,title FROM question_labels WHERE question IN (`+marks+`)`, args...)
	if err != nil {
		return nil, err
	}
	for labels.Next() {
		var q, homework, title string
		var position int
		if err := labels.Scan(&q, &homework, &position, &title); err != nil {
			labels.Close()
			return nil, err
		}
		if i, ok := index[q]; ok {
			out[i].Homework, out[i].Position, out[i].Title = homework, position, title
		}
	}
	labels.Close()
	if err := labels.Err(); err != nil {
		return nil, err
	}
	calls, err := s.db.QueryContext(ctx, `SELECT l.question,l.created_at,l.model,l.input_tokens,l.cached_input_tokens,l.output_tokens,l.reserved_micro_usd,l.cost_micro_usd,l.status,l.finish_reason,l.latency_millis,COALESCE(r.status,'')
FROM usage_ledger l LEFT JOIN solver_runs r ON r.id=l.run_id WHERE l.question IN (`+marks+`) ORDER BY l.id`, args...)
	if err != nil {
		return nil, err
	}
	defer calls.Close()
	for calls.Next() {
		var q, stamp, status, run string
		var c QuestionCall
		var reserved int64
		if err := calls.Scan(&q, &stamp, &c.Model, &c.InputTokens, &c.CachedInputTokens, &c.OutputTokens, &reserved, &c.CostMicroUSD, &status, &c.FinishReason, &c.LatencyMillis, &run); err != nil {
			return nil, err
		}
		i, ok := index[q]
		if !ok {
			continue
		}
		c.At = parseTime(stamp)
		c.Known = status == "settled"
		if !c.Known {
			c.CostMicroUSD = max(c.CostMicroUSD, reserved)
		}
		out[i].Calls = append(out[i].Calls, c)
		out[i].CostMicroUSD += c.CostMicroUSD
		out[i].Passed = out[i].Passed || run == "passed"
	}
	if err := calls.Err(); err != nil {
		return nil, fmt.Errorf("read question spending: %w", err)
	}
	return out, nil
}
