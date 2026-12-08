package cloudbank

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"educoder-cli/internal/problem"
	"educoder-cli/internal/questionbank"
)

func hash(c byte) string { return strings.Repeat(string(c), 64) }

func TestClientSendsIdentityAndRetriesOnlyWhatMaySucceed(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.Header.Get(HeaderVersion) != "0.1.198" || !ValidInstallID(r.Header.Get(HeaderInstall)) {
			t.Errorf("headers = %v", r.Header)
		}
		switch r.URL.Path {
		case "/v1/programming/" + hash('a') + "/" + hash('b'):
			if n == 1 {
				w.WriteHeader(http.StatusBadGateway) // the server restarting
				return
			}
			json.NewEncoder(w).Encode(ProgrammingCandidates{Candidates: []ProgrammingCandidate{{FilesHash: hash('c'), Trust: TrustVerified, Files: []problem.SolutionFile{{Path: "main.py", Content: "print(1)"}}}}})
		case "/v1/objective/answers":
			if got := r.URL.Query().Get("keys"); got != hash('d')+","+hash('e') {
				t.Errorf("keys = %q", got)
			}
			json.NewEncoder(w).Encode(map[string]any{"answers": map[string]ObjectiveAnswer{hash('d'): {Answer: "A"}, hash('f'): {Answer: "B"}}})
		case "/v1/programming/reports":
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			json.NewEncoder(w).Encode(ErrorBody{Error: ErrorDetail{Code: CodeRateLimited, Message: "太频繁"}})
		case "/v1/status":
			w.WriteHeader(http.StatusUpgradeRequired)
			json.NewEncoder(w).Encode(ErrorBody{Error: ErrorDetail{Code: CodeClientTooOld, MinimumVersion: "0.2.0"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client, err := New(server.URL, "0.1.198", NewInstallID(), nil)
	if err != nil {
		t.Fatal(err)
	}
	client.retryWaits = []time.Duration{time.Millisecond, time.Millisecond}
	ctx := context.Background()
	got, err := client.ProgrammingCandidates(ctx, questionbank.Ref{RevisionHash: hash('a'), ContractHash: hash('b')})
	if err != nil || len(got) != 1 || got[0].Files[0].Content != "print(1)" || calls.Load() != 2 {
		t.Fatalf("candidates = %+v %v after %d calls", got, err, calls.Load())
	}
	answers, err := client.ObjectiveAnswers(ctx, []string{hash('e'), hash('d'), hash('e')})
	if err != nil || len(answers) != 1 || answers[hash('d')].Answer != "A" {
		t.Fatalf("answers = %+v %v", answers, err)
	}
	before := calls.Load()
	err = client.ReportProgramming(ctx, ProgrammingReport{})
	if wait, ok := IsRateLimited(err); !ok || wait != 30*time.Second || calls.Load() != before+1 {
		t.Fatalf("rate limit = %v %v, retried %d times", wait, err, calls.Load()-before-1)
	}
	_, err = client.Status(ctx)
	var apiErr *Error
	if !IsClientTooOld(err) || !errorsAs(err, &apiErr) || apiErr.MinimumVersion != "0.2.0" {
		t.Fatalf("too old = %v", err)
	}
	if _, err := client.ProgrammingCandidates(ctx, questionbank.Ref{RevisionHash: "x"}); err == nil {
		t.Fatal("invalid fingerprint sent")
	}
}

func errorsAs(err error, target **Error) bool {
	e, ok := err.(*Error)
	if ok {
		*target = e
	}
	return ok
}

func TestClientRefusesInsecureOrMalformedSetup(t *testing.T) {
	for _, base := range []string{"http://api.touge.mom", "https://user@api.touge.mom", "https://api.touge.mom?x=1", "not a url"} {
		if _, err := New(base, "0.1.198", NewInstallID(), nil); err == nil {
			t.Errorf("accepted %q", base)
		}
	}
	if _, err := New(DefaultBaseURL, "0.1.198", "short", nil); err == nil {
		t.Error("accepted a malformed installation identifier")
	}
	if _, err := New("http://127.0.0.1:11456", "0.1.198", NewInstallID(), nil); err != nil {
		t.Errorf("refused a local test server: %v", err)
	}
}

func TestPortableSnapshotKeepsTheFingerprintAndDropsTheStudentsWork(t *testing.T) {
	starter := "int main() {}\n"
	s := problem.Snapshot{
		Title: "排序", StatementMarkdown: "排序 n 个数", EditMode: "single_file",
		Files:         []problem.File{{Path: "src/main.c", Language: "c", CurrentContent: "// 学生乙写到一半", StarterContent: &starter, StarterProvenance: "confirmed_template"}},
		ReadOnlyFiles: []problem.ReadOnlyFile{{Path: "include/util.h", Language: "c", Content: "int helper(void);"}},
		PublicTests:   []problem.PublicTest{{Stdin: "3\n3 1 2\n", ExpectedStdout: "1 2 3\n"}},
	}
	original, err := problem.Prepare(s)
	if err != nil {
		t.Fatal(err)
	}
	portable := PortableSnapshot(original)
	if s.Files[0].CurrentContent == "" || original.Files[0].CurrentContent == "" {
		t.Fatal("PortableSnapshot changed its argument")
	}
	if portable.Files[0].CurrentContent != "" || len(portable.ReadOnlyFiles) != 0 || portable.ContextHash != "" {
		t.Fatalf("portable snapshot keeps the student's work: %+v", portable)
	}
	again, err := problem.Prepare(portable)
	if err != nil || again.RevisionHash != original.RevisionHash || again.ContractHash != original.ContractHash {
		t.Fatalf("fingerprint changed: %v", err)
	}
}

func TestCompareVersionsAndCanonicalKeys(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
		ok   bool
	}{{"0.1.198", "0.1.198", 0, true}, {"0.1.99", "0.1.198", -1, true}, {"0.2.0", "0.1.999", 1, true}, {"v1.0", "1.0.0", 0, true}, {"dev", "0.1.0", 0, false}, {"0.1.01", "0.1.1", 0, false}, {"", "0.1.0", 0, false}} {
		got, ok := CompareVersions(c.a, c.b)
		if got != c.want || ok != c.ok {
			t.Errorf("CompareVersions(%q, %q) = %d %v", c.a, c.b, got, ok)
		}
	}
	if got := CanonicalKeys([]string{"b", "a", "b"}); strings.Join(got, ",") != "a,b" {
		t.Fatalf("CanonicalKeys = %v", got)
	}
}
