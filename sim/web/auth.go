package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net/http"
)

const (
	sessionCookieName    = "wotlksim_session"
	oauthStateCookieName = "wotlksim_oauth_state"
	oauthStateMaxAge     = 600
)

type authInfo struct {
	User    User
	Session Session
}

type authContextKey struct{}

func generateToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func authFromContext(ctx context.Context) (authInfo, bool) {
	info, ok := ctx.Value(authContextKey{}).(authInfo)
	return info, ok
}

// discardAuth marks authenticated route responses as uncacheable so browsers
// and shared caches never retain per-user auth payloads.
func discardAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

func (a *App) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookieName)
		if err != nil || c.Value == "" {
			writeError(w, http.StatusUnauthorized, "not_authenticated")
			return
		}
		session, err := a.store.GetSession(r.Context(), hashToken(c.Value), a.now())
		if err != nil {
			writeError(w, http.StatusUnauthorized, "not_authenticated")
			return
		}
		user, err := a.store.GetUser(r.Context(), session.DiscordUserID)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "not_authenticated")
			return
		}
		ctx := context.WithValue(r.Context(), authContextKey{}, authInfo{
			User:    user,
			Session: session,
		})
		next(w, r.WithContext(ctx))
	}
}

func (a *App) requireCSRF(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		info, ok := authFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "not_authenticated")
			return
		}
		got := r.Header.Get("X-CSRF-Token")
		want := info.Session.CSRFToken
		if got == "" || want == "" || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			writeError(w, http.StatusForbidden, "invalid_csrf")
			return
		}
		next(w, r)
	}
}

func (a *App) handleDiscordLogin(w http.ResponseWriter, r *http.Request) {
	if a.oauth == nil {
		writeError(w, http.StatusServiceUnavailable, "oauth_not_configured")
		return
	}
	state, err := generateToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    state,
		Path:     "/",
		MaxAge:   oauthStateMaxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   a.cfg.SecureCookies,
	})
	http.Redirect(w, r, a.oauth.AuthCodeURL(state), http.StatusFound)
}

func (a *App) handleDiscordCallback(w http.ResponseWriter, r *http.Request) {
	if a.oauth == nil {
		writeError(w, http.StatusServiceUnavailable, "oauth_not_configured")
		return
	}

	stateCookie, err := r.Cookie(oauthStateCookieName)
	state := r.URL.Query().Get("state")
	if err != nil || stateCookie.Value == "" || state == "" ||
		subtle.ConstantTimeCompare([]byte(stateCookie.Value), []byte(state)) != 1 {
		writeError(w, http.StatusBadRequest, "invalid_state")
		return
	}

	code := r.URL.Query().Get("code")
	if code == "" {
		writeError(w, http.StatusBadRequest, "missing_code")
		return
	}

	identity, guilds, err := a.oauth.Exchange(r.Context(), code)
	if err != nil {
		writeError(w, http.StatusBadGateway, "oauth_failed")
		return
	}

	if a.cfg.DiscordGuildID != "" && !containsString(guilds, a.cfg.DiscordGuildID) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<!doctype html>
<html lang="pl">
<head><meta charset="utf-8"><title>Brak dostępu</title></head>
<body>
<h1>Brak dostępu</h1>
<p>Twoje konto Discord nie należy do wymaganego serwera (not_in_guild). Skontaktuj się z administratorem serwera.</p>
</body>
</html>
`))
		return
	}

	ctx := r.Context()
	if _, err := a.store.UpsertUser(ctx, identity.ID, identity.Username, identity.Avatar); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}

	token, err := generateToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	csrf, err := generateToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := a.store.CreateSession(ctx, hashToken(token), csrf, identity.ID, a.now().Add(a.cfg.SessionTTL)); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(a.cfg.SessionTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   a.cfg.SecureCookies,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   a.cfg.SecureCookies,
	})
	http.Redirect(w, r, "/wotlksim/characters/", http.StatusSeeOther)
}

func containsString(list []string, want string) bool {
	if want == "" {
		return false
	}
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

type meUserJSON struct {
	DiscordUserID string `json:"discordUserId"`
	Username      string `json:"username"`
	Avatar        string `json:"avatar"`
}

type meResponseJSON struct {
	User      meUserJSON `json:"user"`
	CSRFToken string     `json:"csrfToken"`
}

func (a *App) handleMe(w http.ResponseWriter, r *http.Request) {
	info, ok := authFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "not_authenticated")
		return
	}
	writeJSON(w, http.StatusOK, meResponseJSON{
		User: meUserJSON{
			DiscordUserID: info.User.DiscordUserID,
			Username:      info.User.Username,
			Avatar:        info.User.Avatar,
		},
		CSRFToken: info.Session.CSRFToken,
	})
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		if err := a.store.DeleteSession(r.Context(), hashToken(c.Value)); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   a.cfg.SecureCookies,
	})
	w.WriteHeader(http.StatusNoContent)
}
