package c3

import (
	"encoding/json"
	"image"
	"math"
	"os"
	"path/filepath"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// SquadPlan captures the recognized 4-slot party on the combat radial wheel and the chosen Main DPS.
type SquadPlan struct {
	Slots         [4]vision.AvatarMatch
	ActiveCharID  string
	MainDPSSlot   int
	MainDPSCharID string
}

// ScanSquadWheel identifies all 4 portraits on the bottom-left combat radial wheel using AvatarMatcher.
func ScanSquadWheel(img *image.RGBA, matcher *vision.AvatarMatcher, layout Layout) [4]vision.AvatarMatch {
	var out [4]vision.AvatarMatch
	if img == nil || matcher == nil {
		return out
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	refW := max(layout.ReferenceResolution[0], 1280)
	refH := max(layout.ReferenceResolution[1], 720)
	scaleX, scaleY := float64(w)/float64(refW), float64(h)/float64(refH)
	circles := layout.CombatHUD.RadialCircles
	defaultRadii := [4]int{25, 21, 21, 21}
	for i := range 4 {
		cx, cy, r := circles[i][0], circles[i][1], circles[i][2]
		if cx <= 0 && cy <= 0 {
			cx, cy = layout.CombatHUD.RadialSlots[i][0], layout.CombatHUD.RadialSlots[i][1]
		}
		if r <= 0 {
			r = defaultRadii[i]
		}
		if cx <= 0 || cy <= 0 {
			continue
		}
		sx := int(math.Round(float64(cx) * scaleX))
		sy := int(math.Round(float64(cy) * scaleY))
		sr := max(int(math.Round(float64(r)*scaleY)), 8)
		out[i] = matcher.MatchCircle(img, sx, sy, sr)
	}
	return out
}

// MatchActivePortrait identifies only the top active-character circle (index 0) on the radial wheel (<1ms).
func MatchActivePortrait(img *image.RGBA, matcher *vision.AvatarMatcher, layout Layout) vision.AvatarMatch {
	if img == nil || matcher == nil {
		return vision.AvatarMatch{}
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	refW := max(layout.ReferenceResolution[0], 1280)
	refH := max(layout.ReferenceResolution[1], 720)
	cx, cy, r := layout.CombatHUD.RadialCircles[0][0], layout.CombatHUD.RadialCircles[0][1], layout.CombatHUD.RadialCircles[0][2]
	if cx <= 0 && cy <= 0 {
		cx, cy = layout.CombatHUD.RadialSlots[0][0], layout.CombatHUD.RadialSlots[0][1]
	}
	if r <= 0 {
		r = 25
	}
	if cx <= 0 || cy <= 0 {
		return vision.AvatarMatch{}
	}
	sx := int(math.Round(float64(cx) * float64(w) / float64(refW)))
	sy := int(math.Round(float64(cy) * float64(h) / float64(refH)))
	sr := max(int(math.Round(float64(r)*float64(h)/float64(refH))), 8)
	return matcher.MatchCircle(img, sx, sy, sr)
}

// AnalyzeSquad selects the active character (slot 1) and highest carry_priority MainDPSSlot (1..4).
func AnalyzeSquad(matches [4]vision.AvatarMatch, priorities map[string]int) SquadPlan {
	plan := SquadPlan{Slots: matches, MainDPSSlot: 1}
	if matches[0].Hit {
		plan.ActiveCharID = matches[0].CharID
	}
	bestPrio := -1
	for i, m := range matches {
		if !m.Hit || m.CharID == "" {
			continue
		}
		prio := priorities[m.CharID]
		if prio > bestPrio {
			bestPrio = prio
			plan.MainDPSSlot = i + 1
			plan.MainDPSCharID = m.CharID
		}
	}
	return plan
}

// LoadCharacterUltRoles reads per-character ult mechanics from data/characters/profiles.json
// so any L3 combat caller (trials, bounties, hilbert) shares two-stage stance rules without cross-imports.
func LoadCharacterUltRoles(dataDir string) map[string]SquadSlotRole {
	out := map[string]SquadSlotRole{}
	raw, err := os.ReadFile(filepath.Join(dataDir, "characters", "profiles.json"))
	if err != nil {
		return out
	}
	var doc struct {
		Characters []struct {
			ID     string `json:"id"`
			Combat struct {
				Archetype          string  `json:"archetype"`
				PreferOnFieldSec   float64 `json:"prefer_on_field_sec"`
				BuffIntervalS      float64 `json:"buff_interval_s"`
				UltMechanic        string  `json:"ult_mechanic"`
				UltStanceDurationS float64 `json:"ult_stance_duration_s"`
				UltFinisherDelayS  float64 `json:"ult_finisher_delay_s"`
				UltCooldownS       float64 `json:"ult_cooldown_s"`
			} `json:"combat"`
		} `json:"characters"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return out
	}
	for _, ch := range doc.Characters {
		out[ch.ID] = SquadSlotRole{
			CharacterID:        ch.ID,
			Archetype:          ch.Combat.Archetype,
			MinFieldS:          ch.Combat.PreferOnFieldSec,
			BuffIntervalS:      ch.Combat.BuffIntervalS,
			UltMechanic:        UltMechanic(ch.Combat.UltMechanic),
			UltStanceDurationS: ch.Combat.UltStanceDurationS,
			UltFinisherDelayS:  ch.Combat.UltFinisherDelayS,
			UltCooldownS:       ch.Combat.UltCooldownS,
		}
	}
	return out
}

// RolesFromWheelMatches builds ordered SquadSlotRole entries from 4 wheel matches + profile metadata.
func RolesFromWheelMatches(matches [4]vision.AvatarMatch, byID map[string]SquadSlotRole) []SquadSlotRole {
	out := make([]SquadSlotRole, 0, 4)
	for i, m := range matches {
		if !m.Hit || m.CharID == "" {
			continue
		}
		role := byID[m.CharID]
		role.Slot = i + 1
		role.CharacterID = m.CharID
		out = append(out, role)
	}
	return out
}
