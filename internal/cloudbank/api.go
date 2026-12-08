// Package cloudbank is the client side of the shared answer bank at
// api.touge.mom: the request and response types of its API, an HTTP client,
// and the rules for what may leave the student's computer.
//
// The desktop client asks the bank before it spends the student's own model
// key on a level, and reports every formal evaluation back so that answers
// other students passed with become available to everyone.
package cloudbank

import (
	"time"

	"educoder-cli/internal/problem"
	"educoder-cli/internal/questionbank"
)

// DefaultBaseURL is the production API.
const DefaultBaseURL = "https://api.touge.mom"

// Request headers every call carries.
const (
	// HeaderVersion is the client's version, e.g. 0.1.197. The server refuses
	// versions below its minimum with 426 so an old client cannot keep
	// answering with a protocol that Educoder has changed.
	HeaderVersion = "X-TougeMom-Version"
	// HeaderInstall is a random identifier made on the first run (see
	// NewInstallID). It is used only for rate limits and to count one
	// computer once.
	HeaderInstall = "X-TougeMom-Install"
)

// Limits the server enforces. A client stays within them rather than having
// requests refused.
const (
	// MaxObjectiveKeys is the most question keys one objective lookup or
	// report may carry. Lookup URLs stay under 5 KB.
	MaxObjectiveKeys = 64
	// MaxAnswerBytes is the most source one programming answer may hold, all
	// files together.
	MaxAnswerBytes = 256 << 10
	// MaxRequestBytes bounds a request body.
	MaxRequestBytes = 1 << 20
)

// Trust says how an answer may be used.
type Trust string

const (
	// TrustVerified answers passed a formal evaluation on Touge Mom's own
	// service, or on at least two different networks, and the latest report
	// about them is a pass.
	TrustVerified Trust = "verified"
	// TrustUnconfirmed answers have weaker evidence: one network, a student's
	// own earlier pass, or a recent failure. A client tries them after the
	// verified ones.
	TrustUnconfirmed Trust = "unconfirmed"
)

// Results a report can carry.
const (
	ResultPassed = "passed"
	ResultFailed = "failed"
)

// Evaluation kinds a programming report can carry.
const (
	// KindFormal is Educoder's formal evaluation of the level.
	KindFormal = "formal"
	// KindFormalWorkspace is a formal evaluation of a terminal level, which
	// shows only that the script works in the workspace it ran in.
	KindFormalWorkspace = "formal_workspace"
)

// Status is GET /v1/status.
type Status struct {
	// MinimumVersion is the oldest client version the server still answers;
	// empty means any.
	MinimumVersion string    `json:"minimum_version"`
	ServerTime     time.Time `json:"server_time"`
}

// ProgrammingCandidate is one stored answer to a programming problem. Its
// identity is the problem fingerprint together with FilesHash
// (problem.HashFiles of Files).
type ProgrammingCandidate struct {
	Files     []problem.SolutionFile `json:"files"`
	FilesHash string                 `json:"files_hash"`
	Trust     Trust                  `json:"trust"`
	// Passes counts the networks whose latest evaluation of this answer
	// passed, Touge Mom's own service counting as one.
	Passes       int       `json:"passes"`
	LastPassedAt time.Time `json:"last_passed_at,omitzero"`
}

// ProgrammingCandidates answers GET /v1/programming/{revision}/{contract}
// (see ProgrammingPath), best first. The two hashes are the problem
// fingerprint that problem.Prepare computes: the statement and tests, and the
// execution contract.
type ProgrammingCandidates struct {
	Candidates []ProgrammingCandidate `json:"candidates"`
}

// ProgrammingReport is POST /v1/programming/reports: the outcome of one formal
// evaluation. The server derives the fingerprint from Snapshot, so an answer
// cannot be filed under a problem the reporter has not seen, and keeps only
// the fingerprint, not the snapshot.
type ProgrammingReport struct {
	// Snapshot is the problem without the student's editor contents; see
	// PortableSnapshot.
	Snapshot problem.Snapshot       `json:"snapshot"`
	Files    []problem.SolutionFile `json:"files"`
	// Result is ResultPassed or ResultFailed. A failure must be the answer's
	// own: an environment or platform error is not reported.
	Result string `json:"result"`
	// Kind is KindFormal or KindFormalWorkspace.
	Kind        string `json:"kind"`
	TestCount   int    `json:"test_count"`
	PassedCount int    `json:"passed_count"`
	// FromCloud says the files came from a lookup rather than a model or the
	// student's own work.
	FromCloud bool `json:"from_cloud,omitempty"`
}

// ObjectiveAnswer is the verified answer to one objective question. Only
// verified answers are ever returned: a wrong choice costs the student marks.
type ObjectiveAnswer struct {
	Answer       string    `json:"answer"`
	AnswerHash   string    `json:"answer_hash"`
	Trust        Trust     `json:"trust"`
	Passes       int       `json:"passes"`
	LastPassedAt time.Time `json:"last_passed_at,omitzero"`
}

// ObjectiveAnswers answers GET /v1/objective/answers?keys=k1,k2,... with up
// to MaxObjectiveKeys question keys (questionbank.ObjectiveQuestionKeyWithContext),
// sorted and comma-separated (see CanonicalKeys). Keys without a verified
// answer, or with two conflicting ones, are absent.
type ObjectiveAnswers struct {
	Answers map[string]ObjectiveAnswer `json:"answers"`
}

// ObjectiveReport is POST /v1/objective/reports: the graded answers of one
// submission, up to MaxObjectiveKeys of them.
type ObjectiveReport struct {
	Items []ObjectiveResult `json:"items"`
}

// ObjectiveResult is the grade of one answer. Report an answer only when the
// grade is known for that question: Educoder marked it right or wrong, or the
// whole submission scored full marks. A partial score says nothing about
// which answer was wrong, so its answers are not reported.
type ObjectiveResult struct {
	// Question must be complete (ObjectiveQuestionKeyWithContext reports it
	// reusable); other questions are ignored.
	Question  questionbank.ObjectiveQuestionInput `json:"question"`
	Answer    string                              `json:"answer"`
	Result    string                              `json:"result"`
	FromCloud bool                                `json:"from_cloud,omitempty"`
}

// ErrorBody is the body of every error response.
type ErrorBody struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail describes a refused request. Message is Chinese text for the
// student.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// MinimumVersion accompanies CodeClientTooOld.
	MinimumVersion string `json:"minimum_version,omitempty"`
}

// Error codes.
const (
	CodeClientTooOld   = "CLIENT_TOO_OLD"
	CodeRateLimited    = "RATE_LIMITED"
	CodeInvalidRequest = "INVALID_REQUEST"
	CodeTooLarge       = "TOO_LARGE"
	CodeNotFound       = "NOT_FOUND"
	CodeUnavailable    = "UNAVAILABLE"
)
