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
	// Model is the model every call asks for (answer.Config.Model); empty is
	// DeepSeek's own choice, a fast model first and a stronger one when it
	// fails. ModelInputFen and ModelOutputFen are what a model other than
	// DeepSeek's costs, in fen per million tokens; zero takes the defaults
	// (models.go).
	Model          string `json:"model,omitempty"`
	ModelInputFen  int64  `json:"model_input_fen,omitempty"`
	ModelOutputFen int64  `json:"model_output_fen,omitempty"`
	// UploadAnswersOff turns off sharing passed answers with the shared
	// question bank, which is on by default.
	UploadAnswersOff bool `json:"upload_answers_off,omitempty"`
	// FirstRunAcknowledged records that the first-run notice was read.
	FirstRunAcknowledged bool `json:"first_run_acknowledged,omitempty"`
	// InstallID is the random number of this installation that the cloud
	// bank's per-installation limits count by (cloudbank.NewInstallID).
	InstallID string `json:"install_id,omitempty"`
	// QuestionSpendLimitFen is the most one question may spend on the model,
	// in fen (see spending.go); zero is no limit. A file without it gets
	// defaultQuestionSpendLimitFen: versions before 0.1.219 limited a whole
	// job instead (task_spend_limit_fen, now ignored).
	QuestionSpendLimitFen int64 `json:"question_spend_limit_fen"`
	// MonthSpendLimitFen is the most a calendar month may spend; zero is no
	// limit, the default.
	MonthSpendLimitFen int64 `json:"month_spend_limit_fen,omitempty"`
	// AutoUpdateOff stops the automatic checks for updates (updates.go),
	// which are on by default.
	AutoUpdateOff bool `json:"auto_update_off,omitempty"`
	// The desktop program's work in the background (Options.Background), each
	// on by default: NotifyOff stops the system notifications about finished
	// jobs, KeepAwakeOff lets the computer sleep while jobs run, and
	// CloseToTrayOff makes closing the window while jobs run ask to quit
	// instead of keeping the program at work in the tray.
	NotifyOff      bool `json:"notify_off,omitempty"`
	KeepAwakeOff   bool `json:"keep_awake_off,omitempty"`
	CloseToTrayOff bool `json:"close_to_tray_off,omitempty"`
	// CloseAnswered records that the student answered, the first time they
	// closed the window while jobs ran, whether closing keeps the program at
	// work in the tray (which CloseToTrayOff then holds).
	CloseAnswered bool `json:"close_answered,omitempty"`
}

// defaultSettings are the choices before the student makes any.
func defaultSettings() settings {
	return settings{QuestionSpendLimitFen: defaultQuestionSpendLimitFen}
}

const settingsFile = "settings.json"

func loadSettings(dir string) (settings, error) {
	raw, err := os.ReadFile(filepath.Join(dir, settingsFile))
	if errors.Is(err, os.ErrNotExist) {
		return defaultSettings(), nil
	}
	if err != nil {
		return settings{}, errors.New("读取设置失败")
	}
	// Fields the file lacks keep their defaults.
	out := defaultSettings()
	if err := json.Unmarshal(raw, &out); err != nil {
		// A damaged file must not stop the client; the defaults apply and the
		// next save replaces it.
		return defaultSettings(), nil
	}
	if !validSpendLimit(out.QuestionSpendLimitFen) {
		out.QuestionSpendLimitFen = defaultQuestionSpendLimitFen
	}
	if !validSpendLimit(out.MonthSpendLimitFen) {
		out.MonthSpendLimitFen = 0
	}
	if out.ModelBaseURL != "" && !validBaseURL(out.ModelBaseURL) {
		out.ModelBaseURL = ""
	}
	if !validModelName(out.Model) {
		out.Model = ""
	}
	if !validModelPrice(out.ModelInputFen) {
		out.ModelInputFen = 0
	}
	if !validModelPrice(out.ModelOutputFen) {
		out.ModelOutputFen = 0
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
