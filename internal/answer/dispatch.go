package answer

import (
	"errors"
	"net/http"
	"net/http/httptrace"
	"sync/atomic"
)

// What a model call costs. A call can cost money only once the service has
// the whole request: then it may have generated an answer even when no reply
// arrives. A call that never reached the service (no connection, a DNS or TLS
// failure, a request that could not be written) cost nothing, and neither did
// one the service refused (mayHaveGenerated). A call the service answered
// costs what the reply says, or, when the reply does not say, at most its
// reservation.
//
// The callers record spending only for calls that may have cost money
// (Charged), so a wrong key, address or model name, an empty balance or a
// computer that is offline no longer uses up a question's or a month's limit.

// sendTracked sends req and reports whether the service may have the whole
// request: the transport wrote all of it (Go's HTTP/1 and HTTP/2 transports
// both report this), or a response came back.
func sendTracked(client *http.Client, req *http.Request) (*http.Response, bool, error) {
	var wrote atomic.Bool
	trace := &httptrace.ClientTrace{WroteRequest: func(info httptrace.WroteRequestInfo) {
		if info.Err == nil {
			wrote.Store(true)
		}
	}}
	resp, err := client.Do(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	return resp, wrote.Load() || resp != nil, err
}

// mayHaveGenerated says whether a reply with this status can follow work the
// service charges for: a success, or a server failure other than 503, which
// may come after the answer was generated (a gateway that gave up waiting, an
// error while sending it). A client error (4xx: the key, the model name, the
// balance, a rate limit) and 503, the service saying it is too busy, refuse
// the request before any work.
func mayHaveGenerated(status int) bool {
	return status >= 200 && status < 300 || status >= 500 && status != http.StatusServiceUnavailable
}

// charged reports whether a call that returned err may have cost money: it
// succeeded, the service answered it (answered), or the service had the
// request and no reply came back (Error.BilledUnknown).
func charged(answered bool, err error) bool {
	if err == nil || answered {
		return true
	}
	var providerErr *Error
	return errors.As(err, &providerErr) && providerErr.BilledUnknown
}

// Charged reports whether the call that returned this result and err may
// have cost money, and so must be recorded.
func (r Result) Charged(err error) bool { return charged(r.Answered || r.CostKnown, err) }

// Charged reports whether the call that returned this result and err may
// have cost money, and so must be recorded.
func (r ObjectiveResult) Charged(err error) bool { return charged(r.Answered || r.CostKnown, err) }

// Charged reports whether the call that returned this result and err may
// have cost money, and so must be recorded.
func (r ExerciseResult) Charged(err error) bool { return charged(r.Answered || r.CostKnown, err) }

// replyFailure is a reply whose body could not be read in full or was too
// large; whether it may have cost money is up to its status.
func replyFailure(kind string, status int) *Error {
	return &Error{Kind: kind, HTTPStatus: status, BilledUnknown: mayHaveGenerated(status)}
}
