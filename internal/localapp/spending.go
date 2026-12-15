package localapp

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The student's spending limits and spending are shown in yuan and kept as
// whole fen (0.01 yuan). Model prices are in US dollars (internal/answer) and
// are converted at a fixed fenPerDollar. DeepSeek bills Chinese accounts in
// yuan at about that rate and the prices are peak estimates, so the amounts
// are approximate and err on the high side.
const (
	fenPerDollar = 720
	// defaultQuestionSpendLimitFen applies until the student sets the limit:
	// 0.5 yuan for one question. On the hosted service in the three weeks to
	// 2026-12-15, 2 of 56 levels that called the model cost more than that,
	// one of which passed in the end, and a level that passed cost 0.06
	// yuan at the median.
	defaultQuestionSpendLimitFen = 50
	// maxSpendLimitFen bounds what the settings accept: 10000 yuan.
	maxSpendLimitFen = 1_000_000
)

func validSpendLimit(fen int64) bool { return fen >= 0 && fen <= maxSpendLimitFen }

// fenToMicroUSD rounds down: a limit never comes out higher than set.
func fenToMicroUSD(fen int64) int64 { return fen * 1_000_000 / fenPerDollar }

// microUSDToFen rounds up: spending never shows lower than estimated.
func microUSDToFen(micro int64) int64 {
	if micro <= 0 {
		return 0
	}
	return (micro*fenPerDollar + 999_999) / 1_000_000
}

// microUSDToLi converts to li (0.001 yuan), rounding up, for the amounts of
// single calls, most of which cost less than a fen.
func microUSDToLi(micro int64) int64 {
	if micro <= 0 {
		return 0
	}
	return (micro*fenPerDollar*10 + 999_999) / 1_000_000
}

type spendingView struct {
	// QuestionLimitFen and MonthLimitFen are the limits; zero is no limit.
	QuestionLimitFen int64 `json:"question_limit_fen"`
	MonthLimitFen    int64 `json:"month_limit_fen"`
	// MonthSpentFen is the model's estimated cost this month so far, calls
	// under way included; absent when it cannot be read.
	MonthSpentFen *int64 `json:"month_spent_fen,omitempty"`
}

func (a *App) applySpendLimits(s settings) {
	a.runtime.SetSpendLimits(fenToMicroUSD(s.QuestionSpendLimitFen), fenToMicroUSD(s.MonthSpendLimitFen))
}

func (a *App) spending(s settings) spendingView {
	view := spendingView{QuestionLimitFen: s.QuestionSpendLimitFen, MonthLimitFen: s.MonthSpendLimitFen}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if summary, err := a.runtime.Spending(ctx); err == nil {
		fen := microUSDToFen(summary.Spent)
		view.MonthSpentFen = &fen
	}
	return view
}

// questionSpendingView is one question in the student's spending log.
type questionSpendingView struct {
	// Question identifies it; empty for the calls recorded without one.
	Question string `json:"question"`
	// Kind is level or exercise (an exam paper), or empty.
	Kind       string `json:"kind,omitempty"`
	Course     string `json:"course,omitempty"`
	HomeworkID int64  `json:"homework_id,omitempty"`
	ExerciseID int64  `json:"exercise_id,omitempty"`
	// Homework, Position and Title name it, when the client recorded them.
	Homework string `json:"homework,omitempty"`
	Position int    `json:"position,omitempty"`
	Title    string `json:"title,omitempty"`
	// CostLi is what its calls cost, in li (0.001 yuan): the sum of theirs.
	CostLi int64      `json:"cost_li"`
	Calls  []callView `json:"calls"`
	// Passed says that a run of it that called the model passed. Capped says
	// that it has not and has cost the question limit in force: it gets no
	// more calls until the limit is raised.
	Passed bool `json:"passed,omitempty"`
	Capped bool `json:"capped,omitempty"`
}

type callView struct {
	At                time.Time `json:"at"`
	Model             string    `json:"model"`
	InputTokens       int64     `json:"input_tokens"`
	CachedInputTokens int64     `json:"cached_input_tokens,omitempty"`
	OutputTokens      int64     `json:"output_tokens"`
	// CostLi is what the call cost in li; when Known is false the service did
	// not say, and it counts what the call could have cost.
	CostLi        int64 `json:"cost_li"`
	Known         bool  `json:"known"`
	LatencyMillis int64 `json:"latency_ms"`
}

type questionSpendingList struct {
	Questions []questionSpendingView `json:"questions"`
}

const (
	defaultSpendingQuestions = 100
	maxSpendingQuestions     = 500
)

// handleQuestionSpending lists the model's calls by question, the questions
// last worked on first (?limit= of them, at most 500).
func (a *App) handleQuestionSpending(w http.ResponseWriter, r *http.Request) {
	limit := defaultSpendingQuestions
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxSpendingQuestions {
			writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "条数无效")
			return
		}
		limit = n
	}
	a.mu.Lock()
	questionLimit := fenToMicroUSD(a.settings.QuestionSpendLimitFen)
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	rows, err := a.runtime.SpendByQuestion(ctx, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "SPENDING_UNAVAILABLE", "暂时读不到花费记录")
		return
	}
	out := questionSpendingList{Questions: make([]questionSpendingView, 0, len(rows))}
	for _, q := range rows {
		view := questionSpendingView{Question: q.Question, Course: q.Course, HomeworkID: q.HomeworkID, ExerciseID: q.ExerciseID,
			Homework: q.Homework, Position: q.Position, Title: q.Title, Calls: make([]callView, 0, len(q.Calls)),
			Passed: q.Passed, Capped: !q.Passed && q.Question != "" && questionLimit > 0 && q.CostMicroUSD >= questionLimit}
		switch {
		case strings.HasPrefix(q.Question, "level:"):
			view.Kind = "level"
		case strings.HasPrefix(q.Question, "exercise:"):
			view.Kind = "exercise"
		}
		// The question's cost adds up its calls as shown, each rounded up.
		for _, c := range q.Calls {
			li := microUSDToLi(c.CostMicroUSD)
			view.CostLi += li
			view.Calls = append(view.Calls, callView{At: c.At, Model: c.Model, InputTokens: c.InputTokens, CachedInputTokens: c.CachedInputTokens, OutputTokens: c.OutputTokens,
				CostLi: li, Known: c.Known, LatencyMillis: c.LatencyMillis})
		}
		out.Questions = append(out.Questions, view)
	}
	writeJSON(w, http.StatusOK, out)
}
