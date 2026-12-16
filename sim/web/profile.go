package main

import (
	"fmt"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"google.golang.org/protobuf/encoding/protojson"
)

// DefaultEncounter returns the standard 180-second single-target encounter.
func DefaultEncounter() *proto.Encounter {
	return &proto.Encounter{
		Duration:             180,
		DurationVariation:    5,
		ExecuteProportion_20: 0.2,
		ExecuteProportion_25: 0.25,
		ExecuteProportion_35: 0.35,
		Targets:              []*proto.Target{core.NewDefaultTarget()},
	}
}

// BuildProfileFromAddon builds individual sim settings for an imported addon
// character, starting from the spec defaults catalog and applying the
// character-specific fields from the addon.
func BuildProfileFromAddon(catalog *SpecDefaultsCatalog, parsed *ParsedAddonCharacter) (*proto.IndividualSimSettings, error) {
	if parsed == nil {
		return nil, fmt.Errorf("parsed addon character is nil")
	}

	def, err := catalog.ForSpec(int32(parsed.Spec))
	if err != nil {
		return nil, err
	}

	player, err := def.PlayerDefaultsProto()
	if err != nil {
		return nil, err
	}

	player.Name = parsed.Name
	player.Class = parsed.Class
	player.Race = parsed.Race
	player.Equipment = parsed.Equipment
	player.TalentsString = parsed.Talents
	player.Glyphs = parsed.Glyphs
	if parsed.Professions[0] != proto.Profession_ProfessionUnknown {
		player.Profession1 = parsed.Professions[0]
	}
	if parsed.Professions[1] != proto.Profession_ProfessionUnknown {
		player.Profession2 = parsed.Professions[1]
	}

	raidBuffs, err := def.RaidBuffsProto()
	if err != nil {
		return nil, err
	}
	partyBuffs, err := def.PartyBuffsProto()
	if err != nil {
		return nil, err
	}
	debuffs, err := def.DebuffsProto()
	if err != nil {
		return nil, err
	}
	epWeights, err := def.EpWeightsProto()
	if err != nil {
		return nil, err
	}

	targetDummies := int32(0)
	if def.IsHealing {
		targetDummies = 9
	}

	var tanks []*proto.UnitReference
	if def.IsTank {
		tanks = []*proto.UnitReference{
			{Type: proto.UnitReference_Player, Index: 0},
		}
	}

	return &proto.IndividualSimSettings{
		Player:         player,
		RaidBuffs:      raidBuffs,
		PartyBuffs:     partyBuffs,
		Debuffs:        debuffs,
		Encounter:      DefaultEncounter(),
		EpWeightsStats: epWeights,
		TargetDummies:  targetDummies,
		Tanks:          tanks,
		Settings: &proto.SimSettings{
			Iterations:         3000,
			Phase:              catalog.CurrentPhase,
			Faction:            proto.Faction_Alliance,
			ShowDamageMetrics:  !def.IsHealing,
			ShowThreatMetrics:  def.IsTank,
			ShowHealingMetrics: def.IsHealing,
			Filters: &proto.DatabaseFilters{
				OneHandedWeapons: true,
				TwoHandedWeapons: true,
			},
		},
	}, nil
}

// ParseProfileJSON parses an IndividualSimSettings protojson document and
// validates that it contains a player with a class.
func ParseProfileJSON(profileJSON string) (*proto.IndividualSimSettings, error) {
	profile := &proto.IndividualSimSettings{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal([]byte(profileJSON), profile); err != nil {
		return nil, fmt.Errorf("parse profile json: %w", err)
	}
	if profile.Player == nil {
		return nil, fmt.Errorf("profile json missing player")
	}
	if profile.Player.Class == proto.Class_ClassUnknown {
		return nil, fmt.Errorf("profile json missing player class")
	}
	return profile, nil
}

// MarshalProfileJSON serializes an IndividualSimSettings to protojson.
func MarshalProfileJSON(p *proto.IndividualSimSettings) (string, error) {
	if p == nil {
		return "", fmt.Errorf("profile is nil")
	}
	data, err := protojson.MarshalOptions{}.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("marshal profile json: %w", err)
	}
	return string(data), nil
}

func (d *SpecDefaults) PlayerDefaultsProto() (*proto.Player, error) {
	if d == nil {
		return nil, fmt.Errorf("spec defaults are nil")
	}
	player := &proto.Player{}
	if err := protojson.Unmarshal(d.PlayerDefaults, player); err != nil {
		return nil, fmt.Errorf("unmarshal player defaults for spec %d: %w", d.Spec, err)
	}
	return player, nil
}

func (d *SpecDefaults) RaidBuffsProto() (*proto.RaidBuffs, error) {
	if d == nil {
		return nil, fmt.Errorf("spec defaults are nil")
	}
	buffs := &proto.RaidBuffs{}
	if err := protojson.Unmarshal(d.RaidBuffs, buffs); err != nil {
		return nil, fmt.Errorf("unmarshal raid buffs for spec %d: %w", d.Spec, err)
	}
	return buffs, nil
}

func (d *SpecDefaults) PartyBuffsProto() (*proto.PartyBuffs, error) {
	if d == nil {
		return nil, fmt.Errorf("spec defaults are nil")
	}
	buffs := &proto.PartyBuffs{}
	if err := protojson.Unmarshal(d.PartyBuffs, buffs); err != nil {
		return nil, fmt.Errorf("unmarshal party buffs for spec %d: %w", d.Spec, err)
	}
	return buffs, nil
}

func (d *SpecDefaults) DebuffsProto() (*proto.Debuffs, error) {
	if d == nil {
		return nil, fmt.Errorf("spec defaults are nil")
	}
	debuffs := &proto.Debuffs{}
	if err := protojson.Unmarshal(d.Debuffs, debuffs); err != nil {
		return nil, fmt.Errorf("unmarshal debuffs for spec %d: %w", d.Spec, err)
	}
	return debuffs, nil
}

func (d *SpecDefaults) EpWeightsProto() (*proto.UnitStats, error) {
	if d == nil {
		return nil, fmt.Errorf("spec defaults are nil")
	}
	stats := &proto.UnitStats{}
	if err := protojson.Unmarshal(d.EpWeights, stats); err != nil {
		return nil, fmt.Errorf("unmarshal ep weights for spec %d: %w", d.Spec, err)
	}
	return stats, nil
}
