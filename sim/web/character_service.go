package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/wowsims/wotlk/sim/core/proto"
)

type CharacterService struct {
	store   *Store
	catalog *SpecDefaultsCatalog
}

// validationError marks errors caused by invalid client input, as opposed to
// storage or internal failures, so handlers can map them to 400 safely.
type validationError struct {
	err error
}

func (e validationError) Error() string { return e.err.Error() }
func (e validationError) Unwrap() error { return e.err }

func invalidInputError(err error) error {
	if err == nil {
		return nil
	}
	return validationError{err: err}
}

func isValidationError(err error) bool {
	var v validationError
	return errors.As(err, &v)
}

func NewCharacterService(store *Store, catalog *SpecDefaultsCatalog) *CharacterService {
	return &CharacterService{store: store, catalog: catalog}
}

type ImportResult struct {
	Character Character
	Created   bool
}

func (s *CharacterService) ImportAddon(ctx context.Context, ownerDiscordID, addonJSON string) (ImportResult, error) {
	parsed, err := ParseAddonExport(addonJSON, s.catalog)
	if err != nil {
		return ImportResult{}, invalidInputError(err)
	}
	profile, err := BuildProfileFromAddon(s.catalog, parsed)
	if err != nil {
		return ImportResult{}, invalidInputError(err)
	}
	profileJSON, err := MarshalProfileJSON(profile)
	if err != nil {
		return ImportResult{}, err
	}

	existing, err := s.store.FindCharacterByName(ctx, ownerDiscordID, parsed.Name)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return ImportResult{}, err
	}

	if errors.Is(err, ErrNotFound) {
		created, err := s.store.CreateCharacter(ctx, Character{
			OwnerDiscordID: ownerDiscordID,
			Name:           parsed.Name,
			Realm:          parsed.Realm,
			Class:          int32(parsed.Class),
			Spec:           int32(parsed.Spec),
			ProfileJSON:    profileJSON,
			AddonJSON:      addonJSON,
		})
		if err != nil {
			return ImportResult{}, err
		}
		return ImportResult{Character: created, Created: true}, nil
	}

	existing.Class = int32(parsed.Class)
	existing.Spec = int32(parsed.Spec)
	existing.ProfileJSON = profileJSON
	existing.ResolvedProfileJSON = ""
	existing.AddonJSON = addonJSON
	updated, err := s.store.UpdateCharacter(ctx, existing)
	if err != nil {
		return ImportResult{}, err
	}
	return ImportResult{Character: updated, Created: false}, nil
}

func (s *CharacterService) List(ctx context.Context, ownerDiscordID string) ([]Character, error) {
	return s.store.ListCharacters(ctx, ownerDiscordID)
}

func (s *CharacterService) Get(ctx context.Context, ownerDiscordID, id string) (Character, error) {
	return s.store.GetCharacter(ctx, ownerDiscordID, id)
}

// IsRegistered reports whether the Discord user has logged into the web app at
// least once (i.e. has a users row). Bot commands use it to ask unregistered
// members to log in on the website before importing characters.
func (s *CharacterService) IsRegistered(ctx context.Context, discordUserID string) (bool, error) {
	_, err := s.store.GetUser(ctx, discordUserID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *CharacterService) UpdateProfile(ctx context.Context, ownerDiscordID, id, profileJSON, resolvedProfileJSON string) (Character, error) {
	c, err := s.store.GetCharacter(ctx, ownerDiscordID, id)
	if err != nil {
		return Character{}, err
	}
	if _, err := ParseProfileJSON(profileJSON); err != nil {
		return Character{}, invalidInputError(err)
	}
	if resolvedProfileJSON != "" {
		if _, err := ParseProfileJSON(resolvedProfileJSON); err != nil {
			return Character{}, invalidInputError(err)
		}
	}

	c.ProfileJSON = profileJSON
	c.ResolvedProfileJSON = resolvedProfileJSON
	return s.store.UpdateCharacter(ctx, c)
}

func (s *CharacterService) ChangeSpec(ctx context.Context, ownerDiscordID, id string, spec int32) (Character, error) {
	c, err := s.store.GetCharacter(ctx, ownerDiscordID, id)
	if err != nil {
		return Character{}, err
	}

	def, err := s.catalog.ForSpec(spec)
	if err != nil {
		return Character{}, invalidInputError(err)
	}
	if def.Class != c.Class {
		return Character{}, invalidInputError(fmt.Errorf("spec %d does not belong to class %d", spec, c.Class))
	}
	if strings.TrimSpace(c.AddonJSON) == "" {
		return Character{}, invalidInputError(errors.New("character has no addon data to rebuild"))
	}

	parsed, err := ParseAddonExport(c.AddonJSON, s.catalog)
	if err != nil {
		return Character{}, err
	}
	parsed.Spec = proto.Spec(spec)
	profile, err := BuildProfileFromAddon(s.catalog, parsed)
	if err != nil {
		return Character{}, err
	}
	profileJSON, err := MarshalProfileJSON(profile)
	if err != nil {
		return Character{}, err
	}

	c.Spec = spec
	c.ProfileJSON = profileJSON
	c.ResolvedProfileJSON = ""
	return s.store.UpdateCharacter(ctx, c)
}

func (s *CharacterService) SetDefault(ctx context.Context, ownerDiscordID, id string) error {
	return s.store.SetDefaultCharacter(ctx, ownerDiscordID, id)
}

func (s *CharacterService) Delete(ctx context.Context, ownerDiscordID, id string) error {
	return s.store.DeleteCharacter(ctx, ownerDiscordID, id)
}

// SpecDirectory zwraca katalog UI dla specu (np. "protection_warrior") lub "" gdy nieznany.
func (s *CharacterService) SpecDirectory(spec int32) string {
	def, err := s.catalog.ForSpec(spec)
	if err != nil {
		return ""
	}
	return def.Directory
}

// SpecDirectoryForCharacter zwraca katalog UI dla postaci (przez catalog).
func (s *CharacterService) CharacterSpecDirectory(c Character) string {
	return s.SpecDirectory(c.Spec)
}
