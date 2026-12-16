package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/wowsims/wotlk/sim/core/proto"
)

const survikrowaAddonJSON = `{
	"name": "Survikrowa",
	"realm": "Whitemane",
	"race": "Blood Elf",
	"class": "paladin",
	"talents": "050501-05-05232051203331302133231331",
	"glyphs": {
		"major": ["Glyph of Judgement", "glyph of seal of command", "Glyph of Hammer of Justice"],
		"minor": ["Glyph of Blessing of Might"]
	},
	"professions": [
		{"name": "Mining", "level": 450},
		{"name": "Jewelcrafting", "level": 443}
	],
	"gear": {
		"items": [
			{"id": 40516, "enchant": 3820, "gems": [41285, 40027]}
		]
	}
}`

const secondCharacterAddonJSON = `{
	"name": "Altpal",
	"realm": "Whitemane",
	"race": "Blood Elf",
	"class": "paladin",
	"talents": "050501-05-05232051203331302133231331",
	"glyphs": {
		"major": [],
		"minor": []
	},
	"professions": [],
	"gear": {
		"items": [
			{"id": 40324}
		]
	}
}`

func newTestCharacterService(t *testing.T) (*CharacterService, *Store) {
	t.Helper()
	store := openTestStore(t)
	catalog := mustLoadCatalog(t)
	return NewCharacterService(store, catalog), store
}

func TestServiceIsRegistered(t *testing.T) {
	ctx := context.Background()
	svc, store := newTestCharacterService(t)

	registered, err := svc.IsRegistered(ctx, "discord-1")
	if err != nil {
		t.Fatalf("IsRegistered before login: %v", err)
	}
	if registered {
		t.Fatal("IsRegistered before login = true, want false")
	}

	if _, err := store.UpsertUser(ctx, "discord-1", "alice", ""); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	registered, err = svc.IsRegistered(ctx, "discord-1")
	if err != nil {
		t.Fatalf("IsRegistered after login: %v", err)
	}
	if !registered {
		t.Fatal("IsRegistered after login = false, want true")
	}
}

func TestServiceImportCreatesThenUpdates(t *testing.T) {
	ctx := context.Background()
	svc, store := newTestCharacterService(t)

	if _, err := store.UpsertUser(ctx, "discord-1", "alice", ""); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}

	first, err := svc.ImportAddon(ctx, "discord-1", survikrowaAddonJSON)
	if err != nil {
		t.Fatalf("ImportAddon first: %v", err)
	}
	if !first.Created {
		t.Fatal("first import: Created = false, want true")
	}
	c := first.Character
	if c.ID == "" {
		t.Fatal("first import: empty character ID")
	}
	if !c.IsDefault {
		t.Fatal("first import: IsDefault = false, want true")
	}
	if c.Class != int32(proto.Class_ClassPaladin) {
		t.Errorf("Class = %d, want paladin", c.Class)
	}
	if c.Spec != int32(proto.Spec_SpecRetributionPaladin) {
		t.Errorf("Spec = %d, want retribution paladin", c.Spec)
	}
	if c.AddonJSON != survikrowaAddonJSON {
		t.Errorf("AddonJSON was not stored verbatim")
	}
	if c.ResolvedProfileJSON != "" {
		t.Errorf("ResolvedProfileJSON = %q, want empty", c.ResolvedProfileJSON)
	}
	profile, err := ParseProfileJSON(c.ProfileJSON)
	if err != nil {
		t.Fatalf("ParseProfileJSON import profile: %v", err)
	}
	if profile.Player == nil || profile.Player.Name != "Survikrowa" {
		t.Errorf("profile player name = %v, want Survikrowa", profile.Player.GetName())
	}

	updatedAddon := strings.Replace(survikrowaAddonJSON, `"id": 40516`, `"id": 40324`, 1)
	if updatedAddon == survikrowaAddonJSON {
		t.Fatal("test fixture replacement failed")
	}

	second, err := svc.ImportAddon(ctx, "discord-1", updatedAddon)
	if err != nil {
		t.Fatalf("ImportAddon second: %v", err)
	}
	if second.Created {
		t.Fatal("second import: Created = true, want false")
	}
	updated := second.Character
	if updated.ID != c.ID {
		t.Errorf("second import ID = %q, want %q", updated.ID, c.ID)
	}
	if !updated.IsDefault {
		t.Error("second import: IsDefault = false, want true")
	}
	if updated.AddonJSON != updatedAddon {
		t.Errorf("AddonJSON was not updated")
	}
	if updated.ProfileJSON == c.ProfileJSON {
		t.Error("second import: ProfileJSON was not rebuilt")
	}
	updatedProfile, err := ParseProfileJSON(updated.ProfileJSON)
	if err != nil {
		t.Fatalf("ParseProfileJSON updated profile: %v", err)
	}
	if updatedProfile.Player == nil || updatedProfile.Player.Equipment == nil || len(updatedProfile.Player.Equipment.Items) != 1 {
		t.Fatalf("updated profile player equipment = %v", updatedProfile.Player.GetEquipment())
	}
	if updatedProfile.Player.Equipment.Items[0].Id != 40324 {
		t.Errorf("updated gear item id = %d, want 40324", updatedProfile.Player.Equipment.Items[0].Id)
	}
	if updated.CreatedAt.UnixMilli() != c.CreatedAt.UnixMilli() {
		t.Errorf("CreatedAt changed: got %v, want %v", updated.CreatedAt, c.CreatedAt)
	}
	if updated.UpdatedAt.UnixMilli() < c.CreatedAt.UnixMilli() {
		t.Errorf("UpdatedAt %v before CreatedAt %v", updated.UpdatedAt, c.CreatedAt)
	}

	lowerCasedAddon := strings.Replace(updatedAddon, `"name": "Survikrowa"`, `"name": "survikrowa"`, 1)
	if lowerCasedAddon == updatedAddon {
		t.Fatal("lowercase name replacement failed")
	}
	third, err := svc.ImportAddon(ctx, "discord-1", lowerCasedAddon)
	if err != nil {
		t.Fatalf("ImportAddon lowercase: %v", err)
	}
	if third.Created {
		t.Fatal("lowercase re-import: Created = true, want false")
	}
	if third.Character.ID != c.ID {
		t.Errorf("lowercase re-import ID = %q, want %q", third.Character.ID, c.ID)
	}
	if third.Character.Name != "Survikrowa" {
		t.Errorf("lowercase re-import Name = %q, want preserved %q", third.Character.Name, "Survikrowa")
	}

	chars, err := svc.List(ctx, "discord-1")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(chars) != 1 {
		t.Errorf("len(List) = %d, want 1", len(chars))
	}
}

func TestServiceImportInvalidDoesNotTouchDB(t *testing.T) {
	ctx := context.Background()
	svc, store := newTestCharacterService(t)

	if _, err := store.UpsertUser(ctx, "discord-1", "alice", ""); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}

	if _, err := svc.ImportAddon(ctx, "discord-1", `{`); err == nil {
		t.Fatal("ImportAddon with invalid JSON succeeded, want error")
	}
	if _, err := svc.ImportAddon(ctx, "discord-1", `{"name":"Bad","class":"notaclass","race":"Blood Elf"}`); err == nil {
		t.Fatal("ImportAddon with unknown class succeeded, want error")
	}
	if _, err := svc.ImportAddon(ctx, "discord-1", `{"name":"Bad","class":"paladin","race":"Blood Elf","talents":"05","glyphs":{"major":["Bogus Glyph"]}}`); err == nil {
		t.Fatal("ImportAddon with unknown glyph succeeded, want error")
	}

	chars, err := svc.List(ctx, "discord-1")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(chars) != 0 {
		t.Errorf("invalid import created %d characters, want 0", len(chars))
	}
}

func TestServiceOwnershipIsolation(t *testing.T) {
	ctx := context.Background()
	svc, store := newTestCharacterService(t)

	if _, err := store.UpsertUser(ctx, "user-a", "alice", ""); err != nil {
		t.Fatalf("UpsertUser A: %v", err)
	}
	if _, err := store.UpsertUser(ctx, "user-b", "bob", ""); err != nil {
		t.Fatalf("UpsertUser B: %v", err)
	}

	imported, err := svc.ImportAddon(ctx, "user-a", survikrowaAddonJSON)
	if err != nil {
		t.Fatalf("ImportAddon A: %v", err)
	}
	id := imported.Character.ID

	if _, err := svc.Get(ctx, "user-b", id); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get cross-owner: want ErrNotFound, got %v", err)
	}
	if _, err := svc.UpdateProfile(ctx, "user-b", id, imported.Character.ProfileJSON, `{"player":{"class":"ClassPaladin"}}`); !errors.Is(err, ErrNotFound) {
		t.Errorf("UpdateProfile cross-owner: want ErrNotFound, got %v", err)
	}
	if _, err := svc.ChangeSpec(ctx, "user-b", id, int32(proto.Spec_SpecProtectionPaladin)); !errors.Is(err, ErrNotFound) {
		t.Errorf("ChangeSpec cross-owner: want ErrNotFound, got %v", err)
	}
	if err := svc.SetDefault(ctx, "user-b", id); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetDefault cross-owner: want ErrNotFound, got %v", err)
	}
	if err := svc.Delete(ctx, "user-b", id); !errors.Is(err, ErrNotFound) {
		t.Errorf("Delete cross-owner: want ErrNotFound, got %v", err)
	}

	// Owner's character remains intact.
	got, err := svc.Get(ctx, "user-a", id)
	if err != nil {
		t.Fatalf("Get owner: %v", err)
	}
	if got.Name != "Survikrowa" || got.Spec != int32(proto.Spec_SpecRetributionPaladin) || got.ProfileJSON != imported.Character.ProfileJSON {
		t.Errorf("character unexpectedly modified: %+v", got)
	}
	bChars, err := svc.List(ctx, "user-b")
	if err != nil {
		t.Fatalf("List B: %v", err)
	}
	if len(bChars) != 0 {
		t.Errorf("List B returned %d characters, want 0", len(bChars))
	}
}

func TestServiceUpdateProfileStoresResolved(t *testing.T) {
	ctx := context.Background()
	svc, store := newTestCharacterService(t)

	if _, err := store.UpsertUser(ctx, "discord-1", "alice", ""); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}

	imported, err := svc.ImportAddon(ctx, "discord-1", survikrowaAddonJSON)
	if err != nil {
		t.Fatalf("ImportAddon: %v", err)
	}
	original := imported.Character
	customProfile := `{"player":{"name":"Survikrowa","class":"ClassPaladin"},"settings":{"iterations":100}}`
	resolvedProfile := `{"player":{"name":"Survikrowa","class":"ClassPaladin"},"settings":{"iterations":5000}}`

	updated, err := svc.UpdateProfile(ctx, "discord-1", original.ID, customProfile, resolvedProfile)
	if err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}
	if updated.ProfileJSON != customProfile {
		t.Errorf("ProfileJSON = %q, want %q", updated.ProfileJSON, customProfile)
	}
	if updated.ResolvedProfileJSON != resolvedProfile {
		t.Errorf("ResolvedProfileJSON = %q, want %q", updated.ResolvedProfileJSON, resolvedProfile)
	}
	if updated.AddonJSON != original.AddonJSON {
		t.Error("UpdateProfile changed AddonJSON")
	}
	if updated.Spec != original.Spec || updated.Class != original.Class {
		t.Errorf("UpdateProfile changed spec/class: got %d/%d, want %d/%d", updated.Spec, updated.Class, original.Spec, original.Class)
	}
	stored, err := svc.Get(ctx, "discord-1", original.ID)
	if err != nil {
		t.Fatalf("Get after update: %v", err)
	}
	if stored.ProfileJSON != customProfile || stored.ResolvedProfileJSON != resolvedProfile {
		t.Errorf("stored profile not persisted: %+v", stored)
	}

	if _, err := svc.UpdateProfile(ctx, "discord-1", original.ID, `{"player":{}}`, resolvedProfile); err == nil {
		t.Fatal("UpdateProfile with invalid profile succeeded, want error")
	}
	unchanged, err := svc.Get(ctx, "discord-1", original.ID)
	if err != nil {
		t.Fatalf("Get after invalid profile: %v", err)
	}
	if unchanged.ProfileJSON != customProfile || unchanged.ResolvedProfileJSON != resolvedProfile {
		t.Errorf("invalid profile modified stored data: %+v", unchanged)
	}

	if _, err := svc.UpdateProfile(ctx, "discord-1", original.ID, customProfile, `{`); err == nil {
		t.Fatal("UpdateProfile with invalid resolved profile succeeded, want error")
	}
	unchanged, err = svc.Get(ctx, "discord-1", original.ID)
	if err != nil {
		t.Fatalf("Get after invalid resolved: %v", err)
	}
	if unchanged.ProfileJSON != customProfile || unchanged.ResolvedProfileJSON != resolvedProfile {
		t.Errorf("invalid resolved profile modified stored data: %+v", unchanged)
	}

	// Empty resolved profile is allowed and clears the stored value.
	cleared, err := svc.UpdateProfile(ctx, "discord-1", original.ID, customProfile, "")
	if err != nil {
		t.Fatalf("UpdateProfile with empty resolved: %v", err)
	}
	if cleared.ResolvedProfileJSON != "" {
		t.Errorf("ResolvedProfileJSON = %q, want empty", cleared.ResolvedProfileJSON)
	}
}

func TestServiceChangeSpecRebuildsProfile(t *testing.T) {
	ctx := context.Background()
	svc, store := newTestCharacterService(t)

	if _, err := store.UpsertUser(ctx, "discord-1", "alice", ""); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}

	imported, err := svc.ImportAddon(ctx, "discord-1", survikrowaAddonJSON)
	if err != nil {
		t.Fatalf("ImportAddon: %v", err)
	}
	original := imported.Character
	if original.Spec != int32(proto.Spec_SpecRetributionPaladin) {
		t.Fatalf("imported spec = %d, want retribution paladin", original.Spec)
	}

	// Set a resolved profile so we verify ChangeSpec clears it.
	if _, err := svc.UpdateProfile(ctx, "discord-1", original.ID, original.ProfileJSON, `{"player":{"class":"ClassPaladin"}}`); err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}

	changed, err := svc.ChangeSpec(ctx, "discord-1", original.ID, int32(proto.Spec_SpecProtectionPaladin))
	if err != nil {
		t.Fatalf("ChangeSpec: %v", err)
	}
	if changed.Spec != int32(proto.Spec_SpecProtectionPaladin) {
		t.Errorf("Spec = %d, want protection paladin", changed.Spec)
	}
	if changed.ResolvedProfileJSON != "" {
		t.Errorf("ResolvedProfileJSON = %q, want empty", changed.ResolvedProfileJSON)
	}
	if changed.AddonJSON != original.AddonJSON {
		t.Error("ChangeSpec changed AddonJSON")
	}
	if changed.Class != original.Class {
		t.Errorf("Class = %d, want %d", changed.Class, original.Class)
	}
	profile, err := ParseProfileJSON(changed.ProfileJSON)
	if err != nil {
		t.Fatalf("ParseProfileJSON rebuilt profile: %v", err)
	}
	if profile.Settings == nil || !profile.Settings.ShowThreatMetrics {
		t.Errorf("rebuilt protection profile ShowThreatMetrics = %v, want true", profile.Settings.GetShowThreatMetrics())
	}
	if changed.ProfileJSON == original.ProfileJSON {
		t.Error("ProfileJSON was not rebuilt for new spec")
	}

	if _, err := svc.ChangeSpec(ctx, "discord-1", original.ID, int32(proto.Spec_SpecWarrior)); err == nil {
		t.Fatal("ChangeSpec to spec of another class succeeded, want error")
	}
	afterFailed, err := svc.Get(ctx, "discord-1", original.ID)
	if err != nil {
		t.Fatalf("Get after failed change: %v", err)
	}
	if afterFailed.Spec != int32(proto.Spec_SpecProtectionPaladin) {
		t.Errorf("failed ChangeSpec changed spec to %d", afterFailed.Spec)
	}

	// Character without addon data cannot rebuild its profile.
	noAddon, err := store.CreateCharacter(ctx, Character{
		OwnerDiscordID: "discord-1",
		Name:           "NoAddon",
		Class:          int32(proto.Class_ClassPaladin),
		Spec:           int32(proto.Spec_SpecRetributionPaladin),
		ProfileJSON:    `{"player":{"class":"ClassPaladin"}}`,
	})
	if err != nil {
		t.Fatalf("CreateCharacter no addon: %v", err)
	}
	_, err = svc.ChangeSpec(ctx, "discord-1", noAddon.ID, int32(proto.Spec_SpecProtectionPaladin))
	if err == nil {
		t.Fatal("ChangeSpec without addon data succeeded, want error")
	}
	if !strings.Contains(err.Error(), "character has no addon data to rebuild") {
		t.Errorf("ChangeSpec error = %q, want message %q", err.Error(), "character has no addon data to rebuild")
	}

	if got := svc.SpecDirectory(int32(proto.Spec_SpecProtectionPaladin)); got != "protection_paladin" {
		t.Errorf("SpecDirectory(ProtectionPaladin) = %q, want protection_paladin", got)
	}
	if got := svc.SpecDirectory(9999); got != "" {
		t.Errorf("SpecDirectory(unknown) = %q, want empty", got)
	}
	if got := svc.CharacterSpecDirectory(changed); got != "protection_paladin" {
		t.Errorf("CharacterSpecDirectory = %q, want protection_paladin", got)
	}
}

func TestServiceDeleteAndDefault(t *testing.T) {
	ctx := context.Background()
	svc, store := newTestCharacterService(t)

	if _, err := store.UpsertUser(ctx, "discord-1", "alice", ""); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}

	first, err := svc.ImportAddon(ctx, "discord-1", survikrowaAddonJSON)
	if err != nil {
		t.Fatalf("ImportAddon first: %v", err)
	}
	if !first.Character.IsDefault {
		t.Fatal("first character should be default")
	}
	second, err := svc.ImportAddon(ctx, "discord-1", secondCharacterAddonJSON)
	if err != nil {
		t.Fatalf("ImportAddon second: %v", err)
	}
	if second.Character.IsDefault {
		t.Fatal("second character should not be default")
	}

	if err := svc.SetDefault(ctx, "discord-1", second.Character.ID); err != nil {
		t.Fatalf("SetDefault: %v", err)
	}
	gotSecond, err := svc.Get(ctx, "discord-1", second.Character.ID)
	if err != nil {
		t.Fatalf("Get second: %v", err)
	}
	if !gotSecond.IsDefault {
		t.Fatal("second character should be default after SetDefault")
	}

	if err := svc.Delete(ctx, "discord-1", second.Character.ID); err != nil {
		t.Fatalf("Delete default: %v", err)
	}
	remaining, err := svc.List(ctx, "discord-1")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(remaining) != 1 {
		t.Fatalf("len(List) = %d, want 1", len(remaining))
	}
	if remaining[0].ID != first.Character.ID {
		t.Errorf("remaining ID = %q, want %q", remaining[0].ID, first.Character.ID)
	}
	if !remaining[0].IsDefault {
		t.Error("remaining character should become default after deleting default")
	}
}
