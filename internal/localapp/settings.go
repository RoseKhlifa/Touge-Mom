package localapp

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"educoder-cli/internal/cloudbank"
)

// settings are the student's non-secret choices, saved as settings.json in
// the data directory. The model key is never stored here (see Secrets).
type settings struct {
	// ModelBaseURL overrides the model service address; empty is DeepSeek.
	ModelBaseURL string `json:"model_base_url,omitempty"`
	// UploadAnswersOff turns off sharing passed answers with the shared
	// question bank, which is on by default.
	UploadAnswersOff bool `json:"upload_answers_off,omitempty"`
	// FirstRunAcknowledged records that the first-run notice was read.
	FirstRunAcknowledged bool `json:"first_run_acknowledged,omitempty"`
	// InstallID is the random number of this installation that the cloud
	// bank's per-installation limits count by (cloudbank.NewInstallID).
	InstallID string `json:"install_id,omitempty"`
	// RememberLoginOff stops keeping the sign-in between runs (see login.go),
	// which is on by default.
	RememberLoginOff bool `json:"remember_login_off,omitempty"`
}

const settingsFile = "settings.json"

func loadSettings(dir string) (settings, error) {
	raw, err := os.ReadFile(filepath.Join(dir, settingsFile))
	if errors.Is(err, os.ErrNotExist) {
		return settings{}, nil
	}
	if err != nil {
		return settings{}, errors.New("读取设置失败")
	}
	var out settings
	if err := json.Unmarshal(raw, &out); err != nil {
		// A damaged file must not stop the client; the defaults apply and the
		// next save replaces it.
		return settings{}, nil
	}
	if out.ModelBaseURL != "" && !validBaseURL(out.ModelBaseURL) {
		out.ModelBaseURL = ""
	}
	if !cloudbank.ValidInstallID(out.InstallID) {
		out.InstallID = ""
	}
	return out, nil
}

// saveSettings replaces the file atomically, readable by the user only.
func saveSettings(dir string, value settings) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFile(dir, settingsFile, append(raw, '\n'))
}

// writePrivateFile replaces the file name in dir atomically, readable by the
// user only.
func writePrivateFile(dir, name string, data []byte) error {
	tmp, err := os.CreateTemp(dir, name+".*.tmp")
	if err != nil {
		return err
	}
	temp := tmp.Name()
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(temp, 0o600)
	}
	if err == nil {
		err = os.Rename(temp, filepath.Join(dir, name))
	}
	if err != nil {
		_ = os.Remove(temp)
	}
	return err
}
