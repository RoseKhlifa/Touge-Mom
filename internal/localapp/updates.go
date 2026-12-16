package localapp

import (
	"net/http"
	"time"

	buildinfo "educoder-cli"
	"educoder-cli/internal/release"
)

// Updates is the desktop program's in-app updater (desktop/updates.go): it
// looks for a newer signed release when the program starts, every hour and
// when the student asks; downloads it when the student says so; and
// restarts into it when the student agrees. Nil outside the desktop program.
type Updates interface {
	// Status is what the window shows about updates.
	Status() UpdateStatus
	// Check looks for an update now; a staged rollout does not hold it back.
	Check()
	// Download fetches the release the last check found, in the background,
	// or tries again after a download failed; Cancel stops it, keeping what
	// arrived for the next try.
	Download() error
	Cancel()
	// Apply restarts the program into the downloaded update. It returns at
	// once; the restart follows a moment later.
	Apply() error
	// SetAuto turns the automatic checks on or off.
	SetAuto(on bool)
}

// UpdateStatus describes updates for the window.
type UpdateStatus struct {
	// State is off (this program does not update itself), idle, checking,
	// up_to_date, available (a newer release this copy can install),
	// downloading, ready (downloaded and checked, waiting for a restart),
	// manual (a newer version must be installed by hand; Reason says why) or
	// error (Reason says what failed, Stage whether the check or the
	// download).
	State   string `json:"state"`
	Current string `json:"current"`
	// Version, Notes, ReleasePage, Published and Required describe the newer
	// release; Required means the running version is too old to keep using.
	Version     string     `json:"version,omitempty"`
	Notes       string     `json:"notes,omitempty"`
	ReleasePage string     `json:"release_page,omitempty"`
	Published   *time.Time `json:"published,omitempty"`
	Required    bool       `json:"required,omitempty"`
	// History is what each version from the running one up to the newer
	// release changed, newest first, the release included.
	History []release.HistoryEntry `json:"history,omitempty"`
	// Written and Total are the download's progress in bytes; Total is the
	// program's size as soon as a check finds it.
	Written int64  `json:"written,omitempty"`
	Total   int64  `json:"total,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Stage   string `json:"stage,omitempty"`
	// Check numbers this run's checks from 1, and Origin says what started
	// the one the status reports: start (the program starting), hourly or
	// manual (the student), so the window shows each finding once, in the
	// way that suits it.
	Check  int    `json:"check,omitempty"`
	Origin string `json:"origin,omitempty"`
	// Restarting: the program is about to quit into the update.
	Restarting bool `json:"restarting,omitempty"`
	// CheckedAt is when the last check finished.
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	// Result is how the restart into an update went, in the first run after it.
	Result *UpdateResult `json:"result,omitempty"`
}

// historyView is the version history built into the program (GET
// /api/local/history), newest first, for the window's 版本历史; the
// versions after it come with an update (UpdateStatus.History).
type historyView struct {
	Current string                 `json:"current"`
	Entries []release.HistoryEntry `json:"entries"`
}

// UpdateResult is the outcome of the last restart into an update.
type UpdateResult struct {
	OK bool `json:"ok"`
	// Version is the version being installed, From the one it replaced.
	Version string `json:"version"`
	From    string `json:"from"`
}

// InstallID is this installation's random number (cloudbank.NewInstallID),
// which also places it in a staged rollout of an update.
func (a *App) InstallID() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings.InstallID
}

func (a *App) updateStatus() UpdateStatus {
	if a.updates == nil {
		return UpdateStatus{State: "off", Current: buildinfo.Current()}
	}
	return a.updates.Status()
}

// handleUpdate answers /api/local/update (the status), .../check (look now),
// .../download (fetch what a check found), .../cancel (stop fetching it)
// and .../apply (restart into the downloaded update).
func (a *App) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/local/update" {
		writeJSON(w, http.StatusOK, a.updateStatus())
		return
	}
	if a.updates == nil {
		writeError(w, http.StatusConflict, "UPDATES_OFF", "这个版本不能自动更新，请到发布页下载新版本")
		return
	}
	switch r.URL.Path {
	case "/api/local/update/check":
		a.updates.Check()
		writeJSON(w, http.StatusAccepted, a.updates.Status())
	case "/api/local/update/download":
		if err := a.updates.Download(); err != nil {
			writeError(w, http.StatusConflict, "NO_UPDATE", err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, a.updates.Status())
	case "/api/local/update/cancel":
		a.updates.Cancel()
		writeJSON(w, http.StatusOK, a.updates.Status())
	case "/api/local/update/apply":
		if err := a.updates.Apply(); err != nil {
			writeError(w, http.StatusConflict, "UPDATE_NOT_READY", err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]bool{"restarting": true})
	}
}
