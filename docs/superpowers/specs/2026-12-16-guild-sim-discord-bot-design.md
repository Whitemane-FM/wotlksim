# Self-hosted gildyjny symulator z botem Discord — dokument projektowy

Data: 2026-12-16
Status: do akceptacji

## 1. Kontekst i cel

Chcemy rozszerzyć `wotlksim-whitemane` (symulator WoW WotLK dla Whitemane) o warstwę, która pozwala każdej gildii postawić u siebie własne „mini-Raidbots”:

- strona z symulatorem (dzisiejsze UI) z kontami i zapisanymi postaciami graczy,
- bot Discord z komendami slash do importu postaci i uruchamiania symulacji,
- proste, bezpieczne self-hostowanie w Dockerze.

Gracz dostaje upgrade itemu, chce szybko wejść na swoją postać w symulatorze, wybrać nowy item z listy przefiltrowanej pod jego klasę/spec i przesymulować set — albo zrobić to od razu komendą na Discordzie.

## 2. Decyzje podjęte przez użytkownika

1. **Self-host dla gildii:** każdy ma móc prosto postawić to u siebie (open-source), nie jest to zamknięta instancja tylko dla jednej osoby ani publiczny serwis dla całego realm.
2. **Wdrożenie:** Docker (docker-compose).
3. **Import postaci:** na start opieramy się na istniejącym addonie WSE-WowSimsExporter (już wspieranym przez `Addon Import` w repo), z ewentualnymi drobnymi poprawkami/forkiem.
4. **Import przez stronę i przez bota:** obie drogi mają działać i korzystać z tego samego backendu.
5. **Wiele postaci na użytkownika:** gracz może mieć kilka postaci i jedną **domyślną**, którą może zmienić komendą (np. `/character default <nazwa>`). Komendy symulacji bez wskazania postaci działają na domyślnej.
6. **Zakres symulacji MVP:** Quick Sim obecnego setu (z możliwością podmiany itemu w slocie) oraz Stat Weights. Bez innych trybów.
7. **Scenariusz:** jeden stały scenariusz dla Quick Sim i Stat Weights — bez opcji zmieniania długości walki, liczby celów, raid buffów itp.
8. **Logowanie:** ma być najbezpieczniejsze z możliwych (wybór techniczny oddany nam).
9. **Prywatność postaci:** każdy widzi i edytuje tylko swoje postaci; brak współdzielenia/podglądania cudzych.
10. **Po wybraniu postaci na stronie:** otwiera się pełny, dotychczasowy interfejs symulatora (wszystkie zakładki, gear picker, wykresy), z wczytanym setem i zapisem pod postacią.
11. **Wersje ulepszone itemów:** mają być normalnie widoczne i wybieralne na zwykłej liście itemów dla slotu (a nie tylko w zakładce „Upgrade”).
12. **Bot „też jak Raidbots”:** bot ma nie tylko importować postać, ale też samodzielnie symulować komendami i zwracać wynik w Discordzie.
13. **Profil jako źródło ustawień symulacji:** bot liczy na tym, co jest zapisane w profilu postaci (w tym zmiany długości walki, liczby celów, buffów, consumów, rotacji zrobione w pełnym UI). „Stały scenariusz” oznacza brak flag/opcji zmiany scenariusza w komendach bota — domyślnie jest to scenariusz z domyślnych ustawień UI, dopóki gracz sam czegoś w profilu nie zmieni.
14. **Widoczność odpowiedzi bota:** odpowiedzi bota są publiczne na kanale (nie efemeryczne), jak w Raidbots.
15. **Rozpoznawanie specu:** automatycznie po klasie i talentach (z heurystyką dla ról tank/DPS), z możliwością ręcznej zmiany przypisanego specu na stronie.

## 3. Zakres MVP

### W środku zakresu

- Logowanie przez Discord na stronie, konta powiązane z botem (ten sam Discord user ID).
- Dashboard „Moje postaci” + import z addona (wklejenie tekstu lub upload pliku) na stronie.
- Bot Discord: slash komendy do importu, listy/ustawiania domyślnej postaci, Quick Sim i Stat Weights.
- Zapis profili postaci w bazie po stronie serwera; właścicielem postaci jest konto Discord, które ją zaimportowało.
- Otwarcie zapisanej postaci w pełnym istniejącym UI symulatora dla jej specu; zmiany w UI (gear, talenty, itd.) zapisują się pod postacią.
- Quick Sim i Stat Weights liczone na serwerze z zapisanego profilu, na jednym stałym scenariuszu.
- Lista itemów w pickerze (zakładka Items dla slotu) zawiera wszystkie wersje itemów kwalifikujące się dla klasy/specu/slotu, w tym wersje ulepszone (`+1..+5`, niższe ilvl, itp.) — normalnie wybieralne i sortowalne jak pozostałe.
- Docker/compose + konfiguracja przez env + trwały wolumen na dane + dokumentacja self-hostingu.

### Poza zakresem MVP (non-goals)

- Inne tryby symulacji: Top Gear, Droptimizer, porównywanie talentów, bulk sim, raid sim, symulacje wieloosobowe.
- Konfigurowalne scenariusze walki i flagi typu fight length / enemy count / no buffs w bocie lub na stronie.
- Publiczny dostęp dla całego realm, rejestracja spoza skonfigurowanego serwera Discord, multi-tenant SaaS.
- Scrapowanie `logs.whitemane.gg` / armory; własny nowy addon (na start WSE).
- Przeglądanie, symulowanie i edytowanie cudzych postaci; role administracyjne i panel admina.
- Historia wersji/snapshotów postaci (trzymamy aktualny profil; ponowny import nadpisuje).
- Automatyczne pobieranie brakujących itemów z `db.whitemane.gg` w czasie działania; audyt kompletności bazy itemów względem db.whitemane.gg.

### Antycele (co byłoby porażką)

- Self-host wymagający wielu usług, ręcznej konfiguracji lub nieoczywistych kroków.
- Dziury bezpieczeństwa: dostęp do cudzych postaci, sesje dostępne dla JS, bot reagujący na obcym serwerze Discord.
- Bot bez kolejki/limitów, który zawiesza się lub wywala przy równoległych symulacjach.
- Ukryte wersje itemów albo wolny/nieczytelny picker uniemożliwiający szybkie testowanie upgrade'ów.
- Rozjazd między wynikiem Quick Sim w bocie a wynikiem tego samego setu w UI.

## 4. Nasze wybory projektowe (do sprawdzenia przez użytkownika)

Poniższe rzeczy nie były ustalane przez użytkownika — to nasze rekomendacje. Są oddzielone od decyzji z sekcji 2, żeby można je było łatwo zakwestionować.

### 4.1. Technologia i pakowanie

- **Jeden kontener Docker** z jednym procesem Go, który obsługuje: statyczne UI (wbudowane w binarkę), REST API kont/postaci, OAuth Discord, bota Discord oraz uruchamianie symulacji. Brak osobnych usług (poza opcjonalnym reverse proxy u hostera dla HTTPS).
- **Baza:** SQLite w pliku na wolumenie (np. `/data/wotlksim.db`), sterownik pure-Go (bez CGO), tryb WAL, proste migracje przy starcie.
- **Bot:** `discordgo`, komendy rejestrowane jako komendy gildyjne dla skonfigurowanego `DISCORD_GUILD_ID` (od razu widoczne, brak globalnego propagowania).
- **Build serwera z `-tags=with_db`:** pełna baza itemów (`assets/database/db.bin`) wkompilowana w binarkę, żeby symulacje botowe i serwerowe nie zależały od `player.database` przysyłanego przez przeglądarkę. Zapytania z UI nadal mogą przysyłać swoją bazę — nic w tym nie przeszkadza.
- **Docker:** wieloetapowy `Dockerfile` (etap Node buduje UI, etap Go buduje binarkę z osadzonym `dist`), `docker-compose.yml` z jednym serwisem, wolumenem danych i `env_file: .env`; `.env.example` z kompletem zmiennych i komentarzami; README z instrukcją (utworzenie aplikacji Discord, token, OAuth redirect, zaproszenie bota, uruchomienie).
- **Konfiguracja (env):** m.in. `PUBLIC_URL`, `PORT`/`HOST`, `DATA_DIR`, `DISCORD_BOT_TOKEN`, `DISCORD_CLIENT_ID`, `DISCORD_CLIENT_SECRET`, `DISCORD_GUILD_ID`; sensowne domyślne wartości dla reszty. Sekrety wyłącznie w env, nigdy w repo.

### 4.2. Uwierzytelnianie i bezpieczeństwo

- **Logowanie:** Discord OAuth2 (Authorization Code + `state`), scope `identify` + `guilds`; po callbacku weryfikujemy, że użytkownik należy do skonfigurowanego `DISCORD_GUILD_ID`. Osoby spoza serwera nie mogą się zalogować.
- **Sesje:** server-side w SQLite; w ciasteczku losowy token (256 bitów), w bazie tylko jego hash; cookie `HttpOnly`, `SameSite=Lax`, `Secure` gdy `PUBLIC_URL` jest https (na localhost http dozwolone bez Secure). Sesja ma czas wygasania i jest unieważniana przy wylogowaniu.
- **CSRF:** mutujące żądania API wymagają ochrony (weryfikacja `Origin`/`Sec-Fetch-Site` + token CSRF / custom header); brak polegania wyłącznie na ciasteczku.
- **Autoryzacja:** każde zapytanie o postać filtrowane po `owner_user_id` z sesji; próba dostępu do cudzej postaci zwraca 404 (bez ujawniania istnienia). Bot operuje wyłącznie na postaciach powiązanych z Discord user ID wywołującego i tylko na skonfigurowanym serwerze. Odpowiedzi bota (wyniki, lista, import) są publiczne na kanale — zgodnie z decyzją użytkownika; oznacza to, że nazwy postaci i wyniki symulacji mogą zobaczyć inni członkowie gildii, ale pełny profil i edycja pozostają dostępne tylko dla właściciela po zalogowaniu na stronie. Import przez bota nie powinien echo-wypisywać surowego JSON-a z addona w widocznej odpowiedzi.
- **Bot:** komendy rejestrowane i obsługiwane tylko dla `DISCORD_GUILD_ID`; interakcje spoza tego serwera odrzucane. Brak komend administracyjnych w MVP.
- **Limit zasobów:** symulacje botowe wchodzą do kolejki z ograniczoną współbieżnością (domyślnie 1 równoległa symulacja, konfigurowalne), żeby kilka osób nie zapchało maszyny.

### 4.3. Model danych (SQLite)

- `users`: `discord_user_id` (PK), `username`, `avatar`, `default_character_id` (nullable), `created_at`.
- `characters`: `id` (losowy/`uuid`), `owner_user_id` (FK), `name`, `realm` (opcjonalne), `class`, `spec` (przypisany spec-symulator, z możliwością ręcznej korekty), `profile` (JSON — kanoniczny `IndividualSimSettings` w protojson), `addon_json` (surowy eksport z addona, potrzebny do ponownego złożenia profilu przy zmianie specu; może być null dla postaci bez importu addonowego), `created_at`, `updated_at`; unikalność `(owner_user_id, name)` (case-insensitive) — ponowny import tej samej postaci nadpisuje profil.
- `sessions`: `token_hash` (PK), `user_id`, `created_at`, `expires_at`.
- Pierwsza zaimportowana postać użytkownika automatycznie zostaje domyślna; usunięcie domyślnej postaci wybiera inną (jeśli istnieje) lub zostawia brak.

### 4.4. Kanoniczny profil postaci i import addona

- **Kanoniczny format profilu:** `IndividualSimSettings` (protojson), dokładnie ten sam, którego dziś używają eksport/import JSON w UI. Dzięki temu UI może wczytać i zapisać profil bez zmian w protokołach, a serwer może z niego zbudować request symulacji.
- **Addon WSE** eksportuje JSON z polami: `name`, `realm`, `race`, `class`, `level`, `talents`, `glyphs` (nazwy major/minor), `professions` (nazwy + poziom), `spec`, `gear.items` (id, enchant, gems). Importer waliduje klasę/rasę/profesje/glyphy i mapuje je na enumy tak jak dzisiejszy `IndividualAddonImporter`.
- **Import przez stronę:** formularz „Import z addona” na dashboardzie (textarea lub upload pliku) → to samo API/import co bot. Import przez stronę może korzystać z logiki UI (bo i tak jesteśmy w przeglądarce) albo z endpointu serwerowego — decyzję o szczegółach zostawiamy planowi, ale efekt ma być identyczny z importem botowym.
- **Import przez bota:** slash komenda przyjmuje wklejony JSON z addona (opcjonalnie także jako załącznik pliku, jeśli zmieści się w limitach Discorda); zbyt długi tekst kończy się komunikatem z linkiem do importu na stronie.
- **Wspólny parser:** logika parsowania eksportu addona i składania profilu musi być dostępna po stronie serwera (Go), żeby bot mógł zaimportować postać bez otwierania przeglądarki. Parsowanie i walidacja mają być jednym źródłem prawdy (testy na przykładzie eksportu z addona).
- **Domyślne ustawienia per spec:** dziś domyślne talenty, glyphy, consumes, buffy/debuffy, opcje specu, domyślna rotacja/APL oraz lista statystyk do Stat Weights żyją w konfiguracjach UI w TypeScripcie (`ui/<spec>/sim.ts` + presety). Serwer potrzebuje ich, żeby złożyć kompletny profil z addona i policzyć symulację bez udziału przeglądarki. Wprowadzamy **generowany katalog domyślnych ustawień per spec** (JSON) powstający z istniejących konfiguracji UI w czasie builda (lub jako commitowany artefakt z targetem do regeneracji) i wkompilowany w serwer. Jedno źródło prawdy pozostaje w UI; nie duplikujemy tych danych ręcznie w Go.
- **Ponowny import:** ta sama nazwa postaci tego samego użytkownika = aktualizacja istniejącej postaci i jej profilu; inna nazwa = nowa postać. Nazwa pochodzi z eksportu addona (jeśli brak, import odrzucamy z czytelnym błędem).
- **Rozpoznawanie specu (strona symulatora):** addon WSE nie mapuje poprawnie wszystkich speców (np. feral tank vs feral DPS, DK tank vs DPS, holy paladin; jego pole `spec` bywa mylące), więc serwer wyznacza docelowy spec-symulator z klasy i stringu talentów (główna drzewka + heurystyka rozpoznająca rolę tank/DPS, np. po charakterystycznych talentach/gearze). Jeśli heurystyka jest niepewna lub gracz chce inny spec, może ręcznie zmienić przypisany spec na stronie (lista dostępnych speców dla klasy; zmiana przebudowuje profil z zapisanego `addon_json` i domyślnych nowego specu, zachowując dane postaci, i kieruje do właściwego UI).

### 4.5. Strona: dashboard i pełny symulator pod postacią

- **Dashboard postaci** (nowa strona pod istniejącą aplikacją Vite, np. `/wotlksim/characters/`): po zalogowaniu lista własnych postaci (nazwa, klasa/spec, rasa, znacznik domyślnej, data aktualizacji), akcje: Otwórz, Ustaw domyślną, Usuń; przycisk „Import z addona”. Dla niezalogowanych — ekran logowania przez Discord. Wejście na `/wotlksim/` może kierować do dashboardu lub dotychczasowej strony głównej z linkiem do logowania/postaci (szczegół UI do ustalenia w planie).
- **Otwarcie postaci:** przekierowanie do istniejącego pełnego UI właściwego specu (np. `/wotlksim/<spec>/?character=<id>`). UI w tym trybie:
  - czeka na zalogowanie/ładuje profil postaci z serwera zamiast `localStorage`,
  - wczytuje profil przez istniejące `fromProto`,
  - ustawia nazwę gracza na nazwę postaci,
  - nasłuchuje zmian i zapisuje profil z powrotem na serwer (debounce; z sygnalizacją stanu zapisu),
  - pokazuje link/powrót do dashboardu (drobny element w headerze),
  - pozwala zmienić przypisany spec postaci (np. gdy auto-detekcja wybrała feral DPS zamiast feral tank) — wybór przebudowuje profil z `addon_json` + domyślnych wybranego specu i przenosi do UI tego specu.
- **Zwykłe strony speców bez `character`** działają jak dotychczas (localStorage, linki, import/eksport) — nie psujemy istniejącego zachowania.
- **Wersje ulepszone itemów:** w `gear_picker.tsx` zakładka `Items` przestaje ukrywać wersje ulepszone (`isUpgradeVersion`) i wersje niższego ilvl — lista dla slotu pokazuje wszystkie kwalifikujące się wersje itemu z zachowanym filtrowaniem po klasie/specu/typie pancerza/broni, wyszukiwaniem, sortowaniem po EP i wyświetlaniem ilvl. Zakładka `Upgrade` może zostać jako wygoda, ale nie jest już jedynym miejscem wyboru tych wersji. Dotyczy to wszystkich speców.

### 4.6. Symulacje: stały scenariusz i wspólne liczenie

- **Scenariusz = domyślne ustawienia pojedynczego symulatora UI, zapisane w profilu:** domyślnie 180 s, 1 cel (domyślny target encounteru), domyślne raid/party/individual buffy i debuffy specu, domyślne consumes specu, domyślna rotacja/APL specu, 3000 iteracji, bieżąca faza. Bot uruchamia symulację na **pełnym profilu postaci zapisanym w bazie** — jeśli gracz zmienił w UI długość walki, liczbę celów, buffy, consumy, rotację, fazę itp., bot to uszanuje. W komendach bota nie ma flag ani opcji zmiany scenariusza.
- **Quick Sim:** request `RaidSimRequest` z jednym graczem zbudowany z profilu postaci; wynik to te same metryki, które pokazuje UI (DPS/HPS/TPS/DTPS/TMI/pDeath — w zależności od roli specu), plus czas trwania i informacja o iteracjach.
- **Stat Weights:** request `StatWeightsRequest` z profilu + listy `epStats`/`epPseudoStats`/`epReferenceStat` z katalogu domyślnych specu; zwracane EP/weights w formacie zrozumiałym w Discordzie (tabela/lista statystyk z wartościami; te same kolumny/metryki co w UI dla danej roli).
- **Spójność bot ↔ UI:** oba korzystają z tego samego profilu i tego samego budowniczego requestów. Requesty botowe budujemy po stronie Go z `IndividualSimSettings`; jeśli UI ma inną ścieżkę (np. resolver rotacji `getResolvedAplRotation`, walidacja nieaktywnych meta gemów), przenosimy te reguły do wspólnego budowniczego lub zapisujemy w profilu już zresolve'owaną rotację, tak aby wyniki się zgadzały. Test porównawczy: ten sam profil w UI i w bocie daje te same metryki (dla stałego ziarna/porównywalnych statystyk).
- **Kolejka:** botowe Quick Sim i Stat Weights przechodzą przez kolejkę zadań w procesie serwera; domyślnie jedno zadanie naraz, konfigurowalna liczba workerów. Podczas liczenia bot pokazuje/aktualizuje publiczną wiadomość o postępie, a po zakończeniu zwraca wynik. Błędy symulacji (np. nieobsługiwany spec, błąd danych) zwracane są jako czytelny komunikat, nie cichy fail.

### 4.7. Komendy bota (propozycja nazw — nasz wybór)

Wszystkie jako slash komendy gildyjne:

- `/character import data:<json>` — import/aktualizacja postaci z eksportu addona; odpowiedź z nazwą, klasą/specem i informacją, czy postać została dodana czy zaktualizowana.
- `/character list` — lista własnych postaci z oznaczeniem domyślnej.
- `/character default name:<nazwa>` — ustawia domyślną postać (z autouzupełnianiem własnych postaci).
- `/character delete name:<nazwa>` — usuwa własną postać (nasz dodatek dla kompletności zarządzania).
- `/sim [character:<nazwa>]` — Quick Sim domyślnej lub wskazanej własnej postaci.
- `/statweights [character:<nazwa>]` — Stat Weights domyślnej lub wskazanej własnej postaci.

Wszystkie odpowiedzi bota są publiczne w kanale (decyzja użytkownika). Wyniki w Discordzie jako embed z najważniejszymi metrykami i linkiem do postaci na stronie (jeśli `PUBLIC_URL` skonfigurowany). Autouzupełnianie nazw postaci pokazuje tylko postaci wywołującego użytkownika. Import nie wypisuje w odpowiedzi surowego JSON-a z addona.

### 4.8. API serwera (propozycja)

- `GET /auth/discord` → redirect do OAuth; `GET /auth/discord/callback` → wymiana kodu, weryfikacja gildii, utworzenie sesji, redirect na dashboard.
- `POST /api/auth/logout`
- `GET /api/me` — zalogowany użytkownik + informacja o CSRF.
- `GET /api/characters` — lista własnych postaci (bez pełnych profili).
- `POST /api/characters/import` — import z addona (JSON); zwraca postać.
- `GET /api/characters/{id}` — pełny profil (tylko właściciel).
- `PUT /api/characters/{id}/profile` — zapis profilu z UI (tylko właściciel).
- `POST /api/characters/{id}/default` — ustawienie domyślnej.
- `PUT /api/characters/{id}/spec` — ręczna zmiana przypisanego specu (przebudowa profilu z `addon_json` + domyślnych nowego specu).
- `DELETE /api/characters/{id}` — usunięcie postaci.
- Istniejące endpointy symulacji (`/raidSim`, `/raidSimAsync`, `/statWeights`, `/statWeightsAsync`, `/computeStats`, `/bulkSimAsync`, `/version`) zostają bez zmian; UI w trybie osadzonym korzysta z nich jak dotychczas.

### 4.9. Testy i weryfikacja

- Testy Go: parser importu addona (poprawne/niepoprawne dane, wszystkie klasy), budowniczy profilu i requestów (Quick Sim / Stat Weights), autoryzacja i własność postaci (API + bot), sesje/CSRF, kolejka symulacji, komendy bota (logika bez realnego Discorda — handler na interfejsie).
- Test spójności: profil z importu addona → request Quick Sim/Stat Weights → wynik niepusty i zgodny z oczekiwanym dla wybranego specu; porównanie wyniku botowego z wynikiem UI dla tego samego zapisanego profilu (tolerancja na RNG/ziarno).
- Frontend: `npx tsc --noEmit` + build Vite; test jednostkowy/regresyjny logiki filtra itemów (jeśli da się wydzielić czystą funkcję) oraz ręczna weryfikacja, że wersje ulepszone są widoczne w każdym slocie.
- Smoke test Dockera: `docker compose up` na czystym wolumenie, logowanie (testowy OAuth lub mock w środowisku testowym), import przez stronę, otwarcie postaci, import i symulacje przez bota (testowy serwer Discord lub mock).
- Nie wymagamy, żeby istniejące testy golden `sim/*` przechodziły — w repo forka są już nieaktualne wyniki dla wielu speców; nowe testy piszemy tak, by nie zależały od tych plików.

## 5. Co zostawiamy do rozstrzygnięcia w planie implementacji

- Dokładny mechanizm generowania katalogu domyślnych ustawień per spec z konfiguracji UI (np. skrypt Node/SSR w czasie builda vs. commitowany JSON z targetem `make`) i sposób jego wersjonowania w obrazie Dockera.
- Dokładne nazwy tras frontendu, wygląd dashboardu i sposób sygnalizacji zapisu w headerze symulatora.
- Dokładny format embedów wyników w Discordzie (kolumny metryk zależne od roli specu) i forma tabeli Stat Weights.
- Szczegóły migracji SQLite i ewentualny wybór biblioteki do sesji/CSRF.
- Dokładny kształt wieloetapowego `Dockerfile` i sposób uruchamiania builda UI/protobufów w obrazie (z uwzględnieniem obecnego `makefile` i Node 19 / Go 1.23 / protoc).
- Sposób testowania OAuth/Discorda bez prawdziwych sekretów (mocki/interfejsy).
