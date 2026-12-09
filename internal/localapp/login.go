package localapp

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"educoder-cli/internal/educoder"
	"educoder-cli/internal/web"
)

// Remembered sign-in.
//
// After the student signs in, the client keeps the Educoder cookies of that
// sign-in, so that the next start opens signed in. Educoder still decides:
// each start asks it whom the cookies sign in, and a sign-in it turns down is
// forgotten. The cookies are the account's credentials (the password itself
// is never kept), so they are sealed with AES-256-GCM under a random key kept
// in the system keychain; the sealed file in the data directory is useless
// without it. Signing out, or turning the setting off, deletes both, and
// without a keychain nothing is kept.

const (
	loginFile      = "login.bin"
	loginKeySecret = "login-key"
	loginKeyBytes  = 32
	// resumeTimeout bounds asking Educoder about a remembered sign-in.
	resumeTimeout = 15 * time.Second
)

// loginSealLabel binds the sealed file to its purpose.
var loginSealLabel = []byte("TougeMom remembered sign-in v1")

// What POST /api/local/resume reports.
const (
	resumeNone        = "none"        // nothing is remembered
	resumeSignedIn    = "signed_in"   // the window is signed in already
	resumeResumed     = "resumed"     // signed in with the remembered sign-in
	resumeExpired     = "expired"     // Educoder turned it down; it is forgotten
	resumeUnreachable = "unreachable" // Educoder could not be asked; it is kept
)

// rememberedLogin is what the sealed file holds.
type rememberedLogin struct {
	BaseURL string                 `json:"base_url"`
	User    educoder.User          `json:"user"`
	Cookies []educoder.SavedCookie `json:"cookies"`
}

// loginState is the sign-in the App keeps.
type loginState struct {
	mu sync.Mutex
	// client is this run's sign-in; Educoder may renew its cookies.
	client *educoder.Client
	user   educoder.User
	// written is what was sealed last, so an unchanged sign-in is not
	// written again.
	written [sha256.Size]byte

	attemptMu sync.Mutex
	attempt   *resumeAttempt // under way
}

type resumeAttempt struct {
	done    chan struct{}
	outcome string
}

// remembering reports whether sign-ins are kept: the setting is on and the
// key can go to a keychain.
func (a *App) remembering() bool {
	return a.remember.Load() && a.secrets.Kind() == "keychain"
}

// signedIn follows every sign-in, a resumed one included: the shared bank
// learns whose names to keep out of shared answers, and the sign-in is kept.
func (a *App) signedIn(client web.EducoderClient, user educoder.User) {
	if a.cloud != nil {
		a.cloud.AddIdentity(user.Login, user.RealName, user.Name, strconv.FormatInt(user.UserID, 10))
	}
	upstream, _ := client.(*educoder.Client)
	a.login.mu.Lock()
	a.login.client, a.login.user = upstream, user
	a.login.mu.Unlock()
	a.saveLogin()
}

// saveLogin seals the sign-in's cookies when they changed since the last
// save; Educoder may renew them while the client runs.
func (a *App) saveLogin() {
	a.login.mu.Lock()
	defer a.login.mu.Unlock()
	if a.login.client == nil || !a.remembering() {
		return
	}
	cookies := a.login.client.SessionCookies()
	if len(cookies) == 0 {
		return
	}
	plain, err := json.Marshal(rememberedLogin{BaseURL: a.educoderURL, User: a.login.user, Cookies: cookies})
	if err != nil {
		return
	}
	sum := sha256.Sum256(plain)
	if sum == a.login.written {
		return
	}
	key, err := a.loginKey(true)
	if err == nil {
		var aead cipher.AEAD
		if aead, err = loginAEAD(key); err == nil {
			err = writePrivateFile(a.dir, loginFile, aead.Seal(nil, nil, plain, loginSealLabel))
		}
	}
	if err != nil {
		a.logf("没能记住登录：%v", err)
		return
	}
	a.login.written = sum
}

// loadLogin opens the sealed sign-in. One that cannot be opened (its key is
// gone, or the file is damaged) is forgotten.
func (a *App) loadLogin() (rememberedLogin, bool) {
	sealed, err := os.ReadFile(filepath.Join(a.dir, loginFile))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			a.logf("没能读取记住的登录：%v", err)
		}
		return rememberedLogin{}, false
	}
	key, err := a.loginKey(false)
	if err != nil {
		// The keychain may answer next time; keep the file.
		a.logf("没能读取记住的登录：%v", err)
		return rememberedLogin{}, false
	}
	if key != nil {
		if aead, err := loginAEAD(key); err == nil {
			var saved rememberedLogin
			if plain, err := aead.Open(nil, nil, sealed, loginSealLabel); err == nil && json.Unmarshal(plain, &saved) == nil && len(saved.Cookies) > 0 {
				return saved, true
			}
		}
	}
	a.forgetLogin()
	return rememberedLogin{}, false
}

// loginKey returns the sealing key from the keychain; with create, a missing
// one is made. Without create, a missing key is nil.
func (a *App) loginKey(create bool) ([]byte, error) {
	stored, err := a.secrets.Get(loginKeySecret)
	if err != nil {
		return nil, errors.New("读取钥匙串失败")
	}
	if key, err := base64.StdEncoding.DecodeString(stored); err == nil && len(key) == loginKeyBytes {
		return key, nil
	}
	if !create {
		return nil, nil
	}
	key := make([]byte, loginKeyBytes)
	rand.Read(key)
	if err := a.secrets.Set(loginKeySecret, base64.StdEncoding.EncodeToString(key)); err != nil {
		return nil, errors.New("保存到系统钥匙串失败")
	}
	return key, nil
}

func loginAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// forgetLogin deletes the remembered sign-in, the sealed file and its key.
// This run's sign-in, if any, goes on.
func (a *App) forgetLogin() {
	a.login.mu.Lock()
	defer a.login.mu.Unlock()
	a.forgetLoginLocked()
}

func (a *App) forgetLoginLocked() {
	a.login.written = [sha256.Size]byte{}
	if err := os.Remove(filepath.Join(a.dir, loginFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		a.logf("没能删除记住的登录：%v", err)
	}
	if err := a.secrets.Delete(loginKeySecret); err != nil {
		a.logf("没能删除记住登录的钥匙：%v", err)
	}
}

// signOut ends this run's sign-in and forgets it.
func (a *App) signOut() {
	a.login.mu.Lock()
	defer a.login.mu.Unlock()
	a.login.client, a.login.user = nil, educoder.User{}
	a.forgetLoginLocked()
}

// dropSignIn forgets this run's sign-in once the window is no longer signed
// in with it, as when a WeChat sign-in the student canceled takes back the
// session it opened. A sign-in remembered by an earlier run stays.
func (a *App) dropSignIn() {
	a.login.mu.Lock()
	defer a.login.mu.Unlock()
	if a.login.client != nil {
		a.login.client, a.login.user = nil, educoder.User{}
		a.forgetLoginLocked()
	}
}

// windowSignedIn reports whether the window holds a live session.
func (a *App) windowSignedIn() bool {
	id := a.window.cookie(web.SessionCookieName)
	if id == "" {
		return false
	}
	_, ok := a.server.Store().Get(id)
	return ok
}

// resume signs the window in with the remembered sign-in. One attempt runs
// at a time; a call while one is under way waits for its outcome.
func (a *App) resume(ctx context.Context) string {
	a.login.attemptMu.Lock()
	attempt := a.login.attempt
	if attempt == nil {
		attempt = &resumeAttempt{done: make(chan struct{})}
		a.login.attempt = attempt
		go func() {
			attempt.outcome = a.tryResume()
			a.login.attemptMu.Lock()
			a.login.attempt = nil
			a.login.attemptMu.Unlock()
			close(attempt.done)
		}()
	}
	a.login.attemptMu.Unlock()
	select {
	case <-attempt.done:
		return attempt.outcome
	case <-ctx.Done():
		return resumeUnreachable
	}
}

// waitResume lets an attempt under way finish first, so that a sign-in or
// sign-out the student starts comes after it and has the last word.
func (a *App) waitResume(ctx context.Context) {
	a.login.attemptMu.Lock()
	attempt := a.login.attempt
	a.login.attemptMu.Unlock()
	if attempt == nil {
		return
	}
	select {
	case <-attempt.done:
	case <-ctx.Done():
	}
}

func (a *App) tryResume() string {
	if a.windowSignedIn() {
		return resumeSignedIn
	}
	if !a.remembering() {
		// Nothing may be kept: clear what an earlier run may have left.
		a.forgetLogin()
		return resumeNone
	}
	saved, ok := a.loadLogin()
	if !ok {
		return resumeNone
	}
	if saved.BaseURL != a.educoderURL {
		a.forgetLogin()
		return resumeNone
	}
	ctx, cancel := context.WithTimeout(a.life, resumeTimeout)
	defer cancel()
	client, user, err := educoder.Resume(ctx, a.educoderURL, saved.Cookies, saved.User)
	if errors.Is(err, educoder.ErrSessionExpired) {
		a.forgetLogin()
		return resumeExpired
	}
	if err != nil {
		a.logf("没能恢复上次的登录：暂时连不上头歌")
		return resumeUnreachable
	}
	cookie, err := a.server.ResumeSession(ctx, client, *user)
	if err != nil {
		a.logf("没能恢复上次的登录：%v", err)
		return resumeUnreachable
	}
	a.window.setCookie(cookie.Name, cookie.Value)
	return resumeResumed
}
