package questionbank

import (
	"context"
	"path/filepath"
	"testing"

	"educoder-cli/internal/problem"
)

func TestOpenQueryOnlyReadsTheWritersBankAndRefusesWrites(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bank dir", "questionbank.sqlite")
	writer, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	snap := problem.Snapshot{Title: "求和", StatementMarkdown: "输出 a+b", Files: []problem.File{{Path: "src/main.py", Language: "python", CurrentContent: "# 学生的代码"}}, PublicTests: []problem.PublicTest{{Stdin: "1 2", ExpectedStdout: "3"}}, EditMode: "single_file"}
	ref, err := writer.UpsertSnapshot(ctx, snap)
	if err != nil {
		t.Fatal(err)
	}
	added, err := writer.AddCandidate(ctx, ref, CandidateInput{Files: []problem.SolutionFile{{Path: "src/main.py", Content: "print(sum(map(int, input().split())))"}}, Source: "model"})
	if err != nil {
		t.Fatal(err)
	}

	reader, err := OpenQueryOnly(path, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	found, err := reader.Lookup(ctx, ref)
	if err != nil || len(found) != 1 || found[0].ID != added.ID || found[0].FilesHash != added.FilesHash {
		t.Fatalf("lookup = %+v, %v", found, err)
	}
	if _, err := reader.AddCandidate(ctx, ref, CandidateInput{Files: []problem.SolutionFile{{Path: "src/main.py", Content: "print(3)"}}, Source: "model"}); err == nil {
		t.Fatal("query-only store accepted a write")
	}
	// A later write by the writer is visible to the reader.
	if _, err := writer.AddCandidate(ctx, ref, CandidateInput{Files: []problem.SolutionFile{{Path: "src/main.py", Content: "a, b = map(int, input().split())\nprint(a + b)"}}, Source: "model"}); err != nil {
		t.Fatal(err)
	}
	if found, err = reader.Lookup(ctx, ref); err != nil || len(found) != 2 {
		t.Fatalf("lookup after write = %d, %v", len(found), err)
	}
	if _, err := OpenQueryOnly(filepath.Join(t.TempDir(), "missing.sqlite"), 1); err == nil {
		t.Fatal("opened a bank that does not exist")
	}
}
