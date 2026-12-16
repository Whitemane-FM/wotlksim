package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/wowsims/wotlk/sim/core/proto"
	"google.golang.org/protobuf/encoding/protojson"
)

//go:embed specdefaults.json
var specDefaultsJSON []byte

type GlyphDef struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}

type ClassGlyphs struct {
	Major []GlyphDef `json:"major"`
	Minor []GlyphDef `json:"minor"`
}

type SpecDefaultsCatalog struct {
	CurrentPhase  int32                   `json:"currentPhase"`
	GlyphsByClass map[string]ClassGlyphs  `json:"glyphsByClass"`
	Specs         map[string]SpecDefaults `json:"specs"`
}

type SpecDefaults struct {
	Spec            int32                      `json:"spec"`
	SpecName        string                     `json:"specName"`
	Directory       string                     `json:"directory"`
	Class           int32                      `json:"class"`
	IsTank          bool                       `json:"isTank"`
	IsHealing       bool                       `json:"isHealing"`
	EpStats         []int32                    `json:"epStats"`
	EpPseudoStats   []int32                    `json:"epPseudoStats"`
	EpReferenceStat int32                      `json:"epReferenceStat"`
	EpWeights       json.RawMessage            `json:"epWeights"`      // UnitStats protojson
	PlayerDefaults  json.RawMessage            `json:"playerDefaults"` // partial proto.Player protojson (with one spec field)
	RaidBuffs       json.RawMessage            `json:"raidBuffs"`      // RaidBuffs protojson
	PartyBuffs      json.RawMessage            `json:"partyBuffs"`     // PartyBuffs protojson
	Debuffs         json.RawMessage            `json:"debuffs"`        // Debuffs protojson
	Rotations       map[string]json.RawMessage `json:"rotations"`      // preset name -> APLRotation protojson
}

func LoadSpecDefaults() (*SpecDefaultsCatalog, error) {
	var catalog SpecDefaultsCatalog
	if err := json.Unmarshal(specDefaultsJSON, &catalog); err != nil {
		return nil, fmt.Errorf("load spec defaults catalog: %w", err)
	}
	if catalog.Specs == nil {
		return nil, fmt.Errorf("load spec defaults catalog: missing specs")
	}
	return &catalog, nil
}

func (c *SpecDefaultsCatalog) ForSpec(spec int32) (*SpecDefaults, error) {
	if c == nil {
		return nil, fmt.Errorf("spec defaults catalog is nil")
	}
	def, ok := c.Specs[strconv.Itoa(int(spec))]
	if !ok {
		return nil, fmt.Errorf("no defaults for spec %d", spec)
	}
	return &def, nil
}

func (d *SpecDefaults) Rotation(name string) (*proto.APLRotation, error) {
	if d == nil {
		return nil, fmt.Errorf("spec defaults are nil")
	}
	raw, ok := d.Rotations[name]
	if !ok {
		return nil, fmt.Errorf("rotation %q not found for spec %d", name, d.Spec)
	}
	rotation := &proto.APLRotation{}
	if err := protojson.Unmarshal(raw, rotation); err != nil {
		return nil, fmt.Errorf("unmarshal rotation %q for spec %d: %w", name, d.Spec, err)
	}
	return rotation, nil
}
