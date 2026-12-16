package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// AddonExport mirrors the JSON emitted by the WSE-WowSimsExporter in-game addon.
type AddonExport struct {
	Name        string            `json:"name"`
	Realm       string            `json:"realm"`
	Race        string            `json:"race"`
	Class       string            `json:"class"`
	Talents     string            `json:"talents"`
	Glyphs      AddonGlyphs       `json:"glyphs"`
	Professions []AddonProfession `json:"professions"`
	Gear        AddonGear         `json:"gear"`
}

type AddonGlyphs struct {
	Major []string `json:"major"`
	Minor []string `json:"minor"`
}

type AddonProfession struct {
	Name  string `json:"name"`
	Level int32  `json:"level"`
}

type AddonGear struct {
	Items []*AddonGearItem `json:"items"`
}

type AddonGearItem struct {
	Id      int32   `json:"id"`
	Enchant int32   `json:"enchant"`
	Gems    []int32 `json:"gems"`
}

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

var addonClassNames = map[string]proto.Class{
	"druid":       proto.Class_ClassDruid,
	"hunter":      proto.Class_ClassHunter,
	"mage":        proto.Class_ClassMage,
	"paladin":     proto.Class_ClassPaladin,
	"priest":      proto.Class_ClassPriest,
	"rogue":       proto.Class_ClassRogue,
	"shaman":      proto.Class_ClassShaman,
	"warlock":     proto.Class_ClassWarlock,
	"warrior":     proto.Class_ClassWarrior,
	"deathknight": proto.Class_ClassDeathknight,
}

var addonRaceNames = map[string]proto.Race{
	"bloodelf": proto.Race_RaceBloodElf,
	"draenei":  proto.Race_RaceDraenei,
	"dwarf":    proto.Race_RaceDwarf,
	"gnome":    proto.Race_RaceGnome,
	"human":    proto.Race_RaceHuman,
	"nightelf": proto.Race_RaceNightElf,
	"orc":      proto.Race_RaceOrc,
	"tauren":   proto.Race_RaceTauren,
	"troll":    proto.Race_RaceTroll,
	"undead":   proto.Race_RaceUndead,
}

var addonProfessionNames = map[string]proto.Profession{
	"alchemy":        proto.Profession_Alchemy,
	"blacksmithing":  proto.Profession_Blacksmithing,
	"enchanting":     proto.Profession_Enchanting,
	"engineering":    proto.Profession_Engineering,
	"herbalism":      proto.Profession_Herbalism,
	"inscription":    proto.Profession_Inscription,
	"jewelcrafting":  proto.Profession_Jewelcrafting,
	"leatherworking": proto.Profession_Leatherworking,
	"mining":         proto.Profession_Mining,
	"skinning":       proto.Profession_Skinning,
	"tailoring":      proto.Profession_Tailoring,
}

// normalizeName lowercases a name and strips all whitespace, matching the UI's
// nameToClass/nameToRace normalization.
func normalizeName(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), ""))
}

func ParseAddonExport(data string, catalog *SpecDefaultsCatalog) (*ParsedAddonCharacter, error) {
	var export AddonExport
	if err := json.Unmarshal([]byte(data), &export); err != nil {
		return nil, fmt.Errorf("parse addon export: %w", err)
	}

	if strings.TrimSpace(export.Name) == "" {
		return nil, fmt.Errorf("missing character name")
	}

	class, ok := addonClassNames[normalizeName(export.Class)]
	if !ok {
		return nil, fmt.Errorf("unknown class: %s", export.Class)
	}

	race, ok := addonRaceNames[normalizeName(export.Race)]
	if !ok {
		return nil, fmt.Errorf("unknown race: %s", export.Race)
	}

	if catalog == nil {
		return nil, fmt.Errorf("spec defaults catalog is nil")
	}

	var professions [2]proto.Profession
	for i, prof := range export.Professions {
		id, ok := addonProfessionNames[normalizeName(prof.Name)]
		if !ok {
			return nil, fmt.Errorf("unknown profession: %s", prof.Name)
		}
		if i < len(professions) {
			professions[i] = id
		}
	}

	glyphs, err := parseAddonGlyphs(export.Glyphs, class, catalog)
	if err != nil {
		return nil, err
	}

	items := buildEquipmentItems(export.Gear.Items)

	spec, err := DetectSpec(class, export.Talents)
	if err != nil {
		return nil, err
	}

	return &ParsedAddonCharacter{
		Name:        export.Name,
		Realm:       export.Realm,
		Class:       class,
		Race:        race,
		Spec:        spec,
		Talents:     export.Talents,
		Glyphs:      glyphs,
		Professions: professions,
		Equipment:   &proto.EquipmentSpec{Items: items},
	}, nil
}

func parseAddonGlyphs(exportGlyphs AddonGlyphs, class proto.Class, catalog *SpecDefaultsCatalog) (*proto.Glyphs, error) {
	classGlyphs, ok := catalog.GlyphsByClass[strconv.Itoa(int(class))]
	if !ok && (len(exportGlyphs.Major) > 0 || len(exportGlyphs.Minor) > 0) {
		return nil, fmt.Errorf("no glyph catalog for class %v", class)
	}

	glyphs := &proto.Glyphs{}

	for i, name := range exportGlyphs.Major {
		id, err := lookupGlyphID(name, classGlyphs.Major)
		if err != nil {
			return nil, err
		}
		switch i {
		case 0:
			glyphs.Major1 = id
		case 1:
			glyphs.Major2 = id
		case 2:
			glyphs.Major3 = id
		}
	}

	for i, name := range exportGlyphs.Minor {
		id, err := lookupGlyphID(name, classGlyphs.Minor)
		if err != nil {
			return nil, err
		}
		switch i {
		case 0:
			glyphs.Minor1 = id
		case 1:
			glyphs.Minor2 = id
		case 2:
			glyphs.Minor3 = id
		}
	}

	return glyphs, nil
}

func lookupGlyphID(name string, defs []GlyphDef) (int32, error) {
	for _, def := range defs {
		if strings.EqualFold(def.Name, strings.TrimSpace(name)) {
			return def.ID, nil
		}
	}
	return 0, fmt.Errorf("unknown glyph: %s", name)
}

func buildEquipmentItems(items []*AddonGearItem) []*proto.ItemSpec {
	// ItemSpec.Items is indexed by proto.ItemSlot, so nil entries must stay in
	// place rather than being compacted.
	result := make([]*proto.ItemSpec, len(items))
	for i, item := range items {
		if item == nil {
			continue
		}
		result[i] = &proto.ItemSpec{
			Id:      item.Id,
			Enchant: item.Enchant,
			Gems:    item.Gems,
		}
	}
	return result
}

func DetectSpec(class proto.Class, talents string) (proto.Spec, error) {
	tree := TalentTree(talents)

	switch class {
	case proto.Class_ClassDruid:
		switch tree {
		case 0:
			return proto.Spec_SpecBalanceDruid, nil
		case 1:
			if talentRank(talents, 1, 21) > 0 {
				return proto.Spec_SpecFeralTankDruid, nil
			}
			return proto.Spec_SpecFeralDruid, nil
		case 2:
			return proto.Spec_SpecRestorationDruid, nil
		}
	case proto.Class_ClassHunter:
		return proto.Spec_SpecHunter, nil
	case proto.Class_ClassMage:
		return proto.Spec_SpecMage, nil
	case proto.Class_ClassPaladin:
		switch tree {
		case 0:
			return proto.Spec_SpecHolyPaladin, nil
		case 1:
			return proto.Spec_SpecProtectionPaladin, nil
		case 2:
			return proto.Spec_SpecRetributionPaladin, nil
		}
	case proto.Class_ClassPriest:
		switch tree {
		case 2:
			return proto.Spec_SpecShadowPriest, nil
		case 0, 1:
			return proto.Spec_SpecSmitePriest, nil
		}
	case proto.Class_ClassRogue:
		return proto.Spec_SpecRogue, nil
	case proto.Class_ClassShaman:
		switch tree {
		case 0:
			return proto.Spec_SpecElementalShaman, nil
		case 1:
			return proto.Spec_SpecEnhancementShaman, nil
		case 2:
			return proto.Spec_SpecRestorationShaman, nil
		}
	case proto.Class_ClassWarlock:
		return proto.Spec_SpecWarlock, nil
	case proto.Class_ClassWarrior:
		switch tree {
		case 2:
			return proto.Spec_SpecProtectionWarrior, nil
		case 0, 1:
			return proto.Spec_SpecWarrior, nil
		}
	case proto.Class_ClassDeathknight:
		switch tree {
		case 0:
			if talentRank(talents, 0, 23) > 0 {
				return proto.Spec_SpecTankDeathknight, nil
			}
			return proto.Spec_SpecDeathknight, nil
		case 1, 2:
			return proto.Spec_SpecDeathknight, nil
		}
	default:
		return 0, fmt.Errorf("unknown class: %v", class)
	}

	return 0, fmt.Errorf("unexpected talent tree %d for class %v", tree, class)
}

// TalentTree returns the 0-based index of the talent tree with the most points.
// Ties resolve to the first tree; empty strings yield 0.
func TalentTree(talents string) int {
	points := TalentTreePoints(talents)
	best := 0
	for i := 1; i < len(points); i++ {
		if points[i] > points[best] {
			best = i
		}
	}
	return best
}

// TalentTreePoints sums the talent ranks (digits) in each of the three trees.
// Missing segments count as zero.
func TalentTreePoints(talents string) [3]int {
	var points [3]int
	if talents == "" {
		return points
	}
	for tree, segment := range strings.Split(talents, "-") {
		if tree >= len(points) {
			break
		}
		sum := 0
		for i := 0; i < len(segment); i++ {
			c := segment[i]
			if c >= '0' && c <= '9' {
				sum += int(c - '0')
			}
		}
		points[tree] = sum
	}
	return points
}

// talentRank returns the rank (single digit) of the talent at 0-based index
// talent within the 0-based talent tree. Out-of-range positions yield 0.
func talentRank(talents string, tree, talent int) int {
	if tree < 0 || talent < 0 {
		return 0
	}
	segments := strings.Split(talents, "-")
	if tree >= len(segments) {
		return 0
	}
	segment := segments[tree]
	if talent >= len(segment) {
		return 0
	}
	c := segment[talent]
	if c < '0' || c > '9' {
		return 0
	}
	return int(c - '0')
}
