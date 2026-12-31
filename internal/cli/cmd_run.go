package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/coffeehouse"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/dailies"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/scarletgambit"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/host"
)

// runDailyNoun 处理日常编排命令（run、plan、inspect、init-profile 及快捷路由）。
func runDailyNoun(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return emitResult(stderr, false, "daily", nil, contract.NewFault(contract.ErrConfigInvalid, "expected subcommand: run | plan | inspect | init-profile | minigame | combat | bounties | hilbert"))
	}
	verb := args[0]
	rest := args[1:]

	switch verb {
	case "minigame":
		return runMinigameNoun(rest, stdout, stderr)
	case "combat":
		return runCombatNoun(rest, stdout, stderr)
	case "bounties":
		return runCombatNoun(append([]string{"bounties"}, rest...), stdout, stderr)
	case "hilbert":
		return runCombatNoun(append([]string{"hilbert"}, rest...), stdout, stderr)
	case "inspect":
		return runDailyInspect(rest, stdout)

	case "init-profile":
		fs := flag.NewFlagSet("daily init-profile", flag.ContinueOnError)
		outPath := fs.String("profile", "config/daily_profile.json", "output profile path")
		overwrite := fs.Bool("overwrite", false, "overwrite existing profile")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}
		target := *outPath
		if fs.NArg() > 0 {
			target = fs.Arg(0)
		}
		prof := dailies.DefaultProfile()
		err := dailies.WriteProfile(target, prof, *overwrite)
		return emitResult(stdout, *asJSON, "daily.init-profile", map[string]any{"path": target}, err)

	case "plan", "run":
		fs := flag.NewFlagSet("daily "+verb, flag.ContinueOnError)
		preset := fs.String("preset", "daily", "daily | minigames | prologue")
		profilePath := fs.String("profile", "", "optional daily_profile.json path")
		tasksCSV := fs.String("tasks", "", "comma-separated task filter")
		returnWorld := fs.Bool("return-world", true, "return to /world/idle on finish")
		allowStamina := fs.Bool("allow-stamina", false, "authorize stamina-spending tasks")
		dryRun := fs.Bool("dry-run", verb == "plan", "plan without injecting inputs")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}

		prof, presetErr := dailies.PresetProfile(*preset)
		if presetErr != nil {
			return emitResult(stdout, *asJSON, "daily."+verb, nil, contract.WrapFault(contract.ErrConfigInvalid, "读取预设", presetErr))
		}
		prof.ReturnWorld = *returnWorld
		if *profilePath != "" {
			loaded, err := dailies.LoadProfile(*profilePath)
			if err != nil {
				return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "daily."+verb, nil, err)
			}
			prof = loaded
		}
		var filters []string
		if strings.TrimSpace(*tasksCSV) != "" {
			for part := range strings.SplitSeq(*tasksCSV, ",") {
				if p := strings.TrimSpace(part); p != "" {
					filters = append(filters, p)
				}
			}
		}
		steps, err := dailies.CompilePlan(prof, filters, *allowStamina || verb == "plan" || *dryRun)
		if err != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "daily."+verb, nil, err)
		}
		rt, err := host.NewRuntime("", "")
		if err != nil {
			return emitResult(stdout, *asJSON, "daily."+verb, nil, err)
		}
		defer rt.Close()
		rep := dailies.ExecutionReport{Planned: steps, DryRun: verb == "plan" || *dryRun}
		requests := make([]host.LiveTaskRequest, 0, len(steps))
		for i, step := range steps {
			patch := map[string]any{}
			for k, v := range step.PipelineOverride {
				patch[k] = v
			}
			req, e := ProjectTask(rt, step.TaskName, step.Options, patch)
			if e != nil {
				return emitResult(stdout, *asJSON, "daily."+verb, rep, e)
			}
			rep.Planned[i].Entry = req.Entry
			if e := json.Unmarshal([]byte(req.OverrideJSON), &rep.Planned[i].PipelineOverride); e != nil {
				return emitResult(stdout, *asJSON, "daily."+verb, rep, e)
			}
			requests = append(requests, req)
		}
		if rep.DryRun {
			return emitResult(stdout, *asJSON, "daily."+verb, rep, nil)
		}
		for i, req := range requests {
			step := steps[i]
			if _, e := rt.RunLiveTask(req); e != nil {
				if contract.CodeOf(e) == contract.ErrCancelled {
					rep.Stopped = true
					return emitResult(stdout, *asJSON, "daily.run", rep, e)
				}
				rep.Failed = append(rep.Failed, step.TaskName)
			} else {
				rep.Completed = append(rep.Completed, step.TaskName)
			}
		}

		if len(rep.Failed) > 0 {
			return emitResult(stdout, *asJSON, "daily.run", rep, contract.NewFault(contract.ErrInternal, "部分任务未完成"))
		}
		return emitResult(stdout, *asJSON, "daily.run", rep, nil)

	default:
		return emitResult(stderr, false, "daily."+verb, nil, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("unknown daily subcommand %q", verb)))
	}
}

// runMinigameNoun 处理小游戏命令行入口（红藤秘弈与咖啡工坊）。
func runMinigameNoun(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return emitResult(stderr, false, "minigame", nil, contract.NewFault(contract.ErrConfigInvalid, "expected: scarlet-gambit | coffeehouse"))
	}
	verb := args[0]
	rest := args[1:]
	rt, err := host.NewRuntime("", "")
	if err != nil {
		return emitResult(stderr, false, "minigame."+verb, nil, err)
	}
	defer rt.Close()

	switch verb {
	case "scarlet-gambit", "sg":
		fs := flag.NewFlagSet("minigame scarlet-gambit", flag.ContinueOnError)
		diff := fs.Int("difficulty", 0, "difficulty 0 (auto max unlocked) or 1..8")
		runs := fs.Int("runs", 1, "number of runs")
		progMode := fs.String("progression-mode", scarletgambit.ProgressionClimbAllCharacters, "single | climb_difficulties | climb_all_characters")
		skipCleared := fs.Bool("skip-cleared", true, "skip cleared stages in progression modes")
		maxRetries := fs.Int("max-retries", 0, "max consecutive retries on defeat (0, 1, 2, or 3)")
		claim := fs.Bool("claim-rewards", false, "claim rewards (consumes Free Time)")
		allowFT := fs.Bool("allow-free-time", false, "authorize Free Time expenditure")
		dryRun := fs.Bool("dry-run", false, "dry run")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}
		if *maxRetries < 0 || *maxRetries > 3 {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "minigame.scarlet-gambit", nil,
				contract.NewFault(contract.ErrConfigInvalid, "max-retries must be 0, 1, 2, or 3"))
		}
		if *claim && !*allowFT && !*dryRun {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "minigame.scarlet-gambit", nil,
				contract.NewFault(contract.ErrSafetyRedlineBlocked, "claiming Scarlet Gambit rewards spends Free Time; pass --allow-free-time"))
		}
		cat, cErr := scarletgambit.LoadCatalog(rt.Paths.DataPath())
		if cErr != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "minigame.scarlet-gambit", nil, cErr)
		}
		if !*dryRun {
			diffCase := strconv.Itoa(*diff)
			if *diff == 0 {
				diffCase = "auto_max"
			}
			choices := map[string]any{
				"SG_Difficulty":      diffCase,
				"SG_Runs":            strconv.Itoa(*runs),
				"SG_ProgressionMode": scarletgambit.NormalizeProgressionMode(*progMode),
				"SG_SkipCleared":     yesNo(*skipCleared),
				"SG_RetryOnDefeat":   strconv.Itoa(*maxRetries),
				"SG_ClaimRewards":    yesNo(*claim),
			}
			req, e := ProjectTask(rt, "ScarletGambit", choices, nil)
			if e != nil {
				return emitResult(stdout, *asJSON, "minigame.scarlet-gambit", nil, e)
			}
			result, e := rt.RunLiveTask(req)
			return emitResult(stdout, *asJSON, "minigame.scarlet-gambit", result, e)
		}
		return emitResult(stdout, *asJSON, "minigame.scarlet-gambit", map[string]any{
			"difficulty":            *diff,
			"auto_max_difficulty":   *diff <= 0,
			"runs":                  *runs,
			"progression_mode":      scarletgambit.NormalizeProgressionMode(*progMode),
			"skip_cleared":          *skipCleared,
			"max_retries_on_defeat": *maxRetries,
			"claim_rewards":         *claim,
			"informants_count":      len(cat.Informants),
			"characters_count":      len(cat.Characters),
			"dry_run":               *dryRun,
		}, nil)

	case "coffeehouse", "coffee":
		fs := flag.NewFlagSet("minigame coffeehouse", flag.ContinueOnError)
		mode := fs.String("mode", "daily", "daily or peak")
		drain := fs.Bool("spend-remaining", false, "run the selected mode until Free Time runs out")
		stage := fs.Int("stage", 0, "stage 0 (auto max unlocked) or 1..7")
		runs := fs.Int("runs", 5, "number of runs")
		claim := fs.Bool("claim-rewards", false, "claim rewards (consumes Free Time)")
		allowFT := fs.Bool("allow-free-time", false, "authorize Free Time expenditure")
		dryRun := fs.Bool("dry-run", false, "dry run")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}
		if (*claim || *drain) && !*allowFT && !*dryRun {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "minigame.coffeehouse", nil,
				contract.NewFault(contract.ErrSafetyRedlineBlocked, "claiming Coffeehouse rewards spends Free Time; pass --allow-free-time"))
		}
		lay, lErr := coffeehouse.LoadLayout(rt.Paths.DataPath())
		if lErr != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "minigame.coffeehouse", nil, lErr)
		}
		if !*dryRun {
			stageCase := strconv.Itoa(*stage)
			if *stage == 0 {
				stageCase = "auto_max"
			}
			choices := map[string]any{
				"Coffee_Stage":        stageCase,
				"Coffee_Mode":         *mode,
				"Coffee_Runs":         strconv.Itoa(*runs),
				"Coffee_ClaimRewards": yesNo(*claim),
			}
			if *drain {
				choices["Coffee_Runs"] = "spend_remaining"
			}
			req, e := ProjectTask(rt, "Coffeehouse", choices, nil)
			if e != nil {
				return emitResult(stdout, *asJSON, "minigame.coffeehouse", nil, e)
			}
			result, e := rt.RunLiveTask(req)
			return emitResult(stdout, *asJSON, "minigame.coffeehouse", result, e)
		}
		return emitResult(stdout, *asJSON, "minigame.coffeehouse", map[string]any{
			"stage":           *stage,
			"auto_max_stage":  *stage <= 0,
			"stage_count":     lay.Lobby.StageCount,
			"runs":            *runs,
			"claim_rewards":   *claim || *drain,
			"mode":            *mode,
			"spend_remaining": *drain,
			"dry_run":         *dryRun,
		}, nil)

	default:
		return emitResult(stderr, false, "minigame."+verb, nil, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("unknown minigame %q", verb)))
	}
}
