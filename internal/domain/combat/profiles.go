package combat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

type ArchetypeSpec struct {
	ID                   string  `json:"id"`
	Label                string  `json:"label"`
	MinFieldS            float64 `json:"min_field_s"`
	MaxFieldS            float64 `json:"max_field_s"`
	BuffIntervalS        float64 `json:"buff_interval_s"`
	SkillPriority        string  `json:"skill_priority"`
	UltPriority          string  `json:"ult_priority"`
	EmergencyHPThreshold float64 `json:"emergency_hp_threshold"`
}

type CharacterNames struct {
	ZHCN    string   `json:"zh_cn"`
	ENUS    string   `json:"en_us"`
	Aliases []string `json:"aliases"`
}

type CharacterMotion struct {
	BodyType   string  `json:"body_type"`
	SpeedScale float64 `json:"speed_scale"`
}

type CharacterCombat struct {
	Role               string  `json:"role"`
	Element            string  `json:"element"`
	Rarity             int     `json:"rarity"`
	CarryPriority      int     `json:"carry_priority"`
	Archetype          string  `json:"archetype"`
	SkillPriority      string  `json:"skill_priority"`
	UltPriority        string  `json:"ult_priority"`
	UltMechanic        string  `json:"ult_mechanic"`
	UltStanceDurationS float64 `json:"ult_stance_duration_s"`
	UltFinisherDelayS  float64 `json:"ult_finisher_delay_s"`
	UltCooldownS       float64 `json:"ult_cooldown_s"`
	PreferOnFieldSec   float64 `json:"prefer_on_field_sec"`
	BuffIntervalS      float64 `json:"buff_interval_s"`
	SimplifiedFriendly bool    `json:"simplified_friendly"`
}

type CharacterGifting struct {
	PreferredTags []string `json:"preferred_tags"`
	ResidentHint  bool     `json:"resident_hint"`
	Priority      int      `json:"priority"`
}

type CharacterProgression struct {
	TrialCategory string   `json:"trial_category"`
	TrialStage    string   `json:"trial_stage"`
	MaterialTags  []string `json:"material_tags"`
}

// CharacterProfile is the unified per-character record loaded from data/characters/profiles.json.
type CharacterProfile struct {
	ID          string               `json:"id"`
	Names       CharacterNames       `json:"names"`
	Avatars     []string             `json:"avatars"`
	Motion      CharacterMotion      `json:"motion"`
	Combat      CharacterCombat      `json:"combat"`
	Gifting     CharacterGifting     `json:"gifting"`
	Progression CharacterProgression `json:"progression"`
}

type ProfileRegistry struct {
	Archetypes []ArchetypeSpec
	Characters []CharacterProfile
	archByID   map[string]ArchetypeSpec
}

type archetypeFile struct {
	Archetypes []ArchetypeSpec `json:"archetypes"`
}

type characterFile struct {
	Characters []CharacterProfile `json:"characters"`
}

// LoadProfiles loads unified data/characters/profiles.json and data/combat/profiles/archetypes.json.
func LoadProfiles(dataDir string) (*ProfileRegistry, error) {
	archRaw, err := os.ReadFile(filepath.Join(dataDir, "combat", "profiles", "archetypes.json"))
	if err != nil {
		return nil, contract.WrapFault(contract.ErrResourceInvalid, "read combat archetypes.json", err)
	}
	charRaw, err := os.ReadFile(filepath.Join(dataDir, "characters", "profiles.json"))
	if err != nil {
		return nil, contract.WrapFault(contract.ErrResourceInvalid, "read characters/profiles.json", err)
	}
	var af archetypeFile
	if err := json.Unmarshal(archRaw, &af); err != nil {
		return nil, contract.WrapFault(contract.ErrResourceInvalid, "parse combat archetypes.json", err)
	}
	var cf characterFile
	if err := json.Unmarshal(charRaw, &cf); err != nil {
		return nil, contract.WrapFault(contract.ErrResourceInvalid, "parse characters/profiles.json", err)
	}
	reg := &ProfileRegistry{
		Archetypes: af.Archetypes,
		Characters: cf.Characters,
		archByID:   make(map[string]ArchetypeSpec, len(af.Archetypes)),
	}
	for _, a := range af.Archetypes {
		reg.archByID[strings.ToLower(a.ID)] = a
	}
	return reg, nil
}

func (r *ProfileRegistry) FindCharacter(idOrAlias string) (CharacterProfile, bool) {
	if r == nil {
		return CharacterProfile{}, false
	}
	trimmed := strings.TrimSpace(idOrAlias)
	q := strings.ToLower(trimmed)
	if q == "" {
		return CharacterProfile{}, false
	}
	for _, ch := range r.Characters {
		if strings.ToLower(ch.ID) == q || strings.ToLower(ch.Names.ENUS) == q || ch.Names.ZHCN == trimmed {
			return ch, true
		}
		for _, al := range ch.Names.Aliases {
			if strings.ToLower(al) == q || al == trimmed {
				return ch, true
			}
		}
	}
	return CharacterProfile{}, false
}

// CarryPriorities returns a char_id -> carry_priority map for c3.AnalyzeSquad.
func (r *ProfileRegistry) CarryPriorities() map[string]int {
	if r == nil {
		return nil
	}
	out := make(map[string]int, len(r.Characters))
	for _, ch := range r.Characters {
		out[ch.ID] = ch.Combat.CarryPriority
	}
	return out
}

// BuildSquadRoles converts up to 4 character IDs or archetype names into ordered c3.SquadSlotRole entries.
func (r *ProfileRegistry) BuildSquadRoles(ids []string) []c3.SquadSlotRole {
	if r == nil || len(ids) == 0 {
		return nil
	}
	out := make([]c3.SquadSlotRole, 0, len(ids))
	for i, raw := range ids {
		slot := i + 1
		role := c3.SquadSlotRole{Slot: slot}
		if ch, ok := r.FindCharacter(raw); ok {
			role.CharacterID = ch.ID
			role.Archetype = ch.Combat.Archetype
			role.MinFieldS = ch.Combat.PreferOnFieldSec
			role.BuffIntervalS = ch.Combat.BuffIntervalS
			role.UltMechanic = c3.UltMechanic(ch.Combat.UltMechanic)
			role.UltStanceDurationS = ch.Combat.UltStanceDurationS
			role.UltFinisherDelayS = ch.Combat.UltFinisherDelayS
			role.UltCooldownS = ch.Combat.UltCooldownS
			if arch, has := r.archByID[strings.ToLower(ch.Combat.Archetype)]; has {
				if role.MinFieldS <= 0 {
					role.MinFieldS = arch.MinFieldS
				}
				if role.BuffIntervalS <= 0 {
					role.BuffIntervalS = arch.BuffIntervalS
				}
			}
		} else if arch, has := r.archByID[strings.ToLower(strings.TrimSpace(raw))]; has {
			role.Archetype = arch.ID
			role.MinFieldS = arch.MinFieldS
			role.BuffIntervalS = arch.BuffIntervalS
		} else {
			continue
		}
		out = append(out, role)
	}
	return out
}

// FirstSustainSlot returns the 1-based slot of the first sustain/shielder in roles, or 0 if none.
func FirstSustainSlot(roles []c3.SquadSlotRole) int {
	for _, r := range roles {
		if r.Archetype == "sustain" {
			return r.Slot
		}
	}
	return 0
}
