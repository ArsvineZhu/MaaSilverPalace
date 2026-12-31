package cli

import (
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/gifting"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/tradeport"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/host"
)

func validatePipelineAndLayout(rt *host.Runtime, layoutRel, pipeRel string) error {
	layoutRaw, err := os.ReadFile(filepath.Join(rt.Paths.DataPath(), layoutRel))
	if err != nil {
		return contract.WrapFault(contract.ErrResourceInvalid, "read "+layoutRel, err)
	}
	var obj map[string]any
	if err := json.Unmarshal(layoutRaw, &obj); err != nil {
		return contract.WrapFault(contract.ErrResourceInvalid, "parse "+layoutRel, err)
	}
	pipePath := filepath.Join(rt.Paths.ResourceRoot(), "base", "pipeline", filepath.FromSlash(pipeRel))
	if _, err := os.Stat(pipePath); err != nil {
		return contract.WrapFault(contract.ErrResourceInvalid, "stat "+pipeRel, err)
	}
	return nil
}

func runNewspaperNoun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("newspaper", flag.ContinueOnError)
	dryRun := fs.Bool("dry-run", false, "dry run")
	asJSON := fs.Bool("json", false, "output JSON envelope")
	if err := fs.Parse(args); err != nil {
		return contract.ExitUsage
	}
	rt, err := host.NewRuntime("", "")
	if err != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "newspaper", nil, err)
	}
	defer rt.Close()
	if lErr := validatePipelineAndLayout(rt, filepath.Join("newspaper", "layout.json"), "domains/newspaper/newspaper_flow.json"); lErr != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "newspaper", nil, lErr)
	}
	if !*dryRun {
		req, e := ProjectTask(rt, "PublishNewspaper", nil, nil)
		if e != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "newspaper", nil, e)
		}
		result, e := rt.RunLiveTask(req)
		return emitResult(stdout, *asJSON, "newspaper", result, e)
	}
	return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "newspaper", map[string]any{
		"succeeded":   true,
		"mode":        "pure_pipeline",
		"entry":       "PublishNewspaper_Start",
		"stop_reason": "dry_run",
	}, nil)
}

// BuildGiftingChoices 将同谋赠礼 CLI 参数映射为任务选项。
func BuildGiftingChoices(count int, tier, target string) map[string]any {
	return map[string]any{
		"Gifting_Count":  strconv.Itoa(min(max(count, 1), 3)),
		"Gifting_Tier":   strings.TrimSpace(tier),
		"Gifting_Target": strings.TrimSpace(target),
	}
}

func runGiftingNoun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gifting", flag.ContinueOnError)
	count := fs.Int("count", 1, "gifts to send (1, 2, or 3)")
	tier := fs.String("tier", "prefer_liked", "prefer_liked | low_only | high_only | any")
	target := fs.String("target", "any_liked", "any_liked | character id (e.g. ashley, cynthia_ii)")
	allowGifts := fs.Bool("allow-gifts", false, "authorize consuming bag gifts")
	dryRun := fs.Bool("dry-run", false, "dry run")
	asJSON := fs.Bool("json", false, "output JSON envelope")
	if err := fs.Parse(args); err != nil {
		return contract.ExitUsage
	}
	if *count < 1 || *count > 3 {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "gifting", nil,
			contract.NewFault(contract.ErrConfigInvalid, "gifting count must be 1, 2, or 3"))
	}
	if !*allowGifts && !*dryRun {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "gifting", nil,
			contract.NewFault(contract.ErrSafetyRedlineBlocked, "gifting consumes bag gift items; pass --allow-gifts (or --dry-run)"))
	}
	rt, err := host.NewRuntime("", "")
	if err != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "gifting", nil, err)
	}
	defer rt.Close()
	if _, lErr := gifting.LoadLayout(rt.Paths.DataPath()); lErr != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "gifting", nil, lErr)
	}
	if _, rErr := gifting.LoadCharacterRoster(rt.Paths.DataPath()); rErr != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "gifting", nil, rErr)
	}
	if !*dryRun {
		choices := BuildGiftingChoices(*count, *tier, *target)
		req, e := ProjectTask(rt, "GiftAccomplices", choices, nil)
		if e != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "gifting", nil, e)
		}
		result, e := rt.RunLiveTask(req)
		return emitResult(stdout, *asJSON, "gifting", result, e)
	}
	return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "gifting", map[string]any{
		"succeeded":        true,
		"mode":             "pure_pipeline",
		"entry":            "GiftAccomplices_Start",
		"count":            *count,
		"tier":             *tier,
		"target":           *target,
		"target_committed": true,
		"stop_reason":      "dry_run",
	}, nil)
}

// BuildMilestonesChoices 将里程碑领奖开关映射为 ClaimMilestones 任务选项。
func BuildMilestonesChoices(reputation, exploration, stagePlan, achievements bool) map[string]any {
	scopes := make([]string, 0, 4)
	if reputation {
		scopes = append(scopes, "reputation")
	}
	if exploration {
		scopes = append(scopes, "exploration")
	}
	if stagePlan {
		scopes = append(scopes, "stage_plan")
	}
	if achievements {
		scopes = append(scopes, "achievements")
	}
	return map[string]any{"Milestones_Scopes": scopes}
}

func runMilestonesNoun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("milestones", flag.ContinueOnError)
	reputation := fs.Bool("reputation", true, "sweep reputation level rewards")
	exploration := fs.Bool("exploration", true, "sweep district exploration boxes")
	stagePlan := fs.Bool("stage-plan", true, "sweep stage plan claims")
	achievements := fs.Bool("achievements", true, "sweep achievement pillars")
	dryRun := fs.Bool("dry-run", false, "dry run")
	asJSON := fs.Bool("json", false, "output JSON envelope")
	if err := fs.Parse(args); err != nil {
		return contract.ExitUsage
	}
	rt, err := host.NewRuntime("", "")
	if err != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "milestones", nil, err)
	}
	defer rt.Close()
	if lErr := validatePipelineAndLayout(rt, filepath.Join("milestones", "layout.json"), "domains/milestones/milestones_flow.json"); lErr != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "milestones", nil, lErr)
	}
	if !*dryRun {
		choices := BuildMilestonesChoices(*reputation, *exploration, *stagePlan, *achievements)
		req, e := ProjectTask(rt, "ClaimMilestones", choices, nil)
		if e != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "milestones", nil, e)
		}
		result, e := rt.RunLiveTask(req)
		return emitResult(stdout, *asJSON, "milestones", result, e)
	}
	return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "milestones", map[string]any{
		"succeeded":    true,
		"mode":         "pure_pipeline",
		"entry":        "ClaimMilestones_Start",
		"reputation":   *reputation,
		"exploration":  *exploration,
		"stage_plan":   *stagePlan,
		"achievements": *achievements,
		"stop_reason":  "dry_run",
	}, nil)
}

// BuildTradePortChoicesAndPatch 将贸易港优先级、黑名单、类别与双预算约束映射为 PI V2 任务选项。
func BuildTradePortChoicesAndPatch(buyFirst, blacklist string, items []string, minReserve, maxSpend int) (map[string]any, map[string]any) {
	choices := map[string]any{}
	if strings.TrimSpace(buyFirst) != "" {
		choices["TradePort_BuyFirst"] = map[string]any{"buy_first": strings.TrimSpace(buyFirst)}
	}
	if strings.TrimSpace(blacklist) != "" {
		choices["TradePort_Blacklist"] = map[string]any{"blacklist": strings.TrimSpace(blacklist)}
	}
	var cats []string
	for _, it := range items {
		switch strings.TrimSpace(it) {
		case "recommended":
			cats = append(cats, "crystals", "keys")
		case "all_mats":
			cats = append(cats, "crystals", "keys", "elixirs", "exp_books", "ascension_mats")
		case "all_with_gifts":
			cats = append(cats, "crystals", "keys", "elixirs", "exp_books", "ascension_mats", "gifts")
		case "gifts_only", "gifts":
			cats = append(cats, "gifts")
		case "reactor_crystals", "crystals":
			cats = append(cats, "crystals")
		case "keys", "elixirs", "exp_books", "ascension_mats", "scarlet_gambit", "furniture":
			cats = append(cats, strings.TrimSpace(it))
		}
	}
	if len(cats) > 0 {
		choices["TradePort_BuyCategories"] = cats
	}
	choices["TradePort_MinSilverReserve"] = map[string]any{"min_silver_reserve": strconv.Itoa(max(minReserve, 0))}
	choices["TradePort_MaxSpend"] = map[string]any{"max_spend": strconv.Itoa(max(maxSpend, 0))}
	return choices, nil
}

func runTradePortNoun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tradeport", flag.ContinueOnError)
	buyFirst := fs.String("buy-first", "", "comma-separated priority keywords (MAA Credit Store style)")
	blacklist := fs.String("blacklist", "", "comma-separated blacklist keywords")
	itemsCSV := fs.String("items", "crystals,keys", "comma-separated allowed categories (crystals,keys,elixirs,exp_books,ascension_mats,gifts,scarlet_gambit,furniture)")
	minReserve := fs.Int("min-reserve", 100000, "minimum Silver Coin reserve")
	maxSpend := fs.Int("max-spend", 0, "maximum Silver Coins to spend (0 = unlimited)")
	allowSilver := fs.Bool("allow-silver", false, "authorize Silver Coin expenditure")
	dryRun := fs.Bool("dry-run", false, "dry run")
	asJSON := fs.Bool("json", false, "output JSON envelope")
	if err := fs.Parse(args); err != nil {
		return contract.ExitUsage
	}
	if !*allowSilver && !*dryRun {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "tradeport", nil,
			contract.NewFault(contract.ErrSafetyRedlineBlocked, "tradeport spends Silver Coins; pass --allow-silver (or --dry-run)"))
	}
	rt, err := host.NewRuntime("", "")
	if err != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "tradeport", nil, err)
	}
	defer rt.Close()
	if _, lErr := tradeport.LoadLayout(rt.Paths.DataPath()); lErr != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "tradeport", nil, lErr)
	}
	var items []string
	for part := range strings.SplitSeq(*itemsCSV, ",") {
		if t := strings.TrimSpace(part); t != "" {
			items = append(items, t)
		}
	}
	if !*dryRun {
		choices, patch := BuildTradePortChoicesAndPatch(*buyFirst, *blacklist, items, *minReserve, *maxSpend)
		req, e := ProjectTask(rt, "TradePortBuy", choices, patch)
		if e != nil {
			return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "tradeport", nil, e)
		}
		result, e := rt.RunLiveTask(req)
		return emitResult(stdout, *asJSON, "tradeport", result, e)
	}
	return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "tradeport", map[string]any{
		"succeeded":          true,
		"mode":               "custom_action",
		"entry":              "TradePortBuy_Start",
		"buy_first":          *buyFirst,
		"blacklist":          *blacklist,
		"items":              items,
		"min_silver_reserve": *minReserve,
		"max_spend":          *maxSpend,
		"stop_reason":        "dry_run",
	}, nil)
}
