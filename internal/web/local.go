//go:build !hosted

package web

import (
	"context"
	"encoding/json"
	"net/http"

	"educoder-cli/internal/educoder"
	"educoder-cli/internal/jobs"
)

// The default build is the single-user local mode the open-source desktop
// client runs: the signed-in Educoder account is the only user, so there are
// no platform accounts, administrators, support tickets or service
// statistics. The hosted web service is built from the private repository
// with -tags hosted.

// Principal stands for a platform account. The local mode has none, so a
// session's Principal is always empty and jobs belong to the Educoder account.
type Principal struct {
	ID         string
	TenantID   string
	UpstreamID int64
	Login      string
	Name       string
	Role       string
	Status     string
}

func (p Principal) Owner() string { return "platform:" + p.ID }
func (p Principal) IsAdmin() bool { return false }

type platformStore struct{}

// jobsRequireModel is false in the single-user build: a student without a
// model key still gets every level the question bank can answer; a level that
// needs the model stops with needs_provider.
const jobsRequireModel = false

// publishCauses is true in the single-user build: the student owns the
// program and its records, so behind a reason the pages can only call
// generic (service_followup) they also get the code that caused it, to see
// and to quote when they report the problem. The hosted service keeps its
// internal codes to its operators.
const publishCauses = true

type hostedCaches struct{}

// workbenchPath is the address of the workbench's page: the single-user
// build serves nothing else.
const workbenchPath = "/"

// servePage serves the pages only the hosted service has.
func (s *Server) servePage(http.ResponseWriter, *http.Request) bool { return false }

func (s *Server) handleHostedAPI(http.ResponseWriter, *http.Request, string) bool { return false }

func (s *Server) platformSession(_ context.Context, _ string, session Session) (Session, sessionState) {
	return session, sessionValid
}

func (s *Server) loginPrincipal(context.Context, http.ResponseWriter, string, *educoder.User) (Principal, bool) {
	return Principal{}, true
}

func (s *Server) resumePrincipal(context.Context, educoder.User) (Principal, error) {
	return Principal{}, nil
}

func (s *Server) ownerCanRun(context.Context, string) bool { return true }

// Course and assignment labels feed the administrator views only.
func (s *Server) rememberCourseLabels(context.Context, []educoder.Course)                   {}
func (s *Server) rememberHomeworkLabels(context.Context, string, []educoder.Homework)       {}
func (s *Server) rememberResultLabels(context.Context, jobs.Request, json.RawMessage, bool) {}

func (s *Server) chargeOutcome(context.Context, string, string, json.RawMessage) error { return nil }
