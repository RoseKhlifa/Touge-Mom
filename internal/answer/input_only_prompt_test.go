package answer

import (
	"strings"
	"testing"

	"educoder-cli/internal/problem"
)

// A sample listing an input without its expected output must not read to the
// model as "print nothing" (2026-12-14, 植物关键信息查询).
func TestPromptExplainsSamplesWithoutExpectedOutput(t *testing.T) {
	const note = "may show only the input"
	snapshot := testSnapshot()
	baseline, err := buildRequest(Request{Problem: snapshot, Profile: DefaultProfile()})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(baseline.Messages[0].Content.textOnly(), note) {
		t.Fatal("a prompt without such samples carries the note")
	}
	snapshot.PublicTests = append(snapshot.PublicTests, problem.PublicTest{Stdin: "枝条弯曲\n"})
	withInputOnly, err := buildRequest(Request{Problem: snapshot, Profile: DefaultProfile()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(withInputOnly.Messages[0].Content.textOnly(), note) {
		t.Fatal("the prompt does not explain a sample without its expected output")
	}
}
