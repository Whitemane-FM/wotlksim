package main

import (
	"strconv"
	"strings"
	"testing"

	"github.com/wowsims/wotlk/sim/core/proto"
)

const retPaladinAddonJSON = `{
	"name": "Testpal",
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
			{"id": 40516, "enchant": 3820, "gems": [41285, 40027]},
			null,
			{"id": 40324, "gems": [42144, 0]},
			{"id": 40267}
		]
	}
}`

func TestParseAddonExportRetPaladin(t *testing.T) {
	catalog, err := LoadSpecDefaults()
	if err != nil {
		t.Fatalf("LoadSpecDefaults: %v", err)
	}

	parsed, err := ParseAddonExport(retPaladinAddonJSON, catalog)
	if err != nil {
		t.Fatalf("ParseAddonExport: %v", err)
	}

	if parsed.Name != "Testpal" {
		t.Errorf("Name = %q, want %q", parsed.Name, "Testpal")
	}
	if parsed.Realm != "Whitemane" {
		t.Errorf("Realm = %q, want %q", parsed.Realm, "Whitemane")
	}
	if parsed.Class != proto.Class_ClassPaladin {
		t.Errorf("Class = %v, want paladin", parsed.Class)
	}
	if parsed.Race != proto.Race_RaceBloodElf {
		t.Errorf("Race = %v, want blood elf", parsed.Race)
	}
	if parsed.Spec != proto.Spec_SpecRetributionPaladin {
		t.Errorf("Spec = %v, want retribution paladin", parsed.Spec)
	}
	wantTalents := "050501-05-05232051203331302133231331"
	if parsed.Talents != wantTalents {
		t.Errorf("Talents = %q, want %q", parsed.Talents, wantTalents)
	}

	if parsed.Glyphs == nil {
		t.Fatal("Glyphs is nil")
	}
	if parsed.Glyphs.Major1 != 41092 || parsed.Glyphs.Major2 != 41094 || parsed.Glyphs.Major3 != 41095 {
		t.Errorf("major glyphs = [%d %d %d], want [41092 41094 41095]",
			parsed.Glyphs.Major1, parsed.Glyphs.Major2, parsed.Glyphs.Major3)
	}
	if parsed.Glyphs.Minor1 != 43340 || parsed.Glyphs.Minor2 != 0 || parsed.Glyphs.Minor3 != 0 {
		t.Errorf("minor glyphs = [%d %d %d], want [43340 0 0]",
			parsed.Glyphs.Minor1, parsed.Glyphs.Minor2, parsed.Glyphs.Minor3)
	}

	wantProfessions := [2]proto.Profession{proto.Profession_Mining, proto.Profession_Jewelcrafting}
	if parsed.Professions != wantProfessions {
		t.Errorf("Professions = %v, want %v", parsed.Professions, wantProfessions)
	}

	if parsed.Equipment == nil {
		t.Fatal("Equipment is nil")
	}
	items := parsed.Equipment.Items
	if len(items) != 4 {
		t.Fatalf("len(Equipment.Items) = %d, want 4 (null entry should stay at its slot index)", len(items))
	}
	if items[0].Id != 40516 || items[0].Enchant != 3820 {
		t.Errorf("items[0] = {Id:%d Enchant:%d}, want {Id:40516 Enchant:3820}", items[0].Id, items[0].Enchant)
	}
	if got := items[0].Gems; len(got) != 2 || got[0] != 41285 || got[1] != 40027 {
		t.Errorf("items[0].Gems = %v, want [41285 40027]", got)
	}
	if items[1] != nil {
		t.Errorf("items[1] = %+v, want nil for empty slot", items[1])
	}
	if items[2].Id != 40324 || items[2].Enchant != 0 {
		t.Errorf("items[2] = {Id:%d Enchant:%d}, want {Id:40324 Enchant:0}", items[2].Id, items[2].Enchant)
	}
	if got := items[2].Gems; len(got) != 2 || got[0] != 42144 || got[1] != 0 {
		t.Errorf("items[2].Gems = %v, want [42144 0]", got)
	}
	if items[3].Id != 40267 || items[3].Enchant != 0 {
		t.Errorf("items[3] = {Id:%d Enchant:%d}, want {Id:40267 Enchant:0}", items[3].Id, items[3].Enchant)
	}
	if items[3].Gems != nil {
		t.Errorf("items[3].Gems = %v, want nil", items[3].Gems)
	}
}

func TestParseAddonExportPreservesEquipmentSlotIndices(t *testing.T) {
	catalog := mustLoadCatalog(t)

	fullGearAddon := `{
		"name": "Slotpal",
		"realm": "Whitemane",
		"race": "Blood Elf",
		"class": "paladin",
		"talents": "050501-05-05232051203331302133231331",
		"glyphs": {"major": [], "minor": []},
		"professions": [],
		"gear": {
			"items": [
				{"id": 1000},
				null,
				{"id": 1002},
				null,
				{"id": 1004},
				{"id": 1005},
				{"id": 1006},
				{"id": 1007},
				{"id": 1008},
				{"id": 1009},
				{"id": 1010},
				{"id": 1011},
				{"id": 1012},
				{"id": 1013},
				{"id": 40384},
				null,
				{"id": 1016}
			]
		}
	}`

	parsed, err := ParseAddonExport(fullGearAddon, catalog)
	if err != nil {
		t.Fatalf("ParseAddonExport: %v", err)
	}
	items := parsed.Equipment.Items
	if len(items) != 17 {
		t.Fatalf("len(Equipment.Items) = %d, want 17", len(items))
	}
	for _, emptySlot := range []int{1, 3, 15} {
		if items[emptySlot] != nil {
			t.Errorf("items[%d] = %+v, want nil for empty slot", emptySlot, items[emptySlot])
		}
	}
	wantBySlot := map[int]int32{
		0:  1000,
		2:  1002,
		4:  1004,
		13: 1013,
		14: 40384, // ItemSlotMainHand
		16: 1016,  // ItemSlotRanged
	}
	for slot, wantID := range wantBySlot {
		if items[slot] == nil || items[slot].Id != wantID {
			t.Errorf("items[%d] = %+v, want Id %d", slot, items[slot], wantID)
		}
	}

	player := &proto.Player{Equipment: parsed.Equipment}
	if got := mainHandItemID(player); got != 40384 {
		t.Errorf("mainHandItemID = %d, want 40384", got)
	}
}

func replaceOnce(t *testing.T, s, old, new string) string {
	t.Helper()
	if !strings.Contains(s, old) {
		t.Fatalf("base fixture does not contain %q", old)
	}
	return strings.Replace(s, old, new, 1)
}

func TestParseAddonExportErrors(t *testing.T) {
	catalog, err := LoadSpecDefaults()
	if err != nil {
		t.Fatalf("LoadSpecDefaults: %v", err)
	}

	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "empty name",
			data: replaceOnce(t, retPaladinAddonJSON, `"name": "Testpal"`, `"name": ""`),
			want: "missing character name",
		},
		{
			name: "unknown class",
			data: replaceOnce(t, retPaladinAddonJSON, `"class": "paladin"`, `"class": "banana"`),
			want: "unknown class",
		},
		{
			name: "unknown race",
			data: replaceOnce(t, retPaladinAddonJSON, `"race": "Blood Elf"`, `"race": "Martian"`),
			want: "unknown race",
		},
		{
			name: "unknown profession",
			data: replaceOnce(t, retPaladinAddonJSON, `"name": "Mining"`, `"name": "Basketweaving"`),
			want: "unknown profession: Basketweaving",
		},
		{
			name: "unknown glyph",
			data: replaceOnce(t, retPaladinAddonJSON, `"Glyph of Judgement"`, `"Glyph of Nonexistence"`),
			want: "unknown glyph: Glyph of Nonexistence",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			parsed, err := ParseAddonExport(tc.data, catalog)
			if err == nil {
				t.Fatalf("ParseAddonExport succeeded (%+v), want error containing %q", parsed, tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}
}

func TestDetectSpecTable(t *testing.T) {
	tests := []struct {
		name    string
		class   proto.Class
		talents string
		want    proto.Spec
	}{
		{"warrior tree 0", proto.Class_ClassWarrior, "5-0-0", proto.Spec_SpecWarrior},
		{"warrior tree 1", proto.Class_ClassWarrior, "0-5-0", proto.Spec_SpecWarrior},
		{"warrior protection tree 2", proto.Class_ClassWarrior, "0-0-5", proto.Spec_SpecProtectionWarrior},
		{"priest tree 0", proto.Class_ClassPriest, "5-0-0", proto.Spec_SpecSmitePriest},
		{"priest tree 1", proto.Class_ClassPriest, "0-5-0", proto.Spec_SpecSmitePriest},
		{"priest shadow tree 2", proto.Class_ClassPriest, "0-0-5", proto.Spec_SpecShadowPriest},
		{"paladin holy tree 0", proto.Class_ClassPaladin, "5-0-0", proto.Spec_SpecHolyPaladin},
		{"paladin protection tree 1", proto.Class_ClassPaladin, "0-5-0", proto.Spec_SpecProtectionPaladin},
		{"paladin retribution tree 2", proto.Class_ClassPaladin, "0-0-5", proto.Spec_SpecRetributionPaladin},
		{"druid balance tree 0", proto.Class_ClassDruid, "5-0-0", proto.Spec_SpecBalanceDruid},
		{"druid feral tree 1 without Protector of the Pack", proto.Class_ClassDruid, "0-5-0", proto.Spec_SpecFeralDruid},
		{"druid restoration tree 2", proto.Class_ClassDruid, "0-0-5", proto.Spec_SpecRestorationDruid},
		{"deathknight blood without Will of the Necropolis", proto.Class_ClassDeathknight, "5-0-0", proto.Spec_SpecDeathknight},
		{"deathknight frost tree 1", proto.Class_ClassDeathknight, "0-5-0", proto.Spec_SpecDeathknight},
		{"deathknight unholy tree 2", proto.Class_ClassDeathknight, "0-0-5", proto.Spec_SpecDeathknight},
		{"shaman elemental tree 0", proto.Class_ClassShaman, "5-0-0", proto.Spec_SpecElementalShaman},
		{"shaman enhancement tree 1", proto.Class_ClassShaman, "0-5-0", proto.Spec_SpecEnhancementShaman},
		{"shaman restoration tree 2", proto.Class_ClassShaman, "0-0-5", proto.Spec_SpecRestorationShaman},
		{"hunter", proto.Class_ClassHunter, "0-0-0", proto.Spec_SpecHunter},
		{"mage", proto.Class_ClassMage, "", proto.Spec_SpecMage},
		{"rogue", proto.Class_ClassRogue, "", proto.Spec_SpecRogue},
		{"warlock", proto.Class_ClassWarlock, "", proto.Spec_SpecWarlock},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DetectSpec(tc.class, tc.talents)
			if err != nil {
				t.Fatalf("DetectSpec(%v, %q): %v", tc.class, tc.talents, err)
			}
			if got != tc.want {
				t.Errorf("DetectSpec(%v, %q) = %v, want %v", tc.class, tc.talents, got, tc.want)
			}
		})
	}

	t.Run("unknown class", func(t *testing.T) {
		if _, err := DetectSpec(proto.Class_ClassUnknown, "0-0-0"); err == nil {
			t.Fatal("DetectSpec(ClassUnknown) returned nil error")
		}
	})
}

func talentSegmentAt(index, rank int) string {
	return strings.Repeat("0", index) + strconv.Itoa(rank)
}

func TestDetectSpecTankHeuristics(t *testing.T) {
	druidTankTalents := "0-" + talentSegmentAt(21, 2) + "-0"
	if got := TalentTree(druidTankTalents); got != 1 {
		t.Fatalf("test fixture TalentTree = %d, want 1", got)
	}
	if got, err := DetectSpec(proto.Class_ClassDruid, druidTankTalents); err != nil {
		t.Fatalf("DetectSpec druid tank: %v", err)
	} else if got != proto.Spec_SpecFeralTankDruid {
		t.Errorf("druid with Protector of the Pack = %v, want SpecFeralTankDruid", got)
	}

	druidDPSTalents := "0-" + "5" + strings.Repeat("0", 30) + "-0"
	if got, err := DetectSpec(proto.Class_ClassDruid, druidDPSTalents); err != nil {
		t.Fatalf("DetectSpec druid dps: %v", err)
	} else if got != proto.Spec_SpecFeralDruid {
		t.Errorf("druid without Protector of the Pack = %v, want SpecFeralDruid", got)
	}

	dkTankTalents := talentSegmentAt(23, 1) + "-0-0"
	if got := TalentTree(dkTankTalents); got != 0 {
		t.Fatalf("test fixture TalentTree = %d, want 0", got)
	}
	if got, err := DetectSpec(proto.Class_ClassDeathknight, dkTankTalents); err != nil {
		t.Fatalf("DetectSpec deathknight tank: %v", err)
	} else if got != proto.Spec_SpecTankDeathknight {
		t.Errorf("deathknight with Will of the Necropolis = %v, want SpecTankDeathknight", got)
	}

	dkDPSTalents := "5" + strings.Repeat("0", 27) + "-0-0"
	if got, err := DetectSpec(proto.Class_ClassDeathknight, dkDPSTalents); err != nil {
		t.Fatalf("DetectSpec deathknight dps: %v", err)
	} else if got != proto.Spec_SpecDeathknight {
		t.Errorf("deathknight without Will of the Necropolis = %v, want SpecDeathknight", got)
	}
}

func TestTalentTreeAndPoints(t *testing.T) {
	talents := "2500030023-302-053"

	if got, want := TalentTreePoints(talents), [3]int{15, 5, 8}; got != want {
		t.Errorf("TalentTreePoints(%q) = %v, want %v", talents, got, want)
	}
	if got := TalentTree(talents); got != 0 {
		t.Errorf("TalentTree(%q) = %d, want 0", talents, got)
	}
	if got := TalentTreePoints(""); got != [3]int{0, 0, 0} {
		t.Errorf("TalentTreePoints(\"\") = %v, want [0 0 0]", got)
	}
	if got := TalentTree(""); got != 0 {
		t.Errorf("TalentTree(\"\") = %d, want 0", got)
	}
	if got := TalentTreePoints("5-3"); got != [3]int{5, 3, 0} {
		t.Errorf("TalentTreePoints(\"5-3\") = %v, want [5 3 0]", got)
	}
	if got := TalentTree("5-3"); got != 0 {
		t.Errorf("TalentTree(\"5-3\") = %d, want 0", got)
	}
	if got := TalentTree("0-0-2"); got != 2 {
		t.Errorf("TalentTree(\"0-0-2\") = %d, want 2", got)
	}

	rankTests := []struct {
		tree, talent, want int
	}{
		{0, 0, 2},
		{0, 1, 5},
		{0, 5, 3},
		{0, 8, 2},
		{0, 9, 3},
		{1, 0, 3},
		{1, 1, 0},
		{1, 2, 2},
		{2, 0, 0},
		{2, 1, 5},
		{2, 2, 3},
		{0, 10, 0},
		{3, 0, 0},
		{2, 3, 0},
		{0, -1, 0},
		{-1, 0, 0},
	}
	for _, tc := range rankTests {
		if got := talentRank(talents, tc.tree, tc.talent); got != tc.want {
			t.Errorf("talentRank(%q, %d, %d) = %d, want %d", talents, tc.tree, tc.talent, got, tc.want)
		}
	}
	if got := talentRank("5-3", 2, 0); got != 0 {
		t.Errorf("talentRank(\"5-3\", 2, 0) = %d, want 0", got)
	}
	if got := talentRank("", 0, 0); got != 0 {
		t.Errorf("talentRank(\"\", 0, 0) = %d, want 0", got)
	}
}
