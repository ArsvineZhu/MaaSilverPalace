package ariadne

import "strings"

type StateURI string

const (
	URIBlank                     StateURI = "about:blank"
	URIOverlayRefillTrap         StateURI = "sp://overlay/refill_trap"
	URIOverlayRefillModal        StateURI = "sp://overlay/refill_modal"
	URIOverlayNoStaminaPrompt    StateURI = "sp://overlay/no_stamina_prompt"
	URIOverlayReward             StateURI = "sp://overlay/reward"
	URIBootLogin                 StateURI = "sp://boot/login"
	URIBootBilibiliLogin         StateURI = "sp://boot/bilibili_login"
	URIBootLoading               StateURI = "sp://boot/loading"
	URIBootMonthlyCard           StateURI = "sp://boot/monthly_card"
	URIWorldIdle                 StateURI = "sp://world/idle"
	URIMenuRootP1                StateURI = "sp://menu/root/p1"
	URIMenuRootP2                StateURI = "sp://menu/root/p2"
	URIMenuSettings              StateURI = "sp://menu/settings"
	URIMenuMail                  StateURI = "sp://menu/mail"
	URIMenuTodo                  StateURI = "sp://menu/todo"
	URIMenuCityTrends            StateURI = "sp://menu/city_trends"
	URIMenuUniversalAffairs      StateURI = "sp://menu/universal_affairs"
	URIMenuDetectivePass         StateURI = "sp://menu/detective_pass"
	URIMenuEstate                StateURI = "sp://menu/estate"
	URIMenuEvents                StateURI = "sp://menu/events"
	URIMenuMapPin                StateURI = "sp://menu/map_pin"
	URICombatTrialMenu           StateURI = "sp://combat/trial_menu"
	URICombatArena               StateURI = "sp://combat/arena"
	URICombatVictory             StateURI = "sp://combat/victory"
	URICombatClaimModal          StateURI = "sp://combat/claim_modal"
	URIMinigameCoffee            StateURI = "sp://minigame/coffeehouse"
	URIMinigameCoffeeSettlement  StateURI = "sp://minigame/coffeehouse/settlement"
	URIMinigameSG                StateURI = "sp://minigame/scarlet_gambit"
	URIMinigameSGLevelSelect     StateURI = "sp://minigame/scarlet_gambit/level_select"
	URIMinigameHilbertLobby      StateURI = "sp://minigame/hilbert/lobby"
	URIMinigameHilbertTierSelect StateURI = "sp://minigame/hilbert/tier_select"
	URIMinigameHilbertPause      StateURI = "sp://minigame/hilbert/pause"
	URIMinigameHilbertExitConf   StateURI = "sp://minigame/hilbert/exit_confirm"
	URIMinigameHilbertDefeat     StateURI = "sp://minigame/hilbert/defeat"
	URIMinigameHilbertSettlement StateURI = "sp://minigame/hilbert/settlement"
	URIUnknown                   StateURI = "sp://unknown"
	URIMapWorld                  StateURI = "sp://map/world"
	URIMapPinDrawer              StateURI = "sp://map/pin_drawer"
	URIMapDisambig               StateURI = "sp://map/disambig"
	URICombatPause               StateURI = "sp://combat/pause"
	URICombatExitConfirm         StateURI = "sp://combat/exit_confirm"
	URITrialsTierSelect          StateURI = "sp://combat/tier_select"
	URIMenuNewspaper             StateURI = "sp://menu/newspaper"
	URIMenuAccomplices           StateURI = "sp://menu/accomplices"
	URIMenuAccompliceGift        StateURI = "sp://menu/accomplice_gift"
	URIMenuExploration           StateURI = "sp://menu/exploration"
	URIMenuStagePlan             StateURI = "sp://menu/stage_plan"
	URIMenuAchievements          StateURI = "sp://menu/achievements"
	URIMenuTradePort             StateURI = "sp://menu/trade_port"
	URIMenuBounties              StateURI = "sp://menu/bounties"
	URIMenuBountiesPosterWall    StateURI = "sp://menu/bounties/poster_wall"
	URIMenuBountiesCard          StateURI = "sp://menu/bounties/card"
)

// Split extracts the base URI and optional "@spot" spatial qualifier (e.g. "sp://world/idle@coffeehouse").
func (u StateURI) Split() (StateURI, string) {
	raw := string(u)
	base, spot, has := strings.Cut(raw, "@")
	if !has {
		return u, ""
	}
	return StateURI(base), spot
}

func (u StateURI) Base() StateURI {
	b, _ := u.Split()
	return b
}

func (u StateURI) Spot() string {
	_, s := u.Split()
	return s
}

func (u StateURI) Valid() bool {
	s := string(u.Base())
	return s == string(URIBlank) || strings.HasPrefix(s, "sp://")
}
