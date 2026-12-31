package cli_test

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/catalog"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/cli"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/combat"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/host"
)

// TestCLIJSONEnvelopeExitCodesAndRedlines 校验 CLI 各子命令的 JSON 信封、退出码与资源消耗红线拦截。
func TestCLIJSONEnvelopeExitCodesAndRedlines(t *testing.T) {
	userDir := t.TempDir()
	t.Setenv("PI_USER_DATA_DIR", userDir)
	tmpProfile := filepath.Join(t.TempDir(), "daily_profile.json")

	cases := []struct {
		name     string
		args     []string
		wantExit int
		wantJSON bool
		wantSub  string
	}{
		{
			name:     "version_flag",
			args:     []string{"--version"},
			wantExit: contract.ExitOK,
			wantSub:  "maasp",
		},
		{
			name:     "help_flag",
			args:     []string{"--help"},
			wantExit: contract.ExitOK,
			wantSub:  "Usage:",
		},
		{
			name:     "daily_inspect_json",
			args:     []string{"daily", "inspect", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  `"command": "daily.inspect"`,
		},
		{
			name:     "daily_init_profile_json",
			args:     []string{"daily", "init-profile", "--json", tmpProfile},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  `"ok": true`,
		},
		{
			name:     "daily_plan_filtered_json",
			args:     []string{"daily", "plan", "--tasks", "mail,estate,todo", "--return-world", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  "ClaimMail_Start",
		},
		{
			name:     "game_observe_bilibili_json",
			args:     []string{"game", "observe", "--channel", "bilibili_cn", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  "bilibili_cn",
		},
		{
			name:     "combat_list_24_stages_json",
			args:     []string{"combat", "list", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  "fund_raising",
		},
		{
			name:     "combat_bounties_dry_run",
			args:     []string{"combat", "bounties", "--dry-run", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  "dry_run",
		},
		{
			name:     "combat_hilbert_dry_run",
			args:     []string{"combat", "hilbert", "--dry-run", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  `"ok": true`,
		},
		{
			name:     "scarlet_gambit_redline_blocks_unapproved_free_time",
			args:     []string{"minigame", "scarlet-gambit", "--claim-rewards", "--json"},
			wantExit: contract.ExitRedline,
			wantJSON: true,
			wantSub:  string(contract.ErrSafetyRedlineBlocked),
		},
		{
			name:     "coffeehouse_redline_blocks_unapproved_free_time",
			args:     []string{"minigame", "coffeehouse", "--claim-rewards", "--json"},
			wantExit: contract.ExitRedline,
			wantJSON: true,
			wantSub:  string(contract.ErrSafetyRedlineBlocked),
		},
		{
			name:     "combat_run_redline_blocks_unapproved_stamina",
			args:     []string{"combat", "run", "--category", "daily_prep", "--stage", "fund_raising", "--json"},
			wantExit: contract.ExitRedline,
			wantJSON: true,
			wantSub:  string(contract.ErrSafetyRedlineBlocked),
		},
		{
			name:     "newspaper_dry_run_json",
			args:     []string{"newspaper", "--dry-run", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  `"dry_run"`,
		},
		{
			name:     "milestones_dry_run_json",
			args:     []string{"milestones", "--dry-run", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  `"dry_run"`,
		},
		{
			name:     "gifting_redline_blocks_unapproved_gifts",
			args:     []string{"gifting", "--json"},
			wantExit: contract.ExitRedline,
			wantJSON: true,
			wantSub:  string(contract.ErrSafetyRedlineBlocked),
		},
		{
			name:     "tradeport_redline_blocks_unapproved_silver",
			args:     []string{"tradeport", "--json"},
			wantExit: contract.ExitRedline,
			wantJSON: true,
			wantSub:  string(contract.ErrSafetyRedlineBlocked),
		},
		{
			name:     "unknown_top_command",
			args:     []string{"nonexistent-noun", "verb"},
			wantExit: contract.ExitUsage,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var outBuf, errBuf bytes.Buffer
			code := cli.Execute(tc.args, &outBuf, &errBuf)
			if code != tc.wantExit {
				t.Fatalf("Execute(%v) exit = %d, want %d\nstdout=%s\nstderr=%s", tc.args, code, tc.wantExit, outBuf.String(), errBuf.String())
			}
			combined := outBuf.String() + errBuf.String()
			if tc.wantSub != "" && !strings.Contains(combined, tc.wantSub) {
				t.Fatalf("Execute(%v) output missing %q:\n%s", tc.args, tc.wantSub, combined)
			}
			if tc.wantJSON {
				var parsed map[string]any
				if err := json.Unmarshal(outBuf.Bytes(), &parsed); err != nil {
					t.Fatalf("invalid JSON envelope on stdout: %v\nraw=%s", err, outBuf.String())
				}
			}
		})
	}
}

// TestBuildCombatStaminaChoicesResolvesCategoryStageOptions 校验历练分类与关卡参数投影。
func TestBuildCombatStaminaChoicesResolvesCategoryStageOptions(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", "..", ".."))
	cat, err := combat.LoadCatalog(filepath.Join(repoRoot, "data"))
	if err != nil {
		t.Fatalf("LoadCatalog failed: %v", err)
	}
	doc, err := catalog.LoadProject(filepath.Join(repoRoot, "assets", "interface.json"))
	if err != nil {
		t.Fatalf("LoadProject failed: %v", err)
	}

	cases := []struct {
		name         string
		category     string
		stage        string
		mult         int
		wantCategory string
		wantStageOpt string
		wantStageVal string
		wantCatNode  string
	}{
		{
			name:         "daily_prep_specific_stage",
			category:     "daily_prep",
			stage:        "fund_raising",
			mult:         2,
			wantCategory: "daily_prep",
			wantStageOpt: "Stamina_Stage_DailyPrep",
			wantStageVal: "fund_raising",
			wantCatNode:  "CombatStamina_CatDailyPrep",
		},
		{
			name:         "potential_explore_specific_stage",
			category:     "potential_explore",
			stage:        "burn_experiment",
			mult:         1,
			wantCategory: "potential_explore",
			wantStageOpt: "Stamina_Stage_Potential",
			wantStageVal: "burn_experiment",
			wantCatNode:  "CombatStamina_CatPotentialExplore",
		},
		{
			name:         "equipment_stage_infers_category_over_default",
			category:     "daily_prep",
			stage:        "wolf_king_hunt",
			mult:         2,
			wantCategory: "equipment_prep",
			wantStageOpt: "Stamina_Stage_Equipment",
			wantStageVal: "wolf_king_hunt",
			wantCatNode:  "CombatStamina_CatEquipmentPrep",
		},
		{
			name:         "skill_accum_specific_stage",
			category:     "skill_accum",
			stage:        "hero_path",
			mult:         2,
			wantCategory: "skill_accum",
			wantStageOpt: "Stamina_Stage_Skill",
			wantStageVal: "hero_path",
			wantCatNode:  "CombatStamina_CatSkillAccum",
		},
		{
			name:         "weekly_boss_alias_and_stage",
			category:     "weekly_boss",
			stage:        "eternity_and_instant",
			mult:         2,
			wantCategory: "major_case_review",
			wantStageOpt: "Stamina_Stage_WeeklyBoss",
			wantStageVal: "eternity_and_instant",
			wantCatNode:  "CombatStamina_CatMajorCaseReview",
		},
		{
			name:         "category_auto_stage",
			category:     "potential_explore",
			stage:        "auto",
			mult:         1,
			wantCategory: "potential_explore",
			wantStageOpt: "Stamina_Stage_Potential",
			wantStageVal: "auto",
			wantCatNode:  "CombatStamina_CatPotentialExplore",
		},
		{
			name:         "build_target_no_stage_option",
			category:     "build_target",
			stage:        "auto",
			mult:         0,
			wantCategory: "build_target",
			wantStageOpt: "",
			wantStageVal: "",
			wantCatNode:  "CombatStamina_BuildTargetEntry",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			choices := cli.BuildCombatStaminaChoices(cat, tc.category, tc.stage, tc.mult)
			if _, stale := choices["Stamina_Stage"]; stale {
				t.Fatalf("obsolete option key Stamina_Stage must not be set: %+v", choices)
			}
			if choices["Stamina_Category"] != tc.wantCategory {
				t.Fatalf("Stamina_Category = %v, want %q", choices["Stamina_Category"], tc.wantCategory)
			}
			if tc.wantStageOpt != "" {
				if choices[tc.wantStageOpt] != tc.wantStageVal {
					t.Fatalf("%s = %v, want %q", tc.wantStageOpt, choices[tc.wantStageOpt], tc.wantStageVal)
				}
			}

			entry, okCtrl, overrides, err := doc.ResolveTask("CombatStamina", "Win32-Front", "CN", choices)
			if err != nil || entry != "CombatStamina_Start" || !okCtrl {
				t.Fatalf("ResolveTask(CombatStamina) failed: entry=%q okCtrl=%v err=%v", entry, okCtrl, err)
			}
			if overrides[tc.wantCatNode].(map[string]any)["enabled"] != true {
				t.Fatalf("expected %s enabled=true, got %+v", tc.wantCatNode, overrides[tc.wantCatNode])
			}
			attach := overrides["CombatStamina_CombatNode"].(map[string]any)["attach"].(map[string]any)
			if attach["category"] != tc.wantCategory {
				t.Fatalf("attach.category = %v, want %q", attach["category"], tc.wantCategory)
			}
			if tc.wantStageVal != "" && attach["stage_id"] != tc.wantStageVal {
				t.Fatalf("attach.stage_id = %v, want %q", attach["stage_id"], tc.wantStageVal)
			}
		})
	}
}

// TestDailyPlanPresetsResolveWithoutKeymapPlaceholders 校验日常与小游戏预设规划结果不含未替换热键占位符。
func TestDailyPlanPresetsResolveWithoutKeymapPlaceholders(t *testing.T) {
	t.Setenv("PI_USER_DATA_DIR", t.TempDir())
	for _, preset := range []string{"daily", "minigames"} {
		t.Run(preset, func(t *testing.T) {
			var outBuf, errBuf bytes.Buffer
			code := cli.Execute([]string{"daily", "plan", "--preset", preset, "--json"}, &outBuf, &errBuf)
			if code != contract.ExitOK {
				t.Fatalf("daily plan --preset %s exited %d: stdout=%s stderr=%s", preset, code, outBuf.String(), errBuf.String())
			}
			out := outBuf.String()
			if strings.Contains(out, "{Keymap") {
				t.Fatalf("daily plan --preset %s contains unresolved Keymap placeholder:\n%s", preset, out)
			}
			if strings.Contains(out, "SG_ReorderInformants") {
				t.Fatalf("daily plan --preset %s still references SG_ReorderInformants:\n%s", preset, out)
			}
		})
	}
}

// TestFeatureCLITaskProjectionAndRemovedCompileInterface 校验业务功能 CLI 投影与已移除子命令拦截。
func TestFeatureCLITaskProjectionAndRemovedCompileInterface(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", "..", ".."))
	doc, err := catalog.LoadProject(filepath.Join(repoRoot, "assets", "interface.json"))
	if err != nil {
		t.Fatalf("LoadProject failed: %v", err)
	}

	// 验证已删除的 dev compile-interface 会返回用法错误。
	var outBuf, errBuf bytes.Buffer
	if code := cli.Execute([]string{"dev", "compile-interface"}, &outBuf, &errBuf); code != contract.ExitUsage {
		t.Fatalf("expected dev compile-interface exit %d, got %d (out=%s err=%s)", contract.ExitUsage, code, outBuf.String(), errBuf.String())
	}

	// 验证历史废弃选项已彻底移出 interface.json。
	for _, removed := range []string{"StartGame_LaunchMode", "Newspaper_Strategy", "SG_ReorderInformants"} {
		if _, exists := doc.Option[removed]; exists {
			t.Fatalf("removed option %q should not exist in assets/interface.json", removed)
		}
	}

	// 验证报纸、赠礼、里程碑与贸易港任务均可正常投影。
	if entry, _, _, err := doc.ResolveTask("PublishNewspaper", "Win32-Background", "CN", nil); err != nil || entry != "PublishNewspaper_Start" {
		t.Fatalf("ResolveTask(PublishNewspaper) failed: entry=%q err=%v", entry, err)
	}

	gChoices := cli.BuildGiftingChoices(2, "high_only", "ashley")
	gEntry, _, gOv, err := doc.ResolveTask("GiftAccomplices", "Win32-Background", "CN", gChoices)
	if err != nil || gEntry != "GiftAccomplices_Start" {
		t.Fatalf("ResolveTask(GiftAccomplices) failed: entry=%q err=%v", gEntry, err)
	}
	if gOv["GiftAccomplices_Run"].(map[string]any)["attach"].(map[string]any)["count"] != float64(2) {
		t.Fatalf("expected gifting count=2 override, got %+v", gOv["GiftAccomplices_Run"])
	}

	mChoices := cli.BuildMilestonesChoices(false, true, false, true)
	mEntry, _, mOv, err := doc.ResolveTask("ClaimMilestones", "Win32-Background", "CN", mChoices)
	if err != nil || mEntry != "ClaimMilestones_Start" {
		t.Fatalf("ResolveTask(ClaimMilestones) failed: entry=%q err=%v", mEntry, err)
	}
	if mOv["ClaimMilestones_ReputationEntry"].(map[string]any)["enabled"] != false ||
		mOv["ClaimMilestones_ExplorationEntry"].(map[string]any)["enabled"] != true ||
		mOv["ClaimMilestones_AchievementsEntry"].(map[string]any)["enabled"] != true {
		t.Fatalf("unexpected ClaimMilestones scope overrides: %+v", mOv)
	}

	tpChoices, tpPatch := cli.BuildTradePortChoicesAndPatch("孪生银河", "小红帽之谜", []string{"reactor_crystals", "keys", "gifts"}, 150000, 300000)
	tpEntry, _, tpOv, err := doc.ResolveTask("TradePortBuy", "Win32-Background", "CN", tpChoices)
	if err != nil || tpEntry != "TradePortBuy_Start" {
		t.Fatalf("ResolveTask(TradePortBuy) failed: entry=%q err=%v", tpEntry, err)
	}
	catalog.MergeOverrides(tpOv, tpPatch)
	tpAttach := tpOv["TradePortBuy_Run"].(map[string]any)["attach"].(map[string]any)
	if tpAttach["min_silver_reserve"] != 150000 || tpAttach["max_spend"] != 300000 || tpAttach["allow_gifts"] != true {
		t.Fatalf("expected custom TradePort attach values, got %+v", tpAttach)
	}
}

// TestProjectTaskSelectsBackgroundFor2DAndForegroundFor3D 校验 2D 后台默认路由、3D 前台路由及 PI_CONTROLLER 覆盖优先级。
func TestProjectTaskSelectsBackgroundFor2DAndForegroundFor3D(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", "..", ".."))

	// 1. 未设置 PI_CONTROLLER 时：2D 任务默认后台，3D 任务默认前台。
	t.Setenv("PI_CONTROLLER", "")
	rt, err := host.NewRuntime(repoRoot, t.TempDir())
	if err != nil {
		t.Fatalf("host.NewRuntime failed: %v", err)
	}
	defer rt.Close()

	for _, task2D := range []string{
		"ClaimMail", "ClaimEstate", "ClaimEvents", "ClaimTodo",
		"ClaimMilestones", "PublishNewspaper", "GiftAccomplices", "TradePortBuy",
	} {
		req, err := cli.ProjectTask(rt, task2D, nil, nil)
		if err != nil {
			t.Fatalf("ProjectTask(%s) failed: %v", task2D, err)
		}
		if req.Foreground {
			t.Fatalf("2D task %s should default to background (Foreground=false) when PI_CONTROLLER is unset", task2D)
		}
	}
	for _, task3D := range []string{
		"CombatStamina", "RunBounties", "RunHilbert", "Coffeehouse", "ScarletGambit", "PrologueAssist",
	} {
		req, err := cli.ProjectTask(rt, task3D, nil, nil)
		if err != nil {
			t.Fatalf("ProjectTask(%s) failed: %v", task3D, err)
		}
		if !req.Foreground {
			t.Fatalf("3D task %s should select foreground (Foreground=true) when PI_CONTROLLER is unset", task3D)
		}
	}

	// 2. 显式 PI_CONTROLLER 具有最高优先级。
	t.Setenv("PI_CONTROLLER", `{"name":"Win32-Front","type":"Win32"}`)
	rtFront, err := host.NewRuntime(repoRoot, t.TempDir())
	if err != nil {
		t.Fatalf("host.NewRuntime(front) failed: %v", err)
	}
	defer rtFront.Close()
	if req, err := cli.ProjectTask(rtFront, "ClaimMail", nil, nil); err != nil || !req.Foreground {
		t.Fatalf("explicit PI_CONTROLLER=Win32-Front should force Foreground=true: req=%+v err=%v", req, err)
	}

	t.Setenv("PI_CONTROLLER", `{"name":"Win32-Background","type":"Win32"}`)
	rtBg, err := host.NewRuntime(repoRoot, t.TempDir())
	if err != nil {
		t.Fatalf("host.NewRuntime(bg) failed: %v", err)
	}
	defer rtBg.Close()
	if req, err := cli.ProjectTask(rtBg, "ClaimMail", nil, nil); err != nil || req.Foreground {
		t.Fatalf("explicit PI_CONTROLLER=Win32-Background should keep Foreground=false: req=%+v err=%v", req, err)
	}
}

// TestDailyInspectReflectsInterfaceJSONMetadata 校验 daily inspect 准确反映 interface.json 任务元数据。
func TestDailyInspectReflectsInterfaceJSONMetadata(t *testing.T) {
	t.Setenv("PI_USER_DATA_DIR", t.TempDir())
	var outBuf, errBuf bytes.Buffer
	code := cli.Execute([]string{"daily", "inspect", "--json"}, &outBuf, &errBuf)
	if code != contract.ExitOK {
		t.Fatalf("daily inspect failed: code=%d stderr=%s", code, errBuf.String())
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			InterfaceVersion int `json:"interface_version"`
			DailyTasks       []struct {
				TaskName       string   `json:"task_name"`
				Entry          string   `json:"entry"`
				DefaultEnabled bool     `json:"default_enabled"`
				Controllers    []string `json:"controllers"`
			} `json:"daily_tasks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(outBuf.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal daily inspect output failed: %v", err)
	}
	if !env.OK || env.Data.InterfaceVersion != 2 || len(env.Data.DailyTasks) == 0 {
		t.Fatalf("unexpected daily inspect payload: %+v", env)
	}
	byName := map[string]struct {
		Entry          string
		DefaultEnabled bool
		Controllers    []string
	}{}
	for _, tk := range env.Data.DailyTasks {
		byName[tk.TaskName] = struct {
			Entry          string
			DefaultEnabled bool
			Controllers    []string
		}{tk.Entry, tk.DefaultEnabled, tk.Controllers}
	}
	if tk, ok := byName["ClaimMail"]; !ok || !tk.DefaultEnabled || len(tk.Controllers) == 0 {
		t.Fatalf("ClaimMail metadata missing or wrong: %+v", tk)
	}
	for _, unverified := range []string{"PublishNewspaper", "ClaimMilestones"} {
		if tk, ok := byName[unverified]; !ok || tk.DefaultEnabled {
			t.Fatalf("%s must report default_enabled=false from assets/tasks/%s.json, got %+v", unverified, unverified, tk)
		}
	}
}
