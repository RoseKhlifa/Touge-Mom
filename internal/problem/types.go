// Package problem defines the reusable, account-independent problem boundary.
// Runtime clients, sessions, save keys and upstream instance identifiers have no
// representation here and must stay in the execution adapter.
package problem

import "strings"

const SchemaVersion = 1

type File struct {
	Path               string  `json:"path"`
	Filename           string  `json:"filename"`
	Language           string  `json:"language"`
	Extension          string  `json:"extension"`
	CurrentContent     string  `json:"current_content"`
	CurrentContentHash string  `json:"current_content_hash"`
	StarterContent     *string `json:"starter_content,omitempty"`
	StarterProvenance  string  `json:"starter_provenance"`
	EntrySignature     string  `json:"entry_signature,omitempty"`
	FixedRegionHash    string  `json:"fixed_region_hash,omitempty"`
}

type PublicTest struct {
	Stdin          string `json:"stdin"`
	ExpectedStdout string `json:"expected_stdout"`
}

// InputOnly reports a sample that gives an input but no expected output. It
// shows the input only: the platform did not display what the program prints
// for it, which is not the same as printing nothing. On 2026-12-14 two query
// levels of one course listed such samples (input 枝条弯曲), and answers that
// printed the matching plants (落萼叶下珠) were rejected for them.
func (t PublicTest) InputOnly() bool {
	return strings.TrimSpace(t.ExpectedStdout) == "" && strings.TrimSpace(t.Stdin) != ""
}

// ReadOnlyFile is source visible in the upstream repository that helps explain
// a caller/interface contract. It is never an editable or submission target.
type ReadOnlyFile struct {
	Path        string `json:"path"`
	Language    string `json:"language"`
	Content     string `json:"content"`
	ContentHash string `json:"content_hash"`
}

// ReadOnlyContextDiagnostic carries fixed, non-sensitive probe metadata only.
// It does not belong to the reusable question or execution-contract identity.
type ReadOnlyContextDiagnostic struct {
	Status string `json:"status"`
	Stage  string `json:"stage"`
	Reason string `json:"reason"`
}

type Snapshot struct {
	SchemaVersion        int                        `json:"schema_version"`
	Kind                 string                     `json:"kind"`
	Title                string                     `json:"title"`
	StatementMarkdown    string                     `json:"statement_markdown"`
	Files                []File                     `json:"files"`
	ReadOnlyFiles        []ReadOnlyFile             `json:"read_only_files,omitempty"`
	ContextHash          string                     `json:"context_hash,omitempty"`
	ReadOnlyContext      *ReadOnlyContextDiagnostic `json:"read_only_context,omitempty"`
	PublicTests          []PublicTest               `json:"public_tests"`
	ObservedConstraints  []string                   `json:"observed_constraints"`
	EnvironmentContract  []string                   `json:"environment_contract"`
	EditMode             string                     `json:"edit_mode"`
	SnapshotCompleteness string                     `json:"snapshot_completeness"`
	RevisionHash         string                     `json:"problem_revision_hash"`
	ContractHash         string                     `json:"execution_contract_hash"`
}

type ProblemSnapshot = Snapshot

type SolutionFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}
