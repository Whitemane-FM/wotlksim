package main

import (
	"bytes"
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
	mux.HandleFunc("GET /auth/discord", a.handleDiscordLogin)
	mux.HandleFunc("GET /auth/discord/callback", a.handleDiscordCallback)
	mux.HandleFunc("GET /api/me", discardAuth(a.requireAuth(a.handleMe)))
	mux.HandleFunc("GET /api/specs", discardAuth(a.requireAuth(a.handleListSpecs)))
	mux.HandleFunc("POST /api/auth/logout", discardAuth(a.requireAuth(a.requireCSRF(a.handleLogout))))
	mux.HandleFunc("GET /api/characters", discardAuth(a.requireAuth(a.handleListCharacters)))
	mux.HandleFunc("POST /api/characters/import", discardAuth(a.requireAuth(a.requireCSRF(a.handleImportCharacter))))
	mux.HandleFunc("GET /api/characters/{id}", discardAuth(a.requireAuth(a.handleGetCharacter)))
	mux.HandleFunc("PUT /api/characters/{id}/profile", discardAuth(a.requireAuth(a.requireCSRF(a.handleUpdateCharacterProfile))))
	mux.HandleFunc("POST /api/characters/{id}/default", discardAuth(a.requireAuth(a.requireCSRF(a.handleSetDefaultCharacter))))
	mux.HandleFunc("PUT /api/characters/{id}/spec", discardAuth(a.requireAuth(a.requireCSRF(a.handleChangeCharacterSpec))))
	mux.HandleFunc("DELETE /api/characters/{id}", discardAuth(a.requireAuth(a.requireCSRF(a.handleDeleteCharacter))))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(v); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("{\"error\":\"internal_error\"}\n"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(r.Body).Decode(v)
}
