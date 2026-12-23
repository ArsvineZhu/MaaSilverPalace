package ariadne

import "strings"

type StateURI string

const (
	URIBlank                StateURI = "about:blank"
	URIOverlayRefillTrap    StateURI = "sp://overlay/refill_trap"
	URIOverlayReward        StateURI = "sp://overlay/reward"
	URIBootLogin            StateURI = "sp://boot/login"
	URIBootBilibiliLogin    StateURI = "sp://boot/bilibili_login"
	URIBootLoading          StateURI = "sp://boot/loading"
	URIBootMonthlyCard      StateURI = "sp://boot/monthly_card"
	URIWorldIdle            StateURI = "sp://world/idle"
	URIMenuRootP1           StateURI = "sp://menu/root/p1"
	URIMenuRootP2           StateURI = "sp://menu/root/p2"
	URIMenuSettings         StateURI = "sp://menu/settings"
	URIMenuMail             StateURI = "sp://menu/mail"
	URIMenuTodo             StateURI = "sp://menu/todo"
	URIMenuCityTrends       StateURI = "sp://menu/city_trends"
	URIMenuUniversalAffairs StateURI = "sp://menu/universal_affairs"
	URIMenuDetectivePass    StateURI = "sp://menu/detective_pass"
	URIMenuEstate           StateURI = "sp://menu/estate"
	URIMenuEvents           StateURI = "sp://menu/events"
	URIMenuMapPin           StateURI = "sp://menu/map_pin"
	URICombatTrialMenu      StateURI = "sp://combat/trial_menu"
	URICombatArena          StateURI = "sp://combat/arena"
	URIMinigameCoffee       StateURI = "sp://minigame/coffeehouse"
	URIMinigameSG           StateURI = "sp://minigame/scarlet_gambit"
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
