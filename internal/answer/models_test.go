package answer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// A model the student chose is what every call asks for. One that is not
// DeepSeek's gets the OpenAI-compatible request, without DeepSeek's thinking
// options and with the answer's own output window, priced as configured;
// without a price it cannot be used. DeepSeek's own models keep their
// options.
func TestAChosenModelGetsTheRequestItsServiceTakes(t *testing.T) {
	var body map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body = nil
		if r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "unexpected", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, responseFor(`{"kind":"programming","language":"cpp","files":[{"path":"src/main.cpp","content":"int main(){return 0;}\n"}]}`, "stop"))
	}))
	defer server.Close()
	base := server.URL + "/v1"
	if _, err := NewDeepSeek(Config{APIKey: "test-secret", BaseURL: base, Model: "qwen3-coder"}); err == nil {
		t.Fatal("a model without a price was accepted")
	}
	price := Pricing{InputMicroUSDPerMillion: 1_388_889, CacheHitMicroUSDPerMillion: 1_388_889, OutputMicroUSDPerMillion: 4_166_667, Version: "student-1000-3000-fen"}
	prices := DefaultPrices()
	prices["qwen3-coder"] = price
	p, err := NewDeepSeek(Config{APIKey: "test-secret", BaseURL: base, Model: "qwen3-coder", Prices: prices, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	// The repair profile asks DeepSeek to think, with a window to match.
	req := Request{Problem: testSnapshot(), Profile: RepairProfile()}
	estimate, err := p.Estimate(req)
	if err != nil || estimate.Model != "qwen3-coder" || estimate.PriceVersion != price.Version || estimate.OutputTokens != MaxOutputTokens {
		t.Fatalf("estimate %+v %v", estimate, err)
	}
	result, err := p.Generate(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	var model string
	var maxTokens int
	_ = json.Unmarshal(body["model"], &model)
	_ = json.Unmarshal(body["max_tokens"], &maxTokens)
	if model != "qwen3-coder" || maxTokens != MaxOutputTokens || body["thinking"] != nil || body["reasoning_effort"] != nil || !strings.Contains(string(body["response_format"]), "json_object") {
		t.Fatalf("request %s", fmt.Sprint(body))
	}
	if !result.CostKnown || result.CostMicroUSD == 0 {
		t.Fatalf("cost %+v", result)
	}
	if e, err := p.EstimateObjective(ObjectiveRequest{Problem: objectiveFixture(), Profile: DefaultProfile()}); err != nil || e.Model != "qwen3-coder" {
		t.Fatalf("objective estimate %+v %v", e, err)
	}
	if e, err := p.EstimateExercise(ExerciseRequest{Problem: exerciseFixture(), Profile: DefaultProfile()}); err != nil || e.Model != "qwen3-coder" {
		t.Fatalf("exercise estimate %+v %v", e, err)
	}

	// DeepSeek's own model, chosen for every call, keeps DeepSeek's options.
	pro, err := NewDeepSeek(Config{APIKey: "test-secret", BaseURL: base, Model: "deepseek-v4-pro", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pro.Generate(context.Background(), Request{Problem: testSnapshot(), Profile: RepairProfile()}); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(body["model"], &model)
	_ = json.Unmarshal(body["max_tokens"], &maxTokens)
	if model != "deepseek-v4-pro" || maxTokens != MaxThinkingOutputTokens || !strings.Contains(string(body["thinking"]), "enabled") {
		t.Fatalf("deepseek request %s", fmt.Sprint(body))
	}
	if !DeepSeekModel("deepseek-flash") || DeepSeekModel("qwen3-coder") {
		t.Fatal("DeepSeek's models")
	}
	if got := DeepSeekModels(); !slices.Equal(got, []string{"deepseek-flash", "deepseek-v4-pro"}) {
		t.Fatalf("DeepSeekModels() = %v", got)
	}
}

// The model list is read from GET models under the address given, in either
// listing services use, without duplicates and sorted; a refusal says its
// status and nothing the service wrote.
func TestTheModelListIsReadFromTheService(t *testing.T) {
	status, listing := http.StatusOK, `{"object":"list","data":[{"id":"qwen3-coder"},{"id":"Gpt-4o-mini"},{"id":"models/gemini-pro"},{"id":"qwen3-coder"},{"id":" "}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer sk-list-0123" {
			http.Error(w, "unexpected", http.StatusTeapot)
			return
		}
		w.WriteHeader(status)
		fmt.Fprint(w, listing)
	}))
	defer server.Close()
	ctx := context.Background()
	cfg := Config{APIKey: "sk-list-0123", BaseURL: server.URL + "/v1/"}
	models, err := ListModels(ctx, cfg)
	if err != nil || strings.Join(models, ",") != "gemini-pro,Gpt-4o-mini,qwen3-coder" {
		t.Fatalf("models %v %v", models, err)
	}
	listing = `{"models":[{"name":"qwen2.5-coder:7b"},{"name":"llama3:8b","id":""}]}`
	if models, err := ListModels(ctx, cfg); err != nil || strings.Join(models, ",") != "llama3:8b,qwen2.5-coder:7b" {
		t.Fatalf("local listing %v %v", models, err)
	}
	listing = `{"data":[]}`
	if models, err := ListModels(ctx, cfg); err != nil || models == nil || len(models) != 0 {
		t.Fatalf("empty listing %v %v", models, err)
	}
	for _, tc := range []struct {
		status  int
		listing string
		kind    string
	}{
		{http.StatusUnauthorized, `{"error":{"message":"bad key sk-list-0123"}}`, "upstream_error"},
		{http.StatusOK, `<html>`, "invalid_provider_response"},
		{http.StatusOK, `{"object":"list"}`, "invalid_provider_response"},
	} {
		status, listing = tc.status, tc.listing
		_, err := ListModels(ctx, cfg)
		var providerErr *Error
		if !errors.As(err, &providerErr) || providerErr.Kind != tc.kind || providerErr.HTTPStatus != tc.status || strings.Contains(err.Error(), "sk-list") {
			t.Fatalf("%d %s: %v", tc.status, tc.listing, err)
		}
	}
	if _, err := ListModels(ctx, Config{BaseURL: server.URL}); err == nil {
		t.Fatal("listed without a key")
	}
}
