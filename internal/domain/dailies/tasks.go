package dailies

import "slices"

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

// BuiltinTasks mirrors the user-facing tasks imported by assets/interface.json
// without importing L4 internal/catalog (AG-01).
var BuiltinTasks = []TaskSpec{
	{Key: "camera_calibration", TaskName: "CameraCalibration", Entry: "Camera_CalibrationStart", Summary: "Measure and save the camera turn rate in the open world", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"camera", "calibrate"}},
	{Key: "start", TaskName: "StartGame", Entry: "StartGame_Start", Summary: "Enter main world from title screen", DefaultEnabled: true, ZeroStamina: true, Aliases: []string{"startgame", "start"}},
	{Key: "mail", TaskName: "ClaimMail", Entry: "ClaimMail_Start", Summary: "Claim unread mail attachments (never deletes)", DefaultEnabled: true, ZeroStamina: true, Aliases: []string{"mail", "claimmail"}},
	{Key: "estate", TaskName: "ClaimEstate", Entry: "ClaimEstate_Start", Summary: "Collect Estate daily income (0 stamina)", DefaultEnabled: true, ZeroStamina: true, Aliases: []string{"estate", "claimestate"}},
	{Key: "newspaper", TaskName: "PublishNewspaper", Entry: "PublishNewspaper_Start", Summary: "Publish daily newspaper for free Silver Coins", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"newspaper", "telegraph", "publishnewspaper"}},
	{Key: "gifting", TaskName: "GiftAccomplices", Entry: "GiftAccomplices_Start", Summary: "Opt-in daily Accomplices gifting (+20 Roam activity)", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"gifting", "gift", "giftaccomplices"}},
	{Key: "milestones", TaskName: "ClaimMilestones", Entry: "ClaimMilestones_Start", Summary: "Claim District Exploration, Stage Plan, and Achievements", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"milestones", "claimmilestones"}},
	{Key: "tradeport", TaskName: "TradePortBuy", Entry: "TradePortBuy_Start", Summary: "Opt-in Silver Coin Trade Port whitelist exchange", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"tradeport", "tradeportbuy"}},
	{Key: "scarlet_gambit", TaskName: "ScarletGambit", Entry: "ScarletGambit_Start", Summary: "Scarlet Gambit minigame automation", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"sg", "scarlet"}},
	{Key: "coffeehouse", TaskName: "Coffeehouse", Entry: "Coffeehouse_Start", Summary: "Coffeehouse minigame automation", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"coffee"}},
	{Key: "stamina", TaskName: "CombatStamina", Entry: "CombatStamina_Start", Summary: "Opt-in stamina trials (requires explicit opt-in)", DefaultEnabled: false, ZeroStamina: false, Aliases: []string{"stamina", "combat", "combatstamina"}},
	{Key: "bounties", TaskName: "RunBounties", Entry: "RunBounties_Start", Summary: "Zero-stamina daily Bounties loop", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"bounties", "bounty", "runbounties"}},
	{Key: "hilbert", TaskName: "RunHilbert", Entry: "RunHilbert_Start", Summary: "Zero-stamina Hilbert Hotel roguelike rooms", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"hilbert", "runhilbert"}},
	{Key: "todo", TaskName: "ClaimTodo", Entry: "ClaimTodo_Start", Summary: "Claim City Roaming tasks/milestones and Truthfinder's Warrant rewards", DefaultEnabled: true, ZeroStamina: true, Aliases: []string{"todo", "claimtodo", "pass", "claimpass"}},
	{Key: "close", TaskName: "CloseGame", Entry: "CloseGame_Start", Summary: "Gracefully close game client", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"closegame", "close"}},
	{Key: "events", TaskName: "ClaimEvents", Entry: "ClaimEvents_Start", Summary: "Opt-in limited-time event check-ins", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"events", "claimevents"}},
	{Key: "return_world", TaskName: "ReturnMainWorld", Entry: "Interface_Scene_MainWorld", Summary: "Return to /world/idle", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"returnmainworld", "return_world", "home", "scene_ensuremainworld"}},
	{Key: "prologue", TaskName: "PrologueAssist", Entry: "PrologueAssist_Start", Summary: "Early-game story, tutorial, grapple, and combat assist", DefaultEnabled: false, ZeroStamina: true, Aliases: []string{"prologue_assist"}},
}

func LookupTask(nameOrAlias string) (TaskSpec, bool) {
	norm := strings.ToLower(strings.TrimSpace(nameOrAlias))
	norm = strings.ReplaceAll(norm, "-", "_")
	for _, spec := range BuiltinTasks {
		if strings.ToLower(spec.Key) == norm || strings.ToLower(spec.TaskName) == norm || strings.ToLower(spec.Entry) == norm {
			return spec, true
		}
		if slices.Contains(spec.Aliases, norm) {
			return spec, true
		}
	}
	return TaskSpec{}, false
}
