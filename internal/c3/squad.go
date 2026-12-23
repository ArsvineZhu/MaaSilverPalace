package c3

import (
	"image"
	"math"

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
