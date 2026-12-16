# Self-hosted Guild Sim — Auth, API and Web UI Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Udostępnić backend z Planu 2 przez bezpieczne API HTTP (logowanie Discord OAuth2, sesje, CSRF, własność postaci), dodać dashboard „Moje postaci” oraz tryb postaci w pełnym istniejącym UI symulatora (wczytywanie profilu z serwera i auto-zapis).

**Architecture:** Nowe pliki w pakiecie `main` katalogu `sim/web` (obok store’a i serwisów z Planu 2) rejestrują trasy `/auth/*`, `/api/*`, `/healthz` na `http.ServeMux` używanym przez istniejący serwer statyczny. Frontend to nowa strona Vite `ui/characters/` (generowana z `ui/index_template.html`) + rozszerzenie `IndividualSimUI` o tryb `?character=<id>`.

**Tech Stack:** Go 1.23 (`net/http` z wzorcami metod od 1.22, `net/http/httptest`), Discord OAuth2 (REST przez `net/http`), TypeScript + Vite 3 + istniejące `ui/core/proto`.

**Spec:** `docs/superpowers/specs/2026-12-16-guild-sim-discord-bot-design.md`

## Global Constraints

- Wymagane taski 1–7 z Planu 2 (`docs/superpowers/plans/2026-12-16-selfhost-server-core.md`) — korzystamy z ich typów i funkcji bez zmiany nazw.
- Ciasteczka sesji: `HttpOnly`, `SameSite=Lax`, `Secure` gdy `PUBLIC_URL` zaczyna się od `https://`, `Path=/`; hasło/token OAuth tylko z env.
- Każde mutujące `/api/*` (poza loginem/callbackiem) wymaga nagłówka `X-CSRF-Token` zgodnego z sesją; każde `/api/characters*` wymaga sesji i filtruje po `owner_discord_id`; cudza postać = HTTP 404.
- Strona dashboardu pod `/wotlksim/characters/`; pełny symulator postaci pod istniejącą ścieżką `/wotlksim/<spec>/?character=<id>`.
- Zwykłe strony `/wotlksim/<spec>/` bez parametru `character` zachowują dotychczasowe działanie (localStorage, link import/export).
- Nie zmieniamy protokołów symulacji (`/raidSim`, `/statWeights`, `/raidSimAsync`, `/statWeightsAsync`, `/computeStats`, `/bulkSimAsync`, `/version`).

## Review Focus

- OAuth: callback z cudzym/przestarzałym `state`, kod niewymienialny, użytkownik spoza `DISCORD_GUILD_ID` — brak sesji, czytelny błąd; brak otwartego redirectu.
- Sesja: ciasteczko `HttpOnly`/`SameSite=Lax`/`Secure` zgodnie z `PUBLIC_URL`; wylogowanie unieważnia sesję; brak CSRF blokuje mutacje (403).
- Własność: użytkownik B nie może odczytać/zapisać/zmienić specu/ustawić domyślnej/usunąć postaci użytkownika A (zawsze 404).
- Tryb postaci w UI: wejście na zły spec URL przekierowuje na właściwy; brak sesji kieruje do logowania; profil z serwera nadpisuje localStorage; zmiany zapisują się z debounce i przeżywają odświeżenie; zwykły tryb bez `?character` działa jak wcześniej.
- Import z dashboardu: niepoprawny JSON pokazuje błąd bez psucia listy; udany import odświeża listę i oznacza pierwszą postać jako domyślną.

---

### Task 1: Konfiguracja serwera, szkielet App i wpięcie tras w `main.go`

**Files:**
- Create: `sim/web/config.go`, `sim/web/app.go`
- Modify: `sim/web/main.go`
- Modify: `makefile` (target `devserver` i pozostałe budowy `./sim/web/main.go` → `./sim/web`; `devserver` z `--tags=with_db`; cele release też `./sim/web`)
- Modify: `.gitignore` (dodaj `/data/`)
- Test: `sim/web/config_test.go`, `sim/web/app_test.go`

**Interfaces:**
- Produces:

```go
type Config struct {
	PublicURL           string
	Host                string
	DataDir             string
	DiscordClientID     string
	DiscordClientSecret string
	DiscordBotToken     string
	DiscordGuildID      string
	SimWorkers          int
	SecureCookies       bool
	SessionTTL          time.Duration
}

func LoadConfig(getenv func(string) string) (Config, error)
func (c Config) DBPath() string // filepath.Join(c.DataDir, "wotlksim.db")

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
	cfg    Config
	store  *Store
	chars  *CharacterService
	oauth  DiscordOAuthClient
	now    func() time.Time
}

func NewApp(cfg Config, store *Store, chars *CharacterService, oauth DiscordOAuthClient) *App
func (a *App) RegisterRoutes(mux *http.ServeMux)
func writeJSON(w http.ResponseWriter, status int, v any)
func writeError(w http.ResponseWriter, status int, code string)
func readJSON(r *http.Request, v any) error
```

- `LoadConfig` (env przez `getenv`, brak wartości = ""):
  - `PUBLIC_URL` default `http://localhost:3333`; musi być absolutnym URL http/https; zapisujemy bez końcowego `/`.
  - `HOST` default `localhost:3333`.
  - `DATA_DIR` default `./data`.
  - `DISCORD_CLIENT_ID`, `DISCORD_CLIENT_SECRET`, `DISCORD_BOT_TOKEN`, `DISCORD_GUILD_ID` (opcjonalne, ale `DISCORD_BOT_TOKEN` i `DISCORD_GUILD_ID` muszą być podane razem albo oba puste).
  - `SIM_WORKERS` default `1`; liczba całkowita >= 1.
  - `SESSION_TTL_HOURS` default `720`; liczba całkowita >= 1; `Config.SessionTTL = hours * time.Hour`.
  - `Config.SecureCookies = strings.HasPrefix(c.PublicURL, "https://")`.
- `App.RegisterRoutes`: rejestruje `GET /healthz` → 200 `text/plain` `ok` (na razie; kolejne taski dopiszą auth/API). Używa `mux.HandleFunc("GET /healthz", ...)`.
- `main.go`: w `main()` po `flag.Parse()` (ale przed `s.runServer`): `cfg, err := LoadConfig(os.Getenv)`; `log.Fatalf` przy błędzie; utwórz katalog `cfg.DataDir`; `store, err := OpenStore(cfg.DBPath())`; `defer store.Close()`; `catalog, err := LoadSpecDefaults()`; `chars := NewCharacterService(store, catalog)`; `oauth := newDiscordOAuth(cfg)` (funkcja z Taska 2; do czasu jego dodania w tym tasku można użyć `var oauth DiscordOAuthClient` = nil); `app := NewApp(cfg, store, chars, oauth)`; `app.RegisterRoutes(http.DefaultServeMux)`; domyślny host flagi `--host` ustaw z `cfg.Host`; żeby nie tworzyć `data/` w testach/`main_test.go`, nic nie zmieniamy w `runServer` ani sygnaturze. Kolejka symulacji i bot dołączą w Planie 4 (w tym tasku nie twórz nieużywanych pól).
- `makefile`: `devserver` → `go build --tags=with_db -o wowsimwotlk ./sim/web`; inne wystąpienia `./sim/web/main.go` → `./sim/web` (build release/winlib itp.; `--tags=with_db` dotyczy `devserver`).

- [ ] **Step 1: Testy `config_test.go` i `app_test.go`**

- `TestLoadConfigDefaults`: pusty getenv → `PublicURL == "http://localhost:3333"`, `Host == "localhost:3333"`, `DataDir == "./data"`, `SimWorkers == 1`, `SessionTTL == 720h`, `SecureCookies == false`.
- `TestLoadConfigValidation`: zły `PUBLIC_URL` (`"localhost:3333"`, `"ftp://x"`), `SIM_WORKERS=0`, `SESSION_TTL_HOURS=abc`, sam `DISCORD_BOT_TOKEN` bez guild → błędy; `https://sim.example.com/` → `SecureCookies == true`, `PublicURL` bez końcowego `/`; `DISCORD_BOT_TOKEN` + `DISCORD_GUILD_ID` razem → ok.
- `TestAppHealthz`: `app.RegisterRoutes(mux)`; `httptest.NewRecorder` + `GET /healthz` → 200, body `ok`.

- [ ] **Step 2: Uruchom testy — FAIL**

Run: `go test --tags=with_db ./sim/web -run 'TestLoadConfig|TestAppHealthz' -v`
Expected: FAIL.

- [ ] **Step 3: Zaimplementuj `config.go`, `app.go`, zmiany w `main.go`, `makefile`, `.gitignore`**

`main.go`: uwaga na istniejące flagi `--usefs`, `--host`, `--launch`, `--sim`, `--wasm`, `--nvc`; nie usuwaj ich. `newDiscordOAuth(cfg)` w Tasku 2; jeśli implementujesz ten task przed Taskiem 2, zdefiniuj tymczasowo `func newDiscordOAuth(cfg Config) DiscordOAuthClient { return nil }` w `app.go` i nadpisz w Tasku 2 (albo zrób Task 2 bezpośrednio po tym).

- [ ] **Step 4: Testy PASS + sprawdź budowę binarki**

Run: `go test --tags=with_db ./sim/web -run 'TestLoadConfig|TestAppHealthz' -v`
Run: `go build --tags=with_db -o wowsimwotlk ./sim/web`
Expected: PASS, binarka zbudowana.

- [ ] **Step 5: Commit**

```bash
git add sim/web/config.go sim/web/app.go sim/web/config_test.go sim/web/app_test.go sim/web/main.go makefile .gitignore
git commit -m "feat(server): add env config, app skeleton and health endpoint"
```

---

### Task 2: Discord OAuth2, sesje i CSRF

**Files:**
- Create: `sim/web/auth.go`, `sim/web/discord_oauth.go`
- Test: `sim/web/auth_test.go`, `sim/web/discord_oauth_test.go`

**Interfaces:**
- Consumes: `App`, `Config`, `DiscordOAuthClient`, `DiscordIdentity` (Task 1); `Store` (`UpsertUser`, `CreateSession`, `GetSession`, `DeleteSession`) z Planu 2.
- Produces:

```go
func newDiscordOAuth(cfg Config) DiscordOAuthClient // nil gdy brak DISCORD_CLIENT_ID/SECRET
func generateToken() (string, error) // 32 losowe bajty base64.RawURLEncoding
func hashToken(token string) string  // hex(sha256(token))

// kontekst sesji:
type authInfo struct {
	User    User
	Session Session
}

func (a *App) requireAuth(next http.HandlerFunc) http.HandlerFunc
func (a *App) requireCSRF(next http.HandlerFunc) http.HandlerFunc
func discardAuth(next http.HandlerFunc) http.HandlerFunc // dla tras auth/login
```

- Realny klient `discordOAuth` w `discord_oauth.go`: `AuthCodeURL(state)` → `https://discord.com/oauth2/authorize?client_id=...&redirect_uri=<PUBLIC_URL>/auth/discord/callback&response_type=code&scope=identify%20guilds&state=<state>`; `Exchange`: POST `https://discord.com/api/oauth2/token` (form: `client_id`, `client_secret`, `grant_type=authorization_code`, `code`, `redirect_uri`) → access_token; GET `/api/users/@me` (Bearer) → id/username/avatar; GET `/api/users/@me/guilds` (Bearer) → lista ID gildii. Dla testów `discordOAuth` ma pole `apiBase string` (default `https://discord.com/api`) i konstruktor `newDiscordOAuthWithBase(cfg, apiBase)`.
- `App.RegisterRoutes` dodaje:
  - `GET /auth/discord` → `a.handleDiscordLogin`
  - `GET /auth/discord/callback` → `a.handleDiscordCallback`
  - `GET /api/me` → `discardAuth(a.requireAuth(a.handleMe))`
  - `POST /api/auth/logout` → `discardAuth(a.requireAuth(a.requireCSRF(a.handleLogout)))`
- `handleDiscordLogin`: jeśli `a.oauth == nil` → 503 `oauth_not_configured`; wygeneruj `state` (32 losowe bajty base64url); ustaw cookie `wotlksim_oauth_state` (HttpOnly, SameSite=Lax, Secure=cfg.SecureCookies, Path=/, MaxAge 600); `http.Redirect(w, r, a.oauth.AuthCodeURL(state), http.StatusFound)`.
- `handleDiscordCallback`: odczytaj cookie `wotlksim_oauth_state` i `r.URL.Query().Get("state")`; brak/różne → 400 `invalid_state`; `code` puste → 400; `a.oauth.Exchange(r.Context(), code)` błąd → 502 `oauth_failed`; jeśli `cfg.DiscordGuildID` nie jest na liście gildii → 403 `not_in_guild` (czytelny tekst HTML); `a.store.UpsertUser(ctx, id.ID, id.Username, id.Avatar)`; `token,_ := generateToken()`, `csrf,_ := generateToken()`; zapisz sesję `CreateSession(ctx, hashToken(token), csrf, id.ID, a.now().Add(cfg.SessionTTL))`; ustaw cookie `wotlksim_session` z tokenem (HttpOnly, SameSite=Lax, Secure=cfg.SecureCookies, Path=/, MaxAge=int(cfg.SessionTTL.Seconds())); usuń cookie stanu; redirect 303 na `/wotlksim/characters/`.
- `requireAuth`: brak cookie / zły token / wygasła sesja → 401 JSON `{"error":"not_authenticated"}`; w przeciwnym razie pobierz usera (`GetUser`) i wstaw `authInfo` do kontekstu (`context.WithValue` z prywatnym typem klucza); helper `authFromContext(ctx) (authInfo, bool)`.
- `requireCSRF`: nagłówek `X-CSRF-Token` musi być równy `authInfo.Session.CSRFToken` (porównanie stałoczasowe); inaczej 403 `{"error":"invalid_csrf"}`.
- `handleMe`: 200 `{"user":{"discordUserId":...,"username":...,"avatar":...},"csrfToken":"..."}`.
- `handleLogout`: `DeleteSession(hashToken(cookie))`, wyczyść cookie (`MaxAge: -1`), 204.

- [ ] **Step 1: Napisz testy**

`sim/web/auth_test.go` (użyj `newTestApp` z temp store, `fakeOAuth` implementującym `DiscordOAuthClient`, cfg z `DiscordGuildID: "guild-1"`, `PublicURL: "https://sim.example.com"`, `SessionTTL: time.Hour`, `SecureCookies: true`, stały `now`):
- `TestOAuthLoginRedirectsWithStateCookie`: GET `/auth/discord` → 302 na URL z `state=...`, cookie `wotlksim_oauth_state` HttpOnly/Lax/Secure, MaxAge 600.
- `TestOAuthCallbackCreatesSessionAndMeWorks`: ustaw cookie stanu, GET callback z pasującym state i kodem → 303 na `/wotlksim/characters/`; cookie `wotlksim_session` HttpOnly/Lax/Secure; użytkownik w DB; następnie GET `/api/me` z tym cookie → 200 z `csrfToken` i danymi usera; sesja w DB ma hash tokenu (nie plaintext) i poprawny `expires_at`.
- `TestOAuthCallbackRejectsBadStateAndGuild`: zły state → 400; użytkownik bez gildii `guild-1` → 403 i brak sesji; `Exchange` error → 502.
- `TestRequireAuthAndLogout`: `/api/me` bez cookie → 401; logout bez CSRF → 403; logout z poprawnym CSRF → 204 i ponowne `/api/me` → 401.
- `TestCSRFMiddleware`: handler chroniony `requireCSRF` odrzuca brak/zły nagłówek (403 `invalid_csrf`), akceptuje poprawny.

`sim/web/discord_oauth_test.go`: `httptest.Server` udające `/oauth2/token`, `/users/@me`, `/users/@me/guilds`; sprawdź, że `Exchange` wysyła poprawne pola formularza i zwraca identity + listę gildii; `AuthCodeURL` zawiera client_id, redirect_uri, scope i state.

- [ ] **Step 2: Uruchom testy — FAIL**

Run: `go test --tags=with_db ./sim/web -run 'TestOAuth|TestRequireAuth|TestCSRF|TestDiscordOAuth' -v`
Expected: FAIL.

- [ ] **Step 3: Zaimplementuj `auth.go` i `discord_oauth.go`**

Porównuj CSRF przez `subtle.ConstantTimeCompare`. Cookie `SameSite: http.SameSiteLaxMode`. `newDiscordOAuth` zwraca `nil` gdy brak client ID/secret; App z `oauth == nil` nadal startuje (login zwraca 503). W `main.go` podmień wywołanie na właściwe `newDiscordOAuth(cfg)` jeśli Task 1 użył placeholdera.

- [ ] **Step 4: Uruchom testy — PASS**

Run: `go test --tags=with_db ./sim/web -run 'TestOAuth|TestRequireAuth|TestCSRF|TestDiscordOAuth' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add sim/web/auth.go sim/web/discord_oauth.go sim/web/auth_test.go sim/web/discord_oauth_test.go sim/web/app.go
git commit -m "feat(server): add Discord OAuth2 login, server-side sessions and CSRF protection"
```

---

### Task 3: REST API postaci

**Files:**
- Create: `sim/web/characters_api.go`
- Test: `sim/web/characters_api_test.go`

**Interfaces:**
- Consumes: `App`, `authInfo`/`requireAuth`/`requireCSRF` (Task 1/2), `CharacterService` (Plan 2 Task 7), `Character`, `SpecDefaultsCatalog`, `ErrNotFound`, `ErrConflict`.
- Produces (JSON):

```go
type characterSummaryJSON struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Realm         string `json:"realm"`
	Class         int32  `json:"class"`
	ClassName     string `json:"className"`     // proto.Class_name bez prefiksu "Class", np. "Paladin"
	Spec          int32  `json:"spec"`
	SpecName      string `json:"specName"`      // catalog def.SpecName, np. "SpecRetributionPaladin"
	SpecDirectory string `json:"specDirectory"` // np. "retribution_paladin"
	IsDefault     bool   `json:"isDefault"`
	CreatedAt     string `json:"createdAt"` // RFC3339
	UpdatedAt     string `json:"updatedAt"` // RFC3339
}

type characterDetailJSON struct {
	characterSummaryJSON
	Profile json.RawMessage `json:"profile"`
}
```

- Trasy (rejestrowane w `App.RegisterRoutes`):
  - `GET /api/characters` (auth) → 200 `{"characters":[...]}` (posortowane po nazwie, jak w store).
  - `POST /api/characters/import` (auth+csrf) body `{"addon":"<tekst JSON z addona>"}` → 200 `{"character": summary, "created": bool}`; błąd parsowania/importu → 400 `{"error":"..."}`.
  - `GET /api/characters/{id}` (auth) → 200 `{"character": detail}` z `profile` jako osadzonym JSON-em (nie stringiem); brak/cudza → 404 `{"error":"not_found"}`.
  - `PUT /api/characters/{id}/profile` (auth+csrf) body `{"profile": <obiekt JSON>, "resolvedProfile": <obiekt JSON lub null>}` → 200 `{"character": summary}`; zły JSON/niepoprawny profil → 400; brak/cudza → 404.
  - `POST /api/characters/{id}/default` (auth+csrf) → 204; brak/cudza → 404.
  - `PUT /api/characters/{id}/spec` (auth+csrf) body `{"spec": <int>}` → 200 `{"character": summary}`; zły spec dla klasy lub brak addon_json → 400; brak/cudza → 404.
  - `DELETE /api/characters/{id}` (auth+csrf) → 204; brak/cudza → 404.
- Konwersja `characterSummary(c Character, catalog *SpecDefaultsCatalog) characterSummaryJSON`: `ClassName` z `proto.Class_name[int32(c.Class)]` obciętego `"Class"`, `SpecName`/`SpecDirectory` z katalogu (fallback: `proto.Spec_name` / pusty katalog), czasy RFC3339 UTC.
- Błędy zapisuj jako JSON `{"error":"<kod lub komunikat>"}`.

- [ ] **Step 1: Napisz testy `sim/web/characters_api_test.go`**

Helper `newAuthedAPI(t)` tworzy temp store, katalog, serwis, App z `now`, mux z zarejestrowanymi trasami, userów A i B, sesje z tokenami i CSRF; helper `doRequest(t, mux, method, path, body, sessionToken, csrf)`.

Testy:
- `TestCharactersAPIRequiresAuthAndCSRF`: bez cookie `GET /api/characters` → 401; import bez CSRF → 403; z CSRF → 200/201; zły token cookie → 401.
- `TestCharactersAPIImportListGet`: import poprawnego addona ret paladina (fixture jak w Planie 2) → 200, `created:true`, `character.isDefault:true`, `specDirectory:"retribution_paladin"`; `GET /api/characters` zwraca 1 postać; `GET /api/characters/{id}` zwraca `profile` jako obiekt z `player.class`; ponowny import tej samej nazwy → `created:false`, ta sama ID.
- `TestCharactersAPIOwnershipIsolation`: B nie widzi postaci A w liście; dla wszystkich endpointów z `{id}` postaci A: GET/PUT profile/POST default/PUT spec/DELETE → 404; stan postaci A niezmieniony.
- `TestCharactersAPIProfileUpdate`: PUT profile z poprawnym JSON i resolved → 200; GET zwraca nowy profil; PUT z `profile: {}` → 400; PUT z resolved nie-obiektem → 400.
- `TestCharactersAPIDefaultSpecDelete`: import dwóch postaci, `POST default` na drugą → `isDefault` się zmienia; `PUT spec` na protection_paladin → `specDirectory:"protection_paladin"` i profil ma `showThreatMetrics:true`; `PUT spec` na spec innej klasy → 400; `DELETE` domyślnej → 204, lista ma pozostałą z `isDefault:true`.

- [ ] **Step 2: Uruchom testy — FAIL**

Run: `go test --tags=with_db ./sim/web -run TestCharactersAPI -v`
Expected: FAIL.

- [ ] **Step 3: Zaimplementuj `sim/web/characters_api.go`**

Użyj `mux.HandleFunc("GET /api/characters/{id}", ...)` i `r.PathValue("id")`. Pamiętaj, że Go `encoding/json` do `json.RawMessage` w body odczyta surowy JSON; do `PUT profile` sprawdź, że `profile` nie jest puste/null. Dla `resolvedProfile` puste/null → `""`. Wszystkie handlery opakuj w `discardAuth(a.requireAuth(...))` oraz (mutacje) `requireCSRF`.

- [ ] **Step 4: Uruchom testy — PASS**

Run: `go test --tags=with_db ./sim/web -run TestCharactersAPI -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add sim/web/characters_api.go sim/web/characters_api_test.go sim/web/app.go
git commit -m "feat(server): add authenticated characters REST API"
```

---

### Task 4: Dashboard „Moje postaci” (frontend)

**Files:**
- Create: `ui/characters/index.ts`
- Create: `ui/scss/sims/characters/index.scss`
- Modify: `makefile` (dopisz `ui/characters/index.html` do `HTML_INDECIES`)
- Modify: `sim/web/characters_api.go` (endpoint `GET /api/specs`)
- Modify: `sim/web/characters_api_test.go` (test `TestCharactersAPISpecs`)

**Interfaces:**
- Consumes: API z Taska 3 (`/api/me`, `/api/characters`, `/api/characters/import`, `/api/characters/{id}/default`, `/api/characters/{id}/spec`, `/api/characters/{id}` DELETE), routing `/auth/discord`, link do `/wotlksim/<specDirectory>/?character=<id>`.
- Produces: strona HTML generowana przez istniejącą regułę `ui/%/index.html: ui/index_template.html` z `ui/characters/index.html` (nazwa `Characters`), ładująca `../index.ts` (bootstrap z `ui/index.ts`) i `./index.ts`.

- [ ] **Step 1: Zaimplementuj `ui/characters/index.ts`**

Zachowanie:
1. Przy starcie: `fetch('/api/me', { credentials: 'same-origin' })`; 401 → wyrenderuj ekran z przyciskiem/linkiem `<a href="/auth/discord">Zaloguj przez Discord</a>`; inne błędy → komunikat.
2. Zalogowany: zapisz `csrfToken` w pamięci; pobierz `/api/characters`; wyrenderuj w `document.body` kontener `.characters-page` z:
   - nagłówkiem „Moje postaci” + linkiem powrotu do `/wotlksim/`;
   - formularzem importu: `<textarea id="addon-data">` + `<input type="file" id="addon-file" accept=".json,.txt">` (po wyborze pliku wczytaj `file.text()` do textarea) + przycisk „Importuj z addona”; submit → `POST /api/characters/import` z `X-CSRF-Token` i body `{addon: textarea.value}`; sukces → komunikat + odśwież listę; błąd → pokaż `error` z odpowiedzi.
   - listą postaci: dla każdej nazwa, `className`, `specName`, `specDirectory`, znacznik „Domyślna”, przyciski:
     - „Otwórz” → `window.location.href = '/wotlksim/' + specDirectory + '/?character=' + id`;
     - „Ustaw domyślną” (gdy nie domyślna) → `POST /api/characters/{id}/default` z CSRF, odśwież listę;
     - `select` ze specami dostępnymi dla klasy postaci (lista par `spec`/`specName`/`specDirectory` z katalogu — pobierz z `/api/specs`? NIE: dodaj w tym tasku prosty endpoint `GET /api/specs` w `characters_api.go` zwracający listę `{spec, specName, directory, class}` z katalogu, bez auth lub z auth — wybierz auth; zaktualizuj test Taska 3 o ten endpoint) + przycisk „Zmień spec” → `PUT /api/characters/{id}/spec` z CSRF i `{spec: Number(select.value)}`; sukces → przejdź do `/wotlksim/<nowy directory>/?character=<id>`;
     - „Usuń” → potwierdzenie `confirm()`, `DELETE /api/characters/{id}` z CSRF, odśwież listę.
   - link „Wyloguj” → `POST /api/auth/logout` z CSRF, potem `window.location.reload()`.
3. Wszystkie mutacje wysyłaj z `credentials: 'same-origin'` i nagłówkiem `X-CSRF-Token`.

Dodaj do Taska 3 w `characters_api.go` trasę `GET /api/specs` (auth) → `{"specs":[{"spec":int,"specName":string,"directory":string,"class":int,"className":string}]}` z katalogu (posortowane po `spec`), oraz test `TestCharactersAPISpecs`.

- [ ] **Step 2: Utwórz `ui/scss/sims/characters/index.scss`**

Minimalne style dashboardu (kontener max-width, karty postaci, formularz importu, przyciski) — bez zewnętrznych zależności; nie może psuć builda Vite (import przez `ui/characters/index.html` generowany z szablonu: `<link rel="stylesheet" href="../scss/sims/characters/index.scss">`).

- [ ] **Step 3: Sprawdź typy i build**

Run: `npx tsc --noEmit`
Run: `.\dev.ps1 ui`
Expected: brak błędów; w `dist/wotlk/` powstaje `characters/index.html` i bundle.

- [ ] **Step 4: Zweryfikuj ręcznie**

Z serwerem dev i skonfigurowanym testowo OAuth (lub ręcznie wstrzykniętą sesją w DB/testowym endpointem): wejście na `http://127.0.0.1:3333/wotlksim/characters/` pokazuje login (wylogowany) lub dashboard; import z textarea i z pliku działa; `Otwórz` przechodzi do `/wotlksim/<spec>/?character=<id>`; zmiana specu, default i usuwanie działają; „Wyloguj” wraca do loginu.

- [ ] **Step 5: Commit**

```bash
git add ui/characters/index.ts ui/scss/sims/characters/index.scss makefile sim/web/characters_api.go sim/web/characters_api_test.go
git commit -m "feat(web): add characters dashboard with addon import and character management"
```

---

### Task 5: Tryb postaci w pełnym interfejsie symulatora

**Files:**
- Modify: `ui/core/individual_sim_ui.ts`
- Test: brak nowego frameworka JS — weryfikacja przez `npx tsc --noEmit`, build i test ręczny według kroków.

**Interfaces:**
- Consumes: `IndividualSimSettings`, `IndividualSimSettings.fromJson`, `IndividualSimSettings.toJson`, `this.toProto()`, `this.player.toProto(false, true)`, `this.sim.makeRaidSimRequest(false)`; API `GET /api/characters/{id}`, `PUT /api/characters/{id}/profile`, `GET /api/me` (CSRF).
- Produces:
  - `toResolvedProto(): IndividualSimSettings` (publiczna metoda `IndividualSimUI`),
  - tryb `?character=<id>` w `loadSettings()` + pasek postaci + autosave.

- [ ] **Step 1: Dodaj `toResolvedProto()` do `IndividualSimUI`**

Implementacja:
```ts
toResolvedProto(): IndividualSimSettings {
	const profile = IndividualSimSettings.clone(this.toProto());
	const req = this.sim.makeRaidSimRequest(false);
	const raid = req.raid!;
	const player = raid.parties[0].players[0];
	delete player.database;
	profile.player = player;
	profile.raidBuffs = raid.buffs;
	profile.partyBuffs = raid.parties[0].buffs;
	profile.debuffs = raid.debuffs;
	profile.encounter = req.encounter;
	profile.targetDummies = this.sim.raid.getTargetDummies();
	profile.tanks = raid.tanks;
	return profile;
}
```
(Dostosuj nazwy pól do aktualnego `ui.proto`/`api.proto`, jeśli któreś różnią się od powyższych.)

- [ ] **Step 2: Obsłuż `?character=<id>` w `loadSettings()`**

W konstruktorze `IndividualSimUI` wywołanie `this.loadSettings()` zamień na `void this.loadSettings()` (metoda może być `async`). W `loadSettings()`:
- odczytaj `const characterId = new URLSearchParams(window.location.search).get('character');`
- jeśli `characterId` jest puste: zachowaj dotychczasowy kod 1:1 (applyDefaults → localStorage → hash import → setName('Player') → rejestracja localStorage save).
- jeśli `characterId` jest ustawione:
  1. pobierz `/api/characters/<id>` z `credentials: 'same-origin'`; 401 → `window.location.href = '/auth/discord'` i przerwij; !ok → `alert('Nie udało się wczytać postaci')` i `window.location.href = '/wotlksim/characters/'`; przerwij;
  2. jeśli `detail.specDirectory` istnieje i obecna strona nie jest dla tego katalogu (porównaj `OtherConstants.SPEC_DIRECTORY` lub `window.location.pathname` z `'/wotlksim/' + detail.specDirectory + '/'`) → `window.location.href = '/wotlksim/' + detail.specDirectory + '/?character=' + encodeURIComponent(characterId)` i przerwij;
  3. wewnątrz `TypedEvent.freezeAllAndDo`: `this.applyDefaults(initEventID)`, `const settings = IndividualSimSettings.fromJson(detail.profile); this.fromProto(initEventID, settings); this.player.setName(initEventID, detail.name);`
  4. dodaj pasek postaci na górze `this.rootElem` (element `.character-bar` z linkiem `<a href="/wotlksim/characters/">← Moje postaci</a>`, nazwą postaci i `<span class="character-save-status">`); style inline (flex, padding, background);
  5. pobierz `/api/me` po `csrfToken`; zarejestruj listener na `this.changeEmitter` (poza freeze): debounce 1000 ms; przy zmianie ustaw status „Zapisywanie...” i wyślij `PUT /api/characters/<id>/profile` z `X-CSRF-Token`, `credentials: 'same-origin'`, body `{profile: IndividualSimSettings.toJson(this.toProto()), resolvedProfile: IndividualSimSettings.toJson(this.toResolvedProto())}`; sukces → „Zapisano”, błąd → „Błąd zapisu”; kolejne zmiany w trakcie zapisu mają zostać wysłane po zakończeniu (flaga `dirty`/ponowny timer).
  6. nie zapisuj do `localStorage` w trybie postaci.

- [ ] **Step 3: Sprawdź typy i build**

Run: `npx tsc --noEmit`
Run: `.\dev.ps1 ui`
Expected: brak błędów.

- [ ] **Step 4: Zweryfikuj ręcznie cały przepływ**

Na serwerze dev (z sesją/importem z Taska 4):
1. Otwórz postać z dashboardu → ładuje się właściwy spec z danymi z profilu (gear, talenty, nazwa gracza = nazwa postaci); pasek postaci widoczny.
2. Zmień item w gear pickerze (np. wybierz wersję ulepszoną itemu) → status „Zapisywanie...” → „Zapisano”; odśwież stronę → zmiana jest zachowana.
3. Wejdź ręcznie na URL innego specu z `?character=<id>` → następuje przekierowanie na właściwy spec.
4. Wejdź na ten sam spec bez `?character` → działa dotychczasowy tryb localStorage (brak paska postaci).
5. Wyloguj się w drugiej karcie i odśwież URL z `?character` → przekierowanie do `/auth/discord`.

- [ ] **Step 5: Commit**

```bash
git add ui/core/individual_sim_ui.ts
git commit -m "feat(ui): load and autosave server-backed characters in the full simulator UI"
```
