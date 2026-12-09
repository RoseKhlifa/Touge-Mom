package taskservice

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"educoder-cli/internal/cloudbank"
	"educoder-cli/internal/problem"
	"educoder-cli/internal/questionbank"
)

// fakeShared is the desktop client's shared bank as the task service sees it.
type fakeShared struct {
	objective map[string]cloudbank.ObjectiveAnswer
	asked     [][]string
	reports   []cloudbank.ObjectiveReport
}

func (f *fakeShared) ProgrammingCandidates(context.Context, questionbank.Ref) []cloudbank.ProgrammingCandidate {
	return nil
}
func (f *fakeShared) ReportProgramming(cloudbank.ProgrammingReport) {}
func (f *fakeShared) ObjectiveAnswers(_ context.Context, keys []string) map[string]cloudbank.ObjectiveAnswer {
	f.asked = append(f.asked, keys)
	return f.objective
}
func (f *fakeShared) ReportObjective(report cloudbank.ObjectiveReport) {
	f.reports = append(f.reports, report)
}

func TestObjectiveLevelAsksTheSharedBankOnceForWhatTheLocalBankLacks(t *testing.T) {
	ctx := context.Background()
	store, err := questionbank.Open(filepath.Join(t.TempDir(), "client.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	snapshot, _ := independentObjectiveFixture()
	keys := make([]string, len(snapshot.Questions))
	for i, q := range snapshot.Questions {
		key, reusable, err := questionbank.ObjectiveQuestionKeyWithContext(objectiveBankInput(snapshot, q, nil, true))
		if err != nil || !reusable {
			t.Fatalf("question %d: %v", i, err)
		}
		keys[i] = key
	}
	// The local bank already knows the first answer from a full-score sheet.
	local := questionbank.ObjectiveValidation{Passed: true, Confirmed: true, FullScore: true, Score: "10", MaxScore: "10", AnswerHash: problem.HashContent("B"), ScopeHash: problem.HashContent("submission"), Feedback: "full score"}
	if _, err := recordObjectiveBankAnswer(ctx, store, objectiveBankInput(snapshot, snapshot.Questions[0], nil, true), "B", "platform_submission", local); err != nil {
		t.Fatal(err)
	}
	shared := &fakeShared{objective: map[string]cloudbank.ObjectiveAnswer{
		keys[0]: {Answer: "A", Trust: cloudbank.TrustVerified},  // the local answer wins
		keys[1]: {Answer: "AB", Trust: cloudbank.TrustVerified}, // used
		keys[2]: {Answer: "Z", Trust: cloudbank.TrustVerified},  // not an option: ignored
	}}
	svc := New(store, nil, Config{Shared: shared})
	fixed, _, err := svc.objectiveFixedAnswers(ctx, snapshot, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fixed, []string{"B", "AB", ""}) {
		t.Fatalf("fixed = %q", fixed)
	}
	if !reflect.DeepEqual(shared.asked, [][]string{{keys[1], keys[2]}}) {
		t.Fatalf("asked %q, want only the two unknown questions in one request", shared.asked)
	}
	// An unconfirmed answer is never locked in.
	shared.objective[keys[2]] = cloudbank.ObjectiveAnswer{Answer: "B", Trust: cloudbank.TrustUnconfirmed}
	if fixed, _, _ = svc.objectiveFixedAnswers(ctx, snapshot, nil, true); fixed[2] != "" {
		t.Fatalf("used an unconfirmed answer: %q", fixed)
	}
	// Incomplete context: nothing is reusable, so nothing is asked.
	shared.asked = nil
	if _, _, err := svc.objectiveFixedAnswers(ctx, snapshot, nil, false); err != nil || len(shared.asked) != 0 {
		t.Fatalf("asked %q for incomplete questions (%v)", shared.asked, err)
	}
}

func TestObjectiveReportCarriesEachQuestionWithItsOutcome(t *testing.T) {
	snapshot, _ := independentObjectiveFixture()
	shared := &fakeShared{}
	svc := &Service{cfg: Config{Shared: shared}}
	svc.reportSharedObjective(snapshot, nil, []string{"A", "AB", "B"}, func(i int) bool { return i != 1 })
	if len(shared.reports) != 1 || len(shared.reports[0].Items) != 3 {
		t.Fatalf("reports = %+v", shared.reports)
	}
	for i, item := range shared.reports[0].Items {
		want := cloudbank.ResultPassed
		if i == 1 {
			want = cloudbank.ResultFailed
		}
		key, reusable, err := questionbank.ObjectiveQuestionKeyWithContext(item.Question)
		wantKey, _, _ := questionbank.ObjectiveQuestionKeyWithContext(objectiveBankInput(snapshot, snapshot.Questions[i], nil, true))
		if item.Result != want || err != nil || !reusable || key != wantKey {
			t.Fatalf("item %d = %+v (key %v %v)", i, item, reusable, err)
		}
	}
	(&Service{}).reportSharedObjective(snapshot, nil, []string{"A", "AB", "B"}, func(int) bool { return true }) // no bank: no panic
}
