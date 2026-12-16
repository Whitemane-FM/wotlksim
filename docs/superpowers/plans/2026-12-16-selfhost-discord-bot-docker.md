# Self-hosted Guild Sim — Discord Bot and Docker Packaging Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Dodać bota Discord (slash komendy do importu postaci, zarządzania domyślną postacią, Quick Sim i Stat Weights z publicznymi wynikami) oraz pakowanie całości w Docker + docker-compose z dokumentacją self-hostingu.

**Architecture:** Logika komend żyje w `BotService` (`sim/web/bot_service.go`) i jest testowalna bez Discorda (przez interfejs `SimSubmitter`). Cienki adapter `discordgo` (`sim/web/bot_discord.go`) tłumaczy interakcje Discorda na `BotCommand`, rejestruje komendy gildyjne i odpowiada publicznie. `main.go` uruchamia bota, gdy skonfigurowano `DISCORD_BOT_TOKEN` + `DISCORD_GUILD_ID`. `Dockerfile` (multi-stage) buduje UI i binarkę Go z `--tags=with_db`, a `docker-compose.yml` uruchamia pojedynczy kontener z wolumenem `/data`.

**Tech Stack:** Go 1.23, `github.com/bwmarrin/discordgo`, Docker (multi-stage), Docker Compose.

**Spec:** `docs/superpowers/specs/2026-12-16-guild-sim-discord-bot-design.md`

## Global Constraints

- Wymagane Plan 2 (store, katalog speców, profile, rotacje, requesty, kolejka, serwis postaci) oraz Plan 3 (config, App, API, frontend).
- Wszystkie odpowiedzi bota są **publiczne** na kanale; import nie może wypisywać surowego JSON-a z addona.
- Bot działa tylko dla `DISCORD_GUILD_ID` (interakcje z innego serwera odrzucane) i operuje wyłącznie na postaciach powiązanych z `DiscordUserID` wywołującego.
- Komendy bez wskazania postaci używają postaci domyślnej użytkownika.
- Sekrety tylko z env; `.env` nie trafia do repo (`.env.example` tak).
- Docker: jeden kontener, dane w wolumenie `/data`, konfiguracja przez env; brak wymogu zewnętrznej bazy.

## Review Focus

- Wywołanie komendy z innego serwera Discord lub próba użycia cudzej postaci przez nazwę → brak wycieku danych, czytelny błąd, zero zmian w DB.
- Import przez bota z bardzo długim tekstem addona (limit opcji Discorda 6000 znaków) lub jako załącznik `.txt/.json` → poprawna obsługa/komunikat z linkiem do strony, bez paniki.
- Brak domyślnej postaci / brak postaci w ogóle / usunięcie domyślnej → czytelny komunikat i podpowiedź kolejnej komendy.
- Symulacja botowa dla profilu z zapisanym `resolved_profile` (po edycji w UI) daje wyniki zgodne z requestem UI; profil bez resolved używa resolvera rotacji.
- Docker na czystym wolumenie: brak `.env` lub brak wymaganych zmiennych daje czytelny błąd startu; dane przeżywają restart kontenera.

---

### Task 1: Logika komend bota (`BotService`)

**Files:**
- Create: `sim/web/bot_service.go`
- Test: `sim/web/bot_service_test.go`

**Interfaces:**
- Consumes: `Config`, `CharacterService`, `SpecDefaultsCatalog`, `SimQueue`, `RunQuickSimRequest`, `RunStatWeightsRequest`, `BuildQuickSimRequest`, `BuildStatWeightsRequest`, `ResolveRotation`, `ParseProfileJSON`.
- Produces:

```go
type BotEmbedField struct {
	Name   string
	Value  string
	Inline bool
}
type BotEmbed struct {
	Title       string
	Description string
	URL         string
	Fields      []BotEmbedField
}
type BotResponse struct {
	Content string
	Embeds  []BotEmbed
}
type BotCommand struct {
	GuildID       string
	DiscordUserID string
	Name          string            // "character import", "character list", "character default", "character delete", "sim", "statweights"
	Options       map[string]string // np. "data", "attachment", "name", "character"
}
type SimSubmitter interface {
	Submit(ctx context.Context, run func(progress func(*proto.ProgressMetrics)) (any, error), onProgress func(*proto.ProgressMetrics)) <-chan SimOutcome
}
type BotService struct { /* cfg, chars, catalog, queue SimSubmitter, now func() time.Time */ }
func NewBotService(cfg Config, chars *CharacterService, catalog *SpecDefaultsCatalog, queue SimSubmitter) *BotService
func (b *BotService) HandleCommand(ctx context.Context, cmd BotCommand, progress func(string)) (BotResponse, error)
func (b *BotService) CharacterNames(ctx context.Context, discordUserID, query string) ([]string, error) // autouzupełnianie, max 25, tylko własne postaci, filtr case-insensitive
```

- `HandleCommand`:
  - `cmd.GuildID != b.cfg.DiscordGuildID` → błąd `"unauthorized_guild"`; pusty `DiscordUserID` → błąd `"missing_user"`; nieznana komenda → błąd `"unknown_command"`.
  - `"character import"`: `data := cmd.Options["data"]`; jeśli puste, `data = cmd.Options["attachment"]`; puste → błąd `"addon data is required"`; wywołaj `chars.ImportAddon(ctx, userID, data)`; odpowiedź: `Content` = `"Dodano postać <name> (<ClassName> / <SpecName>)."` + `" Ustawiono jako domyślną."` gdy `Created && char.IsDefault`, albo `"Zaktualizowano postać <name> (<ClassName> / <SpecName>)."`; bez JSON-a addona w treści.
  - `"character list"`: lista postaci użytkownika; `Content` = linie `"<name> — <ClassName> / <SpecName> — domyślna"` (domyślna tylko przy domyślnej), pusta lista → `"Nie masz jeszcze żadnych postaci. Użyj /character import."`.
  - `"character default"`: `name := cmd.Options["name"]`; znajdź własną postać po nazwie (case-insensitive); brak → błąd `"character not found"`; `chars.SetDefault`; odpowiedź `"Domyślna postać ustawiona na <name>."`.
  - `"character delete"`: znajdź własną postać po nazwie; brak → błąd; `chars.Delete`; odpowiedź `"Usunięto postać <name>."`.
  - `"sim"` / `"statweights"`: wybierz postać: `cmd.Options["character"]` jeśli podane (znajdź po nazwie wśród własnych; brak → błąd `"character not found"`), inaczej postać z `IsDefault` (brak → błąd `"no default character; import a character first"`); pobierz `def, err := b.catalog.ForSpec(c.Spec)`; sparsuj profile (`profile` z `c.ProfileJSON`, `resolved` z `c.ResolvedProfileJSON` gdy niepuste); zbuduj request (`BuildQuickSimRequest` / `BuildStatWeightsRequest`) z `randomSeed = b.now().UnixNano()`; `run := func(p func(*proto.ProgressMetrics)) (any, error) { return RunQuickSimRequest(ctx, req, p) }` (lub `RunStatWeightsRequest`); `out := <-b.queue.Submit(ctx, run, onProgress)` gdzie `onProgress` woła przekazane `progress(fmt.Sprintf("Postęp: %d/%d", p.CompletedIterations, p.TotalIterations))` (gdy `progress != nil` i `p != nil`); błąd z outcome → zwróć błąd; sukces → zbuduj `BotResponse{Embeds: []BotEmbed{...}}`:
    - Quick Sim embed: `Title: fmt.Sprintf("Quick Sim — %s (%s)", c.Name, displaySpecName(def.SpecName))`; `Fields`: `DPS` = `fmt.Sprintf("%.1f", res.RaidMetrics.Dps.Avg)`; jeśli `def.IsHealing` dodaj `HPS` z `res.RaidMetrics.Hps.Avg`; jeśli `def.IsTank` dodaj `TPS` (pierwszy player `res.RaidMetrics.Parties[0].Players[0].Threat.Avg`), `DTPS` (`.Dtps.Avg`), `TMI` (`.Tmi.Avg`), `pDeath` (`fmt.Sprintf("%.1f%%", player.ChanceOfDeath*100)`); pole `Czas walki` = `fmt.Sprintf("%.1f s", res.AvgIterationDuration)`; `Iteracje` = `strconv.Itoa(int(req.SimOptions.Iterations))`; `URL` = `b.cfg.PublicURL + "/wotlksim/" + def.Directory + "/?character=" + c.ID` gdy `PublicURL != ""`. `displaySpecName`: `strings.TrimPrefix(specName, "Spec")` (np. `ProtectionWarrior`); testy sprawdzają zawartość, nie dokładny format.
    - Stat Weights embed: `Title: fmt.Sprintf("Stat Weights — %s (%s)", c.Name, displaySpecName(def.SpecName))`; wybierz wynik: `res.Hps` gdy `def.IsHealing && !def.IsTank`, `res.Tps` gdy `def.IsTank`, inaczej `res.Dps`; `Description` = linie `fmt.Sprintf("%s: %.2f", statDisplayName(int32(stat)), value)` dla `stat` z `def.EpStats` (wartość z `values.EpValues.Stats[stat]`) oraz z `def.EpPseudoStats` (z `values.EpValues.PseudoStats[ps]`); `statDisplayName` obcina prefiks `"Stat"`/`"PseudoStat"` z `proto.Stat_name`/`proto.PseudoStat_name`; dodatkowe pole `Referencja` = nazwa `def.EpReferenceStat`.
  - Błędy zwracaj jako `error`; adapter w Tasku 2 zamieni je na publiczny komunikat.

- [ ] **Step 1: Napisz testy `sim/web/bot_service_test.go`**

Helper: temp store, `LoadSpecDefaults()`, `NewCharacterService`, `BotService` z `cfg{DiscordGuildID:"g1", PublicURL:"https://sim.example.com"}`, fake `SimSubmitter` (od razu zwraca `SimOutcome{Result: ...}` i zapisuje przekazany `run`/`ctx`; do testów błędów można zwrócić `Err`).
Testy:
- `TestBotRejectsWrongGuildAndUnknownCommand`: `GuildID:"g2"` → błąd `unauthorized_guild`; zły `Name` → `unknown_command`.
- `TestBotImportListDefaultDelete`: import addona ret paladina przez `HandleCommand` (`character import` z `data`) → odpowiedź zawiera nazwę i „Dodano”/„domyślną”, nie zawiera `"class"`/`"gear"` z raw JSON; druga postać (inna nazwa) import; `character list` zawiera obie i oznaczenie domyślnej; `character default` na drugą zmienia domyślną; `character delete` usuwa ją; lista ma jedną; import tej samej nazwy co istniejąca → „Zaktualizowano”.
- `TestBotDefaultCharacterUsedBySim`: bez `character` w opcjach `sim` używa domyślnej; fake submitter zapisuje że `run` został wywołany; zwróć syntetyczny `*proto.RaidSimResult{RaidMetrics: &proto.RaidMetrics{Dps: &proto.DistributionMetrics{Avg: 1234.5}, Hps: ...}, AvgIterationDuration: 180}` → embed ma pola `DPS` z `"1234.5"`, zawiera nazwę postaci; brak domyślnej → błąd `no default character`.
- `TestBotSimUsesResolvedProfile`: postać z `ResolvedProfileJSON` mającym inną rotację/gear; fake submitter wywołuje `run` z fake progress? (Uwaga: `Submit` w fake’u może wywołać `run(nil)` — `RunQuickSimRequest` poleci do core; zamiast tego fake może po prostu zwrócić `SimOutcome{Result: ...}` bez wywoływania `run`; test sprawdza, że request builder nie zwrócił błędu i wynik ma sens; osobny test `TestBotSimRejectsUnknownCharacterOption` dla nieistniejącej nazwy → `character not found`).
- `TestBotStatWeightsEmbed`: fake zwraca `*proto.StatWeightsResult` z `Dps.EpValues.Stats` ustawionymi dla `Strength` i `EpReferenceStat`; sprawdź, że `Description` zawiera `"Strength"` i sformatowaną wartość oraz nazwę statystyki referencyjnej; dla tanka użyta jest gałąź `Tps`.
- `TestBotCharacterNamesAutocomplete`: zwraca tylko własne postaci, filtruje po fragmencie nazwy (case-insensitive), maks. 25.

- [ ] **Step 2: Uruchom testy — FAIL**

Run: `go test --tags=with_db ./sim/web -run 'TestBot' -v`
Expected: FAIL.

- [ ] **Step 3: Zaimplementuj `sim/web/bot_service.go`**

Pamiętaj: `b.now` domyślnie `time.Now`, w testach można podmienić. `CharacterNames` używa `chars.List`; zwraca posortowane nazwy. `displaySpecName` nie może panikować dla pustego; `proto.RaidMetrics` może mieć `Parties` puste — obsłuż bezpiecznie (pomiń pola tanka jeśli brak playera).

- [ ] **Step 4: Uruchom testy — PASS**

Run: `go test --tags=with_db ./sim/web -run 'TestBot' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add sim/web/bot_service.go sim/web/bot_service_test.go
git commit -m "feat(bot): add testable Discord bot command service"
```

---

### Task 2: Adapter Discord (`discordgo`) i uruchomienie bota w `main.go`

**Files:**
- Create: `sim/web/bot_discord.go`
- Modify: `sim/web/main.go`
- Modify: `go.mod`, `go.sum` (`go get github.com/bwmarrin/discordgo@...`)
- Test: `sim/web/bot_discord_test.go`

**Interfaces:**
- Consumes: `BotService` (Task 1), `Config`, `App`, `CharacterService`, `SimQueue`, `NewBotService`.
- Produces:

```go
// startDiscordBot uruchamia sesje bota, rejestruje komendy gildyjne i blokuje do błędu/stopu.
func startDiscordBot(bot *BotService, cfg Config) (*discordgo.Session, error)
func buildBotCommands() []*discordgo.ApplicationCommand
func resolveBotCommand(data discordgo.ApplicationCommandInteractionData) BotCommand // mapowanie nazw/opcji
```

- `buildBotCommands()`: komendy gildyjne:
  - `character` (subkomendy: `import` z opcją string `data` + opcją attachment `file`; `list`; `default` z opcją string `name` wymaganą + autocomplete; `delete` z opcją string `name` wymaganą + autocomplete),
  - `sim` z opcjonalną opcją string `character` (autocomplete),
  - `statweights` z opcjonalną opcją string `character` (autocomplete).
- `startDiscordBot`: `discordgo.New("Bot " + cfg.DiscordBotToken)`; dodaj handler `InteractionCreate`:
  - typ `ApplicationCommandAutocomplete`: pobierz `discordgo.ApplicationCommandInteractionData`, wyciągnij `DiscordUserID` (`i.Member.User.ID` lub `i.User.ID`), `GuildID` (`i.GuildID`), nazwę opcji będącej w fokusie (`data.Options` z `Focused: true`); jeśli `GuildID != cfg.DiscordGuildID` → odpowiedz pustymi wyborami; inaczej `bot.CharacterNames(ctx, userID, query)` → `InteractionRespond` z `ApplicationCommandAutocompleteResult` choices.
  - typ `ApplicationCommand`: zbuduj `BotCommand` przez `resolveBotCommand(data)` z `GuildID`/`DiscordUserID`; najpierw odpowiedz publicznie defer (`InteractionResponseDeferredChannelMessageWithSource`), potem uruchom `HandleCommand` w goroutine z własnym `context.WithTimeout(context.Background(), 5*time.Minute)`; na końcu wyślij publiczną odpowiedź przez `FollowupMessageCreate(i, true, &discordgo.WebhookParams{Content: resp.Content, Embeds: ...})` (zmapuj `BotEmbed` na `*discordgo.MessageEmbed`); błąd → followup z treścią `"Błąd: <err>"`. Postęp z `progress func(string)` może być ignorowany lub aktualizować wiadomość przez `InteractionResponseEdit` (jeśli API discordgo na to pozwala; nie wymagaj tego w teście).
  - w adapterze obsłuż opcję `file` (attachment): jeśli `data.Resolved != nil` i opcja `file` wskazuje attachment ID, pobierz zawartość przez `http.Get(attachment.URL)` z limitem np. 1 MB i wstaw jako `Options["attachment"]`; jeśli `data` puste i plik pobrany → użyj pliku. Za długie/nieudane pobranie → przekaż błąd do `HandleCommand` lub followup.
- `resolveBotCommand(data)`: `Name` = dla `character` `"character " + subcommand.Name`, inaczej `data.Name`; `Options` = mapa nazwa→wartość string z opcji podkomendy/głównej (dla `file`: `attachment` ustawiane później).
- `main.go`: po utworzeniu `app` i `queue := NewSimQueue(cfg.SimWorkers)` (w Planie 3 queue jeszcze nie było — jeśli nie istnieje, utwórz je tutaj; `defer queue.Close()`), jeśli `cfg.DiscordBotToken != ""`:
  ```go
  bot := NewBotService(cfg, chars, catalog, queue)
  session, err := startDiscordBot(bot, cfg)
  if err != nil { log.Fatalf("discord bot: %v", err) }
  defer session.Close()
  ```
  jeśli token pusty → log informacyjny „Discord bot not configured; running web only.”

- [ ] **Step 1: Napisz testy `sim/web/bot_discord_test.go`**

- `TestBuildBotCommands`: wynik ma komendy `character`, `sim`, `statweights`; `character` ma subkomendy `import`, `list`, `default`, `delete`; `default`/`delete` mają wymaganą opcję `name` z autocomplete; `sim`/`statweights` mają opcjonalną `character`.
- `TestResolveBotCommand`: syntetyczne `discordgo.ApplicationCommandInteractionData` dla `character` z subkomendą `default` i opcją `name=Survikrowa` → `BotCommand{Name:"character default", Options:{"name":"Survikrowa"}}`; dla `sim` z opcją `character=Foo` → `Options["character"]=="Foo"`; dla `character import` z opcją `data` → `Options["data"]`.

- [ ] **Step 2: Uruchom testy — FAIL**

Run: `go test --tags=with_db ./sim/web -run 'TestBuildBotCommands|TestResolveBotCommand' -v`
Expected: FAIL.

- [ ] **Step 3: Zaimplementuj `bot_discord.go` i wpięcie w `main.go`**

Sprawdź aktualne API `discordgo` (wersja z `go get github.com/bwmarrin/discordgo@latest` kompatybilna z Go 1.23); nazwy pól interakcji mogą się różnić — dostosuj `resolveBotCommand` i handler. `go build --tags=with_db -o wowsimwotlk ./sim/web` musi przejść.

- [ ] **Step 4: Uruchom testy i budowę — PASS**

Run: `go test --tags=with_db ./sim/web -run 'TestBuildBotCommands|TestResolveBotCommand' -v`
Run: `go build --tags=with_db -o wowsimwotlk ./sim/web`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add sim/web/bot_discord.go sim/web/bot_discord_test.go sim/web/main.go go.mod go.sum
git commit -m "feat(bot): wire discordgo slash commands and start bot from server config"
```

---

### Task 3: Docker, docker-compose, `.env.example` i dokumentacja self-hostingu

**Files:**
- Create: `Dockerfile`, `docker-compose.yml`, `.env.example`
- Modify: `.gitignore` (usuń linię `.dockerignore`, zostaw `/data/` z Taska 1 Planu 3)
- Create: `.dockerignore`
- Modify: `README.md` (sekcja „Self-hosting (Docker + Discord bot)”)

**Interfaces:**
- Consumes: `makefile` (target `custom-items`, `dist/wotlk/.dirstamp`, `wowsimwotlk`/`devserver`), binarka `wowsimwotlk` z env `PUBLIC_URL`, `HOST`, `DATA_DIR`, `DISCORD_*`, `SIM_WORKERS`, `SESSION_TTL_HOURS`.
- Produces: obraz Docker uruchamiający serwer pod portem 3333 z wolumenem `/data`.

- [ ] **Step 1: Utwórz `Dockerfile` (multi-stage)**

Wymagania:
- Etap `builder`: `FROM golang:1.23-bookworm`; zainstaluj `git make curl unzip xz-utils ca-certificates`; pobierz Node 19.8.0 (np. `https://nodejs.org/dist/v19.8.0/node-v19.8.0-linux-x64.tar.xz` do `/usr/local`) i protoc 25.9 (`https://github.com/protocolbuffers/protobuf/releases/download/v25.9/protoc-25.9-linux-x86_64.zip` do `/usr/local`, `chmod +x /usr/local/bin/protoc`); `go install google.golang.org/protobuf/cmd/protoc-gen-go@latest`; `COPY . .`; `RUN npm ci`; `RUN make custom-items`; `RUN make dist/wotlk/.dirstamp`; `RUN make wowsimwotlk` (lub `make binary_dist && make devserver`; upewnij się, że wynikiem jest `/src/wowsimwotlk` z osadzonym `dist` i zbudowany z `--tags=with_db` — jeśli target `wowsimwotlk` w makefile wymaga `binary_dist` bez `--tags`, popraw `makefile` tak, by budował z `--tags=with_db`).
- Etap `runtime`: `FROM debian:bookworm-slim`; `RUN apt-get update && apt-get install -y ca-certificates && rm -rf /var/lib/apt/lists/*`; `WORKDIR /app`; `COPY --from=builder /src/wowsimwotlk /app/wowsimwotlk`; `RUN mkdir -p /data`; `ENV DATA_DIR=/data HOST=0.0.0.0:3333`; `EXPOSE 3333`; `VOLUME ["/data"]`; `ENTRYPOINT ["/app/wowsimwotlk", "--launch=false", "--usefs=false"]` (upewnij się, że `flag` w `main.go` akceptuje te wartości; `--usefs=false` to domyślne).
- `.dockerignore`: `node_modules`, `dist`, `binary_dist`, `wowsimwotlk*`, `.git`, `data`, `docs`, `*.log`, `*.tmp`; nie wykluczaj `assets/`, `proto/`, `ui/`, `sim/`, `tools/`, `go.mod`, `go.sum`, `package*.json`, `makefile`, `vite.config.js`, `tsconfig.json`, `.eslintrc.js` itp.

- [ ] **Step 2: Utwórz `docker-compose.yml` i `.env.example`**

`docker-compose.yml`:
```yaml
services:
  wotlksim:
    build: .
    restart: unless-stopped
    ports:
      - "3333:3333"
    env_file:
      - .env
    volumes:
      - wotlksim-data:/data
volumes:
  wotlksim-data:
```
`.env.example` z komentarzami po polsku: `PUBLIC_URL=http://localhost:3333` (dla publicznego hosta np. `https://simy.mojadomena.pl`), `HOST=0.0.0.0:3333`, `DATA_DIR=/data`, `DISCORD_CLIENT_ID=`, `DISCORD_CLIENT_SECRET=`, `DISCORD_BOT_TOKEN=`, `DISCORD_GUILD_ID=`, `SIM_WORKERS=1`, `SESSION_TTL_HOURS=720`; opis: utwórz aplikację Discord, w OAuth2 Redirects dodaj `<PUBLIC_URL>/auth/discord/callback`, zaproś bota z uprawnieniami `applications.commands` + `bot` na swój serwer, skopiuj ID serwera (Developer Mode).

- [ ] **Step 3: Dopisz sekcję do `README.md`**

Sekcja „Self-hosting (Docker + Discord bot)” z krokami: skopiuj `.env.example` → `.env` i uzupełnij, `docker compose up -d --build`, otwórz `<PUBLIC_URL>/wotlksim/characters/`, zaloguj przez Discord, zainstaluj addon WSE (`/wse` → skopiuj JSON → wklej na stronie lub `/character import`), komendy bota (`/character import`, `/character list`, `/character default`, `/character delete`, `/sim`, `/statweights`) i opis, że `PUBLIC_URL` musi być publicznie dostępnym adresem z HTTPS dla OAuth (reverse proxy po stronie hostera), a dane siedzą w wolumenie `wotlksim-data`.

- [ ] **Step 4: Weryfikacja**

- `go test --tags=with_db ./sim/web` → PASS (nowe testy; istniejący `TestIndividualSim` też powinien przejść).
- `go build --tags=with_db -o wowsimwotlk ./sim/web` → sukces.
- `docker compose config` (jeśli Docker jest dostępny) → poprawna konfiguracja; jeśli Docker niedostępny, zweryfikuj składnię YAML i opisz w commicie, że build obrazu nie był uruchomiony lokalnie.
- Ręcznie (jeśli Docker dostępny): `cp .env.example .env` (uzupełnij), `docker compose up -d --build`, `curl http://localhost:3333/healthz` → `ok`, wejście na `/wotlksim/characters/` → ekran logowania; po restarcie kontenera dane w `/data` zostają.

- [ ] **Step 5: Commit**

```bash
git add Dockerfile docker-compose.yml .env.example .dockerignore .gitignore README.md
git commit -m "feat(deploy): add Docker image, compose setup and self-hosting docs"
```
