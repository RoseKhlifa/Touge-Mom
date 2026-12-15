package localapp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"educoder-cli/internal/answer"
	"educoder-cli/internal/web"
)

// The student chooses the model service: DeepSeek's, the default, or any
// service that speaks the OpenAI-compatible chat API, at an address they fill
// in, with a model from the list the service gives (GET models) or one they
// type. DeepSeek's own choice of models needs no name; another model costs
// what the student says it does, per million tokens, or the defaults below,
// which err on the high side so that the limits stop early rather than late.
const (
	defaultModelInputFen  = 1000 // 10 yuan per million input tokens
	defaultModelOutputFen = 3000 // 30 yuan per million output tokens
	// maxModelPriceFen bounds a price: 10000 yuan per million tokens.
	maxModelPriceFen = 1_000_000
	maxModelName     = 200
)

func validModelPrice(fen int64) bool { return fen >= 0 && fen <= maxModelPriceFen }

// validModelName accepts what services name models: printable, without
// spaces, such as deepseek-v4-pro, Qwen/Qwen3-Coder or qwen2.5-coder:7b.
func validModelName(name string) bool {
	if len(name) > maxModelName {
		return false
	}
	for _, r := range name {
		if !unicode.IsPrint(r) || unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

// normalizeBaseURL reads a model service address the way students paste it:
// the chat or model-list endpoint is cut back to the address both hang off,
// and a bare host other than DeepSeek's gets /v1, where OpenAI-compatible
// services put them. Saving keeps the result, so the page shows the address
// the client uses.
func normalizeBaseURL(raw string) string {
	value := strings.TrimRight(strings.TrimSpace(raw), "/")
	for _, endpoint := range []string{"/chat/completions", "/models"} {
		if len(value) > len(endpoint) && strings.EqualFold(value[len(value)-len(endpoint):], endpoint) {
			value = strings.TrimRight(value[:len(value)-len(endpoint)], "/")
		}
	}
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || deepSeekHost(u.Hostname()) {
		return value
	}
	return value + "/v1"
}

func deepSeekHost(host string) bool { return strings.EqualFold(host, "api.deepseek.com") }

// modelPrice is what the chosen model costs in fen per million tokens:
// input, output.
func modelPrice(s settings) (int64, int64) {
	in, out := s.ModelInputFen, s.ModelOutputFen
	if in <= 0 {
		in = defaultModelInputFen
	}
	if out <= 0 {
		out = defaultModelOutputFen
	}
	return in, out
}

// fenPerMillionToMicroUSD rounds up: a price never comes out lower than set.
func fenPerMillionToMicroUSD(fen int64) int64 {
	return (fen*1_000_000 + fenPerDollar - 1) / fenPerDollar
}

// runtimeModel is the model service settings and a key choose.
func runtimeModel(key string, s settings) web.Model {
	m := web.Model{Key: key, BaseURL: s.ModelBaseURL, Name: s.Model}
	if m.Name != "" && !answer.DeepSeekModel(m.Name) {
		in, out := modelPrice(s)
		m.Price = answer.Pricing{InputMicroUSDPerMillion: fenPerMillionToMicroUSD(in), CacheHitMicroUSDPerMillion: fenPerMillionToMicroUSD(in),
			OutputMicroUSDPerMillion: fenPerMillionToMicroUSD(out), Version: "student-" + strconv.FormatInt(in, 10) + "-" + strconv.FormatInt(out, 10) + "-fen"}
	}
	return m
}

type modelView struct {
	Configured bool   `json:"configured"`
	KeyHint    string `json:"key_hint,omitempty"`
	BaseURL    string `json:"base_url,omitempty"`
	// Model is the chosen model; empty is DeepSeek's own choice.
	Model string `json:"model,omitempty"`
	// Priced says that the client prices the chosen model by InputFen and
	// OutputFen, fen per million tokens; DeepSeek's models it prices itself.
	Priced    bool  `json:"priced,omitempty"`
	InputFen  int64 `json:"input_fen,omitempty"`
	OutputFen int64 `json:"output_fen,omitempty"`
	// KnownModels are DeepSeek's models, which the client prices itself; any
	// other model needs a price.
	KnownModels []string `json:"known_models"`
}

func newModelView(key string, s settings) modelView {
	view := modelView{Configured: key != "", KeyHint: keyHint(key), BaseURL: s.ModelBaseURL, Model: s.Model, KnownModels: answer.DeepSeekModels()}
	if s.Model != "" && !answer.DeepSeekModel(s.Model) {
		view.Priced = true
		view.InputFen, view.OutputFen = modelPrice(s)
	}
	return view
}

type modelListRequest struct {
	BaseURL string `json:"base_url"`
	// APIKey is the key to ask with; empty takes the saved key, which only
	// goes to the saved address.
	APIKey string `json:"api_key"`
}

type modelListView struct {
	BaseURL string   `json:"base_url"`
	Models  []string `json:"models"`
}

// handleModelList fetches the models a service offers, for the student to
// choose from before saving it.
func (a *App) handleModelList(w http.ResponseWriter, r *http.Request) {
	var input modelListRequest
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "请求内容无效")
		return
	}
	base := normalizeBaseURL(input.BaseURL)
	if base != "" && !validBaseURL(base) {
		writeError(w, http.StatusBadRequest, "INVALID_BASE_URL", baseURLMessage)
		return
	}
	key := strings.TrimSpace(input.APIKey)
	if key != "" && !validAPIKey(key) {
		writeError(w, http.StatusBadRequest, "INVALID_API_KEY", apiKeyMessage)
		return
	}
	if key == "" {
		a.mu.Lock()
		if base == a.settings.ModelBaseURL {
			key = a.modelKey
		}
		a.mu.Unlock()
	}
	if key == "" {
		writeError(w, http.StatusBadRequest, "API_KEY_REQUIRED", "先填这个服务的 API key，再获取模型")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	models, err := answer.ListModels(ctx, answer.Config{APIKey: key, BaseURL: base})
	if err != nil {
		writeError(w, http.StatusBadGateway, "MODEL_LIST_FAILED", modelListMessage(err))
		return
	}
	writeJSON(w, http.StatusOK, modelListView{BaseURL: base, Models: models})
}

func modelListMessage(err error) string {
	var providerErr *answer.Error
	if errors.As(err, &providerErr) {
		switch status := providerErr.HTTPStatus; {
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			return "这个服务不认这个 API key：检查 key 是不是这个服务的、有没有复制完整"
		case status == http.StatusNotFound || status == http.StatusMethodNotAllowed:
			return "这个地址下面没有模型列表：检查接口地址，一般以 /v1 结尾"
		case status == http.StatusTooManyRequests:
			return "这个服务说请求太频繁，稍等一会儿再获取"
		case status >= 500:
			return "这个服务暂时出错了（HTTP " + strconv.Itoa(status) + "），稍后再试"
		case status != 0 && providerErr.Kind == "upstream_error":
			return "这个服务拒绝了请求（HTTP " + strconv.Itoa(status) + "）"
		case providerErr.Kind == "invalid_provider_response":
			return "这个地址返回的不是模型列表：检查接口地址，一般以 /v1 结尾"
		case providerErr.Kind == "timeout":
			return "这个服务太久没有回应，检查网络或地址后再试"
		}
	}
	return "连不上这个地址：检查网络和接口地址"
}

const (
	baseURLMessage = "接口地址无效：请填 https 地址（本机服务可用 http://127.0.0.1）"
	apiKeyMessage  = "API key 格式不对：应为 8 到 512 个字符，不能有空格"
)
