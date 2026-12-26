package cli

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/catalog"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/coffeehouse"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/combat"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/dailies"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/scarletgambit"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/host"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

var knownNouns = map[string]bool{
	"daily":      true,
	"game":       true,
	"minigame":   true,
	"combat":     true,
	"newspaper":  true,
	"gifting":    true,
	"milestones": true,
	"tradeport":  true,
	"dev":        true,
	"agent":      true,
	"version":    true,
	"help":       true,
}

// Execute dispatches all three modes of the unified maasp binary:
//  1. MXU AgentServer (`maasp <socket_id>` or `maasp agent <socket_id>`)
//  2. MXU PI v2.7+ pretask (`maasp --pretask <TaskName> [option_json]`)
//  3. Standalone gh-style CLI (`maasp <noun> <verb> [flags]`)
func Execute(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stdout)
		return contract.ExitOK
	}

	// Mode 1a: MXU invokes `child_exec` with `<socket_id>` as the sole argument.
	if len(args) == 1 && !strings.HasPrefix(args[0], "-") && !knownNouns[args[0]] {
		return runAgentMode(args[0], stderr)
	}
	if args[0] == "agent" {
		if len(args) < 2 {
			return emitResult(stderr, true, "agent", nil, contract.NewFault(contract.ErrConfigInvalid, "usage: maasp agent <socket_id>"))
		}
		return runAgentMode(args[1], stderr)
	}

	// Mode 2: MXU PI v2.7+ pretask (`--pretask <TaskName> [option_json]`).
	if args[0] == "--pretask" {
		if len(args) < 2 {
			return emitResult(stderr, false, "pretask", nil, contract.NewFault(contract.ErrConfigInvalid, "usage: maasp --pretask <TaskName> [option_json]"))
		}
		optJSON := ""
		if len(args) >= 3 {
			optJSON = args[2]
		}
		rt, err := host.NewRuntime("", "")
		if err != nil {
			return emitResult(stderr, false, "pretask", nil, err)
		}
		defer rt.Close()
		info, pErr := rt.RunPretask(args[1], optJSON)
		return emitResult(stdout, false, "pretask."+args[1], info, pErr)
	}

	switch args[0] {
	case "-h", "--help", "help":
		printUsage(stdout)
		return contract.ExitOK
	case "-v", "--version", "version":
		_, _ = fmt.Fprintf(stdout, "maasp %s\n", contract.Build)
		return contract.ExitOK
	case "daily":
		return runDailyNoun(args[1:], stdout, stderr)
	case "game":
		return runGameNoun(args[1:], stdout, stderr)
	case "minigame":
		return runMinigameNoun(args[1:], stdout, stderr)
	case "combat":
		return runCombatNoun(args[1:], stdout, stderr)
	case "newspaper":
		return runNewspaperNoun(args[1:], stdout, stderr)
	case "gifting":
		return runGiftingNoun(args[1:], stdout, stderr)
	case "milestones":
		return runMilestonesNoun(args[1:], stdout, stderr)
	case "tradeport":
		return runTradePortNoun(args[1:], stdout, stderr)
	case "dev":
		return runDevNoun(args[1:], stdout, stderr)
	default:
		return emitResult(stderr, false, args[0], nil, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("unknown command %q", args[0])))
	}
}

func runAgentMode(socketID string, stderr io.Writer) int {
	rt, err := host.NewRuntime("", "")
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "maasp agent init failed: %v\n", err)
		return contract.ExitCodeOf(err)
	}
	defer rt.Close()
	if err := rt.RunAgentServer(socketID); err != nil {
		_, _ = fmt.Fprintf(stderr, "maasp agent error: %v\n", err)
		return contract.ExitCodeOf(err)
	}
	return contract.ExitOK
}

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
		fs := flag.NewFlagSet("daily inspect", flag.ContinueOnError)
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}
		payload := map[string]any{
			"daily_tasks":      dailies.BuiltinTasks,
			"catalog_tasks":    catalog.BuiltinTasks,
			"redline_defaults": catalog.RedlineOptionDefaults,
		}
		return emitResult(stdout, *asJSON, "daily.inspect", payload, nil)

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
		profilePath := fs.String("profile", "", "optional daily_profile.json path")
		tasksCSV := fs.String("tasks", "", "comma-separated task filter")
		returnWorld := fs.Bool("return-world", true, "return to /world/idle on finish")
		allowStamina := fs.Bool("allow-stamina", false, "authorize stamina-spending tasks")
		dryRun := fs.Bool("dry-run", verb == "plan", "plan without injecting inputs")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}

		prof := dailies.DefaultProfile()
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
			for _, part := range strings.Split(*tasksCSV, ",") {
				if p := strings.TrimSpace(part); p != "" {
					filters = append(filters, p)
				}
			}
		}
		steps, err := dailies.CompilePlan(prof, filters, *allowStamina)
		if err != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "daily."+verb, nil, err)
		}
		if verb == "plan" || *dryRun {
			rep, execErr := dailies.ExecutePlan(nil, steps, true)
			return emitResult(stdout, *asJSON, "daily."+verb, rep, execErr)
		}
		rt, err := host.NewRuntime("", "")
		if err != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "daily.run", nil, err)
		}
		defer rt.Close()
		info, lErr := platform.LaunchOrAttach(rt.Cfg, contract.ChannelOfficialCN, platform.LaunchAttachExisting, "", false)
		if lErr != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "daily.run", info, lErr)
		}
		rep, execErr := dailies.ExecutePlan(nil, steps, false)
		return emitResult(stdout, *asJSON, "daily.run", rep, execErr)

	default:
		return emitResult(stderr, false, "daily."+verb, nil, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("unknown daily subcommand %q", verb)))
	}
}

func runGameNoun(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return emitResult(stderr, false, "game", nil, contract.NewFault(contract.ErrConfigInvalid, "expected subcommand: goto | observe | launch | close"))
	}
	verb := args[0]
	rest := args[1:]

	rt, err := host.NewRuntime("", "")
	if err != nil {
		return emitResult(stderr, false, "game."+verb, nil, err)
	}
	defer rt.Close()

	switch verb {
	case "goto":
		fs := flag.NewFlagSet("game goto", flag.ContinueOnError)
		fromURI := fs.String("from", string(ariadne.URIWorldIdle), "assumed start StateURI for route planning")
		dryRun := fs.Bool("dry-run", false, "plan route without window input")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil || fs.NArg() == 0 {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "game.goto", nil, contract.NewFault(contract.ErrConfigInvalid, "usage: maasp game goto <sp://uri | scarlet-gambit | coffeehouse> [--dry-run]"))
		}
		target := resolveFriendlyTargetURI(fs.Arg(0))
		router, rErr := ariadne.NewRouter(rt.Cfg.Navigation)
		if rErr != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "game.goto", nil, rErr)
		}
		route, cost, pErr := router.PlanRoute(ariadne.StateURI(*fromURI), target)
		if pErr != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "game.goto", nil, pErr)
		}
		if !*dryRun {
			if _, lErr := platform.LaunchOrAttach(rt.Cfg, contract.ChannelOfficialCN, platform.LaunchAttachExisting, "", false); lErr != nil {
				return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "game.goto", nil, lErr)
			}
		}
		return emitResult(stdout, *asJSON, "game.goto", map[string]any{
			"from":    *fromURI,
			"target":  target,
			"cost":    cost,
			"steps":   len(route),
			"dry_run": *dryRun,
		}, nil)

	case "observe":
		fs := flag.NewFlagSet("game observe", flag.ContinueOnError)
		channel := fs.String("channel", "official_cn", "client channel (official_cn | bilibili_cn | global)")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}
		info := platform.InspectClient(rt.Cfg, contract.ParseChannelID(*channel), "")
		return emitResult(stdout, *asJSON, "game.observe", info, nil)

	case "launch":
		fs := flag.NewFlagSet("game launch", flag.ContinueOnError)
		channel := fs.String("channel", "official_cn", "client channel (official_cn | bilibili_cn | global)")
		mode := fs.String("mode", string(platform.LaunchClientOrLaunch), "attach_existing | launch_if_needed | via_launcher")
		dryRun := fs.Bool("dry-run", false, "verify without spawning process")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}
		info, lErr := platform.LaunchOrAttach(rt.Cfg, contract.ParseChannelID(*channel), platform.LaunchMode(*mode), "", *dryRun)
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "game.launch", info, lErr)

	case "close":
		fs := flag.NewFlagSet("game close", flag.ContinueOnError)
		channel := fs.String("channel", "official_cn", "client channel")
		closeLauncher := fs.Bool("close-launcher", false, "also close game launcher")
		dryRun := fs.Bool("dry-run", false, "dry run")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}
		closed, cErr := platform.CloseClient(rt.Cfg, contract.ParseChannelID(*channel), *closeLauncher, 10*time.Second, *dryRun)
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "game.close", map[string]any{"closed": closed, "dry_run": *dryRun}, cErr)

	default:
		return emitResult(stderr, false, "game."+verb, nil, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("unknown game subcommand %q", verb)))
	}
}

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
		progMode := fs.String("progression-mode", scarletgambit.ProgressionSingle, "single | climb_difficulties | climb_all_characters")
		skipCleared := fs.Bool("skip-cleared", true, "skip cleared stages in progression modes")
		maxRetries := fs.Int("max-retries", 0, "max consecutive retries on defeat")
		claim := fs.Bool("claim-rewards", false, "claim rewards (consumes Free Time)")
		allowFT := fs.Bool("allow-free-time", false, "authorize Free Time expenditure")
		dryRun := fs.Bool("dry-run", false, "dry run")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}
		if *claim && !*allowFT && !*dryRun {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "minigame.scarlet-gambit", nil,
				contract.NewFault(contract.ErrSafetyRedlineBlocked, "claiming Scarlet Gambit rewards spends Free Time; pass --allow-free-time"))
		}
		cat, cErr := scarletgambit.LoadCatalog(rt.Paths.DataPath())
		if cErr != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "minigame.scarlet-gambit", nil, cErr)
		}
		return emitResult(stdout, *asJSON, "minigame.scarlet-gambit", map[string]any{
			"difficulty":            *diff,
			"auto_max_difficulty":   *diff <= 0,
			"runs":                  *runs,
			"progression_mode":      scarletgambit.NormalizeProgressionMode(*progMode),
			"skip_cleared":          *skipCleared,
			"max_retries_on_defeat": max(*maxRetries, 0),
			"claim_rewards":         *claim,
			"informants_count":      len(cat.Informants),
			"characters_count":      len(cat.Characters),
			"dry_run":               *dryRun,
		}, nil)

	case "coffeehouse", "coffee":
		fs := flag.NewFlagSet("minigame coffeehouse", flag.ContinueOnError)
		stage := fs.Int("stage", 0, "stage 0 (auto max unlocked) or 1..7")
		runs := fs.Int("runs", 1, "number of runs")
		claim := fs.Bool("claim-rewards", false, "claim rewards (consumes Free Time)")
		allowFT := fs.Bool("allow-free-time", false, "authorize Free Time expenditure")
		dryRun := fs.Bool("dry-run", false, "dry run")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}
		if *claim && !*allowFT && !*dryRun {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "minigame.coffeehouse", nil,
				contract.NewFault(contract.ErrSafetyRedlineBlocked, "claiming Coffeehouse rewards spends Free Time; pass --allow-free-time"))
		}
		lay, lErr := coffeehouse.LoadLayout(rt.Paths.DataPath())
		if lErr != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "minigame.coffeehouse", nil, lErr)
		}
		return emitResult(stdout, *asJSON, "minigame.coffeehouse", map[string]any{
			"stage":          *stage,
			"auto_max_stage": *stage <= 0,
			"stage_count":    lay.Lobby.StageCount,
			"runs":           *runs,
			"claim_rewards":  *claim,
			"dry_run":        *dryRun,
		}, nil)

	default:
		return emitResult(stderr, false, "minigame."+verb, nil, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("unknown minigame %q", verb)))
	}
}

func runCombatNoun(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return emitResult(stderr, false, "combat", nil, contract.NewFault(contract.ErrConfigInvalid, "expected: list | run | bounties | hilbert"))
	}
	verb := args[0]
	rest := args[1:]
	rt, err := host.NewRuntime("", "")
	if err != nil {
		return emitResult(stderr, false, "combat."+verb, nil, err)
	}
	defer rt.Close()

	switch verb {
	case "list":
		fs := flag.NewFlagSet("combat list", flag.ContinueOnError)
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}
		cat, cErr := combat.LoadCatalog(rt.Paths.DataPath())
		if cErr != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "combat.list", nil, cErr)
		}
		return emitResult(stdout, *asJSON, "combat.list", map[string]any{
			"categories": len(cat.Categories),
			"stages":     cat.Stages,
		}, nil)

	case "run":
		fs := flag.NewFlagSet("combat run", flag.ContinueOnError)
		category := fs.String("category", "daily_prep", "trial category")
		stage := fs.String("stage", "fund_raising", "stage id")
		maxRuns := fs.Int("max-runs", 1, "max runs")
		minReserve := fs.Int("min-reserve", 0, "minimum stamina reserve")
		mult := fs.Int("reward-multiplier", 1, "1 or 2")
		mainDPS := fs.Int("main-dps-slot", 1, "main DPS party slot 1..4")
		allowStamina := fs.Bool("allow-stamina", false, "authorize stamina expenditure")
		dryRun := fs.Bool("dry-run", false, "dry run")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}
		if !*allowStamina && !*dryRun {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "combat.run", nil,
				contract.NewFault(contract.ErrSafetyRedlineBlocked, "stamina combat requires --allow-stamina (or --dry-run)"))
		}
		cat, cErr := combat.LoadCatalog(rt.Paths.DataPath())
		if cErr != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "combat.run", nil, cErr)
		}
		p := combat.DefaultRunParams(rt.Cfg.Safety)
		p.Category = *category
		p.StageID = *stage
		p.MaxRuns = *maxRuns
		p.MinStaminaReserve = *minReserve
		p.RewardMultiplier = *mult
		p.MainDPSSlot = *mainDPS
		p.DryRun = *dryRun
		res, rErr := combat.RunBoundedArena(nil, rt.Bus, cat, p)
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "combat.run", res, rErr)

	case "bounties":
		fs := flag.NewFlagSet("combat bounties", flag.ContinueOnError)
		smallOnly := fs.Bool("small-only", false, "run small clue/combat nodes only")
		maxBounties := fs.Int("max-bounties", 3, "max big bounties")
		dryRun := fs.Bool("dry-run", false, "dry run")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}
		if lErr := validatePipelineAndLayout(rt, filepath.Join("bounties", "layout.json"), "domains/bounties/bounty_flow.json"); lErr != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "combat.bounties", nil, lErr)
		}
		scope := "all"
		if *smallOnly {
			scope = "small_only"
		}
		stopReason := "dry_run"
		if !*dryRun {
			stopReason = "pipeline_entry_ready"
		}
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "combat.bounties", map[string]any{
			"succeeded":    true,
			"mode":         "pure_pipeline",
			"entry":        "SP_RunBounties",
			"scope":        scope,
			"max_bounties": *maxBounties,
			"stop_reason":  stopReason,
		}, nil)

	case "hilbert":
		fs := flag.NewFlagSet("combat hilbert", flag.ContinueOnError)
		tier := fs.Int("tier", 1, "hotel tier 1..3")
		diff := fs.Int("difficulty", 1, "difficulty 1..4")
		maxRooms := fs.Int("max-rooms", 3, "max rooms")
		dryRun := fs.Bool("dry-run", false, "dry run")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}
		if lErr := validatePipelineAndLayout(rt, filepath.Join("hilbert", "layout.json"), "domains/hilbert/hilbert_flow.json"); lErr != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "combat.hilbert", nil, lErr)
		}
		stopReason := "dry_run"
		if !*dryRun {
			stopReason = "pipeline_entry_ready"
		}
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "combat.hilbert", map[string]any{
			"succeeded":   true,
			"mode":        "pure_pipeline",
			"entry":       "SP_RunHilbert",
			"tier":        *tier,
			"difficulty":  *diff,
			"max_rooms":   *maxRooms,
			"stop_reason": stopReason,
		}, nil)

	default:
		return emitResult(stderr, false, "combat."+verb, nil, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("unknown combat subcommand %q", verb)))
	}
}

func runDevNoun(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return emitResult(stderr, false, "dev", nil, contract.NewFault(contract.ErrConfigInvalid, "expected: agent-server | compile-interface | diag | snap | capture-av | run-task"))
	}
	verb := args[0]
	rest := args[1:]

	switch verb {
	case "agent-server":
		if len(rest) == 0 {
			return emitResult(stderr, false, "dev.agent-server", nil, contract.NewFault(contract.ErrConfigInvalid, "usage: maasp dev agent-server <socket_id>"))
		}
		return runAgentMode(rest[0], stderr)

	case "compile-interface":
		fs := flag.NewFlagSet("dev compile-interface", flag.ContinueOnError)
		srcPath := fs.String("path", "assets/interface.json", "input interface.json")
		outPath := fs.String("output", "", "optional output path")
		release := fs.Bool("release", false, "render flattened release root paths")
		check := fs.Bool("check", false, "check zero drift")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}
		err := catalog.CompileOrCheck(*srcPath, *outPath, *release, *check, "")
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "dev.compile-interface", map[string]any{"path": *srcPath, "checked": *check}, err)

	case "diag":
		fs := flag.NewFlagSet("dev diag", flag.ContinueOnError)
		userDir := fs.String("user-dir", "", "optional PI_USER_DATA_DIR override")
		limit := fs.Int("limit", 25, "max recent records")
		asJSON := fs.Bool("json", false, "output JSON envelope")
		if err := fs.Parse(rest); err != nil {
			return contract.ExitUsage
		}
		paths := platform.DiscoverPaths("", *userDir)
		diagPath := paths.UserDataPath("debug", "diag.jsonl")
		lines := tailFileLines(diagPath, max(*limit, 1))
		return emitResult(stdout, *asJSON, "dev.diag", map[string]any{"path": diagPath, "records": lines}, nil)

	case "snap":
		return runDevSnap(rest, stdout, stderr)

	case "capture-av":
		return runDevCaptureAV(rest, stdout, stderr)

	case "run-task":
		return runDevRunTask(rest, stdout, stderr)

	default:
		return emitResult(stderr, false, "dev."+verb, nil, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("unknown dev subcommand %q", verb)))
	}
}

func resolveFriendlyTargetURI(raw string) ariadne.StateURI {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "world", "home", "idle":
		return ariadne.URIWorldIdle
	case "scarlet-gambit", "scarlet_gambit", "sg":
		return ariadne.URIMinigameSG
	case "coffeehouse", "coffee":
		return ariadne.URIMinigameCoffee
	case "mail":
		return ariadne.URIMenuMail
	case "estate":
		return ariadne.URIMenuEstate
	case "todo":
		return ariadne.URIMenuTodo
	case "pass":
		return ariadne.URIMenuDetectivePass
	case "events":
		return ariadne.URIMenuEvents
	case "trials":
		return ariadne.URICombatTrialMenu
	default:
		return ariadne.StateURI(raw)
	}
}

func tailFileLines(path string, limit int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	var all []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		all = append(all, sc.Text())
	}
	if len(all) > limit {
		all = all[len(all)-limit:]
	}
	return all
}

func pickOut(asJSON bool, stdout, stderr io.Writer) io.Writer {
	if asJSON {
		return stdout
	}
	return stderr
}

func emitResult(w io.Writer, asJSON bool, cmdName string, data any, err error) int {
	exitCode := contract.ExitCodeOf(err)
	if asJSON {
		env := contract.Envelope{
			OK:       err == nil,
			Command:  cmdName,
			Build:    contract.Build,
			ExitCode: exitCode,
			Data:     data,
		}
		if err != nil {
			env.Code = contract.CodeOf(err)
			env.Error = err.Error()
		}
		var dataRaw json.RawMessage
		if data != nil {
			if b, mErr := json.Marshal(data); mErr == nil {
				dataRaw = b
			}
		}
		type safeEnvelope struct {
			OK       bool               `json:"ok"`
			Command  string             `json:"command"`
			Build    string             `json:"build"`
			ExitCode int                `json:"exit_code"`
			Code     contract.ErrorCode `json:"code,omitempty"`
			Error    string             `json:"error,omitempty"`
			Data     json.RawMessage    `json:"data,omitempty"`
		}
		sEnv := safeEnvelope{
			OK:       env.OK,
			Command:  env.Command,
			Build:    env.Build,
			ExitCode: env.ExitCode,
			Code:     env.Code,
			Error:    env.Error,
			Data:     dataRaw,
		}
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if encErr := enc.Encode(sEnv); encErr != nil {
			_, _ = fmt.Fprintf(w, "{\"ok\":false,\"error\":%q}\n", encErr.Error())
		}
		return exitCode
	}
	if err != nil {
		_, _ = fmt.Fprintf(w, "error: %v\n", err)
		return exitCode
	}
	raw, mErr := json.MarshalIndent(data, "", "  ")
	if mErr == nil && string(raw) != "null" {
		_, _ = fmt.Fprintf(w, "%s\n", string(raw))
	}
	return exitCode
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintf(w, `MaaSilverPalace (maasp %s) — Pure-Go MaaFramework 6.0 Automation Runtime & CLI

Usage:
  maasp <socket_id>                     Start MXU / PI v2 AgentServer IPC daemon
  maasp --pretask LaunchGamePC [json]   Execute PI v2.7+ multi-channel launcher pretask
  maasp daily <run|plan|inspect|init-profile> [flags]
  maasp game <goto|observe|launch|close> [flags]
  maasp minigame <scarlet-gambit|coffeehouse> [flags]
  maasp combat <list|run|bounties|hilbert> [flags]
  maasp <newspaper|gifting|milestones|tradeport> [flags]
  maasp dev <agent-server|compile-interface|diag> [flags]

Exit Codes:
  0  Success
  1  Runtime error
  2  Configuration / usage error
  4  Safety redline or UIPI elevation block
`, contract.Build)
}
