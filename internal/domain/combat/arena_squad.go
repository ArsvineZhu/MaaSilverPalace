package combat

import (
	"image"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func maybeDetectSquad(eng *vision.Engine, img *image.RGBA, matcher *vision.AvatarMatcher, reg *ProfileRegistry, lay c3.Layout, arenaUI ArenaUISpec, p *RunParams, squadRoles *[]c3.SquadSlotRole, mainDPSCharID *string) {
	if matcher == nil {
		return
	}
	if !hasAnyTermAt(eng, img, arenaUI.ROIs["world_hud"], contract.AnchorRight, arenaUI.Keywords("world_idle")) &&
		!hasAnyTermAt(eng, img, arenaUI.ROIs["combat_hud"], contract.AnchorRight, arenaUI.Keywords("combat_active")) {
		return
	}
	matches := c3.ScanSquadWheel(img, matcher, lay)
	var prios map[string]int
	if reg != nil {
		prios = reg.CarryPriorities()
	}
	plan := c3.AnalyzeSquad(matches, prios)
	if p.MainDPSSlot <= 0 && plan.MainDPSSlot >= 1 && plan.MainDPSSlot <= 4 {
		p.MainDPSSlot = plan.MainDPSSlot
	}
	if p.MainDPSSlot >= 1 && p.MainDPSSlot <= 4 && matches[p.MainDPSSlot-1].Hit {
		*mainDPSCharID = matches[p.MainDPSSlot-1].CharID
	} else if plan.MainDPSCharID != "" {
		*mainDPSCharID = plan.MainDPSCharID
	}
	var slots4 [4]string
	hitCnt := 0
	for i, m := range matches {
		if i < 4 && m.Hit && m.CharID != "" {
			slots4[i] = m.CharID
			hitCnt++
		}
	}
	if eng != nil && eng.Session() != nil && eng.Session().Paths().UserDataDir != "" {
		store := platform.NewLocalStateStore(eng.Session().Paths().UserDataDir)
		if hitCnt == 4 {
			_ = store.SetConfirmedTeam(slots4, p.MainDPSSlot)
		} else if st, lErr := store.Load(); lErr == nil && st.ConfirmedTeam.Slots[0] != "" {
			slots4 = st.ConfirmedTeam.Slots
			hitCnt = 4
		}
	}
	if len(*squadRoles) == 0 && reg != nil {
		ids := make([]string, 0, 4)
		for _, id := range slots4 {
			if id != "" {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			*squadRoles = reg.BuildSquadRoles(ids)
			if p.LowHPSwapSlot <= 0 {
				p.LowHPSwapSlot = FirstSustainSlot(*squadRoles)
			}
		}
	}
}
