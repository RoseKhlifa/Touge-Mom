package cloudbank

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"educoder-cli/internal/questionbank"
)

// maxResponseBytes bounds a response body. A lookup returns at most a few
// answers, far below this.
const maxResponseBytes = 8 << 20

var (
	installPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)
	hashPattern    = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// NewInstallID returns a fresh random installation identifier.
func NewInstallID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

// ValidInstallID reports whether id has the form NewInstallID makes.
func ValidInstallID(id string) bool { return installPattern.MatchString(id) }

// ValidHash reports whether s is a lowercase hex SHA-256, the form of every
// fingerprint and question key.
func ValidHash(s string) bool { return hashPattern.MatchString(s) }

// Client calls the shared bank's API. It is safe for concurrent use and keeps
// its connections open between calls.
type Client struct {
	base    *url.URL
	version string
	install string
	http    *http.Client
	// retryWaits are the pauses before each retry of a failed call.
	retryWaits []time.Duration
}

// New returns a client for the API at baseURL (DefaultBaseURL in production).
// version is the running client's version and install its installation
// identifier. A nil httpClient uses one tuned for this API.
func New(baseURL, version, install string, httpClient *http.Client) (*Client, error) {
	base, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, errors.New("cloudbank: invalid base URL")
	}
	if base.Scheme != "https" && !(base.Scheme == "http" && loopbackHost(base.Hostname())) {
		return nil, errors.New("cloudbank: the API must be reached over https")
	}
	if strings.TrimSpace(version) == "" {
		return nil, errors.New("cloudbank: version is required")
	}
	if !ValidInstallID(install) {
		return nil, errors.New("cloudbank: invalid installation identifier")
	}
	if httpClient == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.MaxIdleConnsPerHost = 8
		transport.IdleConnTimeout = 90 * time.Second
		transport.DialContext = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
		transport.TLSHandshakeTimeout = 10 * time.Second
		transport.ResponseHeaderTimeout = 15 * time.Second
		httpClient = &http.Client{Timeout: 30 * time.Second, Transport: transport}
	}
	return &Client{base: base, version: version, install: install, http: httpClient, retryWaits: []time.Duration{500 * time.Millisecond, 2 * time.Second}}, nil
}

func loopbackHost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// Error is a refused API call.
type Error struct {
	Status         int
	Code           string
	Message        string
	MinimumVersion string
	RetryAfter     time.Duration
}

func (e *Error) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("cloudbank: %s (HTTP %d %s)", e.Message, e.Status, e.Code)
	}
	return fmt.Sprintf("cloudbank: HTTP %d %s", e.Status, e.Code)
}

// IsClientTooOld reports whether err says this client must be updated.
func IsClientTooOld(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == CodeClientTooOld
}

// IsRateLimited reports whether err is a rate limit, and for how long.
func IsRateLimited(err error) (time.Duration, bool) {
	var e *Error
	if errors.As(err, &e) && e.Code == CodeRateLimited {
		return e.RetryAfter, true
	}
	return 0, false
}

// Status reads the server's minimum client version.
func (c *Client) Status(ctx context.Context) (Status, error) {
	var out Status
	err := c.do(ctx, http.MethodGet, "/v1/status", nil, nil, &out)
	return out, err
}

// ProgrammingCandidates looks up stored answers to the problem ref, best first.
func (c *Client) ProgrammingCandidates(ctx context.Context, ref questionbank.Ref) ([]ProgrammingCandidate, error) {
	if !ValidHash(ref.RevisionHash) || !ValidHash(ref.ContractHash) {
		return nil, errors.New("cloudbank: invalid problem fingerprint")
	}
	var out ProgrammingCandidates
	err := c.do(ctx, http.MethodGet, ProgrammingPath(ref), nil, nil, &out)
	return out.Candidates, err
}

// ProgrammingPath is the lookup path for ref. Lookups are GET requests named
// by the fingerprint so that a cache in front of the server can answer them.
func ProgrammingPath(ref questionbank.Ref) string {
	return "/v1/programming/" + ref.RevisionHash + "/" + ref.ContractHash
}

// ReportProgramming files the outcome of one formal evaluation.
func (c *Client) ReportProgramming(ctx context.Context, report ProgrammingReport) error {
	return c.do(ctx, http.MethodPost, "/v1/programming/reports", nil, report, nil)
}

// ObjectiveAnswers looks up verified answers to objective questions by key,
// in as many requests of MaxObjectiveKeys as needed. Keys without a verified
// answer are absent from the result.
func (c *Client) ObjectiveAnswers(ctx context.Context, keys []string) (map[string]ObjectiveAnswer, error) {
	keys = CanonicalKeys(keys)
	out := make(map[string]ObjectiveAnswer)
	for start := 0; start < len(keys); start += MaxObjectiveKeys {
		chunk := keys[start:min(start+MaxObjectiveKeys, len(keys))]
		for _, key := range chunk {
			if !ValidHash(key) {
				return nil, errors.New("cloudbank: invalid question key")
			}
		}
		var page ObjectiveAnswers
		if err := c.do(ctx, http.MethodGet, "/v1/objective/answers", url.Values{"keys": {strings.Join(chunk, ",")}}, nil, &page); err != nil {
			return nil, err
		}
		for key, answer := range page.Answers {
			if slices.Contains(chunk, key) {
				out[key] = answer
			}
		}
	}
	return out, nil
}

// CanonicalKeys sorts and deduplicates question keys, so that the students
// of one class send the same lookup for the same level.
func CanonicalKeys(keys []string) []string {
	out := slices.Clone(keys)
	slices.Sort(out)
	return slices.Compact(out)
}

// ReportObjective files the graded answers of one submission.
func (c *Client) ReportObjective(ctx context.Context, report ObjectiveReport) error {
	if len(report.Items) == 0 {
		return nil
	}
	if len(report.Items) > MaxObjectiveKeys {
		return errors.New("cloudbank: too many objective results in one report")
	}
	return c.do(ctx, http.MethodPost, "/v1/objective/reports", nil, report, nil)
}

// do sends one call, retrying a failed connection or a busy server. Every
// call is safe to repeat: lookups only read, and a report replaces the same
// network's earlier report about the same answer.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, in, out any) error {
	target := *c.base
	target.Path = strings.TrimRight(target.Path, "/") + path
	target.RawQuery = query.Encode()
	var raw []byte
	if in != nil {
		var err error
		if raw, err = json.Marshal(in); err != nil {
			return err
		}
		if len(raw) > MaxRequestBytes {
			return &Error{Status: http.StatusRequestEntityTooLarge, Code: CodeTooLarge, Message: "请求太大"}
		}
	}
	var err error
	for attempt := 0; ; attempt++ {
		var retry bool
		retry, err = c.once(ctx, method, target.String(), raw, out)
		if !retry || attempt >= len(c.retryWaits) {
			return err
		}
		wait := c.retryWaits[attempt]
		var apiErr *Error
		if errors.As(err, &apiErr) && apiErr.RetryAfter > wait {
			if apiErr.RetryAfter > 5*time.Second {
				return err
			}
			wait = apiErr.RetryAfter
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return errors.Join(err, ctx.Err())
		case <-timer.C:
		}
	}
}

// once sends one request; retry says whether repeating it may succeed.
func (c *Client) once(ctx context.Context, method, target string, raw []byte, out any) (retry bool, err error) {
	var body io.Reader
	if raw != nil {
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept", "application/json")
	if raw != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set(HeaderVersion, c.version)
	req.Header.Set(HeaderInstall, c.install)
	req.Header.Set("User-Agent", "TougeMom/"+c.version)
	resp, err := c.http.Do(req)
	if err != nil {
		return ctx.Err() == nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return ctx.Err() == nil, err
	}
	if len(data) > maxResponseBytes {
		return false, errors.New("cloudbank: response too large")
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		e := &Error{Status: resp.StatusCode, Code: http.StatusText(resp.StatusCode)}
		var parsed ErrorBody
		if json.Unmarshal(data, &parsed) == nil && parsed.Error.Code != "" {
			e.Code, e.Message, e.MinimumVersion = parsed.Error.Code, parsed.Error.Message, parsed.Error.MinimumVersion
		}
		if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 {
			e.RetryAfter = time.Duration(seconds) * time.Second
		}
		switch resp.StatusCode {
		case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true, e
		}
		return false, e
	}
	if out == nil || len(data) == 0 {
		return false, nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return false, fmt.Errorf("cloudbank: decode response: %w", err)
	}
	return false, nil
}
