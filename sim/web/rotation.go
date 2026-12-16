package main

import (
	"fmt"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// ResolveRotation picks the spec's default APL rotation for the given profile
// using the same rules as the web UI's autoRotation generators.
func ResolveRotation(def *SpecDefaults, profile *proto.IndividualSimSettings) (*proto.APLRotation, error) {
	if def == nil {
		return nil, fmt.Errorf("spec defaults are nil")
	}
	if def.Directory == "" {
		return nil, fmt.Errorf("spec defaults directory is empty")
	}
	if profile == nil || profile.Player == nil {
		return nil, fmt.Errorf("profile player is nil")
	}

	player := profile.Player
	talents := player.TalentsString
	tree := TalentTree(talents)

	targets := 1
	if profile.Encounter != nil && len(profile.Encounter.Targets) > 0 {
		targets = len(profile.Encounter.Targets)
	}

	switch def.Directory {
	case "balance_druid":
		return def.Rotation("P3")
	case "deathknight":
		switch tree {
		case 0:
			if targets > 5 {
				return def.Rotation("Blood Pesti AOE")
			}
			return def.Rotation("Blood DPS")
		case 1:
			points := TalentTreePoints(talents)
			if points[0] > points[2] {
				return def.Rotation("Frost BL Pesti")
			}
			return def.Rotation("Frost UH Pesti")
		default:
			if targets > 1 {
				return def.Rotation("Unholy DND AOE")
			}
			if item, ok := lookupCoreItem(mainHandItemID(player)); ok && item.HandType == proto.HandType_HandTypeTwoHand {
				return def.Rotation("Unholy 2H SS")
			}
			return def.Rotation("Unholy DW SS")
		}
	case "elemental_shaman":
		return def.Rotation("Default")
	case "enhancement_shaman":
		if hasT9FourPiece(player) {
			return def.Rotation("Phase 3")
		}
		imbue := player.GetEnhancementShaman().GetOptions().GetImbueMh()
		if imbue == proto.ShamanImbue_FlametongueWeapon || imbue == proto.ShamanImbue_FlametongueWeaponDownrank {
			mhID := mainHandItemID(player) % 10_000_000
			if mhID == 131004 || mhID == 315008 {
				return def.Rotation("P2 Doomhammer FT")
			}
			return def.Rotation("Default FT")
		}
		return def.Rotation("Default WF")
	case "feral_druid", "feral_tank_druid":
		return def.Rotation("APL Default")
	case "healing_priest":
		if tree == 0 {
			return def.Rotation("Disc")
		}
		return def.Rotation("Holy")
	case "holy_paladin", "restoration_druid", "restoration_shaman":
		return &proto.APLRotation{}, nil
	case "hunter":
		if targets >= 4 {
			return def.Rotation("AOE")
		}
		switch tree {
		case 0:
			return def.Rotation("BM")
		case 1:
			return def.Rotation("MM")
		default:
			return def.Rotation("SV")
		}
	case "mage":
		if targets > 3 {
			switch tree {
			case 0:
				return def.Rotation("Arcane AOE")
			case 1:
				return def.Rotation("Fire AOE")
			default:
				return def.Rotation("Frost AOE")
			}
		}
		switch tree {
		case 0:
			return def.Rotation("Arcane")
		case 1:
			if talentRank(talents, 2, 3) > 0 {
				return def.Rotation("Frostfire")
			}
			return def.Rotation("Fire")
		default:
			return def.Rotation("Frost")
		}
	case "protection_paladin":
		return def.Rotation("Default (969)")
	case "protection_warrior":
		return def.Rotation("Default APL")
	case "retribution_paladin":
		return def.Rotation("Default")
	case "rogue":
		if targets >= 5 {
			return def.Rotation("Fan AOE")
		}
		switch tree {
		case 0:
			return def.Rotation("Mutilate w/ Expose")
		case 1:
			return def.Rotation("Combat w/ Expose")
		default:
			return def.Rotation("Mutilate w/ Expose")
		}
	case "shadow_priest":
		switch {
		case targets > 4:
			return def.Rotation("AOE (4+ targets)")
		case targets > 1:
			return def.Rotation("AOE (2 to 4 targets)")
		default:
			return def.Rotation("Default")
		}
	case "smite_priest":
		return def.Rotation("Default")
	case "tank_deathknight":
		return def.Rotation("Blood Icy Touch")
	case "warlock":
		switch tree {
		case 0:
			return def.Rotation("Affliction")
		case 1:
			return def.Rotation("Demo")
		default:
			return def.Rotation("Destro")
		}
	case "warrior":
		if tree == 0 {
			return def.Rotation("Arms + Sunder")
		}
		return def.Rotation("Fury + Sunder")
	default:
		return nil, fmt.Errorf("unsupported spec directory %q", def.Directory)
	}
}

func equipmentItemSpec(player *proto.Player, slot proto.ItemSlot) *proto.ItemSpec {
	if player == nil || player.Equipment == nil {
		return nil
	}
	idx := int(slot)
	if idx < 0 || idx >= len(player.Equipment.Items) {
		return nil
	}
	return player.Equipment.Items[idx]
}

func mainHandItemID(player *proto.Player) int32 {
	if item := equipmentItemSpec(player, proto.ItemSlot_ItemSlotMainHand); item != nil {
		return item.Id
	}
	return 0
}

func lookupCoreItem(id int32) (core.Item, bool) {
	if id == 0 {
		return core.Item{}, false
	}
	if item, ok := core.ItemsByID[id]; ok {
		return item, true
	}
	if id >= 10_000_000 {
		if item, ok := core.ItemsByID[id%10_000_000]; ok {
			return item, true
		}
	}
	return core.Item{}, false
}

func hasT9FourPiece(player *proto.Player) bool {
	if player == nil || player.Equipment == nil {
		return false
	}
	counts := map[string]int{}
	for _, itemSpec := range player.Equipment.Items {
		if itemSpec == nil || itemSpec.Id == 0 {
			continue
		}
		item, ok := lookupCoreItem(itemSpec.Id)
		if !ok {
			continue
		}
		key := t9SetKey(item.SetName)
		if key == "" {
			continue
		}
		counts[key]++
		if counts[key] >= 4 {
			return true
		}
	}
	return false
}

func t9SetKey(setName string) string {
	switch setName {
	case "Triumphant Nobundo's Battlegear", "Nobundo's Battlegear":
		return "nobundo"
	case "Triumphant Thrall's Battlegear", "Thrall's Battlegear":
		return "thrall"
	default:
		return ""
	}
}
