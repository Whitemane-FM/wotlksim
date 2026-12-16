package main

import (
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	googleproto "google.golang.org/protobuf/proto"
)

const simRequestProtWarriorAddonJSON = `{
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
			{"id": 40546},
			{"id": 40387},
			{"id": 39704},
			{"id": 40722},
			{"id": 44000},
			{"id": 39764},
			{"id": 40545},
			{"id": 39759},
			{"id": 40589},
			{"id": 39717},
			{"id": 40370},
			{"id": 40718},
			{"id": 40257},
			{"id": 44063},
			{"id": 40402},
			{"id": 40400},
			{"id": 41168}
		]
	}
}`

func simRequestBuildWarriorProfile(t *testing.T) (*SpecDefaults, *proto.IndividualSimSettings) {
	t.Helper()
	catalog := mustLoadCatalog(t)

	parsed, err := ParseAddonExport(simRequestProtWarriorAddonJSON, catalog)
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

	def, err := catalog.ForSpec(int32(parsed.Spec))
	if err != nil {
		t.Fatalf("ForSpec: %v", err)
	}
	return def, profile
}

func TestBuildQuickSimRequestFromProfile(t *testing.T) {
	def, profile := simRequestBuildWarriorProfile(t)

	req, err := BuildQuickSimRequest(def, profile, nil, 12345)
	if err != nil {
		t.Fatalf("BuildQuickSimRequest: %v", err)
	}
	if req == nil {
		t.Fatal("BuildQuickSimRequest returned nil request")
	}
	if req.Raid == nil || len(req.Raid.Parties) != 1 || len(req.Raid.Parties[0].Players) != 1 {
		t.Fatalf("request raid = %v, want single player party", req.Raid)
	}

	player := req.Raid.Parties[0].Players[0]
	wantRotation, err := def.Rotation("Default APL")
	if err != nil {
		t.Fatalf("Rotation(Default APL): %v", err)
	}
	if player.Rotation == nil {
		t.Fatal("player rotation is nil")
	}
	if player.Rotation.Type == proto.APLRotation_TypeAuto {
		t.Errorf("player rotation type = %v, want resolved rotation", player.Rotation.Type)
	}
	if !googleproto.Equal(player.Rotation, wantRotation) {
		t.Errorf("player rotation = %v, want %v", player.Rotation, wantRotation)
	}
	if player.Database != nil {
		t.Errorf("player.Database = %v, want nil", player.Database)
	}

	if req.Encounter == nil {
		t.Fatal("request encounter is nil")
	}
	if req.Encounter.Duration != 180 {
		t.Errorf("Encounter.Duration = %v, want 180", req.Encounter.Duration)
	}

	if req.SimOptions == nil {
		t.Fatal("request SimOptions is nil")
	}
	if req.SimOptions.Iterations != 3000 {
		t.Errorf("SimOptions.Iterations = %d, want 3000", req.SimOptions.Iterations)
	}
	if req.SimOptions.RandomSeed != 12345 {
		t.Errorf("SimOptions.RandomSeed = %d, want 12345", req.SimOptions.RandomSeed)
	}
	if req.SimOptions.Phase != profile.Settings.Phase {
		t.Errorf("SimOptions.Phase = %d, want %d", req.SimOptions.Phase, profile.Settings.Phase)
	}

	if len(req.Raid.Tanks) != len(profile.Tanks) {
		t.Errorf("len(Raid.Tanks) = %d, want %d", len(req.Raid.Tanks), len(profile.Tanks))
	}
	if req.Raid.TargetDummies != profile.TargetDummies {
		t.Errorf("Raid.TargetDummies = %d, want %d", req.Raid.TargetDummies, profile.TargetDummies)
	}
	if !googleproto.Equal(req.Raid.Buffs, profile.RaidBuffs) {
		t.Errorf("Raid.Buffs differs from profile raid buffs")
	}
	if !googleproto.Equal(req.Raid.Debuffs, profile.Debuffs) {
		t.Errorf("Raid.Debuffs differs from profile debuffs")
	}
	if !googleproto.Equal(req.Raid.Parties[0].Buffs, profile.PartyBuffs) {
		t.Errorf("party buffs differ from profile party buffs")
	}
}

func TestBuildQuickSimRequestUsesResolvedProfile(t *testing.T) {
	def, profile := simRequestBuildWarriorProfile(t)
	profile.Player.Rotation = &proto.APLRotation{Type: proto.APLRotation_TypeAuto}
	gearA := profile.Player.Equipment.Items[0].Id

	resolved := googleproto.Clone(profile).(*proto.IndividualSimSettings)
	catalog := mustLoadCatalog(t)
	warriorDef := rotationDefByDirectory(t, catalog, "warrior")
	armsRotation, err := warriorDef.Rotation("Arms")
	if err != nil {
		t.Fatalf("Rotation(Arms): %v", err)
	}
	const gearB int32 = 40545
	if gearA == gearB {
		t.Fatalf("test setup error: gear A and gear B are both %d", gearA)
	}
	resolved.Player.Rotation = armsRotation
	resolved.Player.Equipment.Items[0].Id = gearB

	req, err := BuildQuickSimRequest(def, profile, resolved, 77)
	if err != nil {
		t.Fatalf("BuildQuickSimRequest: %v", err)
	}
	if req == nil || req.Raid == nil || len(req.Raid.Parties) != 1 || len(req.Raid.Parties[0].Players) != 1 {
		t.Fatalf("request raid = %v, want single player party", req)
	}

	player := req.Raid.Parties[0].Players[0]
	if player.Rotation == nil || player.Rotation.Type == proto.APLRotation_TypeAuto {
		t.Fatalf("player.Rotation = %v, want explicit resolved rotation", player.Rotation)
	}
	if !googleproto.Equal(player.Rotation, armsRotation) {
		t.Errorf("player.Rotation = %v, want resolved Arms rotation %v", player.Rotation, armsRotation)
	}
	if player.Equipment == nil || len(player.Equipment.Items) == 0 {
		t.Fatal("player equipment is missing")
	}
	if player.Equipment.Items[0].Id != gearB {
		t.Errorf("player head item = %d, want resolved gear %d", player.Equipment.Items[0].Id, gearB)
	}
	if req.SimOptions == nil || req.SimOptions.RandomSeed != 77 {
		t.Errorf("SimOptions = %v, want random seed 77", req.SimOptions)
	}

	if profile.Player.Rotation.Type != proto.APLRotation_TypeAuto {
		t.Errorf("original profile rotation was mutated: %v", profile.Player.Rotation)
	}
	if profile.Player.Equipment.Items[0].Id != gearA {
		t.Errorf("original profile gear was mutated: %d, want %d", profile.Player.Equipment.Items[0].Id, gearA)
	}
}

func TestBuildStatWeightsRequest(t *testing.T) {
	def, profile := simRequestBuildWarriorProfile(t)
	profile.Settings.Iterations = 5

	req, err := BuildStatWeightsRequest(def, profile, nil, 999)
	if err != nil {
		t.Fatalf("BuildStatWeightsRequest: %v", err)
	}
	if req == nil {
		t.Fatal("BuildStatWeightsRequest returned nil request")
	}

	if len(req.StatsToWeigh) != len(def.EpStats) {
		t.Errorf("len(StatsToWeigh) = %d, want %d", len(req.StatsToWeigh), len(def.EpStats))
	} else {
		for i, stat := range def.EpStats {
			if req.StatsToWeigh[i] != proto.Stat(stat) {
				t.Errorf("StatsToWeigh[%d] = %v, want %v", i, req.StatsToWeigh[i], proto.Stat(stat))
			}
		}
	}

	if len(req.PseudoStatsToWeigh) != len(def.EpPseudoStats) {
		t.Errorf("len(PseudoStatsToWeigh) = %d, want %d", len(req.PseudoStatsToWeigh), len(def.EpPseudoStats))
	} else {
		for i, stat := range def.EpPseudoStats {
			if req.PseudoStatsToWeigh[i] != proto.PseudoStat(stat) {
				t.Errorf("PseudoStatsToWeigh[%d] = %v, want %v", i, req.PseudoStatsToWeigh[i], proto.PseudoStat(stat))
			}
		}
	}

	if req.EpReferenceStat != proto.Stat(def.EpReferenceStat) {
		t.Errorf("EpReferenceStat = %v, want %v", req.EpReferenceStat, proto.Stat(def.EpReferenceStat))
	}

	if req.Player == nil {
		t.Fatal("request player is nil")
	}
	wantRotation, err := def.Rotation("Default APL")
	if err != nil {
		t.Fatalf("Rotation(Default APL): %v", err)
	}
	if req.Player.Rotation == nil || req.Player.Rotation.Type == proto.APLRotation_TypeAuto {
		t.Errorf("player.Rotation = %v, want resolved rotation", req.Player.Rotation)
	}
	if !googleproto.Equal(req.Player.Rotation, wantRotation) {
		t.Errorf("player.Rotation = %v, want %v", req.Player.Rotation, wantRotation)
	}
	if req.Player.Database != nil {
		t.Errorf("player.Database = %v, want nil", req.Player.Database)
	}

	if req.SimOptions == nil {
		t.Fatal("request SimOptions is nil")
	}
	if req.SimOptions.Iterations != 5 {
		t.Errorf("SimOptions.Iterations = %d, want 5", req.SimOptions.Iterations)
	}
	if req.SimOptions.RandomSeed != 999 {
		t.Errorf("SimOptions.RandomSeed = %d, want 999", req.SimOptions.RandomSeed)
	}

	if req.Encounter == nil || req.Encounter.Duration != 180 {
		t.Errorf("Encounter = %v, want duration 180", req.Encounter)
	}
	if len(req.Tanks) != len(profile.Tanks) {
		t.Errorf("len(Tanks) = %d, want %d", len(req.Tanks), len(profile.Tanks))
	}
	if !googleproto.Equal(req.RaidBuffs, profile.RaidBuffs) {
		t.Errorf("RaidBuffs differs from profile raid buffs")
	}
	if !googleproto.Equal(req.PartyBuffs, profile.PartyBuffs) {
		t.Errorf("PartyBuffs differs from profile party buffs")
	}
	if !googleproto.Equal(req.Debuffs, profile.Debuffs) {
		t.Errorf("Debuffs differs from profile debuffs")
	}
}

func TestQuickSimRunsInCore(t *testing.T) {
	if !core.WITH_DB {
		t.Skip("requires with_db build tag")
	}

	def, profile := simRequestBuildWarriorProfile(t)
	profile.Settings.Iterations = 5

	req, err := BuildQuickSimRequest(def, profile, nil, 1)
	if err != nil {
		t.Fatalf("BuildQuickSimRequest: %v", err)
	}

	result := core.RunRaidSim(req)
	if result == nil {
		t.Fatal("RunRaidSim returned nil result")
	}
	if result.ErrorResult != "" {
		t.Fatalf("RunRaidSim error: %s\nlogs: %s", result.ErrorResult, result.Logs)
	}
	if result.RaidMetrics == nil {
		t.Fatal("result.RaidMetrics is nil")
	}
	if result.RaidMetrics.Dps == nil {
		t.Fatal("result.RaidMetrics.Dps is nil")
	}
	if result.RaidMetrics.Dps.Avg <= 0 {
		t.Errorf("result.RaidMetrics.Dps.Avg = %v, want > 0", result.RaidMetrics.Dps.Avg)
	}
}
