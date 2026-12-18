package taskservice

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"educoder-cli/internal/educoder"
	"educoder-cli/internal/solver"

	"github.com/coder/websocket"
)

// bankHitHomework serves a two-level single-file programming assignment whose
// levels share one runtime, and records every upstream request in order. The
// first run generates and formally verifies both candidates, so a second run
// over the same question bank is the production "bank hit, self-test skipped"
// shape measured in docs/performance-capacity-plan.md.
type bankHitHomework struct {
	t      *testing.T
	levels int

	mu       sync.Mutex
	source   map[int]string
	passed   map[int]bool
	sequence []string
	server   *httptest.Server
	// belowFull levels are marked passed after evaluation but scored 7/10.
	belowFull map[int]bool
	// zeroPoint levels are worth no points.
	zeroPoint map[int]bool
	// refuseBuild counts, per level, the formal evaluations the platform
	// refuses to start (game_build status -2) before it accepts one.
	refuseBuild map[int]int
	// skippable levels let the homework go on after a confirmed failure
	// (skip_level and shixun.task_pass).
	skippable bool
}

func newBankHitHomework(t *testing.T, levels int) *bankHitHomework {
	h := &bankHitHomework{t: t, levels: levels, source: map[int]string{}, passed: map[int]bool{}}
	for p := 1; p <= levels; p++ {
		h.source[p] = "// starter"
	}
	h.server = httptest.NewServer(http.HandlerFunc(h.handle))
	t.Cleanup(h.server.Close)
	return h
}

// record appends one upstream call in arrival order. Requests of one homework
// are serial except for the preflight, so the order is the execution order.
func (h *bankHitHomework) record(label string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sequence = append(h.sequence, label)
}

func (h *bankHitHomework) take() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := append([]string(nil), h.sequence...)
	h.sequence = nil
	return out
}

func (h *bankHitHomework) reset() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sequence = nil
	for p := 1; p <= h.levels; p++ {
		h.passed[p] = false
	}
}

func bankHitTask(position int, skippable bool) string {
	skip, taskPass := "", ""
	if skippable {
		skip, taskPass = `"skip_level":true,`, `,"task_pass":true`
	}
	return fmt.Sprintf(`{%s"st":0,"homework_common_id":44,"game":{"identifier":"G%d","id":%d,"myshixun_id":8,"status":0},"myshixun":{"id":8,"identifier":"RUNTIME"},"shixun":{"identifier":"SHIXUN","name":"experiment","challenges_count":%d%s},"user":{"user_id":5},"challenge":{"id":%d,"st":0,"with_code_file":true,"position":%d,"subject":%q,"task_pass":"print ok","path":"main.cpp"},"code_editor":{"shixun_environment_id":12,"name":"C/C++"},"shixun_environments":[{"shixun_environment_id":12,"tab_type":1}],"test_sets":[{"is_public":true,"input":"1","output":"ok"}]}`,
		skip, position, 300+position, 9, taskPass, preflightChallengeID(position), position, preflightTitle(position))
}

func (h *bankHitHomework) handle(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path == "/runtime/log" {
		h.record("WS   /log (self-test stream)")
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			h.t.Error(err)
			return
		}
		defer conn.CloseNow()
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		for _, frame := range []string{"ok\n", "ProcessFinished"} {
			_ = conn.Write(ctx, websocket.MessageText, []byte(base64.StdEncoding.EncodeToString([]byte(frame))))
		}
		_, _, _ = conn.Read(ctx)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	position := 0
	if rest, ok := strings.CutPrefix(path, "/api/tasks/G"); ok {
		position, _ = strconv.Atoi(strings.SplitN(rest, "/", 2)[0][:1])
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case path == "/api/courses/C/homework_commons.json":
		h.sequence = append(h.sequence, "GET  homework_commons (assignment list)")
		fmt.Fprintf(w, `{"homeworks":[{"homework_id":44,"name":"hw","is_shixun":true,"shixun_identifier":"SHIXUN","challenge_count":%d}]}`, h.levels)
	case path == "/api/shixun_homeworks/44/header_info.json":
		h.sequence = append(h.sequence, "GET  header_info (runtime binding)")
		rows := make([]string, 0, h.levels)
		for p := 1; p <= h.levels; p++ {
			rows = append(rows, fmt.Sprintf(`{"id":%d,"name":%q}`, preflightChallengeID(p), preflightTitle(p)))
		}
		fmt.Fprintf(w, `{"data":{"homework_id":44,"work_id":5,"myshixun_identifier":"RUNTIME","shixun_identifier":"SHIXUN","challenges":[%s]}}`, strings.Join(rows, ","))
	case path == "/api/homework_commons/44/shixun_challenge_data.json":
		h.sequence = append(h.sequence, "GET  shixun_challenge_data (assignment progress)")
		rows := make([]string, 0, h.levels)
		for p := 1; p <= h.levels; p++ {
			score, maximum, passedStatus := "0", "10", 0
			if h.passed[p] {
				score, passedStatus = "10", 2
				if h.belowFull[p] {
					score = "7"
				}
			}
			if h.zeroPoint[p] {
				score, maximum = "0.00", "0.0"
			}
			rows = append(rows, fmt.Sprintf(`{"challenge_id":%d,"challenge_name":%q,"status":"required","challenge_score":%q,"game_score":%q,"passed_status":%d}`, preflightChallengeID(p), preflightTitle(p), maximum, score, passedStatus))
		}
		fmt.Fprintf(w, `{"data":{"challenge_settings":[%s]}}`, strings.Join(rows, ","))
	case path == "/api/myshixuns/RUNTIME/challenges.json":
		h.sequence = append(h.sequence, "GET  myshixun challenges (runtime roster)")
		rows := make([]string, 0, h.levels)
		for p := 1; p <= h.levels; p++ {
			rows = append(rows, fmt.Sprintf(`{"identifier":"G%d","position":%d,"name":%q,"status":2}`, p, p, preflightTitle(p)))
		}
		fmt.Fprintf(w, `[%s]`, strings.Join(rows, ","))
	case strings.HasSuffix(path, "/rep_content.json"):
		h.sequence = append(h.sequence, fmt.Sprintf("GET  L%d rep_content (editor file)", position))
		json.NewEncoder(w).Encode(map[string]any{"filename": "main.cpp", "language": "cpp", "content": map[string]any{"content": base64.StdEncoding.EncodeToString([]byte(h.source[position]))}})
	case path == "/api/myshixuns/RUNTIME/update_file.json":
		var body struct {
			Content  string `json:"content"`
			Evaluate int    `json:"evaluate"`
			Path     string `json:"path"`
			GameID   int64  `json:"game_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		// The save names its level by game id (300 + position): a level put
		// off for later is saved after the ones behind it.
		target := int(body.GameID - 300)
		if target < 1 || target > h.levels {
			h.t.Errorf("save names unknown game %d", body.GameID)
			http.Error(w, "unknown game", http.StatusBadRequest)
			return
		}
		h.source[target] = body.Content
		h.sequence = append(h.sequence, fmt.Sprintf("POST L%d update_file evaluate=%d (save)", target, body.Evaluate))
		json.NewEncoder(w).Encode(map[string]any{"content": map[string]any{"commitID": "commit", "size": len(body.Content)}, "sec_key": "fixture-only", "resubmit": ""})
	case strings.HasSuffix(path, "/log_output"):
		h.sequence = append(h.sequence, fmt.Sprintf("POST L%d log_output (self-test address)", position))
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"wss_url": "ws" + strings.TrimPrefix(h.server.URL, "http") + "/runtime"}})
	case strings.HasSuffix(path, "/game_build.json"):
		if h.refuseBuild[position] > 0 {
			h.refuseBuild[position]--
			h.sequence = append(h.sequence, fmt.Sprintf("POST L%d game_build (refused)", position))
			fmt.Fprint(w, `{"status":-2}`)
			return
		}
		h.sequence = append(h.sequence, fmt.Sprintf("POST L%d game_build (start evaluation)", position))
		fmt.Fprint(w, `{"status":1,"port":1}`)
	case strings.HasSuffix(path, "/game_status.json"):
		h.sequence = append(h.sequence, fmt.Sprintf("GET  L%d game_status (evaluation verdict)", position))
		h.passed[position] = true
		fmt.Fprint(w, `{"status":2,"test_sets_count":1,"sets_error_count":0,"test_sets":[{"is_public":true,"input":"1","output":"ok","result":true,"compile_success":1}]}`)
	case strings.HasPrefix(path, "/api/tasks/G") && strings.HasSuffix(path, ".json"):
		h.sequence = append(h.sequence, fmt.Sprintf("GET  L%d task (task details)", position))
		fmt.Fprint(w, bankHitTask(position, h.skippable))
	default:
		h.t.Errorf("unexpected bank-hit route %s", path)
		http.NotFound(w, r)
	}
}

// TestBankHitLevelUpstreamSequence documents, in order, every upstream request
// a bank-hit programming level makes, and the requests that sit between two
// levels. It is the request-count half of the per-level timing measurement in
// docs/performance-capacity-plan.md; the budget keeps a later change from
// silently adding round trips to the hot path.
func TestBankHitLevelUpstreamSequence(t *testing.T) {
	h := newBankHitHomework(t, 2)
	store := bank(t)
	provider := &fakeProvider{}
	svc := New(store, provider, Config{BudgetMicroUSD: 1000})
	request := Request{Owner: "o", Course: "C", HomeworkID: 44, Mode: solver.ModeSubmit}
	first, err := svc.RunHomework(context.Background(), educoder.New(h.server.URL), request, nil)
	primed := h.take()
	if err != nil || first.Status != "passed" || first.CompletedLevels != 2 {
		t.Fatalf("priming run=%+v err=%v\n%s", first, err, strings.Join(primed, "\n"))
	}
	t.Logf("model-generated run (%d requests):\n  %s", len(primed), strings.Join(primed, "\n  "))
	// The scores drop back to zero, as if the levels were never submitted. The
	// bank now holds a formally verified candidate for each level's exact
	// revision and contract, so the second run is a bank hit on both.
	h.reset()
	provider.generate = func(context.Context) error { return fmt.Errorf("bank hit must not call the model") }
	second, err := svc.RunHomework(context.Background(), educoder.New(h.server.URL), Request{Owner: "o", Course: "C", HomeworkID: 44, Mode: solver.ModeSubmit, IdempotencyKey: "second"}, nil)
	sequence := h.take()
	if err != nil || second.Status != "passed" || second.CompletedLevels != 2 || second.ModelCalls != 0 {
		t.Fatalf("bank-hit run=%+v err=%v\n%s", second, err, strings.Join(sequence, "\n"))
	}
	t.Logf("bank-hit run (%d requests):\n  %s", len(sequence), strings.Join(sequence, "\n  "))
	for _, unwanted := range []string{"log_output", "self-test"} {
		for _, line := range sequence {
			if strings.Contains(line, unwanted) {
				t.Fatalf("verified candidate ran a public self-test: %q", line)
			}
		}
	}
	// Per-level budget measured at v0.1.152: one preflight task read plus the
	// 10 execution requests of a verified candidate — 4 task detail reads
	// (admission, the locked load, submit... ), 4 editor file reads (the locked
	// load, the first-write guard, the save read-back, the post-evaluation
	// read-back), one save, one game_build and one game_status. The solver no
	// longer loads before taking its runtime lock: the task service passes the
	// run instance it already read as the lock key. The homework also reads the
	// assignment progress five times (roster, preflight, after each level, and
	// the final reconciliation) and its assignment list once (two pages).
	perLevel := map[string]int{}
	for _, line := range sequence {
		if position := strings.Index(line, " L"); position >= 0 {
			perLevel[line[position+1:position+3]]++
		}
	}
	for level, count := range perLevel {
		if count > 11 {
			t.Errorf("%s used %d level-scoped requests, budget 11:\n  %s", level, count, strings.Join(sequence, "\n  "))
		}
	}
	if len(sequence) > 31 {
		t.Errorf("bank-hit homework used %d upstream requests, budget 31:\n  %s", len(sequence), strings.Join(sequence, "\n  "))
	}
}

// A code level Educoder marks passed but scores below full no longer stops the
// homework: the later levels are still done (2026-11-30, 编程题实训-排序).
func TestRunHomeworkContinuesPastLevelPassedBelowFullScore(t *testing.T) {
	h := newBankHitHomework(t, 2)
	h.belowFull = map[int]bool{1: true}
	svc := New(bank(t), &fakeProvider{}, Config{BudgetMicroUSD: 1000})
	r, err := svc.RunHomework(context.Background(), educoder.New(h.server.URL), Request{Owner: "o", Course: "C", HomeworkID: 44, Mode: solver.ModeSubmit}, nil)
	sequence := h.take()
	if err != nil || r.Status != "score_withheld" || r.ReasonCode != "score_withheld" || r.CompletedLevels != 1 || r.FailedLevels != 1 {
		t.Fatalf("batch=%+v err=%v\n%s", r, err, strings.Join(sequence, "\n"))
	}
	if r.Levels[0].Status != "score_withheld" || r.Levels[0].Score != "7" || r.Levels[0].MaxScore != "10" || r.Levels[1].Status != "passed" {
		t.Fatalf("levels=%+v", r.Levels)
	}
	evaluated := false
	for _, line := range sequence {
		evaluated = evaluated || strings.Contains(line, "L2 game_build")
	}
	if !evaluated {
		t.Fatalf("level 2 was not attempted:\n%s", strings.Join(sequence, "\n"))
	}
}

// A level worth no points is done once it passes: the homework completes and
// the next run skips it (2026-11-30, 编程题实训-排序 levels 2, 4 and 6).
func TestRunHomeworkCompletesZeroPointLevel(t *testing.T) {
	h := newBankHitHomework(t, 2)
	h.zeroPoint = map[int]bool{1: true}
	svc := New(bank(t), &fakeProvider{}, Config{BudgetMicroUSD: 1000})
	request := Request{Owner: "o", Course: "C", HomeworkID: 44, Mode: solver.ModeSubmit}
	r, err := svc.RunHomework(context.Background(), educoder.New(h.server.URL), request, nil)
	if err != nil || r.Status != "passed" || r.CompletedLevels != 2 || r.FailedLevels != 0 || r.Levels[0].Status != "passed" || r.Levels[0].MaxScore != "0.0" {
		t.Fatalf("batch=%+v err=%v", r, err)
	}
	h.take()
	request.IdempotencyKey = "again"
	again, err := svc.RunHomework(context.Background(), educoder.New(h.server.URL), request, nil)
	for _, line := range h.take() {
		if strings.Contains(line, "game_build") {
			t.Fatalf("a passed zero-point level was evaluated again: %q", line)
		}
	}
	if err != nil || again.Status != "passed" || again.SkippedLevels != 2 {
		t.Fatalf("second run=%+v err=%v", again, err)
	}
}

// A level the platform refused to evaluate is put off while the others run and
// done again at the end of the homework. The retry is a run of its own: under
// the first attempt's key the solver hands back the refusal it is retrying.
func TestRunHomeworkRetriesADeferredLevel(t *testing.T) {
	h := newBankHitHomework(t, 2)
	h.skippable = true
	h.refuseBuild = map[int]int{1: 1}
	svc := New(bank(t), &fakeProvider{}, Config{BudgetMicroUSD: 1000})
	r, err := svc.RunHomework(context.Background(), educoder.New(h.server.URL), Request{Owner: "o", Course: "C", HomeworkID: 44, Mode: solver.ModeSubmit, IdempotencyKey: "job"}, nil)
	sequence := h.take()
	if err != nil || r.Status != "passed" || r.ReasonCode != "" || r.CompletedLevels != 2 || r.FailedLevels != 0 {
		t.Fatalf("batch=%+v err=%v\n%s", r, err, strings.Join(sequence, "\n"))
	}
	var builds []string
	for _, line := range sequence {
		if strings.Contains(line, "game_build") {
			builds = append(builds, line)
		}
	}
	want := []string{"POST L1 game_build (refused)", "POST L2 game_build (start evaluation)", "POST L1 game_build (start evaluation)"}
	if !slices.Equal(builds, want) {
		t.Fatalf("builds=%q, want %q\n%s", builds, want, strings.Join(sequence, "\n"))
	}
	if r.Levels[0].Status != "passed" || r.Levels[1].Status != "passed" {
		t.Fatalf("levels=%+v", r.Levels)
	}
}

// A job that resumes reads each level's run back by its key, without the error
// the first pass saw. A refused evaluation is still put off and retried, and
// the retry that already ran is not run a third time.
func TestResumedHomeworkStillRetriesARefusedLevel(t *testing.T) {
	h := newBankHitHomework(t, 2)
	h.skippable = true
	h.refuseBuild = map[int]int{1: 2}
	svc := New(bank(t), &fakeProvider{}, Config{BudgetMicroUSD: 1000})
	request := Request{Owner: "o", Course: "C", HomeworkID: 44, Mode: solver.ModeSubmit, IdempotencyKey: "job"}
	first, err := svc.RunHomework(context.Background(), educoder.New(h.server.URL), request, nil)
	sequence := h.take()
	if err != nil || first.Status != "resource_unavailable" || first.ReasonCode != "resource_unavailable" || first.CompletedLevels != 1 || first.FailedLevels != 1 {
		t.Fatalf("first=%+v err=%v\n%s", first, err, strings.Join(sequence, "\n"))
	}
	// The same job again: both stored runs of level 1 are handed back, so it
	// sends no build and still ends on the platform's refusal.
	again, err := svc.RunHomework(context.Background(), educoder.New(h.server.URL), request, nil)
	sequence = h.take()
	for _, line := range sequence {
		if strings.Contains(line, "game_build") || strings.Contains(line, "update_file") {
			t.Fatalf("a resumed job wrote again: %q\n%s", line, strings.Join(sequence, "\n"))
		}
	}
	if err != nil || again.Status != "resource_unavailable" || again.ReasonCode != "resource_unavailable" || again.Levels[0].Status != "resource_unavailable" || again.Levels[1].Status != "skipped" {
		t.Fatalf("again=%+v err=%v\n%s", again, err, strings.Join(sequence, "\n"))
	}
}
