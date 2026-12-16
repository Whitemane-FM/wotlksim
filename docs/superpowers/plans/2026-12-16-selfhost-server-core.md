# Self-hosted Guild Sim — Server Core Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Zbudować w Go fundament backendu self-hostowanego symulatora: magazyn SQLite, katalog domyślnych ustawień speców generowany z UI, parser eksportu addona WSE, budowniczego profili i requestów Quick Sim / Stat Weights oraz kolejkę symulacji.

**Architecture:** Wszystkie pliki nowego backendu żyją w pakiecie `main` katalogu `sim/web` (obok `main.go`). Logika jest podzielona na małe pliki odpowiedzialne za jedną rzecz; każdy jest testowany bezpośrednio testami Go (`go test --tags=with_db ./sim/web`). Katalog `sim/web/specdefaults.json` jest generowany z konfiguracji UI (`ui/<spec>/sim.ts`) skryptem Node/Vite i wkompilowany przez `go:embed`. Domyślny profil postaci to `proto.IndividualSimSettings` w protojson; botowe requesty budujemy z tego profilu (lub z `resolved_profile` zapisanego przez UI).

**Tech Stack:** Go 1.23, protobuf-go (`google.golang.org/protobuf`), nowy sterownik `modernc.org/sqlite` (pure Go, bez CGO), Node 19 + Vite 3 (generator spec defaults), istniejące `sim/core`.

**Spec:** `docs/superpowers/specs/2026-12-16-guild-sim-discord-bot-design.md`

## Global Constraints

- Serwer budujemy i testujemy z `--tags=with_db`, żeby `sim/core` ładowało pełną bazę itemów (`assets/database/db.bin`).
- Brak CGO; SQLite przez `modernc.org/sqlite` (jeśli najnowsza wersja wymaga nowszego Go niż 1.23, wybierz najnowszą kompatybilną z Go 1.23).
- Sekrety nigdy w kodzie/repo; konfiguracja przez env (szczegóły w Planie 3).
- `characters.profile` i `characters.resolved_profile` to protojson `IndividualSimSettings`; `addon_json` to surowy JSON z addona WSE.
- Każda operacja na postaci filtruje po właścicielu; brak postaci lub cudza postać = `ErrNotFound`.
- Nie naprawiamy istniejących testów golden `sim/*`; nowe testy nie mogą od nich zależeć.
- Każdy task kończy się commitem.

## Review Focus

- Import eksportu addona z pustymi slotami / brakującymi sochetami / nieznanym glifem lub profesją: brak paniki, czytelny błąd lub poprawne pominięcie pustego slotu.
- Dwie postacie o tej samej nazwie (różna wielkość liter) tego samego użytkownika: aktualizacja istniejącej, nie duplikat; ta sama nazwa innego użytkownika: osobna postać.
- Próba odczytu/edycji/usunięcia cudzej postaci przez API serwisu: zawsze `ErrNotFound`, bez ujawniania danych.
- Profil po ręcznej zmianie ustawień w UI (np. dłuższa walka, inna rotacja, inne buffy, `resolved_profile` obecny): bot używa `resolved_profile`, więc wynik jest zgodny z UI.
- Postać bez `resolved_profile` z talentami z innego drzewa na stronie łączonej (np. Warrior Arms vs Fury, Mage Fire z Ice Shards, DK Unholy DW vs 2H): resolver rotacji wybiera właściwy preset; brak paniki przy pustych talentach.

---

### Task 1: SQLite store (users, characters, sessions)

**Files:**
- Create: `sim/web/store.go`
- Test: `sim/web/store_test.go`
- Modify: `go.mod`, `go.sum` (`go get modernc.org/sqlite@...`)

**Interfaces:**
- Produces:

```go
var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")

type User struct {
	DiscordUserID      string
	Username           string
	Avatar             string
	DefaultCharacterID string // "" gdy brak
	CreatedAt          time.Time
}

type Session struct {
	TokenHash     string
	DiscordUserID string
	CSRFToken     string
	ExpiresAt     time.Time
}

type Character struct {
	ID                   string
	OwnerDiscordID       string
	Name                 string
	Realm                string
	Class                int32 // proto.Class
	Spec                 int32 // proto.Spec
	ProfileJSON          string
	ResolvedProfileJSON  string
	AddonJSON            string
	CreatedAt            time.Time
	UpdatedAt            time.Time
	IsDefault            bool
}

type Store struct { /* ... */ }

func OpenStore(path string) (*Store, error)
func (s *Store) Close() error

func (s *Store) UpsertUser(ctx context.Context, discordUserID, username, avatar string) (User, error)
func (s *Store) GetUser(ctx context.Context, discordUserID string) (User, error)
func (s *Store) CreateSession(ctx context.Context, tokenHash, csrfToken, discordUserID string, expiresAt time.Time) error
func (s *Store) GetSession(ctx context.Context, tokenHash string, now time.Time) (Session, error) // ErrNotFound gdy brak/wygasła
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error

func (s *Store) ListCharacters(ctx context.Context, ownerDiscordID string) ([]Character, error)
func (s *Store) GetCharacter(ctx context.Context, ownerDiscordID, id string) (Character, error)
func (s *Store) FindCharacterByName(ctx context.Context, ownerDiscordID, name string) (Character, error) // case-insensitive
func (s *Store) CreateCharacter(ctx context.Context, c Character) (Character, error)
func (s *Store) UpdateCharacter(ctx context.Context, c Character) (Character, error)
func (s *Store) DeleteCharacter(ctx context.Context, ownerDiscordID, id string) error
func (s *Store) SetDefaultCharacter(ctx context.Context, ownerDiscordID, id string) error
```

- Schemat (migracja w `OpenStore`, idempotentna przez `CREATE TABLE IF NOT EXISTS`):

```sql
CREATE TABLE IF NOT EXISTS users (
  discord_user_id TEXT PRIMARY KEY,
  username TEXT NOT NULL,
  avatar TEXT NOT NULL DEFAULT '',
  default_character_id TEXT,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS characters (
  id TEXT PRIMARY KEY,
  owner_discord_id TEXT NOT NULL REFERENCES users(discord_user_id) ON DELETE CASCADE,
  name TEXT NOT NULL COLLATE NOCASE,
  realm TEXT NOT NULL DEFAULT '',
  class INTEGER NOT NULL,
  spec INTEGER NOT NULL,
  profile_json TEXT NOT NULL,
  resolved_profile_json TEXT NOT NULL DEFAULT '',
  addon_json TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  UNIQUE(owner_discord_id, name)
);
CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY,
  discord_user_id TEXT NOT NULL REFERENCES users(discord_user_id) ON DELETE CASCADE,
  csrf_token TEXT NOT NULL,
  expires_at INTEGER NOT NULL
);
```

- `OpenStore`: tworzy katalog pliku jeśli trzeba, włącza `PRAGMA foreign_keys=ON`, `PRAGMA journal_mode=WAL`, `PRAGMA busy_timeout=5000`.
- `CreateCharacter`: generuje `ID` (uuid) gdy puste, ustawia `IsDefault=true` i `users.default_character_id` gdy użytkownik nie ma jeszcze domyślnej; duplikat nazwy → `ErrConflict`.
- `DeleteCharacter`: jeśli usunięta była domyślna, ustawia domyślną na pierwszą pozostałą (po nazwie) albo `NULL`.
- `SetDefaultCharacter`: najpierw sprawdza właściciela (inaczej `ErrNotFound`).
- `GetSession`: zwraca `ErrNotFound` gdy brak lub `expires_at <= now`.

- [ ] **Step 1: Napisz testy `sim/web/store_test.go`**

Testy (każdy z własnym plikiem DB w `t.TempDir()`):
- `TestStoreUsersAndSessions`: upsert user, create session, `GetSession` zwraca CSRF i usera, wygasła sesja → `ErrNotFound`, delete session.
- `TestStoreCharacterOwnershipAndDefaults`: user A tworzy 2 postacie (pierwsza domyślna, druga nie), `ListCharacters(A)` zwraca obie z poprawnym `IsDefault`, `GetCharacter(B, idA)` → `ErrNotFound`, `SetDefaultCharacter(A, second)` zmienia domyślną, `DeleteCharacter(A, default)` przestawia domyślną na pozostałą.
- `TestStoreCharacterNameCaseInsensitiveAndConflict`: `CreateCharacter` z nazwą `"Survikrowa"`, potem druga próba A z `"survikrowa"` → `ErrConflict`; `FindCharacterByName(A, "SURVIKROWA")` znajduje; B może stworzyć `"Survikrowa"` jako swoją.
- `TestStoreUpdateCharacterChecksOwner`: `UpdateCharacter` z innym `OwnerDiscordID` → `ErrNotFound`.

- [ ] **Step 2: Uruchom testy — mają nie kompilować się / failować**

Run: `go test --tags=with_db ./sim/web -run TestStore -v`
Expected: FAIL (brak `store.go` / symboli).

- [ ] **Step 3: Zaimplementuj `sim/web/store.go`**

Użyj `database/sql` z driverem `"sqlite"`. Czasy zapisuj jako Unix milliseconds (`INTEGER`). `ListCharacters`/`GetCharacter`/`FindCharacterByName` ustawiają `IsDefault` na podstawie `users.default_character_id`. `UpdateCharacter` aktualizuje tylko wiersz o `(id, owner_discord_id)` i zwraca `ErrNotFound` gdy `RowsAffected()==0`. Wszystkie metody przyjmują `context.Context`.

- [ ] **Step 4: Uruchom testy — mają przejść**

Run: `go test --tags=with_db ./sim/web -run TestStore -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add go.mod go.sum sim/web/store.go sim/web/store_test.go
git commit -m "feat(server): add SQLite store for users, characters and sessions"
```

---

### Task 2: Generator domyślnych ustawień speców + katalog w Go

**Files:**
- Create: `tools/gen_spec_defaults.mjs`
- Create (generated, commitowany): `sim/web/specdefaults.json`
- Create: `sim/web/specdefaults.go`
- Test: `sim/web/specdefaults_test.go`
- Modify: `makefile` (nowy target `spec-defaults`, dopisz do `.PHONY`)
- Modify: `ui/rogue/presets.ts` (jeśli generator wykaże błąd TDZ — przenieś wszystkie `import ... from './apls/...'` na górę pliku przed pierwszym użyciem)

**Interfaces:**
- Produces:

```go
type GlyphDef struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}
type ClassGlyphs struct {
	Major []GlyphDef `json:"major"`
	Minor []GlyphDef `json:"minor"`
}
type SpecDefaultsCatalog struct {
	CurrentPhase  int32                 `json:"currentPhase"`
	GlyphsByClass map[string]ClassGlyphs `json:"glyphsByClass"`
	Specs         map[string]SpecDefaults `json:"specs"`
}
type SpecDefaults struct {
	Spec            int32                      `json:"spec"`
	SpecName        string                     `json:"specName"`
	Directory       string                     `json:"directory"`
	Class           int32                      `json:"class"`
	IsTank          bool                       `json:"isTank"`
	IsHealing       bool                       `json:"isHealing"`
	EpStats         []int32                    `json:"epStats"`
	EpPseudoStats   []int32                    `json:"epPseudoStats"`
	EpReferenceStat int32                      `json:"epReferenceStat"`
	EpWeights       json.RawMessage            `json:"epWeights"`       // UnitStats protojson
	PlayerDefaults  json.RawMessage            `json:"playerDefaults"`  // częściowy proto.Player protojson (z jednym polem spec)
	RaidBuffs       json.RawMessage            `json:"raidBuffs"`       // RaidBuffs protojson
	PartyBuffs      json.RawMessage            `json:"partyBuffs"`      // PartyBuffs protojson
	Debuffs         json.RawMessage            `json:"debuffs"`         // Debuffs protojson
	Rotations       map[string]json.RawMessage `json:"rotations"`       // nazwa presetu -> APLRotation protojson
}

func LoadSpecDefaults() (*SpecDefaultsCatalog, error) // go:embed specdefaults.json
func (c *SpecDefaultsCatalog) ForSpec(spec int32) (*SpecDefaults, error)
func (d *SpecDefaults) Rotation(name string) (*proto.APLRotation, error)
```

- JSON `specdefaults.json` ma dokładnie kształt powyższych struktur; klucze `specs` to numeryczne wartości `Spec` jako stringi (`"0"`, `"1"`, ..., `"20"`), `glyphsByClass` to numeryczne `Class` jako stringi.
- `playerDefaults` zawiera wszystkie domyślne pola gracza z `IndividualSimUI.applyDefaults()` dla danego specu: `class`, domyślna rasa (pierwsza z `specToEligibleRaces[spec]`), `consumes`, `talentsString` + `glyphs` z `defaults.talents`, `profession1`/`profession2` (z `defaults.other` lub Engineering/Jewelcrafting), `buffs` z `defaults.individualBuffs`, `reactionTimeMs: 200`, `inFrontOfTarget: isTankSpec`, `healingModel` (`burstWindow` 6 dla tanka inaczej 0), `rotation` ustawione na `{ "type": "TypeAuto" }`, pole spec-options jako oneof `Player` (np. `"protectionWarrior": {"options": {...}}`) zbudowane przez `withSpecProto`, oraz `cooldowns` z `hpPercentForDefensives` (0.35 dla tanka inaczej 0). `epWeights` osobno w `SpecDefaults.EpWeights` (z `defaults.epWeights.toProto()`).
- `rotations`: wpis dla każdego elementu `cfg.presets.rotations`, klucz = `preset.name`, wartość = `APLRotation` protojson (`preset.rotation.rotation`); jeśli autoRotation zwraca preset spoza listy, generator dodaje go pod kluczem `<nazwa>` (błąd generatora, jeśli dwóch różnych presetów nie da się rozróżnić nazwą).
- Generator używa Vite SSR: `createServer({ root: 'ui', configFile: false, server: { middlewareMode: true }, appType: 'custom', ssr: { noExternal: ['tsx-vanilla'] }, define: { __BUILD_ID__: '"gen"' }, plugins: [ stub dla 'bootstrap', 'tippy.js', 'chart.js', 'apexcharts', 'tsx-vanilla' ] })`, po ustawieniu globalnych stubów `window`, `location` (z `protocol`, `host`, `pathname: '/wotlksim/'`), `document` (`baseURI`, `addEventListener`, `documentElement.dir`, `querySelector(All)`, `createElement`), `addEventListener`, `localStorage`, `navigator`, `matchMedia`. Ładuje każdy `ui/<dir>/sim.ts` przez `ssrLoadModule`, pobiera konfigurację przez `getSpecConfig(spec)` z `/core/player.ts`. Serializacja przez statyczne `toJson` z modułów proto (np. `Consumes.toJson`, `SavedTalents.toJson`, `RaidBuffs.toJson`, `PartyBuffs.toJson`, `Debuffs.toJson`, `IndividualBuffs.toJson`, `Player.toJson`, `APLRotation.toJson`), nie przez `JSON.stringify` surowych obiektów.
- `makefile`:

```make
.PHONY: spec-defaults
spec-defaults:
	node tools/gen_spec_defaults.mjs
```

- [ ] **Step 1: Napisz test `sim/web/specdefaults_test.go`**

- `TestSpecDefaultsCatalog`: `LoadSpecDefaults()` zwraca 21 speców; dla każdego: `Rotation` map niepuste, `EpStats` niepuste, `EpReferenceStat > 0`, `PlayerDefaults` parsuje się przez `protojson.Unmarshal` do `proto.Player` i ma ustawione `Class`, `TalentsString`, jedno pole spec (np. przez `Player.GetProtectionWarrior() != nil` — sprawdź reflection/`oneof` dowolnie, byle nie było puste), `RaidBuffs`/`PartyBuffs`/`Debuffs`/`EpWeights` parsują się do odpowiednich protów.
- `TestSpecDefaultsCoverAllRegisteredSpecs`: zbiór kluczy `Specs` równa się liście 21 wartości `proto.Spec` z `proto.Spec_name` (pomiń wartości nie-specy? w tym enumie wszystkie 21 to spece).

- [ ] **Step 2: Uruchom test — ma failować (brak pliku)**

Run: `go test --tags=with_db ./sim/web -run TestSpecDefaults -v`
Expected: FAIL (brak `specdefaults.json` / funkcji).

- [ ] **Step 3: Napisz `tools/gen_spec_defaults.mjs` i wygeneruj `sim/web/specdefaults.json`**

Uruchom: `node tools/gen_spec_defaults.mjs` (lub `mise exec -- node tools/gen_spec_defaults.mjs`).
Expected: zapisany `sim/web/specdefaults.json` z 21 specami. Jeśli któryś spec wywala się na cyklicznych importach (np. `ui/rogue/presets.ts`), przenieś importy JSON na górę tego pliku i powtórz.

- [ ] **Step 4: Zaimplementuj `sim/web/specdefaults.go` i uruchom testy**

Run: `go test --tags=with_db ./sim/web -run TestSpecDefaults -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add tools/gen_spec_defaults.mjs sim/web/specdefaults.json sim/web/specdefaults.go sim/web/specdefaults_test.go makefile ui/rogue/presets.ts
git commit -m "feat(server): generate and embed per-spec default settings catalog"
```

---

### Task 3: Parser eksportu addona WSE i detekcja specu

**Files:**
- Create: `sim/web/addon_import.go`
- Test: `sim/web/addon_import_test.go`

**Interfaces:**
- Consumes: `SpecDefaultsCatalog`, `GlyphsByClass` z Task 2.
- Produces:

```go
type AddonExport struct { /* pola zgodne z JSON addona */ }

type ParsedAddonCharacter struct {
	Name        string
	Realm       string
	Class       proto.Class
	Race        proto.Race
	Spec        proto.Spec
	Talents     string
	Glyphs      *proto.Glyphs
	Professions [2]proto.Profession
	Equipment   *proto.EquipmentSpec
}

func ParseAddonExport(data string, catalog *SpecDefaultsCatalog) (*ParsedAddonCharacter, error)
func DetectSpec(class proto.Class, talents string) (proto.Spec, error)
func TalentTree(talents string) int          // indeks drzewa z największą liczbą punktów (pierwsze max, 0 przy pustych)
func TalentTreePoints(talents string) [3]int // sumy cyfr w każdej z 3 gałęzi (obsługa 2 lub 3 segmentów)
func talentRank(talents string, tree, talent int) int // ranga talentu (cyfra) na pozycji talent w drzewie tree; 0 gdy brak
```

- `AddonExport` odwzorowuje JSON z `WowSimsExporter.lua`: `name`, `realm`, `race`, `class` (lowercase np. `"deathknight"` lub `"death knight"`? normalizuj jak `nameToClass` — porównuj po lowercase bez spacji), `talents`, `glyphs: {major: []string, minor: []string}`, `professions: [{name, level}]`, `gear: {items: [...]}` (elementy mogą być `null`; pole `enchant` opcjonalne, `gems` opcjonalne z zerami).
- `ParseAddonExport`:
  - pusta nazwa → błąd `"missing character name"`;
  - nieznana klasa/rasa → błąd z nazwą pola;
  - nieznana profesja → błąd z nazwą profesji; znane profesje mapuj po lowercase nazwy (`Alchemy`, `Blacksmithing`, `Enchanting`, `Engineering`, `Herbalism`, `Inscription`, `Jewelcrafting`, `Leatherworking`, `Mining`, `Skinning`, `Tailoring`);
  - glify: dopasuj nazwę (case-insensitive) w `catalog.GlyphsByClass[strconv.Itoa(int(class))]` (major do major, minor do minor); nieznany glif → błąd `"unknown glyph: <name>"`; ustaw `major1..3`/`minor1..3` (brakujące = 0);
  - gear: pomiń `null`, zachowaj kolejność, zbuduj `proto.ItemSpec{Id, Enchant, Gems}` (pomiń zerowe/trailing? zachowaj wartości jak w JSON; `gems` może być nil).
  - Spec: `DetectSpec(class, talents)`.
- `DetectSpec` reguły (na podstawie `TalentTree` + heurystyki ról; indeksy talentów zgodne z `ui/core/talents/trees/*.json`, liczone 0-based w obrębie drzewa):
  - Druid: 0→`SpecBalanceDruid`; 1→ `talentRank(talents, 1, 21) > 0` ("Protector of the Pack") ? `SpecFeralTankDruid` : `SpecFeralDruid`; 2→`SpecRestorationDruid`
  - Hunter→`SpecHunter`; Mage→`SpecMage`; Rogue→`SpecRogue`; Warlock→`SpecWarlock`
  - Paladin: 0→`SpecHolyPaladin`, 1→`SpecProtectionPaladin`, 2→`SpecRetributionPaladin`
  - Priest: 2→`SpecShadowPriest`, 0 lub 1→`SpecSmitePriest` (healing_priest tylko przez ręczną zmianę specu)
  - Shaman: 0→`SpecElementalShaman`, 1→`SpecEnhancementShaman`, 2→`SpecRestorationShaman`
  - Warrior: 2→`SpecProtectionWarrior`, 0 lub 1→`SpecWarrior`
  - Deathknight: 0→ `talentRank(talents, 0, 23) > 0` ("Will of the Necropolis") ? `SpecTankDeathknight` : `SpecDeathknight`; 1 lub 2→`SpecDeathknight` (inne tanki tylko przez ręczną zmianę specu)
  - nieznana klasa → błąd.

- [ ] **Step 1: Napisz testy `sim/web/addon_import_test.go`**

Użyj fxiturek JSON w testach (minimalny eksport addona: np. paladin blood elf `"class":"paladin"`, `"race":"Blood Elf"`, talenty `"0000000000000000000000000000000000000000000000000000000-0000000000000000000000000000000000000000000000000000000-53..."` lub poprawne talenty retry z `ui/retribution_paladin/presets.ts` `'53...'`; glify `"Glyph of Judgement"` itd.; profesje `[{"name":"Mining","level":450},{"name":"Jewelcrafting","level":443}]`; gear z itemami i `null` na pustym slocie). Testy:
- `TestParseAddonExportRetPaladin`: poprawnie mapuje klasę, rasę, spec `SpecRetributionPaladin`, talenty, glify (major1..3 ID zgadzają się z katalogiem), profesje (Mining, Jewelcrafting), equipment (null pominięty, enchant/gems zachowane).
- `TestParseAddonExportErrors`: pusta nazwa, nieznana klasa, nieznana rasa, nieznana profesja, nieznany glif → każdy zwraca błąd zawierający odpowiedni fragment.
- `TestDetectSpecTable`: tabela przypadków dla klas/drzew (w tym warrior 0→Warrior, 2→ProtectionWarrior; priest 1→SmitePriest, 2→ShadowPriest; paladin 0→HolyPaladin; druid 1 bez Protector of the Pack→FeralDruid; deathknight 0 bez Will of the Necropolis→Deathknight).
- `TestDetectSpecTankHeuristics`: talent string druida z rangą >0 na pozycji 21 feral tree → `SpecFeralTankDruid`; deathknight z rangą >0 na pozycji 23 blood tree → `SpecTankDeathknight`; ta sama pozycja 0 → warianty DPS.
- `TestTalentTreeAndPoints`: `"2500030023-302-053..."` daje poprawne sumy i drzewo; pusty string → drzewo 0; dwa segmenty `"5-3"` → punkty `[5,3,0]`; `talentRank` zwraca poprawną cyfrę i 0 dla indeksu poza zakresem.

- [ ] **Step 2: Uruchom testy — fail (brak implementacji)**

Run: `go test --tags=with_db ./sim/web -run 'TestParseAddon|TestDetectSpec|TestTalentTree' -v`
Expected: FAIL / build error.

- [ ] **Step 3: Zaimplementuj `sim/web/addon_import.go`**

Użyj `encoding/json` z typami pomocniczymi; `EquipmentSpec` buduj jako `&proto.EquipmentSpec{Items: items}`. Glify w `proto.Glyphs`. klasy/rasy mapuj ręcznymi mapami normalizującymi lowercase i usuwającymi spacje (zgodnie z `nameToClass`/`nameToRace` w UI: np. `"bloodelf"`→`RaceBloodElf`, `"deathknight"`→`ClassDeathknight`).

- [ ] **Step 4: Uruchom testy — PASS**

Run: `go test --tags=with_db ./sim/web -run 'TestParseAddon|TestDetectSpec|TestTalentTree' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add sim/web/addon_import.go sim/web/addon_import_test.go
git commit -m "feat(server): parse WSE addon exports and detect character spec"
```

---

### Task 4: Budowniczy profilu postaci z addona

**Files:**
- Create: `sim/web/profile.go`
- Test: `sim/web/profile_test.go`

**Interfaces:**
- Consumes: `SpecDefaultsCatalog`, `SpecDefaults`, `ParsedAddonCharacter` (Task 2, 3); `core.NewDefaultTarget()`.
- Produces:

```go
func DefaultEncounter() *proto.Encounter
func BuildProfileFromAddon(catalog *SpecDefaultsCatalog, parsed *ParsedAddonCharacter) (*proto.IndividualSimSettings, error)
func ParseProfileJSON(profileJSON string) (*proto.IndividualSimSettings, error)
func MarshalProfileJSON(p *proto.IndividualSimSettings) (string, error)
func (d *SpecDefaults) PlayerDefaultsProto() (*proto.Player, error)
func (d *SpecDefaults) RaidBuffsProto() (*proto.RaidBuffs, error)
func (d *SpecDefaults) PartyBuffsProto() (*proto.PartyBuffs, error)
func (d *SpecDefaults) DebuffsProto() (*proto.Debuffs, error)
func (d *SpecDefaults) EpWeightsProto() (*proto.UnitStats, error)
```

- `DefaultEncounter()`: `Duration: 180`, `DurationVariation: 5`, `ExecuteProportion_20: 0.2`, `ExecuteProportion_25: 0.25`, `ExecuteProportion_35: 0.35`, `Targets: []*proto.Target{core.NewDefaultTarget()}` (1 cel).
- `BuildProfileFromAddon`:
  1. pobierz `def, err := catalog.ForSpec(int32(parsed.Spec))`;
  2. `player, err := def.PlayerDefaultsProto()`;
  3. nadpisz z addona: `Name=parsed.Name`, `Class=parsed.Class`, `Race=parsed.Race`, `Equipment=parsed.Equipment`, `TalentsString=parsed.Talents`, `Glyphs=parsed.Glyphs`, `Profession1/2` (jeśli addon ma profesje; jeśli tylko jedną, drugą zostaw domyślną);
  4. zbuduj `IndividualSimSettings` z: `Player: player`, `RaidBuffs: def.RaidBuffsProto()`, `PartyBuffs: def.PartyBuffsProto()`, `Debuffs: def.DebuffsProto()`, `Encounter: DefaultEncounter()`, `EpWeightsStats: def.EpWeightsProto()`, `TargetDummies: 9` gdy `def.IsHealing` inaczej 0, `Tanks`: `[{Type: Player, Index: 0}]` gdy `def.IsTank` inaczej puste, `Settings`: `{Iterations: 3000, Phase: catalog.CurrentPhase, Faction: proto.Faction_Alliance, ShowDamageMetrics: !def.IsHealing, ShowThreatMetrics: def.IsTank, ShowHealingMetrics: def.IsHealing, Filters: {OneHandedWeapons: true, TwoHandedWeapons: true}}`.
  5. brak `ResolvedProfile` (nie ustawiamy).
- `ParseProfileJSON`: `protojson.UnmarshalOptions{DiscardUnknown: false}.Unmarshal`; błąd gdy niepoprawny JSON lub brak `Player`/`Class`.

- [ ] **Step 1: Napisz testy `sim/web/profile_test.go`**

- `TestBuildProfileFromAddonRetPaladin`: z parsowanego fixture ret paladina buduje profil; sprawdza `Player.Name/Class/Race/Equipment/TalentsString/Glyphs/Profession1/2`, `Rotation.Type == TypeAuto`, `Encounter.Duration == 180`, `len(Encounter.Targets)==1`, `Settings.Iterations==3000`, `RaidBuffs != nil`, `EpWeightsStats != nil`, `Tanks` puste dla DPS, brak `Resolved` (po prostu funkcja go nie zwraca).
- `TestBuildProfileFromAddonTankDefaults`: dla `SpecProtectionWarrior` (użyj parsed z klasą warrior i drzewem protection) `Tanks` ma 1 wpis `{Player, 0}`, `ShowThreatMetrics == true`, `InFrontOfTarget == true`.
- `TestParseProfileJSONRejectsInvalid`: `""`, `"{"`, `"{}"` → błąd.
- `TestDefaultEncounter`: 180s, 1 target, proporcje 0.2/0.25/0.35.

- [ ] **Step 2: Uruchom testy — FAIL**

Run: `go test --tags=with_db ./sim/web -run 'TestBuildProfile|TestParseProfile|TestDefaultEncounter' -v`
Expected: FAIL.

- [ ] **Step 3: Zaimplementuj `sim/web/profile.go`**

Parsowanie fragmentów JSON przez `protojson.Unmarshal` do odpowiednich protów (`proto.Player`, `proto.RaidBuffs`, `proto.PartyBuffs`, `proto.Debuffs`, `proto.UnitStats`); `protojson` akceptuje pola camelCase z generatora. Pamiętaj o `DiscardUnknown: true` przy fragmentach, jeśli generowane obiekty mają `$typeName`/dodatkowe pola (sprawdź na wygenerowanym JSON; jeśli takich pól nie ma, zostaw `false` w testach, by wykrywać literówki).

- [ ] **Step 4: Uruchom testy — PASS**

Run: `go test --tags=with_db ./sim/web -run 'TestBuildProfile|TestParseProfile|TestDefaultEncounter' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add sim/web/profile.go sim/web/profile_test.go
git commit -m "feat(server): build IndividualSimSettings profiles from addon imports"
```

---

### Task 5: Resolver rotacji Auto i budowniczy requestów Quick Sim / Stat Weights

**Files:**
- Create: `sim/web/rotation.go`
- Create: `sim/web/sim_request.go`
- Test: `sim/web/rotation_test.go`, `sim/web/sim_request_test.go`

**Interfaces:**
- Consumes: `SpecDefaultsCatalog`, `SpecDefaults`, `proto.IndividualSimSettings`, `core.ItemsByID` (z `--tags=with_db`), `core.RunRaidSim`, `core.StatWeights` (do testu integracyjnego).
- Produces:

```go
func ResolveRotation(def *SpecDefaults, profile *proto.IndividualSimSettings) (*proto.APLRotation, error)
func BuildQuickSimRequest(def *SpecDefaults, profile *proto.IndividualSimSettings, resolved *proto.IndividualSimSettings, randomSeed int64) (*proto.RaidSimRequest, error)
func BuildStatWeightsRequest(def *SpecDefaults, profile *proto.IndividualSimSettings, resolved *proto.IndividualSimSettings, randomSeed int64) (*proto.StatWeightsRequest, error)
```

- **Profil efektywny:** jeśli `resolved != nil` — używamy `resolved` (ma już zresolve'owaną rotację, sanitized gear z UI); w przeciwnym razie bierzemy `profile`. Rotacja: jeśli `effective.Player.Rotation != nil && effective.Player.Rotation.Type != APLRotation_TypeAuto` (np. `TypeAPL`) użyj jej; jeśli `nil`/`Unknown`/`Auto` → `ResolveRotation(def, effective)`.
- **Szybki sim (`BuildQuickSimRequest`):**
  - `player := proto.Clone(effective.Player).(*proto.Player)`; `player.Database = nil` (serwer ma `with_db`); `player.Rotation = rotation`;
  - `raid := core.SinglePlayerRaidProto(player, effective.PartyBuffs, effective.RaidBuffs, effective.Debuffs)`; ustaw `raid.Tanks = effective.Tanks`; `raid.TargetDummies = effective.TargetDummies` (jeśli SinglePlayerRaidProto ich nie ustawia — sprawdź implementację i skopiuj z effective).
  - `encounter := proto.Clone(effective.Encounter).(*proto.Encounter)`; jeśli nil → `DefaultEncounter()`;
  - `iterations`: z `effective.Settings.Iterations`, jeśli 0 → 3000; `phase`: z `effective.Settings.Phase`, jeśli 0 → `def`/catalog phase (przekaż `phase` w `def`? brak — użyj `effective.Settings.Phase` lub `proto` domyślnej; w praktyce profile zawsze mają phase z profilu/DefaultEncounter; dla safety stała `CurrentPhase = 5` w `sim_request.go`);
  - `SimOptions{Iterations: iterations, RandomSeed: randomSeed, DebugFirstIteration: false, Phase: phase}`;
  - zwróć `&proto.RaidSimRequest{Raid: raid, Encounter: encounter, SimOptions: simOptions}`.
- **Stat Weights (`BuildStatWeightsRequest`):**
  - `player` jak wyżej (z `Database=nil`, `Rotation=rotation`);
  - `tanks`: jeśli `len(effective.Tanks)>0` zostaw, inaczej puste;
  - `StatsToWeigh`: `[]proto.Stat` z `def.EpStats`; `PseudoStatsToWeigh`: `[]proto.PseudoStat` z `def.EpPseudoStats`; `EpReferenceStat: proto.Stat(def.EpReferenceStat)`;
  - `RaidBuffs`, `PartyBuffs`, `Debuffs`, `Encounter`, `SimOptions` jak w Quick Sim.
- **`ResolveRotation(def, profile)`** — reguły (drzewo z `TalentTree(profile.Player.TalentsString)`, `targets := len(profile.Encounter.Targets)`; dla pustego encounteru 1; rotacje pobieraj przez `def.Rotation(name)`; pusty APL dla Holy Paladin/Resto Druid/Resto Shaman to `&proto.APLRotation{}`):

| Spec (def.Directory) | Reguła |
|---|---|
| `balance_druid` | `"P3"` |
| `deathknight` | tree0: targets>5 → `"Blood Pesti AOE"`, else `"Blood DPS"`; tree1: points[0]>points[2] → `"Frost BL Pesti"`, else `"Frost UH Pesti"`; default: targets>1 → `"Unholy DND AOE"`, else main hand item handType==TwoHand → `"Unholy 2H SS"`, else `"Unholy DW SS"` |
| `elemental_shaman` | `"Default"` |
| `enhancement_shaman` | jeśli equipped itemy tworzą któryś z setów T9 4pc (`Triumphant Nobundo's Battlegear`, `Nobundo's Battlegear`, `Triumphant Thrall's Battlegear`, `Thrall's Battlegear` — sprawdź `SetName` itemów z `core.ItemsByID`) → `"Phase 3"`; else jeśli `shamanOptions.ImbueMh` to `proto.ShamanImbue_FlametongueWeapon` lub `proto.ShamanImbue_FlametongueWeaponDownrank` (pole w oneof `player.Spec` → `EnhancementShaman.Options.ImbueMh`): `mhId := mainHandItem.Id % 10_000_000`; jeśli 131004 lub 315008 → `"P2 Doomhammer FT"`, else `"Default FT"`; else `"Default WF"` |
| `feral_druid`, `feral_tank_druid` | `"APL Default"` |
| `healing_priest` | tree0 → `"Disc"`, else `"Holy"` |
| `holy_paladin`, `restoration_druid`, `restoration_shaman` | pusty APL |
| `hunter` | targets>=4 → `"AOE"`; tree0 → `"BM"`; tree1 → `"MM"`; else `"SV"` |
| `mage` | targets>3: tree0 `"Arcane AOE"`, tree1 `"Fire AOE"`, else `"Frost AOE"`; else tree0 `"Arcane"`, tree1: `talentRank(talents, 2, 3) > 0` (Ice Shards w drzewie frost) → `"Frostfire"` else `"Fire"`; else `"Frost"` |
| `protection_paladin` | `"Default (969)"` |
| `protection_warrior` | `"Default APL"` |
| `retribution_paladin` | `"Default"` |
| `rogue` | targets>=5 → `"Fan AOE"`; tree0 → `"Mutilate w/ Expose"`; tree1 → `"Combat w/ Expose"`; else `"Mutilate w/ Expose"` |
| `shadow_priest` | targets>4 → `"AOE (4+ targets)"`; targets>1 → `"AOE (2 to 4 targets)"`; else `"Default"` |
| `smite_priest` | `"Default"` |
| `tank_deathknight` | `"Blood Icy Touch"` |
| `warlock` | tree0 `"Affliction"`, tree1 `"Demo"`, else `"Destro"` |
| `warrior` | tree0 `"Arms + Sunder"`, else `"Fury + Sunder"` |

Pomocnicze: `talentRank` z Taska 3 (cyfra na pozycji `talent` w segmencie `tree`; 0 gdy brak).

- [ ] **Step 1: Napisz testy**

`sim/web/rotation_test.go`:
- `TestResolveRotationTable`: dla każdego specu minimalny profil z talentami ustawiającymi drzewo; sprawdź nazwę/istotne pola wybranej rotacji (np. porównaj z `def.Rotation(name)` przez `proto.Equal`; dla pustego APL `proto.Equal(got, &proto.APLRotation{})`).
- `TestResolveRotationBranches`: warrior 0 vs 1; mage fire tree z/bez Ice Shards (talent string z cyfrą na pozycji 3 w 3. segmencie); hunter targets 1 vs 4; mage targets 4; deathknight frost points[0]>points[2] vs odwrotnie; deathknight unholy 2H vs DW (itemy z `core.ItemsByID`: np. ID 40384 to 2H axe; znajdź 1H z `core.ItemsByID` o `HandType_HandTypeOneHand`); rogue targets 1 vs 5.

`sim/web/sim_request_test.go`:
- `TestBuildQuickSimRequestFromProfile`: profil z Task 4; sprawdź `Raid.Parties[0].Players[0].Rotation` równa wybranej rotacji (nie Auto), `Database == nil`, `Encounter.Duration == 180`, `SimOptions.Iterations == 3000`, `RandomSeed` przekazany.
- `TestBuildQuickSimRequestUsesResolvedProfile`: `profile` ma rotację Auto i gear A, `resolved` ma rotację `"Arms"` i gear B; wynik używa rotacji i gearu z `resolved`.
- `TestBuildStatWeightsRequest`: `StatsToWeigh` równe `def.EpStats`, `PseudoStatsToWeigh` równe `def.EpPseudoStats`, `EpReferenceStat` równe `def.EpReferenceStat`, rotacja zresolve'owana, `Iterations` z profilu (profil ustawiony na 5 w teście).
- `TestQuickSimRunsInCore`: zbuduj profil ProtectionWarrior z poprawnym eksportem addona, ustaw `Settings.Iterations = 5`, zbuduj request i wywołaj `core.RunRaidSim(req)`; sprawdź `result.ErrorResult == ""` i `result.RaidMetrics != nil` (DPS > 0). Uruchamiaj tylko z `--tags=with_db` (guard `if !core.WITH_DB { t.Skip(...) }`).

- [ ] **Step 2: Uruchom testy — FAIL**

Run: `go test --tags=with_db ./sim/web -run 'TestResolveRotation|TestBuildQuick|TestBuildStatWeights|TestQuickSimRuns' -v`
Expected: FAIL.

- [ ] **Step 3: Zaimplementuj `sim/web/rotation.go` i `sim/web/sim_request.go`**

Sprawdź w `sim/core` sygnatury: `core.SinglePlayerRaidProto(player, partyBuffs, raidBuffs, debuffs) *proto.Raid`, `core.RunRaidSim(req) *proto.RaidSimResult`, `core.StatWeights(req) *proto.StatWeightsResult`, `core.ItemsByID map[int32]core.Item` (pola `HandType`, `SetName`). Dla `enhancement_shaman`: sprawdź jak w Go wyciągnąć opcje z `profile.Player.Spec` (`GetEnhancementShaman().Options.ImbueMh`).

- [ ] **Step 4: Uruchom testy — PASS**

Run: `go test --tags=with_db ./sim/web -run 'TestResolveRotation|TestBuildQuick|TestBuildStatWeights|TestQuickSimRuns' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add sim/web/rotation.go sim/web/sim_request.go sim/web/rotation_test.go sim/web/sim_request_test.go
git commit -m "feat(server): resolve rotations and build quick sim / stat weights requests"
```

---

### Task 6: Kolejka symulacji i uruchamianie w `sim/core`

**Files:**
- Create: `sim/web/sim_queue.go`
- Test: `sim/web/sim_queue_test.go`

**Interfaces:**
- Consumes: `proto.RaidSimRequest`, `proto.StatWeightsRequest`, `core.RunRaidSimAsync`, `core.StatWeightsAsync`.
- Produces:

```go
type SimOutcome struct {
	Result any // *proto.RaidSimResult albo *proto.StatWeightsResult
	Err    error
}

type SimQueue struct { /* ... */ }

func NewSimQueue(workers int) *SimQueue // workers <= 0 -> 1
func (q *SimQueue) Submit(ctx context.Context, run func(progress func(*proto.ProgressMetrics)) (any, error), onProgress func(*proto.ProgressMetrics)) <-chan SimOutcome
func (q *SimQueue) Close()

func RunQuickSimRequest(ctx context.Context, req *proto.RaidSimRequest, onProgress func(*proto.ProgressMetrics)) (*proto.RaidSimResult, error)
func RunStatWeightsRequest(ctx context.Context, req *proto.StatWeightsRequest, onProgress func(*proto.ProgressMetrics)) (*proto.StatWeightsResult, error)
```

- `SimQueue`: kanał zadań i pula `workers` goroutines; `Submit` zwraca buforowany kanał (1 wynik), nie blokuje gdy kolejka zajęta (kolejka nieograniczona lub bufor dużo większy niż typowe użycie; jeśli `ctx` anulowany przed startem → outcome z `ctx.Err()`); `run` wykonuje się w workerze; panika w `run` → outcome z błędem (nie wywala procesu); `onProgress` wywoływane z gorączki symulacji, jeśli nie nil; `Close` zamyka kolejkę po zakończeniu oczekujących zadań (użyj `sync.WaitGroup`).
- `RunQuickSimRequest`: utwórz `reporter := make(chan *proto.ProgressMetrics)`; uruchom `go core.RunRaidSimAsync(req, reporter)`; czytaj z `reporter`, przekazuj do `onProgress`; przy `FinalRaidResult != nil` zwróć go; jeśli kanał zamknięty bez wyniku → błąd `"sim ended without result"`; obsłuż `ctx.Done()` (przerwij czytanie i zwróć `ctx.Err()`; symulacja w tle może dobiec, wyniku nie czekamy).
- `RunStatWeightsRequest`: analogicznie z `core.StatWeightsAsync` i `FinalWeightResult`.

- [ ] **Step 1: Napisz testy `sim/web/sim_queue_test.go`**

- `TestSimQueueRespectsWorkerLimit`: 3 zadania, 2 workerów, w `run` śledź licznik aktywnych i maksimum; sprawdź max == 2 i wszystkie wyniki zwrócone.
- `TestSimQueueFIFOAndResult`: kolejność startu zgodna z submit (przy 1 workerze).
- `TestSimQueueRecoversPanic`: `run` panikuje → outcome.Err != nil, kolejny task nadal się wykonuje.
- `TestSimQueueCanceledContext`: anulowany ctx → outcome.Err == context.Canceled.
- `TestRunQuickSimRequest`: załaduj profil ProtectionWarrior z fixture (iterations 5) → `RunQuickSimRequest` zwraca wynik bez błędu i z `RaidMetrics`.

- [ ] **Step 2: Uruchom testy — FAIL**

Run: `go test --tags=with_db ./sim/web -run 'TestSimQueue|TestRunQuickSimRequest' -v`
Expected: FAIL.

- [ ] **Step 3: Zaimplementuj `sim/web/sim_queue.go`**

Uwaga na deadlock: reporter kanał w `RunQuickSimRequest` musi być czytany w pętli; nie zamykaj go sam. `core.RunRaidSimAsync` wysyła postęp i wynik końcowy do reportera.

- [ ] **Step 4: Uruchom testy — PASS**

Run: `go test --tags=with_db ./sim/web -run 'TestSimQueue|TestRunQuickSimRequest' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add sim/web/sim_queue.go sim/web/sim_queue_test.go
git commit -m "feat(server): add queued async simulation runner"
```

---

### Task 7: Serwis postaci (import, profil, zmiana specu, własność)

**Files:**
- Create: `sim/web/character_service.go`
- Test: `sim/web/character_service_test.go`

**Interfaces:**
- Consumes: `Store` (Task 1), `SpecDefaultsCatalog` (Task 2), `ParseAddonExport` (Task 3), `BuildProfileFromAddon`, `ParseProfileJSON`, `MarshalProfileJSON`, `DetectSpec` (Task 4/3).
- Produces:

```go
type CharacterService struct { /* store, catalog */ }

func NewCharacterService(store *Store, catalog *SpecDefaultsCatalog) *CharacterService

type ImportResult struct {
	Character Character
	Created   bool
}

func (s *CharacterService) ImportAddon(ctx context.Context, ownerDiscordID, addonJSON string) (ImportResult, error)
func (s *CharacterService) List(ctx context.Context, ownerDiscordID string) ([]Character, error)
func (s *CharacterService) Get(ctx context.Context, ownerDiscordID, id string) (Character, error)
func (s *CharacterService) UpdateProfile(ctx context.Context, ownerDiscordID, id, profileJSON, resolvedProfileJSON string) (Character, error)
func (s *CharacterService) ChangeSpec(ctx context.Context, ownerDiscordID, id string, spec int32) (Character, error)
func (s *CharacterService) SetDefault(ctx context.Context, ownerDiscordID, id string) error
func (s *CharacterService) Delete(ctx context.Context, ownerDiscordID, id string) error

// SpecDirectory zwraca katalog UI dla specu (np. "protection_warrior") lub "" gdy nieznany.
func (s *CharacterService) SpecDirectory(spec int32) string
// SpecDirectoryForCharacter zwraca katalog UI dla postaci (przez catalog).
func (s *CharacterService) CharacterSpecDirectory(c Character) string
```

- `ImportAddon`: parsuje addon; jeśli `FindCharacterByName(owner, name)` znajdzie istniejącą → aktualizuje jej `Class/Spec/ProfileJSON/AddonJSON`, czyści `ResolvedProfileJSON`, zapisuje (`Updated`, `Created=false`); w przeciwnym razie `CreateCharacter` z nowym profilem i surowym `addonJSON` (`Created=true`). Błąd parsowania/nieznany spec zwracany bez zmian w DB.
- `UpdateProfile`: waliduje `profileJSON` przez `ParseProfileJSON`; jeśli `resolvedProfileJSON != ""` waliduje też; aktualizuje `profile_json`, `resolved_profile_json` (puste dozwolone), `updated_at`; nie zmienia `addon_json`, `spec`, `class`; zwraca zaktualizowaną postać.
- `ChangeSpec`: pobiera postać (własność!), sprawdza, że `spec` należy do tej samej klasy co `character.Class` (przez `catalog.ForSpec(spec)` i porównanie `def.Class`), wymaga niepustego `AddonJSON` (inaczej błąd `"character has no addon data to rebuild"`), parsuje addon i buduje profil od nowa z nowym `def`; ustawia `Spec`, `ProfileJSON`, `ResolvedProfileJSON=""`, `AddonJSON` zostaje; zapisuje.
- `SpecDirectory`: `catalog.ForSpec(spec)` → `def.Directory`; przy błędzie `""`.
- `SetDefault`/`Delete`/`Get`/`List` delegują do store (błędy własności jako `ErrNotFound`).

- [ ] **Step 1: Napisz testy `sim/web/character_service_test.go`** (store w `t.TempDir()`, katalog z `LoadSpecDefaults()`):

- `TestServiceImportCreatesThenUpdates`: pierwszy import `"Survikrowa"` → `Created=true`, postać ma `IsDefault=true`, `ProfileJSON` parsuje się, `AddonJSON` zapisane; drugi import tej samej nazwy (inny gear) → `Created=false`, ta sama `ID`, zaktualizowany profil, `IsDefault` nadal true; liczba postaci nadal 1.
- `TestServiceOwnershipIsolation`: user B nie może `Get`/`UpdateProfile`/`ChangeSpec`/`SetDefault`/`Delete` postaci A → `ErrNotFound`.
- `TestServiceUpdateProfileStoresResolved`: `UpdateProfile` z poprawnym profilem i resolved JSON zapisuje oba; z niepoprawnym profilem → błąd, dane bez zmian; z niepoprawnym resolved → błąd.
- `TestServiceChangeSpecRebuildsProfile`: postać paladina zaimportowana jako `SpecRetributionPaladin` zmieniona na `SpecProtectionPaladin` → `Spec` się zmienia, `ProfileJSON` ma inne domyślne (np. `Settings.ShowThreatMetrics == true`), `ResolvedProfileJSON == ""`; zmiana na spec innej klasy (np. `SpecWarrior`) → błąd; postać bez `AddonJSON` → błąd.
- `TestServiceDeleteAndDefault`: usunięcie domyślnej przestawia default na pozostałą.

- [ ] **Step 2: Uruchom testy — FAIL**

Run: `go test --tags=with_db ./sim/web -run TestService -v`
Expected: FAIL.

- [ ] **Step 3: Zaimplementuj `sim/web/character_service.go`**

Przy aktualizacji postaci w `ImportAddon` zachowaj `ID`, `CreatedAt`; ustaw `UpdatedAt` przez store. `ChangeSpec` po zbudowaniu nowego profilu używa `MarshalProfileJSON`.

- [ ] **Step 4: Uruchom wszystkie testy pakietu `sim/web` (poza wolnym `TestIndividualSim` można filtrować, ale pełny pakiet też musi przejść)**

Run: `go test --tags=with_db ./sim/web -run 'TestStore|TestSpecDefaults|TestParseAddon|TestDetectSpec|TestTalentTree|TestBuildProfile|TestParseProfile|TestDefaultEncounter|TestResolveRotation|TestBuildQuick|TestBuildStatWeights|TestQuickSimRuns|TestSimQueue|TestRunQuickSimRequest|TestService' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add sim/web/character_service.go sim/web/character_service_test.go
git commit -m "feat(server): add character service for addon imports, profiles and spec changes"
```
