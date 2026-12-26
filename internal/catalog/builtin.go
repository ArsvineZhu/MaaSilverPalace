package catalog

type GroupDescriptor struct {
	Name          string `json:"name"`
	DefaultExpand bool   `json:"default_expand"`
}

type SettingSectionDescriptor struct {
	Name          string   `json:"name"`
	Label         string   `json:"label"`
	Description   string   `json:"description"`
	DefaultExpand bool     `json:"default_expand"`
	Options       []string `json:"options"`
}

type PretaskDescriptor struct {
	Name           string   `json:"name"`
	Label          string   `json:"label"`
	Description    string   `json:"description"`
	Args           []string `json:"args"`
	DefaultEnabled bool     `json:"default_enabled"`
	Options        []string `json:"options,omitempty"`
}

type TaskDescriptor struct {
	Name            string   `json:"name"`
	Group           string   `json:"group"`
	Entry           string   `json:"entry"`
	DefaultCheck    bool     `json:"default_check"`
	Risk            string   `json:"risk"`
	Options         []string `json:"options"`
	SpendsStamina   bool     `json:"spends_stamina"`
	SpendsFreeTime  bool     `json:"spends_free_time"`
	SpendsResources bool     `json:"spends_resources"`
}

var RedlineOptionDefaults = map[string]string{
	"SG_ClaimRewards":       "Yes",
	"Coffee_ClaimRewards":   "Yes",
	"Stamina_RefillPolicy":  "No",
	"SG_FreeTimeRefill":     "No",
	"Coffee_FreeTimeRefill": "No",
}

var AllControllerNames = []string{
	"Win32-Background",
	"Win32-Front",
	"Linux-Gamescope",
	"Linux-ScreenCast",
	"MacOS-Background",
	"MacOS-Front",
	"ADB",
	"PlayCover",
}

var BuiltinGroups = []GroupDescriptor{
	{Name: "daily", DefaultExpand: true},
	{Name: "events", DefaultExpand: false},
	{Name: "tools", DefaultExpand: false},
}

var BuiltinGlobalOptions = []string{
	"StartGame_Channel",
	"StartGame_MonthlyCard",
	"Stamina_CombatMode",
	"Stamina_MainDpsSlot",
	"Stamina_SettingsGuard",
}

var BuiltinSettingSections = []SettingSectionDescriptor{
	{
		Name:          "setting_game_general",
		Label:         "$setting.game_general.label",
		Description:   "$setting.game_general.description",
		DefaultExpand: true,
		Options:       []string{"StartGame_Channel", "StartGame_MonthlyCard"},
	},
	{
		Name:          "setting_combat_global",
		Label:         "$setting.combat_global.label",
		Description:   "$setting.combat_global.description",
		DefaultExpand: true,
		Options:       []string{"Stamina_CombatMode", "Stamina_MainDpsSlot", "Stamina_SettingsGuard"},
	},
}

var BuiltinPretasks = []PretaskDescriptor{
	{
		Name:           "LaunchGamePC",
		Label:          "$pretask.LaunchGamePC.label",
		Description:    "$pretask.LaunchGamePC.description",
		Args:           []string{"--pretask", "LaunchGamePC"},
		DefaultEnabled: false,
		Options:        []string{"StartGame_Channel", "Pretask_Mode", "Game_ExecutablePath"},
	},
}

var BuiltinTasks = []TaskDescriptor{
	{Name: "StartGame", Group: "daily", Entry: "SP_StartGame", DefaultCheck: true, Risk: "lifecycle", Options: []string{"StartGame_LaunchMode"}},
	{Name: "ClaimMail", Group: "daily", Entry: "SP_ClaimMail", DefaultCheck: true, Risk: "safe_daily", Options: []string{"Mail_Actions"}},
	{Name: "ClaimEstate", Group: "daily", Entry: "SP_ClaimEstate", DefaultCheck: true, Risk: "safe_daily", Options: []string{"Estate_Actions"}},
	{Name: "PublishNewspaper", Group: "daily", Entry: "SP_PublishNewspaper", DefaultCheck: true, Risk: "safe_daily", Options: []string{"Newspaper_Strategy"}},
	{Name: "GiftAccomplices", Group: "daily", Entry: "SP_GiftAccomplices", DefaultCheck: false, Risk: "resource_opt_in", SpendsResources: true, Options: []string{"Gifting_Count", "Gifting_Tier", "Gifting_Target"}},
	{Name: "ClaimMilestones", Group: "daily", Entry: "SP_ClaimMilestones", DefaultCheck: true, Risk: "safe_daily", Options: []string{"Milestones_Scopes"}},
	{Name: "TradePortBuy", Group: "daily", Entry: "SP_TradePortBuy", DefaultCheck: false, Risk: "resource_opt_in", SpendsResources: true, Options: []string{"TradePort_Items", "TradePort_MinSilverReserve"}},
	{Name: "ScarletGambit", Group: "daily", Entry: "SP_Run_ScarletGambit", DefaultCheck: false, Risk: "free_time_opt_in", SpendsFreeTime: true, Options: []string{"SG_AutoNavigate", "SG_ProgressionMode", "SG_SkipCleared", "SG_RetryOnDefeat", "SG_Difficulty", "SG_Character", "SG_Runs", "SG_FinaleMode", "SG_ClaimRewards", "SG_FreeTimeRefill", "SG_ReorderInformants"}},
	{Name: "Coffeehouse", Group: "daily", Entry: "SP_Run_Coffeehouse", DefaultCheck: false, Risk: "free_time_opt_in", SpendsFreeTime: true, Options: []string{"Coffee_AutoNavigate", "Coffee_Mode", "Coffee_Stage", "Coffee_Runs", "Coffee_ClaimRewards", "Coffee_FreeTimeRefill"}},
	{Name: "CombatStamina", Group: "daily", Entry: "SP_ClaimStamina", DefaultCheck: false, Risk: "stamina_opt_in", SpendsStamina: true, Options: []string{"Stamina_Category", "Stamina_Stage", "Stamina_MaxRuns", "Stamina_MinReserve", "Stamina_RewardMultiplier", "Stamina_RefillPolicy"}},
	{Name: "RunBounties", Group: "daily", Entry: "SP_RunBounties", DefaultCheck: false, Risk: "safe_daily", Options: []string{"Bounty_Scope"}},
	{Name: "RunHilbert", Group: "daily", Entry: "SP_RunHilbert", DefaultCheck: false, Risk: "safe_daily", Options: []string{"Hilbert_Tier", "Hilbert_Difficulty", "Hilbert_MaxRooms"}},
	{Name: "ClaimTodo", Group: "daily", Entry: "SP_ClaimTodo", DefaultCheck: true, Risk: "safe_daily", Options: []string{"Todo_Actions"}},
	{Name: "ClaimPass", Group: "daily", Entry: "SP_ClaimPass", DefaultCheck: true, Risk: "safe_daily", Options: []string{"Pass_Scopes"}},
	{Name: "CloseGame", Group: "daily", Entry: "SP_CloseGame", DefaultCheck: false, Risk: "lifecycle", Options: []string{"CloseGameCloseLauncher"}},
	{Name: "ClaimEvents", Group: "events", Entry: "SP_ClaimEvents", DefaultCheck: false, Risk: "safe_daily", Options: []string{"Event_Tabs"}},
	{Name: "ReturnMainWorld", Group: "tools", Entry: "SP_EnsureMainWorld", DefaultCheck: false, Risk: "read_only", Options: nil},
	{Name: "PrologueAssist", Group: "tools", Entry: "SP_PrologueAssist", DefaultCheck: false, Risk: "manual_assist", Options: []string{"Prologue_Features", "Prologue_StoryTutorial"}},
}
