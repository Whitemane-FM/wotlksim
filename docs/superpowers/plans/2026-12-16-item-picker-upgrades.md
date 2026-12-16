# Item Picker Upgrade Versions Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Sprawić, żeby wersje ulepszone itemów (np. `Betrayer of Humanity` 232/238/245/251/258) były normalnie widoczne i wybieralne w zakładce `Items` pickera dla każdego slotu.

**Architecture:** Zmiana zawęża się do filtra listy itemów w `GearPicker.setData()` w `ui/core/components/gear_picker.tsx`: usuwamy wykluczanie wersji ulepszonych i duplikatów wersji z niższym ilvl. Reszta (sortowanie po EP, szukanie, zakładka `Upgrade`, filtrowanie po klasie/specu/slocie) zostaje bez zmian.

**Tech Stack:** TypeScript, Vite, protobuf-ts UI (istniejący kod `wotlksim-whitemane`).

**Spec:** `docs/superpowers/specs/2026-12-16-guild-sim-discord-bot-design.md`

## Global Constraints

- Node 19.8.0, Go 1.23, `npm ci` już zainstalowane; budowa UI: `npx tsc --noEmit` i `npx vite build` (lub `.\dev.ps1 ui`).
- Zmiana dotyczy wszystkich speców i wszystkich slotów; nie usuwamy zakładki `Upgrade`.
- Nie ruszamy istniejących nieaktualnych testów golden `sim/*`.
- Kod TS trzymamy w stylu otaczającego pliku (tabs, średniki, istniejące importy).

## Review Focus

- Item z wieloma wersjami (np. `Betrayer of Humanity`) pokazuje w `Items` wszystkie wersje z różnym ilvl i każda z nich equipuje właściwy item ID.
- Item z wersją niższego ilvl (`id + BASE_VERSION_ID_OFFSET`) pokazuje w `Items` obie wersje (niższą i oryginalną), a nie tylko jedną.
- Po wybraniu wersji ulepszonej picker zamyka się, item trafia do slotu, a lista wciąż sortuje się po EP i filtruje po wyszukiwaniu.
- Zakładka `Upgrade` nadal działa i nie duplikuje błędnie zawartości.
- `npx tsc --noEmit` nie zgłasza nieużywanych importów po zmianie filtra.

---

### Task 1: Pokaż wszystkie wersje itemów w zakładce Items

**Files:**
- Modify: `ui/core/components/gear_picker.tsx:471-482` (filtrowanie `eligibleItems` w `GearPicker.setData()`)
- Modify: `ui/core/components/gear_picker.tsx:23` (importy z `../upgrades`, jeśli po zmianie coś jest nieużywane)

**Interfaces:**
- Consumes: istniejące `eligibleItems: Array<Item>` przekazywane do `GearPicker` (już przefiltrowane po klasie/specu/slocie przez `Database`/`ItemFilter`).
- Produces: brak nowych eksportów; zmienione zachowanie `GearPicker`.

- [ ] **Step 1: Zmień filtr listy `Items` w `GearPicker.setData()`**

Zamiast filtrowania wykluczającego `isUpgradeVersion` i wersje z offsetem, przekaż całą listę `eligibleItems` do `this.addTab<Item>('Items', ...)`. Konkretnie zamień:

```ts
eligibleItems
	.filter(item =>
		item.id > BASE_VERSION_ID_OFFSET
			? true
			: !isUpgradeVersion(item.id) && !eligibleItemIds.has(item.id + BASE_VERSION_ID_OFFSET),
	)
	.map(item => {
```

na:

```ts
eligibleItems
	.map(item => {
```

Usuń nieużywane już importy (`BASE_VERSION_ID_OFFSET`, `isUpgradeVersion`) z linii 23, zostawiając `getUpgradeChain`, `getUpgradeLevel` (jeśli są dalej używane; sprawdź `tsc`). `eligibleItemIds` przestaje być potrzebne — usuń jego deklarację, jeśli nie jest używane gdzie indziej w `setData()`.

- [ ] **Step 2: Sprawdź typy**

Run: `npx tsc --noEmit`
Expected: brak błędów (w szczególności brak błędów o nieużywanych zmiennych/importach).

- [ ] **Step 3: Zbuduj UI**

Run: `.\dev.ps1 ui` (lub `npx vite build` jeśli serwer dev nie jest używany)
Expected: build kończy się sukcesem, `touch dist/wotlk/.dirstamp`.

- [ ] **Step 4: Zweryfikuj ręcznie w przeglądarce**

Na działającym serwerze (`.\dev.ps1 serve --no-launch`, `http://127.0.0.1:3333/wotlksim/`):

1. Wejdź na `http://127.0.0.1:3333/wotlksim/protection_warrior/` (lub inny spec z bronią 2H).
2. Otwórz picker slotu Main Hand → zakładka `Items`.
3. Potwierdź, że `Betrayer of Humanity` występuje w wersjach ilvl 226 oraz 232/238/245/251/258 (lub inne itemy z łańcuchem ulepszeń), a wybór wersji 258 zmienia equipped item na ID `1401014`.
4. Sprawdź, że wyszukiwanie i sortowanie po EP działają, a zakładka `Upgrade` nadal pokazuje łańcuch wersji.

- [ ] **Step 5: Commit**

```bash
git add ui/core/components/gear_picker.tsx
git commit -m "feat(ui): show item upgrade versions in the normal Items list"
```
