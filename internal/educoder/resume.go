package educoder

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// A signed-in client's cookies are its sign-in: whoever holds them is signed
// in to the account. The desktop client keeps them (sealed, see
// internal/localapp) so that the student need not sign in at every start,
// and Resume signs a new client in with them.

// SavedCookie is one cookie a signed-in client sends to the service.
type SavedCookie struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// ErrSessionExpired means the service turned a saved sign-in down: it no
// longer signs in anybody, or signs in another account.
var ErrSessionExpired = errors.New("educoder: the saved sign-in is no longer accepted")

// Bounds on what Resume accepts; a real sign-in is a handful of cookies.
const (
	maxSavedCookies     = 64
	maxSavedCookieBytes = 64 << 10
)

// SessionCookies returns the cookies the client sends to the service, its
// sign-in among them; nil when it holds no sign-in.
func (c *Client) SessionCookies() []SavedCookie {
	if !hasEducoderSession(c) {
		return nil
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil {
		return nil
	}
	cookies := c.HTTP.Jar.Cookies(u)
	out := make([]SavedCookie, 0, len(cookies))
	for _, cookie := range cookies {
		out = append(out, SavedCookie{Name: cookie.Name, Value: cookie.Value})
	}
	return out
}

// Resume returns a client signed in with the cookies an earlier client held
// (SessionCookies), once the service has confirmed that they still sign in
// the account that earlier client signed in as: the same user ID, or the same
// login when the ID is unknown. The user is the account as the service shows
// it now.
//
// It returns ErrSessionExpired when the service turns the cookies down, and
// another error when the service could not be asked (offline, busy, too slow),
// in which case the cookies may still work later.
func Resume(ctx context.Context, baseURL string, saved []SavedCookie, account User) (*Client, *User, error) {
	login := strings.TrimSpace(account.Login)
	if len(saved) == 0 || len(saved) > maxSavedCookies || account.UserID <= 0 && login == "" {
		return nil, nil, ErrSessionExpired
	}
	c := New(baseURL)
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Host == "" {
		return nil, nil, errors.New("educoder: invalid service address")
	}
	cookies := make([]*http.Cookie, 0, len(saved))
	size := 0
	for _, s := range saved {
		cookie := &http.Cookie{Name: s.Name, Value: s.Value, Path: "/", Secure: u.Scheme == "https", HttpOnly: true}
		if cookie.Valid() != nil {
			continue // not a cookie the service set; the sign-in may do without it
		}
		if size += len(s.Name) + len(s.Value); size > maxSavedCookieBytes {
			return nil, nil, ErrSessionExpired
		}
		cookies = append(cookies, cookie)
	}
	c.HTTP.Jar.SetCookies(u, cookies)
	if !hasEducoderSession(c) {
		return nil, nil, ErrSessionExpired
	}
	var response struct {
		User
		Status json.RawMessage `json:"status"`
	}
	if err := c.requestWithStatuses(ctx, http.MethodGet, "/api/users/get_user_info.json", url.Values{"school": {"1"}}, nil, "/", &response, anyStatus); err != nil {
		var status *HTTPStatusError
		if errors.As(err, &status) && (status.Status == http.StatusUnauthorized || status.Status == http.StatusForbidden) {
			return nil, nil, ErrSessionExpired
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, errors.New("educoder: could not confirm the saved sign-in")
	}
	// Signed out, the service answers with a status (or an anonymous user).
	if len(response.Status) > 0 {
		if code, err := numericAPIStatus(response.Status); err != nil || code != 0 {
			return nil, nil, ErrSessionExpired
		}
	}
	user := response.User
	if strings.TrimSpace(user.Login) == "" || user.UserID <= 0 {
		return nil, nil, ErrSessionExpired
	}
	if account.UserID > 0 && user.UserID != account.UserID || account.UserID <= 0 && !strings.EqualFold(strings.TrimSpace(user.Login), login) {
		return nil, nil, ErrSessionExpired
	}
	c.LoginName = user.Login
	c.bindUpstreamAccount(&user)
	return c, &user, nil
}
