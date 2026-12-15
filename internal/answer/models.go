package answer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// listModelsTimeout bounds the whole listing, the way Image Studio's model
// probe does.
const listModelsTimeout = 20 * time.Second

const maxModelListBytes = 4 << 20

// ListModels reads the models the service offers (GET models, under BaseURL as
// given), as OpenAI-compatible services list them (data[].id) or as some local
// services do (models[].name), without duplicates and sorted. It sends only the
// key; errors never include the service's response, the key or the address.
func ListModels(ctx context.Context, cfg Config) ([]string, error) {
	key := strings.TrimSpace(cfg.APIKey)
	if key == "" {
		return nil, &Error{Kind: "api_key_required"}
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = defaultBaseURL
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{}
	}
	timeout := listModelsTimeout
	if cfg.Timeout > 0 && cfg.Timeout < timeout {
		timeout = cfg.Timeout
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return nil, &Error{Kind: "request_build_failed"}
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, providerNetworkError(callCtx, err, false)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &Error{Kind: "upstream_error", HTTPStatus: resp.StatusCode, Retryable: resp.StatusCode == 429 || resp.StatusCode >= 500}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxModelListBytes+1))
	if err != nil {
		return nil, &Error{Kind: "response_read_failed", HTTPStatus: resp.StatusCode}
	}
	var listing struct {
		Data *[]struct {
			ID string `json:"id"`
		} `json:"data"`
		Models *[]struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"models"`
	}
	if len(body) > maxModelListBytes || json.Unmarshal(body, &listing) != nil || (listing.Data == nil && listing.Models == nil) {
		return nil, &Error{Kind: "invalid_provider_response", HTTPStatus: resp.StatusCode}
	}
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		id = strings.TrimPrefix(strings.TrimSpace(id), "models/")
		if id == "" || len(id) > 200 || seen[id] || strings.ContainsAny(id, "\r\n\t\x00") {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	if listing.Data != nil {
		for _, m := range *listing.Data {
			add(m.ID)
		}
	}
	if listing.Models != nil {
		for _, m := range *listing.Models {
			if m.ID != "" {
				add(m.ID)
			} else {
				add(m.Name)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i]), strings.ToLower(out[j])
		if a != b {
			return a < b
		}
		return out[i] < out[j]
	})
	if out == nil {
		out = []string{}
	}
	return out, nil
}
