package taskservice

import (
	"context"

	"educoder-cli/internal/answer"
	"educoder-cli/internal/cloudbank"
	"educoder-cli/internal/solver"
)

// sharedProgramming hands the solver the programming half of shared, or a
// true nil: a nil Shared stored in a solver.Shared would not equal nil.
func sharedProgramming(shared Shared) solver.Shared {
	if shared == nil {
		return nil
	}
	return shared
}

// sharedObjectiveAnswers fills the reusable questions the local bank could
// not answer with the shared bank's confirmed answers, in one request per
// level. keys holds each question's key, empty for a question whose context
// is incomplete. An answer that does not fit its question is ignored.
func (s *Service) sharedObjectiveAnswers(ctx context.Context, snapshot answer.ObjectiveSnapshot, keys, fixed []string) {
	if s.cfg.Shared == nil {
		return
	}
	var missing []string
	for i, key := range keys {
		if key != "" && fixed[i] == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) == 0 {
		return
	}
	found := s.cfg.Shared.ObjectiveAnswers(ctx, missing)
	for i, key := range keys {
		got, ok := found[key]
		if key == "" || fixed[i] != "" || !ok || got.Trust != cloudbank.TrustVerified {
			continue
		}
		question := snapshot.Questions[i]
		question.Position = 1
		if answer.ValidateObjectiveCandidate(answer.ObjectiveSnapshot{Kind: "objective", Questions: []answer.ObjectiveQuestion{question}}, answer.ObjectiveCandidate{Kind: "objective", Answers: []string{got.Answer}}) != nil {
			continue
		}
		fixed[i] = got.Answer
	}
}

// reportSharedObjective queues every question of one submission for the
// shared bank; correct tells each question's outcome.
func (s *Service) reportSharedObjective(snapshot answer.ObjectiveSnapshot, resources []answer.ImageResource, answers []string, correct func(int) bool) {
	if s.cfg.Shared == nil || len(answers) != len(snapshot.Questions) {
		return
	}
	items := make([]cloudbank.ObjectiveResult, len(answers))
	for i, question := range snapshot.Questions {
		result := cloudbank.ResultFailed
		if correct(i) {
			result = cloudbank.ResultPassed
		}
		items[i] = cloudbank.ObjectiveResult{Question: objectiveBankInput(snapshot, question, resources, true), Answer: answers[i], Result: result}
	}
	s.cfg.Shared.ReportObjective(cloudbank.ObjectiveReport{Items: items})
}
