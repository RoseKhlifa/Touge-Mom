package answer

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Every model call kind, so each case is checked for all three.
func everyCall(d *DeepSeek) map[string]func(context.Context) error {
	return map[string]func(context.Context) error{
		"programming": func(ctx context.Context) error { _, e := d.Generate(ctx, Request{Problem: testSnapshot()}); return e },
		"objective": func(ctx context.Context) error {
			_, e := d.GenerateObjective(ctx, ObjectiveRequest{Problem: objectiveFixture()})
			return e
		},
		"exercise": func(ctx context.Context) error {
			_, e := d.GenerateExercise(ctx, ExerciseRequest{Problem: exerciseFixture()})
			return e
		},
	}
}

func billedUnknown(t *testing.T, err error) bool {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("not a provider error: %v", err)
	}
	return e.BilledUnknown
}

// A request the service received in full may have been charged even when no
// reply arrives: the service can be generating while the client gives up.
func TestCallSentThenUnansweredMayHaveCostMoney(t *testing.T) {
	received := make(chan struct{}, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		received <- struct{}{}
		<-r.Context().Done()
	}))
	defer server.Close()
	d, err := NewDeepSeek(Config{APIKey: "synthetic", BaseURL: server.URL, Timeout: 200 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	for name, call := range everyCall(d) {
		err := call(context.Background())
		<-received
		var e *Error
		if !errors.As(err, &e) || e.Kind != "timeout" || !e.BilledUnknown {
			t.Fatalf("%s: a sent, unanswered call must keep its reservation: %#v", name, err)
		}
	}
}

// A request that never reached the service cost nothing.
func TestCallThatNeverConnectedCostNothing(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close() // nothing listens there now
	d, err := NewDeepSeek(Config{APIKey: "synthetic", BaseURL: "http://" + address, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	for name, call := range everyCall(d) {
		if err := call(context.Background()); billedUnknown(t, err) {
			t.Fatalf("%s: a refused connection was treated as possibly charged: %v", name, err)
		}
	}
}

// A refusal costs nothing; a server failure that can follow generation may
// have cost money.
func TestRefusalsCostNothingButServerFailuresMayHave(t *testing.T) {
	for status, mayCost := range map[int]bool{400: false, 401: false, 402: false, 404: false, 429: false, 503: false, 500: true, 502: true, 504: true} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "refused", status)
		}))
		d, err := NewDeepSeek(Config{APIKey: "synthetic", BaseURL: server.URL})
		if err != nil {
			t.Fatal(err)
		}
		for name, call := range everyCall(d) {
			if err := call(context.Background()); billedUnknown(t, err) != mayCost {
				t.Fatalf("%s, HTTP %d: may have cost money = %v, want %v", name, status, !mayCost, mayCost)
			}
		}
		server.Close()
	}
}

// A successful reply is charged even when its content is unusable, and a
// result that says so is recorded whatever the error.
func TestAnsweredCallIsChargedWhateverItsContent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"x","model":"deepseek-flash","choices":[]}`))
	}))
	defer server.Close()
	d, err := NewDeepSeek(Config{APIKey: "synthetic", BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	result, err := d.Generate(context.Background(), Request{Problem: testSnapshot()})
	if err == nil || !result.Answered || !result.Charged(err) {
		t.Fatalf("an answered call must be recorded: result=%+v err=%v", result, err)
	}
	objective, err := d.GenerateObjective(context.Background(), ObjectiveRequest{Problem: objectiveFixture()})
	if err == nil || !objective.Answered || !objective.Charged(err) {
		t.Fatalf("an answered objective call must be recorded: result=%+v err=%v", objective, err)
	}
	exercise, err := d.GenerateExercise(context.Background(), ExerciseRequest{Problem: exerciseFixture()})
	if err == nil || !exercise.Answered || !exercise.Charged(err) {
		t.Fatalf("an answered exam call must be recorded: result=%+v err=%v", exercise, err)
	}
	if (Result{}).Charged(&Error{Kind: "upstream_error", HTTPStatus: 401}) || (Result{}).Charged(errors.New("not sent")) || (Result{}).Charged(context.Canceled) {
		t.Fatal("a call with no reply and no sign of reaching the service was treated as charged")
	}
	if !(Result{}).Charged(nil) || !(Result{}).Charged(&Error{Kind: "timeout", BilledUnknown: true}) {
		t.Fatal("a successful or possibly charged call was not recorded")
	}
	if strings.Contains(err.Error(), "synthetic") {
		t.Fatal("key leaked into an error")
	}
}
