package dailies

import "strings"

type TaskSpec struct {
	Key            string   `json:"key"`
	TaskName       string   `json:"task_name"`
	Entry          string   `json:"entry"`
	Summary        string   `json:"summary"`
	DefaultEnabled bool     `json:"default_enabled"`
	ZeroStamina    bool     `json:"zero_stamina"`
	Aliases        []string `json:"aliases"`
}

var BuiltinTasks = []TaskSpec{
	{Key: "mail", TaskName: "ClaimMail", Entry: "SP_ClaimMail", Summary: "Claim unread mail attachments (never deletes)", DefaultEnabled: true, ZeroStamina: true, Aliases: []string{"mail", "claimmail", "sp_claimmail"}},
	{Key: "estate", TaskName: "ClaimEstate", Entry: "SP_ClaimEstate", Summary: "Collect Estate daily income (0 stamina)", DefaultEnabled: true, ZeroStamina: true, Aliases: []string{"estate", "claimestate", "sp_claimestate"}},
	{Key: "newspaper", TaskName: "PublishNewspaper", Entry: "SP_PublishNewspaper", Summary: "Publish daily newspaper for free Silver Coins", DefaultEnabled: true, ZeroStamina: true, Aliases: []string{"newspaper", "telegraph", "publishnewspaper", "sp_publishnewspaper"}},
	{Key: "gifting", TaskName: "GiftAccomplices", Entry: "SP_GiftAccomplices", Summary: "Opt-in daily Accomplices gifting (+20 Roam activity)", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"gifting", "gift", "giftaccomplices", "sp_giftaccomplices"}},
	{Key: "milestones", TaskName: "ClaimMilestones", Entry: "SP_ClaimMilestones", Summary: "Claim District Exploration, Stage Plan, and Achievements", DefaultEnabled: true, ZeroStamina: true, Aliases: []string{"milestones", "claimmilestones", "sp_claimmilestones"}},
	{Key: "tradeport", TaskName: "TradePortBuy", Entry: "SP_TradePortBuy", Summary: "Opt-in Silver Coin Trade Port whitelist exchange", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"tradeport", "tradeportbuy", "sp_tradeportbuy"}},
	{Key: "todo", TaskName: "ClaimTodo", Entry: "SP_ClaimTodo", Summary: "Claim Roam active tasks and 20-100 milestones", DefaultEnabled: true, ZeroStamina: true, Aliases: []string{"todo", "claimtodo", "sp_claimtodo"}},
	{Key: "pass", TaskName: "ClaimPass", Entry: "SP_ClaimPass", Summary: "Claim free Detective Pass chronicles and rewards", DefaultEnabled: true, ZeroStamina: true, Aliases: []string{"pass", "claimpass", "sp_claimpass"}},
	{Key: "events", TaskName: "ClaimEvents", Entry: "SP_ClaimEvents", Summary: "Opt-in limited-time event check-ins", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"events", "claimevents", "sp_claimevents"}},
	{Key: "bounties", TaskName: "RunBounties", Entry: "SP_RunBounties", Summary: "Zero-stamina daily Bounties loop", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"bounties", "bounty", "runbounties", "sp_runbounties"}},
	{Key: "hilbert", TaskName: "RunHilbert", Entry: "SP_RunHilbert", Summary: "Zero-stamina Hilbert Hotel roguelike rooms", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"hilbert", "runhilbert", "sp_runhilbert"}},
	{Key: "stamina", TaskName: "CombatStamina", Entry: "SP_ClaimStamina", Summary: "Opt-in stamina trials (requires explicit opt-in)", DefaultEnabled: false, ZeroStamina: false, Aliases: []string{"stamina", "combat", "combatstamina", "sp_claimstamina"}},
}

func LookupTask(nameOrAlias string) (TaskSpec, bool) {
	norm := strings.ToLower(strings.TrimSpace(nameOrAlias))
	norm = strings.ReplaceAll(norm, "-", "_")
	for _, spec := range BuiltinTasks {
		if strings.ToLower(spec.Key) == norm || strings.ToLower(spec.TaskName) == norm {
			return spec, true
		}
		for _, al := range spec.Aliases {
			if al == norm {
				return spec, true
			}
		}
	}
	switch norm {
	case "startgame", "start":
		return TaskSpec{Key: "start", TaskName: "StartGame", Entry: "SP_StartGame", Summary: "Enter main world from title screen", DefaultEnabled: true, ZeroStamina: true}, true
	case "closegame", "close":
		return TaskSpec{Key: "close", TaskName: "CloseGame", Entry: "SP_CloseGame", Summary: "Gracefully close game client", DefaultEnabled: false, ZeroStamina: true}, true
	case "returnmainworld", "return_world", "home":
		return TaskSpec{Key: "return_world", TaskName: "ReturnMainWorld", Entry: "SP_EnsureMainWorld", Summary: "Return to /world/idle", DefaultEnabled: false, ZeroStamina: true}, true
	}
	return TaskSpec{}, false
}
