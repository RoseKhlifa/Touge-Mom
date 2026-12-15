package questionbank

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"educoder-cli/internal/problem"
)

// A ledger recorded before calls named their question gets the questions of
// its calls from their runs, with the titles the runs kept, once; calls whose
// run says nothing stay without one.
func TestOlderLedgersLearnTheQuestionsOfTheirCalls(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "old.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := s.UpsertSnapshot(ctx, problem.Snapshot{Kind: "programming", Title: "求和", StatementMarkdown: "输出 a+b", Files: []problem.File{{Path: "src/main.py", Language: "python", CurrentContent: "# starter"}}, PublicTests: []problem.PublicTest{{Stdin: "1 2", ExpectedStdout: "3"}}, EditMode: "single_file"})
	if err != nil {
		t.Fatal(err)
	}
	// The layout before 0.1.219.
	for _, stmt := range []string{`DROP INDEX usage_question`, `ALTER TABLE usage_ledger DROP COLUMN question`, `DROP TABLE question_labels`} {
		if _, err := s.db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	runs := map[string]string{
		"run_prog":           `{"target":{"Course":"synthcourse","HomeworkID":44,"Game":"game1"},"snapshot_ref":{"revision_hash":"` + ref.RevisionHash + `","contract_hash":"` + ref.ContractHash + `"}}`,
		"objective_choice":   `{"target":{"Course":"synthcourse","HomeworkID":44,"Game":"game2"},"result":{"status":"passed"}}`,
		"exercise_paper":     `{"result":{"course":"synthcourse","exercise_id":51,"title":"期中测验"}}`,
		"run_broken":         `not json`,
		"objective_untarget": `{"result":{}}`,
	}
	for id, data := range runs {
		if _, err := s.db.Exec(`INSERT INTO solver_runs(id,owner,idempotency_key,status,data_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`, id, "owner", "", "failed", data, now(), now()); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`INSERT INTO usage_ledger(run_id,provider,model,pricing_version,input_tokens,cached_input_tokens,output_tokens,reserved_micro_usd,cost_micro_usd,status,finish_reason,latency_millis,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, "deepseek", "deepseek-flash", "v1", 1, 0, 1, 10, 5, "settled", "stop", 1, now()); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()

	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	want := map[string]string{
		"run_prog":           LevelQuestion("synthcourse", 44, "game1"),
		"objective_choice":   LevelQuestion("synthcourse", 44, "game2"),
		"exercise_paper":     ExerciseQuestion("synthcourse", 51),
		"run_broken":         "",
		"objective_untarget": "",
	}
	for run, question := range want {
		usage, err := s.UsageForRun(ctx, run)
		if err != nil || len(usage) != 1 || usage[0].Question != question {
			t.Fatalf("%s: %+v %v, want question %q", run, usage, err, question)
		}
	}
	log, err := s.SpendByQuestion(ctx, 0)
	if err != nil || len(log) != 4 {
		t.Fatalf("log %+v %v", log, err)
	}
	titles := map[string]string{}
	for _, q := range log {
		titles[q.Question] = q.Title
	}
	if titles[want["run_prog"]] != "求和" || titles[want["exercise_paper"]] != "期中测验" || titles[want["objective_choice"]] != "" {
		t.Fatalf("titles %v", titles)
	}
	// Opening again changes nothing.
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	if again, err := s.SpendByQuestion(ctx, 0); err != nil || len(again) != 4 {
		t.Fatalf("reopened %+v %v", again, err)
	}
}

// A question's spending counts its calls only, unknown costs at least at
// their reservation; its names keep what a later label leaves out.
func TestAQuestionsSpendingAndNames(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "q.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	level, other := LevelQuestion("synthcourse", 44, "game1"), LevelQuestion("synthcourse", 44, "game2")
	if LevelQuestion("", 1, "g") != "" || LevelQuestion("c", 1, "") != "" || ExerciseQuestion("c", 0) != "" {
		t.Fatal("a question without its identity")
	}
	if err := s.PutRun(ctx, RunRecord{ID: "run-1", Owner: "owner", Status: "passed", Data: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	for _, u := range []Usage{
		{Question: level, ReservedMicroUSD: 10, CostMicroUSD: 8, Status: "settled"},
		{Question: level, ReservedMicroUSD: 10, CostMicroUSD: 3, Status: "unknown"},
		{Question: other, ReservedMicroUSD: 100, CostMicroUSD: 50, Status: "settled"},
	} {
		u.RunID, u.Provider, u.Model, u.PricingVersion = "run-1", "deepseek", "deepseek-flash", "v1"
		if err := s.RecordUsage(ctx, u); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	if got, err := s.QuestionSpend(ctx, level); err != nil || got != 18 {
		t.Fatalf("level spent %d %v, want 18", got, err)
	}
	if got, err := s.QuestionSpend(ctx, ""); err != nil || got != 0 {
		t.Fatalf("no question spent %d %v", got, err)
	}
	if err := s.RecordUsage(ctx, Usage{RunID: "run-1", Question: strings.Repeat("q", 513), Provider: "deepseek", Model: "m", PricingVersion: "v"}); err == nil {
		t.Fatal("an oversized question was recorded")
	}
	if err := s.LabelQuestion(ctx, QuestionLabel{Question: level, Homework: "第三次  实验", Position: 3, Title: "求和"}); err != nil {
		t.Fatal(err)
	}
	if err := s.LabelQuestion(ctx, QuestionLabel{Question: level, Title: "求和（新）"}); err != nil {
		t.Fatal(err)
	}
	if err := s.LabelQuestion(ctx, QuestionLabel{Question: "", Title: "x"}); err == nil {
		t.Fatal("a label without a question")
	}
	log, err := s.SpendByQuestion(ctx, 0)
	if err != nil || len(log) != 2 {
		t.Fatalf("log %+v %v", log, err)
	}
	// The question last called comes first.
	if log[0].Question != other || log[1].Question != level {
		t.Fatalf("order %q %q", log[0].Question, log[1].Question)
	}
	q := log[1]
	if q.Homework != "第三次 实验" || q.Position != 3 || q.Title != "求和（新）" || q.Course != "synthcourse" || q.HomeworkID != 44 || q.Game != "game1" || q.CostMicroUSD != 18 || !q.Passed || len(q.Calls) != 2 || q.Calls[1].Known || q.Calls[1].CostMicroUSD != 10 {
		t.Fatalf("level %+v", q)
	}
	if one, err := s.SpendByQuestion(ctx, 1); err != nil || len(one) != 1 || one[0].Question != other {
		t.Fatalf("limit %+v %v", one, err)
	}
}
