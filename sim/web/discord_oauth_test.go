package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestDiscordOAuthAuthCodeURL(t *testing.T) {
	cfg := Config{
		PublicURL:           "https://sim.example.com/",
		DiscordClientID:     "cid-123",
		DiscordClientSecret: "secret-456",
	}
	oauth := newDiscordOAuth(cfg)
	if oauth == nil {
		t.Fatal("newDiscordOAuth returned nil with credentials set")
	}

	got := oauth.AuthCodeURL("state-xyz")
	if !strings.HasPrefix(got, "https://discord.com/oauth2/authorize?") {
		t.Fatalf("AuthCodeURL = %q, want discord authorize URL", got)
	}
	if !strings.Contains(got, "scope=identify%20guilds") {
		t.Errorf("AuthCodeURL = %q, want literal scope=identify%%20guilds", got)
	}
	u, err := url.Parse(got)
	if err != nil {
		t.Fatalf("parse AuthCodeURL: %v", err)
	}
	q := u.Query()
	checks := map[string]string{
		"client_id":     "cid-123",
		"redirect_uri":  "https://sim.example.com/auth/discord/callback",
		"response_type": "code",
		"scope":         "identify guilds",
		"state":         "state-xyz",
	}
	for key, want := range checks {
		if got := q.Get(key); got != want {
			t.Errorf("query %s = %q, want %q", key, got, want)
		}
	}

	impl, ok := oauth.(*discordOAuth)
	if !ok {
		t.Fatalf("newDiscordOAuth returned %T, want *discordOAuth", oauth)
	}
	if impl.apiBase != "https://discord.com/api" {
		t.Errorf("default apiBase = %q, want https://discord.com/api", impl.apiBase)
	}
}

func TestDiscordOAuthNilWithoutCredentials(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
	}{
		{"empty", Config{PublicURL: "https://sim.example.com"}},
		{"missing secret", Config{PublicURL: "https://sim.example.com", DiscordClientID: "cid"}},
		{"missing client id", Config{PublicURL: "https://sim.example.com", DiscordClientSecret: "secret"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if oauth := newDiscordOAuth(tc.cfg); oauth != nil {
				t.Fatalf("newDiscordOAuth(%+v) = %#v, want nil", tc.cfg, oauth)
			}
		})
	}
}

func TestDiscordOAuthExchange(t *testing.T) {
	var (
		mu               sync.Mutex
		hits             []string
		formValues       url.Values
		tokenContentType string
		meAuth           string
		guildsAuth       string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.Method+" "+r.URL.Path)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/oauth2/token":
			if r.Method != http.MethodPost {
				http.Error(w, "method", http.StatusMethodNotAllowed)
				return
			}
			if err := r.ParseForm(); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			mu.Lock()
			formValues = r.PostForm
			tokenContentType = r.Header.Get("Content-Type")
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "tok-123",
				"token_type":   "Bearer",
				"expires_in":   604800,
			})
		case "/users/@me":
			if r.Method != http.MethodGet {
				http.Error(w, "method", http.StatusMethodNotAllowed)
				return
			}
			mu.Lock()
			meAuth = r.Header.Get("Authorization")
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "42",
				"username": "bob",
				"avatar":   "avhash",
			})
		case "/users/@me/guilds":
			if r.Method != http.MethodGet {
				http.Error(w, "method", http.StatusMethodNotAllowed)
				return
			}
			mu.Lock()
			guildsAuth = r.Header.Get("Authorization")
			mu.Unlock()
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "guild-1", "name": "Guild One"},
				{"id": "guild-2", "name": "Guild Two"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := Config{
		PublicURL:           "https://sim.example.com",
		DiscordClientID:     "cid-123",
		DiscordClientSecret: "secret-456",
	}
	oauth := newDiscordOAuthWithBase(cfg, srv.URL)
	identity, guilds, err := oauth.Exchange(context.Background(), "auth-code-1")
	if err != nil {
		t.Fatalf("Exchange: %v", err)
	}

	if identity.ID != "42" || identity.Username != "bob" || identity.Avatar != "avhash" {
		t.Errorf("identity = %+v, want {42 bob avhash}", identity)
	}
	if len(guilds) != 2 || guilds[0] != "guild-1" || guilds[1] != "guild-2" {
		t.Errorf("guilds = %v, want [guild-1 guild-2]", guilds)
	}

	if !strings.HasPrefix(tokenContentType, "application/x-www-form-urlencoded") {
		t.Errorf("token Content-Type = %q, want application/x-www-form-urlencoded", tokenContentType)
	}
	wantForm := map[string]string{
		"client_id":     "cid-123",
		"client_secret": "secret-456",
		"grant_type":    "authorization_code",
		"code":          "auth-code-1",
		"redirect_uri":  "https://sim.example.com/auth/discord/callback",
	}
	for key, want := range wantForm {
		if got := formValues.Get(key); got != want {
			t.Errorf("form %s = %q, want %q", key, got, want)
		}
	}
	if meAuth != "Bearer tok-123" {
		t.Errorf("/users/@me Authorization = %q, want Bearer tok-123", meAuth)
	}
	if guildsAuth != "Bearer tok-123" {
		t.Errorf("/users/@me/guilds Authorization = %q, want Bearer tok-123", guildsAuth)
	}
	if len(hits) != 3 {
		t.Errorf("hits = %v, want 3 requests", hits)
	}
}

func TestDiscordOAuthExchangeErrors(t *testing.T) {
	cases := []struct {
		name    string
		handler func(w http.ResponseWriter, r *http.Request)
	}{
		{
			name: "token endpoint error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/oauth2/token" {
					http.Error(w, "invalid_grant", http.StatusBadRequest)
					return
				}
				http.NotFound(w, r)
			},
		},
		{
			name: "token response missing access_token",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/oauth2/token" {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"token_type":"Bearer"}`))
					return
				}
				http.NotFound(w, r)
			},
		},
		{
			name: "user endpoint error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/oauth2/token":
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"access_token":"tok"}`))
				default:
					http.Error(w, "boom", http.StatusInternalServerError)
				}
			},
		},
		{
			name: "guilds endpoint error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/oauth2/token":
					_, _ = w.Write([]byte(`{"access_token":"tok"}`))
				case "/users/@me":
					_, _ = w.Write([]byte(`{"id":"42","username":"bob"}`))
				default:
					http.Error(w, "unauthorized", http.StatusUnauthorized)
				}
			},
		},
	}

	cfg := Config{
		PublicURL:           "https://sim.example.com",
		DiscordClientID:     "cid-123",
		DiscordClientSecret: "secret-456",
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(tc.handler))
			defer srv.Close()
			oauth := newDiscordOAuthWithBase(cfg, srv.URL)
			if _, _, err := oauth.Exchange(context.Background(), "auth-code"); err == nil {
				t.Fatal("Exchange succeeded, want error")
			}
		})
	}
}
