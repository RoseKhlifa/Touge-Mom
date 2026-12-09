package localapp

import (
	"net/http"
	"time"

	buildinfo "educoder-cli"
)

// Updates is the desktop program's in-app updater (desktop/updates.go): it
// looks for a newer signed release, downloads it in the background and
// restarts into it when the student agrees. Nil outside the desktop program.
type Updates interface {
	// Status is what the window shows about updates.
	Status() UpdateStatus
	// Check looks for an update now; a staged rollout does not hold it back.
	Check()
	// Apply restarts the program into the downloaded update. It returns at
	// once; the restart follows a moment later.
	Apply() error
	// SetAuto turns the automatic checks on or off.
	SetAuto(on bool)
}

// UpdateStatus describes updates for the window.
type UpdateStatus struct {
	// State is off (this program does not update itself), idle, checking,
	// up_to_date, downloading, ready (downloaded, waiting for a restart),
	// manual (a newer version must be installed by hand; Reason says why) or
	// error (Reason says what failed; the next check tries again).
	State   string `json:"state"`
	Current string `json:"current"`
	// Version, Notes, ReleasePage and Required describe the newer release;
	// Required means the running version is too old to keep using.
	Version     string `json:"version,omitempty"`
	Notes       string `json:"notes,omitempty"`
	ReleasePage string `json:"release_page,omitempty"`
	Required    bool   `json:"required,omitempty"`
	// Written and Total are the download's progress in bytes.
	Written int64  `json:"written,omitempty"`
	Total   int64  `json:"total,omitempty"`
	Reason  string `json:"reason,omitempty"`
	// CheckedAt is when the last check finished.
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	// Result is how the restart into an update went, in the first run after it.
	Result *UpdateResult `json:"result,omitempty"`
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

// handleUpdate answers /api/local/update (the status), .../check (look now)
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
	case "/api/local/update/apply":
		if err := a.updates.Apply(); err != nil {
			writeError(w, http.StatusConflict, "UPDATE_NOT_READY", err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]bool{"restarting": true})
	}
}
