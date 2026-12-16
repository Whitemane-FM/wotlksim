package main

import (
	"testing"

	"github.com/wowsims/wotlk/sim/core/proto"
	googleproto "google.golang.org/protobuf/proto"
)

const protectionWarriorAddonJSON = `{
	"name": "Tankwar",
	"realm": "Whitemane",
	"race": "Draenei",
	"class": "warrior",
	"talents": "2500030023-302-0533512250000125210130112321",
	"glyphs": {
		"major": [],
		"minor": []
	},
	"professions": [
		{"name": "Mining", "level": 450}
	],
	"gear": {
		"items": [
			{"id": 40516, "enchant": 3820, "gems": [41285, 40027]}
		]
	}
}`

func mustLoadCatalog(t *testing.T) *SpecDefaultsCatalog {
	t.Helper()
	catalog, err := LoadSpecDefaults()
	if err != nil {
		t.Fatalf("LoadSpecDefaults: %v", err)
	}
	return catalog
}

func TestBuildProfileFromAddonRetPaladin(t *testing.T) {
	catalog := mustLoadCatalog(t)

	parsed, err := ParseAddonExport(retPaladinAddonJSON, catalog)
	if err != nil {
		t.Fatalf("ParseAddonExport: %v", err)
	}

	profile, err := BuildProfileFromAddon(catalog, parsed)
	if err != nil {
		t.Fatalf("BuildProfileFromAddon: %v", err)
	}
	if profile == nil {
		t.Fatal("BuildProfileFromAddon returned nil profile")
	}

	player := profile.Player
	if player == nil {
		t.Fatal("profile.Player is nil")
	}
	if player.Name != "Testpal" {
		t.Errorf("Player.Name = %q, want %q", player.Name, "Testpal")
	}
	if player.Class != proto.Class_ClassPaladin {
		t.Errorf("Player.Class = %v, want paladin", player.Class)
	}
	if player.Race != proto.Race_RaceBloodElf {
		t.Errorf("Player.Race = %v, want blood elf", player.Race)
	}
	if player.Equipment == nil || len(player.Equipment.Items) != len(parsed.Equipment.Items) {
		t.Fatalf("Player.Equipment = %v, want %v", player.Equipment, parsed.Equipment)
	}
	for i, want := range parsed.Equipment.Items {
		got := player.Equipment.Items[i]
		if want == nil {
			if got != nil {
				t.Errorf("Player.Equipment.Items[%d] = %v, want nil", i, got)
			}
			continue
		}
		if got == nil {
			t.Errorf("Player.Equipment.Items[%d] = nil, want %v", i, want)
			continue
		}
		if got.Id != want.Id || got.Enchant != want.Enchant || len(got.Gems) != len(want.Gems) {
			t.Errorf("Player.Equipment.Items[%d] = %v, want %v", i, got, want)
			continue
		}
		for j, gem := range want.Gems {
			if got.Gems[j] != gem {
				t.Errorf("Player.Equipment.Items[%d].Gems[%d] = %d, want %d", i, j, got.Gems[j], gem)
			}
		}
	}
	if player.TalentsString != parsed.Talents {
		t.Errorf("Player.TalentsString = %q, want %q", player.TalentsString, parsed.Talents)
	}
	if player.Glyphs == nil || !googleproto.Equal(player.Glyphs, parsed.Glyphs) {
		t.Errorf("Player.Glyphs = %v, want %v", player.Glyphs, parsed.Glyphs)
	}
	if player.Profession1 != proto.Profession_Mining {
		t.Errorf("Player.Profession1 = %v, want mining", player.Profession1)
	}
	if player.Profession2 != proto.Profession_Jewelcrafting {
		t.Errorf("Player.Profession2 = %v, want jewelcrafting", player.Profession2)
	}
	if player.Rotation == nil || player.Rotation.Type != proto.APLRotation_TypeAuto {
		t.Errorf("Player.Rotation = %v, want TypeAuto", player.Rotation)
	}

	if profile.Encounter == nil {
		t.Fatal("profile.Encounter is nil")
	}
	if profile.Encounter.Duration != 180 {
		t.Errorf("Encounter.Duration = %v, want 180", profile.Encounter.Duration)
	}
	if len(profile.Encounter.Targets) != 1 {
		t.Errorf("len(Encounter.Targets) = %d, want 1", len(profile.Encounter.Targets))
	}

	if profile.Settings == nil {
		t.Fatal("profile.Settings is nil")
	}
	settings := profile.Settings
	if settings.Iterations != 3000 {
		t.Errorf("Settings.Iterations = %d, want 3000", settings.Iterations)
	}
	if settings.Phase != catalog.CurrentPhase {
		t.Errorf("Settings.Phase = %d, want %d", settings.Phase, catalog.CurrentPhase)
	}
	if settings.Faction != proto.Faction_Alliance {
		t.Errorf("Settings.Faction = %v, want alliance", settings.Faction)
	}
	if !settings.ShowDamageMetrics {
		t.Error("Settings.ShowDamageMetrics = false, want true")
	}
	if settings.ShowThreatMetrics {
		t.Error("Settings.ShowThreatMetrics = true, want false")
	}
	if settings.ShowHealingMetrics {
		t.Error("Settings.ShowHealingMetrics = true, want false")
	}
	if settings.Filters == nil || !settings.Filters.OneHandedWeapons || !settings.Filters.TwoHandedWeapons {
		t.Errorf("Settings.Filters = %v, want both weapon filters enabled", settings.Filters)
	}

	if profile.RaidBuffs == nil {
		t.Error("profile.RaidBuffs is nil")
	}
	if profile.PartyBuffs == nil {
		t.Error("profile.PartyBuffs is nil")
	}
	if profile.Debuffs == nil {
		t.Error("profile.Debuffs is nil")
	}
	if profile.EpWeightsStats == nil {
		t.Error("profile.EpWeightsStats is nil")
	}
	if len(profile.Tanks) != 0 {
		t.Errorf("len(profile.Tanks) = %d, want 0 for DPS", len(profile.Tanks))
	}
	if profile.TargetDummies != 0 {
		t.Errorf("profile.TargetDummies = %d, want 0 for DPS", profile.TargetDummies)
	}
}

func TestBuildProfileFromAddonTankDefaults(t *testing.T) {
	catalog := mustLoadCatalog(t)

	parsed, err := ParseAddonExport(protectionWarriorAddonJSON, catalog)
	if err != nil {
		t.Fatalf("ParseAddonExport: %v", err)
	}
	if parsed.Spec != proto.Spec_SpecProtectionWarrior {
		t.Fatalf("parsed.Spec = %v, want protection warrior", parsed.Spec)
	}

	profile, err := BuildProfileFromAddon(catalog, parsed)
	if err != nil {
		t.Fatalf("BuildProfileFromAddon: %v", err)
	}

	if len(profile.Tanks) != 1 {
		t.Fatalf("len(profile.Tanks) = %d, want 1", len(profile.Tanks))
	}
	tank := profile.Tanks[0]
	if tank.Type != proto.UnitReference_Player || tank.Index != 0 {
		t.Errorf("profile.Tanks[0] = {Type:%v Index:%d}, want {Type:Player Index:0}", tank.Type, tank.Index)
	}
	if profile.Settings == nil || !profile.Settings.ShowThreatMetrics {
		t.Errorf("Settings.ShowThreatMetrics = %v, want true", profile.Settings.GetShowThreatMetrics())
	}
	if profile.Player == nil || !profile.Player.InFrontOfTarget {
		t.Error("Player.InFrontOfTarget = false, want true")
	}
	if profile.TargetDummies != 0 {
		t.Errorf("profile.TargetDummies = %d, want 0", profile.TargetDummies)
	}

	if profile.Player.Name != "Tankwar" {
		t.Errorf("Player.Name = %q, want %q", profile.Player.Name, "Tankwar")
	}
	if profile.Player.Class != proto.Class_ClassWarrior {
		t.Errorf("Player.Class = %v, want warrior", profile.Player.Class)
	}
	if profile.Player.Race != proto.Race_RaceDraenei {
		t.Errorf("Player.Race = %v, want draenei", profile.Player.Race)
	}
	if profile.Player.Profession1 != proto.Profession_Mining {
		t.Errorf("Player.Profession1 = %v, want mining from addon", profile.Player.Profession1)
	}
	if profile.Player.Profession2 != proto.Profession_Jewelcrafting {
		t.Errorf("Player.Profession2 = %v, want default jewelcrafting when addon has one profession", profile.Player.Profession2)
	}
}

func TestBuildProfileFromAddonHealerDefaults(t *testing.T) {
	catalog := mustLoadCatalog(t)

	parsed := &ParsedAddonCharacter{
		Name:        "Holypal",
		Class:       proto.Class_ClassPaladin,
		Race:        proto.Race_RaceBloodElf,
		Spec:        proto.Spec_SpecHolyPaladin,
		Talents:     "52-0-19",
		Glyphs:      &proto.Glyphs{},
		Professions: [2]proto.Profession{},
		Equipment:   &proto.EquipmentSpec{},
	}

	profile, err := BuildProfileFromAddon(catalog, parsed)
	if err != nil {
		t.Fatalf("BuildProfileFromAddon: %v", err)
	}
	if profile.TargetDummies != 9 {
		t.Errorf("profile.TargetDummies = %d, want 9 for healer", profile.TargetDummies)
	}
	if len(profile.Tanks) != 0 {
		t.Errorf("len(profile.Tanks) = %d, want 0 for healer", len(profile.Tanks))
	}
	if profile.Settings == nil {
		t.Fatal("profile.Settings is nil")
	}
	if !profile.Settings.ShowHealingMetrics {
		t.Error("Settings.ShowHealingMetrics = false, want true")
	}
	if profile.Settings.ShowDamageMetrics {
		t.Error("Settings.ShowDamageMetrics = true, want false")
	}
	if profile.Settings.ShowThreatMetrics {
		t.Error("Settings.ShowThreatMetrics = true, want false")
	}
	if profile.Player.Profession1 != proto.Profession_Engineering || profile.Player.Profession2 != proto.Profession_Jewelcrafting {
		t.Errorf("Player professions = %v/%v, want default engineering/jewelcrafting", profile.Player.Profession1, profile.Player.Profession2)
	}
}

func TestParseProfileJSONRejectsInvalid(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{"empty", ""},
		{"truncated", "{"},
		{"empty object", "{}"},
		{"missing class", `{"player":{}}`},
		{"unknown field", `{"player":{"class":"ClassPaladin"},"bogus":1}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			profile, err := ParseProfileJSON(tc.data)
			if err == nil {
				t.Fatalf("ParseProfileJSON(%q) succeeded (%v), want error", tc.data, profile)
			}
		})
	}
}

func TestParseProfileJSONRoundTrip(t *testing.T) {
	catalog := mustLoadCatalog(t)
	parsed, err := ParseAddonExport(retPaladinAddonJSON, catalog)
	if err != nil {
		t.Fatalf("ParseAddonExport: %v", err)
	}
	want, err := BuildProfileFromAddon(catalog, parsed)
	if err != nil {
		t.Fatalf("BuildProfileFromAddon: %v", err)
	}

	raw, err := MarshalProfileJSON(want)
	if err != nil {
		t.Fatalf("MarshalProfileJSON: %v", err)
	}
	got, err := ParseProfileJSON(raw)
	if err != nil {
		t.Fatalf("ParseProfileJSON: %v", err)
	}
	if !googleproto.Equal(got, want) {
		t.Errorf("round-tripped profile differs from original")
	}
}

func TestDefaultEncounter(t *testing.T) {
	encounter := DefaultEncounter()
	if encounter == nil {
		t.Fatal("DefaultEncounter returned nil")
	}
	if encounter.Duration != 180 {
		t.Errorf("Duration = %v, want 180", encounter.Duration)
	}
	if encounter.DurationVariation != 5 {
		t.Errorf("DurationVariation = %v, want 5", encounter.DurationVariation)
	}
	if encounter.ExecuteProportion_20 != 0.2 {
		t.Errorf("ExecuteProportion_20 = %v, want 0.2", encounter.ExecuteProportion_20)
	}
	if encounter.ExecuteProportion_25 != 0.25 {
		t.Errorf("ExecuteProportion_25 = %v, want 0.25", encounter.ExecuteProportion_25)
	}
	if encounter.ExecuteProportion_35 != 0.35 {
		t.Errorf("ExecuteProportion_35 = %v, want 0.35", encounter.ExecuteProportion_35)
	}
	if len(encounter.Targets) != 1 {
		t.Fatalf("len(Targets) = %d, want 1", len(encounter.Targets))
	}
	if encounter.Targets[0] == nil {
		t.Error("Targets[0] is nil")
	}
}
