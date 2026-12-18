// Package cloudsync connects the desktop client's solving to the shared
// answer bank at api.touge.mom. Runs ask it before the model, with short
// timeouts and a pause after a network failure, so an unreachable bank costs
// a run nothing. Formal results go into a durable outbox in the client's
// data directory, which a background loop sends at most once a second and
// retries later when the bank is unreachable or busy.
//
// It implements taskservice.Shared. Nothing here may fail or slow a run.
package cloudsync

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"educoder-cli/internal/cloudbank"
	"educoder-cli/internal/questionbank"

	_ "modernc.org/sqlite"
)

const (
	// lookupTimeout bounds one question to the bank, retries included.
	lookupTimeout = 8 * time.Second
	// offlinePause skips the bank after a network failure, so that a run on
	// a computer without the internet does not wait at every level.
	offlinePause = time.Minute
	// busyPause skips lookups while the bank sheds load or limits this
	// client, unless it asks for a longer wait.
	busyPause = 30 * time.Second
	// statusInterval re-reads the bank's minimum client version;
	// tooOldInterval does while the bank refuses this version, so a lowered
	// minimum lets the client work again soon, without a restart.
	statusInterval = 6 * time.Hour
	tooOldInterval = 10 * time.Minute
	// maxPending bounds the outbox; the oldest reports go first.
	maxPending = 2000
	// maxAttempts drops a report the bank keeps refusing for a temporary
	// reason.
	maxAttempts = 20
)

// sendInterval paces the outbox: at most one report a second.
var sendInterval = time.Second

const (
	kindProgramming = 1
	kindObjective   = 2
)

// Options configures a Sync.
type Options struct {
	// Client talks to the bank.
	Client *cloudbank.Client
	// Version is this client's version, compared with the bank's minimum.
	Version string
	// Path is the outbox database.
	Path string
	// Sharing reports the student's "share answers" setting. Reports are
	// neither queued nor sent while it is off; lookups continue.
	Sharing func() bool
	// Logf records problems; nil discards them.
	Logf func(format string, args ...any)
}

// State is what the settings page shows about the bank.
type State struct {
	// Reachable is false while the last request failed for a network reason.
	Reachable bool `json:"reachable"`
	// TooOld is set when the bank refuses this client's version; new answer
	// jobs stop until the client is updated to MinimumVersion or later.
	TooOld         bool   `json:"too_old"`
	MinimumVersion string `json:"minimum_version,omitempty"`
	// Pending counts the reports waiting in the outbox; Sent those the bank
	// accepted since the client started.
	Pending int   `json:"pending"`
	Sent    int64 `json:"sent"`
}

// Sync is the client's connection to the shared bank.
type Sync struct {
	client  *cloudbank.Client
	version string
	db      *sql.DB
	sharing func() bool
	logf    func(string, ...any)
	wake    chan struct{}
	now     func() time.Time

	mu           sync.Mutex
	identities   []string
	offlineUntil time.Time
	state        State
}

// Open opens (or creates) the outbox and returns a Sync. Run sends the
// outbox; without it reports only accumulate.
func Open(opts Options) (*Sync, error) {
	if opts.Client == nil || opts.Path == "" {
		return nil, errors.New("cloudsync: client and outbox path are required")
	}
	abs, err := filepath.Abs(opts.Path)
	if err != nil {
		return nil, err
	}
	slashed := filepath.ToSlash(abs)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed // a Windows drive path
	}
	// A file URL keeps spaces and non-ASCII user names in the path intact.
	dsn := (&url.URL{Scheme: "file", Path: slashed, RawQuery: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS outbox (
		id INTEGER PRIMARY KEY,
		kind INTEGER NOT NULL,
		body BLOB NOT NULL,
		attempts INTEGER NOT NULL DEFAULT 0,
		next_at INTEGER NOT NULL,
		created_at INTEGER NOT NULL
	)`); err != nil {
		db.Close()
		return nil, fmt.Errorf("cloudsync: open outbox: %w", err)
	}
	s := &Sync{client: opts.Client, version: opts.Version, db: db, sharing: opts.Sharing, logf: opts.Logf, wake: make(chan struct{}, 1), now: time.Now}
	if s.sharing == nil {
		s.sharing = func() bool { return true }
	}
	if s.logf == nil {
		s.logf = func(string, ...any) {}
	}
	s.state.Reachable = true
	if err := db.QueryRow(`SELECT count(*) FROM outbox`).Scan(&s.state.Pending); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the outbox. Reports still in it are sent after the next
// start.
func (s *Sync) Close() error { return s.db.Close() }

// State returns the current state.
func (s *Sync) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Gate refuses new answer jobs while the bank says this client is too old:
// Educoder may have changed in a way only a newer client handles.
func (s *Sync) Gate() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.state.TooOld {
		return nil
	}
	if s.state.MinimumVersion != "" {
		return fmt.Errorf("这个版本的客户端太旧了，请先更新到 %s 或更新的版本再做题", s.state.MinimumVersion)
	}
	return errors.New("这个版本的客户端太旧了，请先更新再做题")
}

// AddIdentity records how the signed-in student is named on Educoder. A
// programming answer that mentions any of these is never shared.
func (s *Sync) AddIdentity(values ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range values {
		v = strings.ToLower(strings.TrimSpace(v))
		if utf8.RuneCountInString(v) < 2 || isDigits(v) && len(v) < 5 {
			continue
		}
		known := false
		for _, have := range s.identities {
			known = known || have == v
		}
		if !known {
			s.identities = append(s.identities, v)
		}
	}
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// mentionsStudent reports whether any file names the student. With no
// identity known it answers true: an answer that cannot be checked is not
// shared.
func (s *Sync) mentionsStudent(contents []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.identities) == 0 {
		return true
	}
	for _, content := range contents {
		lower := strings.ToLower(content)
		for _, id := range s.identities {
			if strings.Contains(lower, id) {
				return true
			}
		}
	}
	return false
}

// usable says whether a lookup may go to the bank now.
func (s *Sync) usable() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.state.TooOld && !s.now().Before(s.offlineUntil)
}

// observe records what a request's error says about the bank. Only a lookup
// that failed pauses the lookups: a level asked in that pause goes to the
// student's paid model, so a report refused for its own limit, or one slow
// upload of a large answer timing out, must not cost them that.
func (s *Sync) observe(err error, lookup bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var apiErr *cloudbank.Error
	switch {
	case err == nil:
		s.state.Reachable = true
	case errors.As(err, &apiErr):
		s.state.Reachable = true
		if cloudbank.IsClientTooOld(err) {
			s.state.TooOld, s.state.MinimumVersion = true, apiErr.MinimumVersion
		}
		if lookup && (apiErr.Status == 429 || apiErr.Status >= 500) {
			s.offlineUntil = s.now().Add(max(apiErr.RetryAfter, busyPause))
		}
	case errors.Is(err, context.Canceled):
	default:
		s.state.Reachable = false
		if lookup {
			s.offlineUntil = s.now().Add(offlinePause)
		}
	}
}

// ProgrammingCandidates implements solver.Shared.
func (s *Sync) ProgrammingCandidates(ctx context.Context, ref questionbank.Ref) []cloudbank.ProgrammingCandidate {
	if !s.usable() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	found, err := s.client.ProgrammingCandidates(ctx, ref)
	s.observe(err, true)
	if err != nil {
		s.logf("cloud bank lookup failed: %v", err)
		return nil
	}
	out := found[:0]
	for _, c := range found {
		if len(c.Files) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// ObjectiveAnswers implements taskservice.Shared.
func (s *Sync) ObjectiveAnswers(ctx context.Context, keys []string) map[string]cloudbank.ObjectiveAnswer {
	if !s.usable() || len(keys) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	found, err := s.client.ObjectiveAnswers(ctx, keys)
	s.observe(err, true)
	if err != nil {
		s.logf("cloud bank lookup failed: %v", err)
		return nil
	}
	return found
}

// ReportProgramming implements solver.Shared: the report is queued unless
// sharing is off, the answer is too large, or it names the student.
func (s *Sync) ReportProgramming(report cloudbank.ProgrammingReport) {
	if !s.sharing() {
		return
	}
	size := 0
	contents := make([]string, 0, len(report.Files))
	for _, f := range report.Files {
		size += len(f.Content)
		contents = append(contents, f.Content)
	}
	if size == 0 || size > cloudbank.MaxAnswerBytes || s.mentionsStudent(contents) {
		return
	}
	s.queue(kindProgramming, report)
}

// ReportObjective implements taskservice.Shared, in parts the bank accepts.
func (s *Sync) ReportObjective(report cloudbank.ObjectiveReport) {
	if !s.sharing() {
		return
	}
	for len(report.Items) > 0 {
		n := min(len(report.Items), cloudbank.MaxObjectiveKeys)
		s.queue(kindObjective, cloudbank.ObjectiveReport{Items: report.Items[:n]})
		report.Items = report.Items[n:]
	}
}

func (s *Sync) queue(kind int, report any) {
	body, err := json.Marshal(report)
	if err != nil || len(body) > cloudbank.MaxRequestBytes {
		return
	}
	now := s.now().Unix()
	if _, err := s.db.Exec(`INSERT INTO outbox(kind, body, next_at, created_at) VALUES (?, ?, ?, ?)`, kind, body, now, now); err != nil {
		s.logf("cloud bank outbox: %v", err)
		return
	}
	// The oldest reports go first when the outbox is full.
	if _, err := s.db.Exec(`DELETE FROM outbox WHERE id NOT IN (SELECT id FROM outbox ORDER BY id DESC LIMIT ?)`, maxPending); err != nil {
		s.logf("cloud bank outbox: %v", err)
	}
	s.countPending()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Sync) countPending() {
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM outbox`).Scan(&n); err == nil {
		s.mu.Lock()
		s.state.Pending = n
		s.mu.Unlock()
	}
}

// Run sends the outbox until ctx ends and re-reads the bank's minimum
// client version now and then.
func (s *Sync) Run(ctx context.Context) {
	var checked time.Time
	for ctx.Err() == nil {
		if s.statusDue(checked) {
			checked = s.now()
			s.checkStatus(ctx)
		}
		wait := s.sendOne(ctx)
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-s.wake:
			timer.Stop()
			// A burst of reports still goes out one per interval.
			select {
			case <-ctx.Done():
				return
			case <-time.After(sendInterval):
			}
		case <-timer.C:
		}
	}
}

// statusDue says whether the bank's minimum version, last read at checked,
// is to be read again.
func (s *Sync) statusDue(checked time.Time) bool {
	s.mu.Lock()
	interval := statusInterval
	if s.state.TooOld {
		interval = tooOldInterval
	}
	s.mu.Unlock()
	return s.now().Sub(checked) >= interval
}

func (s *Sync) checkStatus(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	status, err := s.client.Status(ctx)
	s.observe(err, false)
	if err != nil {
		return
	}
	// The bank's minimum version decides both ways: a client it refused works
	// again, without a restart, once the minimum is lowered.
	cmp, ok := cloudbank.CompareVersions(s.version, status.MinimumVersion)
	tooOld := status.MinimumVersion != "" && ok && cmp < 0
	s.mu.Lock()
	s.state.TooOld = tooOld
	if tooOld {
		s.state.MinimumVersion = status.MinimumVersion
	} else {
		s.state.MinimumVersion = ""
	}
	s.mu.Unlock()
}

// sendOne sends the oldest due report, if any, and says how long to wait
// before the next.
func (s *Sync) sendOne(ctx context.Context) time.Duration {
	s.mu.Lock()
	blocked := s.state.TooOld
	s.mu.Unlock()
	if blocked || !s.sharing() {
		return time.Minute
	}
	now := s.now().Unix()
	var id, nextAt int64
	var kind, attempts int
	var body []byte
	err := s.db.QueryRowContext(ctx, `SELECT id, kind, body, attempts, next_at FROM outbox ORDER BY next_at, id LIMIT 1`).Scan(&id, &kind, &body, &attempts, &nextAt)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Minute
	}
	if err != nil {
		s.logf("cloud bank outbox: %v", err)
		return time.Minute
	}
	if nextAt > now {
		return min(time.Duration(nextAt-now)*time.Second, time.Minute)
	}
	sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	err = s.send(sendCtx, kind, body)
	cancel()
	if ctx.Err() != nil {
		return sendInterval
	}
	s.observe(err, false)
	var apiErr *cloudbank.Error
	switch {
	case err == nil:
		s.drop(id)
		s.mu.Lock()
		s.state.Sent++
		s.mu.Unlock()
	case cloudbank.IsClientTooOld(err):
		// Kept: an updated client sends it.
	case errors.As(err, &apiErr) && apiErr.Status == 429:
		s.later(id, attempts, max(apiErr.RetryAfter, 10*time.Second), false)
	case errors.As(err, &apiErr) && apiErr.Status >= 400 && apiErr.Status < 500:
		// The bank will never take this report.
		s.logf("cloud bank refused a report: %v", err)
		s.drop(id)
	default:
		backoff := 30 * time.Second << min(attempts, 7)
		s.later(id, attempts, min(backoff, time.Hour), true)
	}
	return sendInterval
}

func (s *Sync) send(ctx context.Context, kind int, body []byte) error {
	switch kind {
	case kindProgramming:
		var report cloudbank.ProgrammingReport
		if err := json.Unmarshal(body, &report); err != nil {
			return &cloudbank.Error{Status: 400, Code: cloudbank.CodeInvalidRequest, Message: "damaged report"}
		}
		return s.client.ReportProgramming(ctx, report)
	case kindObjective:
		var report cloudbank.ObjectiveReport
		if err := json.Unmarshal(body, &report); err != nil {
			return &cloudbank.Error{Status: 400, Code: cloudbank.CodeInvalidRequest, Message: "damaged report"}
		}
		return s.client.ReportObjective(ctx, report)
	}
	return &cloudbank.Error{Status: 400, Code: cloudbank.CodeInvalidRequest, Message: "unknown report kind " + strconv.Itoa(kind)}
}

func (s *Sync) drop(id int64) {
	if _, err := s.db.Exec(`DELETE FROM outbox WHERE id = ?`, id); err != nil {
		s.logf("cloud bank outbox: %v", err)
	}
	s.countPending()
}

// later moves a report back; counted attempts eventually drop it.
func (s *Sync) later(id int64, attempts int, wait time.Duration, count bool) {
	if count && attempts+1 >= maxAttempts {
		s.drop(id)
		return
	}
	if count {
		attempts++
	}
	if _, err := s.db.Exec(`UPDATE outbox SET attempts = ?, next_at = ? WHERE id = ?`, attempts, s.now().Add(wait).Unix(), id); err != nil {
		s.logf("cloud bank outbox: %v", err)
	}
}
