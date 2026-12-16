package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

type DiscordIdentity struct {
	ID       string
	Username string
	Avatar   string
}

type DiscordOAuthClient interface {
	AuthCodeURL(state string) string
	Exchange(ctx context.Context, code string) (DiscordIdentity, []string, error)
}

// newDiscordOAuth is a temporary placeholder until Task 2 adds the real
// Discord OAuth implementation in discord_oauth.go.
func newDiscordOAuth(cfg Config) DiscordOAuthClient {
	return nil
}

type App struct {
	cfg   Config
	store *Store
	chars *CharacterService
	oauth DiscordOAuthClient
	now   func() time.Time
}

func NewApp(cfg Config, store *Store, chars *CharacterService, oauth DiscordOAuthClient) *App {
	return &App{
		cfg:   cfg,
		store: store,
		chars: chars,
		oauth: oauth,
		now:   time.Now,
	}
}

func (a *App) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(r.Body).Decode(v)
}
