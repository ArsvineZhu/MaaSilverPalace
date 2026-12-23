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

type CharacterProfile struct {
	ID            string   `json:"id"`
	NameZH        string   `json:"name_zh"`
	NameEN        string   `json:"name_en"`
	Element       string   `json:"element"`
	Archetype     string   `json:"archetype"`
	Aliases       []string `json:"aliases"`
	PreferredMode string   `json:"preferred_mode"`
	MinFieldS     float64  `json:"min_field_s"`
	BuffIntervalS float64  `json:"buff_interval_s"`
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

// LoadProfiles loads data/combat/profiles/{archetypes,characters}.json.
func LoadProfiles(dataDir string) (*ProfileRegistry, error) {
	archRaw, err := os.ReadFile(filepath.Join(dataDir, "combat", "profiles", "archetypes.json"))
	if err != nil {
		return nil, contract.WrapFault(contract.ErrResourceInvalid, "read combat archetypes.json", err)
	}
	charRaw, err := os.ReadFile(filepath.Join(dataDir, "combat", "profiles", "characters.json"))
	if err != nil {
		return nil, contract.WrapFault(contract.ErrResourceInvalid, "read combat characters.json", err)
	}
	var af archetypeFile
	if err := json.Unmarshal(archRaw, &af); err != nil {
		return nil, contract.WrapFault(contract.ErrResourceInvalid, "parse combat archetypes.json", err)
	}
	var cf characterFile
	if err := json.Unmarshal(charRaw, &cf); err != nil {
		return nil, contract.WrapFault(contract.ErrResourceInvalid, "parse combat characters.json", err)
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
	q := strings.ToLower(strings.TrimSpace(idOrAlias))
	if q == "" {
		return CharacterProfile{}, false
	}
	for _, ch := range r.Characters {
		if strings.ToLower(ch.ID) == q || strings.ToLower(ch.NameEN) == q || ch.NameZH == strings.TrimSpace(idOrAlias) {
			return ch, true
		}
		for _, al := range ch.Aliases {
			if strings.ToLower(al) == q {
				return ch, true
			}
		}
	}
	return CharacterProfile{}, false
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
			role.Archetype = ch.Archetype
			role.MinFieldS = ch.MinFieldS
			role.BuffIntervalS = ch.BuffIntervalS
			if arch, has := r.archByID[strings.ToLower(ch.Archetype)]; has {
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
