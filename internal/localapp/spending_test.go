package localapp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"educoder-cli/internal/answer"
	"educoder-cli/internal/questionbank"
)

// The spending limits start at 0.5 yuan a question and no monthly limit, are
// saved with the settings, take effect at once and survive a restart; a file
// from before they existed, or with the limit for a whole job that versions
// before 0.1.219 kept, gets the defaults.
func TestSpendingLimitsAreSetInYuanAndApplyAtOnce(t *testing.T) {
	dir, secrets := t.TempDir(), NewMemorySecrets()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"upload_answers_off":true,"task_spend_limit_fen":3000}`), 0o600); err != nil {
		t.Fatal(err)
	}
	app := openTest(t, dir, secrets)
	first := settingsOf(t, call(t, app, http.MethodGet, "/api/local/settings", "", nil))
	if first.Spending.QuestionLimitFen != 50 || first.Spending.MonthLimitFen != 0 || first.Spending.MonthSpentFen == nil || *first.Spending.MonthSpentFen != 0 || first.UploadAnswers {
		t.Fatalf("defaults %+v", first)
	}
	summary, err := app.runtime.Spending(context.Background())
	if err != nil || summary.QuestionLimit != 69444 || summary.MonthLimit != 0 {
		t.Fatalf("limits in force %+v %v", summary, err)
	}

	saved := settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"question_spend_limit_fen":0,"month_spend_limit_fen":5000}`, nil))
	if saved.Spending.QuestionLimitFen != 0 || saved.Spending.MonthLimitFen != 5000 {
		t.Fatalf("saved %+v", saved.Spending)
	}
	if summary, _ := app.runtime.Spending(context.Background()); summary.QuestionLimit != 0 || summary.MonthLimit != 6944444 {
		t.Fatalf("new limits not in force %+v", summary)
	}
	for name, body := range map[string]string{
		"negative":  `{"question_spend_limit_fen":-1}`,
		"too high":  `{"month_spend_limit_fen":1000001}`,
		"fractions": `{"question_spend_limit_fen":1.5}`,
		"old field": `{"task_spend_limit_fen":100}`,
	} {
		if r := call(t, app, http.MethodPost, "/api/local/settings", body, nil); r.Status != http.StatusBadRequest {
			t.Errorf("%s: status=%d body=%s", name, r.Status, r.Body)
		}
	}
	if err := app.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, settingsFile))
	if err != nil || strings.Contains(string(raw), "task_spend_limit_fen") {
		t.Fatalf("the old limit was kept: %s %v", raw, err)
	}

	// No limit stays no limit after a restart.
	again := openTest(t, dir, secrets)
	restored := settingsOf(t, call(t, again, http.MethodGet, "/api/local/settings", "", nil))
	if restored.Spending.QuestionLimitFen != 0 || restored.Spending.MonthLimitFen != 5000 {
		t.Fatalf("restored %+v", restored.Spending)
	}
	if summary, _ := again.runtime.Spending(context.Background()); summary.QuestionLimit != 0 || summary.MonthLimit != 6944444 {
		t.Fatalf("restored limits not in force %+v", summary)
	}
}

func TestSpendingConvertsBetweenYuanAndDollars(t *testing.T) {
	for _, tc := range []struct{ fen, micro int64 }{{0, 0}, {720, 1_000_000}, {50, 69_444}, {1, 1388}} {
		if got := fenToMicroUSD(tc.fen); got != tc.micro {
			t.Errorf("%d fen = %d µUSD, want %d", tc.fen, got, tc.micro)
		}
	}
	// Spending rounds up to the next fen, and to the next li for a call.
	for _, tc := range []struct{ micro, fen, li int64 }{{0, 0, 0}, {-5, 0, 0}, {1, 1, 1}, {1_000_000, 720, 7200}, {69_444, 50, 500}, {69_445, 51, 501}, {1_806, 2, 14}} {
		if got := microUSDToFen(tc.micro); got != tc.fen {
			t.Errorf("%d µUSD = %d fen, want %d", tc.micro, got, tc.fen)
		}
		if got := microUSDToLi(tc.micro); got != tc.li {
			t.Errorf("%d µUSD = %d li, want %d", tc.micro, got, tc.li)
		}
	}
}

// The spending log lists the questions last worked on first, each with its
// name, what its calls cost and when each call was made, and whether it
// passed or has cost the question limit without passing.
func TestTheSpendingLogListsEachQuestionsCalls(t *testing.T) {
	dir := t.TempDir()
	app := openTest(t, dir, NewMemorySecrets())
	bank, err := questionbank.Open(filepath.Join(dir, "questionbank.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer bank.Close()
	ctx := context.Background()
	empty := call(t, app, http.MethodGet, "/api/local/spending/questions", "", nil)
	if empty.Status != http.StatusOK || string(empty.Data) != `{"questions":[]}` {
		t.Fatalf("empty log: %d %s", empty.Status, empty.Body)
	}
	level := questionbank.LevelQuestion("synthcourse", 44, "game1")
	paper := questionbank.ExerciseQuestion("synthcourse", 51)
	owner := strings.Repeat("a", 64)
	for _, run := range []struct{ id, status string }{{"run_level", "passed"}, {"exercise_paper", "failed"}, {"run_old", "failed"}} {
		if err := bank.PutRun(ctx, questionbank.RunRecord{ID: run.id, Owner: owner, Status: run.status, Data: json.RawMessage(`{}`)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := bank.LabelQuestion(ctx, questionbank.QuestionLabel{Question: level, Homework: "第三次实验", Position: 2, Title: "求最大公约数"}); err != nil {
		t.Fatal(err)
	}
	record := func(run, question string, cost, reserved int64, status string) {
		t.Helper()
		if err := bank.RecordUsage(ctx, questionbank.Usage{RunID: run, Question: question, Provider: "deepseek", Model: "deepseek-flash", PricingVersion: "v", InputTokens: 900, OutputTokens: 300, ReservedMicroUSD: reserved, CostMicroUSD: cost, Status: status, LatencyMillis: 1200}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	record("run_old", "", 100, 500, "settled")
	record("run_level", level, 1806, 9000, "settled")
	record("run_level", level, 0, 9000, "unknown")
	record("exercise_paper", paper, 70_000, 90_000, "settled")

	r := call(t, app, http.MethodGet, "/api/local/spending/questions", "", nil)
	var got questionSpendingList
	if r.Status != http.StatusOK || json.Unmarshal(r.Data, &got) != nil || len(got.Questions) != 3 {
		t.Fatalf("log: %d %s", r.Status, r.Body)
	}
	p, l, o := got.Questions[0], got.Questions[1], got.Questions[2]
	if p.Kind != "exercise" || p.ExerciseID != 51 || p.CostLi != 504 || !p.Capped || p.Passed || len(p.Calls) != 1 {
		t.Fatalf("paper %+v", p)
	}
	if l.Kind != "level" || l.Course != "synthcourse" || l.HomeworkID != 44 || l.Homework != "第三次实验" || l.Position != 2 || l.Title != "求最大公约数" || !l.Passed || l.Capped || len(l.Calls) != 2 {
		t.Fatalf("level %+v", l)
	}
	// A call of unknown cost counts what it could have cost.
	if first, second := l.Calls[0], l.Calls[1]; first.CostLi != 14 || !first.Known || second.CostLi != 65 || second.Known || l.CostLi != 79 || first.InputTokens != 900 || first.LatencyMillis != 1200 || !second.At.After(first.At) {
		t.Fatalf("level calls %+v", l.Calls)
	}
	if o.Question != "" || o.Kind != "" || o.Capped || len(o.Calls) != 1 {
		t.Fatalf("calls without a question %+v", o)
	}
	if r := call(t, app, http.MethodGet, "/api/local/spending/questions?limit=1", "", nil); r.Status != http.StatusOK || strings.Count(string(r.Data), `"question":`) != 1 {
		t.Fatalf("limit: %d %s", r.Status, r.Body)
	}
	for _, query := range []string{"?limit=0", "?limit=501", "?limit=x"} {
		if r := call(t, app, http.MethodGet, "/api/local/spending/questions"+query, "", nil); r.Status != http.StatusBadRequest {
			t.Errorf("%s: %d", query, r.Status)
		}
	}
}

// modelService is an OpenAI-compatible service under /v1 that lists models
// for one key.
func modelService(t *testing.T, key string, models ...string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	asked := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.URL.Path != "/v1/models" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, `{"error":{"message":"invalid key"}}`, http.StatusUnauthorized)
			return
		}
		list := make([]string, len(models))
		for i, m := range models {
			list[i] = `{"id":"` + m + `","object":"model"}`
		}
		fmt.Fprintf(w, `{"object":"list","data":[%s]}`, strings.Join(list, ","))
	}))
	t.Cleanup(server.Close)
	return server, asked
}

// The models of a service are fetched with the key typed for it, or the
// saved key when it is the saved service; the saved key never goes to
// another address.
func TestModelsAreFetchedFromTheServiceTheStudentNames(t *testing.T) {
	service, asked := modelService(t, "sk-relay-0123456789", "qwen3-coder", "deepseek-v4-pro", "Gpt-4o-mini")
	app := openTest(t, t.TempDir(), NewMemorySecrets())
	list := func(body string) (modelListView, response) {
		t.Helper()
		r := call(t, app, http.MethodPost, "/api/local/model-list", body, nil)
		var out modelListView
		_ = json.Unmarshal(r.Data, &out)
		return out, r
	}
	got, r := list(`{"base_url":"` + service.URL + `/","api_key":"sk-relay-0123456789"}`)
	if r.Status != http.StatusOK || got.BaseURL != service.URL+"/v1" || strings.Join(got.Models, ",") != "deepseek-v4-pro,Gpt-4o-mini,qwen3-coder" {
		t.Fatalf("models: %d %s", r.Status, r.Body)
	}
	if _, r := list(`{"base_url":"` + service.URL + `/v1/chat/completions","api_key":"sk-wrong-0123456789"}`); r.Status != http.StatusBadGateway || r.Error == nil || !strings.Contains(r.Error.Message, "API key") {
		t.Fatalf("wrong key: %d %s", r.Status, r.Body)
	}
	before := asked.Load()
	if _, r := list(`{"base_url":"` + service.URL + `/v1"}`); r.Status != http.StatusBadRequest || r.Error == nil || r.Error.Code != "API_KEY_REQUIRED" || asked.Load() != before {
		t.Fatalf("no key for an unsaved service: %d %s", r.Status, r.Body)
	}
	for name, body := range map[string]string{
		"plain http": `{"base_url":"http://api.example.com","api_key":"sk-relay-0123456789"}`,
		"short key":  `{"base_url":"https://api.example.com","api_key":"short"}`,
	} {
		if _, r := list(body); r.Status != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, r.Status, r.Body)
		}
	}
	// The saved service with the saved key.
	settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"api_key":"sk-relay-0123456789","model_base_url":"`+service.URL+`","model":"qwen3-coder"}`, nil))
	if got, r := list(`{"base_url":"` + service.URL + `/v1"}`); r.Status != http.StatusOK || len(got.Models) != 3 {
		t.Fatalf("saved key: %d %s", r.Status, r.Body)
	}
	if r := call(t, app, http.MethodGet, "/api/local/model-list", "", nil); r.Status != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %d", r.Status)
	}
}

// A service other than DeepSeek's is saved with its address, a model and the
// model's price; the test lists its models and says when the chosen one is
// not among them. DeepSeek's own models keep their prices and their test.
func TestAnotherServiceIsSavedWithItsModelAndPrice(t *testing.T) {
	service, _ := modelService(t, "sk-relay-0123456789", "qwen3-coder", "gpt-4o-mini")
	dir, secrets := t.TempDir(), NewMemorySecrets()
	app := openTest(t, dir, secrets)
	v := settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"api_key":"sk-relay-0123456789","model_base_url":"`+service.URL+`","model":"qwen3-coder"}`, nil))
	if v.Model.BaseURL != service.URL+"/v1" || v.Model.Model != "qwen3-coder" || !v.Model.Priced || v.Model.InputFen != 1000 || v.Model.OutputFen != 3000 {
		t.Fatalf("saved %+v", v.Model)
	}
	// The page asks for a price for any model but these.
	if !slices.Equal(v.Model.KnownModels, answer.DeepSeekModels()) {
		t.Fatalf("known models %v", v.Model.KnownModels)
	}
	test := func() modelTestResult {
		t.Helper()
		r := call(t, app, http.MethodPost, "/api/local/model-test", `{}`, nil)
		var out modelTestResult
		if r.Status != http.StatusOK || json.Unmarshal(r.Data, &out) != nil {
			t.Fatalf("test: %d %s", r.Status, r.Body)
		}
		return out
	}
	if got := test(); !got.OK || !got.Listed || got.Models != 2 || got.Missing {
		t.Fatalf("test %+v", got)
	}
	v = settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"model":"qwen-max","model_input_fen":240,"model_output_fen":960}`, nil))
	if v.Model.Model != "qwen-max" || v.Model.InputFen != 240 || v.Model.OutputFen != 960 {
		t.Fatalf("price %+v", v.Model)
	}
	if got := test(); !got.OK || !got.Missing {
		t.Fatalf("a model the service does not list: %+v", got)
	}
	for name, body := range map[string]string{
		"model with space": `{"model":"qwen max"}`,
		"negative price":   `{"model_input_fen":-1}`,
		"huge price":       `{"model_output_fen":1000001}`,
	} {
		if r := call(t, app, http.MethodPost, "/api/local/settings", body, nil); r.Status != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, r.Status, r.Body)
		}
	}
	// DeepSeek's own model has DeepSeek's price, not the student's.
	v = settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"model":"deepseek-v4-pro"}`, nil))
	if v.Model.Priced || v.Model.InputFen != 0 {
		t.Fatalf("deepseek model %+v", v.Model)
	}
	settingsOf(t, call(t, app, http.MethodPost, "/api/local/settings", `{"model":"qwen-max"}`, nil))
	if err := app.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	again := openTest(t, dir, secrets)
	if v := settingsOf(t, call(t, again, http.MethodGet, "/api/local/settings", "", nil)); v.Model.Model != "qwen-max" || v.Model.InputFen != 240 || v.Model.OutputFen != 960 || v.Model.BaseURL != service.URL+"/v1" {
		t.Fatalf("restored %+v", v.Model)
	}
}

func TestBaseURLsAreReadTheWayStudentsPasteThem(t *testing.T) {
	for in, want := range map[string]string{
		"":                               "",
		" https://api.deepseek.com/ ":    "https://api.deepseek.com",
		"https://api.siliconflow.cn":     "https://api.siliconflow.cn/v1",
		"https://api.siliconflow.cn/v1/": "https://api.siliconflow.cn/v1",
		"https://relay.example.com/v1/chat/completions": "https://relay.example.com/v1",
		"https://relay.example.com/V1/Models":           "https://relay.example.com/V1",
		"https://ark.cn-beijing.volces.com/api/v3":      "https://ark.cn-beijing.volces.com/api/v3",
		"http://localhost:11434":                        "http://localhost:11434/v1",
		"https://relay.example.com/chat/completions":    "https://relay.example.com/v1",
	} {
		if got := normalizeBaseURL(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	for name, ok := range map[string]bool{"deepseek-v4-pro": true, "Qwen/Qwen3-Coder-480B": true, "qwen2.5-coder:7b": true, "": true, "a b": false, "tab\tname": false, strings.Repeat("m", 201): false} {
		if validModelName(name) != ok {
			t.Errorf("model %q: valid=%v", name, !ok)
		}
	}
}
