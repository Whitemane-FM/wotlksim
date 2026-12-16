package main

import (
	"fmt"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	googleproto "google.golang.org/protobuf/proto"
)

// CurrentPhase is the fallback content phase when a profile does not specify one.
const CurrentPhase = 5

const defaultQuickSimIterations int32 = 3000

func effectiveSimSettings(profile, resolved *proto.IndividualSimSettings) (*proto.IndividualSimSettings, error) {
	effective := profile
	if resolved != nil {
		effective = resolved
	}
	if effective == nil {
		return nil, fmt.Errorf("profile is nil")
	}
	if effective.Player == nil {
		return nil, fmt.Errorf("profile player is nil")
	}
	return effective, nil
}

func buildSimPlayer(def *SpecDefaults, effective *proto.IndividualSimSettings) (*proto.Player, error) {
	rotation := effective.Player.Rotation
	if rotation == nil || rotation.Type == proto.APLRotation_TypeAuto || rotation.Type == proto.APLRotation_TypeUnknown {
		var err error
		rotation, err = ResolveRotation(def, effective)
		if err != nil {
			return nil, err
		}
	}

	player := googleproto.Clone(effective.Player).(*proto.Player)
	player.Database = nil
	player.Rotation = rotation
	return player, nil
}

func buildEncounter(effective *proto.IndividualSimSettings) *proto.Encounter {
	if effective.Encounter == nil {
		return DefaultEncounter()
	}
	return googleproto.Clone(effective.Encounter).(*proto.Encounter)
}

func buildSimOptions(effective *proto.IndividualSimSettings, randomSeed int64) *proto.SimOptions {
	iterations := defaultQuickSimIterations
	phase := int32(CurrentPhase)
	if effective.Settings != nil {
		if effective.Settings.Iterations != 0 {
			iterations = effective.Settings.Iterations
		}
		if effective.Settings.Phase != 0 {
			phase = effective.Settings.Phase
		}
	}
	return &proto.SimOptions{
		Iterations:          iterations,
		RandomSeed:          randomSeed,
		DebugFirstIteration: false,
		Phase:               phase,
	}
}

// BuildQuickSimRequest builds a single-player raid sim request from an
// IndividualSimSettings profile, resolving auto rotations and stripping the
// client-side database.
func BuildQuickSimRequest(def *SpecDefaults, profile *proto.IndividualSimSettings, resolved *proto.IndividualSimSettings, randomSeed int64) (*proto.RaidSimRequest, error) {
	if def == nil {
		return nil, fmt.Errorf("spec defaults are nil")
	}
	effective, err := effectiveSimSettings(profile, resolved)
	if err != nil {
		return nil, err
	}

	player, err := buildSimPlayer(def, effective)
	if err != nil {
		return nil, err
	}

	raid := core.SinglePlayerRaidProto(player, effective.PartyBuffs, effective.RaidBuffs, effective.Debuffs)
	raid.Tanks = effective.Tanks
	raid.TargetDummies = effective.TargetDummies

	return &proto.RaidSimRequest{
		Raid:       raid,
		Encounter:  buildEncounter(effective),
		SimOptions: buildSimOptions(effective, randomSeed),
	}, nil
}

// BuildStatWeightsRequest builds a stat weights request from an
// IndividualSimSettings profile using the stats configured on the spec defaults.
func BuildStatWeightsRequest(def *SpecDefaults, profile *proto.IndividualSimSettings, resolved *proto.IndividualSimSettings, randomSeed int64) (*proto.StatWeightsRequest, error) {
	if def == nil {
		return nil, fmt.Errorf("spec defaults are nil")
	}
	effective, err := effectiveSimSettings(profile, resolved)
	if err != nil {
		return nil, err
	}

	player, err := buildSimPlayer(def, effective)
	if err != nil {
		return nil, err
	}

	statsToWeigh := make([]proto.Stat, len(def.EpStats))
	for i, stat := range def.EpStats {
		statsToWeigh[i] = proto.Stat(stat)
	}
	pseudoStatsToWeigh := make([]proto.PseudoStat, len(def.EpPseudoStats))
	for i, stat := range def.EpPseudoStats {
		pseudoStatsToWeigh[i] = proto.PseudoStat(stat)
	}

	var tanks []*proto.UnitReference
	if len(effective.Tanks) > 0 {
		tanks = effective.Tanks
	}

	return &proto.StatWeightsRequest{
		Player:             player,
		RaidBuffs:          effective.RaidBuffs,
		PartyBuffs:         effective.PartyBuffs,
		Debuffs:            effective.Debuffs,
		Encounter:          buildEncounter(effective),
		SimOptions:         buildSimOptions(effective, randomSeed),
		Tanks:              tanks,
		StatsToWeigh:       statsToWeigh,
		PseudoStatsToWeigh: pseudoStatsToWeigh,
		EpReferenceStat:    proto.Stat(def.EpReferenceStat),
	}, nil
}
