package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

type authedTestAPI struct {
	app    *App
	mux    *http.ServeMux
	chars  *CharacterService
	store  *Store
	tokenA string
	csrfA  string
	tokenB string
	csrfB  string
}

func newAuthedAPI(t *testing.T) *authedTestAPI {
	t.Helper()
	store := openTestStore(t)
	catalog := mustLoadCatalog(t)
	chars := NewCharacterService(store, catalog)
	app := NewApp(Config{SessionTTL: time.Hour}, store, chars, nil)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	app.now = func() time.Time { return now }
	mux := http.NewServeMux()
	app.RegisterRoutes(mux)

	tokenA, csrfA, _ := createTestSession(t, app, "user-a")
	tokenB, csrfB, _ := createTestSession(t, app, "user-b")
	return &authedTestAPI{
		app:    app,
		mux:    mux,
		chars:  chars,
		store:  store,
		tokenA: tokenA,
		csrfA:  csrfA,
		tokenB: tokenB,
		csrfB:  csrfB,
	}
}

func doRequest(t *testing.T, mux *http.ServeMux, method, path, body, sessionToken, csrf string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if sessionToken != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: sessionToken})
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func decodeJSONBody(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("decode JSON %q: %v", rec.Body.String(), err)
	}
}

func importViaAPI(t *testing.T, api *authedTestAPI, token, csrf, addon string) importCharacterResponseJSON {
	t.Helper()
	body, err := json.Marshal(map[string]string{"addon": addon})
	if err != nil {
		t.Fatalf("marshal import body: %v", err)
	}
	rec := doRequest(t, api.mux, http.MethodPost, "/api/characters/import", string(body), token, csrf)
	if rec.Code != http.StatusOK {
		t.Fatalf("import status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var resp importCharacterResponseJSON
	decodeJSONBody(t, rec, &resp)
	return resp
}

func listCharactersViaAPI(t *testing.T, api *authedTestAPI, token string) []characterSummaryJSON {
	t.Helper()
	rec := doRequest(t, api.mux, http.MethodGet, "/api/characters", "", token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Characters []characterSummaryJSON `json:"characters"`
	}
	decodeJSONBody(t, rec, &resp)
	return resp.Characters
}

func getCharacterViaAPI(t *testing.T, api *authedTestAPI, token, id string) characterDetailJSON {
	t.Helper()
	rec := doRequest(t, api.mux, http.MethodGet, "/api/characters/"+id, "", token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get character status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Character characterDetailJSON `json:"character"`
	}
	decodeJSONBody(t, rec, &resp)
	return resp.Character
}

func marshalProfileBody(t *testing.T, profile, resolved json.RawMessage) string {
	t.Helper()
	body, err := json.Marshal(map[string]json.RawMessage{
		"profile":         profile,
		"resolvedProfile": resolved,
	})
	if err != nil {
		t.Fatalf("marshal profile body: %v", err)
	}
	return string(body)
}

func TestCharactersAPISpecs(t *testing.T) {
	api := newAuthedAPI(t)

	rec := doRequest(t, api.mux, http.MethodGet, "/api/specs", "", "", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated specs status = %d, want 401", rec.Code)
	}
	if code := decodeError(t, rec); code != "not_authenticated" {
		t.Errorf("unauthenticated specs error = %q, want not_authenticated", code)
	}

	rec = doRequest(t, api.mux, http.MethodGet, "/api/specs", "", api.tokenA, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("specs status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("specs Cache-Control = %q, want no-store", cc)
	}
	var resp struct {
		Specs []struct {
			Spec      int32  `json:"spec"`
			SpecName  string `json:"specName"`
			Directory string `json:"directory"`
			Class     int32  `json:"class"`
			ClassName string `json:"className"`
		} `json:"specs"`
	}
	decodeJSONBody(t, rec, &resp)

	catalog := mustLoadCatalog(t)
	if len(resp.Specs) != len(catalog.Specs) {
		t.Fatalf("specs count = %d, want %d", len(resp.Specs), len(catalog.Specs))
	}
	prevSpec := int32(-1)
	foundRet := false
	for _, got := range resp.Specs {
		if got.Spec <= prevSpec {
			t.Errorf("specs not strictly sorted by spec: %d after %d", got.Spec, prevSpec)
		}
		prevSpec = got.Spec
		def, err := catalog.ForSpec(got.Spec)
		if err != nil {
			t.Fatalf("catalog.ForSpec(%d): %v", got.Spec, err)
		}
		wantClassName := strings.TrimPrefix(proto.Class_name[def.Class], "Class")
		if got.SpecName != def.SpecName {
			t.Errorf("spec %d specName = %q, want %q", got.Spec, got.SpecName, def.SpecName)
		}
		if got.Directory != def.Directory {
			t.Errorf("spec %d directory = %q, want %q", got.Spec, got.Directory, def.Directory)
		}
		if got.Class != def.Class {
			t.Errorf("spec %d class = %d, want %d", got.Spec, got.Class, def.Class)
		}
		if got.ClassName != wantClassName {
			t.Errorf("spec %d className = %q, want %q", got.Spec, got.ClassName, wantClassName)
		}
		if got.Spec == int32(proto.Spec_SpecRetributionPaladin) {
			foundRet = true
			if got.Directory != "retribution_paladin" || got.ClassName != "Paladin" {
				t.Errorf("retribution paladin entry = %+v", got)
			}
		}
	}
	if !foundRet {
		t.Errorf("specs response missing retribution paladin spec")
	}
}

func TestCharactersAPIRequiresAuthAndCSRF(t *testing.T) {
	api := newAuthedAPI(t)

	rec := doRequest(t, api.mux, http.MethodGet, "/api/characters", "", "", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list status = %d, want 401", rec.Code)
	}
	if code := decodeError(t, rec); code != "not_authenticated" {
		t.Errorf("unauthenticated list error = %q, want not_authenticated", code)
	}

	importBody, err := json.Marshal(map[string]string{"addon": survikrowaAddonJSON})
	if err != nil {
		t.Fatalf("marshal import body: %v", err)
	}
	rec = doRequest(t, api.mux, http.MethodPost, "/api/characters/import", string(importBody), api.tokenA, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("import without CSRF status = %d, want 403; body=%s", rec.Code, rec.Body.String())
	}
	if code := decodeError(t, rec); code != "invalid_csrf" {
		t.Errorf("import without CSRF error = %q, want invalid_csrf", code)
	}

	rec = doRequest(t, api.mux, http.MethodPost, "/api/characters/import", string(importBody), api.tokenA, api.csrfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("import with CSRF status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var importResp importCharacterResponseJSON
	decodeJSONBody(t, rec, &importResp)
	if !importResp.Created {
		t.Error("import with CSRF: created = false, want true")
	}

	rec = doRequest(t, api.mux, http.MethodGet, "/api/characters", "", "not-a-valid-token", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid cookie list status = %d, want 401", rec.Code)
	}
}

func TestCharactersAPIImportListGet(t *testing.T) {
	api := newAuthedAPI(t)

	imported := importViaAPI(t, api, api.tokenA, api.csrfA, survikrowaAddonJSON)
	if !imported.Created {
		t.Error("first import: created = false, want true")
	}
	c := imported.Character
	if c.ID == "" {
		t.Fatal("first import: empty character ID")
	}
	if c.Name != "Survikrowa" {
		t.Errorf("Name = %q, want Survikrowa", c.Name)
	}
	if c.Realm != "Whitemane" {
		t.Errorf("Realm = %q, want Whitemane", c.Realm)
	}
	if c.Class != int32(proto.Class_ClassPaladin) {
		t.Errorf("Class = %d, want paladin", c.Class)
	}
	if c.ClassName != "Paladin" {
		t.Errorf("ClassName = %q, want Paladin", c.ClassName)
	}
	if c.Spec != int32(proto.Spec_SpecRetributionPaladin) {
		t.Errorf("Spec = %d, want retribution paladin", c.Spec)
	}
	if c.SpecName != "SpecRetributionPaladin" {
		t.Errorf("SpecName = %q, want SpecRetributionPaladin", c.SpecName)
	}
	if c.SpecDirectory != "retribution_paladin" {
		t.Errorf("SpecDirectory = %q, want retribution_paladin", c.SpecDirectory)
	}
	if !c.IsDefault {
		t.Error("first import: isDefault = false, want true")
	}
	for label, ts := range map[string]string{"createdAt": c.CreatedAt, "updatedAt": c.UpdatedAt} {
		if _, err := time.Parse(time.RFC3339, ts); err != nil {
			t.Errorf("%s = %q is not RFC3339: %v", label, ts, err)
		}
		if !strings.HasSuffix(ts, "Z") {
			t.Errorf("%s = %q is not UTC RFC3339", label, ts)
		}
	}

	listed := listCharactersViaAPI(t, api, api.tokenA)
	if len(listed) != 1 {
		t.Fatalf("list returned %d characters, want 1", len(listed))
	}
	if listed[0].ID != c.ID || listed[0].Name != "Survikrowa" || !listed[0].IsDefault {
		t.Errorf("unexpected list entry: %+v", listed[0])
	}

	detail := getCharacterViaAPI(t, api, api.tokenA, c.ID)
	if detail.ID != c.ID || detail.Name != "Survikrowa" {
		t.Errorf("detail summary mismatch: %+v", detail.characterSummaryJSON)
	}
	profileRaw := bytes.TrimSpace(detail.Profile)
	if len(profileRaw) == 0 || profileRaw[0] != '{' {
		t.Fatalf("detail profile is not an embedded JSON object: %s", string(profileRaw))
	}
	var profile struct {
		Player struct {
			Class string `json:"class"`
		} `json:"player"`
	}
	if err := json.Unmarshal(profileRaw, &profile); err != nil {
		t.Fatalf("unmarshal detail profile: %v", err)
	}
	if profile.Player.Class == "" {
		t.Fatalf("detail profile missing player.class: %s", string(profileRaw))
	}
	if profile.Player.Class != "ClassPaladin" {
		t.Errorf("detail profile player.class = %q, want ClassPaladin", profile.Player.Class)
	}

	reimported := importViaAPI(t, api, api.tokenA, api.csrfA, survikrowaAddonJSON)
	if reimported.Created {
		t.Error("re-import: created = true, want false")
	}
	if reimported.Character.ID != c.ID {
		t.Errorf("re-import ID = %q, want %q", reimported.Character.ID, c.ID)
	}
	if listed := listCharactersViaAPI(t, api, api.tokenA); len(listed) != 1 {
		t.Errorf("list after re-import returned %d characters, want 1", len(listed))
	}

	rec := doRequest(t, api.mux, http.MethodPost, "/api/characters/import", `{"addon":"{"}`, api.tokenA, api.csrfA)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid import status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	} else {
		_ = decodeError(t, rec)
	}
}

func TestCharactersAPIOwnershipIsolation(t *testing.T) {
	api := newAuthedAPI(t)
	ctx := context.Background()

	aChar := importViaAPI(t, api, api.tokenA, api.csrfA, survikrowaAddonJSON).Character
	bChar := importViaAPI(t, api, api.tokenB, api.csrfB, secondCharacterAddonJSON).Character

	before, err := api.chars.Get(ctx, "user-a", aChar.ID)
	if err != nil {
		t.Fatalf("Get A before: %v", err)
	}

	bList := listCharactersViaAPI(t, api, api.tokenB)
	if len(bList) != 1 {
		t.Fatalf("B list returned %d characters, want 1", len(bList))
	}
	if bList[0].ID != bChar.ID {
		t.Errorf("B list ID = %q, want %q", bList[0].ID, bChar.ID)
	}
	for _, c := range bList {
		if c.ID == aChar.ID {
			t.Fatal("B list contains A's character")
		}
	}

	customProfile := `{"player":{"name":"Survikrowa","class":"ClassPaladin"},"settings":{"iterations":100}}`
	resolvedProfile := `{"player":{"name":"Survikrowa","class":"ClassPaladin"},"settings":{"iterations":5000}}`

	rec := doRequest(t, api.mux, http.MethodGet, "/api/characters/"+aChar.ID, "", api.tokenB, "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("B GET A character status = %d, want 404", rec.Code)
	} else if code := decodeError(t, rec); code != "not_found" {
		t.Errorf("B GET A character error = %q, want not_found", code)
	}

	rec = doRequest(t, api.mux, http.MethodPut, "/api/characters/"+aChar.ID+"/profile",
		marshalProfileBody(t, json.RawMessage(customProfile), json.RawMessage(resolvedProfile)), api.tokenB, api.csrfB)
	if rec.Code != http.StatusNotFound {
		t.Errorf("B PUT A profile status = %d, want 404", rec.Code)
	} else if code := decodeError(t, rec); code != "not_found" {
		t.Errorf("B PUT A profile error = %q, want not_found", code)
	}

	rec = doRequest(t, api.mux, http.MethodPost, "/api/characters/"+aChar.ID+"/default", "", api.tokenB, api.csrfB)
	if rec.Code != http.StatusNotFound {
		t.Errorf("B POST A default status = %d, want 404", rec.Code)
	} else if code := decodeError(t, rec); code != "not_found" {
		t.Errorf("B POST A default error = %q, want not_found", code)
	}

	specBody, err := json.Marshal(map[string]int32{"spec": int32(proto.Spec_SpecProtectionPaladin)})
	if err != nil {
		t.Fatalf("marshal spec body: %v", err)
	}
	rec = doRequest(t, api.mux, http.MethodPut, "/api/characters/"+aChar.ID+"/spec", string(specBody), api.tokenB, api.csrfB)
	if rec.Code != http.StatusNotFound {
		t.Errorf("B PUT A spec status = %d, want 404", rec.Code)
	} else if code := decodeError(t, rec); code != "not_found" {
		t.Errorf("B PUT A spec error = %q, want not_found", code)
	}

	rec = doRequest(t, api.mux, http.MethodDelete, "/api/characters/"+aChar.ID, "", api.tokenB, api.csrfB)
	if rec.Code != http.StatusNotFound {
		t.Errorf("B DELETE A character status = %d, want 404", rec.Code)
	} else if code := decodeError(t, rec); code != "not_found" {
		t.Errorf("B DELETE A character error = %q, want not_found", code)
	}

	after, err := api.chars.Get(ctx, "user-a", aChar.ID)
	if err != nil {
		t.Fatalf("Get A after: %v", err)
	}
	if after.Name != before.Name ||
		after.Class != before.Class ||
		after.Spec != before.Spec ||
		after.ProfileJSON != before.ProfileJSON ||
		after.ResolvedProfileJSON != before.ResolvedProfileJSON ||
		after.AddonJSON != before.AddonJSON ||
		after.IsDefault != before.IsDefault {
		t.Errorf("A character changed after B requests:\nbefore=%+v\nafter=%+v", before, after)
	}
}

func TestCharactersAPIProfileUpdate(t *testing.T) {
	api := newAuthedAPI(t)
	ctx := context.Background()

	imported := importViaAPI(t, api, api.tokenA, api.csrfA, survikrowaAddonJSON).Character
	id := imported.ID
	customProfile := `{"player":{"name":"Survikrowa","class":"ClassPaladin"},"settings":{"iterations":100}}`
	resolvedProfile := `{"player":{"name":"Survikrowa","class":"ClassPaladin"},"settings":{"iterations":5000}}`

	rec := doRequest(t, api.mux, http.MethodPut, "/api/characters/"+id+"/profile",
		marshalProfileBody(t, json.RawMessage(customProfile), json.RawMessage(resolvedProfile)), api.tokenA, api.csrfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT profile status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var putResp struct {
		Character characterSummaryJSON `json:"character"`
	}
	decodeJSONBody(t, rec, &putResp)
	if putResp.Character.ID != id || putResp.Character.Name != "Survikrowa" {
		t.Errorf("PUT profile returned unexpected character: %+v", putResp.Character)
	}

	detail := getCharacterViaAPI(t, api, api.tokenA, id)
	var decoded struct {
		Settings struct {
			Iterations int `json:"iterations"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(detail.Profile, &decoded); err != nil {
		t.Fatalf("unmarshal updated profile: %v", err)
	}
	if decoded.Settings.Iterations != 100 {
		t.Errorf("GET profile settings.iterations = %d, want 100", decoded.Settings.Iterations)
	}
	stored, err := api.chars.Get(ctx, "user-a", id)
	if err != nil {
		t.Fatalf("Get after profile update: %v", err)
	}
	if stored.ProfileJSON != customProfile {
		t.Errorf("stored ProfileJSON = %q, want %q", stored.ProfileJSON, customProfile)
	}
	if stored.ResolvedProfileJSON != resolvedProfile {
		t.Errorf("stored ResolvedProfileJSON = %q, want %q", stored.ResolvedProfileJSON, resolvedProfile)
	}

	rec = doRequest(t, api.mux, http.MethodPut, "/api/characters/"+id+"/profile",
		marshalProfileBody(t, json.RawMessage(`{}`), json.RawMessage(resolvedProfile)), api.tokenA, api.csrfA)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("PUT invalid profile status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	} else {
		_ = decodeError(t, rec)
	}

	for _, invalidResolved := range []string{`"not-an-object"`, `123`, `[]`} {
		rec = doRequest(t, api.mux, http.MethodPut, "/api/characters/"+id+"/profile",
			marshalProfileBody(t, json.RawMessage(customProfile), json.RawMessage(invalidResolved)), api.tokenA, api.csrfA)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("PUT resolved %s status = %d, want 400; body=%s", invalidResolved, rec.Code, rec.Body.String())
		} else {
			_ = decodeError(t, rec)
		}
	}

	unchanged, err := api.chars.Get(ctx, "user-a", id)
	if err != nil {
		t.Fatalf("Get after invalid profile updates: %v", err)
	}
	if unchanged.ProfileJSON != customProfile || unchanged.ResolvedProfileJSON != resolvedProfile {
		t.Errorf("invalid profile updates modified stored data: %+v", unchanged)
	}

	rec = doRequest(t, api.mux, http.MethodPut, "/api/characters/"+id+"/profile",
		marshalProfileBody(t, json.RawMessage(customProfile), json.RawMessage(`null`)), api.tokenA, api.csrfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT null resolved status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	cleared, err := api.chars.Get(ctx, "user-a", id)
	if err != nil {
		t.Fatalf("Get after null resolved: %v", err)
	}
	if cleared.ResolvedProfileJSON != "" {
		t.Errorf("ResolvedProfileJSON after null = %q, want empty", cleared.ResolvedProfileJSON)
	}
}

func TestCharactersAPICorruptStoredProfileReturnsInternalError(t *testing.T) {
	api := newAuthedAPI(t)
	imported := importViaAPI(t, api, api.tokenA, api.csrfA, survikrowaAddonJSON).Character

	if _, err := api.store.db.Exec(`UPDATE characters SET profile_json = ? WHERE id = ?`, `{"player":`, imported.ID); err != nil {
		t.Fatalf("corrupt stored profile: %v", err)
	}

	rec := doRequest(t, api.mux, http.MethodGet, "/api/characters/"+imported.ID, "", api.tokenA, "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("GET corrupt profile status = %d, want 500; body=%s", rec.Code, rec.Body.String())
	}
	if code := decodeError(t, rec); code != "internal_error" {
		t.Errorf("GET corrupt profile error = %q, want internal_error", code)
	}
	if strings.Contains(rec.Body.String(), "player") {
		t.Errorf("response leaked internal profile details: %s", rec.Body.String())
	}
}

func TestCharactersAPIInternalErrorsAreNotLeaked(t *testing.T) {
	api := newAuthedAPI(t)
	imported := importViaAPI(t, api, api.tokenA, api.csrfA, survikrowaAddonJSON).Character

	if _, err := api.store.db.Exec(`CREATE TRIGGER fail_character_update BEFORE UPDATE ON characters BEGIN SELECT RAISE(ABORT, 'boom internal storage detail'); END`); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}

	assertNoLeak := func(t *testing.T, rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500; body=%s", rec.Code, rec.Body.String())
		}
		if code := decodeError(t, rec); code != "internal_error" {
			t.Errorf("error = %q, want internal_error", code)
		}
		body := rec.Body.String()
		if strings.Contains(body, "boom") || strings.Contains(body, "update character") {
			t.Errorf("response leaked internal error details: %s", body)
		}
	}

	customProfile := `{"player":{"name":"Survikrowa","class":"ClassPaladin"},"settings":{"iterations":100}}`
	t.Run("update profile storage error", func(t *testing.T) {
		rec := doRequest(t, api.mux, http.MethodPut, "/api/characters/"+imported.ID+"/profile",
			marshalProfileBody(t, json.RawMessage(customProfile), json.RawMessage(`null`)), api.tokenA, api.csrfA)
		assertNoLeak(t, rec)
	})
	t.Run("change spec storage error", func(t *testing.T) {
		specBody, err := json.Marshal(map[string]int32{"spec": int32(proto.Spec_SpecProtectionPaladin)})
		if err != nil {
			t.Fatalf("marshal spec body: %v", err)
		}
		rec := doRequest(t, api.mux, http.MethodPut, "/api/characters/"+imported.ID+"/spec", string(specBody), api.tokenA, api.csrfA)
		assertNoLeak(t, rec)
	})
	t.Run("import storage error", func(t *testing.T) {
		body, err := json.Marshal(map[string]string{"addon": survikrowaAddonJSON})
		if err != nil {
			t.Fatalf("marshal import body: %v", err)
		}
		rec := doRequest(t, api.mux, http.MethodPost, "/api/characters/import", string(body), api.tokenA, api.csrfA)
		assertNoLeak(t, rec)
	})

	t.Run("update profile validation error stays 400", func(t *testing.T) {
		rec := doRequest(t, api.mux, http.MethodPut, "/api/characters/"+imported.ID+"/profile",
			marshalProfileBody(t, json.RawMessage(`{}`), json.RawMessage(`null`)), api.tokenA, api.csrfA)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
		if code := decodeError(t, rec); code != "invalid_profile" {
			t.Errorf("error = %q, want invalid_profile", code)
		}
	})
	t.Run("change spec validation error stays 400", func(t *testing.T) {
		specBody, err := json.Marshal(map[string]int32{"spec": int32(proto.Spec_SpecWarrior)})
		if err != nil {
			t.Fatalf("marshal spec body: %v", err)
		}
		rec := doRequest(t, api.mux, http.MethodPut, "/api/characters/"+imported.ID+"/spec", string(specBody), api.tokenA, api.csrfA)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
		if code := decodeError(t, rec); code != "invalid_spec" {
			t.Errorf("error = %q, want invalid_spec", code)
		}
	})
}

func TestCharactersAPIDefaultSpecDelete(t *testing.T) {
	api := newAuthedAPI(t)
	ctx := context.Background()

	first := importViaAPI(t, api, api.tokenA, api.csrfA, survikrowaAddonJSON).Character
	second := importViaAPI(t, api, api.tokenA, api.csrfA, secondCharacterAddonJSON).Character
	if !first.IsDefault {
		t.Fatal("first imported character should be default")
	}
	if second.IsDefault {
		t.Fatal("second imported character should not be default")
	}

	rec := doRequest(t, api.mux, http.MethodPost, "/api/characters/"+second.ID+"/default", "", api.tokenA, api.csrfA)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("POST default status = %d, want 204; body=%s", rec.Code, rec.Body.String())
	}
	listed := listCharactersViaAPI(t, api, api.tokenA)
	if len(listed) != 2 {
		t.Fatalf("list returned %d characters, want 2", len(listed))
	}
	defaults := map[string]bool{}
	for _, c := range listed {
		defaults[c.ID] = c.IsDefault
	}
	if defaults[first.ID] {
		t.Error("first character still default after setting second as default")
	}
	if !defaults[second.ID] {
		t.Error("second character is not default after POST default")
	}

	specBody, err := json.Marshal(map[string]int32{"spec": int32(proto.Spec_SpecProtectionPaladin)})
	if err != nil {
		t.Fatalf("marshal spec body: %v", err)
	}
	rec = doRequest(t, api.mux, http.MethodPut, "/api/characters/"+first.ID+"/spec", string(specBody), api.tokenA, api.csrfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT spec status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var specResp struct {
		Character characterSummaryJSON `json:"character"`
	}
	decodeJSONBody(t, rec, &specResp)
	if specResp.Character.Spec != int32(proto.Spec_SpecProtectionPaladin) {
		t.Errorf("Spec = %d, want protection paladin", specResp.Character.Spec)
	}
	if specResp.Character.SpecName != "SpecProtectionPaladin" {
		t.Errorf("SpecName = %q, want SpecProtectionPaladin", specResp.Character.SpecName)
	}
	if specResp.Character.SpecDirectory != "protection_paladin" {
		t.Errorf("SpecDirectory = %q, want protection_paladin", specResp.Character.SpecDirectory)
	}

	detail := getCharacterViaAPI(t, api, api.tokenA, first.ID)
	var profile struct {
		Settings struct {
			ShowThreatMetrics *bool `json:"showThreatMetrics"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(detail.Profile, &profile); err != nil {
		t.Fatalf("unmarshal protection profile: %v", err)
	}
	if profile.Settings.ShowThreatMetrics == nil || !*profile.Settings.ShowThreatMetrics {
		t.Errorf("protection profile showThreatMetrics = %v, want true", profile.Settings.ShowThreatMetrics)
	}

	wrongClassSpec, err := json.Marshal(map[string]int32{"spec": int32(proto.Spec_SpecWarrior)})
	if err != nil {
		t.Fatalf("marshal wrong class spec: %v", err)
	}
	rec = doRequest(t, api.mux, http.MethodPut, "/api/characters/"+first.ID+"/spec", string(wrongClassSpec), api.tokenA, api.csrfA)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("PUT wrong-class spec status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	} else {
		_ = decodeError(t, rec)
	}
	unchanged, err := api.chars.Get(ctx, "user-a", first.ID)
	if err != nil {
		t.Fatalf("Get after wrong-class spec: %v", err)
	}
	if unchanged.Spec != int32(proto.Spec_SpecProtectionPaladin) {
		t.Errorf("wrong-class spec changed stored spec to %d", unchanged.Spec)
	}

	rec = doRequest(t, api.mux, http.MethodDelete, "/api/characters/"+second.ID, "", api.tokenA, api.csrfA)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE default status = %d, want 204; body=%s", rec.Code, rec.Body.String())
	}
	remaining := listCharactersViaAPI(t, api, api.tokenA)
	if len(remaining) != 1 {
		t.Fatalf("list after delete returned %d characters, want 1", len(remaining))
	}
	if remaining[0].ID != first.ID {
		t.Errorf("remaining character ID = %q, want %q", remaining[0].ID, first.ID)
	}
	if !remaining[0].IsDefault {
		t.Error("remaining character is not default after deleting default")
	}
}
