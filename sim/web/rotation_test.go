package main

import (
	"strings"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	googleproto "google.golang.org/protobuf/proto"
)

func rotationDefByDirectory(t *testing.T, catalog *SpecDefaultsCatalog, directory string) *SpecDefaults {
	t.Helper()
	for key := range catalog.Specs {
		def := catalog.Specs[key]
		if def.Directory == directory {
			d := def
			return &d
		}
	}
	t.Fatalf("no spec defaults for directory %q", directory)
	return nil
}

func rotationMinimalProfile(t *testing.T, def *SpecDefaults, talents string, targets int) *proto.IndividualSimSettings {
	t.Helper()
	player, err := def.PlayerDefaultsProto()
	if err != nil {
		t.Fatalf("PlayerDefaultsProto(%s): %v", def.Directory, err)
	}
	player.TalentsString = talents

	encounter := DefaultEncounter()
	if targets > 0 && targets != len(encounter.Targets) {
		encounter.Targets = make([]*proto.Target, targets)
		for i := range encounter.Targets {
			encounter.Targets[i] = core.NewDefaultTarget()
		}
	}

	return &proto.IndividualSimSettings{
		Player:    player,
		Encounter: encounter,
	}
}

func rotationSetEquipment(t *testing.T, profile *proto.IndividualSimSettings, slots map[int]int32) {
	t.Helper()
	items := make([]*proto.ItemSpec, int(proto.ItemSlot_ItemSlotRanged)+1)
	for slot, id := range slots {
		if slot < 0 || slot >= len(items) {
			t.Fatalf("invalid equipment slot %d", slot)
		}
		items[slot] = &proto.ItemSpec{Id: id}
	}
	profile.Player.Equipment = &proto.EquipmentSpec{Items: items}
}

func rotationFindItemByHandType(t *testing.T, handType proto.HandType) int32 {
	t.Helper()
	if item, ok := core.ItemsByID[6360]; ok && item.HandType == handType {
		return 6360
	}
	for id, item := range core.ItemsByID {
		if item.HandType == handType && id > 0 && id < 10_000_000 {
			return id
		}
	}
	t.Fatalf("no item with hand type %v in database", handType)
	return 0
}

func TestResolveRotationTable(t *testing.T) {
	catalog := mustLoadCatalog(t)

	tests := []struct {
		directory string
		talents   string
		targets   int
		want      string
		wantEmpty bool
	}{
		{"balance_druid", "1-0-0", 1, "P3", false},
		{"deathknight", "1-0-0", 1, "Blood DPS", false},
		{"elemental_shaman", "1-0-0", 1, "Default", false},
		{"enhancement_shaman", "0-1-0", 1, "Default FT", false},
		{"feral_druid", "0-1-0", 1, "APL Default", false},
		{"feral_tank_druid", "0-1-0", 1, "APL Default", false},
		{"healing_priest", "1-0-0", 1, "Disc", false},
		{"holy_paladin", "1-0-0", 1, "", true},
		{"hunter", "1-0-0", 1, "BM", false},
		{"mage", "1-0-0", 1, "Arcane", false},
		{"protection_paladin", "0-1-0", 1, "Default (969)", false},
		{"protection_warrior", "0-0-1", 1, "Default APL", false},
		{"restoration_druid", "0-0-1", 1, "", true},
		{"restoration_shaman", "0-0-1", 1, "", true},
		{"retribution_paladin", "0-0-1", 1, "Default", false},
		{"rogue", "1-0-0", 1, "Mutilate w/ Expose", false},
		{"shadow_priest", "0-0-1", 1, "Default", false},
		{"smite_priest", "1-0-0", 1, "Default", false},
		{"tank_deathknight", "1-0-0", 1, "Blood Icy Touch", false},
		{"warlock", "1-0-0", 1, "Affliction", false},
		{"warrior", "1-0-0", 1, "Arms + Sunder", false},
	}

	seen := make(map[string]bool, len(tests))
	for _, tc := range tests {
		t.Run(tc.directory, func(t *testing.T) {
			seen[tc.directory] = true
			def := rotationDefByDirectory(t, catalog, tc.directory)
			profile := rotationMinimalProfile(t, def, tc.talents, tc.targets)

			got, err := ResolveRotation(def, profile)
			if err != nil {
				t.Fatalf("ResolveRotation(%s): %v", tc.directory, err)
			}
			if got == nil {
				t.Fatalf("ResolveRotation(%s) returned nil rotation", tc.directory)
			}

			if tc.wantEmpty {
				if !googleproto.Equal(got, &proto.APLRotation{}) {
					t.Errorf("ResolveRotation(%s) = %v, want empty APL", tc.directory, got)
				}
				return
			}

			want, err := def.Rotation(tc.want)
			if err != nil {
				t.Fatalf("Rotation(%q): %v", tc.want, err)
			}
			if !googleproto.Equal(got, want) {
				t.Errorf("ResolveRotation(%s) = %v, want rotation %q (%v)", tc.directory, got, tc.want, want)
			}
		})
	}

	for key := range catalog.Specs {
		def := catalog.Specs[key]
		if !seen[def.Directory] {
			t.Errorf("no test case for spec directory %q", def.Directory)
		}
	}
}

func TestResolveRotationRejectsMissingDefaults(t *testing.T) {
	if _, err := ResolveRotation(nil, nil); err == nil {
		t.Fatal("ResolveRotation(nil) succeeded, want error")
	}

	_, err := ResolveRotation(&SpecDefaults{}, &proto.IndividualSimSettings{Player: &proto.Player{}})
	if err == nil {
		t.Fatal("ResolveRotation with empty directory succeeded, want error")
	}
	if !strings.Contains(err.Error(), "directory") || !strings.Contains(err.Error(), "empty") {
		t.Errorf("ResolveRotation empty directory error = %q, want clear empty-directory message", err.Error())
	}
}

func TestResolveRotationBranches(t *testing.T) {
	if !core.WITH_DB {
		t.Skip("requires with_db build tag")
	}
	catalog := mustLoadCatalog(t)

	twoHandItem, ok := core.ItemsByID[40384]
	if !ok || twoHandItem.HandType != proto.HandType_HandTypeTwoHand {
		t.Fatalf("item 40384 = %+v, want two-hand item from database", twoHandItem)
	}
	oneHandID := rotationFindItemByHandType(t, proto.HandType_HandTypeOneHand)
	mainHandSlot := int(proto.ItemSlot_ItemSlotMainHand)

	tests := []struct {
		name       string
		directory  string
		talents    string
		targets    int
		mainHandID int32
		want       string
	}{
		{"warrior arms", "warrior", "1-0-0", 1, 0, "Arms + Sunder"},
		{"warrior fury", "warrior", "0-1-0", 1, 0, "Fury + Sunder"},
		{"mage fire without ice shards", "mage", "0-5-0000", 1, 0, "Fire"},
		{"mage frostfire with ice shards", "mage", "0-5-0001", 1, 0, "Frostfire"},
		{"hunter bm single target", "hunter", "1-0-0", 1, 0, "BM"},
		{"hunter aoe four targets", "hunter", "1-0-0", 4, 0, "AOE"},
		{"mage arcane aoe", "mage", "1-0-0", 4, 0, "Arcane AOE"},
		{"mage fire aoe", "mage", "0-1-0", 4, 0, "Fire AOE"},
		{"mage frost aoe", "mage", "0-0-1", 4, 0, "Frost AOE"},
		{"deathknight frost blood", "deathknight", "2-5-0", 1, 0, "Frost BL Pesti"},
		{"deathknight frost unholy", "deathknight", "0-5-2", 1, 0, "Frost UH Pesti"},
		{"deathknight unholy 2h", "deathknight", "0-0-5", 1, 40384, "Unholy 2H SS"},
		{"deathknight unholy dw", "deathknight", "0-0-5", 1, oneHandID, "Unholy DW SS"},
		{"rogue single target", "rogue", "1-0-0", 1, 0, "Mutilate w/ Expose"},
		{"rogue aoe five targets", "rogue", "1-0-0", 5, 0, "Fan AOE"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			def := rotationDefByDirectory(t, catalog, tc.directory)
			profile := rotationMinimalProfile(t, def, tc.talents, tc.targets)
			if tc.mainHandID != 0 {
				rotationSetEquipment(t, profile, map[int]int32{mainHandSlot: tc.mainHandID})
			}

			got, err := ResolveRotation(def, profile)
			if err != nil {
				t.Fatalf("ResolveRotation: %v", err)
			}
			want, err := def.Rotation(tc.want)
			if err != nil {
				t.Fatalf("Rotation(%q): %v", tc.want, err)
			}
			if !googleproto.Equal(got, want) {
				t.Errorf("ResolveRotation(%s) = %v, want rotation %q", tc.name, got, tc.want)
			}
		})
	}
}

func TestResolveRotationEnhancementShamanBranches(t *testing.T) {
	if !core.WITH_DB {
		t.Skip("requires with_db build tag")
	}
	catalog := mustLoadCatalog(t)
	def := rotationDefByDirectory(t, catalog, "enhancement_shaman")
	mainHandSlot := int(proto.ItemSlot_ItemSlotMainHand)

	t9Pieces := []struct {
		slot int
		id   int32
	}{
		{0, 48341},
		{1, 48342},
		{2, 48343},
		{3, 48344},
	}
	for _, piece := range t9Pieces {
		item, ok := core.ItemsByID[piece.id]
		if !ok || item.SetName != "Nobundo's Battlegear" {
			t.Fatalf("item %d = %+v, want Nobundo's Battlegear piece", piece.id, item)
		}
	}

	tests := []struct {
		name      string
		equipment map[int]int32
		imbue     proto.ShamanImbue
		want      string
	}{
		{
			name: "t9 four piece",
			equipment: map[int]int32{
				0: 48341,
				1: 48342,
				2: 48343,
				3: 48344,
			},
			imbue: proto.ShamanImbue_WindfuryWeapon,
			want:  "Phase 3",
		},
		{
			name: "t9 three piece does not trigger",
			equipment: map[int]int32{
				0: 48341,
				1: 48342,
				2: 48343,
			},
			imbue: proto.ShamanImbue_FlametongueWeapon,
			want:  "Default FT",
		},
		{
			name:      "doomhammer flametongue",
			equipment: map[int]int32{mainHandSlot: 131004},
			imbue:     proto.ShamanImbue_FlametongueWeapon,
			want:      "P2 Doomhammer FT",
		},
		{
			name:      "doomhammer downrank flametongue",
			equipment: map[int]int32{mainHandSlot: 315008},
			imbue:     proto.ShamanImbue_FlametongueWeaponDownrank,
			want:      "P2 Doomhammer FT",
		},
		{
			name:      "default flametongue",
			equipment: map[int]int32{mainHandSlot: 40402},
			imbue:     proto.ShamanImbue_FlametongueWeapon,
			want:      "Default FT",
		},
		{
			name:      "default windfury",
			equipment: map[int]int32{mainHandSlot: 40402},
			imbue:     proto.ShamanImbue_WindfuryWeapon,
			want:      "Default WF",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			profile := rotationMinimalProfile(t, def, "0-1-0", 1)
			rotationSetEquipment(t, profile, tc.equipment)

			shaman := profile.Player.GetEnhancementShaman()
			if shaman == nil {
				t.Fatal("profile player has no enhancement shaman spec")
			}
			if shaman.Options == nil {
				shaman.Options = &proto.EnhancementShaman_Options{}
			}
			shaman.Options.ImbueMh = tc.imbue

			got, err := ResolveRotation(def, profile)
			if err != nil {
				t.Fatalf("ResolveRotation: %v", err)
			}
			want, err := def.Rotation(tc.want)
			if err != nil {
				t.Fatalf("Rotation(%q): %v", tc.want, err)
			}
			if !googleproto.Equal(got, want) {
				t.Errorf("ResolveRotation(%s) = %v, want rotation %q", tc.name, got, tc.want)
			}
		})
	}
}
