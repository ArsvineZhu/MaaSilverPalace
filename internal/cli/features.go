package cli

import (
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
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
	strategy := fs.String("strategy", "auto_synergy", "auto_synergy | quick_fill")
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
	stopReason := "dry_run"
	if !*dryRun {
		stopReason = "pipeline_entry_ready"
	}
	return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "newspaper", map[string]any{
		"succeeded":   true,
		"mode":        "pure_pipeline",
		"entry":       "SP_PublishNewspaper",
		"strategy":    *strategy,
		"stop_reason": stopReason,
	}, nil)
}

func runGiftingNoun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gifting", flag.ContinueOnError)
	count := fs.Int("count", 1, "gifts to send")
	tier := fs.String("tier", "prefer_liked", "prefer_liked | low_only | high_only | any")
	target := fs.String("target", "any_liked", "any_liked | character id (e.g. ashley, cynthia_ii)")
	allowGifts := fs.Bool("allow-gifts", false, "authorize consuming bag gifts")
	dryRun := fs.Bool("dry-run", false, "dry run")
	asJSON := fs.Bool("json", false, "output JSON envelope")
	if err := fs.Parse(args); err != nil {
		return contract.ExitUsage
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
	stopReason := "dry_run"
	if !*dryRun {
		stopReason = "pipeline_entry_ready"
	}
	return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "gifting", map[string]any{
		"succeeded":        true,
		"mode":             "pure_pipeline",
		"entry":            "SP_GiftAccomplices",
		"count":            *count,
		"tier":             *tier,
		"target":           *target,
		"target_committed": true,
		"stop_reason":      stopReason,
	}, nil)
}

func runMilestonesNoun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("milestones", flag.ContinueOnError)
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
	stopReason := "dry_run"
	if !*dryRun {
		stopReason = "pipeline_entry_ready"
	}
	return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "milestones", map[string]any{
		"succeeded":    true,
		"mode":         "pure_pipeline",
		"entry":        "SP_ClaimMilestones",
		"exploration":  *exploration,
		"stage_plan":   *stagePlan,
		"achievements": *achievements,
		"stop_reason":  stopReason,
	}, nil)
}

func runTradePortNoun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tradeport", flag.ContinueOnError)
	itemsCSV := fs.String("items", "reactor_crystals,keys", "comma-separated whitelist categories")
	minReserve := fs.Int("min-reserve", 100000, "minimum Silver Coin reserve")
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
	for _, part := range strings.Split(*itemsCSV, ",") {
		if t := strings.TrimSpace(part); t != "" {
			items = append(items, t)
		}
	}
	stopReason := "dry_run"
	if !*dryRun {
		stopReason = "pipeline_entry_ready"
	}
	return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "tradeport", map[string]any{
		"succeeded":          true,
		"mode":               "pure_pipeline",
		"entry":              "SP_TradePortBuy",
		"items":              items,
		"min_silver_reserve": *minReserve,
		"stop_reason":        stopReason,
	}, nil)
}
