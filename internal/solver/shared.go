package solver

import (
	"context"
	"strings"

	"educoder-cli/internal/cloudbank"
	"educoder-cli/internal/problem"
	"educoder-cli/internal/questionbank"
)

// sharedVerifiedSkipMessage is the diagnostic for an answer the shared bank
// verified, which is evaluated without a self-test.
const sharedVerifiedSkipMessage = "云端题库确认这份代码在相同题目下正式评测满分通过过，跳过公开自测，直接正式评测"

// adoptShared copies the shared bank's answers to this exact problem into
// the local bank, where the one ranking (storedAnswerRank) orders them among
// the local evidence: an answer the bank confirmed comes after anything that
// already passed here and before the student's own unproven editor code; an
// unconfirmed one comes after that code. A failure only loses the shortcut.
//
// It returns the files hashes of the answers the bank verified, each of which
// passed a complete formal evaluation of this exact problem
// (cloudbank.TrustVerified). The local copy is an ordinary candidate, and the
// same bytes stored earlier from another source keep that source, so only
// this set tells the run that the code needs no self-test.
func (s *Service) adoptShared(ctx context.Context, ref questionbank.Ref) map[string]bool {
	found := s.cfg.Shared.ProgrammingCandidates(ctx, ref)
	verified := map[string]bool{}
	// Within one rank a run tries the newest record first, so the bank's best
	// answer is stored last.
	for i := len(found) - 1; i >= 0; i-- {
		source := SourceCloudUnconfirmed
		if found[i].Trust == cloudbank.TrustVerified {
			source = SourceCloudVerified
		}
		if _, err := s.store.AddCandidate(ctx, ref, questionbank.CandidateInput{Files: found[i].Files, Source: source}); err != nil {
			if ctx.Err() != nil {
				return verified
			}
			continue
		}
		if hash, err := problem.HashFiles(found[i].Files); err == nil && found[i].Trust == cloudbank.TrustVerified {
			verified[hash] = true
		}
	}
	return verified
}

// reportShared queues a completed formal evaluation of files for the shared
// bank. The snapshot loses the student's editor contents and read-only
// files first (cloudbank.PortableSnapshot). A failure the environment caused
// is not evidence against the code and is not reported, by the same rules
// that keep such a failure from ruling an answer out here.
func (s *Service) reportShared(snap problem.Snapshot, files []problem.SolutionFile, kind string, eval Evaluation, from *questionbank.Candidate) {
	if s.cfg.Shared == nil || len(files) == 0 {
		return
	}
	result := cloudbank.ResultFailed
	if eval.Passed {
		// A pass the platform did not count test by test cannot be checked.
		if eval.TestCount == 0 || eval.PassedCount != eval.TestCount {
			return
		}
		result = cloudbank.ResultPassed
	} else {
		hash, err := problem.HashFiles(files)
		if err != nil {
			return
		}
		probe := questionbank.Candidate{FilesHash: hash, Status: "rejected", CandidateInput: questionbank.CandidateInput{Files: files},
			Validations: []questionbank.Validation{{Kind: kind, Result: "failed", FilesHash: hash, Feedback: publicText(eval.Feedback), Terminal: true, Complete: true, TestCount: eval.TestCount, PassedCount: eval.PassedCount}}}
		if runtimeOnlyRejection(probe, snap.EditMode) || outputNoiseOnlyRejection(probe) || eval.TestCount > 0 && eval.PassedCount >= eval.TestCount {
			return
		}
	}
	s.cfg.Shared.ReportProgramming(cloudbank.ProgrammingReport{
		Snapshot: cloudbank.PortableSnapshot(snap), Files: files, Result: result, Kind: kind,
		TestCount: eval.TestCount, PassedCount: eval.PassedCount,
		FromCloud: from != nil && strings.HasPrefix(from.Source, "cloud:"),
	})
}
