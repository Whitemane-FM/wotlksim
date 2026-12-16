package main

import (
	"strconv"
	"testing"

	"github.com/wowsims/wotlk/sim/core/proto"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestSpecDefaultsCatalog(t *testing.T) {
	catalog, err := LoadSpecDefaults()
	if err != nil {
		t.Fatalf("LoadSpecDefaults: %v", err)
	}
	if catalog == nil {
		t.Fatal("LoadSpecDefaults returned nil catalog")
	}
	if len(catalog.Specs) != 21 {
		t.Fatalf("expected 21 specs, got %d", len(catalog.Specs))
	}

	for key, spec := range catalog.Specs {
		t.Run(key, func(t *testing.T) {
			if len(spec.Rotations) == 0 {
				t.Errorf("spec %q has no rotations", key)
			}
			if len(spec.EpStats) == 0 {
				t.Errorf("spec %q has no epStats", key)
			}
			if spec.EpReferenceStat <= 0 {
				t.Errorf("spec %q epReferenceStat = %d, want > 0", key, spec.EpReferenceStat)
			}

			var player proto.Player
			if err := protojson.Unmarshal(spec.PlayerDefaults, &player); err != nil {
				t.Fatalf("unmarshal playerDefaults: %v", err)
			}
			if player.Class == proto.Class_ClassUnknown {
				t.Errorf("playerDefaults class is unset")
			}
			if player.TalentsString == "" {
				t.Errorf("playerDefaults talentsString is empty")
			}
			msg := player.ProtoReflect()
			specOneof := msg.Descriptor().Oneofs().ByName("spec")
			if specOneof == nil {
				t.Fatalf("Player descriptor has no spec oneof")
			}
			if msg.WhichOneof(specOneof) == nil {
				t.Errorf("playerDefaults has no spec oneof field set")
			}

			var raidBuffs proto.RaidBuffs
			if err := protojson.Unmarshal(spec.RaidBuffs, &raidBuffs); err != nil {
				t.Errorf("unmarshal raidBuffs: %v", err)
			}
			var partyBuffs proto.PartyBuffs
			if err := protojson.Unmarshal(spec.PartyBuffs, &partyBuffs); err != nil {
				t.Errorf("unmarshal partyBuffs: %v", err)
			}
			var debuffs proto.Debuffs
			if err := protojson.Unmarshal(spec.Debuffs, &debuffs); err != nil {
				t.Errorf("unmarshal debuffs: %v", err)
			}
			var epWeights proto.UnitStats
			if err := protojson.Unmarshal(spec.EpWeights, &epWeights); err != nil {
				t.Errorf("unmarshal epWeights: %v", err)
			}
			for name, raw := range spec.Rotations {
				var rotation proto.APLRotation
				if err := protojson.Unmarshal(raw, &rotation); err != nil {
					t.Errorf("unmarshal rotation %q: %v", name, err)
					continue
				}
				got, err := spec.Rotation(name)
				if err != nil {
					t.Errorf("Rotation(%q): %v", name, err)
				} else if got == nil {
					t.Errorf("Rotation(%q) returned nil", name)
				}
			}
			if _, err := spec.Rotation("__missing__"); err == nil {
				t.Errorf("Rotation(__missing__) expected error")
			}

			gotSpec, err := catalog.ForSpec(spec.Spec)
			if err != nil {
				t.Errorf("ForSpec(%d): %v", spec.Spec, err)
			} else if gotSpec == nil || gotSpec.Spec != spec.Spec {
				t.Errorf("ForSpec(%d) returned unexpected spec %+v", spec.Spec, gotSpec)
			}
			if specKey := strconv.Itoa(int(spec.Spec)); specKey != key {
				t.Errorf("map key %q does not match spec field %d", key, spec.Spec)
			}
		})
	}

	if _, err := catalog.ForSpec(9999); err == nil {
		t.Errorf("ForSpec(9999) expected error")
	}
}

func TestSpecDefaultsCoverAllRegisteredSpecs(t *testing.T) {
	catalog, err := LoadSpecDefaults()
	if err != nil {
		t.Fatalf("LoadSpecDefaults: %v", err)
	}

	want := make(map[string]bool, len(proto.Spec_name))
	for value := range proto.Spec_name {
		want[strconv.Itoa(int(value))] = true
	}
	if len(want) != 21 {
		t.Fatalf("expected 21 proto.Spec values, got %d", len(want))
	}

	if len(catalog.Specs) != len(want) {
		t.Fatalf("catalog has %d specs, want %d", len(catalog.Specs), len(want))
	}
	for key := range want {
		if _, ok := catalog.Specs[key]; !ok {
			t.Errorf("catalog missing spec %q", key)
		}
	}
	for key := range catalog.Specs {
		if !want[key] {
			t.Errorf("catalog has unexpected spec %q", key)
		}
	}
}
