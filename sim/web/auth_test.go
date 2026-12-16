package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const (
	testStateCookieName   = "wotlksim_oauth_state"
	testSessionCookieName = "wotlksim_session"
)

type fakeOAuth struct {
	identity DiscordIdentity
	guilds   []string
	err      error

	lastCode string
}

func (f *fakeOAuth) AuthCodeURL(state string) string {
	q := url.Values{}
	q.Set("client_id", "fake-client")
	q.Set("state", state)
	return "https://discord.com/oauth2/authorize?" + q.Encode()
}

func (f *fakeOAuth) Exchange(ctx context.Context, code string) (DiscordIdentity, []string, error) {
	f.lastCode = code
	if f.err != nil {
		return DiscordIdentity{}, nil, f.err
	}
	return f.identity, f.guilds, nil
}

func newTestApp(t *testing.T, oauth DiscordOAuthClient) (*App, *http.ServeMux) {
	t.Helper()
	store := openTestStore(t)
	cfg := Config{
		PublicURL:           "https://sim.example.com",
		DiscordClientID:     "fake-client",
		DiscordClientSecret: "fake-secret",
		DiscordGuildID:      "guild-1",
		SessionTTL:          time.Hour,
		SecureCookies:       true,
	}
	app := NewApp(cfg, store, nil, oauth)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	app.now = func() time.Time { return now }
	mux := http.NewServeMux()
	app.RegisterRoutes(mux)
	return app, mux
}

func findCookie(t *testing.T, cookies []*http.Cookie, name string) *http.Cookie {
	t.Helper()
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error JSON %q: %v", rec.Body.String(), err)
	}
	if body.Error == "" {
		t.Fatalf("error JSON missing error field: %q", rec.Body.String())
	}
	return body.Error
}

func createTestSession(t *testing.T, app *App, discordUserID string) (token, csrf string, expires time.Time) {
	t.Helper()
	ctx := context.Background()
	if _, err := app.store.UpsertUser(ctx, discordUserID, "alice", "avatar-hash"); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	var err error
	token, err = generateToken()
	if err != nil {
		t.Fatalf("generateToken: %v", err)
	}
	csrf, err = generateToken()
	if err != nil {
		t.Fatalf("generateToken csrf: %v", err)
	}
	expires = app.now().Add(app.cfg.SessionTTL)
	if err := app.store.CreateSession(ctx, hashToken(token), csrf, discordUserID, expires); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	return token, csrf, expires
}

func TestOAuthLoginRedirectsWithStateCookie(t *testing.T) {
	fake := &fakeOAuth{}
	_, mux := newTestApp(t, fake)

	req := httptest.NewRequest(http.MethodGet, "/auth/discord", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse Location: %v", err)
	}
	if loc.Scheme != "https" || loc.Host != "discord.com" || loc.Path != "/oauth2/authorize" {
		t.Fatalf("unexpected redirect URL %q", loc.String())
	}

	c := findCookie(t, rec.Result().Cookies(), testStateCookieName)
	if c == nil {
		t.Fatal("missing oauth state cookie")
	}
	if c.Value == "" {
		t.Fatal("state cookie value is empty")
	}
	if !c.HttpOnly {
		t.Error("state cookie not HttpOnly")
	}
	if c.SameSite != http.SameSiteLaxMode {
		t.Errorf("state cookie SameSite = %v, want Lax", c.SameSite)
	}
	if !c.Secure {
		t.Error("state cookie not Secure")
	}
	if c.Path != "/" {
		t.Errorf("state cookie Path = %q, want /", c.Path)
	}
	if c.MaxAge != 600 {
		t.Errorf("state cookie MaxAge = %d, want 600", c.MaxAge)
	}
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil || len(raw) != 32 {
		t.Errorf("state is not 32 random bytes raw base64url: %q (err=%v, len=%d)", c.Value, err, len(raw))
	}
	if got := loc.Query().Get("state"); got != c.Value {
		t.Errorf("redirect state = %q, want cookie value %q", got, c.Value)
	}
}

func TestOAuthLoginNotConfigured(t *testing.T) {
	_, mux := newTestApp(t, nil)

	req := httptest.NewRequest(http.MethodGet, "/auth/discord", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if got := decodeError(t, rec); got != "oauth_not_configured" {
		t.Errorf("error = %q, want oauth_not_configured", got)
	}
	if c := findCookie(t, rec.Result().Cookies(), testStateCookieName); c != nil {
		t.Errorf("unexpected state cookie set: %+v", c)
	}
}

func TestOAuthCallbackCreatesSessionAndMeWorks(t *testing.T) {
	fake := &fakeOAuth{
		identity: DiscordIdentity{ID: "1001", Username: "alice", Avatar: "avatar-hash"},
		guilds:   []string{"guild-1", "guild-2"},
	}
	app, mux := newTestApp(t, fake)

	req := httptest.NewRequest(http.MethodGet, "/auth/discord/callback?code=the-code&state=state-123", nil)
	req.AddCookie(&http.Cookie{Name: testStateCookieName, Value: "state-123"})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (body=%q)", rec.Code, rec.Body.String())
	}
	if loc := rec.Header().Get("Location"); loc != "/wotlksim/characters/" {
		t.Fatalf("Location = %q, want /wotlksim/characters/", loc)
	}
	if fake.lastCode != "the-code" {
		t.Errorf("Exchange code = %q, want the-code", fake.lastCode)
	}

	cookies := rec.Result().Cookies()
	sessCookie := findCookie(t, cookies, testSessionCookieName)
	if sessCookie == nil {
		t.Fatal("missing session cookie")
	}
	if sessCookie.Value == "" {
		t.Fatal("session cookie value is empty")
	}
	if !sessCookie.HttpOnly {
		t.Error("session cookie not HttpOnly")
	}
	if sessCookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("session cookie SameSite = %v, want Lax", sessCookie.SameSite)
	}
	if !sessCookie.Secure {
		t.Error("session cookie not Secure")
	}
	if sessCookie.Path != "/" {
		t.Errorf("session cookie Path = %q, want /", sessCookie.Path)
	}
	if sessCookie.MaxAge != int(time.Hour.Seconds()) {
		t.Errorf("session cookie MaxAge = %d, want %d", sessCookie.MaxAge, int(time.Hour.Seconds()))
	}

	stateCookie := findCookie(t, cookies, testStateCookieName)
	if stateCookie == nil {
		t.Fatal("state cookie was not cleared")
	}
	if stateCookie.MaxAge >= 0 || stateCookie.Value != "" {
		t.Errorf("state cookie not cleared: %+v", stateCookie)
	}

	ctx := context.Background()
	u, err := app.store.GetUser(ctx, "1001")
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if u.Username != "alice" || u.Avatar != "avatar-hash" {
		t.Errorf("unexpected user: %+v", u)
	}

	var (
		count     int
		tokenHash string
		csrf      string
		expiresAt int64
	)
	if err := app.store.db.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&count); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if count != 1 {
		t.Fatalf("session count = %d, want 1", count)
	}
	if err := app.store.db.QueryRow(`SELECT token_hash, csrf_token, expires_at FROM sessions`).
		Scan(&tokenHash, &csrf, &expiresAt); err != nil {
		t.Fatalf("query session: %v", err)
	}
	wantHash := hashToken(sessCookie.Value)
	if tokenHash != wantHash {
		t.Errorf("stored token_hash = %q, want %q", tokenHash, wantHash)
	}
	if tokenHash == sessCookie.Value {
		t.Error("session token stored in plaintext")
	}
	if len(tokenHash) != 64 {
		t.Errorf("token_hash length = %d, want 64 hex chars", len(tokenHash))
	}
	wantExpires := app.now().Add(app.cfg.SessionTTL)
	if expiresAt != wantExpires.UnixMilli() {
		t.Errorf("expires_at = %d, want %d", expiresAt, wantExpires.UnixMilli())
	}
	sess, err := app.store.GetSession(ctx, wantHash, app.now())
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if sess.DiscordUserID != "1001" || sess.CSRFToken != csrf || !sess.ExpiresAt.Equal(wantExpires) {
		t.Errorf("unexpected session: %+v", sess)
	}

	meReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	meReq.AddCookie(sessCookie)
	meRec := httptest.NewRecorder()
	mux.ServeHTTP(meRec, meReq)

	if meRec.Code != http.StatusOK {
		t.Fatalf("/api/me status = %d, want 200 (body=%q)", meRec.Code, meRec.Body.String())
	}
	var me struct {
		User struct {
			DiscordUserID string `json:"discordUserId"`
			Username      string `json:"username"`
			Avatar        string `json:"avatar"`
		} `json:"user"`
		CSRFToken string `json:"csrfToken"`
	}
	if err := json.Unmarshal(meRec.Body.Bytes(), &me); err != nil {
		t.Fatalf("decode /api/me: %v (body=%q)", err, meRec.Body.String())
	}
	if me.User.DiscordUserID != "1001" || me.User.Username != "alice" || me.User.Avatar != "avatar-hash" {
		t.Errorf("unexpected /api/me user: %+v", me.User)
	}
	if me.CSRFToken == "" {
		t.Error("/api/me csrfToken is empty")
	}
	if me.CSRFToken != csrf {
		t.Errorf("/api/me csrfToken = %q, want %q", me.CSRFToken, csrf)
	}
	rawCSRF, err := base64.RawURLEncoding.DecodeString(me.CSRFToken)
	if err != nil || len(rawCSRF) != 32 {
		t.Errorf("csrf token is not 32 random bytes raw base64url: %q (err=%v, len=%d)", me.CSRFToken, err, len(rawCSRF))
	}
}

func TestOAuthCallbackRejectsBadStateAndGuild(t *testing.T) {
	t.Run("wrong state", func(t *testing.T) {
		fake := &fakeOAuth{identity: DiscordIdentity{ID: "1001", Username: "alice"}, guilds: []string{"guild-1"}}
		app, mux := newTestApp(t, fake)
		req := httptest.NewRequest(http.MethodGet, "/auth/discord/callback?code=the-code&state=wrong", nil)
		req.AddCookie(&http.Cookie{Name: testStateCookieName, Value: "expected"})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
		if got := decodeError(t, rec); got != "invalid_state" {
			t.Errorf("error = %q, want invalid_state", got)
		}
		assertNoSessions(t, app, rec.Result().Cookies())
		if fake.lastCode != "" {
			t.Errorf("Exchange called with %q despite bad state", fake.lastCode)
		}
	})

	t.Run("missing state cookie", func(t *testing.T) {
		fake := &fakeOAuth{identity: DiscordIdentity{ID: "1001", Username: "alice"}, guilds: []string{"guild-1"}}
		_, mux := newTestApp(t, fake)
		req := httptest.NewRequest(http.MethodGet, "/auth/discord/callback?code=the-code&state=expected", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
		if got := decodeError(t, rec); got != "invalid_state" {
			t.Errorf("error = %q, want invalid_state", got)
		}
	})

	t.Run("missing code", func(t *testing.T) {
		fake := &fakeOAuth{identity: DiscordIdentity{ID: "1001", Username: "alice"}, guilds: []string{"guild-1"}}
		app, mux := newTestApp(t, fake)
		req := httptest.NewRequest(http.MethodGet, "/auth/discord/callback?state=state-123", nil)
		req.AddCookie(&http.Cookie{Name: testStateCookieName, Value: "state-123"})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
		assertNoSessions(t, app, rec.Result().Cookies())
	})

	t.Run("not in guild", func(t *testing.T) {
		fake := &fakeOAuth{
			identity: DiscordIdentity{ID: "1001", Username: "alice", Avatar: "av"},
			guilds:   []string{"guild-2", "guild-3"},
		}
		app, mux := newTestApp(t, fake)
		req := httptest.NewRequest(http.MethodGet, "/auth/discord/callback?code=the-code&state=state-123", nil)
		req.AddCookie(&http.Cookie{Name: testStateCookieName, Value: "state-123"})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (body=%q)", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("Content-Type = %q, want text/html", ct)
		}
		if !strings.Contains(rec.Body.String(), "not_in_guild") {
			t.Errorf("body doesn't mention not_in_guild: %q", rec.Body.String())
		}
		assertNoSessions(t, app, rec.Result().Cookies())
		if _, err := app.store.GetUser(context.Background(), "1001"); !errors.Is(err, ErrNotFound) {
			t.Errorf("GetUser error = %v, want ErrNotFound (user must not be created)", err)
		}
	})

	t.Run("exchange error", func(t *testing.T) {
		fake := &fakeOAuth{err: errors.New("discord unavailable")}
		app, mux := newTestApp(t, fake)
		req := httptest.NewRequest(http.MethodGet, "/auth/discord/callback?code=the-code&state=state-123", nil)
		req.AddCookie(&http.Cookie{Name: testStateCookieName, Value: "state-123"})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadGateway {
			t.Fatalf("status = %d, want 502", rec.Code)
		}
		if got := decodeError(t, rec); got != "oauth_failed" {
			t.Errorf("error = %q, want oauth_failed", got)
		}
		assertNoSessions(t, app, rec.Result().Cookies())
	})
}

func TestOAuthCallbackWithoutConfiguredGuildCreatesSession(t *testing.T) {
	fake := &fakeOAuth{
		identity: DiscordIdentity{ID: "1001", Username: "alice", Avatar: "avatar-hash"},
		guilds:   nil,
	}
	app, mux := newTestApp(t, fake)
	app.cfg.DiscordGuildID = ""

	req := httptest.NewRequest(http.MethodGet, "/auth/discord/callback?code=the-code&state=state-123", nil)
	req.AddCookie(&http.Cookie{Name: testStateCookieName, Value: "state-123"})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (body=%q)", rec.Code, rec.Body.String())
	}
	if loc := rec.Header().Get("Location"); loc != "/wotlksim/characters/" {
		t.Errorf("Location = %q, want /wotlksim/characters/", loc)
	}
	if c := findCookie(t, rec.Result().Cookies(), testSessionCookieName); c == nil || c.Value == "" {
		t.Errorf("missing session cookie: %+v", c)
	}
	var count int
	if err := app.store.db.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&count); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if count != 1 {
		t.Fatalf("session count = %d, want 1", count)
	}
}

func assertNoSessions(t *testing.T, app *App, cookies []*http.Cookie) {
	t.Helper()
	var count int
	if err := app.store.db.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&count); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if count != 0 {
		t.Errorf("session count = %d, want 0", count)
	}
	if c := findCookie(t, cookies, testSessionCookieName); c != nil && c.MaxAge >= 0 {
		t.Errorf("unexpected session cookie set: %+v", c)
	}
}

func TestRequireAuthAndLogout(t *testing.T) {
	fake := &fakeOAuth{}
	app, mux := newTestApp(t, fake)
	ctx := context.Background()

	doMe := func(cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec := doMe(nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("/api/me without cookie status = %d, want 401", rec.Code)
	}
	if got := decodeError(t, rec); got != "not_authenticated" {
		t.Errorf("error = %q, want not_authenticated", got)
	}

	rec = doMe(&http.Cookie{Name: testSessionCookieName, Value: "unknown-token"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("/api/me with bad token status = %d, want 401", rec.Code)
	}
	if got := decodeError(t, rec); got != "not_authenticated" {
		t.Errorf("error = %q, want not_authenticated", got)
	}

	// Expired session.
	if _, err := app.store.UpsertUser(ctx, "expired-user", "old", ""); err != nil {
		t.Fatalf("UpsertUser expired: %v", err)
	}
	expiredToken, err := generateToken()
	if err != nil {
		t.Fatalf("generateToken: %v", err)
	}
	if err := app.store.CreateSession(ctx, hashToken(expiredToken), "csrf", "expired-user", app.now().Add(-time.Minute)); err != nil {
		t.Fatalf("CreateSession expired: %v", err)
	}
	rec = doMe(&http.Cookie{Name: testSessionCookieName, Value: expiredToken})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("/api/me with expired session status = %d, want 401", rec.Code)
	}

	token, csrf, _ := createTestSession(t, app, "1001")
	sessionCookie := &http.Cookie{Name: testSessionCookieName, Value: token}

	rec = doMe(sessionCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/me with valid session status = %d, want 200 (body=%q)", rec.Code, rec.Body.String())
	}

	logout := func(headerCSRF string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
		req.AddCookie(sessionCookie)
		if headerCSRF != "" {
			req.Header.Set("X-CSRF-Token", headerCSRF)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec = logout("")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("logout without CSRF status = %d, want 403", rec.Code)
	}
	if got := decodeError(t, rec); got != "invalid_csrf" {
		t.Errorf("error = %q, want invalid_csrf", got)
	}
	if rec = doMe(sessionCookie); rec.Code != http.StatusOK {
		t.Fatalf("/api/me after rejected logout status = %d, want 200", rec.Code)
	}

	rec = logout(csrf)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout with CSRF status = %d, want 204 (body=%q)", rec.Code, rec.Body.String())
	}
	clearCookie := findCookie(t, rec.Result().Cookies(), testSessionCookieName)
	if clearCookie == nil {
		t.Fatal("logout did not send session clear cookie")
	}
	if clearCookie.MaxAge >= 0 || clearCookie.Value != "" {
		t.Errorf("session cookie not cleared: %+v", clearCookie)
	}

	if _, err := app.store.GetSession(ctx, hashToken(token), app.now()); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetSession after logout error = %v, want ErrNotFound", err)
	}

	rec = doMe(sessionCookie)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("/api/me after logout status = %d, want 401", rec.Code)
	}
	if got := decodeError(t, rec); got != "not_authenticated" {
		t.Errorf("error = %q, want not_authenticated", got)
	}
}

func TestCSRFMiddleware(t *testing.T) {
	fake := &fakeOAuth{}
	app, _ := newTestApp(t, fake)
	token, csrf, _ := createTestSession(t, app, "1001")

	var gotAuth authInfo
	var gotOK bool
	protected := app.requireAuth(app.requireCSRF(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotOK = authFromContext(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /protected", protected)

	doPost := func(cookie *http.Cookie, csrfHeader string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/protected", nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if csrfHeader != "" {
			req.Header.Set("X-CSRF-Token", csrfHeader)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	cookie := &http.Cookie{Name: testSessionCookieName, Value: token}

	rec := doPost(cookie, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF header status = %d, want 403", rec.Code)
	}
	if got := decodeError(t, rec); got != "invalid_csrf" {
		t.Errorf("error = %q, want invalid_csrf", got)
	}

	rec = doPost(cookie, "wrong-token")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong CSRF header status = %d, want 403", rec.Code)
	}
	if got := decodeError(t, rec); got != "invalid_csrf" {
		t.Errorf("error = %q, want invalid_csrf", got)
	}

	rec = doPost(nil, csrf)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session status = %d, want 401", rec.Code)
	}
	if got := decodeError(t, rec); got != "not_authenticated" {
		t.Errorf("error = %q, want not_authenticated", got)
	}

	rec = doPost(cookie, csrf)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("correct CSRF header status = %d, want 204 (body=%q)", rec.Code, rec.Body.String())
	}
	if !gotOK {
		t.Fatal("handler did not find authInfo in context")
	}
	if gotAuth.User.DiscordUserID != "1001" || gotAuth.Session.CSRFToken != csrf {
		t.Errorf("unexpected authInfo: %+v", gotAuth)
	}
}
