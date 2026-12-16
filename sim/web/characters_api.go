package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

type characterSummaryJSON struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Realm         string `json:"realm"`
	Class         int32  `json:"class"`
	ClassName     string `json:"className"`
	Spec          int32  `json:"spec"`
	SpecName      string `json:"specName"`
	SpecDirectory string `json:"specDirectory"`
	IsDefault     bool   `json:"isDefault"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

type characterDetailJSON struct {
	characterSummaryJSON
	Profile json.RawMessage `json:"profile"`
}

type charactersResponseJSON struct {
	Characters []characterSummaryJSON `json:"characters"`
}

type characterResponseJSON struct {
	Character characterSummaryJSON `json:"character"`
}

type characterDetailResponseJSON struct {
	Character characterDetailJSON `json:"character"`
}

type importCharacterResponseJSON struct {
	Character characterSummaryJSON `json:"character"`
	Created   bool                 `json:"created"`
}

type specSummaryJSON struct {
	Spec      int32  `json:"spec"`
	SpecName  string `json:"specName"`
	Directory string `json:"directory"`
	Class     int32  `json:"class"`
	ClassName string `json:"className"`
}

type specsResponseJSON struct {
	Specs []specSummaryJSON `json:"specs"`
}

func (a *App) handleListSpecs(w http.ResponseWriter, r *http.Request) {
	if _, ok := authFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "not_authenticated")
		return
	}
	items := make([]specSummaryJSON, 0)
	if catalog := a.specCatalog(); catalog != nil {
		for _, def := range catalog.Specs {
			items = append(items, specSummaryJSON{
				Spec:      def.Spec,
				SpecName:  def.SpecName,
				Directory: def.Directory,
				Class:     def.Class,
				ClassName: strings.TrimPrefix(proto.Class_name[def.Class], "Class"),
			})
		}
		sort.Slice(items, func(i, j int) bool {
			return items[i].Spec < items[j].Spec
		})
	}
	writeJSON(w, http.StatusOK, specsResponseJSON{Specs: items})
}

func characterSummary(c Character, catalog *SpecDefaultsCatalog) characterSummaryJSON {
	className := strings.TrimPrefix(proto.Class_name[c.Class], "Class")

	specName := proto.Spec_name[c.Spec]
	specDirectory := ""
	if catalog != nil {
		if def, err := catalog.ForSpec(c.Spec); err == nil {
			if def.SpecName != "" {
				specName = def.SpecName
			}
			specDirectory = def.Directory
		}
	}

	return characterSummaryJSON{
		ID:            c.ID,
		Name:          c.Name,
		Realm:         c.Realm,
		Class:         c.Class,
		ClassName:     className,
		Spec:          c.Spec,
		SpecName:      specName,
		SpecDirectory: specDirectory,
		IsDefault:     c.IsDefault,
		CreatedAt:     c.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:     c.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func (a *App) specCatalog() *SpecDefaultsCatalog {
	if a.chars == nil {
		return nil
	}
	return a.chars.catalog
}

func (a *App) handleListCharacters(w http.ResponseWriter, r *http.Request) {
	info, ok := authFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "not_authenticated")
		return
	}
	chars, err := a.chars.List(r.Context(), info.User.DiscordUserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	catalog := a.specCatalog()
	items := make([]characterSummaryJSON, 0, len(chars))
	for _, c := range chars {
		items = append(items, characterSummary(c, catalog))
	}
	writeJSON(w, http.StatusOK, charactersResponseJSON{Characters: items})
}

func (a *App) handleImportCharacter(w http.ResponseWriter, r *http.Request) {
	info, ok := authFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "not_authenticated")
		return
	}
	var req struct {
		Addon string `json:"addon"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	result, err := a.chars.ImportAddon(r.Context(), info.User.DiscordUserID, req.Addon)
	if err != nil {
		if isValidationError(err) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, importCharacterResponseJSON{
		Character: characterSummary(result.Character, a.specCatalog()),
		Created:   result.Created,
	})
}

func (a *App) handleGetCharacter(w http.ResponseWriter, r *http.Request) {
	info, ok := authFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "not_authenticated")
		return
	}
	c, err := a.chars.Get(r.Context(), info.User.DiscordUserID, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	profile := bytes.TrimSpace([]byte(c.ProfileJSON))
	if len(profile) == 0 {
		profile = []byte("null")
	}
	writeJSON(w, http.StatusOK, characterDetailResponseJSON{
		Character: characterDetailJSON{
			characterSummaryJSON: characterSummary(c, a.specCatalog()),
			Profile:              json.RawMessage(profile),
		},
	})
}

func (a *App) handleUpdateCharacterProfile(w http.ResponseWriter, r *http.Request) {
	info, ok := authFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "not_authenticated")
		return
	}
	var req struct {
		Profile         json.RawMessage `json:"profile"`
		ResolvedProfile json.RawMessage `json:"resolvedProfile"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	profile := bytes.TrimSpace(req.Profile)
	if len(profile) == 0 || bytes.Equal(profile, []byte("null")) {
		writeError(w, http.StatusBadRequest, "invalid_profile")
		return
	}
	resolvedProfile := bytes.TrimSpace(req.ResolvedProfile)
	resolved := ""
	if len(resolvedProfile) > 0 && !bytes.Equal(resolvedProfile, []byte("null")) {
		resolved = string(resolvedProfile)
	}
	updated, err := a.chars.UpdateProfile(r.Context(), info.User.DiscordUserID, r.PathValue("id"), string(profile), resolved)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		if errors.Is(err, ErrConflict) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		if isValidationError(err) {
			writeError(w, http.StatusBadRequest, "invalid_profile")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, characterResponseJSON{
		Character: characterSummary(updated, a.specCatalog()),
	})
}

func (a *App) handleSetDefaultCharacter(w http.ResponseWriter, r *http.Request) {
	info, ok := authFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "not_authenticated")
		return
	}
	if err := a.chars.SetDefault(r.Context(), info.User.DiscordUserID, r.PathValue("id")); err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) handleChangeCharacterSpec(w http.ResponseWriter, r *http.Request) {
	info, ok := authFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "not_authenticated")
		return
	}
	var req struct {
		Spec *int32 `json:"spec"`
	}
	if err := readJSON(r, &req); err != nil || req.Spec == nil {
		writeError(w, http.StatusBadRequest, "invalid_spec")
		return
	}
	updated, err := a.chars.ChangeSpec(r.Context(), info.User.DiscordUserID, r.PathValue("id"), *req.Spec)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		if errors.Is(err, ErrConflict) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		if isValidationError(err) {
			writeError(w, http.StatusBadRequest, "invalid_spec")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, characterResponseJSON{
		Character: characterSummary(updated, a.specCatalog()),
	})
}

func (a *App) handleDeleteCharacter(w http.ResponseWriter, r *http.Request) {
	info, ok := authFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "not_authenticated")
		return
	}
	if err := a.chars.Delete(r.Context(), info.User.DiscordUserID, r.PathValue("id")); err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
