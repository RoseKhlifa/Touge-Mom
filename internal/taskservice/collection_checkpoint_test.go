package taskservice

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"educoder-cli/internal/educoder"
	"educoder-cli/internal/questionbank"
)

// rowCollectionFixture lists its homework with a finished level count, as
// Educoder's homework list does, and counts the progress reads a homework
// checkpoint saves: one for the homework and one more for each level read,
// whose score is read again around its answers.
type rowCollectionFixture struct {
	*incrementalCollectionFixture
	finished      int
	workStatus    string
	progressReads int
}

func (f *rowCollectionFixture) CollectionHomeworksPage(ctx context.Context, course string, page int) ([]educoder.Homework, error) {
	rows, err := f.incrementalCollectionFixture.CollectionHomeworksPage(ctx, course, page)
	for i := range rows {
		rows[i].FinishedCount = f.finished
		if f.workStatus != "" {
			rows[i].WorkStatus = json.RawMessage(f.workStatus)
		}
	}
	return rows, err
}

func (f *rowCollectionFixture) HomeworkProgress(ctx context.Context, course string, homework int64) (*educoder.HomeworkProgress, error) {
	f.progressReads++
	return f.incrementalCollectionFixture.HomeworkProgress(ctx, course, homework)
}

func rowCollectionSetup(t *testing.T, finished int) (*Collector, *rowCollectionFixture, string, func(time.Duration)) {
	h, inc, owner := incrementalCollectionSetup(t)
	now := time.Now()
	h.Now = func() time.Time { return now }
	return h, &rowCollectionFixture{incrementalCollectionFixture: inc, finished: finished}, owner, func(d time.Duration) { now = now.Add(d) }
}

// A homework whose row in the homework list is as it was is counted from its
// checkpoint, without reading its progress, locating its levels or reading
// them, until its oldest level receipt is a day old.
func TestCollectionCountsAnUnchangedHomeworkFromItsCheckpoint(t *testing.T) {
	h, f, owner, later := rowCollectionSetup(t, 2)
	ctx := context.Background()
	first, err := h.Scan(ctx, f, owner, nil)
	if err != nil || first.Collected != 2 || first.ReusedHomeworks != 0 || f.progressReads != 3 || f.locates != 1 || f.loads["G"] != 2 || f.loads["G2"] != 2 {
		t.Fatalf("first=%+v progress=%d locates=%d loads=%v err=%v", first, f.progressReads, f.locates, f.loads, err)
	}
	for i := 0; i < 3; i++ {
		later(time.Hour)
		got, err := h.Scan(ctx, f, owner, nil)
		if err != nil || got.ReusedHomeworks != 1 || got.ReusedLevels != 2 || got.ReusedQuestions != 2 || got.Duplicates != 2 || got.Collected != 0 ||
			got.FullScoreLevels != 2 || got.Levels != 2 || got.Skipped != 0 || !got.ScanExhausted {
			t.Fatalf("scan %d=%+v err=%v", i, got, err)
		}
		if f.progressReads != 3 || f.locates != 1 || f.loads["G"] != 2 || f.loads["G2"] != 2 {
			t.Fatalf("scan %d read again: progress=%d locates=%d loads=%v", i, f.progressReads, f.locates, f.loads)
		}
		if want := "已采集 0，重复 2，候选 0，跳过 0，未确认 0，失败 0；检查点复用 2 关 / 2 题，1 份作业未变免读"; CollectionMessage(got) != want {
			t.Fatalf("message %q", CollectionMessage(got))
		}
	}
	later(21 * time.Hour)
	got, err := h.Scan(ctx, f, owner, nil)
	if err != nil || got.ReusedHomeworks != 0 || got.ReusedLevels != 0 || got.Duplicates != 2 || f.progressReads != 6 || f.loads["G"] != 4 || f.loads["G2"] != 4 {
		t.Fatalf("a day-old checkpoint was trusted: %+v progress=%d loads=%v err=%v", got, f.progressReads, f.loads, err)
	}
	later(time.Hour)
	if got, err = h.Scan(ctx, f, owner, nil); err != nil || got.ReusedHomeworks != 1 || f.progressReads != 6 {
		t.Fatalf("the audit made no new checkpoint: %+v progress=%d err=%v", got, f.progressReads, err)
	}
}

// Any change in the row reads the homework's progress again: a level that
// passed since, or another work status. Levels whose progress did not change
// still count from their receipts.
func TestCollectionReadsAHomeworkAgainWhenItsRowChanges(t *testing.T) {
	h, f, owner, later := rowCollectionSetup(t, 1)
	ctx := context.Background()
	f.progress.Challenges[1].GameScore = "0"
	first, err := h.Scan(ctx, f, owner, nil)
	if err != nil || first.Collected != 1 || f.loads["G2"] != 0 {
		t.Fatalf("first=%+v loads=%v err=%v", first, f.loads, err)
	}
	later(time.Minute)
	got, err := h.Scan(ctx, f, owner, nil)
	if err != nil || got.ReusedHomeworks != 1 || got.ReusedLevels != 1 || got.Duplicates != 1 || got.FullScoreLevels != 1 || f.progressReads != 2 {
		t.Fatalf("unchanged=%+v progress=%d err=%v", got, f.progressReads, err)
	}
	f.progress.Challenges[1].GameScore = "2"
	f.finished = 2
	later(time.Minute)
	got, err = h.Scan(ctx, f, owner, nil)
	if err != nil || got.ReusedHomeworks != 0 || got.Collected != 1 || got.ReusedLevels != 1 || f.progressReads != 4 || f.loads["G"] != 2 || f.loads["G2"] != 2 {
		t.Fatalf("new pass=%+v progress=%d loads=%v err=%v", got, f.progressReads, f.loads, err)
	}
	later(time.Minute)
	if got, err = h.Scan(ctx, f, owner, nil); err != nil || got.ReusedHomeworks != 1 || got.ReusedLevels != 2 || f.progressReads != 4 {
		t.Fatalf("after the new pass=%+v progress=%d err=%v", got, f.progressReads, err)
	}
	locates := f.locates
	f.workStatus = `"resubmitted"`
	later(time.Minute)
	got, err = h.Scan(ctx, f, owner, nil)
	if err != nil || got.ReusedHomeworks != 0 || got.ReusedLevels != 2 || got.Duplicates != 2 || f.progressReads != 5 || f.locates != locates || f.loads["G"] != 2 || f.loads["G2"] != 2 {
		t.Fatalf("work status=%+v progress=%d locates=%d loads=%v err=%v", got, f.progressReads, f.locates, f.loads, err)
	}
	later(time.Minute)
	if got, err = h.Scan(ctx, f, owner, nil); err != nil || got.ReusedHomeworks != 1 || f.progressReads != 5 {
		t.Fatalf("the new row made no checkpoint: %+v progress=%d err=%v", got, f.progressReads, err)
	}
}

// A level that the level itself keeps from being collected, here a question
// with a picture, is not read again while its homework is unchanged: its
// receipt keeps the reason, which every scan counts as reading it would.
func TestCollectionRemembersWhyALevelWasSkipped(t *testing.T) {
	h, f, owner, later := rowCollectionSetup(t, 2)
	ctx := context.Background()
	f.tasks["G2"].Chooses[0].Subject = "pick the shape ![shape](shape.png)"
	first, err := h.Scan(ctx, f, owner, nil)
	const media = "objective_media_content_unproven"
	if err != nil || first.Collected != 1 || first.Skipped != 1 || first.Unconfirmed != 1 || first.Reasons[media] != 1 || f.loads["G2"] != 1 {
		t.Fatalf("first=%+v loads=%v err=%v", first, f.loads, err)
	}
	for _, change := range []string{"", `"resubmitted"`} {
		f.workStatus = change
		later(time.Minute)
		got, err := h.Scan(ctx, f, owner, nil)
		if err != nil || got.ReusedLevels != 2 || got.Duplicates != 1 || got.Skipped != 1 || got.Unconfirmed != 1 || got.Reasons[media] != 1 || got.Reasons["verified_checkpoint_reused"] != 1 {
			t.Fatalf("row %q: %+v err=%v", change, got, err)
		}
		if f.loads["G"] != 2 || f.loads["G2"] != 1 {
			t.Fatalf("row %q read a level again: %v", change, f.loads)
		}
		if reused := change == ""; (got.ReusedHomeworks == 1) != reused {
			t.Fatalf("row %q: reused homeworks %d", change, got.ReusedHomeworks)
		}
	}
	// Once the level is evaluated again and the row changes with it, the
	// level is read again.
	f.progress.Challenges[1].EvaluateCount++
	f.tasks["G2"].Chooses[0].Subject = "pick the shape"
	f.workStatus = `"evaluated again"`
	later(time.Minute)
	got, err := h.Scan(ctx, f, owner, nil)
	if err != nil || got.Collected != 1 || got.Skipped != 0 || f.loads["G2"] != 3 {
		t.Fatalf("changed level=%+v loads=%v err=%v", got, f.loads, err)
	}
}

// A skip that the moment decides, here a question that changed between its
// two reads, leaves no receipt and no homework checkpoint: the next scan
// reads that level again.
func TestCollectionReadsAMomentarySkipAgain(t *testing.T) {
	h, f, owner, later := rowCollectionSetup(t, 2)
	ctx := context.Background()
	f.onLoad = func(game string) {
		if game == "G2" && f.loads["G2"] == 2 {
			f.tasks["G2"].Chooses[0].Subject = "changed while read"
		}
	}
	first, err := h.Scan(ctx, f, owner, nil)
	if err != nil || first.Collected != 1 || first.Skipped != 1 || first.Reasons["objective_answer_changed_or_mismatched"] != 1 {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	if _, ok, err := h.Bank.CollectionHomework(ctx, owner, "C", 1); err != nil || ok {
		t.Fatalf("checkpoint made with a level unread: ok=%v err=%v", ok, err)
	}
	later(time.Minute)
	got, err := h.Scan(ctx, f, owner, nil)
	if err != nil || got.ReusedHomeworks != 0 || got.ReusedLevels != 1 || got.Collected != 1 || got.Skipped != 0 || f.progressReads != 5 || f.loads["G"] != 2 || f.loads["G2"] != 4 {
		t.Fatalf("second=%+v progress=%d loads=%v err=%v", got, f.progressReads, f.loads, err)
	}
	later(time.Minute)
	if got, err = h.Scan(ctx, f, owner, nil); err != nil || got.ReusedHomeworks != 1 || f.progressReads != 5 {
		t.Fatalf("third=%+v progress=%d err=%v", got, f.progressReads, err)
	}
}

// A checkpoint holds only while each of its level receipts does.
func TestCollectionHomeworkCheckpointNeedsItsReceipts(t *testing.T) {
	h, f, owner, later := rowCollectionSetup(t, 2)
	ctx := context.Background()
	if _, err := h.Scan(ctx, f, owner, nil); err != nil {
		t.Fatal(err)
	}
	// As when the bank no longer holds a level's answer.
	if err := h.Bank.DeleteCollectionReceipt(ctx, owner, "C", 1, 19); err != nil {
		t.Fatal(err)
	}
	later(time.Minute)
	got, err := h.Scan(ctx, f, owner, nil)
	if err != nil || got.ReusedHomeworks != 0 || got.ReusedLevels != 1 || got.Duplicates != 2 || f.progressReads != 5 || f.loads["G"] != 2 || f.loads["G2"] != 4 {
		t.Fatalf("missing receipt=%+v progress=%d loads=%v err=%v", got, f.progressReads, f.loads, err)
	}
	later(time.Minute)
	if got, err = h.Scan(ctx, f, owner, nil); err != nil || got.ReusedHomeworks != 1 || f.progressReads != 5 {
		t.Fatalf("receipt not restored: %+v progress=%d err=%v", got, f.progressReads, err)
	}
}

// Only a row whose finished count is the count of levels at full score can
// stand for the progress. Otherwise the homework gets no checkpoint and each
// scan reads its progress, which still spares the levels whose receipts hold.
func TestCollectionHomeworkCheckpointNeedsAMatchingFinishedCount(t *testing.T) {
	ctx := context.Background()
	// A list that counts no finished levels.
	h, f, owner, later := rowCollectionSetup(t, 0)
	for i, reads := range []int{3, 4, 5} {
		got, err := h.Scan(ctx, f, owner, nil)
		if err != nil || got.ReusedHomeworks != 0 || f.progressReads != reads || f.loads["G"] != 2 || f.loads["G2"] != 2 {
			t.Fatalf("scan %d trusted a row without finished levels: %+v progress=%d loads=%v err=%v", i, got, f.progressReads, f.loads, err)
		}
		if _, ok, err := h.Bank.CollectionHomework(ctx, owner, "C", 1); err != nil || ok {
			t.Fatalf("scan %d saved a checkpoint: ok=%v err=%v", i, ok, err)
		}
		later(time.Minute)
	}

	// A level passed below full score, as a late pass is, can still reach full
	// score with the row unchanged; the scan after that collects it.
	h, f, owner, later = rowCollectionSetup(t, 2)
	f.progress.Challenges[1].GameScore = "1"
	first, err := h.Scan(ctx, f, owner, nil)
	if err != nil || first.Collected != 1 || f.loads["G2"] != 0 {
		t.Fatalf("first=%+v loads=%v err=%v", first, f.loads, err)
	}
	later(time.Minute)
	got, err := h.Scan(ctx, f, owner, nil)
	if err != nil || got.ReusedHomeworks != 0 || got.ReusedLevels != 1 || f.progressReads != 3 || f.loads["G"] != 2 || f.loads["G2"] != 0 {
		t.Fatalf("second=%+v progress=%d loads=%v err=%v", got, f.progressReads, f.loads, err)
	}
	f.progress.Challenges[1].GameScore = "2"
	later(time.Minute)
	if got, err = h.Scan(ctx, f, owner, nil); err != nil || got.Collected != 1 || f.loads["G2"] != 2 {
		t.Fatalf("full score reached unseen: %+v loads=%v err=%v", got, f.loads, err)
	}
	later(time.Minute)
	if got, err = h.Scan(ctx, f, owner, nil); err != nil || got.ReusedHomeworks != 1 {
		t.Fatalf("no checkpoint once every finished level is at full score: %+v err=%v", got, err)
	}
}

// A homework without a level at full score is skipped from its checkpoint as
// reading it would skip it, unless the row counts levels passed below full
// score, which could still reach it.
func TestCollectionRemembersAHomeworkWithoutFullScores(t *testing.T) {
	for _, test := range []struct {
		score            string
		finished, reused int
	}{{"0", 0, 1}, {"1", 2, 0}} {
		h, f, owner, later := rowCollectionSetup(t, test.finished)
		ctx := context.Background()
		for i := range f.progress.Challenges {
			f.progress.Challenges[i].GameScore = test.score
		}
		for i := 0; i < 2; i++ {
			got, err := h.Scan(ctx, f, owner, nil)
			if err != nil || got.Skipped != 1 || got.Reasons["no_confirmed_full_score"] != 1 || !got.ScanExhausted {
				t.Fatalf("score %s scan %d=%+v err=%v", test.score, i, got, err)
			}
			if reused, reads := i*test.reused, 1+i*(1-test.reused); got.ReusedHomeworks != reused || f.progressReads != reads {
				t.Fatalf("score %s scan %d: reused %d progress=%d", test.score, i, got.ReusedHomeworks, f.progressReads)
			}
			later(time.Minute)
		}
	}
}

// Whether a level's answer sheet shows is the teacher's choice, which no
// progress records: a level skipped for a hidden sheet is read again by each
// scan, and collected once the teacher shows it.
func TestCollectionReadsAgainWhatTheTeacherMayShowLater(t *testing.T) {
	h, f, owner, later := rowCollectionSetup(t, 2)
	ctx := context.Background()
	hidden := f.tasks["G2"]
	shown := hidden.ChooseTestCases
	hidden.ChooseTestCases.Correct = nil
	const missing = "objective_answer_evidence_missing"
	for i, loads := range []int{1, 2} {
		got, err := h.Scan(ctx, f, owner, nil)
		if err != nil || got.Skipped != 1 || got.Reasons[missing] != 1 || got.ReusedHomeworks != 0 || f.loads["G2"] != loads {
			t.Fatalf("hidden scan %d=%+v loads=%v err=%v", i, got, f.loads, err)
		}
		later(time.Minute)
	}
	hidden.ChooseTestCases = shown
	if got, err := h.Scan(ctx, f, owner, nil); err != nil || got.Collected != 1 || got.Skipped != 0 {
		t.Fatalf("shown sheet=%+v err=%v", got, err)
	}
}

// A checkpoint that cannot be read or saved costs the scan nothing but the
// reads it would have spared: the homework is read and the failure counted.
func TestCollectionGoesOnWithoutHomeworkCheckpoints(t *testing.T) {
	h, f, owner, later := rowCollectionSetup(t, 2)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bank.sqlite")
	bank, err := questionbank.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bank.Close() })
	h.Bank = bank
	if first, err := h.Scan(ctx, f, owner, nil); err != nil || first.Collected != 2 {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`DROP TABLE collection_homeworks`); err != nil {
		t.Fatal(err)
	}
	later(time.Minute)
	got, err := h.Scan(ctx, f, owner, nil)
	if err != nil || got.ReusedHomeworks != 0 || got.ReusedLevels != 2 || got.Duplicates != 2 || got.Failed != 2 || got.Reasons["homework_checkpoint_failed"] != 2 || got.ScanExhausted {
		t.Fatalf("without checkpoints=%+v err=%v", got, err)
	}
}
